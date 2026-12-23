package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// adding is a machine with one client on it, whose command does body and logs what it
// is run with, and a store that has api-token and db/password exposed and `locked` not.
type adding struct {
	c        *aicli.Client
	home, wd string
	calls    func() []string
}

func addingTo(t *testing.T, client, body string) adding {
	t.Helper()
	c, ok := findClient(client)
	if !ok {
		t.Fatalf("no client %s", client)
	}
	home, _, wd := machineOf(t, c)
	a := adding{c: c, home: home, wd: wd, calls: func() []string { return nil }}
	if c.Bin != "" {
		a.calls = loggingClient(t, c.Bin, body)
		t.Setenv("HOME", home)
	}
	t.Setenv("RTA_DATA_DIR", filepath.Join(home, ".local", "share", "rta"))
	t.Setenv("RTA_CONFIG", filepath.Join(home, ".config", "rta", "config.yaml"))
	t.Chdir(wd)
	path := os.Getenv("PATH")
	tool := toolOnPath(t)
	t.Setenv("PATH", filepath.Dir(tool)+string(os.PathListSeparator)+path)
	keep(t, map[string]string{"api-token": "tok-1", "db/password": "s3cr3t"})
	return a
}

// add runs `rta mcp add` with args, its answer as pairs.
func (a adding) add(t *testing.T, args ...string) (pairs map[string]string, all string, err error) {
	t.Helper()
	out, errOut, err := hookRun(t, append([]string{"mcp", "add", a.c.Name, "svc", "-o", "json"}, args...)...)
	if err != nil {
		return nil, out + errOut + err.Error(), err
	}
	return answerPairs(t, out), out + errOut, nil
}

// has gives the client's file s under the name svc: its own file, or for one with
// scopes what it keeps for this directory.
func (a adding) has(t *testing.T, s aicli.Server, more ...string) string {
	t.Helper()
	block := a.c.MCP.Block("svc", s)
	path := serversOf(a.c, a.home, a.wd)
	if a.c.MCP.TOML {
		block += strings.Join(more, "\n")
	} else {
		var doc map[string]map[string]map[string]any
		if err := json.Unmarshal([]byte(block), &doc); err != nil {
			t.Fatal(err)
		}
		for _, line := range more {
			key, value, _ := strings.Cut(line, " = ")
			doc[a.c.MCP.Key]["svc"][key] = json.RawMessage(value)
		}
		var whole any = doc
		if a.c.MCP.ByScope {
			whole = map[string]any{"projects": map[string]any{a.wd: doc}}
		}
		data, err := json.Marshal(whole)
		if err != nil {
			t.Fatal(err)
		}
		block = string(data)
	}
	writeAt(t, path, block)
	return path
}

func handing(t *testing.T, words string, command ...string) aicli.Server {
	t.Helper()
	self, err := paths.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return aicli.Server{Command: self, Args: slices.Concat([]string{"kv", "exec"}, strings.Fields(words), []string{"--"}, command)}
}

// What a client is given is a line that works: the one it runs hands the server the
// entry, and neither the client nor the answer sees the value.
func TestAServerIsRegisteredWithTheEntryItReads(t *testing.T) {
	for _, c := range mcpClients() {
		if c.MCP.Add == nil {
			continue
		}
		t.Run(c.Name, func(t *testing.T) {
			a := addingTo(t, c.Name, "exit 0")
			args := []string{"--secret", "API_TOKEN=api-token", "--secret", "db/password", "--", "tool", "-s", "a b"}
			pairs, all, err := a.add(t, args...)
			if err != nil {
				t.Fatal(all)
			}
			want := handing(t, "API_TOKEN=api-token db/password", "tool", "-s", "a b")
			if got := a.calls(); !slices.Equal(got, []string{strings.Join(c.MCP.Add(scopeOf(c, false), "svc", want), " ")}) {
				t.Errorf("%s was run as %q", c.Bin, got)
			}
			if pairs["registered"] != c.Label || pairs["server"] != "svc" || pairs["starts"] != "tool -s 'a b'" ||
				pairs["with"] != "API_TOKEN from api-token and DB_PASSWORD from db/password" {
				t.Errorf("answered %v", pairs)
			}
			if !strings.Contains(pairs["undo"], takeOut(c, "svc", scopeOf(c, false))) || !strings.HasSuffix(pairs["undo"], "`rta kv unexpose api-token db/password` locks them again, unless something else reads one of them") {
				t.Errorf("undo = %q", pairs["undo"])
			}
			if strings.Contains(all+strings.Join(a.calls(), " "), "tok-1") {
				t.Error("the value was shown or handed to the client's command")
			}
			var next *program
			if _, _, err := line(t, want.Args...); !errors.As(err, &next) || !slices.Contains(next.env, "API_TOKEN=tok-1") || !slices.Contains(next.env, "DB_PASSWORD=s3cr3t") {
				t.Errorf("the line it registers hands over nothing: %v", err)
			}

			a.has(t, want)
			if pairs, all, err := a.add(t, args...); err != nil || pairs["already registered"] != c.Label || len(a.calls()) != 1 {
				t.Errorf("once more: %v, %s, ran %v", pairs, all, a.calls())
			}
		})
	}
}

