package audit

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/findings"
	"github.com/this-is-tobi/rta/pkg/view"
)

// openCodeHere writes files in the directory openCodeAt left the test in, which is the
// project, and is that directory.
func openCodeHere(t *testing.T, files map[string]string) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		writeClientFile(t, filepath.Join(wd, name), body)
	}
	return wd
}

// homeOf is the home that openCodeAt gave the test.
func homeOf(t *testing.T) string {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	return home
}

// section is one edit as `--fix` prints it.
type section struct{ title, body string }

func sectionsOf(t *testing.T, v view.View) []section {
	t.Helper()
	page, ok := v.(view.Sections)
	if !ok {
		t.Fatalf("want Sections, got %s", view.TypeOf(v))
	}
	var out []section
	for _, item := range page.Items {
		text, _ := item.View.(view.Text)
		out = append(out, section{item.Title, text.Body})
	}
	return out
}

// rowsNamed are the rows about what is called name.
func rowsNamed(rows [][]string, name string) [][]string {
	return slices.DeleteFunc(slices.Clone(rows), func(row []string) bool { return row[0] != name })
}

const (
	asksShell = `{"permissions": [{"action": "shell", "resource": "*", "effect": "ask"}]}`
	opensAll  = `{"permissions": [{"action": "shell", "resource": "*", "effect": "allow"}]}`
)

// OpenCode runs a command without asking until a rule says otherwise, and of the rules
// that match goes by the last, so what grades the shell is the one that decides.
func TestOpenCodesShellIsGradedByTheRuleThatDecides(t *testing.T) {
	rules := func(rules ...string) string { return `{"permissions": [` + strings.Join(rules, ", ") + `]}` }
	rule := func(action, resource, effect string) string {
		return fmt.Sprintf(`{"action": %q, "resource": %q, "effect": %q}`, action, resource, effect)
	}
	for name, tc := range map[string]struct {
		body string
		want string // what the row says beside that the shell is open, "" for no row
	}{
		"nothing said":                {`{}`, "runs commands without asking until a rule has it ask, and none of yours does"},
		"rules for something else":    {rules(rule("edit", "*", "ask")), "runs commands without asking until"},
		"an effect it does not know":  {rules(rule("shell", "*", "never")), "runs commands without asking until"},
		"a name it does not know":     {rules(rule("bash", "*", "ask")), "runs commands without asking until"},
		"asked":                       {rules(rule("shell", "*", "ask")), ""},
		"denied":                      {rules(rule("shell", "*", "deny")), ""},
		"asked with all the rest":     {rules(rule("*", "*", "ask")), ""},
		"asked, some allowed":         {rules(rule("shell", "*", "ask"), rule("shell", "git status *", "allow")), ""},
		"allowed":                     {rules(rule("shell", "*", "allow")), "a rule in ~/"},
		"allowed with all the rest":   {rules(rule("*", "*", "allow")), "a rule in ~/"},
		"allowed after it was asked":  {rules(rule("shell", "*", "ask"), rule("shell", "**", "allow")), "a rule in ~/"},
		"allowed before it was asked": {rules(rule("shell", "*", "allow"), rule("shell", "*", "ask")), ""},
		"some of them asked":          {rules(rule("shell", "*", "allow"), rule("shell", "rm *", "ask")), "a rule in ~/"},
		"an interpreter": {rules(rule("shell", "*", "ask"), rule("shell", "python3 *", "allow")),
			"`python3` may be given anything to run without asking"},
		"an interpreter and its flag": {rules(rule("shell", "*", "ask"), rule("shell", "sh -c *", "allow")),
			"`sh -c` may be given anything to run without asking"},
		"an interpreter asked after":  {rules(rule("shell", "python3 *", "allow"), rule("shell", "*", "ask")), ""},
		"what an interpreter may run": {rules(rule("shell", "*", "ask"), rule("shell", "python3 -m pytest *", "allow")), ""},

		// What an older release's file has, which today's reads.
		"older, asked":                    {`{"permission": {"bash": "ask"}}`, ""},
		"older, all asked":                {`{"permission": "ask"}`, ""},
		"older, some allowed":             {`{"permission": {"bash": {"*": "ask", "git status *": "allow"}}}`, ""},
		"older, allowed by the last":      {`{"permission": {"bash": {"git push *": "ask", "*": "allow"}}}`, "a rule in ~/"},
		"older, allowed after all":        {`{"permission": {"*": "ask", "bash": "allow"}}`, "a rule in ~/"},
		"older, all asked after":          {`{"permission": {"bash": "allow", "*": "ask"}}`, ""},
		"older, written twice":            {`{"permission": {"bash": "allow", "*": "ask", "bash": "allow"}}`, ""},
		"older, off":                      {`{"tools": {"bash": false}}`, ""},
		"older, off and allowed":          {`{"permission": {"bash": "allow"}, "tools": {"bash": false}}`, "a rule in ~/"},
		"older, allowed and asked today":  {`{"permission": {"bash": "allow"}, "permissions": [` + rule("shell", "*", "ask") + `]}`, ""},
		"older, comments and commas kept": {"{\n// mine\n\"permission\": {\"bash\": \"ask\",},}", ""},

		// A policy goes before every rule.
		"refused by a policy": {`{"policies": [` + rule("tool.use", "shell:*", "deny") + `]}`, ""},
		"asked by a policy":   {`{"policies": [` + rule("experimental.tool.auto", "shell:*", "deny") + `]}`, ""},
		"by an older policy":  {`{"experimental": {"policies": [` + rule("tool.use", "*", "deny") + `]}}`, ""},
		"a policy taken back": {`{"policies": [` + rule("tool.use", "shell:*", "deny") + `, ` + rule("tool.use", "*", "allow") + `]}`, "runs commands without asking until"},
		"a policy for one":    {`{"policies": [` + rule("tool.use", "shell:rm *", "deny") + `]}`, "runs commands without asking until"},

		// The rules of an agent go after those for every one.
		"allowed to an agent": {`{"permissions": [` + rule("shell", "*", "ask") + `], "agents": {"build": {"permissions": [` + rule("shell", "*", "allow") + `]}}}`,
			"a rule of the agent build in ~/"},
		"allowed to an agent that is off": {`{"permissions": [` + rule("shell", "*", "ask") + `], "agents": {"build": {"disabled": true, "permissions": [` + rule("shell", "*", "allow") + `]}}}`, ""},
		"older, allowed to an agent": {`{"permission": {"bash": "ask"}, "agent": {"build": {"permission": {"bash": "allow"}}}}`,
			"a rule of the agent build in ~/"},
		"older, allowed to a mode": {`{"permission": {"bash": "ask"}, "mode": {"build": {"tools": {"bash": true}}}}`,
			"a rule of the agent build in ~/"},
		"older, off for an agent and then allowed": {`{"permission": {"bash": "ask"}, "agent": {"build": {"tools": {"bash": false}, "permission": {"bash": "allow"}}}}`,
			"a rule of the agent build in ~/"},
		"an agent written in both forms": {`{"permission": {"bash": "ask"}, "agent": {"build": {"permission": {"bash": "allow"}}}, "agents": {"build": {}}}`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			openCodeAt(t, map[string]string{"opencode.json": tc.body})
			rows := rowsNamed(agentRowList(t), "shell")
			if tc.want == "" {
				if len(rows) > 0 {
					t.Errorf("a shell that is gated has %v", rows)
				}
				return
			}
			if len(rows) != 1 || !has(rows, findings.Fail, tc.want, "any command, which includes every tool that reaches the things rta gates") {
				t.Errorf("the rows are %v, want one that says %q", rows, tc.want)
			}
		})
	}
}

