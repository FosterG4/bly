package main

import "testing"

func TestSanitizeDestinationSpec(t *testing.T) {
	ok := map[string]any{
		"name": "Backup FTP", "type": "ftp", "hostname": "127.0.0.1", "port": "2121",
		"username": "u", "password": "p", "backup_location": "/backup", "disk_limit_percent": 95,
	}
	clean, err := sanitizeDestinationSpec(ok)
	if err != nil {
		t.Fatal(err)
	}
	if clean["disk_limit_percent"] != "95" || clean["password"] != "p" {
		t.Fatalf("clean = %#v", clean)
	}
	bad := []map[string]any{
		{"name": "x", "type": "ftp", "backup_location": "/b", "password": "p", "extra": "1"},
		{"name": "x;rm", "type": "ftp", "backup_location": "/b"},
		{"name": "x", "type": "smb", "backup_location": "/b"},
		{"name": "x", "type": "ftp", "backup_location": "../etc"},
		{"name": "x", "type": "ftp", "backup_location": "/b", "password": "a\nb"},
		{"name": "x", "type": "ftp", "backup_location": "/b", "disk_limit_percent": "200"},
	}
	for i, m := range bad {
		if _, err := sanitizeDestinationSpec(m); err == nil {
			t.Errorf("case %d accepted: %#v", i, m)
		}
	}
}
