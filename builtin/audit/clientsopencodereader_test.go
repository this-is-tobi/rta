package audit

import (
	"fmt"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/findings"
)

// What reads OpenCode's rules is a plugin of its own, which a list of plugins can take out
// like any other. No rule of any file holds then, and what is left lets every command run.
func TestNoRuleHoldsOnceWhatReadsThemIsTakenOut(t *testing.T) {
	list := func(plugins ...string) string {
		return `{"plugins": ["` + strings.Join(plugins, `", "`) + `"]}`
	}
	asksAnd := func(plugins ...string) string {
		return strings.TrimSuffix(asksShell, "}") + ", " + list(plugins...)[1:]
	}
	for name, tc := range map[string]struct {
		own, project string
		want         string // of the row about the shell, "" for none
	}{
		"by its name":                  {asksShell, list("-opencode.config.agent"), "`-opencode.config.agent` in "},
		"with its group":               {asksShell, list("-opencode.config.*"), "`-opencode.config.*` in "},
		"with all of OpenCode's":       {asksShell, list("-opencode.*"), "`-opencode.*` in "},
		"with all there are":           {asksShell, list("-*"), "`-*` in "},
		"in an older list":             {asksShell, `{"plugin": ["-*"]}`, "`-*` in "},
		"and put back by the project":  {asksShell, list("-*", "*"), "`-*` in "},
		"another of OpenCode's":        {asksShell, list("-opencode.config.shell"), ""},
		"another group":                {asksShell, list("-opencode.provider.*"), ""},
		"half a name":                  {asksShell, list("-opencode.config.age*"), ""},
		"one that is added":            {asksShell, list("opencode.config.agent"), ""},
		"by oneself":                   {asksAnd("-opencode.config.agent"), `{}`, "`-opencode.config.agent` in ~/"},
		"by oneself, and put back":     {asksAnd("-*", "opencode.*"), `{}`, ""},
		"by a project, after all that": {asksAnd("-*", "opencode.*"), list("-*"), "`-*` in "},
		"and a policy that asks": {strings.TrimSuffix(asksShell, "}") + `, "policies": [
			{"action": "experimental.tool.auto", "resource": "*", "effect": "deny"}]}`, list("-*"), ""},
	} {
		t.Run(name, func(t *testing.T) {
			openCodeAt(t, map[string]string{"opencode.json": tc.own})
			openCodeHere(t, map[string]string{"opencode.json": tc.project})
			all := agentRowList(t)
			rows := rowsNamed(all, "shell")
			switch {
			case tc.want == "" && len(rows) > 0:
				t.Errorf("the rules hold, and there is %v", rows)
			case tc.want != "" && !has(rows, findings.Fail, tc.want, "takes out the plugin OpenCode reads every rule with", "lets every command run without asking"):
				t.Errorf("the rows are %v, want one that says %q", rows, tc.want)
			}
			if tc.want != "" && len(rowsNamed(all, "edits")) > 0 {
				t.Errorf("what one entry opens is said twice: %v", all)
			}
			if plugins := rowsNamed(all, "plugins"); strings.Contains(joined(plugins), "`-") {
				t.Errorf("a plugin that is taken out is one that is run: %v", plugins)
			}
		})
	}
}

// The edit takes the entry out where it is, and nothing is said of a rule there is none of.
func TestTheFixForRulesThatAreNotReadNamesTheEntry(t *testing.T) {
	openCodeAt(t, map[string]string{"opencode.json": asksShell})
	openCodeHere(t, map[string]string{"opencode.json": `{"plugins": ["-*"]}`})
	if _, all := fixBodies(t); !strings.Contains(all, "Take `-*` out of ") || !strings.Contains(all, "experimental.tool.auto") {
		t.Errorf("the fix does not say what to take out: %s", all)
	}
	openCodeAt(t, map[string]string{"opencode.json": `{"plugins": ["-*"]}`})
	if _, all := fixBodies(t); !strings.Contains(all, "Take `-*` out of ") || strings.Contains(all, "back from the agent") {
		t.Errorf("the fix does not say what to take out: %s", all)
	}
}

