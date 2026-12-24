package audit

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/builtin/internal/compact"
	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/pkg/findings"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// fakeHome writes an agent configuration and points HOME at it.
func fakeHome(t *testing.T, files map[string]struct {
	body string
	mode os.FileMode
}) string {
	t.Helper()
	home := t.TempDir()
	for rel, f := range files {
		full := filepath.Join(home, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(f.body), f.mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(full, f.mode); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	for _, k := range []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME", "ANTHROPIC_BASE_URL", "ANTHROPIC_API_URL", "OPENAI_BASE_URL",
		"OPENAI_API_BASE", "ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_API_KEY", "OPENAI_API_KEY"} {
		t.Setenv(k, "")
	}
	return home
}

// agentRows is what the audit reports on this home, whole or beside a check
// that could not be made.
func agentRows(t *testing.T, surface plugin.Surface) map[string][]string {
	t.Helper()
	v, err := runClients(t.Context(), req(map[string]any{}).WithSurface(surface), testCatalog)
	if err != nil {
		v = incomplete(t, err, "audit.clients.incomplete")
	}
	tbl, ok := v.(view.Table)
	if !ok {
		t.Fatalf("want a Table, got %s", view.TypeOf(v))
	}
	out := map[string][]string{}
	for _, r := range tbl.Rows {
		out[r[0]] = r
	}
	return out
}

const tokenValue = "ghp_thisisarealtokenvalue0123456789"

func configWithToken() string {
	b, _ := json.Marshal(map[string]any{"mcpServers": map[string]any{
		"github": map[string]any{
			"command": "npx",
			"args":    []string{"-y", "@modelcontextprotocol/server-github"},
			"env":     map[string]string{"GITHUB_PERSONAL_ACCESS_TOKEN": tokenValue},
		},
		"pinned": map[string]any{
			"command": "npx", "args": []string{"-y", "some-server@1.4.2"},
		},
	}})
	return string(b)
}

// **The audit must not do the thing it is warning about.**
//
// The finding is that a credential is sitting in a world-readable file. Its
// value going onto a terminal, into `-o json` piped somewhere, and into the
// issue somebody pastes this into would be the tool spreading the exposure it
// came to report. The *name* is what makes the row actionable; the value adds
// nothing to it.
func TestTheCredentialValueIsNeverPrinted(t *testing.T) {
	fakeHome(t, map[string]struct {
		body string
		mode os.FileMode
	}{".cursor/mcp.json": {configWithToken(), 0o600}})

	for _, detail := range []bool{false, true} {
		v, err := runClients(t.Context(), req(map[string]any{"detail": detail}).WithSurface(plugin.SurfaceCLI), testCatalog)
		if err != nil {
			t.Fatal(err)
		}
		blob, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(blob), tokenValue) {
			t.Errorf("--detail=%v printed the credential it was reporting", detail)
		}
		if !strings.Contains(string(blob), "GITHUB_PERSONAL_ACCESS_TOKEN") {
			t.Errorf("--detail=%v did not name the variable, so the row is not actionable", detail)
		}
	}
}

// **The subject of this audit is the agent asking for it.**
//
// The findings are "your shell is unrestricted", "this server holds a token",
// "here is where each one keeps its credential" — a map of the machine, read
// out to the thing it is a map of.
func TestTheAgentAuditIsNeverATool(t *testing.T) {
	for _, c := range Plugin(testCatalog, nil).Capabilities {
		if c.ID == "audit.clients" && !c.HumanOnly {
			t.Fatal("audit.clients is reachable over MCP")
		}
	}
}

// An unrestricted shell is the setting that decides whether anything else rta
// does is enforceable, so it is a failing row and not a note.
func TestAnUnrestrictedShellIsAFailingFinding(t *testing.T) {
	fakeHome(t, map[string]struct {
		body string
		mode os.FileMode
	}{".claude/settings.json": {`{"permissions":{"allow":["Bash","Read"]}}`, 0o600}})

	rows := agentRows(t, plugin.SurfaceCLI)
	shell, ok := rows["shell"]
	if !ok {
		t.Fatalf("unrestricted Bash produced no finding: %v", rows)
	}
	if shell[1] != findings.Fail {
		t.Errorf("graded %q, want fail: %s", shell[1], shell[2])
	}
}

