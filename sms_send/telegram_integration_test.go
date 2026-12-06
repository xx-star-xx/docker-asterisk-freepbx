package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func TestTelegramAndSMSLineIsolation(t *testing.T) {
	dsn := os.Getenv("EC20_TEST_DSN")
	if dsn == "" {
		t.Skip("integration test requires a disposable MySQL schema")
	}
	ctx := context.Background()
	var err error
	db, err = sql.Open("mysql", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var database string
	if err := db.QueryRow("SELECT DATABASE()").Scan(&database); err != nil || !strings.HasPrefix(database, "ec20_tg_test_") {
		t.Fatal("test database must be disposable")
	}
	first, second := "quectel0", "quectel1"
	smsLines, err = readSMSLines(strings.NewReader("[general]\n[quectel0]\ndata=/dev/ec20-at\n[quectel1]\ndata=/dev/ec20-at2\n"), "CMCC_SIM1")
	if err != nil || len(smsLines) != 2 {
		t.Fatalf("modem discovery: %v %v", smsLines, err)
	}
	if err := createSMSTable(); err != nil {
		t.Fatal(err)
	}
	if err := initTelegramStorage(); err != nil {
		t.Fatal(err)
	}
	if err := initTelegramStorage(); err != nil {
		t.Fatal(err)
	}

	secret := strings.Repeat("t", 40)
	t.Setenv("FORWARD_SECRET", secret)
	token1 := "10001:" + strings.Repeat("A", 30)
	token2 := "10002:" + strings.Repeat("B", 30)
	owner := int64(11111)
	other := int64(22222)
	var updates []telegramUpdate
	var seen []string
	count := int64(100)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(r.URL.Path, "/")
		if len(parts) != 3 || (parts[1] != "bot"+token1 && parts[1] != "bot"+token2) {
			t.Error("unexpected Telegram credential or path")
			http.Error(w, "", http.StatusUnauthorized)
			return
		}
		botID, name := int64(10001), "first_ec20_bot"
		if parts[1] == "bot"+token2 {
			botID, name = 10002, "second_ec20_bot"
		}
		var result any
		switch parts[2] {
		case "getMe":
			result = telegramUser{ID: botID, IsBot: true, Username: name}
		case "getWebhookInfo":
			result = map[string]string{"url": ""}
		case "getUpdates":
			result = updates
		case "sendMessage":
			var payload struct {
				ChatID int64  `json:"chat_id"`
				Text   string `json:"text"`
			}
			if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
				t.Error(err)
			}
			seen = append(seen, payload.Text)
			count++
			msg := telegramMessage{ID: count}
			msg.Chat.ID = payload.ChatID
			result = msg
		default:
			t.Error("unexpected method")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": result})
	}))
	defer server.Close()
	tg = &telegramClient{base: server.URL, http: server.Client()}
	gin.SetMode(gin.TestMode)
	router = gin.New()
	setupRoutes()
	httpCall := func(method, path, body, key string, want int) string {
		t.Helper()
		r := httptest.NewRequest(method, "/api/v1"+path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Auth-Secret", key)
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("%s %s: got %d want %d (%s)", method, path, w.Code, want, w.Body.String())
		}
		return w.Body.String()
	}
	httpCall("GET", "/settings/telegram", "", "", 401)
	httpCall("PUT", "/settings/telegram/"+first, `{"token":"`+token1+`"}`, secret, 200)
	httpCall("PUT", "/settings/telegram/"+second, `{"token":"`+token1+`"}`, secret, 409)
	httpCall("PUT", "/settings/telegram/"+second, `{"token":"`+token2+`"}`, secret, 200)
	settings := httpCall("GET", "/settings/telegram", "", secret, 200)
	if strings.Contains(settings, token1) || strings.Contains(settings, token2) || !strings.Contains(settings, "/bind ") {
		t.Fatal("settings disclosed a token or did not offer a pairing command")
	}
	httpCall("POST", "/sms/send", `{"recipient":"10086","message":"test"}`, secret, 400)

	var sent []string
	fakeModem := func(line, to, body string) error {
		sent = append(sent, line+" "+to+" "+body)
		return nil
	}
	readBot := func(line string) telegramBot {
		t.Helper()
		b, err := readTelegramBot(ctx, line)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	msg := func(text, chatType string, user int64) *telegramMessage {
		m := &telegramMessage{ID: 500, Text: text, Date: time.Now().Unix(), From: telegramUser{ID: user}}
		m.Chat.ID, m.Chat.Type = user, chatType
		return m
	}
	receive := func(line, body string) {
		t.Helper()
		ok, err := insertIncomingSMS(SMSReciveRequest{Device: line, Number: "10086", Text: body, SMSID: body})
		if err != nil || !ok {
			t.Fatalf("incoming SMS fixture: %v", err)
		}
	}
	receive(first, "old-message")
	for _, device := range []string{first, second} {
		b := readBot(device)
		handleTelegramMessage(ctx, tg, b, msg("/bind "+b.PairCode, "group", owner), fakeModem)
		if readBot(device).ChatID != 0 {
			t.Fatal("bound to a group")
		}
		handleTelegramMessage(ctx, tg, b, msg("/bind "+b.PairCode, "private", owner), fakeModem)
		b = readBot(device)
		if b.ChatID != owner || b.PairCode != "" {
			t.Fatal("private pairing failed")
		}
	}
	receive(first, "line-one-marker")
	receive(second, "line-two-marker")
	receive("", "unknown-line-marker")
	if err := deliverTelegramSMS(ctx, tg, smsLines[0], readBot(first)); err != nil {
		t.Fatal(err)
	}
	firstMessageID := count
	if err := deliverTelegramSMS(ctx, tg, smsLines[1], readBot(second)); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(seen[len(seen)-2], "line-one-marker") || !strings.Contains(seen[len(seen)-1], "line-two-marker") {
		t.Fatalf("notifications used the wrong line")
	}
	one := httpCall("GET", "/sms/conversation/10086?device="+first, "", secret, 200)
	two := httpCall("GET", "/sms/conversation/10086?device="+second, "", secret, 200)
	if !strings.Contains(one, "line-one-marker") || strings.Contains(one, "line-two-marker") ||
		!strings.Contains(two, "line-two-marker") || strings.Contains(two, "line-one-marker") {
		t.Fatal("web conversation crossed modem lines")
	}
	list := httpCall("GET", "/sms/conversations", "", secret, 200)
	if !strings.Contains(list, `"device":"quectel0"`) || !strings.Contains(list, `"device":"quectel1"`) ||
		!strings.Contains(list, `"device":"unassigned"`) {
		t.Fatal("web conversation list did not keep all three line identities")
	}

	m := msg("中文回复", "private", owner)
	m.Reply = &telegramMessage{ID: firstMessageID, From: telegramUser{ID: 10001}}
	handleTelegramMessage(ctx, tg, readBot(second), m, fakeModem)
	handleTelegramMessage(ctx, tg, readBot(first), msg("/sms 10086 rejected", "private", other), fakeModem)
	if len(sent) != 0 {
		t.Fatal("invalid reply/user triggered SMS")
	}
	b := readBot(first)
	updates = []telegramUpdate{{ID: 10, Message: m}}
	for i := 0; i < 2; i++ {
		if err := pollTelegram(ctx, tg, b, fakeModem); err != nil {
			t.Fatal(err)
		}
	}
	if len(sent) != 1 || sent[0] != "quectel0 10086 中文回复" {
		t.Fatalf("wrong or duplicate SMS: %v", sent)
	}
	handleTelegramMessage(ctx, tg, readBot(second), msg("/sms 10086 第二路", "private", owner), fakeModem)
	if len(sent) != 2 || sent[1] != "quectel1 10086 第二路" {
		t.Fatal("explicit send used the wrong modem")
	}

	httpCall("DELETE", "/settings/telegram/"+first, "", secret, 200)
	settings = httpCall("GET", "/settings/telegram", "", secret, 200)
	if strings.Contains(settings, "first_ec20_bot") || !strings.Contains(settings, "second_ec20_bot") {
		t.Fatal("unlink affected the wrong modem")
	}
}
