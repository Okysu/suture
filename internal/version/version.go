package version

import (
	"strconv"
	"strings"
)

// Version is overridden at build time via:
// -ldflags "-X github.com/okysu/suture/internal/version.Version=v0.1.0"
var Version = "v0.1.0"

const (
	RepoOwner = "Okysu"
	RepoName  = "suture"
	RepoURL   = "https://github.com/Okysu/suture"
)

// IsNewer reports whether latest represents a strictly newer semantic version than current.
func IsNewer(latest, current string) bool {
	l := parseSemver(latest)
	c := parseSemver(current)
	for i := 0; i < 3; i++ {
		if l[i] != c[i] {
			return l[i] > c[i]
		}
	}
	return false
}

func parseSemver(v string) [3]int {
	v = strings.TrimSpace(strings.TrimPrefix(strings.TrimPrefix(v, "v"), "V"))
	if idx := strings.IndexAny(v, "-+"); idx >= 0 {
		v = v[:idx]
	}
	parts := strings.Split(v, ".")
	var out [3]int
	for i := 0; i < 3 && i < len(parts); i++ {
		n, _ := strconv.Atoi(parts[i])
		out[i] = n
	}
	return out
}