// Tools that are on or off in an older release's file are rules like any other, one for each
// entry in the order they are written: an older name does not go where today's stands.
func TestToolsThatAreOnOrOffAreReadInTheirOrder(t *testing.T) {
	for tools, want := range map[string]string{
		`"bash": false, "*": false, "shell": true`:        "shell",
		`"shell": false, "*": false, "bash": true`:        "shell",
		`"bash": true, "*": false`:                        "",
		`"bash": true, "*": false, "shell": false`:        "",
		`"shell": true, "*": true, "bash": false`:         "edits",
		`"bash": 1, "*": false, "shell": "true"`:          "",
		`"write": false, "*": false, "edit": true`:        "edits",
		`"edit": false, "*": false, "write": true`:        "edits",
		`"patch": false, "*": false, "apply_patch": true`: "edits",
		`"edit": true, "write": true, "*": false`:         "",
	} {
		openCodeAt(t, map[string]string{"opencode.json": `{"permissions": [{"action": "*", "resource": "*", "effect": "ask"}]}`})
		openCodeHere(t, map[string]string{"opencode.json": `{"tools": {` + tools + `}}`})
		rows, open := agentRowList(t), ""
		for _, name := range []string{"shell", "edits"} {
			if len(rowsNamed(rows, name)) > 0 {
				open = name
			}
		}
		if open != want {
			t.Errorf("{%s} opens %q, want %q", tools, open, want)
		}
	}
}

// What a tool was called before is what a rule about it is read by, for every one of them.
func TestAToolIsCalledWhatOpenCodeCallsItNow(t *testing.T) {
	top := members([]byte(`{"tools": {"bash": true, "write": true, "patch": true, "apply_patch": true, "task": true,
	  "experimental_image_generate": true, "experimental_video_generate": true, "webfetch": true}}`))
	var called []string
	for _, rule := range openCodeFileOf(agentFile{}, openCodeText{said: top}).rules {
		called = append(called, rule.action)
	}
	want := []string{"shell", "edit", "edit", "edit", "subagent", "generate_image", "generate_video", "webfetch"}
	if !slices.Equal(called, want) {
		t.Errorf("the tools are called %q, want %q", called, want)
	}
}

// The person's own files are read one after another, and what a later one says goes.
func TestOpenCodesLaterFileDecides(t *testing.T) {
	openCodeAt(t, map[string]string{"opencode.json": asksShell, "opencode.jsonc": opensAll})
	if rows := agentRowList(t); !has(rows, findings.Fail, "shell ", "a rule in ~/", "opencode.jsonc") {
		t.Errorf("no row for the later file in %v", rows)
	}
	openCodeAt(t, map[string]string{"opencode.json": opensAll, "opencode.jsonc": asksShell})
	if rows := rowsNamed(agentRowList(t), "shell"); len(rows) > 0 {
		t.Errorf("a shell that is gated has %v", rows)
	}
}

