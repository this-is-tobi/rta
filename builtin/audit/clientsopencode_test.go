package audit

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/pkg/findings"
)

// openCodeAt is a home whose OpenCode has files, by their name under its directory, and
// that directory. Each is read by its owner alone, so that only what is in it is found.
func openCodeAt(t *testing.T, files map[string]string) string {
	t.Helper()
	home := fakeHome(t, nil)
	dir := clientNamed(t, "opencode").HomeIn(machine(home))
	for name, body := range files {
		writeClientFile(t, filepath.Join(dir, name), body)
	}
	t.Chdir(t.TempDir())
	return dir
}

func has(rows [][]string, status string, parts ...string) bool {
	return slices.ContainsFunc(rows, func(row []string) bool {
		line := strings.Join(row, " ")
		return row[1] == status && !slices.ContainsFunc(parts, func(part string) bool { return !strings.Contains(line, part) })
	})
}

// OpenCode goes by disabled where it keeps its servers today and by enabled where an
// older release did. A server somebody turned off with the other is one it uses.
func TestAServerTurnedOffInAWordOpenCodeDoesNotReadIsSaidToBeOn(t *testing.T) {
	openCodeAt(t, map[string]string{"opencode.json": `{"mcp": {
	  "servers": {
	    "wrong": {"type": "local", "command": ["svc"], "enabled": false},
	    "wrong-url": {"type": "remote", "url": "https://x.example/mcp", "enabled": false},
	    "right": {"type": "local", "command": ["svc"], "disabled": true},
	    "both": {"type": "local", "command": ["svc"], "disabled": true, "enabled": false}},
	  "older-wrong": {"type": "local", "command": ["svc"], "disabled": true},
	  "older-right": {"type": "local", "command": ["svc"], "enabled": false}}}`})
	rows := agentRowList(t)
	for name, want := range map[string][]string{
		"wrong":       {"`\"enabled\": false`", "off there is `\"disabled\": true`"},
		"wrong-url":   {"`\"enabled\": false`", "off there is `\"disabled\": true`"},
		"older-wrong": {"`\"disabled\": true`", "off there is `\"enabled\": false`"},
	} {
		of := slices.DeleteFunc(slices.Clone(rows), func(row []string) bool { return row[0] != name })
		if len(of) != 1 || !has(of, findings.Warn, append(want, "on, though")...) {
			t.Errorf("%s has %v, want a row that says it is on", name, of)
		}
	}
	for _, row := range rows {
		if slices.Contains([]string{"right", "both", "older-right"}, row[0]) {
			t.Errorf("a server that is off is said to be on: %v", row)
		}
	}
}

// What is graded in the others' files is graded in OpenCode's, in the words its file
// has for it, wherever in it a server is declared.
func TestOpenCodesServersAreGraded(t *testing.T) {
	openCodeAt(t, map[string]string{"opencode.jsonc": `{
	  // what I use
	  "mcp": {
	    "timeout": 5000,
	    "servers": {
	      "held": {"type": "local", "command": ["svc", "--stdio"], "environment": {"API_TOKEN": "` + tokenValue + `"}},
	      "line": {"type": "local", "command": ["svc", "--api-key", "` + tokenValue + `"]},
	      "called": {"type": "remote", "url": "https://x.example/mcp", "headers": {"Authorization": "Bearer ` + tokenValue + `"}},
	      "clear": {"type": "remote", "url": "http://x.example/mcp"},
	      "fetched": {"type": "local", "command": ["npx", "-y", "svc"]},
	      "named": {"type": "local", "command": ["svc"], "environment": {"API_TOKEN": "{env:API_TOKEN}", "DB_PASSWORD": "{file:~/.db}"}},
	      "named-line": {"type": "local", "command": ["svc", "--api-key", "{env:API_KEY}"]},
	      "named-url": {"type": "remote", "url": "https://x.example/mcp?api_key={env:API_KEY}"},
	      "misnamed": {"type": "local", "command": ["svc"], "environment": {"API_TOKEN": "${env:SVC_TOKEN}"}},
	    },
	    "older": {"type": "local", "command": ["svc"], "environment": {"API_TOKEN": "` + tokenValue + `"}, "enabled": true},
	  },
	  "formatter": {"tidy": {"command": ["npx", "-y", "tidy"], "environment": {"API_TOKEN": "x"}}},
	  "lsp": {"gopls": {"command": ["npx", "-y", "gopls"]}},
	}`})
	rows := agentRowList(t)
	for _, want := range [][]string{
		{findings.Fail, "held ", "launched with API_TOKEN in its environment block"},
		{findings.Fail, "older ", "launched with API_TOKEN in its environment block"},
		{findings.Fail, "line ", "--api-key in its arguments"},
		{findings.Fail, "called ", "called with Authorization in its headers block"},
		{findings.Fail, "clear ", "plain http://"},
		{findings.Fail, "misnamed ", "as a reference OpenCode does not expand"},
		{findings.Warn, "fetched ", "`npx svc`"},
	} {
		if !has(rows, want[0], want[1:]...) {
			t.Errorf("no %s row for %q in %v", want[0], want[1:], rows)
		}
	}
	for _, name := range []string{"named", "named-line", "named-url", "tidy", "gopls", "timeout", "servers"} {
		if slices.ContainsFunc(rows, func(row []string) bool { return row[0] == name && row[1] != findings.OK }) {
			t.Errorf("%s has a row, in %v", name, rows)
		}
	}
	if strings.Contains(joined(rows), tokenValue) {
		t.Error("a value is repeated")
	}
}

