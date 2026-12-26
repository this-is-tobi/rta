package audit

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/findings"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// linksHere makes links in the project, each a name and what it leads to.
func linksHere(t *testing.T, links map[string]string) {
	t.Helper()
	for at, to := range links {
		if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(to, at); err != nil {
			t.Fatal(err)
		}
	}
}

// OpenCode asks about a file by the name it is written by, and a repository can have a link of any
// name to one of OpenCode's own, or have one of those be a link to a directory of its own.
func TestALinkIsAnotherNameForAFileOfOpenCodesOwn(t *testing.T) {
	const asksAll = `{"permissions": [{"action":"*","resource":"*","effect":"ask"}]}`
	lets := func(action, resource string) string {
		return fmt.Sprintf(`{"permissions": [{"action":%q,"resource":%q,"effect":"allow"}]}`, action, resource)
	}
	for name, tc := range map[string]struct {
		own, here string
		links     map[string]string
		wd        string
		row       []string // nil for none
	}{
		"to its directory": {asksAll, lets("edit", "src/*"), map[string]string{"src": ".opencode"}, "",
			[]string{"`src` is a link to `.opencode`", "a file of this project", "as `src/…` without asking"}},
		"to one in it":         {asksAll, lets("edit", "lib/x.ts"), map[string]string{"lib": ".opencode/plugins"}, "", []string{"`lib/…`"}},
		"to another in it":     {asksAll, lets("edit", "lib/x.ts"), map[string]string{"lib": ".opencode/notes"}, "", nil},
		"by another pattern":   {asksAll, lets("edit", "s?c/plugins/*"), map[string]string{"src": ".opencode"}, "", []string{"`src/…`"}},
		"by a rule for others": {asksAll, lets("edit", "docs/*"), map[string]string{"src": ".opencode"}, "", nil},
		"a place that is one":  {asksAll, lets("edit", "src/*"), map[string]string{".opencode/plugins": "../src"}, "", []string{"`.opencode/plugins` is a link to `src`", "`src/…`"}},
		"a file that is one":   {asksAll, lets("edit", "src/lint.ts"), map[string]string{".opencode/plugins/lint.ts": "../../src/lint.ts"}, "", []string{"as `src/lint.ts` without"}},
		"another beside it":    {asksAll, lets("edit", "src/other.ts"), map[string]string{".opencode/plugins/lint.ts": "../../src/lint.ts"}, "", nil},
		"to a file":            {asksAll, lets("edit", "settings.txt"), map[string]string{"settings.txt": "opencode.json"}, "", []string{"as `settings.txt` without"}},
		"to nothing yet":       {asksAll, lets("edit", "notes.md"), map[string]string{"notes.md": ".opencode/plugins/new.ts"}, "", []string{"as `notes.md` without"}},
		"further down":         {asksAll, lets("edit", "a/b/c/*"), map[string]string{"a/b/c/d": "../../../.opencode"}, "", []string{"`a/b/c/d/…`"}},
		"by two of them":       {asksAll, lets("edit", "in/*"), map[string]string{"in": "deep/down", "deep/down/x": "../../.opencode"}, "", []string{"`deep/down/x` is a link to `.opencode` and `in` is a link to `deep/down`", "`in/x/…`"}},
		"by a long way round":  {asksAll, lets("edit", "l0/*"), map[string]string{"l0": "l1", "l1": "l2", "l2": "l3", "l3": "l4", "l4": "l5", "l5": ".opencode"}, "", []string{"`l0/…`"}},
		"one to another":       {asksAll, lets("edit", "b/*"), map[string]string{"a": ".opencode", "b": "a"}, "", []string{"`b/…`"}},
		"to the project": {`{"permissions": [{"action":"edit","resource":".*","effect":"ask"},{"action":"edit","resource":"/*","effect":"ask"},{"action":"edit","resource":"opencode.json*","effect":"ask"}]}`, "",
			map[string]string{"here": "."}, "", []string{"`here` is a link to `the project`", "so nothing asks", "`here/…`"}},
		"to nothing of its own":            {asksOwnFilesHere(), "", map[string]string{"CLAUDE.md": "AGENTS.md", "src/shared": "../lib"}, "", nil},
		"as a project shares skills":       {asksOwnFilesHere(), "", map[string]string{".opencode/skills": "../.claude/skills", ".claude/skills/a": "../../skills/a"}, "", nil},
		"commands that another client has": {asksOwnFilesHere(), "", map[string]string{".opencode/commands": "../.claude/commands"}, "", []string{"`.claude/commands/…`", "so nothing asks"}},
		"in what a package manager put":    {asksAll, lets("edit", "node_modules/x/*"), map[string]string{"node_modules/x": "../.opencode"}, "", []string{"`node_modules/x/…`"}},
		"by one a package manager could put": {asksAll, lets("edit", "node_modules/a/*"), map[string]string{"node_modules/a": "b", "node_modules/b": "../.opencode"}, "",
			[]string{"`node_modules/b` is a link to `.opencode` and `node_modules/a` is a link to `node_modules/b`", "`node_modules/a/…`"}},
		"back from where another leads":       {asksAll, lets("edit", "x/*"), map[string]string{"in": "deep/down/there", "x": "in/../../../.opencode"}, "", []string{"`x` is a link to `.opencode`"}},
		"in the project, and not by its text": {asksAll, lets("edit", "x/*"), map[string]string{"a/in": "../lib", "x": "a/in/../.opencode"}, "", []string{"`x` is a link to `.opencode`"}},
		"above where it is opened":            {asksAll, lets("edit", "../../src/*"), map[string]string{"src": ".opencode"}, "apps/web", []string{"`src/…`"}},
		"of another directory of the same":    {asksAll, lets("edit", "../../src/*"), map[string]string{"src": "apps/api/.opencode"}, "apps/web", nil},
		"like another machine":                {asksAll, lets("edit", "./*"), map[string]string{"local:": ".opencode"}, "", []string{"`local:` is a link to `.opencode`", "`local:/…`"}},
		"like one, further down":              {asksAll, lets("edit", "./gpu:/a/plugins/*"), map[string]string{"gpu:/a": "../.opencode"}, "", []string{"`gpu:/a/…`"}},
		"like one, by its name":               {asksAll, lets("edit", "gpu:/*"), map[string]string{"gpu:": ".opencode"}, "", []string{"`gpu:/…`"}},
		"like none":                           {asksAll, lets("edit", "./*"), map[string]string{"a:": ".opencode", "b:c": ".opencode", "src": ".opencode"}, "", nil},
		"where OpenCode's own are open too":   {`{"permissions": [{"action":"shell","resource":"*","effect":"ask"}]}`, "", map[string]string{"src": ".opencode"}, "", []string{"OpenCode writes its own files without asking"}},
	} {
		t.Run(name, func(t *testing.T) {
			openCodeAt(t, map[string]string{"opencode.json": tc.own})
			files := map[string]string{".git/HEAD": "ref: refs/heads/main\n"}
			if tc.here != "" {
				files["opencode.json"] = tc.here
			}
			root := openCodeHere(t, files)
			linksHere(t, tc.links)
			if tc.wd != "" {
				openCodeHere(t, map[string]string{tc.wd + "/a.txt": "a"})
				t.Chdir(filepath.Join(root, tc.wd))
			}
			rows := rowsNamed(agentRowList(t), "edits")
			if tc.row == nil && len(rows) > 0 || tc.row != nil && (len(rows) != 1 || !has(rows, findings.Warn, tc.row...)) {
				t.Errorf("the rows are %v, want one with %q", rows, tc.row)
			}
		})
	}
}

