package audit

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/pkg/findings"
)

// A pattern that names no program can let every command run as well as one for all of them:
// what fits it is what the agent writes.
func TestAPatternAnyCommandCanBeWrittenForIsAShell(t *testing.T) {
	for pattern, open := range map[string]bool{
		"*e*": true, "*sh *": true, "* --version": true, "b?sh *": true, "p* *": true, "c*": true, "/bin/*sh *": true,
		"*/python3 *": true, "/bin/sh *": true, "env bash *": true, "sudo bash *": true, "exec sh -c *": true, "/usr/bin/env node *": true, "python? -c *": true,
		"git *": false, "g* status": false, "go test *": false, "env FOO=1 make *": false, "sudo make *": false, "python3 -m pytest *": false,
		"./b?sh.txt": false, "pg_dump *": false, "ls": false,
	} {
		t.Run(pattern, func(t *testing.T) {
			openCodeAt(t, map[string]string{"opencode.json": fmt.Sprintf(`{"permissions": [
				{"action": "shell", "resource": "*", "effect": "ask"}, {"action": "shell", "resource": %q, "effect": "allow"},
				{"action": "edit", "resource": "*", "effect": "ask"}]}`, pattern)})
			rows := rowsNamed(agentRowList(t), "shell")
			if !open {
				if len(rows) > 0 {
					t.Errorf("a rule about some commands is one for all: %v", rows)
				}
				return
			}
			if len(rows) != 1 || !has(rows, findings.Fail, strings.TrimSuffix(pattern, " *"), "any command, which includes every tool") {
				t.Errorf("the rows are %v, want one that names %q", rows, pattern)
			}
			if _, fix := fixBodies(t); !strings.Contains(fix, "or take it out: what you say of every command goes for it then") {
				t.Errorf("the edits are %s", fix)
			}
		})
	}
}

// Nothing in a rule for the programs of a directory says that it is one for any program, so the
// row does, and the edit names one of them.
func TestARuleForTheProgramsOfADirectorySaysWhyItIsAShell(t *testing.T) {
	for resource, want := range map[string]string{
		"./scripts/*":             "a path that goes on with `..` names any program there is",
		"sudo .venv/bin/*":        "a path that goes on with `..` names any program there is",
		"* && git status":         "any command can be written so that this fits it",
		"FOO=\\\"$BAR\\\" make *": "any command can be written so that this fits it",
	} {
		openCodeAt(t, map[string]string{"opencode.json": `{"permissions": [{"action": "shell", "resource": "*", "effect": "ask"}, {"action": "shell", "resource": "` + resource + `", "effect": "allow"}]}`})
		if rows := rowsNamed(agentRowList(t), "shell"); len(rows) != 1 || !has(rows, findings.Fail, want) {
			t.Errorf("%s has %v, want %q", resource, rows, want)
		}
		_, fix := fixBodies(t)
		if names := strings.Contains(fix, "name the program it is there for, as `./scripts/build *` does"); names != strings.HasPrefix(want, "a path") {
			t.Errorf("the edit for %s reads %s", resource, fix)
		}
	}
}

// And one that a later rule asks about again lets nothing.
func TestAWidePatternThatIsAskedAboutAgainIsNoShell(t *testing.T) {
	for _, pattern := range []string{"*e*", "b?sh *"} {
		openCodeAt(t, map[string]string{"opencode.json": fmt.Sprintf(`{"permissions": [
			{"action": "shell", "resource": %q, "effect": "allow"}, {"action": "shell", "resource": "*", "effect": "ask"}]}`, pattern)})
		if rows := rowsNamed(agentRowList(t), "shell"); len(rows) > 0 {
			t.Errorf("%s: the rows are %v", pattern, rows)
		}
	}
}

// A rule for one kind of file lets the agent write whichever of OpenCode's own is of it.
func TestARuleForOneKindOfFileIsAWayRound(t *testing.T) {
	for pattern, open := range map[string]bool{
		"*.ts": true, "*.js": true, "*.md": true, "*.json": true, "*.jsonc": true, "*SKILL.md": true, "*.go": false, "docs/*": false,
		".opencode/commands/*": true, ".opencode/skills/*": true, ".agents/skills/*": true, ".claude/skills/*": true,
	} {
		openCodeAt(t, map[string]string{"opencode.json": fmt.Sprintf(`{"permissions": [
			{"action": "*", "resource": "*", "effect": "ask"}, {"action": "edit", "resource": %q, "effect": "allow"}]}`, pattern)})
		if rows := rowsNamed(agentRowList(t), "edits"); len(rows) > 0 != open {
			t.Errorf("%s: the rows are %v, want one: %v", pattern, rows, open)
		}
	}
}

