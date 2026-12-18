package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
)

const (
	sessionCookieName = "__Host-gbackup_session"
	sessionIdle       = 30 * time.Minute
	sessionAbsolute   = 12 * time.Hour
)

type User struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Role     string `json:"role"`
}

func validRole(role string) bool {
	return role == "viewer" || role == "operator" || role == "admin"
}

// ensureBootstrapAdmin creates the initial admin account from
// GBACKUP_ADMIN_USER/GBACKUP_ADMIN_PASSWORD when no user exists yet.
func (h *Hub) ensureBootstrapAdmin(ctx context.Context, username, password string) error {
	var count int
	if err := h.store.pool.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&count); err != nil {
		return err
	}
	if count > 0 {
		return nil
	}
	if len(password) < minAdminPassword {
		return errors.New("GBACKUP_ADMIN_PASSWORD must be set (at least 12 characters)")
	}
	if username == "" {
		username = "admin"
	}
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	_, err = h.store.pool.Exec(ctx,
		`INSERT INTO users(username, password_hash, role) VALUES ($1,$2,'admin')`, username, hash)
	return err
}

func (h *Hub) findUserByUsername(ctx context.Context, username string) (id, passwordHash, role string, err error) {
	err = h.store.pool.QueryRow(ctx,
		`SELECT id::text, password_hash, role FROM users WHERE username=$1`, username).Scan(&id, &passwordHash, &role)
	return
}

func randomSessionToken() (string, string) {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	tok := base64.RawURLEncoding.EncodeToString(b)
	sum := sha256.Sum256([]byte(tok))
	return tok, hex.EncodeToString(sum[:])
}

func hashSessionToken(tok string) string {
	sum := sha256.Sum256([]byte(tok))
	return hex.EncodeToString(sum[:])
}

func (h *Hub) createSession(ctx context.Context, userID, ip, userAgent string) (string, error) {
	tok, hash := randomSessionToken()
	now := time.Now().UTC()
	_, err := h.store.pool.Exec(ctx, `
		INSERT INTO sessions(user_id, token_hash, created_at, last_seen_at, idle_expires_at, expires_at, ip, user_agent)
		VALUES ($1,$2,$3,$3,$4,$5,$6,$7)`,
		userID, hash, now, now.Add(sessionIdle), now.Add(sessionAbsolute), ip, truncate(userAgent, 300))
	if err != nil {
		return "", err
	}
	return tok, nil
}

func (h *Hub) touchSession(ctx context.Context, sessionID string) {
	now := time.Now().UTC()
	_, _ = h.store.pool.Exec(ctx, `
		UPDATE sessions SET last_seen_at=$2, idle_expires_at=$3
		WHERE id=$1 AND expires_at > $2
		  AND idle_expires_at < $2 + interval '29 minutes'`, sessionID, now, now.Add(sessionIdle))
}

func (h *Hub) deleteSessionByToken(ctx context.Context, tok string) {
	_, _ = h.store.pool.Exec(ctx, `DELETE FROM sessions WHERE token_hash=$1`, hashSessionToken(tok))
}

func (h *Hub) deleteUserSessions(ctx context.Context, userID, exceptSessionID string) {
	if exceptSessionID != "" {
		_, _ = h.store.pool.Exec(ctx, `DELETE FROM sessions WHERE user_id=$1 AND id::text <> $2`, userID, exceptSessionID)
		return
	}
	_, _ = h.store.pool.Exec(ctx, `DELETE FROM sessions WHERE user_id=$1`, userID)
}

// userFromRequest authenticates the request using the session cookie and
// returns the user and session id.
func (h *Hub) userFromRequest(r *http.Request) (*User, string, bool) {
	c, err := r.Cookie(sessionCookieName)
	if err != nil || c.Value == "" {
		return nil, "", false
	}
	hash := hashSessionToken(c.Value)
	var u User
	var sessionID string
	now := time.Now().UTC()
	err = h.store.pool.QueryRow(r.Context(), `
		SELECT s.id::text, u.id::text, u.username, u.role
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash=$1 AND s.expires_at > $2 AND s.idle_expires_at > $2`, hash, now).
		Scan(&sessionID, &u.ID, &u.Username, &u.Role)
	if err != nil {
		return nil, "", false
	}
	h.touchSession(r.Context(), sessionID)
	return &u, sessionID, true
}

func setSessionCookie(w http.ResponseWriter, tok string) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookieName, Value: tok, Path: "/",
		HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode,
		MaxAge: int(sessionAbsolute.Seconds()),
	})
}

func clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookieName, Value: "", Path: "/",
		HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode, MaxAge: -1,
	})
}

