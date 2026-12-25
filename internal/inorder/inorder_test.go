package inorder_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/inorder"
)

type row struct {
	key  int
	name string
	came int
}

// What the standard library's stable sort does is what By is, at every length the sort
// under it treats apart and with few keys, so that most rows have another equal to them.
func TestByIsTheStableSort(t *testing.T) {
	seed := rand.Uint64()
	r := rand.New(rand.NewPCG(seed, 0))
	compare := func(a, b row) int { return a.key - b.key }
	for n := range 80 {
		for _, keys := range []int{1, 3, 1000} {
			got := make([]row, n)
			for i := range got {
				got[i] = row{key: r.IntN(keys), name: strings.Repeat("x", r.IntN(4)), came: i}
			}
			want := slices.Clone(got)
			slices.SortStableFunc(want, compare)
			if inorder.By(got, compare); !slices.Equal(got, want) {
				t.Fatalf("seed %d, %d rows of %d keys: %v, want %v", seed, n, keys, got, want)
			}
		}
	}
}

// A sort written out for a type of its own is some fifteen kilobytes that nothing on any
// screen says are there, so a new one is told here.
func TestEverySortOfOursIsBy(t *testing.T) {
	apart := []string{"SortFunc", "SortStableFunc", "SortedFunc", "SortedStableFunc"}
	root, fset, read := filepath.Join("..", ".."), token.NewFileSet(), 0
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			hidden := path != root && strings.HasPrefix(d.Name(), ".")
			if hidden || d.Name() == "testdata" || path == filepath.Join(root, "internal", "inorder") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		file, err := parser.ParseFile(fset, path, src, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		read++
		ast.Inspect(file, func(n ast.Node) bool {
			if sel, ok := n.(*ast.SelectorExpr); ok && slices.Contains(apart, sel.Sel.Name) {
				if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "slices" {
					t.Errorf("%s: slices.%s is compiled again for the type it sorts: use inorder.By",
						fset.Position(sel.Pos()), sel.Sel.Name)
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if read < 100 {
		t.Errorf("read %d files under %s: the module is not there", read, root)
	}
}
