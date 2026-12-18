package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/gbackup/gbackup/proto"
)

// apiError is a structured error returned by the JSON API. Code is stable and
// machine-readable; Message is safe to show; Fields maps field -> message.
type apiError struct {
	Status  int               `json:"-"`
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Fields  map[string]string `json:"fields,omitempty"`
}

func (e *apiError) Error() string { return e.Message }

func errBadRequest(code, msg string) *apiError {
	return &apiError{Status: 400, Code: code, Message: msg}
}
func errForbidden(msg string) *apiError {
	return &apiError{Status: 403, Code: "forbidden", Message: msg}
}
func apiNotFound(msg string) *apiError {
	return &apiError{Status: 404, Code: "not_found", Message: msg}
}
func errConflict(code, msg string) *apiError {
	return &apiError{Status: 409, Code: code, Message: msg}
}

func asAPIError(err error) *apiError {
	var ae *apiError
	if errors.As(err, &ae) {
		return ae
	}
	if errors.Is(err, errNotFound) {
		return apiNotFound("not found")
	}
	if isUniqueViolation(err) {
		return errConflict("conflict", "a record with that name already exists")
	}
	return &apiError{Status: 500, Code: "internal", Message: "internal server error"}
}

// Audit records a change under the authenticated user name.
func (h *Hub) svcAudit(ctx context.Context, u *User, action, entityType, entityID string, detail map[string]any) {
	name := "system"
	if u != nil && u.Username != "" {
		name = u.Username
	}
	_ = h.store.Audit(ctx, name, action, entityType, entityID, detail)
}

// ---------- clients & groups ----------

func (h *Hub) svcCreateClient(ctx context.Context, u *User, name, notes string) (Client, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Client{}, errBadRequest("validation", "name is required")
	}
	var c Client
	err := h.store.pool.QueryRow(ctx,
		`INSERT INTO clients(name, notes) VALUES ($1,$2) RETURNING id::text, name, notes, created_at`,
		name, strings.TrimSpace(notes)).Scan(&c.ID, &c.Name, &c.Notes, &c.CreatedAt)
	if err != nil {
		if isUniqueViolation(err) {
			return Client{}, errConflict("conflict", "client name already exists")
		}
		return Client{}, err
	}
	h.svcAudit(ctx, u, "client_create", "client", c.ID, map[string]any{"name": name})
	return c, nil
}

func (h *Hub) svcUpdateClient(ctx context.Context, u *User, id, name, notes string) (Client, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Client{}, errBadRequest("validation", "name is required")
	}
	var c Client
	err := h.store.pool.QueryRow(ctx,
		`UPDATE clients SET name=$2, notes=$3 WHERE id=$1 RETURNING id::text, name, notes, created_at`,
		id, name, strings.TrimSpace(notes)).Scan(&c.ID, &c.Name, &c.Notes, &c.CreatedAt)
	if err != nil {
		if errors.Is(err, pgxNoRows) {
			return Client{}, apiNotFound("client not found")
		}
		if isUniqueViolation(err) {
			return Client{}, errConflict("conflict", "client name already exists")
		}
		return Client{}, err
	}
	h.svcAudit(ctx, u, "client_edit", "client", id, map[string]any{"name": name})
	return c, nil
}

func (h *Hub) svcDeleteClient(ctx context.Context, u *User, id string) error {
	tag, err := h.store.pool.Exec(ctx, `DELETE FROM clients WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return apiNotFound("client not found")
	}
	h.svcAudit(ctx, u, "client_delete", "client", id, map[string]any{"cascade": "groups, servers, templates, assignments"})
	return nil
}

func (h *Hub) svcCreateGroup(ctx context.Context, u *User, clientID, name string) (Group, error) {
	name = strings.TrimSpace(name)
	if clientID == "" || !uuidRe.MatchString(clientID) {
		return Group{}, errBadRequest("validation", "client_id is required")
	}
	if name == "" {
		return Group{}, errBadRequest("validation", "name is required")
	}
	var ok bool
	if err := h.store.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM clients WHERE id=$1)`, clientID).Scan(&ok); err != nil || !ok {
		return Group{}, errBadRequest("validation", "client does not exist")
	}
	var g Group
	err := h.store.pool.QueryRow(ctx,
		`INSERT INTO groups(client_id, name) VALUES ($1,$2) RETURNING id::text, client_id::text, name`,
		clientID, name).Scan(&g.ID, &g.ClientID, &g.Name)
	if err != nil {
		if isUniqueViolation(err) {
			return Group{}, errConflict("conflict", "group already exists for this client")
		}
		return Group{}, err
	}
	h.svcAudit(ctx, u, "group_create", "group", g.ID, map[string]any{"name": name, "client_id": clientID})
	return g, nil
}

