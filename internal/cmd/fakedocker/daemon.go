package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/moby/moby/api/types/build"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/mount"
	"github.com/moby/moby/api/types/system"
	"github.com/moby/moby/api/types/volume"
)

// apiVersion is below 1.52 so that /system/df keeps the legacy shape that
// every daemon ballast supports answers with.
const apiVersion = "1.47"

// dataset is the demo content. Sizes are bytes, ages are hours before now;
// IDs are derived from the names so the file stays readable.
type dataset struct {
	Layers map[string]int64 `json:"layers"`
	Images []struct {
		Key    string            `json:"key"`
		Tags   []string          `json:"tags"`
		Layers []string          `json:"layers"`
		Labels map[string]string `json:"labels"`
		Age    int               `json:"ageHours"`
	} `json:"images"`
	Containers []struct {
		Name    string            `json:"name"`
		Image   string            `json:"image"` // a tag or an image key
		State   string            `json:"state"`
		SizeRw  int64             `json:"sizeRw"`
		Volumes []string          `json:"volumes"`
		Labels  map[string]string `json:"labels"`
		Age     int               `json:"ageHours"`
	} `json:"containers"`
	Volumes []struct {
		Name   string            `json:"name"`
		Size   int64             `json:"size"`
		Labels map[string]string `json:"labels"`
		Age    int               `json:"ageHours"`
	} `json:"volumes"`
	BuildCache []struct {
		Type        string `json:"type"`
		Description string `json:"description"`
		Size        int64  `json:"size"`
		Shared      bool   `json:"shared"`
		InUse       bool   `json:"inUse"`
		Age         int    `json:"ageHours"`
		LastUsed    int    `json:"lastUsedHours"`
	} `json:"buildCache"`
}

type fakeImage struct {
	id     string
	tags   []string
	layers []string
	labels map[string]string
	at     time.Time
}

type fakeContainer struct {
	id, name, image, imageID string
	state                    container.ContainerState
	sizeRw                   int64
	volumes                  []string
	labels                   map[string]string
	at                       time.Time
}

type fakeVolume struct {
	name   string
	size   int64
	labels map[string]string
	at     time.Time
}

// daemon is the in-memory state; every handler holds mu.
type daemon struct {
	mu         sync.Mutex
	layers     map[string]int64
	images     []*fakeImage
	containers []*fakeContainer
	volumes    []*fakeVolume
	cache      []build.CacheRecord
	dfDelay    time.Duration
}

func hash(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }

func newDaemon(data []byte, now time.Time) (*daemon, error) {
	var ds dataset
	if err := json.Unmarshal(data, &ds); err != nil {
		return nil, err
	}
	ago := func(h int) time.Time { return now.Add(-time.Duration(h) * time.Hour) }
	d := &daemon{layers: ds.Layers}
	byRef := map[string]*fakeImage{}
	for _, i := range ds.Images {
		img := &fakeImage{id: "sha256:" + hash(i.Key), tags: i.Tags, layers: i.Layers, labels: i.Labels, at: ago(i.Age)}
		for _, l := range i.Layers {
			if _, ok := ds.Layers[l]; !ok {
				return nil, fmt.Errorf("image %s: unknown layer %s", i.Key, l)
			}
		}
		d.images = append(d.images, img)
		byRef[i.Key] = img
		for _, t := range i.Tags {
			byRef[t] = img
		}
	}
	for _, c := range ds.Containers {
		img, ok := byRef[c.Image]
		if !ok {
			return nil, fmt.Errorf("container %s: unknown image %s", c.Name, c.Image)
		}
		d.containers = append(d.containers, &fakeContainer{
			id: hash(c.Name), name: c.Name, image: c.Image, imageID: img.id,
			state: container.ContainerState(c.State), sizeRw: c.SizeRw, volumes: c.Volumes, labels: c.Labels, at: ago(c.Age),
		})
	}
	for _, v := range ds.Volumes {
		d.volumes = append(d.volumes, &fakeVolume{name: v.Name, size: v.Size, labels: v.Labels, at: ago(v.Age)})
	}
	for _, b := range ds.BuildCache {
		last := ago(b.LastUsed)
		d.cache = append(d.cache, build.CacheRecord{
			ID: hash(b.Description)[:25], Type: b.Type, Description: b.Description, Size: b.Size,
			Shared: b.Shared, InUse: b.InUse, CreatedAt: ago(b.Age), LastUsedAt: &last, UsageCount: 1,
		})
	}
	return d, nil
}

var versionPrefix = regexp.MustCompile(`^/v[0-9.]+`)

