package usage

import (
	"slices"
	"testing"
	"time"
)

func has(o Object, k ProblemKind) (Problem, bool) {
	for _, p := range o.Problems {
		if p.Kind == k {
			return p, true
		}
	}
	return Problem{}, false
}

func TestDetectProblemsOnFixture(t *testing.T) {
	s := FromDiskUsage(diskUsage(t, "1.39", "df-1.39.json"), time.Now())
	th := Thresholds{LargeLayer: 1, ManyVersions: 2, LargeLog: 1}
	DetectProblems(&s, th)
	DetectProblems(&s, th) // idempotent

	unused := 0
	for _, v := range s.Volumes {
		if _, ok := has(v, UnusedVolume); ok {
			unused++
			if v.InUse {
				t.Errorf("volume %s in use but flagged", v.Name)
			}
		} else if !v.InUse {
			t.Errorf("volume %s unused but not flagged", v.Name)
		}
	}
	if unused == 0 {
		t.Error("no unused volume flagged")
	}
	for _, o := range s.Images {
		p, ok := has(o, ManyVersions)
		// 2.0 is the newest of the repository: only older versions are flagged
		if want := slices.Contains(o.Tags, "example/app:1.0"); ok != want {
			t.Errorf("%s ManyVersions = %v, want %v", o.Name, ok, want)
		} else if ok && p.Detail != "2 versions of example/app" {
			t.Errorf("detail = %q", p.Detail)
		}
	}
	if got := CountProblems(s)[ManyVersions]; got != 1 {
		t.Errorf("CountProblems ManyVersions = %d, want 1", got)
	}
	for _, c := range s.Containers {
		if _, ok := has(c, LargeLog); ok && c.LogSize < 0 {
			t.Errorf("%s: LargeLog with unknown log size", c.Name)
		}
		if len(c.Problems) > 1 {
			t.Errorf("%s: duplicated problems %v", c.Name, c.Problems)
		}
	}
}

func TestDetectProblemsRules(t *testing.T) {
	s := Snapshot{
		Images: []Object{
			{Kind: KindImage, Name: "host:5000/app:1.0", Tags: []string{"host:5000/app:1.0", "host:5000/app:latest"}, Created: time.Unix(100, 0)},
			{Kind: KindImage, Name: "host:5000/app:2.0", Tags: []string{"host:5000/app:2.0"}, Created: time.Unix(200, 0)},
			{Kind: KindImage, Name: "<none>", Dangling: true},
			{Kind: KindImage, Name: "<none>", Dangling: true},
			{Kind: KindImage, Name: "host:5000/solo:1", Tags: []string{"host:5000/solo:1"}},
		},
		Containers: []Object{
			{Kind: KindContainer, Name: "big", Size: 2_100_000_000, LogSize: 3_000_000_000},
			{Kind: KindContainer, Name: "small", Size: 10, LogSize: 0},
			{Kind: KindContainer, Name: "nolog", Size: -1, LogSize: -1},
		},
		Volumes: []Object{{Kind: KindVolume, Name: "v"}, {Kind: KindVolume, Name: "used", InUse: true}},
	}
	DetectProblems(&s, DefaultThresholds)
	if p, ok := has(s.Containers[0], LargeLayer); !ok || p.Detail != "writable layer 2.1 GB" {
		t.Errorf("layer = %+v %v", p, ok)
	}
	if p, ok := has(s.Containers[0], LargeLog); !ok || p.Detail != "log 3.0 GB" {
		t.Errorf("log = %+v %v", p, ok)
	}
	if len(s.Containers[1].Problems)+len(s.Containers[2].Problems) != 0 {
		t.Error("small/unknown containers flagged")
	}
	if _, ok := has(s.Volumes[0], UnusedVolume); !ok || len(s.Volumes[1].Problems) != 0 {
		t.Error("volume flags wrong")
	}
	// 2 images in host:5000/app, below the default of 5
	if got := CountProblems(s)[ManyVersions]; got != 0 {
		t.Errorf("ManyVersions = %d, want 0", got)
	}
	DetectProblems(&s, Thresholds{ManyVersions: 2, LargeLayer: 1 << 60, LargeLog: 1 << 60})
	if p, _ := has(s.Images[0], ManyVersions); p.Detail != "2 versions of host:5000/app" {
		t.Errorf("detail = %q", p.Detail)
	}
	for _, i := range []int{1, 2, 3, 4} { // 2.0 is the newest of its repository
		if len(s.Images[i].Problems) != 0 {
			t.Errorf("image %d flagged: %v", i, s.Images[i].Problems)
		}
	}
	if len(s.Containers[0].Problems) != 0 {
		t.Error("problems not reset")
	}
}

func TestDetectProblemsSkipsPartialVolumes(t *testing.T) {
	s := Snapshot{Partial: true, Volumes: []Object{{Kind: KindVolume, Name: "v"}}}
	DetectProblems(&s, DefaultThresholds)
	if len(s.Volumes[0].Problems) != 0 {
		t.Error("partial snapshot volume flagged")
	}
}

func TestDetectProblemsKeepsTheNewestVersion(t *testing.T) {
	var s Snapshot
	for _, v := range []string{"3", "1", "5", "2", "4"} { // not in age order
		tag := "app:" + v
		s.Images = append(s.Images, Object{Kind: KindImage, Name: tag, Tags: []string{tag}, Created: time.Unix(int64(v[0]), 0)})
	}
	DetectProblems(&s, DefaultThresholds)
	var flagged []string
	for _, o := range s.Images {
		if len(o.Problems) > 0 {
			flagged = append(flagged, o.Name)
		}
	}
	slices.Sort(flagged)
	if !slices.Equal(flagged, []string{"app:1", "app:2", "app:3", "app:4"}) {
		t.Errorf("flagged = %v, want every version but app:5", flagged)
	}
	if got := CountProblems(s)[ManyVersions]; got != 4 {
		t.Errorf("CountProblems ManyVersions = %d, want 4", got)
	}
}
