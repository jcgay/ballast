package tui

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/jcgay/ballast/internal/clean"
	"github.com/jcgay/ballast/internal/dockerhost"
	"github.com/jcgay/ballast/internal/hostdisk"
	"github.com/jcgay/ballast/internal/usage"
)

var update = flag.Bool("update", false, "rewrite the golden files")

var now = time.Date(2026, 12, 12, 10, 0, 0, 0, time.UTC)

const (
	gb = 1_000_000_000
	mb = 1_000_000
)

// snapshot is a synthetic host: a web project, one protected database, a
// repository with many versions, one unused volume and some build cache.
func snapshot(prot usage.Protection) usage.Snapshot {
	day := 24 * time.Hour
	img := func(id, tag string, size, shared int64, age time.Duration, users ...string) usage.Object {
		o := usage.Object{Kind: usage.KindImage, ID: "sha256:" + id, Name: tag, Size: size, Shared: shared, Unique: size - shared,
			Created: now.Add(-age), Users: users, InUse: len(users) > 0, LogSize: -1}
		if tag == "<none>" {
			o.Dangling = true
		} else {
			o.Tags = []string{tag}
		}
		return o
	}
	s := usage.Snapshot{
		Images: []usage.Object{
			img("a1a1a1a1a1a1a1", "shop/web:1.5.0", 2_100*mb, 900*mb, 2*day, "web-1"),
			img("a2a2a2a2a2a2a2", "shop/web:1.4.0", 2_000*mb, 900*mb, 9*day),
			img("a3a3a3a3a3a3a3", "shop/web:1.3.0", 1_900*mb, 900*mb, 20*day),
			img("a4a4a4a4a4a4a4", "shop/web:1.2.0", 1_800*mb, 900*mb, 30*day),
			img("a5a5a5a5a5a5a5", "shop/web:1.1.0", 1_700*mb, 900*mb, 40*day),
			img("b1b1b1b1b1b1b1", "base/store:16", 400*mb, 0, 60*day, "store-1"),
			img("c1c1c1c1c1c1c1", "<none>", 700*mb, 0, 3*day),
		},
		Containers: []usage.Object{
			{Kind: usage.KindContainer, ID: "d1d1d1d1d1d1", Name: "web-1", Project: "shop", Size: 1_200 * mb, Unique: -1, Shared: -1,
				Created: now.Add(-2 * day), State: "running", InUse: true, ImageID: "sha256:a1a1a1a1a1a1a1", LogSize: -1},
			{Kind: usage.KindContainer, ID: "d2d2d2d2d2d2", Name: "store-1", Project: "shop", Size: 50 * mb, Unique: -1, Shared: -1,
				Created: now.Add(-60 * day), State: "running", InUse: true, ImageID: "sha256:b1b1b1b1b1b1b1", Volumes: []string{"store-data"},
				Labels: map[string]string{usage.ProtectLabel: "true"}, LogSize: -1},
			{Kind: usage.KindContainer, ID: "d3d3d3d3d3d3", Name: "migrate-old", Size: 300 * mb, Unique: -1, Shared: -1,
				Created: now.Add(-5 * day), State: "exited", ImageID: "sha256:a2a2a2a2a2a2a2", LogSize: -1},
		},
		Volumes: []usage.Object{
			{Kind: usage.KindVolume, ID: "store-data", Name: "store-data", Project: "shop", Size: 3_100 * mb, Unique: -1, Shared: -1,
				Created: now.Add(-60 * day), InUse: true, Users: []string{"store-1"}, LogSize: -1},
			{Kind: usage.KindVolume, ID: "scratch-cache", Name: "scratch-cache", Size: 2_400 * mb, Unique: -1, Shared: -1,
				Created: now.Add(-50 * day), LogSize: -1},
		},
		BuildCache: []usage.Object{
			{Kind: usage.KindBuildCache, ID: "e1", Name: "mount / from exec npm ci", Size: 900 * mb, Unique: -1, Shared: -1,
				Created: now.Add(-10 * day), LastUsed: now.Add(-3 * day), LogSize: -1},
			{Kind: usage.KindBuildCache, ID: "e2", Name: "[2/5] COPY . .", Size: 150 * mb, Unique: -1, Shared: -1,
				Created: now.Add(-1 * day), LastUsed: now.Add(-2 * time.Hour), InUse: true, LogSize: -1},
		},
		Totals: usage.Totals{Images: 6_900 * mb, Containers: 1_550 * mb, Volumes: 5_500 * mb, BuildCache: 1_050 * mb},
		At:     now.Add(-2 * time.Minute),
	}
	prot.Apply(&s)
	usage.DetectProblems(&s, usage.DefaultThresholds)
	return s
}

