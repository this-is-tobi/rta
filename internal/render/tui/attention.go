package tui

import (
	"cmp"
	"slices"
	"strings"
	"sync/atomic"

	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/view"
)

// What an answer says of itself: which of its lines and rows ask for attention,
// in the answer's own words, and how bad the worst of them is.

// fact is one thing an answer grades: a line of a page, the rows of a table that
// grade by one word, or the gap a warning tells of.
type fact struct {
	grade grade
	// count is how many it stands for: the rows of a table that say the same
	// word, the calls a line says are waiting, and 1 for any other line.
	count int
	// label is what it is about, where its words do not say: the key of its line,
	// or the title of the one row it stands for.
	label string
	// word is the verdict in the answer's own words (verdictOf), "failed" or
	// "soon", and says what the answer writes after it: "29.8/32.0 GiB". Both are
	// "" for a fact that is fine, which nothing is said of but that it is.
	word, says string
	// at are its lines or rows, counted from 0 in the view they are in and in the
	// order they are drawn. None for a gap, which is no line of the answer.
	at []int
}

// reading is what one answer says of itself, worked out once, when the answer
// arrives, and kept with it (returned.read).
//
// **It is no second record of a tile's state.** It is made from the answer,
// replaced with it and dropped with it, as the readings of its figures are, so
// there is nothing for it to fall out of step with. It is kept because a border, a
// head and a folded section's header each ask for it at every paint, and a list
// of five hundred pods was walked for each of them on every arrow key.
type reading struct {
	facts []fact
	// grade is the worst of the facts, and nothing else decides it: a tile that is
	// amber or red has a fact that says why, and one with such a fact is.
	grade grade
	// summary is what the answer's `status` line says is wrong, "memory pressure",
	// where that line is as bad as the worst of the facts; "" where nothing is
	// wrong, or something else is worse than what it is about.
	summary string
}

// worst is the fact a tile is graded by: the first of the worst.
func (r *reading) worst() fact {
	var worst fact
	for _, f := range r.facts {
		if f.grade > worst.grade {
			worst = f
		}
	}
	return worst
}

// answersRead is how many answers have been read for their facts, which is what a
// test counts the cost of a paint by.
var answersRead atomic.Int64

// gradedFacts reads v for what it grades: each status or usage cell of a table,
// by the words and the bands the table colours them by; each line of a page that
// leads with a word for trouble; the calls the agent tile says are waiting; a
// warning that says the answer is partial; and everything inside a composite.
//
// Read from the answer as it is drawn, masked (view.Redact) and cleaned of what a
// terminal acts on: what a fact says is written on the screen beside rta's own
// words, and a masked line whose text would grade must not say so in a border.
func gradedFacts(v view.View) *reading {
	answersRead.Add(1)
	var w factWalk
	w.answer(view.Redact(v))
	return w.settled()
}

// factWalk is the facts of an answer while it is walked, and where in them the
// `status` lines are.
type factWalk struct {
	facts    []fact
	statuses []statusLine
}

// statusKey is the key of the line an overview opens with, which names the worst
// of what the lines under it say.
const statusKey = "status"

// statusLine is where the fact of a `status` line is among the facts, and the
// facts of the page it opens, from lo up to hi.
type statusLine struct{ at, lo, hi int }

func (w *factWalk) answer(v view.View) {
	switch v := v.(type) {
	case view.Table:
		w.table(v)
	case view.KeyValue:
		w.lines(v)
	case view.Sections:
		for _, s := range v.Items {
			if s.View != nil {
				w.answer(s.View)
			}
		}
	}
	// Every kind carries warnings, and a value or a tree that says a part of it is
	// missing is as partial on a tile as a table that does.
	w.gap(view.WarningsOf(v))
}

// table adds the facts of a table, one for each word its rows grade by and the
// worst first: a list of thirty deploys with two that failed says one thing, "2
// failed". A row is one row, whatever it holds to grade it by.
func (w *factWalk) table(t view.Table) {
	var graded []int
	for i, c := range t.Columns {
		if c.Kind == view.KindStatus || c.Kind == view.KindUsage {
			graded = append(graded, i)
		}
	}
	if len(graded) == 0 {
		return
	}
	type verdict struct {
		grade grade
		word  string
	}
	from, seen := len(w.facts), map[verdict]int{}
	for i, row := range t.Rows {
		g, word, says := rowVerdict(t.Columns, graded, row)
		if g == gradeNone {
			continue
		}
		key := verdict{g, strings.ToLower(word)}
		n, ok := seen[key]
		if !ok {
			n = len(w.facts)
			seen[key] = n
			w.facts = append(w.facts, fact{grade: g, word: word, says: says})
		}
		w.facts[n].count++
		if g >= gradeWarn {
			w.facts[n].at = append(w.facts[n].at, i)
		}
	}
	facts, title := w.facts[from:], t.TitleColumn()
	for i := range facts {
		f := &facts[i]
		if f.count > 1 {
			f.says = "" // one row's reason, and it stands for several
		} else if len(f.at) == 1 && title < len(t.Rows[f.at[0]]) {
			f.label = oneLine(textclean.Terminal(t.Rows[f.at[0]][title]))
		}
	}
	slices.SortStableFunc(facts, func(a, b fact) int { return cmp.Compare(b.grade, a.grade) })
}

