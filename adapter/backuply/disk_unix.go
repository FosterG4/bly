//go:build !windows

package backuply

import (
	"syscall"

	"github.com/gbackup/gbackup/proto"
)

func diskUsage(path string) (proto.DiskUsage, bool) {
	if path == "" {
		return proto.DiskUsage{}, false
	}
	probe := resolveExisting(path)
	var fs syscall.Statfs_t
	if err := syscall.Statfs(probe, &fs); err != nil {
		return proto.DiskUsage{}, false
	}
	total := fs.Blocks * uint64(fs.Bsize)
	free := fs.Bavail * uint64(fs.Bsize)
	used := total - free
	return proto.DiskUsage{Path: path, TotalBytes: total, FreeBytes: free, UsedBytes: used}, true
}
