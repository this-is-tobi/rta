package app

import (
	"context"
	"io"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// A value a flag cannot take exits 2 whoever reads it, the flag's type or the
// handler: nothing ran, and a script tells a typing mistake from a refusal.
func TestAValueAFlagCannotTakeExitsTwoWhoeverReadsIt(t *testing.T) {
	reg, err := NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	if _, errOut, err := runWith(t, reg, "", "note", "add", "a note"); err != nil {
		t.Fatalf("%v\n%s", err, errOut)
	}
	for _, c := range []struct{ line, code, says, hint string }{
		{"agent log --since 3x", "agent.log.since", `"3x" is not a time this understands`, "a span back from now"},
		{"agent log --since 10", "agent.log.since", `"10" is a number with no unit`, "`2h`"},
		{"agent session list --since 3x", "agent.session.since", `"3x" is not a time`, "a span back from now"},
		{"agent usage --since 3x", "agent.usage.since", `"3x" is not a time`, "a span back from now"},
		{"note add x --due 3x", "note.add.baddue", `unrecognized due date "3x"`, "a due date is today, tomorrow, a weekday, +3d"},
		{"note edit 1 --due 3x", "note.edit.baddue", `unrecognized due date "3x"`, "`none` clears it"},
		{"lock add x --ttl 10", CodeUsage, `for --ttl, not "10", which has no unit`, "--help"},
		{"lock add x --ttl 3x", CodeUsage, `for --ttl, not "3x"`, "--help"},
		{"use x --for 10", CodeUsage, `--for "10" has no unit`, "`30m`"},
		{"use x --for 3x", CodeUsage, `--for "3x" is not a length of time`, "`30m`"},
	} {
		// The same data folder for every line, or there is no note 1 to edit.
		root := NewRoot(reg, "test")
		root.SetOut(io.Discard)
		root.SetErr(io.Discard)
		root.SetArgs(strings.Fields(c.line))
		err := root.ExecuteContext(context.Background())
		if ExitCode(err) != 2 {
			t.Errorf("%s: exit %d, want 2: %v", c.line, ExitCode(err), err)
		}
		if ve := view.AsError(err, ""); ve.Code != c.code || !strings.Contains(ve.Message, c.says) || !strings.Contains(ve.Hint, c.hint) {
			t.Errorf("%s: want %s saying %q with %q in the hint: %+v", c.line, c.code, c.says, c.hint, ve)
		}
	}
}

// A setting that is a length of time is refused with the bounds it is held to and the
// unit it wants, whichever of the two the value lacks.
func TestALengthOfTimeSettingSaysItsBoundsAndItsUnit(t *testing.T) {
	reg := configRegistry(t)
	for _, value := range []string{"30", "soon"} {
		_, _, _, err := configRun(t, reg, "", "config", "set", "hooks.keep", value)
		if ve := view.AsError(err, ""); !strings.Contains(ve.Message, "takes a length of time from 1d to 3650d, with its unit") {
			t.Errorf("%s: %+v", value, ve)
		}
	}
}
