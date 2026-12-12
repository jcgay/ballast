// Package hostdisk reads free disk space and container log sizes from the
// Docker data root, when ballast runs on the Docker host with it mounted.
package hostdisk

import (
	"os"
	"path/filepath"
	"strings"
)

// Disk is the free and total space of the filesystem holding the data root.
type Disk struct {
	Free, Total uint64
	Known       bool
}

// Read returns the disk usage of dataRoot, Known=false if it cannot be read.
func Read(dataRoot string) Disk { return statfs(dataRoot) }

// LogSizes returns the size in bytes of each container's json log under
// dataRoot. A container whose log is missing or not a regular file is absent.
func LogSizes(dataRoot string, ids []string) map[string]int64 {
	sizes := make(map[string]int64, len(ids))
	for _, id := range ids {
		fi, err := os.Stat(filepath.Join(dataRoot, "containers", id, id+"-json.log"))
		if err == nil && fi.Mode().IsRegular() {
			sizes[id] = fi.Size()
		}
	}
	return sizes
}

// DataRoot picks the directory to read host data from: the flag if set, else
// Docker's root dir when the daemon is local (unix socket) and the directory
// is readable here and belongs to the daemon (its engine-id file, written since
// Docker 23.0, matches engineID), else "" (no host mode). Without that file the
// directory is trusted.
func DataRoot(flag, dockerRootDir, engineID string, endpointIsUnixSocket bool) string {
	if flag != "" {
		return flag
	}
	if !endpointIsUnixSocket || dockerRootDir == "" {
		return ""
	}
	if fi, err := os.Stat(dockerRootDir); err != nil || !fi.IsDir() {
		return ""
	}
	if b, err := os.ReadFile(filepath.Join(dockerRootDir, "engine-id")); err == nil && strings.TrimSpace(string(b)) != engineID {
		return ""
	}
	return dockerRootDir
}
