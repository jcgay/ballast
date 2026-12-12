package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/x/ansi"

	"github.com/jcgay/ballast/internal/usage"
)

var kindNames = map[usage.Kind]string{
	usage.KindImage: "image", usage.KindContainer: "container", usage.KindVolume: "volume", usage.KindBuildCache: "build cache",
}

// detailLines describes the selected node in w columns; the name is wrapped
// so that it is shown in full.
func (m *model) detailLines(n *Node, w int) []string {
	if n == nil {
		return nil
	}
	o := n.Object
	if o == nil {
		return []string{boldStyle.Render(n.Label), kv("size", computing(m.sizeText(n))), kv("objects", fmt.Sprint(n.Count))}
	}
	lines := strings.Split(boldStyle.Render(ansi.Wrap(o.Name, max(w, 1), "/:-")), "\n")
	lines = append(lines, kv("kind", kindNames[o.Kind]))
	if o.Kind != usage.KindVolume {
		lines = append(lines, kv("id", shortID(o.ID)))
	}
	if len(o.Tags) > 1 {
		lines = append(lines, kv("tags", strings.Join(o.Tags, ", ")))
	}
	if !o.Created.IsZero() {
		lines = append(lines, kv("created", o.Created.Format("2006-01-02")+" ("+ago(m.now().Sub(o.Created))+")"))
	}
	if !o.LastUsed.IsZero() {
		lines = append(lines, kv("last used", ago(m.now().Sub(o.LastUsed))))
	}
	size := computing(m.sizeText(n))
	if o.Kind == usage.KindImage {
		size += " · unique " + usage.Bytes(o.Unique) + " · shared " + usage.Bytes(o.Shared)
	}
	lines = append(lines, kv("size", size))
	if o.LogSize >= 0 {
		lines = append(lines, kv("log", usage.Bytes(o.LogSize)))
	}
	if o.State != "" {
		lines = append(lines, kv("state", o.State))
	}
	if len(o.Users) > 0 {
		lines = append(lines, kv("used by", strings.Join(o.Users, ", ")))
	} else if o.InUse {
		lines = append(lines, kv("used by", "in use"))
	}
	if o.Project != "" {
		lines = append(lines, kv("project", o.Project))
	}
	if o.Protected {
		lines = append(lines, kv("protection", blueStyle.Render("[protected]")))
	}
	for _, p := range o.Problems {
		lines = append(lines, kv("problem", yellowStyle.Render("⚠ "+p.Detail)))
	}
	return lines
}

// computing spells out the "…" of the list, which has no room for it.
func computing(size string) string {
	if size == "…" {
		return "computing…"
	}
	return size
}

func kv(k, v string) string { return faintStyle.Render(fmt.Sprintf("%-11s", k)) + v }

func shortID(id string) string {
	id = strings.TrimPrefix(id, "sha256:")
	return id[:min(12, len(id))]
}
