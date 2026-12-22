package view

import (
	"strings"
	"testing"
)

// builds is a list whose status cells are worded and valued every way one can be:
// a word declared for a text that says it otherwise, a text with none, a word no
// status is valued as, and a cell that holds nothing.
func builds() Table {
	t := Table{Columns: []Column{{Name: "Build"}, {Name: "Result", Kind: KindStatus}, {Name: "Took", Kind: KindDuration}}}
	t.Add(Plain("lint"), Status("success", "ok"))
	t.Add(Plain("unit"), Status("untrusted · secret", "touched"))
	t.Add(Plain("docs"), Plain("WARN soon · Oct 31"))
	t.Add(Plain("e2e"), Cell{Text: "failed", Value: "OK!"})
	t.Add(Plain("scan"), Status("  ", "fail"))
	t.Add(Plain("ship"))
	return t
}

// A status is graded by the word its producer declared for it, whatever its text
// says, and by its text where none was declared or the one that was is no word of a
// status. A cell that draws nothing, or is not there, is graded by nothing, and a
// cell of any other kind has only its text.
func TestAStatusIsGradedByTheWordItsProducerDeclared(t *testing.T) {
	b := builds()
	for _, c := range []struct {
		says     string
		row, col int
		want     string
	}{
		{"a declared word", 0, 1, "ok"},
		{"a declared word the theme draws plain", 1, 1, "touched"},
		{"no word declared", 2, 1, "WARN soon · Oct 31"},
		{"a word outside the grammar", 3, 1, "failed"},
		{"a blank cell with a word", 4, 1, "  "},
		{"a row short of the column", 5, 1, ""},
		{"a row that is not there", 6, 1, ""},
		{"a row before the first", -1, 1, ""},
		{"a column that is not there", 0, 3, ""},
		{"a column of another kind", 0, 0, "lint"},
	} {
		if got := b.GradeWord(c.row, c.col); got != c.want {
			t.Errorf("%s: graded by %q, want %q", c.says, got, c.want)
		}
	}

	b.Rows[5] = b.Rows[5][:1]
	b.Values = append(b.Values[:5:5], []string{"", "fail"})
	if got := b.GradeWord(5, 1); got != "" {
		t.Errorf("a value past the end of its row grades it by %q", got)
	}
}

// A masked cell is graded by its mask, before the table is masked and after: its
// word would say in a colour what the mask hides.
func TestAMaskedStatusIsGradedByItsMask(t *testing.T) {
	b := builds()
	b.Redacted = []string{"Result"}
	for name, tbl := range map[string]Table{"as returned": b, "masked": Redact(b).(Table)} {
		for row := range 4 {
			if got := tbl.GradeWord(row, 1); got != Mask {
				t.Errorf("%s: row %d is graded by %q, want its mask", name, row, got)
			}
		}
	}
}

// The declared word is beside its cell in each copy a table goes through on its way
// to a screen: masked by another column, cleaned, and written as it is read later.
func TestTheWordAStatusIsGradedByStaysWithItsCell(t *testing.T) {
	b := builds()
	b.Redacted = []string{"Build"}
	for name, v := range map[string]View{
		"masked":  Redact(b),
		"cleaned": MapStrings(b, strings.TrimSpace),
		"dated":   Dated(b),
		"on a page": Redact(MapStrings(Sections{Items: []Section{{ID: "builds", View: b}}},
			strings.TrimSpace)).(Sections).Items[0].View,
	} {
		if got := v.(Table).GradeWord(1, 1); got != "touched" {
			t.Errorf("%s: the second row is graded by %q, want the word it was given", name, got)
		}
	}
}
