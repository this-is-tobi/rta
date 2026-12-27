package agent

import (
	"github.com/this-is-tobi/rta/internal/usage"
)

// causeCut is the cut by what had the tokens sent, where that is something a person can do
// something about: what the conversations started with, and a pause that had one sent again.
// The rest of what the calls it is known for cost is a part as well, so that this cut comes to
// the whole as the others do.
//
// What a conversation started with is told apart by whose it was. A session's is the
// instructions, the tools and the memory of its CLI, an agent's its own, and each has its size
// in its name: that is what a person makes shorter, and the share what it saves.
type causeCut struct {
	splitCut
	started map[string]usage.Causes
}

// The words of the parts that are no caller's.
const (
	causePause = "pause"
	causeElse  = "else"
)

func newCauseCut() *causeCut {
	return &causeCut{started: map[string]usage.Causes{}, splitCut: splitCut{parts: []splitPart{
		{word: usage.CallerSession, name: "first prompt of a session"},
		{word: usage.CallerSubagent, name: "first prompt of a subagent"},
		{word: causePause, name: "sent again after a pause"},
		{word: causeElse, name: "everything else"},
	}}}
}

// addRow counts what r cost, usd at rates, under what caused it. A row with no cause at all
// is of calls none was looked for, which an older rta counted or whose CLI does not say: a
// conversation known from its start has every call of it carry its first prompt. One that is
// neither a session's nor an agent's has a first prompt nobody can be told to look at.
func (c *causeCut) addRow(r usage.Row, usd float64, rates usage.Rates) {
	if r.Causes == (usage.Causes{}) || r.Caller != usage.CallerSession && r.Caller != usage.CallerSubagent {
		c.add("", 0, r.Tokens(), usd)
		return
	}
	start, again := rates.FirstPrompts(r.Counts), rates.Resent(r.Counts)
	carried := r.Causes.Carried + r.Causes.FirstSent
	c.add(r.Caller, 0, carried, start)
	c.add(causePause, 0, r.Causes.Resent, again)
	c.add(causeElse, 0, r.Tokens()-carried-r.Causes.Resent, max(0, usd-start-again))
	sum := c.started[r.Caller]
	sum.First += r.Causes.First
	sum.Starts += r.Causes.Starts
	c.started[r.Caller] = sum
}

// known is the parts something was spent on, none when no cause is known. A first prompt has
// the size it had on average, which the rows hold exactly; they add up the conversations an
// hour started, so what lies in the middle of them is not known.
func (c *causeCut) known() []splitPart {
	parts := c.splitCut.known()
	for i := range parts {
		if s := c.started[parts[i].word]; s.Starts > 0 {
			parts[i].name += ", " + tokens(s.First/s.Starts)
		}
	}
	return parts
}