func (h *Hub) svcDeleteGroup(ctx context.Context, u *User, id string) error {
	var affected []string
	rows, err := h.store.pool.Query(ctx, `SELECT id::text FROM servers WHERE group_id=$1`, id)
	if err == nil {
		for rows.Next() {
			var sid string
			if rows.Scan(&sid) == nil {
				affected = append(affected, sid)
			}
		}
		rows.Close()
	}
	tag, err := h.store.pool.Exec(ctx, `DELETE FROM groups WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return apiNotFound("group not found")
	}
	for _, sid := range affected {
		_ = h.store.RecomputeDrift(ctx, sid)
	}
	h.svcAudit(ctx, u, "group_delete", "group", id, map[string]any{"affected_servers": len(affected)})
	return nil
}

// ---------- servers ----------

// agentBundle is the one-time onboarding material returned when issuing a
// bundle. It contains the agent private key, so it is never stored server-side.
type agentBundle struct {
	ServerID        string `json:"server_id"`
	ServerName      string `json:"server_name"`
	HubURL          string `json:"hub_url"`
	Token           string `json:"token"`
	CACertPEM       string `json:"ca_cert_pem"`
	AgentCertPEM    string `json:"agent_cert_pem"`
	AgentKeyPEM     string `json:"agent_key_pem"`
	HubPublicKey    string `json:"hub_public_key"`
	ProtocolVersion string `json:"protocol_version"`
	IssuedAt        string `json:"issued_at"`
}

type ServerInput struct {
	Name     string   `json:"name"`
	ClientID string   `json:"client_id,omitempty"`
	GroupID  string   `json:"group_id,omitempty"`
	Hostname string   `json:"hostname,omitempty"`
	Panel    string   `json:"panel,omitempty"`
	Tags     []string `json:"tags,omitempty"`
	Notes    string   `json:"notes,omitempty"`
}

// DefaultClientName is the client new servers are attached to when the Add
// Server form does not specify one (spec: just Add Server; clients/groups are
// optional in version 1).
const DefaultClientName = "Default"

// ensureDefaultClient returns the built-in default client id, creating it on
// first use.
func (h *Hub) ensureDefaultClient(ctx context.Context) (string, error) {
	var id string
	err := h.store.pool.QueryRow(ctx, `SELECT id::text FROM clients WHERE name = $1`, DefaultClientName).Scan(&id)
	if err == nil {
		return id, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	err = h.store.pool.QueryRow(ctx, `
		INSERT INTO clients(name, notes) VALUES ($1, $2)
		ON CONFLICT (name) DO UPDATE SET name = EXCLUDED.name
		RETURNING id::text`, DefaultClientName, "Auto-created for servers added without a client").Scan(&id)
	return id, err
}

// normalizeServerTags trims, de-duplicates and caps tags.
func normalizeServerTags(tags []string) []string {
	out := make([]string, 0, len(tags))
	seen := map[string]bool{}
	for _, t := range tags {
		t = strings.ToLower(sanitizeStr(t, 40))
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
		if len(out) == 20 {
			break
		}
	}
	return out
}

func (h *Hub) svcCreateServer(ctx context.Context, u *User, in ServerInput) (Server, error) {
	name := strings.TrimSpace(in.Name)
	clientID := strings.TrimSpace(in.ClientID)
	groupID := strings.TrimSpace(in.GroupID)
	hostname := strings.TrimSpace(in.Hostname)
	if name == "" {
		return Server{}, errBadRequest("validation", "name is required")
	}
	if len(name) > 120 {
		name = name[:120]
	}
	panel := strings.ToLower(strings.TrimSpace(in.Panel))
	switch panel {
	case "", "auto", "cpanel", "directadmin", "webuzo":
	default:
		return Server{}, errBadRequest("validation", "panel must be auto, cpanel, directadmin or webuzo")
	}
	if panel == "auto" {
		panel = ""
	}
	tags := normalizeServerTags(in.Tags)
	tagsJSON, _ := json.Marshal(tags)
	notes := sanitizeStr(in.Notes, 500)
	if clientID == "" {
		def, err := h.ensureDefaultClient(ctx)
		if err != nil {
			return Server{}, err
		}
		clientID = def
	}
	if !uuidRe.MatchString(clientID) {
		return Server{}, errBadRequest("validation", "invalid client_id")
	}
	var exists bool
	if err := h.store.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM clients WHERE id=$1)`, clientID).Scan(&exists); err != nil || !exists {
		return Server{}, errBadRequest("validation", "client does not exist")
	}
	if groupID != "" {
		var ok bool
		if err := h.store.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM groups WHERE id::text=$1 AND client_id=$2)`, groupID, clientID).Scan(&ok); err != nil || !ok {
			return Server{}, errBadRequest("validation", "group does not belong to this client")
		}
	}
	var id string
	err := h.store.pool.QueryRow(ctx, `
		INSERT INTO servers(client_id, group_id, name, hostname, panel_hint, tags, notes)
		VALUES ($1, NULLIF($2,'')::uuid, $3, $4, $5, $6, $7) RETURNING id::text`,
		clientID, groupID, name, hostname, panel, tagsJSON, notes).Scan(&id)
	if err != nil {
		if isUniqueViolation(err) {
			return Server{}, errConflict("conflict", "server name already exists for this client")
		}
		return Server{}, err
	}
	h.svcAudit(ctx, u, "server_create", "server", id, map[string]any{"name": name, "client_id": clientID})
	srv, err := h.store.GetServer(ctx, id)
	if err != nil {
		return Server{}, err
	}
	return *srv, nil
}

type ServerPatch struct {
	Name     *string `json:"name,omitempty"`
	GroupID  *string `json:"group_id,omitempty"` // "" clears the group
	Disabled *bool   `json:"disabled,omitempty"`
}

func (h *Hub) svcUpdateServer(ctx context.Context, u *User, id string, p ServerPatch) (Server, error) {
	srv, err := h.store.GetServer(ctx, id)
	if err != nil {
		return Server{}, err
	}
	name := srv.Name
	if p.Name != nil {
		name = strings.TrimSpace(*p.Name)
		if name == "" {
			return Server{}, errBadRequest("validation", "name must not be empty")
		}
	}
	groupID := srv.GroupID
	if p.GroupID != nil {
		groupID = strings.TrimSpace(*p.GroupID)
		if groupID != "" {
			if !uuidRe.MatchString(groupID) {
				return Server{}, errBadRequest("validation", "invalid group_id")
			}
			var ok bool
			if err := h.store.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM groups WHERE id=$1 AND client_id=$2)`, groupID, srv.ClientID).Scan(&ok); err != nil || !ok {
				return Server{}, errBadRequest("validation", "group does not belong to this client")
			}
		}
	}
	tx, err := h.store.pool.Begin(ctx)
	if err != nil {
		return Server{}, err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `
		UPDATE servers SET name=$2, group_id=NULLIF($3,'')::uuid, updated_at=now() WHERE id=$1`, id, name, groupID)
	if err != nil {
		if isUniqueViolation(err) {
			return Server{}, errConflict("conflict", "server name already exists for this client")
		}
		return Server{}, err
	}
	if tag.RowsAffected() == 0 {
		return Server{}, apiNotFound("server not found")
	}
	if p.Disabled != nil {
		status := "active"
		if *p.Disabled {
			status = "disabled"
		}
		if _, err := tx.Exec(ctx, `UPDATE servers SET status=$2, updated_at=now() WHERE id=$1`, id, status); err != nil {
			return Server{}, err
		}
		if err := tx.Commit(ctx); err != nil {
			return Server{}, err
		}
		h.svcAudit(ctx, u, "server_status_"+status, "server", id, nil)
	} else if err := tx.Commit(ctx); err != nil {
		return Server{}, err
	}
	_ = h.store.RecomputeDrift(ctx, id)
	h.svcAudit(ctx, u, "server_edit", "server", id, map[string]any{"name": name, "group_id": groupID, "disabled": p.Disabled})
	updated, err := h.store.GetServer(ctx, id)
	if err != nil {
		return Server{}, err
	}
	return *updated, nil
}