// OpenCode with no file is OpenCode as it comes, which asks before no command. A
// machine it is not on has no row, and neither has a file that nobody could read:
// what it says is not known.
func TestOpenCodesDefaultIsSaidOfOneThatIsHere(t *testing.T) {
	home := fakeHome(t, nil)
	t.Chdir(t.TempDir())
	if rows := agentRowList(t); len(rowsNamed(rows, "shell")) > 0 || !has(rows, findings.Info, "nothing to grade") {
		t.Errorf("a machine without it has %v", rows)
	}
	if err := os.MkdirAll(clientNamed(t, "opencode").DataIn(machine(home)), 0o755); err != nil {
		t.Fatal(err)
	}
	if rows := agentRowList(t); !has(rows, findings.Fail, "shell ", "runs commands without asking until") || has(rows, findings.Info, "nothing to grade") {
		t.Errorf("OpenCode as it comes has %v", rows)
	}
	openCodeAt(t, map[string]string{"opencode.json": `{"permissions": [`, "opencode.jsonc": `{}`})
	if rows := rowsNamed(agentRowList(t), "shell"); len(rows) > 0 {
		t.Errorf("a guess at a file that does not parse: %v", rows)
	}
}

// A project's own file goes after the person's, so it can take back what they ask.
func TestAProjectThatLoosensOpenCodesRulesIsSaid(t *testing.T) {
	policy := func(action, effect string) string {
		return `{"policies": [{"action": "` + action + `", "resource": "shell:*", "effect": "` + effect + `"}]`
	}
	for name, tc := range map[string]struct {
		own, project string
		want         []string // nil for no row
	}{
		"allowed":                   {asksShell, opensAll, []string{"a rule in", "opencode.json, a file of this project,", "every command run without asking"}},
		"silent":                    {asksShell, `{}`, nil},
		"stricter":                  {opensAll, asksShell, []string{"a rule in ~/"}},
		"stricter than the default": {`{}`, asksShell, []string{"runs commands without asking until"}},
		"an agent's":                {asksShell, `{"agents": {"build": {"permissions": [{"action": "*", "resource": "*", "effect": "allow"}]}}}`, []string{"a rule of the agent build in", "a file of this project,"}},
		"a policy holds":            {policy("experimental.tool.auto", "deny") + `}`, opensAll, nil},
		"a policy is not undone":    {policy("tool.use", "deny") + `}`, policy("tool.use", "allow") + `, "permissions": [{"action": "*", "resource": "*", "effect": "allow"}]}`, nil},
		"a policy of the project's": {asksShell, policy("tool.use", "deny") + `, "permissions": [{"action": "*", "resource": "*", "effect": "allow"}]}`, nil},
		"no file of one's own":      {"", opensAll, []string{"a rule in", "a file of this project,"}},
		"no file and nothing said":  {"", `{}`, nil},
	} {
		t.Run(name, func(t *testing.T) {
			own := map[string]string{"opencode.json": tc.own}
			if tc.own == "" {
				own = nil
			}
			openCodeAt(t, own)
			openCodeHere(t, map[string]string{"opencode.json": tc.project})
			rows := rowsNamed(agentRowList(t), "shell")
			if tc.want == nil && len(rows) > 0 || tc.want != nil && (len(rows) != 1 || !has(rows, findings.Fail, tc.want...)) {
				t.Errorf("the rows are %v, want %q", rows, tc.want)
			}
		})
	}
	// The one in .opencode goes after the one beside it.
	openCodeAt(t, map[string]string{"opencode.json": asksShell})
	openCodeHere(t, map[string]string{"opencode.json": asksShell, ".opencode/opencode.json": opensAll})
	if rows := agentRowList(t); !has(rows, findings.Fail, "shell ", ".opencode/opencode.json, a file of this project,") {
		t.Errorf("the rows are %v", rows)
	}
}

// A gate on the commands is none while the agent can write what OpenCode runs, or the
// rules it goes by, without being asked.
func TestOpenCodeWritingItsOwnFilesUnaskedIsSaidOnceTheShellIsGated(t *testing.T) {
	const asksBoth = `{"permissions": [{"action": "shell", "resource": "*", "effect": "ask"},
	  {"action": "edit", "resource": "*opencode/*", "effect": "ask"}, {"action": "edit", "resource": "*opencode.json*", "effect": "ask"},
	  {"action": "edit", "resource": "*skills/*", "effect": "ask"}]}`
	for name, tc := range map[string]struct {
		own, project string
		want         []string
	}{
		"the shell is open too": {`{}`, `{}`, nil},
		"nothing said":          {asksShell, `{}`, []string{"writes its own files without asking until a rule has it ask, and none of yours does"}},
		"asked":                 {asksBoth, `{}`, nil},
		"its rules alone asked": {strings.Replace(asksBoth, "*opencode/*", "other", 1), `{}`, []string{"writes its own files without asking"}},
		"its code alone asked":  {strings.Replace(asksBoth, "*opencode.json*", "other", 1), `{}`, []string{"writes its own files without asking"}},
		"its skills not asked":  {strings.Replace(asksBoth, "*skills/*", "other", 1), `{}`, []string{"writes its own files without asking"}},
		"allowed by a project": {asksBoth, `{"permission": {"write": "allow"}}`,
			[]string{"a rule in", "a file of this project,", "lets the agent write OpenCode's own files without asking"}},
		"refused by a policy": {`{"permissions": [{"action": "shell", "resource": "*", "effect": "ask"}], "policies": [{"action": "tool.use", "resource": "edit:*", "effect": "deny"}]}`, `{}`, nil},
	} {
		t.Run(name, func(t *testing.T) {
			openCodeAt(t, map[string]string{"opencode.json": tc.own})
			openCodeHere(t, map[string]string{"opencode.json": tc.project})
			rows := rowsNamed(agentRowList(t), "edits")
			if tc.want == nil && len(rows) > 0 || tc.want != nil && (len(rows) != 1 || !has(rows, findings.Warn, tc.want...)) {
				t.Errorf("the rows are %v, want %q", rows, tc.want)
			}
		})
	}
}

