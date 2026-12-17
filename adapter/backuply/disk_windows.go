//go:build windows

package backuply

import (
	"syscall"
	"unsafe"

	"github.com/gbackup/gbackup/proto"
)

var (
	kernel32                 = syscall.NewLazyDLL("kernel32.dll")
	procGetDiskFreeSpaceExW  = kernel32.NewProc("GetDiskFreeSpaceExW")
)

func diskUsage(path string) (proto.DiskUsage, bool) {
	if path == "" {
		return proto.DiskUsage{}, false
	}
	probe := resolveExisting(path)
	p, err := syscall.UTF16PtrFromString(probe)
	if err != nil {
		return proto.DiskUsage{}, false
	}
	var freeAvail, total, free uint64
	r1, _, _ := procGetDiskFreeSpaceExW.Call(
		uintptr(unsafe.Pointer(p)),
		uintptr(unsafe.Pointer(&freeAvail)),
		uintptr(unsafe.Pointer(&total)),
		uintptr(unsafe.Pointer(&free)),
	)
	if r1 == 0 {
		return proto.DiskUsage{}, false
	}
	used := total - freeAvail
	if total < freeAvail {
		used = 0
	}
	return proto.DiskUsage{Path: path, TotalBytes: total, FreeBytes: freeAvail, UsedBytes: used}, true
}
