package mcp

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/profile"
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
	path := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv("RTA_CONFIG", path)
	if err := os.WriteFile(path, []byte("logins:\n  github@"+digest[:12]+": [github.com]\n"), 0o600); err != nil {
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

// What an agent acts with is a profile a person wrote and a grant that names it. The
// program is asked after the grant, and what it said when it had no login is for the
// record: an agent is told what it is told of any credential nobody could read.
func TestAnAgentActsWithALoginThroughAProfileAndAGrant(t *testing.T) {
	token := "gho_" + strings.Repeat("Fake0x", 6)
	answers := "printf '" + token + "\\n'"
	bodies := map[string]string{"gh": `echo start >> "$dir/starts"; if [ -e "$dir/out" ]; then echo no oauth token found ` + token + ` >&2; exit 1; fi; ` + answers}
	dir := testenv.ProgramsFirst(t, bodies)
	starts := func() int {
		text, err := os.ReadFile(filepath.Join(dir, "starts"))
		if err != nil {
			return 0
		}
		return strings.Count(string(text), "\n")
	}
	digest := strings.Repeat("a", 64)
	path := filepath.Join(t.TempDir(), "config.yaml")
	t.Setenv("RTA_CONFIG", path)
	if err := os.WriteFile(path, []byte("profiles:\n  work:\n    plugins:\n      github@"+digest[:12]+
		":\n        secrets: {token: 'login:gh'}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	reg := githubSaysWho(t, digest)
	s := connectWithData(t, reg, Options{Origin: reg.Origin, Profiles: cfg})
	call := func() *sdk.CallToolResult {
		return callTool(t, s, "github_overview", map[string]any{"profile": "work"})
	}

	assertCode(t, call(), "core.grant.required")
	if n := starts(); n != 0 {
		t.Fatalf("a call nobody granted started gh %d times", n)
	}

	now := time.Now()
	if verr := grant.Save([]grant.Grant{{Target: "github", Digest: digest, Profile: "work",
		ProfilePin: profile.ConnStampFor(cfg, "work", "github"), Issued: now, Expires: now.Add(time.Hour)}}); verr != nil {
		t.Fatal(verr)
	}
	if res := call(); res.IsError || !strings.Contains(contentText(t, res), "signed in") {
		t.Errorf("a granted call: %s", contentText(t, res))
	}
	if n := starts(); n != 1 {
		t.Errorf("one call started gh %d times", n)
	}

	if err := os.WriteFile(filepath.Join(dir, "out"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	res := call()
	assertCode(t, res, "core.profile.secret.unavailable")
	if text := contentText(t, res); strings.Contains(text, "gh auth login") || strings.Contains(text, "github.com") {
		t.Errorf("the agent was told whose login it was: %s", text)
	}
	entries, err := agentlog.Read(3)
	if err != nil || len(entries) != 3 {
		t.Fatalf("the record: %v, %v", entries, err)
	}
	if note := entries[len(entries)-1].Note + entries[0].Note; !strings.Contains(note, "acts with gh's login for github.com") ||
		!strings.Contains(note, "gh auth login") {
		t.Errorf("the record does not say why, or what to run: %q", note)
	}
	if text := fmt.Sprintf("%+v", entries); strings.Contains(text, token) {
		t.Errorf("the record holds the token: %s", text)
	}
}