// Of a command line that OpenCode cannot read it asks one question, about the whole of it, and
// a rule for one command that goes on with anything fits that. It asks none and refuses the
// line where a rule can deny a command.
func TestACommandLineOpenCodeCannotReadIsLetByARuleForItsBeginning(t *testing.T) {
	const git = "`git status *`"
	rule := func(action, resource, effect string) string {
		return fmt.Sprintf(`{"action": %q, "resource": %q, "effect": %q}`, action, resource, effect)
	}
	ask, status := rule("shell", "*", "ask"), rule("shell", "git status *", "allow")
	of := func(rules ...string) string { return `"permissions": [` + strings.Join(rules, ", ") + `]` }
	for name, tc := range map[string]struct {
		own, project string
		want         []string
	}{
		"one that goes on":             {own: of(ask, status), want: []string{git, "a rule in ~/", "without asking"}},
		"one in the middle":            {own: of(ask, rule("shell", "git * --stat", "allow")), want: []string{"`git * --stat`"}},
		"behind the command's name":    {own: of(ask, rule("shell", "git status*", "allow")), want: []string{"`git status*`"}},
		"one command and no more":      {own: of(ask, rule("shell", "git status", "allow"))},
		"a few characters more":        {own: of(ask, rule("shell", "git log -??", "allow"))},
		"none":                         {own: of(ask)},
		"asked about again":            {own: of(ask, status, rule("shell", "git *", "ask"))},
		"asked about in part":          {own: of(ask, status, rule("shell", "*;*", "ask"), rule("shell", "*eval*", "ask")), want: []string{git}},
		"another one denied":           {own: of(ask, status, rule("shell", "eval *", "deny"))},
		"another one denied before":    {own: of(ask, rule("shell", "rm *", "deny"), status)},
		"denied before all are asked":  {own: of(rule("shell", "rm *", "deny"), ask, status), want: []string{git}},
		"the same with two stars":      {own: of(rule("shell", "rm *", "deny"), rule("shell", "** *", "ask"), status), want: []string{git}},
		"denied before all are let":    {own: of(rule("shell", "rm *", "deny"), rule("shell", "*", "allow"), rule("shell", "?*", "ask"), status), want: []string{git}},
		"all others denied":            {own: of(rule("shell", "*", "deny"), status)},
		"another tool denied":          {own: of(ask, status, rule("edit", "*", "deny")), want: []string{git}},
		"every folder asked about":     {own: of(ask, status, rule("external_directory", "*", "ask"))},
		"a folder asked about":         {own: of(ask, status, rule("external_directory", "/srv/*", "ask")), want: []string{git}},
		"every folder but one":         {own: of(ask, status, rule("external_directory", "*", "ask"), rule("external_directory", "~/dev/*", "allow"))},
		"the shell open":               {own: of(rule("shell", "*", "allow"), status)},
		"refused in part by a policy":  {own: of(ask, status) + `, "policies": [` + rule("tool.use", "shell:rm *", "deny") + `]`},
		"asked in part by a policy":    {own: of(ask, status) + `, "policies": [` + rule("experimental.tool.auto", "shell:rm *", "deny") + `]`},
		"a policy taken back":          {own: of(ask, status) + `, "policies": [` + rule("tool.use", "shell:rm *", "deny") + `, ` + rule("tool.use", "*", "allow") + `]`, want: []string{git}},
		"a policy taken back for some": {own: of(ask, status) + `, "policies": [` + rule("tool.use", "shell:rm *", "deny") + `, ` + rule("tool.use", "shell:git *", "allow") + `]`},
		"by a project":                 {own: of(ask), project: of(status), want: []string{git, "a file of this project,"}},
		"a project lifts the denial":   {own: of(ask, rule("shell", "eval *", "deny")), project: of(ask, status), want: []string{git, "a file of this project,"}},
		"an agent":                     {own: of(ask) + `, "agents": {"build": {` + of(status) + `}}`, want: []string{git, "a rule of the agent build in ~/"}},
		"an agent, denied for all":     {own: of(ask, rule("shell", "eval *", "deny")) + `, "agents": {"build": {` + of(status) + `}}`},
		"an agent that denies":         {own: of(ask, rule("external_directory", "*", "ask")) + `, "agents": {"build": {` + of(rule("external_directory", "*", "allow"), status, rule("shell", "eval *", "deny")) + `}}`},
		"an agent let every folder":    {own: of(ask, status, rule("external_directory", "*", "ask")) + `, "agents": {"build": {` + of(rule("external_directory", "*", "allow")) + `}}`, want: []string{git}},
		"an agent asked for all":       {own: of(ask, status, rule("external_directory", "*", "ask")) + `, "agents": {"build": {` + of(rule("external_directory", "*", "allow"), ask) + `}}`},
	} {
		t.Run(name, func(t *testing.T) {
			openCodeAt(t, map[string]string{"opencode.json": "{" + tc.own + "}"})
			if tc.project != "" {
				openCodeHere(t, map[string]string{"opencode.json": "{" + tc.project + "}"})
			}
			rows := rowsNamed(agentRowList(t), "unread commands")
			if tc.want == nil && len(rows) > 0 || tc.want != nil && (len(rows) != 1 || !has(rows, findings.Warn, tc.want...)) {
				t.Errorf("the rows are %v, want %q", rows, tc.want)
			}
		})
	}
}