func (d *daemon) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/_ping", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("OK")) })
	mux.HandleFunc("GET /version", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, system.VersionResponse{Version: "27.5.1", APIVersion: apiVersion, MinAPIVersion: "1.24", Os: "linux", Arch: "amd64"})
	})
	mux.HandleFunc("GET /info", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, system.Info{Name: "demo-host", DockerRootDir: "/var/lib/docker", ServerVersion: "27.5.1", OSType: "linux"})
	})
	mux.HandleFunc("GET /images/json", d.locked(func(w http.ResponseWriter, _ *http.Request) { reply(w, d.imageList(false)) }))
	mux.HandleFunc("GET /containers/json", d.locked(func(w http.ResponseWriter, r *http.Request) {
		all := r.URL.Query().Get("all")
		reply(w, d.containerList(all == "1" || all == "true", false))
	}))
	mux.HandleFunc("GET /volumes", d.locked(func(w http.ResponseWriter, _ *http.Request) {
		reply(w, volume.ListResponse{Volumes: d.volumeList(false), Warnings: []string{}})
	}))
	mux.HandleFunc("GET /system/df", d.df)
	mux.HandleFunc("GET /images/{name...}", d.locked(d.inspectImage)) // {name...}/json: a wildcard must end the pattern
	mux.HandleFunc("DELETE /images/{name...}", d.locked(d.removeImage))
	mux.HandleFunc("DELETE /containers/{id}", d.locked(d.removeContainer))
	mux.HandleFunc("DELETE /volumes/{name}", d.locked(d.removeVolume))
	mux.HandleFunc("POST /build/prune", d.locked(d.pruneCache))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Api-Version", apiVersion)
		w.Header().Set("Server", "Docker/27.5.1 (linux)")
		r.URL.Path = versionPrefix.ReplaceAllString(r.URL.Path, "")
		mux.ServeHTTP(w, r)
	})
}

func (d *daemon) locked(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		d.mu.Lock()
		defer d.mu.Unlock()
		h(w, r)
	}
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// fail answers like the Engine API, which the client turns into errdefs errors.
func fail(w http.ResponseWriter, status int, format string, a ...any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"message": fmt.Sprintf(format, a...)})
}

