//go:build !unix

package hostdisk

func statfs(string) Disk { return Disk{} }
