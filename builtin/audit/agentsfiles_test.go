package audit

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/pkg/findings"
)

// **Run the audit from your home directory and every finding arrived twice.**
//
// Four of the paths this reads are the same relative name under the home
// directory and under the working directory — `.cursor/mcp.json`,
// `.claude/settings.json`, `.claude/settings.local.json`, `.mcp.json`. When
// those are the same directory the list held one file under two labels, and
// every check ran on it twice: two rows for one weak permission, two rows for
// one credential, two of every container finding. A duplicated finding is
// worse than a noisy one — it makes a reader wonder which of the two they
// already fixed.
func TestTheSameFileIsNeverListedTwice(t *testing.T) {
	home := t.TempDir()
	seen := map[string]string{}
	for _, f := range agentFiles(home, home) {
		if prev, dup := seen[f.path]; dup {
			t.Errorf("%s is listed under both %q and %q", f.path, prev, f.label)
		}
		seen[f.path] = f.label
	}
}

// And the ordinary case keeps both, because they really are two files: a user
// config and a project one, graded separately because each names its own path
// in its own finding.
func TestAProjectFileIsStillItsOwnEntry(t *testing.T) {
	home := t.TempDir()
	wd := filepath.Join(t.TempDir(), "project")
	files := agentFiles(home, wd)

	var underHome, underWd int
	for _, f := range files {
		switch {
		case strings.HasPrefix(f.path, home):
			underHome++
		case strings.HasPrefix(f.path, wd):
			underWd++
		}
	}
	if underHome == 0 || underWd == 0 {
		t.Fatalf("want entries under both roots, got %d home and %d project", underHome, underWd)
	}
}

// The first label wins, so a shared path is reported as the user-scope config
// it is rather than as "(this project)" — which would be true only by accident
// of where the command was run.
func TestASharedPathKeepsItsUserScopeLabel(t *testing.T) {
	home := t.TempDir()
	for _, f := range agentFiles(home, home) {
		if strings.HasSuffix(f.path, filepath.Join(".cursor", "mcp.json")) &&
			strings.Contains(f.label, "this project") {
			t.Errorf("a shared path kept the project label: %s -> %s", f.path, f.label)
		}
	}
}

// Every file an entry lists is graded: a credential in it is a failing row,
// whichever client the file is and wherever it sits. The files a repository
// can bring with it are named here as well, since one that is dropped from its
// entry would only leave this walk shorter, and the audit silent about it.
func TestEveryFileAnEntryListsIsGraded(t *testing.T) {
	for _, c := range aicli.Clients() {
		if c.HomeEnv != "" {
			t.Setenv(c.HomeEnv, "")
		}
	}
	graded := map[string]bool{}
	for _, c := range aicli.Clients() {
		for _, f := range c.Configs {
			env, wd := machine(fakeHome(t, nil)), t.TempDir()
			t.Chdir(wd)
			if f.Env != "" {
				t.Setenv(f.Env, filepath.Join(env.Home, "named.json"))
			}
			body := c.MCP.Block("svc", aicli.Server{Command: "/usr/local/bin/svc-server", Env: []string{"API_TOKEN=" + tokenValue}})
			path := c.PathIn(env, wd, f)
			writeClientFile(t, path, body)

			shown := env.Shown(path)
			switch {
			case f.Env != "":
				shown = "$" + f.Env
				t.Setenv(f.Env, "")
				if slices.ContainsFunc(agentRowList(t), func(row []string) bool { return row[0] == "svc" }) {
					t.Errorf("%s: %s is read with %s not set", c.Label, path, f.Env)
				}
				t.Setenv(f.Env, path)
			case f.Place == aicli.InProject:
				shown = f.Path
			}
			graded[shown] = slices.ContainsFunc(agentRowList(t), func(row []string) bool {
				return row[0] == "svc" && row[1] == findings.Fail && strings.Contains(row[2], "API_TOKEN")
			})
			if !graded[shown] {
				t.Errorf("%s: a credential in %s is no finding", c.Label, shown)
			}
		}
	}
	for _, path := range []string{
		".mcp.json", ".claude/settings.json", ".claude/settings.local.json", ".codex/config.toml",
		".agents/mcp_config.json", ".cursor/mcp.json", "~/.claude/settings.local.json",
		"opencode.json", "opencode.jsonc", ".opencode/opencode.json", ".opencode/opencode.jsonc",
		"~/.config/opencode/opencode.json", "~/.config/opencode/opencode.jsonc", "$OPENCODE_CONFIG",
	} {
		if !graded[path] {
			t.Errorf("no client's entry lists %s, so the audit reads no credential in it", path)
		}
	}
}
