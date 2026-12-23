package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/internal/paths"
)

// openCode is a machine with OpenCode on it, whose command does body, and the
// directory of its configuration.
func openCode(t *testing.T, body string) (a adding, dir string) {
	t.Helper()
	a = addingTo(t, "opencode", body)
	return a, a.c.HomeIn(machine(a.home))
}

// inMCP is s as OpenCode's file has it under name, in the place its version 1 kept
// servers with older.
func inMCP(t *testing.T, name string, s aicli.Server, older bool) string {
	t.Helper()
	c := theClient(t, "opencode")
	block := c.MCP.Block(name, s)
	if older {
		m := *c.MCP
		m.Key = m.OlderKey
		block = m.Block(name, s)
	}
	return block
}

func ownAs(t *testing.T, name string) aicli.Server {
	t.Helper()
	self, err := paths.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return aicli.Server{Command: self, Args: serveArgs(name, serveOptions{consent: true})}
}

// Its command writes in the first of its files that is there, and OpenCode goes by the
// last that has the server. What the command would write is then started by nobody, and
// the answer would say it was registered.
func TestAnEntryThatGoesBeforeWhatOpenCodeWritesStopsTheInstall(t *testing.T) {
	for _, tc := range []struct {
		what  string
		there []string // the files that are there, the entry in the last
		code  string
	}{
		{"in the one it writes", []string{"opencode.json"}, ""},
		{"in the one it writes, the other name", []string{"opencode.jsonc"}, ""},
		{"in the one after it", []string{"opencode.json", "opencode.jsonc"}, "core.mcp.install.shadowed"},
		{"in one a variable names", []string{"named.json"}, "core.mcp.install.shadowed"},
	} {
		t.Run(tc.what, func(t *testing.T) {
			a, dir := openCode(t, "exit 0")
			last := filepath.Join(dir, tc.there[len(tc.there)-1])
			for _, name := range tc.there {
				writeAt(t, filepath.Join(dir, name), "{}")
			}
			if filepath.Base(last) == "named.json" {
				t.Setenv("OPENCODE_CONFIG", last)
			}
			writeAt(t, last, "// mine\n"+inMCP(t, "rta", ownAs(t, "opencode"), false))
			if out, errOut, err := hookRun(t, "mcp", "install", "opencode", "-o", "json"); err != nil || answerPairs(t, out)["already registered"] == "" {
				t.Errorf("registered as asked, and answered %s%s: %v", out, errOut, err)
			}
			writeAt(t, last, inMCP(t, "rta", ownAs(t, "old"), false))
			out, errOut, err := hookRun(t, "mcp", "install", "opencode", "-o", "json")
			if tc.code == "" {
				if err != nil || answerPairs(t, out)["updated"] == "" || len(a.calls()) != 1 {
					t.Errorf("answered %s%s (%v), ran %q", out, errOut, err, a.calls())
				}
				return
			}
			if ve := refusedWith(t, err, tc.code); !strings.Contains(ve.Message, filepath.Base(last)) || !strings.Contains(ve.Hint, filepath.Base(last)) {
				t.Errorf("does not name the file: %+v", ve)
			}
			writeAt(t, last, inMCP(t, "svc", aicli.Server{Command: "tool"}, false))
			_, _, err = a.add(t, "--yes", "--secret", "api-token", "--", "tool")
			refusedWith(t, err, "core.mcp.add.shadowed")
			if len(a.calls()) != 0 {
				t.Errorf("ran %q", a.calls())
			}
		})
	}
}

// One where version 1 kept it is read, and stays where it is when another is written:
// the person is told, and what it holds is not said to be gone.
func TestAnEntryOfAnOlderOpenCodeIsReadAndSaidToStay(t *testing.T) {
	a, dir := openCode(t, "exit 0")
	path := filepath.Join(dir, "opencode.json")
	writeAt(t, path, inMCP(t, "rta", ownAs(t, "opencode"), true))
	if out, errOut, err := hookRun(t, "mcp", "install", "opencode", "-o", "json"); err != nil || answerPairs(t, out)["already registered"] == "" {
		t.Errorf("answered %s%s: %v", out, errOut, err)
	}
	writeAt(t, path, inMCP(t, "rta", ownAs(t, "old"), true))
	out, errOut, err := hookRun(t, "mcp", "install", "opencode", "-o", "json")
	if err != nil {
		t.Fatal(errOut)
	}
	if pairs := answerPairs(t, out); pairs["updated"] == "" || !strings.Contains(pairs["left there"], "under `mcp` in ") || !strings.Contains(pairs["left there"], "opencode.json") {
		t.Errorf("answered %v", pairs)
	}
	writeAt(t, path, inMCP(t, "svc", aicli.Server{Command: "tool", Env: []string{"MODE=x"}}, true))
	pairs, all, err := a.add(t, "--yes", "--secret", "api-token", "--", "tool")
	if err != nil {
		t.Fatal(all)
	}
	if pairs["replaced"] != "tool" || pairs["left there"] == "" || pairs["lost"] != "" {
		t.Errorf("answered %v", pairs)
	}
	if len(a.calls()) != 2 {
		t.Errorf("ran %q", a.calls())
	}
}

