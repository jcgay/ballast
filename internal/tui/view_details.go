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
	w = max(w, 1)
	o := n.Object
	if o == nil {
		return []string{boldStyle.Render(n.Label), kv(w, "size", computing(m.sizeText(n))), kv(w, "objects", fmt.Sprint(n.Count))}
	}
	lines := strings.Split(boldStyle.Render(ansi.Wrap(o.Name, max(w, 1), "/:-")), "\n")
	lines = append(lines, kv(w, "kind", kindNames[o.Kind]))
	if o.Kind != usage.KindVolume {
		lines = append(lines, kv(w, "id", shortID(o.ID)))
	}
	if len(o.Tags) > 1 {
		lines = append(lines, kv(w, "tags", strings.Join(o.Tags, ", ")))
	}
	if !o.Created.IsZero() {
		lines = append(lines, kv(w, "created", o.Created.Format("2006-01-02")+" ("+ago(m.now().Sub(o.Created))+")"))
	}
	if !o.LastUsed.IsZero() {
		lines = append(lines, kv(w, "last used", ago(m.now().Sub(o.LastUsed))))
	}
	lines = append(lines, kv(w, "size", computing(m.sizeText(n))))
	if o.Kind == usage.KindImage {
		lines = append(lines, kv(w, "unique", usage.Bytes(o.Unique)), kv(w, "shared", usage.Bytes(o.Shared)))
	}
	if o.LogSize >= 0 {
		lines = append(lines, kv(w, "log", usage.Bytes(o.LogSize)))
	}
	if o.State != "" {
		lines = append(lines, kv(w, "state", o.State))
	}
	if len(o.Users) > 0 {
		lines = append(lines, kv(w, "used by", strings.Join(o.Users, ", ")))
	} else if o.InUse {
		lines = append(lines, kv(w, "used by", "in use"))
	}
	if o.Project != "" {
		lines = append(lines, kv(w, "project", o.Project))
	}
	if o.Protected {
		lines = append(lines, kv(w, "protection", blueStyle.Render(o.ProtectReason)))
	}
	for _, p := range o.Problems {
		lines = append(lines, kv(w, "problem", yellowStyle.Render("⚠ "+p.Detail)))
	}
	return strings.Split(strings.Join(lines, "\n"), "\n")
}

// computing spells out the "…" of the list, which has no room for it.
func computing(size string) string {
	if size == "…" {
		return "computing…"
	}
	return size
}

// kv wraps the value in w columns under its key, continuation lines indented.
func kv(w int, k, v string) string {
	const keyW = 11
	v = ansi.Wrap(v, max(w-keyW, 1), " ,/")
	return faintStyle.Render(fmt.Sprintf("%-11s", k)) + strings.ReplaceAll(v, "\n", "\n"+strings.Repeat(" ", keyW))
}

func shortID(id string) string {
	id = strings.TrimPrefix(id, "sha256:")
	return id[:min(12, len(id))]
}
