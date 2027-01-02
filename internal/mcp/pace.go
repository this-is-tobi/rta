package mcp

import (
	"context"
	"sync"
	"time"

	"github.com/this-is-tobi/rta/internal/agentlog"
)

// pacer is what keeps a caller whose calls all succeed from writing the
// record's history away.
//
// The refusal backoff (backoff) stops a loop on a tool that refuses it, and
// a call that succeeds is a row too: a scripted client calling a free read as
// fast as the transport carried it wrote some 1,800 rows a second, and the 64
// MB the record keeps was gone in about two minutes — everything an operator
// could have looked back on replaced by the loop's own rows, with retired
// anchors left to say that it had happened. A refusal's count-and-double does
// not fit here, because a session of honest calls is long and a count that
// forgets only after a quiet minute would slow it for good.
//
// So a token bucket: every caller holds up to burst calls in hand, regained at
// rate a second, and a call finding the bucket empty waits for the token it
// owes. An agent working a task, whose calls come seconds apart because a
// model sits between them, never meets it, and neither does a script that
// stays under the rate; a loop is held to the rate, which turns minutes of
// churn into hours.
//
// **A call costs what its row takes of the record**, a token for each KiB begun
// (rowCost). A token for a call made sixteen of an ordinary row and of the
// largest, whose arguments the caller chooses, cost the same, and a loop of
// those was sixteen times as far in the record as the rate meant. An ordinary
// row is less than one KiB, and a call that has one costs the one it did. What a
// row holds more once the call has run, the words of an error, is taken then and
// is the next call's to wait out (owe).
//
// **The wait comes before the call runs, and at most queue calls of one caller
// wait at once.** A wait after the row was written held the reply and nothing
// else: a client that sends its calls without reading the replies has every
// one of them running, and writing its row, at once (the server runs each in
// a goroutine of its own), so the rate held a sequential loop and let a
// pipelined one through at whatever the record's lock allowed, some 130 rows a
// second. Waiting first holds both. The calls past queue wait for a place
// before they take a token, which is what keeps a flood from owing more than
// queue/rate seconds and then being let through all together: the debt is
// real, repaid at the rate, and bounded by how many may be in it. How many
// wait for a place, with what they were sent, is bounded as they arrive
// (underway). A call that is given up on while it waits (its client went away,
// the server is stopping) has not run and is not a row of its own beyond the refusal that says so,
// so it has back what it took: kept, the tokens of calls that ran out of time were the debt of the
// ones sent after them, and a client that gives each call a minute and tries again had none run.
//
// Keyed as refusals are: the credential over HTTP, the server's own session
// over stdio.
type pacer struct {
	burst float64
	rate  float64
	queue int
	now   func() time.Time
	after func(time.Duration) <-chan time.Time

	mu      sync.Mutex
	buckets map[string]*bucket
}

type bucket struct {
	tokens float64
	at     time.Time
	// waiting holds a place for each call of this caller that is waiting out
	// what it owes.
	waiting chan struct{}
}

const (
	// openBurst and openRate are what the calls that need no grant are held
	// to: 600 in hand, 5 a second after. Read-heavy sessions the catalogue
	// supports — a tree walked, a log paged through, a cluster listed
	// namespace by namespace — are tens to a few hundred calls a minute.
	openBurst = 600
	openRate  = 5
	// openQueue is how many calls of one caller may wait at once: the longest
	// a call waits is openQueue/openRate, three seconds and a fifth, where each
	// has a row of an ordinary size, and not a minute where each has the largest.
	openQueue = 16
)

// rowCost is the tokens that a call with the row e costs.
func rowCost(e agentlog.Entry) int {
	const token = 1 << 10
	return (agentlog.Size(e) + token - 1) / token
}

func newPacer(burst int, rate float64, queue int) *pacer {
	return &pacer{burst: float64(burst), rate: rate, queue: queue, now: time.Now, after: time.After, buckets: map[string]*bucket{}}
}

// bucketFor is the caller's bucket, a full one for a caller not seen, or nil
// when too many callers are remembered to remember another: one that cannot be
// told apart from the rest is not held up for them.
func (p *pacer) bucketFor(key string) *bucket {
	p.mu.Lock()
	defer p.mu.Unlock()
	b := p.buckets[key]
	if b != nil {
		return b
	}
	now := p.now()
	if len(p.buckets) >= maxKeys {
		p.prune(now)
	}
	if len(p.buckets) >= maxKeys {
		return nil
	}
	b = &bucket{tokens: p.burst, at: now, waiting: make(chan struct{}, p.queue)}
	p.buckets[key] = b
	return b
}

// take takes tokens from b and returns how long the call that took them is to
// wait: nothing while the bucket has them, and the time the debt takes to repay
// at rate once it does not.
func (p *pacer) take(b *bucket, tokens int) time.Duration {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.now()
	b.tokens += now.Sub(b.at).Seconds() * p.rate
	if b.tokens > p.burst {
		b.tokens = p.burst
	}
	b.at = now
	b.tokens -= float64(tokens)
	if b.tokens >= 0 {
		return 0
	}
	return time.Duration(-b.tokens / p.rate * float64(time.Second))
}

// giveBack returns to b the tokens of a call that was given up on before it ran. What is more than
// burst by then is cut with the next call (take).
func (p *pacer) giveBack(b *bucket, tokens int) {
	p.mu.Lock()
	defer p.mu.Unlock()
	b.tokens += float64(tokens)
}

// prune drops the callers whose bucket has refilled: a caller idle long
// enough to be full is a caller the next call finds the same way a new one
// would be found.
func (p *pacer) prune(now time.Time) {
	for key, b := range p.buckets {
		if len(b.waiting) == 0 && b.tokens+now.Sub(b.at).Seconds()*p.rate >= p.burst {
			delete(p.buckets, key)
		}
	}
}

// owe takes tokens of key for a call that has run, and holds up nobody for them:
// they are the debt of whatever it calls next.
func (p *pacer) owe(key string, tokens int) {
	if p == nil || tokens <= 0 {
		return
	}
	if b := p.bucketFor(key); b != nil {
		p.take(b, tokens)
	}
}

// wait takes tokens for key and waits out what it owes, and says why not when
// the caller goes away first. held says that it waited at all, for whoever decided
// something before that can be undone meanwhile.
func (p *pacer) wait(ctx context.Context, key string, tokens int) (held bool, err error) {
	if p == nil {
		return false, nil
	}
	b := p.bucketFor(key)
	if b == nil {
		return false, nil
	}
	select {
	case b.waiting <- struct{}{}:
	default:
		held = true
		select {
		case b.waiting <- struct{}{}:
		case <-ctx.Done():
			return held, ctx.Err()
		}
	}
	defer func() { <-b.waiting }()
	d := p.take(b, tokens)
	if d <= 0 {
		return held, nil
	}
	select {
	case <-ctx.Done():
		p.giveBack(b, tokens)
		return true, ctx.Err()
	case <-p.after(d):
		return true, nil
	}
}
