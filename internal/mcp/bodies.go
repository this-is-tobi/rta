package mcp

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/this-is-tobi/rta/pkg/format"
)

// What one request on the MCP listener may hold, beside the maxRequestBody of its bytes.
//
// **Its values are counted, and not its bytes alone**: an empty list is two bytes, and takes
// some two hundred once it is read, so a request of maxRequestBody that held nothing else
// took more memory than a pod is given. A text is one value whatever is in it, so a file
// handed over as one is bounded by its bytes.
const (
	// maxValues is the values of one request, each name in an object being one.
	maxValues = 100_000
	// maxOpening and maxOpeningValues are for a request that names no session, as it is there
	// to open one: what it says of its client is kept until the session ends.
	maxOpening       = 64 << 10
	maxOpeningValues = 2_000
)

// The memory the requests under way may take together, which one credential has at most half
// of: it has no more than it leaves for the others.
//
// Requests are held from their first byte to their answer, and a credential may have
// maxServedEach of them. What a request takes is not known before it is read, so it is
// reckoned: a byte as byteCosts, since a text is held that often while its call is made, and
// a value as valueCosts on top. A request at both of its limits fits in that half, and
// maxHeld is a quarter of what the chart gives a pod, as what strangers hold is another.
const (
	maxHeld    = 64 << 20
	byteCosts  = 3
	valueCosts = 200
)

const (
	// bodyPart is how much of a body is read before it is counted.
	bodyPart = 16 << 10
	// keptAtMost is the size of a request that a session may hold on to (letGo).
	keptAtMost = 4 << 10
)

// bodyLimit is the memory reckoned for the requests under way, by their credential.
type bodyLimit struct {
	mu   sync.Mutex
	held map[string]int
}

func newBodyLimit() *bodyLimit { return &bodyLimit{held: map[string]int{}} }

// read has next called with a request once the whole of it is there, within the limits above.
//
// **Before the request has a place** (connLimit.serve), and before a session is counted for
// it (limitSessions): a client that sends slowly, or not at all, holds none that another
// waits for. What it does hold is the memory of what it sent, which is charged as it comes
// and given back with the answer. Nothing is waited for: a request past a limit is refused,
// and its client told what to do.
//
// It runs inside the bearer check, which is what puts the credential on the request.
func (l *bodyLimit) read(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodPost {
			next.ServeHTTP(w, req)
			return
		}
		useConn(req.Context(), credentialOf(req))
		b := &heldBody{limit: l, who: credentialOf(req), what: "a request", bytes: maxRequestBody, values: maxValues}
		if req.Header.Get("Mcp-Session-Id") == "" {
			b.what, b.bytes, b.values = "a request that names no session", maxOpening, maxOpeningValues
		}
		defer b.giveBack()
		if status, why := b.fill(req); status != 0 {
			b.giveBack()
			// The rest is read and dropped: a client that is still sending when it is answered
			// is told that the connection broke, and not why.
			_, _ = io.Copy(io.Discard, req.Body)
			if status >= http.StatusTooManyRequests {
				w.Header().Set("Retry-After", "1")
			}
			http.Error(w, why, status)
			return
		}
		req.Body = b
		b.weight().toldIn(req.Header)
		next.ServeHTTP(w, req)
	})
}

// letGo is next, and has the session let go of a request that was not small once that is
// answered.
//
// **The SDK's session holds on to the last requests it read until others come**, since what
// takes one off its queue leaves it in the memory of that. So a client that went quiet after
// a large call kept the whole of it for as long as its session, when what was charged for it
// had been given back. Pings take its place, and their answers go to nobody: two for each
// message, as the queue has grown to hold up to twice what came at once, and a cancellation is
// held for one request more than the rest.
//
// Their id is one that no client can know. A session refuses an id that is under way, so a
// call with the same one kept the pings out for as long as it took.
func letGo(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		b, ok := req.Body.(*heldBody)
		next.ServeHTTP(w, req)
		if !ok || b.size <= keptAtMost || req.Header.Get("Mcp-Session-Id") == "" {
			return
		}
		ctx, stop := context.WithTimeout(context.WithoutCancel(req.Context()), time.Second)
		defer stop()
		ping := `{"jsonrpc":"2.0","id":"rta-` + rand.Text() + `","method":"ping"}`
		for range 2 * b.messages() {
			pinged := req.Clone(ctx)
			pinged.Body, pinged.ContentLength = io.NopCloser(strings.NewReader(ping)), int64(len(ping))
			next.ServeHTTP(unheard{}, pinged)
		}
	})
}

// unheard is where an answer goes that nobody waits for.
type unheard struct{}

func (unheard) Header() http.Header         { return http.Header{} }
func (unheard) Write(p []byte) (int, error) { return len(p), nil }
func (unheard) WriteHeader(int)             {}

// heldBody is the body of one request, and what is held for it. Each part is let go once it is
// read from here, so the text is not held twice.
type heldBody struct {
	limit  *bodyLimit
	who    string
	what   string // what its request is, for a client that is told of a limit
	bytes  int64  // the most it may be
	values int

	parts   net.Buffers
	size    int64
	count   valueCount
	charged int
}

func (b *heldBody) Read(p []byte) (int, error) { return b.parts.Read(p) }

func (b *heldBody) Close() error { return nil }

