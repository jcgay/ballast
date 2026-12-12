package clean

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	cerrdefs "github.com/containerd/errdefs"
	"github.com/moby/moby/api/types/build"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/volume"
	"github.com/moby/moby/client"

	"github.com/jcgay/ballast/internal/usage"
)

type fake struct {
	images     []image.Summary
	containers []container.Summary
	volumes    []volume.Volume
	listErr    error
	removeErr  map[string]error  // by ref
	tagged     map[string]string // ref -> image ID, overrides the image list for ImageInspect
	kept       map[string]bool   // refs whose removal untags without deleting
	removed    []string
	imgOpts    []client.ImageRemoveOptions
	ctrOpts    []client.ContainerRemoveOptions
	volOpts    []client.VolumeRemoveOptions
	prunes     []client.BuildCachePruneOptions
	pruneErrs  []error
}

func (f *fake) ImageList(context.Context, client.ImageListOptions) (client.ImageListResult, error) {
	return client.ImageListResult{Items: f.images}, f.listErr
}
func (f *fake) ContainerList(context.Context, client.ContainerListOptions) (client.ContainerListResult, error) {
	return client.ContainerListResult{Items: f.containers}, f.listErr
}
func (f *fake) VolumeList(context.Context, client.VolumeListOptions) (client.VolumeListResult, error) {
	return client.VolumeListResult{Items: f.volumes}, f.listErr
}
func (f *fake) ImageInspect(_ context.Context, ref string, _ ...client.ImageInspectOption) (client.ImageInspectResult, error) {
	if id, ok := f.tagged[ref]; ok {
		return client.ImageInspectResult{InspectResponse: image.InspectResponse{ID: id}}, nil
	}
	for _, i := range f.images {
		if i.ID == ref || slices.Contains(i.RepoTags, ref) {
			return client.ImageInspectResult{InspectResponse: image.InspectResponse{ID: i.ID}}, nil
		}
	}
	return client.ImageInspectResult{}, cerrdefs.ErrNotFound
}
func (f *fake) ImageRemove(_ context.Context, ref string, o client.ImageRemoveOptions) (client.ImageRemoveResult, error) {
	f.imgOpts = append(f.imgOpts, o)
	f.removed = append(f.removed, ref)
	if f.kept[ref] {
		return client.ImageRemoveResult{Items: []image.DeleteResponse{{Untagged: ref}}}, f.removeErr[ref]
	}
	return client.ImageRemoveResult{Items: []image.DeleteResponse{{Untagged: ref}, {Deleted: ref}}}, f.removeErr[ref]
}
func (f *fake) ContainerRemove(_ context.Context, id string, o client.ContainerRemoveOptions) (client.ContainerRemoveResult, error) {
	f.ctrOpts = append(f.ctrOpts, o)
	f.removed = append(f.removed, id)
	return client.ContainerRemoveResult{}, f.removeErr[id]
}
func (f *fake) VolumeRemove(_ context.Context, name string, o client.VolumeRemoveOptions) (client.VolumeRemoveResult, error) {
	f.volOpts = append(f.volOpts, o)
	f.removed = append(f.removed, name)
	return client.VolumeRemoveResult{}, f.removeErr[name]
}
func (f *fake) BuildCachePrune(_ context.Context, o client.BuildCachePruneOptions) (client.BuildCachePruneResult, error) {
	f.prunes = append(f.prunes, o)
	var err error
	if len(f.pruneErrs) >= len(f.prunes) {
		err = f.pruneErrs[len(f.prunes)-1]
	}
	return client.BuildCachePruneResult{Report: build.CachePruneReport{SpaceReclaimed: 4242}}, err
}

func img(n int, labels map[string]string) image.Summary {
	return image.Summary{ID: fmt.Sprintf("sha256:%064d", n), RepoTags: []string{fmt.Sprintf("app%d:1", n)},
		Size: 100, SharedSize: 20, Created: 1, Labels: labels}
}

// planOf plans the given images from the fake's current lists.
func planOf(c usage.Cleanup, objs ...usage.Object) usage.Plan {
	return usage.Plan{Cleanup: c, Objects: objs}
}

