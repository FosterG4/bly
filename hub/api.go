package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gbackup/gbackup/proto"
	"github.com/jackc/pgx/v5"
)

const apiBodyLimit = 1 << 20

func writeAPIJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
}

func writeAPIError(w http.ResponseWriter, err error) {
	ae := asAPIError(err)
	if ae.Status >= 500 {
		log.Printf("[api] internal error: %v", err)
	}
	writeAPIJSON(w, ae.Status, map[string]any{"error": ae})
}

func decodeAPIBody(r *http.Request, v any) error {
	defer r.Body.Close()
	body, err := io.ReadAll(io.LimitReader(r.Body, apiBodyLimit+1))
	if err != nil {
		return errBadRequest("validation", "cannot read request body")
	}
	if len(body) > apiBodyLimit {
		return &apiError{Status: 413, Code: "too_large", Message: "request body too large"}
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		return nil
	}
	if err := json.Unmarshal(body, v); err != nil {
		return errBadRequest("validation", "invalid JSON body")
	}
	return nil
}

func securityHeaders(w http.ResponseWriter) {
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
}

// apiAuth wraps /api/v1 handlers: login is public; everything else requires a
// valid session cookie.
func (h *Hub) apiAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/v1/") {
			next.ServeHTTP(w, r)
			return
		}
		securityHeaders(w)
		if !h.sameOriginAllowed(r) {
			writeAPIJSON(w, http.StatusForbidden, map[string]any{
				"error": apiError{Code: "forbidden", Message: "cross-origin request refused"},
			})
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, apiBodyLimit)
		if r.URL.Path == "/api/v1/auth/login" {
			next.ServeHTTP(w, r)
			return
		}
		u, sid, ok := h.userFromRequest(r)
		if !ok {
			writeAPIJSON(w, http.StatusUnauthorized, map[string]any{
				"error": apiError{Code: "unauthorized", Message: "authentication required"},
			})
			return
		}
		ctx := context.WithValue(r.Context(), actorKey, u.Username)
		ctx = context.WithValue(ctx, userKey, u)
		ctx = context.WithValue(ctx, sessionKey, sid)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

type ctxKeyT int

const (
	userKey    ctxKeyT = 1
	sessionKey ctxKeyT = 2
)

func requestUser(r *http.Request) *User {
	u, _ := r.Context().Value(userKey).(*User)
	return u
}

func (h *Hub) apiRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/auth/login", h.apiLogin)
	mux.HandleFunc("POST /api/v1/auth/logout", h.apiLogout)
	mux.HandleFunc("GET /api/v1/auth/me", h.apiMe)

	mux.HandleFunc("GET /api/v1/overview", h.apiOverview)
	mux.HandleFunc("GET /api/v1/alerts", h.apiAlerts)
	mux.HandleFunc("GET /api/v1/stats/runs", h.apiStatsRuns)

	mux.HandleFunc("GET /api/v1/clients", h.apiListClients)
	mux.HandleFunc("POST /api/v1/clients", h.apiCreateClient)
	mux.HandleFunc("PATCH /api/v1/clients/{id}", withAPIID(h.apiUpdateClient))
	mux.HandleFunc("DELETE /api/v1/clients/{id}", withAPIID(h.apiDeleteClient))

	mux.HandleFunc("GET /api/v1/groups", h.apiListGroups)
	mux.HandleFunc("POST /api/v1/groups", h.apiCreateGroup)
	mux.HandleFunc("DELETE /api/v1/groups/{id}", withAPIID(h.apiDeleteGroup))

	mux.HandleFunc("GET /api/v1/servers", h.apiListServers)
	mux.HandleFunc("POST /api/v1/servers", h.apiCreateServer)
	mux.HandleFunc("GET /api/v1/servers/{id}", withAPIID(h.apiGetServer))
	mux.HandleFunc("PATCH /api/v1/servers/{id}", withAPIID(h.apiUpdateServer))
	mux.HandleFunc("DELETE /api/v1/servers/{id}", withAPIID(h.apiDeleteServer))
	mux.HandleFunc("POST /api/v1/servers/{id}/bundle", withAPIID(h.apiIssueBundle))
	mux.HandleFunc("POST /api/v1/servers/{id}/install-token", withAPIID(h.apiIssueInstallToken))
	mux.HandleFunc("GET /api/v1/servers/{id}/metrics", withAPIID(h.apiServerMetrics))
	mux.HandleFunc("GET /api/v1/incidents", h.apiListIncidents)
	mux.HandleFunc("POST /api/v1/incidents/{id}/ack", withAPIID(h.apiAckIncident))
	mux.HandleFunc("POST /api/v1/incidents/{id}/notes", withAPIID(h.apiIncidentNotes))
	mux.HandleFunc("GET /api/v1/servers/{id}/services", withAPIID(h.apiServerServices))
	mux.HandleFunc("PUT /api/v1/servers/{id}/services/watch", withAPIID(h.apiPutServiceWatch))
	mux.HandleFunc("GET /api/v1/servers/{id}/alert-settings", withAPIID(h.apiGetAlertSettings))
	mux.HandleFunc("PUT /api/v1/servers/{id}/alert-settings", withAPIID(h.apiPutAlertSettings))
	mux.HandleFunc("GET /api/v1/alert-settings", h.apiGetGlobalAlertSettings)
	mux.HandleFunc("PUT /api/v1/alert-settings", h.apiPutGlobalAlertSettings)

	mux.HandleFunc("GET /api/v1/templates", h.apiListTemplates)
	mux.HandleFunc("POST /api/v1/templates", h.apiCreateTemplate)
	mux.HandleFunc("PATCH /api/v1/templates/{id}", withAPIID(h.apiUpdateTemplate))
	mux.HandleFunc("DELETE /api/v1/templates/{id}", withAPIID(h.apiDeleteTemplate))

	mux.HandleFunc("GET /api/v1/assignments", h.apiListAssignments)
	mux.HandleFunc("POST /api/v1/assignments", h.apiCreateAssignment)
	mux.HandleFunc("PATCH /api/v1/assignments/{id}", withAPIID(h.apiUpdateAssignment))
	mux.HandleFunc("DELETE /api/v1/assignments/{id}", withAPIID(h.apiDeleteAssignment))
	mux.HandleFunc("POST /api/v1/assignments/{id}/promote", withAPIID(h.apiPromoteAssignment))

	mux.HandleFunc("GET /api/v1/commands", h.apiListCommands)
	mux.HandleFunc("GET /api/v1/downloads/{id}", withAPIID(h.handleAPIDownload))
	mux.HandleFunc("POST /api/v1/servers/{id}/commands", withAPIID(h.apiCreateCommand))
	mux.HandleFunc("POST /api/v1/commands/{id}/confirm", withAPIID(h.apiConfirmCommand))
	mux.HandleFunc("POST /api/v1/commands/{id}/cancel", withAPIID(h.apiCancelCommand))

	mux.HandleFunc("GET /api/v1/runs", h.apiListRuns)
	mux.HandleFunc("GET /api/v1/drift", h.apiListDrift)
	mux.HandleFunc("POST /api/v1/drift/refresh", h.apiRefreshDrift)
	mux.HandleFunc("GET /api/v1/audit", h.apiListAudit)

	mux.HandleFunc("GET /api/v1/users", h.apiListUsers)
	mux.HandleFunc("POST /api/v1/users", h.apiCreateUser)
	mux.HandleFunc("PATCH /api/v1/users/{id}", withAPIID(h.apiUpdateUser))
	mux.HandleFunc("DELETE /api/v1/users/{id}", withAPIID(h.apiDeleteUser))
	mux.HandleFunc("POST /api/v1/users/{id}/password", withAPIID(h.apiChangeUserPassword))
	mux.HandleFunc("POST /api/v1/auth/password", h.apiChangeOwnPassword)
	mux.HandleFunc("GET /api/v1/auth/totp/status", h.apiTOTPStatus)
	mux.HandleFunc("POST /api/v1/auth/totp/setup", h.apiTOTPSetup)
	mux.HandleFunc("POST /api/v1/auth/totp/enable", h.apiTOTPEnable)
	mux.HandleFunc("POST /api/v1/auth/totp/disable", h.apiTOTPDisable)
}