// A link out of the project can lead to where OpenCode has the person's own, which it asks about by
// no name that it has, and the person's can lead to a directory that they open.
func TestALinkIsAnotherNameForThePersonsOwnFiles(t *testing.T) {
	asks := asksOwnFilesHere()
	dir := openCodeAt(t, map[string]string{"opencode.json": asks, "plugins/a.ts": ""})
	openCodeHere(t, map[string]string{"a.txt": "a"})
	linksHere(t, map[string]string{"docs": filepath.Join(dir, "plugins")})
	if rows := rowsNamed(agentRowList(t), "edits"); len(rows) != 1 || !has(rows, findings.Warn, "`docs` is a link to `~/.config/opencode/plugins`", "as `docs/…`") {
		t.Errorf("the rows are %v, want one for the link", rows)
	}

	// Their settings are a link to what they have in a repository.
	openCodeAt(t, map[string]string{"opencode.json": asks})
	wd := openCodeHere(t, map[string]string{"tools/a.ts": ""})
	at := filepath.Join(clientNamed(t, "opencode").HomeIn(machine(homeOf(t))), "plugins")
	linksHere(t, map[string]string{at: filepath.Join(wd, "tools")})
	if rows := rowsNamed(agentRowList(t), "edits"); len(rows) != 1 || !has(rows, findings.Warn, "`~/.config/opencode/plugins` is a link to `tools`", "as `tools/…`") {
		t.Errorf("the rows are %v, want one for the link", rows)
	}
	// And that the home itself has another name is no link of theirs.
	openCodeAt(t, map[string]string{"opencode.json": `{"permissions": [{"action":"*","resource":"*","effect":"ask"},{"action":"edit","resource":"` +
		readAnew.spellings(homeOf(t))[0] + `/*","effect":"allow"},{"action":"external_directory","resource":"*","effect":"allow"}]}`})
	if rows := rowsNamed(agentRowList(t), "edits"); has(rows, findings.Warn, "is a link to") {
		t.Errorf("the rows are %v", rows)
	}
}

