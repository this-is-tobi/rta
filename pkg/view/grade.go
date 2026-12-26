package view

import (
	"strings"

	"github.com/this-is-tobi/rta/internal/grading"
)

// Grade is how well something stands: what a status is coloured by, sorted by, counted
// by on a dashboard and in an exit status (`--fail-on`), and what a program reads of it.
//
// **A closed set, and the words of a source are not in it.** Declared as any word at
// all, a status was graded by a list of words its host kept, which a plugin could not
// see: "overloaded" and "NotReady" were drawn plain, beside the "ok" that was green, and
// nothing said so. A script had the same list to guess at, since "crashloopbackoff" and
// "sealed" were both what `-o json` said of something broken. So the text says what the
// source says, in its own words, and the grade says how bad that is, in one of six.
type Grade string

// The grades. The zero value is none of them: a producer that declared nothing, whose
// text is then graded by the word it leads with (GradeOf).
const (
	// GradeOK is what is as it should be.
	GradeOK Grade = "ok"
	// GradeWarn asks for a look: it works and will not for long, a part of it is
	// missing, nobody can say how it is.
	GradeWarn Grade = "warn"
	// GradeFail is what is broken, refused or out of room.
	GradeFail Grade = "fail"
	// GradeInfo is what there is nothing to do about: closed, done, skipped, switched
	// off on purpose. It is drawn fainter than the rest and sorted after it.
	GradeInfo Grade = "info"
	// GradeRunning is what is under way, of which nobody can say yet how it ends: a
	// pipeline, a backup being taken. It has no colour, and is sorted after what is
	// wrong and before what is fine. A server that runs as it should is GradeOK.
	GradeRunning Grade = "running"
	// GradePlain is no grade, said on purpose, so that a text is drawn plain whatever it
	// begins with: the title of somebody's issue, a rate, a sentence. The formats a
	// program reads leave it out.
	GradePlain Grade = "plain"
)

// Grades returns every grade, from the worst to the one that is none.
func Grades() []Grade {
	return []Grade{GradeFail, GradeWarn, GradeRunning, GradeOK, GradeInfo, GradePlain}
}

// OK reports whether g is one of the grades, which "" is not.
func (g Grade) OK() bool {
	switch g {
	case GradeOK, GradeWarn, GradeFail, GradeInfo, GradeRunning, GradePlain:
		return true
	}
	return false
}

// GradeOf is how a text nobody declared anything of is graded: by the word it leads
// with, where rta knows that word ("WARN soon · Oct 31", "expired", "CrashLoopBackOff"),
// and GradePlain otherwise.
//
// A guess, and never the way to say how something stands: a word rta does not know is
// drawn plain however bad the state it names is. Declare it, with Status or on the line
// (Pair.Status). It is here for a producer that hands on a source's own word and wants
// the grade every other table gives that word.
func GradeOf(text string) Grade { return Grade(grading.Word(text)) }

// UsageGrade is how a share of a capacity is graded, in percent: the bands of a
// KindUsage column (UsageWarn, UsageBad), for a line or a status that says the same.
func UsageGrade(percent float64) Grade {
	switch {
	case percent >= UsageBad:
		return GradeFail
	case percent >= UsageWarn:
		return GradeWarn
	case percent < UsageWarn:
		return GradeOK
	}
	return GradePlain // not a number
}

// Status is a status shown as text says and graded grade, for a KindStatus column whose
// text does not lead with a word rta knows: "did not answer", a source's own word for a
// state, a count. The text is what every renderer writes, in the source's words, and the
// grade is its colour, its place in a sorted list, what a tile says is wrong, and the
// value a program reads (Table.Value).
//
// **The grade wins, whatever the text says.** "untrusted" of a page a call read is no
// state of a plugin, and "failed" of a job allowed to fail is not a failure. A text that
// leads with its word ("WARN soon · Oct 31") needs no Status.
func Status(text string, grade Grade) Cell { return Cell{Text: text, Value: string(grade)} }

// Declared is the grade the producer gave the cell at row and col (Status), and "" where
// it gave none, gave one that is no grade, or the cell is masked or draws nothing.
func (t Table) Declared(row, col int) Grade {
	if !t.graded(row, col) || row >= len(t.Values) || col >= len(t.Values[row]) {
		return ""
	}
	if g := Grade(t.Values[row][col]); t.Columns[col].Kind == KindStatus && g.OK() {
		return g
	}
	return ""
}

// Grade is how the cell at row and col is graded: a status by the grade its producer
// declared, and else by the word its text leads with (GradeOf); a usage by the
// percentage it says (UsageGrade). GradePlain for a cell of any other column, one that is
// not there, and one that is masked or is to be (Redact), since the colour of a value is
// as good as the value.
//
// Every renderer grades by this and nothing beside it, so that a cell is not red on a
// screen and fine in an exit status.
func (t Table) Grade(row, col int) Grade {
	if !t.graded(row, col) {
		return GradePlain
	}
	if g := t.Declared(row, col); g != "" {
		return g
	}
	return gradeOfCell(t.Columns[col].Kind, t.Rows[row][col])
}

// graded reports whether there is a cell at row and col that may have a grade. One that
// draws nothing has none: there would be a tile in red with no word on it to say why.
func (t Table) graded(row, col int) bool {
	return row >= 0 && row < len(t.Rows) && col >= 0 && col < min(len(t.Columns), len(t.Rows[row])) &&
		!t.IsRedacted(t.Columns[col].Name) && strings.TrimSpace(t.Rows[row][col]) != ""
}

func gradeOfCell(kind ColumnKind, text string) Grade {
	switch kind {
	case KindStatus:
		return GradeOf(text)
	case KindUsage:
		if percent, ok := grading.Percent(text); ok {
			return UsageGrade(percent)
		}
	}
	return GradePlain
}

// Declared is the grade the producer gave line i (Pair.Status), under the rule
// Table.Declared has for a cell.
func (kv KeyValue) Declared(i int) Grade {
	if i < 0 || i >= len(kv.Pairs) || kv.IsRedacted(kv.Pairs[i].Key) || strings.TrimSpace(kv.Pairs[i].Value) == "" {
		return ""
	}
	if g := kv.Pairs[i].Status; g.OK() {
		return g
	}
	return ""
}

// Grade is how line i is graded, under the rule Table.Grade has for a status: by the
// grade its producer declared, and else by the word its value leads with.
func (kv KeyValue) Grade(i int) Grade {
	if g := kv.Declared(i); g != "" {
		return g
	}
	if i < 0 || i >= len(kv.Pairs) || kv.IsRedacted(kv.Pairs[i].Key) {
		return GradePlain
	}
	return GradeOf(kv.Pairs[i].Value)
}