// ---------- auth ----------

type loginRequest struct {
	Username     string `json:"username"`
	Password     string `json:"password"`
	TotpCode     string `json:"totp_code,omitempty"`
	RecoveryCode string `json:"recovery_code,omitempty"`
}

func (h *Hub) apiLogin(w http.ResponseWriter, r *http.Request) {
	var req loginRequest
	if err := decodeAPIBody(r, &req); err != nil {
		writeAPIError(w, err)
		return
	}
	ip := h.clientIP(r)
	username := strings.ToLower(strings.TrimSpace(req.Username))
	ipKey := "ip:" + ip
	userKey := "user:" + username
	now := time.Now()
	if !h.limiter.allowed(ipKey, now) || !h.limiter.allowed(userKey, now) {
		h.svcAudit(r.Context(), nil, "login_failed", "user", "", map[string]any{"username": req.Username, "ip": ip, "reason": "rate_limited"})
		writeAPIJSON(w, http.StatusTooManyRequests, map[string]any{
			"error": apiError{Code: "rate_limited", Message: "too many login attempts, try again later"},
		})
		return
	}
	id, hash, role, err := h.findUserByUsername(r.Context(), strings.TrimSpace(req.Username))
	passwordOK := verifyPasswordOrDummy(req.Password, hash, err == nil)
	if err != nil || !passwordOK {
		h.limiter.fail(ipKey, now)
		h.limiter.fail(userKey, now)
		h.svcAudit(r.Context(), nil, "login_failed", "user", "", map[string]any{"username": req.Username, "ip": ip})
		writeAPIJSON(w, http.StatusUnauthorized, map[string]any{
			"error": apiError{Code: "invalid_credentials", Message: "invalid username or password"},
		})
		return
	}
	// Two-factor for accounts that enabled TOTP (admins).
	usedRecovery := false
	var totpEnabled bool
	var sealedSecret string
	if qerr := h.store.pool.QueryRow(r.Context(), `SELECT totp_enabled, totp_secret FROM users WHERE id=$1`, id).Scan(&totpEnabled, &sealedSecret); qerr == nil && totpEnabled {
		if strings.TrimSpace(req.TotpCode) == "" && strings.TrimSpace(req.RecoveryCode) == "" {
			writeAPIJSON(w, http.StatusUnauthorized, map[string]any{
				"error":         apiError{Code: "totp_required", Message: "two-factor authentication code required"},
				"totp_required": true,
			})
			return
		}
		ok := false
		if rc := strings.TrimSpace(req.RecoveryCode); rc != "" {
			tag, rerr := h.store.pool.Exec(r.Context(), `UPDATE user_recovery_codes SET used_at=now() WHERE user_id=$1 AND code_hash=$2 AND used_at IS NULL`, id, hashRecoveryCode(rc))
			if rerr == nil && tag.RowsAffected() == 1 {
				ok = true
				usedRecovery = true
			}
		} else {
			secret := ""
			if len(h.store.kek) == 32 {
				if plain, _, oerr := openSecret(h.store.kek, "totp:"+id, sealedSecret); oerr == nil {
					secret = string(plain)
				}
			}
			ok = secret != "" && verifyTOTP(secret, req.TotpCode, time.Now())
		}
		if !ok {
			h.limiter.fail(ipKey, now)
			h.limiter.fail(userKey, now)
			h.svcAudit(r.Context(), nil, "login_failed", "user", "", map[string]any{"username": req.Username, "ip": ip, "reason": "totp"})
			writeAPIJSON(w, http.StatusUnauthorized, map[string]any{
				"error": apiError{Code: "invalid_totp", Message: "invalid two-factor or recovery code"},
			})
			return
		}
	}
	h.limiter.reset(userKey)
	tok, err := h.createSession(r.Context(), id, ip, r.UserAgent())
	if err != nil {
		writeAPIError(w, err)
		return
	}
	setSessionCookie(w, tok)
	u := &User{ID: id, Username: strings.TrimSpace(req.Username), Role: role}
	h.svcAudit(r.Context(), u, "login", "user", id, map[string]any{"ip": ip, "totp": totpEnabled, "recovery_code": usedRecovery})
	writeAPIJSON(w, 200, map[string]any{"user": u})
}

func (h *Hub) apiLogout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookieName); err == nil && c.Value != "" {
		h.deleteSessionByToken(r.Context(), c.Value)
	}
	if u := requestUser(r); u != nil {
		h.svcAudit(r.Context(), u, "logout", "user", u.ID, nil)
	}
	clearSessionCookie(w)
	writeAPIJSON(w, 200, map[string]any{"ok": true})
}

