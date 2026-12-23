package agent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// A directory's name can hold a line break, an agent can make one of any name,
// and what follows the break read as a line of the page it was on.
func TestADirectorysNameIsOneLineOnEveryPage(t *testing.T) {
	isolate(t)
	dir := filepath.Join(t.TempDir(), "evil\nstatus  fail")
	if err := os.MkdirAll(filepath.Join(dir, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	at := recent()
	recordActivity(t,
		hookEvent(at, "claude", "s1", activity.EventSessionStart, func(e *activity.Event) {
			e.Cwd, e.Mode, e.History = dir, "bypassPermissions", filepath.Join(dir, "s1.jsonl")
		}),
		hookEvent(at, "claude", "s1", activity.EventCall, func(e *activity.Event) {
			e.Cwd, e.Call, e.Tool, e.Kind, e.Subject = dir, "c1", "Bash", activity.KindShell, "make"
		}),
	)
	for name, values := range map[string]map[string]any{
		"agent.overview":     nil,
		"agent.session.list": {"detail": true},
		"agent.session.show": {"session": "s1", "detail": true},
		"agent.session.call": {"call": "s1/1"},
	} {
		v, err := run(t, name, values)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		drawn, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(drawn), `evil\nstatus`) {
			t.Errorf("%s breaks the line at a directory's name: %s", name, drawn)
		}
		if !strings.Contains(string(drawn), `evil\\nstatus`) {
			t.Errorf("%s does not write the break out: %s", name, drawn)
		}
	}
	for _, s := range suggestSessions(t.Context(), plugin.Request{}) {
		if strings.Contains(s, "\n") {
			t.Errorf("completion offers %q", s)
		}
	}
}
