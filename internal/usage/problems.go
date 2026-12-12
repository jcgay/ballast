package usage

import (
	"fmt"
	"slices"
	"strings"
)

type ProblemKind int

const (
	UnusedVolume ProblemKind = iota
	LargeLayer
	ManyVersions
	LargeLog
)

// Problem is something worth a look on one object; Detail is shown next to it.
type Problem struct {
	Kind   ProblemKind
	Detail string
}

type Thresholds struct {
	LargeLayer   int64
	ManyVersions int
	LargeLog     int64
}

var DefaultThresholds = Thresholds{LargeLayer: 1_000_000_000, ManyVersions: 5, LargeLog: 1_000_000_000}

// DetectProblems resets and fills Object.Problems of every object of s.
func DetectProblems(s *Snapshot, t Thresholds) {
	perRepo := map[string]int{}
	newest := map[string]int{} // repository -> index of its most recent image
	for i, o := range s.Images {
		for r := range repositories(o.Tags) {
			perRepo[r]++
			if j, ok := newest[r]; !ok || o.Created.After(s.Images[j].Created) {
				newest[r] = i
			}
		}
	}
	for i := range s.Images {
		o := &s.Images[i]
		o.Problems = nil
		for _, r := range sortedRepos(o.Tags) {
			if n := perRepo[r]; n >= t.ManyVersions && newest[r] != i { // the newest is the one to keep
				o.Problems = append(o.Problems, Problem{ManyVersions, fmt.Sprintf("%d versions of %s", n, r)})
			}
		}
	}
	for i := range s.Containers {
		o := &s.Containers[i]
		o.Problems = nil
		if o.Size >= 0 && o.Size >= t.LargeLayer {
			o.Problems = append(o.Problems, Problem{LargeLayer, "writable layer " + Bytes(o.Size)})
		}
		if o.LogSize >= 0 && o.LogSize >= t.LargeLog {
			o.Problems = append(o.Problems, Problem{LargeLog, "log " + Bytes(o.LogSize)})
		}
	}
	for i := range s.Volumes {
		o := &s.Volumes[i]
		o.Problems = nil
		// A partial snapshot has no RefCount (unknown), so nothing is claimed unused.
		if !s.Partial && !o.InUse {
			o.Problems = append(o.Problems, Problem{UnusedVolume, "no container uses this volume"})
		}
	}
	for i := range s.BuildCache {
		s.BuildCache[i].Problems = nil
	}
}

// repositories returns the tags without their ":tag" suffix. The colon of a
// registry port (host:5000/app) comes before the last "/" and is kept.
func repositories(tags []string) map[string]bool {
	m := map[string]bool{}
	for _, t := range tags {
		if i := strings.LastIndex(t, ":"); i > strings.LastIndex(t, "/") {
			t = t[:i]
		}
		m[t] = true
	}
	return m
}

func sortedRepos(tags []string) []string {
	var out []string
	for r := range repositories(tags) {
		out = append(out, r)
	}
	slices.Sort(out)
	return out
}

func CountProblems(s Snapshot) map[ProblemKind]int {
	n := map[ProblemKind]int{}
	for _, objs := range [][]Object{s.Images, s.Containers, s.Volumes, s.BuildCache} {
		for _, o := range objs {
			for _, p := range o.Problems {
				n[p.Kind]++
			}
		}
	}
	return n
}
