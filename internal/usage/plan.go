package usage

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

type Cleanup int

const (
	CleanBuildCache Cleanup = iota
	CleanDangling
	CleanUnused
	CleanStopped
	DeleteOne
)

// Ages are the minimum ages offered for quick cleanups.
var Ages = []time.Duration{time.Hour, 24 * time.Hour, 7 * 24 * time.Hour}

// Plan is what a cleanup would delete, before anything runs.
type Plan struct {
	Cleanup     Cleanup
	Age         time.Duration
	Objects     []Object
	Estimate    int64    // sum of known sizes
	Commands    []string // equivalent docker commands, one per invocation
	Approximate bool     // an unknown size is left out, or Docker decides at prune time
}

// Plans returns the four quick cleanups in Cleanup order, protected objects
// and volumes never included.
func Plans(s Snapshot, age time.Duration, now time.Time) []Plan {
	cutoff := now.Add(-age)
	sel := func(list []Object, keep func(Object) bool) (out []Object) {
		for _, o := range list {
			if !o.Protected && keep(o) {
				out = append(out, o)
			}
		}
		return out
	}
	cache := Plan{Cleanup: CleanBuildCache, Age: age, Approximate: true,
		Objects: sel(s.BuildCache, func(o Object) bool { return !o.InUse && o.LastUsed.Before(cutoff) })}
	if len(cache.Objects) > 0 {
		cache.Commands = []string{fmt.Sprintf("docker builder prune --all --force --filter until=%dh", int(age.Hours()))}
	}
	dangling := Plan{Cleanup: CleanDangling, Age: age,
		Objects: sel(s.Images, func(o Object) bool { return o.Dangling && !o.InUse && o.Created.Before(cutoff) })}
	unused := Plan{Cleanup: CleanUnused, Age: age,
		Objects: sel(s.Images, func(o Object) bool { return !o.Dangling && !o.InUse && o.Created.Before(cutoff) })}
	stopped := Plan{Cleanup: CleanStopped, Age: age,
		Objects: sel(s.Containers, func(o Object) bool {
			return slices.Contains([]string{"exited", "created", "dead"}, o.State) && o.Created.Before(cutoff)
		})}
	plans := []Plan{cache, dangling, unused, stopped}
	for i := range plans {
		p := &plans[i]
		p.Estimate, p.Approximate = estimate(p.Objects, p.Cleanup == CleanBuildCache)
		switch {
		case p.Cleanup == CleanBuildCache:
		case p.Cleanup == CleanDangling:
			// one rmi per image, by ID: what ballast runs, and no prune that could take others
			for _, o := range p.Objects {
				p.Commands = append(p.Commands, removeCommands([]Object{o})...)
			}
		default:
			p.Commands = removeCommands(p.Objects)
		}
	}
	return plans
}

// DeletePlan plans the removal of one image, container or volume.
func DeletePlan(s Snapshot, o Object) (Plan, error) {
	switch {
	case o.Protected:
		return Plan{}, errors.New("protected")
	case o.Kind == KindBuildCache:
		return Plan{}, errors.New("build cache records cannot be deleted one by one")
	case o.Kind == KindVolume && o.InUse:
		return Plan{}, fmt.Errorf("volume is used by %s", strings.Join(o.Users, ", "))
	}
	p := Plan{Cleanup: DeleteOne, Objects: []Object{o}, Commands: removeCommands([]Object{o})}
	p.Estimate, p.Approximate = estimate(p.Objects, false)
	return p, nil
}

// estimate sums what is known: image Unique, otherwise Size.
func estimate(objs []Object, approx bool) (sum int64, approximate bool) {
	for _, o := range objs {
		n := o.Size
		if o.Kind == KindImage {
			n = o.Unique
		}
		if n < 0 {
			approx = true
			continue
		}
		sum += n
	}
	return sum, approx
}

// removeCommands groups objects per removal kind, one docker invocation each.
func removeCommands(objs []Object) []string {
	var images, containers, volumes []string
	for _, o := range objs {
		switch o.Kind {
		case KindImage:
			if len(o.Tags) == 0 {
				id := strings.TrimPrefix(o.ID, "sha256:")
				images = append(images, id[:min(12, len(id))])
			}
			images = append(images, o.Tags...)
		case KindContainer:
			containers = append(containers, o.Name)
		case KindVolume:
			volumes = append(volumes, o.Name)
		}
	}
	var cmds []string
	for _, c := range []struct {
		prefix string
		args   []string
	}{{"docker rmi", images}, {"docker rm", containers}, {"docker volume rm", volumes}} {
		if len(c.args) > 0 {
			cmds = append(cmds, c.prefix+" "+strings.Join(c.args, " "))
		}
	}
	return cmds
}
