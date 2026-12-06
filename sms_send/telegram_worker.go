package main

import (
	"context"
	"crypto/subtle"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	log "github.com/sirupsen/logrus"
)

func startTelegramWorkers() {
	client, err := loadTelegramClient()
	if err != nil {
		log.Info("Telegram proxy is not configured; SMS web service remains available")
		return
	}
	tg = client
	for _, line := range smsLines {
		go runTelegramLine(context.Background(), client, line)
	}
}

func runTelegramLine(ctx context.Context, client *telegramClient, line smsLine) {
	for ctx.Err() == nil {
		bot, err := readTelegramBot(ctx, line.ID)
		if err != nil || (bot.ChatID == 0 && bot.PairUntil <= time.Now().Unix()) {
			pauseTelegram(ctx, 2*time.Second)
			continue
		}
		if bot.ChatID != 0 {
			// Delivery failures keep the cursor in place. Still poll for commands.
			_ = deliverTelegramSMS(ctx, client, line, bot)
		}
		if err := pollTelegram(ctx, client, bot, submitSMS); err != nil {
			pauseTelegram(ctx, 5*time.Second)
		}
	}
}

func pauseTelegram(ctx context.Context, wait time.Duration) {
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case <-timer.C:
	case <-ctx.Done():
	}
}