func snapshotImages(f *fake) []usage.Object {
	return usage.FromLists(f.images, f.containers, f.volumes, time.Now()).Images
}

func TestRunRemovesAndContinuesAfterRefusal(t *testing.T) {
	f := &fake{images: []image.Summary{img(1, nil), img(2, nil), img(3, nil)},
		removeErr: map[string]error{"app2:1": errors.New("conflict: image is being used")}}
	objs := snapshotImages(f)
	var calls [][2]int
	r := Run(t.Context(), f, planOf(usage.CleanUnused, objs...), usage.Protection{}, func(d, n int) { calls = append(calls, [2]int{d, n}) })
	got := []Outcome{r.Results[0].Outcome, r.Results[1].Outcome, r.Results[2].Outcome}
	if !slices.Equal(got, []Outcome{Removed, Failed, Removed}) {
		t.Fatalf("outcomes = %v", got)
	}
	if want := "conflict: image is being used"; r.Results[1].Reason != want {
		t.Errorf("reason = %q", r.Results[1].Reason)
	}
	if r.Reclaimed != 160 || r.ReclaimedByDocker {
		t.Errorf("reclaimed = %d", r.Reclaimed)
	}
	if !slices.Equal(calls, [][2]int{{1, 3}, {2, 3}, {3, 3}}) {
		t.Errorf("progress = %v", calls)
	}
}

func TestRunAlreadyGone(t *testing.T) {
	f := &fake{images: []image.Summary{img(1, nil), img(2, nil)}}
	objs := snapshotImages(f)
	f.images = f.images[:1]
	r := Run(t.Context(), f, planOf(usage.CleanUnused, objs...), usage.Protection{}, nil)
	if r.Results[0].Outcome != Removed || r.Results[1].Outcome != AlreadyGone {
		t.Fatalf("results = %+v", r.Results)
	}
	if r.Reclaimed != 80 {
		t.Errorf("reclaimed = %d", r.Reclaimed)
	}
}

func TestRunRemoveNotFoundIsAlreadyGone(t *testing.T) {
	f := &fake{images: []image.Summary{img(1, nil)},
		removeErr: map[string]error{"app1:1": fmt.Errorf("no such image: %w", cerrdefs.ErrNotFound)}}
	r := Run(t.Context(), f, planOf(usage.CleanUnused, snapshotImages(f)...), usage.Protection{}, nil)
	if r.Results[0].Outcome != AlreadyGone || r.Reclaimed != 0 {
		t.Fatalf("%+v reclaimed %d", r.Results[0], r.Reclaimed)
	}
}

func TestRunSkipsNewlyProtected(t *testing.T) {
	f := &fake{images: []image.Summary{img(1, nil)}}
	objs := snapshotImages(f)
	f.images[0].Labels = map[string]string{usage.ProtectLabel: "true"}
	r := Run(t.Context(), f, planOf(usage.CleanUnused, objs...), usage.Protection{}, nil)
	if r.Results[0].Outcome != Skipped || r.Results[0].Reason != "protected" || len(f.removed) != 0 {
		t.Fatalf("%+v removed %v", r.Results[0], f.removed)
	}
}

func TestRunSkipsNewlyInUse(t *testing.T) {
	f := &fake{images: []image.Summary{img(1, nil)}}
	objs := snapshotImages(f)
	f.containers = []container.Summary{{ID: "c1", Names: []string{"/web"}, ImageID: f.images[0].ID, State: "running"}}
	f.volumes = []volume.Volume{{Name: "data"}}
	vol := usage.FromLists(nil, nil, f.volumes, time.Now()).Volumes
	f.containers[0].Mounts = []container.MountPoint{{Type: "volume", Name: "data"}}
	r := Run(t.Context(), f, planOf(usage.DeleteOne, append(objs, vol...)...), usage.Protection{}, nil)
	for _, res := range r.Results {
		if res.Outcome != Skipped || res.Reason != "in use by web" {
			t.Errorf("%+v", res)
		}
	}
	if len(f.removed) != 0 {
		t.Errorf("removed %v", f.removed)
	}
}

