package frames

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"slices"
	"sync"
	"time"

	"google.golang.org/protobuf/proto"

	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

// GoneError is a connection that ended: the plugin did, or it closed its side.
type GoneError struct{ Err error }

func (e *GoneError) Error() string { return "the connection to it ended: " + e.Err.Error() }
func (e *GoneError) Unwrap() error { return e.Err }

// BrokenError is a plugin that did what no plugin does. The connection is closed
// over it, since nothing after it can be told from what it was.
type BrokenError struct{ What string }

func (e *BrokenError) Error() string { return "it " + e.What }

// TooLargeError is an answer over what its call takes. None of it was kept, and the
// plugin goes on.
type TooLargeError struct{ Size, Most int }

func (e *TooLargeError) Error() string {
	return fmt.Sprintf("an answer of %d bytes is over the %d this call takes", e.Size, e.Most)
}

// FaultError is what the plugin said of a request that made no sense to it.
type FaultError struct{ Text string }

func (e *FaultError) Error() string { return e.Text }

// StoppedError is a call whose context ended before its answer came. The plugin was told
// to stop, and nothing it still says of the call is kept.
type StoppedError struct {
	Err error
	// answered is where what the plugin says of the call yet is read past, nil when the
	// plugin is not at it any more, and over is closed with the connection.
	answered <-chan got
	over     <-chan struct{}
}

func (e *StoppedError) Error() string { return e.Err.Error() }
func (e *StoppedError) Unwrap() error { return e.Err }

// Settled reports whether the plugin is done with the call, waiting for it to be at most as
// long as within, and no longer than the connection is there. It is for a caller that holds
// something the plugin may need to stop what the call began.
func (e *StoppedError) Settled(within time.Duration) bool {
	if e.answered == nil {
		return true
	}
	select {
	case <-e.answered:
		return true
	case <-e.over:
	case <-time.After(within):
	}
	// It may have come just ahead of the end.
	select {
	case <-e.answered:
		return true
	default:
		return false
	}
}

// Client is rta's side of the connection to one plugin.
//
// One goroutine reads and one writes, for as long as the connection is there, and no
// call does either: each leaves its frame in the queue and waits for its own answer,
// its own context or the connection's end. So a plugin that stops reading holds up
// nobody for longer than they would have waited, and a call that is given up on in the
// middle of a large request does not leave half a frame behind.
type Client struct {
	conn io.ReadWriteCloser
	// wake tells the writer that the queue has something in it.
	wake chan struct{}
	// over is closed once the connection is, with err set to why.
	over chan struct{}

	mu    sync.Mutex
	err   error
	last  uint32
	asked map[uint32]*asked
	// left is how many of asked nobody waits for any more.
	left  int
	queue []queued
}

type asked struct {
	kind Kind
	most uint32
	// left is a call nobody waits for any more, whose answer is still to come and
	// is read past.
	left bool
	got  chan got
}

type got struct {
	message []byte
	err     error
}

type queued struct {
	number uint32
	frame  []byte
}

// NewClient speaks to the plugin at the other end of conn until Close, or until the
// plugin ends or breaks the connection. Closing conn has to end a Read and a Write
// that are waiting on it.
func NewClient(conn io.ReadWriteCloser) *Client {
	c := &Client{conn: conn, wake: make(chan struct{}, 1), over: make(chan struct{}), asked: map[uint32]*asked{}}
	go c.read()
	go c.write()
	return c
}

// Over is closed once the connection is.
func (c *Client) Over() <-chan struct{} { return c.over }

// Err is why the connection is over, or nil while it is not.
func (c *Client) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.err
}

// errClosed is a connection rta closed itself.
var errClosed = errors.New("rta closed it")

// Close ends the connection, which is how a plugin is told to end.
func (c *Client) Close() { c.end(&GoneError{errClosed}) }

func (c *Client) end(why error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.endHeld(why)
}

// endHeld is end with c.mu held.
func (c *Client) endHeld(why error) {
	if c.err != nil {
		return
	}
	c.err, c.queue = why, nil
	close(c.over)
	_ = c.conn.Close()
}

// The four calls. most is the size of the largest answer the call takes, 0 for any.

// Describe asks what the plugin is.
func (c *Client) Describe(ctx context.Context, q *rtav1.DescribeRequest, most int) (*rtav1.DescribeResponse, error) {
	return roundTrip(ctx, c, Describe, q, &rtav1.DescribeResponse{}, most)
}

// Call runs one capability.
func (c *Client) Call(ctx context.Context, q *rtav1.CallRequest, most int) (*rtav1.CallResponse, error) {
	return roundTrip(ctx, c, Call, q, &rtav1.CallResponse{}, most)
}

// Prefill asks for current values to edit.
func (c *Client) Prefill(ctx context.Context, q *rtav1.PrefillRequest, most int) (*rtav1.PrefillResponse, error) {
	return roundTrip(ctx, c, Prefill, q, &rtav1.PrefillResponse{}, most)
}

// Suggest asks what an input could be.
func (c *Client) Suggest(ctx context.Context, q *rtav1.SuggestRequest, most int) (*rtav1.SuggestResponse, error) {
	return roundTrip(ctx, c, Suggest, q, &rtav1.SuggestResponse{}, most)
}

