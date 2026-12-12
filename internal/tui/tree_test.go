package tui

import (
	"slices"
	"testing"
	"time"

	"github.com/jcgay/ballast/internal/usage"
)

func labels(ns []*Node) []string {
	var out []string
	for _, n := range ns {
		out = append(out, n.Label)
	}
	return out
}

func treeSnapshot() usage.Snapshot {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	return usage.Snapshot{
		Images: []usage.Object{
			{Kind: usage.KindImage, Name: "shop/web", Size: 300, Created: t0, Users: []string{"shop-web-1"}},
			{Kind: usage.KindImage, Name: "<none>", Size: 50, Created: t0.Add(time.Hour)},
			{Kind: usage.KindImage, Name: "example/app:1.0", Size: -1, Created: t0.Add(2 * time.Hour)},
			{Kind: usage.KindImage, Name: "example/batch:1.0", Size: 900, Created: t0.Add(3 * time.Hour)},
		},
		Containers: []usage.Object{
			{Kind: usage.KindContainer, Name: "shop-web-1", Project: "shop", Size: 10},
			{Kind: usage.KindContainer, Name: "old-job", Size: 20},
		},
		Volumes: []usage.Object{
			{Kind: usage.KindVolume, Name: "shop_db", Project: "shop", Size: 500},
			{Kind: usage.KindVolume, Name: "cache", Size: 5},
			{Kind: usage.KindVolume, Name: "web_data", Size: 7, Users: []string{"old-job", "shop-web-1"}},
		},
		BuildCache: []usage.Object{
			{Kind: usage.KindBuildCache, Name: "layer a", Size: 40, LastUsed: t0},
			{Kind: usage.KindBuildCache, Name: "layer b", Size: 60, LastUsed: t0.Add(time.Hour)},
		},
		Totals: usage.Totals{Images: 1000, Containers: 30, Volumes: 512, BuildCache: 100},
	}
}

func TestBuildByType(t *testing.T) {
	got := Build(treeSnapshot(), ByType, BySize)
	// sorted by size like every level, not in a fixed type order
	if want := []string{"Images", "Volumes", "Build cache", "Containers"}; !slices.Equal(labels(got), want) {
		t.Fatalf("groups = %v", labels(got))
	}
	for i, size := range []int64{1000, 512, 100, 30} {
		if got[i].Size != size {
			t.Errorf("%s size = %d, want Totals value %d", got[i].Label, got[i].Size, size)
		}
	}
	if got[0].Count != 4 || got[1].Count != 3 {
		t.Errorf("counts = %d, %d", got[0].Count, got[1].Count)
	}
	if want := []string{"example/batch:1.0", "shop/web", "<none>", "example/app:1.0"}; !slices.Equal(labels(got[0].Children), want) {
		t.Errorf("images = %v", labels(got[0].Children))
	}
	leaf := got[0].Children[0]
	if leaf.Object == nil || leaf.Size != 900 || leaf.Count != 1 || leaf.Children != nil {
		t.Errorf("leaf = %+v", leaf)
	}
	if got[0].Object != nil {
		t.Error("group carries an object")
	}
}

func TestBuildByProject(t *testing.T) {
	got := Build(treeSnapshot(), ByProject, BySize)
	if want := []string{"shop", "(no project)"}; !slices.Equal(labels(got), want) {
		t.Fatalf("groups = %v", labels(got))
	}
	shop := got[0]
	// volume shop_db, image shop/web (via its container), container, volume web_data (first user with a project)
	if want := []string{"shop_db", "shop/web", "shop-web-1", "web_data"}; !slices.Equal(labels(shop.Children), want) {
		t.Errorf("shop = %v", labels(shop.Children))
	}
	if shop.Size != 500+300+7+10 || shop.Count != 4 {
		t.Errorf("shop size=%d count=%d", shop.Size, shop.Count)
	}
	none := got[1]
	if want := []string{"example/batch:1.0", "layer b", "<none>", "layer a", "old-job", "cache", "example/app:1.0"}; !slices.Equal(labels(none.Children), want) {
		t.Errorf("no project = %v", labels(none.Children))
	}
	if none.Size != 900+60+40+20+50+5 {
		t.Errorf("no project size = %d", none.Size)
	}
}

func TestBuildByProjectGroupOrder(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s := usage.Snapshot{Volumes: []usage.Object{
		{Kind: usage.KindVolume, Name: "a1", Project: "alpha", Size: 1, Created: t0.Add(2 * time.Hour)},
		{Kind: usage.KindVolume, Name: "z1", Project: "zulu", Size: 9, Created: t0},
		{Kind: usage.KindVolume, Name: "m1", Project: "mike", Size: -1, Created: t0.Add(time.Hour)},
		{Kind: usage.KindVolume, Name: "n1", Size: 100},
	}}
	for by, want := range map[SortBy][]string{
		BySize: {"zulu", "alpha", "mike", "(no project)"},
		ByName: {"alpha", "mike", "zulu", "(no project)"},
		ByAge:  {"alpha", "mike", "zulu", "(no project)"},
	} {
		if got := labels(Build(s, ByProject, by)); !slices.Equal(got, want) {
			t.Errorf("sort %d: %v, want %v", by, got, want)
		}
	}
	if got := Build(s, ByProject, BySize)[2]; got.Size != -1 {
		t.Errorf("all-unknown group size = %d", got.Size)
	}
}

func TestSortBySizeUnknownLast(t *testing.T) {
	s := usage.Snapshot{Volumes: []usage.Object{
		{Name: "unknown", Size: -1},
		{Name: "small", Size: 1},
		{Name: "b", Size: 5},
		{Name: "a", Size: 5},
	}}
	got := labels(find(Build(s, ByType, BySize), "Volumes").Children)
	if want := []string{"a", "b", "small", "unknown"}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestSortByNameAndAge(t *testing.T) {
	got := Build(treeSnapshot(), ByType, ByName)
	if want := []string{"Build cache", "Containers", "Images", "Volumes"}; !slices.Equal(labels(got), want) {
		t.Errorf("groups by name = %v", labels(got))
	}
	if want := []string{"<none>", "example/app:1.0", "example/batch:1.0", "shop/web"}; !slices.Equal(labels(find(got, "Images").Children), want) {
		t.Errorf("by name = %v", labels(find(got, "Images").Children))
	}
	got = Build(treeSnapshot(), ByType, ByAge)
	if want := []string{"example/batch:1.0", "example/app:1.0", "<none>", "shop/web"}; !slices.Equal(labels(find(got, "Images").Children), want) {
		t.Errorf("by age = %v", labels(find(got, "Images").Children))
	}
	if want := []string{"layer b", "layer a"}; !slices.Equal(labels(find(got, "Build cache").Children), want) {
		t.Errorf("cache by age = %v", labels(find(got, "Build cache").Children))
	}
}

func find(ns []*Node, label string) *Node {
	for _, n := range ns {
		if n.Label == label {
			return n
		}
	}
	return &Node{}
}