func TestRunSkipsContainerNowRunning(t *testing.T) {
	f := &fake{containers: []container.Summary{{ID: "c1", Names: []string{"/web"}, State: "exited"}}}
	objs := usage.FromLists(nil, f.containers, nil, time.Now()).Containers
	f.containers[0].State = "running"
	r := Run(t.Context(), f, planOf(usage.CleanStopped, objs...), usage.Protection{}, nil)
	if r.Results[0].Outcome != Skipped || r.Results[0].Reason != "running" || len(f.removed) != 0 {
		t.Fatalf("%+v", r.Results[0])
	}
}

func TestRunNeverForces(t *testing.T) {
	f := &fake{
		images:     []image.Summary{img(1, nil), {ID: "sha256:abcdef012345" + fmt.Sprintf("%052d", 9), Size: 10, SharedSize: 0}},
		containers: []container.Summary{{ID: "c1", Names: []string{"/old"}, State: "exited"}},
		volumes:    []volume.Volume{{Name: "v1"}},
	}
	s := usage.FromLists(f.images, f.containers, f.volumes, time.Now())
	objs := slices.Concat(s.Images, s.Containers, s.Volumes)
	r := Run(t.Context(), f, planOf(usage.DeleteOne, objs...), usage.Protection{}, nil)
	for _, res := range r.Results {
		if res.Outcome != Removed {
			t.Fatalf("%+v", res)
		}
	}
	if want := []string{"app1:1", f.images[1].ID, "c1", "v1"}; !slices.Equal(f.removed, want) {
		t.Errorf("removed = %v", f.removed)
	}
	for _, o := range f.imgOpts {
		if o.Force || !o.PruneChildren {
			t.Errorf("image opts %+v", o)
		}
	}
	for _, o := range f.ctrOpts {
		if o.Force || o.RemoveVolumes || o.RemoveLinks {
			t.Errorf("container opts %+v", o)
		}
	}
	for _, o := range f.volOpts {
		if o.Force {
			t.Errorf("volume opts %+v", o)
		}
	}
}

func TestRunImageStopsAtFirstFailingTag(t *testing.T) {
	i := img(1, nil)
	i.RepoTags = []string{"a:1", "b:1", "c:1"}
	f := &fake{images: []image.Summary{i}, removeErr: map[string]error{"b:1": errors.New("boom")}}
	r := Run(t.Context(), f, planOf(usage.CleanUnused, snapshotImages(f)...), usage.Protection{}, nil)
	if r.Results[0].Outcome != Failed || r.Results[0].Reason != "untagged a:1; b:1: boom" || !slices.Equal(f.removed, []string{"a:1", "b:1"}) {
		t.Fatalf("%+v removed %v", r.Results[0], f.removed)
	}
}

func TestRunListFailureDeletesNothing(t *testing.T) {
	f := &fake{images: []image.Summary{img(1, nil), img(2, nil)}}
	objs := snapshotImages(f)
	f.listErr = errors.New("daemon gone")
	r := Run(t.Context(), f, planOf(usage.CleanUnused, objs...), usage.Protection{}, nil)
	if len(r.Results) != 2 || len(f.removed) != 0 {
		t.Fatalf("%+v removed %v", r.Results, f.removed)
	}
	for _, res := range r.Results {
		if res.Outcome != Skipped || res.Reason != "could not re-check: daemon gone" {
			t.Errorf("%+v", res)
		}
	}
}

func TestBuildCachePruneUsesAge(t *testing.T) {
	f := &fake{}
	r := Run(t.Context(), f, usage.Plan{Cleanup: usage.CleanBuildCache, Age: 7 * 24 * time.Hour}, usage.Protection{}, nil)
	if r.Reclaimed != 4242 || !r.ReclaimedByDocker || len(r.Results) != 0 {
		t.Fatalf("%+v", r)
	}
	if o := f.prunes[0]; !o.All || !o.Filters["until"]["168h"] {
		t.Errorf("opts %+v", o)
	}
}

