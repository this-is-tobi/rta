package agent

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/pkg/view"
)

// asksFor parks a call of agent's, and never the same one twice.
func asksFor(t *testing.T, agent, capID, record string) string {
	t.Helper()
	p, err := consent.Ask(consent.Call{Cap: capID, Safety: "write", Scopes: []string{record}, Agent: agent,
		Args: map[string]any{"key": record, "value": time.Now().UnixNano()}, Why: "no active grant"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p.Request.ID
}

// The other calls that a yes lets on run at once, so the person is told of them where they are
// asked and where they look first, and not only by the receipt.
func TestWhatElseGoesOnIsSaidBeforeTheAnswer(t *testing.T) {
	configDir := roleSetup(t)
	ownRole(t, configDir, "  dev:\n    grants:\n      - kv.get\n      - kv.set\n  narrow:\n    grants:\n      - kv.get db-password\n")
	id := asksFor(t, "claude", "kv.get", "db-password")
	same := "claude's kv.get db-password (request " + asksFor(t, "claude", "kv.get", "db-password") + ")"
	asksFor(t, "claude", "kv.get", "api-token")
	asksFor(t, "copilot", "kv.get", "db-password")
	for name, c := range map[string]struct {
		values map[string]any
		want   string
	}{
		"a grant":       {map[string]any{"ttl": "15m"}, "1 other waiting call would go on:\n  " + same},
		"a role":        {map[string]any{"role": "narrow"}, "1 other waiting call would go on:\n  " + same},
		"a wider role":  {map[string]any{"role": "dev"}, "2 other waiting calls would go on:\n  claude's kv.get "},
		"once":          {nil, ""},
		"no such role":  {map[string]any{"role": "gone"}, ""},
		"no such time":  {map[string]any{"ttl": "soon"}, ""},
		"no such grant": {map[string]any{"ttl": "0s"}, ""},
	} {
		values := map[string]any{"id": id}
		for k, v := range c.values {
			values[k] = v
		}
		asked := terminal(t, "n")
		if _, err := allowAt(t, values, false, false); err != nil {
			t.Fatal(err)
		}
		if want := "  waiting     " + strings.ReplaceAll(c.want, "\n", "\n              "); c.want != "" && !strings.Contains(asked.card, want) {
			t.Errorf("%s: the card is\n%s\nwant in it\n%s", name, asked.card, want)
		} else if c.want == "" && strings.Contains(asked.card, "would go on") {
			t.Errorf("%s: the card speaks of others:\n%s", name, asked.card)
		}
		v, err := allowAt(t, values, true, false)
		if name == "no such role" {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if s, ok := v.(view.Sections); ok {
			v = s.Items[0].View
		}
		body := v.(view.Text).Body
		if c.want == "" && strings.Contains(body, "would go on") || !strings.Contains(body, c.want) {
			t.Errorf("%s: the dry run says\n%s\nwant in it\n%s", name, body, c.want)
		}
	}
}

// The queue is held from the first grant to the answer, and a refusal in between lets it go:
// every other call would wait out its time behind a lock that nobody holds any more.
func TestARefusedAnswerLetsTheQueueGo(t *testing.T) {
	ownRole(t, roleSetup(t), "  dev:\n    grants:\n      - kv.get\n")
	id := asksFor(t, "claude", "kv.get", "db-password")
	grants := filepath.Join(os.Getenv("RTA_DATA_DIR"), "grants.json")
	if err := os.MkdirAll(grants, 0o700); err != nil {
		t.Fatal(err)
	}
	if v, err := run(t, "agent.approve", map[string]any{"id": id, "role": "dev"}); err == nil {
		t.Fatalf("a role that could not be written was answered with %+v", v)
	}
	began := time.Now()
	held, err := consent.Hold(id)
	if err != nil || time.Since(began) > time.Second {
		t.Fatalf("the queue was taken after %s: %v", time.Since(began), err)
	}
	held.Release()
}
