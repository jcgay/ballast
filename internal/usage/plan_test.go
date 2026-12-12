package usage

import (
	"slices"
	"testing"
	"time"
)

var planNow = time.Unix(1700000000+2*86400, 0)

func planSnap(t *testing.T) Snapshot {
	t.Helper()
	return FromDiskUsage(diskUsage(t, "1.47", "df-1.47.json"), planNow)
}

func names(p Plan) (n []string) {
	for _, o := range p.Objects {
		n = append(n, o.Name)
	}
	return n
}

func TestPlans24h(t *testing.T) {
	plans := Plans(planSnap(t), 24*time.Hour, planNow)
	want := []struct {
		cleanup  Cleanup
		objects  []string
		estimate int64
		approx   bool
		commands []string
	}{
		{CleanBuildCache, []string{"[build 2/3] COPY . ."}, 3000000, true,
			[]string{"docker builder prune --all --force --filter until=24h"}},
		{CleanDangling, []string{"<none>"}, 100000000, false, []string{"docker image prune --force --filter until=24h"}},
		{CleanUnused, []string{"example/app:1.0", "example/app:2.0"}, 100000000, true,
			[]string{"docker rmi example/app:1.0 example/app:2.0"}},
		{CleanStopped, []string{"old-job"}, 5000, false, []string{"docker rm old-job"}},
	}
	if len(plans) != len(want) {
		t.Fatalf("%d plans, want %d", len(plans), len(want))
	}
	for i, w := range want {
		p := plans[i]
		if p.Cleanup != w.cleanup || p.Age != 24*time.Hour || !slices.Equal(names(p), w.objects) ||
			p.Estimate != w.estimate || p.Approximate != w.approx || !slices.Equal(p.Commands, w.commands) {
			t.Errorf("plan %d = %+v (names %v), want %+v", i, p, names(p), w)
		}
	}
}

// A fresh dangling image can be the output of a build about to run.
func TestPlansDanglingKeepsRecentImages(t *testing.T) {
	p := Plans(planSnap(t), 7*24*time.Hour, planNow)[CleanDangling]
	if len(p.Objects) != 0 || p.Commands != nil {
		t.Errorf("7d dangling plan = %v, %v; want nothing", names(p), p.Commands)
	}
}

func TestPlansEmpty(t *testing.T) {
	plans := Plans(Snapshot{}, time.Hour, planNow)
	if len(plans) != 4 {
		t.Fatalf("%d plans, want 4", len(plans))
	}
	for i, p := range plans {
		if p.Cleanup != Cleanup(i) || p.Objects != nil || p.Estimate != 0 || p.Commands != nil {
			t.Errorf("plan %d = %+v", i, p)
		}
	}
}

func TestPlansExcludeProtected(t *testing.T) {
	s := planSnap(t)
	for _, list := range [][]Object{s.Images, s.Containers, s.BuildCache} {
		for i := range list {
			list[i].Protected = true
		}
	}
	for _, p := range Plans(s, 24*time.Hour, planNow) {
		if len(p.Objects) != 0 {
			t.Errorf("cleanup %d selects protected %v", p.Cleanup, names(p))
		}
	}
}

func TestPlansNeverVolumes(t *testing.T) {
	s := planSnap(t)
	for _, p := range Plans(s, time.Hour, planNow) {
		for _, o := range p.Objects {
			if o.Kind == KindVolume {
				t.Errorf("cleanup %d selects volume %s", p.Cleanup, o.Name)
			}
		}
	}
}

func TestPlansAge(t *testing.T) {
	s := planSnap(t)
	// old-job was created 3 days before the fixture's reference time
	p := Plans(s, 7*24*time.Hour, planNow)[CleanStopped]
	if len(p.Objects) != 0 {
		t.Errorf("7d stopped = %v", names(p))
	}
}

func TestDeletePlan(t *testing.T) {
	s := planSnap(t)
	p, err := DeletePlan(s, byName(s.Volumes, "orphan"))
	if err != nil || !slices.Equal(p.Commands, []string{"docker volume rm orphan"}) || p.Cleanup != DeleteOne || p.Estimate != 4000 {
		t.Errorf("volume plan = %+v, %v", p, err)
	}
	p, err = DeletePlan(s, byName(s.Containers, "old-job"))
	if err != nil || !slices.Equal(p.Commands, []string{"docker rm old-job"}) {
		t.Errorf("container plan = %+v, %v", p, err)
	}
	p, err = DeletePlan(s, byName(s.Images, "example/app:2.0"))
	if err != nil || !slices.Equal(p.Commands, []string{"docker rmi example/app:2.0"}) || !p.Approximate {
		t.Errorf("image plan = %+v, %v", p, err)
	}
}

func TestDeletePlanErrors(t *testing.T) {
	s := planSnap(t)
	prot := byName(s.Images, "example/app:1.0")
	prot.Protected = true
	for _, tc := range []struct {
		name string
		o    Object
		want string
	}{
		{"protected", prot, "protected"},
		{"used volume", byName(s.Volumes, "shop_db"), "volume is used by shop-web-1"},
		{"cache", byName(s.BuildCache, "[build 2/3] COPY . ."), "build cache records cannot be deleted one by one"},
	} {
		if _, err := DeletePlan(s, tc.o); err == nil || err.Error() != tc.want {
			t.Errorf("%s: err = %v, want %q", tc.name, err, tc.want)
		}
	}
}
