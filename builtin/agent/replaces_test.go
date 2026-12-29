package agent

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A grant that stood and did not cover the call, one for the build of a plugin before it was
// upgraded, is replaced by the one that --ttl issues, on other terms than it had.
func TestAnAnswerWithATTLSaysWhatItReplaces(t *testing.T) {
	isolate(t)
	now := time.Now()
	r := park(t, "kv.get", "db-password")
	if verr := grant.Issue(grant.Grant{Target: "kv.get", Scope: "db-password", Agent: r.Agent, Digest: "sha256:old", Note: "tidy",
		MaxUses: 2, Issued: now.Add(-3 * time.Hour), Expires: now.Add(8 * time.Hour)}, true); verr != nil {
		t.Fatal(verr)
	}
	const want = `replaces the grant on db-password issued 3h ago: 8h left, 2 of 2 uses, note "tidy"`
	c := capability(t, "agent.approve")
	inputs := plugin.Resolve(c, plugin.Inputs{Caller: map[string]any{"id": r.ID, "ttl": "15m"}})
	v, err := c.Run(context.Background(), plugin.NewRequest(inputs, true, false).WithSurface(plugin.SurfaceCLI))
	if err != nil || !strings.Contains(v.(view.Text).Body, "\n"+want) {
		t.Errorf("a dry run: %+v, %v, want %s", v, err, want)
	}
	v, err = run(t, "agent.approve", map[string]any{"id": r.ID, "ttl": "15m"})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range v.(view.KeyValue).Pairs {
		if p.Key == "for" && strings.HasSuffix(p.Value, "; "+want) {
			return
		}
	}
	t.Errorf("the receipt says %+v, want %q", v, want)
}
