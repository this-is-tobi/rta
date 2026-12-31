package app

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"

	"github.com/this-is-tobi/rta/builtin/audit"
	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/internal/guard"
	"github.com/this-is-tobi/rta/internal/pluginhost"
	"github.com/this-is-tobi/rta/internal/registry"
	agentsession "github.com/this-is-tobi/rta/internal/session"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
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

// pluginsLoaded is a registry with the named plugins, each with the digest it is given.
func pluginsLoaded(t *testing.T, digests map[string]string) *registry.Registry {
	t.Helper()
	reg := registry.New()
	for name, digest := range digests {
		if err := reg.RegisterFrom(plugin.Plugin{Name: name, Summary: "s", Capabilities: []plugin.Capability{{
			ID: name + ".now", Summary: "s", Safety: plugin.Read,
			Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{}, nil },
		}}}, registry.Origin{Path: "/usr/local/bin/rta-plugin-" + name, Digest: digest}); err != nil {
			t.Fatal(err)
		}
	}
	return reg
}

func opened(t *testing.T, records ...agentsession.Record) {
	t.Helper()
	for _, r := range records {
		r.ID, r.Since = agentsession.NewID(), time.Now()
		if err := agentsession.Start(r); err != nil {
			t.Fatal(err)
		}
	}
}

// The plugins of a server are the ones it started with. After an upgrade it goes on with the
// old build, and a grant issued since is for the new one: listed healthy, and refused there
// as if there were none. One that was removed goes on being offered there.
func TestAServerWithOtherPluginsThanTheOnesHereIsCalledOut(t *testing.T) {
	was, is := strings.Repeat("a", 64), strings.Repeat("b", 64)
	const (
		replaced = "a server keeps the plugins it started with, so a grant issued now, for the build here, covers nothing there, " +
			"and the call it is for is answered as one nobody granted. Reconnect the client to pick the plugins up as they are now"
		gone = "removing a plugin or taking its trust back does not reach a server already open, where it can go on running and a " +
			"grant issued for it still counts. Reconnect the client to be rid of it"
	)
	current := agentsession.Record{Agent: "claude", PID: 4242, Plugins: map[string]string{"weather": is, "tide": is}}
	for _, tc := range []struct {
		name string
		open []agentsession.Record
		want [][3]string
	}{
		{"every server on the plugins here", []agentsession.Record{current}, nil},
		{"one upgraded, beside a server that is current", []agentsession.Record{current,
			{Agent: "claude", PID: 17188, Plugins: map[string]string{"weather": was, "tide": is}}},
			[][3]string{{"agents connected", "warn", "1 server is running another build of a plugin than this rta: " +
				"claude (pid 17188, weather) — " + replaced}}},
		{"one removed", []agentsession.Record{current,
			{Agent: "cursor", PID: 22451, Plugins: map[string]string{"weather": is, "snow": was}}},
			[][3]string{{"agents connected", "warn", "1 server offers a plugin rta does not load now: " +
				"cursor (pid 22451, snow) — " + gone}}},
		{"both, on two servers", []agentsession.Record{
			{Agent: "claude", PID: 17188, Plugins: map[string]string{"weather": was, "tide": was, "snow": was}},
			{Agent: "cursor", PID: 22451, Plugins: map[string]string{"weather": was, "snow": was}}},
			[][3]string{
				{"agents connected", "warn", "2 servers are running another build of a plugin than this rta: " +
					"claude (pid 17188, tide and weather), cursor (pid 22451, weather) — " + replaced},
				{"agents connected", "warn", "2 servers offer a plugin rta does not load now: " +
					"claude (pid 17188, snow), cursor (pid 22451, snow) — " + gone}}},
		// The agent does not have the tool, which refuses nothing a page calls granted.
		{"one installed since", []agentsession.Record{{Agent: "claude", PID: 17188, Plugins: map[string]string{"weather": is}}}, nil},
		{"a server with no plugin", []agentsession.Record{{Agent: "claude", PID: 17188}}, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("RTA_DATA_DIR", t.TempDir())
			opened(t, tc.open...)
			if got := startedWithRows(pluginsLoaded(t, map[string]string{"weather": is, "tide": is})); !slices.Equal(got, tc.want) {
				t.Errorf("rows:\n got %q\nwant %q", got, tc.want)
			}
		})
	}
}

// A plugin that is trusted here and does not start is in no registry either, and its own row
// says how to put it right. Told to reconnect, the operator would take it from an agent that
// has it running.
func TestAPluginThatFailsToStartHereIsNotTakenForARemovedOne(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	withFailedPlugins(t, pluginhost.Failed{Name: "snow"})
	opened(t, agentsession.Record{Agent: "claude", PID: 17188, Plugins: map[string]string{"snow": strings.Repeat("a", 64)}})
	if got := startedWithRows(registry.New()); len(got) != 0 {
		t.Errorf("rows: %q", got)
	}
}

// The build `rta plugin dev` registers is in the place of the installed one for that run, and
// the servers on the installed one are as they should be.
func TestTheDoctorOfADevRunDoesNotHoldServersToItsBuild(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	opened(t, agentsession.Record{Agent: "claude", PID: 17188, Plugins: map[string]string{"weather": strings.Repeat("a", 64)}})
	reg := registry.New()
	if err := reg.RegisterFrom(plugin.Plugin{Name: "weather", Summary: "s", Capabilities: []plugin.Capability{{
		ID: "weather.now", Summary: "s", Safety: plugin.Read,
		Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{}, nil },
	}}}, registry.Origin{Path: "/tmp/weather", Digest: strings.Repeat("b", 64), Dev: true}); err != nil {
		t.Fatal(err)
	}
	if got := startedWithRows(reg); len(got) != 0 {
		t.Errorf("rows: %q", got)
	}
}