func TestARemoteServerIsCalledWithTheEntryInAHeader(t *testing.T) {
	args := []string{"--url", "https://x.example/mcp", "--header", "Authorization:Bearer {api-token}", "--header", "X-Db: {db/password}"}
	self, _ := paths.Executable()
	want := aicli.Server{URL: "https://x.example/mcp",
		Headers: plugin.ShellWord(self) + " kv headers 'Authorization: Bearer {api-token}' 'X-Db: {db/password}'"}

	a := addingTo(t, "claude", "exit 0")
	pairs, all, err := a.add(t, append(args, "--global")...)
	if err != nil {
		t.Fatal(all)
	}
	if got := a.calls(); !slices.Equal(got, []string{strings.Join(a.c.MCP.Add(aicli.ScopeUser, "svc", want), " ")}) {
		t.Errorf("claude was run as %q", got)
	}
	if pairs["calls"] != want.URL || pairs["with"] != "the header Authorization from api-token and the header X-Db from db/password" {
		t.Errorf("answered %v", pairs)
	}

	a = addingTo(t, "codex", "exit 0")
	if pairs, all, err = a.add(t, args...); err != nil {
		t.Fatal(all)
	}
	if pairs["block"] != strings.TrimSpace(a.c.MCP.Block("svc", want)) || pairs["why"] == "" || len(a.calls()) != 0 {
		t.Errorf("codex, whose command has no place for one: %v, ran %v", pairs, a.calls())
	}

	for client, hint := range map[string]string{
		"gemini":      "`rta kv exec api-token db/password -- gemini`, and write ${API_TOKEN} and ${DB_PASSWORD} in the headers",
		"vscode":      "`rta kv exec api-token db/password -- code`, and write ${env:API_TOKEN} and ${env:DB_PASSWORD} in the headers",
		"antigravity": "--secret VARIABLE=KEY",
		"cursor":      "--secret VARIABLE=KEY",
	} {
		a := addingTo(t, client, "exit 0")
		_, _, err := a.add(t, args...)
		if ve := refusedWith(t, err, "core.mcp.add.header"); !strings.Contains(ve.Hint, hint) || len(a.calls()) != 0 {
			t.Errorf("%s: hint %q, ran %v", client, ve.Hint, a.calls())
		}
	}
}