func TestBuildCachePruneFallsBack(t *testing.T) {
	f := &fake{pruneErrs: []error{errors.New(`invalid filter 'until'`)}}
	r := Run(t.Context(), f, usage.Plan{Cleanup: usage.CleanBuildCache, Age: time.Hour}, usage.Protection{}, nil)
	if len(f.prunes) != 2 || !f.prunes[0].Filters["until"]["1h"] || !f.prunes[1].Filters["unused-for"]["1h"] {
		t.Fatalf("prunes %+v", f.prunes)
	}
	for _, p := range f.prunes {
		if len(p.Filters) == 0 {
			t.Error("empty filters")
		}
	}
	if r.Reclaimed != 4242 {
		t.Errorf("%+v", r)
	}
}

func TestBuildCachePruneErrorIsFailed(t *testing.T) {
	f := &fake{pruneErrs: []error{errors.New("disk on fire")}}
	r := Run(t.Context(), f, usage.Plan{Cleanup: usage.CleanBuildCache, Age: time.Hour}, usage.Protection{}, nil)
	if len(f.prunes) != 1 || len(r.Results) != 1 || r.Results[0].Outcome != Failed || r.Results[0].Reason != "disk on fire" {
		t.Fatalf("%+v prunes %d", r, len(f.prunes))
	}
}

func TestRunImageNotFoundTagContinues(t *testing.T) {
	i := img(1, nil)
	i.RepoTags = []string{"a:1", "b:1"}
	f := &fake{images: []image.Summary{i}, removeErr: map[string]error{"a:1": cerrdefs.ErrNotFound}}
	r := Run(t.Context(), f, planOf(usage.CleanUnused, snapshotImages(f)...), usage.Protection{}, nil)
	if r.Results[0].Outcome != Removed || !slices.Equal(f.removed, []string{"a:1", "b:1"}) {
		t.Fatalf("%+v removed %v", r.Results[0], f.removed)
	}
	f = &fake{images: []image.Summary{i}, removeErr: map[string]error{"a:1": cerrdefs.ErrNotFound, "b:1": cerrdefs.ErrNotFound}}
	r = Run(t.Context(), f, planOf(usage.CleanUnused, snapshotImages(f)...), usage.Protection{}, nil)
	if r.Results[0].Outcome != AlreadyGone {
		t.Fatalf("%+v", r.Results[0])
	}
}

func TestRunSkipsImageWhoseTagsChanged(t *testing.T) {
	f := &fake{images: []image.Summary{img(1, nil), {ID: "sha256:abcdef012345" + fmt.Sprintf("%052d", 9), Size: 10}}}
	objs := snapshotImages(f)
	f.images[0].RepoTags = append(f.images[0].RepoTags, "app:keep")
	f.images[1].RepoTags = []string{"other:keep"} // dangling since tagged
	r := Run(t.Context(), f, planOf(usage.CleanUnused, objs...), usage.Protection{}, nil)
	for _, res := range r.Results {
		if res.Outcome != Skipped || res.Reason != "tags changed" {
			t.Errorf("%+v", res)
		}
	}
	if len(f.removed) != 0 {
		t.Errorf("removed %v", f.removed)
	}
}

func TestRunCancelledSkipsRemaining(t *testing.T) {
	f := &fake{images: []image.Summary{img(1, nil), img(2, nil)}}
	ctx, cancel := context.WithCancel(t.Context())
	objs := snapshotImages(f)
	r := Run(ctx, f, planOf(usage.CleanUnused, objs...), usage.Protection{}, func(done, _ int) {
		if done == 1 {
			cancel()
		}
	})
	if r.Results[0].Outcome != Removed || r.Results[1].Outcome != Skipped || r.Results[1].Reason != "cancelled" || len(f.removed) != 1 {
		t.Fatalf("%+v removed %v", r.Results, f.removed)
	}
}

