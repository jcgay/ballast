package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/jcgay/ballast/internal/clean"
	"github.com/jcgay/ballast/internal/dockerhost"
	"github.com/jcgay/ballast/internal/hostdisk"
	"github.com/jcgay/ballast/internal/usage"
)

type screenKind int

const (
	scrList screenKind = iota
	scrMenu
	scrConfirm
	scrRunning
	scrReport
	scrProblems
	scrHelp
)

// Colour only adds meaning: every coloured state also has a glyph or a word.
var (
	boldStyle   = lipgloss.NewStyle().Bold(true)
	faintStyle  = lipgloss.NewStyle().Faint(true)
	redStyle    = lipgloss.NewStyle().Foreground(lipgloss.Red)
	yellowStyle = lipgloss.NewStyle().Foreground(lipgloss.Yellow)
	blueStyle   = lipgloss.NewStyle().Foreground(lipgloss.Blue)
	selStyle    = lipgloss.NewStyle().Reverse(true)
)

type progressMsg struct{ done, total int }

type cleanDoneMsg clean.Report

type model struct {
	state
	srv           dockerhost.Server
	now           func() time.Time
	cancel        context.CancelFunc
	disk          hostdisk.Disk
	width, height int

	grouping Grouping
	sortBy   SortBy
	ageIdx   int // index in usage.Ages
	roots    []*Node
	group    string // label of the opened group, "" at the top level
	cursor   int
	details  bool
	msg      string // one-line refusal, cleared by the next key
	// rescanPending: a rescan was asked while a df ran; that df may predate
	// the change, so another one starts when it returns.
	rescanPending bool

	screen      screenKind
	menu        int
	plan        usage.Plan
	typed       string // volume name typed on the confirmation screen
	scroll      int    // first body line shown on the confirmation and report screens
	progress    chan tea.Msg
	done, total int
	report      clean.Report
}

// New builds the ballast program for one daemon. dataRoot is "" when the
// Docker data root cannot be read from here.
func New(src Source, srv dockerhost.Server, prot usage.Protection, dataRoot string) tea.Model {
	ctx, cancel := context.WithCancel(context.Background())
	m := &model{
		state:  state{loader: &loader{ctx: ctx, src: src, prot: prot, dataRoot: dataRoot}},
		srv:    srv,
		now:    time.Now,
		cancel: cancel,
		ageIdx: 1, // 24h
		width:  80,
		height: 24,
	}
	m.readDisk()
	return m
}

func (m *model) Init() tea.Cmd {
	return tea.Batch(m.loader.loadLists(), m.loader.startDF(), m.loader.tick())
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		return m, nil
	case tea.KeyPressMsg:
		return m, m.onKey(msg)
	case progressMsg:
		m.done, m.total = msg.done, msg.total
		return m, wait(m.progress)
	case cleanDoneMsg:
		m.report, m.screen = clean.Report(msg), scrReport
		m.dropGone()
		return m, nil
	case listsLoadedMsg, dfDoneMsg:
		sel := m.selectedKey()
		cmd := m.apply(msg)
		m.rebuild(sel)
		m.readDisk()
		if _, ok := msg.(dfDoneMsg); ok && m.rescanPending {
			// the running tick chain goes on, since scanning is true again at once
			m.rescanPending = false
			cmd = tea.Batch(cmd, m.loader.startDF())
		}
		return m, cmd
	}
	return m, m.apply(msg)
}

func (m *model) View() tea.View {
	var lines []string
	switch m.screen {
	case scrList, scrMenu:
		lines = m.mainLines()
	case scrConfirm:
		lines = m.confirmLines()
	case scrRunning:
		lines = m.runningLines()
	case scrReport:
		lines = m.reportLines()
	case scrProblems:
		lines = m.problemLines()
	case scrHelp:
		lines = helpLines()
	}
	v := tea.NewView(fit(lines, m.width, m.height))
	v.AltScreen = true
	return v
}

