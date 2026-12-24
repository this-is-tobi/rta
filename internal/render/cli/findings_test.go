package cli

import (
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/findings"
)

// A report is read for how it went, so its first line keeps its count and its rows keep the
// start of what was found at the narrowest width a list is drawn at, and the flags that say
// they show every character do.
func TestAReportSaysHowItWentAtAnyWidth(t *testing.T) {
	r := &findings.Report{}
	group := findings.Group{ID: "files", Title: "files"}
	cite := findings.Reference{OWASP: "A02:2025 Security Misconfiguration", CWE: "CWE-522"}
	const long = "Claude Code (this project) config is world-readable (-rw-r--r--) — every account on this machine can " +
		"read what it holds, the credentials of each server it starts among them"
	r.Add(group, "/home/somebody/work/project/.mcp.json", findings.Fail, long, cite)
	r.Add(group, "rta itself", findings.Warn, long, cite)

	for _, width := range []int{60, 80, 120} {
		got := onScreen(t, r.Table(true), Options{Width: width})
		if !strings.Contains(got, "1 failing, 1 warning") || !strings.Contains(got, "Claude Code") {
			t.Errorf("at %d columns:\n%s", width, got)
		}
		if !strings.Contains(got, "hidden to fit: Reference") {
			t.Errorf("at %d columns nothing says that the reference is left off:\n%s", width, got)
		}
	}
	if got := onScreen(t, r.Table(true), Options{Width: 80, Wide: true}); strings.Count(got, long) != 2 {
		t.Errorf("--wide cuts a detail:\n%s", got)
	}
	wrapped := onScreen(t, r.Table(true), Options{Width: 80, Wrap: true})
	if strings.Contains(wrapped, "…") || !strings.Contains(wrapped, "among them") {
		t.Errorf("--no-trunc cuts a detail:\n%s", wrapped)
	}
}
