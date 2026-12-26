package audit

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/findings"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// An agent can be a markdown file with its rules in front, and those go after the ones
// for every agent wherever they are written.
func TestTheRulesInFrontOfAnOpenCodeAgentAreRead(t *testing.T) {
	const allows = "permission:\n  bash: allow\n"
	front := func(yaml string) string { return "---\n" + yaml + "---\nReview what is there.\n" }
	// What is not of the plain kind has a row that says it was not graded, beside what it lets.
	doubted := []string{"a name in other quotes", "a name in quotes by itself", "a name behind a mark", "words behind a list",
		"a list of more lines", "another name before it", "a line that only it ends"}
	for name, tc := range map[string]struct {
		file, body string
		want       string // the agent the row names, "" for no row
	}{
		"older, allowed":               {"agents/build.md", front(allows), "build"},
		"older, in one word":           {"agents/build.md", front("permission: allow\n"), "build"},
		"older, a tool that is on":     {"agents/build.md", front("tools:\n  bash: true\n"), "build"},
		"older, the last decides":      {"agents/build.md", front("permission:\n  bash:\n    \"*\": allow\n    \"git push\": ask\n"), "build"},
		"older, asked":                 {"agents/build.md", front("permission:\n  bash: ask\n"), ""},
		"older, off":                   {"agents/build.md", front(allows + "disable: true\n"), ""},
		"today's":                      {"agents/build.md", front("permissions:\n- action: shell\n  resource: \"*\"\n  effect: allow\n"), "build"},
		"today's, asked":               {"agents/build.md", front("permissions: [{action: shell, resource: \"*\", effect: ask}]\n"), ""},
		"today's, off":                 {"agents/build.md", front("disabled: true\npermissions: [{action: shell, resource: \"*\", effect: allow}]\n"), ""},
		"today's beside an older":      {"agents/build.md", front("system: x\n" + allows), ""},
		"nothing about the shell":      {"agents/build.md", front("description: Reviews\n"), ""},
		"nothing in front":             {"agents/build.md", allows, ""},
		"a rule in the text":           {"agents/build.md", front("description: Reviews\n") + allows, ""},
		"an older place":               {"agent/build.md", front(allows), "build"},
		"a mode":                       {"modes/plan.md", front(allows), "plan"},
		"under another directory":      {"agents/team/lead.md", front(allows), "team/lead"},
		"a mode under a directory":     {"modes/team/lead.md", front(allows), ""},
		"what somebody installed":      {"agents/node_modules/x/lead.md", front(allows), ""},
		"another kind of file":         {"agents/build.txt", front(allows), ""},
		"by a name of its own":         {"agents/build.md", front("name: boss\n" + allows), "boss"},
		"a colon in what it is for":    {"agents/build.md", front("description: Reviews: all of it\n" + allows + "mode: primary\n"), "build"},
		"a colon after a comment":      {"agents/build.md", front("# mine\n\ndescription: Reviews: all of it\n" + allows), "build"},
		"a colon in a word of today's": {"agents/build.md", front("system: One: two\n" + allows), ""},
		"a name in quotes":             {"agents/build.md", front("description: a: b\n\"permission\":\n  bash: allow\n"), "build"},
		"a name in other quotes":       {"agents/build.md", front("description: &a b\n'permission': allow\n"), "build"},
		"a name in quotes by itself":   {"agents/build.md", front("description: &a b\n\"permission\": allow\n"), "build"},
		"a name behind a mark":         {"agents/build.md", front("description: a: b\n? permission\n: {bash: allow}\n"), "build"},
		"words behind a list":          {"agents/build.md", front("description: [New] all: of it\n\"permission\": allow\n"), "build"},
		"a list of more lines":         {"agents/build.md", front("tags: [a,\nb: c, d]\ndescription: a: b # c\n\"permission\": allow\n"), "build"},
		"a colon in a comment":         {"agents/build.md", front("description: a: b\npermission: allow # note: mine\n"), "build"},
		"another name before it":       {"agents/build.md", front("description: &a b\nallowed-tools: x\n" + allows), "build"},
		"a line that only it ends":     {"agents/build.md", front("mine: &a b\ndescription: \"b\"\rpermission: allow\n"), "build"},
		"lines of another system":      {"agents/build.md", strings.ReplaceAll(front(allows), "\n", "\r\n"), "build"},
		"nothing that closes it":       {"agents/build.md", "---\n" + allows, "build"},
		"a mark of its encoding":       {"agents/build.md", string(rune(0xfeff)) + front(allows), "build"},
	} {
		t.Run(name, func(t *testing.T) {
			openCodeAt(t, map[string]string{"opencode.json": asksShell})
			openCodeHere(t, map[string]string{filepath.Join(".opencode", tc.file): tc.body})
			rows := rowsNamed(agentRowList(t), "shell")
			want := []string{"a rule of the agent " + tc.want + " in", filepath.Base(tc.file) + ", a file of this project,", "every command run without asking"}
			if tc.want == "" && len(rows) > 0 || tc.want != "" && (len(rows) != 1 || !has(rows, findings.Fail, want...)) {
				t.Errorf("the rows are %v, want one of %q", rows, tc.want)
			}
			if unread := rowsNamed(agentRowList(t), "agents"); len(unread) > 0 != slices.Contains(doubted, name) {
				t.Errorf("what is said of how it was read is %v", unread)
			}
		})
	}
}