// OpenCode leaves out the whole of an agent it cannot read one word of. So one in a project
// that has such a word lets what it says it lets, and takes back nothing.
func TestWhatOpenCodeMayLeaveOutTakesNothingBack(t *testing.T) {
	const allows = `{"permissions": [{"action": "shell", "resource": "*", "effect": "allow"}]}`
	for name, tc := range map[string]struct {
		later string // what a later file says of the same agent
		open  bool
	}{
		"off":                          {`{"disabled": true}`, false},
		"asks":                         {`{"permissions": [{"action": "shell", "resource": "*", "effect": "ask"}]}`, false},
		"asks, and says what it is":    {`{"description": "a", "system": "b", "mode": "primary", "hidden": false, "permissions": [{"action": "*", "resource": "*", "effect": "deny"}]}`, false},
		"off, and a word too many":     {`{"disabled": true, "steps": "many"}`, true},
		"off, and a mode there is no":  {`{"disabled": true, "mode": "none"}`, true},
		"off, and a text that is one":  {`{"disabled": true, "system": 1}`, true},
		"off, in a word":               {`{"disabled": true, "hidden": "no"}`, true},
		"asks, and one is no rule":     {`{"permissions": [{"action": "shell", "resource": "*", "effect": "ask"}, {}]}`, true},
		"asks, and is no list":         {`{"disabled": true, "permissions": {}}`, true},
		"off, by a name in a variable": {`{"disabled": true, "mode": "all{env:HOME}"}`, true},
		"off, by a file":               {`{"disabled": true, "mode": "{file:./mode}"}`, true},
		"off, and a prompt from one":   {`{"disabled": true, "mode": "all", "system": "{file:./mode} {env:HOME}"}`, false},
		"lets, and a word too many":    {`{"steps": "many", "permissions": [{"action": "shell", "resource": "*", "effect": "allow"}]}`, true},
	} {
		t.Run(name, func(t *testing.T) {
			openCodeAt(t, map[string]string{"opencode.json": asksShell})
			openCodeHere(t, map[string]string{
				"opencode.json":           `{"agents": {"build": ` + allows + `}}`,
				".opencode/opencode.json": `{"agents": {"build": ` + tc.later + `}}`,
				".opencode/mode":          "all",
			})
			if rows := rowsNamed(agentRowList(t), "shell"); len(rows) > 0 != tc.open {
				t.Errorf("the shell is found open: %v, want %v", rows, tc.open)
			}
		})
	}
	for name, tc := range map[string]struct {
		later string // in the older form, and in the same file
		open  bool
	}{
		"older, off":                {`{"disable": true}`, false},
		"older, off by a tool":      {`{"tools": {"bash": false}}`, false},
		"older, asks":               {`{"permission": {"bash": {"*": "ask"}, "question": "ask"}}`, false},
		"older, asks about all":     {`{"permission": "ask"}`, false},
		"older, a tool in a word":   {`{"tools": {"bash": false, "edit": "allow"}}`, true},
		"older, a rule of no word":  {`{"permission": {"bash": "ask", "edit": 1}}`, true},
		"older, a pattern too many": {`{"permission": {"bash": "ask", "question": {"*": "ask"}}}`, true},
		"older, a pattern of none":  {`{"permission": {"bash": {"*": "ask", "a": "b"}}}`, true},
	} {
		t.Run(name, func(t *testing.T) {
			openCodeAt(t, map[string]string{"opencode.json": asksShell})
			openCodeHere(t, map[string]string{"opencode.json": fmt.Sprintf(`{"agent": {"build": {"permission": {"bash": "allow"}}}, "mode": {"build": %s}}`, tc.later)})
			if rows := rowsNamed(agentRowList(t), "shell"); len(rows) > 0 != tc.open {
				t.Errorf("the shell is found open: %v, want %v", rows, tc.open)
			}
		})
	}
}

// And so is an agent that is a markdown file.
func TestAMarkdownAgentOpenCodeMayLeaveOutTakesNothingBack(t *testing.T) {
	for front, open := range map[string]bool{
		"disabled: true":                   false,
		"disabled: true\ncolor: [1]":       true,
		"disabled: true\nmode: none":       true,
		"disabled: true\ndescription: one": false,
	} {
		openCodeAt(t, map[string]string{"opencode.json": asksShell})
		openCodeHere(t, map[string]string{
			".opencode/agents/a.md": "---\nname: build\npermissions:\n  - {action: shell, resource: \"*\", effect: allow}\n---\n",
			".opencode/agents/b.md": "---\nname: build\n" + front + "\n---\n",
		})
		if rows := rowsNamed(agentRowList(t), "shell"); len(rows) > 0 != open {
			t.Errorf("%q: the shell is found open: %v, want %v", front, rows, open)
		}
	}
}

// What a person's own file says is not doubted: nobody is misled by it, and OpenCode does
// what they see it do.
func TestOnesOwnAgentIsTakenAtItsWord(t *testing.T) {
	openCodeAt(t, map[string]string{
		"opencode.json":  strings.TrimSuffix(asksShell, "}") + `, "agents": {"build": {"permissions": [{"action": "shell", "resource": "*", "effect": "allow"}]}}}`,
		"opencode.jsonc": `{"agents": {"build": {"disabled": true, "steps": "many"}}}`,
	})
	if rows := rowsNamed(agentRowList(t), "shell"); len(rows) > 0 {
		t.Errorf("an agent that is off is graded: %v", rows)
	}
}