func roundTrip[A proto.Message](ctx context.Context, c *Client, kind Kind, q proto.Message, a A, most int) (A, error) {
	var none A
	if err := ctx.Err(); err != nil {
		return none, err
	}
	frame, err := encode(kind, 0, q)
	if err != nil {
		return none, fmt.Errorf("the request cannot be sent: %w", err)
	}
	if most <= 0 || most > mostEver {
		most = mostEver
	}
	number, call, err := c.ask(kind, frame, uint32(most)) //nolint:gosec // held to mostEver just above
	if err != nil {
		return none, err
	}
	var g got
	select {
	case g = <-call.got:
	case <-ctx.Done():
		stopped := &StoppedError{Err: ctx.Err(), over: c.over}
		if c.leave(number) {
			stopped.answered = call.got
		}
		return none, stopped
	case <-c.over:
		// An answer that was read before the connection ended is an answer.
		select {
		case g = <-call.got:
		default:
			return none, c.Err()
		}
	}
	if g.err != nil {
		return none, g.err
	}
	if err := proto.Unmarshal(g.message, a); err != nil {
		return none, fmt.Errorf("its answer does not read: %w", err)
	}
	return a, nil
}

// ask gives a request its number and leaves it for the writer.
func (c *Client) ask(kind Kind, frame []byte, most uint32) (uint32, *asked, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.err != nil {
		return 0, nil, c.err
	}
	for {
		c.last++
		if _, taken := c.asked[c.last]; !taken {
			break
		}
	}
	call := &asked{kind: kind, most: most, got: make(chan got, 1)}
	c.asked[c.last] = call
	binary.BigEndian.PutUint32(frame[5:headSize], c.last)
	c.send(queued{c.last, frame})
	return c.last, call, nil
}

// send leaves a frame for the writer, c.mu held.
func (c *Client) send(q queued) {
	c.queue = append(c.queue, q)
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

// mostLeft is how many calls that were given up on a plugin may leave without an
// answer. Each is a request it was asked to stop working on, so a plugin that has this
// many is one that hangs in every call, and is better started again.
const mostLeft = 1000

// leave gives up on a call, and reports whether the plugin may still be at it. One the
// writer has not come to yet was never made, and one whose answer has begun to come is
// done with. Any other is cancelled, and its answer expected and read past. The end of the
// connection says the same to the plugin, which is no more done with the call for that.
func (c *Client) leave(number uint32) (working bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	call := c.asked[number]
	if call == nil {
		return false
	}
	if c.err != nil {
		return true
	}
	if i := slices.IndexFunc(c.queue, func(q queued) bool { return q.number == number }); i >= 0 {
		c.queue = slices.Delete(c.queue, i, i+1)
		delete(c.asked, number)
		return false
	}
	call.left = true
	if c.left++; c.left > mostLeft {
		c.endHeld(&BrokenError{fmt.Sprintf("left %d calls unanswered after it was told to stop", c.left)})
		return true
	}
	frame, _ := encode(Cancel, number, nil)
	c.send(queued{number, frame})
	return true
}

// drain is how long the reader has, once the plugin takes nothing any more, for what
// it had said before that.
const drain = time.Second

func (c *Client) write() {
	for {
		c.mu.Lock()
		var next []byte
		if len(c.queue) > 0 {
			next = c.queue[0].frame
			c.queue = slices.Delete(c.queue, 0, 1)
		}
		c.mu.Unlock()
		if next == nil {
			select {
			case <-c.wake:
				continue
			case <-c.over:
				return
			}
		}
		if _, err := c.conn.Write(next); err != nil {
			// A plugin that ended has often answered something first, which is
			// there to be read. The reader comes to the end by itself, unless the
			// plugin closed one direction alone.
			select {
			case <-c.over:
			case <-time.After(drain):
				c.end(&GoneError{err})
			}
			return
		}
	}
}

func (c *Client) read() {
	in := bufio.NewReaderSize(c.conn, 64<<10)
	for {
		if err := c.readOne(in); err != nil {
			c.end(err)
			return
		}
	}
}

// ended is why a connection that can be read no further is over: the plugin has gone,
// unless what stopped the reading is what it sent.
func ended(err error) error {
	var broken *BrokenError
	if errors.As(err, &broken) {
		return broken
	}
	return &GoneError{err}
}

// readOne reads one answer and hands it to its call. The error is the end of the
// connection.
func (c *Client) readOne(in io.Reader) error {
	h, err := readHead(in)
	if err != nil {
		return ended(err)
	}
	c.mu.Lock()
	call := c.asked[h.number]
	delete(c.asked, h.number)
	left := call != nil && call.left
	if left {
		c.left--
	}
	c.mu.Unlock()

	switch {
	case call == nil:
		return &BrokenError{fmt.Sprintf("sent an answer to call %d, which nobody made", h.number)}
	case h.kind == Fault:
		if h.size > mostFault {
			return &BrokenError{fmt.Sprintf("sent a refusal of %d bytes", h.size)}
		}
		text, err := readMessage(in, h.size)
		if err != nil {
			return ended(err)
		}
		call.got <- got{err: &FaultError{string(text)}}
	case h.kind != call.kind|Answer:
		return &BrokenError{fmt.Sprintf("sent a frame of kind %d in answer to one of kind %d", h.kind, call.kind)}
	case left || h.size > call.most:
		// Told first: how long the rest takes to come is up to the plugin.
		call.got <- got{err: &TooLargeError{int(h.size), int(call.most)}}
		if err := skip(in, h.size); err != nil {
			return ended(err)
		}
	default:
		message, err := readMessage(in, h.size)
		if err != nil {
			return ended(err)
		}
		call.got <- got{message: message}
	}
	return nil
}
