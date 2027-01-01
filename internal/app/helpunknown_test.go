package app

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/view"
)

// helpLine runs a command line as main does.
func helpLine(t *testing.T, reg *registry.Registry, line string) (string, error) {
	t.Helper()
	isolate(t)
	root := NewRoot(reg, "test")
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&bytes.Buffer{})
	root.SetArgs(strings.Fields(line))
	err := Execute(context.Background(), root, "test", "", nil)
	return out.String(), err
}

// `rta pg status --help` with pg not installed printed the help of rta itself and exited 0. What
// was missing was said only to somebody who left the flag out.
func TestHelpWithAFlagForACommandThatDoesNotExistIsAUsageError(t *testing.T) {
	const pg = "pg is a first-party plugin — `rta plugin install pg` installs it"
	for line, want := range map[string][2]string{
		"pg --help":            {`unknown command "pg" for "rta"`, pg},
		"pg status --help":     {`unknown command "pg" for "rta"`, pg},
		"pg status -h":         {`unknown command "pg" for "rta"`, pg},
		"--help pg":            {`unknown command "pg" for "rta"`, pg},
		"help pg":              {`unknown command "pg" for "rta"`, pg},
		"help postgres":        {`unknown command "postgres" for "rta"`, "postgres is the first-party plugin pg"},
		"demo item lst --help": {`unknown command "lst" for "rta demo item"`, "did you mean `rta demo item list`?"},
		"mcp serv --help":      {`unknown command "serv" for "rta mcp"`, "did you mean `rta mcp serve`?"},
		"completion nope -h":   {`unknown command "nope" for "rta completion"`, ""},
	} {
		t.Run(line, func(t *testing.T) {
			out, err := helpLine(t, testRegistry(t), line)
			var ve *view.Error
			if !errors.As(err, &ve) || ve.Code != CodeUsage || ve.Message != want[0] || !strings.Contains(ve.Hint, want[1]) {
				t.Errorf("answered %#v, want %q and a hint that says %q", err, want[0], want[1])
			}
			if out != "" {
				t.Errorf("and printed %q", out)
			}
		})
	}
}

// What is no command and no mistake either: a name, a value, and nothing at all.
func TestHelpIsGivenForEveryLineThatNamesACommand(t *testing.T) {
	reg, err := NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	for line, want := range map[string]string{
		"--help":                  "rta doctor",
		"sys --help":              "rta sys",
		"sys cpu --help":          "rta sys cpu",
		"sys cpu extra --help":    "rta sys cpu",
		"lock claude --help":      "rta lock",
		"explain pg.query --help": "rta explain",
	} {
		t.Run(line, func(t *testing.T) {
			if out, err := helpLine(t, reg, line); err != nil || !strings.Contains(out, want) {
				t.Errorf("answered %v and printed %q, want the help that names %q", err, out, want)
			}
		})
	}
}
