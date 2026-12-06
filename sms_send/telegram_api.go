package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

var telegramTokenPattern = regexp.MustCompile(`^[0-9]{1,20}:[A-Za-z0-9_-]{20,128}$`)
var telegramBotNamePattern = regexp.MustCompile(`^[A-Za-z0-9_]{5,32}$`)
var tg *telegramClient

type telegramClient struct {
	base string
	http *http.Client
}

type telegramUser struct {
	ID       int64  `json:"id"`
	IsBot    bool   `json:"is_bot"`
	Username string `json:"username"`
}

type telegramMessage struct {
	ID   int64        `json:"message_id"`
	Date int64        `json:"date"`
	From telegramUser `json:"from"`
	Chat struct {
		ID   int64  `json:"id"`
		Type string `json:"type"`
	} `json:"chat"`
	Text    string           `json:"text"`
	Reply   *telegramMessage `json:"reply_to_message"`
	Forward json.RawMessage  `json:"forward_origin"`
}

type telegramUpdate struct {
	ID      int64            `json:"update_id"`
	Message *telegramMessage `json:"message"`
}

func loadTelegramClient() (*telegramClient, error) {
	path := os.Getenv("TELEGRAM_PROXY_FILE")
	if path == "" {
		return nil, errors.New("Telegram proxy file is not configured")
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, errors.New("Could not read Telegram proxy configuration")
	}
	raw, ok := strings.CutPrefix(strings.TrimSpace(string(data)), "TELEGRAM_PROXY_URL=")
	proxy, err := url.Parse(raw)
	if !ok || err != nil || proxy.Hostname() == "" || proxy.Port() == "" || proxy.Scheme != "socks5h" {
		return nil, errors.New("Invalid Telegram SOCKS5 configuration")
	}
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = http.ProxyURL(proxy)
	return &telegramClient{
		base: "https://api.telegram.org",
		http: &http.Client{
			Transport:     transport,
			Timeout:       12 * time.Second,
			CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse },
		},
	}, nil
}

// Do not pass Transport errors or Telegram's remote response to application
// logs: the request URL contains the bot token and responses can contain SMS.
func (t *telegramClient) call(ctx context.Context, token, method string, payload any, result any) error {
	if !telegramTokenPattern.MatchString(token) {
		return errors.New("Invalid bot token")
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return errors.New("Could not encode Telegram request")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.base+"/bot"+token+"/"+method, bytes.NewReader(body))
	if err != nil {
		return errors.New("Could not create Telegram request")
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := t.http.Do(req)
	if err != nil {
		return errors.New("Could not reach Telegram through the gateway proxy")
	}
	defer resp.Body.Close()
	var envelope struct {
		OK     bool            `json:"ok"`
		Result json.RawMessage `json:"result"`
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("Telegram returned HTTP %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 2<<20)).Decode(&envelope); err != nil || !envelope.OK {
		return errors.New("Telegram rejected the request")
	}
	if err := json.Unmarshal(envelope.Result, result); err != nil {
		return errors.New("Invalid Telegram response")
	}
	return nil
}

func (t *telegramClient) sendMessage(ctx context.Context, token string, chatID int64, text string) (int64, error) {
	var reply telegramMessage
	err := t.call(ctx, token, "sendMessage", map[string]any{
		"chat_id":              chatID,
		"text":                 text,
		"protect_content":      true,
		"link_preview_options": map[string]bool{"is_disabled": true},
	}, &reply)
	if err != nil {
		return 0, err
	}
	if reply.ID <= 0 || reply.Chat.ID != chatID {
		return 0, errors.New("Telegram returned an unexpected chat")
	}
	return reply.ID, nil
}
