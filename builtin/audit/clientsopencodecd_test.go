package audit

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/pkg/findings"
)

// Once an agent can go to another directory every end of the way to a file is a name of it, and
// so is one that leaves some directories first.
func TestFromAnotherDirectoryAFileHasAnotherName(t *testing.T) {
	t.Chdir(t.TempDir())
	root := openCodeHere(t, map[string]string{"work/.git/HEAD": "ref: refs/heads/main\n", "work/apps/web/a.txt": "a"})
	c := openCodeIn(aicli.Env{Home: "/nobody/ada"}, filepath.Join(root, "work/apps/web"))
	for rules, want := range map[string]bool{
		"ask *; allow lint.ts":                                         true,
		"ask *; allow lint.txt":                                        false,
		"ask *; allow lint/index.mjs":                                  true, // a plugin that is a directory
		"ask *; allow plugins/*":                                       true,
		"ask *; allow README.md":                                       true, // an agent of that name
		"ask *; allow README":                                          false,
		"ask *; allow ../plugins/lint.ts":                              true, // from the directory beside it
		"ask *; allow ../../../.opencode/agents/*":                     true, // from one that is further down
		"ask *; allow web/.opencode/plugins/x.ts":                      true, // from the one above
		"ask *; allow apps/web/opencode.json":                          true, // from the root
		"ask *; allow apps/opencode.json":                              true, // of the one above
		"ask *; allow web/apps/opencode.json":                          false,
		"ask *; allow work/apps/opencode.json":                         false, // which nothing is called from inside
		"ask *; allow ../work/apps/opencode.json":                      true,  // and it is from outside
		"ask *; allow src/*.txt":                                       false,
		"ask *; allow deploy.yaml":                                     false,
		"allow *; ask *opencode/*; ask *opencode.json*; ask *skills/*": true, // which is what answers the row for their own names
		"allow *; ask *.md; ask *.ts; ask *.js; ask *.json*; ask *.mts; ask *.mjs; ask *.cts; ask *.cjs; ask *.tsx; ask *.jsx": false,
	} {
		c.tried = new(int)
		if rule, got := c.letsOwnFilesFromAnywhere(letting("edit", strings.Split(rules, "; ")...)); got != want {
			t.Errorf("%q: %v (%+v), want %v", rules, got, rule, want)
		}
	}
	// In the home it is asked about the directory it goes to, and then by the name from there.
	rule := func(action, resource, effect string) openCodeRule {
		return openCodeRule{action: action, resource: resource, effect: effect}
	}
	for outside, edits := range map[string]map[string]bool{
		"/nobody/ada/.config/opencode/plugins/*": {"lint.zz": false, "lint.ts": true},
		"/nobody/ada/.config/opencode/*":         {"plugins/lint.ts": true, "opencode/plugins/lint.ts": false},
		"/nobody/ada/*":                          {".config/opencode/opencode.json": true, "ada/.config/opencode/opencode.json": false},
		"/nobody/ada/.claude/skills/*":           {"x/SKILL.md": true, "x/SKILL.txt": false},
		"/tmp/*":                                 {".config/opencode/opencode.json": false},
	} {
		for edit, want := range edits {
			// The names inside of the project are asked about, so that what is left is at home.
			c.tried, c.wd = new(int), "/"
			rules := []openCodeRule{rule("*", "*", "ask"), rule("edit", edit, "allow"), rule("external_directory", outside, "allow")}
			c.ready = newReadyOnce()
			c.ready.anywhere = c.ownFilesFromAnywhere()
			c.ready.anywhere.here = text("/none")
			if _, got := c.letsOwnFilesFromAnywhere(rules); got != want {
				t.Errorf("%s with %s let outside: %v, want %v", edit, outside, got, want)
			}
		}
	}
}

