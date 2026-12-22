package view

import (
	"regexp"
	"slices"
	"time"
)

// Dated is v as it is written where it will be read later: every time in its
// tables whose text does not name its day is its value instead, RFC 3339 in UTC
// to the second.
//
// A list says how far a moment is, "6m ago", since what it is scanned for is
// whether anything in it is recent. That is true while somebody is looking at
// it, and wrong from then on: in a file, down a pipe and in what a model was
// told an hour ago, "6m ago" names no moment at all and `14:20` one of many. So
// a drawing for a screen has the distance and every other reader the moment,
// from the one table: `git log | grep 2026-12` finds December.
//
// A cell that names its day is left as its producer wrote it, and so is one
// with no value, which is how "never" is spelled. A figure on a page of pairs
// has no value to be written as, so a page says the moment itself
// (format.When). The view it is given is not changed.
func Dated(v View) View {
	switch t := v.(type) {
	case Table:
		return t.dated()
	case Sections:
		items := slices.Clone(t.Items)
		for i := range items {
			items[i].View = Dated(items[i].View)
		}
		t.Items = items
		return t
	}
	return v
}

func (t Table) dated() Table {
	rows := t.Rows
	for col, c := range t.Columns {
		if c.Kind != KindTimestamp {
			continue
		}
		for i, row := range t.Rows {
			if col >= len(row) || NamesItsDay(row[col]) {
				continue
			}
			value := t.Value(i, col)
			if value == "" {
				continue
			}
			if &rows[0] == &t.Rows[0] {
				rows = slices.Clone(t.Rows)
			}
			if &rows[i][0] == &t.Rows[i][0] {
				rows[i] = slices.Clone(row)
			}
			rows[i][col] = toTheSecond(value)
		}
	}
	t.Rows = rows
	return t
}

// toTheSecond is a time's value without the fraction of a second it may carry.
func toTheSecond(value string) string {
	if at, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return at.UTC().Format(time.RFC3339)
	}
	return value
}

var calendarDay = regexp.MustCompile(`[0-9]{4}-[0-9]{2}-[0-9]{2}`)

// NamesItsDay reports whether a time as text writes it says which day it is on,
// year and all, so that it reads the same whenever it is read.
func NamesItsDay(text string) bool { return calendarDay.MatchString(text) }
