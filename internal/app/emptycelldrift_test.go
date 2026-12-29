package app

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/sdk/spelling"
)

// dashExempt is where the source may spell the mark of an empty cell by itself: a
// sentence, where a value left out would leave a hole, and never a cell. Keyed as
// columnCaseExempt is.
var dashExempt = map[string]string{
	"builtin/agent/sessions.go": "orDash",
}

// aDash is a string that is a dash and nothing more, in either way Go spells one.
var aDash = regexp.MustCompile("[\"`][-—][\"`]")

// A cell with nothing in it is left empty, and the renderer draws the dash for a person
// (cli.NoValue). Written into the cell it was in every format, spelled "—" by one table and
// "-" by the next, and a script had to know which.
func TestNoBuiltinWritesTheMarkOfAnEmptyCell(t *testing.T) {
	fset := token.NewFileSet()
	files, exempted := 0, 0
	for _, root := range []string{"../../builtin", "."} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			files++
			// Most files have neither, and parsing them all is seconds under the race detector.
			if !aDash.Match(src) {
				return nil
			}
			file, err := parser.ParseFile(fset, path, src, 0)
			if err != nil {
				return err
			}
			rel := strings.TrimPrefix(filepath.ToSlash(path), "../../")
			for _, decl := range file.Decls {
				fn, _ := decl.(*ast.FuncDecl)
				for _, at := range spelling.EmptyMarks(decl) {
					if fn != nil && fn.Name.Name == dashExempt[rel] {
						exempted++
						continue
					}
					t.Errorf("%s: a dash is written for a value there is none of: leave it empty, and the renderer draws the mark", fset.Position(at))
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if files == 0 || exempted != len(dashExempt) {
		t.Errorf("read %d files and met %d of the %d exempt functions", files, exempted, len(dashExempt))
	}
}