func deliverTelegramSMS(ctx context.Context, client *telegramClient, line smsLine, bot telegramBot) error {
	var id int64
	var number, body string
	err := db.QueryRowContext(ctx, `SELECT id,from_number,body FROM sms_log
		WHERE device=? AND direction='incoming' AND id>? ORDER BY id LIMIT 1`, line.ID, bot.LastSMS).
		Scan(&id, &number, &body)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}

	chars := []rune(body)
	if len(chars) > 1800 {
		body = string(chars[:1800]) + "\n（请在网页查看完整短信）"
	}
	text := fmt.Sprintf("📩 %s\n来自 %s\n\n%s", line.Label, number, body)
	if smsNumberPattern.MatchString(number) {
		text += "\n\n直接回复本条消息即可回短信。"
	}
	messageID, err := client.sendMessage(ctx, bot.Token, bot.ChatID, text)
	if err != nil {
		return err
	}

	// Record which original SMS a Telegram reply belongs to and advance the
	// per-line cursor atomically. Other lines never share this namespace.
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE telegram_sms_bots SET last_sms_id=?
		WHERE device=? AND generation=? AND last_sms_id=?`, id, line.ID, bot.Generation, bot.LastSMS)
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil || count != 1 {
		return errors.New("Telegram binding changed")
	}
	if smsNumberPattern.MatchString(number) {
		_, err := tx.ExecContext(ctx, `INSERT INTO telegram_sms_replies (generation,message_id,sms_id)
			VALUES (?,?,?)`, bot.Generation, messageID, id)
		if err != nil {
			return err
		}
	}
	return tx.Commit()
}

func pollTelegram(ctx context.Context, client *telegramClient, bot telegramBot, sendSMS func(string, string, string) error) error {
	var updates []telegramUpdate
	err := client.call(ctx, bot.Token, "getUpdates", map[string]any{
		"offset": bot.Offset, "timeout": 3, "limit": 20,
		"allowed_updates": []string{"message"},
	}, &updates)
	if err != nil {
		return err
	}
	for _, update := range updates {
		if update.ID <= 0 || update.ID < bot.Offset {
			continue
		}
		// Claim updates before sending SMS. A crash or ambiguous modem response
		// does not replay an action that might already have charged the SIM.
		result, err := db.ExecContext(ctx, `UPDATE telegram_sms_bots SET update_offset=?
			WHERE generation=? AND update_offset<=?`, update.ID+1, bot.Generation, update.ID)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil {
			return err
		}
		if count != 1 {
			continue
		}
		current, err := readTelegramBot(ctx, bot.Device)
		if err != nil {
			return err
		}
		if current.Generation != bot.Generation {
			return nil
		}
		handleTelegramMessage(ctx, client, current, update.Message, sendSMS)
	}
	return nil
}

func telegramPrivateMessage(m *telegramMessage) bool {
	return m != nil && m.ID > 0 && m.From.ID > 0 && !m.From.IsBot &&
		m.Chat.Type == "private" && m.Chat.ID == m.From.ID && (len(m.Forward) == 0 || string(m.Forward) == "null")
}

func handleTelegramMessage(ctx context.Context, client *telegramClient, bot telegramBot, m *telegramMessage, sendSMS func(string, string, string) error) {
	if !telegramPrivateMessage(m) || strings.TrimSpace(m.Text) == "" {
		return
	}
	if bot.ChatID == 0 {
		bindTelegramChat(ctx, client, bot, m)
		return
	}
	if bot.ChatID != m.Chat.ID {
		return
	}
	now := time.Now().Unix()
	if m.Date < bot.BoundAt || m.Date < now-600 || m.Date > now+60 {
		return
	}

	reply := func(message string) {
		_, _ = client.sendMessage(ctx, bot.Token, bot.ChatID, message)
	}
	text := strings.TrimSpace(m.Text)
	command := strings.Fields(text)[0]
	if command == "/start" || command == "/help" {
		reply("直接回复收到的短信，或发送 /sms 手机号 短信内容。短信由本机器人绑定的移动线路发出。")
		return
	}
	var recipient, body string
	switch {
	case command == "/sms":
		var ok bool
		recipient, body, ok = parseTelegramSMS(text)
		if !ok {
			reply("格式：/sms 手机号 短信内容")
			return
		}
	case strings.HasPrefix(command, "/"):
		return
	case m.Reply != nil && m.Reply.From.ID == bot.BotID:
		err := db.QueryRowContext(ctx, `SELECT s.from_number FROM telegram_sms_replies AS r
			JOIN sms_log AS s ON s.id=r.sms_id
			WHERE r.generation=? AND r.message_id=? AND s.device=? AND s.direction='incoming'`,
			bot.Generation, m.Reply.ID, bot.Device).Scan(&recipient)
		if err != nil {
			reply("这条消息没有可回复的短信号码。请回复对应的短信通知，或使用 /sms。")
			return
		}
		body = m.Text
	default:
		reply("请回复对应的短信通知，或使用 /sms 手机号 短信内容。")
		return
	}
	if err := validateSMSInput(bot.Device, recipient, body); err != nil {
		reply("请检查收件号码或短信内容。")
		return
	}
	if err := sendSMS(bot.Device, recipient, body); err != nil {
		reply("未能确认短信提交，请先查看网页记录再重试。")
		return
	}
	reply("短信已提交发送。")
}

func parseTelegramSMS(text string) (string, string, bool) {
	fields := strings.Fields(text)
	if len(fields) < 3 || fields[0] != "/sms" {
		return "", "", false
	}
	text = strings.TrimSpace(strings.TrimPrefix(text, fields[0]))
	return fields[1], strings.TrimLeft(strings.TrimPrefix(text, fields[1]), " \t\r\n"), true
}

func bindTelegramChat(ctx context.Context, client *telegramClient, bot telegramBot, m *telegramMessage) {
	fields := strings.Fields(m.Text)
	now := time.Now().Unix()
	if len(fields) != 2 || fields[0] != "/bind" || now >= bot.PairUntil ||
		subtle.ConstantTimeCompare([]byte(fields[1]), []byte(bot.PairCode)) != 1 {
		return
	}
	result, err := db.ExecContext(ctx, `UPDATE telegram_sms_bots
		SET chat_id=?,bound_at=?,pair_code='',pair_until=0,
			last_sms_id=(SELECT COALESCE(MAX(id),0) FROM sms_log)
		WHERE generation=? AND chat_id=0 AND pair_code=? AND pair_until>?`,
		m.Chat.ID, now, bot.Generation, bot.PairCode, now)
	if err != nil {
		return
	}
	count, err := result.RowsAffected()
	if err == nil && count == 1 {
		_, _ = client.sendMessage(ctx, bot.Token, m.Chat.ID, "绑定成功。新收到的短信将推送到此私聊。发送 /help 查看用法。")
	}
}
