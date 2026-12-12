// Package clean executes a usage.Plan against Docker, re-checking every
// object first and never forcing a removal.
package clean

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/containerd/errdefs"
	"github.com/moby/moby/client"

	"github.com/jcgay/ballast/internal/usage"
)

// Docker is the part of *client.Client that Run needs.
type Docker interface {
	ImageList(context.Context, client.ImageListOptions) (client.ImageListResult, error)
	ContainerList(context.Context, client.ContainerListOptions) (client.ContainerListResult, error)
	VolumeList(context.Context, client.VolumeListOptions) (client.VolumeListResult, error)
	ImageRemove(context.Context, string, client.ImageRemoveOptions) (client.ImageRemoveResult, error)
	ContainerRemove(context.Context, string, client.ContainerRemoveOptions) (client.ContainerRemoveResult, error)
	VolumeRemove(context.Context, string, client.VolumeRemoveOptions) (client.VolumeRemoveResult, error)
	BuildCachePrune(context.Context, client.BuildCachePruneOptions) (client.BuildCachePruneResult, error)
}

type Outcome int

const (
	Removed Outcome = iota
	AlreadyGone
	Skipped
	Failed
)

type Result struct {
	Object  usage.Object
	Outcome Outcome
	Reason  string
}

type Report struct {
	Results           []Result
	Reclaimed         int64
	ReclaimedByDocker bool // Docker computed Reclaimed (build cache), no per-object results
}

// Run executes p. Nothing is deleted before the lists are re-read; if they
// cannot be, every object is skipped. progress may be nil.
func Run(ctx context.Context, d Docker, p usage.Plan, prot usage.Protection, progress func(done, total int)) Report {
	if p.Cleanup == usage.CleanBuildCache {
		return pruneCache(ctx, d, p.Age)
	}
	fresh, err := recheck(ctx, d, prot)
	if err != nil {
		r := Report{}
		for _, o := range p.Objects {
			r.Results = append(r.Results, Result{o, Skipped, "could not re-check: " + err.Error()})
		}
		return r
	}
	var r Report
	for i, o := range p.Objects {
		res := Result{o, Skipped, "cancelled"}
		if ctx.Err() == nil {
			res = runOne(ctx, d, fresh, p, o)
		}
		if res.Outcome == Removed {
			r.Reclaimed += max(size(res.Object), 0)
		}
		r.Results = append(r.Results, res)
		if progress != nil {
			progress(i+1, len(p.Objects))
		}
	}
	return r
}

func size(o usage.Object) int64 {
	if o.Kind == usage.KindImage {
		return o.Unique
	}
	return o.Size
}

func recheck(ctx context.Context, d Docker, prot usage.Protection) (usage.Snapshot, error) {
	imgs, err := d.ImageList(ctx, client.ImageListOptions{})
	if err != nil {
		return usage.Snapshot{}, err
	}
	ctrs, err := d.ContainerList(ctx, client.ContainerListOptions{All: true})
	if err != nil {
		return usage.Snapshot{}, err
	}
	vols, err := d.VolumeList(ctx, client.VolumeListOptions{})
	if err != nil {
		return usage.Snapshot{}, err
	}
	s := usage.FromLists(imgs.Items, ctrs.Items, vols.Items, time.Now())
	prot.Apply(&s)
	return s, nil
}

func runOne(ctx context.Context, d Docker, fresh usage.Snapshot, p usage.Plan, o usage.Object) Result {
	if o.Kind == usage.KindVolume && p.Cleanup != usage.DeleteOne {
		return Result{o, Skipped, "volumes are only deleted one at a time"}
	}
	cur, ok := find(fresh, o)
	if !ok {
		return Result{o, AlreadyGone, ""}
	}
	if reason := refuse(cur, p); reason != "" {
		return Result{o, Skipped, reason}
	}
	if o.Kind == usage.KindImage && (o.Dangling != cur.Dangling || !sameTags(cur.Tags, o.Tags)) {
		return Result{o, Skipped, "tags changed"}
	}
	outcome, reason := remove(ctx, d, o)
	return Result{o, outcome, reason}
}