// A line that is wrong is refused before anything runs, and one with a secret in it
// without the secret being said again.
func TestAServerThatCannotBeRegisteredIsRefused(t *testing.T) {
	a := addingTo(t, "claude", "exit 0")
	token := "ghp_" + strings.Repeat("aB3d", 9)
	const header = "Authorization: Bearer {api-token}"
	for name, tc := range map[string]struct {
		args        []string
		code, about string
	}{
		"no server":                      {[]string{"--secret", "api-token"}, CodeUsage, "missing the server"},
		"nothing from the store":         {[]string{"--", "tool"}, CodeUsage, "no entry of the store"},
		"a command and an address":       {[]string{"--url", "https://x", "--header", header, "--", "tool"}, CodeUsage, "--url"},
		"a header and no address":        {[]string{"--header", header, "--", "tool"}, CodeUsage, "--url gives none"},
		"a secret for an address":        {[]string{"--url", "https://x", "--header", header, "--secret", "api-token"}, CodeUsage, "no environment"},
		"an address and no header":       {[]string{"--url", "https://x"}, CodeUsage, "no --header"},
		"no address at all":              {[]string{"--url", "x.example/mcp", "--header", header}, CodeUsage, "address"},
		"an address of nowhere":          {[]string{"--url", "https:///mcp", "--header", header}, CodeUsage, "address"},
		"another scheme":                 {[]string{"--url", "ftp://x.example/mcp", "--header", header}, CodeUsage, "address"},
		"a header with no entry":         {[]string{"--url", "https://x", "--header", "A: b"}, CodeUsage, "no entry"},
		"plain http":                     {[]string{"--url", "http://x.example", "--header", header}, "core.mcp.add.unsafe", "plain http"},
		"no variable":                    {[]string{"--secret", "A-B=api-token", "--", "tool"}, CodeUsage, "KEY or VARIABLE=KEY"},
		"a variable twice":               {[]string{"--secret", "A=api-token", "--secret", "A=db/password", "--", "tool"}, CodeUsage, "A is given twice"},
		"twice, once by its key":         {[]string{"--secret", "api-token", "--env", "API_TOKEN=x", "--", "tool"}, CodeUsage, "API_TOKEN is given twice"},
		"a variable with no value":       {[]string{"--secret", "api-token", "--env", "MODE", "--", "tool"}, CodeUsage, "NAME=value"},
		"no such command":                {[]string{"--secret", "api-token", "--", "nowhere"}, "core.mcp.add.command", "nowhere"},
		"a token for a name":             {[]string{"--secret", token, "--", "tool"}, "kv.exec.name", ""},
		"a token for a variable's name":  {[]string{"--secret", "T=" + token, "--", "tool"}, "kv.exec.name", ""},
		"one after what is no variable":  {[]string{"--secret", "A-B=" + token, "--", "tool"}, "kv.exec.name", ""},
		"one in the braces":              {[]string{"--url", "https://x", "--header", "A: {" + token + "}"}, "kv.exec.name", ""},
		"one beside them":                {[]string{"--url", "https://x", "--header", "A: {api-token} " + token}, "core.mcp.add.unsafe", "a token"},
		"one in the address":             {[]string{"--url", "https://x.example/mcp?api_key=" + token, "--header", header}, "core.mcp.add.unsafe", "in its url"},
		"one in a variable":              {[]string{"--secret", "api-token", "--env", "OTHER=" + token, "--", "tool"}, "core.mcp.add.unsafe", "OTHER"},
		"one in place of a variable":     {[]string{"--secret", "api-token", "--env", token, "--", "tool"}, CodeUsage, "NAME=value"},
		"one in the arguments":           {[]string{"--secret", "api-token", "--", "tool", "--key", token}, "core.mcp.add.unsafe", "arguments"},
		"one for a header with no colon": {[]string{"--url", "https://x", "--header", "Authorization Bearer " + token}, CodeUsage, "a name and a colon"},
		"one for a header's name":        {[]string{"--url", "https://x", "--header", token + ": {api-token}"}, CodeUsage, "a name and a colon"},
		"one in the address's path":      {[]string{"--url", "https://x.example/" + token + "/mcp", "--header", header}, "core.mcp.add.unsafe", "in its url"},
		"one before its host":            {[]string{"--url", "https://" + token + "@x.example/mcp", "--header", header}, "core.mcp.add.unsafe", "in its url"},
		"one for a command":              {[]string{"--secret", "api-token", "--", token}, "core.mcp.add.command", "a value stands"},
		"one for a command's path":       {[]string{"--secret", "api-token", "--", "./" + token}, "core.mcp.add.command", "a value stands"},
		"one for a variable, set":        {[]string{"--secret", "api-token", "--env", token + "=x", "--", "tool"}, CodeUsage, "NAME=value"},
		"what opens the store":           {[]string{"--secret", "api-token", "--env", "RTA_KV_PASSPHRASE=hunter2", "--", "tool"}, "core.mcp.add.unsafe", "RTA_KV_PASSPHRASE"},
	} {
		_, all, err := a.add(t, tc.args...)
		if ve := refusedWith(t, err, tc.code); !strings.Contains(ve.Message, tc.about) {
			t.Errorf("%s: %+v", name, ve)
		}
		if strings.Contains(all, token) || strings.Contains(all, "hunter2") {
			t.Errorf("%s: the value is said again: %s", name, all)
		}
	}
	for name, args := range map[string][]string{
		"no client": {}, "no name": {"claude"}, "a command with no --": {"claude", "svc", "tool", "--secret", "api-token"},
		"a client that is a typo": {"clade", "svc", "--secret", "api-token", "--", "tool"},
		"rta's own name":          {"claude", "rta", "--secret", "api-token", "--", "tool"},
		"a name with a space":     {"claude", "a b", "--secret", "api-token", "--", "tool"},
		"a name that is a flag":   {"--secret", "api-token", "--", "claude", "-x"},
		"a _ for Gemini CLI":      {"gemini", "a_b", "--secret", "api-token", "--", "tool"},
	} {
		if _, _, err := hookRun(t, append([]string{"mcp", "add"}, args...)...); err == nil {
			t.Errorf("%s was accepted", name)
		} else {
			refusedWith(t, err, CodeUsage)
		}
	}
	for name, args := range map[string][]string{"a client": {token, "svc"}, "a server": {"claude", token}} {
		_, _, err := hookRun(t, append([]string{"mcp", "add", "--secret", "api-token"}, append(args, "--", "tool")...)...)
		if ve := refusedWith(t, err, CodeUsage); strings.Contains(ve.Message+ve.Hint, token) || !strings.Contains(ve.Message, "a value stands") {
			t.Errorf("a token for the name of %s: %+v", name, ve)
		}
	}
	if got := a.calls(); len(got) != 0 {
		t.Errorf("claude was run: %v", got)
	}
}

