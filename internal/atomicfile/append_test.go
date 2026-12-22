package atomicfile

import (
	"go/ast"
	"go/token"
	"os"
	"path/filepath"
	"testing"
)

func TestAppendLineStartsOnALineOfItsOwn(t *testing.T) {
	for name, tc := range map[string]struct{ before, after string }{
		"a file that is not there":         {"", "new\n"},
		"a file that ends in a newline":    {"one\n", "one\nnew\n"},
		"a last line cut short":            {"one\ntw", "one\ntw\nnew\n"},
		"a last line without its newline":  {"one", "one\nnew\n"},
		"a file that ends in a blank line": {"one\n\n", "one\n\nnew\n"},
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "lines")
			if tc.before != "" {
				if err := os.WriteFile(path, []byte(tc.before), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if err := AppendLine(path, []byte("new"), 0o600); err != nil {
				t.Fatal(err)
			}
			got, err := os.ReadFile(path)
			if err != nil || string(got) != tc.after {
				t.Errorf("the file holds %q (%v), want %q", got, err, tc.after)
			}
			if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o600 {
				t.Errorf("the file is %v (%v), want mode 0600", info.Mode(), err)
			}
		})
	}
}

func TestAppendLineLeavesTheLineItWasGivenAlone(t *testing.T) {
	backing := []byte("lineX")
	if err := AppendLine(filepath.Join(t.TempDir(), "lines"), backing[:4], 0o600); err != nil {
		t.Fatal(err)
	}
	if string(backing) != "lineX" {
		t.Errorf("the caller's bytes became %q", backing)
	}
}

// openers are the files outside this package that open one to append to and
// write no line through it, with the reason.
var openers = map[string]string{
	"internal/agentlog/agentlog.go": "Writable asks whether the record could be appended to, " +
		"and closes what it opened without writing",
}

// A file that grows a line at a time is written through AppendLine, wherever it
// is: opened and written by hand, the line after one that was cut short is lost
// with it, and nothing at the call says so.
func TestLinesAreAppendedThroughAppendLine(t *testing.T) {
	opened := map[string]bool{}
	forEachSource(t, func(rel string, file *ast.File, fset *token.FileSet) {
		if rel == "internal/atomicfile/atomicfile.go" {
			return
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			switch {
			case sel.Sel.Name == "OpenAppend":
				if openers[rel] != "" && !opened[rel] {
					opened[rel] = true
					return true
				}
			case sel.Sel.Name == "OpenFile" && len(call.Args) > 1 && opensToAppend(call.Args[1]):
			default:
				return true
			}
			t.Errorf("%s: opens a file to append to by hand, so a line written after one that was "+
				"cut short is lost with it: use atomicfile.AppendLine", fset.Position(call.Pos()))
			return true
		})
	})
	for rel := range openers {
		if !opened[rel] {
			t.Errorf("%s is exempted but no longer opens a file to append to: drop the exemption", rel)
		}
	}
}

func opensToAppend(flags ast.Expr) bool {
	found := false
	ast.Inspect(flags, func(n ast.Node) bool {
		if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "O_APPEND" {
			found = true
		}
		return true
	})
	return found
}
