// Package versions puts version numbers in order as the people who write them do: a
// package manager's, a kernel's and an image's tags are each more than semver allows.
package versions

import (
	"cmp"
	"slices"
	"strings"
)

// Less is the one comparison the registries need: is a behind b. It
// reads the numeric prefix of every dot- or dash-separated segment, so
// 6.8.0-45 sorts after 6.8.0-40 — the kernel's spelling, which pkg
// compares — and then ranks a version with a pre-release marker below the
// same release without one.
//
// That ranking was once left out as unreachable, since registries answer
// stable versions. The installed side is where a pre-release sits, though —
// a tool installed at a release candidate, a pipx --pre, a go install @rc —
// and read as numbers alone 2.0.0-rc.1 was 2.0.0.0.1, newer than 2.0.0,
// and PEP 440's 2.0.0rc1 was 2.0.0 itself: the candidate read ok for good
// once the release it led up to had shipped.
func Less(a, b string) bool { return Parse(a).Compare(Parse(b)) < 0 }

// Version is a version read once, for a list of them to be put in order by.
type Version struct {
	parts []int
	pre   []string
}

// Parse reads any text as a version: what is none is the lowest there is.
func Parse(v string) Version {
	release, pre := splitPrerelease(v)
	return Version{parts: versionParts(release), pre: runs(pre)}
}

// Compare is the order Less is one half of.
func (v Version) Compare(o Version) int {
	if c := slices.Compare(v.parts, o.parts); c != 0 {
		return c
	}
	switch {
	case len(v.pre) == 0 || len(o.pre) == 0:
		return cmp.Compare(len(o.pre), len(v.pre))
	}
	return compareRuns(v.pre, o.pre, false)
}

// Suffix is what a name has after its version, read once: the number of a build, the
// distribution it is on, or both.
type Suffix []string

// SuffixOf reads s as one.
func SuffixOf(s string) Suffix { return runs(s) }

// Newest puts the suffixes of one version as somebody reads them who wants the newest: none
// before any, the words of them by name, and of two numbers the higher first, r20 before r3
// and alpine3.21 before alpine3.9.
func (s Suffix) Newest(o Suffix) int { return compareRuns(s, o, true) }

// splitPrerelease separates a version's release from a pre-release marker
// after it: semver's 2.0.0-rc.1 and 1.5.0-beta.3, PEP 440's 2.0.0rc1 and
// 1.0.dev0.
//
// A marker is one of the words below, because what may follow a release is
// more than pre-releases: the kernel's -45 and -generic, a git describe's
// -dirty, a Python post-release's .post1, a platform somebody's --version
// prints. Each of those is left on the release, to be read as before, and
// none ranks the version below the release it names.
func splitPrerelease(v string) (release, pre string) {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexByte(v, '+'); i >= 0 {
		v = v[:i]
	}
	end := 0
	for end < len(v) && (isDigit(v[end]) || v[end] == '.' && end+1 < len(v) && isDigit(v[end+1])) {
		end++
	}
	marker := v[end:]
	if marker != "" && (marker[0] == '-' || marker[0] == '.') {
		marker = marker[1:]
	}
	lower := strings.ToLower(marker)
	for _, w := range []string{"alpha", "beta", "preview", "pre", "rc", "dev", "snapshot", "canary", "nightly", "next", "a", "b", "c"} {
		if rest, ok := strings.CutPrefix(lower, w); ok && (rest == "" || !isLetter(rest[0])) {
			return v[:end], lower
		}
	}
	return v, ""
}

// compareRuns orders two markers the way semver orders identifiers:
// runs of digits by value, runs of letters by spelling, digits before
// letters, and the shorter first when it is the other's beginning — so
// rc.1 < rc.2 < rc.10 and alpha < beta < rc, as a1 < b1 < rc1. With
// highest the runs of digits, and they alone, go the other way.
func compareRuns(a, b []string, highest bool) int {
	for i := 0; i < len(a) && i < len(b); i++ {
		x, y := a[i], b[i]
		switch xd, yd := isDigit(x[0]), isDigit(y[0]); {
		case xd && yd:
			x, y = strings.TrimLeft(x, "0"), strings.TrimLeft(y, "0")
			c := cmp.Or(cmp.Compare(len(x), len(y)), strings.Compare(x, y))
			if highest {
				c = -c
			}
			if c != 0 {
				return c
			}
			continue
		case xd != yd:
			if xd {
				return -1
			}
			return 1
		}
		if c := strings.Compare(x, y); c != 0 {
			return c
		}
	}
	return cmp.Compare(len(a), len(b))
}

// runs splits a marker into its runs of letters and of digits, every
// other character a separator: rc.10 is rc and 10, and rc10 is too.
func runs(s string) []string {
	var out []string
	separator := func(r rune) bool { return (r < 'a' || r > 'z') && (r < 'A' || r > 'Z') && (r < '0' || r > '9') }
	for _, field := range strings.FieldsFunc(s, separator) {
		start := 0
		for i := 1; i <= len(field); i++ {
			if i == len(field) || isDigit(field[i]) != isDigit(field[start]) {
				out = append(out, field[start:i])
				start = i
			}
		}
	}
	return out
}

func isDigit(c byte) bool  { return c >= '0' && c <= '9' }
func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

func versionParts(v string) []int {
	v = strings.TrimPrefix(strings.TrimSpace(v), "v")
	if i := strings.IndexByte(v, '+'); i >= 0 {
		v = v[:i]
	}
	parts := strings.FieldsFunc(v, func(r rune) bool { return r == '.' || r == '-' })
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		n := 0
		for _, ch := range p {
			if ch < '0' || ch > '9' {
				break
			}
			// Past any version, and short of where one more digit would wrap.
			if n = n*10 + int(ch-'0'); n > 1<<40 {
				break
			}
		}
		out = append(out, n)
	}
	return out
}
