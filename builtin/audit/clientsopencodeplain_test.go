package audit

import (
	"fmt"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/findings"
)

// What is read as plain has one meaning to every reader of YAML, and what is refused has two, or
// is one that nobody has to write.
func TestAPlainFrontIsReadAndNoOther(t *testing.T) {
	for front, want := range map[string]string{
		"": `{}`, "# mine\n\n": `{}`,
		"a: b\n\nc: 1 # d\ne: 0.5\nf: true\n":                    `{"a":"b","c":1,"e":0.5,"f":true}`,
		"a: \"b: \\\"c\\\" #\\n\" # d\n'e f': 'it''s'\n":         `{"a":"b: \"c\" #\n","e f":"it's"}`,
		"a:\n  \"*\": ask\n  git log*: allow\n  'b': deny\nc:\n": `{"a":{"*":"ask","git log*":"allow","b":"deny"},"c":null}`,
		"a:\n  - b: c\n    d: e\n  - f\ng:\n- h\n- {i: j}\n":     `{"a":[{"b":"c","d":"e"},"f"],"g":["h",{"i":"j"}]}`,
		"a: {b: c, \"d\": [e, 'f'], g: {}} # h\n":                `{"a":{"b":"c","d":["e","f"],"g":{}}}`,
		"a: Use it so: b # c\nd: [x, https://e.example/f]\n":     `{"a":"Use it so: b # c","d":["x","https://e.example/f"]}`,
		"a:\r\n  b: c\r\n":                     `{"a":{"b":"c"}}`,
		"a: 2nd look\nb: v1.2\nc: caf\u00e9\n": `{"a":"2nd look","b":"v1.2","c":"caf` + "\u00e9" + `"}`,

		// A pattern is a text whatever it is made of, for the wildcard or the slash in it.
		"a: /bin/*\nb: ./*\nc: ~/*\nd: .*\ne: /*\nf: 0?\ng: 1/2\nh: $0\n/a/*: b\n~/0: c\n": `{"a":"/bin/*","b":"./*","c":"~/*","d":".*","e":"/*","f":"0?","g":"1/2","h":"$0","/a/*":"b","~/0":"c"}`,
		"a: [/*, 0*]\nb: {c: ./0/*, /*: d}\n":                                              `{"a":["/*","0*"],"b":{"c":"./0/*","/*":"d"}}`,

		// What an agent is there for and is told, whatever it says.
		"description: |\n  Use: it\n\n    - so # x\n\"a\nprompt: >-\n x\nb: c\n":   "",
		"description: |\n  Use: it\n\n    - so # x\n  \"a\nprompt: >-\n x\nb: c\n": `{"description":"","prompt":"","b":"c"}`,
		"b: c\ndescription: >+\n  tools\n# d\n":                                    `{"b":"c","description":""}`,
		"description: |\n    a\n  b\nc: d\n":                                       "", "description: |\n  a\n# b\n  c\n": "", "description: |\n # b\n  c\n": "", "description: |\n# b\n  c\n": "", "description: |\n    \n  c\n": "",
		"description: |\n": "", "description: |\nb: c\n": "", "description: |2\n  a\n": "", "description: | # a\n  b\n": "", "a:\n  description: |\n    b\n": "", "name: |\n  b\n": "",

		// A number to one reader and a text or a date to another, and what is yes to some.
		"a: 2024-01-01\nb: 12:30\nc: 0x1\nd: ~\ne: yes\nf: 010\ng: .5\nh: 1e3\ni: null\nj: 1_0\n": `{"a":null,"b":null,"c":null,"d":null,"e":null,"f":null,"g":null,"h":null,"i":null,"j":null}`,

		"a: =\nb: <<\nc: 1,000\nd: 1.2.3\ne: ...a\n": "", "a: =\nb: <<\nc: 1,000\nd: 1.2.3\n": `{"a":null,"b":null,"c":null,"d":null}`, "=: a\n": "", "~: a\n": "",
		"<<: {a: b}\n": "", "a: &b c\n": "", "a: *b\n": "", "a: !!str b\n": "", "!!str a: b\n": "", "a: |\n  b\n": "", "a: >-\n  b\n": "",
		"a: b\na: c\n": "", "a: {b: c, b: d}\n": "", "a: [b: c]\n": "", "a: [b, c,]\n": "", "a: {b}\n": "", "a: {b: c\n": "", "a: {b: c} d\n": "", "a: [b,\n  c]\n": "",
		"a:\tb\n": "", "a: b\rc: d\n": "", "a: b\n  c\n": "", "a: \"b\n  c\"\n": "", "a: \"\\x62\"\n": "", "a: \"\\\n": "", "a: 'b\n": "", "a: 'b' c\n": "", "a: \"b\"#c\n": "",
		"? a\n: b\n": "", "1: a\n": "", "true: a\n": "", "a : b\n": "", "a:b\n": "", "- a\n": "", " a: b\n": "", "a:\n    b: c\n  d: e\n": "", "a:\n  b: c: d\n": "", "a-b: c: d\n": "",
		"a:\n  - - b\n": "", "a:\n  -\n": "", "a: b: c\n  # d\n": "", "a: b: c\u00a0\n": "", "...\na: b\n": "", "... a: b\n": "", "__proto__: a\n": "", "a: {__proto__: b}\n": "",
		"a: \u2028b\n": "", "a: \ufeffb\n": "", "a": "", "a: " + strings.Repeat("[", 20) + strings.Repeat("]", 20) + "\n": "",
	} {
		says, ok := readPlain(front, true)
		var parts []string
		for _, m := range says.list {
			parts = append(parts, inQuotes(m.key)+":"+string(m.value))
		}
		if got := "{" + strings.Join(parts, ",") + "}"; ok != (want != "") || ok && got != want {
			t.Errorf("%q is read as %s, %v, want %s", front, got, ok, want)
		}
	}
	// OpenCode reads one of these a second time only between two lines that have nothing else.
	if _, ok := readPlain("a: b: c\n", false); ok {
		t.Error("a front that is no YAML is taken for one")
	}
}

