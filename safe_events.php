#!/usr/bin/env php
<?php
declare(strict_types=1);

// SMS contents pass through AGI and JSON only, never shell interpolation.
umask(0077);
date_default_timezone_set(getenv('TZ') ?: 'Asia/Shanghai');
const JSON_FLAGS = JSON_UNESCAPED_UNICODE | JSON_INVALID_UTF8_SUBSTITUTE | JSON_THROW_ON_ERROR;

function dataRoot(): string {
    return rtrim(getenv('EC20_DATA_DIR') ?: '/data', '/');
}
function ensureDirectory(string $path): void {
    if (!is_dir($path) && !mkdir($path, 0700, true) && !is_dir($path)) {
        throw new RuntimeException('Cannot create event directory');
    }
}
function agiVariable(string $name): string {
    if (!preg_match('/^[A-Za-z0-9_()]+$/D', $name)) {
        throw new RuntimeException('Invalid AGI variable');
    }
    fwrite(STDOUT, 'GET VARIABLE ' . $name . "\n");
    fflush(STDOUT);
    $line = fgets(STDIN, 1048576);
    if ($line === false) {
        throw new RuntimeException('AGI channel closed');
    }
    return preg_match('/^200 result=1 \((.*)\)\r?\n$/sD', $line, $m) ? $m[1] : '';
}
function queueEvent(string $kind, array $payload): void {
    $queue = dataRoot() . '/outbox';
    ensureDirectory($queue);
    $id = bin2hex(random_bytes(16));
    $payload[$kind === 'sms' ? 'sms_id' : 'event_id'] = $id;
    $tmp = $queue . '/' . $id . '.tmp';
    $f = fopen($tmp, 'xb');
    if ($f === false) {
        throw new RuntimeException('Cannot spool modem event');
    }
    $json = json_encode(['kind' => $kind, 'payload' => $payload], JSON_FLAGS);
    if (fwrite($f, $json) !== strlen($json)) {
        fclose($f);
        throw new RuntimeException('Incomplete event write');
    }
    fflush($f);
    if (function_exists('fsync')) {
        fsync($f);
    }
    fclose($f);
    if (!rename($tmp, $queue . '/' . $id . '.json')) {
        throw new RuntimeException('Cannot commit modem event');
    }
}
function deliverEvent(array $event, string $secret): bool {
    if (!in_array($event['kind'] ?? '', ['sms', 'call'], true) || !is_array($event['payload'] ?? null)) {
        throw new RuntimeException('Invalid queued event');
    }
    $port = getenv('SMS_SEND_PORT') ?: '1285';
    if (!ctype_digit($port) || (int)$port < 1 || (int)$port > 65535 || $secret === '') {
        throw new RuntimeException('Invalid event worker configuration');
    }
    $payload = $event['payload'];
    $payload['secret'] = $secret;
    $curl = curl_init('http://127.0.0.1:' . $port . '/api/v1/' . $event['kind'] . '/receive');
    curl_setopt_array($curl, [CURLOPT_POST => true, CURLOPT_POSTFIELDS => json_encode($payload, JSON_FLAGS), CURLOPT_HTTPHEADER => ['Content-Type: application/json'], CURLOPT_RETURNTRANSFER => true, CURLOPT_CONNECTTIMEOUT_MS => 500, CURLOPT_TIMEOUT_MS => 3000]);
    $body = curl_exec($curl);
    $status = curl_getinfo($curl, CURLINFO_RESPONSE_CODE);
    curl_close($curl);
    return $status === 200 && is_string($body) && (json_decode($body, true)['success'] ?? false) === true;
}
function runWorker(): void {
    $queue = dataRoot() . '/outbox';
    ensureDirectory($queue);
    $lock = fopen($queue . '/.worker.lock', 'c');
    if ($lock === false || !flock($lock, LOCK_EX | LOCK_NB)) {
        throw new RuntimeException('Event worker already running');
    }
    $secret = getenv('FORWARD_SECRET') ?: '';
    if ($secret === '') {
        throw new RuntimeException('Event worker requires authentication');
    }
    while (true) {
        foreach (glob($queue . '/*.json') ?: [] as $path) {
            try {
                $event = json_decode(file_get_contents($path), true, 32, JSON_THROW_ON_ERROR);
                if (deliverEvent($event, $secret)) {
                    unlink($path);
                }
            } catch (Throwable $e) {
                error_log('Modem event delivery pending');
            }
        }
        sleep(2);
    }
}
try {
    if (($argv[1] ?? '') === '--worker') {
        runWorker();
        exit(0);
    }
    $kind = $argv[1] ?? '';
    if (!in_array($kind, ['sms', 'call', 'ussd'], true)) {
        throw new RuntimeException('Unsupported event type');
    }
    $environment = [];
    while (($line = fgets(STDIN, 1048576)) !== false && trim($line) !== '') {
        $parts = explode(':', rtrim($line, "\r\n"), 2);
        if (count($parts) === 2) {
            $environment[$parts[0]] = ltrim($parts[1]);
        }
    }
    $device = agiVariable('QUECTELNAME');
    $phoneID = agiVariable('QUECTELNUMBER');
    if ($phoneID === '' || strtolower($phoneID) === 'unknown') {
        $phoneID = agiVariable('PHONE_ID') ?: 'CMCC_SIM1';
    }
    $now = date(DATE_RFC3339);
    $payload = ['device' => $device, 'number' => $environment['agi_callerid'] ?? '', 'time' => $now, 'timestamp' => $now, 'phone_id' => $phoneID, 'source' => 'asterisk'];
    if ($kind === 'sms' || $kind === 'ussd') {
        $text = base64_decode(agiVariable($kind === 'sms' ? 'SMS_BASE64' : 'USSD_BASE64'), true);
        if ($text === false) {
            throw new RuntimeException('Invalid modem message encoding');
        }
        $payload['text'] = $text;
    } else {
        $payload += ['name' => $environment['agi_calleridname'] ?? '', 'type' => 'incoming_call', 'duration' => 0];
    }
    if ($kind === 'ussd') {
        ensureDirectory(dataRoot() . '/log');
        file_put_contents(dataRoot() . '/log/ussd.jsonl', json_encode($payload, JSON_FLAGS) . "\n", FILE_APPEND | LOCK_EX);
    } else {
        queueEvent($kind, $payload);
    }
} catch (Throwable $e) {
    error_log('Modem event processing failed: ' . $e->getMessage());
    exit(1);
}
