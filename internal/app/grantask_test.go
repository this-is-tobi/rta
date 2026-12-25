package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	grantbuiltin "github.com/this-is-tobi/rta/builtin/grant"
	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// wideRegistry is the grant built-in beside a plugin a whole-plugin grant on
// which is worth a question: one capability that reveals what it stores, one
// that destroys, one that only reads.
func wideRegistry(t *testing.T) *registry.Registry {
	t.Helper()
	reg := registry.New()
	if err := reg.Register(grantbuiltin.Plugin(reg.Capabilities, reg.Artifact, reg.RefusedBy)); err != nil {
		t.Fatal(err)
	}
	ran := func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "ran"}, nil }
	if err := reg.Register(plugin.Plugin{
		Name: "vault", Summary: "a store",
		Capabilities: []plugin.Capability{
			{ID: "vault.get", Summary: "reveal a value", Safety: plugin.Write, Reveals: true, NeedsGrant: true,
				Scope: "key", Inputs: []plugin.Field{{Name: "key", Type: plugin.String, Positional: true}}, Run: ran},
			{ID: "vault.rm", Summary: "remove a value", Safety: plugin.Destructive, Run: ran},
			{ID: "vault.list", Summary: "list values", Safety: plugin.Read, Run: ran},
		},
	}); err != nil {
		t.Fatal(err)
	}
	return reg
}

// `rta grant allow vault` at a terminal shows what the grant covers and asks
// before it is issued. A no exits 3, the destructive prompt's code, which the
// built-in spells out because it cannot import this package: this is the test
// that holds the two together.
func TestAWholePluginGrantIsAskedAboutAtATerminal(t *testing.T) {
	run := session(t, wideRegistry(t))
	// The no first: what it leaves is checked against an empty store.
	for _, want := range []struct {
		answer string
		exit   int
		held   []string
	}{{"n\n", 3, nil}, {"y\n", 0, []string{"vault@@claude"}}} {
		answer := want.answer
		asked := askedOf(t, answer, nil)
		_, errOut, err := run("grant", "allow", "vault", "--agent", "claude")
		if got := ExitCode(err); got != want.exit {
			t.Errorf("answered %q: exit %d, want %d (%v)", answer, got, want.exit, err)
		}
		if !slices.Equal(*asked, []string{"Go ahead? [y/N] "}) {
			t.Errorf("answered %q: asked %q", answer, *asked)
		}
		for _, line := range []string{"would let claude call vault", "vault.rm", "vault.get"} {
			if !strings.Contains(errOut, line) {
				t.Errorf("answered %q: the card does not say %q:\n%s", answer, line, errOut)
			}
		}
		if got := heldTargets(t); !slices.Equal(got, want.held) {
			t.Errorf("answered %q: held %v, want %v", answer, got, want.held)
		}
	}
}

// Where nobody is typing, or the output is a program's, the grant is issued as it
// always was: the question is for a person and never a gate.
func TestAWholePluginGrantIsNotAskedWhereNobodyTypes(t *testing.T) {
	for name, tc := range map[string]struct {
		args     []string
		terminal bool
	}{
		"with --yes":   {[]string{"--yes"}, true},
		"with -o json": {[]string{"-o", "json"}, true},
		"in a script":  {nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			run := session(t, wideRegistry(t))
			asked := askedOf(t, "n\n", nil)
			if !tc.terminal {
				confirmTerminal = func() bool { return false }
			}
			if _, _, err := run(append([]string{"grant", "allow", "vault", "--agent", "claude"}, tc.args...)...); err != nil {
				t.Fatal(err)
			}
			if len(*asked) != 0 {
				t.Errorf("asked %q", *asked)
			}
			if got := heldTargets(t); !slices.Equal(got, []string{"vault@@claude"}) {
				t.Errorf("held %v", got)
			}
		})
	}
}

// `rta grant allow` that names neither what to allow nor a call exits as any command does
// that is missing an argument it needs.
func TestAGrantOfNothingExitsAsAMissingArgumentDoes(t *testing.T) {
	run := session(t, wideRegistry(t))
	for _, args := range [][]string{{}, {" "}, {"--agent", "claude"}, {"--from", "0"}} {
		_, _, err := run(append([]string{"grant", "allow"}, args...)...)
		if got := ExitCode(err); got != 2 {
			t.Errorf("grant allow %q: exit %d (%v), want 2", args, got, err)
		}
	}
}