// OpenCode leaves out the whole of an agent that has a word in another form than it knows, or a
// front that it has another reading of. So one that lets something lets it, and one that takes
// something back does so only where the front has a single meaning and each word its form.
func TestWhatAFrontTakesBackIsBelievedWhereItIsPlain(t *testing.T) {
	const allows = "permission:\n  bash: allow\n"
	for name, tc := range map[string]struct {
		later         string // the front of a later file for the same agent
		open, doubted bool   // that the shell is found open, and that a row says it was not graded
	}{
		"asks":                       {later: "permission:\n  bash: ask\n"},
		"asks, all that it can say":  {later: "description: a\nmode: subagent\nmodel: any\nvariant: high\ntemperature: 0.1\ntop_p: 1\nsteps: 5\nhidden: false\ncolor: \"#ff0000\"\npermission:\n  bash: ask\n"},
		"asks, a colour by its name": {later: "color: accent\npermission:\n  bash: ask\n"},
		"off":                        {later: "disable: true\n"},
		"off, today's":               {later: "disabled: true\nmodel: a/b#high\ndescription: Use it: here\nrequest: {headers: {a: b}, body: {c: 1}}\n"},

		"a date for a text":        {later: "description: 2024-01-01\npermission:\n  bash: ask\n", open: true},
		"a time for one":           {later: "description: 12:30\npermission:\n  bash: ask\n", open: true},
		"yes for one":              {later: "description: yes\npermission:\n  bash: ask\n", open: true},
		"nothing for one":          {later: "description: ~\npermission:\n  bash: ask\n", open: true},
		"a number for one":         {later: "description: 1\npermission:\n  bash: ask\n", open: true},
		"a text for a number":      {later: "temperature: warm\npermission:\n  bash: ask\n", open: true},
		"half a step":              {later: "steps: 0.5\npermission:\n  bash: ask\n", open: true},
		"no step":                  {later: "steps: 0\npermission:\n  bash: ask\n", open: true},
		"a colour there is no":     {later: "color: mauve\npermission:\n  bash: ask\n", open: true},
		"a word that is not known": {later: "colour: red\npermission:\n  bash: ask\n", open: true},
		"a model today's has not":  {later: "disabled: true\nmodel: any\n", open: true},
		"a header that is no text": {later: "disabled: true\nrequest: {headers: {a: 1}}\n", open: true},
		"yes for true":             {later: "disable: yes\n", open: true},
		"a name that is a number":  {later: "name: 0x1\npermission:\n  bash: ask\n", open: true},

		"asks, a text on more lines":  {later: "description: |\n  Which tool to use\npermission:\n  bash: ask\n"},
		"a text that goes on":         {later: "description: a\n  b\npermission:\n  bash: ask\n", open: true, doubted: true},
		"a merged entry":              {later: "<<: {description: a}\npermission:\n  bash: ask\n", open: true, doubted: true},
		"an anchor":                   {later: "description: &a b\npermission:\n  bash: ask\n", open: true, doubted: true},
		"a tag":                       {later: "permission:\n  bash: !!str ask\n", open: true, doubted: true},
		"a name with a tag":           {later: "!!str disable: true\n", open: true, doubted: true},
		"a name by its numbers":       {later: "\"\\x64isabl\\x65\": true\n", open: true, doubted: true},
		"nothing about what it may":   {later: "description: a\n  b\nmodel: a/b\n", open: true},
		"what is not of those at all": {later: "description: a\n  b\nmode: all\n", open: true, doubted: true},
		"only what it is there for":   {later: "description: >\n  Say in which mode, and name the tools\n", open: true},
	} {
		t.Run(name, func(t *testing.T) {
			openCodeAt(t, map[string]string{"opencode.json": asksShell})
			openCodeHere(t, map[string]string{
				".opencode/agent/build.md":  "---\n" + allows + "---\n",
				".opencode/agents/build.md": "---\n" + tc.later + "---\n",
			})
			rows := agentRowList(t)
			if shell := rowsNamed(rows, "shell"); len(shell) > 0 != tc.open {
				t.Errorf("the shell is found open: %v, want %v", shell, tc.open)
			}
			if unread := rowsNamed(rows, "agents"); len(unread) > 0 != tc.doubted || tc.doubted && !has(unread, findings.Unchecked, "not graded", "agents/build.md") {
				t.Errorf("what is said of how it was read is %v, want one: %v", unread, tc.doubted)
			}
		})
	}
}

