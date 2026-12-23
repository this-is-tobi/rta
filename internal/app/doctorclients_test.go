package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/builtin/audit"
	"github.com/this-is-tobi/rta/internal/aicli"
	agentsession "github.com/this-is-tobi/rta/internal/session"
)

// A scope is said as where it reaches, not as claude's flag names it.
func TestEachScopeIsSaidAsWhereItReaches(t *testing.T) {
	for scope, want := range map[aicli.Scope]string{
		aicli.ScopeProject: "this project (.mcp.json)",
		aicli.ScopeLocal:   "this directory only",
		aicli.ScopeUser:    "every project",
	} {
		if got := scopeWhere(scope); got != want {
			t.Errorf("scopeWhere(%s) = %q, want %q", scope, got, want)
		}
	}
}

// Claude Code with CLAUDE_CONFIG_DIR set keeps .claude.json there, and Codex
// with CODEX_HOME set keeps its files there: the doctor and `rta mcp install`
// read each where it does, and a file left at the default place is another
// configuration's.
func TestTheClientsAreReadWhereTheirVariablesPutThem(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	home, claude, codex, wd := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", claude)
	t.Setenv("CODEX_HOME", codex)
	server := func(as string) string {
		return `{"mcpServers":{"rta":{"command":"/usr/local/bin/rta","args":["mcp","serve","--as","` + as + `"]}}}`
	}
	for dir, as := range map[string]string{claude: "claude-there", home: "claude-home"} {
		if err := os.WriteFile(filepath.Join(dir, ".claude.json"), []byte(server(as)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if got := scopedRegistrations(theClient(t, "claude"), home, wd); len(got) != 1 || got[0].As() != "claude-there" {
		t.Errorf("registrations = %+v, want the one in CLAUDE_CONFIG_DIR", got)
	}
	if !theClient(t, "codex").Found(machine(home)) {
		t.Error("Codex is not seen, with its files in CODEX_HOME")
	}
}

// A server keeps the build it started with. Claude Code holds one open for
// days, so after an upgrade the process answering calls can be decidings by
// rules this page no longer reads — and the failure that produces is silent:
// a grant issued from the file, listed as healthy, and refused by a server
// whose view of the connection predates it. Nothing named the difference, so
// the operator re-issued the grant they already had.
func TestAConnectedServerOnAnotherBuildIsCalledOut(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	now := time.Now()
	for _, r := range []agentsession.Record{
		{ID: agentsession.NewID(), Agent: "claude", Since: now, PID: 4242, Version: "v0.22.0"},
		{ID: agentsession.NewID(), Agent: "claude", Since: now, PID: 17188, Version: "v0.21.1"},
		{ID: agentsession.NewID(), Agent: "cursor", Since: now, PID: 22451},
	} {
		if err := agentsession.Start(r); err != nil {
			t.Fatal(err)
		}
	}
	var warn string
	for _, row := range connectedRows("v0.22.0", false) {
		if row[0] == "agents connected" && row[1] == "warn" {
			warn = row[2]
		}
	}
	if warn == "" {
		t.Fatal("no warning about the servers running another build")
	}
	// The count and its verb, in a sentence. This read "2 are on running a
	// build this is not" until format.Count and format.Plural were told
	// apart: internal/app's own plural printed the number and builtin/grant's
	// did not, under one name and one signature.
	if !strings.HasPrefix(warn, "2 servers are running a build this is not") {
		t.Errorf("the warning does not open as a sentence: %s", warn)
	}
	for _, want := range []string{"17188", "v0.21.1", "22451"} {
		if !strings.Contains(warn, want) {
			t.Errorf("the warning does not name %q: %s", want, warn)
		}
	}
	if strings.Contains(warn, "4242") {
		t.Errorf("the server on this build was called stale: %s", warn)
	}
}

// And says nothing when every open server is this build, since a warning
// that fires on the ordinary case is one people learn to scroll past.
func TestServersOnThisBuildDrawNoWarning(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	if err := agentsession.Start(agentsession.Record{
		ID: agentsession.NewID(), Agent: "claude", Since: time.Now(), PID: 4242, Version: "v0.22.0",
	}); err != nil {
		t.Fatal(err)
	}
	for _, row := range connectedRows("v0.22.0", false) {
		if row[0] == "agents connected" && row[1] == "warn" {
			t.Errorf("warned about a server on this very build: %s", row[2])
		}
	}
}

// A session store rta cannot read is not a machine with nothing connected.
// Before this, agentcap.Connected()'s error had no way out of the function —
// clientRows saw n==0 whether the store was empty or unreadable, and told
// the operator "no client has an rta server open" during exactly the
// incident where that line matters most.
func TestAgentsConnectedWarnsWhenItCannotCheck(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("file modes do not deny the owner here")
	}
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	if err := agentsession.Start(agentsession.Record{
		ID: agentsession.NewID(), Agent: "claude", Since: time.Now(), PID: 4242,
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(agentsession.Dir(), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(agentsession.Dir(), 0o700) })

	var row [3]string
	for _, r := range connectedRows("v0.22.0", false) {
		if r[0] == "agents connected" {
			row = r
		}
	}
	if row[1] != "warn" || !strings.Contains(row[2], "could not check") {
		t.Fatalf("agents connected row = %+v, want a warn row saying it could not check", row)
	}
}

// The row for Claude Code names the command that fixes what it found, not
// claude's own long spelling of it, and stops nagging about a directory-only
// registration once an every-project one stands beside it.
func TestTheClaudeRowsNameTheCommandThatFixesThem(t *testing.T) {
	claude := theClient(t, "claude")
	rows := scopedRows(claude, true, nil)
	if len(rows) != 1 || rows[0][1] != "info" || !strings.Contains(rows[0][2], "`rta mcp install claude --global`") {
		t.Fatalf("not registered = %v, want one info row naming rta mcp install claude --global", rows)
	}
	if rows := scopedRows(claude, false, nil); len(rows) != 0 {
		t.Errorf("no claude and nothing registered = %v, want no row about a client that is not here", rows)
	}

	serveAs := func(name string) []string { return []string{"mcp", "serve", "--as", name} }
	local := audit.ScopedRegistration{Scope: aicli.ScopeLocal, Name: "rta", Args: serveAs("claude")}
	rows = scopedRows(claude, true, []audit.ScopedRegistration{local})
	if len(rows) != 1 || rows[0][1] != "info" || !strings.Contains(rows[0][2], "`rta mcp install claude --global`") ||
		strings.Contains(rows[0][2], "claude mcp add") {
		t.Errorf("directory only = %v, want the nag with rta's own command", rows)
	}

	user := audit.ScopedRegistration{Scope: aicli.ScopeUser, Name: "rta", Args: serveAs("claude")}
	rows = scopedRows(claude, true, []audit.ScopedRegistration{user, local})
	for _, r := range rows {
		if r[1] != "ok" || strings.Contains(r[2], "a session opened elsewhere") {
			t.Errorf("both scopes, same name = %v, want ok rows and no nag", r)
		}
	}

	elsewhere := local
	elsewhere.Args = serveAs("claude-here")
	rows = scopedRows(claude, true, []audit.ScopedRegistration{user, elsewhere})
	if len(rows) != 2 || rows[1][1] != "info" || !strings.Contains(rows[1][2], "overrides the every-project registration") {
		t.Errorf("both scopes, two names = %v, want the override said", rows)
	}

	rows = scopedRows(claude, true, []audit.ScopedRegistration{{Scope: aicli.ScopeUser, Name: "rta"}})
	if len(rows) != 1 || rows[0][1] != "warn" || !strings.Contains(rows[0][2], "refuses to start without one") {
		t.Errorf("no --as = %v, want a warning: rta mcp serve refuses to start without a name", rows)
	}
}

// Every other client on the machine is asked whether rta is registered with
// it, by the reader `rta audit clients` uses; a client that is not here earns
// no row.
func TestEveryOtherClientOnTheMachineIsAskedWhetherRtaIsRegistered(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	home, wd := t.TempDir(), t.TempDir()
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(home, ".cursor", "mcp.json"),
		`{"mcpServers":{"rta":{"command":"/opt/homebrew/bin/rta","args":["mcp","serve","--as","cursor"]}}}`)
	if err := os.MkdirAll(filepath.Join(home, ".gemini"), 0o755); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(home, ".copilot", "mcp-config.json"), "{ not json")

	rows := map[string][3]string{}
	for _, r := range otherClientRows(home, wd) {
		rows[r[0]] = r
	}
	if r := rows["cursor"]; r[1] != "ok" || !strings.Contains(r[2], "starts rta as cursor") || !strings.Contains(r[2], "mcp.json") {
		t.Errorf("cursor = %v, want a registered row naming the name and the file", r)
	}
	if r := rows["gemini"]; r[1] != "info" || !strings.Contains(r[2], "`rta mcp install gemini`") {
		t.Errorf("gemini = %v, want installed and not registered, with the command", r)
	}
	if r := rows["copilot"]; r[1] != "warn" || !strings.Contains(r[2], "is not known") {
		t.Errorf("copilot = %v, want a warning that it could not tell", r)
	}
	// ~/.gemini is Gemini CLI's as much as Antigravity's, so it says nothing
	// of Antigravity.
	for _, absent := range []string{"codex", "vscode", "claude", "antigravity"} {
		if _, ok := rows[absent]; ok {
			t.Errorf("a row for %s, which is not on this machine: %v", absent, rows[absent])
		}
	}
}

// A client that reads several files is told about rta in one, and another that nobody
// can read may have something else of that name: both are said.
func TestAFileNobodyCanReadIsSaidBesideARegistration(t *testing.T) {
	a, dir := openCode(t, "")
	writeAt(t, filepath.Join(dir, "opencode.json"), inMCP(t, "rta", ownAs(t, "mine"), false))
	writeAt(t, filepath.Join(dir, "opencode.jsonc"), `{"mcp": {"servers": {`)
	rows := otherClientRows(a.home, a.wd)
	if len(rows) != 2 || rows[0][1] != "ok" || !strings.Contains(rows[0][2], "starts rta as mine") ||
		rows[1][1] != "warn" || !strings.Contains(rows[1][2], "opencode.jsonc") || !strings.Contains(rows[1][2], "another rta there is not known") {
		t.Errorf("rows = %v", rows)
	}
}

// A server that is turned off is registered and starts nothing. A client writes that it
// is either way round.
func TestARegistrationThatIsTurnedOffIsNotSaidToStartRta(t *testing.T) {
	a, dir := openCode(t, "")
	for _, tc := range []struct {
		off    string
		older  bool
		status string
	}{
		{`"disabled": true, `, false, "info"}, {`"disabled": false, `, false, "ok"},
		// Which OpenCode does not read there, and reads alone in the older place.
		{`"enabled": false, `, false, "ok"},
		{`"enabled": false, `, true, "info"}, {`"enabled": true, `, true, "ok"},
		{`"disabled": true, `, true, "ok"},
	} {
		own := inMCP(t, "rta", ownAs(t, "mine"), tc.older)
		writeAt(t, filepath.Join(dir, "opencode.json"), strings.Replace(own, `"type"`, tc.off+`"type"`, 1))
		rows := otherClientRows(a.home, a.wd)
		if len(rows) != 1 || rows[0][1] != tc.status || !strings.Contains(rows[0][2], "opencode.json") ||
			strings.Contains(rows[0][2], "turned off") != (tc.status == "info") {
			t.Errorf("with %solder %v: rows = %v", tc.off, tc.older, rows)
		}
	}
}

// Antigravity is found by its command, or by a directory only its CLI, app or
// IDE keeps under ~/.gemini, as `rta hook install` finds it; and rta is
// registered with it by a declaration in its user-level file.
func TestAntigravityIsFoundByTheDirectoriesItsAppsKeep(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	for _, sign := range []string{"antigravity-cli", "antigravity", "antigravity-ide"} {
		home, wd := t.TempDir(), t.TempDir()
		if err := os.MkdirAll(filepath.Join(home, ".gemini", sign), 0o755); err != nil {
			t.Fatal(err)
		}
		rows := map[string][3]string{}
		for _, r := range otherClientRows(home, wd) {
			rows[r[0]] = r
		}
		if r := rows["antigravity"]; r[1] != "info" || !strings.Contains(r[2], "`rta mcp install antigravity`") {
			t.Errorf("with ~/.gemini/%s, antigravity = %v, want installed and not registered", sign, r)
		}
	}
	home, wd := t.TempDir(), t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, ".gemini", "antigravity-cli"), 0o755); err != nil {
		t.Fatal(err)
	}
	config := filepath.Join(home, ".gemini", "config", "mcp_config.json")
	if err := os.MkdirAll(filepath.Dir(config), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config, []byte(`{"mcpServers":{"rta":{"command":"/opt/homebrew/bin/rta",`+
		`"args":["mcp","serve","--as","antigravity"]}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	rows := map[string][3]string{}
	for _, r := range otherClientRows(home, wd) {
		rows[r[0]] = r
	}
	if r := rows["antigravity"]; r[1] != "ok" || !strings.Contains(r[2], "starts rta as antigravity") {
		t.Errorf("antigravity = %v, want a registered row", r)
	}
}

// The doctor and init go through the clients in one order, the one the hooks'
// pages and the audit list them in, so a person who reads two of them finds a
// client in the same place.
func TestTheClientsComeInOneOrder(t *testing.T) {
	home, _ := hookMachine(t)
	env, wd := machine(home), t.TempDir()
	t.Chdir(wd)
	for _, c := range mcpClients() {
		if c.HomeEnv != "" {
			t.Setenv(c.HomeEnv, "")
		}
		for _, dir := range append([]string{"."}, c.Signs...) {
			if err := os.MkdirAll(filepath.Join(c.HomeIn(env), dir), 0o755); err != nil {
				t.Fatal(err)
			}
		}
	}
	want := []string{"claude", "vscode", "copilot", "codex", "gemini", "antigravity", "opencode", "cursor"}

	// init has a line of its own for each client it has no command for.
	var asked []string
	for _, note := range planInit(t.Context()).notes {
		if slices.Contains(want, note.Key) {
			asked = append(asked, note.Key)
		}
	}
	if !slices.Equal(asked, want) {
		t.Errorf("init lists %v, want %v", asked, want)
	}

	var checked []string
	for _, row := range otherClientRows(home, wd) {
		if slices.Contains(want, row[0]) {
			checked = append(checked, row[0])
		}
	}
	// Claude Code has rows of its own above these.
	if !slices.Equal(checked, want[1:]) {
		t.Errorf("the doctor lists %v, want %v", checked, want[1:])
	}
}