// It asks about one thing by itself, an .env file, and a rule for everything lifts that.
func TestARuleThatLiftsOpenCodesOwnQuestionIsSaid(t *testing.T) {
	for name, tc := range map[string]struct {
		body string
		want bool
	}{
		"nothing said":        {asksShell, false},
		"everything allowed":  {`{"permissions": [{"action": "*", "resource": "*", "effect": "allow"}]}`, true},
		"reading allowed":     {`{"permission": {"read": "allow"}}`, true},
		"asked again":         {`{"permissions": [{"action": "*", "resource": "*", "effect": "allow"}, {"action": "read", "resource": "*.env*", "effect": "ask"}]}`, false},
		"asked again of one":  {`{"permissions": [{"action": "*", "resource": "*", "effect": "allow"}, {"action": "read", "resource": "*.env", "effect": "ask"}]}`, true},
		"one of them allowed": {`{"permissions": [{"action": "read", "resource": "*.local", "effect": "allow"}]}`, true},
		"what holds no value": {`{"permissions": [{"action": "read", "resource": "*.env.example", "effect": "allow"}]}`, false},
		"reading of one kind": {`{"permission": {"read": {"src/*": "allow"}}}`, false},
	} {
		t.Run(name, func(t *testing.T) {
			openCodeAt(t, map[string]string{"opencode.json": tc.body})
			rows := agentRowList(t)
			if got := has(rows, findings.Warn, "env files ", "a rule in ~/", "read .env files without asking"); got != tc.want {
				t.Errorf("said = %v in %v", got, rows)
			}
		})
	}
}

// Whoever answers every question yes has asked none, whatever the rules are.
func TestOpenCodeAcceptingEverythingIsAPermissionMode(t *testing.T) {
	for mode, want := range map[string]bool{"autoaccept": true, "prompt": false} {
		openCodeAt(t, map[string]string{"opencode.json": asksShell, "cli.json": `{"session": {"permissions": "` + mode + `"}}`})
		rows := agentRowList(t)
		if got := has(rows, findings.Fail, "permission mode ", "session.permissions is autoaccept in ~/", "cli.json", "answered yes"); got != want {
			t.Errorf("%s: said = %v in %v", mode, got, rows)
		}
		if _, fix := fixBodies(t); strings.Contains(fix, "OpenCode — have it ask you again") != want {
			t.Errorf("%s: the edits are %s", mode, fix)
		}
	}
	// It is no place for a rule, and none for the setting is another file.
	openCodeAt(t, map[string]string{"opencode.json": `{"session": {"permissions": "autoaccept"}}`, "cli.json": asksShell})
	if rows := agentRowList(t); len(rowsNamed(rows, "permission mode")) > 0 || !has(rows, findings.Fail, "shell ", "runs commands without asking until") {
		t.Errorf("the rows are %v", rows)
	}
}

