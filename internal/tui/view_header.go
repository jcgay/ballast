package tui

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/jcgay/ballast/internal/usage"
)

// header is the daemon line, the disk line, the reclaimable line, the
// problems line and, after a failed load, the error.
func (m *model) header() []string {
	lines := []string{m.daemonLine(), m.diskLine(), m.reclaimLine(), m.problemsLine()}
	if m.lastErr != nil {
		lines = append(lines, redStyle.Render("error: "+strings.Join(strings.Fields(m.lastErr.Error()), " ")))
	}
	return lines
}

func (m *model) daemonLine() string {
	name := boldStyle.Render(m.srv.Name)
	if m.srv.Host != "" && m.srv.Host != m.srv.Name {
		name += "  " + faintStyle.Render(m.srv.Host)
	}
	parts := []string{name}
	if m.srv.Version != "" {
		parts = append(parts, "Docker "+m.srv.Version)
	}
	if !m.snap.Partial && !m.snap.At.IsZero() {
		parts = append(parts, faintStyle.Render("scanned "+ago(m.now().Sub(m.snap.At))))
	}
	if m.loader.scanning {
		parts = append(parts, faintStyle.Render(fmt.Sprintf("scanning… %ds", int(m.now().Sub(m.loader.started).Seconds()))))
	}
	return strings.Join(parts, " · ")
}

func ago(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "just now"
	case d < time.Hour:
		return fmt.Sprintf("%d min ago", int(d.Minutes()))
	case d < 48*time.Hour:
		return fmt.Sprintf("%d h ago", int(d.Hours()))
	}
	return fmt.Sprintf("%d days ago", int(d.Hours()/24))
}

func (m *model) diskLine() string {
	if m.loader.dataRoot == "" {
		return faintStyle.Render("free space: unknown (run on the host to see it)")
	}
	d := m.disk
	if !d.Known || d.Total == 0 {
		return faintStyle.Render("free space: unknown (cannot read " + m.loader.dataRoot + ")")
	}
	used := d.Total - d.Free
	pct := int(used * 100 / d.Total)
	p := fmt.Sprintf("%d %%", pct)
	switch {
	case pct >= 85:
		p = redStyle.Render("! " + p)
	case pct >= 70:
		p = yellowStyle.Render("~ " + p)
	}
	return fmt.Sprintf("disk %s / %s · %s · %s free", usage.Bytes(int64(used)), usage.Bytes(int64(d.Total)), p, usage.Bytes(int64(d.Free)))
}

var planNames = []string{"cache", "dangling", "unused", "stopped"}

func (m *model) reclaimLine() string {
	age := usage.FormatAge(m.age())
	if m.snap.Partial || m.snap.At.IsZero() {
		return "reclaimable past " + age + "  " + faintStyle.Render("waiting for disk usage…")
	}
	var parts []string
	for i, p := range m.plans() {
		parts = append(parts, planNames[i]+" "+boldStyle.Render(usage.Bytes(p.Estimate)))
	}
	figures := strings.Join(parts, " · ")
	// "≈" marks the figures as estimates; the label goes first when width is short, never the age
	line := ""
	for _, prefix := range []string{"reclaimable past " + age + "  ≈ ", "past " + age + " ≈ "} {
		if line = prefix + figures; lipgloss.Width(line) <= m.width {
			break
		}
	}
	return line
}

var problemNouns = map[usage.ProblemKind]string{
	usage.UnusedVolume: "unused volume",
	usage.LargeLayer:   "large container layer",
	usage.ManyVersions: "old image version",
	usage.LargeLog:     "large log",
}

func (m *model) problemsLine() string {
	counts := usage.CountProblems(m.snap)
	total := 0
	var parts []string
	for k := usage.UnusedVolume; k <= usage.LargeLog; k++ {
		if n := counts[k]; n > 0 {
			total += n
			parts = append(parts, plural(n, problemNouns[k]))
		}
	}
	if total == 0 {
		return faintStyle.Render("no problems found")
	}
	return yellowStyle.Render("⚠ "+plural(total, "problem")) + "  " + faintStyle.Render(strings.Join(parts, " · ")+"  ! list")
}

func plural(n int, noun string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, noun)
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
