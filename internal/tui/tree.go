package tui

import (
	"cmp"
	"slices"
	"strings"
	"time"

	"github.com/jcgay/ballast/internal/usage"
)

type Grouping int

const (
	ByType Grouping = iota
	ByProject
)

type SortBy int

const (
	BySize SortBy = iota
	ByName
	ByAge
)

const noProject = "(no project)"

// Node is a group or, when Object is set, a leaf.
type Node struct {
	Label    string
	Size     int64 // sum of known children for groups; -1 if none known
	Count    int
	Object   *usage.Object // nil for groups
	Children []*Node
}

// Build arranges the snapshot in groups of sorted objects.
func Build(s usage.Snapshot, g Grouping, by SortBy) []*Node {
	if g == ByProject {
		return byProject(s, by)
	}
	t := s.Totals
	roots := []*Node{
		group("Images", s.Images, by, t.Images),
		group("Containers", s.Containers, by, t.Containers),
		group("Volumes", s.Volumes, by, t.Volumes),
		group("Build cache", s.BuildCache, by, t.BuildCache),
	}
	sortNodes(roots, by)
	return roots
}

func group(label string, objs []usage.Object, by SortBy, size int64) *Node {
	n := &Node{Label: label, Size: size, Count: len(objs)}
	for i := range objs {
		n.Children = append(n.Children, &Node{Label: objs[i].Name, Size: objs[i].Size, Count: 1, Object: &objs[i]})
	}
	sortNodes(n.Children, by)
	return n
}

func byProject(s usage.Snapshot, by SortBy) []*Node {
	projectOf := map[string]string{}
	for _, c := range s.Containers {
		projectOf[c.Name] = c.Project
	}
	// the label wins, else the first user that has a project
	resolve := func(o usage.Object) string {
		if o.Project != "" {
			return o.Project
		}
		for _, u := range o.Users {
			if p := projectOf[u]; p != "" {
				return p
			}
		}
		return ""
	}
	groups := map[string]*Node{}
	add := func(objs []usage.Object, project func(usage.Object) string) {
		for i := range objs {
			p := project(objs[i])
			n := groups[p]
			if n == nil {
				n = &Node{Label: p, Size: -1}
				if p == "" {
					n.Label = noProject
				}
				groups[p] = n
			}
			n.Children = append(n.Children, &Node{Label: objs[i].Name, Size: objs[i].Size, Count: 1, Object: &objs[i]})
			n.Count++
			if objs[i].Size >= 0 {
				n.Size = max(n.Size, 0) + objs[i].Size
			}
		}
	}
	add(s.Images, resolve)
	add(s.Containers, func(o usage.Object) string { return o.Project })
	add(s.Volumes, resolve)
	add(s.BuildCache, func(usage.Object) string { return "" })

	var out []*Node
	var rest *Node
	for p, n := range groups {
		sortNodes(n.Children, by)
		if p == "" {
			rest = n
		} else {
			out = append(out, n)
		}
	}
	sortNodes(out, by)
	if rest != nil {
		out = append(out, rest)
	}
	return out
}

// age is when a node was created, or last used for build cache; a group has
// the age of its newest child.
func age(n *Node) time.Time {
	if n.Object != nil {
		if n.Object.Kind == usage.KindBuildCache {
			return n.Object.LastUsed
		}
		return n.Object.Created
	}
	var t time.Time
	for _, c := range n.Children {
		if a := age(c); a.After(t) {
			t = a
		}
	}
	return t
}

func sortNodes(ns []*Node, by SortBy) {
	slices.SortStableFunc(ns, func(a, b *Node) int {
		var c int
		switch by {
		case BySize:
			// unknown (-1) sorts after every known size
			c = cmp.Compare(b.Size, a.Size)
			if a.Size < 0 || b.Size < 0 {
				c = cmp.Compare(min(b.Size, 0), min(a.Size, 0))
			}
		case ByAge:
			c = age(b).Compare(age(a))
		}
		if c == 0 {
			c = strings.Compare(a.Label, b.Label)
		}
		return c
	})
}