// An entry is opened to programs by somebody at a terminal and by nothing else: --yes
// is a flag a program can write.
func TestAnEntryIsExposedOnlyWithSomebodyThere(t *testing.T) {
	args := []string{"--secret", "LOCKED=locked", "--", "tool"}
	exposed := func(t *testing.T) bool {
		t.Helper()
		_, _, err := line(t, "kv", "exec", "locked", "--", "tool")
		var next *program
		return errors.As(err, &next)
	}

	t.Run("nobody there", func(t *testing.T) {
		a := addingTo(t, "claude", "exit 0")
		// Even where nothing would be asked for.
		t.Setenv("RTA_KV_PASSPHRASE", "correct horse battery staple")
		_, _, err := a.add(t, append([]string{"--yes"}, args...)...)
		if ve := refusedWith(t, err, "core.mcp.add.notexposed"); !strings.Contains(ve.Hint, "`rta kv expose locked`") {
			t.Errorf("hint = %q", ve.Hint)
		}
		if exposed(t) || len(a.calls()) != 0 {
			t.Errorf("exposed %v, ran %v", exposed(t), a.calls())
		}
		pairs, all, err := a.add(t, append([]string{"--dry-run"}, args...)...)
		if err != nil || pairs["would register"] == "" || !strings.Contains(pairs["first"], "`rta kv expose locked`") {
			t.Errorf("a dry run: %v %s", pairs, all)
		}
	})
	t.Run("who says no", func(t *testing.T) {
		a := addingTo(t, "claude", "exit 0")
		t.Setenv("RTA_KV_PASSPHRASE", "correct horse battery staple")
		asked := askedOf(t, "n", nil)
		_, all, err := a.add(t, args...)
		refusedWith(t, err, CodeConfirmRequired)
		if len(*asked) != 1 || !strings.Contains(all, "would expose") {
			t.Errorf("asked %v: %s", *asked, all)
		}
		if exposed(t) || len(a.calls()) != 0 {
			t.Errorf("exposed %v, ran %v", exposed(t), a.calls())
		}
	})
	t.Run("who says yes", func(t *testing.T) {
		for _, flags := range [][]string{nil, {"--yes"}} {
			a := addingTo(t, "claude", "exit 0")
			t.Setenv("RTA_KV_PASSPHRASE", "correct horse battery staple")
			asked := askedOf(t, "y", nil)
			pairs, all, err := a.add(t, append(slices.Clone(flags), args...)...)
			if err != nil || pairs["registered"] == "" || !strings.HasPrefix(pairs["exposed"], "locked") || len(*asked) != 1-len(flags) ||
				!strings.HasSuffix(pairs["undo"], "`rta kv unexpose locked` locks it again") {
				t.Errorf("asked %v: %s", *asked, all)
			}
			if !exposed(t) || len(a.calls()) != 1 {
				t.Errorf("exposed %v, ran %v", exposed(t), a.calls())
			}
		}
	})
	t.Run("a key the store does not have", func(t *testing.T) {
		a := addingTo(t, "claude", "exit 0")
		t.Setenv("RTA_KV_PASSPHRASE", "correct horse battery staple")
		askedOf(t, "y", nil)
		_, _, err := a.add(t, "--secret", "lockd", "--", "tool")
		refusedWith(t, err, "kv.notfound")
		if len(a.calls()) != 0 {
			t.Errorf("ran %v", a.calls())
		}
	})
	t.Run("and the client refuses", func(t *testing.T) {
		a := addingTo(t, "claude", `echo "svc already exists"; exit 1`)
		t.Setenv("RTA_KV_PASSPHRASE", "correct horse battery staple")
		askedOf(t, "y", nil)
		_, _, err := a.add(t, args...)
		if ve := refusedWith(t, err, "core.mcp.add.exists"); !strings.Contains(ve.Hint, "`rta kv unexpose locked`") {
			t.Errorf("the entry is left exposed and nothing says so: %q", ve.Hint)
		}
	})
	t.Run("no store at all", func(t *testing.T) {
		a := addingTo(t, "claude", "exit 0")
		t.Setenv("RTA_DATA_DIR", t.TempDir())
		_, _, err := a.add(t, args...)
		if ve := refusedWith(t, err, "kv.notfound"); !strings.Contains(ve.Hint, "`rta kv set locked --expose`") {
			t.Errorf("hint = %q", ve.Hint)
		}
	})
}

