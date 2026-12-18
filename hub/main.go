package main

import (
	"context"
	"crypto/tls"
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/gbackup/gbackup/proto"
)

type Hub struct {
	store   *Store
	keys    *Keyring
	alerts  AlertConfig
	hubURL  string
	pollSec int
	// fastPoll tracks servers whose detail page is open in a dashboard: the
	// agent is asked to sync every 3 s while the window is active so state
	// changes (new destinations, tasks, runs) appear immediately.
	fastMu   sync.Mutex
	fastPoll map[string]time.Time
	// commandTTL is how long a command may wait to be confirmed or delivered.
	commandTTL time.Duration
	// destructiveTTL is how long a confirmed destructive command may wait to
	// be delivered to the agent before it expires.
	destructiveTTL  time.Duration
	version         string
	trustedNets     []*net.IPNet
	trustedOrigins  []string
	limiter         *loginRateLimiter
	webhookURL      string
	telegramToken   string
	telegramChat    string
	telegramBase    string
	emailTo         string
	smtpAddr        string
	smtpUser        string
	smtpPass        string
	smtpFrom        string
	dashboardOrigin string
	alertSeen       map[string]Alert
	alertLastSent   map[string]time.Time
	alertRepeat     time.Duration
	// One-command onboarding: base URL for install.sh (GBACKUP_INSTALL_BASE,
	// defaults to hubURL), install-token lifetime and agent binary path.
	installBaseURL  string
	installTTL      time.Duration
	agentBinaryPath string
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return fallback
}

func envDur(key string, fallback time.Duration) time.Duration {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
	}
	return fallback
}

