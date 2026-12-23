package aicli

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"testing"
)

func clientNamed(t *testing.T, name string) *Client {
	t.Helper()
	c, ok := Find(name)
	if !ok || c.MCP == nil {
		t.Fatalf("no client %s that takes MCP servers", name)
	}
	return c
}

// Each client's own command, with what it reads as its own flags kept apart from the
// server's.
func TestAServerIsRegisteredInTheClientsOwnWords(t *testing.T) {
	plain := Server{Command: "/bin/rta", Args: []string{"kv", "exec", "k", "--", "svc", "-s"}}
	withEnv := plain
	withEnv.Env = []string{"MODE=a b", "N=1"}
	remote := Server{URL: "https://x/mcp", Headers: "rta kv headers 'A: {k}'"}
	const line = "/bin/rta|kv|exec|k|--|svc|-s"
	for client, want := range map[string]struct{ plain, withEnv, remote string }{
		"claude": {
			"mcp|add|svc|--scope|user|--|" + line,
			"mcp|add|svc|--env|MODE=a b|--env|N=1|--scope|user|--|" + line,
			`mcp|add-json|svc|{"type":"http","url":"https://x/mcp","headersHelper":"rta kv headers 'A: {k}'"}|--scope|user`,
		},
		"codex":       {"mcp|add|svc|--|" + line, "mcp|add|svc|--env|MODE=a b|--env|N=1|--|" + line, ""},
		"copilot":     {"mcp|add|svc|--|" + line, "mcp|add|svc|--env|MODE=a b|--env|N=1|--|" + line, ""},
		"antigravity": {"mcp|add|svc|--|" + line, "", ""},
		"gemini": {
			"mcp|add|--scope|user|svc|/bin/rta|--|kv|exec|k|--|svc|-s",
			"mcp|add|--scope|user|-e|MODE=a b|-e|N=1|svc|/bin/rta|--|kv|exec|k|--|svc|-s", "",
		},
		"vscode": {
			`--add-mcp|{"name":"svc","command":"/bin/rta","args":["kv","exec","k","--","svc","-s"]}`,
			`--add-mcp|{"name":"svc","command":"/bin/rta","args":["kv","exec","k","--","svc","-s"],"env":{"MODE":"a b","N":"1"}}`, "",
		},
		"opencode": {"mcp|add|svc|--global|--|" + line, "mcp|add|svc|--global|--env|MODE=a b|--env|N=1|--|" + line, ""},
	} {
		add := clientNamed(t, client).MCP.Add
		for _, tc := range []struct {
			s    Server
			want string
		}{{plain, want.plain}, {withEnv, want.withEnv}, {remote, want.remote}} {
			if got := strings.Join(add(ScopeUser, "svc", tc.s), "|"); got != tc.want {
				t.Errorf("%s: %q, want %q", client, got, tc.want)
			}
		}
	}
	for _, c := range Clients() {
		if c.MCP != nil && c.MCP.Add != nil && c.MCP.Remove == nil && !slices.Contains([]string{"vscode", "antigravity", "opencode"}, c.Name) {
			t.Errorf("%s has a command that adds a server and none that takes one out", c.Name)
		}
	}
}

// Gemini CLI drops a variable with no value and cuts one at its second =, and says
// nothing of either.
func TestGeminiIsNotHandedAVariableItWouldChange(t *testing.T) {
	add := clientNamed(t, "gemini").MCP.Add
	for _, line := range []string{"EMPTY=", "QUERY=a=b"} {
		if got := add(ScopeUser, "svc", Server{Command: "svc", Env: []string{line}}); got != nil {
			t.Errorf("%s: %q", line, got)
		}
	}
}

func TestTheBlockIsInTheClientsOwnFormat(t *testing.T) {
	local := Server{Command: "/opt/my \"rta\"", Args: []string{"kv", "exec"}, Env: []string{"MODE=a=b", "E="}}
	remote := Server{URL: "https://x/mcp", Headers: "rta kv headers 'A: {k}'"}
	for _, tc := range []struct {
		client string
		s      Server
		want   string
	}{
		{"claude", local, `{"mcpServers":{"svc":{"command":"/opt/my BSQrtaBSQ","args":["kv","exec"],"env":{"MODE":"a=b","E":""}}}}`},
		{"vscode", local, `{"servers":{"svc":{"command":"/opt/my BSQrtaBSQ","args":["kv","exec"],"env":{"MODE":"a=b","E":""}}}}`},
		{"claude", remote, `{"mcpServers":{"svc":{"type":"http","url":"https://x/mcp","headersHelper":"rta kv headers 'A: {k}'"}}}`},
		{"claude", Server{URL: "https://x/mcp", Transport: "sse"}, `{"mcpServers":{"svc":{"type":"sse","url":"https://x/mcp"}}}`},
		{"opencode", local, `{"mcp":{"servers":{"svc":{"type":"local","command":["/opt/my BSQrtaBSQ","kv","exec"],"environment":{"MODE":"a=b","E":""}}}}}`},
		{"opencode", Server{URL: "https://x/mcp", Sent: []string{"X-Team: a", "Authorization: Bearer {env:X}"}},
			`{"mcp":{"servers":{"svc":{"type":"remote","url":"https://x/mcp","headers":{"X-Team":"a","Authorization":"Bearer {env:X}"}}}}}`},
		{"codex", local, "[mcp_servers.svc]\ncommand = `/opt/my BSQrtaBSQ`\nargs = [`kv`, `exec`]\nenv = { `MODE` = `a=b`, `E` = `` }\n"},
		{"codex", remote, "[mcp_servers.svc]\nurl = `https://x/mcp`\nhttp_headers_helper = `rta kv headers 'A: {k}'`\n"},
	} {
		want := strings.ReplaceAll(tc.want, "BSQ", string(rune(0x5c))+`"`)
		got := clientNamed(t, tc.client).MCP.Block("svc", tc.s)
		if strings.HasPrefix(want, "[") {
			want = strings.ReplaceAll(want, "`", `"`)
		} else {
			var tree any
			if err := json.Unmarshal([]byte(got), &tree); err != nil || !strings.Contains(got, "\n  ") {
				t.Errorf("%s: not JSON a person reads (%v):\n%s", tc.client, err, got)
			}
			got = strings.Join(strings.Split(strings.ReplaceAll(got, `": `, `":`), "\n"), "")
			for strings.Contains(got, "  ") {
				got = strings.ReplaceAll(got, "  ", "")
			}
		}
		if got != want {
			t.Errorf("%s:\n%s\nwant\n%s", tc.client, got, want)
		}
	}
}