// What a client has under the name is replaced, and what would be gone with it is
// said and asked about first.
func TestAServerOfTheNameIsReplacedWithWhatItHeldSaid(t *testing.T) {
	args := []string{"--secret", "API_TOKEN=api-token", "--", "tool", "-s"}
	token := "ghp_" + strings.Repeat("aB3d", 9)
	for _, client := range []string{"claude", "codex", "gemini", "copilot"} {
		t.Run(client, func(t *testing.T) {
			a := addingTo(t, client, "exit 0")
			scope := scopeOf(a.c, false)
			// One that puts it over the old one is not asked to take that out first: when
			// it then fails, the old one is still there.
			ran := []string{strings.Join(a.c.MCP.Add(scope, "svc", handing(t, "API_TOKEN=api-token", "tool", "-s")), " ")}
			if !a.c.MCP.Overwrites {
				ran = append([]string{strings.Join(a.c.MCP.Remove(scope, "svc"), " ")}, ran...)
			}

			a.has(t, aicli.Server{Command: "tool", Args: []string{"-s"}})
			pairs, all, err := a.add(t, args...)
			if err != nil || pairs["updated"] != a.c.Label || pairs["replaced"] != "tool -s" || pairs["lost"] != "" {
				t.Errorf("the same server, with nothing to lose: %v %s", pairs, all)
			}
			if got := a.calls(); !slices.Equal(got, ran) {
				t.Errorf("ran %q, want %q", got, ran)
			}

			for name, held := range map[string]struct {
				s    aicli.Server
				more []string
				lost string
			}{
				"another server": {aicli.Server{Command: "other"}, nil, ""},
				"what it holds": {aicli.Server{Command: "tool", Args: []string{"-s"}, Env: []string{"MODE=x", "API_TOKEN=" + token}}, []string{"timeout = 5"},
					"MODE, timeout and the value it has for API_TOKEN"},
			} {
				a.has(t, held.s, held.more...)
				before := len(a.calls())
				_, all, err := a.add(t, args...)
				refusedWith(t, err, CodeConfirmRequired)
				pairs, preview, err := a.add(t, append([]string{"--dry-run"}, args...)...)
				if err != nil || pairs["would update"] == "" || pairs["would replace"] == "" || !strings.HasPrefix(pairs["would lose"], held.lost) {
					t.Errorf("%s: a dry run says %v %s", name, pairs, preview)
				}
				if held.lost != "" && !strings.HasSuffix(pairs["would lose"], "--env NAME=value keeps a variable") {
					t.Errorf("%s: how to keep one is not said: %q", name, pairs["would lose"])
				}
				if len(a.calls()) != before {
					t.Errorf("%s: ran %v without being told to", name, a.calls()[before:])
				}
				pairs, done, err := a.add(t, append([]string{"--yes"}, args...)...)
				if err != nil || pairs["lost"] != held.lost || len(a.calls()) != before+len(ran) {
					t.Errorf("%s: with --yes: %v %s, ran %v", name, pairs, done, a.calls()[before:])
				}
				if strings.Contains(all+preview+done+strings.Join(a.calls(), " "), token) {
					t.Errorf("%s: the credential the file has is shown", name)
				}
			}
		})
	}
}

func TestAReplacementTheClientRefusesIsPutBack(t *testing.T) {
	const refuses = `case "$*" in *"kv exec"*) exit 3;; esac; exit 0`
	a := addingTo(t, "claude", refuses)
	was := aicli.Server{Command: "other", Args: []string{"", "-s"}, Env: []string{"MODE=x"}}
	a.has(t, was, "timeout = 5")
	_, _, err := a.add(t, "--yes", "--secret", "api-token", "--", "tool")
	if ve := refusedWith(t, err, "core.mcp.add.add"); !strings.Contains(ve.Hint, "is back, without timeout") {
		t.Errorf("hint = %q", ve.Hint)
	}
	if got := a.calls(); len(got) != 3 || got[2] != strings.Join(a.c.MCP.Add(aicli.ScopeLocal, "svc", was), " ") {
		t.Errorf("ran %q", got)
	}

	a = addingTo(t, "claude", `case "$*" in *remove*) exit 0;; esac; exit 3`)
	a.has(t, was)
	_, _, err = a.add(t, "--yes", "--secret", "api-token", "--", "tool")
	if ve := refusedWith(t, err, "core.mcp.add.add"); !strings.Contains(ve.Hint, "could not put it back; it was `other '' -s`, with MODE=x") {
		t.Errorf("hint = %q", ve.Hint)
	}

	// The client's command would have the credential on its line, where anybody reads it.
	a = addingTo(t, "claude", refuses)
	token := "ghp_" + strings.Repeat("aB3d", 9)
	a.has(t, aicli.Server{Command: "other", Args: []string{"--token", token}, Env: []string{"MODE=x"}}, "timeout = 5")
	_, all, err := a.add(t, "--yes", "--secret", "api-token", "--", "tool")
	if ve := refusedWith(t, err, "core.mcp.add.add"); !strings.Contains(ve.Hint, "could not put it back; it was `other …`, with MODE=x, --token in its command line and timeout") {
		t.Errorf("hint = %q", ve.Hint)
	}
	if got := a.calls(); len(got) != 2 || strings.Contains(all+strings.Join(got, " "), token) {
		t.Errorf("ran %q", got)
	}
}

