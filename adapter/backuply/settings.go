package backuply

import (
	"context"
	"encoding/json"
	"strings"
)

// Allowlists for the read-only Backuply settings payloads. Only keys listed
// here reach the hub; credentials (mail_pass, webhook_pushbullet_token) are
// never in the output even though Backuply returns them.
var settingsAllow = map[string]bool{
	"soft_email":             true,
	"from_email":             true,
	"timezone":               true,
	"language":               true,
	"off":                    true,
	"off_subject":            true,
	"off_message":            true,
	"off_panel_link":         true,
	"gzip":                   true,
	"download_storage_limit": true,
	"max_allowed_packet":     true,
	"sftp_timeout":           true,
}

var emailAllow = map[string]bool{
	"mail":                  true,
	"mail_server":           true,
	"mail_port":             true,
	"mail_user":             true,
	"notify_via_slack":      true,
	"notify_via_discord":    true,
	"notify_via_custom":     true,
	"notify_via_pushbullet": true,
	"webhook_slack":         true,
	"webhook_discord":       true,
	"webhook_custom":        true,
}

// ParseSettings merges `backuply --api act=settings` and `act=email` JSON into
// a small sanitized map for the dashboard Settings tab.
func ParseSettings(settingsRaw, emailRaw []byte) map[string]any {
	out := map[string]any{}
	add := func(raw []byte, allow map[string]bool) {
		if len(raw) == 0 {
			return
		}
		var m map[string]any
		if err := json.Unmarshal(raw, &m); err != nil {
			return
		}
		for k, v := range m {
			if !allow[k] {
				continue
			}
			switch x := v.(type) {
			case string:
				x = strings.TrimSpace(strings.Map(func(r rune) rune {
					if r < 0x20 {
						return -1
					}
					return r
				}, x))
				if len(x) > 300 {
					x = x[:300]
				}
				out[k] = x
			case float64, bool, nil:
				out[k] = x
			}
		}
	}
	add(settingsRaw, settingsAllow)
	add(emailRaw, emailAllow)
	return out
}

// collectSettings reads the current Backuply global settings and notification
// (email/webhook) settings. Both are read-only: calling act=settings or
// act=email without editsettings/editemailsettings returns the current values.
// Reading is optional; a failure is reported as a warning by the caller.
func (r *Real) collectSettings(ctx context.Context) (map[string]any, error) {
	sOut, _, sErr := r.run(ctx, "--api", "act=settings")
	eOut, _, eErr := r.run(ctx, "--api", "act=email")
	if sErr != nil && eErr != nil {
		return nil, sErr
	}
	return ParseSettings([]byte(sOut), []byte(eOut)), nil
}
