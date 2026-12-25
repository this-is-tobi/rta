package app

import (
	"context"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/pkg/view"
)

// clears is what a terminal that reads a byte at a time clears its screen for: the second
// byte of the character opens a control sequence.
const clears = "x\u00dbH\u00db2J"

func atTerminals(t *testing.T, stdout, stderr bool) {
	t.Helper()
	out, errOut := isTTY, stderrIsTerminal
	t.Cleanup(func() { isTTY, stderrIsTerminal = out, errOut })
	isTTY, stderrIsTerminal = func() bool { return stdout }, func() bool { return stderr }
}

func plainASCII(s string) bool {
	return !strings.ContainsFunc(s, func(r rune) bool { return r > 0x7f })
}

func TestATerminalThatReadsNoUTF8IsWrittenASCII(t *testing.T) {
	var ran []string
	reg := func() *registry.Registry { return confirmRegistry(t, &ran) }
	t.Setenv("LC_ALL", "C")
	atTerminals(t, true, true)
	asked := askedOf(t, "n", nil)
	for name, args := range map[string][]string{
		"the preview of a removal": {"demo", "item", "rm", clears}, "the inputs of a plugin's call": {"far", "thing", "rm", clears},
	} {
		_, errOut, _ := run(t, reg(), append(args, "--no-color")...)
		if !plainASCII(errOut) || !strings.Contains(errOut, `x\u00dbH\u00db2J`) || !strings.Contains(errOut, "Not confirmed") {
			t.Errorf("%s:\n%s", name, errOut)
		}
	}
	askYes(context.Background(), &strings.Builder{}, "Move pg back to "+clears+"? [y/N] ")
	for _, prompt := range *asked {
		if !plainASCII(prompt) {
			t.Errorf("asked %q", prompt)
		}
	}
	out, _, err := run(t, reg(), "demo", "item", "rm", clears, "--dry-run", "--no-color")
	if err != nil || !plainASCII(out) || !strings.Contains(out, `x\u00dbH`) {
		t.Errorf("an answer: %v %q", err, out)
	}
	if _, errOut, err := run(t, reg(), "demo", "item", "rm", "--no-color", "--nope="+clears); err == nil || !plainASCII(errOut) {
		t.Errorf("a refusal: %v %q", err, errOut)
	}
}

// The bytes of a pipe are for what reads it, whatever the locale of who runs the command,
// and a refusal is on the terminal although the answer is not.
func TestAPipeIsWrittenTheBytes(t *testing.T) {
	t.Setenv("LC_ALL", "C")
	atTerminals(t, false, true)
	if o := renderOptions(&cobra.Command{}, cli.Pretty, true); o.Spell {
		t.Error("a pipe is written spelled out")
	}
	if o := overQuestion(renderOptions(&cobra.Command{}, cli.Pretty, true)); !o.Spell {
		t.Error("a question over an answer that goes to a pipe is not spelled out")
	}
	refused := &view.Error{Code: "a.b", Message: clears}
	var b strings.Builder
	if err := drawError(&b, refused, renderOptions(&cobra.Command{}, cli.Pretty, true)); err != nil || !plainASCII(b.String()) {
		t.Errorf("a refusal beside a pipe: %v %q", err, b.String())
	}
	atTerminals(t, true, false)
	b.Reset()
	if err := drawError(&b, refused, renderOptions(&cobra.Command{}, cli.Pretty, true)); err != nil || !strings.Contains(b.String(), clears) {
		t.Errorf("a refusal written to a file: %v %q", err, b.String())
	}
}

func TestARefusalIsDrawnForStandardError(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") || e.Name() == "output.go" {
			continue
		}
		file, err := parser.ParseFile(fset, e.Name(), nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(file, func(n ast.Node) bool {
			sel, ok := n.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "RenderError" && sel.Sel.Name != "RenderWarning" {
				return true
			}
			if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "cli" {
				t.Errorf("%s: cli.%s called by hand: drawError and drawWarning ask what standard error is",
					fset.Position(sel.Pos()), sel.Sel.Name)
			}
			return true
		})
	}
}