// A client that goes by one setting starts a server that only the other turns off, and
// which of the two it goes by is another matter where an older release kept them.
func TestAServerIsOffByTheSettingItsClientGoesBy(t *testing.T) {
	either, one := Form{}, Form{Off: "disabled", OlderOff: "enabled"}
	disabled, notEnabled := map[string]any{"disabled": true}, map[string]any{"enabled": false}
	const saysDisabled, saysNotEnabled = `"disabled": true`, `"enabled": false`
	for _, tc := range []struct {
		name   string
		form   Form
		entry  map[string]any
		older  bool
		off    bool
		unread string
	}{
		{"either, disabled", either, disabled, false, true, ""},
		{"either, not enabled", either, notEnabled, false, true, ""},
		{"either, not enabled, older", either, notEnabled, true, true, ""},
		{"by disabled, disabled", one, disabled, false, true, ""},
		{"by disabled, not enabled", one, notEnabled, false, false, saysNotEnabled},
		{"by enabled, not enabled", one, notEnabled, true, true, ""},
		{"by enabled, disabled", one, disabled, true, false, saysDisabled},
		{"both", one, map[string]any{"disabled": true, "enabled": false}, false, true, ""},
		{"on", one, map[string]any{"disabled": false, "enabled": true}, false, false, ""},
		{"as text", either, map[string]any{"disabled": "true", "enabled": "false"}, false, false, ""},
		{"said nothing of", one, map[string]any{}, false, false, ""},
	} {
		if off, unread := tc.form.TurnedOff(tc.entry, tc.older); off != tc.off || unread != tc.unread {
			t.Errorf("%s: off %v, unread %q, want %v and %q", tc.name, off, unread, tc.off, tc.unread)
		}
	}
}

// Where the clients differ in how a file writes one server is said by its Form alone.
func TestABlockFollowsTheFormAndTheKeysOfItsClient(t *testing.T) {
	m := &MCP{Key: "tools.mcp.servers", Form: Form{Local: "here", Remote: "there", OneList: true, Env: "variables"}}
	local := Server{Command: "/opt/x", Args: []string{"-a"}, Env: []string{"MODE=1"}}
	for _, tc := range []struct {
		s    Server
		want string
	}{
		{local, `{"type":"here","command":["/opt/x","-a"],"variables":{"MODE":"1"}}`},
		{Server{Command: "x"}, `{"type":"here","command":["x"]}`},
		{Server{URL: "https://x/mcp"}, `{"type":"there","url":"https://x/mcp"}`},
	} {
		var out bytes.Buffer
		if err := json.Compact(&out, []byte(m.Block("svc", tc.s))); err != nil {
			t.Fatal(err)
		}
		if got, want := out.String(), `{"tools":{"mcp":{"servers":{"svc":`+tc.want+`}}}}`; got != want {
			t.Errorf("%s\nwant\n%s", got, want)
		}
	}
}

func TestAReferenceIsSpelledAsItsFormHasIt(t *testing.T) {
	for ref, want := range map[Ref]string{RefBraces: "${X}", RefBracesOnly: "${X}", RefEnv: "${env:X}", RefInput: "${input:X}",
		RefBare: "$X", RefPlainEnv: "{env:X}", RefPlainFile: "{file:X}"} {
		if got := ref.Spell("X"); got != want {
			t.Errorf("%d: %s, want %s", ref, got, want)
		}
	}
}

// What JSON and TOML have for a character a terminal does not show is not what Go
// writes for it.
func TestAWordIsQuotedAsTheFileReadsIt(t *testing.T) {
	word := "a" + string(rune(0x1b)) + "b" + string(rune(0xe0001)) + `c"\d`
	var back string
	if err := json.Unmarshal([]byte(Quote(word, false)), &back); err != nil || back != word {
		t.Errorf("read back as %q (%v)", back, err)
	}
	if got, want := Quote(word, true), `"aESCu001bbESCU000e0001cESC"ESCESCd"`; got != strings.ReplaceAll(want, "ESC", string(rune(0x5c))) {
		t.Errorf("in TOML it is %s", got)
	}
	if slices.ContainsFunc([]rune(Quote(word, true)), func(r rune) bool { return r < ' ' || r > 0xe0000 }) {
		t.Error("a character that does not show is written as it is")
	}
}
