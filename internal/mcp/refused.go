package mcp

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/inorder"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// refusedRows writes the rows of refused calls, each after the time that the backoff has it
// wait and after the one before it of the same caller.
//
// **The wait comes before the row, and one at a time.** It came after, and held the answer and
// nothing else: a client that sends its calls without reading the answers has all of them
// refused at once, and each wrote its row before its wait began. Rows are what retention
// counts, so the calls of a few seconds replaced what the record had kept for weeks.
//
// Four of one caller wait at once. Of the ones past that, which are answered without a wait,
// one waits in the line for all: its row says how many there were, and of what (theRest). So a
// caller adds no more rows than the backoff lets through, whatever it sends, and no refusal is
// left out of the record: a row that is its own names it, or a row counts it.
//
// **A client that goes away ends no wait**, or sending a call and cancelling it would write a
// row each time. The end of the server does, and there the rows are written at once: there are
// five at most for a caller.
//
// The row of a denial, or of a call refused after its approval, waits for nothing, and there is
// one for each answer a person gave (answered).
type refusedRows struct {
	slow  *backoff
	write func(agentlog.Entry)
	// stop ends with the server, nil where nothing says so.
	stop <-chan struct{}
	// one is whether the server has one client, so that it ends with the client's session.
	one bool
	// tools is every tool there is, as its rows name it, and whether it is one that is offered
	// and needs a grant.
	tools map[string]bool
	now   func() time.Time
	after func(time.Duration) <-chan time.Time

	mu    sync.Mutex
	lines map[string]*refusedLine
	// denied is the questions that were denied last, each with its row written.
	denied []string
}

// rowPlace is when the row of a refused call is written.
type rowPlace int

const (
	// rowInTurn is after the ones before it, by itself where there is a place left.
	rowInTurn rowPlace = iota
	// rowCounted is in turn too, and never by itself where others wait to be counted: for a
	// refusal that says nothing which another row does not, as one for how many there are.
	rowCounted
	// rowAtOnce waits for nothing.
	rowAtOnce
)

// refusedLine is the refused calls of one caller that wait for their row to be written.
type refusedLine struct {
	waiting int
	// ends is when the last of them has its turn.
	ends time.Time
	// rest is what the one that waits for the calls past the line is to say of them, and nil
	// where there is none.
	rest *theRest
}

// refusedQueue is how many refused calls of one caller wait for a row of their own. With the
// one that counts the others, and refusalMax, the longest wait is 25 seconds, which is well
// inside the time a client gives a call.
const refusedQueue = 4

// refusedGather is how long a row that counts others waits for them where the backoff asks for
// no wait: they come together, and the first of them would be written without the others.
const refusedGather = refusalStep

// newRefusedRows is the refusedRows of a server that offers some of all capabilities. A call of
// one of the others is refused as an unknown tool, and its row names it by the name it was called
// by, for want of an ID (recordUnknownTools). The person reads which one it was there, and none is
// a gated call: no grant lets it run, and there are enough of them to take every place of the
// ones that a grant does.
func newRefusedRows(opts Options, offered, all []plugin.Capability) *refusedRows {
	r := &refusedRows{
		slow: opts.refusals, one: !opts.Remote, now: time.Now, after: time.After,
		write: func(e agentlog.Entry) { record(opts.logf, e) },
		lines: map[string]*refusedLine{}, tools: map[string]bool{},
	}
	for _, c := range all {
		r.tools[plugin.ToolName(c.ID)] = false
	}
	for _, c := range offered {
		r.tools[c.ID] = grant.Required(c, "")
	}
	if opts.Shutdown != nil {
		r.stop = opts.Shutdown.Done()
	}
	return r
}

// recordRefused is record for a refused call.
func (o Options) recordRefused(ctx context.Context, e agentlog.Entry, at rowPlace) {
	if o.refused == nil || at == rowAtOnce {
		record(o.logf, e)
		return
	}
	o.refused.add(ctx, refusalKey(ctx, o), e, at)
}

