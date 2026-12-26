package view

import "strings"

// StatusKey is the key of the line an overview opens with, which says the worst of
// what the lines under it say.
//
// A key a host reads by name: the TUI takes this line for the summary of its page and
// not for a second thing wrong beside what it sums up, and leaves it off a tile where
// it says nothing the tile does not (docs, "What needs attention").
const StatusKey = "status"

// GradeKey and OverallRow are the same said by a report of findings (pkg/findings): the
// key of the line its page has for the worst of what it found, and the name of the row its
// table opens with. A host that counts what an answer found reads each for the summary it
// is, and not for one thing more.
const (
	GradeKey   = "grade"
	OverallRow = "overall"
)

// StatusLine is the line an overview opens with, which says grade and why: "ok", "warn —
// 2 calls waiting on you". why may be empty.
//
// The grade is declared and written both. A program reads it from the line's status,
// and a terminal with no colour, a pipe and an agent read it from the text.
func StatusLine(grade Grade, why string) Pair {
	value := string(grade)
	if why != "" {
		value += " — " + why
	}
	return Pair{Key: StatusKey, Value: value, Status: grade}
}

// Verdict is the worst thing a page has found so far, for the line it opens with
// (StatusLine). The zero value has found nothing, and is ok.
//
// A dashboard tile is the first lines of a page, cut from the bottom, so the line that
// decides whether anybody reads on goes first. A page notes what it finds in the order
// it looks, and the verdict keeps the worst and the first of two equals: the order a
// page looks in is the order of what it names first.
type Verdict struct {
	fail, warn string
	unread     []string
}

// Warn notes something the reader should look at.
func (v *Verdict) Warn(why string) {
	if v.warn == "" {
		v.warn = why
	}
}

// Fail notes something broken.
func (v *Verdict) Fail(why string) {
	if v.fail == "" {
		v.fail = why
	}
}

// Unread notes the lines of the page that could not be read, by their keys. They are a
// warning, told together and only where nothing else is wrong: one of three named alone
// would read as the whole of what is missing, and trouble that was read says more than
// what could not be.
func (v *Verdict) Unread(keys ...string) { v.unread = append(v.unread, keys...) }

// OK is whether nothing has been noted.
func (v Verdict) OK() bool { return v.fail == "" && v.warn == "" && len(v.unread) == 0 }

// Line is the line the page opens with.
func (v Verdict) Line() Pair {
	switch {
	case v.fail != "":
		return StatusLine(GradeFail, v.fail)
	case v.warn != "":
		return StatusLine(GradeWarn, v.warn)
	case len(v.unread) > 0:
		return StatusLine(GradeWarn, strings.Join(v.unread, ", ")+" could not be read")
	}
	return StatusLine(GradeOK, "")
}