func (h *Hub) svcSetServerStatus(ctx context.Context, u *User, id string, disabled bool) error {
	status := "active"
	if disabled {
		status = "disabled"
	}
	tag, err := h.store.pool.Exec(ctx, `UPDATE servers SET status=$2, updated_at=now() WHERE id=$1`, id, status)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return apiNotFound("server not found")
	}
	h.svcAudit(ctx, u, "server_"+status, "server", id, nil)
	return nil
}

func (h *Hub) svcDeleteServer(ctx context.Context, u *User, id string) error {
	tag, err := h.store.pool.Exec(ctx, `DELETE FROM servers WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return apiNotFound("server not found")
	}
	h.svcAudit(ctx, u, "server_delete", "server", id, nil)
	return nil
}

func (h *Hub) svcIssueBundle(ctx context.Context, u *User, serverID, hubURLOverride string) (agentBundle, error) {
	srv, err := h.store.GetServer(ctx, serverID)
	if err != nil {
		return agentBundle{}, err
	}
	hubURL := strings.TrimSpace(hubURLOverride)
	if hubURL == "" {
		hubURL = h.hubURL
	}
	if !strings.HasPrefix(hubURL, "https://") {
		return agentBundle{}, errBadRequest("validation", "hub_url must use https")
	}
	token, hash := randomToken()
	certPEM, keyPEM, err := generateAgentCert(h.keys.CACertPEM, h.keys.CAKeyPEM, serverID)
	if err != nil {
		return agentBundle{}, err
	}
	serial, err := certSerial(certPEM)
	if err != nil {
		return agentBundle{}, err
	}
	if _, err := h.store.pool.Exec(ctx, `UPDATE servers SET enroll_token_hash=$2, agent_cert_serial=$3, enroll_token_expires_at=now() + make_interval(secs => $4), updated_at=now() WHERE id=$1`, serverID, hash, serial, h.installTTL.Seconds()); err != nil {
		return agentBundle{}, err
	}
	h.svcAudit(ctx, u, "agent_bundle_issued", "server", serverID, map[string]any{"name": srv.Name})
	return agentBundle{
		ServerID:        serverID,
		ServerName:      srv.Name,
		HubURL:          hubURL,
		Token:           token,
		CACertPEM:       string(h.keys.CACertPEM),
		AgentCertPEM:    string(certPEM),
		AgentKeyPEM:     string(keyPEM),
		HubPublicKey:    h.keys.PublicKeyBase64(),
		ProtocolVersion: proto.ProtocolVersion,
		IssuedAt:        timeNowRFC3339(),
	}, nil
}

// ---------- templates ----------

type TemplateInput struct {
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty"`
	ClientID    string         `json:"client_id,omitempty"`
	Spec        map[string]any `json:"spec"`
}

func (h *Hub) svcCreateTemplate(ctx context.Context, u *User, in TemplateInput) (Template, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return Template{}, errBadRequest("validation", "name is required")
	}
	clientID := strings.TrimSpace(in.ClientID)
	if clientID != "" && !uuidRe.MatchString(clientID) {
		return Template{}, errBadRequest("validation", "invalid client_id")
	}
	if err := h.requireClientExists(ctx, clientID); err != nil {
		return Template{}, err
	}
	spec := map[string]any{}
	for k, v := range in.Spec {
		spec[k] = v
	}
	if strings.TrimSpace(fmt.Sprint(spec["job_name"])) == "" || spec["job_name"] == nil {
		spec["job_name"] = name
	}
	if err := validateTemplateSpec(spec); err != nil {
		return Template{}, errBadRequest("validation", err.Error())
	}
	rawSpec, _ := json.Marshal(spec)
	var id string
	err := h.store.pool.QueryRow(ctx, `
		INSERT INTO templates(client_id, name, description, spec)
		VALUES (NULLIF($1,'')::uuid, $2, $3, $4) RETURNING id::text`,
		clientID, name, strings.TrimSpace(in.Description), rawSpec).Scan(&id)
	if err != nil {
		if isUniqueViolation(err) {
			return Template{}, errConflict("conflict", "template name already exists")
		}
		return Template{}, err
	}
	h.svcAudit(ctx, u, "template_create", "template", id, map[string]any{"name": name, "spec": spec})
	t, err := h.store.GetTemplate(ctx, id)
	if err != nil {
		return Template{}, err
	}
	return *t, nil
}

