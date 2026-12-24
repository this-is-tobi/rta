package audit

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/textclean/glyph"
	"github.com/this-is-tobi/rta/pkg/findings"
)

// A server is what it is, whoever starts it: put behind `rta kv exec`, an unpinned
// one was not seen, and any at all was taken for an rta of this machine's.
func TestAServerRtaStartsIsJudgedByWhatItIs(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	writeClientFile(t, filepath.Join(home, ".cursor", "mcp.json"), `{"mcpServers": {
		"argocd": {"command": "/opt/homebrew/bin/rta", "args": ["kv", "exec", "T=argocd-token", "--", "npx", "-y", "argocd-mcp", "stdio"]},
		"mine": {"command": "rta", "args": ["kv", "exec", "PGPASSWORD=db", "--", "rta", "mcp", "serve", "--as", "cursor"]},
		"twice": {"command": "rta", "args": ["kv", "exec", "a", "--", "rta", "kv", "exec", "b", "--", "uvx", "thing"]}}}`)
	found, _ := Registrations(home, t.TempDir())
	if len(found) != 1 || found[0].Name != "mine" || found[0].As() != "cursor" {
		t.Errorf("registrations = %+v, want the one server that is an rta", found)
	}
	graded := map[string]bool{}
	for _, row := range agentRowList(t) {
		if row[1] == findings.Warn && strings.Contains(row[2], "no version pinned") {
			graded[row[0]] = true
		}
	}
	if !graded["argocd"] || !graded["twice"] || graded["mine"] {
		t.Errorf("fetched at launch: %v, want argocd and twice", graded)
	}
	_, fix := fixBodies(t)
	for _, args := range [][]string{
		{"kv", "exec", "T=argocd-token", "--", "npx", "-y", "argocd-mcp@1.2.3", "stdio"},
		{"kv", "exec", "a", "--", "rta", "kv", "exec", "b", "--", "uvx", "thing@1.2.3"},
	} {
		if want := inJSON(t, `"args": ["`+strings.Join(args, `", "`)+`"]`); !strings.Contains(fix, want) {
			t.Errorf("the edit does not keep what starts the server, %s:\n%s", want, fix)
		}
	}
}

// inJSON is s as fixBodies has it, in a string of the answer's JSON.
func inJSON(t *testing.T, s string) string {
	t.Helper()
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Trim(string(b), `"`)
}

// What a runner fetches is what the registry serves, whatever words it is given: read
// as rta's, `npx kv exec key -- server` had nothing in it to grade. Nor does a word
// of rta's own hide the server, a -- that is the value of a flag among them.
func TestNothingBeforeAServerHidesWhatIsFetched(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	writeClientFile(t, filepath.Join(home, ".cursor", "mcp.json"), `{"mcpServers": {
		"npx": {"command": "npx", "args": ["-y", "kv", "exec", "x", "--", "rta", "mcp", "serve", "--as", "cursor"]},
		"uvx": {"command": "/usr/bin/uvx", "args": ["kv", "exec", "x", "--", "thing==1.0.0"]},
		"behind": {"command": "rta", "args": ["kv", "exec", "a", "--", "npx", "-y", "kv", "exec", "b", "--", "server"]},
		"dashes": {"command": "rta", "args": ["--columns", "--", "kv", "exec", "a", "--", "npx", "-y", "server"]}}}`)
	graded := map[string]string{}
	for _, row := range agentRowList(t) {
		if row[1] == findings.Warn && strings.Contains(row[2], "no version pinned") {
			graded[row[0]] = row[2]
		}
	}
	for server, runs := range map[string]string{"npx": "`npx kv`", "uvx": "`uvx kv`", "behind": "`npx kv`", "dashes": "`npx server`"} {
		if !strings.Contains(graded[server], runs) {
			t.Errorf("%s is graded %q, want %s in it", server, graded[server], runs)
		}
	}
}

