// Package update checks GitHub for a newer release and installs it after verifying a signature.
package update

import (
	"fmt"
	"strconv"
	"strings"
)

// Version is set at build time: -ldflags "-X owohost/internal/update.Version=v0.2.0".
// A build without it reports "dev" and never offers to update itself.
var Version = "dev"

type semver struct {
	nums [3]int
	pre  []string
}

func parse(v string) (semver, error) {
	var s semver
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	v, _, _ = strings.Cut(v, "+")
	core, pre, hasPre := strings.Cut(v, "-")
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return s, fmt.Errorf("not a version: %q", v)
	}
	for i, p := range parts {
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return s, fmt.Errorf("not a version: %q", v)
		}
		s.nums[i] = n
	}
	if hasPre {
		s.pre = strings.Split(pre, ".")
	}
	return s, nil
}

// Compare orders two versions by semantic versioning: -1, 0 or 1.
func Compare(a, b string) (int, error) {
	x, err := parse(a)
	if err != nil {
		return 0, err
	}
	y, err := parse(b)
	if err != nil {
		return 0, err
	}
	for i := range x.nums {
		if x.nums[i] != y.nums[i] {
			return sign(x.nums[i] - y.nums[i]), nil
		}
	}
	switch {
	case len(x.pre) == 0 && len(y.pre) == 0:
		return 0, nil
	case len(x.pre) == 0:
		return 1, nil // a release is newer than its pre-releases
	case len(y.pre) == 0:
		return -1, nil
	}
	for i := 0; i < len(x.pre) && i < len(y.pre); i++ {
		if c := comparePre(x.pre[i], y.pre[i]); c != 0 {
			return c, nil
		}
	}
	return sign(len(x.pre) - len(y.pre)), nil
}

func comparePre(a, b string) int {
	na, ea := strconv.Atoi(a)
	nb, eb := strconv.Atoi(b)
	switch {
	case ea == nil && eb == nil:
		return sign(na - nb)
	case ea == nil:
		return -1 // numbers sort before words
	case eb == nil:
		return 1
	}
	return sign(strings.Compare(a, b))
}

func sign(n int) int {
	switch {
	case n < 0:
		return -1
	case n > 0:
		return 1
	}
	return 0
}

// Newer reports whether latest is a newer version than current. Unreadable versions are never newer.
func Newer(current, latest string) bool {
	c, err := Compare(current, latest)
	return err == nil && c < 0
}
