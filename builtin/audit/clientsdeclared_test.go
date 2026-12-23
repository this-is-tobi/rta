package audit

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/aicli"
)

func clientNamed(t *testing.T, name string) *aicli.Client {
	t.Helper()
	c, ok := aicli.Find(name)
	if !ok {
		t.Fatalf("no client %s", name)
	}
	return c
}

// The one that wins is first: a server's name is looked for from the nearest place to
// the furthest, and the first that has it is the whole of it.
func TestAnEntryIsReadFromEveryPlaceAClientLooksIn(t *testing.T) {
	home, wd := t.TempDir(), t.TempDir()
	for _, name := range []string{"CLAUDE_CONFIG_DIR", "CODEX_HOME"} {
		t.Setenv(name, "")
	}
	one := func(as string) string { return `{"svc": {"command": "` + as + `", "args": ["x"]}}` }
	writeClientFile(t, filepath.Join(home, ".claude.json"), `{"mcpServers": `+one("user")+`,
		"projects": {"`+wd+`": {"mcpServers": `+one("local")+`}, "/elsewhere": {"mcpServers": `+one("elsewhere")+`}}}`)
	writeClientFile(t, filepath.Join(wd, ".mcp.json"), `{"mcpServers": `+one("project")+`}`)
	writeClientFile(t, filepath.Join(home, ".codex", "config.toml"), "[mcp_servers.svc]\ncommand = \"user\"\nargs = [\"x\"]\n")
	writeClientFile(t, filepath.Join(wd, ".codex", "config.toml"), "[mcp_servers.svc]\ncommand = \"project\"\nargs = [\"x\"]\n")
	writeClientFile(t, filepath.Join(home, ".gemini", "settings.json"), `{"mcpServers": `+one("user")+`}`)
	writeClientFile(t, filepath.Join(wd, ".gemini", "settings.json"), `{"mcpServers": `+one("project")+`}`)

	for client, want := range map[string][]aicli.Scope{
		"claude": {aicli.ScopeLocal, aicli.ScopeProject, aicli.ScopeUser},
		"codex":  {aicli.ScopeProject, aicli.ScopeUser},
		"gemini": {aicli.ScopeProject, aicli.ScopeUser},
		"cursor": nil,
	} {
		found, unread := DeclaredAs(clientNamed(t, client), machine(home), wd, "svc")
		var got []aicli.Scope
		for _, d := range found {
			got = append(got, d.Scope)
			if d.Server.Command != string(d.Scope) || !slices.Equal(d.Server.Args, []string{"x"}) || d.File == "" {
				t.Errorf("%s: the entry of its %s scope is %+v", client, d.Scope, d)
			}
		}
		if !slices.Equal(got, want) || len(unread) > 0 {
			t.Errorf("%s: read from %v, want %v (unread %v)", client, got, want, unread)
		}
	}
	if found, _ := DeclaredAs(clientNamed(t, "claude"), machine(home), wd, "other"); len(found) != 0 {
		t.Errorf("a server of another name is taken for this one: %+v", found)
	}
	if found, _ := DeclaredAs(clientNamed(t, "claude"), machine(home), "", "svc"); len(found) != 1 {
		t.Errorf("with no directory to look in there is the user's own: %+v", found)
	}
}

func TestAFileThatDoesNotReadIsNamed(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CODEX_HOME", "")
	path := filepath.Join(home, ".codex", "config.toml")
	writeClientFile(t, path, "[mcp_servers.svc\n")
	if found, unread := DeclaredAs(clientNamed(t, "codex"), machine(home), t.TempDir(), "svc"); len(found) != 0 || !slices.Equal(unread, []string{path}) {
		t.Errorf("found %v, unread %v", found, unread)
	}
}

