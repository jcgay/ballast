package usage

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jcgay/ballast/internal/dockerhost"
	"github.com/jcgay/ballast/internal/testdaemon"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/image"
	"github.com/moby/moby/api/types/volume"
	"github.com/moby/moby/client"
)

func read(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func diskUsage(t *testing.T, api, fixture string) client.DiskUsageResult {
	t.Helper()
	url := testdaemon.New(t, api, map[string]string{
		"/version":   `{"Version":"18.09.7","ApiVersion":"1.39"}`,
		"/info":      `{"DockerRootDir":"/var/lib/docker"}`,
		"/system/df": read(t, fixture),
	})
	ctx := context.Background()
	cli, _, err := dockerhost.Connect(ctx, dockerhost.Endpoint{Host: "tcp://" + strings.TrimPrefix(url, "http://")})
	if err != nil {
		t.Fatal(err)
	}
	du, err := cli.DiskUsage(ctx, client.DiskUsageOptions{Containers: true, Images: true, Volumes: true, BuildCache: true, Verbose: true})
	if err != nil {
		t.Fatal(err)
	}
	return du
}

func byName(objs []Object, name string) Object {
	for _, o := range objs {
		if o.Name == name {
			return o
		}
	}
	return Object{}
}

func TestFromDiskUsage139(t *testing.T) {
	for _, tc := range []struct{ api, fixture string }{{"1.39", "df-1.39.json"}, {"1.47", "df-1.47.json"}} {
		t.Run(tc.api, func(t *testing.T) {
			var legacy struct{ LayersSize int64 }
			if err := json.Unmarshal([]byte(read(t, tc.fixture)), &legacy); err != nil {
				t.Fatal(err)
			}
			at := time.Unix(1700001000, 0)
			s := FromDiskUsage(diskUsage(t, tc.api, tc.fixture), at)

			if s.Totals.Images != legacy.LayersSize {
				t.Errorf("Totals.Images = %d, want %d", s.Totals.Images, legacy.LayersSize)
			}
			if s.Partial || !s.At.Equal(at) {
				t.Errorf("Partial=%v At=%v", s.Partial, s.At)
			}
			if len(s.Images) != 5 || len(s.Containers) != 2 || len(s.Volumes) != 3 || len(s.BuildCache) != 2 {
				t.Fatalf("counts: %d images, %d containers, %d volumes, %d cache", len(s.Images), len(s.Containers), len(s.Volumes), len(s.BuildCache))
			}

			dangling := byName(s.Images, "<none>")
			if !dangling.Dangling || len(dangling.Tags) != 0 || dangling.InUse {
				t.Errorf("dangling image: %+v", dangling)
			}
			web := byName(s.Images, "shop/web:1.0")
			if web.Unique != 150000000 || web.Shared != 50000000 || web.Size != 200000000 {
				t.Errorf("web sizes: %+v", web)
			}
			if !web.InUse || len(web.Users) != 1 || web.Users[0] != "shop-web-1" {
				t.Errorf("web users: %+v", web)
			}
			if v2 := byName(s.Images, "example/app:2.0"); v2.Shared != -1 || v2.Unique != -1 {
				t.Errorf("unknown shared: %+v", v2)
			}

			for _, n := range []string{"example/app:1.0", "example/app:2.0"} {
				if byName(s.Images, n).InUse {
					t.Errorf("%s should be unused", n)
				}
			}
			if !byName(s.Images, "example/batch:1.0").InUse {
				t.Error("example/batch:1.0 should be in use by old-job")
			}

			ctr := byName(s.Containers, "shop-web-1")
			if !ctr.InUse || ctr.State != "running" || ctr.ImageID != "sha256:aaa1" || ctr.Project != "shop" ||
				len(ctr.Volumes) != 1 || ctr.Volumes[0] != "shop_db" || ctr.Size != 1000 || ctr.LogSize != -1 {
				t.Errorf("container: %+v", ctr)
			}
			if old := byName(s.Containers, "old-job"); old.InUse || old.Size != 5000 {
				t.Errorf("old container: %+v", old)
			}

			db := byName(s.Volumes, "shop_db")
			if !db.InUse || len(db.Users) != 1 || db.Users[0] != "shop-web-1" || db.Size != 30000000 || db.Project != "shop" {
				t.Errorf("shop_db: %+v", db)
			}
			if o := byName(s.Volumes, "orphan"); o.InUse || len(o.Users) != 0 {
				t.Errorf("orphan: %+v", o)
			}
			if u := byName(s.Volumes, "unsized"); u.Size != -1 {
				t.Errorf("unsized Size = %d, want -1", u.Size)
			}

			used := byName(s.BuildCache, "[build 1/3] RUN make")
			if !used.InUse || used.Size != 7000000 || used.LastUsed.IsZero() {
				t.Errorf("cache: %+v", used)
			}
			if idle := byName(s.BuildCache, "[build 2/3] COPY . ."); idle.InUse || !idle.LastUsed.IsZero() {
				t.Errorf("idle cache: %+v", idle)
			}
		})
	}
}

func TestFromListsIsPartial(t *testing.T) {
	var images []image.Summary
	var containers []container.Summary
	var vols struct{ Volumes []volume.Volume }
	for name, dst := range map[string]any{"images.json": &images, "containers.json": &containers, "volumes.json": &vols} {
		if err := json.Unmarshal([]byte(read(t, "lists/"+name)), dst); err != nil {
			t.Fatal(err)
		}
	}
	s := FromLists(images, containers, vols.Volumes, time.Unix(1700001000, 0))

	if !s.Partial || len(s.BuildCache) != 0 {
		t.Errorf("Partial=%v BuildCache=%d", s.Partial, len(s.BuildCache))
	}
	for _, c := range s.Containers {
		if c.Size != -1 {
			t.Errorf("container %s Size = %d, want -1", c.Name, c.Size)
		}
	}
	for _, v := range s.Volumes {
		if v.Size != -1 {
			t.Errorf("volume %s Size = %d, want -1", v.Name, v.Size)
		}
	}
	web := byName(s.Images, "shop/web:1.0")
	if !web.InUse || len(web.Users) != 1 || web.Unique != -1 || web.Shared != -1 || web.Size != 200000000 {
		t.Errorf("web: %+v", web)
	}
	if db := byName(s.Volumes, "shop_db"); !db.InUse || len(db.Users) != 1 {
		t.Errorf("shop_db: %+v", db)
	}
}

func TestContainerWithoutName(t *testing.T) {
	for _, names := range [][]string{nil, {""}} {
		s := FromLists(nil, []container.Summary{{ID: "c9", Names: names}}, nil, time.Time{})
		if len(s.Containers) != 1 || s.Containers[0].Name != "" {
			t.Errorf("names %q: %+v", names, s.Containers)
		}
	}
}
