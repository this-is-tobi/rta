package yamlguard

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// aliasBomb builds a "billion laughs"-style bomb: 6 levels of 10x fan-out,
// well under 1 KB on disk, decoding (unguarded) into 1.1 million values.
// Large enough to prove decoding really would explode; small enough that
// proving it — by letting a decoder actually run — does not hang the machine
// running this test. A real attack goes further: two more levels took the
// measured policy-file case to 37.8 seconds and 34.7 GB.
func aliasBomb() string {
	var b strings.Builder
	b.WriteString("a0: &a0 [x, x, x, x, x, x, x, x, x, x]\n")
	for i := 1; i < 6; i++ {
		fmt.Fprintf(&b, "a%d: &a%d [", i, i)
		for j := range 10 {
			if j > 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "*a%d", i-1)
		}
		b.WriteString("]\n")
	}
	return b.String()
}

func TestParseRefuses(t *testing.T) {
	for _, c := range []struct {
		name string
		yaml string
		want bool
	}{
		{"an ordinary document passes", "output: pretty\ntheme: dark\n", false},
		{"an anchor is refused", "a: &x 1\nb: 2\n", true},
		{"an alias is refused", "a: &x 1\nb: *x\n", true},
		{"a merge key is refused", "base: &b {k: v}\nuse:\n  <<: *b\n", true},
		{"an anchor in a later document is refused", "a: 1\n---\nb: &x 1\n", true},
		{"an expansion bomb is refused", aliasBomb(), true},
		{"empty is not an error", "", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			err := refuse([]byte(c.yaml))
			if got := err != nil; got != c.want {
				t.Fatalf("Parse returned %v, want refusal=%v", err, c.want)
			}
			if c.want && !errors.Is(err, ErrAnchors) {
				t.Fatalf("refusal did not wrap ErrAnchors: %v", err)
			}
		})
	}
	// Somebody who mistyped a file is told so, and not that rta would not read it.
	if err := refuse([]byte("\t\tnot: [yaml\n")); err == nil || Refused(err) {
		t.Errorf("no YAML at all: %v, want the parser's own refusal", err)
	}
}

// The tree is that of the first document that says something: a file of rta's
// own is often begun with a marker, a comment, or a directive, and the parser
// makes a document of each.
func TestTheFirstDocumentThatSaysSomethingIsTheOneRead(t *testing.T) {
	for text, want := range map[string]int{
		"a: 1\n": 1, "---\na: 1\n": 1, "%YAML 1.2\n---\na: 1\n": 1, "# c\n---\n---\na: 1\n---\n# d\n---\n": 1, "a: 1\n...\n": 1, "": 0, "# c\n": 0, "---\n---\n": 0,
	} {
		var v struct{ A int }
		if err := Unmarshal([]byte(text), &v); err != nil || v.A != want {
			t.Errorf("%q: a = %d, %v; want %d", text, v.A, err, want)
		}
	}
}

// What a second document says would be dropped without a word, and in a policy
// that is a limit somebody wrote. It is refused, by the line it begins on.
func TestASecondDocumentIsRefused(t *testing.T) {
	for text, line := range map[string]int{
		"a: 1\n---\na: 2\n":                 2,
		"---\na: 1\n--- # more\nb: 2\n":     3,
		"a: 1\n---\n---\n# c\n---\nb: 2\n":  5,
		"a: 1\n...\nb: 2\n":                 3,
		"a: 1\n...\n%YAML 1.2\n---\nb: 2\n": 4,
		"a: 1\n---\nnull\n":                 2,
		"~\n---\na: 1\n":                    2,
	} {
		var v struct{ A int }
		err := Unmarshal([]byte(text), &v)
		if !errors.Is(err, ErrDocuments) || !Refused(err) || !strings.Contains(err.Error(), fmt.Sprintf("on line %d", line)) {
			t.Errorf("%q: %v, want the document that begins on line %d refused", text, err, line)
		}
	}
}

// The property that makes this a fix rather than a slower way to hit the same
// wall: the refusal costs what parsing the bytes costs, not what expanding
// them would have.
func TestTheRefusalIsProportionalToTheBytesNotTheExpansion(t *testing.T) {
	done := make(chan error, 1)
	go func() { done <- refuse([]byte(aliasBomb())) }()
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("the bomb was not refused")
		}
	// A guard against a hang, not a measure of speed: refusing the bomb takes
	// microseconds, and what says it was refused is the error above. Two
	// seconds was a stall of a loaded runner away from a failure for a
	// refusal that had in fact been fast.
	case <-time.After(10 * time.Second):
		t.Fatal("Parse did not return within 10s — it expanded the bomb instead of refusing it")
	}
}