// partial is what the lists give before /system/df returns.
func partial() usage.Snapshot {
	s := snapshot(usage.Protection{})
	for i := range s.Containers {
		s.Containers[i].Size = -1
	}
	for i := range s.Volumes {
		s.Volumes[i].Size = -1
	}
	s.BuildCache = nil
	s.Totals = usage.Totals{Images: 10_600 * mb}
	s.Partial = true
	usage.DetectProblems(&s, usage.DefaultThresholds)
	return s
}

var srv = dockerhost.Server{Name: "build-host", Host: "tcp://build-host.example:2376", Version: "20.10.24"}

func newTestModel(t *testing.T, w, h int, s usage.Snapshot) *model {
	t.Helper()
	m := New(nil, srv, usage.Protection{}, "").(*model)
	m.now = func() time.Time { return now }
	send(m, tea.WindowSizeMsg{Width: w, Height: h})
	send(m, dfDoneMsg{snap: s})
	return m
}

func send(m *model, msgs ...tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	for _, msg := range msgs {
		_, cmd = m.Update(msg)
	}
	return cmd
}

func key(s string) tea.Msg {
	switch s {
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEsc}
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "tab":
		return tea.KeyPressMsg{Code: tea.KeyTab}
	case "backspace":
		return tea.KeyPressMsg{Code: tea.KeyBackspace}
	case "pgdown":
		return tea.KeyPressMsg{Code: tea.KeyPgDown}
	case "pgup":
		return tea.KeyPressMsg{Code: tea.KeyPgUp}
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	}
	r := []rune(s)[0]
	return tea.KeyPressMsg{Code: r, Text: s}
}

func keys(m *model, ks ...string) tea.Cmd {
	var cmd tea.Cmd
	for _, k := range ks {
		cmd = send(m, key(k))
	}
	return cmd
}

func typeText(m *model, s string) {
	for _, r := range s {
		send(m, key(string(r)))
	}
}

func screen(m *model) string { return ansi.Strip(m.View().Content) }