func (h *Hub) apiMe(w http.ResponseWriter, r *http.Request) {
	u := requestUser(r)
	writeAPIJSON(w, 200, map[string]any{
		"user":                     u,
		"hub_url":                  h.hubURL,
		"hub_version":              h.version,
		"protocol":                 proto.ProtocolVersion,
		"command_types":            proto.AllowedCommandTypes(),
		"operator_commands":        operatorAllowedCommandsList(),
		"session_idle_seconds":     int(sessionIdle.Seconds()),
		"session_absolute_seconds": int(sessionAbsolute.Seconds()),
	})
}

func operatorAllowedCommandsList() []string {
	out := make([]string, 0, len(operatorAllowedCommands))
	for _, t := range proto.AllowedCommandTypes() {
		if operatorAllowedCommands[t] {
			out = append(out, t)
		}
	}
	return out
}

func (h *Hub) apiChangeOwnPassword(w http.ResponseWriter, r *http.Request) {
	u := requestUser(r)
	var req struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if err := decodeAPIBody(r, &req); err != nil {
		writeAPIError(w, err)
		return
	}
	if len(req.NewPassword) < minAdminPassword {
		writeAPIError(w, errBadRequest("validation", "new password must be at least 12 characters"))
		return
	}
	_, hash, _, err := h.findUserByUsername(r.Context(), u.Username)
	if err != nil || !verifyPassword(req.CurrentPassword, hash) {
		writeAPIError(w, &apiError{Status: 401, Code: "invalid_credentials", Message: "current password is incorrect"})
		return
	}
	newHash, err := hashPassword(req.NewPassword)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	if _, err := h.store.pool.Exec(r.Context(), `UPDATE users SET password_hash=$2, updated_at=now() WHERE id=$1`, u.ID, newHash); err != nil {
		writeAPIError(w, err)
		return
	}
	// Revoke all other sessions on password change.
	sid, _ := r.Context().Value(sessionKey).(string)
	h.deleteUserSessions(r.Context(), u.ID, sid)
	h.svcAudit(r.Context(), u, "password_change", "user", u.ID, nil)
	writeAPIJSON(w, 200, map[string]any{"ok": true})
}

// ---------- overview, alerts, stats ----------

func (h *Hub) loadServersWithHeartbeat(ctx context.Context) ([]Server, error) {
	servers, err := h.store.ListServers(ctx, "")
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	for i := range servers {
		s := &servers[i]
		s.HeartbeatHealthy = s.LastSeenAt != nil && now.Sub(*s.LastSeenAt) < h.alerts.HeartbeatAfter
		if s.LastSeenAt != nil {
			s.HeartbeatAgeSec = int64(now.Sub(*s.LastSeenAt).Seconds())
		}
	}
	return servers, nil
}

func (h *Hub) apiAlerts(w http.ResponseWriter, r *http.Request) {
	alerts, err := h.store.ComputeAlerts(r.Context(), h.alerts)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	if alerts == nil {
		alerts = []Alert{}
	}
	writeAPIJSON(w, 200, map[string]any{"alerts": alerts})
}

func (h *Hub) apiOverview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	servers, err := h.loadServersWithHeartbeat(ctx)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	drift, _ := h.store.ListDrift(ctx)
	alerts, err := h.store.computeAlertsFrom(ctx, h.alerts, servers, drift)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	if alerts == nil {
		alerts = []Alert{}
	}
	var healthy, offline, diskLow int
	for _, s := range servers {
		if s.Status == "disabled" {
			continue
		}
		if s.HeartbeatHealthy {
			healthy++
		} else {
			offline++
		}
		for _, d := range s.Disk {
			total, _ := d["total_bytes"].(float64)
			free, _ := d["free_bytes"].(float64)
			if total > 0 && free/total*100 < h.alerts.DiskFreePercent {
				diskLow++
				break
			}
		}
	}
	var failed24h int
	_ = h.store.pool.QueryRow(ctx, `SELECT count(*) FROM runs WHERE lower(status) IN ('failed','error') AND created_at > now() - interval '24 hours'`).Scan(&failed24h)
	runs, _ := h.store.ListRuns(ctx, "", 10)
	if runs == nil {
		runs = []Run{}
	}
	if servers == nil {
		servers = []Server{}
	}
	writeAPIJSON(w, 200, map[string]any{
		"checked_at": time.Now().UTC(),
		"stats": map[string]any{
			"servers_total":   len(servers),
			"servers_healthy": healthy,
			"servers_offline": offline,
			"failed_runs_24h": failed24h,
			"drift_count":     len(drift),
			"disk_low_count":  diskLow,
		},
		"alerts":      alerts,
		"servers":     servers,
		"recent_runs": runs,
		"drift_count": len(drift),
	})
}

type runDay struct {
	Day     string `json:"day"`
	Success int    `json:"success"`
	Failed  int    `json:"failed"`
	Running int    `json:"running"`
	Other   int    `json:"other"`
	Total   int    `json:"total"`
}

func (h *Hub) apiStatsRuns(w http.ResponseWriter, r *http.Request) {
	days := 14
	if v := r.URL.Query().Get("days"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 1 && n <= 90 {
			days = n
		}
	}
	ctx := r.Context()
	rows, err := h.store.pool.Query(ctx, `
		WITH d AS (
			SELECT generate_series(current_date - ($1::int - 1), current_date, interval '1 day')::date AS day
		)
		SELECT to_char(d.day, 'YYYY-MM-DD'),
		       count(r.id) FILTER (WHERE lower(r.status) IN ('completed','success','ok','succeeded')) AS success,
		       count(r.id) FILTER (WHERE lower(r.status) IN ('failed','error')) AS failed,
		       count(r.id) FILTER (WHERE lower(r.status) IN ('running','triggered','dispatch')) AS running,
		       count(r.id) FILTER (WHERE r.id IS NOT NULL AND lower(r.status) NOT IN ('completed','success','ok','succeeded','failed','error','running','triggered','dispatch')) AS other
		FROM d LEFT JOIN runs r ON COALESCE(r.started_at, r.created_at)::date = d.day AND r.kind IN ('backup','backup_now')
		GROUP BY d.day ORDER BY d.day`, days)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	defer rows.Close()
	out := []runDay{}
	for rows.Next() {
		var d runDay
		if err := rows.Scan(&d.Day, &d.Success, &d.Failed, &d.Running, &d.Other); err != nil {
			writeAPIError(w, err)
			return
		}
		d.Total = d.Success + d.Failed + d.Running + d.Other
		out = append(out, d)
	}
	writeAPIJSON(w, 200, map[string]any{"days": days, "series": out})
}

// ---------- clients & groups ----------

