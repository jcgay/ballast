package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/jcgay/ballast/internal/clean"
	"github.com/jcgay/ballast/internal/usage"
)

func (m *model) planTitle() string {
	p := m.plan
	age := usage.FormatAge(p.Age)
	n := len(p.Objects)
	switch p.Cleanup {
	case usage.CleanBuildCache:
		return "Prune build cache unused for " + age
	case usage.CleanDangling:
		return "Remove " + plural(n, "dangling image")
	case usage.CleanUnused:
		return "Remove " + plural(n, "unused image") + " older than " + age
	case usage.CleanStopped:
		return "Remove " + plural(n, "stopped container") + " older than " + age
	}
	o := p.Objects[0]
	return "Delete " + kindNames[o.Kind] + " " + objectName(o)
}

// objectName tells two dangling images apart by their short ID.
func objectName(o usage.Object) string {
	if o.Dangling {
		return o.Name + " " + shortID(o.ID)
	}
	return o.Name
}

// confirmLines: title, objects, estimate, the docker commands (split with
// "\" so they copy cleanly), then the key that proceeds.
func (m *model) confirmLines() []string {
	p := m.plan
	head := []string{boldStyle.Render(m.planTitle()), ""}
	if p.Cleanup == usage.CleanBuildCache {
		head = append(head, faintStyle.Render("Docker decides at prune time what goes; these records are expected to:"))
	}
	var objs []string
	for _, o := range p.Objects {
		size := o.Size
		if o.Kind == usage.KindImage {
			size = o.Unique
		}
		l := fmt.Sprintf("  %*s  %s", sizeCol, usage.Bytes(size), objectName(o))
		if o.InUse {
			l += faintStyle.Render(" in use, Docker will refuse")
		}
		objs = append(objs, l)
		if len(o.Tags) > 1 { // removing the image untags them all
			for _, t := range o.Tags[1:] {
				objs = append(objs, strings.Repeat(" ", 2+sizeCol+2)+t)
			}
		}
	}
	mid := []string{"", "frees about " + boldStyle.Render(usage.Bytes(p.Estimate)), ""}
	var cmds []string
	for _, c := range p.Commands {
		for _, l := range wrapCommand(c, m.width-2) {
			cmds = append(cmds, "  "+l)
		}
	}
	tail := []string{""}
	if m.needsName() {
		tail = append(tail, "type the volume name to delete it: "+m.typed+"▏", "")
	}
	tail = append(tail, m.hints())
	body := append(append(objs, mid...), cmds...)
	return m.window(head, body, tail)
}

// window shows the part of body that fits between head and tail, from
// m.scroll, with a position line when it does not fit: every object and
// command stays reachable.
func (m *model) window(head, body, tail []string) []string {
	out := append([]string{}, head...)
	room := max(m.height-len(head)-len(tail)-1, 1)
	if len(body) <= room {
		m.scroll = 0
		out = append(out, body...)
	} else {
		m.scroll = min(m.scroll, len(body)-room)
		end := m.scroll + room
		out = append(out, body[m.scroll:end]...)
		out = append(out, faintStyle.Render(fmt.Sprintf("lines %d–%d of %d · ↑↓ pgup pgdn scroll", m.scroll+1, end, len(body))))
	}
	return append(out, tail...)
}

// wrapCommand splits a command into lines of at most w cells, each but the
// last ending with " \" like a shell continuation.
func wrapCommand(cmd string, w int) []string {
	var lines []string
	cur := ""
	for _, word := range strings.Fields(cmd) {
		if cur != "" && ansi.StringWidth(cur)+1+ansi.StringWidth(word)+2 > w {
			lines = append(lines, cur+" \\")
			cur = "  " + word
			continue
		}
		if cur != "" {
			cur += " "
		}
		cur += word
	}
	return append(lines, cur)
}

func (m *model) runningLines() []string {
	title := fmt.Sprintf("Removing… %d/%d", m.done, m.total)
	if m.plan.Cleanup == usage.CleanBuildCache {
		title = "Pruning build cache…"
	}
	return []string{boldStyle.Render(title), "", m.hints()}
}

var outcomeWords = map[clean.Outcome]string{
	clean.Removed: "removed", clean.AlreadyGone: "already gone", clean.Skipped: "skipped", clean.Failed: "failed",
}

const outcomeCol = 14

// reportLines: one line per object, the outcome word in a fixed column and
// Docker's reason after it, wrapped below when it does not fit.
func (m *model) reportLines() []string {
	r := m.report
	var res []string
	for _, x := range r.Results {
		name := objectName(x.Object)
		if name == "" {
			name = "build cache prune"
		}
		word := fmt.Sprintf("%-*s", outcomeCol, outcomeWords[x.Outcome])
		if x.Outcome == clean.Failed {
			word = redStyle.Render(word)
		}
		l := word + name
		reason := x.Reason
		if reason == "" {
			res = append(res, l)
			continue
		}
		style := faintStyle
		if x.Outcome == clean.Failed {
			style = redStyle
		}
		if ansi.StringWidth(l)+2+ansi.StringWidth(reason) <= m.width {
			res = append(res, l+"  "+style.Render(reason))
			continue
		}
		res = append(res, l)
		for _, w := range strings.Split(ansi.Wrap(reason, max(m.width-outcomeCol, 10), " "), "\n") {
			res = append(res, strings.Repeat(" ", outcomeCol)+style.Render(w))
		}
	}
	got := "reclaimed " + boldStyle.Render(usage.Bytes(r.Reclaimed))
	if r.ReclaimedByDocker {
		got += faintStyle.Render(" (reported by Docker)")
	}
	head := []string{boldStyle.Render("Report · " + m.planTitle()), ""}
	tail := []string{"", got, "", m.hints()}
	return m.window(head, res, tail)
}