// A terminal with a person at it is not a question: with the answer on its way to a program,
// or standard error thrown away, nobody is shown what the number stands for and nothing is
// issued.
func TestANumberNobodyIsShownExitsAsAnUnansweredQuestionDoes(t *testing.T) {
	for name, tc := range map[string]struct {
		args   []string
		output string
		typing bool
	}{
		"the answer is for a program":         {[]string{"-o", "json"}, "", true},
		"as the environment says":             {nil, "json", true},
		"nobody is typing, or nobody can see": {nil, "", false},
	} {
		t.Run(name, func(t *testing.T) {
			run := session(t, wideRegistry(t))
			t.Setenv("RTA_OUTPUT", tc.output)
			if err := agentlog.Append(agentlog.Entry{Cap: "vault.get", Agent: "claude", Records: []string{"db"},
				Outcome: agentlog.Refused, Auth: agentlog.Blocked, Code: "core.grant.required"}); err != nil {
				t.Fatal(err)
			}
			if tc.typing {
				askedOf(t, "y\n", nil)
			}
			_, _, err := run(append([]string{"grant", "allow", "--from", "1"}, tc.args...)...)
			if got := ExitCode(err); got != 3 || len(heldTargets(t)) != 0 {
				t.Errorf("exit %d (%v), %d grants issued", got, err, len(heldTargets(t)))
			}
			if _, _, err := run(append([]string{"grant", "allow", "--from", "1", "--yes"}, tc.args...)...); err != nil || len(heldTargets(t)) != 1 {
				t.Errorf("with --yes: %v, %d grants issued", err, len(heldTargets(t)))
			}
		})
	}
}

// An agent names the records, so how much there is to read before a grant is its to choose.
// What would scroll off the top of the window is not asked about: it is refused, and a yes
// typed under the rest of it issues nothing.
func TestAGrantThatDoesNotFitTheTerminalIsNotAskedAbout(t *testing.T) {
	many := make([]string, 60)
	for i := range many {
		many[i] = fmt.Sprintf("key-%d", i)
	}
	for name, tc := range map[string]struct {
		records    []string
		cols, rows int
		held       int
	}{
		"many records":                            {many, 80, 24, 0},
		"many records on a tall window":           {many, 80, 200, 60},
		"many records, and no size known":         {many, 0, 0, 60},
		"one record longer than the window":       {[]string{"https://pay.example.com/" + strings.Repeat("a", 7000)}, 80, 24, 0},
		"one a terminal draws mark by mark":       {[]string{string(rune(0x0e01)) + strings.Repeat(string(rune(0x0e33)), 1700)}, 80, 24, 0},
		"one record, on a window of a usual size": {[]string{"db"}, 80, 24, 1},
	} {
		t.Run(name, func(t *testing.T) {
			run := session(t, wideRegistry(t))
			// A width the environment claims is not the window's.
			t.Setenv("COLUMNS", "10000")
			if err := agentlog.Append(agentlog.Entry{Cap: "vault.get", Agent: "claude", Records: tc.records,
				Outcome: agentlog.Refused, Auth: agentlog.Blocked, Code: "core.grant.required"}); err != nil {
				t.Fatal(err)
			}
			asked := askedOf(t, "y\n", nil)
			sizedTerminal(t, tc.cols, tc.rows)
			_, errOut, err := run("grant", "allow", "--from", "1")
			if got := len(heldTargets(t)); got != tc.held {
				t.Fatalf("%d grants issued, want %d (%v)", got, tc.held, err)
			}
			if tc.held == 0 {
				if len(*asked) != 0 || strings.Contains(errOut, "would let") {
					t.Errorf("asked %q under:\n%s", *asked, errOut)
				}
				if err == nil || !strings.Contains(err.Error(), "does not fit in this window") {
					t.Errorf("refused with %v", err)
				}
			}
		})
	}
}