// asksOwnFilesHere are the person's own rules, which ask about everything that the edits of the
// audit have them ask about.
func asksOwnFilesHere(more ...string) string {
	rules := []string{`{"action":"shell","resource":"*","effect":"ask"}`}
	for _, rule := range askOwnFiles {
		rules = append(rules, fmt.Sprintf(`{"action":%q,"resource":%q,"effect":%q}`, rule.action, rule.resource, rule.effect))
	}
	return `{"permissions": [` + strings.Join(append(rules, more...), ",") + `]}`
}

// A rule holds whatever its pattern is made of, in quotes or not.
func TestARuleInFrontHoldsWithNoQuotes(t *testing.T) {
	for _, tc := range []struct{ action, resource, row string }{
		{"shell", "/bin/*", "shell"}, {"shell", "./*", "shell"}, {"shell", "/*", "shell"},
		{"edit", "~/*", "edits"}, {"edit", ".*", "edits"}, {"edit", "/*", "edits"}, {"read", "/*", "env files"},
	} {
		for _, form := range []string{
			"permissions:\n  - action: %s\n    resource: %s\n    effect: allow\n", "permissions: [{action: %s, resource: %s, effect: allow}]\n",
			"permissions:\n  - action: %s\n    resource: \"%s\"\n    effect: allow\n",
		} {
			openCodeAt(t, map[string]string{"opencode.json": asksOwnFilesHere()})
			openCodeHere(t, map[string]string{".opencode/agents/run.md": "---\ndescription: Runs it\n" + fmt.Sprintf(form, tc.action, tc.resource) + "---\n"})
			if rows := rowsNamed(agentRowList(t), tc.row); len(rows) != 1 {
				t.Errorf("%s, %s in %q: the rows are %v, want one", tc.action, tc.resource, form, rows)
			}
		}
	}
}