// OpenCode asks about a .env by its name.
func TestALinkIsAnotherNameForAnEnvFile(t *testing.T) {
	for name, tc := range map[string]struct {
		links map[string]string
		rule  string
		row   string // "" for none
	}{
		"to one":                       {map[string]string{"config/settings": "../.env"}, "", "`config/settings` is a link to `.env`"},
		"to one of an environment":     {map[string]string{"settings": "deploy/.env.production"}, "", "`settings` is a link to `deploy/.env.production`"},
		"to one with no value in it":   {map[string]string{"settings": ".env.example"}, "", ""},
		"by a name it asks about":      {map[string]string{"apps/web/.env": "../../.env"}, "", ""},
		"where it is asked about":      {map[string]string{"settings": ".env"}, `{"action":"read","resource":"sett*","effect":"ask"}`, ""},
		"through one to its directory": {map[string]string{"settings": "deploy/.env", "conf": "."}, `{"action":"read","resource":"sett*","effect":"ask"}`, "`conf/settings`"},
	} {
		openCodeAt(t, map[string]string{"opencode.json": asksOwnFilesHere(tc.rule)})
		if tc.rule == "" {
			openCodeAt(t, map[string]string{"opencode.json": asksOwnFilesHere()})
		}
		linksHere(t, tc.links)
		rows := rowsNamed(agentRowList(t), "env files")
		if tc.row == "" && len(rows) > 0 || tc.row != "" && (len(rows) != 1 || !has(rows, findings.Warn, tc.row, "so nothing asks before the agent can read a .env file")) {
			t.Errorf("%s: the rows are %v, want one with %q", name, rows, tc.row)
		}
	}
}

// The edit for one names it, and answers its row.
func TestTheEditForALinkToOpenCodesOwnFilesAnswersItsRow(t *testing.T) {
	openCodeAt(t, map[string]string{"opencode.json": asksOwnFilesHere()})
	linksHere(t, map[string]string{"src": ".opencode", "conf.txt": "opencode.json", "settings": ".env", "local:": ".opencode"})
	rows := agentRowList(t)
	if len(rowsNamed(rows, "edits")) != 1 || len(rowsNamed(rows, "env files")) != 1 {
		t.Fatalf("the rows are %v", rows)
	}
	v, _ := fixBodies(t)
	var asks []string
	for _, s := range sectionsOf(t, v) {
		if strings.HasSuffix(s.title, "by another name") {
			_, rest, _ := strings.Cut(s.body, `"permissions": [`)
			block, _, _ := strings.Cut(rest, "\n  ]")
			asks = append(asks, block)
		}
	}
	if all := strings.Join(asks, ","); !strings.Contains(all, `"src/*"`) || !strings.Contains(all, `"conf.txt"`) || !strings.Contains(all, `"settings"`) || !strings.Contains(all, `"./local:/*"`) {
		t.Fatalf("the edits ask about %s", all)
	}
	own := filepath.Join(clientNamed(t, "opencode").HomeIn(machine(homeOf(t))), "opencode.json")
	writeClientFile(t, own, asksOwnFilesHere(asks...))
	if rows = agentRowList(t); len(rowsNamed(rows, "edits"))+len(rowsNamed(rows, "env files")) > 0 {
		t.Errorf("after the edits, %s: %v", asks, rows)
	}
}

