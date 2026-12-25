package note

import (
	"context"
	"encoding/json"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/this-is-tobi/rta/builtin/internal/itemstore"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// asWritten is the live notes as the file holds them: their order, their
// parents and all they say.
func asWritten(t *testing.T, s itemstore.Store) string {
	t.Helper()
	raw, err := json.MarshalIndent(s.Items, "", " ")
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func parents(t *testing.T) map[int]int {
	t.Helper()
	out := map[int]int{}
	for _, it := range stored(t).Items {
		out[it.ID] = it.Parent
	}
	return out
}

func moveUnder(t *testing.T, id, parent int) {
	t.Helper()
	text(t, runEdit, map[string]any{"id": id, "parent": parent}, false)
}

// loose is the notes of s that no listing would show under the top: one in a
// circle, or under a note that is not there.
func loose(s itemstore.Store) []int {
	var out []int
	tr := readTree(s)
	for _, it := range s.Items {
		if tr.rootless(s, it) {
			out = append(out, it.ID)
		}
	}
	return out
}

// A note comes back as it was and where it was: the same id, under the note it
// was under, over the sub-notes that had moved up, in its place in the list.
func TestRestorePutsANoteBackWhereItWas(t *testing.T) {
	setup(t)
	under(t, "project", 0)
	text(t, runAdd, map[string]any{"title": "step", "parent": 1, "body": "see #1", "tag": []string{"ops"}, "due": "+3d"}, false)
	under(t, "detail", 2)
	under(t, "other", 0)
	before := asWritten(t, stored(t))

	text(t, runRemove, ids("2"), false)
	if got := parents(t); got[3] != 1 {
		t.Fatalf("the sub-note did not move up: %v", got)
	}
	if got := text(t, runRestore, ids("2"), false); got != "restored note 2: step — under note 1, 1 sub-note under it" {
		t.Errorf("restore 2 = %q", got)
	}
	if after := asWritten(t, stored(t)); after != before {
		t.Errorf("after rm and restore:\n%s\nwant:\n%s", after, before)
	}
	if kept := keptIDs(t); len(kept) != 0 {
		t.Errorf("a restored note is still listed as removed: %v", kept)
	}
}

// Whatever is removed from whatever tree, one note at a time or several, putting
// it all back in any order and any grouping gives the notebook as it was, with
// no note lost to every list on the way.
func TestWhateverIsRemovedComesBackInAnyOrder(t *testing.T) {
	r := rand.New(rand.NewPCG(3, 5))
	groups := func(ids []int) (out [][]int) {
		ids = slices.Clone(ids)
		r.Shuffle(len(ids), func(i, j int) { ids[i], ids[j] = ids[j], ids[i] })
		for len(ids) > 0 {
			n := 1 + r.IntN(len(ids))
			out, ids = append(out, ids[:n]), ids[n:]
		}
		return out
	}
	for round := range 500 {
		var s itemstore.Store
		var all []int
		for id := 1; id <= 1+r.IntN(9); id++ {
			// Under any note written before it, so a tree and never a circle,
			// with the ids of a tree somebody rearranged.
			s.Items = append(s.Items, itemstore.Item{ID: id, Parent: r.IntN(id)})
			all = append(all, id)
		}
		before := asWritten(t, s)
		// All of them, or some.
		r.Shuffle(len(all), func(i, j int) { all[i], all[j] = all[j], all[i] })
		all = all[:1+r.IntN(len(all))]

		var did []any
		check := func() {
			if lost := loose(s); len(lost) > 0 {
				t.Fatalf("round %d: after %v notes %v are in no list, from\n%s", round, did, lost, before)
			}
		}
		for _, id := range all {
			removal{now: time.Now()}.take(&s, id)
			did = append(did, -id)
			check()
		}
		for _, group := range groups(all) {
			putBack(&s, group)
			did = append(did, group)
			check()
		}
		if after := asWritten(t, s); after != before {
			t.Fatalf("round %d: after %v:\n%s\nwant:\n%s", round, did, after, before)
		}
	}
}

// A sub-note somebody moved since is where they put it, whatever comes back over
// it: another note, or the very place its parent's removal had left it. The edit
// form sends back the parent it opened on, and that is no move.
func TestRestoreLeavesASubNoteSomebodyMoved(t *testing.T) {
	for name, tc := range map[string]struct {
		moves []int
		want  int
	}{
		"not moved":            {nil, 2},
		"the form sent it":     {[]int{1}, 2},
		"moved elsewhere":      {[]int{4}, 4},
		"to the top":           {[]int{0}, 0},
		"away and back to one": {[]int{4, 1}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			setup(t)
			under(t, "project", 0)
			under(t, "step", 1)
			under(t, "detail", 2)
			under(t, "other", 0)
			text(t, runRemove, ids("2"), false)
			for _, to := range tc.moves {
				moveUnder(t, 3, to)
			}
			text(t, runRestore, ids("2"), false)
			if got := parents(t); got[3] != tc.want || got[2] != 1 {
				t.Errorf("after the restore note 3 is under %d, want %d (%v)", got[3], tc.want, got)
			}
		})
	}
}

// A note whose parent is not there comes back at the top and says why. It is
// under that parent again once the parent is back, and stays at the top where
// the parent was purged.
func TestRestoreWithNoParentToGoBackTo(t *testing.T) {
	setup(t)
	under(t, "project", 0)
	under(t, "step", 1)
	text(t, runRemove, ids("2"), false)
	text(t, runRemove, ids("1"), false)
	if got := text(t, runRestore, ids("2"), false); got != "restored note 2: step — at the top, since note 1 is not there" {
		t.Errorf("restore 2 = %q", got)
	}
	if got := text(t, runRestore, ids("1"), false); got != "restored note 1: project — 1 sub-note under it" {
		t.Errorf("restore 1 = %q", got)
	}
	if got := parents(t); got[2] != 1 {
		t.Errorf("both are back, and %v", got)
	}

	text(t, runRemove, ids("2"), false)
	text(t, runRemove, purging("1"), false)
	text(t, runRestore, ids("2"), false)
	if s := stored(t); len(s.Items) != 1 || s.Items[0].Parent != 0 || len(s.Items[0].MovedUpFrom) != 0 {
		t.Errorf("under a purged parent: %+v", s.Items)
	}
}

// Two notes each under the other are in no list, so a place that would close a
// circle is not taken: what a note was under can have been put under it since,
// and a store from before edits were held to this can hold one half already.
func TestRestoreNeverMakesACircle(t *testing.T) {
	t.Run("the parent went under the sub-note", func(t *testing.T) {
		setup(t)
		under(t, "a", 0)
		under(t, "b", 1)
		under(t, "c", 2)
		under(t, "d", 3)
		text(t, runRemove, ids("3"), false)
		text(t, runRemove, ids("2"), false)
		text(t, runRestore, ids("3"), false) // at the top, d under it, to go back under b
		moveUnder(t, 1, 4)
		text(t, runRestore, ids("2"), false) // under a, which is under c by now
		if s := stored(t); len(loose(s)) != 0 || len(s.Items) != 4 {
			t.Errorf("notes %v are in no list: %v", loose(s), parents(t))
		}
		if got := parents(t); got[2] != 1 || got[3] != 0 {
			t.Errorf("parents = %v, want b under a and c at the top", got)
		}
	})
	t.Run("its parent is its own sub-note", func(t *testing.T) {
		setup(t)
		writeAsIs(t, itemstore.Store{NextID: 3, Items: []itemstore.Item{{ID: 2, Title: "b", Parent: 1}},
			Removed: []itemstore.Removed{{Item: itemstore.Item{ID: 1, Title: "a", Parent: 2}, RemovedAt: time.Now()}}})
		text(t, runRestore, ids("1"), false)
		if got := parents(t); got[1] != 0 || got[2] != 1 {
			t.Errorf("parents = %v, want a at the top and b under it", got)
		}
	})
}

// Several come back all or none, and an id that cannot says which way it cannot.
func TestRestoreIsAllOrNone(t *testing.T) {
	setup(t)
	addNotes(t, "a", "b", "c")
	text(t, runRemove, ids("1", "2"), false)

	for name, tc := range map[string]struct {
		ids        []string
		code, said string
	}{
		"one that is not there": {[]string{"1", "2", "9"}, "note.notfound", "rta note removed"},
		"one that is live":      {[]string{"1", "3"}, "note.restore.live", "rta note show 3"},
		"not an id":             {[]string{"1", "x"}, "note.id.invalid", "rta note removed"},
		"joined":                {[]string{"1,2"}, "note.id.invalid", "rta note restore 1 2"},
		"none":                  {nil, "note.id.none", "rta note restore 3 4"},
	} {
		_, err := runRestore(context.Background(), req(ids(tc.ids...), false))
		ve := view.AsError(err, "x")
		if ve.Code != tc.code || !strings.Contains(ve.Hint, tc.said) || ve.Input != "id" {
			t.Errorf("%s: %+v, want %s on id with a hint naming `%s`", name, ve, tc.code, tc.said)
		}
	}
	if got := text(t, runRestore, ids("1", "2"), true); got != "would restore note 1: a\nwould restore note 2: b" {
		t.Errorf("restore --dry-run = %q", got)
	}
	if live, kept := liveIDs(t), keptIDs(t); !slices.Equal(live, []int{3}) || !slices.Equal(kept, []int{1, 2}) {
		t.Fatalf("a refusal or a dry run changed the notebook: live %v, kept %v", live, kept)
	}
	text(t, runRestore, ids("1", "2"), false)
	if live := liveIDs(t); !slices.Equal(live, []int{1, 2, 3}) {
		t.Errorf("after restore 1 2: %v", live)
	}
}

// The list says the last one removed first, which is the one a slip is about, and
// how long each has left. One past its time is still in the file, so it is said to
// be, and can still be put back.
func TestTheRemovedNotesAndHowLongTheyAreKept(t *testing.T) {
	setup(t)
	if got := table(t, runRemoved, nil); len(got.Rows) != 0 || !strings.Contains(got.Empty, "`rta note rm`") ||
		!strings.Contains(got.Empty, "30 days") {
		t.Errorf("with nothing removed: %d rows, %q", len(got.Rows), got.Empty)
	}
	aged(t)
	text(t, runRemove, ids("1"), true)
	got := table(t, runRemoved, nil)
	if len(got.Rows) != 2 || got.Total != 2 {
		t.Fatalf("rows = %v", got.Rows)
	}
	idAt, left, title := col(t, got, "ID"), col(t, got, "Kept For"), col(t, got, "Note")
	if row := got.Rows[0]; row[idAt] != "3" || row[left] != "24h" && row[left] != "1d" || row[title] != "recent" {
		t.Errorf("first row = %v, want the last one removed, with a day left", row)
	}
	if row := got.Rows[1]; row[idAt] != "2" || row[left] != "until a change" {
		t.Errorf("second row = %v, want the one past its time, until a change", row)
	}

	text(t, runRestore, ids("2"), false)
	if live := liveIDs(t); !slices.Equal(live, []int{1, 2}) {
		t.Errorf("a note past its time that the list still showed did not come back: %v", live)
	}
}

func said(t *testing.T, h plugin.Handler, r plugin.Request) string {
	t.Helper()
	v, err := h(context.Background(), r)
	if err != nil {
		t.Fatal(err)
	}
	return v.(view.Text).Body
}

// A removal says until when it can be undone, and how, in what whoever reads it
// can do about it: a command to type, a key to press, or whom to ask.
func TestARemovalSaysTheWayBack(t *testing.T) {
	setup(t)
	many := make([]string, mostNamed+1)
	for i := range many {
		many[i] = strings.Repeat("n", i+1)
	}
	addNotes(t, many...)
	all := make([]string, len(many))
	for i := range all {
		all[i] = idsArg([]int{i + 1}).Value.([]string)[0]
	}
	until := "restorable until " + keptDay()

	for name, tc := range map[string]struct {
		surface plugin.Surface
		dryRun  bool
		ids     []string
		end     string
	}{
		"a command":                  {plugin.SurfaceCLI, false, []string{"1"}, "removed note 1: n — " + until + " with `rta note restore 1`"},
		"in a dry run":               {plugin.SurfaceCLI, true, []string{"1"}, "would remove note 1: n — " + until + " with `rta note restore 1`"},
		"for several":                {plugin.SurfaceCLI, false, []string{"1", "2"}, "\n" + until + " with `rta note restore 1 2`"},
		"for a long list":            {plugin.SurfaceCLI, false, all, "\n" + until + " from `rta note removed`"},
		"an agent asks":              {plugin.SurfaceMCP, false, []string{"1"}, "removed note 1: n — " + until + ": ask the operator to run `rta note restore 1`"},
		"an agent, for a long list":  {plugin.SurfaceMCP, false, all, "\n" + until + ": ask the operator to run `rta note removed`"},
		"the operator is asked":      {plugin.SurfaceMCP, true, []string{"1"}, "would remove note 1: n — " + until},
		"a key":                      {plugin.SurfaceTUI, false, []string{"1"}, "removed note 1 — " + until + " from `note.removed`"},
		"a key, before it is run":    {plugin.SurfaceTUI, true, []string{"1"}, "would remove note 1: n — " + until + " from `note.removed`"},
		"a key, for several by name": {plugin.SurfaceTUI, false, []string{"1", "2"}, "removed note 2: nn\n" + until + " from `note.removed`"},
	} {
		s := stored(t)
		got := said(t, runRemove, on(tc.surface, ids(tc.ids...), tc.dryRun))
		if !strings.HasSuffix(got, tc.end) {
			t.Errorf("%s: %q, want it to end in %q", name, got, tc.end)
		}
		writeAsIs(t, s)
	}
}

// More than are kept, in one call: the first ones named are gone, and the answer
// does not promise them.
func TestARemovalOfMoreThanAreKeptSaysSo(t *testing.T) {
	setup(t)
	s := itemstore.Store{NextID: itemstore.MaxRemoved + 3}
	for id := 1; id < s.NextID; id++ {
		s.Items = append(s.Items, itemstore.Item{ID: id, Title: "n"})
	}
	writeAsIs(t, s)
	all := idsArg(liveIDs(t)).Value.([]string)
	if got := text(t, runRemove, ids(all...), false); !strings.HasSuffix(got, "\nthe last 500 are restorable until "+keptDay()+" from `rta note removed`") {
		t.Errorf("the answer ends in %q", got[max(len(got)-120, 0):])
	}
	if kept := keptIDs(t); len(kept) != itemstore.MaxRemoved || kept[0] != 3 {
		t.Errorf("%d are kept, from %d", len(kept), kept[0])
	}
}

// The footer of the TUI cuts a line at the width of the screen, 80 columns with
// its mark and margin, and shows none of one past 120 bytes: the way back is
// whole there, whatever the note is called and however many sub-notes moved.
func TestTheFooterHasRoomForTheWayBack(t *testing.T) {
	setup(t)
	s := itemstore.Store{NextID: 10_000, Items: []itemstore.Item{{ID: 9999, Title: strings.Repeat("a long title ", 20)}}}
	for id := 1; id <= 100; id++ {
		s.Items = append(s.Items, itemstore.Item{ID: id, Parent: 9999})
	}
	writeAsIs(t, s)
	got := said(t, runRemove, on(plugin.SurfaceTUI, ids("9999"), false))
	if strings.Contains(got, "\n") || len(got) > 120 {
		t.Errorf("%d bytes, which the footer does not draw: %q", len(got), got)
	}
	if shown := ansi.Truncate(got, 77, "…"); !strings.Contains(shown, "`note.removed`") {
		t.Errorf("at 80 columns the footer says %q", shown)
	}
}

// The answer of a removal drawn as a page has a key to what was removed, and that
// list has the one that puts a note back.
func TestTheWayBackIsAKeyOnTheAnswerAndOnTheRow(t *testing.T) {
	bound := func(id string) map[string]string {
		out := map[string]string{}
		for _, a := range declared(t, id).Actions {
			out[a.Key] = a.Target
		}
		return out
	}
	if got := bound("note.rm")["R"]; got != removedID {
		t.Errorf("R on note.rm opens %q, want %s", got, removedID)
	}
	if got := bound(removedID)["R"]; got != restoreID {
		t.Errorf("R on %s runs %q, want %s", removedID, got, restoreID)
	}
}

// A read that asks for nothing is on the dashboard by itself, and what was thrown
// away is not to come back there: it is a page somebody opens.
func TestTheDashboardDoesNotShowWhatWasRemovedUnasked(t *testing.T) {
	if !declared(t, removedID).NoPreview {
		t.Errorf("%s would be a tile of its own", removedID)
	}
}

// What was thrown away is for the person at the terminal: an agent has no tool
// that lists it or puts it back, with a grant or without one.
func TestAnAgentHasNoToolForWhatWasRemoved(t *testing.T) {
	setup(t)
	addNotes(t, "a")
	text(t, runRemove, ids("1"), false)
	if verr := grant.Save([]grant.Grant{{
		Target: "note", Issued: time.Now(), Expires: time.Now().Add(15 * time.Minute),
	}}); verr != nil {
		t.Fatal(verr)
	}
	session := mcpSession(t)
	tools, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, tool := range tools.Tools {
		if tool.Name == plugin.ToolName(removedID) || tool.Name == plugin.ToolName(restoreID) {
			t.Errorf("%s is offered to an agent", tool.Name)
		}
	}
	for name, args := range map[string]map[string]any{removedID: {}, restoreID: {"id": []string{"1"}}} {
		res, err := session.CallTool(context.Background(), &sdk.CallToolParams{Name: plugin.ToolName(name), Arguments: args})
		if err == nil && !res.IsError {
			t.Errorf("%s answered an agent: %+v", name, res.Content)
		}
	}
	if live := liveIDs(t); len(live) != 0 {
		t.Errorf("an agent put note %v back", live)
	}
}