// A repository can bring the file, and so can a directory above it.
func TestOpenCodesProjectFilesAreGradedFromTheRootDown(t *testing.T) {
	openCodeAt(t, nil)
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	below := filepath.Join(wd, "src", "cmd")
	if err := os.MkdirAll(below, 0o755); err != nil {
		t.Fatal(err)
	}
	held := func(name string) string {
		return clientNamed(t, "opencode").MCP.Block(name, aicli.Server{Command: "svc", Env: []string{"API_TOKEN=" + tokenValue}})
	}
	writeClientFile(t, filepath.Join(wd, "opencode.json"), held("top"))
	writeClientFile(t, filepath.Join(wd, ".opencode", "opencode.jsonc"), held("hidden"))
	writeClientFile(t, filepath.Join(below, "opencode.json"), held("here"))
	t.Chdir(below)
	rows := agentRowList(t)
	for _, name := range []string{"top ", "hidden ", "here "} {
		if !has(rows, findings.Fail, name, "API_TOKEN") {
			t.Errorf("no row for %s in %v", name, rows)
		}
	}
}

// A file that does not parse is one OpenCode leaves out whole, and one whose servers
// nobody graded. It is said, and the others are graded.
func TestAnOpenCodeFileThatDoesNotParseIsSaid(t *testing.T) {
	dir := openCodeAt(t, map[string]string{
		"opencode.json":  `{"mcp": {"servers": {"held": {"type": "local", "command": ["svc"], "environment": {"API_TOKEN": "` + tokenValue + `"}}`,
		"opencode.jsonc": clientNamed(t, "opencode").MCP.Block("fine", aicli.Server{Command: "npx", Args: []string{"svc"}}),
	})
	rows := agentRowList(t)
	if !has(rows, findings.Unchecked, "opencode.json ", "servers and credentials were not graded") || !has(rows, findings.Warn, "overall", "1 check could not run") {
		t.Errorf("the file goes unsaid: %v", rows)
	}
	if !has(rows, findings.Warn, "fine ", "`npx svc`") {
		t.Errorf("the other file is not graded: %v", rows)
	}
	home, _ := os.UserHomeDir()
	wd, _ := os.Getwd()
	if _, unread := Registrations(home, wd); len(unread) != 1 || unread[0].File != filepath.Join(dir, "opencode.json") {
		t.Errorf("unread = %+v", unread)
	}
	if strings.Contains(joined(rows), tokenValue) {
		t.Error("a value is repeated")
	}
}

// A value that is moved into the environment is read there by a server that was started
// before, and one that is missing there is empty with nothing said. Whoever moves one
// is told, wherever the value was.
func TestMovingAValueOutOfOpenCodesFileSaysWhereItIsReadThen(t *testing.T) {
	environment := clientNamed(t, "opencode").MCP.Environment
	for _, part := range []string{"`opencode service restart`", "not set", "empty value", "commands its agent runs"} {
		if !strings.Contains(environment, part) {
			t.Errorf("%q does not say %q", environment, part)
		}
	}
	for name, server := range map[string]string{
		"environment": `{"type": "local", "command": ["svc"], "environment": {"API_TOKEN": "$SECRET"}}`,
		"command":     `{"type": "local", "command": ["svc", "--api-key", "$SECRET"]}`,
		"headers":     `{"type": "remote", "url": "https://x.example/mcp", "headers": {"Authorization": "Bearer $SECRET"}}`,
		"url":         `{"type": "remote", "url": "https://x.example/mcp?api_key=$SECRET"}`,
		"a reference": `{"type": "local", "command": ["svc"], "environment": {"API_TOKEN": "$SVC_TOKEN"}}`,
	} {
		t.Run(name, func(t *testing.T) {
			server = strings.ReplaceAll(server, "$SECRET", tokenValue)
			openCodeAt(t, map[string]string{"opencode.json": `{"mcp": {"servers": {"svc": ` + server + `}}}`})
			_, fix := fixBodies(t)
			if strings.Count(fix, inJSON(t, " "+environment+".")) != 1 || !strings.Contains(fix, "{env:") {
				t.Errorf("the edit reads %s", fix)
			}
			if strings.Contains(fix, tokenValue) {
				t.Error("the value reached the edit")
			}
		})
	}
}