func (h *Hub) apiListClients(w http.ResponseWriter, r *http.Request) {
	clients, err := h.store.ListClients(r.Context())
	if err != nil {
		writeAPIError(w, err)
		return
	}
	if clients == nil {
		clients = []Client{}
	}
	writeAPIJSON(w, 200, map[string]any{"clients": clients})
}

func (h *Hub) apiCreateClient(w http.ResponseWriter, r *http.Request) {
	u := requestUser(r)
	if !roleCanAdmin(u.Role) {
		writeAPIError(w, errForbidden("admin role required"))
		return
	}
	var req struct {
		Name  string `json:"name"`
		Notes string `json:"notes"`
	}
	if err := decodeAPIBody(r, &req); err != nil {
		writeAPIError(w, err)
		return
	}
	c, err := h.svcCreateClient(r.Context(), u, req.Name, req.Notes)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeAPIJSON(w, 201, map[string]any{"client": c})
}

func (h *Hub) apiUpdateClient(w http.ResponseWriter, r *http.Request) {
	u := requestUser(r)
	if !roleCanAdmin(u.Role) {
		writeAPIError(w, errForbidden("admin role required"))
		return
	}
	var req struct {
		Name  string `json:"name"`
		Notes string `json:"notes"`
	}
	if err := decodeAPIBody(r, &req); err != nil {
		writeAPIError(w, err)
		return
	}
	c, err := h.svcUpdateClient(r.Context(), u, r.PathValue("id"), req.Name, req.Notes)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeAPIJSON(w, 200, map[string]any{"client": c})
}

func (h *Hub) apiDeleteClient(w http.ResponseWriter, r *http.Request) {
	u := requestUser(r)
	if !roleCanAdmin(u.Role) {
		writeAPIError(w, errForbidden("admin role required"))
		return
	}
	if err := h.svcDeleteClient(r.Context(), u, r.PathValue("id")); err != nil {
		writeAPIError(w, err)
		return
	}
	writeAPIJSON(w, 200, map[string]any{"ok": true})
}

func (h *Hub) apiListGroups(w http.ResponseWriter, r *http.Request) {
	clientID := r.URL.Query().Get("client_id")
	groups, err := h.store.ListGroups(r.Context(), clientID)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	if groups == nil {
		groups = []Group{}
	}
	writeAPIJSON(w, 200, map[string]any{"groups": groups})
}

func (h *Hub) apiCreateGroup(w http.ResponseWriter, r *http.Request) {
	u := requestUser(r)
	if !roleCanAdmin(u.Role) {
		writeAPIError(w, errForbidden("admin role required"))
		return
	}
	var req struct {
		ClientID string `json:"client_id"`
		Name     string `json:"name"`
	}
	if err := decodeAPIBody(r, &req); err != nil {
		writeAPIError(w, err)
		return
	}
	g, err := h.svcCreateGroup(r.Context(), u, req.ClientID, req.Name)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeAPIJSON(w, 201, map[string]any{"group": g})
}

func (h *Hub) apiDeleteGroup(w http.ResponseWriter, r *http.Request) {
	u := requestUser(r)
	if !roleCanAdmin(u.Role) {
		writeAPIError(w, errForbidden("admin role required"))
		return
	}
	if err := h.svcDeleteGroup(r.Context(), u, r.PathValue("id")); err != nil {
		writeAPIError(w, err)
		return
	}
	writeAPIJSON(w, 200, map[string]any{"ok": true})
}

// ---------- servers ----------

func (h *Hub) apiListServers(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	servers, err := h.loadServersWithHeartbeat(ctx)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	q := r.URL.Query()
	clientID := q.Get("client_id")
	groupID := q.Get("group_id")
	status := q.Get("status")
	out := make([]Server, 0, len(servers))
	for _, s := range servers {
		if clientID != "" && s.ClientID != clientID {
			continue
		}
		if groupID != "" && s.GroupID != groupID {
			continue
		}
		if status != "" {
			if status == "disabled" && s.Status != "disabled" {
				continue
			}
			if status == "healthy" && (s.Status == "disabled" || !s.HeartbeatHealthy) {
				continue
			}
			if status == "offline" && (s.Status == "disabled" || s.HeartbeatHealthy) {
				continue
			}
		}
		out = append(out, s)
	}
	if out == nil {
		out = []Server{}
	}
	ids := make([]string, 0, len(out))
	for i := range out {
		ids = append(ids, out[i].ID)
	}
	summaries := h.loadMetricsSummaries(ctx, ids)
	for i := range out {
		if m, ok := summaries[out[i].ID]; ok {
			out[i].Metrics = m
		}
	}
	writeAPIJSON(w, 200, map[string]any{"servers": out})
}

func (h *Hub) apiGetServer(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := r.PathValue("id")
	srv, err := h.store.GetServer(ctx, id)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	// Dashboard is viewing this server: ask the agent to poll fast (3 s) so
	// state changes appear immediately.
	h.markFastPoll(id)
	now := time.Now().UTC()
	srv.HeartbeatHealthy = srv.LastSeenAt != nil && now.Sub(*srv.LastSeenAt) < h.alerts.HeartbeatAfter
	if srv.LastSeenAt != nil {
		srv.HeartbeatAgeSec = int64(now.Sub(*srv.LastSeenAt).Seconds())
	}
	desired, _ := h.store.EffectiveDesired(ctx, id)
	if desired == nil {
		desired = []DesiredTemplate{}
	}
	drift, _ := h.store.ListDrift(ctx)
	mine := []Drift{}
	for _, d := range drift {
		if d.ServerID == id {
			mine = append(mine, d)
		}
	}
	runs, _ := h.store.ListRuns(ctx, id, 100)
	if runs == nil {
		runs = []Run{}
	}
	cmds, _ := h.store.ListCommands(ctx, id, 100)
	if cmds == nil {
		cmds = []Command{}
	}
	ru := requestUser(r)
	hideOAuthOutputs(cmds, ru != nil && roleCanAdmin(ru.Role))
	writeAPIJSON(w, 200, map[string]any{
		"server":   srv,
		"desired":  desired,
		"drift":    mine,
		"runs":     runs,
		"commands": cmds,
	})
}

func (h *Hub) apiCreateServer(w http.ResponseWriter, r *http.Request) {
	u := requestUser(r)
	if !roleCanAdmin(u.Role) {
		writeAPIError(w, errForbidden("admin role required"))
		return
	}
	var in ServerInput
	if err := decodeAPIBody(r, &in); err != nil {
		writeAPIError(w, err)
		return
	}
	srv, err := h.svcCreateServer(r.Context(), u, in)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	info, err := h.svcIssueInstallToken(r.Context(), u, srv.ID)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeAPIJSON(w, 201, map[string]any{"server": srv, "install": info})
}

