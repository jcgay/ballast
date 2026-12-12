package usage

import (
	"fmt"
	"math"
	"time"
)

// Bytes formats a size in decimal units like docker system df; -1 is "?".
func Bytes(n int64) string {
	if n < 0 {
		return "?"
	}
	if n < 1000 {
		return fmt.Sprintf("%d B", n)
	}
	f := float64(n)
	for _, u := range []string{"kB", "MB", "GB", "TB"} {
		f /= 1000
		// compare the rounded value, or 999_950 would print "1000.0 kB"
		if math.Round(f*10) < 10000 || u == "TB" {
			return fmt.Sprintf("%.1f %s", f, u)
		}
	}
	return ""
}

// FormatAge displays a minimum age as "1h", "24h" or "7d".
func FormatAge(d time.Duration) string {
	if d >= 24*time.Hour && d%(24*time.Hour) == 0 && d >= 7*24*time.Hour {
		return fmt.Sprintf("%dd", d/(24*time.Hour))
	}
	return fmt.Sprintf("%dh", int(d.Hours()))
}
