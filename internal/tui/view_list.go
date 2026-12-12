package tui

import (
	"fmt"
	"math"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/jcgay/ballast/internal/usage"
)

const (
	sizeCol     = 9
	countCol    = 6
	barCells    = 20
	wideDetails = 120 // from this width the details pane sits beside the list
	detailsCol  = 44
)

var (
	sortNames     = []string{"size", "name", "age"}
	groupingNames = []string{"by type", "by project"}
)

// mainLines is the header, the list (or the cleanup menu) between two rules,
// then the key hints.
func (m *model) mainLines() []string {
	lines := m.header()
	bottom := []string{m.hints()}
	if m.msg != "" {
		bottom = append([]string{redStyle.Render(m.msg)}, bottom...)
	}
	h := max(m.height-len(lines)-2-len(bottom), 1)
	label := groupingNames[m.grouping] + " · sorted by " + sortNames[m.sortBy]
	if m.group != "" {
		label = m.group + " · sorted by " + sortNames[m.sortBy]
	}
	if m.screen == scrMenu {
		label = "Quick cleanup · past " + usage.FormatAge(m.age())
	}
	lines = append(lines, rule(label, m.width))
	switch {
	case m.screen == scrMenu:
		lines = append(lines, m.menuLines()...)
	case m.details && m.width >= wideDetails:
		lines = append(lines, beside(m.listLines(m.width-detailsCol-2, h), m.detailLines(m.selected(), detailsCol), m.width-detailsCol-2)...)
	case m.details:
		lines = append(lines, clip(m.detailLines(m.selected(), m.width), h)...)
	default:
		lines = append(lines, m.listLines(m.width, h)...)
	}
	return append(append(lines, rule("", m.width)), bottom...)
}

func rule(label string, w int) string {
	if label == "" {
		return faintStyle.Render(strings.Repeat("─", w))
	}
	l := "── " + label + " "
	return faintStyle.Render(l + strings.Repeat("─", max(w-ansi.StringWidth(l), 0)))
}

func beside(left, right []string, leftW int) []string {
	out := make([]string, max(len(left), len(right)))
	for i := range out {
		var l, r string
		if i < len(left) {
			l = ansi.Truncate(left[i], leftW, "…")
		}
		if i < len(right) {
			r = right[i]
		}
		out[i] = l + strings.Repeat(" ", leftW-ansi.StringWidth(l)+2) + r
	}
	return out
}

// clip keeps n lines, the last one saying how many were left out.
func clip(lines []string, n int) []string {
	if len(lines) <= n {
		return lines
	}
	if n <= 1 {
		return lines[:max(n, 0)]
	}
	return append(lines[:n-1:n-1], faintStyle.Render(fmt.Sprintf("… and %d more", len(lines)-n+1)))
}

// listLines renders the current level: name, size, count, bar. Below 80
// columns the bar goes first, then the count.
func (m *model) listLines(w, h int) []string {
	rows := m.rows()
	if len(rows) == 0 {
		if m.snap.At.IsZero() {
			return []string{faintStyle.Render("  loading…")}
		}
		return []string{faintStyle.Render("  (empty)")}
	}
	// leaves have no count: the column only exists on group levels
	showCount, showBar := w >= 50 && rows[0].Object == nil, w >= 80
	fixed := 2 + sizeCol
	if showCount {
		fixed += countCol
	}
	if showBar {
		fixed += 2 + barCells
	}
	nameW, biggest := 1, int64(0)
	for _, n := range rows {
		glyph, name, suffix := rowLabel(n)
		nameW = max(nameW, ansi.StringWidth(glyph+name+suffix))
		biggest = max(biggest, n.Size)
	}
	nameW = max(min(nameW, w-fixed), 1)
	// shortcut: the window scrolls only to keep the cursor on the last line; fine for lists of a few hundred rows.
	off := max(m.cursor-h+1, 0)
	var lines []string
	for i := off; i < min(len(rows), off+h); i++ {
		n := rows[i]
		cols := ""
		cols += fmt.Sprintf("%*s", sizeCol, m.sizeText(n))
		if showCount {
			cols += fmt.Sprintf("%*d", countCol-1, n.Count) + " "
		}
		lines = append(lines, m.row(n, i == m.cursor, nameW, cols, showBar, biggest))
	}
	return lines
}