func main() {
	dbURL := envOr("DATABASE_URL", "postgres://postgres@127.0.0.1:55432/gbackup?sslmode=disable")
	addr := envOr("GBACKUP_HUB_ADDR", ":8443")
	tlsDir := envOr("GBACKUP_TLS_DIR", "")

	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		log.Fatalf("db: %v", err)
	}
	defer pool.Close()
	if err := pool.Ping(ctx); err != nil {
		log.Fatalf("db ping: %v", err)
	}
	if err := runMigrations(ctx, pool); err != nil {
		log.Fatalf("migrations: %v", err)
	}
	store := NewStore(pool)
	keys, err := LoadOrCreateKeyring(ctx, store, tlsDir)
	if err != nil {
		log.Fatalf("keyring: %v", err)
	}
	// Export the hub CA certificate for co-located proxies (the Docker
	// dashboard container verifies the hub with it via NODE_EXTRA_CA_CERTS).
	if certPath := strings.TrimSpace(os.Getenv("GBACKUP_CA_CERT_FILE")); certPath != "" {
		if err := os.MkdirAll(filepath.Dir(certPath), 0o755); err != nil {
			log.Fatalf("ca export: %v", err)
		}
		if err := os.WriteFile(certPath, keys.CACertPEM, 0o644); err != nil {
			log.Fatalf("ca export: %v", err)
		}
		log.Printf("[hub] wrote CA certificate to %s", certPath)
	}

	alerts := defaultAlertConfig()
	alerts.HeartbeatAfter = envDur("GBACKUP_HEARTBEAT_AFTER", alerts.HeartbeatAfter)
	alerts.BackupFreshAfter = envDur("GBACKUP_BACKUP_FRESH_AFTER", alerts.BackupFreshAfter)
	alerts.FailedWindow = envDur("GBACKUP_FAILED_ALERT_WINDOW", alerts.FailedWindow)
	alerts.MissedGrace = envDur("GBACKUP_MISSED_SCHEDULE_GRACE", alerts.MissedGrace)

	publicURL := envOr("GBACKUP_HUB_PUBLIC_URL", "https://127.0.0.1:8443")
	names, err := hubNames(publicURL, os.Getenv("GBACKUP_HUB_SANS"))
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	if err := keys.EnsureHubCert(ctx, store, names); err != nil {
		log.Fatalf("hub certificate: %v", err)
	}

	hub := &Hub{
		store:           store,
		keys:            keys,
		alerts:          alerts,
		hubURL:          publicURL,
		pollSec:         max(envInt("GBACKUP_POLL_SECONDS", 60), 10),
		fastPoll:        map[string]time.Time{},
		version:         "1.1.0",
		trustedNets:     parseTrustedProxies(os.Getenv("GBACKUP_TRUSTED_PROXIES")),
		trustedOrigins:  commaList(os.Getenv("GBACKUP_DASHBOARD_ORIGIN")),
		limiter:         newLoginRateLimiter(),
		webhookURL:      strings.TrimSpace(os.Getenv("GBACKUP_ALERT_WEBHOOK_URL")),
		telegramToken:   strings.TrimSpace(os.Getenv("GBACKUP_ALERT_TELEGRAM_BOT_TOKEN")),
		telegramChat:    strings.TrimSpace(os.Getenv("GBACKUP_ALERT_TELEGRAM_CHAT_ID")),
		telegramBase:    strings.TrimSpace(os.Getenv("GBACKUP_ALERT_TELEGRAM_API_BASE")),
		emailTo:         strings.TrimSpace(os.Getenv("GBACKUP_ALERT_EMAIL_TO")),
		smtpAddr:        strings.TrimSpace(os.Getenv("GBACKUP_ALERT_SMTP_ADDR")),
		smtpUser:        strings.TrimSpace(os.Getenv("GBACKUP_ALERT_SMTP_USER")),
		smtpPass:        os.Getenv("GBACKUP_ALERT_SMTP_PASS"),
		smtpFrom:        strings.TrimSpace(os.Getenv("GBACKUP_ALERT_SMTP_FROM")),
		dashboardOrigin: strings.TrimSpace(os.Getenv("GBACKUP_DASHBOARD_ORIGIN")),
		alertSeen:       map[string]Alert{},
		alertLastSent:   map[string]time.Time{},
		alertRepeat:     envDur("GBACKUP_ALERT_REPEAT_AFTER", 30*time.Minute),

		installBaseURL:  strings.TrimSpace(os.Getenv("GBACKUP_INSTALL_BASE")),
		agentBinaryPath: strings.TrimSpace(os.Getenv("GBACKUP_AGENT_BINARY")),
	}
	hub.commandTTL = envDur("GBACKUP_COMMAND_TTL", 24*time.Hour)
	hub.destructiveTTL = envDur("GBACKUP_DESTRUCTIVE_COMMAND_TTL", 5*time.Minute)
	hub.installTTL = envDur("GBACKUP_INSTALL_TOKEN_TTL", time.Hour)
	if err := hub.ensureBootstrapAdmin(ctx, envOr("GBACKUP_ADMIN_USER", "admin"), os.Getenv("GBACKUP_ADMIN_PASSWORD")); err != nil {
		log.Fatalf("auth: %v", err)
	}

	tlsCfg, err := keys.ServerTLSConfig()
	if err != nil {
		log.Fatalf("tls: %v", err)
	}
	// Agents present a client cert; the browser dashboard does not.
	tlsCfg.ClientAuth = tls.VerifyClientCertIfGiven
	// Advertise HTTP/1.1 only for simplicity of the HTMX app.
	tlsCfg.NextProtos = []string{"http/1.1"}

	mux := http.NewServeMux()
	hub.routes(mux)
	hub.apiRoutes(mux)

	handler, err := adminAuth(envOr("GBACKUP_ADMIN_USER", "admin"), os.Getenv("GBACKUP_ADMIN_PASSWORD"), mux)
	if err != nil {
		log.Fatalf("auth: %v", err)
	}

	srv := &http.Server{
		Addr:              addr,
		Handler:           http.MaxBytesHandler(hub.apiAuth(handler), 16<<20),
		TLSConfig:         tlsCfg,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      90 * time.Second,
		IdleTimeout:       120 * time.Second,
	}
	go func() {
		log.Printf("[hub] listening on https://%s (poll=%ds, heartbeatAfter=%s)", addr, hub.pollSec, alerts.HeartbeatAfter)
		if err := srv.ListenAndServeTLS("", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("listen: %v", err)
		}
	}()

	// Background reconcile loop: recompute drift and evaluate alerts.
	startMonitoring(ctx, pool)
	startIncidentLoop(ctx, pool, hub.alerts.HeartbeatAfter, envDur("GBACKUP_STUCK_TASK_AFTER", 30*time.Minute), parseProbePort(os.Getenv("GBACKUP_OFFLINE_PROBE_PORT")))
	go hub.reconcileLoop(ctx)

	<-ctx.Done()
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdownCtx)
	log.Println("[hub] stopped")
}