// The strings of an edit are those of the file it goes in. Go's own spelling of a
// character a terminal does not show is none of JSON's, and not all of TOML's.
func TestAnEditIsWrittenInTheStringsOfItsFile(t *testing.T) {
	word := "a\"b\\c " + string(rune(0x1b)) + string(rune(0x7f)) + string(rune(0x3164)) + string(rune(0xe0001)) + " \u00e9"
	jsonLine := agentFile{path: "mcp.json"}.setting("args", []string{word, "x"})
	var got struct{ Args []string }
	if err := json.Unmarshal([]byte("{"+jsonLine+"}"), &got); err != nil || !slices.Equal(got.Args, []string{word, "x"}) {
		t.Errorf("JSON reads %s as %q, %v", jsonLine, got.Args, err)
	}
	tomlLine := agentFile{path: "config.toml"}.setting("args", []string{word, "x"})
	tree, err := tomlTree(tomlLine)
	if err != nil {
		t.Fatalf("TOML does not read %s: %v", tomlLine, err)
	}
	if args, _ := tree["args"].([]any); !slices.Equal(stringsOf(args), []string{word, "x"}) {
		t.Errorf("TOML reads %s as %q", tomlLine, args)
	}
	for _, line := range []string{jsonLine, tomlLine} {
		if strings.ContainsFunc(line, func(r rune) bool { return r != ' ' && !glyph.Seen(r) }) {
			t.Errorf("a character nobody sees is in %q", line)
		}
	}
}

// The variables rta hands Claude Code's own rta are the operator's, like those of
// its env block: an install that replaced the entry would drop them.
func TestTheVariablesRtaIsHandedAreTheOperators(t *testing.T) {
	home, claude := t.TempDir(), clientNamed(t, "claude")
	rta := func() Declared {
		t.Helper()
		found, unread := DeclaredAs(claude, machine(home), t.TempDir(), "rta")
		if len(found) != 1 || len(unread) > 0 || !ServesMCP(found[0].Server.Args) {
			t.Fatalf("declared = %+v, unread %v", found, unread)
		}
		return found[0]
	}
	writeClientFile(t, filepath.Join(home, ".claude.json"), `{"mcpServers": {
		"argocd": {"command": "/usr/local/bin/rta", "args": ["kv", "exec", "T=token", "--", "argocd-mcp"]}}}`)
	if got := ClaudeRegistrations(machine(home), t.TempDir()); len(got) != 0 {
		t.Errorf("a server that is no rta is registered as one: %+v", got)
	}
	writeClientFile(t, filepath.Join(home, ".claude.json"), `{"mcpServers": {"rta": {"command": "rta", "env": {"A": "1"},
		"args": ["kv", "exec", "PGPASSWORD=db", "token", "--", "rta", "mcp", "serve", "--as", "claude"]}}}`)
	if got := rta(); !slices.Equal(got.Entries, []string{"PGPASSWORD", "the variable of token"}) || !slices.Equal(got.Drops(aicli.Server{}), []string{"A", "PGPASSWORD", "the variable of token"}) {
		t.Errorf("declared = %+v", got)
	}
	writeClientFile(t, filepath.Join(home, ".claude.json"), `{"mcpServers": {"rta": {"command": "rta",
		"args": ["kv", "exec", "`+"ghp_"+strings.Repeat("aB3d", 9)+`", "--", "rta", "mcp", "serve"]}}}`)
	if got := rta(); !slices.Equal(got.Entries, []string{"a variable"}) {
		t.Errorf("a value where the name of an entry goes: %+v", got)
	}
	writeClientFile(t, filepath.Join(home, ".claude.json"), `{"mcpServers": {"rta": {"command": "rta",
		"args": ["kv", "exec", "`+"ghp_"+strings.Repeat("aB3d", 9)+`=token", "--", "rta", "mcp", "serve"]}}}`)
	if got := rta(); !slices.Equal(got.Entries, []string{"a token written for a name"}) {
		t.Errorf("a value where the name of a variable goes: %+v", got)
	}
}

