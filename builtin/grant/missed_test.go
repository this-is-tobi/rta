package grant

import (
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// **A revoke that matched nothing says what still stands.** "No active grant for kv.get, on
// tokk" is true and reads as all clear, beside the grant on tok that the person meant to
// take back.
func TestARevokeThatMatchesNothingSaysWhatStillStands(t *testing.T) {
	setup(t)
	allow := func(target, record, agent string) {
		t.Helper()
		run(t, allowH, map[string]any{"target": target, "scope": record, "agent": agent, "ttl": "15m"})
	}
	allow("kv.get", "tok", "claude")
	allow("kv.env", "", "codex")
	allow("todo.rm", "7", "claude")
	const tok = "kv.get tok for claude (15m left)"
	for _, c := range []struct {
		values map[string]any
		want   string
	}{
		{map[string]any{"target": "kv.get", "scope": "tokk"},
			"did you mean tok? `rta grant revoke kv.get tok` takes it back; still standing: " + tok},
		{map[string]any{"target": "kv.get", "scope": "tok", "agent": "cluade"},
			"did you mean claude? `rta grant revoke kv.get tok --agent claude` takes it back; still standing: " + tok},
		{map[string]any{"target": "kv", "agent": "cluade"},
			"did you mean claude? `rta grant revoke kv --agent claude` takes it back; still standing: " + tok + ", kv.env for codex (15m left)"},
		{map[string]any{"target": "kv.get", "scope": "tokk", "agent": "claude", "exact": true},
			"did you mean tok? `rta grant revoke kv.get tok --agent claude --exact` takes it back; still standing: " + tok},
		// Near nothing: what stands is said, and no guess is made.
		{map[string]any{"target": "kv.get", "agent": "nobody"}, "still standing: " + tok},
		// The names of a grant that the rest of the revoke would not take back are no guess.
		{map[string]any{"target": "kv.env", "scope": "tokk", "agent": "claude"}, "still standing: kv.env for codex (15m left)"},
		{map[string]any{"agent": "cluade"},
			"did you mean claude? `rta grant revoke --agent claude` takes it back; still standing: " + tok +
				", kv.env for codex (15m left), todo.rm 7 for claude (15m left)"},
		// Nothing stands for the capability named, and the roster is where to look.
		{map[string]any{"target": "todo.list"}, "`rta grant list` shows what is currently allowed"},
	} {
		for _, dry := range []bool{true, false} {
			verr := refusedAs(t, revokeH, plugin.NewRequest(c.values, dry, true).WithSurface(plugin.SurfaceCLI), "grant.notfound")
			if !strings.HasPrefix(verr.Message, "no active grant ") || verr.Hint != c.want {
				t.Errorf("%v (dry run %v) says %q\n%s\nwant the hint\n%s", c.values, dry, verr.Message, verr.Hint, c.want)
			}
		}
	}
	if got := standing(t); len(got) != 3 {
		t.Errorf("revokes that matched nothing left %+v", got)
	}

	// More than a few is a count, and the command that lists them.
	for _, record := range []string{"a", "b", "c", "d"} {
		allow("kv.get", record, "claude")
	}
	verr := refusedAs(t, revokeH, req(map[string]any{"target": "kv.get", "agent": "nobody"}), "grant.notfound")
	if !strings.HasSuffix(verr.Hint, "kv.get b for claude (15m left) and 2 more — `rta grant list` shows them") {
		t.Errorf("over five grants:\n%s", verr.Hint)
	}
}

// A record is whatever an agent named, and one that holds a line break is said on the line it
// is in.
func TestWhatARevokeMissedStaysOnItsLine(t *testing.T) {
	setup(t)
	run(t, allowH, map[string]any{"target": "kv.get", "scope": "a\nb", "agent": "claude"})
	verr := refusedAs(t, revokeH, req(map[string]any{"target": "kv.get", "scope": "a b"}), "grant.notfound")
	if strings.Contains(verr.Message+verr.Hint, "\n") || !strings.HasPrefix(verr.Hint, "did you mean ") {
		t.Errorf("said on more lines than one, or without the record:\n%s\n%s", verr.Message, verr.Hint)
	}
}

// A renewal that named a grant nobody holds is the same slip: the person walks away from an
// agent whose time runs out, told nothing went wrong.
func TestARenewalThatNamesWhatNobodyHoldsIsAFailure(t *testing.T) {
	setup(t)
	run(t, allowH, map[string]any{"target": "kv.get", "scope": "tok", "agent": "claude", "ttl": "15m"})
	const tok = "still standing: kv.get tok for claude (15m left)"
	for _, c := range []struct {
		values        map[string]any
		message, hint string
	}{
		{map[string]any{"target": "kv.get", "scope": "tokk"},
			"no active grant for kv.get, on tokk", "did you mean tok? `rta grant renew kv.get tok` extends it; " + tok},
		{map[string]any{"agent": "cluade", "ttl": "2h"},
			"no active grant for agent cluade", "did you mean claude? `rta grant renew --agent claude --ttl 2h` extends it; " + tok},
		{map[string]any{"target": "kv.get", "scope": "tok", "exact": true},
			"no active grant is exactly kv.get on tok, on the base connection, for no named agent", tok},
		{map[string]any{"target": "kv.gett"},
			"no active grant for kv.gett", "did you mean kv.get? `rta grant renew kv.get` extends it; `rta grant list` shows what is currently allowed"},
	} {
		for _, dry := range []bool{true, false} {
			verr := refusedAs(t, renewH, plugin.NewRequest(c.values, dry, true).WithSurface(plugin.SurfaceCLI), "grant.notfound")
			if verr.Message != c.message || verr.Hint != c.hint {
				t.Errorf("%v (dry run %v) says %q\n%s\nwant %q\n%s", c.values, dry, verr.Message, verr.Hint, c.message, c.hint)
			}
		}
	}
}

// The interface is handed the call as it names one.
func TestTheInterfaceIsToldWhatARevokeMissed(t *testing.T) {
	setup(t)
	run(t, allowH, map[string]any{"target": "kv.get", "scope": "tok", "agent": "claude"})
	verr := refusedAs(t, revokeH, reqTUI(map[string]any{"target": "kv.get", "scope": "tokk"}), "grant.notfound")
	if !strings.HasPrefix(verr.Hint, "did you mean tok? `grant.revoke target=kv.get scope=tok` takes it back; ") {
		t.Errorf("answered %q", verr.Hint)
	}
}
