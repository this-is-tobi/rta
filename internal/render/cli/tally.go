package cli

import (
	"strings"

	"github.com/this-is-tobi/rta/internal/render/syntax"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Tally is what an answer says of itself, counted: the rows and the lines of it that are
// drawn red, the ones that are drawn amber, and the worst of them. What the exit status
// of --fail-on is decided by.
type Tally struct {
	Bad, Warn int
	// Worst is the first of the worst, by its name and in its own words: "node-b:
	// NotReady". The name alone where the word says only how bad it is, which the count
	// it stands beside has said. "" where nothing is amber or red.
	Worst string
	// Graded is whether something in the answer says how a thing stands, so that
	// finding nothing red in it means that nothing is wrong. A table with a status
	// column does, with no row in it as well: there was nothing wrong to list.
	Graded bool
	// Cut is whether a table that grades its rows is not whole, and nothing beside it
	// speaks for the rows it leaves out. Rows is how many of them it has, and Total how
	// many there are, 0 where it does not say.
	Cut         bool
	Rows, Total int
}

// TallyOf counts what v grades.
//
// **By the functions that draw it, and never by a reading of its own.** A status is
// theme.ClassifyStatus of the word view.Table.GradeWord gives, a usage is
// theme.ClassifyUsage, and a line of a page is what prettyKeyValue colours. A second list
// of the words for trouble would be one that a word is added to and the other is not, and
// a job that passes over a row in red.
//
// Of the whole answer, and not of what the screen has room for or what --columns kept:
// what is hidden is not what is right. Masked and cleaned first, as it is drawn: a masked
// value whose word would grade must not say so in an exit status, and the name of the
// worst goes to a terminal.
func TallyOf(v view.View) Tally {
	var w tallyWalk
	w.view(sanitize(view.Redact(v)))
	return w.settled()
}

// tallyWalk is a tally while its answer is walked. summaries are the lines and the rows
// that say in one what the ones beside them say, which count only where none of those is
// as bad (settled).
type tallyWalk struct {
	Tally
	worst     theme.StatusKind
	summaries []verdict
	// opened is whether a page's lines have been read, and spoken whether the first of
	// them say how all of it stands.
	opened, spoken bool
}

// verdict is one thing an answer says, how bad it is and in what words.
type verdict struct {
	kind theme.StatusKind
	said string
}

func (w *tallyWalk) view(v view.View) {
	switch v := v.(type) {
	case view.Table:
		w.table(v)
	case view.KeyValue:
		w.lines(v)
	case view.Sections:
		for _, s := range v.Items {
			if s.View != nil {
				w.view(s.View)
			}
		}
	case *view.Error:
		// Where an error is a part of a page and not the end of the call, it is a part
		// a newer plugin sent and this rta cannot read (wire.ViewFromProto). It is drawn
		// in red, and nobody has looked at what it says.
		if v != nil {
			w.Graded = true
			w.add(verdict{theme.StatusBad, oneClean(v.Message, mostOfAReason)})
		}
	}
	// A warning is drawn in amber, and what it says is that a part of the answer is
	// missing: not that the rest of it is well. An advisory one sits beside a whole
	// answer, by its own account.
	for _, e := range view.WarningsOf(v) {
		if !e.Advisory {
			w.Graded = true
			w.add(verdict{theme.StatusWarn, "partial: " + oneClean(e.Message, mostOfAReason)})
		}
	}
}

func (w *tallyWalk) table(t view.Table) {
	var graded []int
	for i, c := range t.Columns {
		if (c.Kind == view.KindStatus || c.Kind == view.KindUsage) && !t.IsRedacted(c.Name) {
			graded = append(graded, i)
		}
	}
	if len(graded) == 0 {
		return
	}
	w.Graded = true
	if (t.Total > len(t.Rows) || continues(t) != "") && !w.Cut {
		w.Cut, w.Rows, w.Total = true, len(t.Rows), max(0, t.Total)
	}
	title := t.TitleColumn()
	for i, row := range t.Rows {
		found := rowVerdict(t, graded, i)
		name := ""
		if title < len(row) {
			name = oneClean(row[title], mostOfAName)
		}
		switch {
		case name != "" && onlyGrades(found.said):
			found.said = name
		case name != "" && found.said != "":
			found.said = name + ": " + found.said
		}
		if i == 0 && name == view.OverallRow {
			w.summaries = append(w.summaries, found)
			continue
		}
		w.add(found)
	}
}

// rowVerdict is the worst that row i of t says of itself in the columns graded holds. A
// row counts once, whatever it holds to grade it by, and by the first of two cells as bad.
func rowVerdict(t view.Table, graded []int, i int) verdict {
	var worst verdict
	for _, col := range graded {
		if col >= len(t.Rows[i]) {
			continue
		}
		cell := t.Rows[i][col]
		kind, said := theme.ClassifyUsage(cell), cell
		if t.Columns[col].Kind == view.KindStatus {
			kind = theme.ClassifyStatus(t.GradeWord(i, col))
			said, _ = theme.SplitVerdict(cell)
		}
		if severity(kind) > severity(worst.kind) {
			worst = verdict{kind, oneClean(said, mostOfAName)}
		}
	}
	return worst
}

// lines counts the lines of a page that are drawn in red or amber (prettyKeyValue).
//
// A page has no status column, so what says that it grades at all is a line that declares
// how it stands (view.Pair.Status), or the one line that is for saying it. "up 3 days" is
// drawn green for the word it begins with, and is no evidence that anything was looked at.
func (w *tallyWalk) lines(kv view.KeyValue) {
	opening := !w.opened
	w.opened = true
	for i, p := range kv.Pairs {
		if kv.IsRedacted(p.Key) || syntax.Known(p.Syntax) {
			continue // masked, or drawn in the colours of its language
		}
		kind := theme.ClassifyStatus(kv.GradeWord(i))
		if kind == theme.StatusNeutral {
			continue
		}
		summary := p.Key == view.StatusKey || p.Key == view.GradeKey
		if summary || p.Status != "" || severity(kind) > 0 {
			w.Graded = true
		}
		found := verdict{kind, oneClean(p.Key, mostOfAName) + ": " + oneClean(p.Value, mostOfAReason)}
		if summary {
			w.summaries = append(w.summaries, found)
			w.spoken = w.spoken || opening
			continue
		}
		w.add(found)
	}
}

func (w *tallyWalk) add(v verdict) {
	switch v.kind {
	case theme.StatusBad:
		w.Bad++
	case theme.StatusWarn:
		w.Warn++
	default:
		return
	}
	if severity(v.kind) > severity(w.worst) {
		w.worst, w.Worst = v.kind, v.said
	}
}

// settled is the tally with each summary read as what it is: every overview opens with a
// line that names the worst of what is under it, so an answer with one thing wrong said
// two. It is a finding of its own only where nothing else is as bad, "the daemon did not
// answer".
func (w *tallyWalk) settled() Tally {
	bad, warn := w.Bad, w.Warn
	for _, s := range w.summaries {
		if s.kind == theme.StatusBad && bad == 0 || s.kind == theme.StatusWarn && warn == 0 {
			w.add(s)
		}
	}
	// The line a page opens with speaks for all of it, the rows it leaves out included.
	// No other does: the first row of a list is called what somebody called it, and so is
	// a label further down, and either could then pass a list for whole that is not.
	if w.spoken {
		w.Cut, w.Rows, w.Total = false, 0, 0
	}
	return w.Tally
}

// severity orders the two kinds that are trouble over the ones that are not.
func severity(kind theme.StatusKind) int {
	switch kind {
	case theme.StatusBad:
		return 2
	case theme.StatusWarn:
		return 1
	}
	return 0
}

// onlyGrades is whether a verdict says how bad something is and nothing of what.
func onlyGrades(verdict string) bool {
	switch strings.ToLower(verdict) {
	case "warn", "fail", "error":
		return true
	}
	return false
}

// mostOfAName and mostOfAReason are how much of a name, and of what is said of it, is
// written on the one line that a job's log keeps.
const (
	mostOfAName   = 60
	mostOfAReason = 100
)

func oneClean(s string, most int) string {
	return format.Clip(strings.Join(strings.Fields(s), " "), most)
}
