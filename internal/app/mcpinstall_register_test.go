package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/builtin/audit"
	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/shutdown"
	"github.com/this-is-tobi/rta/pkg/view"
)

// loggingClient puts an executable named bin on PATH that appends its argv, one
// call per line, to a log, and then runs body. calls reads the log back.
func loggingClient(t *testing.T, bin, body string) (calls func() []string) {
	t.Helper()
	dir := t.TempDir()
	log := filepath.Join(dir, "calls")
	script := "#!/bin/sh\necho \"$*\" >> " + log + "\n" + body + "\n"
	if err := os.WriteFile(filepath.Join(dir, bin), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("HOME", t.TempDir())
	return func() []string {
		data, err := os.ReadFile(log)
		if err != nil {
			return nil
		}
		return strings.Split(strings.TrimSuffix(string(data), "\n"), "\n")
	}
}

// claudeHas writes ~/.claude.json as claude leaves it after `mcp add`: an entry
// under the scope's own key.
func claudeHas(t *testing.T, scope aicli.Scope, args ...string) {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	self, err := paths.Executable()
	if err != nil {
		t.Fatal(err)
	}
	entry := map[string]any{"type": "stdio", "command": self, "args": args}
	servers := map[string]any{"rta": entry}
	doc := map[string]any{}
	if body, err := os.ReadFile(filepath.Join(os.Getenv("HOME"), ".claude.json")); err == nil {
		_ = json.Unmarshal(body, &doc)
	}
	switch scope {
	case aicli.ScopeUser:
		doc["mcpServers"] = servers
	case aicli.ScopeLocal:
		doc["projects"] = map[string]any{wd: map[string]any{"mcpServers": servers}}
	}
	body, _ := json.Marshal(doc)
	if err := os.WriteFile(filepath.Join(os.Getenv("HOME"), ".claude.json"), body, 0o600); err != nil {
		t.Fatal(err)
	}
}

// The default of `claude mcp add` is this directory and nothing else, and the
// receipt said none of it: somebody who ran this from their downloads folder
// had an agent that saw no rta in every project they opened it in, and
// found out from doctor. The receipt says where it registered and what to
// do next, in every format.
func TestTheReceiptSaysWhereItRegisteredAndWhatToDoNext(t *testing.T) {
	loggingClient(t, "claude", "exit 0")
	wd, _ := os.Getwd()

	out, errOut, err := run(t, testRegistry(t), "mcp", "install", "claude", "-o", "json")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	pairs := answerPairs(t, out)
	if !strings.Contains(pairs["scope"], "this directory only ("+wd+")") || !strings.Contains(pairs["scope"], "--global") {
		t.Errorf("scope = %q, want this directory named and the --global way out", pairs["scope"])
	}
	for _, want := range []string{"restart Claude Code in this directory", "sys_overview", "rta agent overview"} {
		if !strings.Contains(pairs["next"], want) {
			t.Errorf("next = %q, missing %q", pairs["next"], want)
		}
	}

	out, errOut, err = run(t, testRegistry(t), "mcp", "install", "claude", "--global", "-o", "json")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	pairs = answerPairs(t, out)
	if !strings.Contains(pairs["scope"], "every project") || strings.Contains(pairs["next"], "in this directory") {
		t.Errorf("--global answered scope=%q next=%q", pairs["scope"], pairs["next"])
	}
}

// A client with one file of its own is registered with for every project, asked for or
// not, and the answer says so.
func TestAClientWithOneFileIsRegisteredForEveryProject(t *testing.T) {
	for _, c := range mcpClients() {
		if c.MCP.Add == nil || c.MCP.ByScope {
			continue
		}
		t.Run(c.Name, func(t *testing.T) {
			calls := loggingClient(t, c.Bin, "exit 0")
			for _, args := range [][]string{{}, {"--global"}} {
				out, errOut, err := run(t, testRegistry(t), append([]string{"mcp", "install", c.Name, "-o", "json"}, args...)...)
				if err != nil {
					t.Fatalf("%v: %v %q", args, err, errOut)
				}
				if scope := answerPairs(t, out)["scope"]; !strings.Contains(scope, "every project") {
					t.Errorf("%v: scope = %q", args, scope)
				}
			}
			if got := calls(); len(got) != 2 || got[0] != got[1] {
				t.Errorf("--global changed what runs: %v", got)
			}
		})
	}
}

// A client whose own command is missing or fails used to be answered with a
// block and no reason, exit 0: the operator was left to work out that claude
// was not on PATH. The reason comes before the block, as an answer of its own.
func TestTheBlockInsteadOfARegistrationSaysWhy(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	out, _, err := run(t, testRegistry(t), "mcp", "install", "claude", "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	if why := answerPairs(t, out)["why"]; !strings.Contains(why, "claude is not on PATH") {
		t.Errorf("why = %q, want it to say claude is not on PATH and nothing was run", why)
	}

	loggingClient(t, "claude", "echo 'boom' >&2; exit 3")
	out, errOut, err := run(t, testRegistry(t), "mcp", "install", "claude", "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	if why := answerPairs(t, out)["why"]; !strings.Contains(why, "exit status 3") || !strings.Contains(why, "above") {
		t.Errorf("why = %q, want the failure and where the client's own words are", why)
	}
	if !strings.Contains(errOut, "boom") {
		t.Errorf("the client's own words were lost: %q", errOut)
	}

	// Asked for with --show it is the answer, not a failure, and says nothing of one.
	out, _, err = run(t, testRegistry(t), "mcp", "install", "claude", "--show", "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	if why, ok := answerPairs(t, out)["why"]; ok {
		t.Errorf("--show gave a reason, %q, for what was asked for", why)
	}
}

// The server's own options go into the registered line, because the client is
// what launches the server and a flag that is not in that line is not set. They
// are shown wherever the line is: under ran, --dry-run and --show.
func TestTheServersOptionsAreRegisteredAndShown(t *testing.T) {
	calls := loggingClient(t, "claude", "exit 0")
	root := t.TempDir()
	args := []string{"mcp", "install", "claude", "--consent", "--consent-notify", "--consent-wait", "2m",
		"--max-result", "32", "--root", root, "-o", "json"}

	out, errOut, err := run(t, testRegistry(t), args...)
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	want := "mcp serve --as claude --consent --consent-notify --consent-wait 2m --max-result 32 --root " + root
	if got := calls(); len(got) != 1 || !strings.HasSuffix(got[0], want) {
		t.Fatalf("claude was run as %v, want a line ending %q", got, want)
	}
	pairs := answerPairs(t, out)
	if !strings.HasSuffix(pairs["ran"], want) {
		t.Errorf("ran = %q, want the options in it", pairs["ran"])
	}
	for _, key := range []string{"consent", "roots", "max result"} {
		if pairs[key] == "" {
			t.Errorf("no %q pair in %v", key, pairs)
		}
	}
	if !strings.Contains(pairs["reach"], "waits for your answer") {
		t.Errorf("reach = %q, want it to say a call that needs a grant waits", pairs["reach"])
	}

	// A dry run runs nothing and shows the same line.
	before := len(calls())
	out, _, err = run(t, testRegistry(t), append(args, "--dry-run")...)
	if err != nil {
		t.Fatal(err)
	}
	if len(calls()) != before {
		t.Error("--dry-run ran the client")
	}
	if got := answerPairs(t, out)["would run"]; !strings.HasSuffix(got, want) {
		t.Errorf("would run = %q, want the options in it", got)
	}

	// And --show carries them in the block to paste.
	out, _, err = run(t, testRegistry(t), append(args, "--show")...)
	if err != nil {
		t.Fatal(err)
	}
	var block struct {
		MCPServers map[string]aicli.Server `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(answerPairs(t, out)["block"]), &block); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(block.MCPServers["rta"].Args, " "); got != want {
		t.Errorf("the block launches %q, want %q", got, want)
	}
}

// A registration asks instead of refusing unless --no-consent says otherwise,
// and every other option is off unless given.
func TestNothingIsRegisteredThatWasNotAskedFor(t *testing.T) {
	calls := loggingClient(t, "claude", "exit 0")
	if _, _, err := run(t, testRegistry(t), "mcp", "install", "claude"); err != nil {
		t.Fatal(err)
	}
	line := calls()[0]
	if !strings.HasSuffix(line, "mcp serve --as claude --consent") {
		t.Errorf("%q, want the server registered to ask and nothing else", line)
	}
	if _, _, err := run(t, testRegistry(t), "mcp", "install", "claude", "--no-consent"); err != nil {
		t.Fatal(err)
	}
	all := calls()
	if last := all[len(all)-1]; !strings.HasSuffix(last, "mcp serve --as claude") {
		t.Errorf("%q, want --no-consent to register the server to refuse", last)
	}
}

// What `rta mcp serve` would only warn about or fail on at the first call is
// refused where it is typed, once, with a terminal to say so: a registration
// is read months later by a server nobody is watching.
func TestOptionsThatCannotWorkAreRefusedBeforeAnythingIsRegistered(t *testing.T) {
	calls := loggingClient(t, "claude", "exit 0")
	for name, args := range map[string][]string{
		"notify without consent":   {"--no-consent", "--consent-notify"},
		"wait without consent":     {"--no-consent", "--consent-wait", "1m"},
		"consent both ways":        {"--consent", "--no-consent"},
		"wait past the maximum":    {"--consent", "--consent-wait", "20m"},
		"a day, in rta's grammar":  {"--consent", "--consent-wait", "1d"},
		"max-result below one":     {"--max-result", "0"},
		"max-result above ceiling": {"--max-result", "999"},
		"a root that is no dir":    {"--root", filepath.Join(t.TempDir(), "nope")},
	} {
		_, _, err := run(t, testRegistry(t), append([]string{"mcp", "install", "claude"}, args...)...)
		var ve *view.Error
		if !errors.As(err, &ve) || ve.Hint == "" {
			t.Errorf("%s: err = %#v, want a coded refusal with a hint", name, err)
		}
	}
	if len(calls()) != 0 {
		t.Errorf("claude was run despite a refused option: %v", calls())
	}
}

// A relative root is a different directory in every place the client starts the
// server from, so it is registered as the absolute path it names today.
func TestARootIsRegisteredAbsolute(t *testing.T) {
	calls := loggingClient(t, "claude", "exit 0")
	if _, _, err := run(t, testRegistry(t), "mcp", "install", "claude", "--root", "."); err != nil {
		t.Fatal(err)
	}
	wd, _ := os.Getwd()
	if got := calls()[0]; !strings.HasSuffix(got, "--root "+wd) {
		t.Errorf("registered %q, want --root %s", got, wd)
	}
}

// Run twice with the same arguments, the second says there is nothing to do and
// runs nothing: a provisioning script that registers on every boot is not
// answered with a failure, and not with a second registration.
func TestAnIdenticalRegistrationIsLeftAlone(t *testing.T) {
	calls := loggingClient(t, "claude", "exit 0")
	claudeHas(t, aicli.ScopeLocal, "mcp", "serve", "--as", "claude", "--consent")

	out, errOut, err := run(t, testRegistry(t), "mcp", "install", "claude", "-o", "json")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	if len(calls()) != 0 {
		t.Errorf("an identical registration ran the client: %v", calls())
	}
	pairs := answerPairs(t, out)
	if pairs["already registered"] != "Claude Code" || !strings.Contains(pairs["next"], "nothing to do") {
		t.Errorf("answered %v, want it to say there is nothing to do", pairs)
	}
}

// A different name, path or option is replaced through claude's own commands,
// and the answer says what changed. It used to answer "already registered" at
// exit 0 and keep what was there.
func TestADifferentRegistrationReplacesTheOldOne(t *testing.T) {
	calls := loggingClient(t, "claude", "exit 0")
	claudeHas(t, aicli.ScopeLocal, "mcp", "serve", "--as", "claude")

	out, errOut, err := run(t, testRegistry(t), "mcp", "install", "claude", "--as", "claude-work", "--consent", "-o", "json")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	got := calls()
	if len(got) != 2 || got[0] != "mcp remove rta --scope local" || !strings.Contains(got[1], "mcp add rta -- ") ||
		!strings.HasSuffix(got[1], "mcp serve --as claude-work --consent") {
		t.Fatalf("claude was run as %v, want the old one taken out and the new one added", got)
	}
	pairs := answerPairs(t, out)
	if pairs["updated"] != "Claude Code" {
		t.Errorf("answered %v, want it to say it updated the registration", pairs)
	}
	if !strings.Contains(pairs["changed"], "name claude → claude-work") ||
		!strings.Contains(pairs["changed"], "options none → --consent") {
		t.Errorf("changed = %q, want the name and the options", pairs["changed"])
	}
}

// A replacement that fails halfway leaves nothing registered, which is worse
// than either registration: the old one is put back.
func TestAReplacementThatFailsPutsTheOldRegistrationBack(t *testing.T) {
	calls := loggingClient(t, "claude", `case "$*" in *claude-work*) echo refused >&2; exit 1;; esac`)
	claudeHas(t, aicli.ScopeLocal, "mcp", "serve", "--as", "claude")

	_, _, err := run(t, testRegistry(t), "mcp", "install", "claude", "--as", "claude-work")
	var ve *view.Error
	if !errors.As(err, &ve) || ve.Code != "core.mcp.install.add" || !strings.Contains(ve.Hint, "back as it was") {
		t.Fatalf("err = %#v, want core.mcp.install.add saying the old registration is back", err)
	}
	got := calls()
	if len(got) != 3 || got[0] != "mcp remove rta --scope local" || !strings.HasSuffix(got[2], "mcp serve --as claude") {
		t.Errorf("claude was run as %v, want remove, the refused add, and the old one added back", got)
	}
}

// --global registers for every project, and a directory-only registration left
// behind overrides it in that directory, with the old name and options: it is
// taken out after the new one is in.
func TestGlobalTakesOutTheDirectoryOnlyRegistrationItWouldBeShadowedBy(t *testing.T) {
	calls := loggingClient(t, "claude", "exit 0")
	claudeHas(t, aicli.ScopeLocal, "mcp", "serve", "--as", "claude", "--consent", "--consent-notify")

	out, errOut, err := run(t, testRegistry(t), "mcp", "install", "claude", "--global", "-o", "json")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	got := calls()
	if len(got) != 2 || !strings.HasPrefix(got[0], "mcp add rta --scope user -- ") || got[1] != "mcp remove rta --scope local" {
		t.Fatalf("claude was run as %v, want the user-level add and then the local removal", got)
	}
	removed := answerPairs(t, out)["removed"]
	if !strings.Contains(removed, "directory-only registration") || !strings.Contains(removed, "--consent-notify") {
		t.Errorf("removed = %q, want it to say what went and that it carried --consent-notify", removed)
	}
}

// A registration under another name is the operator's own and is left alone.
func TestARegistrationUnderAnotherNameIsNotTouched(t *testing.T) {
	calls := loggingClient(t, "claude", "exit 0")
	wd, _ := os.Getwd()
	self, _ := paths.Executable()
	doc := map[string]any{"projects": map[string]any{wd: map[string]any{"mcpServers": map[string]any{
		"mine": map[string]any{"command": self, "args": []string{"mcp", "serve", "--as", "mine"}}}}}}
	body, _ := json.Marshal(doc)
	if err := os.WriteFile(filepath.Join(os.Getenv("HOME"), ".claude.json"), body, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, _, err := run(t, testRegistry(t), "mcp", "install", "claude", "--global"); err != nil {
		t.Fatal(err)
	}
	for _, c := range calls() {
		if strings.Contains(c, "remove") {
			t.Errorf("a registration the operator named %q was removed: %v", "mine", calls())
		}
	}
}

// The name rta registers under is the operator's to have used for something
// else. A server of theirs that starts nothing of rta's, under that name, is not
// one `install` made, and taking it out to put rta in its place would delete a
// thing rta did not write: the client refuses, as it always did, and the answer
// carries the line that takes it out by hand.
func TestAServerThatIsNotRtaUnderRtasNameIsNotReplaced(t *testing.T) {
	calls := loggingClient(t, "claude", `echo "MCP server rta already exists in local config" >&2; exit 1`)
	wd, _ := os.Getwd()
	doc := map[string]any{"projects": map[string]any{wd: map[string]any{"mcpServers": map[string]any{
		"rta": map[string]any{"command": "/usr/bin/true", "args": []string{"--stdio"}}}}}}
	body, _ := json.Marshal(doc)
	if err := os.WriteFile(filepath.Join(os.Getenv("HOME"), ".claude.json"), body, 0o600); err != nil {
		t.Fatal(err)
	}

	_, _, err := run(t, testRegistry(t), "mcp", "install", "claude")
	var ve *view.Error
	if !errors.As(err, &ve) || ve.Code != "core.mcp.install.exists" || !strings.Contains(ve.Hint, "claude mcp remove rta") {
		t.Fatalf("err = %#v, want core.mcp.install.exists carrying the remove line", err)
	}
	for _, c := range calls() {
		if strings.Contains(c, "remove") {
			t.Errorf("a server that is not rta's was removed: %v", calls())
		}
	}
}

// claudeHasWithEnv is claudeHas for an entry the operator added variables to:
// `claude mcp add -e`, or an edit of ~/.claude.json, either of which rta
// registers none of.
func claudeHasWithEnv(t *testing.T, scope aicli.Scope, env map[string]any, args ...string) {
	t.Helper()
	wd, _ := os.Getwd()
	self, err := paths.Executable()
	if err != nil {
		t.Fatal(err)
	}
	entry := map[string]any{"type": "stdio", "command": self, "args": args, "env": env}
	servers := map[string]any{"rta": entry}
	doc := map[string]any{}
	if scope == aicli.ScopeUser {
		doc["mcpServers"] = servers
	} else {
		doc["projects"] = map[string]any{wd: map[string]any{"mcpServers": servers}}
	}
	body, _ := json.Marshal(doc)
	if err := os.WriteFile(filepath.Join(os.Getenv("HOME"), ".claude.json"), body, 0o600); err != nil {
		t.Fatal(err)
	}
}

// Replacing a registration is the client's remove and then an add of what rta
// passes it, so what the operator put on the old entry beyond that does not come
// back. One of those variables is usually where the server keeps its data, and
// a server that quietly starts looking somewhere else is the "registered and no
// traffic" report again. It is refused, naming the variables and never their
// values, with the line that takes the entry out; the same registration is
// still "nothing to do", variables or not.
func TestAReplacementThatWouldDropTheOperatorsVariablesIsRefused(t *testing.T) {
	calls := loggingClient(t, "claude", "exit 0")
	claudeHasWithEnv(t, aicli.ScopeLocal, map[string]any{"XDG_DATA_HOME": "/custom/data", "TOKEN": "hunter2"},
		"mcp", "serve", "--as", "claude", "--consent")

	_, _, err := run(t, testRegistry(t), "mcp", "install", "claude", "--no-consent")
	var ve *view.Error
	if !errors.As(err, &ve) || ve.Code != "core.mcp.install.env" {
		t.Fatalf("err = %#v, want core.mcp.install.env", err)
	}
	if !strings.Contains(ve.Message, "TOKEN and XDG_DATA_HOME") || !strings.Contains(ve.Hint, "claude mcp remove rta --scope local") {
		t.Errorf("the refusal names %q and hints %q, want the variables and the remove line", ve.Message, ve.Hint)
	}
	if strings.Contains(ve.Message+ve.Hint, "hunter2") || strings.Contains(ve.Message+ve.Hint, "/custom/data") {
		t.Errorf("the refusal printed a value: %q %q", ve.Message, ve.Hint)
	}
	if len(calls()) != 0 {
		t.Errorf("claude was run despite the refusal: %v", calls())
	}

	out, errOut, err := run(t, testRegistry(t), "mcp", "install", "claude", "-o", "json")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	if answerPairs(t, out)["already registered"] != "Claude Code" || len(calls()) != 0 {
		t.Errorf("the same registration with variables on it was not left alone: %s %v", out, calls())
	}
}

// An entry of the store is one of those variables, whichever way the registration
// has rta handed it.
func TestAReplacementThatWouldDropAnEntryOfTheStoreIsRefused(t *testing.T) {
	calls := loggingClient(t, "claude", "exit 0")
	claudeHasWithEnv(t, aicli.ScopeLocal, nil, "kv", "exec", "PGPASSWORD=db", "--", "rta", "mcp", "serve", "--as", "claude")
	_, _, err := run(t, testRegistry(t), "mcp", "install", "claude")
	var ve *view.Error
	if !errors.As(err, &ve) || ve.Code != "core.mcp.install.env" || !strings.Contains(ve.Message, "PGPASSWORD") {
		t.Fatalf("err = %#v, want core.mcp.install.env that names PGPASSWORD", err)
	}
	if len(calls()) != 0 {
		t.Errorf("claude was run despite the refusal: %v", calls())
	}
}

// --global takes out the directory-only entry that would override it, and for
// the same reason a replacement is refused it leaves one that sets variables
// where it is: the answer says which, by name, and what takes it out.
func TestGlobalLeavesADirectoryOnlyEntryThatSetsVariablesInPlace(t *testing.T) {
	calls := loggingClient(t, "claude", "exit 0")
	claudeHasWithEnv(t, aicli.ScopeLocal, map[string]any{"XDG_DATA_HOME": "/custom/data"}, "mcp", "serve", "--as", "claude")

	out, errOut, err := run(t, testRegistry(t), "mcp", "install", "claude", "--global", "-o", "json")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	got := calls()
	if len(got) != 1 || !strings.HasPrefix(got[0], "mcp add rta --scope user -- ") {
		t.Errorf("claude was run as %v, want the user-level add and no removal", got)
	}
	pairs := answerPairs(t, out)
	kept := pairs["kept"]
	if !strings.Contains(kept, "XDG_DATA_HOME") || strings.Contains(kept, "/custom/data") ||
		!strings.Contains(kept, "claude mcp remove rta --scope local") {
		t.Errorf("kept = %q, want the variable's name, not its value, and the line that takes it out", kept)
	}
	if pairs["removed"] != "" {
		t.Errorf("removed = %q, want nothing taken out", pairs["removed"])
	}
}

// Every other client that keeps a file rta can read says "nothing to do" for
// the registration that is already in it, the way Claude Code does.
func TestAnIdenticalRegistrationInAClientsFileIsLeftAlone(t *testing.T) {
	calls := loggingClient(t, "code", "exit 0")
	self, _ := paths.Executable()
	file := filepath.Join(os.Getenv("HOME"), ".config", "Code", "User", "mcp.json")
	if runtime.GOOS == "darwin" {
		file = filepath.Join(os.Getenv("HOME"), "Library", "Application Support", "Code", "User", "mcp.json")
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	// JSONC, as VS Code's own file is when the operator has annotated it.
	body := "{\n  // added by hand\n  \"servers\": {\n    \"rta\": {\"command\": " + jsonString(self) +
		", \"args\": [\"mcp\", \"serve\", \"--as\", \"vscode\", \"--consent\"],},\n  },\n}\n"
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	out, _, err := run(t, testRegistry(t), "mcp", "install", "vscode", "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	if len(calls()) != 0 {
		t.Errorf("an identical registration ran code: %v", calls())
	}
	if answerPairs(t, out)["already registered"] != "VS Code" {
		t.Errorf("answered %q", out)
	}
}

// `codex mcp add` and `gemini mcp add` put a server over the one of that name without
// a word, and with it went the variables the operator had set, or a server that was
// never rta's. What is there is read first, as Claude Code's is.
func TestNoClientsEntryIsReplacedWithWhatItHeld(t *testing.T) {
	self, _ := paths.Executable()
	for _, c := range mcpClients() {
		if c.MCP.Add == nil || c.MCP.ByScope {
			continue
		}
		t.Run(c.Name, func(t *testing.T) {
			home, files, wd := machineOf(t, c)
			calls := loggingClient(t, c.Bin, "exit 0")
			t.Setenv("HOME", home)
			t.Chdir(wd)
			path := serversOf(c, home, wd)
			if !strings.HasPrefix(path, files) {
				t.Fatalf("its file is %s, outside %s", path, files)
			}
			old := aicli.Server{Command: self, Args: serveArgs("old", serveOptions{})}
			refused := func(code, names string) {
				t.Helper()
				_, _, err := run(t, testRegistry(t), "mcp", "install", c.Name)
				var ve *view.Error
				if !errors.As(err, &ve) || ve.Code != code || !strings.Contains(ve.Message, names) {
					t.Errorf("err = %#v, want %s naming %q", err, code, names)
				}
				takes := takeOutOf(c, "rta", &audit.Declared{Scope: aicli.ScopeUser, File: path}, home)
				if ve == nil || !strings.Contains(ve.Hint, takes) {
					t.Errorf("the hint does not say to take it out %s: %#v", takes, ve)
				}
				if got := calls(); len(got) != 0 {
					t.Errorf("%s was run: %v", c.Bin, got)
				}
			}

			writeAt(t, path, c.MCP.Block("rta", aicli.Server{Command: self, Args: old.Args, Env: []string{"XDG_DATA_HOME=/custom"}}))
			refused("core.mcp.install.env", "XDG_DATA_HOME")
			writeAt(t, path, c.MCP.Block("rta", aicli.Server{Command: "/usr/bin/true", Args: []string{"--stdio"}}))
			refused("core.mcp.install.exists", c.Label)

			writeAt(t, path, c.MCP.Block("rta", aicli.Server{Command: "docker", Args: []string{"run", "-i", "rta", "mcp", "serve"}}))
			refused("core.mcp.install.exists", c.Label)
			writeAt(t, path, "[{")
			if _, _, err := run(t, testRegistry(t), "mcp", "install", c.Name); err == nil || len(calls()) != 0 {
				t.Errorf("a file that may hold one and does not read: %v, ran %v", err, calls())
			} else if ve := refusedWith(t, err, "core.mcp.install.unread"); !strings.Contains(ve.Message, filepath.Base(path)) {
				t.Errorf("the file is not named: %q", ve.Message)
			}

			writeAt(t, path, c.MCP.Block("rta", old))
			out, errOut, err := run(t, testRegistry(t), "mcp", "install", c.Name, "-o", "json")
			if err != nil {
				t.Fatalf("%v %q", err, errOut)
			}
			if pairs := answerPairs(t, out); pairs["updated"] != c.Label || !strings.Contains(pairs["changed"], "name old → "+c.Name) {
				t.Errorf("answered %v, want it to say what changed", pairs)
			}
			got, want := calls(), 1
			if c.MCP.Remove != nil && !c.MCP.Overwrites {
				want = 2
				if len(got) == 0 || got[0] != strings.Join(c.MCP.Remove(aicli.ScopeUser, "rta"), " ") {
					t.Errorf("%s was run as %v, want the old one taken out first", c.Bin, got)
				}
			}
			if len(got) != want || !strings.Contains(got[len(got)-1], c.Name) {
				t.Errorf("%s was run as %v", c.Bin, got)
			}
		})
	}
}

// serversOf is the file of c's own that a registration goes into.
func serversOf(c *aicli.Client, home, wd string) string {
	i := slices.IndexFunc(c.Configs, func(f aicli.Config) bool { return f.Place != aicli.InProject && !f.NoServers })
	return c.PathIn(machine(home), wd, c.Configs[i])
}

// A person who reaches rta through something else, in a container or on another host,
// has set that up themselves. --global leaves it, and says that it goes before.
func TestGlobalLeavesADirectoryOnlyServerThatIsNotRtasOwn(t *testing.T) {
	calls := loggingClient(t, "claude", "exit 0")
	wd, _ := os.Getwd()
	doc := map[string]any{"projects": map[string]any{wd: map[string]any{"mcpServers": map[string]any{
		"rta": aicli.Server{Command: "ssh", Args: []string{"bastion", "rta", "mcp", "serve"}}}}}}
	body, _ := json.Marshal(doc)
	writeAt(t, filepath.Join(os.Getenv("HOME"), ".claude.json"), strings.NewReplacer(`"Command"`, `"command"`, `"Args"`, `"args"`).Replace(string(body)))
	out, errOut, err := run(t, testRegistry(t), "mcp", "install", "claude", "--global", "-o", "json")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	if got := calls(); len(got) != 1 || !strings.HasPrefix(got[0], "mcp add rta --scope user -- ") {
		t.Errorf("claude was run as %v, want the user-level add and no removal", got)
	}
	if kept := answerPairs(t, out)["kept"]; !strings.Contains(kept, "is not one rta made") || !strings.Contains(kept, "overrides this one there") {
		t.Errorf("kept = %q", kept)
	}
}

// What a client has under the name beside what was asked for is said, and that it is
// off first of all: nothing starts then.
func TestARegistrationThatIsThereIsSaidWithWhatItHas(t *testing.T) {
	c := theClient(t, "vscode")
	home, _, wd := machineOf(t, c)
	calls := loggingClient(t, c.Bin, "exit 0")
	t.Setenv("HOME", home)
	self, _ := paths.Executable()
	block := c.MCP.Block("rta", aicli.Server{Command: self, Args: serveArgs("vscode", serveOptions{consent: true}), Env: []string{"XDG_DATA_HOME=/custom"}})
	for more, want := range map[string]struct{ also, next string }{
		"":                  {"XDG_DATA_HOME", "nothing to do"},
		`"disabled": true,`: {"XDG_DATA_HOME and that it is off", "turn it on in VS Code"},
	} {
		writeAt(t, serversOf(c, home, wd), strings.Replace(block, `"command"`, more+`"command"`, 1))
		out, errOut, err := run(t, testRegistry(t), "mcp", "install", c.Name, "-o", "json")
		if err != nil {
			t.Fatalf("%v %q", err, errOut)
		}
		pairs := answerPairs(t, out)
		if pairs["already registered"] != c.Label || pairs["also has"] != want.also || !strings.HasPrefix(pairs["next"], want.next) || len(calls()) != 0 {
			t.Errorf("with %q: %v, ran %v", more, pairs, calls())
		}
	}
}

// replacement is one server put in the place of another, through a client whose command
// does body.
func replacement(t *testing.T, ctx context.Context, body string, was aicli.Server) (run *clientRun, calls func() []string) {
	t.Helper()
	calls = loggingClient(t, "claude", body)
	bin, _ := onPath("claude")
	c := theClient(t, "claude")
	return &clientRun{ctx: ctx, c: c, bin: bin, name: "svc", code: "core.mcp.add", said: io.Discard, again: "it was that",
		plan: replacing(c, "svc", aicli.Server{Command: "new"}, &audit.Declared{Scope: aicli.ScopeLocal, Server: was})}, calls
}

// Between its two halves a client has neither the old server nor the new one, and the
// old one is nowhere else: ^C there is heard once both are done, or the old is back.
func TestAReplacementThatHasBegunIsNotCutShort(t *testing.T) {
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	const add, remove, back = "mcp add svc -- new", "mcp remove svc --scope local", "mcp add svc -- old"

	run, calls := replacement(t, gone, "exit 0", aicli.Server{Command: "old"})
	if why, err := run.all(); why != "" || err != nil || !slices.Equal(calls(), []string{remove, add}) {
		t.Errorf("%q, %v, ran %q", why, err, calls())
	}
	run, calls = replacement(t, gone, `case "$*" in *new) exit 3;; esac`, aicli.Server{Command: "old"})
	_, err := run.all()
	if ve := refusedWith(t, err, "core.mcp.add.add"); !strings.Contains(ve.Hint, "is back as it was") || !slices.Equal(calls(), []string{remove, add, back}) {
		t.Errorf("hint %q, ran %q", ve.Hint, calls())
	}
	// The terminal sends its ^C to the process group rta is in.
	run, _ = replacement(t, context.Background(), `[ "$(/bin/ps -o pgid= -p $$ | tr -d ' ')" = $$ ]`, aicli.Server{Command: "old"})
	if why, err := run.all(); why != "" || err != nil {
		t.Errorf("the client is run where the terminal's ^C reaches it: %q, %v", why, err)
	}

	// What is not a replacement leaves nothing half done, and stops.
	run, calls = replacement(t, gone, "exit 0", aicli.Server{Command: "old"})
	run.plan.was = nil
	if _, _ = run.all(); len(calls()) != 0 {
		t.Errorf("ran %q after being asked to stop", calls())
	}
}

// rta exits on its own a few seconds after a signal, and not in the middle of one.
func TestRtaDoesNotExitInTheMiddleOfAReplacement(t *testing.T) {
	latch := filepath.Join(t.TempDir(), "go")
	run, calls := replacement(t, context.Background(), "while [ ! -e "+latch+" ]; do sleep 0.02; done", aicli.Server{Command: "old"})
	done := make(chan error, 1)
	go func() { _, err := run.all(); done <- err }()
	for len(calls()) == 0 {
		time.Sleep(5 * time.Millisecond)
	}
	settled := make(chan func(), 1)
	go func() { settled <- shutdown.Settle() }()
	select {
	case resume := <-settled:
		resume()
		t.Error("the way out is free with the old server gone and the new one not there")
		settled <- func() {}
	case <-time.After(100 * time.Millisecond):
	}
	writeAt(t, latch, "")
	if err := <-done; err != nil {
		t.Error(err)
	}
	(<-settled)()
}

// One that hangs is not waited for without end once rta was asked to stop.
func TestAClientThatHangsIsStoppedInTheEnd(t *testing.T) {
	orig := lastWords
	lastWords = 50 * time.Millisecond
	t.Cleanup(func() { lastWords = orig })
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	run, calls := replacement(t, gone, "sleep 60", aicli.Server{Command: "old"})
	_, err := run.all()
	if ve := refusedWith(t, err, "core.mcp.add.remove"); !strings.Contains(ve.Hint, "run this again, whether it is out or not") || len(calls()) > 1 {
		t.Errorf("hint %q, ran %q", ve.Hint, calls())
	}
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}

// `agy mcp add` and `codex mcp add` write the client's user-level file, so
// only a declaration there is the registration the command would make. Read
// with the one a project keeps — Antigravity's .agents/mcp_config.json,
// Codex's .codex/config.toml — an install run from that project said there
// was nothing to do, and every other project stayed without rta.
func TestAProjectsDeclarationIsNotTheClientsUserLevelOne(t *testing.T) {
	for _, tc := range []struct {
		client, bin, project string
		user                 []string // under HOME
	}{
		{"antigravity", "agy", ".agents/mcp_config.json", []string{".gemini", "config", "mcp_config.json"}},
		{"codex", "codex", ".codex/config.toml", []string{".codex", "config.toml"}},
	} {
		t.Run(tc.client, func(t *testing.T) {
			calls := loggingClient(t, tc.bin, "exit 0")
			t.Setenv("CODEX_HOME", "")
			wd := t.TempDir()
			t.Chdir(wd)
			if _, _, err := run(t, testRegistry(t), "mcp", "install", tc.client); err != nil {
				t.Fatal(err)
			}
			first := calls()
			if len(first) != 1 {
				t.Fatalf("%s was run %d times, want once: %v", tc.bin, len(first), first)
			}
			_, server, ok := strings.Cut(first[0], " -- ")
			if !ok {
				t.Fatalf("%s was run as %q, with no -- before the server", tc.bin, first[0])
			}
			fields := strings.Fields(server)
			declare := func(path string) {
				t.Helper()
				body, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{
					"rta": map[string]any{"command": fields[0], "args": fields[1:]},
				}})
				if filepath.Ext(path) == ".toml" {
					quoted := make([]string, len(fields)-1)
					for i, a := range fields[1:] {
						quoted[i] = jsonString(a)
					}
					body = []byte("[mcp_servers.rta]\ncommand = " + jsonString(fields[0]) +
						"\nargs = [" + strings.Join(quoted, ", ") + "]\n")
				}
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, body, 0o600); err != nil {
					t.Fatal(err)
				}
			}

			declare(filepath.Join(wd, filepath.FromSlash(tc.project)))
			if _, _, err := run(t, testRegistry(t), "mcp", "install", tc.client); err != nil {
				t.Fatal(err)
			}
			if got := calls(); len(got) != 2 {
				t.Errorf("with the declaration in the project alone, %s was run %d times in all, want twice: %v",
					tc.bin, len(got), got)
			}

			declare(filepath.Join(append([]string{os.Getenv("HOME")}, tc.user...)...))
			out, _, err := run(t, testRegistry(t), "mcp", "install", tc.client, "-o", "json")
			if err != nil {
				t.Fatal(err)
			}
			if got := calls(); len(got) != 2 {
				t.Errorf("with the user-level declaration, %s was run again: %v", tc.bin, got)
			}
			if c := theClient(t, tc.client); answerPairs(t, out)["already registered"] != c.Label {
				t.Errorf("answered %s, want it to say it is already registered", out)
			}
		})
	}
}
