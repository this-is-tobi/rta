package audit

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// madeUp is a client no release of one is: what the readers and the fixes do with how a
// client writes its servers comes from its entry, and from nothing else.
var madeUp = &aicli.Client{
	Name: "made-up", Label: "Made Up", HomeDir: ".made-up",
	Configs: []aicli.Config{{Path: "a.json"}, {Path: "b.json"},
		{Path: "a.json", Place: aicli.InProject, Above: true}},
	MCP: &aicli.MCP{Key: "tools.servers", OlderKey: "tools", AddTo: "~/.made-up/a.json",
		Form: aicli.Form{Local: "here", Remote: "there", OneList: true, Env: "variables"},
		Refs: []aicli.Ref{aicli.RefBraces}},
}

func serversOf(t *testing.T, c *aicli.Client, body string) map[string]serverDecl {
	t.Helper()
	var doc any
	if err := json.Unmarshal([]byte(body), &doc); err != nil {
		t.Fatal(err)
	}
	var servers []serverDecl
	collectServers(doc, c.MCP.Form, &servers)
	found := map[string]serverDecl{}
	for _, d := range servers {
		found[d.name] = d
	}
	return found
}

func TestAServerIsFoundInTheFormItsClientWritesIt(t *testing.T) {
	body := `{"tools": {
		"servers": {
			"local": {"type": "here", "command": ["npx", "-y", "svc"], "variables": {"MODE": "1"}},
			"unsaid": {"command": ["svc"]},
			"remote": {"type": "there", "url": "https://x/mcp", "headers": {"X-Team": "a"}}},
		"older": {"type": "here", "command": ["old"]},
		"calls": {"type": "there", "url": "https://old/mcp"}},
		"formatter": {"tidy": {"command": ["tidy", "-w"], "variables": {"MODE": "2"}}}}`
	found := serversOf(t, madeUp, body)
	if d := found["local"]; d.command != "npx" || !slices.Equal(d.args, []string{"-y", "svc"}) || d.env["MODE"] != "1" {
		t.Errorf("the local server reads as %+v", d)
	}
	if d := found["remote"]; d.url != "https://x/mcp" || d.headers["X-Team"] != "a" {
		t.Errorf("the remote server reads as %+v", d)
	}
	if found["unsaid"].command != "svc" || found["older"].command != "old" || found["calls"].url != "https://old/mcp" {
		t.Errorf("found %+v", found)
	}
	if _, taken := found["tidy"]; taken || len(found) != 5 {
		t.Errorf("a program that is no server is taken for one: %+v", found)
	}
	// Another client does not start what is written so, and neither is one said to be here.
	if other := serversOf(t, clientNamed(t, "cursor"), body); other["local"].command != "" || other["older"].command != "" {
		t.Errorf("a client with another form starts %+v", other)
	}
}

// Of two files the later is what the client goes by, and of two places in one file the
// one it writes today.
func TestOfTwoEntriesTheOneTheClientGoesByIsFirst(t *testing.T) {
	home, wd := t.TempDir(), t.TempDir()
	here := func(as string) string { return `{"type": "here", "command": ["` + as + `"]}` }
	user := filepath.Join(home, ".made-up")
	writeClientFile(t, filepath.Join(user, "a.json"),
		`{"tools": {"svc": `+here("a-old")+`, "timeout": 5, "servers": {"svc": `+here("a")+`}}}`)
	writeClientFile(t, filepath.Join(user, "b.json"),
		`{"tools": {"svc": `+here("b-old")+`, "servers": {"svc": `+here("b")+`}}}`)
	writeClientFile(t, filepath.Join(filepath.Dir(wd), "a.json"), `{"tools": {"servers": {"svc": `+here("above")+`}}}`)
	writeClientFile(t, filepath.Join(wd, "a.json"), `{"tools": {"servers": {"svc": `+here("project")+`}}}`)
	found, unread := DeclaredAs(madeUp, machine(home), wd, "svc")
	var got []string
	for _, d := range found {
		got = append(got, d.Server.Command)
	}
	if want := []string{"project", "above", "b", "b-old", "a", "a-old"}; !slices.Equal(got, want) || len(unread) != 0 {
		t.Errorf("read %v, want %v (unread %v)", got, want, unread)
	}
	// Beside the servers of the older place are the client's settings, one of them by
	// the name of the place that took over.
	for _, name := range []string{"timeout", "servers"} {
		if found, _ := DeclaredAs(madeUp, machine(home), wd, name); len(found) != 0 {
			t.Errorf("a setting is read as the server %s: %+v", name, found)
		}
	}
}

