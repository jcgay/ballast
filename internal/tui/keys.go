package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/jcgay/ballast/internal/usage"
)

func (m *model) onKey(k tea.KeyPressMsg) tea.Cmd {
	s := k.String()
	if s == "ctrl+c" || (s == "q" && !m.typing()) {
		return m.quit()
	}
	m.msg = ""
	switch m.screen {
	case scrMenu:
		return m.menuKey(s)
	case scrConfirm:
		return m.confirmKey(k)
	case scrRunning:
		return nil
	case scrReport:
		if m.scrollKey(s) {
			return nil
		}
		m.screen = scrList
		cmd := m.rescan()
		m.rescanPending = cmd == nil
		return cmd
	case scrProblems, scrHelp:
		if s == "esc" || s == "?" || s == "!" {
			m.screen = scrList
		}
		return nil
	}
	return m.listKey(s)
}

// typing is true while the volume name input takes every key.
func (m *model) typing() bool { return m.screen == scrConfirm && m.needsName() }

func (m *model) needsName() bool {
	return m.plan.Cleanup == usage.DeleteOne && len(m.plan.Objects) == 1 && m.plan.Objects[0].Kind == usage.KindVolume
}

func (m *model) listKey(s string) tea.Cmd {
	rows := m.rows()
	switch s {
	case "up", "k":
		m.cursor = max(m.cursor-1, 0)
	case "down", "j":
		m.cursor = max(min(m.cursor+1, len(rows)-1), 0)
	case "enter", "right", "l":
		if n := m.selected(); n != nil && n.Object == nil && m.group == "" {
			m.group, m.cursor = n.Label, 0
		} else if n != nil && n.Object != nil {
			m.details = true
		}
	case "esc", "backspace", "left", "h":
		if m.details {
			m.details = false
		} else if m.group != "" {
			sel := "group/" + m.group
			m.group = ""
			m.rebuild(sel)
		}
	case "tab":
		if n := m.selected(); n != nil && n.Object != nil { // groups have no details
			m.details = !m.details
		}
	case "s":
		m.sortBy = (m.sortBy + 1) % 3
		m.rebuild(m.selectedKey())
	case "g":
		m.grouping = 1 - m.grouping
		m.group, m.cursor = "", 0
		m.rebuild("")
	case "a":
		m.ageIdx = (m.ageIdx + 1) % len(usage.Ages)
	case "d":
		m.deleteSelected()
	case "c":
		m.screen, m.menu = scrMenu, 0
	case "!":
		m.screen = scrProblems
	case "?":
		m.screen = scrHelp
	case "r":
		cmd := m.rescan()
		if cmd == nil {
			m.msg = "scan already running" // Docker forbids two /system/df at once
		}
		return cmd
	}
	return nil
}

func (m *model) deleteSelected() {
	if m.snap.Partial {
		m.msg = "waiting for disk usage…" // sizes and references are not known yet
		return
	}
	n := m.selected()
	if n == nil || n.Object == nil {
		m.msg = "open a group and select an object to delete it"
		return
	}
	p, err := usage.DeletePlan(m.snap, *n.Object)
	if err != nil {
		m.msg = "cannot delete " + n.Object.Name + ": " + err.Error()
		return
	}
	m.plan, m.typed, m.screen, m.scroll = p, "", scrConfirm, 0
}

// scrollKey moves the body of the confirmation or report screen; the view
// clamps it to the body length.
func (m *model) scrollKey(s string) bool {
	page := max(m.height-8, 1)
	switch s {
	case "up":
		m.scroll--
	case "down":
		m.scroll++
	case "pgup":
		m.scroll -= page
	case "pgdown":
		m.scroll += page
	default:
		return false
	}
	m.scroll = max(m.scroll, 0)
	return true
}

func (m *model) menuKey(s string) tea.Cmd {
	switch s {
	case "up", "k":
		m.menu = max(m.menu-1, 0)
	case "down", "j":
		m.menu = min(m.menu+1, 3)
	case "a":
		m.ageIdx = (m.ageIdx + 1) % len(usage.Ages)
	case "esc", "c":
		m.screen = scrList
	case "enter":
		if m.snap.Partial || m.snap.At.IsZero() {
			return nil // estimates need /system/df
		}
		p := m.plans()[m.menu]
		if len(p.Objects) == 0 {
			m.msg = "nothing to clean"
			return nil
		}
		m.plan, m.screen, m.scroll = p, scrConfirm, 0
	}
	return nil
}

func (m *model) confirmKey(k tea.KeyPressMsg) tea.Cmd {
	s := k.String()
	if s == "esc" {
		m.screen = scrList
		return nil
	}
	if m.scrollKey(s) {
		return nil
	}
	if !m.needsName() {
		if s == "y" {
			return m.run()
		}
		return nil
	}
	switch {
	case s == "enter":
		if m.typed == m.plan.Objects[0].Name {
			return m.run()
		}
	case s == "backspace":
		if r := []rune(m.typed); len(r) > 0 {
			m.typed = string(r[:len(r)-1])
		}
	case k.Text != "":
		m.typed += k.Text
	}
	return nil
}

// hints shows only the keys that make sense on the current screen.
func (m *model) hints() string {
	var h []string
	switch m.screen {
	case scrMenu:
		h = []string{"a age", "esc back"}
		if !m.snap.Partial && !m.snap.At.IsZero() {
			h = []string{"↑↓ choose", "enter review", "a age", "esc back"}
		}
	case scrConfirm:
		h = []string{"y run", "esc cancel"}
		if m.needsName() {
			h = []string{"enter delete", "esc cancel"}
		}
	case scrRunning:
		h = []string{"q quit: the remaining objects are skipped"}
	case scrReport:
		h = []string{"any key: back and rescan"}
	case scrProblems, scrHelp:
		h = []string{"esc back", "q quit"}
	default:
		switch {
		case m.group == "":
			h = []string{"enter open", "s sort", "g group", "a age", "c clean", "! problems", "r rescan", "? help"}
		case m.details && m.width < wideDetails:
			h = []string{"tab list", "esc back", "d delete", "? help"}
		default:
			h = []string{"esc back", "tab details", "d delete", "s sort", "a age", "c clean", "r rescan", "? help"}
		}
	}
	// Too narrow: drop the least useful hints first, so that "? help" stays.
	for _, drop := range []string{"s sort", "g group", "a age", "! problems", "tab details", "c clean"} {
		if lipgloss.Width(strings.Join(h, " · ")) <= m.width {
			break
		}
		h = slices.DeleteFunc(h, func(x string) bool { return x == drop })
	}
	return faintStyle.Render(strings.Join(h, " · "))
}