// apiIssueInstallToken creates a new one-time install command for a server,
// invalidating any unused previous token.
func (h *Hub) apiIssueInstallToken(w http.ResponseWriter, r *http.Request) {
	u := requestUser(r)
	if !roleCanAdmin(u.Role) {
		writeAPIError(w, errForbidden("admin role required"))
		return
	}
	info, err := h.svcIssueInstallToken(r.Context(), u, r.PathValue("id"))
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeAPIJSON(w, http.StatusOK, map[string]any{"install": info})
}

func (h *Hub) apiUpdateServer(w http.ResponseWriter, r *http.Request) {
	u := requestUser(r)
	if !roleCanAdmin(u.Role) {
		writeAPIError(w, errForbidden("admin role required"))
		return
	}
	var p ServerPatch
	if err := decodeAPIBody(r, &p); err != nil {
		writeAPIError(w, err)
		return
	}
	srv, err := h.svcUpdateServer(r.Context(), u, r.PathValue("id"), p)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeAPIJSON(w, 200, map[string]any{"server": srv})
}

func (h *Hub) apiDeleteServer(w http.ResponseWriter, r *http.Request) {
	u := requestUser(r)
	if !roleCanAdmin(u.Role) {
		writeAPIError(w, errForbidden("admin role required"))
		return
	}
	if err := h.svcDeleteServer(r.Context(), u, r.PathValue("id")); err != nil {
		writeAPIError(w, err)
		return
	}
	writeAPIJSON(w, 200, map[string]any{"ok": true})
}

func (h *Hub) apiIssueBundle(w http.ResponseWriter, r *http.Request) {
	u := requestUser(r)
	if !roleCanAdmin(u.Role) {
		writeAPIError(w, errForbidden("admin role required"))
		return
	}
	var req struct {
		HubURL string `json:"hub_url"`
	}
	if err := decodeAPIBody(r, &req); err != nil {
		writeAPIError(w, err)
		return
	}
	bundle, err := h.svcIssueBundle(r.Context(), u, r.PathValue("id"), req.HubURL)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	w.Header().Set("Content-Disposition", `attachment; filename="agent-bundle.json"`)
	w.Header().Set("Cache-Control", "no-store")
	writeAPIJSON(w, 200, bundle)
}

// ---------- templates ----------

func (h *Hub) apiListTemplates(w http.ResponseWriter, r *http.Request) {
	templates, err := h.store.ListTemplates(r.Context(), r.URL.Query().Get("client_id"))
	if err != nil {
		writeAPIError(w, err)
		return
	}
	if templates == nil {
		templates = []Template{}
	}
	writeAPIJSON(w, 200, map[string]any{"templates": templates})
}

func (h *Hub) apiCreateTemplate(w http.ResponseWriter, r *http.Request) {
	u := requestUser(r)
	if !roleCanAdmin(u.Role) {
		writeAPIError(w, errForbidden("admin role required"))
		return
	}
	var in TemplateInput
	if err := decodeAPIBody(r, &in); err != nil {
		writeAPIError(w, err)
		return
	}
	t, err := h.svcCreateTemplate(r.Context(), u, in)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeAPIJSON(w, 201, map[string]any{"template": t})
}

func (h *Hub) apiUpdateTemplate(w http.ResponseWriter, r *http.Request) {
	u := requestUser(r)
	if !roleCanAdmin(u.Role) {
		writeAPIError(w, errForbidden("admin role required"))
		return
	}
	var in TemplateInput
	if err := decodeAPIBody(r, &in); err != nil {
		writeAPIError(w, err)
		return
	}
	t, err := h.svcUpdateTemplate(r.Context(), u, r.PathValue("id"), in)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeAPIJSON(w, 200, map[string]any{"template": t})
}

func (h *Hub) apiDeleteTemplate(w http.ResponseWriter, r *http.Request) {
	u := requestUser(r)
	if !roleCanAdmin(u.Role) {
		writeAPIError(w, errForbidden("admin role required"))
		return
	}
	if err := h.svcDeleteTemplate(r.Context(), u, r.PathValue("id")); err != nil {
		writeAPIError(w, err)
		return
	}
	writeAPIJSON(w, 200, map[string]any{"ok": true})
}

// ---------- assignments ----------

func (h *Hub) apiListAssignments(w http.ResponseWriter, r *http.Request) {
	assignments, err := h.store.ListAssignments(r.Context())
	if err != nil {
		writeAPIError(w, err)
		return
	}
	if assignments == nil {
		assignments = []Assignment{}
	}
	writeAPIJSON(w, 200, map[string]any{"assignments": assignments})
}

func (h *Hub) apiCreateAssignment(w http.ResponseWriter, r *http.Request) {
	u := requestUser(r)
	if !roleCanAdmin(u.Role) {
		writeAPIError(w, errForbidden("admin role required"))
		return
	}
	var in AssignmentInput
	if err := decodeAPIBody(r, &in); err != nil {
		writeAPIError(w, err)
		return
	}
	a, err := h.svcCreateAssignment(r.Context(), u, in)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeAPIJSON(w, 201, map[string]any{"assignment": a})
}

func (h *Hub) apiUpdateAssignment(w http.ResponseWriter, r *http.Request) {
	u := requestUser(r)
	if !roleCanAdmin(u.Role) {
		writeAPIError(w, errForbidden("admin role required"))
		return
	}
	var in struct {
		CanaryServerID *string `json:"canary_server_id,omitempty"`
		Enabled        *bool   `json:"enabled,omitempty"`
	}
	if err := decodeAPIBody(r, &in); err != nil {
		writeAPIError(w, err)
		return
	}
	if err := h.svcUpdateAssignment(r.Context(), u, r.PathValue("id"), in.CanaryServerID, in.Enabled); err != nil {
		writeAPIError(w, err)
		return
	}
	writeAPIJSON(w, 200, map[string]any{"ok": true})
}

func (h *Hub) apiDeleteAssignment(w http.ResponseWriter, r *http.Request) {
	u := requestUser(r)
	if !roleCanAdmin(u.Role) {
		writeAPIError(w, errForbidden("admin role required"))
		return
	}
	if err := h.svcDeleteAssignment(r.Context(), u, r.PathValue("id")); err != nil {
		writeAPIError(w, err)
		return
	}
	writeAPIJSON(w, 200, map[string]any{"ok": true})
}