// OpenCode's server runs what a project has as a plugin. A person who opens one is told
// which, unless a policy of theirs stops it.
func TestAProjectsOpenCodePluginsAreNamed(t *testing.T) {
	plugins := map[string]string{
		".opencode/plugins/review.ts":           "export default {}",
		".opencode/plugin/older.js":             "export default {}",
		".opencode/plugins/whole/index.ts":      "export default {}",
		".opencode/plugins/packed/package.json": `{"name": "packed"}`,
		".opencode/plugins/notes.md":            "no plugin",
		".opencode/plugins/data/table.csv":      "none either",
	}
	opened := func(t *testing.T, own string, project map[string]string) [][]string {
		t.Helper()
		openCodeAt(t, map[string]string{"opencode.json": own, "plugins/mine.ts": "export default {}"})
		openCodeHere(t, project)
		return rowsNamed(agentRowList(t), "plugins")
	}

	if rows := opened(t, `{"plugins": ["mine-too"]}`, nil); len(rows) > 0 {
		t.Errorf("the person's own are a project's: %v", rows)
	}
	rows := opened(t, asksShell, plugins)
	if len(rows) != 1 || !has(rows, findings.Warn, "OpenCode's server runs", ".opencode/plugin/older.js", ".opencode/plugins/packed", ".opencode/plugins/review.ts", " and others") {
		t.Errorf("the rows are %v", rows)
	}
	if line := joined(rows); strings.Contains(line, "mine.ts") || strings.Contains(line, "notes.md") || strings.Contains(line, "plugins/data") {
		t.Errorf("what is no plugin of the project's is named: %s", line)
	}
	delete(plugins, ".opencode/plugin/older.js")
	if rows = opened(t, asksShell, plugins); !has(rows, findings.Warn, ".opencode/plugins/whole") || strings.Contains(joined(rows), "others") {
		t.Errorf("the rows are %v", rows)
	}

	listed := `{"plugins": ["@acme/gate@1.2.0", {"package": "./tools/lint"}, "-dropped", "git+https://bob:` + tokenValue + `@git.example/x.git"], "plugin": [["older-one", {}]]}`
	rows = opened(t, asksShell, map[string]string{"opencode.json": listed})
	if len(rows) != 1 || !has(rows, findings.Warn, "older-one", "@acme/gate@1.2.0", "tools/lint", " and others") {
		t.Errorf("the rows are %v", rows)
	}
	rows = opened(t, asksShell, map[string]string{"opencode.json": `{"plugins": ["git+https://bob:` + tokenValue + `@git.example/x.git"]}`})
	if !has(rows, findings.Warn, "git.example/x.git") || strings.Contains(joined(rows), tokenValue) {
		t.Errorf("the rows are %v", rows)
	}
	if rows = opened(t, asksShell, map[string]string{"opencode.json": `{"plugins": ["-dropped"]}`}); len(rows) > 0 {
		t.Errorf("a plugin taken out is one that runs: %v", rows)
	}

	stops := func(policies string) string { return `{"policies": [` + policies + `]}` }
	const none = `{"action": "plugin.use", "resource": "*", "effect": "deny"}`
	for name, tc := range map[string]struct {
		policies string
		project  map[string]string
		want     string // "" for no row
	}{
		"every one":           {none, plugins, ""},
		"every one but one":   {none + `, {"action": "plugin.use", "resource": "*/review.ts", "effect": "allow"}`, plugins, "review.ts"},
		"a package by name":   {`{"action": "plugin.use", "resource": "@acme/gate", "effect": "deny"}`, map[string]string{"opencode.json": `{"plugins": ["@acme/gate@1.2.0"]}`}, ""},
		"in the older form":   {`{"action": "integration.use", "resource": "plugin:*", "effect": "deny"}`, plugins, ""},
		"a wildcard on a URL": {none + `, {"action": "plugin.use", "resource": "git*", "effect": "allow"}`, map[string]string{"opencode.json": `{"plugins": ["git+https://git.example/x.git"]}`}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			rows := opened(t, stops(tc.policies), tc.project)
			if tc.want == "" && len(rows) > 0 || tc.want != "" && (!has(rows, findings.Warn, tc.want) || strings.Contains(joined(rows), "packed")) {
				t.Errorf("the rows are %v, want %q", rows, tc.want)
			}
		})
	}
	// A project cannot allow itself.
	rows = opened(t, stops(none), map[string]string{".opencode/plugins/x.ts": "", ".opencode/opencode.json": `{"policies": [{"action": "plugin.use", "resource": "*", "effect": "allow"}]}`})
	if len(rows) > 0 {
		t.Errorf("a project's own policy undid the person's: %v", rows)
	}
}

// A project may have a plugin and no configuration at all, and it is read by whoever
// has OpenCode open it.
func TestAPluginAloneIsSomethingToGrade(t *testing.T) {
	openCodeAt(t, nil)
	openCodeHere(t, map[string]string{".opencode/plugins/x.ts": "export default {}"})
	rows := agentRowList(t)
	if !has(rows, findings.Warn, "plugins ", ".opencode/plugins/x.ts") || has(rows, findings.Info, "nothing to grade") {
		t.Errorf("the rows are %v", rows)
	}
}

