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
			list[i].Protected = list[i].Labels[ProtectLabel] == "true" || p.matches(list[i])
		}
	}
	for _, c := range s.Containers {
		if !c.Protected {
			continue
		}
		for i := range s.Images {
			if s.Images[i].ID == c.ImageID {
				s.Images[i].Protected = true
			}
		}
		for i := range s.Volumes {
			if slices.Contains(c.Volumes, s.Volumes[i].Name) {
				s.Volumes[i].Protected = true
			}
		}
	}
}

func (p Protection) matches(o Object) bool {
	for _, n := range p.Names {
		if o.Project == n {
			return true
		}
		n = strings.ToLower(n)
		switch o.Kind {
		case KindContainer:
			if strings.Contains(strings.ToLower(o.Name), n) {
				return true
			}
		case KindVolume:
			if strings.Contains(strings.ToLower(o.Name), n) {
				return true
			}
		case KindImage:
			for _, t := range o.Tags {
				if strings.Contains(strings.ToLower(t), n) {
					return true
				}
			}
		}
	}
	return false
}
