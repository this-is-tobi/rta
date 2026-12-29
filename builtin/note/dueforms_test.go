package note

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/builtin/internal/itemstore"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The Due cell says which day as well as how soon, with the grade first so the
// renderer still colours it, and writes the year only when it is not this one.
func TestDueCellNamesTheDay(t *testing.T) {
	now := time.Date(2026, 10, 5, 9, 0, 0, 0, time.UTC)
	at := func(y int, m time.Month, d int) *time.Time {
		v := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
		return &v
	}
	for _, tc := range []struct {
		name string
		due  *time.Time
		done bool
		want string
	}{
		{"none", nil, false, ""},
		{"overdue", at(2026, 9, 1), false, "OVERDUE · Sep 1"},
		{"today", at(2026, 10, 5), false, "WARN today · Oct 5"},
		{"soon", at(2026, 10, 6), false, "WARN soon · Oct 6"},
		{"later this year", at(2026, 12, 25), false, "ok · Dec 25"},
		{"next year", at(2027, 1, 4), false, "ok · Jan 4 2027"},
		{"done keeps its day", at(2026, 10, 2), true, "done · Oct 2"},
	} {
		if got := dueCell(tc.due, tc.done, now); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}

// A tile has the room for how far off the day is and not for the day: the words
// are graded as the list's are, by the word declared where the text has none, and
// none of them says a grade a person has to translate.
func TestADueDateOnATileSaysHowFarOffItIs(t *testing.T) {
	now := time.Date(2026, 10, 5, 23, 30, 0, 0, time.UTC)
	at := func(y int, m time.Month, d int) *time.Time {
		v := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
		return &v
	}
	for _, tc := range []struct {
		name        string
		due         *time.Time
		done        bool
		want, grade string
	}{
		{"none", nil, false, "", ""},
		{"overdue", at(2026, 10, 2), false, "OVERDUE 3d", ""},
		{"overdue for more than a week", at(2026, 9, 14), false, "OVERDUE 21d", ""},
		{"yesterday, half an hour before midnight", at(2026, 10, 4), false, "OVERDUE 1d", ""},
		{"today", at(2026, 10, 5), false, "today", "warn"},
		{"tomorrow, half an hour before midnight", at(2026, 10, 6), false, "in 1d", "warn"},
		{"the last day that is soon", at(2026, 10, 7), false, "in 2d", "warn"},
		{"later this year", at(2026, 10, 25), false, "in 20d", "ok"},
		{"done has no day left", at(2026, 10, 2), true, "done", ""},
	} {
		if got := dueGlance(tc.due, tc.done, now); got.Text != tc.want || got.Value != tc.grade {
			t.Errorf("%s: %+v, want %q graded %q", tc.name, got, tc.want, tc.grade)
		}
	}
}

// The dashboard's list opens with how overdue a note is, and can do without its
// number, its kind and its age; the page it opens and a terminal are the list as
// it was, whose number is what the next command is given.
func TestOnATileTheListOpensWithWhenANoteIsDue(t *testing.T) {
	setup(t)
	text(t, runAdd, map[string]any{"title": "rotate the staging key", "due": "2020-01-02"}, false)
	on := func(values map[string]any, sf plugin.Surface) view.Table {
		t.Helper()
		v, err := runList(context.Background(), req(values, false).WithSurface(sf))
		if err != nil {
			t.Fatal(err)
		}
		return v.(view.Table)
	}
	columns := func(tbl view.Table) (names, dropped []string) {
		for _, c := range tbl.Columns {
			names = append(names, c.Name)
		}
		for _, i := range tbl.DropOrder() {
			dropped = append(dropped, tbl.Columns[i].Name)
		}
		return names, dropped
	}
	names, dropped := columns(on(nil, plugin.SurfaceTUI))
	if want := []string{"Due", "ID", "Status", "Created", "Note"}; !slices.Equal(names, want) {
		t.Errorf("the tile's columns are %v, want %v", names, want)
	}
	if want := []string{"Created", "ID", "Status"}; !slices.Equal(dropped, want) {
		t.Errorf("the tile gives up %v, want %v", dropped, want)
	}
	if due := on(nil, plugin.SurfaceTUI).Rows[0][0]; !strings.HasPrefix(due, "OVERDUE ") || strings.Contains(due, "·") {
		t.Errorf("the tile says %q, want how long ago the day was", due)
	}
	for _, tc := range []struct {
		name string
		tbl  view.Table
		want []string
		drop []string
	}{
		{"terminal", on(nil, plugin.SurfaceCLI), []string{"ID", "Status", "Due", "Created", "Note"}, []string{"Created"}},
		{"page", on(map[string]any{"detail": true}, plugin.SurfaceTUI),
			[]string{"ID", "Status", "Due", "Created", "Note", "Tags", "Content"}, []string{"Content", "Tags", "Created"}},
	} {
		names, dropped := columns(tc.tbl)
		if !slices.Equal(names, tc.want) {
			t.Errorf("%s: the columns are %v, want %v", tc.name, names, tc.want)
		}
		if !slices.Equal(dropped, tc.drop) {
			t.Errorf("%s: a narrow one gives up %v, want %v and never the day it is due", tc.name, dropped, tc.drop)
		}
		if due := tc.tbl.Rows[0][2]; due != "OVERDUE · Jan 2 2020" {
			t.Errorf("%s: due reads %q, want the day", tc.name, due)
		}
	}
}

// **The day a --due was read as is said back.** "10-20" typed in November is
// next year's, and the receipt said only "added note 4": the person learned
// the day from the list. Adding, editing and their dry runs name it.
func TestADueDateIsSaidBackAsTheDayItWasReadAs(t *testing.T) {
	setup(t)
	const want = " — due Tue Jan 15 2030"
	for _, call := range []struct {
		h      func(context.Context, plugin.Request) (view.View, error)
		values map[string]any
		dryRun bool
	}{
		{runAdd, map[string]any{"title": "renew the domain", "due": "2030-01-15"}, true},
		{runAdd, map[string]any{"title": "renew the domain", "due": "2030-01-15"}, false},
		{runEdit, map[string]any{"id": 1, "due": "2030-01-15"}, true},
		{runEdit, map[string]any{"id": 1, "due": "2030-01-15"}, false},
	} {
		if got := text(t, call.h, call.values, call.dryRun); !strings.HasSuffix(got, want) {
			t.Errorf("%v (dry run %v) answered %q, want it to end %q", call.values, call.dryRun, got, want)
		}
	}
	if got := text(t, runEdit, map[string]any{"id": 1, "title": "renew it"}, false); strings.Contains(got, "due") {
		t.Errorf("an edit that set no date answered %q", got)
	}
}

// Every form of a date the field's help lists is accepted by the verb that
// takes it, and the refusal for one that is not carries the same list.
func TestAddTakesTheDueFormsItsHelpLists(t *testing.T) {
	setup(t)
	for i, form := range []string{"mon", "+3d", "3d", "1w", "10-20", "next week", "tomorrow", "2099-01-01"} {
		text(t, runAdd, map[string]any{"title": form, "due": form}, false)
		if s, _ := load(); s.Items[i].Due == nil || !s.Items[i].Todo {
			t.Errorf("%q: not taken as a due date: %+v", form, s.Items[i])
		}
	}
	_, err := runAdd(context.Background(), req(map[string]any{"title": "x", "due": "whenever"}, false))
	if ve := view.AsError(err, "x"); ve.Code != "note.add.baddue" || !strings.Contains(ve.Hint, itemstore.DueForms) || strings.Contains(ve.Message, "+3d") {
		t.Errorf("a due date that is none = %+v", ve)
	}
	for _, c := range Plugin().Capabilities {
		if c.ID != "note.add" {
			continue
		}
		for _, f := range c.Inputs {
			if f.Name == "due" && !strings.Contains(f.Help, "+3d") {
				t.Errorf("the due field's help = %q, want the grammar", f.Help)
			}
		}
	}
}