// A file is one that cannot be told of only where a registration goes into it: a
// project's is somebody else's, and a client's other settings hold no server.
func TestOnlyAFileARegistrationGoesIntoHasToRead(t *testing.T) {
	home, wd := t.TempDir(), t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	claude := clientNamed(t, "claude")
	declared := func() ([]Declared, []string) { return DeclaredAs(claude, machine(home), wd, "svc") }
	for _, path := range []string{
		filepath.Join(home, ".claude", "settings.json"), filepath.Join(home, ".claude", "settings.local.json"),
		filepath.Join(wd, ".mcp.json"), filepath.Join(wd, ".claude", "settings.json"),
	} {
		writeClientFile(t, path, "{")
	}
	user := filepath.Join(home, ".claude.json")
	for name, body := range map[string]string{"none": "", "blank": " \n"} {
		writeClientFile(t, user, body)
		if found, unread := declared(); len(found)+len(unread) != 0 {
			t.Errorf("%s: found %v, unread %v", name, found, unread)
		}
	}
	writeClientFile(t, user, "\xef\xbb\xbf"+`{"mcpServers": {"svc": {"command": "a"}}}`)
	if found, unread := declared(); len(found) != 1 || len(unread) != 0 {
		t.Errorf("behind a byte order mark: found %v, unread %v", found, unread)
	}
	writeClientFile(t, filepath.Join(home, ".claude", "settings.json"), `{"mcpServers": {"svc": {"command": "b"}}}`)
	if found, _ := declared(); len(found) != 1 || found[0].Server.Command != "a" {
		t.Errorf("a server in its settings, which it does not start, is one of its servers: %+v", found)
	}
	writeClientFile(t, user, "{")
	if _, unread := declared(); !slices.Equal(unread, []string{user}) {
		t.Errorf("unread %v, want %s", unread, user)
	}
}