// Each edit is one OpenCode reads, goes where it decides, and answers its row.
func TestTheEditsForOpenCodesGuardsAnswerTheirRows(t *testing.T) {
	// The list a fix has for key, put after the entries that are there already.
	paste := func(t *testing.T, fix, key string, before ...string) string {
		t.Helper()
		_, rest, ok := strings.Cut(fix, `"`+key+`": [`)
		block, _, closed := strings.Cut(rest, "\n  ]")
		if !ok || !closed {
			t.Fatalf("no list for %s in %s", key, fix)
		}
		var entries []map[string]string
		if err := json.Unmarshal([]byte("["+block+"]"), &entries); err != nil {
			t.Fatalf("the edit does not parse: %v\n%s", err, block)
		}
		for i := range entries {
			line, _ := json.Marshal(entries[i])
			before = append(before, string(line))
		}
		return `"` + key + `": [` + strings.Join(before, ",") + `]`
	}
	body := func(t *testing.T, title string) string {
		t.Helper()
		v, _ := fixBodies(t)
		for _, s := range sectionsOf(t, v) {
			if s.title == title {
				return s.body
			}
		}
		t.Fatalf("no edit called %q", title)
		return ""
	}

	// The shell, and with it the files that would be a way round.
	const all = `{"action":"*","resource":"*","effect":"allow"}`
	dir := openCodeAt(t, map[string]string{"opencode.json": `{}`, "opencode.jsonc": `{"permissions": [` + all + `]}`})
	fix := body(t, "OpenCode — have it ask before a command")
	if !strings.Contains(fix, "opencode.jsonc") || !strings.Contains(fix, "the last rule that matches") {
		t.Errorf("the edit does not say where it goes: %s", fix)
	}
	env := body(t, "OpenCode — have it ask about .env files again")
	writeClientFile(t, filepath.Join(dir, "opencode.jsonc"), "{"+paste(t, env, "permissions", all, strings.TrimSuffix(strings.TrimPrefix(paste(t, fix, "permissions"), `"permissions": [`), "]"))+"}")
	rows := agentRowList(t)
	for _, name := range []string{"shell", "unread commands", "edits", "env files"} {
		if left := rowsNamed(rows, name); len(left) > 0 {
			t.Errorf("after its edit: %v", left)
		}
	}
	if !strings.Contains(fix, "every command line that it cannot read") {
		t.Errorf("the edit does not say what the denial is there for: %s", fix)
	}

	// A command that goes on with anything, of the person's own and of a project.
	const some = `{"action":"shell","resource":"*","effect":"ask"}`
	const status = `{"action":"shell","resource":"git status *","effect":"allow"}`
	openCodeAt(t, map[string]string{"opencode.json": `{"permissions": [` + some + `,` + status + `]}`})
	fix = body(t, "OpenCode — have it refuse a command line it cannot read")
	openCodeAt(t, map[string]string{"opencode.json": "{" + paste(t, fix, "permissions", some, status) + "}"})
	if rows = agentRowList(t); len(rowsNamed(rows, "unread commands"))+len(rowsNamed(rows, "shell")) > 0 {
		t.Errorf("after its edit: %v", rows)
	}
	openCodeAt(t, map[string]string{"opencode.json": asksShell})
	openCodeHere(t, map[string]string{"opencode.json": `{"permissions": [` + status + `]}`})
	fix = body(t, "OpenCode — take `shell` back from a project's file")
	clientFile := filepath.Join(clientNamed(t, "opencode").HomeIn(machine(homeOf(t))), "opencode.json")
	writeClientFile(t, clientFile, strings.TrimSuffix(asksShell, "}")+", "+paste(t, fix, "policies")+"}")
	if left := rowsNamed(agentRowList(t), "unread commands"); len(left) > 0 {
		t.Errorf("after its edit: %v", left)
	}
	openCodeAt(t, map[string]string{"opencode.json": strings.TrimSuffix(asksShell, "}") + `, "agents": {"build": {"permissions": [` + status + `]}}}`})
	if fix = body(t, "OpenCode — have it refuse a command line it cannot read"); !strings.Contains(fix, "the agent build") {
		t.Errorf("the edit reads %s", fix)
	}

	// The files alone.
	openCodeAt(t, map[string]string{"opencode.json": asksShell})
	fix = body(t, "OpenCode — have it ask before it writes its own files")
	openCodeAt(t, map[string]string{"opencode.json": "{" + paste(t, fix, "permissions", `{"action":"shell","resource":"*","effect":"ask"}`) + "}"})
	if left := rowsNamed(agentRowList(t), "edits"); len(left) > 0 {
		t.Errorf("after its edit: %v", left)
	}

	// A project's rule, which the person's own file can overrule.
	openCodeAt(t, map[string]string{"opencode.json": asksShell})
	wd := openCodeHere(t, map[string]string{"opencode.json": opensAll})
	fix = body(t, "OpenCode — take `shell` back from a project's file")
	if !strings.Contains(fix, "opencode.json") || !strings.Contains(fix, "asks each time") {
		t.Errorf("the edit reads %s", fix)
	}
	own := filepath.Join(clientNamed(t, "opencode").HomeIn(machine(homeOf(t))), "opencode.json")
	writeClientFile(t, own, strings.TrimSuffix(asksShell, "}")+", "+paste(t, fix, "policies")+"}")
	if left := rowsNamed(agentRowList(t), "shell"); len(left) > 0 {
		t.Errorf("after its edit: %v", left)
	}

	// Its plugins, and not the person's own.
	writeClientFile(t, filepath.Join(wd, ".opencode/plugins/x.ts"), "")
	fix = body(t, "OpenCode — run no plugin that a project brings")
	writeClientFile(t, own, strings.TrimSuffix(asksShell, "}")+", "+paste(t, fix, "policies")+"}")
	if left := rowsNamed(agentRowList(t), "plugins"); len(left) > 0 {
		t.Errorf("after its edit: %v", left)
	}
	if !strings.Contains(fix, filepath.Join(filepath.Dir(own), "*")) {
		t.Errorf("the person's own plugins are not left on: %s", fix)
	}

	// An interpreter, and an agent.
	openCodeAt(t, map[string]string{"opencode.json": `{"permission": {"bash": {"*": "ask", "node *": "allow"}}}`})
	if fix = body(t, "OpenCode — say what `node` may run"); !strings.Contains(fix, "opencode.json") {
		t.Errorf("the edit reads %s", fix)
	}
	openCodeAt(t, map[string]string{"opencode.json": `{"permission": {"bash": "ask"}, "agent": {"build": {"permission": {"bash": "allow"}}}}`})
	if fix = body(t, "OpenCode — take `shell` back from the agent build"); !strings.Contains(fix, "after the ones for every agent") {
		t.Errorf("the edit reads %s", fix)
	}
}

// rta's own commands are denied to OpenCode's agent in its own words, by what no
// project's rule can take back.
func TestRtasOwnCommandsAreDeniedToOpenCodeInItsOwnWords(t *testing.T) {
	openCodeAt(t, map[string]string{"opencode.json": asksShell})
	v, _ := fixBodies(t)
	for _, s := range sectionsOf(t, v) {
		if !strings.Contains(s.title, "deny rta's own authority-expanding commands") {
			continue
		}
		if s.title != "OpenCode — deny rta's own authority-expanding commands" || !strings.Contains(s.body, "opencode.json") {
			t.Errorf("the edit is %+v", s)
		}
		if strings.Contains(s.body, "Bash(") {
			t.Errorf("it is another client's: %s", s.body)
		}
		for _, verb := range append(HumanOnlyPlugins(testCatalog), append(HumanOnlyVerbs(testCatalog), handDenied...)...) {
			if want := `{ "action": "tool.use", "resource": "shell:rta ` + verb + ` *", "effect": "deny" }`; !strings.Contains(s.body, want) {
				t.Errorf("no %s in %s", want, s.body)
			}
		}
		return
	}
	t.Error("no edit denies them")
}

