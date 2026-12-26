package aicli

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// mayName is the files outside this package that write a client's name in a
// string, with what of the client each one owns, or what else the word is
// there: an entry's name can be a plain word ("cursor"). A file that only
// wants to say a client's name, find its files or tell it from the others
// reads its entry.
var mayName = map[string]string{
	"internal/hook/table.go": "attaches to each entry the code that lays out its hooks file, " +
		"encodes an answer and reads its status line",
	"internal/usage/claude.go":               "reads the format of Claude Code's transcripts",
	"internal/usage/codex.go":                "reads the format of Codex's rollouts",
	"internal/usage/copilot.go":              "reads the format of Copilot CLI's session events",
	"internal/plans/codex.go":                "reads the plan's figures out of Codex's rollouts",
	"builtin/audit/clientsopencode.go":       "reads the rules of what OpenCode asks about, which it layers in a way of its own",
	"builtin/audit/clientsopencodecd.go":     "asks about OpenCode's files by their names from another directory, where a tool of its own goes",
	"builtin/audit/clientsopencodefronts.go": "reads the markdown files OpenCode takes code from, the skills of other clients among them",
	"builtin/audit/clientsopencodekinds.go":  "names the files OpenCode goes by in each directory, the skills of other clients among them",
	"builtin/audit/clientsopencodelinks.go":  "asks about OpenCode's files by the names that a project's links give them",
	"builtin/audit/clientsopencoderuns.go":   "reads what OpenCode starts by itself, which is where it differs from another client",
	"builtin/audit/clientsopencodesent.go":   "reads what OpenCode sends by itself",
	"builtin/audit/clientsopencodetext.go":   "reads the text of OpenCode's files as OpenCode does, which puts variables and files into it",
	"builtin/audit/clientsregistered.go":     "reads Claude Code's scopes and Codex's project layers, each by that client's own rules",
	"internal/config/hooks.go":               "keeps the configuration key hooks.plans.copilot",
	"internal/config/schema.go":              "describes the configuration key hooks.plans.copilot",
	"builtin/gitignore/catalogue.go":         "keeps the names the .gitignore templates are asked for by, an editor's among them",
	"builtin/gitignore/gitignore.go":         "shows an example with the template of an editor",
	"internal/app/configschema.go":           "names the editors that read the configuration's schema",
	"internal/render/tui/carried.go":         "names the inputs that say where a list goes on from, a cursor among them",
}

// What rta knows of a client was written in several tables, and the tables came
// to disagree: one client had three labels, and one of its files was looked for
// in two places. This is what makes the next copy visible: the name, the label,
// the directory and the variable of a client are written in its entry, and in
// the files that own one of its formats.
func TestAClientIsNamedInItsEntryAndNowhereElse(t *testing.T) {
	named := map[string]bool{}
	writtenNames(t, func(rel string, line int, what, literal string) {
		named[rel] = true
		if _, ok := mayName[rel]; !ok {
			t.Errorf("%s:%d: %.80q spells %s. If it means the client, read it from the client's entry "+
				"(internal/aicli), with a field for what a comparison by name was there to tell. If this "+
				"file owns a format of that client's, or the word is something else here, say which in mayName.",
				rel, line, literal, what)
		}
	})
	for rel := range mayName {
		if !named[rel] {
			t.Errorf("%s may name a client and names none: take it out of mayName", rel)
		}
	}
}