// What rta was handing the server, and where it looked for it, are the person's as
// much as a variable in the file.
func TestWhatTheOldLineHandedOverIsNotLostWithoutAWord(t *testing.T) {
	const rta = "/bin/rta"
	header := []string{"--url", "https://x.example/mcp", "--header", "Authorization: Bearer {api-token}"}
	local := []string{"--secret", "api-token", "--", "tool"}
	for name, tc := range map[string]struct {
		was  aicli.Server
		args []string
		lose string
		more []string
	}{
		"an entry": {aicli.Server{Command: rta, Args: strings.Fields("kv exec api-token PGPASSWORD=db/password -- tool")}, local,
			"PGPASSWORD — --secret NAME=KEY keeps an entry", nil},
		"the store it reads": {aicli.Server{Command: rta, Args: strings.Fields("kv exec api-token -- tool"), Env: []string{"RTA_DATA_DIR=/elsewhere"}}, local,
			"RTA_DATA_DIR — --env NAME=value keeps a variable", nil},
		"both": {aicli.Server{Command: rta, Args: strings.Fields("kv exec A=a api-token -- tool"), Env: []string{"MODE=x"}}, local,
			"A and MODE — --secret NAME=KEY keeps an entry and --env NAME=value keeps a variable", nil},
		"a header": {aicli.Server{URL: "https://x.example/mcp", Headers: rta + " kv headers 'Authorization: Bearer {api-token}' 'X-Org: acme'"}, header,
			"the header X-Org — --header 'NAME: value' keeps a header", nil},
		"a script": {aicli.Server{URL: "https://x.example/mcp", Headers: "~/bin/sign"}, header, "the command of its headersHelper", nil},
		// The new line has the header too, and the file may be the only place with that
		// one's value.
		"a token of its own": {aicli.Server{URL: "https://x.example/mcp"}, header, "the value it has for the header Authorization",
			[]string{`headers = {"Authorization": "Bearer hunter2"}`}},
	} {
		t.Run(name, func(t *testing.T) {
			a := addingTo(t, "claude", "exit 0")
			a.has(t, tc.was, tc.more...)
			if pairs, all, err := a.add(t, append([]string{"--dry-run"}, tc.args...)...); err != nil || pairs["would lose"] != tc.lose {
				t.Errorf("would lose %q, want %q: %s", pairs["would lose"], tc.lose, all)
			}
			_, _, err := a.add(t, tc.args...)
			refusedWith(t, err, CodeConfirmRequired)
			if len(a.calls()) != 0 {
				t.Errorf("ran %q unasked", a.calls())
			}
		})
	}
}

// What the line itself gives for a variable takes the place of the old value, by the
// word of whoever typed it.
func TestAVariableGivenAgainIsNoLoss(t *testing.T) {
	a := addingTo(t, "claude", "exit 0")
	there := handing(t, "api-token", "tool")
	there.Env = []string{"MODE=x"}
	a.has(t, there)
	if pairs, all, err := a.add(t, "--env", "MODE=y", "--secret", "api-token", "--", "tool"); err != nil || pairs["updated"] == "" || pairs["lost"] != "" {
		t.Errorf("%v %s", pairs, all)
	}
}

// The same line is no registration to leave alone where it reads another store, and
// one that is off is said to be.
func TestAServerThatIsThereIsLeftOnlyWhereItWorks(t *testing.T) {
	a := addingTo(t, "claude", "exit 0")
	args := []string{"--secret", "api-token", "--", "tool"}
	there := handing(t, "api-token", "tool")

	a.has(t, there, "disabled = true", "timeout = 5")
	pairs, all, err := a.add(t, args...)
	if err != nil || pairs["already registered"] == "" || pairs["also has"] != "that it is off and timeout" || !strings.HasPrefix(pairs["next"], "turn it on in Claude Code") {
		t.Errorf("%v %s", pairs, all)
	}
	for _, name := range []string{"RTA_DATA_DIR", "RTA_CONFIG", "XDG_DATA_HOME", "HOME"} {
		moved := there
		moved.Env = []string{name + "=/elsewhere"}
		a.has(t, moved)
		if pairs, all, err := a.add(t, append([]string{"--dry-run"}, args...)...); err != nil || pairs["would update"] == "" || !strings.HasPrefix(pairs["would lose"], name) {
			t.Errorf("%s: %v %s", name, pairs, all)
		}
		if pairs, all, err := a.add(t, append([]string{"--env", name + "=/elsewhere"}, args...)...); err != nil || pairs["already registered"] == "" || pairs["also has"] != "" {
			t.Errorf("%s, asked for: %v %s", name, pairs, all)
		}
	}
	if len(a.calls()) != 0 {
		t.Errorf("ran %q", a.calls())
	}
}