// loginRateLimiter is a small in-memory sliding window limiter. Callers check
// two keys: one per client IP (independent of username, so spraying random
// usernames from one IP does not bypass the limit) and one per username
// (independent of IP, so distributed guessing against one account is bounded).
type loginRateLimiter struct {
	mu        sync.Mutex
	attempts  map[string][]time.Time
	lastPrune time.Time
}

func newLoginRateLimiter() *loginRateLimiter {
	return &loginRateLimiter{attempts: map[string][]time.Time{}}
}

const (
	loginWindow            = 10 * time.Minute
	loginMaxFailed         = 10 // per username within loginWindow
	loginMaxFailedPerIP    = 20 // per client IP within loginWindow, all usernames
	loginLimiterPruneEvery = time.Minute
)

func (l *loginRateLimiter) allowed(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pruneLocked(now)
	limit := loginMaxFailed
	if strings.HasPrefix(key, "ip:") {
		limit = loginMaxFailedPerIP
	}
	return len(l.recentLocked(key, now)) < limit
}

func (l *loginRateLimiter) fail(key string, now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.pruneLocked(now)
	l.attempts[key] = append(l.recentLocked(key, now), now)
}

func (l *loginRateLimiter) reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.attempts, key)
}

func (l *loginRateLimiter) recentLocked(key string, now time.Time) []time.Time {
	var recent []time.Time
	for _, t := range l.attempts[key] {
		if now.Sub(t) < loginWindow {
			recent = append(recent, t)
		}
	}
	if len(recent) == 0 {
		delete(l.attempts, key)
	} else {
		l.attempts[key] = recent
	}
	return recent
}

// pruneLocked drops keys whose failures have all aged out, so an attacker
// cycling usernames cannot grow the map without bound. It runs at most once per
// loginLimiterPruneEvery.
func (l *loginRateLimiter) pruneLocked(now time.Time) {
	if now.Sub(l.lastPrune) < loginLimiterPruneEvery {
		return
	}
	l.lastPrune = now
	for k := range l.attempts {
		if len(l.recentLocked(k, now)) == 0 {
			delete(l.attempts, k)
		}
	}
}

// clientIP returns the remote address, trusting X-Forwarded-For only when the
// peer is in GBACKUP_TRUSTED_PROXIES (comma separated CIDRs/IPs).
func (h *Hub) clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	peer := net.ParseIP(host)
	if peer != nil && h.trustedProxy(peer) {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			first := strings.TrimSpace(strings.Split(xff, ",")[0])
			if ip := net.ParseIP(first); ip != nil {
				return ip.String()
			}
		}
	}
	return host
}

func (h *Hub) trustedProxy(ip net.IP) bool {
	for _, n := range h.trustedNets {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

func (h *Hub) currentUser(ctx context.Context, id string) (*User, error) {
	var u User
	err := h.store.pool.QueryRow(ctx, `SELECT id::text, username, role FROM users WHERE id=$1`, id).Scan(&u.ID, &u.Username, &u.Role)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errNotFound
	}
	return &u, err
}

// parseTrustedProxies parses a comma-separated list of CIDRs/IPs.
func parseTrustedProxies(s string) []*net.IPNet {
	var out []*net.IPNet
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		if !strings.Contains(part, "/") {
			if ip := net.ParseIP(part); ip != nil {
				if ip.To4() != nil {
					part += "/32"
				} else {
					part += "/128"
				}
			}
		}
		if _, n, err := net.ParseCIDR(part); err == nil {
			out = append(out, n)
		}
	}
	return out
}
func roleCanWrite(role string) bool { return role == "operator" || role == "admin" }

func roleCanAdmin(role string) bool { return role == "admin" }

// operatorAllowedCommands are the only command types an operator may queue.
var operatorAllowedCommands = map[string]bool{
	"backup_now":    true,
	"run_job":       true,
	"restore_check": true,
	"collect_state": true,
	"service_logs":  true,
}

// sameOriginAllowed mirrors net/http.CrossOriginProtection but also trusts
// explicitly configured dashboard origins (GBACKUP_DASHBOARD_ORIGIN) even when
// the browser reports Sec-Fetch-Site: same-site or cross-site. That is needed
// when the Next.js dashboard runs on another origin and proxies to the hub.
func (h *Hub) sameOriginAllowed(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return true
	}
	origin := r.Header.Get("Origin")
	if origin != "" {
		for _, trusted := range h.trustedOrigins {
			if strings.EqualFold(strings.TrimRight(trusted, "/"), strings.TrimRight(origin, "/")) {
				return true
			}
		}
		if u, err := url.Parse(origin); err == nil && u.Host == r.Host {
			return true
		}
		return false
	}
	switch r.Header.Get("Sec-Fetch-Site") {
	case "", "same-origin", "none":
		return true
	}
	return false
}
