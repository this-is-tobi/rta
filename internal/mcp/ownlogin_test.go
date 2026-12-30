package mcp

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/testenv"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The login a person agreed their own calls act with is not an agent's to act with:
// nobody granted it one. So the server cannot reach the function that adds it, at any
// distance, and not only does not call it today.
func TestTheServerCannotReachThePersonsOwnLogins(t *testing.T) {
	out, err := exec.Command("go", "list", "-deps", ".").Output()
	if err != nil {
		t.Fatalf("go list -deps: %v", err)
	}
	deps := strings.Fields(string(out))
	if !slices.Contains(deps, "github.com/this-is-tobi/rta/internal/profile") {
		t.Fatal("the list of what internal/mcp imports is not one")
	}
	if slices.Contains(deps, "github.com/this-is-tobi/rta/internal/ownlogin") {
		t.Error("internal/mcp depends on internal/ownlogin")
	}
}

// githubSaysWho is the github plugin as an installation has it, with a read that says what it
// was called with.
func githubSaysWho(t *testing.T, digest string) *registry.Registry {
	t.Helper()
	reg := registry.New()
	if err := reg.RegisterFrom(plugin.Plugin{Name: "github", Summary: "github", Capabilities: []plugin.Capability{{
		ID: "github.overview", Summary: "what is there", Safety: plugin.Read,
		Inputs: []plugin.Field{
			{Name: "url", Type: plugin.String, Default: "https://api.github.com", Config: "url", Local: true, Endpoint: plugin.EndpointURL},
			{Name: "token", Type: plugin.Secret, Local: true, EnvFallback: true},
		},
		Run: func(_ context.Context, req plugin.Request) (view.View, error) {
			if req.String("token") != "" {
				return view.Text{Body: "signed in"}, nil
			}
			return view.Text{Body: "signed out"}, nil
		},
	}}}, registry.Origin{Path: "/usr/local/bin/rta-plugin-github", Digest: digest}); err != nil {
		t.Fatal(err)
	}
	return reg
}

func TestAnAgentsCallDoesNotActWithThePersonsLogin(t *testing.T) {
	dir := testenv.ProgramsFirst(t, map[string]string{"gh": `: > "$dir/started"; printf 'gho_` + strings.Repeat("Fake0x", 6) + `\n'`})
	digest := strings.Repeat("a", 64)
	config := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv("RTA_CONFIG", config)
	if err := os.WriteFile(config, []byte("logins:\n  github@"+digest[:12]+": [github.com]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := connectWithData(t, githubSaysWho(t, digest), Options{})
	allow(t, "github.overview", "")
	res := callTool(t, s, "github_overview", map[string]any{})
	if text := res.Content[0].(*sdk.TextContent).Text; res.IsError || !strings.Contains(text, "signed out") {
		t.Errorf("an agent's call: %s", text)
	}
	if _, err := os.Stat(filepath.Join(dir, "started")); err == nil {
		t.Error("an agent's call started gh")
	}
}