// A command in an answer is one to paste: the key in it is the key, however it has to
// be written for a shell.
func TestTheCommandsInAnAnswerNameTheKeyItself(t *testing.T) {
	a := addingTo(t, "claude", "exit 0")
	t.Setenv("RTA_KV_PASSPHRASE", "correct horse battery staple")
	for key, want := range map[string]string{"La b": "'La b'", "-dash": "-- -dash"} {
		if _, _, err := line(t, "kv", "set", "--", key, "x"); err != nil {
			t.Fatal(err)
		}
		_, _, err := a.add(t, "--secret", "V="+key, "--", "tool")
		ve := refusedWith(t, err, "core.mcp.add.notexposed")
		if !strings.Contains(ve.Hint, want+"`") || strings.Contains(ve.Hint, `"`) {
			t.Errorf("%s: hint = %q", key, ve.Hint)
		}
	}
}

// The variable a receipt names is the one the server is started with, also for a key
// the line can only name with one.
func TestTheVariableSaidIsTheOneThatIsSet(t *testing.T) {
	a := addingTo(t, "claude", "exit 0")
	t.Setenv("RTA_KV_PASSPHRASE", "correct horse battery staple")
	if _, _, err := line(t, "kv", "set", "--", "-dash", "x"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := line(t, "kv", "expose", "--env", "GH_TOKEN", "--", "-dash"); err != nil {
		t.Fatal(err)
	}
	pairs, all, err := a.add(t, "--secret=-dash", "--", "tool")
	if err != nil || pairs["with"] != "GH_TOKEN from -dash" {
		t.Fatalf("%v %s", pairs, all)
	}
	if got := a.calls(); len(got) != 1 || !strings.Contains(got[0], " kv exec GH_TOKEN=-dash -- tool") {
		t.Errorf("ran %q", got)
	}
}

func TestWhatRtaCannotTellOfAClientIsNotGuessed(t *testing.T) {
	a := addingTo(t, "codex", "exit 0")
	path := a.has(t, aicli.Server{Command: "tool"})
	writeAt(t, path, "[mcp_servers.svc\n")
	_, _, err := a.add(t, "--secret", "api-token", "--", "tool")
	if ve := refusedWith(t, err, "core.mcp.add.unread"); !strings.Contains(ve.Message, "config.toml") || len(a.calls()) != 0 {
		t.Errorf("%+v, ran %v", ve, a.calls())
	}

	// One nearer than the scope it is registered in is the one the client goes by.
	a = addingTo(t, "claude", "exit 0")
	a.has(t, aicli.Server{Command: "other"})
	pairs, all, err := a.add(t, "--global", "--secret", "api-token", "--", "tool")
	if err != nil || pairs["registered"] == "" || !strings.Contains(pairs["overridden"], "`claude mcp remove svc --scope local`") {
		t.Errorf("%v %s", pairs, all)
	}
	a = addingTo(t, "gemini", "exit 0")
	writeAt(t, filepath.Join(a.wd, ".gemini", "settings.json"), a.c.MCP.Block("svc", aicli.Server{Command: "other"}))
	pairs, all, err = a.add(t, "--secret", "api-token", "--", "tool")
	if err != nil || pairs["registered"] == "" || !strings.Contains(pairs["overridden"], ".gemini/settings.json") {
		t.Errorf("%v %s", pairs, all)
	}
}

// Whatever a client is, there is a block for it, with what has to be done first.
func TestTheBlockForAServerIsWhole(t *testing.T) {
	for _, tc := range []struct {
		client, body string
		flags        []string
		why, file    string
	}{
		{"claude", "exit 0", []string{"--show"}, "", ".mcp.json"},
		{"cursor", "", nil, "", "~/.cursor/mcp.json (or"},
		{"cursor", "", []string{"--global"}, "", "~/.cursor/mcp.json"},
		{"codex", "exit 3", nil, "could not register it", "config.toml"},
	} {
		a := addingTo(t, tc.client, tc.body)
		pairs, all, err := a.add(t, append(tc.flags, "--secret", "api-token", "--env", "MODE=x", "--", "tool")...)
		if err != nil {
			t.Fatal(all)
		}
		want := handing(t, "api-token", "tool")
		want.Env = []string{"MODE=x"}
		if pairs["block"] != strings.TrimSpace(a.c.MCP.Block("svc", want)) || !strings.Contains(pairs["add to"], tc.file) ||
			(tc.why == "") != (pairs["why"] == "") || !strings.Contains(pairs["why"], tc.why) || pairs["first"] != "" {
			t.Errorf("%s %v: %v", tc.client, tc.flags, pairs)
		}
		if tc.flags != nil && len(a.calls()) != 0 {
			t.Errorf("%s: ran %v", tc.client, a.calls())
		}
	}

	a := addingTo(t, "cursor", "")
	pairs, all, err := a.add(t, "--secret", "locked", "--", "tool")
	if err != nil || !strings.Contains(pairs["first"], "`rta kv expose locked`") {
		t.Errorf("an entry nothing can read yet: %v %s", pairs, all)
	}
	// For another machine, as often as not.
	if pairs, all, err = a.add(t, "--show", "--secret", "api-token", "--", "nowhere"); err != nil || pairs["starts"] != "nowhere" {
		t.Errorf("a command that is not here: %v %s", pairs, all)
	}
	out, _, err := hookRun(t, "mcp", "add", "windsurf", "svc", "-o", "json", "--secret", "api-token", "--", "tool")
	if err != nil || !strings.Contains(answerPairs(t, out)["block"], `"mcpServers"`) {
		t.Errorf("a client rta has not heard of: %s %v", out, err)
	}
}

// A client passes on little of what a shell sets, and starts a server from a
// directory of its own.
func TestAServerFindsTheStoreAndItsCommandFromAnywhere(t *testing.T) {
	a := addingTo(t, "claude", "exit 0")
	moved := filepath.Join(a.home, "elsewhere")
	if err := os.Rename(os.Getenv("RTA_DATA_DIR"), moved); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RTA_DATA_DIR", moved)
	writeAt(t, filepath.Join(a.wd, "bin", "server"), "#!/bin/sh\n")
	if err := os.Chmod(filepath.Join(a.wd, "bin", "server"), 0o700); err != nil {
		t.Fatal(err)
	}
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if _, all, err := a.add(t, "--secret", "api-token", "--env", "MODE=x", "--", "./bin/server", "-s"); err != nil {
		t.Fatal(all)
	}
	want := handing(t, "api-token", filepath.Join(wd, "bin", "server"), "-s")
	want.Env = []string{"MODE=x", "RTA_DATA_DIR=" + moved}
	if got := a.calls(); !slices.Equal(got, []string{strings.Join(a.c.MCP.Add(aicli.ScopeLocal, "svc", want), " ")}) {
		t.Errorf("ran %q", got)
	}
	if _, all, err := a.add(t, "--url", "https://x.example", "--header", "A: {api-token}"); err != nil || !strings.Contains(a.calls()[1], "RTA_DATA_DIR="+moved+" ") {
		t.Errorf("a command for headers runs with no more: %s, ran %q", all, a.calls())
	}
	if _, all, err := a.add(t, "--secret", "api-token", "--env", "RTA_DATA_DIR=/mine", "--", "tool"); err != nil || strings.Contains(a.calls()[2], moved) {
		t.Errorf("one that is given is not the one that is used: %s, ran %q", all, a.calls())
	}
}

func TestAddCompletesClientsThenKeysThenTheServersCommand(t *testing.T) {
	addingTo(t, "claude", "exit 0")
	orig := os.Args
	t.Cleanup(func() { os.Args = orig })
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{""}, "antigravity,claude,codex,copilot,cursor,gemini,opencode,vscode"},
		{[]string{"claude", ""}, ""},
		{[]string{"claude", "svc", "--secret", ""}, "api-token,db/password"},
		{[]string{"claude", "svc", "--secret", "api-token", "--secret", ""}, "db/password"},
		{[]string{"claude", "svc", "--", ""}, ""},
	} {
		args := append([]string{"__complete", "mcp", "add"}, tc.args...)
		os.Args = append([]string{"rta"}, args...)
		stdout, _, err := line(t, args...)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, l := range strings.Split(strings.TrimSpace(stdout), "\n") {
			if word, _, ok := strings.Cut(l, "\t"); ok {
				got = append(got, word)
			}
		}
		slices.Sort(got)
		if strings.Join(got, ",") != tc.want {
			t.Errorf("%q completes to %q, want %q", tc.args, got, tc.want)
		}
	}
}
