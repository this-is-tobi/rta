package tui

import (
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
)

// When the answer on a page is from.

// freshFor is how long an answer says nothing of its age.
//
// A minute, since under one the grammar of ages counts seconds, a figure that would be
// another at every look at a page the person has just asked for; and since from there on
// it is the age and not the asking that decides whether what is on the screen still
// holds.
const freshFor = time.Minute

// ageSaid is how old the answer is, once it is not fresh. A page that is read once looks
// the same a second after it came and at the end of the afternoon, and what was running
// then is read as what is running.
func (m Model) ageSaid(now time.Time) []string {
	if at := m.result.at; !at.IsZero() && now.Sub(at) >= freshFor {
		return []string{format.RelativeAt(at, now)}
	}
	return nil
}
