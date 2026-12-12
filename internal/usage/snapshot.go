// Package usage models what Docker stores on disk as a snapshot of objects.
package usage

import (
	"slices"
	"strings"
	"time"

	"github.com/moby/moby/api/types/build"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/volume"
	"github.com/moby/moby/client"
)

type Kind int

const (
	KindImage Kind = iota
	KindContainer
	KindVolume
	KindBuildCache
)

const composeProject = "com.docker.compose.project"

// Object is one image, container, volume or build cache record.
type Object struct {
	Kind          Kind
	ID            string
	Name          string   // first tag | container name without "/" | volume name | cache description
	Tags          []string // images only, "<none>:<none>" removed
	Project       string   // label com.docker.compose.project
	Labels        map[string]string
	Size          int64 // displayed and sorted: image total, container SizeRw, volume UsageData.Size, cache Size; -1 unknown
	Unique        int64 // images: Size - max(SharedSize,0); -1 unknown
	Shared        int64 // images: SharedSize; -1 unknown
	Created       time.Time
	LastUsed      time.Time // build cache only
	InUse         bool      // image: Containers>0; container: running/paused/restarting; volume: RefCount>0; cache: InUse
	Users         []string  // image: names of containers using it; volume: names of containers mounting it
	State         string    // containers
	ImageID       string    // containers
	Volumes       []string  // containers: mounted volume names
	Dangling      bool      // images without tags
	Protected     bool
	ProtectReason string // why Protected: the label, a --protect name or a protected container
	Problems      []Problem
	LogSize       int64 // containers, host mode only; -1 unknown
}

// Totals are the sizes Docker reports per kind; Images counts shared layers once.
type Totals struct{ Images, Containers, Volumes, BuildCache int64 }

type Snapshot struct {
	Images, Containers, Volumes, BuildCache []Object
	Totals                                  Totals
	Partial                                 bool // built from lists only: sizes may be -1, no build cache
	At                                      time.Time
}

// FromDiskUsage builds a complete snapshot from a /system/df result.
func FromDiskUsage(du client.DiskUsageResult, at time.Time) Snapshot {
	s := collect(du.Images.Items, du.Containers.Items, du.Volumes.Items, func(c container.Summary) int64 { return c.SizeRw })
	for _, r := range du.BuildCache.Items {
		s.BuildCache = append(s.BuildCache, cacheObject(r))
	}
	s.Totals = Totals{du.Images.TotalSize, du.Containers.TotalSize, du.Volumes.TotalSize, du.BuildCache.TotalSize}
	s.At = at
	return s
}

// FromLists builds a partial snapshot from the plain list endpoints, which
// carry no container size, volume size or build cache.
func FromLists(images []image.Summary, containers []container.Summary, volumes []volume.Volume, at time.Time) Snapshot {
	s := collect(images, containers, volumes, func(container.Summary) int64 { return -1 })
	for _, o := range s.Images {
		s.Totals.Images += max(o.Size, 0)
	}
	for _, o := range s.Volumes {
		s.Totals.Volumes += max(o.Size, 0)
	}
	s.Partial, s.At = true, at
	return s
}

func collect(images []image.Summary, containers []container.Summary, volumes []volume.Volume, ctrSize func(container.Summary) int64) Snapshot {
	var s Snapshot
	usersOfImage := map[string][]string{}
	usersOfVolume := map[string][]string{}
	for _, c := range containers {
		o := containerObject(c, ctrSize(c))
		s.Containers = append(s.Containers, o)
		usersOfImage[c.ImageID] = append(usersOfImage[c.ImageID], o.Name)
		for _, v := range o.Volumes {
			usersOfVolume[v] = append(usersOfVolume[v], o.Name)
		}
	}
	for _, i := range images {
		o := imageObject(i)
		o.Users = usersOfImage[i.ID]
		o.InUse = o.InUse || len(o.Users) > 0
		s.Images = append(s.Images, o)
	}
	for _, v := range volumes {
		o := volumeObject(v)
		o.Users = usersOfVolume[v.Name]
		o.InUse = o.InUse || len(o.Users) > 0
		s.Volumes = append(s.Volumes, o)
	}
	return s
}

func imageObject(i image.Summary) Object {
	var tags []string
	for _, t := range i.RepoTags {
		if t != "<none>:<none>" {
			tags = append(tags, t)
		}
	}
	o := Object{
		Kind: KindImage, ID: i.ID, Name: "<none>", Tags: tags, Dangling: len(tags) == 0,
		Project: i.Labels[composeProject], Labels: i.Labels,
		Size: i.Size, Unique: -1, Shared: i.SharedSize,
		Created: time.Unix(i.Created, 0), InUse: i.Containers > 0, LogSize: -1,
	}
	if len(tags) > 0 {
		o.Name = tags[0]
	}
	if i.Size >= 0 && i.SharedSize >= 0 {
		o.Unique = i.Size - i.SharedSize
	}
	return o
}

func containerObject(c container.Summary, size int64) Object {
	o := Object{
		Kind: KindContainer, ID: c.ID, Project: c.Labels[composeProject], Labels: c.Labels,
		Size: size, Unique: -1, Shared: -1, Created: time.Unix(c.Created, 0),
		State: string(c.State), ImageID: c.ImageID, LogSize: -1,
		InUse: slices.Contains([]container.ContainerState{container.StateRunning, container.StatePaused, container.StateRestarting}, c.State),
	}
	if len(c.Names) > 0 {
		o.Name = strings.TrimPrefix(c.Names[0], "/")
	}
	for _, m := range c.Mounts {
		if m.Type == "volume" && m.Name != "" {
			o.Volumes = append(o.Volumes, m.Name)
		}
	}
	return o
}

func volumeObject(v volume.Volume) Object {
	o := Object{
		Kind: KindVolume, ID: v.Name, Name: v.Name, Project: v.Labels[composeProject], Labels: v.Labels,
		Size: -1, Unique: -1, Shared: -1, LogSize: -1,
	}
	o.Created, _ = time.Parse(time.RFC3339, v.CreatedAt)
	if v.UsageData != nil {
		o.Size, o.InUse = v.UsageData.Size, v.UsageData.RefCount > 0
	}
	return o
}

func cacheObject(r build.CacheRecord) Object {
	o := Object{
		Kind: KindBuildCache, ID: r.ID, Name: r.Description, Size: r.Size, Unique: -1, Shared: -1,
		Created: r.CreatedAt, InUse: r.InUse, LogSize: -1,
	}
	if r.LastUsedAt != nil {
		o.LastUsed = *r.LastUsedAt
	}
	return o
}
