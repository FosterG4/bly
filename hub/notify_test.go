package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/smtp"
	"strings"
	"testing"
	"time"
)

func TestFormatAlertText(t *testing.T) {
	h := &Hub{dashboardOrigin: "https://dash.example/", hubURL: "https://hub:8443"}
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	text := h.formatAlertText(
		[]Alert{{Level: "error", Kind: "service_down", Server: "web1", Message: "httpd stopped", Since: "2026-12-18T11:59:00Z"}},
		[]Alert{{Level: "error", Kind: "stuck_task", Server: "web2", Message: "task stuck"}},
		[]Alert{{Level: "error", Kind: "service_down", Server: "web1", Message: "recovered"}},
		now,
	)
	for _, want := range []string{"New (1)", "httpd stopped", "Still unacknowledged (1)", "Resolved (1)", "https://dash.example/incidents", "Sent: 2026-12-18T12:00:00Z"} {
		if !strings.Contains(text, want) {
			t.Errorf("text missing %q:\n%s", want, text)
		}
	}
}

func TestTelegramDelivery(t *testing.T) {
	var gotPath, gotText, gotChat string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		_ = r.ParseForm()
		gotText = r.Form.Get("text")
		gotChat = r.Form.Get("chat_id")
		w.WriteHeader(200)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()
	h := &Hub{telegramToken: "TOKEN123", telegramChat: "42", telegramBase: srv.URL, hubURL: "https://dash.test"}
	h.sendTelegram(context.Background(), "hello alert")
	if gotPath != "/botTOKEN123/sendMessage" || gotChat != "42" || gotText != "hello alert" {
		t.Fatalf("telegram request path=%q chat=%q text=%q", gotPath, gotChat, gotText)
	}
}

func TestWebhookDelivery(t *testing.T) {
	var payload map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(raw, &payload)
		w.WriteHeader(200)
	}))
	defer srv.Close()
	h := &Hub{webhookURL: srv.URL}
	h.sendWebhook(context.Background(),
		[]Alert{{Kind: "service_down", Server: "s1", Message: "down"}}, nil, nil, time.Now())
	if payload["alert_count"].(float64) != 1 || payload["repeated_count"].(float64) != 0 {
		t.Fatalf("payload = %v", payload)
	}
}

func TestEmailDelivery(t *testing.T) {
	old := smtpSendMail
	defer func() { smtpSendMail = old }()
	var gotAddr, gotFrom, gotMsg string
	var gotTo []string
	smtpSendMail = func(addr string, a smtp.Auth, from string, to []string, msg []byte) error {
		gotAddr, gotFrom, gotTo, gotMsg = addr, from, to, string(msg)
		return nil
	}
	h := &Hub{smtpAddr: "127.0.0.1:2525", emailTo: "ops@example.test", smtpFrom: "gbackup@example.test", hubURL: "https://dash.test"}
	h.sendEmail(context.Background(), "GBackup alerts\n\nNew (1):\n- [ERROR] s1 — service_down (httpd stopped)\n")
	if gotAddr != "127.0.0.1:2525" || gotFrom != "gbackup@example.test" || len(gotTo) != 1 || gotTo[0] != "ops@example.test" {
		t.Fatalf("smtp call addr=%q from=%q to=%v", gotAddr, gotFrom, gotTo)
	}
	if !strings.Contains(gotMsg, "Subject: GBackup alert:") || !strings.Contains(gotMsg, "httpd stopped") {
		t.Fatalf("message = %q", gotMsg)
	}
}
