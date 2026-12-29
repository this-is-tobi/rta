package spelling

import (
	"go/ast"
	"go/token"
	"strconv"
)

// EmptyMarks is where node writes the mark of a value there is none of, a string of its own that is
// a dash. A cell that holds nothing is left empty, and the renderer draws the mark for a person:
// written into the cell it is in every format, and whoever reads it from json or csv has to know
// how this one table spells it.
//
// The em dash is read wherever it is, and the hyphen, which is also an argument and a name for
// standard input, only where it is given to a cell or handed back. One that stands in a sentence
// is as right as it is there, and is found all the same.
func EmptyMarks(node ast.Node) []token.Pos {
	var out []token.Pos
	is := func(e ast.Expr, mark string) bool {
		lit, ok := e.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return false
		}
		s, err := strconv.Unquote(lit.Value)
		return err == nil && s == mark
	}
	hyphens := func(in []ast.Expr) {
		for _, e := range in {
			if is(e, "-") {
				out = append(out, e.Pos())
			}
		}
	}
	ast.Inspect(node, func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.BasicLit:
			if is(n, "—") {
				out = append(out, n.Pos())
			}
		case *ast.ReturnStmt:
			hyphens(n.Results)
		case *ast.CallExpr:
			if sel, ok := n.Fun.(*ast.SelectorExpr); ok && sel.Sel.Name == "Plain" {
				hyphens(n.Args)
			}
		case *ast.KeyValueExpr:
			if key, ok := n.Key.(*ast.Ident); ok && key.Name == "Value" {
				hyphens([]ast.Expr{n.Value})
			}
		}
		return true
	})
	return out
}
