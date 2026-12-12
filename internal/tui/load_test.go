package tui

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jcgay/ballast/internal/dockerhost"
	"github.com/jcgay/ballast/internal/testdaemon"
	"github.com/jcgay/ballast/internal/usage"
	"github.com/moby/moby/client"
)

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "usage", "testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func newLoader(t *testing.T, dataRoot string) *loader {
	t.Helper()
	url := testdaemon.New(t, "1.39", map[string]string{
		"/version":         `{"Version":"18.09.7","ApiVersion":"1.39"}`,
		"/info":            `{"DockerRootDir":"/var/lib/docker"}`,
		"/images/json":     fixture(t, "lists/images.json"),
		"/containers/json": fixture(t, "lists/containers.json"),
		"/volumes":         fixture(t, "lists/volumes.json"),
		"/system/df":       fixture(t, "df-1.39.json"),
	})
	cli, _, err := dockerhost.Connect(context.Background(), dockerhost.Endpoint{Host: "tcp://" + strings.TrimPrefix(url, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { cli.Close() })
	return &loader{ctx: context.Background(), src: cli, dataRoot: dataRoot}
}

func TestStartDFNeverTwice(t *testing.T) {
	l := newLoader(t, "")
	if l.startDF() == nil {
		t.Fatal("first startDF returned nil")
	}
	if !l.scanning {
		t.Fatal("not scanning after startDF")
	}
	if l.startDF() != nil {
		t.Fatal("second startDF must return nil while scanning")
	}
}

func TestDFErrorKeepsLastSnapshot(t *testing.T) {
	prev := usage.Snapshot{Totals: usage.Totals{Images: 42}}
	s := &state{snap: prev, loader: &loader{scanning: true}}
	boom := errors.New("df timed out")
	s.apply(dfDoneMsg{err: boom})
	if s.snap.Totals.Images != 42 || s.snap.Partial {
		t.Errorf("snapshot replaced: %+v", s.snap)
	}
	if !errors.Is(s.lastErr, boom) || s.loader.scanning {
		t.Errorf("lastErr=%v scanning=%v", s.lastErr, s.loader.scanning)
	}
	s.apply(dfDoneMsg{snap: usage.Snapshot{Totals: usage.Totals{Images: 7}}})
	if s.snap.Totals.Images != 7 || s.lastErr != nil {
		t.Errorf("success must replace and clear: %+v %v", s.snap.Totals, s.lastErr)
	}
}

func TestPartialNeverReplacesFull(t *testing.T) {
	s := &state{snap: usage.Snapshot{At: time.Now()}, loader: &loader{}}
	s.apply(listsLoadedMsg{snap: usage.Snapshot{Partial: true}})
	if s.snap.Partial {
		t.Fatal("full snapshot replaced by partial")
	}
}

func TestTickWhileScanning(t *testing.T) {
	s := &state{loader: &loader{scanning: true}}
	if s.apply(tickMsg(time.Now())) == nil {
		t.Error("no next tick while scanning")
	}
	s.loader.scanning = false
	if s.apply(tickMsg(time.Now())) != nil {
		t.Error("tick continues after scan")
	}
}

func TestEnrichLogSizes(t *testing.T) {
	root := t.TempDir()
	l := newLoader(t, root)
	msg := l.loadLists()().(listsLoadedMsg)
	if msg.err != nil || len(msg.snap.Containers) == 0 {
		t.Fatalf("%+v", msg)
	}
	id := msg.snap.Containers[0].ID
	if err := os.MkdirAll(filepath.Join(root, "containers", id), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "containers", id, id+"-json.log"), make([]byte, 1234), 0o644); err != nil {
		t.Fatal(err)
	}
	got := l.loadLists()().(listsLoadedMsg).snap.Containers[0].LogSize
	if got != 1234 {
		t.Errorf("LogSize = %d", got)
	}
	l.dataRoot = ""
	for _, c := range l.loadLists()().(listsLoadedMsg).snap.Containers {
		if c.LogSize != -1 {
			t.Errorf("no dataRoot: LogSize = %d", c.LogSize)
		}
	}
}

func TestListsThenDF(t *testing.T) {
	l := newLoader(t, "")
	s := &state{loader: l}
	s.apply(l.loadLists()())
	if !s.snap.Partial || len(s.snap.Images) == 0 {
		t.Fatalf("first snapshot: %+v", s.snap)
	}
	var done dfDoneMsg
	done = l.startDF()().(dfDoneMsg)
	s.apply(done)
	if done.err != nil || s.snap.Partial || s.snap.BuildCache == nil || l.scanning {
		t.Errorf("after df: err=%v partial=%v cache=%d scanning=%v", done.err, s.snap.Partial, len(s.snap.BuildCache), l.scanning)
	}
}

var _ Source = (*client.Client)(nil)
