package hostdisk

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReadTempDir(t *testing.T) {
	d := Read(t.TempDir())
	if !d.Known || d.Total == 0 || d.Free > d.Total {
		t.Fatalf("Read(tempdir) = %+v", d)
	}
}

func TestReadMissing(t *testing.T) {
	if d := Read(filepath.Join(t.TempDir(), "nope")); d.Known {
		t.Fatalf("Read(missing) = %+v, want Known=false", d)
	}
}

func TestLogSizes(t *testing.T) {
	root := t.TempDir()
	a, b, c, d := strings.Repeat("a", 64), strings.Repeat("b", 64), strings.Repeat("c", 64), strings.Repeat("d", 64)
	write := func(id string, n int) {
		dir := filepath.Join(root, "containers", id)
		os.MkdirAll(dir, 0o755)
		os.WriteFile(filepath.Join(dir, id+"-json.log"), make([]byte, n), 0o644)
	}
	write(a, 1234)
	write(b, 0)
	// c has a directory in place of the log: not a regular file
	os.MkdirAll(filepath.Join(root, "containers", c, c+"-json.log"), 0o755)
	// d has no log at all
	got := LogSizes(root, []string{a, b, c, d})
	if len(got) != 2 || got[a] != 1234 || got[b] != 0 {
		t.Fatalf("LogSizes = %v", got)
	}
	if _, ok := got[b]; !ok {
		t.Fatal("empty log must be present")
	}
}

func TestDataRoot(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "f")
	os.WriteFile(file, nil, 0o644)
	same := t.TempDir()
	os.WriteFile(filepath.Join(same, "engine-id"), []byte("ABCD:1234\n"), 0o644)
	tests := []struct {
		name, flag, root, engineID string
		unix                       bool
		want                       string
	}{
		{"flag wins", "/flag", dir, "", true, "/flag"},
		{"flag wins over tcp", "/flag", dir, "", false, "/flag"},
		{"flag wins over another engine", "/flag", same, "other", true, "/flag"},
		{"unix readable", "", dir, "ABCD:1234", true, dir},
		{"tcp endpoint", "", dir, "", false, ""},
		{"unreadable", "", filepath.Join(dir, "nope"), "", true, ""},
		{"not a directory", "", file, "", true, ""},
		{"empty root dir", "", "", "", true, ""},
		{"same engine id", "", same, "ABCD:1234", true, same},
		{"other engine id", "", same, "WXYZ:9999", true, ""},
		{"no engine-id file", "", dir, "ABCD:1234", true, dir},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := DataRoot(tt.flag, tt.root, tt.engineID, tt.unix); got != tt.want {
				t.Fatalf("got %q, want %q", got, tt.want)
			}
		})
	}
}
