package audit

import (
	"strings"
	"testing"
)

// ranged is a record of one package with the events of its versions as a database lists
// them, each "introduced 0", "fixed 5.4" or "last_affected 5.3".
func ranged(id, word, name, ecosystem string, events ...string) osvRecord {
	r := osvRecord{ID: id}
	r.DatabaseSpecific.Severity = word
	a := osvAffected{Package: osvPackage{Name: name, Ecosystem: ecosystem}}
	rng := osvRange{Type: "ECOSYSTEM"}
	for _, e := range events {
		kind, version, _ := strings.Cut(e, " ")
		rng.Events = append(rng.Events, map[string]string{kind: version})
	}
	a.Ranges = []osvRange{{Type: "GIT", Events: []map[string]string{{"introduced": "0"}, {"fixed": "a001f2782501ad2d24986959f0239a354675f9dc"}}}, rng}
	r.Affected = []osvAffected{a}
	return r
}

// Two critical advisories of pyyaml 5.3 are fixed in 5.3.1 and in 5.4. The row named the
// first one's fix under the grade of both, and 5.3.1 is still critical.
func TestTheRowNamesAVersionThatEndsEveryAdvisoryOfItsGrade(t *testing.T) {
	const name, eco = "pyyaml", "PyPI"
	on := func(id, word string, events ...string) osvRecord { return ranged(id, word, name, eco, events...) }
	for _, tc := range []struct {
		what, version string
		records       []osvRecord
		want          string
	}{
		{"the later of two fixes", "5.3", []osvRecord{
			on("A", "CRITICAL", "introduced 5.1b7", "fixed 5.3.1"), on("B", "CRITICAL", "introduced 0", "fixed 5.4"),
		}, "critical, fixed in 5.4 — 2 advisories (2 critical)"},
		{"numbers and not letters", "5.3", []osvRecord{
			on("A", "CRITICAL", "introduced 0", "fixed 5.10"), on("B", "CRITICAL", "introduced 0", "fixed 5.9"),
		}, "critical, fixed in 5.10 — 2 advisories (2 critical)"},
		{"a fix the other one came back after", "5.3", []osvRecord{
			on("A", "CRITICAL", "introduced 0", "fixed 5.4", "introduced 6.0.0-0", "fixed 6.1"), on("B", "CRITICAL", "introduced 0", "fixed 6.0"),
		}, "critical, fixed in 6.1 — 2 advisories (2 critical)"},
		{"the lowest of those that end both", "5.3", []osvRecord{
			on("A", "CRITICAL", "introduced 0", "fixed 5.4", "introduced 6.0", "fixed 6.1"), on("B", "CRITICAL", "introduced 0", "fixed 5.5"),
		}, "critical, fixed in 5.5 — 2 advisories (2 critical)"},
		{"no version before the one in use", "5.3", []osvRecord{
			on("A", "CRITICAL", "introduced 0", "fixed 5.2", "introduced 5.3", "fixed 5.3.6"), on("B", "CRITICAL", "introduced 0", "fixed 5.1", "introduced 5.3", "fixed 5.4"),
		}, "critical, fixed in 5.4 — 2 advisories (2 critical)"},
		{"another grade's is later", "5.3", []osvRecord{
			on("A", "CRITICAL", "introduced 0", "fixed 5.3.1"), on("B", "MEDIUM", "introduced 0", "fixed 5.4"),
		}, "critical, fixed in 5.3.1, others in 5.4 — 2 advisories (1 critical, 1 medium)"},
		{"another grade's is earlier", "5.3", []osvRecord{
			on("A", "CRITICAL", "introduced 0", "fixed 5.4"), on("B", "", "introduced 0", "fixed 5.3.1"),
		}, "critical, fixed in 5.4 — 2 advisories (1 critical, 1 ungraded)"},
		{"another grade has none", "5.3", []osvRecord{
			on("A", "CRITICAL", "introduced 0", "fixed 5.4"), on("B", "LOW", "introduced 0"),
		}, "critical, fixed in 5.4 — 2 advisories (1 critical, 1 low)"},
		{"one of the grade has none", "5.3", []osvRecord{
			on("A", "CRITICAL", "introduced 0", "fixed 5.4"), on("B", "CRITICAL", "introduced 0"),
		}, "critical, no single fix known — 2 advisories (2 critical)"},
		{"one of the grade lists no versions", "5.3", []osvRecord{
			on("A", "CRITICAL", "introduced 0", "fixed 5.4"), {ID: "B", DatabaseSpecific: on("B", "CRITICAL").DatabaseSpecific},
		}, "critical, no single fix known — 2 advisories (2 critical)"},
		{"one ends at a version with no fix named", "5.3", []osvRecord{
			on("A", "CRITICAL", "introduced 0", "fixed 5.4"), on("B", "CRITICAL", "introduced 0", "fixed 5.2", "introduced 5.3", "last_affected 5.4"),
		}, "critical, no single fix known — 2 advisories (2 critical)"},
		{"a prerelease is no answer", "5.3", []osvRecord{
			on("A", "CRITICAL", "introduced 0", "fixed 5.4"), on("B", "CRITICAL", "introduced 0", "fixed 5.4rc1"),
		}, "critical, no single fix known — 2 advisories (2 critical)"},
		{"a version of another count", "1:5.3", []osvRecord{
			on("A", "CRITICAL", "introduced 0", "fixed 5.4"), on("B", "CRITICAL", "introduced 0", "fixed 5.5"),
		}, "critical, no single fix known — 2 advisories (2 critical)"},
		{"one advisory keeps the fix of each release line", "5.3", []osvRecord{
			on("A", "HIGH", "introduced 0", "fixed 5.3.6", "introduced 5.4", "fixed 5.4.1"),
		}, "high, fixed in 5.3.6 or 5.4.1 — 1 advisory (1 high)"},
	} {
		records, ids := map[string]osvRecord{}, []string{}
		for _, r := range tc.records {
			records[r.ID] = r
			ids = append(ids, r.ID)
		}
		line := advisoryLine(component{name: name, version: tc.version, ecosystem: eco}, classify(ids, records))
		if line != tc.want {
			t.Errorf("%s:\n got %q\nwant %q", tc.what, line, tc.want)
		}
		if len(line) > 96 {
			t.Errorf("%s: the line is %d characters, and the compact bound clips it at 96", tc.what, len(line))
		}
	}
}

// The gem built for a platform is the version before it, and one that has the fix was asked
// about as another version and reported as critical.
func TestAGemsPlatformIsNoPartOfItsVersion(t *testing.T) {
	lock := "GEM\n  remote: https://rubygems.org/\n  specs:\n" +
		"    nokogiri (1.18.9-x86_64-linux-gnu)\n      racc (~> 1.4)\n" +
		"    ffi (1.17.2-arm64-darwin)\n    jruby-openssl (0.15.4-java)\n    sqlite3 (2.7.3-x64-mingw-ucrt)\n" +
		"    rails (8.1.0.rc1)\n    google-protobuf (4.32.0.rc.1-x86_64-darwin)\n    rack (3.2.0)\n"
	want(t, parseGemfileLock(lock, "g"), "RubyGems", "nokogiri@1.18.9", "ffi@1.17.2", "jruby-openssl@0.15.4",
		"sqlite3@2.7.3", "rails@8.1.0.rc1", "google-protobuf@4.32.0.rc.1", "rack@3.2.0")
}
