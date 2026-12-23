package view

import "testing"

// The worst thing noted is the line, the first of two equals, and what could not be
// read is told together and after everything that was.
func TestAPageOpensOnTheWorstThingItFound(t *testing.T) {
	for name, tc := range map[string]struct {
		note func(*Verdict)
		want Pair
	}{
		"nothing": {func(*Verdict) {}, Pair{Key: "status", Value: "ok", Status: "ok"}},
		"the first of two warnings": {func(v *Verdict) { v.Warn("2 calls waiting on you"); v.Warn("locks") },
			Pair{Key: "status", Value: "warn — 2 calls waiting on you", Status: "warn"}},
		"a failure after a warning": {func(v *Verdict) { v.Warn("a"); v.Fail("no route"); v.Fail("no dns"); v.Warn("b") },
			Pair{Key: "status", Value: "fail — no route", Status: "fail"}},
		"lines that could not be read": {func(v *Verdict) { v.Unread("nodes"); v.Unread("quotas", "certs") },
			Pair{Key: "status", Value: "warn — nodes, quotas, certs could not be read", Status: "warn"}},
		"a warning after a line that could not be read": {func(v *Verdict) { v.Unread("nodes"); v.Warn("2 pods pending") },
			Pair{Key: "status", Value: "warn — 2 pods pending", Status: "warn"}},
	} {
		var v Verdict
		tc.note(&v)
		if got := v.Line(); got != tc.want {
			t.Errorf("%s: the line is %+v, want %+v", name, got, tc.want)
		}
		if got, want := v.OK(), tc.want.Status == "ok"; got != want {
			t.Errorf("%s: OK is %v, want %v", name, got, want)
		}
	}
	if got, want := StatusLine("ok", "no store yet"), (Pair{Key: "status", Value: "ok — no store yet", Status: "ok"}); got != want {
		t.Errorf("a line in the page's own words is %+v, want %+v", got, want)
	}
}