// rowVerdict is the worst a row of a table says of itself, in its own words: the
// graded columns are the ones of columns that graded holds. Between two cells that
// say the same the first counts, and a status before a usage, since a disk that is
// "ERROR >90%" beside its 93% has said it in a word already.
func rowVerdict(columns []view.Column, graded []int, row []string) (worst grade, word, says string) {
	named := false
	for _, col := range graded {
		if col >= len(row) {
			continue
		}
		cell, status := textclean.Terminal(row[col]), columns[col].Kind == view.KindStatus
		g := gradeOf(theme.ClassifyUsage(cell))
		if status {
			g = gradeOf(theme.ClassifyStatus(cell))
		}
		if g == gradeNone || g < worst || g == worst && (named || !status) {
			continue
		}
		worst, named = g, status
		switch {
		case g == gradeGood:
			word, says = "", ""
		case status:
			word, says = verdictOf(cell)
		default:
			word, says = usageWord, strings.TrimSpace(cell)
		}
	}
	return worst, word, says
}

// usageWord is what a usage cell in the amber or the red is said as. The cell is a
// number and no word, and "2 high" is a count where "2 93%" is not.
const usageWord = "high"

// lines adds the facts of a key/value page, one a line. A page has no status
// column, but the line that says its backend is down is drawn red by the word it
// leads with, and what is red on a tile is a fact of it. Only the bad and the
// partial: "up 3 days" is a good word and a fact, and a page says it is fine on
// the one line that is for saying so.
func (w *factWalk) lines(kv view.KeyValue) {
	lo, at := len(w.facts), -1
	for i, p := range kv.Pairs {
		key, value := textclean.Terminal(p.Key), textclean.Terminal(p.Value)
		// The first such line is the page's summary; a second is a line like any other.
		summary := key == statusKey && at < 0
		f := fact{grade: gradeOf(theme.ClassifyStatus(value)), count: 1}
		if n := callsIn(value); key == waitingKey && n > 0 {
			f.grade, f.count = gradeWarn, n
			_, value, _ = strings.Cut(value, " ")
			f.word, f.says = "waiting", afterVerdict(value)
		} else if f.grade >= gradeWarn {
			f.word, f.says = verdictOf(value)
		}
		if f.grade == gradeNone || f.grade == gradeGood && !summary {
			continue
		}
		if f.grade >= gradeWarn {
			f.at = []int{i}
			if !summary {
				f.label = oneLine(key)
			}
		}
		if summary {
			at = len(w.facts)
		}
		w.facts = append(w.facts, f)
	}
	if at >= 0 {
		w.statuses = append(w.statuses, statusLine{at: at, lo: lo, hi: len(w.facts)})
	}
}

// gap adds the fact that an answer is partial. An advisory warning sits beside a
// complete answer, by its own account, so it is none.
func (w *factWalk) gap(warnings []view.Error) {
	missing := fact{grade: gradeWarn, word: "partial"}
	for _, e := range warnings {
		if e.Advisory {
			continue
		}
		if missing.count++; missing.count == 1 {
			missing.says = oneLine(textclean.Terminal(e.Message))
		}
	}
	if missing.count > 0 {
		w.facts = append(w.facts, missing)
	}
}

// settled is what the facts come to, with each `status` line read as the summary
// it is and not as a second fact. Every overview opens with one that names the
// worst of its lines, so a page with one thing wrong said two.
//
//   - With no other line of its grade it is the fact: "fail — the daemon did not
//     answer".
//   - With one, that line is what it is about, and the fact takes its words, since
//     "memory pressure" says more than "mem, 29.8/32.0 GiB".
//   - With several each is a fact of its own, and the summary adds none.
//
// The one `status` line of an answer speaks for all of it, the tables beside it
// included; where several parts of a page have one, each speaks for its part. A
// gap is no line and is never what a summary is about: it is told beside the page.
func (w *factWalk) settled() *reading {
	var told []int
	r, about := &reading{}, gradeNone
	for _, s := range w.statuses {
		if len(w.statuses) == 1 {
			s.lo, s.hi = 0, len(w.facts)
		}
		summary := w.facts[s.at]
		if summary.grade < gradeWarn {
			continue
		}
		words := summary.summary()
		if words != "" && summary.grade > about {
			r.summary, about = words, summary.grade
		}
		lines, other := 0, 0
		for i := s.lo; i < s.hi; i++ {
			if i != s.at && w.facts[i].grade == summary.grade && len(w.facts[i].at) > 0 {
				lines, other = lines+len(w.facts[i].at), i
			}
		}
		if lines == 0 {
			continue
		}
		if lines == 1 && words != "" {
			w.facts[other].label, w.facts[other].says = "", words
		}
		told = append(told, s.at)
	}
	for _, at := range slices.Backward(told) {
		w.facts = slices.Delete(w.facts, at, at+1)
	}
	r.facts = w.facts
	if r.grade = r.worst().grade; about < r.grade {
		r.summary = ""
	}
	return r
}

