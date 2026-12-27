package mcp

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/this-is-tobi/rta/builtin/all"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/toolcall"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// What is said of a capability before anybody calls it is what a server answers the
// call. Asked of a server and not of the functions it asks, over the whole catalogue: a
// word that says less than the gate asks is read by the person deciding what an agent
// is let near.
func TestWhatIsSaidAnAgentNeedsIsWhatTheServerAnswers(t *testing.T) {
	reg := withNothingBehindIt(t)
	connected := config.Config{Profiles: map[string]config.Profile{}}
	for _, name := range []string{"one", "two"} {
		p := config.Profile{Plugins: map[string]config.Connection{}}
		for _, q := range reg.Plugins() {
			p.Plugins[q.Name] = config.Connection{}
		}
		connected.Profiles[name] = p
	}
	refusals := map[toolcall.Need]string{
		toolcall.NeedsNothing:      "",
		toolcall.NeedsGrant:        "core.grant.required",
		toolcall.NeedsProfileGrant: "core.profile.required",
	}
	for name, cfg := range map[string]config.Config{"no profile": {}, "profiles over every plugin": connected} {
		// One server for the whole catalogue, without the wait that a caller earns who is
		// refused again and again.
		s := connectWith(t, reg, Options{Profiles: cfg, refusals: newBackoff(1<<30, time.Minute, 0, 0)})
		seen := map[toolcall.Need]int{}
		for _, c := range reg.Capabilities() {
			need := toolcall.NeedOf(c, cfg.ProfilesFor(plugin.Namespace(c.ID)))
			seen[need]++
			want := refusals[need]
			if need == toolcall.NeverAgents {
				want = "no such tool"
				if !c.HumanOnly {
					want = "core.input.missing"
				}
			}
			if got := answerTo(t, s, c); got != want {
				t.Errorf("%s: an agent is said to need %d for %s, and the server answers %q, want %q", name, need, c.ID, got, want)
			}
		}
		if seen[toolcall.NeedsNothing] == 0 || seen[toolcall.NeedsGrant] == 0 || seen[toolcall.NeverAgents] == 0 ||
			(seen[toolcall.NeedsProfileGrant] == 0) != (len(cfg.Profiles) == 0) {
			t.Errorf("%s: premise: the catalogue has a capability of each kind, and has %v", name, seen)
		}
	}
}

// withNothingBehindIt is the built-in catalogue with every handler taken out, and a
// capability of the kind no built-in has: offered, and impossible for an agent to fill.
func withNothingBehindIt(t *testing.T) *registry.Registry {
	t.Helper()
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	builtin, err := all.Registry(nil)
	if err != nil {
		t.Fatal(err)
	}
	ran := func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "ran"}, nil }
	reg := registry.New()
	plugins := append(builtin.Plugins(), plugin.Plugin{Name: "acme", Summary: "s", Capabilities: []plugin.Capability{{
		ID: "acme.station.show", Summary: "Show a station", Safety: plugin.Read,
		Inputs: []plugin.Field{{Name: "phrase", Type: plugin.Secret, Required: true, Local: true, Help: "h"}},
	}}})
	for _, p := range plugins {
		capabilities := append([]plugin.Capability{}, p.Capabilities...)
		for i := range capabilities {
			capabilities[i].Run = ran
		}
		p.Capabilities = capabilities
		if err := reg.Register(p); err != nil {
			t.Fatal(err)
		}
	}
	return reg
}

// answerTo is the code a call to c is refused with, "" for one that ran: a call that
// gives what the capability asks of an agent and names no profile.
func answerTo(t *testing.T, s *sdk.ClientSession, c plugin.Capability) string {
	t.Helper()
	args := map[string]any{}
	for _, f := range c.Inputs {
		switch {
		case f.Local || !f.RequiredOn(plugin.SurfaceMCP) || f.Default != nil:
		case len(f.Options) > 0:
			args[f.Name] = f.Options[0]
		case f.Type == plugin.Int:
			args[f.Name] = 1
		case f.Type == plugin.Bool:
			args[f.Name] = true
		case f.Type == plugin.StringSlice, f.Type == plugin.SecretSlice:
			args[f.Name] = []string{"a"}
		case f.Type == plugin.Path:
			args[f.Name] = filepath.Join(t.TempDir(), "f")
		default:
			args[f.Name] = "a"
		}
	}
	res, err := s.CallTool(context.Background(), &sdk.CallToolParams{Name: plugin.ToolName(c.ID), Arguments: args})
	switch {
	case err != nil:
		return "no such tool"
	case !res.IsError:
		return ""
	}
	code, _ := told(t, res)["code"].(string)
	return code
}