// …and a shell somebody actually scoped is a decision, not a finding. Without
// this the check reports every configuration and stops meaning anything.
func TestAScopedShellIsNotAFinding(t *testing.T) {
	fakeHome(t, map[string]struct {
		body string
		mode os.FileMode
	}{".claude/settings.json": {`{"permissions":{"allow":["Bash(git status:*)","Read"]}}`, 0o600}})

	if _, found := agentRows(t, plugin.SurfaceCLI)["shell"]; found {
		t.Error("a scoped Bash rule was reported as unrestricted")
	}
}

// bypassPermissions is every gate below it turned off at once, so it outranks
// the individual rules and says so instead of them.
func TestBypassModeIsReportedInsteadOfTheRules(t *testing.T) {
	fakeHome(t, map[string]struct {
		body string
		mode os.FileMode
	}{".claude/settings.json": {`{"permissions":{"defaultMode":"bypassPermissions","allow":["Bash"]}}`, 0o600}})

	rows := agentRows(t, plugin.SurfaceCLI)
	mode, ok := rows["permission mode"]
	if !ok {
		t.Fatalf("bypassPermissions produced no finding: %v", rows)
	}
	if mode[1] != findings.Fail {
		t.Errorf("graded %q, want fail", mode[1])
	}
}

// A pinned package is a decision somebody made; a bare name or @latest is the
// registry deciding at launch. Reporting both is reporting neither.
func TestOnlyAnUnpinnedLaunchIsASupplyChainFinding(t *testing.T) {
	fakeHome(t, map[string]struct {
		body string
		mode os.FileMode
	}{".cursor/mcp.json": {configWithToken(), 0o600}})

	rows := agentRows(t, plugin.SurfaceCLI)
	if _, found := rows["pinned"]; found {
		t.Error("a version-pinned server was reported as unpinned")
	}
	if got := rows["github"]; got == nil {
		t.Error("an unpinned npx launch produced no finding")
	}
}

// A file anybody on the machine can read is a different weakness from a
// credential being in it, with a different fix, so it is its own row.
func TestFilePermissionsAreGraded(t *testing.T) {
	fakeHome(t, map[string]struct {
		body string
		mode os.FileMode
	}{".cursor/mcp.json": {`{"mcpServers":{}}`, 0o644}})

	var worldReadable bool
	for _, row := range agentRows(t, plugin.SurfaceCLI) {
		if strings.Contains(row[2], "world-readable") && row[1] == findings.Fail {
			worldReadable = true
		}
	}
	if !worldReadable {
		t.Error("a 0644 agent config was not reported as world-readable")
	}
}

// The row that says what rta actually bounds. It is informational and it is
// the most important one on the page: an agent with a shell can run the rta
// binary, grant itself, and call capabilities without the MCP record.
func TestTheBoundaryIsStatedOutLoud(t *testing.T) {
	fakeHome(t, map[string]struct {
		body string
		mode os.FileMode
	}{})
	row, ok := agentRows(t, plugin.SurfaceCLI)["rta itself"]
	if !ok {
		t.Fatal("nothing states what rta bounds and what it does not")
	}
	// Asserted on the *clipped* cell, which is what people read: this row's
	// whole job is to survive a 96-character table, and a first draft led with
	// the executable path and lost the sentence to it.
	for _, want := range []string{"run rta itself", "grant"} {
		if !strings.Contains(row[2], want) {
			t.Errorf("the boundary row loses %q to the clip: %s", want, row[2])
		}
	}
}