// What taking an entry out would lose is named, a value never: it is a credential as
// often as not.
func TestWhatARegistrationWouldDropIsNamed(t *testing.T) {
	home := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	token := "ghp_" + strings.Repeat("aB3d", 9)
	claude := clientNamed(t, "claude")
	entry := func(body string) Declared {
		t.Helper()
		writeClientFile(t, filepath.Join(home, ".claude.json"), `{"mcpServers": {"svc": `+body+`}}`)
		found, _ := DeclaredAs(claude, machine(home), t.TempDir(), "svc")
		if len(found) != 1 {
			t.Fatalf("%s: found %+v", body, found)
		}
		return found[0]
	}
	words := strings.Fields
	remote := aicli.Server{URL: "https://x", Headers: "/bin/rta kv headers 'Authorization: Bearer {k}'"}
	for _, tc := range []struct {
		name, entry string
		next        aicli.Server
		given       []string
		want        []string
	}{
		{"nothing beyond the command", `{"type": "stdio", "command": "a", "args": ["b"], "env": {}}`, aicli.Server{}, nil, nil},
		{"what a client writes itself", `{"type": "local", "command": "a", "tools": ["*"], "enabled": true, "disabled": false, "headers": {}, "cwd": null}`, aicli.Server{}, nil, nil},
		{"variables", `{"command": "a", "env": {"REGION": "eu", "MODE": "x", "N": "1"}}`, aicli.Server{Env: []string{"MODE=y", "N=1"}}, nil, []string{"MODE", "REGION"}},
		{"and one the person gives", `{"command": "a", "env": {"REGION": "eu", "MODE": "x"}}`, aicli.Server{Env: []string{"MODE=y"}}, []string{"MODE"}, []string{"REGION"}},
		// Given for the new one as well, it is gone all the same: the file may have the
		// only copy.
		{"a credential by its name", `{"command": "a", "env": {"API_TOKEN": "hunter2"}}`, aicli.Server{}, []string{"API_TOKEN"}, []string{"API_TOKEN"}},
		{"a credential by its shape", `{"command": "a", "env": {"X": "` + token + `"}}`, aicli.Server{}, nil, []string{"X"}},
		{"a reference to a variable", `{"command": "a", "env": {"API_TOKEN": "${API_TOKEN}"}}`, aicli.Server{}, []string{"API_TOKEN"}, nil},
		{"headers", `{"type": "http", "url": "https://x", "headers": {"Authorization": "Bearer ` + token + `"}}`, aicli.Server{}, nil, []string{"the header Authorization"}},
		{"any other setting", `{"command": "a", "timeout": 5, "tools": ["read"]}`, aicli.Server{}, nil, []string{"timeout", "tools"}},
		{"that it is disabled", `{"command": "a", "disabled": true}`, aicli.Server{Command: "a"}, nil, []string{"that it is off"}},
		{"that it is not enabled", `{"command": "a", "enabled": false}`, aicli.Server{Command: "a"}, nil, []string{"that it is off"}},

		{"entries of the store", `{"command": "rta", "args": ["kv", "exec", "A=a", "B=b", "c", "d", "--", "svc"]}`,
			aicli.Server{Command: "rta", Args: words("kv exec A=a C=c -- svc")}, nil, []string{"B", "the variable of d"}},
		{"and one another takes the place of", `{"command": "rta", "args": ["kv", "exec", "A=a", "--", "svc"]}`,
			aicli.Server{Command: "rta", Args: words("kv exec A=z -- svc")}, []string{"A"}, nil},
		{"headers from the store", `{"type": "http", "url": "https://x", "headersHelper": "RTA_DATA_DIR=/d /bin/rta kv headers 'Authorization: Bearer {k}' 'X-Org: acme'"}`,
			remote, []string{"the header Authorization"}, []string{"RTA_DATA_DIR", "the header X-Org"}},
		{"and the same ones", `{"type": "http", "url": "https://x", "headersHelper": "/usr/bin/rta kv headers 'authorization: Bearer {j}'"}`, remote, nil, nil},
		{"a script of the person's", `{"type": "http", "url": "https://x", "headersHelper": "~/bin/sign --for x"}`, remote, nil, []string{"the command of its headersHelper"}},
		{"another transport", `{"type": "sse", "url": "https://x", "headersHelper": "/bin/rta kv headers 'Authorization: Bearer {k}'"}`, remote, nil, []string{"the sse transport"}},
		{"the same under another name", `{"type": "streamable-http", "url": "https://x"}`, aicli.Server{URL: "https://x"}, nil, nil},

		{"a token among the arguments", `{"command": "a", "args": ["--api-key", "hunter2"]}`, aicli.Server{Command: "a"}, nil, []string{"--api-key in its command line"}},
		{"one behind rta", `{"command": "rta", "args": ["kv", "exec", "A=a", "--", "svc", "` + token + `"]}`, aicli.Server{}, []string{"A"}, []string{"a token in its command line"}},
		{"one in the command", `{"command": "a --token hunter2"}`, aicli.Server{Command: "a"}, nil, []string{"--token in its command line"}},
		{"one in the url", `{"type": "http", "url": "https://x/` + token + `/mcp"}`, aicli.Server{URL: "https://x"}, nil, []string{"a token in its url"}},
		{"one in the command for headers", `{"type": "http", "url": "https://x", "headersHelper": "/bin/rta kv headers 'Authorization: Bearer {k}' 'X-Api-Key: hunter2'"}`,
			remote, nil, []string{"the header X-Api-Key"}},
		{"and in one that has the header too", `{"type": "http", "url": "https://x", "headersHelper": "/bin/rta kv headers 'Authorization: Bearer hunter2' 'X: {k}'"}`,
			remote, []string{"the header X"}, []string{"the header Authorization in the command of its headersHelper"}},
		{"arguments no command can pass", `{"command": "a", "args": ["--port", 80]}`, aicli.Server{Command: "a"}, nil, []string{"an argument that is no text"}},
		{"and in one that starts the same without", `{"command": "a", "args": [80]}`, aicli.Server{Command: "a"}, nil, []string{"an argument that is no text"}},
		{"tokens where names go", `{"command": "a", "env": {"` + token + `": "x"}, "` + token + `x": 1}`, aicli.Server{}, nil, []string{"a token written for a name", "a token written for a name"}},
	} {
		d := entry(tc.entry)
		got := d.Drops(tc.next, tc.given...)
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: drops %q, want %q", tc.name, got, tc.want)
		}
		for _, secret := range []string{"hunter2", token} {
			if strings.Contains(strings.Join(got, " ")+strings.Join(d.Server.Env, " ")+strings.Join(d.PutBack(claude, "svc"), " "), secret) {
				t.Errorf("%s: a credential is said, or would be handed to the client's command: %q", tc.name, d.PutBack(claude, "svc"))
			}
		}
	}

	for body, want := range map[string]string{
		`{"command": "a", "args": ["b"], "env": {"MODE": "x", "API_TOKEN": "hunter2"}}`: "mcp add svc --env MODE=x --scope user -- a b",
		`{"type": "sse", "url": "https://x"}`:                                           `mcp add-json svc {"type":"sse","url":"https://x"} --scope user`,
		`{"command": "a", "args": ["--api-key", "hunter2"]}`:                            "",
		`{"command": "a", "args": [80]}`:                                                "",
		`{"command": "a", "env": {"N": 5}}`:                                             "mcp add svc --scope user -- a",
		`{"type": "http", "url": "https://me:hunter2@x"}`:                               "",
		`{"notes": "none"}`:                                                             "",
	} {
		if got := strings.Join(entry(body).PutBack(claude, "svc"), " "); got != want {
			t.Errorf("%s is put back with %q, want %q", body, got, want)
		}
	}

	for _, key := range []string{"httpUrl", "serverUrl", "url"} {
		if d := entry(`{"` + key + `": "https://x/mcp"}`); d.Server.URL != "https://x/mcp" || len(d.Drops(d.Server)) != 0 {
			t.Errorf("an address under %s: %+v", key, d)
		}
	}

	d := entry(`{"command": "a", "args": ["b"], "env": {"MODE": "x"}, "timeout": 5}`)
	for _, tc := range []struct {
		name string
		s    aicli.Server
		want bool
	}{
		{"the same", aicli.Server{Command: "a", Args: []string{"b"}, Env: []string{"MODE=x"}}, true},
		{"without its variable, which is the person's", aicli.Server{Command: "a", Args: []string{"b"}}, true},
		{"another value", aicli.Server{Command: "a", Args: []string{"b"}, Env: []string{"MODE=y"}}, false},
		{"another variable", aicli.Server{Command: "a", Args: []string{"b"}, Env: []string{"MODE=x", "N=1"}}, false},
		{"other arguments", aicli.Server{Command: "a", Args: []string{"c"}}, false},
		{"another command", aicli.Server{Command: "z", Args: []string{"b"}}, false},
	} {
		if got := d.Runs(tc.s); got != tc.want {
			t.Errorf("%s: runs it already: %v", tc.name, got)
		}
	}
	const helper = "rta kv headers 'A: {b}'"
	there := entry(`{"type": "http", "url": "https://x", "headersHelper": "` + helper + `"}`)
	for _, s := range []aicli.Server{
		{URL: "https://y", Headers: helper}, {URL: "https://x", Headers: "other"}, {URL: "https://x", Headers: helper, Transport: "sse"},
	} {
		if !there.Runs(aicli.Server{URL: "https://x", Headers: helper}) || there.Runs(s) {
			t.Errorf("a remote server is not told apart by its address, its transport and its command: %+v and %+v", there, s)
		}
	}
}

