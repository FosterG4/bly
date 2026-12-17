package backuply

import "testing"

func TestParseOSRelease(t *testing.T) {
	cases := []struct{ in, want string }{
		{"NAME=\"AlmaLinux\"\nVERSION_ID=\"10.3\"\nPRETTY_NAME=\"AlmaLinux 10.3 (Mauve Lion)\"\n", "AlmaLinux 10.3 (Mauve Lion)"},
		{"NAME=Ubuntu\nVERSION_ID=\"24.04\"\n", "Ubuntu 24.04"},
		{"NAME=Alpine\n", "Alpine"},
		{"", ""},
	}
	for _, c := range cases {
		if got := parseOSRelease(c.in); got != c.want {
			t.Errorf("parseOSRelease(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}
