package plugin

import (
	"strings"
	"testing"
)

// A Piped input is text the CLI may read from a pipe when it is left out,
// and one every other surface requires. A declaration under which the pipe
// could never be read, or the requirement never met, is refused where its
// author is.
func TestAPipedInputIsOptionalTextNothingElseFills(t *testing.T) {
	declare := func(f Field) error {
		return Plugin{Name: "demo", Summary: "demo", Capabilities: []Capability{{
			ID: "demo.decode", Summary: "decode", Safety: Read, Run: noop, Inputs: []Field{f},
		}}}.Validate()
	}
	for _, f := range []Field{
		{Name: "token", Type: Secret, Positional: true, Piped: true},
		{Name: "input", Type: Text, Positional: true, Piped: true},
		{Name: "words", Type: Secret, Piped: true},
		{Name: "body", Type: String, Piped: true},
		{Name: "data", Type: SecretSlice, Piped: true},
	} {
		if err := declare(f); err != nil {
			t.Errorf("%+v was refused: %v", f, err)
		}
	}
	for _, tc := range []struct {
		f    Field
		says string
	}{
		{Field{Name: "token", Type: Secret, Piped: true, Required: true}, "Required"},
		{Field{Name: "token", Type: String, Piped: true, Default: "x"}, "Default"},
		{Field{Name: "token", Type: String, Piped: true, Config: "token"}, "Config"},
		{Field{Name: "token", Type: Secret, Piped: true, Local: true}, "Local"},
		{Field{Name: "count", Type: Int, Piped: true}, "a pipe carries text"},
		{Field{Name: "keys", Type: StringSlice, Piped: true}, "a pipe carries text"},
		{Field{Name: "mode", Type: String, Piped: true, Options: []string{"a", "b"}}, "a pipe carries free text"},
	} {
		if err := declare(tc.f); err == nil || !strings.Contains(err.Error(), tc.says) {
			t.Errorf("%+v: %v, want a refusal naming %q", tc.f, err, tc.says)
		}
	}
}

// There is one pipe, so a second input marked for it would be left empty while its
// declaration says it is read.
func TestOneInputOfACapabilityIsReadFromThePipe(t *testing.T) {
	err := Plugin{Name: "demo", Summary: "demo", Capabilities: []Capability{{
		ID: "demo.seal", Summary: "seal", Safety: Read, Run: noop,
		Inputs: []Field{{Name: "text", Type: Text, Piped: true}, {Name: "key", Type: Secret, Piped: true}},
	}}}.Validate()
	if err == nil || !strings.Contains(err.Error(), `"text" and "key" Piped`) {
		t.Errorf("two inputs read from one pipe: %v, want a refusal naming both", err)
	}
}

// A key that opens nothing to fill in cannot open a capability whose Piped input the
// form would have asked for: the TUI has no pipe.
func TestABareKeyCannotLeaveAPipedInputOut(t *testing.T) {
	declare := func(piped bool) error {
		return Plugin{Name: "demo", Summary: "demo", Capabilities: []Capability{
			{ID: "demo.list", Summary: "list", Safety: Read, Run: noop,
				Actions: []Action{{Key: "s", Label: "seal", Target: "demo.seal", Source: ActionNone, Bare: true}}},
			{ID: "demo.seal", Summary: "seal", Safety: Read, Run: noop,
				Inputs: []Field{{Name: "text", Type: Text, Piped: piped}}},
		}}.Validate()
	}
	if err := declare(false); err != nil {
		t.Fatalf("a bare key to a capability that needs nothing was refused: %v", err)
	}
	if err := declare(true); err == nil || !strings.Contains(err.Error(), `requires "text"`) {
		t.Errorf("a bare key to a capability that needs a text: %v, want a refusal naming it", err)
	}
}

// What the CLI says of a Piped input it was not given names both ways to give it, and
// the command as it is typed.
func TestALeftOutPipedInputIsAskedForByPipe(t *testing.T) {
	f := Field{Name: "text", Type: Text, Positional: true, Piped: true}
	c := Capability{ID: "demo.seal", Inputs: []Field{f}}
	verr := MissingInput(c, f, SurfaceCLI)
	if verr.Code != "core.input.missing" || verr.Input != "text" ||
		verr.Message != "`rta demo seal` needs <text>" ||
		verr.Hint != "give it on the command line, or pipe it in: `… | rta demo seal`" {
		t.Errorf("at a terminal: %+v", verr)
	}
	// Nobody is sent to put a credential in the shell's history.
	c.Inputs[0].Type = Secret
	if verr := MissingInput(c, c.Inputs[0], SurfaceCLI); verr.Hint != "pipe it in: `… | rta demo seal`, or run it at a "+
		"terminal and type it when it is asked for" {
		t.Errorf("a credential, at a terminal: %+v", verr)
	}
	for _, s := range []Surface{SurfaceMCP, SurfaceTUI} {
		if verr := MissingInput(c, f, s); strings.Contains(verr.Hint, "pipe") {
			t.Errorf("surface %q has no pipe and is told of one: %q", s, verr.Hint)
		}
	}
}
