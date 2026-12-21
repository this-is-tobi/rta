package audit

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/pipetest"
)

func writeClientFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func vscodeMCPPath(home string) string {
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Application Support", "Code", "User", "mcp.json")
	}
	return filepath.Join(home, ".config", "Code", "User", "mcp.json")
}

// `rta doctor` asks every client's file whether rta is in it, with the walk
// the audit grades them by: a declaration is found by its shape, wherever it
// sits, in the JSON clients and in Codex's TOML, and in the JSONC that VS Code
// lets an operator annotate.
func TestRegistrationsFindRtaInEveryClientsFile(t *testing.T) {
	home, wd := t.TempDir(), t.TempDir()
	rta := `{"command": "/opt/homebrew/bin/rta", "args": ["mcp", "serve", "--as", "%s"]}`
	writeClientFile(t, filepath.Join(home, ".cursor", "mcp.json"),
		`{"mcpServers": {"rta": `+strings.Replace(rta, "%s", "cursor", 1)+`, "other": {"command": "npx", "args": ["x"]}}}`)
	writeClientFile(t, filepath.Join(home, ".gemini", "settings.json"),
		`{"mcpServers": {"mine": `+strings.Replace(rta, "%s", "gemini", 1)+`}}`)
	writeClientFile(t, filepath.Join(home, ".codex", "config.toml"),
		"[mcp_servers.rta]\ncommand = \"/opt/homebrew/bin/rta\"\nargs = [\"mcp\", \"serve\", \"--as\", \"codex\"]\n")
	writeClientFile(t, vscodeMCPPath(home),
		"{\n  // added by hand\n  \"servers\": {\n    \"rta\": "+strings.Replace(rta, "%s", "vscode", 1)+",\n  },\n}\n")
	writeClientFile(t, filepath.Join(wd, ".mcp.json"),
		`{"mcpServers": {"rta": `+strings.Replace(rta, "%s", "claude", 1)+`}}`)
	writeClientFile(t, filepath.Join(home, ".gemini", "config", "mcp_config.json"),
		`{"mcpServers": {"rta": `+strings.Replace(rta, "%s", "antigravity", 1)+`}}`)
	writeClientFile(t, filepath.Join(wd, ".agents", "mcp_config.json"),
		`{"mcpServers": {"rta": `+strings.Replace(rta, "%s", "antigravity-here", 1)+`}}`)
	writeClientFile(t, filepath.Join(wd, ".codex", "config.toml"),
		"[mcp_servers.rta]\ncommand = \"/opt/homebrew/bin/rta\"\nargs = [\"mcp\", \"serve\", \"--as\", \"codex-here\"]\n")

	found, unread := Registrations(home, wd)
	if len(unread) != 0 {
		t.Errorf("unread = %v, want every file read", unread)
	}
	byAs := map[string]Registration{}
	for _, r := range found {
		byAs[r.As()] = r
	}
	for as, label := range map[string]string{
		"cursor": "Cursor", "gemini": "Gemini CLI", "codex": "Codex CLI", "vscode": "VS Code",
		"claude": "Claude Code (this project)", "antigravity": "Antigravity",
		"antigravity-here": "Antigravity (this project)", "codex-here": "Codex CLI (this project)",
	} {
		r, ok := byAs[as]
		if !ok {
			t.Errorf("no registration as %s in %v", as, found)
			continue
		}
		if r.Label != label || r.Command != "/opt/homebrew/bin/rta" {
			t.Errorf("registration as %s = %+v, want label %q and the command", as, r, label)
		}
	}
	if r := byAs["gemini"]; r.Name != "mine" {
		t.Errorf("the name a declaration sits under is %q, want mine", r.Name)
	}
	if len(found) != 8 {
		t.Errorf("found %d registrations, want 8 and not the unrelated npx server: %+v", len(found), found)
	}
}

// A file that exists and cannot be asked is not a file that holds nothing, and
// a client without the file is not "unreadable" at all.
func TestRegistrationsSayWhichFilesTheyCouldNotRead(t *testing.T) {
	home, wd := t.TempDir(), t.TempDir()
	writeClientFile(t, filepath.Join(home, ".cursor", "mcp.json"), "{ this is not json")
	found, unread := Registrations(home, wd)
	if len(found) != 0 {
		t.Errorf("found %+v in a file that does not parse", found)
	}
	if len(unread) != 1 || unread[0].Label != "Cursor" || !strings.HasSuffix(unread[0].File, "mcp.json") {
		t.Errorf("unread = %+v, want only the cursor file", unread)
	}
}

