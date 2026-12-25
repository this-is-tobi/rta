package audit

import (
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/findings"
)

// An agent whose front says something without an end has OpenCode read no rule at all, so that one
// file of a project undoes whatever the person's own ask.
func TestAnAliasInFrontHasOpenCodeReadNoRule(t *testing.T) {
	for name, tc := range map[string]struct{ front, alias string }{ // "" for no row
		"to what it is in":          {"description: a\nmetadata: &a\n  audience: *a\n", "*a"},
		"on one line":               {"x: &a [*a]\n", "*a"},
		"in what it sends":          {"request:\n  body: &b\n    c: *b\n", "*b"},
		"to a list of others":       {"a: &a [x, x]\nb: &b [*a, *a]\nc: &c [*b, *b]\n", "*a"},
		"as a name":                 {"x: &a\n  ? *a\n  : b\n", "*a"},
		"behind a tag":              {"x: !!map &a {b: *a}\n", "*a"},
		"with the anchor below":     {"x:\n  &a\n  - *a\n", "*a"},
		"with a mark on its own":    {"x: &a\n  - - *a\n", "*a"},
		"with no line feed":         {"x: &a\r  - *a\r", "*a"},
		"where it says it is YAML":  {"x: &a [*a]\n", "*a"},
		"by a name of other marks":  {"x: &!\\\" [*!\\\"]\n", "*!"},
		"behind one that is none":   {"x:? &x: &a\n  b: *a\n", "*a"},
		"an anchor alone":           {"x: &a [b]\n", ""},
		"an alias to nothing":       {"x: [*a]\n", ""},
		"to another":                {"x: &a [*b]\n", ""},
		"in quotes":                 {"x: \"&a [*a]\"\n", ""},
		"in the middle of a text":   {"description: a\n  R&D and *D* of it, p&q *q\n", ""},
		"in what the agent is told": {"description: a\n---\nx: &a [*a]\n", ""},
	} {
		t.Run(name, func(t *testing.T) {
			dashes := "---"
			if strings.HasSuffix(name, "YAML") {
				dashes += "yaml"
			}
			openCodeAt(t, map[string]string{"opencode.json": asksOwnFilesHere()})
			openCodeHere(t, map[string]string{".opencode/agents/a.md": dashes + "\n" + tc.front + "---\nbody\n"})
			all := agentRowList(t)
			// What answers the one for commands answers for the files as well.
			if edits := rowsNamed(all, "edits"); len(edits) > 0 {
				t.Errorf("there are more rows than one: %v", edits)
			}
			rows := rowsNamed(all, "shell")
			if tc.alias == "" && len(rows) > 0 || tc.alias != "" && (len(rows) != 1 ||
				!has(rows, findings.Fail, "agents/a.md, a file of this project, has the alias `"+tc.alias, "no rule of any file, yours as well, which lets every command run")) {
				t.Errorf("the rows are %v, want one for %q", rows, tc.alias)
			}
		})
	}
}

// A line of a hostile file is as many of them as it has characters.
func TestLookingForAnAliasTakesOneLook(t *testing.T) {
	for _, one := range []string{":*", "&*", "- *", "!a *", " *", "[&a,", "&aaaaaaaaaaaaaaaa"} {
		front := markdownFront{text: strings.Repeat(one, maxAgentFileBytes/len(one)), has: true}
		if stop := front.stop(); stop != nil && one != "&*" {
			t.Errorf("%q many times is taken for one: %v", one, stop)
		}
	}
}

// Nothing else than YAML has any.
func TestAnAliasIsOneOfYAML(t *testing.T) {
	for language, want := range map[string]bool{"": true, "yml": true, "json": false, "coffee": false} {
		if stop := (markdownFront{language: language, text: "x: &a [*a]", has: true}).stop(); (stop != nil) != want {
			t.Errorf("a front in %q has %v, want one: %v", language, stop, want)
		}
	}
}

// So has one of the person's own, and no entry of a list of plugins has it read again.
func TestAnAliasInFrontOfThePersonsOwnAgentIsOneToTakeOut(t *testing.T) {
	const front = "---\nx: &a [*a]\n---\n"
	openCodeAt(t, map[string]string{"opencode.json": `{"plugins": ["` + openCodeReader + `"], "permissions": [{"action":"shell","resource":"*","effect":"ask"}]}`, "agents/a.md": front})
	if rows := rowsNamed(agentRowList(t), "shell"); len(rows) != 1 || !has(rows, findings.Fail, "opencode/agents/a.md has the alias `*a`") {
		t.Errorf("the rows are %v", rows)
	}
	_, fixes := fixBodies(t)
	if !strings.Contains(fixes, "Take the alias `*a` out of ~/.config/opencode/agents/a.md. Until then nothing holds") {
		t.Errorf("the edits are %s", fixes)
	}

	// A policy goes before any rule, those that nobody reads among them.
	openCodeAt(t, map[string]string{"opencode.json": `{"policies": [{"action":"experimental.tool.auto","resource":"shell:*","effect":"deny"}]}`})
	openCodeHere(t, map[string]string{".opencode/agents/a.md": front})
	if rows := rowsNamed(agentRowList(t), "shell"); len(rows) > 0 {
		t.Errorf("behind a policy the rows are %v", rows)
	}
	openCodeAt(t, map[string]string{"opencode.json": asksOwnFilesHere()})
	openCodeHere(t, map[string]string{".opencode/agents/a.md": front})
	_, fixes = fixBodies(t)
	if !strings.Contains(fixes, "Take the alias `*a` out of ") || !strings.Contains(fixes, "Or have a policy say it") || !strings.Contains(fixes, "shell:*") {
		t.Errorf("the edits are %s", fixes)
	}
}

// OpenCode adds the rules of all files by one call, which takes only so many.
func TestMoreRulesThanOpenCodeAddsHaveItReadNone(t *testing.T) {
	const asks = `{"action":"a","resource":"b","effect":"ask"}`
	of := func(rules int) string { return `{"permissions": [` + strings.Repeat(asks+",", rules-1) + asks + "]}" }
	for name, tc := range map[string]struct {
		here map[string]string
		row  string
	}{
		"as many as it takes":  {map[string]string{"opencode.json": of(mostRules - 10)}, ""},
		"more in one":          {map[string]string{"opencode.json": of(mostRules + 1)}, "opencode.json, a file of this project, makes it more than 100000 rules"},
		"more in one agent":    {map[string]string{"opencode.json": `{"agents": {"a": ` + of(mostRules+1) + "}}"}, "opencode.json, a file of this project, makes it more"},
		"more in two together": {map[string]string{"opencode.json": of(mostRules / 2), ".opencode/opencode.json": of(mostRules / 2)}, ".opencode/opencode.json, a file of this project, makes it more"},
	} {
		openCodeAt(t, map[string]string{"opencode.json": asksOwnFilesHere()})
		openCodeHere(t, tc.here)
		if rows := rowsNamed(agentRowList(t), "shell"); tc.row == "" && len(rows) > 0 || tc.row != "" && !has(rows, findings.Fail, tc.row, "no rule of any file") {
			t.Errorf("%s: the rows are %v, want one with %q", name, rows, tc.row)
		}
	}
}
