package note

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/builtin/internal/itemstore"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// on is req as a caller on sf sends it.
func on(sf plugin.Surface, values map[string]any, dryRun bool) plugin.Request {
	return req(values, dryRun).WithSurface(sf)
}

func purging(values ...string) map[string]any {
	return map[string]any{"id": values, "purge": true}
}

func stored(t *testing.T) itemstore.Store {
	t.Helper()
	s, err := load()
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func liveIDs(t *testing.T) []int {
	t.Helper()
	var out []int
	for _, it := range stored(t).Items {
		out = append(out, it.ID)
	}
	return out
}

func keptIDs(t *testing.T) []int {
	t.Helper()
	var out []int
	for _, r := range stored(t).Removed {
		out = append(out, r.ID)
	}
	return out
}

// under adds a note, under the one with id parent when that is not 0.
func under(t *testing.T, title string, parent int) {
	t.Helper()
	text(t, runAdd, map[string]any{"title": title, "parent": parent}, false)
}

// keptDay is the day a note removed now is kept until, as the receipts say it.
func keptDay() string {
	now := time.Now()
	return dayOf(now.Add(itemstore.RemovedKept), now)
}

// A removed note is nowhere a live one is looked for: no list, no search, no
// count of a tag, nothing offered to complete an id or a tag with, no reference
// resolved to it, no page. It is in the store, whole.
func TestARemovedNoteIsInNoListAndStaysInTheStore(t *testing.T) {
	setup(t)
	text(t, runAdd, map[string]any{"title": "rotate the key", "body": "see #2", "tag": []string{"ops"}, "due": "+3d"}, false)
	text(t, runAdd, map[string]any{"title": "other", "body": "after #1"}, false)
	before := stored(t).Items[0]

	text(t, runRemove, ids("1"), false)

	for name, values := range map[string]map[string]any{
		"list": {"all": true}, "detailed": {"all": true, "detail": true}, "by tag": {"all": true, "tag": []string{"ops"}},
	} {
		for _, row := range table(t, runList, values).Rows {
			if strings.Contains(strings.Join(row, " "), "rotate") {
				t.Errorf("%s: the removed note is still listed: %v", name, row)
			}
		}
	}
	if rows := table(t, runSearch, map[string]any{"query": "rotate"}).Rows; len(rows) != 0 {
		t.Errorf("search finds the removed note: %v", rows)
	}
	if rows := table(t, runTags, nil).Rows; len(rows) != 0 {
		t.Errorf("a tag only the removed note had is still counted: %v", rows)
	}
	for name, offered := range map[string][]string{
		"any id": suggestAnyID(context.Background(), req(nil, false)), "an open id": suggestOpenIDs(context.Background(), req(nil, false)),
		"what rm takes": suggestRemovable(context.Background(), req(nil, false)), "a tag": suggestTags(context.Background(), req(nil, false)),
	} {
		if got := strings.Join(offered, " "); strings.Contains(got, "rotate") || strings.Contains(got, "ops") {
			t.Errorf("completing %s offers the removed note: %q", name, got)
		}
	}
	if hasSection(show(t, 2), "references") {
		t.Error("a note that mentions the removed one still links to it")
	}
	if _, err := runShow(context.Background(), req(map[string]any{"id": 1}, false)); view.AsError(err, "x").Code != "note.notfound" {
		t.Errorf("show of the removed note = %v, want note.notfound", err)
	}

	kept := stored(t).Removed
	if len(kept) != 1 || time.Since(kept[0].RemovedAt) > time.Minute {
		t.Fatalf("what is kept: %+v, want the one note and when it was removed", kept)
	}
	got := kept[0].Item
	if got.ID != 1 || got.Title != before.Title || got.Body != before.Body || !slices.Equal(got.Tags, before.Tags) ||
		got.Due == nil || !got.Due.Equal(*before.Due) || !got.Created.Equal(before.Created) || !got.Todo {
		t.Errorf("kept as %+v, want it whole: %+v", got, before)
	}
}

// --purge keeps nothing, and is the end of a note removed earlier as well, which
// no other call can reach: naming one without it is a note that is not there.
func TestPurgeKeepsNothingAndFinishesOffARemovedNote(t *testing.T) {
	setup(t)
	addNotes(t, "a", "b", "c")

	if got := text(t, runRemove, purging("1"), false); got != "purged note 1: a — it is gone now" {
		t.Errorf("rm 1 --purge = %q", got)
	}
	if kept := keptIDs(t); len(kept) != 0 {
		t.Errorf("a purged note is kept: %v", kept)
	}

	text(t, runRemove, ids("2"), false)
	if _, err := runRemove(context.Background(), req(ids("2"), false)); view.AsError(err, "x").Code != "note.notfound" {
		t.Errorf("rm of a note already removed = %v, want note.notfound", err)
	}
	if offered := suggestRemovable(context.Background(), req(purging(), false)); !slices.Contains(offered, "2\tb") {
		t.Errorf("rm --purge offers %q, want the removed note too", offered)
	}
	got := text(t, runRemove, purging("2", "3"), false)
	if !strings.HasPrefix(got, "purged note 2 — it was removed ") || !strings.HasSuffix(got, "\npurged note 3: c — it is gone now") {
		t.Errorf("rm 2 3 --purge = %q", got)
	}
	if live, kept := liveIDs(t), keptIDs(t); len(live) != 0 || len(kept) != 0 {
		t.Errorf("after the purge: live %v, kept %v", live, kept)
	}
}

// All or none holds for a purge too, over live notes and removed ones.
func TestAPurgeNamingOneThatIsNotThereChangesNothing(t *testing.T) {
	setup(t)
	addNotes(t, "a", "b")
	text(t, runRemove, ids("1"), false)

	_, err := runRemove(context.Background(), req(purging("1", "2", "9"), false))
	if ve := view.AsError(err, "x"); ve.Code != "note.notfound" || !strings.Contains(ve.Message, "9") {
		t.Errorf("rm 1 2 9 --purge = %+v, want note.notfound for 9", ve)
	}
	if live, kept := liveIDs(t), keptIDs(t); !slices.Equal(live, []int{2}) || !slices.Equal(kept, []int{1}) {
		t.Errorf("a refused purge changed the notebook: live %v, kept %v", live, kept)
	}
}

// A dry run says which of the two it would be, what moves, and changes nothing.
func TestADryRunSaysWhatIsKeptAndWhatIsNot(t *testing.T) {
	setup(t)
	under(t, "parent", 0)
	under(t, "child", 1)
	under(t, "other", 0)
	text(t, runRemove, ids("3"), false)

	if got := text(t, runRemove, ids("1"), true); !strings.HasPrefix(got, "would remove note 1: parent (1 sub-note would move up) — ") ||
		!strings.Contains(got, "until "+keptDay()) {
		t.Errorf("rm 1 --dry-run = %q", got)
	}
	want := "would purge note 1: parent (1 sub-note would move up) — no restore\n" +
		"would purge the removed note 3: other"
	if got := text(t, runRemove, purging("1", "3"), true); got != want {
		t.Errorf("rm 1 3 --purge --dry-run = %q, want %q", got, want)
	}
	if live, kept := liveIDs(t), keptIDs(t); !slices.Equal(live, []int{1, 2}) || !slices.Equal(kept, []int{3}) {
		t.Errorf("a dry run changed the notebook: live %v, kept %v", live, kept)
	}
}

// The id a note had is never another's, or it could not be put back under it:
// the next id only goes up, whatever is removed or purged, the newest included.
func TestTheIDOfARemovedNoteIsNeverGivenToAnother(t *testing.T) {
	setup(t)
	addNotes(t, "a", "b")
	text(t, runRemove, ids("2"), false)
	addNotes(t, "c")
	text(t, runRemove, purging("3", "2"), false)
	text(t, runRemove, ids("1"), false)
	addNotes(t, "d")

	if live, kept := liveIDs(t), keptIDs(t); !slices.Equal(live, []int{4}) || !slices.Equal(kept, []int{1}) {
		t.Errorf("live %v and kept %v, want 4 and 1", live, kept)
	}
}

// writeAsIs writes s as a file this build did not settle on the way, which is
// how a store whose removals got old since its last write is found.
func writeAsIs(t *testing.T, s itemstore.Store) {
	t.Helper()
	raw, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(itemstore.DataDir(), storeFile), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

// aged is a store with one note removed longer ago than it is kept for, and one
// a day short of it.
func aged(t *testing.T) {
	t.Helper()
	addNotes(t, "live", "old", "recent")
	text(t, runRemove, ids("2", "3"), false)
	s := stored(t)
	now := time.Now()
	s.Removed[0].RemovedAt = now.Add(-itemstore.RemovedKept - time.Hour)
	s.Removed[1].RemovedAt = now.Add(-itemstore.RemovedKept + 24*time.Hour)
	writeAsIs(t, s)
}

// The write that finds a removed note old drops it, whichever verb it is, and no
// read does.
func TestAnOldRemovedNoteGoesWithTheNextWrite(t *testing.T) {
	setup(t)
	aged(t)
	table(t, runList, nil)
	table(t, runSearch, map[string]any{"query": "old"})
	text(t, runRemove, ids("1"), true)
	if kept := keptIDs(t); !slices.Equal(kept, []int{2, 3}) {
		t.Errorf("after reads and a dry run %v are kept, want both", kept)
	}
	text(t, runDone, ids("1"), false)
	if kept := keptIDs(t); !slices.Equal(kept, []int{3}) {
		t.Errorf("after a write %v are kept, want the recent one", kept)
	}
}

// Adding and removing in a loop does not grow the file: past the bound each
// removal drops the oldest.
func TestRemovingInALoopDropsTheOldest(t *testing.T) {
	setup(t)
	s := itemstore.Store{NextID: itemstore.MaxRemoved + 1}
	for id := 1; id <= itemstore.MaxRemoved; id++ {
		s.Removed = append(s.Removed, itemstore.Removed{Item: itemstore.Item{ID: id}, RemovedAt: time.Now()})
	}
	if err := save(s); err != nil {
		t.Fatal(err)
	}
	addNotes(t, "one more")
	text(t, runRemove, ids("501"), false)

	kept := keptIDs(t)
	if len(kept) != itemstore.MaxRemoved || kept[0] != 2 || kept[len(kept)-1] != itemstore.MaxRemoved+1 {
		t.Errorf("%d kept, from %d to %d", len(kept), kept[0], kept[len(kept)-1])
	}
}

// Purging is the same call to the gate as removing: it needs the same grant, for
// every note it names, and one for a note is no grant on another beside it.
func TestAPurgeNeedsTheGrantARemovalNeeds(t *testing.T) {
	setup(t)
	addNotes(t, "a", "b")
	text(t, runRemove, ids("2"), false)
	session := mcpSession(t)

	text, isErr := callTool(t, session, "note_rm", map[string]any{"id": []string{"1"}, "purge": true})
	if !isErr || !strings.Contains(text, "core.grant.required") {
		t.Errorf("a purge with no grant: error=%v %s", isErr, text)
	}
	if verr := grant.Save([]grant.Grant{{
		Target: "note.rm", Scope: "1",
		Issued: time.Now(), Expires: time.Now().Add(15 * time.Minute),
	}}); verr != nil {
		t.Fatal(verr)
	}
	for _, named := range [][]string{{"2"}, {"1", "2"}} {
		text, isErr = callTool(t, session, "note_rm", map[string]any{"id": named, "purge": true})
		if !isErr || !strings.Contains(text, "no active grant for note_rm 2") {
			t.Errorf("a purge of %v under a grant for 1: error=%v %s", named, isErr, text)
		}
	}
	if live, kept := liveIDs(t), keptIDs(t); !slices.Equal(live, []int{1}) || !slices.Equal(kept, []int{2}) {
		t.Fatalf("a refused purge changed the notebook: live %v, kept %v", live, kept)
	}
	if text, isErr = callTool(t, session, "note_rm", map[string]any{"id": []string{"1"}, "purge": true}); isErr {
		t.Errorf("the note the grant names: %s", text)
	}
	if live, kept := liveIDs(t), keptIDs(t); len(live) != 0 || !slices.Equal(kept, []int{2}) {
		t.Errorf("after the granted purge: live %v, kept %v", live, kept)
	}
}

// What a person threw away is not read back to an agent by the call that ends it.
func TestPurgingARemovedNoteDoesNotSayItsTitle(t *testing.T) {
	setup(t)
	addNotes(t, "a private matter")
	text(t, runRemove, ids("1"), false)
	v, err := runRemove(context.Background(), on(plugin.SurfaceMCP, purging("1"), false))
	if err != nil {
		t.Fatal(err)
	}
	if got := v.(view.Text).Body; strings.Contains(got, "private") {
		t.Errorf("the answer says the title of a removed note: %q", got)
	}
}
