package usage

import (
	"slices"
	"testing"
	"time"
)

func protectedNames(s Snapshot) (names []string) {
	for _, list := range [][]Object{s.Images, s.Containers, s.Volumes} {
		for _, o := range list {
			if o.Protected {
				names = append(names, o.Name)
			}
		}
	}
	slices.Sort(names)
	return names
}

func TestProtect(t *testing.T) {
	snap := func() Snapshot {
		return FromDiskUsage(diskUsage(t, "1.47", "df-1.47.json"), time.Unix(1700001000, 0))
	}
	closure := []string{"shop-web-1", "shop/web:1.0", "shop_db"}

	for _, tc := range []struct {
		name    string
		protect string
		label   bool
		want    []string
	}{
		{"label on container", "", true, closure},
		{"project name", "shop", false, closure},
		{"only separators", " , ", false, nil},
		{"substring of a volume name, case insensitive", "ORPHA", false, []string{"orphan"}},
		{"substring of tags, case insensitive", "APP", false, []string{"example/app:1.0", "example/app:2.0"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := snap()
			if tc.label {
				for i := range s.Containers {
					if s.Containers[i].Name == "shop-web-1" {
						s.Containers[i].Labels[ProtectLabel] = "true"
					}
				}
			}
			ParseProtect(tc.protect).Apply(&s)
			if got := protectedNames(s); !slices.Equal(got, tc.want) {
				t.Errorf("protected = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestParseProtect(t *testing.T) {
	if got := ParseProtect(" a, ,b ").Names; !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("Names = %q", got)
	}
}

func TestProtectReason(t *testing.T) {
	reasons := func(s Snapshot) map[string]string {
		m := map[string]string{}
		for _, list := range [][]Object{s.Images, s.Containers, s.Volumes} {
			for _, o := range list {
				m[o.Name] = o.ProtectReason
			}
		}
		return m
	}
	snap := func() Snapshot {
		return FromDiskUsage(diskUsage(t, "1.47", "df-1.47.json"), time.Unix(1700001000, 0))
	}

	s := snap()
	for i := range s.Containers {
		if s.Containers[i].Name == "shop-web-1" {
			s.Containers[i].Labels[ProtectLabel] = "true"
		}
	}
	ParseProtect("").Apply(&s)
	got := reasons(s)
	for name, want := range map[string]string{
		"shop-web-1":   "label ballast.protect=true",
		"shop/web:1.0": "used by protected container shop-web-1",
		"shop_db":      "used by protected container shop-web-1",
		"orphan":       "",
	} {
		if got[name] != want {
			t.Errorf("label: reason of %s = %q, want %q", name, got[name], want)
		}
	}

	s = snap()
	ParseProtect("ORPHA").Apply(&s)
	if got := reasons(s)["orphan"]; got != "--protect ORPHA" {
		t.Errorf("--protect: reason = %q", got)
	}
}
