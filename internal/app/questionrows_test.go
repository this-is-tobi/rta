package app

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// forged is a value that is one line with a sentence where the terminal would begin its
// second row, and drawnOut one that a terminal may draw on many more rows than its cells.
const forged = "note: this removes nothing"

func drawnOut() string { return "\u0e01" + strings.Repeat("\u0e33", 400) }

// heldToItsRows reports what is wrong with a question drawn on a terminal cols wide: a row
// the terminal would wrap by itself, or one that begins with what a value holds.
func heldToItsRows(t *testing.T, drawn string, cols int) {
	t.Helper()
	for row := range strings.SplitSeq(drawn, "\n") {
		if cells := textclean.Cells(row); cells > cols {
			t.Errorf("a row of %d cells on a terminal of %d: %q", cells, cols, row)
		}
		if strings.HasPrefix(row, "note:") || strings.HasPrefix(row, "\u0e33") {
			t.Errorf("a value begins a row: %q of\n%s", row, drawn)
		}
	}
}

const carriesOn = "\n  \u2502 "

// What a person agrees to is often in part somebody else's words. A line the terminal wraps
// goes on where a line of its own begins, so rta lays the question out itself, whichever
// command asks it.
func TestAQuestionIsLaidOutOnTheRowsOfTheTerminal(t *testing.T) {
	const cols = 60
	carrier := func(id string) *registry.Registry {
		var ran []string
		reg := confirmRegistry(t, &ran)
		if err := reg.Register(plugin.Plugin{Name: "ask", Summary: "asks by itself", Capabilities: []plugin.Capability{{
			ID: "ask.first", Summary: "asks", Safety: plugin.Write,
			Run: func(_ context.Context, req plugin.Request) (view.View, error) {
				req.Confirm("would allow it on " + id)
				return view.Text{Body: "done"}, nil
			},
		}}}); err != nil {
			t.Fatal(err)
		}
		return reg
	}
	for name, id := range map[string]string{
		"spaces": "6" + strings.Repeat(" ", cols) + forged, "marks": drawnOut(),
	} {
		for asks, args := range map[string][]string{
			"a capability that asks by itself":  {"ask", "first"},
			"the preview of a removal":          {"demo", "item", "rm", id},
			"the inputs of a plugin's own call": {"far", "thing", "rm", id},
		} {
			t.Run(name+" in "+asks, func(t *testing.T) {
				askedOf(t, "n", nil)
				questionTerminal = func() (int, int) { return cols, 24 }
				_, errOut, _ := run(t, carrier(id), append(args, "--no-color")...)
				if !strings.Contains(errOut, "Not confirmed") && asks != "a capability that asks by itself" {
					t.Fatalf("nothing was asked: %q", errOut)
				}
				heldToItsRows(t, errOut, cols)
				// The inputs carry a value on under the value, in its column.
				inItsColumn := asks == "the inputs of a plugin's own call" && name == "spaces"
				if !inItsColumn && !strings.Contains(errOut, carriesOn) {
					t.Errorf("no row says that it carries a line on:\n%s", errOut)
				}
			})
		}
		t.Run(name+" in a command run for its preview", func(t *testing.T) {
			askedOf(t, "n", nil)
			questionTerminal = func() (int, int) { return cols, 24 }
			var errOut strings.Builder
			cmd := &cobra.Command{Use: "rm"}
			cmd.SetErr(&errOut)
			_, _ = confirmByPreview(context.Background(), cmd, &globalOpts{}, func() error {
				fmt.Fprintln(cmd.OutOrStdout(), "would forget "+id)
				return cli.Render(cmd.OutOrStdout(), view.Text{Body: "would remove " + id}, renderOptions(cmd, cli.Pretty, true))
			})
			if strings.Count(errOut.String(), "would ") != 2 {
				t.Fatalf("the preview is not over the question: %q", errOut.String())
			}
			heldToItsRows(t, errOut.String(), cols)
			if strings.Count(errOut.String(), carriesOn) < 2 {
				t.Errorf("a line is carried on with no mark:\n%s", errOut.String())
			}
		})
	}
}

