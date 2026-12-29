package spelling

import (
	"go/parser"
	"go/token"
	"testing"
)

func TestADashWrittenForNothingIsFound(t *testing.T) {
	src := "package p\n\nfunc cells(s string) []view.Cell {\n\tif s == \"-\" || strings.Cut(s, \"-\") {\n\t\treturn nil\n\t}\n" +
		"\tgone := \"—\"\n\treturn []view.Cell{view.Plain(\"-\"), view.Plain(gone), view.Plain(\"a — b\")}\n}\n\n" +
		"func version() string { return \"-\" }\n\nvar row = view.Pair{Key: \"-\", Value: \"-\"}\n"
	file, err := parser.ParseFile(token.NewFileSet(), "p.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := EmptyMarks(file); len(got) != 4 {
		t.Errorf("found %d dashes, want the one named, the one in a cell, the one handed back and the one of the pair", len(got))
	}
}
