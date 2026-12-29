package grant

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// **A revoke that matched nothing says what still stands.** "No active grant for kv.get, on
// tokk." is true and reads as all clear, beside the grant on tok that the person meant to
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
		want   []string
	}{
		{map[string]any{"target": "kv.get", "scope": "tokk"},
			[]string{"still standing: " + tok, "did you mean tok? `rta grant revoke kv.get tok` takes it back"}},
		{map[string]any{"target": "kv.get", "scope": "tok", "agent": "cluade"},
			[]string{"still standing: " + tok, "did you mean claude? `rta grant revoke kv.get tok --agent claude` takes it back"}},
		{map[string]any{"target": "kv", "agent": "cluade"},
			[]string{"still standing: " + tok + ", kv.env for codex (15m left)", "did you mean claude? `rta grant revoke kv --agent claude` takes it back"}},
		{map[string]any{"target": "kv.get", "scope": "tokk", "agent": "claude", "exact": true},
			[]string{"still standing: " + tok, "did you mean tok? `rta grant revoke kv.get tok --agent claude --exact` takes it back"}},
		// Near nothing: what stands is said, and no guess is made.
		{map[string]any{"target": "kv.get", "agent": "nobody"}, []string{"still standing: " + tok}},
		// The names of a grant that the rest of the revoke would not take back are no guess.
		{map[string]any{"target": "kv.env", "scope": "tokk", "agent": "claude"}, []string{"still standing: kv.env for codex (15m left)"}},
		{map[string]any{"agent": "cluade"},
			[]string{"still standing: " + tok + ", kv.env for codex (15m left), todo.rm 7 for claude (15m left)",
				"did you mean claude? `rta grant revoke --agent claude` takes it back"}},
		// Nothing stands for the capability named, which is then the whole answer.
		{map[string]any{"target": "todo.list"}, nil},
	} {
		for _, dry := range []bool{true, false} {
			v, err := revokeH(context.Background(), plugin.NewRequest(c.values, dry, true).WithSurface(plugin.SurfaceCLI))
			if err != nil {
				t.Fatalf("%v: %v", c.values, err)
			}
			lines := strings.Split(v.(view.Text).Body, "\n")
			if !strings.HasPrefix(lines[0], "No active grant ") || !slices.Equal(lines[1:], c.want) {
				t.Errorf("%v (dry run %v) says\n%s\nwant after the first line\n%s", c.values, dry, strings.Join(lines, "\n"), strings.Join(c.want, "\n"))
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
	body := run(t, revokeH, map[string]any{"target": "kv.get", "agent": "nobody"}).(view.Text).Body
	if !strings.HasSuffix(body, "kv.get b for claude (15m left) and 2 more — `rta grant list` shows them") {
		t.Errorf("over five grants:\n%s", body)
	}
}

// A record is whatever an agent named, and one that holds a line break is said on the line it
// is in.
func TestWhatARevokeMissedStaysOnItsLine(t *testing.T) {
	setup(t)
	run(t, allowH, map[string]any{"target": "kv.get", "scope": "a\nb", "agent": "claude"})
	body := run(t, revokeH, map[string]any{"target": "kv.get", "scope": "a b"}).(view.Text).Body
	if lines := strings.Split(body, "\n"); len(lines) != 3 || !strings.HasPrefix(lines[2], "did you mean ") {
		t.Errorf("said in %d lines, want 3:\n%s", len(lines), body)
	}
}

// The TUI's bar holds the first line, and the rest is on the page the answer opens as.
func TestTheInterfaceIsToldWhatARevokeMissed(t *testing.T) {
	setup(t)
	run(t, allowH, map[string]any{"target": "kv.get", "scope": "tok", "agent": "claude"})
	v, err := revokeH(context.Background(), plugin.NewRequest(map[string]any{"target": "kv.get", "scope": "tokk"}, false, true).WithSurface(plugin.SurfaceTUI))
	if err != nil {
		t.Fatal(err)
	}
	got := v.(view.Text)
	if got.Body != "No active grant for kv.get, on tokk." || len(got.Warnings) != 2 || !got.Warnings[0].Advisory ||
		!strings.HasPrefix(got.Warnings[0].Message, "still standing: kv.get tok for claude") || !strings.HasPrefix(got.Warnings[1].Message, "did you mean tok? ") {
		t.Errorf("answered %+v", got)
	}
}
