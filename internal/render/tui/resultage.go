package tui

import (
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// When the answer on a page is from.

// freshFor is how long an answer says nothing of its age.
//
// A minute, since under one the grammar of ages counts seconds, a figure that would be
// another at every look at a page the person has just asked for; and since from there on
// it is the age and not the asking that decides whether what is on the screen still
// holds.
const freshFor = time.Minute

// ageSaid is how old the answer is, and "" while it is fresh. A page that is read once
// looks the same a second after it came and at the end of the afternoon, and what was
// running then is read as what is running.
func (r resultMsg) ageSaid(now time.Time) string {
	if r.at.IsZero() || now.Sub(r.at) < freshFor {
		return ""
	}
	return format.RelativeAt(r.at, now)
}

// timeSaid is when the answer is from: how old it is, and for a page that refreshes
// itself that it does, or that the last time it could not.
//
// The two words for that are a tile's (missed), and here they warn: a tile whose refresh
// failed has its border and its dot to say so, and the rows of a page look as they did.
func (m Model) timeSaid(now time.Time) []metaPart {
	age := m.result.ageSaid(now)
	if m.result.missed != nil {
		whole, short := missed(m.result.missed.Code)
		if age == "" {
			return []metaPart{warns(whole, short)}
		}
		return []metaPart{warns(whole+", last answer "+age, whole, short)}
	}
	var parts []metaPart
	if m.mode == modeResult && m.current.Live && !m.idle {
		parts = append(parts, quiet("live"))
	}
	if age != "" {
		parts = append(parts, quiet(age))
	}
	return parts
}

// slowFrom is how long a call takes before the page says how long it took.
//
// Two seconds. A call over a network is a second away without anything being wrong, and
// the milliseconds of the others are nobody's concern; from two on it was waited for, and
// whether to press r, or to ask for less, turns on it.
const slowFrom = 2 * time.Second

// tookSaid is how long the call took, and "" for one that nobody waited for.
func (r resultMsg) tookSaid() string {
	if r.elapsed < slowFrom {
		return ""
	}
	return "took " + format.Duration(r.elapsed)
}

// refusalTook is that for the border of a page that has no line to say it: a refusal,
// which is drawn as itself, and which a deadline and a closed door word alike.
func (r resultMsg) refusalTook() string {
	if r.err == nil {
		return ""
	}
	return r.tookSaid()
}

// outlives says the rows on the page stay under msg, a refresh of it that brought none:
// the last answer is still the best there is, and what a person was reading when the
// service went away is what they need to go on with. `r` is the person asking, and is
// answered with the whole of the refusal.
//
// Not when they are another place's. A call that never went out says nothing of whose
// rows they are, and the page does (fromSaid); one that was refused is the answer of
// where it was sent, and the rows from before the switch are none.
func (r resultMsg) outlives(msg resultMsg) bool {
	switch {
	case !msg.live || msg.err == nil:
		return false
	case msg.unfilled:
		return true
	}
	return r.err == nil && r.raw != nil && (msg.from == nil || r.from != nil && r.from.of == msg.from.of)
}

// missRefresh is a refresh of the live page that brought nothing: why goes to the footer
// until one does or a key is pressed, and that the rows are the ones from before goes
// over them for as long as they are.
func (m *Model) missRefresh(why *view.Error) {
	m.refuse(oneLine(why.Message))
	if m.runs != nil {
		m.runs.said = m.flash
	}
	m.result.missed = why
	m.retell()
}