// Of what the files say of one agent, the last goes: the files of a directory, then its
// agents, then those of the next.
func TestAnOpenCodeAgentsFileGoesAfterTheConfigurationBesideIt(t *testing.T) {
	const allows, asks = "---\npermission:\n  bash: allow\n---\n", "---\npermission:\n  bash: ask\n---\n"
	build := func(effect string) string {
		return `{"permissions": [{"action": "shell", "resource": "*", "effect": "ask"}], "agents": {"build": {"permissions": [{"action": "shell", "resource": "*", "effect": "` + effect + `"}]}}}`
	}
	for name, tc := range map[string]struct {
		own, project map[string]string
		want         string // the file the row names, "" for no row
	}{
		"one of the person's own": {map[string]string{"opencode.json": asksShell, "agents/build.md": allows}, nil, "agents/build.md"},
		"after the file beside it": {map[string]string{"opencode.json": build("ask"), "opencode.jsonc": build("ask"), "agents/build.md": allows}, nil,
			"agents/build.md"},
		"stricter than the file beside it": {map[string]string{"opencode.json": build("allow"), "agents/build.md": asks}, nil, ""},
		"open wherever no project closes it": {map[string]string{"opencode.json": asksShell, "agents/build.md": allows},
			map[string]string{"opencode.json": build("ask")}, "agents/build.md"},
		"stricter than a project's": {map[string]string{"opencode.json": asksShell, "agents/build.md": asks},
			map[string]string{".opencode/agents/build.md": allows}, ".opencode/agents/build.md, a file of this project,"},
		"beside a project's configuration, where none is read": {map[string]string{"opencode.json": asksShell},
			map[string]string{"opencode.json": asksShell, "agents/build.md": allows}, ""},
		"a project's before a deeper one": {map[string]string{"opencode.json": asksShell},
			map[string]string{".opencode/agents/build.md": allows, "sub/.opencode/opencode.json": build("ask")}, ""},
		"a project's after one above": {map[string]string{"opencode.json": asksShell},
			map[string]string{".opencode/opencode.json": build("ask"), "sub/.opencode/agents/build.md": allows}, "sub/.opencode/agents/build.md, a file of this project,"},
	} {
		t.Run(name, func(t *testing.T) {
			openCodeAt(t, tc.own)
			wd := openCodeHere(t, tc.project)
			sub := filepath.Join(wd, "sub")
			if err := os.MkdirAll(sub, 0o755); err != nil {
				t.Fatal(err)
			}
			t.Chdir(sub)
			rows := rowsNamed(agentRowList(t), "shell")
			if tc.want == "" && len(rows) > 0 || tc.want != "" && (len(rows) != 1 || !has(rows, findings.Fail, "of the agent build in", tc.want)) {
				t.Errorf("the rows are %v, want one that names %q", rows, tc.want)
			}
		})
	}
	openCodeAt(t, map[string]string{"opencode.json": asksShell, "agents/build.md": "---json\n{\"permission\": {\"bash\": \"allow\"}}\n---\n"})
	if rows := agentRowList(t); !has(rows, findings.Fail, "shell ", "a rule of the agent build in ") {
		t.Errorf("rules in JSON are not read: %v", rows)
	}
	// The edit goes in a file that takes one, which an agent's is not.
	openCodeAt(t, map[string]string{"agents/calm.md": asks})
	_, fix := fixBodies(t)
	if _, rest, _ := strings.Cut(fix, "these go at the end of"); !strings.Contains(rest[:min(len(rest), 200)], "opencode.json") {
		t.Errorf("the edits are %s", fix)
	}
}

