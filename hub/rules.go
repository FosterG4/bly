package main

import (
	"context"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
)

func certSerial(certPEM []byte) (string, error) {
	block, _ := pem.Decode(certPEM)
	if block == nil {
		return "", errors.New("invalid certificate")
	}
	c, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return "", err
	}
	return c.SerialNumber.Text(16), nil
}

// checkAssignment enforces tenant isolation, canary membership and unique job
// names per server. It returns the HTTP status to use with a non-nil error.
func (h *Hub) checkAssignment(ctx context.Context, templateID, groupID, serverID, canaryID string) (int, error) {
	return h.checkAssignmentWithName(ctx, templateID, groupID, serverID, canaryID, "")
}

// checkAssignmentWithName is checkAssignment, but treats the template's job
// name as overrideName when it is non-empty. Template edits use it to check a
// prospective job name before the new spec is stored.
func (h *Hub) checkAssignmentWithName(ctx context.Context, templateID, groupID, serverID, canaryID, overrideName string) (int, error) {
	return h.checkAssignmentFull(ctx, templateID, groupID, serverID, canaryID, overrideName, "")
}

// checkAssignmentIgnoring validates an assignment while ignoring the row that
// is being re-enabled or edited (so it does not conflict with itself).
func (h *Hub) checkAssignmentIgnoring(ctx context.Context, templateID, groupID, serverID, canaryID, ignoreID string) (int, error) {
	return h.checkAssignmentFull(ctx, templateID, groupID, serverID, canaryID, "", ignoreID)
}

func (h *Hub) checkAssignmentFull(ctx context.Context, templateID, groupID, serverID, canaryID, overrideName, ignoreID string) (int, error) {
	for _, id := range []string{templateID, groupID, serverID, canaryID} {
		if id != "" && !uuidRe.MatchString(id) {
			return 400, errors.New("invalid id")
		}
	}
	t, err := h.store.GetTemplate(ctx, templateID)
	if err != nil {
		return 404, errors.New("template not found")
	}
	var clientID string
	if serverID != "" {
		err = h.store.pool.QueryRow(ctx, `SELECT client_id::text FROM servers WHERE id=$1`, serverID).Scan(&clientID)
	} else {
		err = h.store.pool.QueryRow(ctx, `SELECT client_id::text FROM groups WHERE id=$1`, groupID).Scan(&clientID)
	}
	if err != nil {
		return 404, errors.New("target not found")
	}
	if t.ClientID != "" && t.ClientID != clientID {
		return 400, errors.New("template belongs to another client")
	}
	if canaryID != "" {
		var member bool
		if err := h.store.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM servers WHERE id=$1 AND group_id::text=$2)`, canaryID, groupID).Scan(&member); err != nil {
			return 500, err
		}
		if !member {
			return 400, errors.New("canary server must be a member of the target group")
		}
	}
	// Reject a second template that would manage the same job name.
	name := jobNameOfSpec(t.Spec, t.Name)
	if overrideName != "" {
		name = overrideName
	}
	assignments, err := h.store.ListAssignments(ctx)
	if err != nil {
		return 500, err
	}
	servers, err := h.store.ListServers(ctx, clientID)
	if err != nil {
		return 500, err
	}
	targets := func(group, server string, s Server) bool {
		return server == s.ID || (group != "" && group == s.GroupID)
	}
	for _, a := range assignments {
		if a.ID == ignoreID {
			continue
		}
		if !a.Enabled || jobNameOfSpec(a.Spec, a.TemplateName) != name {
			continue
		}
		for _, s := range servers {
			// Server-over-group is a deliberate override.
			if targets(groupID, serverID, s) && targets(a.GroupID, a.ServerID, s) && (serverID == "") == (a.ServerID == "") {
				return 409, fmt.Errorf("server %q already has job %q from template %q", s.Name, name, a.TemplateName)
			}
		}
	}
	return 0, nil
}

// checkTemplateAssignmentsForClient re-validates a template's existing
// assignments after its client scope changes. A client-scoped template may only
// have assignments whose target (server or group's servers) belongs to that
// client; making the template global is always allowed.
func (h *Hub) checkTemplateAssignmentsForClient(ctx context.Context, templateID, clientID string) error {
	if clientID == "" {
		return nil
	}
	rows, err := h.store.pool.Query(ctx, `
		SELECT COALESCE(s.client_id, g.client_id, '00000000-0000-0000-0000-000000000000')::text
		FROM assignments a
		LEFT JOIN servers s ON s.id = a.server_id
		LEFT JOIN groups g ON g.id = a.group_id
		WHERE a.template_id = $1
		  AND COALESCE(s.client_id, g.client_id)::text IS DISTINCT FROM $2
		LIMIT 1`, templateID, clientID)
	if err != nil {
		return err
	}
	defer rows.Close()
	var other string
	if rows.Next() {
		if err := rows.Scan(&other); err != nil {
			return err
		}
		return errConflict("conflict", "template is already assigned to another client's server or group; remove those assignments before changing its scope")
	}
	return rows.Err()
}

// checkTemplateNameConflicts rejects a template edit that would leave two
// enabled assignments managing the same job name on the same target (group or
// server). Direct server assignments and group assignments may share a name
// because the direct one deliberately overrides the group one.
func (h *Hub) checkTemplateNameConflicts(ctx context.Context, templateID, prospectiveName string) error {
	assignments, err := h.store.ListAssignments(ctx)
	if err != nil {
		return err
	}
	rows, err := h.store.pool.Query(ctx, `SELECT id::text, COALESCE(group_id::text,'') FROM servers`)
	if err != nil {
		return err
	}
	groupOf := map[string]string{}
	for rows.Next() {
		var sid, gid string
		if err := rows.Scan(&sid, &gid); err != nil {
			rows.Close()
			return err
		}
		groupOf[sid] = gid
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}
	overlap := func(a, b Assignment) bool {
		if a.ServerID != "" && b.ServerID != "" {
			return a.ServerID == b.ServerID
		}
		if a.GroupID != "" && b.GroupID != "" {
			return a.GroupID == b.GroupID
		}
		// One targets a server, the other a group: overlap when the server is
		// in the group.
		srv, grp := a.ServerID, b.GroupID
		if srv == "" {
			srv, grp = b.ServerID, a.GroupID
		}
		return groupOf[srv] != "" && groupOf[srv] == grp
	}
	for _, m := range assignments {
		if !m.Enabled || m.TemplateID != templateID {
			continue
		}
		for _, a := range assignments {
			if !a.Enabled || a.TemplateID == templateID || jobNameOfSpec(a.Spec, a.TemplateName) != prospectiveName {
				continue
			}
			if !overlap(m, a) {
				continue
			}
			// A direct server assignment deliberately overrides a group
			// assignment, matching checkAssignment.
			if (m.ServerID == "") != (a.ServerID == "") {
				continue
			}
			return errConflict("conflict", fmt.Sprintf("job name %q is already managed by template %q on the same target; rename the job or remove the other assignment first", prospectiveName, a.TemplateName))
		}
	}
	return nil
}
