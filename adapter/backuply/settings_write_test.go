package backuply

import (
	"context"
	"testing"
)

func TestParseSettingsForm(t *testing.T) {
	page := `<html><body><form name="editsettings" method="post" action="">
<input type="text" name="soft_email" value="" />
<input type="text" name="timezone" value="Asia/Jakarta" />
<input type="checkbox" name="disable_success_mail" value="1" checked />
<input type="checkbox" name="off" value="1" />
<select name="time_format"><option value="a">A</option><option value="b" selected>B</option></select>
<textarea name="off_message"> hello </textarea>
<input type="submit" name="editsettings" value="Edit Settings"/>
</form><form name="other"><input name="x" value="y"></form></body></html>`
	v, err := parseSettingsForm(page)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"soft_email": "", "timezone": "Asia/Jakarta", "disable_success_mail": "1",
		"time_format": "b", "off_message": "hello", "editsettings": "Edit Settings",
	}
	for k, w := range want {
		if got := v.Get(k); got != w {
			t.Errorf("%s = %q, want %q", k, got, w)
		}
	}
	if v.Has("off") {
		t.Error("unchecked checkbox should not be submitted")
	}
	if v.Has("x") {
		t.Error("field from another form leaked")
	}
}

func TestSettingsWriteValidation(t *testing.T) {
	r := &Real{opts: Options{}.withDefaults()}
	if err := r.updateSettingsViaPanel(context.Background(), "not-an-email", ""); err == nil {
		t.Error("bad email accepted")
	}
	if err := r.updateSettingsViaPanel(context.Background(), "a@b.co", "../../etc"); err == nil {
		t.Error("bad path accepted")
	}
}