func (h *Hub) svcUpdateTemplate(ctx context.Context, u *User, id string, in TemplateInput) (Template, error) {
	existing, err := h.store.GetTemplate(ctx, id)
	if err != nil {
		return Template{}, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return Template{}, errBadRequest("validation", "name is required")
	}
	clientID := strings.TrimSpace(in.ClientID)
	if clientID != "" && !uuidRe.MatchString(clientID) {
		return Template{}, errBadRequest("validation", "invalid client_id")
	}
	if err := h.requireClientExists(ctx, clientID); err != nil {
		return Template{}, err
	}
	spec := map[string]any{}
	for k, v := range in.Spec {
		spec[k] = v
	}
	if strings.TrimSpace(fmt.Sprint(spec["job_name"])) == "" || spec["job_name"] == nil {
		spec["job_name"] = name
	}
	if err := validateTemplateSpec(spec); err != nil {
		return Template{}, errBadRequest("validation", err.Error())
	}
	// Tenant isolation: a template with existing assignments cannot be moved to
	// another client (or made global) while those assignments target servers or
	// groups of the previous client. Making a client template global is safe.
	if err := h.checkTemplateAssignmentsForClient(ctx, id, clientID); err != nil {
		return Template{}, err
	}
	// One desired job per name per server: reject an edit that would make this
	// template's job name collide with another enabled assignment on the same
	// target, instead of letting EffectiveDesired silently drop one of them.
	prospectiveName := jobNameOfSpec(spec, name)
	if prospectiveName != jobNameOfSpec(existing.Spec, existing.Name) {
		if err := h.checkTemplateNameConflicts(ctx, id, prospectiveName); err != nil {
			return Template{}, err
		}
	}
	rawSpec, _ := json.Marshal(spec)
	_, err = h.store.pool.Exec(ctx, `
		UPDATE templates SET client_id=NULLIF($2,'')::uuid, name=$3, description=$4, spec=$5, updated_at=now()
		WHERE id=$1`, id, clientID, name, strings.TrimSpace(in.Description), rawSpec)
	if err != nil {
		if isUniqueViolation(err) {
			return Template{}, errConflict("conflict", "template name already exists")
		}
		return Template{}, err
	}
	h.svcAudit(ctx, u, "template_edit", "template", id, map[string]any{"name": name, "spec": spec})
	h.recomputeAllDrift(ctx)
	t, err := h.store.GetTemplate(ctx, id)
	if err != nil {
		return Template{}, err
	}
	return *t, nil
}

