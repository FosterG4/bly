package backuply

import (
	"context"
	"strings"
	"testing"
)

func TestParseBackupServersJS(t *testing.T) {
	page := `<script>var l={}; var backup_servers = {"1":{"name":"GDRIVE GAANG","type":"gdrive","backup_location":"/backup/test1","disk_limit_percent":95,"gdrive_token":"secret"}}; Object.entries(backup_servers)</script>`
	m, err := parseBackupServersJS(page)
	if err != nil {
		t.Fatal(err)
	}
	if m["1"]["name"] != "GDRIVE GAANG" || m["1"]["disk_limit_percent"].(interface{ String() string }).String() != "95" {
		t.Fatalf("unexpected parse: %#v", m)
	}
}

func TestDestinationValidation(t *testing.T) {
	r := &Real{opts: Options{}.withDefaults()}
	for _, id := range []string{"", "-1", "0", "1;id", "../1", "abc"} {
		if _, err := r.TestDestination(context.Background(), id); err == nil || !strings.Contains(err.Error(), "positive integer") {
			t.Errorf("TestDestination(%q) err = %v, want validation error", id, err)
		}
		if _, err := r.DeleteDestination(context.Background(), id); err == nil || !strings.Contains(err.Error(), "positive integer") {
			t.Errorf("DeleteDestination(%q) err = %v, want validation error", id, err)
		}
	}
}
