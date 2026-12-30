package tui

import (
	"cmp"
	"fmt"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/internal/render/measure"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
)

// tileHead is all a tile has to say in its top border, before the border's width
// decides how much of it is said (fit):
//
//	╭─ ● System  sys.overview  prod ──────── memory pressure ─╮
type tileHead struct {
	// grade is the dot in front: the grade of the whole answer, the lines the tile
	// has no room for included. None for an answer that grades nothing, which is
	// not the same as one that is fine.
	grade grade
	// title is what a person calls it (plugin.Capability.Title), "" for a
	// capability that states none, whose id is its name.
	title, id, profile string
	// about is what the tile's entry asks about, `repo acme/billing`, "" for one that
	// states nothing: two tiles of one capability about two repositories are the same
	// panel twice without it, as two against two clusters are without their profile.
	about string
	// path is about without the name of its input, where that is a path (askedOf).
	path string
	// notes are what may be said on the right, the fullest first and "" where there
	// is no other form, and least is what is said once the title has gone and the
	// room is still short.
	notes [3]string
	least string
	// verdict says the notes are words for the grade. Otherwise they are the state
	// of the tile, which keeps its place: when its answer was current, and how many
	// calls wait.
	verdict bool
}

// head is what the tile has to say in its top border. The right-hand side is one
// thing, in this order: when the answer it is drawn from was current, how many
// calls say they are waiting, and from a warning up the word for how it is, which
// is what carries the grade where colour does not and on the selected tile, whose
// border is the selection's.
//
// The word is the answer's own: those of its `status` line, "memory pressure",
// where they are about the worst thing in it, and otherwise the verdict of its
// worst fact, "failed" or "soon". Never "bad", which is rta's name for a grade and
// nothing any tool says.
func (t tile) head(now time.Time) tileHead {
	r := t.reading()
	h := tileHead{grade: r.grade, title: oneLine(textclean.Terminal(t.cap.Title)), id: t.cap.ID, profile: textclean.Terminal(t.profile)}
	h.about, h.path = askedOf(t.cap, t.values)
	switch n := waitingCalls(t.view); {
	case t.kept != nil:
		h.notes, h.least = t.kept.says(now)
	case n > 0:
		h.least = fmt.Sprintf("● %d waiting", n)
		h.notes[0] = h.least
	case r.grade >= gradeWarn:
		h.verdict, h.least = true, r.worst().word
		h.notes = [3]string{r.summary, h.least}
	}
	if t.kept == nil && !t.recalledFrom.IsZero() {
		h.recalled("as of " + format.ClockAt(t.recalledFrom, now))
	}
	return h
}

// recalled says when an answer was given that an earlier run of the TUI kept, beside what
// else the head says and only with the room for both. Such an answer is as current as one
// of this run at the same age, so it is drawn like it; but nobody saw it arrive, and what
// was upgraded since from a shell is still on it.
func (h *tileHead) recalled(when string) {
	if h.least == "" {
		h.least = strings.TrimPrefix(when, "as of ")
		h.notes = [3]string{when, h.least}
		return
	}
	h.notes = [3]string{cmp.Or(h.notes[0], h.notes[1]) + " · " + when, h.notes[0], h.notes[1]}
}

const (
	// profileEnd is the fewest cells of a profile that are still worth a word on the
	// right: what is left of `production` in them says which environment it is.
	profileEnd = 8
	// profileLetter is the fewest that say anything of it, its first letter and an
	// ellipsis.
	profileLetter = 2
	// aboutEnd is the most cells that what a tile is about has kept for it, over the
	// words on the right and the title: a list of namespaces is as long as it is, and
	// what is past them has the room that nothing else takes.
	aboutEnd = 20
)

