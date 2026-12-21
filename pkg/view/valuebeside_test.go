package view

import (
	"testing"
	"time"
)

// deploy is a table as a deploys listing would fill it, a column of every kind
// that has a value, each cell worded the way a person reads it and valued the
// way a program does. Every string is invented.
func deploy() Table {
	t := Table{Columns: []Column{
		{Name: "Service"},
		{Name: "Status", Kind: KindStatus},
		{Name: "Name", Kind: KindName},
		{Name: "Size", Kind: KindBytes},
		{Name: "Took", Kind: KindDuration},
		{Name: "Share", Kind: KindPercent},
		{Name: "Load", Kind: KindUsage},
		{Name: "Replicas", Kind: KindNumber},
		{Name: "Started", Kind: KindTimestamp},
	}}
	t.Add(Plain("orbit-api"), Status("did not answer", "unreachable"), Name("web 1"),
		Bytes(int64(50541363)), Duration("4m 12s", 252*time.Second), Number("72%", 72.4), Number("72%", 72.4),
		Number("1.2k", 1234), Time("1h ago", time.Date(2026, 12, 21, 13, 2, 5, 0, time.UTC)))
	return t
}

// A typed value says more than its text where the text is a rounding or a
// phrase for it: `48.2 MiB` for the bytes behind it, `4m 12s` for the seconds,
// `1h ago` for the instant. Each is written with its kind's unit, and a time as
// the instant it is in UTC.
func TestAValueBesideItsTextIsWrittenWithItsUnit(t *testing.T) {
	d := deploy()
	for _, c := range []struct {
		column string
		col    int
		want   string
	}{
		{"Size", 3, "50541363 bytes"},
		{"Took", 4, "252 s"},
		{"Share", 5, "72.4%"},
		{"Load", 6, "72.4%"},
		{"Replicas", 7, "1234"},
		{"Started", 8, "2026-12-21T13:02:05Z"},
	} {
		got, ok := d.ValueBeside(0, c.col)
		if !ok || got != c.want {
			t.Errorf("%s: ValueBeside = %q, %v; want %q, true", c.column, got, ok, c.want)
		}
	}
}

// Where the text already says it there is nothing to add: the same number in
// other words, a time written in full, a size in bytes.
func TestAValueBesideItsTextIsLeftOutWhereTheTextAlreadySaysIt(t *testing.T) {
	for _, c := range []struct {
		name string
		kind ColumnKind
		cell Cell
	}{
		{"a count written as the number", KindNumber, Count(1234)},
		{"a size of a few bytes", KindBytes, Bytes(int64(512))},
		{"a size written in bytes", KindBytes, Size("50541363", int64(50541363))},
		{"a duration written in seconds", KindDuration, Duration("252s", 252*time.Second)},
		{"a percentage written with its figure", KindPercent, Number("72.4%", 72.4)},
		{"a percentage with its figure at the front", KindPercent, Number("72.4% of the limit", 72.4)},
		{"a usage written with its figure", KindUsage, Number("72.4%", 72.4)},
		{"a time written in RFC 3339", KindTimestamp, Time("2026-12-21T13:02:05Z", time.Date(2026, 12, 21, 13, 2, 5, 0, time.UTC))},
		{"a time written in another zone", KindTimestamp, Time("2026-12-21T14:02:05+01:00", time.Date(2026, 12, 21, 13, 2, 5, 0, time.UTC))},
		{"a time with no zone", KindTimestamp, Zoneless("2026-12-21 13:02:05", time.Date(2026, 12, 21, 13, 2, 5, 0, time.UTC))},
		{"a date", KindTimestamp, Date("2026-12-21", time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC))},
	} {
		tbl := Table{Columns: []Column{{Name: "Thing", Kind: c.kind}}}
		tbl.Add(c.cell)
		if got, ok := tbl.ValueBeside(0, 0); ok || got != "" {
			t.Errorf("%s: ValueBeside = %q, %v; want nothing, since %q says it", c.name, got, ok, c.cell.Text)
		}
	}
}

// A figure the text rounds is the one case of a percentage worth a line of its
// own: 72% over 72.4.
func TestAFigureTheTextRoundsIsShown(t *testing.T) {
	tbl := Table{Columns: []Column{{Name: "Use", Kind: KindPercent}}}
	tbl.Add(Number("72%", 72.4))
	if got, ok := tbl.ValueBeside(0, 0); !ok || got != "72.4%" {
		t.Errorf("ValueBeside = %q, %v; want 72.4%%, true", got, ok)
	}
}

// Never for a status, whose value is the word its text leads with, nor for a
// name, whose value is what an action takes and whose text is how a list
// draws it, nor for plain text, which has none.
func TestAStatusANameAndTextHaveNoValueBesideThem(t *testing.T) {
	d := deploy()
	for _, col := range []int{0, 1, 2} {
		if got, ok := d.ValueBeside(0, col); ok || got != "" {
			t.Errorf("column %q: ValueBeside = %q, %v; want nothing", d.Columns[col].Name, got, ok)
		}
	}
	if d.Value(0, 1) == "" || d.Value(0, 2) == "" {
		t.Fatalf("the fixture's status and name carry no value: %q, %q", d.Value(0, 1), d.Value(0, 2))
	}
}

// A cell with no value, a cell that is not there, and a masked one have
// nothing to show beside them.
func TestACellWithNoValueHasNothingBesideIt(t *testing.T) {
	d := deploy()
	d.Add(Plain("empty"), Plain(""), Plain(""), Plain(""), Plain(""), Plain(""), Plain(""), Plain(""), Plain(""))
	for col := range d.Columns {
		if got, ok := d.ValueBeside(1, col); ok || got != "" {
			t.Errorf("an empty row, column %q: ValueBeside = %q, %v", d.Columns[col].Name, got, ok)
		}
	}
	for _, at := range [][2]int{{-1, 3}, {2, 3}, {0, -1}, {0, 9}} {
		if got, ok := d.ValueBeside(at[0], at[1]); ok || got != "" {
			t.Errorf("ValueBeside(%d, %d) = %q, %v; want nothing out of the table", at[0], at[1], got, ok)
		}
	}

	d.Redacted = []string{"Size", "Started"}
	masked := Redact(d).(Table)
	for _, col := range []int{3, 8} {
		if got, ok := masked.ValueBeside(0, col); ok || got != "" {
			t.Errorf("masked column %q: ValueBeside = %q, %v; want nothing", masked.Columns[col].Name, got, ok)
		}
	}
}
