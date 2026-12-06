package main

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/go-sql-driver/mysql"
)

type telegramBot struct {
	Device     string
	Generation string
	BotID      int64
	Username   string
	Token      string
	PairCode   string
	PairUntil  int64
	ChatID     int64
	BoundAt    int64
	Offset     int64
	LastSMS    int64
}

func initTelegramStorage() error {
	var count int
	err := db.QueryRow(`SELECT COUNT(*) FROM information_schema.columns
		WHERE table_schema=DATABASE() AND table_name='sms_log' AND column_name='device'`).Scan(&count)
	if err != nil {
		return err
	}
	if count == 0 {
		if _, err := db.Exec(`ALTER TABLE sms_log ADD COLUMN device VARCHAR(32),
			ADD INDEX sms_device_direction_id (device,direction,id)`); err != nil {
			return err
		}
	}
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS telegram_sms_bots (
		device VARCHAR(32) PRIMARY KEY,
		generation CHAR(32) NOT NULL UNIQUE,
		bot_id BIGINT NOT NULL UNIQUE,
		username VARCHAR(32) NOT NULL,
		token VARCHAR(160) NOT NULL,
		pair_code CHAR(24) NOT NULL,
		pair_until BIGINT NOT NULL,
		chat_id BIGINT NOT NULL DEFAULT 0,
		bound_at BIGINT NOT NULL DEFAULT 0,
		update_offset BIGINT NOT NULL DEFAULT 0,
		last_sms_id BIGINT NOT NULL DEFAULT 0
	) ENGINE=InnoDB`); err != nil {
		return err
	}
	_, err = db.Exec(`CREATE TABLE IF NOT EXISTS telegram_sms_replies (
		generation CHAR(32) NOT NULL,
		message_id BIGINT NOT NULL,
		sms_id INT NOT NULL,
		PRIMARY KEY (generation,message_id),
		FOREIGN KEY (generation) REFERENCES telegram_sms_bots(generation) ON DELETE CASCADE
	) ENGINE=InnoDB`)
	return err
}

func readTelegramBot(ctx context.Context, device string) (telegramBot, error) {
	bot := telegramBot{Device: device}
	err := db.QueryRowContext(ctx, `SELECT generation,bot_id,username,token,pair_code,pair_until,
		chat_id,bound_at,update_offset,last_sms_id FROM telegram_sms_bots WHERE device=?`, device).
		Scan(&bot.Generation, &bot.BotID, &bot.Username, &bot.Token, &bot.PairCode, &bot.PairUntil,
			&bot.ChatID, &bot.BoundAt, &bot.Offset, &bot.LastSMS)
	return bot, err
}

type telegramLineSettings struct {
	smsLine
	Username    string `json:"username,omitempty"`
	Bound       bool   `json:"bound"`
	PairCommand string `json:"pair_command,omitempty"`
}

func (b telegramBot) public(line smsLine) telegramLineSettings {
	result := telegramLineSettings{smsLine: line, Username: b.Username, Bound: b.ChatID != 0}
	if !result.Bound && b.PairCode != "" && b.PairUntil > time.Now().Unix() {
		result.PairCommand = "/bind " + b.PairCode
	}
	return result
}

func getTelegramSettings(c *gin.Context) {
	lines := make([]telegramLineSettings, 0, len(smsLines))
	for _, line := range smsLines {
		bot, err := readTelegramBot(c.Request.Context(), line.ID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			c.JSON(http.StatusServiceUnavailable, APIResponse{Message: "暂时无法读取 Telegram 设置"})
			return
		}
		lines = append(lines, bot.public(line))
	}
	c.JSON(http.StatusOK, APIResponse{Success: true, Data: gin.H{"proxy_configured": tg != nil, "lines": lines}})
}

func putTelegramSettings(c *gin.Context) {
	line, ok := lookupSMSLine(c.Param("device"))
	if !ok {
		c.JSON(http.StatusBadRequest, APIResponse{Message: "请选择可用的线路"})
		return
	}
	if tg == nil {
		c.JSON(http.StatusServiceUnavailable, APIResponse{Message: "Telegram 代理尚未配置"})
		return
	}
	var request struct {
		Token string `json:"token"`
	}
	if c.ShouldBindJSON(&request) != nil {
		c.JSON(http.StatusBadRequest, APIResponse{Message: "无法读取设置"})
		return
	}
	token := strings.TrimSpace(request.Token)
	old, err := readTelegramBot(c.Request.Context(), line.ID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		c.JSON(http.StatusServiceUnavailable, APIResponse{Message: "暂时无法读取 Telegram 设置"})
		return
	}
	if token == "" {
		token = old.Token
	}
	if !telegramTokenPattern.MatchString(token) {
		c.JSON(http.StatusBadRequest, APIResponse{Message: "请输入 BotFather 提供的 Token"})
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 18*time.Second)
	defer cancel()
	var identity telegramUser
	if err := tg.call(ctx, token, "getMe", struct{}{}, &identity); err != nil {
		c.JSON(http.StatusBadGateway, APIResponse{Message: "无法验证机器人 Token：" + err.Error()})
		return
	}
	if !identity.IsBot || identity.ID <= 0 || !telegramBotNamePattern.MatchString(identity.Username) {
		c.JSON(http.StatusBadGateway, APIResponse{Message: "Telegram 未返回有效的机器人账号"})
		return
	}
	var webhook struct {
		URL string `json:"url"`
	}
	if err := tg.call(ctx, token, "getWebhookInfo", struct{}{}, &webhook); err != nil {
		c.JSON(http.StatusBadGateway, APIResponse{Message: "无法读取机器人接入状态"})
		return
	}
	if webhook.URL != "" {
		c.JSON(http.StatusConflict, APIResponse{Message: "此机器人已有 Webhook，请使用专用机器人"})
		return
	}
	var random [28]byte
	if _, err := rand.Read(random[:]); err != nil {
		c.JSON(http.StatusInternalServerError, APIResponse{Message: "无法生成绑定码"})
		return
	}
	bot := telegramBot{
		Device: line.ID, BotID: identity.ID, Username: identity.Username, Token: token,
		Generation: hex.EncodeToString(random[:16]), PairCode: hex.EncodeToString(random[16:]),
		PairUntil: time.Now().Add(10 * time.Minute).Unix(),
	}
	if err := saveTelegramBot(ctx, bot, old.Generation); err != nil {
		var mysqlErr *mysql.MySQLError
		if errors.As(err, &mysqlErr) && mysqlErr.Number == 1062 {
			c.JSON(http.StatusConflict, APIResponse{Message: "此机器人已配置，请每条线路使用独立的机器人"})
			return
		}
		c.JSON(http.StatusConflict, APIResponse{Message: "设置未保存，请刷新后重试"})
		return
	}
	c.JSON(http.StatusOK, APIResponse{Success: true, Data: bot.public(line)})
}

func saveTelegramBot(ctx context.Context, bot telegramBot, oldGeneration string) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if oldGeneration != "" {
		result, err := tx.ExecContext(ctx, `DELETE FROM telegram_sms_bots WHERE device=? AND generation=?`, bot.Device, oldGeneration)
		if err != nil {
			return err
		}
		count, err := result.RowsAffected()
		if err != nil || count != 1 {
			return errors.New("Telegram settings changed")
		}
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO telegram_sms_bots
		(device,generation,bot_id,username,token,pair_code,pair_until) VALUES (?,?,?,?,?,?,?)`,
		bot.Device, bot.Generation, bot.BotID, bot.Username, bot.Token, bot.PairCode, bot.PairUntil)
	if err != nil {
		return err
	}
	return tx.Commit()
}

func deleteTelegramSettings(c *gin.Context) {
	_, err := db.ExecContext(c.Request.Context(), `DELETE FROM telegram_sms_bots WHERE device=?`, c.Param("device"))
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, APIResponse{Message: "删除失败，请重试"})
		return
	}
	c.JSON(http.StatusOK, APIResponse{Success: true})
}
