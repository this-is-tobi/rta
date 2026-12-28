package audit

import (
	"slices"
	"sort"
	"strconv"
	"strings"
)

// oneFix is the lowest version that ends every one of classes for c, and "" where none is
// known to. fixedFor names every fix a record lists because choosing one needs the order of
// that ecosystem's versions; between two advisories one has to be chosen, since the fix of
// the first says nothing of the second: pyyaml 5.3 was told to move to 5.3.1, which another
// critical one still held.
//
// What every ecosystem agrees on is a release of plain numbers, so only one of those is ever
// the answer. A version with more to it (a prerelease, a distribution's revision) is read as
// the numbers it opens with and always against the answer: affected from them on, and fixed
// only past them, so that one is never past its own fix. Such a row names no version where a
// reader who knows the ecosystem could, and none that is still affected.
func oneFix(c component, classes []vulnClass) string {
	now, _, ok := release(c.version)
	if !ok {
		return ""
	}
	best, lowest := "", []int(nil)
	for _, class := range classes {
		for _, fix := range fixedFor(class.rec, c.name, c.ecosystem) {
			at, _, ok := release(fix)
			if !ok || slices.Compare(at, now) <= 0 || best != "" && slices.Compare(at, lowest) >= 0 {
				continue
			}
			if !slices.ContainsFunc(classes, func(other vulnClass) bool { return holds(other.rec, c, at) }) {
				best, lowest = fix, at
			}
		}
	}
	return best
}

// holds is whether rec may still be about c at the release at. A record that lists no fix
// holds every version.
func holds(rec osvRecord, c component, at []int) bool {
	if len(fixedFor(rec, c.name, c.ecosystem)) == 0 {
		return true
	}
	for _, a := range rec.Affected {
		if a.Package.Name != c.name || !strings.EqualFold(a.Package.Ecosystem, c.ecosystem) {
			continue
		}
		for _, rng := range a.Ranges {
			if rng.Type != rangeOfCommits && inRange(rng.Events, at) {
				return true
			}
		}
	}
	return false
}

// inRange walks the events of a range up to the release at, in the order of their versions
// and, between two that open with the same numbers, in the record's own.
func inRange(events []map[string]string, at []int) bool {
	type bound struct {
		numbers []int
		opens   bool
	}
	var passed []bound
	for _, ev := range events {
		for kind, version := range ev {
			numbers, whole, ok := release(version)
			if !ok {
				return true
			}
			past := slices.Compare(at, numbers)
			switch {
			case kind == "introduced" && past >= 0:
				passed = append(passed, bound{numbers, true})
			case kind == "fixed" && (past > 0 || past == 0 && whole), kind == "last_affected" && past > 0:
				passed = append(passed, bound{numbers, false})
			}
		}
	}
	sort.SliceStable(passed, func(i, j int) bool { return slices.Compare(passed[i].numbers, passed[j].numbers) < 0 })
	return len(passed) > 0 && passed[len(passed)-1].opens
}

// release is the numbers a version opens with, and whether they are the whole of it. The
// zeros that end them are left off, since 5.4 and 5.4.0 are one release everywhere. A
// version with an epoch has none: its numbers count from another start.
func release(version string) (numbers []int, whole, ok bool) {
	// Go's word for a major version its module's path does not say, which orders nothing.
	rest := strings.TrimSuffix(strings.TrimPrefix(version, "v"), "+incompatible")
	if strings.ContainsAny(rest, ":!") {
		return nil, false, false
	}
	for {
		digits := len(rest) - len(strings.TrimLeft(rest, "0123456789"))
		n, err := strconv.Atoi(rest[:digits])
		if err != nil {
			break
		}
		numbers, rest = append(numbers, n), rest[digits:]
		if !strings.HasPrefix(rest, ".") {
			whole = rest == ""
			break
		}
		rest = rest[1:]
	}
	ok = len(numbers) > 0
	for len(numbers) > 0 && numbers[len(numbers)-1] == 0 {
		numbers = numbers[:len(numbers)-1]
	}
	return numbers, whole, ok
}