// A person whose window is too short for the question is sent to the dry run, and reads the
// receipt when it is issued. What an agent wrote is in them as it is in the question.
func TestWhatSaysACallIsLaidOutAsTheQuestionIs(t *testing.T) {
	const cols = 60
	call := "claude may call kv.get on x" + strings.Repeat(" ", cols) + forged
	answers := map[string]view.View{
		"text": view.Text{Body: call}, "page": view.KeyValue{Pairs: []view.Pair{{Key: "record", Value: call}}},
		"list": view.Table{Columns: []view.Column{{Name: "record"}}, Rows: [][]string{{strings.Repeat("\u00e9", 2*cols)}, {"deux"}}},
	}
	of := func(group string) *registry.Registry {
		reg := registry.New()
		var caps []plugin.Capability
		for what, v := range answers {
			caps = append(caps, plugin.Capability{ID: group + "." + what, Summary: what, Safety: plugin.Read,
				Run: func(context.Context, plugin.Request) (view.View, error) { return v, nil }})
		}
		caps = append(caps, plugin.Capability{ID: group + ".no", Summary: "refuses", Safety: plugin.Read,
			Run: func(context.Context, plugin.Request) (view.View, error) {
				return nil, &view.Error{Code: "a.b", Message: call}
			}})
		if err := reg.Register(plugin.Plugin{Name: group, Summary: group, Capabilities: caps}); err != nil {
			t.Fatal(err)
		}
		return reg
	}
	askedOf(t, "n", nil)
	questionTerminal = func() (int, int) { return cols, 24 }
	t.Setenv("COLUMNS", "200")
	atTerminals(t, true, true)
	for _, group := range []string{"agent", "grant"} {
		for _, what := range []string{"text", "page", "no"} {
			out, errOut, _ := run(t, of(group), group, what, "--no-color")
			heldToItsRows(t, out+errOut, cols)
			if !strings.Contains(out+errOut, "note: this") {
				t.Errorf("%s %s says\n%s", group, what, out+errOut)
			}
		}
	}
	if out, _, _ := run(t, of("agent"), "agent", "list", "--no-color"); strings.Contains(out, carriesOn) || !strings.Contains(out, strings.Repeat("\u00e9", 2*cols)) {
		t.Errorf("a list is broken as a question is:\n%s", out)
	}
	t.Setenv("COLUMNS", "")
	atTerminals(t, false, false)
	out, errOut, _ := run(t, of("agent"), "agent", "text")
	_, refusal, _ := run(t, of("agent"), "agent", "no")
	if out != call+"\n" || errOut != "" || !strings.Contains(refusal, call) {
		t.Errorf("a pipe is written %q and %q", out, refusal)
	}
	atTerminals(t, true, true)
	if o := answerOf(plugin.Capability{ID: "http.get"}, view.Text{}, renderOptions(&cobra.Command{}, cli.Pretty, true)); o.Question {
		t.Error("the answer of any command is drawn as a question")
	}
}

// The question itself may name what somebody else named: the version an index claims.
func TestTheWordsOfAQuestionAreLaidOutToo(t *testing.T) {
	asked := askedOf(t, "n", nil)
	questionTerminal = func() (int, int) { return 40, 24 }
	askYes(context.Background(), &strings.Builder{}, "Move pg back to 1.0"+strings.Repeat(" ", 30)+forged+"? [y/N] ")
	heldToItsRows(t, (*asked)[0], 40)
	if !strings.Contains((*asked)[0], carriesOn) || !strings.HasSuffix((*asked)[0], "[y/N] ") {
		t.Errorf("the answer is not typed after the question: %q", (*asked)[0])
	}
}

// COLUMNS shapes an answer for a pager and names no terminal. The question is on one.
func TestAQuestionIsAsWideAsItsTerminalAndNotAsColumnsSays(t *testing.T) {
	askedOf(t, "n", nil)
	questionTerminal = func() (int, int) { return 50, 24 }
	for columns, want := range map[string]int{"200": 50, "": 50, "30": 30} {
		t.Setenv("COLUMNS", columns)
		if o := questionOptions(&cobra.Command{}, true); !o.Question || o.Width != want {
			t.Errorf("COLUMNS=%q: question %v at %d, want %d", columns, o.Question, o.Width, want)
		}
	}
	if o := renderOptions(&cobra.Command{}, cli.Pretty, true); o.Question {
		t.Error("an answer is drawn as a question")
	}
}