// sources are the packages that turn YAML somebody wrote into rta's own values.
// Named rather than derived, because the list is the point: a config shared
// between machines, a policy file a cloned repository can ship, a manifest from
// an index somebody else merges to, a list of servers, whatever an agent sends
// codec.data, and what stands in front of an agent that a project brings for an
// AI client. Every one of them is read before anything about it is trusted, and
// a renamed package silently stopping to be checked is the one way the test below
// lies.
//
// A package joining this list is a real decision: it means rta reads YAML from
// a new source. Make it here, in one line, rather than discovering it later.
var sources = []string{
	"internal/app", // the config it wrote itself, read back
	"internal/config",
	"internal/policy",
	"internal/plugindist",
	"internal/operator",
	"builtin/audit",
	"builtin/codec",
}

// direct are the library's own ways to read YAML, by the package that has them:
// each parses text nobody has judged, or decodes with a decoder that panics on
// some documents (a tagged single value where a list belongs).
var direct = map[string][]string{
	"yaml":    {"Unmarshal", "NewDecoder", "NodeToValue", "YAMLToJSON"},
	"parser":  {"Parse"},
	"lexer":   {"Tokenize"},
	"scanner": {"Scanner"},
}

// The guard only works if it runs, and it only runs if somebody remembers to
// call it. config had it for a full round while policy and plugindist — the
// two files reached from a *repository* rather than from the operator's own
// config directory — did not, because nothing checked; and later the check of
// the config's keys parsed the same text beside the guard. So nothing outside
// yamlguard reads YAML with the library itself, in any package, and everything
// yamlguard has to read it with refuses the text first.
//
// Parsed rather than grepped, for the same reason the sibling drift tests are:
// the comments around these calls name yaml.Unmarshal, and a comment naming
// the rule must not trip it.
func TestEveryYAMLReadIsGuarded(t *testing.T) {
	root := repoRoot(t)
	fset := token.NewFileSet()
	reads := map[string]bool{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if entry.IsDir() {
			if name := entry.Name(); rel != "." && (strings.HasPrefix(name, ".") || name == "testdata" || name == "node_modules") ||
				rel == filepath.Join("internal", "yamlguard") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		text, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		if !strings.Contains(string(text), "goccy/go-yaml") && !strings.Contains(string(text), "internal/yamlguard") {
			return nil
		}
		file, err := parser.ParseFile(fset, path, text, 0)
		if err != nil {
			return err
		}
		if guardedReads(t, fset, rel, file) {
			reads[filepath.ToSlash(filepath.Dir(rel))] = true
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, pkg := range sources {
		if !reads[pkg] {
			t.Errorf("%s reads no YAML; did the package move, or stop?", pkg)
		}
		delete(reads, pkg)
	}
	for pkg := range reads {
		t.Errorf("%s reads YAML and is not one of the sources this test lists", pkg)
	}
}

// guardedReads reports whether the file reads YAML, and fails the test for each
// function that does it past the guard.
func guardedReads(t *testing.T, fset *token.FileSet, rel string, file *ast.File) bool {
	t.Helper()
	yamlNames := map[string]string{}
	for _, spec := range file.Imports {
		path := strings.Trim(spec.Path.Value, `"`)
		name := path[strings.LastIndex(path, "/")+1:]
		if path == "github.com/goccy/go-yaml" {
			name = "yaml"
		} else if !strings.HasPrefix(path, "github.com/goccy/go-yaml/") && name != "yamlguard" {
			continue
		}
		local := name
		if spec.Name != nil {
			local = spec.Name.Name
		}
		yamlNames[local] = name
	}
	reads := false
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Body == nil {
			continue
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			id, ok := sel.X.(*ast.Ident)
			if !ok {
				return true
			}
			pkg := yamlNames[id.Name]
			for _, name := range direct[pkg] {
				if strings.HasPrefix(sel.Sel.Name, name) {
					t.Errorf("%s:%d: %s calls %s.%s on text that nothing has judged; read it through yamlguard",
						rel, fset.Position(sel.Pos()).Line, fn.Name.Name, pkg, sel.Sel.Name)
				}
			}
			if pkg == "yamlguard" && (strings.HasPrefix(sel.Sel.Name, "Unmarshal") || strings.HasPrefix(sel.Sel.Name, "Parse")) {
				reads = true
			}
			return true
		})
	}
	return reads
}

func repoRoot(t *testing.T) string {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no go.mod found above the test's working directory")
		}
		dir = parent
	}
}