// It is turned off by one setting where OpenCode keeps it today, and by another where
// version 1 did.
func TestTheInstallSaysWhichRegistrationIsTurnedOff(t *testing.T) {
	_, dir := openCode(t, "exit 0")
	for _, tc := range []struct {
		setting string
		older   bool
		off     bool
	}{
		{`"disabled": true, `, false, true}, {`"enabled": false, `, false, false},
		{`"disabled": true, `, true, false}, {`"enabled": false, `, true, true},
	} {
		own := inMCP(t, "rta", ownAs(t, "opencode"), tc.older)
		writeAt(t, filepath.Join(dir, "opencode.json"), strings.Replace(own, `"type"`, tc.setting+`"type"`, 1))
		out, errOut, err := hookRun(t, "mcp", "install", "opencode", "-o", "json")
		if err != nil {
			t.Fatal(errOut)
		}
		if next := answerPairs(t, out)["next"]; strings.HasPrefix(next, "turn it on in OpenCode") != tc.off {
			t.Errorf("with %solder %v, next is %q", tc.setting, tc.older, next)
		}
	}
}

// Version 1 has the same command name, and refuses the flag it does not know: what a
// person gets is the block, and which OpenCode it is for.
func TestAnOpenCodeThatRefusesTheCommandGetsTheBlock(t *testing.T) {
	a, _ := openCode(t, "echo Unknown argument: global >&2; exit 1")
	out, errOut, err := hookRun(t, "mcp", "install", "opencode", "-o", "json")
	if err != nil {
		t.Fatal(errOut)
	}
	pairs := answerPairs(t, out)
	if pairs["block"] == "" || !strings.Contains(pairs["note"], "`opencode --version`") || !strings.Contains(errOut, "Unknown argument") {
		t.Errorf("answered %v, said %s", pairs, errOut)
	}
	if got := a.calls(); len(got) != 1 || !strings.HasPrefix(got[0], "mcp add rta --global -- ") {
		t.Errorf("ran %q", got)
	}
}

// OpenCode asks no command for a header and reads a variable in one, so that is what
// its file gets, and the entry is handed to OpenCode itself. It is not exposed for
// that: whoever starts OpenCode with it is at a terminal.
func TestARemoteServerOfOpenCodesNamesTheVariableInItsHeader(t *testing.T) {
	a, dir := openCode(t, "exit 0")
	args := []string{"--url", "https://x.example/mcp", "--header", "Authorization: Bearer {locked}", "--header", "X-Db: {db/password}"}
	pairs, all, err := a.add(t, args...)
	if err != nil {
		t.Fatal(all)
	}
	const ran = "mcp add svc --global --url https://x.example/mcp --header Authorization=Bearer {env:LOCKED} --header X-Db={env:DB_PASSWORD}"
	if got := a.calls(); !slices.Equal(got, []string{ran}) {
		t.Errorf("ran %q, want %q", got, ran)
	}
	const line = "`rta kv exec locked db/password -- opencode service restart`"
	if pairs["registered"] == "" || !strings.HasPrefix(pairs["next"], line) || !strings.Contains(pairs["next"], "is an empty value") {
		t.Errorf("answered %v", pairs)
	}
	if strings.Contains(all, "expose") || strings.Contains(all, "s3cr3t") {
		t.Errorf("says more of the store than it has to: %s", all)
	}

	there := aicli.Server{URL: "https://x.example/mcp", Sent: []string{"Authorization: Bearer {env:LOCKED}", "X-Db: {env:DB_PASSWORD}"}}
	path := filepath.Join(dir, "opencode.json")
	writeAt(t, path, inMCP(t, "svc", there, false))
	if pairs, all, err := a.add(t, args...); err != nil || pairs["already registered"] == "" {
		t.Errorf("once more: %s", all)
	}
	token := "ghp_" + strings.Repeat("aB3d", 9)
	there.Sent = []string{"Authorization: Bearer " + token, "X-Team: a"}
	writeAt(t, path, inMCP(t, "svc", there, false))
	pairs, all, err = a.add(t, append(args, "--dry-run")...)
	if err != nil {
		t.Fatal(all)
	}
	if lose := pairs["would lose"]; !strings.Contains(lose, "the header X-Team") || !strings.Contains(lose, "the value it has for the header Authorization") || strings.Contains(all, token) {
		t.Errorf("answered %s", all)
	}
	if len(a.calls()) != 1 {
		t.Errorf("ran %q", a.calls())
	}

	t.Setenv("PATH", t.TempDir())
	if pairs, all, err := a.add(t, args...); err != nil || !strings.Contains(pairs["block"], `"Authorization": "Bearer {env:LOCKED}"`) || !strings.Contains(pairs["next"], line) {
		t.Errorf("with no command of its own: %s", all)
	}
}

