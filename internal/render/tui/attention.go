package tui

import (
	"cmp"
	"slices"
	"strings"
	"sync/atomic"

	"github.com/this-is-tobi/rta/internal/grading"
	"github.com/this-is-tobi/rta/internal/inorder"
	"github.com/this-is-tobi/rta/internal/render/measure"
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
	// at are its lines or rows, numbered from 0 through the whole of the answer as
	// a tile draws it: each line of a page, each row of a table, and the warnings of
	// a view as one after it. None for a fact that is fine.
	at []int
	// names is what each of at is read by, in their order: the title of a row, the key
	// of a line. "" for one with none, and nil where no name says more than word does:
	// the calls waiting, and what a warning tells of.
	names []string
	// gap says it is what a warning tells of, which is no line of the answer.
	gap bool
	// table is which table of the answer it is from, counted from 1, and 0 for a line
	// of a page; calls says that line is the count of calls waiting; and told that its
	// words are those of the `status` line about it (settled). What a phrase is made
	// by (phrasesOf).
	table       int
	calls, told bool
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
	// phrases are the facts as the strip says them, and calls how many of them, the
	// last ones, are of calls waiting (phrasesOf).
	phrases []phrase
	calls   int
	// grade is the worst of the facts, and nothing else decides it: a tile that is
	// amber or red has a fact that says why, and one with such a fact is.
	grade grade
	// summary is what the answer's `status` line says is wrong, "memory pressure",
	// where that line is as bad as the worst of the facts; "" where nothing is
	// wrong, or something else is worse than what it is about.
	summary string
	// restated says the answer is a page of facts whose `status` line says nothing
	// a tile does not say without it: only "ok", which is what the dot in its head
	// says, or a grade that another line has, which is where the fact is. The tile
	// leaves the line out (tile.glance). So when "ok" turns to "warn" the words of a
	// line change and no line is added.
	restated bool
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
// by what the table colours them by (view.Table.Grade); each
// line of a page whose word is one for trouble; the calls the agent tile says
// are waiting; a warning that says the answer is partial; and everything inside a
// composite.
//
// Read from the answer as it is drawn, masked (view.Redact) and cleaned of what a
// terminal acts on: what a fact says is written on the screen beside rta's own
// words, and a masked line whose text would grade must not say so in a border.
func gradedFacts(v view.View) *reading {
	answersRead.Add(1)
	var w factWalk
	w.answer(view.Redact(v))
	r, repeats := w.settled()
	r.phrases, r.calls = phrasesOf(r.facts)
	if kv, ok := v.(view.KeyValue); ok && repeats && len(kv.Pairs) > 1 {
		r.leaveOut(w.statuses[0].line)
	}
	return r
}

// leaveOut says a tile draws the answer without line n, which its `status` line is
// on, and numbers what it draws after it as it draws it.
func (r *reading) leaveOut(n int) {
	r.restated = true
	for _, f := range r.facts {
		for i, at := range f.at {
			if at > n {
				f.at[i] = at - 1
			}
		}
	}
}

// factWalk is the facts of an answer while it is walked, and where in them the
// `status` lines are.
type factWalk struct {
	facts    []fact
	statuses []statusLine
	// next is the number of the first line or row of the part being read (fact.at),
	// and tables how many tables there have been.
	next, tables int
}

// statusLine is where the fact of a `status` line is among the facts, the facts of
// the page it opens, from lo up to hi, the number of the line (fact.at), and
// whether it says only "ok".
type statusLine struct {
	at, lo, hi int
	line       int
	ok         bool
}

func (w *factWalk) answer(v view.View) {
	for _, p := range partsOf(v) {
		w.next = p.first
		switch v := p.view.(type) {
		case view.Table:
			w.table(v)
		case view.KeyValue:
			w.lines(v)
		default:
			w.gap(p.warnings)
		}
	}
}

// part is a table of an answer or a page of facts in it, or the warnings of a view,
// where view is nil: first is the number of its first row or line (fact.at), and
// section the key of the section of the page it is in, "" where the answer is no page.
type part struct {
	first    int
	view     view.View
	warnings []view.Error
	section  string
}

// partsOf are the parts of v, in the order its rows and its lines are numbered in:
// everything inside a composite, and the warnings of a view as one after what is in it.
//
// One walk for both ways across, from a row to what is said of it (factWalk) and from
// what is said back to the row (rowSaid): counted apart, a number of the one is another
// row of the other the day a kind of view is added to either.
func partsOf(v view.View) []part {
	var parts []part
	next := 0
	var walk func(v view.View, section string)
	walk = func(v view.View, section string) {
		switch v := v.(type) {
		case view.Table:
			parts = append(parts, part{first: next, view: v, section: section})
			next += len(v.Rows)
		case view.KeyValue:
			parts = append(parts, part{first: next, view: v, section: section})
			next += len(v.Pairs)
		case view.Sections:
			for _, s := range v.Items {
				if s.View != nil {
					walk(s.View, cmp.Or(section, drawnKey(s)))
				}
			}
		}
		// Every kind carries warnings, and a value or a tree that says a part of it is
		// missing is as partial on a tile as a table that does.
		if warnings := view.WarningsOf(v); len(warnings) > 0 {
			parts = append(parts, part{first: next, warnings: warnings, section: section})
			next++
		}
	}
	walk(v, "")
	return parts
}

// table adds the facts of a table, one for each word its rows grade by and the
// worst first: a list of thirty deploys with two that failed says one thing, "2
// failed". A row is one row, whatever it holds to grade it by.
func (w *factWalk) table(t view.Table) {
	graded := gradedColumns(t.Columns)
	if len(graded) == 0 {
		return
	}
	type verdict struct {
		grade grade
		word  string
	}
	w.tables++
	from, seen, title := len(w.facts), map[verdict]int{}, t.TitleColumn()
	for i := range t.Rows {
		g, word, says := rowVerdict(t, graded, i)
		if g == gradeNone {
			continue
		}
		key := verdict{g, strings.ToLower(word)}
		n, ok := seen[key]
		if !ok {
			n = len(w.facts)
			seen[key] = n
			w.facts = append(w.facts, fact{grade: g, word: word, says: says, table: w.tables})
		}
		w.facts[n].count++
		if g >= gradeWarn {
			w.facts[n].at = append(w.facts[n].at, w.next+i)
			w.facts[n].names = append(w.facts[n].names, nameOf(t.Rows[i], title))
		}
	}
	facts := w.facts[from:]
	for i := range facts {
		f := &facts[i]
		if f.count > 1 {
			f.says = "" // one row's reason, and it stands for several
		} else if len(f.names) == 1 {
			f.label = f.names[0]
		}
	}
	inorder.By(facts, func(a, b fact) int { return cmp.Compare(b.grade, a.grade) })
}

// nameOf is what a row is read by: its cell in column title, on one line.
func nameOf(row []string, title int) string {
	if title >= len(row) {
		return ""
	}
	return oneLine(textclean.Terminal(row[title]))
}

// gradedColumns are the places of the columns a row is graded by.
func gradedColumns(columns []view.Column) []int {
	var graded []int
	for i, c := range columns {
		if c.Kind == view.KindStatus || c.Kind == view.KindUsage {
			graded = append(graded, i)
		}
	}
	return graded
}

// rowVerdict is the worst that row i of t says of itself, in its own words: the
// graded columns are the ones that graded holds (gradedColumns). Between two cells that
// say the same the first counts, and a status before a usage, since a disk that is
// "ERROR >90%" beside its 93% has said it in a word already.
//
// How bad a status is comes from the grade its producer declared for it, where there is
// one, and what is said of it from its text alone: "action required" is what a person
// finds on the row, and "warn" is written nowhere on it.
func rowVerdict(t view.Table, graded []int, i int) (worst grade, word, says string) {
	row, named := t.Rows[i], false
	for _, col := range graded {
		if col >= len(row) {
			continue
		}
		cell, status := textclean.Terminal(row[col]), t.Columns[col].Kind == view.KindStatus
		kind := gradeAsDrawn(t.Columns[col].Kind, t.Declared(i, col), cell)
		g := gradeOf(kind)
		if g == gradeNone || g < worst || g == worst && (named || !status) {
			continue
		}
		worst, named = g, status
		switch {
		case g == gradeGood:
			word, says = "", ""
		case status:
			word, says = verdictOf(cell, kind)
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
// column, but the line that says its backend is down is drawn red by the word it is
// graded by (view.KeyValue.Grade), and what is red on a tile is a fact of it. Only
// the bad and the partial: "up 3 days" is a good word and a fact, and a page says it is
// fine on the one line that is for saying so.
func (w *factWalk) lines(kv view.KeyValue) {
	lo, at := len(w.facts), -1
	var status statusLine
	for i, p := range kv.Pairs {
		key, value := textclean.Terminal(p.Key), textclean.Terminal(p.Value)
		// The first such line is the page's summary; a second is a line like any other.
		summary := key == view.StatusKey && at < 0
		kind := gradeAsDrawn(view.KindStatus, kv.Declared(i), value)
		f := fact{grade: gradeOf(kind), count: 1}
		if n, says := callsIn(value); key == waitingKey && n > 0 {
			f.grade, f.count = gradeWarn, n
			f.word, f.says, f.calls = "waiting", afterVerdict(says), true
		} else if f.grade >= gradeWarn {
			f.word, f.says = verdictOf(value, kind)
		}
		if f.grade == gradeNone || f.grade == gradeGood && !summary {
			continue
		}
		if f.grade >= gradeWarn {
			f.at = []int{w.next + i}
			if !summary {
				f.label = oneLine(key)
			}
			if !summary && !f.calls {
				f.names = []string{f.label}
			}
		}
		if summary {
			at = len(w.facts)
			status = statusLine{at: at, lo: lo, line: w.next + i, ok: f.grade == gradeGood && saysOK("", value)}
		}
		w.facts = append(w.facts, f)
	}
	if at >= 0 {
		status.hi = len(w.facts)
		w.statuses = append(w.statuses, status)
	}
}

// gap adds the fact that an answer is partial. An advisory warning sits beside a
// complete answer, by its own account, so it is none.
func (w *factWalk) gap(warnings []view.Error) {
	missing := fact{grade: gradeWarn, word: "partial", at: []int{w.next}, gap: true}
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
//
// repeats is whether the last of them says nothing that the rest of its page, or
// the grade of it, does not.
func (w *factWalk) settled() (r *reading, repeats bool) {
	var told []int
	r, about := &reading{}, gradeNone
	for _, s := range w.statuses {
		if len(w.statuses) == 1 {
			s.lo, s.hi = 0, len(w.facts)
		}
		summary := w.facts[s.at]
		if repeats = s.ok; summary.grade < gradeWarn {
			continue
		}
		words := summary.summary()
		if words != "" && summary.grade > about {
			r.summary, about = words, summary.grade
		}
		lines, other := 0, 0
		for i := s.lo; i < s.hi; i++ {
			if i != s.at && w.facts[i].grade == summary.grade && !w.facts[i].gap {
				lines, other = lines+len(w.facts[i].at), i
			}
		}
		if lines == 0 {
			continue
		}
		if lines == 1 && words != "" {
			w.facts[other].label, w.facts[other].says, w.facts[other].told = "", words, true
		}
		told, repeats = append(told, s.at), true
	}
	for _, at := range slices.Backward(told) {
		w.facts = slices.Delete(w.facts, at, at+1)
	}
	r.facts = w.facts
	if r.grade = r.worst().grade; about < r.grade {
		r.summary = ""
	}
	return r, repeats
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

// gradeAsDrawn is how what a cell of kind says is graded, text being it as it is drawn,
// cleaned of what a terminal acts on: a word behind an escape sequence is the word a
// person reads, and the raw text leads with none. declared is what its producer said of it,
// which wins (view.Table.Grade).
func gradeAsDrawn(kind view.ColumnKind, declared view.Grade, text string) view.Grade {
	switch {
	case declared != "":
		return declared
	case kind == view.KindStatus:
		return view.GradeOf(text)
	}
	if percent, ok := grading.Percent(text); ok && kind == view.KindUsage {
		return view.UsageGrade(percent)
	}
	return view.GradePlain
}

// saysOK is whether a cell or a line says "ok" and nothing with it, or its producer
// declared that of it.
func saysOK(declared view.Grade, text string) bool {
	return declared == view.GradeOK || declared == "" && strings.EqualFold(strings.TrimSpace(text), "ok")
}

// maxVerdict is the most cells of a verdict that is said as one. It is also the
// longest a title may be, which is what a verdict shares a tile's head with.
const maxVerdict = 24

// verdictOf is a value graded kind as the verdict it gives, in its own words, and what
// it says after it.
//
// The verdict is the word the value is graded by, "unreachable" in "unreachable
// since 14:02", or the whole of what grading.Split cuts where no one word
// grades: "could not be read", and a cell whose grade its producer declared
// and the text does not lead with, "action required". A word that only says how bad it
// is gives way to the one word written after it, "soon" in "WARN soon · Dec 24"; not to
// a figure or a sentence, "WARN >80%" and "WARN TLS 1.0", nor to the subject of a
// reason, "fail brew: no such command", which are what it says of it.
//
// A count that opens a line its producer graded is how many there are and not what is
// wrong with them: "164 · 6 over 10 restarts" is a warning about the six, and the head of
// its tile said "164".
func verdictOf(value string, kind view.Grade) (word, says string) {
	value = strings.TrimSpace(value)
	verdict, rest := grading.Split(value)
	if reason := afterVerdict(rest); isCount(verdict) && reason != "" &&
		(strings.HasPrefix(rest, " · ") || strings.HasPrefix(rest, " — ")) {
		return verdictOf(reason, kind)
	}
	word, more := verdict, ""
	if end := strings.IndexAny(verdict, " \t\r\n,;:()—·"); end > 0 &&
		view.GradeOf(verdict[:end]) == kind {
		word, more = verdict[:end], verdict[end:]
	}
	if onlyGrades(word) {
		if next := strings.TrimSpace(more); isOneWord(next) && !strings.HasPrefix(rest, ":") {
			return next, afterVerdict(rest)
		}
		word = strings.ToLower(word)
	}
	if measure.Width(word) > maxVerdict {
		// A sentence with nothing in it to end the verdict at: the words that fit.
		end := 0
		for i, r := range word {
			if r == ' ' && measure.Width(word[:i]) <= maxVerdict {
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

// isCount is whether s is a number and nothing with it: "93%" and "3/5" say how it is.
func isCount(s string) bool { return s != "" && strings.Trim(s, "0123456789.,") == "" }

// isOneWord is whether s is a single word of letters.
func isOneWord(s string) bool {
	return s != "" && strings.IndexFunc(s, func(r rune) bool { return !isWordRune(r) || r >= '0' && r <= '9' }) < 0
}

// reading is what the tile says of itself: the state of its run when that failed,
// and otherwise what its answer says. A tile with neither says nothing, and nor does one
// whose answer is another environment's: a red there is not a red here.
//
// A tile drawn from the cleaned copy it holds, for want of an answer kept for its
// inputs (asReturned), is read here, until its next answer.
func (t tile) reading() *reading {
	if t.fromAnother() {
		return &reading{}
	}
	if t.err != nil {
		return failedReading(t)
	}
	return t.said()
}

// said is what the answer the tile is drawn from says of itself, whatever the
// state of its run: the reading kept with the answer, and nothing for a tile that
// has none to draw.
func (t tile) said() *reading {
	v := t.view
	if t.kept != nil {
		v = t.kept.view
	}
	switch {
	case v == nil:
		return &reading{}
	case t.read != nil:
		return t.read
	}
	return gradedFacts(v)
}

// failedReading is what a tile whose run failed says, which is the failure and
// none of the facts of the answer it may still be drawn from: those are no longer
// what is true. Nothing for an error the tile draws as a quiet sentence
// (quietSentence).
func failedReading(t tile) *reading {
	if _, quiet := quietSentence(t); quiet {
		return &reading{}
	}
	whole, short := missed(t.err.Code)
	f := fact{grade: gradeBad, count: 1, word: short, says: oneLine(textclean.Terminal(t.err.Message))}
	summary := ""
	switch {
	case t.paused():
		f.word, f.says = "paused", "credentials refused"
		summary = f.says
	case t.refusal != nil:
		// The refusal is a sentence of its own, and the tile's name is in front of this one.
		f.says = strings.TrimPrefix(f.says, t.cap.ID+" is ")
	case t.kept != nil, t.err.Code == runOutCode, t.err.Code == notRunCode:
		// Said whole, what is waited for would name the capability a second time.
		f.says = whole
	}
	said := phrase{grade: f.grade, says: stripText(cmp.Or(f.says, f.word)), count: 1}
	return &reading{facts: []fact{f}, phrases: []phrase{said}, grade: f.grade, summary: summary}
}