func (h *Hub) apiPromoteAssignment(w http.ResponseWriter, r *http.Request) {
	u := requestUser(r)
	if !roleCanAdmin(u.Role) {
		writeAPIError(w, errForbidden("admin role required"))
		return
	}
	if err := h.svcPromoteAssignment(r.Context(), u, r.PathValue("id")); err != nil {
		writeAPIError(w, err)
		return
	}
	writeAPIJSON(w, 200, map[string]any{"ok": true})
}

// ---------- commands ----------

func (h *Hub) apiListCommands(w http.ResponseWriter, r *http.Request) {
	limit, err := parseAPILimit(r, 100)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	cur, err := decodeCursor(r.URL.Query().Get("cursor"))
	if err != nil {
		writeAPIError(w, err)
		return
	}
	q := r.URL.Query()
	cmds, next, err := h.store.listCommandsPage(r.Context(), q.Get("server_id"), q.Get("status"), q.Get("type"), q.Get("q"), cur, limit)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	if cmds == nil {
		cmds = []Command{}
	}
	u := requestUser(r)
	hideOAuthOutputs(cmds, u != nil && roleCanAdmin(u.Role))
	resp := map[string]any{"commands": cmds}
	if next != nil {
		resp["next_cursor"] = encodeCursor(*next)
	}
	writeAPIJSON(w, 200, resp)
}

func (h *Hub) apiCreateCommand(w http.ResponseWriter, r *http.Request) {
	u := requestUser(r)
	var in CommandInput
	if err := decodeAPIBody(r, &in); err != nil {
		writeAPIError(w, err)
		return
	}
	cmd, err := h.svcCreateCommand(r.Context(), u, r.PathValue("id"), in)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	writeAPIJSON(w, 201, map[string]any{"command": cmd})
}

func (h *Hub) apiConfirmCommand(w http.ResponseWriter, r *http.Request) {
	u := requestUser(r)
	if !roleCanAdmin(u.Role) {
		writeAPIError(w, errForbidden("admin role required"))
		return
	}
	if err := h.svcConfirmCommand(r.Context(), u, r.PathValue("id")); err != nil {
		writeAPIError(w, err)
		return
	}
	writeAPIJSON(w, 200, map[string]any{"ok": true})
}

func (h *Hub) apiCancelCommand(w http.ResponseWriter, r *http.Request) {
	u := requestUser(r)
	if !roleCanAdmin(u.Role) {
		writeAPIError(w, errForbidden("admin role required"))
		return
	}
	if err := h.svcCancelCommand(r.Context(), u, r.PathValue("id")); err != nil {
		writeAPIError(w, err)
		return
	}
	writeAPIJSON(w, 200, map[string]any{"ok": true})
}

// ---------- read-only lists ----------

func (h *Hub) apiListRuns(w http.ResponseWriter, r *http.Request) {
	limit, err := parseAPILimit(r, 100)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	cur, err := decodeCursor(r.URL.Query().Get("cursor"))
	if err != nil {
		writeAPIError(w, err)
		return
	}
	status, kind, search := apiRunFilters(r)
	runs, next, err := h.store.listRunsPage(r.Context(), r.URL.Query().Get("server_id"), status, kind, search, cur, limit)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	if runs == nil {
		runs = []Run{}
	}
	resp := map[string]any{"runs": runs}
	if next != nil {
		resp["next_cursor"] = encodeCursor(*next)
	}
	writeAPIJSON(w, 200, resp)
}

func (h *Hub) apiListDrift(w http.ResponseWriter, r *http.Request) {
	drift, err := h.store.ListDrift(r.Context())
	if err != nil {
		writeAPIError(w, err)
		return
	}
	if drift == nil {
		drift = []Drift{}
	}
	writeAPIJSON(w, 200, map[string]any{"drift": drift})
}

func (h *Hub) apiRefreshDrift(w http.ResponseWriter, r *http.Request) {
	u := requestUser(r)
	if !roleCanWrite(u.Role) {
		writeAPIError(w, errForbidden("operator or admin role required"))
		return
	}
	h.recomputeAllDrift(r.Context())
	h.svcAudit(r.Context(), u, "drift_refresh", "", "", nil)
	writeAPIJSON(w, 200, map[string]any{"ok": true})
}

func (h *Hub) apiListAudit(w http.ResponseWriter, r *http.Request) {
	limit, err := parseAPILimit(r, 100)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	cur, err := decodeCursor(r.URL.Query().Get("cursor"))
	if err != nil {
		writeAPIError(w, err)
		return
	}
	q := r.URL.Query()
	entries, next, err := h.store.listAuditPage(r.Context(), q.Get("actor"), q.Get("action"), q.Get("entity_type"), q.Get("q"), cur, limit)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	if entries == nil {
		entries = []AuditEntry{}
	}
	resp := map[string]any{"entries": entries}
	if next != nil {
		resp["next_cursor"] = encodeCursor(*next)
	}
	writeAPIJSON(w, 200, resp)
}

// ---------- users ----------

func (h *Hub) apiListUsers(w http.ResponseWriter, r *http.Request) {
	if !roleCanAdmin(requestUser(r).Role) {
		writeAPIError(w, errForbidden("admin role required"))
		return
	}
	rows, err := h.store.pool.Query(r.Context(), `SELECT id::text, username, role FROM users ORDER BY username`)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	defer rows.Close()
	out := []User{}
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.ID, &u.Username, &u.Role); err != nil {
			writeAPIError(w, err)
			return
		}
		out = append(out, u)
	}
	writeAPIJSON(w, 200, map[string]any{"users": out})
}

func (h *Hub) apiCreateUser(w http.ResponseWriter, r *http.Request) {
	u := requestUser(r)
	if !roleCanAdmin(u.Role) {
		writeAPIError(w, errForbidden("admin role required"))
		return
	}
	var req struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Role     string `json:"role"`
	}
	if err := decodeAPIBody(r, &req); err != nil {
		writeAPIError(w, err)
		return
	}
	username := strings.TrimSpace(req.Username)
	if username == "" {
		writeAPIError(w, errBadRequest("validation", "username is required"))
		return
	}
	if len(req.Password) < minAdminPassword {
		writeAPIError(w, errBadRequest("validation", "password must be at least 12 characters"))
		return
	}
	if req.Role == "" {
		req.Role = "viewer"
	}
	if !validRole(req.Role) {
		writeAPIError(w, errBadRequest("validation", "role must be viewer, operator or admin"))
		return
	}
	hash, err := hashPassword(req.Password)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	var id string
	err = h.store.pool.QueryRow(r.Context(),
		`INSERT INTO users(username, password_hash, role) VALUES ($1,$2,$3) RETURNING id::text`,
		username, hash, req.Role).Scan(&id)
	if err != nil {
		if isUniqueViolation(err) {
			writeAPIError(w, errConflict("conflict", "username already exists"))
			return
		}
		writeAPIError(w, err)
		return
	}
	h.svcAudit(r.Context(), u, "user_create", "user", id, map[string]any{"username": username, "role": req.Role})
	writeAPIJSON(w, 201, map[string]any{"user": User{ID: id, Username: username, Role: req.Role}})
}