func TestBuildCachePruneNeedsAge(t *testing.T) {
	f := &fake{}
	r := Run(t.Context(), f, usage.Plan{Cleanup: usage.CleanBuildCache}, usage.Protection{}, nil)
	if len(f.prunes) != 0 || len(r.Results) != 1 || r.Results[0].Outcome != Failed || r.Results[0].Reason != "no minimum age" {
		t.Fatalf("%+v prunes %d", r, len(f.prunes))
	}
}

func TestRunSkipsProtectedByNameThroughClosure(t *testing.T) {
	f := &fake{
		images:     []image.Summary{img(1, nil)},
		containers: []container.Summary{{ID: "c1", Names: []string{"/web"}, ImageID: img(1, nil).ID, State: "exited"}},
	}
	s := usage.FromLists(f.images, f.containers, nil, time.Now())
	objs := slices.Concat(s.Images, s.Containers)
	r := Run(t.Context(), f, planOf(usage.DeleteOne, objs...), usage.Protection{Names: []string{"web"}}, nil)
	for _, res := range r.Results {
		if res.Outcome != Skipped || res.Reason != "protected" {
			t.Errorf("%+v", res)
		}
	}
	if len(f.removed) != 0 {
		t.Errorf("removed %v", f.removed)
	}
}

func TestRunSkipsImageWhosePlannedTagMoved(t *testing.T) {
	i := img(1, nil)
	i.RepoTags = []string{"app:1", "app:latest"}
	f := &fake{images: []image.Summary{i}}
	objs := snapshotImages(f)
	f.images[0].RepoTags = []string{"app:1"} // app:latest now points elsewhere
	r := Run(t.Context(), f, planOf(usage.CleanUnused, objs...), usage.Protection{}, nil)
	if r.Results[0].Outcome != Skipped || r.Results[0].Reason != "tags changed" || len(f.removed) != 0 {
		t.Fatalf("%+v removed %v", r.Results[0], f.removed)
	}
}

func TestRunRefusesVolumeOutsideDeleteOne(t *testing.T) {
	f := &fake{volumes: []volume.Volume{{Name: "v1"}}}
	objs := usage.FromLists(nil, nil, f.volumes, time.Now()).Volumes
	r := Run(t.Context(), f, planOf(usage.CleanUnused, objs...), usage.Protection{}, nil)
	if r.Results[0].Outcome != Skipped || r.Results[0].Reason != "volumes are only deleted one at a time" || len(f.removed) != 0 {
		t.Fatalf("%+v removed %v", r.Results[0], f.removed)
	}
}

// Docker keeps an image whose last tag is removed when other images are built
// on it: nothing is freed.
func TestRunUntaggedButKeptFreesNothing(t *testing.T) {
	f := &fake{images: []image.Summary{img(1, nil), img(2, nil)}, kept: map[string]bool{"app1:1": true}}
	r := Run(t.Context(), f, planOf(usage.CleanUnused, snapshotImages(f)...), usage.Protection{}, nil)
	if r.Results[0].Outcome != Removed || r.Results[0].Reason != "untagged; Docker kept the image" {
		t.Fatalf("%+v", r.Results[0])
	}
	if r.Reclaimed != 80 {
		t.Errorf("Reclaimed = %d, want 80 (app2 only)", r.Reclaimed)
	}
}

// A tag moved to a new image after the re-check is not removed, or the new
// image would lose it.
func TestRunStopsAtTagMovedAfterRecheck(t *testing.T) {
	i := img(1, nil)
	i.RepoTags = []string{"a:1", "b:1"}
	f := &fake{images: []image.Summary{i}, tagged: map[string]string{"b:1": "sha256:new"}}
	r := Run(t.Context(), f, planOf(usage.CleanUnused, snapshotImages(f)...), usage.Protection{}, nil)
	if r.Results[0].Outcome != Skipped || r.Results[0].Reason != "untagged a:1; tags changed: b:1 now names another image" || !slices.Equal(f.removed, []string{"a:1"}) {
		t.Fatalf("%+v removed %v", r.Results[0], f.removed)
	}
	if r.Reclaimed != 0 {
		t.Errorf("Reclaimed = %d", r.Reclaimed)
	}
}
