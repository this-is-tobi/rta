package audit

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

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
	home := t.TempDir()
	writeClientFile(t, filepath.Join(home, ".claude.json"), `{"mcpServers": {
		"argocd": {"command": "/usr/local/bin/rta", "args": ["kv", "exec", "T=token", "--", "argocd-mcp"]}}}`)
	if got := ClaudeRegistrations(machine(home), t.TempDir()); len(got) != 0 {
		t.Errorf("a server that is no rta is registered as one: %+v", got)
	}
	writeClientFile(t, filepath.Join(home, ".claude.json"), `{"mcpServers": {"rta": {"command": "rta", "env": {"A": "1"},
		"args": ["kv", "exec", "PGPASSWORD=db", "token", "--", "rta", "mcp", "serve", "--as", "claude"]}}}`)
	got := ClaudeRegistrations(machine(home), t.TempDir())
	if len(got) != 1 || !got[0].Managed() || !slices.Equal(got[0].Env, []string{"A", "PGPASSWORD", "the variable of token"}) {
		t.Errorf("registrations = %+v", got)
	}
	writeClientFile(t, filepath.Join(home, ".claude.json"), `{"mcpServers": {"rta": {"command": "rta",
		"args": ["kv", "exec", "`+"ghp_"+strings.Repeat("aB3d", 9)+`", "--", "rta", "mcp", "serve"]}}}`)
	if got := ClaudeRegistrations(machine(home), t.TempDir()); len(got) != 1 || !slices.Equal(got[0].Env, []string{"a variable"}) {
		t.Errorf("a value where the name of an entry goes: %+v", got)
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