// answered is the place of the row of a call that was denied with the question id. Any number
// of identical calls wait on one question, and are refused by one answer: the first has its
// row at once, for the person to read back whatever else the agent is refused, and the others
// are counted.
//
// As many questions are remembered as wait at once, whose calls are all told by the time that
// so many more were asked and answered.
func (r *refusedRows) answered(id string) rowPlace {
	if r == nil {
		return rowAtOnce
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if slices.Contains(r.denied, id) {
		return rowCounted
	}
	r.denied = append(r.denied, id)
	r.denied = r.denied[max(0, len(r.denied)-consent.MaxParked):]
	return rowAtOnce
}

// add writes the row e of a refused call of the caller key, and returns once the call may be
// answered.
func (r *refusedRows) add(ctx context.Context, key string, e agentlog.Entry, at rowPlace) {
	d := r.slow.delay(key)
	if d <= 0 {
		if at != rowCounted {
			r.write(e)
			return
		}
		d = refusedGather
	}
	r.mu.Lock()
	l := r.lines[key]
	if l == nil {
		l = &refusedLine{}
		r.lines[key] = l
	}
	var rest *theRest
	switch {
	case at != rowCounted && l.waiting < refusedQueue:
		l.waiting++
	case l.rest != nil:
		l.rest.count(e)
		r.mu.Unlock()
		return
	default:
		rest = &theRest{tools: r.tools}
		rest.count(e)
		l.rest = rest
	}
	now := r.now()
	if l.ends.Before(now) {
		l.ends = now
	}
	l.ends = l.ends.Add(d)
	turn := l.ends.Sub(now)
	r.mu.Unlock()

	r.wait(ctx, turn)

	r.mu.Lock()
	if rest != nil {
		l.rest, e = nil, rest.entry()
	} else {
		l.waiting--
	}
	if l.waiting == 0 && l.rest == nil {
		delete(r.lines, key)
	}
	r.mu.Unlock()
	r.write(e)
}

// wait returns after d, or once the server ends.
func (r *refusedRows) wait(ctx context.Context, d time.Duration) {
	turn := r.after(d)
	select {
	case <-turn:
		return
	case <-r.stop:
		return
	case <-ctx.Done():
	}
	// Of a call that its client cancelled the cause is that cancel, and of one whose session
	// has ended what ended it.
	if r.one && !errors.Is(context.Cause(ctx), context.Canceled) {
		return
	}
	select {
	case <-turn:
	case <-r.stop:
	}
}

// theRest is the refused calls that one row speaks for.
//
// **The gated calls are named first, and nothing else is while one of them is not.** A person
// reads the record to see what an agent reached for, and the agent chooses what it sends
// together: among enough refusals that mean nothing, the call of a tool it has no grant for
// would be one of the rest. A name that is no tool's is not repeated. It is whatever the agent
// wrote, and would stand in a sentence of rta's.
type theRest struct {
	// tools is refusedRows.tools.
	tools map[string]bool
	calls int
	first agentlog.Entry
	// gated is the calls of the tools that need a grant, and every other that was refused for
	// want of one, by a person or by a lock.
	gated, others kinds
	// mixed is set once two of them were not of one tool.
	mixed bool
}

// kinds is how many calls there were, and how many of each kind: the tool, and the code it was
// refused with. The ones past mostKinds are counted as calls alone.
type kinds struct {
	calls int
	of    map[string]int
}

const mostKinds = 16

// noTool is what the tools that do not exist are called, one kind whatever they were refused
// with: their names are the caller's to make up, and would take the places of the ones that do.
const noTool = "no tool there is"

// manyRefused is the code of a row that counts refused calls.
const manyRefused = "core.mcp.refusals"

func (t *theRest) count(e agentlog.Entry) {
	t.calls++
	if t.calls == 1 {
		t.first = e
	}
	name := t.name(e)
	t.mixed = t.mixed || name != t.name(t.first)
	kind := name + " (" + e.Code + ")"
	switch {
	case name == noTool:
		t.others.add(noTool)
	case t.tools[name] || holdsBack(e.Code):
		t.gated.add(kind)
	default:
		t.others.add(kind)
	}
}

func (t *theRest) name(e agentlog.Entry) string {
	if _, offered := t.tools[e.Cap]; offered {
		return e.Cap
	}
	return noTool
}

// holdsBack is whether code is that of a grant, a person or a lock.
func holdsBack(code string) bool {
	return slices.ContainsFunc([]string{"core.grant.", "core.consent.", "core.lock."}, func(from string) bool {
		return strings.HasPrefix(code, from)
	})
}

func (k *kinds) add(kind string) {
	k.calls++
	if _, known := k.of[kind]; !known && len(k.of) >= mostKinds {
		return
	}
	if k.of == nil {
		k.of = map[string]int{}
	}
	k.of[kind]++
}

// said is how many there were of each kind, the most frequent first, for as many as there are
// places for and room, in bytes. left is the calls of the ones that it does not name.
func (k kinds) said(places, room int) (said []string, left int) {
	left = k.calls
	most := slices.Collect(maps.Keys(k.of))
	inorder.By(most, func(a, b string) int { return cmp.Or(k.of[b]-k.of[a], cmp.Compare(a, b)) })
	for _, kind := range most {
		one := fmt.Sprintf("%d of %s", k.of[kind], kind)
		if room -= len(one) + len(", "); room < 0 || len(said) == places {
			break
		}
		said, left = append(said, one), left-k.of[kind]
	}
	return said, left
}

// entry is the row: of the call itself where there was one, and otherwise how many there were.
func (t *theRest) entry() agentlog.Entry {
	if t.calls == 1 {
		return t.first
	}
	says := format.Count(t.calls, "call", "calls") + " refused, faster than each is written down: "
	// A reason is cut at its end, where nothing would say that there was more, so there is room
	// for how many are not named.
	room := maxReason - len(says) - len(", 1000000 more gated calls, 1000000 of other tools")
	said, left := t.gated.said(mostKinds, room)
	places := mostKinds - len(said)
	room -= len(strings.Join(said, ", "))
	if left > 0 {
		said, places = append(said, format.Count(left, "more gated call", "more gated calls")), 0
	}
	others, left := t.others.said(places, room)
	if left > 0 {
		others = append(others, fmt.Sprintf("%d of other tools", left))
	}
	e := agentlog.Entry{
		Cap: "several tools", Outcome: agentlog.Refused, Auth: agentlog.Blocked, Calls: t.calls,
		Agent: t.first.Agent, Client: t.first.Client, Credential: t.first.Credential, Session: t.first.Session,
		Code: manyRefused, Reason: says + strings.Join(append(said, others...), ", "),
	}
	if !t.mixed {
		e.Cap = t.name(t.first)
	}
	if e.Cap == t.first.Cap {
		e.Tool = t.first.Tool
	}
	return e
}