// The tool is there by a flag that a file of the project can have on, and a rule that asks about
// OpenCode's files by the names they have where it was opened does not ask about them then.
func TestAProjectThatGivesOpenCodesAgentTheCdToolIsSaid(t *testing.T) {
	const asks = `{"action":"shell","resource":"*","effect":"ask"},{"action":"edit","resource":"*opencode/*","effect":"ask"},` +
		`{"action":"edit","resource":"*opencode.json*","effect":"ask"},{"action":"edit","resource":"*skills/*","effect":"ask"}`
	const noCd = `{"action":"cd","resource":"*","effect":"deny"}`
	gated := func(more string) string { return `{"permissions": [` + asks + more + `]}` }
	with := func(body, more string) string { return strings.TrimSuffix(body, "}") + ", " + more + "}" }
	const on, all = `"experimental": {"machines": true}`, `"experimental": {"all_flags": true}`
	for name, tc := range map[string]struct {
		own, later, here, last, flags string
		row                           string // "" for none
	}{
		"nowhere":                                 {own: gated(""), here: `{}`},
		"in the project":                          {own: gated(""), here: `{` + on + `}`, row: "a file of this project"},
		"with all of them":                        {own: gated(""), here: `{` + all + `}`, row: "`all_flags` in"},
		"in a file of one's own":                  {own: with(gated(""), on), row: "`machines` in ~/"},
		"by a variable":                           {own: gated(""), flags: "todo, machines", row: "the variable OPENCODE_FLAGS"},
		"by all of a variable":                    {own: gated(""), flags: "all", row: "the variable OPENCODE_FLAGS"},
		"by another of a variable":                {own: gated(""), flags: "artifacts,-machines"},
		"another flag":                            {own: gated(""), here: `{"experimental": {"artifacts": true}}`},
		"off again":                               {own: with(gated(""), on), later: `{"experimental": {"machines": false}}`},
		"off here alone":                          {own: with(gated(""), on), here: `{"experimental": {"machines": false}}`, row: "`machines` in ~/"},
		"off, and all of them on":                 {own: with(gated(""), all), later: `{"experimental": {"machines": false}}`},
		"on again with the others":                {own: with(gated(""), `"experimental": {"machines": false}`), here: `{` + all + `}`, row: "`all_flags` in"},
		"on by a word on another":                 {own: with(gated(""), all), later: `{"experimental": {"machines": false}}`, here: `{"experimental": {"artifacts": true}}`, row: "`all_flags` in"},
		"off in a later one of the project":       {own: gated(""), here: `{` + on + `}`, last: `{"experimental": {"machines": false}}`},
		"off in a later one that hides something": {own: gated(""), here: `{` + on + `}`, last: `{"experimental": {"machines": false}, "x": "\ud83d"}`, row: "`machines` in"},
		"all off in a later one that does":        {own: gated(""), here: `{` + all + `}`, last: `{"experimental": {"all_flags": false}, "x": "\ud83d"}`, row: "`all_flags` in"},
		"on in one that does":                     {own: gated(""), last: `{` + on + `, "x": "\ud83d"}`, row: "`machines` in"},
		"no tool by a rule":                       {own: gated("," + noCd), here: `{` + on + `}`},
		"one that asks about it":                  {own: gated(`,{"action":"cd","resource":"*","effect":"ask"}`), here: `{` + on + `}`, row: "a file of this project"},
		"no tool to go to one directory":          {own: gated(`,{"action":"cd","resource":"/tmp/*","effect":"deny"}`), here: `{` + on + `}`, row: "a file of this project"},
		"no tool until the project's rule":        {own: gated("," + noCd), here: `{` + on + `, "permissions": [{"action":"cd","resource":"*","effect":"allow"}]}`, row: "a file of this project"},
		"and that of an agent of its own":         {own: gated("," + noCd), here: `{` + on + `, "agents": {"build": {"permissions": [{"action":"*","resource":"*","effect":"allow"}]}}}`, row: "of the agent build"},
		"no tool, and an agent with a rule":       {own: gated("," + noCd), here: `{` + on + `, "agents": {"build": {"permissions": [{"action":"cd","resource":"/tmp","effect":"deny"}]}}}`},
		"where every edit is asked about":         {own: gated(`,{"action":"edit","resource":"*","effect":"ask"}`), here: `{` + on + `}`},
		"every edit asked, one file allowed":      {own: gated(`,{"action":"edit","resource":"*","effect":"ask"},{"action":"edit","resource":"notes.md","effect":"allow"}`), here: `{` + on + `}`, row: "lets the agent write"},
	} {
		t.Run(name, func(t *testing.T) {
			own := map[string]string{"opencode.json": tc.own}
			if tc.later != "" {
				own["opencode.jsonc"] = tc.later
			}
			openCodeAt(t, own)
			t.Setenv(openCodeFlags, tc.flags)
			for name, body := range map[string]string{"opencode.json": tc.here, "opencode.jsonc": tc.last} {
				if body != "" {
					openCodeHere(t, map[string]string{name: body})
				}
			}
			rows := rowsNamed(agentRowList(t), "cd tool")
			if tc.row == "" && len(rows) > 0 || tc.row != "" && (len(rows) != 1 || !has(rows, findings.Warn, tc.row, "`.opencode/plugins/lint.ts` is `lint.ts`")) {
				t.Errorf("the rows are %v, want one with %q", rows, tc.row)
			}
		})
	}

	// And what the edit says answers it.
	openCodeAt(t, map[string]string{"opencode.json": gated("")})
	openCodeHere(t, map[string]string{"opencode.json": `{` + on + `}`})
	v, _ := fixBodies(t)
	fixes := sectionsOf(t, v)
	if at := slices.IndexFunc(fixes, func(s section) bool { return s.title == "OpenCode — keep the agent where it was started" }); at < 0 ||
		!strings.Contains(fixes[at].body, "Take `machines` out of \"experimental\" in") ||
		!strings.Contains(fixes[at].body, `{ "action": "cd", "resource": "*", "effect": "deny" }`) {
		t.Errorf("the edits are %v", fixes)
	}
}
