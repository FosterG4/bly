package backuply

import (
	"context"
	"testing"
)

func TestStartOAuthValidation(t *testing.T) {
	r := &Real{opts: Options{}.withDefaults()}
	bad := [][4]string{
		{"smb", "n", "/b", "95"},
		{"gdrive", "bad;name", "/b", "95"},
		{"gdrive", "n", "../etc", "95"},
		{"dropbox", "n", "/b", "200"},
	}
	for _, c := range bad {
		if _, err := r.StartOAuth(context.Background(), c[0], c[1], c[2], c[3], ""); err == nil {
			t.Errorf("StartOAuth(%q,%q,%q,%q) accepted bad input", c[0], c[1], c[2], c[3])
		}
	}
	if _, err := r.StartOAuth(context.Background(), "dropbox", "n", "/b", "95", "bad code!"); err == nil {
		t.Error("StartOAuth accepted a malformed Dropbox auth code")
	}
}
