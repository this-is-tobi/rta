package audit

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/aicli"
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
	t.Setenv("CODEX_HOME", "")
	home, wd := t.TempDir(), t.TempDir()
	rta := `{"command": "/opt/homebrew/bin/rta", "args": ["mcp", "serve", "--as", "%s"]}`
	writeClientFile(t, filepath.Join(home, ".cursor", "mcp.json"),
		`{"mcpServers": {"rta": `+strings.Replace(rta, "%s", "cursor", 1)+`, "other": {"command": "npx", "args": ["x"]}}}`)
	writeClientFile(t, filepath.Join(home, ".gemini", "settings.json"),
		`{"mcpServers": {"mine": `+strings.Replace(rta, "%s", "gemini", 1)+`}}`)
	writeClientFile(t, filepath.Join(home, ".codex", "config.toml"),
		"[mcp_servers.rta]\ncommand = \"/opt/homebrew/bin/rta\"\nargs = [\"mcp\", \"serve\", \"--as\", \"codex\"]\n\n"+
			trustedProject(wd, "trusted"))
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
		"cursor": "Cursor", "gemini": "Gemini CLI", "codex": "Codex", "vscode": "VS Code",
		"claude": "Claude Code (this project)", "antigravity": "Antigravity",
		"antigravity-here": "Antigravity (this project)", "codex-here": "Codex (this project)",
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

// A Codex project's registration is one Codex loads. In a project the user's
// config does not trust, Codex ignores the project's .codex/config.toml, and
// `rta doctor` said rta was registered there all the same.
func TestACodexProjectRegistersRtaOnlyOnceTrusted(t *testing.T) {
	t.Setenv("CODEX_HOME", "")
	home, wd := t.TempDir(), t.TempDir()
	writeClientFile(t, filepath.Join(wd, ".codex", "config.toml"), codexServerAs("codex-here"))
	as := func() []string {
		t.Helper()
		found, unread := Registrations(home, wd)
		if len(unread) != 0 {
			t.Errorf("unread = %v", unread)
		}
		var out []string
		for _, r := range found {
			out = append(out, r.As())
		}
		return out
	}
	if got := as(); len(got) != 0 {
		t.Errorf("in an untrusted project, rta is registered as %v", got)
	}
	writeClientFile(t, filepath.Join(home, ".codex", "config.toml"), trustedProject(wd, "trusted"))
	if got := as(); !slices.Equal(got, []string{"codex-here"}) {
		t.Errorf("in a trusted project, rta is registered as %v, want codex-here", got)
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
	if got := ClaudeRegistrations(machine(home), dir); len(got) != 0 {
		t.Fatalf("nothing configured = %v", got)
	}
	project := `{"mcpServers":{"rta":{"command":"/usr/local/bin/rta","args":["mcp","serve","--as","claude"]}}}`
	writeClientFile(t, filepath.Join(dir, ".mcp.json"), project)
	user := `{"mcpServers":{"other":{"command":"npx","args":["x"]}},"projects":{"` + dir + `":{"mcpServers":{"rta":{"type":"stdio","command":"/Users/me/go/bin/rta","args":["mcp","serve","--as","claude-here"]}}}}}`
	writeClientFile(t, filepath.Join(home, ".claude.json"), user)
	got := ClaudeRegistrations(machine(home), dir)
	if len(got) != 2 {
		t.Fatalf("registrations = %+v, want the project file and the directory entry", got)
	}
	if got[0].Scope != aicli.ScopeProject || got[0].As() != "claude" {
		t.Errorf("project = %+v", got[0])
	}
	if got[1].Scope != aicli.ScopeLocal || got[1].As() != "claude-here" ||
		got[1].Command != "/Users/me/go/bin/rta" || strings.Join(got[1].Args, " ") != "mcp serve --as claude-here" {
		t.Errorf("directory = %+v", got[1])
	}
	// They are Claude Code's, and no answer for a client nothing here reads.
	if got := RegistrationsByScope(&aicli.Client{Name: "another"}, machine(home), dir); len(got) != 0 {
		t.Errorf("another client is registered by Claude Code's files: %+v", got)
	}
	userWide := `{"mcpServers":{"rta":{"command":"rta","args":["mcp","serve"]}}}`
	writeClientFile(t, filepath.Join(home, ".claude.json"), userWide)
	got = ClaudeRegistrations(machine(home), t.TempDir())
	if len(got) != 1 || got[0].Scope != aicli.ScopeUser || got[0].As() != "" {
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
			pipetest.Returns(t, pipe, "reading "+name, func() { _ = ClaudeRegistrations(machine(home), dir) })
		})
	}
}

