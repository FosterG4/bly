package backuply

import (
	"context"
	"net/http"
	"testing"
)

func TestParseBackupServersPage(t *testing.T) {
	page := []byte("<script>var backup_servers = {\"1\":{\"name\":\"GDRIVE GAANG\"},\"2\":{\"name\":\"Local\"}};\nvar x=1;</script>")
	list, ok := parseBackupServersPage(page)
	if !ok || len(list) != 2 {
		t.Fatalf("parse failed: ok=%v len=%d", ok, len(list))
	}
	if _, both := list["1"]; !both {
		t.Error("destination 1 missing")
	}
	if _, ok := parseBackupServersPage([]byte("<html>no list</html>")); ok {
		t.Error("missing list should not parse")
	}
	empty, ok := parseBackupServersPage([]byte("<script>var backup_servers = [];</script>"))
	if !ok || len(empty) != 0 {
		t.Errorf("empty [] list should parse as empty map: ok=%v len=%d", ok, len(empty))
	}
	if m, err := parseBackupServersJS("var backup_servers = [];"); err != nil || len(m) != 0 {
		t.Errorf("parseBackupServersJS empty []: err=%v len=%d", err, len(m))
	}
}

func TestPurgeWHMSession(t *testing.T) {
	var calls [][]string
	r := NewReal(Options{WhmPerlBin: "/usr/local/cpanel/3rdparty/bin/perl", Exec: func(ctx context.Context, name string, args ...string) (string, string, error) {
		calls = append(calls, append([]string{name}, args...))
		return "", "", nil
	}})
	r.purgeWHMSession("root:abcDEF123:create_user_session,deadbeef")
	if len(calls) != 1 {
		t.Fatalf("purge calls = %d, want 1", len(calls))
	}
	last := calls[0][len(calls[0])-1]
	if last != "root:abcDEF123:create_user_session,deadbeef" {
		t.Fatalf("session arg = %q", last)
	}
	if calls[0][0] != "/usr/local/cpanel/3rdparty/bin/perl" {
		t.Fatalf("perl bin = %q", calls[0][0])
	}
	// Shell metacharacters are refused before exec.
	r.purgeWHMSession("root:x; rm -rf /")
	if len(calls) != 1 {
		t.Fatalf("unsafe session name reached exec: %v", calls)
	}
	// Close runs purge exactly once.
	n := 0
	p := &panelBridge{tr: &http.Transport{}, purge: func() { n++ }}
	p.Close()
	p.Close()
	if n != 1 {
		t.Fatalf("Close purge count = %d, want 1", n)
	}
}