func (h *Hub) routes(mux *http.ServeMux) {
	// Agent protocol.
	mux.HandleFunc("POST /agent/v1/sync", h.handleAgentSync)
	mux.HandleFunc("POST /agent/v1/commands/{id}/result", withID(h.handleAgentCommandResult))
	mux.HandleFunc("POST /agent/v1/enroll", h.handleAgentEnroll)
	mux.HandleFunc("POST /agent/v1/install-report", h.handleAgentInstallReport)
	mux.HandleFunc("POST /agent/v1/cert/rotate", h.handleAgentCertRotate)
	mux.HandleFunc("POST /agent/v1/metrics", h.handleAgentMetrics)
	mux.HandleFunc("POST /agent/v1/downloads/{id}", withID(h.handleAgentDownloadUpload))

	// One-command onboarding: installer script and agent binary (public; the
	// one-time token gates enrollment, not the download).
	mux.HandleFunc("GET /install.sh", h.handleInstallScript)
	mux.HandleFunc("GET /install/agent", h.handleInstallAgent)
	mux.HandleFunc("GET /install/agent.sha256", h.handleInstallAgentChecksum)

	// Health and metrics (Basic auth for /metrics is enforced in adminAuth).
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"ok": true, "time": time.Now().UTC()})
	})
	mux.HandleFunc("GET /metrics", h.handleMetrics)
}

func (h *Hub) reconcileLoop(ctx context.Context) {
	t := time.NewTicker(30 * time.Second)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			for _, s := range mustServers(ctx, h) {
				_ = h.store.RecomputeDrift(ctx, s.ID)
			}
			// Drop commands that were never confirmed or delivered in time, so a
			// server returning after days does not run stale instructions.
			_, _ = h.store.pool.Exec(ctx, `
				UPDATE commands SET status='failed', error=CASE
					WHEN status='awaiting_confirm' THEN 'expired before it could be confirmed'
					WHEN confirmed_at IS NOT NULL THEN 'expired after confirmation'
					ELSE 'expired before it could be delivered' END, finished_at=now()
				WHERE (status='awaiting_confirm' AND created_at < now() - make_interval(secs => $1))
				   OR (status='pending' AND type = ANY($2::text[]) AND COALESCE(confirmed_at, created_at) < now() - make_interval(secs => $3))
				   OR (status='pending' AND NOT (type = ANY($2::text[])) AND created_at < now() - make_interval(secs => $1))`,
				h.commandTTL.Seconds(), proto.DestructiveCommandTypes(), h.destructiveTTL.Seconds())
			// Expire commands dispatched longer than 30 minutes without result.
			_, _ = h.store.pool.Exec(ctx, `
				UPDATE commands SET status='failed', error='agent did not report a result within 30 minutes', finished_at=now()
				WHERE status='dispatched' AND dispatched_at < now() - interval '30 minutes'`)
			// Drop expired sessions so the table does not grow without bound.
			_, _ = h.store.pool.Exec(ctx, `DELETE FROM sessions WHERE expires_at < now() OR idle_expires_at < now()`)
			// Deliver newly appearing alerts to the configured webhook.
			h.notifyAlerts(ctx)
		}
	}
}

