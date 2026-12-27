package usage

import (
	"cmp"
	"time"

	"github.com/this-is-tobi/rta/internal/inorder"
)

// Causes is how much of what calls spent went on two things a person can do something
// about: what their conversations started with, and what a pause had them send again. They
// are tokens Counts holds already, and none is in both.
//
// **Each is the least it can be.** A person who acts on a figure must find the saving there,
// so what a transcript does not say for sure is left out of both.
type Causes struct {
	// Carried is what the calls read from the cache of the first prompt of their
	// conversation (conversation.called).
	Carried int64
	// Resent is what they wrote to the cache for the second time, after a pause it did not
	// live through (claudeCache.sentAgain).
	Resent int64
	// FirstSent is what no cache held yet of the first prompts sent by these calls, First all
	// the tokens of those, and Starts how many there are: a conversation has one.
	FirstSent int64
	First     int64
	Starts    int64
}

// numbers is c's figures in the order the tally keeps them: the one most rows have alone
// first, since a row is cut at its last.
func (c *Causes) numbers() [5]*int64 {
	return [...]*int64{&c.Carried, &c.Resent, &c.FirstSent, &c.First, &c.Starts}
}

func (c *Causes) add(o Causes) {
	for i, n := range o.numbers() {
		*c.numbers()[i] += *n
	}
}

// conversation is what the cursor of a transcript remembers of what its conversation started
// with.
//
// **The first prompt is all a model was sent on the transcript's first call**: the
// instructions, the tools and the memory, which weigh the same whatever is asked, and what
// was asked first, which no CLI counts apart from them. Every later call sends it again.
//
// It is known only of a transcript this rta read from its first line. One an older rta began
// to read has calls nobody looked at, and the next one's prompt is a conversation by then.
type conversation struct {
	// New says the transcript was read from its first line and has had no call yet.
	New bool `json:"new,omitempty"`
	// First is the tokens of the first prompt, less what is known to be gone of it (called).
	First int64 `json:"first,omitempty"`
}

// readFrom says where in the transcript a reading starts: at its first line, the conversation
// is known from its start.
func (v *conversation) readFrom(offset int64) { v.New = v.New || offset == 0 }

// called is what a call whose prompt was that many tokens, read of them from the cache, owes
// to what the conversation started with.
//
// A call carries the first prompt as far as it read it from the cache, where it stands before
// all that was said since: what it read past that is the conversation's, and what it did not
// read it paid for as something else. A prompt smaller than the first one has lost some of it,
// as a conversation compacted after a long first request has, and the calls after carry what
// can be left.
func (v *conversation) called(prompt, read int64) Causes {
	if prompt <= 0 {
		return Causes{}
	}
	if !v.New {
		v.First = min(v.First, prompt)
		return Causes{Carried: min(v.First, read)}
	}
	v.New, v.First = false, prompt
	read = min(read, prompt)
	return Causes{Carried: read, FirstSent: prompt - read, First: prompt, Starts: 1}
}

// claudeCache is what a transcript's last call left in the provider's cache, and for how long.
//
// **Only Claude Code's transcripts say how long.** Its writes are counted by the time they are
// kept for; Codex and Copilot count a write alone, and how long their providers keep one is
// theirs to change, so nothing is said of a pause in those.
type claudeCache struct {
	At    int64  `json:"at,omitempty"`
	Held  int64  `json:"held,omitempty"`
	Life  int64  `json:"life,omitempty"`
	Model string `json:"model,omitempty"`
}

// sentAgain is how much of what c wrote to the cache the call before it, l, had left there and
// a pause had dropped, and has l be c's call from here on. first is the conversation's first
// prompt. All of these hold, or it is none:
//
//   - The call came later than the cache lives after its last use, which is known. What a
//     call reads is kept for as long again as it was written for, so one that read something
//     can leave a longer life behind than its own write has.
//   - The model is the same. Each has a cache of its own, and the next model would have had
//     the conversation sent again without a pause.
//   - No less is in the cache after the call than was before it. A conversation holds less
//     once it is compacted, and what is written then is its summary.
//
// It is what was in the cache and was not read from it, so never the new part of the prompt.
// The first prompt is left out of it: a conversation compacted before the pause, or a new one
// after it, sends that again too, and it is no saving.
//
// A conversation whose beginning changed has its cache written again as well. Without a pause
// that is nothing a shorter break would have saved, and it is not counted.
func (l *claudeCache) sentAgain(at time.Time, model string, c Counts, first int64) int64 {
	was := *l
	*l = claudeCache{At: at.Unix(), Held: c.Read + c.Write5m + c.Write1h, Model: model}
	switch {
	case c.Write1h > 0:
		l.Life = int64(time.Hour / time.Second)
	case c.Write5m > 0:
		l.Life = int64(5 * time.Minute / time.Second)
	}
	if model != was.Model {
		return 0
	}
	if c.Read > 0 {
		l.Life = max(l.Life, was.Life)
	}
	if was.Life == 0 || l.At-was.At <= was.Life || l.Held < was.Held {
		return 0
	}
	return max(0, was.Held-max(c.Read, first))
}

// FirstPrompts is what the first prompts in c cost, in dollars: what was read of them at the
// cached rate, and the once they were sent.
func (r Rates) FirstPrompts(c Counts) float64 {
	return float64(c.Causes.Carried)*r.Read/1e6 + r.atLeast(c, c.Causes.FirstSent)
}

// Resent is what sending conversations again after a pause cost of c, in dollars. All of it
// was written to the cache (claudeCache.sentAgain).
func (r Rates) Resent(c Counts) float64 {
	return r.atLeast(Counts{Write5m: c.Write5m, Write1h: c.Write1h}, c.Causes.Resent)
}

// atLeast is the least that n of the tokens c's calls sent can have cost, in dollars. A row
// holds the calls of an hour, and says what they sent at each rate and not which call did.
func (r Rates) atLeast(c Counts, n int64) float64 {
	type sent struct {
		tokens int64
		rate   float64
	}
	cheapest := []sent{{c.Input, r.Input}, {c.Write5m, r.Write5m}, {c.Write1h, r.Write1h}}
	inorder.By(cheapest, func(a, b sent) int { return cmp.Compare(a.rate, b.rate) })
	var usd float64
	for _, s := range cheapest {
		part := min(n, s.tokens)
		usd += float64(part) * s.rate / 1e6
		n -= part
	}
	return usd
}
