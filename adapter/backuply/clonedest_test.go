package backuply

import (
	"context"
	"testing"
)

func TestCloneDestinationValidation(t *testing.T) {
	r := &Real{opts: Options{}.withDefaults()}
	bad := [][4]string{
		{"", "n", "/b", "95"},
		{"-1", "n", "/b", "95"},
		{"abc", "n", "/b", "95"},
		{"1", "bad;name", "/b", "95"},
		{"1", "n", "../etc", "95"},
		{"1", "n", "/b", "200"},
	}
	for _, c := range bad {
		if _, err := r.CloneDestination(context.Background(), c[0], c[1], c[2], c[3]); err == nil {
			t.Errorf("CloneDestination(%q,%q,%q,%q) accepted bad input", c[0], c[1], c[2], c[3])
		}
	}
}