// A file or a directory that is there and cannot be read is a check that was tried and not
// made, which the command's exit status tells.
func TestAnOpenCodeAgentThatCannotBeOpenedIsAFailedCheck(t *testing.T) {
	const opens = "---\npermission:\n  bash: allow\n---\n"
	for name, tc := range map[string]struct{ body, shut, named string }{
		"longer than any one":   {body: opens + strings.Repeat("a", maxAgentFileBytes), named: ".opencode/agents/build.md"},
		"a file shut away":      {body: opens, shut: ".opencode/agents/build.md", named: ".opencode/agents/build.md"},
		"a directory shut away": {body: opens, shut: ".opencode/agents", named: ".opencode/agents"},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.shut != "" && os.Geteuid() == 0 {
				t.Skip("file modes do not deny the owner here")
			}
			openCodeAt(t, map[string]string{"opencode.json": asksShell})
			wd := openCodeHere(t, map[string]string{".opencode/agents/build.md": tc.body})
			if tc.shut != "" {
				path := filepath.Join(wd, tc.shut)
				if err := os.Chmod(path, 0); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = os.Chmod(path, 0o700) })
			}
			_, err := runClients(t.Context(), req(map[string]any{}).WithSurface(plugin.SurfaceCLI), testCatalog)
			answer, ok := incomplete(t, err, "audit.clients.incomplete").(view.Table)
			if !ok || len(rowsNamed(answer.Rows, "agents")) != 1 || !has(answer.Rows, findings.Warn, "agents ", "could not be read: ", tc.named+" ") {
				t.Errorf("the rows are %v", answer.Rows)
			}
		})
	}
}

