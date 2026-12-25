package hook

import (
	"go/ast"
	"go/parser"
	"go/token"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/runners"
)

// A program that runs another is looked past, however it is told what to run: the line touches
// what the command in it does, and one that does nothing there touches less.
func TestWhatAnyProgramIsToldToRunIsRead(t *testing.T) {
	for _, way := range runners.All() {
		line := way.Line()
		touched := touches(line)
		read := touched != touches(way.Idle()) && slices.Contains(strings.Fields(touched), way.Does())
		switch {
		case !read && way.NotRead == "":
			t.Errorf("%q touched %q, and what it runs is %s", line, touched, way.Does())
		case read && way.NotRead != "":
			t.Errorf("%q is read, and is not to be: %s", line, way.NotRead)
		}
	}
}

// What this package has of a program that runs another, the audit of an agent's rules is held to
// as well, by the list that both are.
func TestEveryProgramThatRunsAnotherIsInTheListOfBoth(t *testing.T) {
	names := programsNamedIn(t, map[string][]string{
		"reach_words.go": {"runnings"},
		"code.go":        {"languageOf"},
		"reach_runs.go":  {"carries", "elsewhere"},
		"reach_shell.go": {"isShell", "injected", "scriptsOf", "readerOf"},
	})
	if len(names) < 100 {
		t.Fatalf("only %d programs are named in the tables: %q", len(names), names)
	}
	ways := runners.All()
	for _, name := range names {
		says := []string{name}
		for _, r := range runnings(name) {
			for sub := range strings.SplitSeq(r.sub, "|") {
				says = append(says, strings.TrimSpace(name+" "+sub))
			}
		}
		for _, words := range says {
			if !slices.ContainsFunc(ways, func(w runners.Way) bool { return w.Says(words) }) {
				t.Errorf("no line of internal/runners is for %q", words)
			}
		}
	}
}

// programsNamedIn are the programs that functions of this package, by the file they are in, tell
// one by: the cases of a switch, and what its name is compared to.
func programsNamedIn(t *testing.T, functions map[string][]string) (names []string) {
	t.Helper()
	text := func(e ast.Expr) {
		if lit, ok := e.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			s, err := strconv.Unquote(lit.Value)
			if err != nil {
				t.Fatal(err)
			}
			names = append(names, strings.Fields(s)...)
		}
	}
	isName := func(e ast.Expr) bool {
		id, ok := e.(*ast.Ident)
		return ok && id.Name == "name"
	}
	for file, of := range functions {
		parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, function := range of {
			i := slices.IndexFunc(parsed.Decls, func(d ast.Decl) bool {
				f, ok := d.(*ast.FuncDecl)
				return ok && f.Name.Name == function
			})
			if i < 0 {
				t.Fatalf("%s has no %s", file, function)
			}
			ast.Inspect(parsed.Decls[i], func(n ast.Node) bool {
				switch n := n.(type) {
				case *ast.CaseClause:
					for _, e := range n.List {
						text(e)
					}
				case *ast.BinaryExpr:
					if n.Op == token.EQL && isName(n.X) {
						text(n.Y)
					}
				case *ast.CallExpr:
					if f, ok := n.Fun.(*ast.Ident); ok && f.Name == "oneOf" && isName(n.Args[0]) {
						text(n.Args[1])
					}
				}
				return true
			})
		}
	}
	slices.Sort(names)
	return slices.Compact(names)
}
