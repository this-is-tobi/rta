package profile

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The check of a call and its run are built in different functions, and in the TUI
// in different files. A run whose fence was put in by hand would leave a scope blank
// that the check in front of it had answered, and go out past the fence with nothing
// refused; so Hold is the one place that writes either field, and what reads the
// allowlist for itself, to narrow a list on the screen, asks FenceOf.
func TestTheFenceOfACallIsSetInOnePlace(t *testing.T) {
	fset, held := token.NewFileSet(), 0
	for _, root := range []string{"../../internal", "../../builtin", "../../cmd"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			source, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			// Parsing all of rta is slow under the race detector, and a file that
			// spells neither name sets neither.
			if !bytes.Contains(source, []byte("Fence")) && !bytes.Contains(source, []byte("WholeScope")) {
				return nil
			}
			file, err := parser.ParseFile(fset, path, source, 0)
			if err != nil {
				return err
			}
			hold := func(n ast.Node) bool {
				in := path == filepath.Join("../../internal", "profile", "fence.go")
				fn, ok := n.(*ast.FuncDecl)
				return in && ok && fn.Name.Name == "Hold"
			}
			ast.Inspect(file, func(n ast.Node) bool {
				if hold(n) {
					held++
					return false
				}
				var written []ast.Expr
				switch n := n.(type) {
				case *ast.KeyValueExpr:
					written = []ast.Expr{n.Key}
				case *ast.AssignStmt:
					for _, to := range n.Lhs {
						if field, ok := to.(*ast.SelectorExpr); ok {
							written = append(written, field.Sel)
						}
					}
				}
				for _, w := range written {
					if name, ok := w.(*ast.Ident); ok && (name.Name == "Fence" || name.Name == "WholeScope") {
						t.Errorf("%s sets %s of a call by itself: use profile.Hold, as its check does", fset.Position(w.Pos()), name.Name)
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
	if held != 1 {
		t.Errorf("Hold was found %d times: this test reads the wrong files", held)
	}
}