func TestEntryUsesNamesEveryServerThatIsHandedOne(t *testing.T) {
	t.Setenv("CODEX_HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	home, wd := t.TempDir(), t.TempDir()
	writeClientFile(t, filepath.Join(home, ".claude.json"), `{"mcpServers": {
		"context7": {"type": "http", "url": "https://mcp.example.com/", "headersHelper": "rta kv headers 'K: {ctx}' 'A: Bearer {db}'"},
		"fetched": {"command": "npx", "args": ["kv", "exec", "db", "--", "thing"]},
		"plain": {"command": "npx", "args": ["thing"]}}}`)
	writeClientFile(t, filepath.Join(home, ".codex", "config.toml"),
		"[mcp_servers.pg]\ncommand = \"rta\"\nargs = [\"kv\", \"exec\", \"PGPASSWORD=db\", \"PGPASS2=db\", \"--\", \"pg-mcp\"]\n")
	writeClientFile(t, filepath.Join(wd, ".mcp.json"),
		`{"mcpServers": {"theirs": {"command": "rta", "args": ["kv", "exec", "db", "--", "x"]}}}`)
	writeClientFile(t, filepath.Join(home, ".cursor", "mcp.json"), "{ this is not json")
	want := []EntryUse{
		{Key: "ctx", Server: "context7", Label: "Claude Code", Header: true},
		{Key: "db", Server: "context7", Label: "Claude Code", Header: true},
		{Key: "db", Server: "pg", Label: "Codex"},
		{Key: "db", Server: "theirs", Label: "Claude Code (this project)", Project: true},
	}
	got := EntryUses(home, wd)
	for i := range got {
		if got[i].Project {
			got[i].Label = strings.Replace(got[i].Label, ".mcp.json", "Claude Code", 1)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("uses = %+v\nwant   %+v", got, want)
	}
}

// Wherever a credential stands in the line that starts a server it is reported, and
// no page repeats it: before rta's own words, in place of an entry's name, in the
// package's own address, in the command a client asks for headers.
func TestACredentialAnywhereInTheLineIsReportedAndNeverShown(t *testing.T) {
	token, password := "ghp_"+strings.Repeat("aB3d", 9), "hunter2"+"hunter2"
	for name, tc := range map[string]struct {
		server string
		row    string
		fix    []string
	}{
		"before rta's words": {
			`{"command": "wrapper", "args": ["--token=$SECRET", "kv", "exec", "x", "--", "npx", "server"], "env": {"API_KEY": "$SECRET"}}`,
			"launched with --token in its arguments",
			[]string{"-- <its command, without the value>", `"server@1.2.3" in place of "server"`}},
		"the value where the entry's name goes": {
			`{"command": "rta", "args": ["kv", "exec", "GITHUB_TOKEN=$SECRET", "--", "npx", "-y", "server@1.0.0"]}`,
			"has rta hand it a value for GITHUB_TOKEN, where rta takes the name of an entry",
			[]string{"`rta kv set svc-github-token --expose` asks for the value, and svc-github-token is what goes in the file"}},
		"an address where the entry's name goes": {
			`{"command": "rta", "args": ["kv", "exec", "DATABASE_URL=postgres://u:$PASSWORD@db/x", "--", "server"]}`,
			"has rta hand it a value for DATABASE_URL", nil},
		"no variable, and the value": {
			`{"command": "rta", "args": ["kv", "exec", "$SECRET", "--", "npx", "server"]}`,
			"has rta hand it a value for an entry",
			[]string{"`rta kv set svc-token --expose`", `"server@1.2.3" in place of "server"`}},
		"in an argument of a server that is not pinned": {
			`{"command": "npx", "args": ["-y", "server", "--api-key", "$SECRET"]}`,
			"launched with --api-key in its arguments",
			[]string{`"server@1.2.3" in place of "server"`}},
		"after a flag that does not say so": {
			`{"command": "npx", "args": ["-y", "server", "-t", "$PASSWORD"]}`,
			"launched with `npx server`, which fetches",
			[]string{`"server@1.2.3" in place of "server"`}},
		"arguments that say what they are": {
			`{"command": "uvx", "args": ["-p", "python3.12", "server", "--region", "eu-west-1"]}`,
			"launched with `uvx server`, which fetches",
			[]string{`"args": ["-p", "python3.12", "server@1.2.3", "--region", "eu-west-1"]`}},
		"in the address of what is fetched": {
			`{"command": "uvx", "args": ["--from", "git+https://$SECRET@github.com/acme/server", "server"]}`,
			"launched with `uvx`, which fetches",
			[]string{`"args": ["<package>@1.2.3"]`}},
		"in the braces of a header": {
			`{"type": "http", "url": "https://mcp.example.com/", "headersHelper": "rta kv headers 'Authorization: Bearer {$SECRET}'"}`,
			"has rta hand it a value for an entry", nil},
		"in a command of rta's that prints headers, with another in the file": {
			`{"type": "http", "url": "https://mcp.example.com/", "headers": {"X-Api-Key": "$SECRET"},
				"headersHelper": "rta kv headers 'X-Org: {org}' 'X-Old: Bearer $SECRET'"}`,
			"called with the headers of a command that holds a token",
			[]string{"It takes the place of the command that is there now"}},
		"in a command that prints headers": {
			`{"type": "http", "url": "https://mcp.example.com/", "headersHelper": "echo '{\"Authorization\": \"Bearer $SECRET\"}'"}`,
			"called with the headers of a command that holds Authorization in JSON",
			[]string{"`rta kv set svc-token --expose` asks for it, and `rta kv headers 'Authorization: Bearer {svc-token}'` prints a header with it"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("CLAUDE_CONFIG_DIR", "")
			home := t.TempDir()
			t.Setenv("HOME", home)
			body := strings.NewReplacer("$SECRET", token, "$PASSWORD", password).Replace(tc.server)
			writeClientFile(t, filepath.Join(home, ".claude.json"), `{"mcpServers": {"svc": `+body+`}}`)
			var rows string
			for _, row := range agentRowList(t) {
				if row[0] == "svc" && row[1] != findings.OK {
					rows += row[2] + "\n"
				}
			}
			if !strings.Contains(rows, tc.row) {
				t.Errorf("the rows do not say %q:\n%s", tc.row, rows)
			}
			_, fix := fixBodies(t)
			for _, want := range tc.fix {
				if !strings.Contains(fix, inJSON(t, want)) {
					t.Errorf("the edit does not say %q:\n%s", want, fix)
				}
			}
			uses, err := json.Marshal(EntryUses(home, t.TempDir()))
			if err != nil {
				t.Fatal(err)
			}
			registered, err := json.Marshal(ClaudeRegistrations(machine(home), t.TempDir()))
			if err != nil {
				t.Fatal(err)
			}
			for page, text := range map[string]string{"row": rows, "edit": fix, "list of uses": string(uses), "registration": string(registered)} {
				if strings.Contains(text, token) || strings.Contains(text, password) {
					t.Errorf("the value reached the %s:\n%s", page, text)
				}
			}
		})
	}
}

// An entry's name is no credential, however the variable it goes in is called.
func TestAnEntrysNameIsNoCredential(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	writeClientFile(t, filepath.Join(home, ".claude.json"), `{"mcpServers": {
		"svc": {"command": "rta", "args": ["-o", "json", "kv", "exec", "API_TOKEN=api-token", "DB_PASSWORD=team/db password", "key", "--", "/opt/server"]},
		"far": {"type": "http", "url": "https://mcp.example.com/", "headersHelper": "rta kv headers X-Api-Key:{far-key} 'Authorization: Bearer {far-token}'"}}}`)
	for _, row := range agentRowList(t) {
		if (row[0] == "svc" || row[0] == "far") && row[1] != findings.OK {
			t.Errorf("graded %v", row)
		}
	}
}

// Taking a value out of the file means putting it somewhere, and the store is the
// place every client can be given it from. The edit is one that can be pasted: in
// the file's syntax, with what the server is started with now.
func TestTheEditOffersToKeepTheValueInTheStore(t *testing.T) {
	self, err := paths.Executable()
	if err != nil {
		t.Fatal(err)
	}
	const cursor, claude, codex, opencode = ".cursor/mcp.json", ".claude.json", ".codex/config.toml", ".config/opencode/opencode.json"
	for name, tc := range map[string]struct {
		file, server string
		says         []string
		never        string
	}{
		"a variable": {cursor, `{"command": "npx", "args": ["-y", "svc@1.0.0"], "env": {"SVC_TOKEN": "$SECRET"}}`, []string{
			"`rta kv set svc-token --expose` asks for the value",
			`"command": "$RTA",`, `"args": ["kv", "exec", "SVC_TOKEN=svc-token", "--", "npx", "-y", "svc@1.0.0"]`}, "kv:<name>"},
		"two of them, one of any server's": {cursor, `{"command": "/opt/server", "env": {"API_KEY": "$SECRET", "SVC_TOKEN": "$SECRET"}}`, []string{
			"`rta kv set svc-api-key --expose` and `rta kv set svc-token --expose` ask for the value",
			`"args": ["kv", "exec", "API_KEY=svc-api-key", "SVC_TOKEN=svc-token", "--", "/opt/server"]`}, ""},
		"in TOML": {codex, "[mcp_servers.svc]\ncommand = \"/opt/server\"\nargs = [\"-v\"]\nenv = { SVC_TOKEN = \"$SECRET\" }\n", []string{
			"command = \"$RTA\"\n", `args = ["kv", "exec", "SVC_TOKEN=svc-token", "--", "/opt/server", "-v"]`}, `"command"`},
		"one more for a server rta starts": {cursor,
			`{"command": "/opt/rta", "args": ["kv", "exec", "A=a", "--", "/opt/server", "-v"], "env": {"SVC_TOKEN": "$SECRET"}}`,
			[]string{`"args": ["kv", "exec", "A=a", "SVC_TOKEN=svc-token", "--", "/opt/server", "-v"]`}, `"command"`},
		"an argument, which is not repeated": {cursor, `{"command": "/opt/server", "args": ["--api-key", "$SECRET"]}`, []string{
			"$RTA kv exec SVC_API_KEY=svc-api-key -- <its command, without the value>"}, `"args"`},
		"rta itself": {cursor, `{"command": "rta", "args": ["mcp", "serve"], "env": {"RTA_KV_PASSPHRASE": "$SECRET"}}`,
			[]string{"a profile names it as `kv:<name>`"}, "--expose"},
		"a name no variable has": {cursor, `{"command": "/opt/server", "env": {"svc-token": "$SECRET"}}`,
			[]string{"Then rotate"}, "--expose"},
		"a header, for a client that asks a command for them": {claude,
			`{"type": "http", "url": "https://mcp.example.com/", "headers": {"Authorization": "Bearer $SECRET", "X-Api-Key": "$SECRET"}}`, []string{
				"`rta kv set svc-token --expose` and `rta kv set svc-x-api-key --expose` ask for the value",
				`"headersHelper": "$RTA kv headers 'Authorization: Bearer {svc-token}' 'X-Api-Key: {svc-x-api-key}'"`}, ""},
		"a header, in TOML": {codex, "[mcp_servers.svc]\nurl = \"https://mcp.example.com/\"\nhttp_headers = { \"X-Api-Key\" = \"$SECRET\" }\n",
			[]string{`http_headers_helper = "$RTA kv headers 'X-Api-Key: {svc-x-api-key}'"`}, ""},
		"a header, for one that asks none": {cursor,
			`{"type": "http", "url": "https://mcp.example.com/", "headers": {"Authorization": "Bearer $SECRET"}}`,
			[]string{"Then rotate"}, "--expose"},
		"two that would have one name": {cursor, `{"command": "/opt/server", "env": {"SVC_TOKEN": "$SECRET", "TOKEN": "$SECRET"}}`, []string{
			"`rta kv set svc-token --expose` and `rta kv set svc-token-2 --expose` ask for the value",
			`"SVC_TOKEN=svc-token", "TOKEN=svc-token-2"`}, ""},
		"a header beside those rta prints": {claude,
			`{"type": "http", "url": "https://mcp.example.com/", "headersHelper": "/opt/rta kv headers 'X-Org-Key: {org}'", "headers": {"X-Api-Key": "$SECRET"}}`, []string{
				`"headersHelper": "/opt/rta kv headers 'X-Org-Key: {org}' 'X-Api-Key: {svc-x-api-key}'"`}, "takes the place"},
		"a header beside those another command prints": {claude,
			`{"type": "http", "url": "https://mcp.example.com/", "headersHelper": "/opt/headers.sh", "headers": {"X-Api-Key": "$SECRET"}}`, []string{
				`"headersHelper": "$RTA kv headers 'X-Api-Key: {svc-x-api-key}'"`,
				"It takes the place of the command that is there now"}, "headers.sh"},
		"a variable, in one list with the program": {opencode,
			`{"type": "local", "command": ["/opt/server", "-v"], "environment": {"SVC_TOKEN": "$SECRET"}}`, []string{
				"as `{env:SVC_TOKEN}`", "`rta kv set svc-token --expose` asks for the value",
				`"command": ["$RTA", "kv", "exec", "SVC_TOKEN=svc-token", "--", "/opt/server", "-v"]`}, `"args"`},
		"a header, for one started again with what it names": {opencode,
			`{"type": "remote", "url": "https://mcp.example.com/", "headers": {"Authorization": "Bearer $SECRET", "X-Api-Key": "$SECRET"}}`, []string{
				"as `{env:SVC_TOKEN}`", "`rta kv set svc-token` and `rta kv set svc-x-api-key` ask for the value, and with that reference in the file",
				"\n  rta kv exec SVC_TOKEN=svc-token SVC_X_API_KEY=svc-x-api-key -- opencode service restart\n"}, "--expose"},
		"two headers of one variable": {opencode,
			`{"type": "remote", "url": "https://mcp.example.com/", "headers": {"Authorization": "Bearer $SECRET", "Token": "$SECRET"}}`,
			[]string{"Then rotate"}, "kv exec"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("CODEX_HOME", "")
			t.Setenv("CLAUDE_CONFIG_DIR", "")
			home := t.TempDir()
			t.Setenv("HOME", home)
			for _, v := range []string{"XDG_DATA_HOME", "XDG_CONFIG_HOME", "RTA_DATA_DIR", "RTA_CONFIG"} {
				t.Setenv(v, "")
			}
			body := strings.ReplaceAll(tc.server, "$SECRET", tokenValue)
			switch tc.file {
			case codex:
			case opencode:
				body = `{"mcp": {"servers": {"svc": ` + body + `}}}`
			default:
				body = `{"mcpServers": {"svc": ` + body + `}}`
			}
			writeClientFile(t, filepath.Join(home, filepath.FromSlash(tc.file)), body)
			_, fix := fixBodies(t)
			_, fix, _ = strings.Cut(fix, " out of ")
			fix, _, _ = strings.Cut(fix, "it has been readable")
			for _, want := range tc.says {
				want = strings.ReplaceAll(want, "$RTA", self)
				if !strings.Contains(fix, inJSON(t, want)) {
					t.Errorf("the edit does not say %q:\n%s", want, fix)
				}
			}
			if tc.never != "" && strings.Contains(fix, inJSON(t, tc.never)) {
				t.Errorf("the edit says %q:\n%s", tc.never, fix)
			}
			if strings.Contains(fix, tokenValue) {
				t.Errorf("the value reached the edit:\n%s", fix)
			}
		})
	}
}

// The command is one to paste: the key in it is the key, quoted for a shell.
func TestTheCommandForAnEntryNamesTheKeyItself(t *testing.T) {
	for key, want := range map[string]string{"db/password": "db/password", "La b": "'La b'", "it's": `'it'"'"'s'`} {
		if got := storeCall(key, true); !strings.Contains(got, " "+want+" ") && !strings.HasSuffix(got, " "+want) {
			t.Errorf("%s: %s", key, got)
		}
	}
}

// A client passes on few of the variables a shell sets, and an rta that is not told
// where its files were moved to finds no store.
func TestTheEditSaysWhereRtasFilesWereMovedTo(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("RTA_CONFIG", "")
	t.Setenv("RTA_DATA_DIR", "/srv/rta state")
	writeClientFile(t, filepath.Join(home, ".claude.json"), `{"mcpServers": {
		"far": {"type": "http", "url": "https://mcp.example.com/", "headers": {"X-Api-Key": "`+tokenValue+`"}},
		"svc": {"command": "/opt/server", "env": {"SVC_TOKEN": "`+tokenValue+`"}}}}`)
	_, fix := fixBodies(t)
	for _, want := range []string{
		`"headersHelper": "RTA_DATA_DIR='/srv/rta state' /`,
		"`RTA_DATA_DIR=/srv/rta state`: a client may not pass on",
	} {
		if !strings.Contains(fix, inJSON(t, want)) {
			t.Errorf("the edit does not say %q:\n%s", want, fix)
		}
	}
}

// The name begins with the server's, once: a header called after its server's gave
// CONTEXT7_CONTEXT7_API_KEY. It is always one a shell takes.
func TestTheVariableSuggestedForAHeader(t *testing.T) {
	for _, tc := range [][3]string{
		{"context7", "CONTEXT7_API_KEY", "CONTEXT7_API_KEY"},
		{"context7", "Authorization", "CONTEXT7_TOKEN"},
		{"my server", "X-Api-Key", "MY_SERVER_X_API_KEY"},
		{"1password", "Authorization", "_1PASSWORD_TOKEN"},
		{"caf\u00e9", "key", "CAF__KEY"},
	} {
		if got := variableFor(tc[0], tc[1], true); got != tc[2] {
			t.Errorf("variableFor(%q, %q) = %s, want %s", tc[0], tc[1], got, tc[2])
		}
	}
}

// What the edit tells a person to write is what the audit reads as a server that is
// handed an entry, for every client.
func TestAServerThatFollowsTheEditIsClean(t *testing.T) {
	c, _ := aicli.Find("claude")
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	writeClientFile(t, filepath.Join(home, ".claude.json"), `{"mcpServers": {
		"svc": {"command": "rta", "args": ["kv", "exec", "SVC_TOKEN=svc-token", "--", "/opt/server"]},
		"far": {"type": "http", "url": "https://mcp.example.com/", "`+c.MCP.HeadersHelper+`": "rta kv headers 'Authorization: Bearer {far-token}'"}}}`)
	for _, row := range agentRowList(t) {
		if (row[0] == "svc" || row[0] == "far") && row[1] != findings.OK {
			t.Errorf("graded %v", row)
		}
	}
	if got := EntryUses(home, t.TempDir()); len(got) != 2 {
		t.Errorf("uses = %+v, want both", got)
	}
}