// alertKey identifies an active alert for webhook de-duplication. Alerts that
// carry a Since timestamp (incident time) are keyed by it so the changing
// "N ago" wording in the message does not re-notify on every tick.
func alertKey(a Alert) string {
	// Monitoring threshold alerts slide with time: key without Since so one
	// problem is notified once when it starts (and once when it resolves),
	// not once per sample.
	if strings.HasPrefix(a.Kind, "monitor_") {
		return a.ServerID + "|" + a.Kind
	}
	if a.Since != "" {
		return a.ServerID + "|" + a.Kind + "|" + a.Since
	}
	return a.ServerID + "|" + a.Kind + "|" + a.Message
}

// notifyAlerts POSTs alerts that newly appeared since the last check, alerts
// that resolved since then, and repeats unacknowledged critical (level=error)
// alerts every alertRepeat (default 30 minutes) until acknowledged.
func (h *Hub) notifyAlerts(ctx context.Context) {
	if !h.notifyEnabled() {
		return
	}
	alerts, err := h.store.ComputeAlerts(ctx, h.alerts)
	if err != nil {
		log.Printf("[hub] alerts: %v", err)
		return
	}
	if h.alertLastSent == nil {
		h.alertLastSent = map[string]time.Time{}
	}
	// Acknowledged open incidents do not repeat.
	acked := map[string]bool{}
	if rows, err := h.store.pool.Query(ctx, `SELECT server_id::text, kind, service FROM incidents WHERE ended_at IS NULL AND acknowledged_at IS NOT NULL`); err == nil {
		for rows.Next() {
			var sid, kind, svc string
			if rows.Scan(&sid, &kind, &svc) == nil {
				k := "incident:" + kind
				if svc != "" {
					k += ":" + svc
				}
				acked[sid+"|"+k] = true
			}
		}
		rows.Close()
	}
	now := time.Now()
	active := make(map[string]Alert, len(alerts))
	var fresh, repeated []Alert
	for _, a := range alerts {
		k := alertKey(a)
		active[k] = a
		if _, seen := h.alertSeen[k]; !seen {
			fresh = append(fresh, a)
			h.alertLastSent[k] = now
		} else if a.Level == "error" && h.alertRepeat > 0 && !acked[a.ServerID+"|"+a.Kind] {
			if last, ok := h.alertLastSent[k]; !ok || now.Sub(last) >= h.alertRepeat {
				repeated = append(repeated, a)
				h.alertLastSent[k] = now
			}
		}
	}
	var resolved []Alert
	for k, a := range h.alertSeen {
		if _, ok := active[k]; !ok {
			resolved = append(resolved, a)
		}
	}
	for k := range h.alertLastSent {
		if _, ok := active[k]; !ok {
			delete(h.alertLastSent, k)
		}
	}
	h.alertSeen = active
	if len(fresh) == 0 && len(resolved) == 0 && len(repeated) == 0 {
		return
	}
	sentAt := time.Now().UTC()
	if h.webhookURL != "" {
		h.sendWebhook(ctx, fresh, repeated, resolved, sentAt)
	}
	text := h.formatAlertText(fresh, repeated, resolved, sentAt)
	if h.telegramToken != "" && h.telegramChat != "" {
		h.sendTelegram(ctx, text)
	}
	if h.smtpAddr != "" && h.emailTo != "" {
		h.sendEmail(ctx, text)
	}
}

// parseProbePort reads GBACKUP_OFFLINE_PROBE_PORT: default 22, 0 disables the
// TCP reachability probe (agents are then reported as agent_offline, not
// server_down), invalid values fall back to 22.
func parseProbePort(v string) int {
	v = strings.TrimSpace(v)
	if v == "" {
		return 22
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 || n > 65535 {
		return 22
	}
	return n
}
