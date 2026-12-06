<?php
// Run explicitly after FreePBX's first installation. Credentials come from env.
require '/etc/freepbx.conf';
$pbx = FreePBX::Create();
$core = $pbx->Core;
function firstColumn($pbx, string $sql) {
    $stmt = $pbx->Database->prepare($sql);
    $stmt->execute();
    return $stmt->fetchColumn();
}
$extension = getenv('SIP_EXTENSION') ?: '6001';
$secret = getenv('SIP_SECRET');
$pbx->Sipsettings->setConfig('rtpstart', '20000');
$pbx->Sipsettings->setConfig('rtpend', '20003');
$pbx->Sipsettings->setConfig('strictrtp', 'Yes');
$pbx->Sipsettings->setConfig('allowguest', 'no');
$pbx->Sipsettings->setConfig('allowanon', 'No');
$patterns = array_map(fn($pass) => ['match_pattern_pass' => $pass,
    'match_pattern_prefix' => '', 'match_cid' => '', 'prepend_digits' => ''], ['X.', '+X.']);
$existingRoute = firstColumn($pbx, "SELECT route_id FROM outbound_routes WHERE name='China-Mobile'");
if ($existingRoute) $core->routing->updatePatterns($existingRoute, $patterns, true);
$stmt = $pbx->Database->prepare("UPDATE sip SET data='dtls' WHERE id=? AND keyword='media_encryption'");
$stmt->execute([$extension]);
if (is_file('/data/config/pbx-provisioned')) {
    echo "PBX already provisioned.\n";
    exit(0);
}
if (strlen($secret) < 24 || strlen(getenv('PBX_ADMIN_PASSWORD')) < 20) {
    throw new RuntimeException('Missing provisioning credentials');
}
$core->addAMPUser(getenv('PBX_ADMIN_USER'), getenv('PBX_ADMIN_PASSWORD'), '', '', '', ['*']);
// Rebuild an incomplete first setup after a failed AMI connection.
if ($core->getDevice($extension)) $core->delDevice($extension);
if ($core->getUser($extension)) $core->delUser($extension);
if (!$core->getUser($extension)) {
    $core->addUser($extension, ['name' => 'iPhone Groundwire', 'voicemail' => 'novm', 'ringtimer' => '50', 'callwaiting' => 'disabled', 'pinless' => 'disabled']);
}
if (!$core->getDevice($extension)) {
    $flag = 0;
    $settings = $core->generateDefaultDeviceSettings('pjsip', $extension, 'iPhone Groundwire', false, $flag);
    $values = [
        'secret' => $secret, 'dial' => 'PJSIP/'.$extension, 'devicetype' => 'fixed',
        'user' => $extension, 'defaultuser' => $extension, 'description' => 'iPhone Groundwire',
        'emergency_cid' => '', 'context' => 'from-internal', 'max_contacts' => '3',
        'remove_existing' => 'yes', 'rewrite_contact' => 'yes', 'force_rport' => 'yes',
        'rtp_symmetric' => 'yes', 'direct_media' => 'no', 'dtmfmode' => 'rfc4733',
        'disallow' => 'all', 'allow' => 'alaw&ulaw',
        'media_encryption' => 'dtls', 'media_encryption_optimistic' => 'no',
    ];
    foreach ($values as $key => $value) $settings[$key] = ['value' => $value, 'flag' => $flag++];
    $core->addDevice($extension, 'pjsip', $settings);
}
$trunk = firstColumn($pbx, "SELECT trunkid FROM trunks WHERE name='CMCC-EC20'");
if (!$trunk) {
    $trunk = $core->addTrunk('CMCC-EC20', 'custom', [
        'channelid' => 'Quectel/quectel0/$OUTNUM$', 'maxchans' => '1', 'keepcid' => 'off',
    ]);
}
if (!$core->getDID('', '')) {
    $core->addDID(['extension' => '', 'cidnum' => '', 'destination' => 'ext-local,'.$extension.',1',
        'description' => 'China Mobile to iPhone']);
}
$route = firstColumn($pbx, "SELECT route_id FROM outbound_routes WHERE name='China-Mobile'");
if (!$route) {
    $core->routing->add('China-Mobile', '', '', '', '', '', 'default', '',
        $patterns,
        [(int)$trunk]);
}
echo "PBX administrator, extension, mobile trunk and routes configured.\n";
if (!is_dir('/data/config')) mkdir('/data/config', 0700, true);
file_put_contents('/data/config/pbx-provisioned', date(DATE_RFC3339));
