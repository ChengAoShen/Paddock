// Package selfupdate is how a Paddock updates itself to the latest
// release: the release version comparison every machine uses, the check of
// a release's SHA256SUMS against its signature (made with the updater key
// of app/mygo.json, whose public half is compiled in here), and the CLI's
// own update (`paddock update`, and a Hub run by `paddock hub` updated at a
// paired device's request): download, verify, replace the binary, restart
// the services, roll back when the new one does not come up.
package selfupdate

import (
	"strconv"
	"strings"
)

// IsDev reports whether v is a build from source, which has no release:
// "", "dev", "0.0.0" or anything that is not a version.
func IsDev(v string) bool {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if v == "" || v == "dev" || v == "0.0.0" {
		return true
	}
	core, _, _ := strings.Cut(v, "-")
	core, _, _ = strings.Cut(core, "+")
	for _, p := range strings.Split(core, ".") {
		if _, err := strconv.Atoi(p); err != nil {
			return true
		}
	}
	return false
}

// Shown is v for people: "0.0.6", or "development build".
func Shown(v string) string {
	if IsDev(v) {
		return "development build"
	}
	return strings.TrimPrefix(strings.TrimSpace(v), "v")
}

// Compare compares release versions as semantic versioning does (numbers
// numerically, a prerelease before its release): -1, 0 or 1. ok is false
// when either is a development build, which is never older or newer than
// anything.
func Compare(a, b string) (c int, ok bool) {
	if IsDev(a) || IsDev(b) {
		return 0, false
	}
	a, b = strings.TrimPrefix(strings.TrimSpace(a), "v"), strings.TrimPrefix(strings.TrimSpace(b), "v")
	a, _, _ = strings.Cut(a, "+")
	b, _, _ = strings.Cut(b, "+")
	ac, apre, _ := strings.Cut(a, "-")
	bc, bpre, _ := strings.Cut(b, "-")
	as, bs := strings.Split(ac, "."), strings.Split(bc, ".")
	for i := 0; i < max(len(as), len(bs)); i++ {
		x, y := 0, 0
		if i < len(as) {
			x, _ = strconv.Atoi(as[i])
		}
		if i < len(bs) {
			y, _ = strconv.Atoi(bs[i])
		}
		if x != y {
			return sign(x - y), true
		}
	}
	switch {
	case apre == bpre:
		return 0, true
	case apre == "":
		return 1, true
	case bpre == "":
		return -1, true
	}
	return comparePre(apre, bpre), true
}

// Older reports whether a is a release older than b (false when either is
// a development build).
func Older(a, b string) bool {
	c, ok := Compare(a, b)
	return ok && c < 0
}

func comparePre(a, b string) int {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < min(len(as), len(bs)); i++ {
		x, xerr := strconv.Atoi(as[i])
		y, yerr := strconv.Atoi(bs[i])
		switch {
		case xerr == nil && yerr == nil:
			if x != y {
				return sign(x - y)
			}
		case xerr == nil:
			return -1
		case yerr == nil:
			return 1
		default:
			if c := strings.Compare(as[i], bs[i]); c != 0 {
				return c
			}
		}
	}
	return sign(len(as) - len(bs))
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
