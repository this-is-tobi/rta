package view

import (
	"math"
	"strings"
	"testing"
)

// builds is a list whose status cells are worded and graded every way one can be: a grade
// declared for a text that says it otherwise, a text with none, what is no grade, and a
// cell that holds nothing.
func builds() Table {
	t := Table{Columns: []Column{{Name: "Build"}, {Name: "Result", Kind: KindStatus}, {Name: "Took", Kind: KindDuration}, {Name: "Disk", Kind: KindUsage}, {Name: "Branch", Kind: KindName}}}
	t.Add(Plain("lint"), Status("success", GradeOK), Plain(""), Plain("92%"), Name("fail"))
	t.Add(Plain("unit"), Status("untrusted · secret", GradePlain))
	t.Add(Plain("docs"), Plain("WARN soon · Oct 31"))
	t.Add(Plain("e2e"), Status("failed", "OK!"))
	t.Add(Plain("scan"), Status("  ", GradeFail))
	t.Add(Plain("ship"))
	t.Add(Plain("logs"), Status("4 of 9", GradeRunning), Plain(""), Plain("n/a"))
	return t
}

// A status is graded by what its producer declared for it, whatever its text says, and by
// the word its text leads with where nothing was declared or what was is no grade. A cell
// that draws nothing, or is not there, has no grade, a usage is graded by its share, and a
// cell of any other kind by nothing.
func TestAStatusIsGradedByWhatItsProducerDeclared(t *testing.T) {
	b := builds()
	for _, c := range []struct {
		says     string
		row, col int
		want     Grade
		declared Grade
	}{
		{"a declared grade", 0, 1, GradeOK, GradeOK},
		{"none, declared against the text", 1, 1, GradePlain, GradePlain},
		{"nothing declared", 2, 1, GradeWarn, ""},
		{"what is no grade", 3, 1, GradeFail, ""},
		{"a blank cell with a grade", 4, 1, GradePlain, ""},
		{"one under way", 6, 1, GradeRunning, GradeRunning},
		{"a row short of the column", 5, 1, GradePlain, ""},
		{"a row that is not there", 7, 1, GradePlain, ""},
		{"a row before the first", -1, 1, GradePlain, ""},
		{"a column that is not there", 0, 5, GradePlain, ""},
		{"a name that is a grade's", 0, 4, GradePlain, ""},
		{"a column of another kind", 0, 0, GradePlain, ""},
		{"a usage", 0, 3, GradeFail, ""},
		{"a usage nobody measured", 6, 3, GradePlain, ""},
	} {
		if got := b.Grade(c.row, c.col); got != c.want {
			t.Errorf("%s: graded %q, want %q", c.says, got, c.want)
		}
		if got := b.Declared(c.row, c.col); got != c.declared {
			t.Errorf("%s: declared %q, want %q", c.says, got, c.declared)
		}
	}

	b.Values = append(b.Values[:5:5], []string{"", "fail"})
	if got := b.Grade(5, 1); got != GradePlain {
		t.Errorf("a value past the end of its row grades it %q", got)
	}
}

// A program reads the grade of every status, declared or not, in one of the same few
// words, and nothing where there is none.
func TestAProgramReadsTheGradeOfAStatus(t *testing.T) {
	b := builds()
	b.Add(Plain("sign"), Plain("CrashLoopBackOff"))
	b.Add(Plain("push"), Plain("drifting"))
	for row, want := range []string{"ok", "", "warn", "fail", "", "", "running", "fail", ""} {
		if got := b.Value(row, 1); got != want {
			t.Errorf("row %d, %q, is valued %q, want %q", row, b.Rows[row], got, want)
		}
	}
}

// A masked cell has no grade, before the table is masked and after: it would say in a
// colour what the mask hides.
func TestAMaskedStatusHasNoGrade(t *testing.T) {
	b := builds()
	b.Redacted = []string{"Result", "Disk"}
	for name, tbl := range map[string]Table{"as returned": b, "masked": Redact(b).(Table)} {
		for row := range b.Rows {
			for col := range b.Columns {
				if got := tbl.Grade(row, col); got != GradePlain || tbl.Declared(row, col) != "" {
					t.Errorf("%s: row %d column %d is graded %q", name, row, col, got)
				}
			}
		}
	}
}

// The declared grade is beside its cell in each copy a table goes through on its way
// to a screen: masked by another column, cleaned, and written as it is read later.
func TestTheGradeOfAStatusStaysWithItsCell(t *testing.T) {
	b := builds()
	b.Redacted = []string{"Build"}
	for name, v := range map[string]View{
		"masked":  Redact(b),
		"cleaned": MapStrings(b, strings.TrimSpace),
		"dated":   Dated(b),
		"on a page": Redact(MapStrings(Sections{Items: []Section{{ID: "builds", View: b}}},
			strings.TrimSpace)).(Sections).Items[0].View,
	} {
		if got := v.(Table).Declared(1, 1); got != GradePlain {
			t.Errorf("%s: the second row is graded %q, want what it was given", name, got)
		}
	}
}

// A share that is not a number says nothing of the room there is, and never that there is
// some.
func TestAShareThatIsNoNumberHasNoGrade(t *testing.T) {
	for percent, want := range map[float64]Grade{0: GradeOK, 79.9: GradeOK, 80: GradeWarn, 90: GradeFail, 340: GradeFail, math.Inf(1): GradeFail} {
		if got := UsageGrade(percent); got != want {
			t.Errorf("UsageGrade(%v) = %q, want %q", percent, got, want)
		}
	}
	if got := UsageGrade(math.NaN()); got != GradePlain {
		t.Errorf("UsageGrade(NaN) = %q, want no grade", got)
	}
}