// writtenNames calls found for every string in the module's code, tests left
// out, that writes a fact of an entry.
func writtenNames(t *testing.T, found func(rel string, line int, what, literal string)) {
	t.Helper()
	facts := factsOf(Clients())
	root := moduleRoot(t)
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if d.IsDir() {
			if name := d.Name(); rel == filepath.Join("internal", "aicli") || name == "testdata" ||
				rel != "." && strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		ast.Inspect(file, func(n ast.Node) bool {
			if _, ok := n.(*ast.ImportSpec); ok {
				return false
			}
			lit, ok := n.(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				return true
			}
			text, err := strconv.Unquote(lit.Value)
			if err != nil {
				t.Errorf("%s:%d: %v", rel, fset.Position(lit.Pos()).Line, err)
				return true
			}
			for _, f := range facts {
				if f.writtenIn(text) {
					found(filepath.ToSlash(rel), fset.Position(lit.Pos()).Line, f.what, text)
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

type fact struct {
	what, text string
	in         *regexp.Regexp
}

// writtenIn looks for the text itself first: hardly any string of the module holds
// one, and an expression for each fact at each of them is a minute under the race
// detector.
func (f fact) writtenIn(s string) bool { return strings.Contains(s, f.text) && f.in.MatchString(s) }

// factsOf is what of each entry is written once: its name as a string of its
// own, as a comparison or a key is written, and its label, its short name, its
// directory and its variable anywhere in one.
func factsOf(clients []*Client) []fact {
	const before, after = `(?:^|[^\w.-])`, `(?:$|[^\w.-]|[.-](?:$|\W))`
	anywhere := func(what, text string) fact {
		return fact{what, text, regexp.MustCompile(before + regexp.QuoteMeta(text) + after)}
	}
	var out []fact
	for _, c := range clients {
		out = append(out, fact{"the name of " + c.Label, c.Name, regexp.MustCompile("^" + regexp.QuoteMeta(c.Name) + "$")})
		for what, text := range map[string]string{
			"the label " + c.Label: c.Label, "the short name of " + c.Label: c.Short,
			"the directory of " + c.Label: c.HomeDir, "the macOS directory of " + c.Label: c.MacHomeDir,
			"the variable of " + c.Label: c.HomeEnv, "the data directory of " + c.Label: c.DataDir,
		} {
			if text != "" {
				out = append(out, anywhere(what, text))
			}
		}
		for _, read := range c.Reads {
			out = append(out, anywhere("a place "+c.Label+" reads", strings.TrimSuffix(read, "/")))
		}
		for _, f := range c.SignIn {
			if at := strings.TrimSuffix(f.Path, "/"); f.Place == UnderHome {
				out = append(out, anywhere("where "+c.Label+" keeps its sign-in", at))
			}
		}
		for _, f := range c.Configs {
			if f.Env != "" {
				out = append(out, anywhere("the variable of a file of "+c.Label, f.Env))
			}
		}
	}
	return out
}

func TestAWrittenNameIsRecognised(t *testing.T) {
	facts := factsOf([]*Client{{Name: "thing", Label: "Big Thing", Short: "Thing", HomeDir: ".thing",
		MacHomeDir: "Library/Thing Files", HomeEnv: "THING_HOME", DataDir: ".share/thing", Configs: []Config{{Env: "THING_FILE"}},
		Reads: []string{"THING.md", ".things/rules/"}, SignIn: []Config{{Path: "auth.json"}, {Path: ".thingy/keys/", Place: UnderHome}}}})
	hit := func(text string) bool {
		for _, f := range facts {
			if f.writtenIn(text) {
				return true
			}
		}
		return false
	}
	for _, text := range []string{"thing", "Big Thing", "in Big Thing's file", "found by Thing.", "~/.thing/config.toml",
		"/.thing", ".thing", "$THING_HOME is set", "Library/Thing Files/User", "~/.share/thing", "$THING_FILE",
		"THING.md", "the THING.md of a project", ".things/rules/x.md", ".things/rules",
		"~/.thingy/keys/main.json"} {
		if !hit(text) {
			t.Errorf("%q names the client and was not seen", text)
		}
	}
	for _, text := range []string{"", "a thing or two", "Things", "hooks.plans.thing", ".thing-plugin/plugin.json",
		"a.thing", "MY_THING_HOME", "THING_HOMES", "SOMETHING.md", ".things/rulesets", ".things",
		"auth.json", ".thingy"} {
		if hit(text) {
			t.Errorf("%q does not name the client and was taken for one that does", text)
		}
	}
}

// moduleRoot is the directory above this one that holds go.mod.
func moduleRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "go.mod")); err != nil {
		t.Fatal(err)
	}
	return root
}
