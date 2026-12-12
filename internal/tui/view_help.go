package tui

import (
	"fmt"

	"github.com/jcgay/ballast/internal/usage"
)

var helpKeys = [][2]string{
	{"↑↓ j k", "move"},
	{"enter", "open a group, or show the details of an object"},
	{"esc", "back"},
	{"tab", "show or hide the details pane"},
	{"s", "sort by size, name or age"},
	{"g", "group by type or by compose project"},
	{"a", "minimum age of quick cleanups: 1h, 24h, 7d"},
	{"c", "choose a quick cleanup"},
	{"d", "delete the selected image, container or volume"},
	{"!", "list problems"},
	{"r", "rescan disk usage"},
	{"?", "this help"},
	{"q", "quit"},
}

func helpLines() []string {
	lines := []string{boldStyle.Render("Keys"), ""}
	for _, k := range helpKeys {
		lines = append(lines, fmt.Sprintf("  %-8s %s", k[0], k[1]))
	}
	return append(lines, "", faintStyle.Render("Nothing is deleted without a confirmation, and never with force."), "", faintStyle.Render("esc back · q quit"))
}

func (m *model) problemLines() []string {
	var ps []string
	for _, objs := range [][]usage.Object{m.snap.Images, m.snap.Containers, m.snap.Volumes} {
		for _, o := range objs {
			for _, p := range o.Problems {
				ps = append(ps, yellowStyle.Render("⚠ ")+o.Name+faintStyle.Render("  "+p.Detail))
			}
		}
	}
	if len(ps) == 0 {
		ps = []string{faintStyle.Render("no problems found")}
	}
	head := []string{boldStyle.Render("Problems"), ""}
	tail := []string{"", m.hints()}
	// shortcut: no scrolling, the overflow is counted; each object also carries ⚠ in the list.
	return append(append(head, clip(ps, max(m.height-len(head)-len(tail), 1))...), tail...)
}