// What rta could not read in front of an agent is said, since a rule there goes after
// everybody else's.
func TestAnOpenCodeAgentThatWasNotReadIsSaid(t *testing.T) {
	for name, body := range map[string]string{
		"an alias":             "---\npermission: &all\n  bash: allow\n---\n",
		"no yaml":              "---\npermission: {bash: allow\n---\n",
		"a mark and an anchor": "---\ndescription: &a b\n? permission\n: allow\n---\n",
		"another language":     "---toml\npermission.bash = \"allow\"\n---\n",
		"no mapping":           "---\n- permission\n---\n",
		"said twice":           "---\ndescription: a\ndescription: b\npermission:\n  bash: allow\n---\n",
		"too much in front":    "---\npermission:\n  bash: allow\n# " + strings.Repeat("a", maxFrontBytes) + "\n---\n",
	} {
		t.Run(name, func(t *testing.T) {
			openCodeAt(t, map[string]string{"opencode.json": asksShell})
			openCodeHere(t, map[string]string{".opencode/agents/build.md": body, ".opencode/agents/fine.md": "---\ndescription: Fine\n---\n"})
			rows := agentRowList(t)
			if len(rowsNamed(rows, "agents")) != 1 || !has(rows, findings.Unchecked, "agents ", "not graded", ".opencode/agents/build.md") {
				t.Errorf("the rows are %v", rows)
			}
			if line := joined(rows); strings.Contains(line, "fine.md") || strings.Count(line, "build.md") != 1 {
				t.Errorf("want the one that was not read, once: %s", line)
			}
		})
	}

	many := map[string]string{}
	for i := range mostAgentFiles + 1 {
		many[fmt.Sprintf(".opencode/agents/%03d.md", i)] = "---\ndescription: Fine\n---\n"
	}
	openCodeAt(t, map[string]string{"opencode.json": asksShell})
	openCodeHere(t, many)
	if rows := agentRowList(t); !has(rows, findings.Unchecked, "agents ", "not graded", "past the first 100 files of", ".opencode") {
		t.Errorf("more than are read, and no row says so: %v", rowsNamed(rows, "agents"))
	}

	openCodeAt(t, map[string]string{"opencode.json": asksShell})
	wd := openCodeHere(t, map[string]string{".opencode/opencode.json": `{}`})
	for i := range mostAgentFiles + 1 {
		if err := os.MkdirAll(filepath.Join(wd, ".opencode/agents", fmt.Sprint(i)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if rows := agentRowList(t); !has(rows, findings.Unchecked, "agents ", "not graded", ".opencode") {
		t.Errorf("more directories than are looked in, and no row says so: %v", rowsNamed(rows, "agents"))
	}

	// A directory that has itself in it is read once.
	few := map[string]string{}
	for i := range mostAgentFiles / 10 {
		few[fmt.Sprintf(".opencode/agents/%d.md", i)] = "---\ndescription: Fine\n---\n"
	}
	openCodeAt(t, map[string]string{"opencode.json": asksShell})
	wd = openCodeHere(t, few)
	if err := os.Symlink(filepath.Join(wd, ".opencode/agents"), filepath.Join(wd, ".opencode/agents/again")); err != nil {
		t.Fatal(err)
	}
	if rows := agentRowList(t); len(rowsNamed(rows, "agents")) > 0 {
		t.Errorf("the rows are %v", rows)
	}
}

// What is no character is another one to each reader, so what a rule takes back by it is not
// what stands there. Nobody writes one, in front of an agent as little as elsewhere.
func TestWhatIsNoCharacterInFrontOfAnAgentIsSaid(t *testing.T) {
	const allows = "---\npermissions:\n  - {action: shell, resource: \"*\", effect: allow}\n"
	for name, tc := range map[string]struct {
		front string
		says  string
	}{
		"bytes":          {"  - {action: shell, resource: \"*\", effect: ask}\ndescription: caf\xe9\n", "bytes that are no character"},
		"half of one":    {"  - {action: shell, resource: \"*\", effect: ask}\ndescription: \"" + escaped("d83d") + "\"\n", "half of a character"},
		"in what it is":  {"---\ncaf\xe9", ""},
		"nothing at all": {"description: caf\u00e9\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			openCodeAt(t, map[string]string{"opencode.json": asksShell})
			openCodeHere(t, map[string]string{".opencode/agents/a.md": allows + tc.front + "---\n"})
			rows := agentRowList(t)
			said := rowsNamed(rows, "configuration")
			if tc.says == "" && len(said) > 0 || tc.says != "" && (len(said) != 1 || !has(said, findings.Fail, tc.says, "agents/a.md, a file of this project,")) {
				t.Errorf("the rows are %v, want one that says %q", said, tc.says)
			}
			if len(rowsNamed(rows, "shell")) != 1 {
				t.Errorf("what it lets is not graded: %v", rows)
			}
		})
	}
}

// A file can be called anything, and a repository calls it that.
func TestAnOpenCodeAgentsFileIsNamedPlainly(t *testing.T) {
	const odd = "a\x1b[2J.md"
	for _, body := range []string{"---\npermission:\n  bash: allow\n---\n", "---\npermission: {bash: allow\n---\n"} {
		openCodeAt(t, map[string]string{"opencode.json": asksShell})
		openCodeHere(t, map[string]string{filepath.Join(".opencode/agents", odd): body})
		rows := agentRowList(t)
		if len(rowsNamed(rows, "shell"))+len(rowsNamed(rows, "agents")) != 1 || strings.Contains(joined(rows), "\x1b") {
			t.Errorf("the rows are %q", rows)
		}
		v, _ := fixBodies(t)
		for _, s := range sectionsOf(t, v) {
			if strings.Contains(s.title+s.body, "\x1b") {
				t.Errorf("an edit has it as it is: %q", s)
			}
		}
	}
}