// A server started under the guard refuses every call that needs a grant once the guard is
// off or has another key, and says so to the agent alone. One started before the guard goes by
// it as every reader of the grants does, and only lacks what notices it going.
func TestAServerStartedUnderAnotherGuardIsCalledOut(t *testing.T) {
	const (
		refuses = "it refuses every call that needs a grant, whatever is granted, until it is started again. If you changed the " +
			"guard, reconnect the client; if you did not, something else did, and `rta agent log` is where to look first"
		late = "only a grant the guard signed counts there too, but were the guard taken away again, a server started before it would " +
			"go by unsigned grants, where one started under it refuses every grant. Reconnect the client to have it refuse them"
	)
	on := func(passphrase string) func(*testing.T) {
		return func(t *testing.T) {
			if _, verr := guard.Enable(passphrase); verr != nil {
				t.Fatal(verr)
			}
		}
	}
	off := func(t *testing.T) {
		if verr := guard.Disable("correct horse"); verr != nil {
			t.Fatal(verr)
		}
	}
	unreadable := func(t *testing.T) {
		if err := os.WriteFile(guard.Path(), []byte("{"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name   string
		before func(*testing.T)
		since  []func(*testing.T)
		want   [][3]string
	}{
		{"none, then none", nil, nil, nil},
		{"on, then as it was", on("correct horse"), nil, nil},
		{"on, then off", on("correct horse"), []func(*testing.T){off}, [][3]string{{"agents connected", "warn",
			"1 server started with the grant guard on, which is off now: claude (pid 17188) — " + refuses}}},
		{"on, then another key", on("correct horse"), []func(*testing.T){off, on("another horse")}, [][3]string{{"agents connected", "warn",
			"1 server started under another grant guard than the one now: claude (pid 17188) — " + refuses}}},
		{"off, then on", nil, []func(*testing.T){on("correct horse")}, [][3]string{{"agents connected", "info",
			"1 server started with the grant guard off, which is on now: claude (pid 17188) — " + late}}},
		// The guard's own row has the way out, and no server honours a grant until then.
		{"on, then unreadable", on("correct horse"), []func(*testing.T){unreadable}, nil},
		{"off, then unreadable", nil, []func(*testing.T){unreadable}, nil},
		{"unreadable, then off", unreadable, []func(*testing.T){func(t *testing.T) {
			if err := os.Remove(guard.Path()); err != nil {
				t.Fatal(err)
			}
		}}, [][3]string{{"agents connected", "warn",
			"1 server started with the grant guard on, which is off now: claude (pid 17188) — " + refuses}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("RTA_DATA_DIR", t.TempDir())
			if tc.before != nil {
				tc.before(t)
			}
			// What a server that starts now holds to, and what it says it holds to.
			pin := guard.TakePin()
			opened(t, agentsession.Record{Agent: "claude", PID: 17188, Guard: guard.Standing()},
				// A server of an rta that did not write it down: nothing is known of it.
				agentsession.Record{Agent: "cursor", PID: 22451})
			for _, change := range tc.since {
				change(t)
			}
			got := startedWithRows(registry.New())
			if !slices.Equal(got, tc.want) {
				t.Errorf("rows:\n got %q\nwant %q", got, tc.want)
			}
			// The row says "refuses" of the servers that do, by what they decide on.
			if refused, said := pin.Check() != nil, len(got) == 1 && got[0][1] == "warn"; refused != said && guard.Standing() != guard.Unreadable {
				t.Errorf("the server refuses: %v, and the row says so: %v", refused, said)
			}
		})
	}
}

// A record is a file any program of this user can write, and the page is read to decide what
// to do: nothing in one starts a line of it, or makes it longer than it can be read.
func TestAHostileSessionRecordDoesNotBreakTheReport(t *testing.T) {
	isolate(t)
	agentsession.SetSelf("v0.22.0")
	t.Cleanup(func() { agentsession.SetSelf("") })
	odd := "x\x1b[31m\nagents connected\u202e\u200b"
	plugins := map[string]string{}
	for i := range 2000 {
		plugins[fmt.Sprintf("%s%d", odd, i)] = "x"
	}
	opened(t, agentsession.Record{Agent: odd, PID: 7, Version: odd + strings.Repeat("v", 1<<12), Plugins: plugins,
		Guard: odd + strings.Repeat("g", 1<<12)})
	warned := 0
	for _, row := range doctorTable(t.Context(), testRegistry(t), true).Rows {
		if row[0] != "agents connected" || row[1] != "warn" {
			continue
		}
		warned++
		if i := strings.IndexFunc(row[2], func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }); i >= 0 {
			t.Errorf("a character of the record is in the row raw: %q", row[2])
		}
		if len(row[2]) > 1500 {
			t.Errorf("the row is %d bytes long", len(row[2]))
		}
	}
	if warned != 3 {
		t.Errorf("%d rows, want one for the build, one for the plugins and one for the guard", warned)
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