func (h *Hub) apiUpdateUser(w http.ResponseWriter, r *http.Request) {
	u := requestUser(r)
	if !roleCanAdmin(u.Role) {
		writeAPIError(w, errForbidden("admin role required"))
		return
	}
	id := r.PathValue("id")
	var req struct {
		Role     *string `json:"role,omitempty"`
		Username *string `json:"username,omitempty"`
	}
	if err := decodeAPIBody(r, &req); err != nil {
		writeAPIError(w, err)
		return
	}
	target, err := h.currentUser(r.Context(), id)
	if err != nil {
		writeAPIError(w, apiNotFound("user not found"))
		return
	}
	if req.Role != nil && !validRole(*req.Role) {
		writeAPIError(w, errBadRequest("validation", "role must be viewer, operator or admin"))
		return
	}
	var name string
	if req.Username != nil {
		name = cleanString(strings.TrimSpace(*req.Username))
		if name == "" || len(name) > 128 {
			writeAPIError(w, errBadRequest("validation", "username must be 1..128 characters"))
			return
		}
	}
	tx, err := h.store.pool.Begin(r.Context())
	if err != nil {
		writeAPIError(w, err)
		return
	}
	defer tx.Rollback(r.Context())
	if req.Role != nil {
		// Do not allow removing the last admin.
		if target.Role == "admin" && *req.Role != "admin" {
			var admins int
			if err := tx.QueryRow(r.Context(), `SELECT count(*) FROM users WHERE role='admin'`).Scan(&admins); err != nil {
				writeAPIError(w, err)
				return
			}
			if admins <= 1 {
				writeAPIError(w, errConflict("conflict", "cannot demote the last admin"))
				return
			}
		}
		if _, err := tx.Exec(r.Context(), `UPDATE users SET role=$2, updated_at=now() WHERE id=$1`, id, *req.Role); err != nil {
			writeAPIError(w, err)
			return
		}
	}
	if req.Username != nil {
		if _, err := tx.Exec(r.Context(), `UPDATE users SET username=$2, updated_at=now() WHERE id=$1`, id, name); err != nil {
			if isUniqueViolation(err) {
				writeAPIError(w, errConflict("conflict", "username already exists"))
				return
			}
			writeAPIError(w, err)
			return
		}
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeAPIError(w, err)
		return
	}
	if req.Role != nil {
		h.svcAudit(r.Context(), u, "user_role_change", "user", id, map[string]any{"role": *req.Role})
	}
	if req.Username != nil {
		h.svcAudit(r.Context(), u, "user_rename", "user", id, map[string]any{"username": name})
	}
	writeAPIJSON(w, 200, map[string]any{"ok": true})
}

func (h *Hub) apiDeleteUser(w http.ResponseWriter, r *http.Request) {
	u := requestUser(r)
	if !roleCanAdmin(u.Role) {
		writeAPIError(w, errForbidden("admin role required"))
		return
	}
	id := r.PathValue("id")
	if id == u.ID {
		writeAPIError(w, errBadRequest("validation", "cannot delete your own account"))
		return
	}
	target, err := h.currentUser(r.Context(), id)
	if err != nil {
		writeAPIError(w, apiNotFound("user not found"))
		return
	}
	if target.Role == "admin" {
		var admins int
		_ = h.store.pool.QueryRow(r.Context(), `SELECT count(*) FROM users WHERE role='admin'`).Scan(&admins)
		if admins <= 1 {
			writeAPIError(w, errConflict("conflict", "cannot delete the last admin"))
			return
		}
	}
	tag, err := h.store.pool.Exec(r.Context(), `DELETE FROM users WHERE id=$1`, id)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		writeAPIError(w, apiNotFound("user not found"))
		return
	}
	h.svcAudit(r.Context(), u, "user_delete", "user", id, map[string]any{"username": target.Username})
	writeAPIJSON(w, 200, map[string]any{"ok": true})
}

func (h *Hub) apiChangeUserPassword(w http.ResponseWriter, r *http.Request) {
	u := requestUser(r)
	if !roleCanAdmin(u.Role) {
		writeAPIError(w, errForbidden("admin role required"))
		return
	}
	id := r.PathValue("id")
	var req struct {
		NewPassword string `json:"new_password"`
	}
	if err := decodeAPIBody(r, &req); err != nil {
		writeAPIError(w, err)
		return
	}
	if len(req.NewPassword) < minAdminPassword {
		writeAPIError(w, errBadRequest("validation", "password must be at least 12 characters"))
		return
	}
	hash, err := hashPassword(req.NewPassword)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	tag, err := h.store.pool.Exec(r.Context(), `UPDATE users SET password_hash=$2, updated_at=now() WHERE id=$1`, id, hash)
	if err != nil {
		writeAPIError(w, err)
		return
	}
	if tag.RowsAffected() == 0 {
		writeAPIError(w, apiNotFound("user not found"))
		return
	}
	h.deleteUserSessions(r.Context(), id, "")
	h.svcAudit(r.Context(), u, "user_password_reset", "user", id, nil)
	writeAPIJSON(w, 200, map[string]any{"ok": true})
}

var _ = errors.Is
var _ = pgx.ErrNoRows

// hideOAuthOutputs masks one-time OAuth consent URLs (which embed a short-lived
// WHM session in Backuply's state parameter) for non-admin readers. Only the
// admin who initiated the flow may see the link.
func hideOAuthOutputs(cmds []Command, admin bool) {
	if admin {
		return
	}
	for i := range cmds {
		if cmds[i].Type != "oauth_start" {
			continue
		}
		if strings.Contains(cmds[i].Output, "http") || strings.Contains(cmds[i].Output, "authorize:") {
			cmds[i].Output = "(hidden — visible to admins only)"
		}
		if cmds[i].Args != nil {
			if _, has := cmds[i].Args["auth_code"]; has {
				cmds[i].Args["auth_code"] = "(hidden)"
			}
		}
	}
}

// ---------- TOTP two-factor (admin accounts) ----------