// There is no command that takes a server out again, so a person does, of the file that
// OpenCode's command found there.
func TestUndoingAnOpenCodeRegistrationNamesTheFileItIsIn(t *testing.T) {
	for _, file := range []string{"opencode.json", "opencode.jsonc"} {
		a, dir := openCode(t, "exit 0")
		writeAt(t, filepath.Join(dir, file), "{}")
		pairs, all, err := a.add(t, "--secret", "api-token", "--", "tool")
		if err != nil {
			t.Fatal(all)
		}
		if want := "take it out of " + filepath.Join(dir, file) + " by hand; "; !strings.HasPrefix(pairs["undo"], want) {
			t.Errorf("undo = %q, want %q", pairs["undo"], want)
		}
	}
}

// Two entries that one variable is named for would both be the one that is handed over
// last.
func TestTwoEntriesOfOneVariableAreNotPutInHeaders(t *testing.T) {
	a, _ := openCode(t, "exit 0")
	_, _, err := a.add(t, "--url", "https://x.example/mcp", "--header", "A: {api-token}", "--header", "B: {api_token}")
	if ve := refusedWith(t, err, CodeUsage); !strings.Contains(ve.Message, "are both API_TOKEN") {
		t.Errorf("%+v", ve)
	}
	if len(a.calls()) != 0 {
		t.Errorf("ran %q", a.calls())
	}
}

// What its command would refuse, repeating the value, is not handed to it.
func TestAnEmptyVariableIsNotHandedToOpenCode(t *testing.T) {
	a, _ := openCode(t, "exit 0")
	pairs, all, err := a.add(t, "--secret", "api-token", "--env", "EMPTY=", "--", "tool")
	if err != nil || pairs["block"] == "" || pairs["why"] == "" || len(a.calls()) != 0 {
		t.Errorf("%s, ran %q", all, a.calls())
	}
}

// Where a person's files are is said by three variables, and the doctor and the install
// go by them.
func TestOpenCodesRegistrationIsReadWhereItsVariablesPutIt(t *testing.T) {
	c := theClient(t, "opencode")
	home, _ := hookMachine(t)
	wd, place := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	block := inMCP(t, "rta", ownAs(t, "opencode"), false)
	for name, file := range map[string]string{
		"XDG_CONFIG_HOME":     filepath.Join(place, "opencode", "opencode.jsonc"),
		"OPENCODE_CONFIG_DIR": filepath.Join(place, "opencode.json"),
		"OPENCODE_CONFIG":     filepath.Join(place, "mine"),
	} {
		t.Run(name, func(t *testing.T) {
			if registeredWith(c, home, wd) {
				t.Fatal("registered with none of its files there")
			}
			writeAt(t, file, block)
			t.Cleanup(func() { os.Remove(file) })
			if registeredWith(c, home, wd) {
				t.Fatalf("%s is read with %s not set", file, name)
			}
			t.Setenv(name, place)
			if name == "OPENCODE_CONFIG" {
				t.Setenv(name, file)
			}
			if !registeredWith(c, home, wd) {
				t.Errorf("%s is not read", file)
			}
		})
	}
}
