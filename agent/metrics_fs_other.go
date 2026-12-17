//go:build !linux

package main

// statfsInfo is only implemented on Linux; other platforms report unavailable.
func statfsInfo(string) (total, free, files, ffree uint64, ok bool) {
	return 0, 0, 0, 0, false
}

// unameRelease is only implemented on Linux.
func unameRelease() (string, error) {
	return "", nil
}
