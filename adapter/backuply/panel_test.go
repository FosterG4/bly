package backuply

import "testing"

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
