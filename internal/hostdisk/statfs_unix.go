//go:build unix

package hostdisk

import "golang.org/x/sys/unix"

func statfs(path string) Disk {
	var s unix.Statfs_t
	if err := unix.Statfs(path, &s); err != nil {
		return Disk{}
	}
	// field types differ between linux and darwin
	bsize := uint64(s.Bsize)
	// Like df: blocks reserved for root (ext4 keeps 5%) count as neither free nor used,
	// so Total-Free is the used space and its share is df's Use%.
	return Disk{Free: uint64(s.Bavail) * bsize, Total: (uint64(s.Blocks) - uint64(s.Bfree) + uint64(s.Bavail)) * bsize, Known: true}
}