// **"Nothing to grade" is a claim about the machine, and a process that
// could not look is not entitled to make it.**
//
// os.Stat failing was treated exactly like a file that was never written,
// so a $HOME whose .claude directory this UID cannot traverse — an
// arbitrary-UID container with a mounted home, a directory a prior
// root-owned write left behind — produced `found == 0` and the audit's
// cheerful "no agent configuration found in the usual places". The one
// answer that means "you have nothing to worry about here", given for a
// machine nobody managed to examine.
func TestAConfigDirectoryThatCannotBeTraversedIsNotNothingToGrade(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("file modes do not deny the owner here")
	}
	home := fakeHome(t, map[string]struct {
		body string
		mode os.FileMode
	}{".claude/settings.json": {body: `{"mcpServers":{}}`, mode: 0o600}})
	blind := filepath.Join(home, ".claude")
	if err := os.Chmod(blind, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(blind, 0o755) })

	_, err := runClients(t.Context(), req(map[string]any{}), testCatalog)
	incomplete(t, err, "audit.clients.incomplete")
	rows := agentRows(t, plugin.SurfaceCLI)
	if _, quiet := rows["config"]; quiet {
		t.Error("a home this could not read was reported as a home with no agent configuration")
	}
	row, ok := rows["unreadable"]
	if !ok {
		t.Fatalf("nothing says the configuration could not be read: %v", rows)
	}
	// Both settings files under the blinded directory, counted and graded —
	// the compact table clips the paths themselves, which is what --detail
	// is for.
	line := strings.Join(row, " ")
	if !strings.Contains(line, "2 files could not be read") {
		t.Errorf("the row does not say what went unread: %v", row)
	}
	if !strings.Contains(line, findings.Warn) {
		t.Errorf("an ungraded configuration is not a warning: %v", row)
	}
}

// ~/.claude.json holds a server list per project, and two projects naming a
// server alike are two servers. Keyed by the name alone, one overwrote the
// other in map order: the file failed for a plaintext token on one run in ten
// and read "no issues found" on the other nine.
func TestTwoServersSharingANameAreBothGraded(t *testing.T) {
	body, _ := json.Marshal(map[string]any{"projects": map[string]any{
		"/work/a": map[string]any{"mcpServers": map[string]any{"github": map[string]any{
			"command": "github-mcp", "env": map[string]string{"GITHUB_TOKEN": tokenValue}}}},
		"/work/b": map[string]any{"mcpServers": map[string]any{"github": map[string]any{
			"command": "github-mcp", "env": map[string]string{}}}},
	}})
	fakeHome(t, map[string]struct {
		body string
		mode os.FileMode
	}{".claude.json": {string(body), 0o600}})
	for range 20 {
		v, err := runClients(t.Context(), req(map[string]any{}), testCatalog)
		if err != nil {
			t.Fatal(err)
		}
		var failed []string
		for _, row := range v.(view.Table).Rows {
			if strings.Contains(strings.Join(row, " "), "GITHUB_TOKEN") {
				failed = append(failed, row[0])
			}
		}
		if len(failed) != 1 || !strings.Contains(failed[0], "/work/a") {
			t.Fatalf("want one credential row naming the project that holds it, got %q", failed)
		}
	}
}

// A file that does not parse has servers that go ungraded, and a clean overall above that
// row was a claim about servers nobody read.
func TestAConfigThisCouldNotParseIsNamedInTheOverall(t *testing.T) {
	fakeHome(t, map[string]struct {
		body string
		mode os.FileMode
	}{".cursor/mcp.json": {"// servers\n{\"mcpServers\": {", 0o600}})
	rows := agentRowList(t)
	said := func(part string) bool {
		return slices.ContainsFunc(rows, func(row []string) bool { return strings.Contains(row[2], part) })
	}
	if !said("1 check could not run") || !said("servers and credentials were not graded") {
		t.Errorf("nothing says a file's servers went ungraded: %v", rows)
	}
}

// Somebody who writes the file by hand annotates it, and most of the clients take that:
// a comment is no reason to leave a token in it unsaid.
func TestAConfigWithCommentsIsGradedAsOneWithout(t *testing.T) {
	fakeHome(t, map[string]struct {
		body string
		mode os.FileMode
	}{".cursor/mcp.json": {"// servers\n{\"mcpServers\": {\n  /* mine */ \"svc\": {\"command\": \"svc\", \"env\": {\"API_TOKEN\": \"" + tokenValue +
		"\",}, // the old one\n  },\n}}", 0o600}})
	rows := agentRowList(t)
	if !slices.ContainsFunc(rows, func(row []string) bool {
		return row[0] == "svc" && row[1] == findings.Fail && strings.Contains(row[2], "API_TOKEN in its env block")
	}) {
		t.Errorf("no row for the token: %v", rows)
	}
}