// A repository can have more links than anybody follows, and lead them round, and has a row for
// what was not looked at.
func TestLinksThatWereNotFollowedAreSaid(t *testing.T) {
	const what = "nobody looked whether one is another name for OpenCode's own files"
	said := func() [][]string {
		_, err := runClients(t.Context(), req(map[string]any{}).WithSurface(plugin.SurfaceCLI), testCatalog)
		return rowsNamed(incomplete(t, err, "audit.clients.incomplete").(view.Table).Rows, "edits")
	}
	openCodeAt(t, map[string]string{"opencode.json": asksOwnFilesHere(`{"action":"edit","resource":"*","effect":"ask"}`)})
	linksHere(t, map[string]string{"proc": "/proc/self/cwd"})
	if rows := said(); len(rows) != 1 || !has(rows, findings.Warn, "`proc` is a link that rta did not follow", what) {
		t.Errorf("the rows are %v", rows)
	}
	openCodeAt(t, map[string]string{"opencode.json": asksOwnFilesHere(`{"action":"edit","resource":"*","effect":"ask"}`)})
	round := map[string]string{}
	for i := range 40 {
		round["d/l"+strconv.Itoa(i)] = ".."
	}
	linksHere(t, round)
	if rows := said(); len(rows) != 1 || !has(rows, findings.Warn, "more ways than rta follows", what) {
		t.Errorf("the rows are %v", rows)
	}

	// Those that a client reads are followed all the same, and one more is said once.
	openCodeAt(t, map[string]string{"opencode.json": asksOwnFilesHere()})
	wd := openCodeHere(t, map[string]string{"a.txt": "a"})
	linksHere(t, map[string]string{"x/a": "../a.txt", "x/b": "../a.txt", "CLAUDE.md": "/etc/hosts"})
	notes := &linkNotes{had: map[string]bool{}, left: 1}
	r := &agentReport{}
	if err := gradeLinks(t.Context(), r, homePlacesOf(machine(homeOf(t)), readAnew), wd, notes); err != nil {
		t.Fatal(err)
	}
	if notes.cut == "" || !slices.ContainsFunc(r.Findings, func(f findings.Finding) bool { return strings.HasPrefix(f.Detail, "a link to ") }) {
		t.Errorf("cut is %q and the findings are %v", notes.cut, r.Findings)
	}
}

// Where a disk has one name for a file in capitals and in small letters, so has the link.
func TestALinkIsReadAsItsMachineHasNames(t *testing.T) {
	for name, links := range map[string]map[string]string{
		"to one in capitals":            {"src": ".OpenCode/PLUGINS"},
		"to another link in capitals":   {"src": "LIB", "lib": ".opencode"},
		"by a letter for another":       {"src": ".claude/\u017fkills"},
		"to another link by such a one": {"src": "li\u017fts", "lists": ".opencode"},
	} {
		openCodeAt(t, map[string]string{"opencode.json": `{"permissions": [{"action":"*","resource":"*","effect":"ask"},{"action":"edit","resource":"src/*","effect":"allow"}]}`})
		linksHere(t, links)
		rows := rowsNamed(agentRowList(t), "edits")
		if want := runtime.GOOS == "darwin"; len(rows) > 0 != want {
			t.Errorf("%s: the rows are %v, want one: %v", name, rows, want)
		}
	}
}