// What `rta mcp install` may replace is what it made. A person who reaches rta in
// another way has set that up themselves.
func TestOnlyRtaStartedHereByItselfIsRtasOwn(t *testing.T) {
	for line, want := range map[string]bool{
		"rta mcp serve": true, "/opt/bin/rta-dev mcp serve --as claude --consent": true,
		"rta kv exec A=a -- rta mcp serve --as claude": true,

		"docker run -i ghcr.io/x/rta mcp serve": false, "ssh host rta mcp serve --as claude": false,
		"env A=1 rta mcp serve": false, "npx mcp serve": false, "rta kv list": false, "rta": false, "sh -c": false,
	} {
		words := strings.Fields(line)
		if got := OwnServer(aicli.Server{Command: words[0], Args: words[1:]}); got != want {
			t.Errorf("%s: its own %v, want %v", line, got, want)
		}
	}
}

// A server is the same one with rta in front of it, and with another of its entries.
func TestAServerIsKnownBehindWhatHandsItAnEntry(t *testing.T) {
	plain := aicli.Server{Command: "npx", Args: []string{"-y", "svc"}, Env: []string{"MODE=x"}}
	held := aicli.Server{Command: "/usr/local/bin/rta", Args: []string{"kv", "exec", "T=one", "--", "npx", "-y", "svc"}}
	other := aicli.Server{Command: "/opt/rta", Args: []string{"kv", "exec", "T=two", "--", "npx", "-y", "svc"}}
	remote := aicli.Server{URL: "https://x/mcp"}
	for _, s := range []aicli.Server{plain, held, other} {
		if !SameServer(plain, s) || !SameServer(s, held) {
			t.Errorf("%+v is told apart from itself", s)
		}
		if got := Starts("svc", s); got != "npx -y svc" {
			t.Errorf("%+v is said to start %q", s, got)
		}
	}
	for _, s := range []aicli.Server{
		remote, {Command: "npx", Args: []string{"-y", "svc2"}}, {Command: "npm", Args: []string{"-y", "svc"}}, {Command: "npx"},
	} {
		if SameServer(plain, s) || SameServer(s, held) {
			t.Errorf("%+v is taken for it", s)
		}
	}
	if !SameServer(remote, aicli.Server{URL: "https://x/mcp", Headers: "rta kv headers 'A: {b}'"}) || SameServer(remote, aicli.Server{URL: "https://y/mcp"}) {
		t.Error("a remote server is known by something else than its address")
	}
}

