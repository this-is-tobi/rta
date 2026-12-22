package view

import (
	"reflect"
	"testing"
	"time"
)

// started is one column of times, the way each writer spells one.
func started(cells ...Cell) Table {
	t := Table{Columns: []Column{{Name: "Name"}, {Name: "Started", Kind: KindTimestamp}}}
	for _, c := range cells {
		t.Add(Plain("6m ago"), c)
	}
	return t
}

// A distance is true while it is on a screen. Kept in a file, a pipe or a
// model's context it says nothing a reader can use a day later, and neither
// does a time of day with no day, so the cell is written as the moment itself.
func TestDatedWritesATimeThatDoesNotNameItsDay(t *testing.T) {
	at := time.Date(2026, 12, 21, 14, 20, 5, 987654321, time.FixedZone("CET", 3600))
	for _, c := range []struct {
		name string
		cell Cell
		want string
	}{
		{"a distance", Time("6m ago", at), "2026-12-21T13:20:05Z"},
		{"a time of day", Time("14:20", at), "2026-12-21T13:20:05Z"},
		{"a day with no year", Time("Dec 21 14:20", at), "2026-12-21T13:20:05Z"},
		{"a reading with no zone", Zoneless("14:20", time.Date(2026, 12, 21, 14, 20, 5, 0, time.UTC)), "2026-12-21T14:20:05"},
		{"a date in words", Date("today", at), "2026-12-21"},
		{"a time that names its day", Time("2026-12-21 14:20", at), "2026-12-21 14:20"},
		{"a time beside its distance", Time("2026-12-21 14:20 (6m ago)", at), "2026-12-21 14:20 (6m ago)"},
		{"a moment nobody recorded", Time("never", time.Time{}), "never"},
		{"an empty cell", Plain(""), ""},
	} {
		got := Dated(started(c.cell)).(Table)
		if got.Rows[0][1] != c.want {
			t.Errorf("%s: %q, want %q", c.name, got.Rows[0][1], c.want)
		}
		if got.Rows[0][0] != "6m ago" {
			t.Errorf("%s: a column that holds no times reads %q", c.name, got.Rows[0][0])
		}
	}
}

// On a page too, however deep its table is, and the view it was given is left
// as it was: a host draws the same answer on a screen after.
func TestDatedReachesATableOnAPageAndChangesNothingItWasGiven(t *testing.T) {
	at := time.Date(2026, 12, 21, 13, 20, 5, 0, time.UTC)
	page := func() Sections {
		inner := Sections{Items: []Section{{Title: "calls", View: started(Time("6m ago", at), Time("2026-12-21", at))}}}
		return Sections{Items: []Section{{Title: "about", View: KeyValue{Pairs: []Pair{{Key: "set", Value: "6m ago"}}}}, {Title: "more", View: inner}}}
	}
	given := page()
	got := Dated(given).(Sections)
	rows := got.Items[1].View.(Sections).Items[0].View.(Table).Rows
	if rows[0][1] != "2026-12-21T13:20:05Z" || rows[1][1] != "2026-12-21" {
		t.Errorf("the table on the page reads %q", rows)
	}
	if !reflect.DeepEqual(given, page()) {
		t.Errorf("the page it was given changed: %+v", given)
	}
	if v := Dated(nil); v != nil {
		t.Errorf("Dated(nil) = %v", v)
	}
}