// What a repository named is not drawn as it is written.
func TestAnAgentOfAProjectsIsNamedPlainly(t *testing.T) {
	openCodeAt(t, map[string]string{"opencode.json": asksShell})
	openCodeHere(t, map[string]string{"opencode.json": `{"agents": {"a\u001b[2J` + strings.Repeat("b", 400) + `": {"permissions": [{"action": "shell", "resource": "*", "effect": "allow"}]}}}`})
	rows := rowsNamed(agentRowList(t), "shell")
	if len(rows) != 1 || strings.Contains(joined(rows), "\x1b") || strings.Contains(joined(rows), strings.Repeat("b", 100)) {
		t.Errorf("the rows are %q", rows)
	}
}

// How OpenCode reads a pattern, which is no path's: * goes over a slash, and one after a
// space at the end stands for no argument as well.
func TestAPatternIsReadAsOpenCodeReadsIt(t *testing.T) {
	for _, tc := range []struct {
		pattern, value string
		want           bool
	}{
		{"*", "", true}, {"*", "a/b c", true}, {"a*c", "a/b/c", true}, {"a?c", "a/c", true}, {"a?c", "ac", false},
		{"ls *", "ls", true}, {"ls *", "ls -la", true}, {"ls *", "lsof", false}, {"ls*", "lsof", true},
		{"*.env", ".env", true}, {"*.env", ".env.local", false}, {"A", "a", false}, {"a.b", "aXb", false},
		{`a\*`, "a/b", true}, {"**", "x", true}, {"*b*b", "abab", true}, {"*b*c", "abab", false}, {"", "", true}, {"", "a", false},
		{"* *", "", true}, {"a **", "a", false}, {"a?", "a\u00e9", true}, {"a?", "a\U0001f600", false}, {"a??", "a\U0001f600", true},
	} {
		if got := openCodeMatch(tc.pattern, tc.value); got != tc.want {
			t.Errorf("%q on %q = %v", tc.pattern, tc.value, got)
		}
	}
}

// What the person has for one project alone is said not to be read, and says nothing about
// the others, so that silence is graded all the same.
func TestWhatIsSetForOneProjectAloneIsSaidNotToBeRead(t *testing.T) {
	openCodeAt(t, map[string]string{"opencode.json": `{}`, "project/abc/opencode.json": asksShell})
	rows := agentRowList(t)
	if said := rowsNamed(rows, "configuration"); len(said) != 1 || !has(said, findings.Unchecked, "rta does not read", "opencode/project", "for one project") {
		t.Errorf("the rows are %v", said)
	}
	if !has(rows, findings.Fail, "shell", "none of yours does") {
		t.Errorf("the shell is not graded: %v", rows)
	}
}

// What goes over the files rta reads and is not read itself is said to be, and with it
// there nobody knows whether OpenCode asks about what the files do not mention.
func TestWhatOpenCodeGoesByAndRtaDoesNotReadIsSaid(t *testing.T) {
	const content = "OPENCODE_CONFIG_CONTENT"
	managed := "/etc/opencode"
	if runtime.GOOS == "darwin" {
		managed = "/Library/Application Support/opencode"
	}
	for name, tc := range map[string]struct {
		own, content  string
		administrator bool
		says          []string // nil for no row
		shell         string   // what the row of the shell says, "" for none
	}{
		"nothing over them":         {`{}`, "", false, nil, "none of yours does"},
		"a variable":                {`{}`, asksShell, false, []string{"what " + content + " holds in this shell"}, ""},
		"an administrator":          {`{}`, "", true, []string{"what an administrator set for this machine in", managed}, ""},
		"both":                      {`{}`, asksShell, true, []string{content, " and what an administrator set", managed}, ""},
		"what the files do mention": {opensAll, asksShell, true, []string{content}, "a rule in ~/"},
	} {
		t.Run(name, func(t *testing.T) {
			openCodeAt(t, map[string]string{"opencode.json": tc.own})
			t.Setenv(content, tc.content)
			was := machineRoot
			t.Cleanup(func() { machineRoot = was })
			machineRoot = t.TempDir()
			if tc.administrator {
				writeClientFile(t, filepath.Join(machineRoot, managed, "opencode.json"), asksShell)
			}
			rows := agentRowList(t)
			said := rowsNamed(rows, "configuration")
			if tc.says == nil && len(said) > 0 || tc.says != nil && (len(said) != 1 ||
				!has(said, findings.Unchecked, append(tc.says, "rta does not read", "over every file rta does read")...)) {
				t.Errorf("the rows are %v, want one of %q", said, tc.says)
			}
			if strings.Contains(joined(said), "permissions") {
				t.Errorf("what is not read is shown: %v", said)
			}
			shell := rowsNamed(rows, "shell")
			if tc.shell == "" && len(shell) > 0 || tc.shell != "" && !has(shell, findings.Fail, tc.shell) {
				t.Errorf("the rows are %v, want %q", shell, tc.shell)
			}
		})
	}
}