// rowLabel splits an object's name from its markers so that only the name
// is truncated: ⚠ for a problem, [protected], in use.
func rowLabel(n *Node) (glyph, name, suffix string) {
	o := n.Object
	if o == nil {
		return "", n.Label, ""
	}
	if len(o.Problems) > 0 {
		glyph = "⚠ "
	}
	if o.Protected {
		suffix += " [protected]"
	}
	if o.InUse {
		suffix += " in use"
	}
	return glyph, o.Name, suffix
}

func (m *model) row(n *Node, selected bool, nameW int, cols string, showBar bool, biggest int64) string {
	glyph, name, suffix := rowLabel(n)
	name = ansi.Truncate(name, max(nameW-ansi.StringWidth(glyph+suffix), 1), "…")
	pad := strings.Repeat(" ", max(nameW-ansi.StringWidth(glyph+name+suffix), 0))
	full, empty := "", ""
	if showBar {
		full, empty = bar(n.Size, biggest)
	}
	if selected {
		// one style for the whole line: nested resets would cut the reverse video
		return selStyle.Render("▸ " + glyph + name + suffix + pad + cols + barGap(showBar) + full + empty)
	}
	if n.Object == nil {
		name = boldStyle.Render(name)
	}
	var b strings.Builder
	b.WriteString("  " + yellowStyle.Render(glyph) + name)
	if n.Object != nil && n.Object.Protected {
		b.WriteString(blueStyle.Render(" [protected]"))
	}
	if n.Object != nil && n.Object.InUse {
		b.WriteString(faintStyle.Render(" in use"))
	}
	b.WriteString(pad + cols + barGap(showBar) + full + faintStyle.Render(empty))
	return b.String()
}

func barGap(show bool) string {
	if show {
		return "  "
	}
	return ""
}

func bar(size, biggest int64) (full, empty string) {
	n := 0
	if size > 0 && biggest > 0 {
		n = max(int(math.Round(float64(barCells)*float64(size)/float64(biggest))), 1)
	}
	return strings.Repeat("█", n), strings.Repeat("░", barCells-n)
}

// sizeText shows "…" for sizes /system/df has not given yet; a group of a
// partial snapshot is provisional unless every child size is known.
func (m *model) sizeText(n *Node) string {
	if m.snap.Partial {
		if n.Size < 0 {
			return "…"
		}
		if n.Object == nil {
			if len(n.Children) == 0 {
				return "…"
			}
			for _, c := range n.Children {
				if c.Size < 0 {
					return "…"
				}
			}
		}
	}
	return usage.Bytes(n.Size)
}

var (
	menuNames   = []string{"Build cache", "Dangling images", "Unused images", "Stopped containers"}
	menuObjects = []string{"record", "image", "image", "container"}
)

func (m *model) menuLines() []string {
	var lines []string // the title is in the rule line above
	if m.snap.Partial || m.snap.At.IsZero() {
		for _, n := range menuNames {
			lines = append(lines, faintStyle.Render(fmt.Sprintf("  %-20s waiting for disk usage…", n)))
		}
		return lines
	}
	for i, p := range m.plans() {
		est := usage.Bytes(p.Estimate)
		if p.Approximate {
			est = "about " + est
		}
		l := fmt.Sprintf("%-20s %16s   %s", menuNames[i], est, plural(len(p.Objects), menuObjects[i]))
		switch {
		case i == m.menu:
			lines = append(lines, selStyle.Render("▸ "+l))
		case len(p.Objects) == 0:
			lines = append(lines, faintStyle.Render("  "+l))
		default:
			lines = append(lines, "  "+l)
		}
	}
	return lines
}