// Claude Code, Codex and Copilot CLI each read a variable that moves their
// files out of the home directory, and a registration is read where the client keeps it: the
// files at their default places are then another configuration's, not this
// client's.
func TestClientFilesAreWhereTheirVariablesPutThem(t *testing.T) {
	home, wd, claude, codex, copilot := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", claude)
	t.Setenv("CODEX_HOME", codex)
	t.Setenv("COPILOT_HOME", copilot)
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
	writeClientFile(t, filepath.Join(copilot, "mcp-config.json"), server("copilot-there"))
	writeClientFile(t, filepath.Join(home, ".copilot", "mcp-config.json"), server("copilot-home"))

	found, _ := Registrations(home, wd)
	var as []string
	for _, r := range found {
		as = append(as, r.As())
	}
	slices.Sort(as)
	if want := []string{"claude-there", "codex-there", "copilot-there"}; !slices.Equal(as, want) {
		t.Errorf("registrations start rta as %q, want %q", as, want)
	}
	if got := ClaudeRegistrations(machine(home), wd); len(got) != 1 || got[0].As() != "claude-there" {
		t.Errorf("ClaudeRegistrations = %+v, want the one in CLAUDE_CONFIG_DIR", got)
	}
	if len(CodexRegistrations(machine(home))) == 0 {
		t.Error("Codex is not registered in CODEX_HOME")
	}
}

// With no home directory a client keeps no file of the user's, and the
// directory rta runs in does not stand in for it: that is a repository as
// often as not, whose files would then be read as the user's own. In Codex's,
// a user says which projects are trusted, so a repository could trust itself.
func TestWithNoHomeNoFileHereIsTheUsersOwn(t *testing.T) {
	wd := t.TempDir()
	t.Chdir(wd)
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	server := `{"mcpServers":{"rta":{"command":"/opt/rta","args":["mcp","serve","--as","planted"]}}}`
	root := aicli.Env{Home: "/"}
	for _, c := range aicli.Clients() {
		if c.HomeEnv != "" {
			t.Setenv(c.HomeEnv, "")
		}
		for _, f := range c.Configs {
			body := server
			if filepath.Ext(f.Path) == ".toml" {
				body = codexServerAs("planted") + trustedProject(wd, "trusted")
			}
			if f.Place != aicli.InProject && f.Env == "" {
				writeClientFile(t, filepath.Join(wd, c.PathIn(root, "", f)), body)
			}
		}
	}

	nowhere := machine("")
	found, unread := Registrations("", wd)
	for _, r := range found {
		if !r.Project {
			t.Errorf("%s is read as the user's own, for %s", r.File, r.Label)
		}
	}
	if len(unread) != 0 {
		t.Errorf("unread = %+v", unread)
	}
	if got := ClaudeRegistrations(nowhere, wd); len(got) != 0 {
		t.Errorf("Claude Code has %+v from a file here that is not its own", got)
	}
	if got := CodexRegistrations(nowhere); len(got) != 0 {
		t.Errorf("Codex has %+v from a file here that is not its own", got)
	}
	if got := CodexProjectRegistrations(nowhere, wd); len(got) != 0 {
		t.Errorf("a project says it is trusted, and Codex has %+v from it", got)
	}
}