// OpenCode puts the home in for a ~ or a $HOME that a rule for paths begins with, and its own
// directory is there. A file outside a project is asked about by its directory as well.
func TestARuleForTheHomeIsAWayRound(t *testing.T) {
	const outside = `{"action": "external_directory", "resource": "*", "effect": "ask"}`
	for name, tc := range map[string]struct {
		rules string
		open  bool
	}{
		"all of it":                   {`{"action": "edit", "resource": "~/**", "effect": "allow"}`, true},
		"by its variable":             {`{"action": "edit", "resource": "$HOME/.config/*", "effect": "allow"}`, true},
		"by it and the other mark":    {`{"action": "edit", "resource": "$HOME\\.config\\opencode\\plugins\\*", "effect": "allow"}`, true},
		"by ~ and the other mark":     {`{"action": "edit", "resource": "~\\.config\\opencode\\plugins\\*", "effect": "allow"}`, false},
		"nothing that ends there":     {`{"action": "edit", "resource": "~/.config/opencode/opencode.json/", "effect": "allow"}`, false},
		"another part of it":          {`{"action": "edit", "resource": "~/work/*", "effect": "allow"}`, false},
		"another name that begins so": {`{"action": "edit", "resource": "~x/*", "effect": "allow"}`, false},
		"where outside is asked":      {`{"action": "edit", "resource": "~/**", "effect": "allow"}, ` + outside, false},
		"and let there again":         {`{"action": "edit", "resource": "~/**", "effect": "allow"}, ` + outside + `, {"action": "external_directory", "resource": "~/*", "effect": "allow"}`, true},
		"of a command":                {`{"action": "*", "resource": "~/**", "effect": "allow"}`, false},
	} {
		openCodeAt(t, map[string]string{"opencode.json": `{"permissions": [{"action": "shell", "resource": "*", "effect": "ask"},
			{"action": "edit", "resource": "*", "effect": "ask"}, ` + tc.rules + `]}`})
		if rows := rowsNamed(agentRowList(t), "edits"); len(rows) > 0 != tc.open {
			t.Errorf("%s: the rows are %v, want one: %v", name, rows, tc.open)
		}
	}
	// So has an agent of a file of its own.
	openCodeAt(t, map[string]string{"opencode.json": `{"permissions": [{"action": "*", "resource": "*", "effect": "ask"}, {"action": "external_directory", "resource": "*", "effect": "allow"}]}`,
		"agents/a.md": "---\npermissions:\n  - {action: edit, resource: '~/**', effect: allow}\n---\n"})
	if rows := rowsNamed(agentRowList(t), "edits"); len(rows) != 1 {
		t.Errorf("the rows are %v, want one for the agent", rows)
	}
}

