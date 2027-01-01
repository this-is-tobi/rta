package agent

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/builtin/internal/compact"
	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func parkGiven(t *testing.T, capID string, args map[string]any) consent.Request {
	t.Helper()
	p, err := consent.Ask(consent.Call{Cap: capID, Safety: "write", Agent: "claude", Args: args, Sent: args, Why: "no active grant"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p.Request
}

// Two calls that name no record and have no preview were one row of the queue twice. On a
// screen each says what it was called with, as what it is and not as a preview; a script has
// what it had, a column headed Would Do that holds previews.
func TestTheQueueTellsApartTwoCallsThatNameNothing(t *testing.T) {
	isolate(t)
	parkGiven(t, "note.add", map[string]any{"body": "of two", "title": "second"})
	parkGiven(t, "note.add", map[string]any{"title": "first"})
	parkGiven(t, "kv.get", map[string]any{"key": "db"})
	reqs, err := consent.Pending()
	if err != nil {
		t.Fatal(err)
	}
	catalog := func() []plugin.Capability {
		return []plugin.Capability{
			{ID: "note.add", Inputs: []plugin.Field{{Name: "title"}, {Name: "body"}}},
			{ID: "kv.get", Reveals: true, Inputs: []plugin.Field{{Name: "key"}}},
		}
	}
	would := func(table view.Table) []string {
		at, out := columnNamed(table, "Would Do"), []string{}
		for _, row := range table.Rows {
			out = append(out, row[at])
		}
		slices.Sort(out)
		return out
	}
	for name, c := range map[string]struct {
		declares func(string) declared
		screen   bool
		want     []string
	}{
		"a screen": {declarer(catalog), true,
			[]string{`reveals the stored value · with key "db"`, `with title "first"`, `with title "second", body "of two"`}},
		"a screen on another server": {nil, true,
			[]string{`may reveal a stored value · with body "of two", title "seco…`, `may reveal a stored value · with key "db"`, `may reveal a stored value · with title "first"`}},
		"a script": {declarer(catalog), false, []string{"", "", ""}},
	} {
		if got := would(pendingTable(plugin.SurfaceTUI, reqs, c.declares, c.screen)); !slices.Equal(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// Where a person has to say which of several calls they mean, the choice names them so that
// it can be made: in the refusal that lists them, and in what a shell completes. What a call
// is about comes first there too, before what is optional.
func TestTheChoiceBetweenCallsSaysWhatEachWasCalledWith(t *testing.T) {
	isolate(t)
	defer compact.Pretend(false)()
	first := parkGiven(t, "note.add", map[string]any{"title": "first"})
	parkGiven(t, "note.add", map[string]any{"a": 1, "b": 2, "c": 3, "title": "second"})
	park(t, "kv.get", "db-password")
	catalog := func() []plugin.Capability {
		return []plugin.Capability{{ID: "note.add", Inputs: []plugin.Field{{Name: "title"}, {Name: "a"}, {Name: "b"}, {Name: "c"}}}}
	}
	asked := map[string]string{"what is typed": strings.Join(suggestPending(catalog)(t.Context(), plugin.Request{}), "\n")}
	p := Plugin(catalog, func(string) (string, bool) { return "", false }, nil)
	for _, id := range []string{"agent.show", "agent.approve", "agent.deny"} {
		i := slices.IndexFunc(p.Capabilities, func(c plugin.Capability) bool { return c.ID == id })
		_, err := p.Capabilities[i].Run(t.Context(), plugin.NewRequest(nil, false, false).WithSurface(plugin.SurfaceCLI))
		if err == nil {
			t.Fatalf("%s took one of three calls unasked", id)
		}
		asked["the refusal of "+id] = view.AsError(err, "").Message
	}
	for said, text := range asked {
		for _, want := range []string{first.ID, `note.add — title "first"  (claude, `, `note.add — title "second", a 1, b 2 and 1 more  (claude, `} {
			if !strings.Contains(text, want) {
				t.Errorf("%s does not say %s:\n%s", said, want, text)
			}
		}
		if strings.Contains(text, `kv.get db-password —`) {
			t.Errorf("%s says twice what kv.get was asked for:\n%s", said, text)
		}
	}
}
