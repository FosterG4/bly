package backuply

import "testing"

func TestValidateDestinationSpec(t *testing.T) {
	good := map[string]any{"name": "Backup FTP", "type": "ftp", "hostname": "127.0.0.1", "port": "2121", "username": "u", "password": "p", "backup_location": "/backup"}
	if _, err := validateDestinationSpec(good); err != nil {
		t.Fatal(err)
	}
	cases := []map[string]any{
		{"name": "", "type": "ftp", "backup_location": "/b"},
		{"name": "x", "type": "nope", "backup_location": "/b"},
		{"name": "x", "type": "ftp", "hostname": "127.0.0.1", "port": "70000", "username": "u", "password": "p", "backup_location": "/b"},
		{"name": "x", "type": "ftp", "hostname": "127.0.0.1", "port": "21", "username": "u", "backup_location": "/b"},
		{"name": "x", "type": "ftp", "hostname": "127.0.0.1", "port": "21", "username": "u", "password": "p", "backup_location": "/a/../b"},
		{"name": "x", "type": "softaws", "backup_location": "/b"},
		{"name": "x", "type": "ftp", "backup_location": "/b", "evil": "1"},
	}
	for i, c := range cases {
		if _, err := validateDestinationSpec(c); err == nil {
			t.Errorf("case %d accepted", i)
		}
	}
}