// requireClientExists rejects a client_id that names no client with 400 instead
// of letting the foreign-key violation surface as a 500.
func (h *Hub) requireClientExists(ctx context.Context, clientID string) error {
	if clientID == "" {
		return nil
	}
	var ok bool
	if err := h.store.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM clients WHERE id=$1)`, clientID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return errBadRequest("validation", "client does not exist")
	}
	return nil
}

func (h *Hub) svcDeleteTemplate(ctx context.Context, u *User, id string) error {
	tag, err := h.store.pool.Exec(ctx, `DELETE FROM templates WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return apiNotFound("template not found")
	}
	h.svcAudit(ctx, u, "template_delete", "template", id, map[string]any{"cascade": "assignments"})
	h.recomputeAllDrift(ctx)
	return nil
}

func (h *Hub) recomputeAllDrift(ctx context.Context) {
	for _, s := range mustServers(ctx, h) {
		_ = h.store.RecomputeDrift(ctx, s.ID)
	}
}

// ---------- assignments ----------

type AssignmentInput struct {
	TemplateID     string `json:"template_id"`
	GroupID        string `json:"group_id,omitempty"`
	ServerID       string `json:"server_id,omitempty"`
	CanaryServerID string `json:"canary_server_id,omitempty"`
}

func (h *Hub) svcCreateAssignment(ctx context.Context, u *User, in AssignmentInput) (Assignment, error) {
	templateID := strings.TrimSpace(in.TemplateID)
	groupID := strings.TrimSpace(in.GroupID)
	serverID := strings.TrimSpace(in.ServerID)
	canaryID := strings.TrimSpace(in.CanaryServerID)
	if templateID == "" || (groupID == "" && serverID == "") || (groupID != "" && serverID != "") {
		return Assignment{}, errBadRequest("validation", "provide template_id and exactly one of group_id or server_id")
	}
	if code, err := h.checkAssignment(ctx, templateID, groupID, serverID, canaryID); err != nil {
		return Assignment{}, &apiError{Status: code, Code: "validation", Message: err.Error()}
	}
	assignments, err := h.store.ListAssignments(ctx)
	if err != nil {
		return Assignment{}, err
	}
	for _, a := range assignments {
		if a.TemplateID == templateID && a.GroupID == groupID && a.ServerID == serverID {
			return Assignment{}, errConflict("conflict", "assignment already exists")
		}
	}
	var id string
	err = h.store.pool.QueryRow(ctx, `
		INSERT INTO assignments(template_id, group_id, server_id, canary_server_id, rollout_canary)
		VALUES ($1, NULLIF($2,'')::uuid, NULLIF($3,'')::uuid, NULLIF($4,'')::uuid, $4 <> '')
		RETURNING id::text`, templateID, groupID, serverID, canaryID).Scan(&id)
	if err != nil {
		return Assignment{}, err
	}
	h.svcAudit(ctx, u, "assignment_create", "assignment", id, map[string]any{
		"template_id": templateID, "group_id": groupID, "server_id": serverID, "canary_server_id": canaryID,
	})
	h.recomputeAllDrift(ctx)
	list, _ := h.store.ListAssignments(ctx)
	for _, a := range list {
		if a.ID == id {
			return a, nil
		}
	}
	return Assignment{ID: id}, nil
}