// fit is the last guard against wrapping: every line is cut to the width
// with "…", and lines past the height are dropped.
func fit(lines []string, w, h int) string {
	if len(lines) > h {
		lines = lines[:h]
	}
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = ansi.Truncate(l, w, "…")
	}
	return strings.Join(out, "\n")
}

func (m *model) readDisk() {
	if m.loader.dataRoot != "" {
		m.disk = hostdisk.Read(m.loader.dataRoot)
	}
}

func (m *model) age() time.Duration { return usage.Ages[m.ageIdx] }

func (m *model) plans() []usage.Plan { return usage.Plans(m.snap, m.age(), m.now()) }

// rows is the current level of the hierarchy.
func (m *model) rows() []*Node {
	if m.group == "" {
		return m.roots
	}
	for _, n := range m.roots {
		if n.Label == m.group {
			return n.Children
		}
	}
	return nil
}

func (m *model) selected() *Node {
	if rows := m.rows(); m.cursor < len(rows) {
		return rows[m.cursor]
	}
	return nil
}

// nodeKey identifies a node across rebuilds, which replace every *Node.
func nodeKey(n *Node) string {
	if n == nil {
		return ""
	}
	if n.Object != nil {
		return fmt.Sprintf("%d/%s", n.Object.Kind, n.Object.ID)
	}
	return "group/" + n.Label
}

func (m *model) selectedKey() string { return nodeKey(m.selected()) }

// rebuild rebuilds the tree from the snapshot and puts the cursor back on
// the node it was on, if that node still exists.
func (m *model) rebuild(sel string) {
	m.roots = Build(m.snap, m.grouping, m.sortBy)
	if m.group != "" && !m.hasGroup(m.group) {
		m.group, m.cursor = "", 0
	}
	rows := m.rows()
	for i, n := range rows {
		if nodeKey(n) == sel {
			m.cursor = i
			return
		}
	}
	m.cursor = max(min(m.cursor, len(rows)-1), 0)
}

type goneKey struct {
	kind usage.Kind
	id   string
}

// dropGone removes from the snapshot what the cleanup deleted, so the list
// does not offer it again until the rescan returns. Totals are left to it.
func (m *model) dropGone() {
	sel := m.selectedKey()
	gone := map[goneKey]bool{}
	for _, r := range m.report.Results {
		if r.Outcome == clean.Removed || r.Outcome == clean.AlreadyGone {
			gone[goneKey{r.Object.Kind, r.Object.ID}] = true
		}
	}
	keep := func(objs []usage.Object) []usage.Object {
		return slices.DeleteFunc(slices.Clone(objs), func(o usage.Object) bool {
			return gone[goneKey{o.Kind, o.ID}]
		})
	}
	m.snap.Images, m.snap.Containers = keep(m.snap.Images), keep(m.snap.Containers)
	m.snap.Volumes, m.snap.BuildCache = keep(m.snap.Volumes), keep(m.snap.BuildCache)
	m.rebuild(sel)
}

func (m *model) hasGroup(label string) bool {
	for _, n := range m.roots {
		if n.Label == label {
			return true
		}
	}
	return false
}

// rescan starts /system/df, and its tick chain, only when none runs.
func (m *model) rescan() tea.Cmd {
	cmd := m.loader.startDF()
	if cmd == nil {
		return nil
	}
	return tea.Batch(cmd, m.loader.tick())
}

// run executes the plan in the background; progress and the final report
// come back as messages through one channel.
func (m *model) run() tea.Cmd {
	m.screen, m.done, m.total, m.scroll = scrRunning, 0, len(m.plan.Objects), 0
	ch := make(chan tea.Msg)
	m.progress = ch
	l, p := m.loader, m.plan
	return func() tea.Msg {
		go func() {
			r := clean.Run(l.ctx, l.src, p, l.prot, func(done, total int) { ch <- progressMsg{done, total} })
			ch <- cleanDoneMsg(r)
		}()
		return <-ch
	}
}

func wait(ch chan tea.Msg) tea.Cmd { return func() tea.Msg { return <-ch } }

func (m *model) quit() tea.Cmd {
	m.cancel()
	return tea.Quit
}
