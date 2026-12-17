package backuply

import (
	"strings"
	"testing"
)

func TestParseSettingsAllowlistAndRedaction(t *testing.T) {
	settingsRaw := `{"soft_email":" ops@example.test ","timezone":"Asia/Jakarta","off":0,"gzip":1,` +
		`"language":"english","max_allowed_packet":null,"mail_pass":"SMTP-SECRET","title":"Admin Panel",` +
		`"cookie_name":"BackuplyCookies1254","weird\u0000value":"x"}`
	emailRaw := `{"mail":1,"mail_server":"smtp.example.test","mail_port":"587","mail_user":"u",` +
		`"mail_pass":"SMTP-SECRET","notify_via_slack":1,"webhook_slack":"https://hooks.example/x",` +
		`"webhook_pushbullet_token":"PB-SECRET","time_taken":0.01}`
	out := ParseSettings([]byte(settingsRaw), []byte(emailRaw))

	if out["soft_email"] != "ops@example.test" || out["timezone"] != "Asia/Jakarta" || out["language"] != "english" {
		t.Fatalf("settings values wrong: %+v", out)
	}
	if out["mail_server"] != "smtp.example.test" || out["mail_port"] != "587" || out["notify_via_slack"] != float64(1) {
		t.Fatalf("email values wrong: %+v", out)
	}
	for _, secret := range []string{"mail_pass", "webhook_pushbullet_token", "title", "cookie_name", "weird\x00value"} {
		if _, ok := out[secret]; ok {
			t.Errorf("unexpected key %q in settings: %+v", secret, out)
		}
	}
	for k, v := range out {
		if s, ok := v.(string); ok && strings.Contains(s, "SECRET") {
			t.Errorf("secret leaked under %q", k)
		}
	}

	// Long values are truncated and invalid JSON yields an empty map.
	long := `{"off_message":"` + strings.Repeat("a", 500) + `"}`
	if got := ParseSettings([]byte(long), nil); len(got["off_message"].(string)) != 300 {
		t.Fatalf("off_message not truncated: %d", len(got["off_message"].(string)))
	}
	if got := ParseSettings([]byte("not json"), []byte("{}")); len(got) != 0 {
		t.Fatalf("invalid JSON produced %+v", got)
	}
}