func (h *Hub) svcUpdateAssignment(ctx context.Context, u *User, id string, canaryServerID *string, enabled *bool) error {
	tx, err := h.store.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var serverID, groupID, currentCanary string
	err = tx.QueryRow(ctx, `
		SELECT COALESCE(server_id::text,''), COALESCE(group_id::text,''), COALESCE(canary_server_id::text,'')
		FROM assignments WHERE id=$1 FOR UPDATE`, id).Scan(&serverID, &groupID, &currentCanary)
	if errors.Is(err, pgxNoRows) {
		return apiNotFound("assignment not found")
	}
	if err != nil {
		return err
	}
	if canaryServerID != nil {
		canary := strings.TrimSpace(*canaryServerID)
		if canary != "" {
			if !uuidRe.MatchString(canary) {
				return errBadRequest("validation", "invalid canary_server_id")
			}
			if groupID == "" {
				return errBadRequest("validation", "canary rollout requires a group assignment")
			}
			var member bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM servers WHERE id=$1 AND group_id::text=$2)`, canary, groupID).Scan(&member); err != nil {
				return err
			}
			if !member {
				return errBadRequest("validation", "canary server must be a member of the target group")
			}
		}
		// Changing or clearing the canary re-gates the rollout: the new canary
		// must be promoted before the rest of the group receives the template.
		if canary != currentCanary {
			if _, err := tx.Exec(ctx, `
				UPDATE assignments SET canary_server_id=NULLIF($2,'')::uuid,
					rollout_canary = rollout_canary OR ($2 <> ''), promoted=false, updated_at=now()
				WHERE id=$1`, id, canary); err != nil {
				return err
			}
		}
	}
	if enabled != nil {
		if *enabled {
			// Re-enabling must not silently shadow (or be shadowed by) another
			// enabled assignment with the same job name on the same target.
			var templateID, canary string
			if err := tx.QueryRow(ctx, `SELECT template_id::text, COALESCE(canary_server_id::text,'') FROM assignments WHERE id=$1`, id).Scan(&templateID, &canary); err != nil {
				return err
			}
			// Validate outside the row lock via a savepoint-free check: roll back
			// on conflict and return the error.
			if code, err := h.checkAssignmentIgnoring(ctx, templateID, groupID, serverID, canary, id); err != nil {
				return &apiError{Status: code, Code: "conflict", Message: err.Error()}
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE assignments SET enabled=$2, updated_at=now() WHERE id=$1`, id, *enabled); err != nil {
			return err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	h.svcAudit(ctx, u, "assignment_edit", "assignment", id, map[string]any{"canary_server_id": canaryServerID, "enabled": enabled})
	h.recomputeAllDrift(ctx)
	return nil
}

func (h *Hub) svcPromoteAssignment(ctx context.Context, u *User, id string) error {
	tag, err := h.store.pool.Exec(ctx, `UPDATE assignments SET promoted=true, updated_at=now() WHERE id=$1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return apiNotFound("assignment not found")
	}
	h.svcAudit(ctx, u, "assignment_promote", "assignment", id, nil)
	h.recomputeAllDrift(ctx)
	return nil
}

func (h *Hub) svcDeleteAssignment(ctx context.Context, u *User, id string) error {
	var serverID, groupID string
	err := h.store.pool.QueryRow(ctx, `
		DELETE FROM assignments WHERE id=$1
		RETURNING COALESCE(server_id::text,''), COALESCE(group_id::text,'')`, id).Scan(&serverID, &groupID)
	if err != nil {
		if errors.Is(err, pgxNoRows) {
			return apiNotFound("assignment not found")
		}
		return err
	}
	h.svcAudit(ctx, u, "assignment_delete", "assignment", id, map[string]any{"server_id": serverID, "group_id": groupID})
	h.recomputeAllDrift(ctx)
	return nil
}

func mustAssignments(ctx context.Context, h *Hub) []Assignment {
	a, _ := h.store.ListAssignments(ctx)
	return a
}

// ---------- commands ----------

type CommandInput struct {
	Type           string         `json:"type"`
	User           string         `json:"user,omitempty"`
	JobName        string         `json:"job_name,omitempty"`
	TemplateID     string         `json:"template_id,omitempty"`
	SoftEmail      string         `json:"soft_email,omitempty"`
	BackupDataPath string         `json:"backup_data_path,omitempty"`
	Filename       string         `json:"filename,omitempty"`
	Spec           map[string]any `json:"spec,omitempty"`
	Service        string         `json:"service,omitempty"`
	ServerID       string         `json:"server_id,omitempty"`
	DestinationID  string         `json:"destination_id,omitempty"`
	Destination    map[string]any `json:"destination,omitempty"`
	Name           string         `json:"name,omitempty"`
	BackupLocation string         `json:"backup_location,omitempty"`
	DiskLimit      string         `json:"disk_limit_percent,omitempty"`
	Provider       string         `json:"provider,omitempty"`
	AuthCode       string         `json:"auth_code,omitempty"`
}

// restartableServices is the allowlist for restart_service (hub side). The
// agent enforces the same list. No free shell: only these unit names.
var restartableServices = map[string]bool{
	"httpd": true, "apache2": true, "nginx": true, "lsws": true,
	"mysqld": true, "mariadb": true, "postgresql": true,
	"dovecot": true, "exim": true, "postfix": true,
	"crond": true, "cron": true, "named": true, "pure-ftpd": true, "proftpd": true,
}

// svcCreateCommand validates a command request, enforces the role whitelist
// and creates it as awaiting_confirm for destructive types.
func (h *Hub) svcCreateCommand(ctx context.Context, u *User, serverID string, in CommandInput) (Command, error) {
	srv, err := h.store.GetServer(ctx, serverID)
	if err != nil {
		return Command{}, err
	}
	typ := strings.TrimSpace(in.Type)
	if !proto.IsAllowedCommandType(typ) {
		return Command{}, errBadRequest("validation", "command type is not whitelisted")
	}
	if u != nil {
		switch {
		case roleCanAdmin(u.Role):
			// all commands
		case roleCanWrite(u.Role):
			if !operatorAllowedCommands[typ] {
				return Command{}, errForbidden("operator role may only run backup_now, restore_check and collect_state")
			}
		default:
			return Command{}, errForbidden("viewer role cannot run commands")
		}
	}
	args := map[string]any{}
	switch typ {
	case proto.CmdBackupNow:
		user := strings.TrimSpace(in.User)
		if user == "" {
			return Command{}, errBadRequest("validation", "user is required for backup_now")
		}
		args["user"] = user
	case proto.CmdEnableJob, proto.CmdDisableJob, proto.CmdDeleteJob, proto.CmdRunJob:
		job := strings.TrimSpace(in.JobName)
		if job == "" {
			return Command{}, errBadRequest("validation", "job_name is required for "+typ)
		}
		args["job_name"] = job
	case proto.CmdApplyTemplate:
		templateID := strings.TrimSpace(in.TemplateID)
		if templateID == "" {
			return Command{}, errBadRequest("validation", "template_id is required for apply_template")
		}
		t, err := h.store.GetTemplate(ctx, templateID)
		if err != nil || (t.ClientID != "" && t.ClientID != srv.ClientID) {
			return Command{}, apiNotFound("template not found for this client")
		}
		args["template_id"] = templateID
		args["template_name"] = t.Name
		args["job_name"] = jobNameOfSpec(t.Spec, t.Name)
		args["spec"] = t.Spec
	case proto.CmdRestartService:
		svc := strings.TrimSpace(in.Service)
		if !restartableServices[svc] {
			return Command{}, errBadRequest("validation", "service is not on the restart allowlist")
		}
		args["service"] = svc
	case proto.CmdServiceLogs:
		svc := strings.TrimSpace(in.Service)
		if !restartableServices[svc] {
			return Command{}, errBadRequest("validation", "service is not on the service allowlist")
		}
		args["service"] = svc
	case proto.CmdSaveJob:
		clean, err := sanitizeJobSpec(in.Spec)
		if err != nil {
			return Command{}, errBadRequest("validation", err.Error())
		}
		args["spec"] = clean
		args["job_name"] = clean["job_name"]
	case proto.CmdSettingsUpdate:
		args["soft_email"] = strings.TrimSpace(in.SoftEmail)
		args["backup_data_path"] = strings.TrimSpace(in.BackupDataPath)
		if args["soft_email"] == "" {
			return Command{}, errBadRequest("validation", "soft_email is required for settings_update")
		}
	case proto.CmdRestoreCheck, proto.CmdRestore:
		user := strings.TrimSpace(in.User)
		if user == "" {
			return Command{}, errBadRequest("validation", "user is required for "+typ)
		}
		args["user"] = user
		if f := strings.TrimSpace(in.Filename); f != "" {
			args["filename"] = f
		}
	case proto.CmdAddDestination:
		clean, err := sanitizeDestinationSpec(in.Destination)
		if err != nil {
			return Command{}, errBadRequest("validation", err.Error())
		}
		args["destination"] = clean
	case proto.CmdOAuthStart:
		provider := strings.TrimSpace(in.Provider)
		switch provider {
		case "gdrive", "dropbox", "onedrive":
		default:
			return Command{}, errBadRequest("validation", "provider must be gdrive, dropbox or onedrive for oauth_start")
		}
		name := strings.TrimSpace(in.Name)
		if !hubDestNameRe.MatchString(name) {
			return Command{}, errBadRequest("validation", "name is invalid for oauth_start")
		}
		loc := strings.TrimSpace(in.BackupLocation)
		if !hubDestPathRe.MatchString(loc) || strings.Contains(loc, "..") {
			return Command{}, errBadRequest("validation", "backup_location must be an absolute path without '..'")
		}
		lim := strings.TrimSpace(in.DiskLimit)
		if lim == "" {
			lim = "95"
		}
		if n, err := strconv.Atoi(lim); err != nil || n < 1 || n > 100 {
			return Command{}, errBadRequest("validation", "disk_limit_percent must be 1-100")
		}
		code := strings.TrimSpace(in.AuthCode)
		if len(code) > 4096 || (code != "" && !hubAuthCodeRe.MatchString(code)) {
			return Command{}, errBadRequest("validation", "auth_code has an invalid format")
		}
		args["provider"] = provider
		args["name"] = name
		args["backup_location"] = loc
		args["disk_limit_percent"] = lim
		if code != "" {
			args["auth_code"] = code
		}
	case proto.CmdTestDestination, proto.CmdDeleteDestination:
		dest := strings.TrimSpace(in.DestinationID)
		if !downloadServerIDRe.MatchString(dest) || strings.HasPrefix(dest, "-") || dest == "0" {
			return Command{}, errBadRequest("validation", "destination_id must be a positive remote backup server id for "+typ)
		}
		args["destination_id"] = dest
	case proto.CmdDownloadBackup:
		user := strings.TrimSpace(in.User)
		if user == "" || !backupDownloadUserRe.MatchString(user) {
			return Command{}, errBadRequest("validation", "a valid user is required for download_backup")
		}
		fn := strings.TrimSpace(in.Filename)
		if !downloadFilenameRe.MatchString(fn) {
			return Command{}, errBadRequest("validation", "filename is required and must be a plain archive name for download_backup")
		}
		sid := strings.TrimSpace(in.ServerID)
		if sid == "" {
			sid = "-1"
		}
		if !downloadServerIDRe.MatchString(sid) {
			return Command{}, errBadRequest("validation", "server_id must be an integer for download_backup")
		}
		args["user"] = user
		args["filename"] = fn
		args["server_id"] = sid
	}
	rawArgs := canonicalJSON(mustJSON(args))
	destructive := proto.IsDestructiveCommandType(typ)
	status := "pending"
	if destructive {
		status = "awaiting_confirm"
	}
	requestedBy := "admin"
	if u != nil && u.Username != "" {
		requestedBy = u.Username
	}
	var id string
	err = h.store.pool.QueryRow(ctx, `
		INSERT INTO commands(server_id, type, args, status, confirmed, confirmed_at, requested_by)
		VALUES ($1,$2,$3,$4,$5,CASE WHEN $5 THEN now() ELSE NULL END,$6) RETURNING id::text`,
		serverID, typ, rawArgs, status, !destructive, requestedBy).Scan(&id)
	if err != nil {
		return Command{}, err
	}
	h.svcAudit(ctx, u, "command_create", "command", id, map[string]any{
		"server_id": serverID, "type": typ, "args": args, "status": status,
	})
	list, _ := h.store.ListCommands(ctx, serverID, 50)
	for _, c := range list {
		if c.ID == id {
			return c, nil
		}
	}
	return Command{ID: id}, nil
}

func (h *Hub) svcConfirmCommand(ctx context.Context, u *User, cmdID string) error {
	var serverID string
	err := h.store.pool.QueryRow(ctx, `
		UPDATE commands SET status='pending', confirmed=true, confirmed_at=now()
		WHERE id=$1 AND status='awaiting_confirm' AND created_at > now() - make_interval(secs => $2)
		RETURNING server_id::text`, cmdID, h.commandTTL.Seconds()).Scan(&serverID)
	if errors.Is(err, pgxNoRows) {
		return errConflict("conflict", "command is not awaiting confirmation")
	}
	if err != nil {
		return err
	}
	h.svcAudit(ctx, u, "command_confirm", "command", cmdID, nil)
	return nil
}

func (h *Hub) svcCancelCommand(ctx context.Context, u *User, cmdID string) error {
	var serverID string
	err := h.store.pool.QueryRow(ctx, `
		UPDATE commands SET status='cancelled', finished_at=now()
		WHERE id=$1 AND status IN ('pending','awaiting_confirm') RETURNING server_id::text`, cmdID).Scan(&serverID)
	if err != nil {
		return errConflict("conflict", "command cannot be cancelled")
	}
	h.svcAudit(ctx, u, "command_cancel", "command", cmdID, nil)
	return nil
}
