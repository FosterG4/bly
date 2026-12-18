package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/smtp"
	"net/url"
	"strings"
	"time"
)

// Alert notification channels. Webhook is JSON (existing contract); Telegram
// and email get a human-readable summary with a dashboard link. All enabled
// channels receive the same open / resolved / repeat events.
type notifyConfig struct {
	WebhookURL string

	TelegramToken string
	TelegramChat  string
	TelegramBase  string // override API base for tests; default https://api.telegram.org

	EmailTo   string
	SMTPAddr  string
	SMTPUser  string
	SMTPPass  string
	SMTPFrom  string
	Dashboard string
}

// smtpSendMail is a seam for unit tests; matches smtp.SendMail.
var smtpSendMail = func(addr string, a smtp.Auth, from string, to []string, msg []byte) error {
	return smtp.SendMail(addr, a, from, to, msg)
}

func (h *Hub) notifyEnabled() bool {
	return h.webhookURL != "" || (h.telegramToken != "" && h.telegramChat != "") || (h.smtpAddr != "" && h.emailTo != "")
}

func (h *Hub) dashboardLink() string {
	raw := strings.TrimSpace(h.dashboardOrigin)
	if raw == "" {
		raw = h.hubURL
	}
	if i := strings.Index(raw, ","); i > 0 {
		raw = raw[:i]
	}
	return strings.TrimRight(strings.TrimSpace(raw), "/")
}

// formatAlertText builds the Telegram/SMTP body from the same event lists
// sent to the webhook.
func (h *Hub) formatAlertText(fresh, repeated, resolved []Alert, now time.Time) string {
	var b strings.Builder
	b.WriteString("GBackup alerts\n")
	if len(fresh) > 0 {
		fmt.Fprintf(&b, "\nNew (%d):\n", len(fresh))
		for _, a := range fresh {
			fmt.Fprintf(&b, "- [%s] %s — %s (%s)\n", strings.ToUpper(a.Level), alertServerLabel(a), a.Kind, a.Message)
			if a.Since != "" {
				fmt.Fprintf(&b, "  since %s\n", a.Since)
			}
		}
	}
	if len(repeated) > 0 {
		fmt.Fprintf(&b, "\nStill unacknowledged (%d):\n", len(repeated))
		for _, a := range repeated {
			fmt.Fprintf(&b, "- [%s] %s — %s (%s)\n", strings.ToUpper(a.Level), alertServerLabel(a), a.Kind, a.Message)
		}
	}
	if len(resolved) > 0 {
		fmt.Fprintf(&b, "\nResolved (%d):\n", len(resolved))
		for _, a := range resolved {
			fmt.Fprintf(&b, "- %s — %s (%s)\n", alertServerLabel(a), a.Kind, a.Message)
		}
	}
	if link := h.dashboardLink(); link != "" {
		fmt.Fprintf(&b, "\nDashboard: %s/incidents\n", link)
	}
	fmt.Fprintf(&b, "Sent: %s\n", now.UTC().Format(time.RFC3339))
	return b.String()
}

func alertServerLabel(a Alert) string {
	if a.Server != "" {
		return a.Server
	}
	return a.ServerID
}

func (h *Hub) sendWebhook(ctx context.Context, fresh, repeated, resolved []Alert, now time.Time) {
	body, _ := json.Marshal(map[string]any{
		"alert_count":    len(fresh),
		"alerts":         fresh,
		"resolved_count": len(resolved),
		"resolved":       resolved,
		"repeated_count": len(repeated),
		"repeated":       repeated,
		"sent_at":        now.UTC().Format(time.RFC3339),
	})
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, h.webhookURL, strings.NewReader(string(body)))
	if err != nil {
		log.Printf("[hub] alert webhook: %v", err)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Printf("[hub] alert webhook failed: %v", err)
		return
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode >= 300 {
		log.Printf("[hub] alert webhook returned %d", resp.StatusCode)
		return
	}
	log.Printf("[hub] alert webhook sent %d new, %d repeated, %d resolved alert(s)", len(fresh), len(repeated), len(resolved))
}

func (h *Hub) sendTelegram(ctx context.Context, text string) {
	base := strings.TrimRight(h.telegramBase, "/")
	if base == "" {
		base = "https://api.telegram.org"
	}
	form := url.Values{}
	form.Set("chat_id", h.telegramChat)
	form.Set("text", text)
	form.Set("disable_web_page_preview", "true")
	endpoint := base + "/bot" + h.telegramToken + "/sendMessage"
	reqCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, strings.NewReader(form.Encode()))
	if err != nil {
		log.Printf("[hub] alert telegram: %v", err)
		return
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		log.Printf("[hub] alert telegram failed: %v", err)
		return
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode >= 300 {
		log.Printf("[hub] alert telegram returned %d", resp.StatusCode)
		return
	}
	log.Printf("[hub] alert telegram sent")
}

func (h *Hub) sendEmail(ctx context.Context, text string) {
	if ctx.Err() != nil {
		return
	}
	from := h.smtpFrom
	if from == "" {
		from = h.smtpUser
	}
	if from == "" {
		from = "gbackup@localhost"
	}
	subject := "GBackup alert: incident update"
	if i := strings.Index(text, "\n"); i > 0 {
		// use first meaningful line for context in the subject
		subject = "GBackup alert: " + strings.TrimSpace(strings.TrimPrefix(text[i+1:], "\n"))
		if j := strings.Index(subject, "\n"); j > 0 {
			subject = subject[:j]
		}
		if len(subject) > 120 {
			subject = subject[:120]
		}
	}
	msg := "From: " + from + "\r\nTo: " + h.emailTo + "\r\nSubject: " + subject + "\r\n" +
		"MIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\n\r\n" + text
	var auth smtp.Auth
	if h.smtpUser != "" {
		auth = smtp.PlainAuth("", h.smtpUser, h.smtpPass, smtpHost(h.smtpAddr))
	}
	if err := smtpSendMail(h.smtpAddr, auth, from, []string{h.emailTo}, []byte(msg)); err != nil {
		log.Printf("[hub] alert email failed: %v", err)
		return
	}
	log.Printf("[hub] alert email sent to %s", h.emailTo)
}

func smtpHost(addr string) string {
	if i := strings.LastIndex(addr, ":"); i > 0 {
		return addr[:i]
	}
	return addr
}