// Nor does such a front take back what it lets itself.
func TestAFrontNobodyReadsForSureTakesNothingBackFromItself(t *testing.T) {
	const lets, another = "permission:\n  bash:\n    \"*\": allow\n", "description: a\n  b\n"
	for name, tc := range map[string]struct {
		front string
		open  bool
	}{
		"it asks after all":             {lets + "    \"?*\": ask\n", false},
		"it asks, and is not plain":     {another + lets + "    \"?*\": ask\n", true},
		"it is turned off":              {"disable: true\n" + lets, false},
		"it is turned off, not plainly": {another + "disable: true\n" + lets, true},
	} {
		openCodeAt(t, map[string]string{"opencode.json": asksShell})
		openCodeHere(t, map[string]string{".opencode/agents/build.md": "---\n" + tc.front + "---\n"})
		if rows := rowsNamed(agentRowList(t), "shell"); len(rows) > 0 != tc.open {
			t.Errorf("%s: the shell is found open: %v, want %v", name, rows, tc.open)
		}
	}
}

// Two files are about one agent only where both have its name. One that OpenCode calls something
// else is let what it says, whatever the other takes back.
func TestAnAgentIsTheOneOpenCodeCallsSo(t *testing.T) {
	const allows, asks = "permission:\n  bash: allow\n", `{"agent": {"NAME": {"permission": {"bash": "ask"}}}}`
	for name, tc := range map[string]struct {
		file, front string // of the one that lets
		later       string // the name of the one that asks
		open        bool
	}{
		"by its file":            {"a.md", "", "a", false},
		"by its name":            {"a.md", "name: b\n", "b", false},
		"by its name and a file": {"a.md", "name: b\n", "a", true},
		"by a name of nothing":   {"a.md", "name: \"\"\n", "a", true},
		"by a number":            {"a.md", "name: 12\n", "12", true},
		"by a date":              {"a.md", "name: 2024-01-01\n", "2024-01-01", true},
		"by a date, or its file": {"a.md", "name: 2024-01-01\n", "a", true},
		"by a tag":               {"a.md", "name: !!str b\n", "b", true},
		"with a backslash":       {`b\c.md`, "", `b\\c`, true},
		"with a slash for it":    {`b\c.md`, "", "b/c", false},
	} {
		t.Run(name, func(t *testing.T) {
			openCodeAt(t, map[string]string{"opencode.json": asksShell})
			root := openCodeHere(t, map[string]string{".opencode/agents/" + tc.file: "---\n" + tc.front + allows + "---\n"})
			openCodeHere(t, map[string]string{"sub/.opencode/opencode.json": strings.Replace(asks, "NAME", tc.later, 1)})
			t.Chdir(root + "/sub")
			rows := rowsNamed(agentRowList(t), "shell")
			if len(rows) > 0 != tc.open {
				t.Errorf("the shell is found open: %v, want %v", rows, tc.open)
			}
		})
	}
}

// The rules of an agent of the person's own that has a name with nothing in it are its own.
func TestAnAgentWithNoNameHasRulesOfItsOwn(t *testing.T) {
	openCodeAt(t, map[string]string{"opencode.json": `{"permissions": [{"action": "shell", "resource": "*", "effect": "ask"}],
	  "agents": {"": {"permissions": [{"action": "shell", "resource": "*", "effect": "allow"}]}}}`})
	if rows := rowsNamed(agentRowList(t), "shell"); !has(rows, findings.Fail, `a rule of the agent "(no name)" in`) {
		t.Errorf("the rows are %v", rows)
	}
}