// What an agent asks outside of the project and what it asks about the file are two questions to
// one list, which is everybody's rules and its own behind them. So one of its own opens a file
// together with one of everybody's, whichever of the two it is.
func TestAnAgentsRuleAndEverybodysOpenAFileTogether(t *testing.T) {
	rule := func(action, resource, effect string) string {
		return fmt.Sprintf(`{"action": %q, "resource": %q, "effect": %q}`, action, resource, effect)
	}
	asksAll := `{"permissions": [` + rule("*", "*", "ask") + `]}`
	const plugins = "~/.config/opencode/plugins/*"
	file := func(everybodys, agents string) string {
		return `{"permissions": [` + rule("*", "*", "ask") + ", " + everybodys + `], "agents": {"build": {"permissions": [` + agents + `]}}}`
	}
	for name, tc := range map[string]struct {
		own, here string
		row, fix  string // "" for no row
	}{
		"outside is the agent's":  {"", file(rule("edit", plugins, "allow"), rule("external_directory", "*", "allow")), "of the agent build", "Take the rule for `external_directory` out of that agent"},
		"the file is the agent's": {"", file(rule("external_directory", "*", "allow"), rule("edit", plugins, "allow")), "of the agent build", ""},
		"the file is the person's": {`{"permissions": [` + rule("*", "*", "ask") + ", " + rule("edit", "~/*", "allow") + `]}`,
			`{"agents": {"build": {"permissions": [` + rule("external_directory", "*", "allow") + `]}}}`, "of the agent build", ""},
		"outside is everybody's in a project's": {`{"permissions": [` + rule("*", "*", "ask") + ", " + rule("edit", "~/*", "allow") + `]}`,
			`{"permissions": [` + rule("external_directory", "*", "allow") + `]}`, "a file of this project,", ""},
		"and is asked by the agent":        {"", file(rule("external_directory", "*", "allow")+", "+rule("edit", plugins, "ask"), rule("external_directory", "*", "ask")+", "+rule("edit", plugins, "allow")), "", ""},
		"the file is asked by the agent":   {"", file(rule("edit", plugins, "allow"), rule("external_directory", "*", "allow")+", "+rule("edit", "/*", "ask")), "", ""},
		"another file":                     {"", file(rule("edit", "~/notes/*", "allow"), rule("external_directory", "*", "allow")), "", ""},
		"another place":                    {"", file(rule("edit", plugins, "allow"), rule("external_directory", "/no/home/*", "allow")), "", ""},
		"everybody's asked behind the one": {"", file(rule("edit", plugins, "allow")+", "+rule("edit", "*lugins/*", "ask"), rule("external_directory", "*", "allow")), "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			own := map[string]string{"opencode.json": asksAll}
			if tc.own != "" {
				own["opencode.json"] = tc.own
			}
			openCodeAt(t, own)
			openCodeHere(t, map[string]string{"opencode.json": tc.here})
			rows := rowsNamed(agentRowList(t), "edits")
			if tc.row == "" {
				if len(rows) > 0 {
					t.Errorf("the rows are %v, want none", rows)
				}
				return
			}
			if len(rows) != 1 || !has(rows, findings.Warn, tc.row) {
				t.Errorf("the rows are %v, want one with %q", rows, tc.row)
			}
		})
	}
	openCodeAt(t, map[string]string{"opencode.json": file(rule("edit", plugins, "allow"), rule("external_directory", "*", "allow"))})
	if _, fix := fixBodies(t); !strings.Contains(fix, "Take the rule for `external_directory` out of that agent") {
		t.Errorf("the edits are %s", fix)
	}
}

// The questions the edits print are about every one of the files.
func TestTheEditCoversEveryFileOfOpenCodesOwn(t *testing.T) {
	c := openCodeIn(aicli.Env{Home: "/nobody/ada"}, t.TempDir())
	rules := append([]openCodeRule{{action: "*", resource: "*", effect: "allow"}}, askOwnFiles...)
	if _, open := c.letsOwnFiles(rules); open {
		t.Error("one of them can still be written")
	}
	for i := range askOwnFiles {
		if _, open := c.letsOwnFiles(slices.Delete(slices.Clone(rules), i+1, i+2)); !open {
			t.Errorf("%s asks about nothing that the others do not", askOwnFiles[i].resource)
		}
	}
}

// OpenCode has it that a path is the same in capitals on macOS, and so has a rule for it.
func TestAPathIsMatchedAsItsMachineHasIt(t *testing.T) {
	rules := func(action, resource, effect string) []openCodeRule {
		return []openCodeRule{{action: "*", resource: "*", effect: "ask"}, {action: action, resource: resource, effect: effect}}
	}
	for name, tc := range map[string]struct {
		rules            []openCodeRule
		action, resource string
		mac, linux       bool
	}{
		"a file to read":        {rules("read", "*.ENV", "allow"), "read", ".env", true, false},
		"a file to write":       {rules("edit", "OpenCode.json", "allow"), "edit", "opencode.json", true, false},
		"one from outside":      {rules("external_directory", "/ETC/*", "allow"), "external_directory", "/etc/hosts", true, false},
		"a command":             {rules("shell", "GIT *", "allow"), "shell", "git push", false, false},
		"as the file is called": {rules("read", "*.env", "allow"), "read", ".env", true, true},
	} {
		for mac, want := range map[bool]bool{true: tc.mac, false: tc.linux} {
			c := openCodeConfig{anyCase: mac, tried: new(int)}
			if _, got := c.ruling(tc.rules, tc.action).leaves(text(tc.resource), anyRule); got != want {
				t.Errorf("%s, any case %v: %v, want %v", name, mac, got, want)
			}
		}
	}
	// A policy goes by the same.
	refuses := openCodeFile{policies: []openCodeRule{{action: "tool.use", resource: "READ:*.ENV", effect: "deny"}}}
	for _, mac := range []bool{true, false} {
		c := openCodeConfig{anyCase: mac, tried: new(int), files: []openCodeFile{refuses}}
		if _, got := c.ruling(rules("read", "*", "allow"), "read").leaves(text(".env"), anyRule); got == mac {
			t.Errorf("any case %v: let is %v", mac, got)
		}
	}
}