// fit is the head as a border width cells wide has room for it. What it says goes
// in this order: the longer words on the right, the title, the time in them, and
// the end of the profile.
//
// **The id and the profile outlive the title.** They say which plugin this is and
// which environment, and the title is a plugin's own text, which may call its tile
// "Agents": it is drawn beside a whole id and a whole profile or not at all, and
// never cut, since half a name is a different one. The id then loses no cell it
// had when it was all a head said, to the dot and the word no more than to the
// title: a word for the grade gives way to it, and then the dot.
//
// What the tile is about goes before all of these but the title, and before the word for
// the grade as well, which the dot and the colour of the border still say. The state of the
// tile has no other place, and is said as far as it is on a tile about nothing: rows from
// an hour ago look like the rows of now. What the tile is about is cut where it is long, and
// is not said at all in less room than that. A repository is said without the word `repo`
// first, and then from its end, for as long as its last part is whole: the panels of a row
// are a cell apart in width, and one had a title where its neighbour had the word.
func (h tileHead) fit(width int) panelHead {
	if h.about != "" {
		plain := h
		plain.about = ""
		without := plain.fit(width)
		for _, cells := range h.aboutCells() {
			if head, said := h.fitAbout(width, cells); said && (h.verdict || head.Right == without.Right) {
				return head
			}
		}
		return without
	}
	head := panelHead{Title: h.title, ID: h.id, Note: h.profile, Dot: h.grade}
	if h.title == "" {
		head.Title, head.ID = h.id, ""
	}
	say := func(note string) panelHead {
		if head.Right = note; h.verdict && note != "" {
			head.RightGrade = h.grade
		}
		return head
	}
	dot, id, titled, profile := 0, measure.Width(h.id), 0, 0
	if h.grade != gradeNone {
		dot = 2
	}
	if h.title != "" {
		titled = measure.Width(h.title) + 2
	}
	if h.profile != "" {
		profile = measure.Width(h.profile) + 2
	}
	named := dot + id + profile
	last := ""
	for _, note := range h.notes {
		if note == "" {
			continue
		}
		if room, ok := nameRoom(width, note); ok && room >= titled+named {
			return say(note)
		}
		last = note
	}
	all, _ := nameRoom(width, "")
	if last == "" && all >= titled+named {
		return say("")
	}

	// From here on the id is the head's name, as it is for a capability that states
	// no title.
	head.Title, head.ID = h.id, ""
	if room, ok := nameRoom(width, last); ok && room >= named {
		return say(last)
	}
	if room, ok := nameRoom(width, h.least); ok && room >= dot+id+min(profile, profileEnd+2) {
		return say(h.least)
	}
	if _, ok := nameRoom(width, last); ok && last != "" && !h.verdict {
		// The state of the tile had its place in a border this narrow, over the end
		// of the id: in fewer cells it leaves the id more of them.
		room, _ := nameRoom(width, h.least)
		head.Dot = gradeNone
		if room <= id {
			head.Note = ""
		}
		return say(h.least)
	}
	if h.title != "" && all >= titled+named {
		// Only the words were too long, and with none of them there is room again.
		head.Title, head.ID = h.title, h.id
		return say("")
	}
	if all < dot+id {
		head.Dot, dot = gradeNone, 0
	}
	if all < dot+id+min(profile, profileLetter+2) {
		head.Note = "" // the ellipsis it is down to would be read as the end of the id
	}
	return say("")
}

// fitAbout is fit for a head that has room for about cells at least of what the tile is
// about, and false for one that has not.
func (h tileHead) fitAbout(width, about int) (panelHead, bool) {
	id := measure.Width(h.id) + 2 + about
	if h.grade != gradeNone {
		id += 2
	}
	if h.profile != "" {
		id += measure.Width(h.profile) + 2
	}
	head := panelHead{Title: h.title, ID: h.id, Note: h.profile, Dot: h.grade}
	says := func(note string, cells int) bool {
		room, drawn := nameRoom(width, note)
		if !drawn || room < cells {
			return false
		}
		head.About = h.aboutIn(room - cells + about)
		if head.Right = note; h.verdict && note != "" {
			head.RightGrade = h.grade
		}
		return true
	}
	if h.title != "" {
		titled := id + measure.Width(h.title) + 2
		for _, note := range h.notes {
			if note != "" && says(note, titled) {
				return head, true
			}
		}
		if h.least == "" && says("", titled) {
			return head, true
		}
	}
	head.Title, head.ID = h.id, ""
	for _, note := range append(h.notes[:], h.least) {
		if note != "" && says(note, id) {
			return head, true
		}
	}
	return head, (h.least == "" || h.verdict) && says("", id)
}

// aboutCells is the fewest cells that what the tile is about is said in: all of it where
// it is short, and where there is no room for that the last part of a path, which a long
// one has from the start.
func (h tileHead) aboutCells() []int {
	about := cmp.Or(h.path, h.about)
	cells := measure.Width(about)
	at := strings.LastIndex(strings.TrimRight(about, "/"), "/")
	if at < 0 {
		return []int{min(cells, aboutEnd)}
	}
	last := min(1+measure.Width(about[at:]), aboutEnd)
	if cells > aboutEnd {
		return []int{last}
	}
	return []int{cells, last}
}

// aboutIn is what the tile is about in room cells: whole, or without the name of its
// input, or the end of that.
func (h tileHead) aboutIn(room int) string {
	if h.path == "" || measure.Width(h.about) <= room {
		return aboutIn(h.about, room)
	}
	return aboutIn(h.path, room)
}

// aboutIn is about in room cells. One that names something by its path, a repository or a
// directory, loses its beginning: `acme/billing` and `acme/billing-web` begin alike, and so
// do all the repositories of one person.
func aboutIn(about string, room int) string {
	over := measure.Width(about) - room
	if over <= 0 || !strings.Contains(about, "/") {
		return about
	}
	return "…" + strings.TrimLeft(measure.TruncateLeft(about, over+1, ""), " ")
}