func golden(t *testing.T, name, got string) {
	t.Helper()
	path := filepath.Join("testdata", name+".golden")
	if *update {
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if got != string(want) {
		t.Errorf("%s differs from the golden file\n--- got ---\n%s\n--- want ---\n%s", name, got, want)
	}
}

func assertFits(t *testing.T, got string, w, h int) {
	t.Helper()
	lines := strings.Split(got, "\n")
	if len(lines) > h {
		t.Errorf("%d lines, terminal has %d", len(lines), h)
	}
	for _, l := range lines {
		if ansi.StringWidth(l) > w {
			t.Errorf("line wider than %d: %q", w, l)
		}
	}
}

func TestHome(t *testing.T) {
	m := newTestModel(t, 80, 24, snapshot(usage.Protection{}))
	got := screen(m)
	assertFits(t, got, 80, 24)
	golden(t, "home_80x24", got)
}

func TestImagesOpen(t *testing.T) {
	m := newTestModel(t, 80, 24, snapshot(usage.Protection{}))
	keys(m, "enter")
	got := screen(m)
	assertFits(t, got, 80, 24)
	golden(t, "images_open", got)
}

func TestConfirmUnused(t *testing.T) {
	m := newTestModel(t, 80, 24, snapshot(usage.Protection{}))
	keys(m, "c", "down", "down", "enter")
	got := screen(m)
	assertFits(t, got, 80, 24)
	golden(t, "confirm_unused", got)
}

// openVolumes selects the unused volume scratch-cache.
func openVolumes(m *model) {
	keys(m, "down", "enter", "down")
}

func TestConfirmVolumeTyped(t *testing.T) {
	m := newTestModel(t, 80, 24, snapshot(usage.Protection{}))
	openVolumes(m)
	keys(m, "d")
	typeText(m, "scratch-ca")
	got := screen(m)
	assertFits(t, got, 80, 24)
	golden(t, "confirm_volume_typed", got)
}

func TestVolumeDeleteNeedsExactName(t *testing.T) {
	m := newTestModel(t, 80, 24, snapshot(usage.Protection{}))
	openVolumes(m)
	keys(m, "d", "y")
	if m.screen != scrConfirm {
		t.Fatalf("y must not confirm a volume deletion, screen %v", m.screen)
	}
	keys(m, "backspace") // the y went into the name input
	typeText(m, "scratch-cach")
	if cmd := keys(m, "enter"); cmd != nil || m.screen != scrConfirm {
		t.Fatal("enter ran with an incomplete name")
	}
	typeText(m, "ee")
	keys(m, "backspace")
	if cmd := keys(m, "enter"); cmd == nil || m.screen != scrRunning {
		t.Fatalf("exact name did not run, screen %v", m.screen)
	}
}

func TestReportWithRefusal(t *testing.T) {
	m := newTestModel(t, 80, 24, snapshot(usage.Protection{}))
	keys(m, "c", "down", "down", "enter", "y")
	s := m.snap.Images
	send(m, cleanDoneMsg(clean.Report{
		Results: []clean.Result{
			{Object: s[1], Outcome: clean.Removed},
			{Object: s[2], Outcome: clean.Failed, Reason: "Error response from daemon: conflict: unable to remove repository reference \"shop/web:1.3.0\" (must force) - container 0a1b2c3d4e5f is using its referenced image 1a2b3c4d5e6f"},
			{Object: s[3], Outcome: clean.AlreadyGone},
			{Object: s[4], Outcome: clean.Skipped, Reason: "in use by web-2"},
		},
		Reclaimed: 1_100 * mb,
	}))
	got := screen(m)
	assertFits(t, got, 80, 24)
	golden(t, "report_with_refusal", got)

	cmd := keys(m, "x")
	if m.screen != scrList || cmd == nil || !m.loader.scanning {
		t.Errorf("any key after the report must rescan: screen %v scanning %v", m.screen, m.loader.scanning)
	}
}

func partialModel(t *testing.T) *model {
	m := New(nil, srv, usage.Protection{}, "").(*model)
	m.now = func() time.Time { return now }
	m.loader.scanning, m.loader.started = true, now.Add(-42*time.Second)
	send(m, tea.WindowSizeMsg{Width: 80, Height: 24}, listsLoadedMsg{snap: partial()})
	return m
}

func TestPartialHome(t *testing.T) {
	m := partialModel(t)
	got := screen(m)
	assertFits(t, got, 80, 24)
	golden(t, "partial_home", got)
}

func TestPartialMenuDisabled(t *testing.T) {
	m := partialModel(t)
	keys(m, "c")
	got := screen(m)
	assertFits(t, got, 80, 24)
	golden(t, "partial_menu", got)
	keys(m, "enter")
	if m.screen != scrMenu {
		t.Errorf("a cleanup was chosen while df runs, screen %v", m.screen)
	}
}

func TestSmallTerminalLongTag(t *testing.T) {
	s := snapshot(usage.Protection{})
	long := "registry.example:5000/" + strings.Repeat("very-long-name-", 12) + ":" + strings.Repeat("x", 20)
	s.Images[0].Name, s.Images[0].Tags = long, []string{long}
	m := newTestModel(t, 60, 20, s)
	assertFits(t, screen(m), 60, 20)
	keys(m, "enter")
	got := screen(m)
	assertFits(t, got, 60, 20)
	golden(t, "home_60x20", got)
	keys(m, "tab")
	assertFits(t, screen(m), 60, 20)
	keys(m, "esc", "c", "down", "down", "enter")
	assertFits(t, screen(m), 60, 20)
}

func TestNoColorHasGlyphs(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	m := New(nil, srv, usage.Protection{}, "").(*model)
	m.now = func() time.Time { return now }
	send(m, tea.WindowSizeMsg{Width: 80, Height: 24}, dfDoneMsg{snap: snapshot(usage.Protection{})})
	keys(m, "enter")
	var selected string
	for _, l := range strings.Split(screen(m), "\n") {
		if strings.Contains(l, "shop/web:1.5.0") {
			selected = l
		}
	}
	if !strings.HasPrefix(selected, "▸") {
		t.Errorf("selected line has no ▸: %q", selected)
	}
	if !strings.Contains(screen(m), "base/store:16") || !strings.Contains(screen(m), "[protected]") {
		t.Errorf("protected image has no [protected]:\n%s", screen(m))
	}
	if !strings.Contains(screen(m), "⚠") {
		t.Errorf("problems have no ⚠:\n%s", screen(m))
	}
}

func TestDeleteRefusedShowsMessage(t *testing.T) {
	m := newTestModel(t, 80, 24, snapshot(usage.Protection{}))
	keys(m, "down", "enter") // volumes; store-data is used and protected
	keys(m, "d")
	if m.screen != scrList || !strings.Contains(screen(m), "cannot delete store-data: protected") {
		t.Errorf("no refusal line:\n%s", screen(m))
	}
}

func TestSelectionSurvivesRescan(t *testing.T) {
	m := newTestModel(t, 80, 24, snapshot(usage.Protection{}))
	keys(m, "enter", "down", "down")
	want := m.selected().Object.ID
	s := snapshot(usage.Protection{})
	s.Images = append([]usage.Object{{Kind: usage.KindImage, ID: "sha256:ff", Name: "new/big:1", Size: 9 * gb, Unique: 9 * gb}}, s.Images...)
	send(m, dfDoneMsg{snap: s})
	if got := m.selected(); got == nil || got.Object == nil || got.Object.ID != want {
		t.Errorf("selection moved to %+v, want %s", got, want)
	}
}

func TestRescanStartsOneTickChain(t *testing.T) {
	m := newTestModel(t, 80, 24, snapshot(usage.Protection{}))
	if keys(m, "r") == nil || !m.loader.scanning {
		t.Fatal("r did not start a scan")
	}
	if keys(m, "r") != nil {
		t.Error("second r while scanning must start nothing")
	}
}

// Two dangling images are both "<none>": the short ID tells them apart, and
// the command shown is the one ballast runs.
func TestDanglingConfirmAndReportShowShortID(t *testing.T) {
	s := snapshot(usage.Protection{})
	s.Images = append(s.Images, usage.Object{Kind: usage.KindImage, ID: "sha256:c2c2c2c2c2c2c2c2", Name: "<none>", Dangling: true,
		Size: 100 * mb, Unique: 100 * mb, Created: now.Add(-4 * 24 * time.Hour), LogSize: -1})
	m := newTestModel(t, 80, 24, s)
	keys(m, "c", "down", "enter")
	got := screen(m)
	for _, want := range []string{"<none> c1c1c1c1c1c1", "<none> c2c2c2c2c2c2", "docker rmi c1c1c1c1c1c1\n", "docker rmi c2c2c2c2c2c2\n"} {
		if !strings.Contains(got+"\n", want) {
			t.Errorf("confirmation lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "prune") {
		t.Errorf("confirmation shows a command ballast does not run:\n%s", got)
	}
	keys(m, "y")
	send(m, cleanDoneMsg(clean.Report{Results: []clean.Result{{Object: m.plan.Objects[0], Outcome: clean.Removed}}}))
	if got := screen(m); !strings.Contains(got, "removed       <none> c1c1c1c1c1c1") {
		t.Errorf("report lacks the short ID:\n%s", got)
	}
}

// ballast removes every tag of an image, so the confirmation lists them all.
func TestConfirmListsEveryTagOfAnImage(t *testing.T) {
	s := snapshot(usage.Protection{})
	s.Images = append(s.Images, usage.Object{Kind: usage.KindImage, ID: "sha256:f1f1f1f1f1f1f1", Name: "tools/lint:2", Tags: []string{"tools/lint:2", "tools/lint:latest", "mirror/lint:2"},
		Size: 100 * mb, Unique: 100 * mb, Created: now.Add(-30 * 24 * time.Hour), LogSize: -1})
	m := newTestModel(t, 80, 24, s)
	keys(m, "c", "down", "down", "enter")
	got := screen(m)
	for _, want := range []string{"tools/lint:2", "tools/lint:latest", "mirror/lint:2"} {
		if strings.Count(got, want) < 2 { // once in the list, once in the command
			t.Errorf("confirmation does not list %q for the image:\n%s", want, got)
		}
	}
}

func TestDetailsSayWhyAnObjectIsProtected(t *testing.T) {
	m := newTestModel(t, 80, 24, snapshot(usage.Protection{}))
	keys(m, "down", "enter", "tab") // store-data
	if got := screen(m); !strings.Contains(got, "protection used by protected container store-1") {
		t.Errorf("no protection reason in the details:\n%s", got)
	}
	keys(m, "esc")
	if strings.Contains(screen(m), "used by protected container") {
		t.Errorf("the list must keep the short marker only:\n%s", screen(m))
	}
}

// A running container has no user: the line is left out instead of
// printing "in use" as if it were a name.
func TestDetailsOmitUsedByWithoutUsers(t *testing.T) {
	m := newTestModel(t, 80, 24, snapshot(usage.Protection{}))
	keys(m, "down", "down", "enter", "tab") // containers, web-1
	got := screen(m)
	if !strings.Contains(got, "web-1") || !strings.Contains(got, "state      running") {
		t.Fatalf("not on the running container:\n%s", got)
	}
	if strings.Contains(got, "used by") {
		t.Errorf("used by line without a user:\n%s", got)
	}
}

// The rule line names the list ("by type · sorted by size"): behind the menu
// and the confirmation it would describe something that is not on screen.
func TestMenuAndConfirmDoNotShowTheListRule(t *testing.T) {
	m := newTestModel(t, 80, 24, snapshot(usage.Protection{}))
	keys(m, "c")
	got := screen(m)
	if !strings.Contains(got, "── Quick cleanup · past 24h ─") || strings.Contains(got, "sorted by") {
		t.Errorf("menu rule line:\n%s", got)
	}
	keys(m, "down", "down", "enter")
	if got := screen(m); strings.Contains(got, "sorted by") || strings.Contains(got, "by type") {
		t.Errorf("confirmation shows the list rule:\n%s", got)
	}
}

func TestRescanDuringScanSaysSo(t *testing.T) {
	m := newTestModel(t, 80, 24, snapshot(usage.Protection{}))
	keys(m, "r")
	keys(m, "r")
	if !strings.Contains(screen(m), "scan already running") {
		t.Errorf("no feedback for r during a scan:\n%s", screen(m))
	}
	keys(m, "down")
	if strings.Contains(screen(m), "scan already running") {
		t.Error("the message must go with the next key")
	}
}

func TestListsSuccessClearsError(t *testing.T) {
	m := New(nil, srv, usage.Protection{}, "").(*model)
	m.lastErr = errors.New("connection refused")
	send(m, listsLoadedMsg{snap: partial()})
	if m.lastErr != nil {
		t.Errorf("lastErr kept: %v", m.lastErr)
	}
}

func TestQuitCancelsLoader(t *testing.T) {
	m := newTestModel(t, 80, 24, snapshot(usage.Protection{}))
	keys(m, "q")
	if m.loader.ctx.Err() == nil {
		t.Error("loader context still alive after quit")
	}
}

func TestWideDetailsBesideList(t *testing.T) {
	m := newTestModel(t, 130, 24, snapshot(usage.Protection{}))
	keys(m, "enter", "tab")
	got := screen(m)
	assertFits(t, got, 130, 24)
	if !strings.Contains(got, "shop/web:1.4.0") || !strings.Contains(got, "unique     1.2 GB") {
		t.Errorf("details not beside the list:\n%s", got)
	}
}

// A df started before a cleanup returns after it with deleted objects, so
// the rescan the report asks for must run once that df is done.
func TestRescanAfterCleanupWaitsForRunningDF(t *testing.T) {
	m := newTestModel(t, 80, 24, snapshot(usage.Protection{}))
	keys(m, "c", "down", "down", "enter", "y")
	send(m, cleanDoneMsg(clean.Report{}))
	m.loader.scanning = true // a df was already running
	keys(m, "x")
	if m.screen != scrList {
		t.Fatalf("screen %v", m.screen)
	}
	cmd := send(m, dfDoneMsg{snap: snapshot(usage.Protection{})})
	if cmd == nil || !m.loader.scanning {
		t.Error("no new df after the stale one returned")
	}
	m.loader.scanning = false
	if send(m, dfDoneMsg{snap: snapshot(usage.Protection{})}) != nil {
		t.Error("the pending rescan ran twice")
	}
}

func manyUnused() usage.Snapshot {
	s := snapshot(usage.Protection{})
	for i := range 57 {
		tag := fmt.Sprintf("tools/job:%d", i)
		s.Images = append(s.Images, usage.Object{Kind: usage.KindImage, ID: fmt.Sprintf("sha256:f%013d", i), Name: tag, Tags: []string{tag},
			Size: 10 * mb, Unique: 10 * mb, Shared: 0, Created: now.Add(-30 * 24 * time.Hour), LogSize: -1})
	}
	return s
}

func TestConfirmScrollsToLastObject(t *testing.T) {
	m := newTestModel(t, 80, 24, manyUnused())
	keys(m, "c", "down", "down", "enter")
	if strings.Contains(screen(m), "more") {
		t.Errorf("objects hidden behind a count:\n%s", screen(m))
	}
	if !strings.Contains(screen(m), "of ") {
		t.Errorf("no position hint:\n%s", screen(m))
	}
	for range 10 {
		keys(m, "pgdown")
	}
	got := screen(m)
	assertFits(t, got, 80, 24)
	if !strings.Contains(got, "tools/job:56") || !strings.Contains(got, "docker rmi") {
		t.Errorf("last object or command not reachable:\n%s", got)
	}
	golden(t, "confirm_scrolled", got)
	keys(m, "pgup", "pgup", "pgup", "pgup", "pgup")
	if !strings.Contains(screen(m), "shop/web:1.4.0") {
		t.Errorf("pgup did not come back to the top:\n%s", screen(m))
	}
}

func TestReportScrolls(t *testing.T) {
	m := newTestModel(t, 80, 24, manyUnused())
	keys(m, "c", "down", "down", "enter", "y")
	var r clean.Report
	for _, o := range m.plan.Objects {
		r.Results = append(r.Results, clean.Result{Object: o, Outcome: clean.Removed})
	}
	send(m, cleanDoneMsg(r))
	for range 10 {
		keys(m, "pgdown")
	}
	if m.screen != scrReport || !strings.Contains(screen(m), "tools/job:56") {
		t.Errorf("last result not reachable:\n%s", screen(m))
	}
	keys(m, "up")
	if m.screen != scrReport {
		t.Error("scrolling left the report")
	}
}

func TestDeleteWaitsForDiskUsage(t *testing.T) {
	m := partialModel(t)
	keys(m, "enter", "d") // an image of the partial snapshot
	if m.screen != scrList || !strings.Contains(screen(m), "waiting for disk usage…") {
		t.Errorf("d must wait for df:\n%s", screen(m))
	}
}

func TestPartialDetailsSayComputing(t *testing.T) {
	m := partialModel(t)
	keys(m, "down", "down", "enter", "tab") // a container, size unknown until df
	if !strings.Contains(screen(m), "computing…") {
		t.Errorf("no computing…:\n%s", screen(m))
	}
}

func TestEstimatesAreLabelled(t *testing.T) {
	m := newTestModel(t, 80, 24, snapshot(usage.Protection{}))
	if got := screen(m); !strings.Contains(got, "≈ cache") {
		t.Errorf("header figures not marked as estimates:\n%s", got)
	}
	keys(m, "c", "down", "down", "enter")
	if got := screen(m); !strings.Contains(got, "frees about ") {
		t.Errorf("confirmation does not say about:\n%s", got)
	}
}

func TestDiskFillingMarker(t *testing.T) {
	m := newTestModel(t, 80, 24, snapshot(usage.Protection{}))
	m.loader.dataRoot = "/var/lib/docker"
	m.disk = hostdisk.Disk{Known: true, Total: 100, Free: 25} // 75 % used
	if got := screen(m); !strings.Contains(got, "~ 75 %") {
		t.Errorf("no marker on a filling disk:\n%s", got)
	}
}

func TestRunningHintMatchesQuitKey(t *testing.T) {
	m := newTestModel(t, 80, 24, snapshot(usage.Protection{}))
	keys(m, "c", "down", "down", "enter", "y")
	if m.screen != scrRunning || !strings.Contains(screen(m), "q quit") {
		t.Errorf("running screen hint lacks q quit (screen %v):\n%s", m.screen, screen(m))
	}
}

// Until the rescan returns, the list must not show what the cleanup just
// removed (or found already gone), and must keep what it did not remove.
func TestReportDropsRemovedObjectsFromList(t *testing.T) {
	m := newTestModel(t, 80, 24, snapshot(usage.Protection{}))
	keys(m, "c", "down", "down", "enter", "y")
	s := m.snap.Images
	send(m, cleanDoneMsg(clean.Report{Results: []clean.Result{
		{Object: s[1], Outcome: clean.Removed},
		{Object: s[2], Outcome: clean.Failed, Reason: "conflict"},
		{Object: s[3], Outcome: clean.AlreadyGone},
		{Object: s[4], Outcome: clean.Skipped, Reason: "in use"},
	}}))
	keys(m, "x") // back to the list
	var got []string
	for _, o := range m.snap.Images {
		got = append(got, o.Name)
	}
	want := []string{"shop/web:1.5.0", "shop/web:1.3.0", "shop/web:1.1.0", "base/store:16", "<none>"}
	if !slices.Equal(got, want) {
		t.Errorf("images after the report = %v, want %v", got, want)
	}
	if strings.Contains(screen(m), "shop/web:1.4.0") {
		t.Error("the removed image is still on screen")
	}
}

func TestNarrowHomeKeepsHelpAndAge(t *testing.T) {
	m := newTestModel(t, 60, 20, snapshot(usage.Protection{}))
	lines := strings.Split(screen(m), "\n")
	if got := lines[len(lines)-1]; !strings.HasSuffix(got, "? help") {
		t.Errorf("hint line does not end with %q: %q", "? help", got)
	}
	if got := lines[2]; !strings.Contains(got, "past 24h") {
		t.Errorf("reclaimable line lost the age: %q", got)
	}
	keys(m, "enter")
	lines = strings.Split(screen(m), "\n")
	if got := lines[len(lines)-1]; !strings.HasSuffix(got, "? help") {
		t.Errorf("grouped hint line does not end with %q: %q", "? help", got)
	}
}

func TestTabOnHomeDoesNothing(t *testing.T) {
	m := newTestModel(t, 80, 24, snapshot(usage.Protection{}))
	home := screen(m)
	keys(m, "tab")
	if got := screen(m); got != home {
		t.Fatalf("tab changed the home screen:\n%s", got)
	}
	keys(m, "enter")
	if got := screen(m); strings.Contains(got, "tab list") {
		t.Fatalf("group opened on details, want its list:\n%s", got)
	}
	if m.details {
		t.Fatal("details flag set after tab on home then enter")
	}
}

func TestWideDetailsKeepSharedSize(t *testing.T) {
	m := newTestModel(t, 120, 40, snapshot(usage.Protection{}))
	keys(m, "enter", "tab")
	o := m.selected().Object
	if o.Shared == 0 {
		t.Fatal("fixture image has no shared size")
	}
	got := screen(m)
	assertFits(t, got, 120, 40)
	if want := "shared     " + usage.Bytes(o.Shared); !strings.Contains(got, want) {
		t.Errorf("want %q in:\n%s", want, got)
	}
}
