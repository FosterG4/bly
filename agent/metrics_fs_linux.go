//go:build linux

package main

import (
	"syscall"
	"unsafe"
)

// statfsInfo returns total/free bytes and inode totals for path.
func statfsInfo(path string) (total, free, files, ffree uint64, ok bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return 0, 0, 0, 0, false
	}
	bsize := uint64(st.Bsize)
	total = st.Blocks * bsize
	free = st.Bavail * bsize
	files = st.Files
	ffree = st.Ffree
	return total, free, files, ffree, true
}

// unameRelease returns the kernel release string.
func unameRelease() (string, error) {
	var u syscall.Utsname
	if err := syscall.Uname(&u); err != nil {
		return "", err
	}
	b := make([]byte, 0, len(u.Release))
	for _, c := range u.Release {
		if c == 0 {
			break
		}
		b = append(b, byte(c))
	}
	return string(b), nil
}

var _ = unsafe.Pointer(nil)