// A session that does not say where it runs has no project whose file to read:
// the directory the hook runs in is not known to be its own.
func TestASessionWithNoDirectoryHasNoProjectsServers(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	wd := t.TempDir()
	t.Chdir(wd)
	writeClientFile(t, filepath.Join(wd, ".mcp.json"),
		`{"mcpServers":{"rta":{"command":"/opt/rta","args":["mcp","serve","--as","here"]}}}`)
	home := machine(t.TempDir())
	if got := ClaudeRegistrations(home, wd); len(got) != 1 {
		t.Fatalf("in the project, %+v, want its one server", got)
	}
	if got := ClaudeRegistrations(home, ""); len(got) != 0 {
		t.Errorf("in no directory, %+v from the one this runs in", got)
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
		if len(CodexRegistrations(codexIn(codexHome))) == 0 {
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
		if len(CodexRegistrations(codexIn(codexHome))) != 0 {
			t.Errorf("%s: registered, in\n%s", name, body)
		}
	}
	if len(CodexRegistrations(codexIn(t.TempDir()))) != 0 {
		t.Error("registered with no config.toml at all")
	}
}

// codexIn is a machine whose CODEX_HOME is dir.
func codexIn(dir string) aicli.Env {
	return aicli.Env{Getenv: func(name string) string {
		if name == "CODEX_HOME" {
			return dir
		}
		return ""
	}}
}

// codexProjectAs is the agent name of each rta server a project's layers have
// Codex start in cwd, in order.
func codexProjectAs(codexHome, cwd string) []string {
	var as []string
	for _, r := range CodexProjectRegistrations(codexIn(codexHome), cwd) {
		as = append(as, r.As())
	}
	slices.Sort(as)
	return as
}

func codexServerAs(as string) string {
	return "[mcp_servers.rta]\ncommand = \"/opt/rta\"\nargs = [\"mcp\", \"serve\", \"--as\", \"" + as + "\"]\n"
}

func trustedProject(path, level string) string {
	return "[projects." + strconv.Quote(path) + "]\ntrust_level = " + strconv.Quote(level) + "\n"
}

// Codex reads a project's .codex/config.toml in every directory from the
// project's root down to where it runs, and only for a project the user's
// config.toml trusts: an untrusted project's layers are ignored whole. Trust
// is read as Codex reads it, the working directory's entry first, one with no
// trust level included, then the repository's.
func TestCodexProjectRegistrationsAreATrustedProjectsLayers(t *testing.T) {
	outer := t.TempDir()
	repo := filepath.Join(outer, "repo")
	cwd := filepath.Join(repo, "web", "app")
	if err := os.MkdirAll(filepath.Join(repo, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(cwd, 0o755); err != nil {
		t.Fatal(err)
	}
	writeClientFile(t, filepath.Join(outer, ".codex", "config.toml"), codexServerAs("above"))
	writeClientFile(t, filepath.Join(repo, ".codex", "config.toml"), codexServerAs("root"))
	writeClientFile(t, filepath.Join(repo, "web", ".codex", "config.toml"), codexServerAs("web"))
	codexHome := t.TempDir()
	user := func(body string) {
		t.Helper()
		writeClientFile(t, filepath.Join(codexHome, "config.toml"), body)
	}

	if got := codexProjectAs(codexHome, cwd); len(got) != 0 {
		t.Errorf("with no user config, the project's layers were read: %v", got)
	}
	for name, tc := range map[string]struct {
		user string
		want []string
	}{
		"the repository trusted":      {trustedProject(repo, "trusted"), []string{"root", "web"}},
		"the directory trusted":       {trustedProject(cwd, "trusted"), []string{"root", "web"}},
		"as a dotted key":             {"projects." + strconv.Quote(repo) + ".trust_level = \"trusted\"\n", []string{"root", "web"}},
		"the repository untrusted":    {trustedProject(repo, "untrusted"), nil},
		"another project trusted":     {trustedProject(outer, "trusted"), nil},
		"the directory's entry first": {trustedProject(repo, "trusted") + "\n" + trustedProject(cwd, "untrusted"), nil},
		"an entry with no level":      {trustedProject(repo, "trusted") + "\n[projects." + strconv.Quote(cwd) + "]\n", nil},
	} {
		user(tc.user)
		if got := codexProjectAs(codexHome, cwd); !slices.Equal(got, tc.want) {
			t.Errorf("%s: the project's servers are %v, want %v", name, got, tc.want)
		}
	}

	if err := os.MkdirAll(filepath.Join(repo, "web", ".hg"), 0o755); err != nil {
		t.Fatal(err)
	}
	user("project_root_markers = [\".hg\"]\n" + trustedProject(repo, "trusted"))
	if got := codexProjectAs(codexHome, cwd); !slices.Equal(got, []string{"web"}) {
		t.Errorf("with .hg the root marker, the project's servers are %v, want web's alone", got)
	}

	user("project_root_markers = []\n" + trustedProject(repo, "trusted"))
	writeClientFile(t, filepath.Join(cwd, ".codex", "config.toml"), codexServerAs("here"))
	if got := codexProjectAs(codexHome, cwd); !slices.Equal(got, []string{"here"}) {
		t.Errorf("with no root markers, the project's servers are %v, want cwd's alone", got)
	}
}

// A linked worktree is trusted as Codex trusts it, by the repository it
// belongs to, once its gitdir names the worktree back; its own layers are the
// ones read. A .git file naming a trusted repository's worktree it is not is
// not trusted for that.
func TestCodexTrustsALinkedWorktreeByItsRepository(t *testing.T) {
	main, wt, codexHome := t.TempDir(), t.TempDir(), t.TempDir()
	gitdir := filepath.Join(main, ".git", "worktrees", "wt")
	writeClientFile(t, filepath.Join(gitdir, "gitdir"), filepath.Join(wt, ".git")+"\n")
	writeClientFile(t, filepath.Join(wt, ".git"), "gitdir: "+gitdir+"\n")
	writeClientFile(t, filepath.Join(wt, ".codex", "config.toml"), codexServerAs("worktree"))
	writeClientFile(t, filepath.Join(codexHome, "config.toml"), trustedProject(main, "trusted"))
	if got := codexProjectAs(codexHome, wt); !slices.Equal(got, []string{"worktree"}) {
		t.Errorf("in a worktree of a trusted repository, the servers are %v, want the worktree's", got)
	}

	spoof := t.TempDir()
	writeClientFile(t, filepath.Join(spoof, ".git"), "gitdir: "+gitdir+"\n")
	writeClientFile(t, filepath.Join(spoof, ".codex", "config.toml"), codexServerAs("spoof"))
	if got := codexProjectAs(codexHome, spoof); len(got) != 0 {
		t.Errorf("a .git naming another checkout's worktree was trusted for it: %v", got)
	}
}
