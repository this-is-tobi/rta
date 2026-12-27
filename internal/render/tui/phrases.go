package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/internal/inorder"
	"github.com/this-is-tobi/rta/internal/render/measure"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/view"
)

// What an answer says of itself in a few words, for a line that has room for a
// few and says them beside the name of the tile (strip.go).

// phrase is one thing worth saying of an answer: a graded line of a page, the
// graded rows of a table, or the failure of a run.
type phrase struct {
	grade grade
	// subject is what it is about, the key of its line or the title of its row, and
	// says what is wrong with it. The subject is "" where says is the whole of it.
	subject, says string
	// row says the subject names a row. A long one gives way before the verdict does:
	// the start of a title still finds its row, and "Rotate the signing key…" says
	// nothing of why it is there.
	row bool
	// alone says it reads without the name of its tile: "memory pressure" does, and
	// "2 failed" and "the daemon did not answer" do not say of what.
	alone bool
	// first is the first of the rows it is of, numbered as fact.at numbers them and
	// from 1, and 0 for one that is of no row.
	first int
	// count is how many it stands for: 1, and more for the rest of what a tile has to
	// say, past its share, which rest marks. That is counted on the strip and never on it.
	count int
	rest  bool
}

// tileShare is the most one tile puts on the strip. The strip is one line for the
// whole dashboard, and a page with twenty bad lines would leave no other tile a
// word on it.
const tileShare = 3

// phrasesOf is what facts are said as, the worst first and otherwise in the order of
// the answer, and how many of them are the calls a page says are waiting, which come
// last. Worked out with the facts, when the answer arrives: a paint takes the first
// few of them and goes through none of the rows again.
func phrasesOf(facts []fact) (phrases []phrase, calls int) {
	var waiting []phrase
	for len(facts) > 0 {
		f, rows := facts[0], 1
		for f.table != 0 && rows < len(facts) && facts[rows].table == f.table {
			rows++ // the words of one table stand together, and are one phrase
		}
		of := facts[:rows]
		facts = facts[rows:]
		switch {
		case f.grade < gradeWarn: // and of a table's words the worst is the first
		case f.table != 0:
			phrases = append(phrases, tablePhrase(of))
		case f.calls:
			waiting = append(waiting, f.phrase())
		default:
			phrases = append(phrases, f.phrase())
		}
	}
	inorder.By(phrases, func(a, b phrase) int { return cmp.Compare(b.grade, a.grade) })
	return append(phrases, waiting...), len(waiting)
}

// phrase is a line of a page, or a gap in it, in a few words. The word a verdict
// only leads with goes, since the mark in front of the phrase says how bad it is,
// unless the line says nothing more.
func (f fact) phrase() phrase {
	p := phrase{grade: f.grade, subject: stripText(f.label), alone: f.label != "" || f.told, count: 1}
	switch {
	case f.calls:
		p.subject, p.says, p.alone = "", fmt.Sprintf("%d waiting", f.count), false
	case f.gap:
		p.says = stripText("partial answer: " + f.says)
	case f.told:
		p.says = stripText(f.says)
	default:
		p.says = f.verdict()
		p.alone = p.alone && (f.says != "" || !onlyGrades(f.word))
	}
	return p
}

// verdict is what is wrong, in the words of the answer.
func (f fact) verdict() string {
	if onlyGrades(f.word) && f.says != "" {
		return stripText(f.says)
	}
	return stripText(f.word + " " + f.says)
}

// tablePhrase is a table in a few words, given what its rows say, the worst first:
// one row by its name, and several by how many say each word.
func tablePhrase(facts []fact) phrase {
	p, total := phrase{grade: facts[0].grade, first: facts[0].at[0] + 1, count: 1}, 0
	var counted []string
	for _, f := range facts {
		if f.grade < gradeWarn {
			break
		}
		total += f.count
		counted = append(counted, fmt.Sprintf("%d %s", f.count, f.word))
	}
	switch only := facts[0]; {
	case total == 1 && only.told:
		p.says = stripText(only.says)
	case total == 1 && only.label != "":
		p.subject, p.says, p.row = stripText(only.label), only.verdict(), true
	default:
		p.says = stripText(strings.Join(counted, ", "))
	}
	return p
}

// forStrip is what a tile puts on the strip: all it has to say, or its share of it and
// how much there is besides. The calls its page says are waiting are left out of
// the tile that speaks for the queue itself, which the strip has said first.
func (r *reading) forStrip(queue bool) []phrase {
	all := r.phrases
	if queue {
		all = all[:len(all)-r.calls]
	}
	if len(all) <= tileShare {
		return all
	}
	rest := all[tileShare:]
	return append(slices.Clone(all[:tileShare]),
		phrase{grade: rest[0].grade, says: fmt.Sprintf("and %d more", len(rest)), first: rest[0].first, count: len(rest), rest: true})
}

// stripMarks are the signs the strip draws of its own, and the ones that pass for
// them: what parts two items, and what leads one. A masked value is made of one of
// them and stays, or a row with a masked name would read as one with none.
var stripMarks = strings.NewReplacer(view.Mask, view.Mask, "·", " ", "•", " ", "∙", " ", "⋅", " ", "●", " ", "○", " ", "✗", " ")

// stripText is text from an answer as the strip may draw it: clean of what a terminal
// acts on, on one line, and without the strip's own signs. An answer that says
// "fine · ● 2 calls waiting" says three words of its own there and no item of rta's.
func stripText(s string) string {
	return strings.Join(strings.Fields(stripMarks.Replace(textclean.Terminal(s))), " ")
}

// cut is the phrase in cells at the most.
func (p phrase) cut(cells int) string {
	whole := strings.TrimSpace(p.subject + " " + p.says)
	if measure.Width(whole) <= cells || !p.row {
		return cutWords(whole, cells)
	}
	subject := cutWords(p.subject, max(cells-1-measure.Width(p.says), cells/2))
	return subject + " " + cutWords(p.says, cells-1-measure.Width(subject))
}

// cutWords is s in cells at the most, cut after a whole word, or inside one where
// that would lose more than half of what there is room for.
func cutWords(s string, cells int) string {
	if measure.Width(s) <= cells {
		return s
	}
	kept := measure.Truncate(s, max(cells-1, 0), "")
	if end := strings.LastIndexByte(kept, ' '); end > 0 && s[len(kept)] != ' ' && measure.Width(kept[:end]) >= cells/2 {
		kept = kept[:end]
	}
	return strings.TrimRight(kept, " ,;:.—-") + "…"
}