func sameTags(a, b []string) bool {
	return len(a) == len(b) && !slices.ContainsFunc(a, func(t string) bool { return !slices.Contains(b, t) })
}

func find(s usage.Snapshot, o usage.Object) (usage.Object, bool) {
	list := map[usage.Kind][]usage.Object{usage.KindImage: s.Images, usage.KindContainer: s.Containers, usage.KindVolume: s.Volumes}[o.Kind]
	for _, c := range list {
		if (o.Kind == usage.KindVolume && c.Name == o.Name) || (o.Kind != usage.KindVolume && c.ID == o.ID) {
			return c, true
		}
	}
	return usage.Object{}, false
}

func refuse(cur usage.Object, p usage.Plan) string {
	switch {
	case cur.Protected:
		return "protected"
	case cur.Kind == usage.KindContainer:
		if cur.InUse || (p.Cleanup == usage.CleanStopped && !slices.Contains([]string{"exited", "created", "dead"}, cur.State)) {
			return "running"
		}
	case cur.InUse:
		return "in use by " + strings.Join(cur.Users, ", ")
	}
	return ""
}

// remove deletes what the user saw in the plan: o's own tags, never the
// fresh ones.
func remove(ctx context.Context, d Docker, o usage.Object) (Outcome, string) {
	var err error
	switch o.Kind {
	case usage.KindImage:
		return removeImage(ctx, d, o)
	case usage.KindContainer:
		_, err = d.ContainerRemove(ctx, o.ID, client.ContainerRemoveOptions{})
	case usage.KindVolume:
		_, err = d.VolumeRemove(ctx, o.Name, client.VolumeRemoveOptions{})
	}
	switch {
	case err == nil:
		return Removed, ""
	case errdefs.IsNotFound(err):
		return AlreadyGone, ""
	}
	return Failed, err.Error()
}

func removeImage(ctx context.Context, d Docker, o usage.Object) (Outcome, string) {
	refs := o.Tags
	if o.Dangling {
		refs = []string{o.ID} // the full ID: a short prefix could match another image
	}
	var untagged []string
	gone := 0
	for _, ref := range refs {
		// shortcut: removal is by tag name, so a tag moved to another image since the
		// re-check would untag that one; Docker has no remove-by-tag-and-ID, upgrade if it gets one.
		_, err := d.ImageRemove(ctx, ref, client.ImageRemoveOptions{PruneChildren: true})
		switch {
		case err == nil:
			untagged = append(untagged, ref)
		case errdefs.IsNotFound(err):
			gone++
		default:
			if len(untagged) > 0 {
				return Failed, fmt.Sprintf("untagged %s; %s: %v", strings.Join(untagged, ", "), ref, err)
			}
			return Failed, err.Error()
		}
	}
	if gone == len(refs) {
		return AlreadyGone, ""
	}
	return Removed, ""
}

func pruneCache(ctx context.Context, d Docker, age time.Duration) Report {
	if age <= 0 {
		return Report{Results: []Result{{Outcome: Failed, Reason: "no minimum age"}}}
	}
	dur := age.String()
	if age%time.Hour == 0 {
		dur = fmt.Sprintf("%dh", int(age.Hours()))
	}
	prune := func(filter string) (client.BuildCachePruneResult, error) {
		return d.BuildCachePrune(ctx, client.BuildCachePruneOptions{All: true, Filters: make(client.Filters).Add(filter, dur)})
	}
	res, err := prune("until")
	if err != nil && (strings.Contains(err.Error(), "until") || strings.Contains(err.Error(), "invalid filter")) {
		res, err = prune("unused-for")
	}
	if err != nil {
		return Report{Results: []Result{{Outcome: Failed, Reason: err.Error()}}}
	}
	return Report{Reclaimed: int64(res.Report.SpaceReclaimed), ReclaimedByDocker: true}
}