// The binary is whatever the operator's package or build named it; what makes a
// declaration rta's is the server it starts.
func TestARegistrationIsFoundByTheServerItStarts(t *testing.T) {
	home := t.TempDir()
	writeClientFile(t, filepath.Join(home, ".cursor", "mcp.json"),
		`{"mcpServers": {"dev": {"command": "/work/rta-dev", "args": ["mcp", "serve", "--as", "dev"]},
		"web": {"command": "/usr/bin/serve", "args": ["--port", "8080"]}}}`)
	found, _ := Registrations(home, t.TempDir())
	if len(found) != 1 || found[0].Name != "dev" || found[0].As() != "dev" {
		t.Errorf("found %+v, want the one server that starts rta mcp serve", found)
	}
	if (Registration{Args: []string{"mcp", "serve"}}).As() != "" {
		t.Error("a registration with no --as reported a name")
	}
}

func TestClaudeRegistrationsTellTheThreeScopesApart(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	if got := ClaudeRegistrations(home, dir); len(got) != 0 {
		t.Fatalf("nothing configured = %v", got)
	}
	project := `{"mcpServers":{"rta":{"command":"/usr/local/bin/rta","args":["mcp","serve","--as","claude"]}}}`
	writeClientFile(t, filepath.Join(dir, ".mcp.json"), project)
	user := `{"mcpServers":{"other":{"command":"npx","args":["x"]}},"projects":{"` + dir + `":{"mcpServers":{"rta":{"type":"stdio","command":"/Users/me/go/bin/rta","args":["mcp","serve","--as","claude-here"]}}}}}`
	writeClientFile(t, filepath.Join(home, ".claude.json"), user)
	got := ClaudeRegistrations(home, dir)
	if len(got) != 2 {
		t.Fatalf("registrations = %+v, want the project file and the directory entry", got)
	}
	if got[0].Scope != ScopeProject || got[0].As() != "claude" {
		t.Errorf("project = %+v", got[0])
	}
	if got[1].Scope != ScopeLocal || got[1].As() != "claude-here" ||
		got[1].Command != "/Users/me/go/bin/rta" || strings.Join(got[1].Args, " ") != "mcp serve --as claude-here" {
		t.Errorf("directory = %+v", got[1])
	}
	userWide := `{"mcpServers":{"rta":{"command":"rta","args":["mcp","serve"]}}}`
	writeClientFile(t, filepath.Join(home, ".claude.json"), userWide)
	got = ClaudeRegistrations(home, t.TempDir())
	if len(got) != 1 || got[0].Scope != ScopeUser || got[0].As() != "" {
		t.Errorf("user-wide without --as = %+v", got)
	}
}

// `rta doctor` reads the .mcp.json of the directory it runs in, which is
// whatever that directory holds, and the client's own file in the home
// directory. A named pipe at either held the diagnosis that was run to find
// out what was wrong.
func TestANamedPipeWhereAClientsConfigGoesDoesNotHoldDoctor(t *testing.T) {
	for _, name := range []string{".mcp.json", ".claude.json"} {
		t.Run(name, func(t *testing.T) {
			home, dir := t.TempDir(), t.TempDir()
			pipe := filepath.Join(dir, name)
			if name == ".claude.json" {
				pipe = filepath.Join(home, name)
			}
			pipetest.Plant(t, pipe)
			pipetest.Returns(t, pipe, "reading "+name, func() { _ = ClaudeRegistrations(home, dir) })
		})
	}
}

