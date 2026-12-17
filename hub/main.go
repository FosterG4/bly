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
	"syscall"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

type Hub struct {
	store   *Store
	keys    *Keyring
	alerts  AlertConfig
	hubURL  string
	pollSec int
	// commandTTL is how long a command may wait to be confirmed or delivered.
	commandTTL time.Duration
	version        string
	trustedNets    []*net.IPNet
	trustedOrigins []string
	limiter        *loginRateLimiter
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

	publicURL := envOr("GBACKUP_HUB_PUBLIC_URL", "https://127.0.0.1:8443")
	names, err := hubNames(publicURL, os.Getenv("GBACKUP_HUB_SANS"))
	if err != nil {
		log.Fatalf("config: %v", err)
	}
	if err := keys.EnsureHubCert(ctx, store, names); err != nil {
		log.Fatalf("hub certificate: %v", err)
	}

	hub := &Hub{
		store:   store,
		keys:    keys,
		alerts:  alerts,
		hubURL:  publicURL,
		pollSec: max(envInt("GBACKUP_POLL_SECONDS", 60), 10),
		version:        "1.1.0",
		trustedNets:    parseTrustedProxies(os.Getenv("GBACKUP_TRUSTED_PROXIES")),
		trustedOrigins: commaList(os.Getenv("GBACKUP_DASHBOARD_ORIGIN")),
		limiter:        newLoginRateLimiter(),
	}
	hub.commandTTL = envDur("GBACKUP_COMMAND_TTL", 24*time.Hour)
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
				UPDATE commands SET status='failed', error='expired before it could be delivered', finished_at=now()
				WHERE status IN ('pending','awaiting_confirm') AND created_at < now() - make_interval(secs => $1)`, h.commandTTL.Seconds())
			// Expire commands dispatched longer than 30 minutes without result.
			_, _ = h.store.pool.Exec(ctx, `
				UPDATE commands SET status='failed', error='agent did not report a result within 30 minutes', finished_at=now()
				WHERE status='dispatched' AND dispatched_at < now() - interval '30 minutes'`)
			// Drop expired sessions so the table does not grow without bound.
			_, _ = h.store.pool.Exec(ctx, `DELETE FROM sessions WHERE expires_at < now() OR idle_expires_at < now()`)
		}
	}
}
