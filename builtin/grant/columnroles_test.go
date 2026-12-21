package grant

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/builtin/internal/compact"
	core "github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/pkg/view"
)

func rosterAt(t *testing.T, tbl view.Table, width int) string {
	t.Helper()
	var out bytes.Buffer
	if err := cli.Render(&out, tbl, cli.Options{Format: cli.Pretty, NoColor: true, Width: width}); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// One grant that has every optional column: an agent, a role, an origin nobody
// watched, a connection, a note and a budget.
func fullRoster(t *testing.T, values map[string]any) view.Table {
	t.Helper()
	defer compact.Pretend(true)()
	setup(t)
	issueRows(t, core.Grant{Target: "kv.get", Scope: "db-password", Agent: "claude", Profile: "staging",
		Role: "reviewer", Note: "deploy check", MaxUses: 3})
	grants, verr := core.Load()
	if verr != nil {
		t.Fatal(verr)
	}
	grants[0].From = core.FromCommand
	if verr := core.Save(grants); verr != nil {
		t.Fatal(verr)
	}
	return listed(t, run(t, listH, values))
}

// A block drawn for a narrow terminal is headed by the capability the grant
// allows, with the record a field beneath it: every grant has a capability,
// and a grant that names no record would head its block with "any".
func TestAGrantBlockIsHeadedByTheCapabilityItAllows(t *testing.T) {
	tbl := fullRoster(t, nil)
	out := rosterAt(t, tbl, 24)
	if !strings.HasPrefix(out, "  kv.get\n") {
		t.Errorf("the block is not headed by the capability:\n%s", out)
	}
	if !strings.Contains(out, "db-password") {
		t.Errorf("the record is no longer said:\n%s", out)
	}
}

// A narrow terminal keeps who may read what, and gives up what is said about
// the grant first, in the order the roster's columns are ranked in. The
// capability, the record, the agent, the connection and the time left are never
// among them.
func TestANarrowRosterGivesUpWhatIsSaidAboutAGrantBeforeWhatItAllows(t *testing.T) {
	tbl := fullRoster(t, nil)
	var natural int
	for _, line := range strings.Split(rosterAt(t, tbl, 400), "\n") {
		natural = max(natural, len([]rune(line)))
	}
	var order []string
	for width := natural; width >= 30; width-- {
		out := rosterAt(t, tbl, width)
		for _, line := range strings.Split(out, "\n") {
			_, names, found := strings.Cut(line, "hidden to fit: ")
			if !found {
				continue
			}
			for _, n := range strings.Split(names, ", ") {
				if !slices.Contains(order, n) {
					order = append(order, n)
				}
			}
		}
	}
	want := []string{"Note", "Role", "Budget Left", "Origin"}
	if len(order) < len(want) || !slices.Equal(order[:len(want)], want) {
		t.Fatalf("columns were given up in the order %v, want %v first", order, want)
	}
	for _, kept := range []string{"Capability", "Profile", "Agent", "Record", "Expires In"} {
		if slices.Contains(order, kept) {
			t.Errorf("%s was given up for width, and it is part of who may read what: %v", kept, order)
		}
	}
}

// --detail is the page that shows every field, and a terminal too narrow for
// its table falls back to a block per grant rather than giving a column up.
func TestADetailedRosterGivesUpNoColumnForWidth(t *testing.T) {
	tbl := fullRoster(t, map[string]any{"detail": true})
	if hidden := tbl.DropOrder(); len(hidden) != 0 {
		t.Fatalf("the detailed roster ranks columns to give up: %v", hidden)
	}
	for width := 200; width >= 30; width-- {
		if out := rosterAt(t, tbl, width); strings.Contains(out, "hidden to fit") {
			t.Fatalf("a column was given up at %d cells:\n%s", width, out)
		}
	}
	out := rosterAt(t, tbl, 40)
	for _, field := range []string{"deploy check", "reviewer", "expires at"} {
		if !strings.Contains(out, field) {
			t.Errorf("%q is missing from the narrow detailed roster:\n%s", field, out)
		}
	}
}