// Claude Code and Codex each read a variable that moves their files out of the
// home directory, and a registration is read where the client keeps it: the
// files at their default places are then another configuration's, not this
// client's.
func TestClientFilesAreWhereTheirVariablesPutThem(t *testing.T) {
	home, wd, claude, codex := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	unset := func(string) string { return "" }
	if got := ClaudeJSONDir(home, unset); got != home {
		t.Errorf("ClaudeJSONDir with nothing set = %q, want the home directory", got)
	}
	if got := ClaudeHome(home, unset); got != filepath.Join(home, ".claude") {
		t.Errorf("ClaudeHome with nothing set = %q, want ~/.claude", got)
	}
	if got := CodexHome(home, unset); got != filepath.Join(home, ".codex") {
		t.Errorf("CodexHome with nothing set = %q, want ~/.codex", got)
	}
	t.Chdir(wd)
	relative := func(string) string { return "elsewhere" }
	if got, want := CodexHome(home, relative), filepath.Join(wd, "elsewhere"); got != want {
		t.Errorf("CodexHome with a relative CODEX_HOME = %q, want it read from where rta runs, %q", got, want)
	}

	t.Setenv("CLAUDE_CONFIG_DIR", claude)
	t.Setenv("CODEX_HOME", codex)
	server := func(as string) string {
		return `{"mcpServers":{"rta":{"command":"/usr/local/bin/rta","args":["mcp","serve","--as","` + as + `"]}}}`
	}
	toml := func(as string) string {
		return "[mcp_servers.rta]\ncommand = \"/usr/local/bin/rta\"\nargs = [\"mcp\", \"serve\", \"--as\", \"" + as + "\"]\n"
	}
	writeClientFile(t, filepath.Join(claude, ".claude.json"), server("claude-there"))
	writeClientFile(t, filepath.Join(home, ".claude.json"), server("claude-home"))
	writeClientFile(t, filepath.Join(codex, "config.toml"), toml("codex-there"))
	writeClientFile(t, filepath.Join(home, ".codex", "config.toml"), toml("codex-home"))

	found, _ := Registrations(home, wd)
	var as []string
	for _, r := range found {
		as = append(as, r.As())
	}
	slices.Sort(as)
	if want := []string{"claude-there", "codex-there"}; !slices.Equal(as, want) {
		t.Errorf("registrations start rta as %q, want %q", as, want)
	}
	if got := ClaudeRegistrations(ClaudeJSONDir(home, os.Getenv), wd); len(got) != 1 || got[0].As() != "claude-there" {
		t.Errorf("ClaudeRegistrations = %+v, want the one in CLAUDE_CONFIG_DIR", got)
	}
	if got := ClaudeHome(home, os.Getenv); got != claude {
		t.Errorf("ClaudeHome = %q, want CLAUDE_CONFIG_DIR, %q", got, claude)
	}
	if len(CodexRegistrations(CodexHome(home, os.Getenv))) == 0 {
		t.Error("Codex is not registered in CODEX_HOME")
	}
}

// What the hooks ask before they point an agent at rta's tools: does Codex,
// in the directory it keeps its files, start rta's server. Read by the walk
// Registrations reads every client with, so a server is rta's by what it
// starts, whatever it is named.
func TestCodexRegistrationsAreTheServersItStarts(t *testing.T) {
	for name, body := range map[string]string{
		"named rta":                        "[mcp_servers.rta]\ncommand = \"/opt/homebrew/bin/rta\"\nargs = [\"mcp\", \"serve\", \"--as\", \"codex\"]\n",
		"rta's binary under another name":  "[mcp_servers.\"tools\"]\ncommand = \"/usr/local/bin/rta\"\n",
		"rta's server from another binary": "[mcp_servers.dev]\ncommand = \"/work/rta-dev\"\nargs = [\"mcp\", \"serve\", \"--as\", \"dev\"]\n",
	} {
		codexHome := t.TempDir()
		writeClientFile(t, filepath.Join(codexHome, "config.toml"), body)
		if len(CodexRegistrations(codexHome)) == 0 {
			t.Errorf("%s: not registered, in\n%s", name, body)
		}
	}
	for name, body := range map[string]string{
		"another server": "[mcp_servers.other]\ncommand = \"node\"\nargs = [\"server.js\"]\n",
		"not toml":       "[mcp_servers.rta\ncommand = ",
		"no servers":     "model = \"o3\"\n",
	} {
		codexHome := t.TempDir()
		writeClientFile(t, filepath.Join(codexHome, "config.toml"), body)
		if len(CodexRegistrations(codexHome)) != 0 {
			t.Errorf("%s: registered, in\n%s", name, body)
		}
	}
	if len(CodexRegistrations(t.TempDir())) != 0 {
		t.Error("registered with no config.toml at all")
	}
}