// What an entry has in the client's own spelling is as much of it as in anybody's: a
// server that is put back is whole, and what cannot be is named.
func TestAnEntryInAClientsOwnFormIsReadWhole(t *testing.T) {
	read := func(body string) Declared {
		var entry map[string]any
		if err := json.Unmarshal([]byte(body), &entry); err != nil {
			t.Fatal(err)
		}
		return declaredIn(entry, madeUp.MCP, false)
	}
	local := read(`{"type": "here", "command": ["svc", "-a"], "variables": {"MODE": "1"}, "cwd": "/x", "disabled": true}`)
	if s := local.Server; s.Command != "svc" || !slices.Equal(s.Args, []string{"-a"}) || !slices.Equal(s.Env, []string{"MODE=1"}) {
		t.Errorf("the local entry reads as %+v", s)
	}
	if !local.Off || !slices.Equal(local.Lost, []string{"cwd"}) || len(local.holds) != 0 {
		t.Errorf("off %v, lost %v, holds %v", local.Off, local.Lost, local.holds)
	}
	if odd := read(`{"type": "here", "command": ["svc", 1]}`); len(odd.holds) != 1 {
		t.Errorf("an argument that is no text goes unsaid: %+v", odd)
	}
	remote := read(`{"type": "there", "url": "https://x/mcp"}`)
	if remote.Server.URL != "https://x/mcp" || remote.Server.Transport != "" {
		t.Errorf("the remote entry reads as %+v", remote.Server)
	}
}

// A header that names a variable is as much of the entry as the address is. One that
// holds a credential, of whatever shape, is named and is in no entry that is made
// again, which would have it on a command line.
func TestAHeaderIsOfTheEntryUnlessItHoldsACredential(t *testing.T) {
	value := "correct-" + "horse"
	d := declaredIn(map[string]any{"type": "there", "url": "https://x/mcp", "headers": map[string]any{
		"X-Team": "a", "Authorization": "Bearer {env:T}", "X-Api-Key": value,
	}}, madeUp.MCP, false)
	if want := []string{"Authorization: Bearer {env:T}", "X-Team: a"}; !slices.Equal(d.Server.Sent, want) {
		t.Errorf("sent %q, want %q", d.Server.Sent, want)
	}
	if !slices.Equal(d.Lost, []string{"the header X-Api-Key"}) {
		t.Errorf("lost %q", d.Lost)
	}
}

// An edit to paste is written as the file has it: a client whose file has the program
// and its arguments in one list has no other place for either.
func TestAnEditToALaunchIsWrittenInTheClientsOwnForm(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	f := agentFile{label: madeUp.Label, path: "a.json", client: madeUp}
	key, rta := "API_"+"TOKEN", rtaPath()
	for _, tc := range []struct {
		what, command string
		want          [][]string
	}{
		{"started by itself", `["npx", "-y", "svc"]`, [][]string{
			{"npx", "-y", "svc@1.2.3"},
			{rta, "kv", "exec", "API_TOKEN=x-api-token", "--", "npx", "-y", "svc"}}},
		{"through rta", `["/opt/rta", "kv", "exec", "other", "--", "npx", "-y", "svc"]`, [][]string{
			{"/opt/rta", "kv", "exec", "other", "--", "npx", "-y", "svc@1.2.3"},
			{"/opt/rta", "kv", "exec", "other", "API_TOKEN=x-api-token", "--", "npx", "-y", "svc"}}},
	} {
		value := "pretend-" + "value-1"
		d := serversOf(t, madeUp, `{"tools": {"servers": {"x": {"type": "here", "command": `+tc.command+
			`, "variables": {"`+key+`": "`+value+`"}}}}}`)["x"]
		var r agentReport
		gradeServers(&r, f, []serverDecl{d})
		var bodies strings.Builder
		for _, fix := range r.fixes {
			bodies.WriteString(fix.body + "\n")
		}
		for _, line := range tc.want {
			if want := `"command": [` + f.quoted(line...) + `]`; !strings.Contains(bodies.String(), want) {
				t.Errorf("%s: no fix has\n%s\nin\n%s", tc.what, want, bodies.String())
			}
		}
		if strings.Contains(bodies.String(), `"args"`) || strings.Contains(bodies.String(), value) {
			t.Errorf("%s: %s", tc.what, bodies.String())
		}
		if rows := r.TableFor(plugin.SurfaceCLI, true); !slices.ContainsFunc(rows.Rows, func(row []string) bool {
			return strings.Contains(strings.Join(row, " "), key+" in its variables block")
		}) {
			t.Errorf("%s: no row names the block as the file does: %v", tc.what, rows.Rows)
		}
	}
}