// Where a server sits is spelled from the keys above it, and a place built
// level by level from its parent's copied every key above it again: a file
// nested thousands of levels, which encoding/json reads, cost gigabytes to
// walk. A place is spelled only for a server, from the nearest few keys.
func TestAServersPlaceCostsNothingForTheLevelsAboveIt(t *testing.T) {
	const depth = 5000
	key := strings.Repeat("k", 500)
	var b strings.Builder
	for range depth {
		b.WriteString(`{"` + key + `":`)
	}
	b.WriteString(`{"deep": {"command": "npx"}}`)
	b.WriteString(strings.Repeat("}", depth))
	var doc any
	if err := json.Unmarshal([]byte(b.String()), &doc); err != nil {
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	var servers []serverDecl
	collectServers(doc, aicli.Form{}, &servers)
	runtime.ReadMemStats(&after)
	if alloc := after.TotalAlloc - before.TotalAlloc; alloc > 64<<20 {
		t.Errorf("walking a %d-level file allocated %d MiB", depth, alloc>>20)
	}
	if len(servers) != 1 || !strings.HasPrefix(servers[0].at, "….") || len(servers[0].at) > 300 {
		t.Errorf("want the deep server, placed by its nearest keys, got %+v", servers)
	}
}

// A home with genuinely nothing in it still says so, so the quiet answer
// keeps meaning what it says.
func TestAnEmptyHomeStillReportsNothingToGrade(t *testing.T) {
	fakeHome(t, nil)
	rows := agentRows(t, plugin.SurfaceCLI)
	if _, ok := rows["config"]; !ok {
		t.Errorf("an empty home no longer reports that there is nothing to grade: %v", rows)
	}
	if _, ok := rows["unreadable"]; ok {
		t.Errorf("an empty home reported something unreadable: %v", rows)
	}
}

// **A finding is cut at the length a screen can scan, and only on a screen.**
// `-o json` is the one exact format and a CI gate reads it: the sentence that
// says an agent which can run commands can run rta itself ended in an ellipsis
// there, as it does for a person at a terminal.
func TestAFindingIsClippedOnAScreenAndWholeEverywhereElse(t *testing.T) {
	fakeHome(t, map[string]struct {
		body string
		mode os.FileMode
	}{".claude/settings.json": {`{"permissions":{"allow":["Bash","Read"]}}`, 0o600}})

	detailOf := func(detail bool) string {
		t.Helper()
		v, err := runClients(t.Context(), req(map[string]any{"detail": detail}).WithSurface(plugin.SurfaceCLI), testCatalog)
		if err != nil {
			t.Fatal(err)
		}
		tables := []view.Table{}
		switch v := v.(type) {
		case view.Table:
			tables = append(tables, v)
		case view.Sections:
			for _, s := range v.Items {
				if tbl, ok := s.View.(view.Table); ok {
					tables = append(tables, tbl)
				}
			}
		}
		for _, tbl := range tables {
			for _, row := range tbl.Rows {
				if row[0] == "rta itself" {
					return row[2]
				}
			}
		}
		t.Fatalf("no rta itself finding in %v", v)
		return ""
	}

	func() {
		defer compact.Pretend(true)()
		if got := detailOf(false); !strings.HasSuffix(got, "…") || len([]rune(got)) != 96 {
			t.Errorf("at a terminal the compact table is not one scannable line: %d characters", len([]rune(got)))
		}
		if got := detailOf(true); len([]rune(got)) > 240 {
			t.Errorf("at a terminal the page is not a paragraph: %d characters", len([]rune(got)))
		}
	}()
	defer compact.Pretend(false)()
	for _, detail := range []bool{false, true} {
		// Whole ends in the closing parenthesis of the path the sentence names, the part
		// a clip takes first.
		if got := detailOf(detail); strings.Contains(got, "…") || !strings.HasSuffix(got, ")") {
			t.Errorf("detail=%v off a screen: the finding is cut (%d characters): %q", detail, len([]rune(got)), got)
		}
	}
}

// **A shell is a shell however the rule is spelled.** Only the bare `Bash` was
// graded; rewriting the flagged entry as `Bash(*)` turned the row green, and
// `Bash(sh:*)` or `Bash(python3:*)` gave the agent the same shell with no row at
// all. The argument-less spellings are the bare rule, and an interpreter with
// anything after it is a way to run any command.
func TestEverySpellingOfAnUnrestrictedShellIsGradedAsOne(t *testing.T) {
	for _, rule := range []string{
		"Bash", "bash", " Bash ", "Bash(*)", "Bash(:*)", "Bash(**)", "Bash( * )", "Bash(*:*)",
		"Bash(sh:*)", "Bash(bash:*)", "Bash(zsh:*)", "Bash(python:*)", "Bash(python3:*)", "Bash(python3.12:*)",
		"Bash(node:*)", "Bash(env:*)", "Bash(xargs:*)", "Bash(npx:*)", "Bash(sh -c:*)", "Bash(bash -lc *)",
		"Bash(python3 -c:*)", "Bash(node -e *)", "Bash(sh *)",
		"Bash(command:*)", "Bash(eval *)", "Bash(sudo:*)", "Bash(perl -e:*)", "Bash(ruby:*)", "Bash(bun *)", "Bash(uvx:*)",
		"Bash(/bin/sh:*)", "Bash(/usr/bin/env:*)", "Bash(env bash:*)", "Bash(env -i sh -c:*)", "Bash(env FOO=1:*)",
		"Bash(/usr/bin/env FOO=1 python3 *)",
	} {
		t.Run(rule, func(t *testing.T) {
			fakeHome(t, map[string]struct {
				body string
				mode os.FileMode
			}{".claude/settings.json": {`{"permissions":{"allow":["Read",` + strconv.Quote(rule) + `]}}`, 0o600}})

			shell, ok := agentRows(t, plugin.SurfaceCLI)["shell"]
			if !ok {
				t.Fatalf("%q produced no shell finding", rule)
			}
			if shell[1] != findings.Fail {
				t.Errorf("%q graded %q, want fail: %s", rule, shell[1], shell[2])
			}
			if !strings.Contains(shell[2], strings.TrimSpace(rule)) {
				t.Errorf("the finding does not name the rule it is about: %s", shell[2])
			}
		})
	}
}

// And a rule that is a decision about some commands is not a finding: a
// specific interpreter invocation, a tool that is not a shell, a prefix that
// merely begins like one.
func TestARuleThatNamesTheCommandsItAllowsIsNotAShell(t *testing.T) {
	for _, rule := range []string{
		"Bash(git status:*)", "Bash(go test:*)", "Bash(npm run test:*)", "Bash(ls)", "Bash(sh)",
		"Bash(sudo systemctl status:*)", "Bash(bun test:*)", "Bash(time make:*)", "Bash(perldoc:*)", "Bash(pythonic:*)",
		"Bash(python3 script.py)", "Bash(python3 -m pytest:*)", "Bash(npx prettier:*)", "Bash(xargs grep:*)",
		"Bash(env FOO=bar git:*)", "Bash(env FOO=1 python3 -m pytest:*)", "Bash(/usr/bin/git:*)", "Bash(./sh/run:*)",
		"Bash(shred:*)", "Bash(bashful:*)", "Bash(pythonista:*)", "Bash(nodemon:*)",
		"Read", "Read(*)", "WebFetch(*)", "Edit(**)", "Bashful", "Bash(rta grant:*)",
	} {
		t.Run(rule, func(t *testing.T) {
			fakeHome(t, map[string]struct {
				body string
				mode os.FileMode
			}{".claude/settings.json": {`{"permissions":{"allow":[` + strconv.Quote(rule) + `]}}`, 0o600}})

			if shell, found := agentRows(t, plugin.SurfaceCLI)["shell"]; found {
				t.Errorf("%q was graded as an unrestricted shell: %v", rule, shell)
			}
		})
	}
}

// The fix names the entry it is about, whichever spelling it was.
func TestTheFixForAShellNamesTheEntryItReplaces(t *testing.T) {
	fakeHome(t, map[string]struct {
		body string
		mode os.FileMode
	}{".claude/settings.json": {`{"permissions":{"allow":["Bash(python3:*)"]}}`, 0o600}})
	v, err := runClients(t.Context(), req(map[string]any{"fix": true}).WithSurface(plugin.SurfaceCLI), testCatalog)
	if err != nil {
		t.Fatal(err)
	}
	if body := fmt.Sprintf("%+v", v); !strings.Contains(body, `\"Bash(python3:*)\"`) && !strings.Contains(body, "Bash(python3:*)") {
		t.Errorf("the fix does not name the entry to replace:\n%s", body)
	}
}