func (h *Hub) apiTOTPStatus(w http.ResponseWriter, r *http.Request) {
	u := requestUser(r)
	var enabled bool
	if err := h.store.pool.QueryRow(r.Context(), `SELECT totp_enabled FROM users WHERE id=$1`, u.ID).Scan(&enabled); err != nil {
		writeAPIError(w, err)
		return
	}
	writeAPIJSON(w, 200, map[string]any{"totp_enabled": enabled, "role": u.Role})
}

func (h *Hub) apiTOTPSetup(w http.ResponseWriter, r *http.Request) {
	u := requestUser(r)
	if !roleCanAdmin(u.Role) {
		writeAPIError(w, errForbidden("admin role required for two-factor setup"))
		return
	}
	if len(h.store.kek) != 32 {
		writeAPIError(w, errBadRequest("totp_unavailable", "GBACKUP_KEK is required to store TOTP secrets"))
		return
	}
	secret, err := generateTOTPSecret()
	if err != nil {
		writeAPIError(w, err)
		return
	}
	sealed, err := sealSecret(h.store.kek, "totp:"+u.ID, []byte(secret))
	if err != nil {
		writeAPIError(w, err)
		return
	}
	if _, err := h.store.pool.Exec(r.Context(), `UPDATE users SET totp_secret=$2, totp_enabled=false, updated_at=now() WHERE id=$1`, u.ID, sealed); err != nil {
		writeAPIError(w, err)
		return
	}
	_, _ = h.store.pool.Exec(r.Context(), `DELETE FROM user_recovery_codes WHERE user_id=$1`, u.ID)
	writeAPIJSON(w, 200, map[string]any{
		"secret":       secret,
		"otpauth_url":  totpProvisioningURL(u.Username, secret),
		"totp_enabled": false,
	})
}

func (h *Hub) apiTOTPEnable(w http.ResponseWriter, r *http.Request) {
	u := requestUser(r)
	if !roleCanAdmin(u.Role) {
		writeAPIError(w, errForbidden("admin role required for two-factor setup"))
		return
	}
	var req struct {
		Code string `json:"code"`
	}
	if err := decodeAPIBody(r, &req); err != nil {
		writeAPIError(w, err)
		return
	}
	var sealed string
	if err := h.store.pool.QueryRow(r.Context(), `SELECT totp_secret FROM users WHERE id=$1`, u.ID).Scan(&sealed); err != nil {
		writeAPIError(w, err)
		return
	}
	secret := ""
	if len(h.store.kek) == 32 {
		if plain, _, oerr := openSecret(h.store.kek, "totp:"+u.ID, sealed); oerr == nil {
			secret = string(plain)
		}
	}
	if secret == "" || !verifyTOTP(secret, req.Code, time.Now()) {
		writeAPIError(w, errBadRequest("invalid_totp", "invalid authenticator code"))
		return
	}
	codes, err := generateRecoveryCodes()
	if err != nil {
		writeAPIError(w, err)
		return
	}
	tx, err := h.store.pool.Begin(r.Context())
	if err != nil {
		writeAPIError(w, err)
		return
	}
	defer func() { _ = tx.Rollback(r.Context()) }()
	if _, err := tx.Exec(r.Context(), `UPDATE users SET totp_enabled=true, updated_at=now() WHERE id=$1`, u.ID); err != nil {
		writeAPIError(w, err)
		return
	}
	if _, err := tx.Exec(r.Context(), `DELETE FROM user_recovery_codes WHERE user_id=$1`, u.ID); err != nil {
		writeAPIError(w, err)
		return
	}
	for _, c := range codes {
		if _, err := tx.Exec(r.Context(), `INSERT INTO user_recovery_codes(user_id, code_hash) VALUES ($1,$2)`, u.ID, hashRecoveryCode(c)); err != nil {
			writeAPIError(w, err)
			return
		}
	}
	if err := tx.Commit(r.Context()); err != nil {
		writeAPIError(w, err)
		return
	}
	h.svcAudit(r.Context(), u, "totp_enabled", "user", u.ID, nil)
	writeAPIJSON(w, 200, map[string]any{"totp_enabled": true, "recovery_codes": codes})
}

func (h *Hub) apiTOTPDisable(w http.ResponseWriter, r *http.Request) {
	u := requestUser(r)
	if !roleCanAdmin(u.Role) {
		writeAPIError(w, errForbidden("admin role required"))
		return
	}
	var req struct {
		Password     string `json:"password"`
		Code         string `json:"code"`
		RecoveryCode string `json:"recovery_code"`
	}
	if err := decodeAPIBody(r, &req); err != nil {
		writeAPIError(w, err)
		return
	}
	var hash, sealed string
	var enabled bool
	if err := h.store.pool.QueryRow(r.Context(), `SELECT password_hash, totp_enabled, totp_secret FROM users WHERE id=$1`, u.ID).Scan(&hash, &enabled, &sealed); err != nil {
		writeAPIError(w, err)
		return
	}
	if !enabled {
		writeAPIJSON(w, 200, map[string]any{"totp_enabled": false})
		return
	}
	if !verifyPassword(req.Password, hash) {
		writeAPIError(w, &apiError{Status: 401, Code: "invalid_credentials", Message: "password is incorrect"})
		return
	}
	ok := false
	if rc := strings.TrimSpace(req.RecoveryCode); rc != "" {
		tag, rerr := h.store.pool.Exec(r.Context(), `UPDATE user_recovery_codes SET used_at=now() WHERE user_id=$1 AND code_hash=$2 AND used_at IS NULL`, u.ID, hashRecoveryCode(rc))
		ok = rerr == nil && tag.RowsAffected() == 1
	} else if len(h.store.kek) == 32 {
		if plain, _, oerr := openSecret(h.store.kek, "totp:"+u.ID, sealed); oerr == nil {
			ok = verifyTOTP(string(plain), req.Code, time.Now())
		}
	}
	if !ok {
		writeAPIError(w, errBadRequest("invalid_totp", "invalid authenticator or recovery code"))
		return
	}
	if _, err := h.store.pool.Exec(r.Context(), `UPDATE users SET totp_enabled=false, totp_secret='', updated_at=now() WHERE id=$1`, u.ID); err != nil {
		writeAPIError(w, err)
		return
	}
	_, _ = h.store.pool.Exec(r.Context(), `DELETE FROM user_recovery_codes WHERE user_id=$1`, u.ID)
	h.svcAudit(r.Context(), u, "totp_disabled", "user", u.ID, nil)
	writeAPIJSON(w, 200, map[string]any{"totp_enabled": false})
}