// summary is the words a `status` line is for: what follows a verdict that only
// says how bad it is, and any other verdict itself, "sealed", which is the fact.
func (f fact) summary() string {
	if onlyGrades(f.word) {
		return f.says
	}
	return f.word
}

// onlyGrades is whether a word says how bad something is and nothing of what: the
// words a status line leads with for a renderer to colour it by.
func onlyGrades(word string) bool {
	switch strings.ToLower(word) {
	case "warn", "fail", "error":
		return true
	}
	return false
}

// maxVerdict is the most cells of a verdict that is said as one. It is also the
// longest a title may be, which is what a verdict shares a tile's head with.
const maxVerdict = 24

// verdictOf is a graded value as the verdict it gives, in its own words, and what
// it says after it.
//
// The verdict is the word the value is graded by, "unreachable" in "unreachable
// since 14:02", or the whole of what theme.SplitVerdict cuts where no one word
// grades: "could not be read". A word that only says how bad it is gives way to
// the one word written after it, "soon" in "WARN soon · Dec 24"; not to a figure
// or a sentence, "WARN >80%" and "WARN TLS 1.0", nor to the subject of a reason,
// "fail brew: no such command", which are what it says of it.
func verdictOf(value string) (word, says string) {
	value = strings.TrimSpace(value)
	verdict, rest := theme.SplitVerdict(value)
	word, more := verdict, ""
	if end := strings.IndexAny(verdict, " \t\r\n,;:()—·"); end > 0 &&
		theme.ClassifyStatus(verdict[:end]) == theme.ClassifyStatus(value) {
		word, more = verdict[:end], verdict[end:]
	}
	if onlyGrades(word) {
		if next := strings.TrimSpace(more); isOneWord(next) && !strings.HasPrefix(rest, ":") {
			return next, afterVerdict(rest)
		}
		word = strings.ToLower(word)
	}
	if lipgloss.Width(word) > maxVerdict {
		// A sentence with nothing in it to end the verdict at: the words that fit.
		end := 0
		for i, r := range word {
			if r == ' ' && lipgloss.Width(word[:i]) <= maxVerdict {
				end = i
			}
		}
		if end > 0 {
			word, more = word[:end], word[end:]+more
		}
	}
	return oneLine(word), afterVerdict(more + rest)
}

// afterVerdict is what a value writes after its verdict, on one line and without
// the punctuation that parts the two.
func afterVerdict(rest string) string {
	return strings.TrimSpace(oneLine(strings.TrimLeft(rest, " \t\r\n,;:—·")))
}

// isOneWord is whether s is a single word of letters.
func isOneWord(s string) bool {
	return s != "" && strings.IndexFunc(s, func(r rune) bool { return !isWordRune(r) || r >= '0' && r <= '9' }) < 0
}

// reading is what the tile says of itself: the state of its run when that failed,
// and otherwise what its answer says. A tile with neither says nothing.
//
// The answer's is the one kept with it. A tile drawn from the cleaned copy it
// holds, for want of an answer kept for its inputs (asReturned), is read here,
// until its next answer.
func (t tile) reading() *reading {
	switch {
	case t.err != nil:
		return failedReading(t)
	case t.view == nil:
		return &reading{}
	case t.read != nil:
		return t.read
	}
	return gradedFacts(t.view)
}

// failedReading is what a tile whose run failed says, which is the failure and
// none of the facts of the answer it may still be drawn from: those are no longer
// what is true. Nothing for an error the tile draws as a quiet sentence (notHere).
func failedReading(t tile) *reading {
	if _, quiet := quietSentence(t); quiet {
		return &reading{}
	}
	f := fact{grade: gradeBad, count: 1, word: "failed", says: oneLine(textclean.Terminal(t.err.Message))}
	summary := ""
	switch {
	case t.paused():
		f.word, f.says = "paused", "credentials refused"
		summary = f.says
	case t.kept != nil:
		f.says = "refresh failed"
	}
	return &reading{facts: []fact{f}, grade: f.grade, summary: summary}
}