// What somebody else wrote in a client's file is shown before it is replaced, and a
// credential in it is not.
func TestAServerIsShownWithoutTheCredentialsInIt(t *testing.T) {
	token := "ghp_" + strings.Repeat("aB3d", 9)
	for _, tc := range []struct {
		s    aicli.Server
		want string
	}{
		{aicli.Server{Command: "my server", Args: []string{"a b", "--x"}}, "'my server' 'a b' --x"},
		{aicli.Server{Command: "svc", Args: []string{"--token", token}}, "svc …"},
		{aicli.Server{Command: "sh", Args: []string{"-c", "svc --token " + token}}, "sh …"},
		{aicli.Server{URL: "https://x.example/mcp?profile=y"}, "https://x.example/mcp?profile=y"},
		{aicli.Server{URL: "https://x.example/mcp?api_key=" + token}, "https://x.example/…"},
		{aicli.Server{URL: "https://me:hunter2@x.example/mcp"}, "https://x.example/…"},
		{aicli.Server{URL: "https://x.example/" + token + "/mcp"}, "https://x.example/…"},
		{aicli.Server{URL: "https://" + token + "@x.example/mcp"}, "https://x.example/…"},
		{aicli.Server{URL: "https://x.example/mcp?q=" + token}, "https://x.example/…"},
		{aicli.Server{URL: "https://" + token + ".example/mcp"}, "a remote server"},
		{aicli.Server{Command: token}, "a command with a token in it"},
		{aicli.Server{Command: "svc --token hunter2", Args: []string{"x"}}, "a command with --token in it"},
		{aicli.Server{Command: "svc", Args: []string{"", "x"}}, "svc '' x"},
		{aicli.Server{}, "an entry with no command and no url"},
	} {
		if got := Starts("svc", tc.s); got != tc.want {
			t.Errorf("%+v is shown as %q, want %q", tc.s, got, tc.want)
		}
	}
}
