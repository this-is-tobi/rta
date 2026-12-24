package aicli

import (
	"path"
	"slices"
	"strings"
	"testing"
)

// Where each client keeps what it signed in with, under a home directory no variable moves
// anything out of. One that is dropped from an entry is a credential nothing else in rta
// takes for one.
func TestWhereAClientKeepsItsSignIn(t *testing.T) {
	want := map[string]string{
		"claude":   ".claude/.credentials.json .config/anthropic/credentials",
		"copilot":  ".copilot/config.json .copilot/mcp-oauth-config .copilot/mcp-secrets .copilot/providers.json",
		"codex":    ".codex/auth.json .codex/.credentials.json",
		"gemini":   ".gemini/oauth_creds.json .gemini/gemini-credentials.json .gemini/mcp-oauth-tokens.json .gemini/a2a-oauth-tokens.json",
		"opencode": ".local/share/opencode/auth.json .local/share/opencode/mcp-auth.json .local/share/opencode/opencode.db",
		"grok":     ".grok/auth.json .grok/mcp_credentials.json",
	}
	all := SignIns(Env{Home: "/home/ada"})
	for _, c := range Clients() {
		var at []string
		for _, f := range c.SignIn {
			at = append(at, c.PathIn(Env{Home: "/home/ada"}, "", f))
		}
		var wanted []string
		for _, name := range strings.Fields(want[c.Name]) {
			wanted = append(wanted, path.Join("/home/ada", name))
		}
		if !slices.Equal(at, wanted) {
			t.Errorf("%s keeps its sign-in in %v, want %v", c.Name, at, wanted)
		}
		for _, file := range at {
			if !slices.Contains(all, file) {
				t.Errorf("%s is left out of what the clients keep: %v", file, all)
			}
		}
	}
	if got := SignIns(Env{}); len(got) != 0 {
		t.Errorf("without a home directory the sign-ins are at %v", got)
	}
}

// A variable that moves a client's directory moves what it signs in with from then on, and
// what it signed in with before is still where it was.
func TestASignInThatMovedIsInBothPlaces(t *testing.T) {
	got := SignIns(Env{Home: "/home/ada", Getenv: func(name string) string {
		return map[string]string{"CODEX_HOME": "/work/codex", "XDG_DATA_HOME": "/work/data", "CLAUDE_CONFIG_DIR": "/work/claude"}[name]
	}})
	for _, at := range []string{"/work/codex/auth.json", "/home/ada/.codex/auth.json", "/work/data/opencode/auth.json", "/work/claude/.credentials.json",
		"/home/ada/.config/anthropic/credentials"} {
		if !slices.Contains(got, at) {
			t.Errorf("%s is not among %v", at, got)
		}
	}
	for i, at := range got {
		if slices.Contains(got[:i], at) || strings.HasPrefix(at, "/work/claude/.config") {
			t.Errorf("%s is there twice, or was never moved: %v", at, got)
		}
	}
}
