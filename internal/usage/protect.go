package usage

import (
	"slices"
	"strings"
)

// ProtectLabel set to "true" on an image, container or volume protects it.
const ProtectLabel = "ballast.protect"

// Protection holds the names given with --protect.
type Protection struct{ Names []string }

// ParseProtect splits a comma separated list, trimming it and dropping empty entries.
func ParseProtect(s string) Protection {
	var p Protection
	for _, n := range strings.Split(s, ",") {
		if n = strings.TrimSpace(n); n != "" {
			p.Names = append(p.Names, n)
		}
	}
	return p
}

// Apply sets Protected on every object that carries the label or matches a
// name, then extends it from protected containers to their image and volumes.
func (p Protection) Apply(s *Snapshot) {
	for _, list := range [][]Object{s.Images, s.Containers, s.Volumes} {
		for i := range list {
			o := &list[i]
			o.Protected, o.ProtectReason = false, ""
			if o.Labels[ProtectLabel] == "true" {
				o.Protected, o.ProtectReason = true, "label "+ProtectLabel+"=true"
			} else if n := p.match(*o); n != "" {
				o.Protected, o.ProtectReason = true, "--protect "+n
			}
		}
	}
	for _, c := range s.Containers {
		if !c.Protected {
			continue
		}
		for i := range s.Images {
			if s.Images[i].ID == c.ImageID && !s.Images[i].Protected {
				s.Images[i].Protected, s.Images[i].ProtectReason = true, "used by protected container "+c.Name
			}
		}
		for i := range s.Volumes {
			if slices.Contains(c.Volumes, s.Volumes[i].Name) && !s.Volumes[i].Protected {
				s.Volumes[i].Protected, s.Volumes[i].ProtectReason = true, "used by protected container "+c.Name
			}
		}
	}
}

// match returns the --protect name that matches o, "" when none does.
func (p Protection) match(o Object) string {
	for _, name := range p.Names {
		if o.Project == name {
			return name
		}
		n := strings.ToLower(name)
		switch o.Kind {
		case KindContainer:
			if strings.Contains(strings.ToLower(o.Name), n) {
				return name
			}
		case KindVolume:
			if strings.Contains(strings.ToLower(o.Name), n) {
				return name
			}
		case KindImage:
			for _, t := range o.Tags {
				if strings.Contains(strings.ToLower(t), n) {
					return name
				}
			}
		}
	}
	return ""
}