func (d *daemon) df(w http.ResponseWriter, r *http.Request) {
	select {
	case <-time.After(d.dfDelay):
	case <-r.Context().Done():
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	used := map[string]bool{}
	for _, i := range d.images {
		for _, l := range i.layers {
			used[l] = true
		}
	}
	var layersSize int64
	for l := range used {
		layersSize += d.layers[l]
	}
	reply(w, struct {
		LayersSize int64
		Images     []image.Summary
		Containers []container.Summary
		Volumes    []volume.Volume
		BuildCache []build.CacheRecord
	}{layersSize, d.imageList(true), d.containerList(true, true), d.volumeList(true), d.cache})
}

func (d *daemon) imageList(df bool) []image.Summary {
	refs := map[string]int{}
	for _, i := range d.images {
		for _, l := range i.layers {
			refs[l]++
		}
	}
	out := []image.Summary{}
	for _, i := range d.images {
		s := image.Summary{ID: i.id, RepoTags: i.tags, RepoDigests: []string{}, Labels: i.labels, Created: i.at.Unix(), SharedSize: -1, Containers: -1}
		if len(i.tags) == 0 {
			s.RepoTags = []string{"<none>:<none>"}
		}
		var shared int64
		for _, l := range i.layers {
			s.Size += d.layers[l]
			if refs[l] > 1 {
				shared += d.layers[l]
			}
		}
		if df {
			s.SharedSize, s.Containers = shared, int64(len(d.usersOf(i)))
		}
		out = append(out, s)
	}
	return out
}

func (d *daemon) containerList(all, df bool) []container.Summary {
	out := []container.Summary{}
	for _, c := range d.containers {
		if !all && c.state != container.StateRunning {
			continue
		}
		s := container.Summary{ID: c.id, Names: []string{"/" + c.name}, Image: c.image, ImageID: c.imageID, Command: "/entrypoint.sh",
			Created: c.at.Unix(), Labels: c.labels, State: c.state, Status: string(c.state), Mounts: []container.MountPoint{}}
		for _, v := range c.volumes {
			s.Mounts = append(s.Mounts, container.MountPoint{Type: mount.TypeVolume, Name: v, Destination: "/data/" + v, Driver: "local", RW: true})
		}
		if df {
			s.SizeRw = c.sizeRw
		}
		out = append(out, s)
	}
	return out
}

func (d *daemon) volumeList(df bool) []volume.Volume {
	out := []volume.Volume{}
	for _, v := range d.volumes {
		s := volume.Volume{Name: v.name, Driver: "local", Scope: "local", Labels: v.labels, CreatedAt: v.at.Format(time.RFC3339),
			Mountpoint: "/var/lib/docker/volumes/" + v.name + "/_data", Options: map[string]string{}}
		if df {
			s.UsageData = &volume.UsageData{Size: v.size, RefCount: int64(len(d.mountersOf(v.name)))}
		}
		out = append(out, s)
	}
	return out
}

func (d *daemon) usersOf(i *fakeImage) (out []*fakeContainer) {
	for _, c := range d.containers {
		if c.imageID == i.id {
			out = append(out, c)
		}
	}
	return out
}

func (d *daemon) mountersOf(name string) (out []string) {
	for _, c := range d.containers {
		if slices.Contains(c.volumes, name) {
			out = append(out, c.id)
		}
	}
	return out
}

func running(c *fakeContainer) bool {
	return slices.Contains([]container.ContainerState{container.StateRunning, container.StatePaused, container.StateRestarting}, c.state)
}

func (d *daemon) findImage(ref string) int {
	return slices.IndexFunc(d.images, func(i *fakeImage) bool {
		return i.id == ref || i.id == "sha256:"+ref || slices.Contains(i.tags, ref)
	})
}

func (d *daemon) inspectImage(w http.ResponseWriter, r *http.Request) {
	ref, ok := strings.CutSuffix(r.PathValue("name"), "/json")
	idx := d.findImage(ref)
	if !ok || idx < 0 {
		fail(w, http.StatusNotFound, "No such image: %s", ref)
		return
	}
	i := d.images[idx]
	reply(w, image.InspectResponse{ID: i.id, RepoTags: i.tags, Created: i.at.Format(time.RFC3339Nano)})
}

// removeImage follows docker rmi without force: a tag of a multi-tag image is
// only untagged; an image a container uses, or an ID with several tags, is refused.
func (d *daemon) removeImage(w http.ResponseWriter, r *http.Request) {
	ref := r.PathValue("name")
	idx := d.findImage(ref)
	if idx < 0 {
		fail(w, http.StatusNotFound, "No such image: %s", ref)
		return
	}
	img := d.images[idx]
	byTag := slices.Contains(img.tags, ref)
	if byTag && len(img.tags) > 1 {
		img.tags = slices.DeleteFunc(slices.Clone(img.tags), func(t string) bool { return t == ref })
		reply(w, []image.DeleteResponse{{Untagged: ref}})
		return
	}
	if !byTag && len(img.tags) > 1 {
		fail(w, http.StatusConflict, "conflict: unable to delete %s (must be forced) - image is referenced in multiple repositories", short(img.id))
		return
	}
	if users := d.usersOf(img); len(users) > 0 {
		if running(users[0]) {
			fail(w, http.StatusConflict, "conflict: unable to delete %s (cannot be forced) - image is being used by running container %s", short(img.id), users[0].id[:12])
		} else {
			fail(w, http.StatusConflict, "conflict: unable to remove repository reference %q (must force) - container %s is using its referenced image %s", ref, users[0].id[:12], short(img.id))
		}
		return
	}
	var resp []image.DeleteResponse
	for _, t := range img.tags {
		resp = append(resp, image.DeleteResponse{Untagged: t})
	}
	d.images = slices.Delete(d.images, idx, idx+1)
	reply(w, append(resp, image.DeleteResponse{Deleted: img.id}))
}

func short(id string) string { return strings.TrimPrefix(id, "sha256:")[:12] }

func (d *daemon) removeContainer(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	idx := slices.IndexFunc(d.containers, func(c *fakeContainer) bool {
		return c.id == id || c.name == strings.TrimPrefix(id, "/") || (len(id) >= 12 && strings.HasPrefix(c.id, id))
	})
	if idx < 0 {
		fail(w, http.StatusNotFound, "No such container: %s", id)
		return
	}
	if c := d.containers[idx]; running(c) {
		fail(w, http.StatusConflict, "cannot remove container \"/%s\": container is %s: stop the container before removing or force remove", c.name, c.state)
		return
	}
	d.containers = slices.Delete(d.containers, idx, idx+1)
	w.WriteHeader(http.StatusNoContent)
}

func (d *daemon) removeVolume(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	idx := slices.IndexFunc(d.volumes, func(v *fakeVolume) bool { return v.name == name })
	if idx < 0 {
		fail(w, http.StatusNotFound, "get %s: no such volume", name)
		return
	}
	if users := d.mountersOf(name); len(users) > 0 {
		fail(w, http.StatusConflict, "remove %s: volume is in use - [%s]", name, strings.Join(users, ", "))
		return
	}
	d.volumes = slices.Delete(d.volumes, idx, idx+1)
	w.WriteHeader(http.StatusNoContent)
}

// pruneCache removes the records not in use and last used before the until
// (or unused-for) filter; without a filter, every record not in use.
func (d *daemon) pruneCache(w http.ResponseWriter, r *http.Request) {
	var filters map[string]map[string]bool
	if f := r.URL.Query().Get("filters"); f != "" {
		if err := json.Unmarshal([]byte(f), &filters); err != nil {
			fail(w, http.StatusBadRequest, "invalid filter: %v", err)
			return
		}
	}
	var age time.Duration
	for term, values := range filters {
		if term != "until" && term != "unused-for" {
			fail(w, http.StatusBadRequest, "invalid filter '%s'", term)
			return
		}
		for v := range values {
			var err error
			if age, err = time.ParseDuration(v); err != nil {
				fail(w, http.StatusBadRequest, "invalid filter '%s=%s': %v", term, v, err)
				return
			}
		}
	}
	cutoff := time.Now().Add(-age)
	report := build.CachePruneReport{CachesDeleted: []string{}}
	d.cache = slices.DeleteFunc(d.cache, func(c build.CacheRecord) bool {
		if c.InUse || c.LastUsedAt.After(cutoff) {
			return false
		}
		report.CachesDeleted = append(report.CachesDeleted, c.ID)
		report.SpaceReclaimed += uint64(c.Size)
		return true
	})
	reply(w, report)
}