// messages is how many the request has, which is one but for a batch.
func (b *heldBody) messages() int { return max(1, b.count.listed) }

// weight is what a message of the request is held with. Which one of a batch a call was is not
// known where that is asked, so each is taken for the largest of them.
func (b *heldBody) weight() load {
	if b.count.list {
		return b.count.largest
	}
	return load{bytes: int(b.size), values: b.count.n}
}

// fill reads the body of req, or says with which status it is refused and why.
func (b *heldBody) fill(req *http.Request) (status int, why string) {
	// Less than nothing where the length is not said, and then the body says where it ends.
	left := req.ContentLength
	for left != 0 {
		part := make([]byte, bodyPart)
		if 0 < left && left < bodyPart {
			part = part[:left:left]
		}
		// Charged before it has come, since its memory is taken by then.
		if status, why = b.charge(byteCosts * len(part)); status != 0 {
			return status, why
		}
		n, err := readPart(part, req.Body)
		b.parts, b.size = append(b.parts, part[:n]), b.size+int64(n)
		if b.size > b.bytes {
			return http.StatusRequestEntityTooLarge, fmt.Sprintf("%s is %s at most, and this one is longer: send less at once",
				b.what, format.Bytes(b.bytes))
		}
		more := b.count.add(part[:n])
		if b.count.n > b.values {
			return http.StatusRequestEntityTooLarge, fmt.Sprintf("%s holds %d JSON values at most, and this one has more: "+
				"send less at once, or the data as one text", b.what, b.values)
		}
		if status, why = b.charge(valueCosts * more); status != 0 {
			return status, why
		}
		switch {
		case left < 0 && errors.Is(err, io.EOF):
			return 0, ""
		case err != nil:
			return http.StatusBadRequest, "the request ended before all of it had come: send it again"
		case left > 0:
			left -= int64(n)
		}
	}
	return 0, ""
}

// readPart reads from r until part is full or r ends, and says how it ended where it did.
func readPart(part []byte, r io.Reader) (n int, err error) {
	for n < len(part) && err == nil {
		var more int
		more, err = r.Read(part[n:])
		n += more
	}
	if n == len(part) {
		err = nil
	}
	return n, err
}

// charge adds cost to what the requests of the credential take, or says with which status
// that is refused and why.
func (b *heldBody) charge(cost int) (status int, why string) {
	l := b.limit
	l.mu.Lock()
	defer l.mu.Unlock()
	mine, left := l.held[b.who]+cost, maxHeld-cost
	for _, n := range l.held {
		left -= n
	}
	switch {
	case mine <= left:
		l.held[b.who] = mine
		b.charged += cost
		return 0, ""
	case mine == cost+b.charged:
		// It is the only one of its credential, so there is nothing that one could wait for.
		return http.StatusServiceUnavailable, "the requests of others take the memory this one needs: try again, or send less at once"
	}
	return http.StatusTooManyRequests, "the requests this credential has under way take as much memory as they may beside those of " +
		"others: wait for one to be answered, or send less at once"
}

// giveBack is the end of what is held, which a request that is refused comes to first.
func (b *heldBody) giveBack() {
	b.parts = nil
	l := b.limit
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.held[b.who] -= b.charged; l.held[b.who] == 0 {
		delete(l.held, b.who)
	}
	b.charged = 0
}

// valueCount counts the values of a JSON text as its parts come, each name in an object as
// one. What is no JSON is counted as something, and refused by whoever reads it.
type valueCount struct {
	n int
	// listed is how many values the list has that the text begins with, where it is one. A
	// batch of messages is, and depth is how many lists and objects are open.
	listed, depth int
	list          bool
	// largest is the most bytes and the most values that one of them has, since is where the
	// last one began, and bytes is how many were counted.
	largest, since load
	bytes          int
	// inText is inside a string, escaped after a backslash there, and inWord inside a number,
	// a true, a false or a null.
	inText, escaped, inWord bool
}

// add counts the values that begin in part, and returns how many did.
func (c *valueCount) add(part []byte) (more int) {
	before := c.n
	for at, b := range part {
		switch {
		case c.escaped:
			c.escaped = false
		case c.inText:
			c.escaped, c.inText = b == '\\', b != '"'
		case b == '"':
			c.begin()
			c.inText, c.inWord = true, false
		case b == '{', b == '[':
			c.begin()
			c.list = c.list || c.n == 1 && b == '['
			c.depth++
			c.inWord = false
		case b == '}', b == ']':
			c.depth--
			c.inWord = false
			if c.depth == 0 {
				c.ended(c.bytes + at)
			}
		case b == ',':
			c.inWord = false
			if c.depth == 1 {
				c.ended(c.bytes + at)
			}
		case b == ':', b == ' ', b == '\t', b == '\r', b == '\n':
			c.inWord = false
		case !c.inWord:
			c.begin()
			c.inWord = true
		}
	}
	c.bytes += len(part)
	return c.n - before
}

// ended is the end of a value of the list, at so many bytes of the text.
func (c *valueCount) ended(at int) {
	c.largest.bytes = max(c.largest.bytes, at-c.since.bytes)
	c.largest.values = max(c.largest.values, c.n-c.since.values)
	c.since = load{bytes: at, values: c.n}
}

func (c *valueCount) begin() {
	c.n++
	if c.list && c.depth == 1 {
		c.listed++
	}
}
