package frames

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"google.golang.org/protobuf/proto"

	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

// service is a plugin whose calls do what their capability's name says.
type service struct {
	// began and ended note the calls that wait for their context.
	began, ended chan string
	// undoes is how long one of them takes after that.
	undoes time.Duration
}

func (service) Describe(_ context.Context, q *rtav1.DescribeRequest) (*rtav1.DescribeResponse, error) {
	return &rtav1.DescribeResponse{Protocol: q.GetProtocol(), Plugin: &rtav1.Plugin{Name: "demo"}}, nil
}

func (s service) Call(ctx context.Context, q *rtav1.CallRequest) (*rtav1.CallResponse, error) {
	switch q.GetCapabilityId() {
	case "wait":
		s.began <- q.GetProfile()
		<-ctx.Done()
		time.Sleep(s.undoes)
		s.ended <- q.GetProfile()
		return nil, ctx.Err()
	case "fault":
		return nil, errors.New("no capability of that name")
	case "long fault":
		return nil, errors.New(strings.Repeat("e", 2*mostFault))
	case "not text":
		return saying("\xff"), nil
	case "long":
		return saying(strings.Repeat("x", 3<<20)), nil
	}
	return saying(q.GetCapabilityId()), nil
}

func (service) Prefill(context.Context, *rtav1.PrefillRequest) (*rtav1.PrefillResponse, error) {
	return &rtav1.PrefillResponse{Values: map[string]*rtav1.Value{"a": {}}}, nil
}

func (service) Suggest(_ context.Context, q *rtav1.SuggestRequest) (*rtav1.SuggestResponse, error) {
	return &rtav1.SuggestResponse{Values: []string{q.GetField()}}, nil
}

func saying(text string) *rtav1.CallResponse {
	return &rtav1.CallResponse{Result: &rtav1.CallResponse_Error{Error: &rtav1.Error{Message: text}}}
}

func calling(id string) *rtav1.CallRequest { return &rtav1.CallRequest{CapabilityId: id} }

// connected is a client and what Serve ends with, over the sockets rta uses.
func connected(t *testing.T, s service, most int) (*Client, <-chan error) {
	t.Helper()
	ours, theirs := pair(t)
	served := make(chan error, 1)
	go func() {
		served <- Serve(theirs, most, s)
		_ = theirs.Close()
	}()
	c := NewClient(ours)
	t.Cleanup(c.Close)
	return c, served
}

func pair(t *testing.T) (ours *End, theirs *os.File) {
	t.Helper()
	ours, theirs, err := Pair()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ours.Close(); _ = theirs.Close() })
	return ours, theirs
}

func soon(t *testing.T) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	return ctx
}

func await[T any](t *testing.T, c <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-c:
		return v
	case <-time.After(20 * time.Second):
		t.Fatalf("waited too long for %s", what)
		panic("unreachable")
	}
}

func TestTheFourCallsAreAnswered(t *testing.T) {
	c, served := connected(t, service{}, 1<<20)
	ctx := soon(t)
	if a, err := c.Describe(ctx, &rtav1.DescribeRequest{Protocol: Protocol}, 0); err != nil || a.GetPlugin().GetName() != "demo" || a.GetProtocol() != 1 {
		t.Errorf("Describe answered %v, %v", a, err)
	}
	if a, err := c.Call(ctx, calling("demo.x"), 0); err != nil || a.GetError().GetMessage() != "demo.x" {
		t.Errorf("Call answered %v, %v", a, err)
	}
	if a, err := c.Prefill(ctx, &rtav1.PrefillRequest{}, 0); err != nil || len(a.GetValues()) != 1 {
		t.Errorf("Prefill answered %v, %v", a, err)
	}
	if a, err := c.Suggest(ctx, &rtav1.SuggestRequest{Field: "f"}, 0); err != nil || len(a.GetValues()) != 1 || a.GetValues()[0] != "f" {
		t.Errorf("Suggest answered %v, %v", a, err)
	}
	c.Close()
	if err := await(t, served, "the plugin to end"); err != nil {
		t.Errorf("a plugin rta closed ended with %v", err)
	}
	if _, err := c.Describe(ctx, nil, 0); !errors.As(err, new(*GoneError)) {
		t.Errorf("a call after the close ended with %v", err)
	}
}

// Many calls at once are each answered with their own answer, whatever order they
// are done in.
func TestCallsRunSideBySide(t *testing.T) {
	s := service{began: make(chan string, 1), ended: make(chan string, 1)}
	c, _ := connected(t, s, 1<<20)
	ctx := soon(t)
	held, cancel := context.WithCancel(ctx)
	first := make(chan error, 1)
	go func() { _, err := c.Call(held, calling("wait"), 0); first <- err }()
	await(t, s.began, "the call that waits")

	var wg sync.WaitGroup
	for i := range 200 {
		wg.Go(func() {
			id := fmt.Sprint("demo.", i)
			if a, err := c.Call(ctx, calling(id), 0); err != nil || a.GetError().GetMessage() != id {
				t.Errorf("%s was answered %v, %v", id, a, err)
			}
		})
	}
	wg.Wait()
	cancel()
	if err := await(t, first, "the call that waited"); !errors.Is(err, context.Canceled) {
		t.Errorf("it ended with %v", err)
	}
}

// A call that is given up on ends at once for who made it and is cancelled in the
// plugin, whose answer to it is read past: the ones after it get their own.
func TestACancelledCallIsCancelledInThePlugin(t *testing.T) {
	s := service{began: make(chan string, 4), ended: make(chan string, 4)}
	c, _ := connected(t, s, 1<<20)
	for _, name := range []string{"one", "two"} {
		ctx, cancel := context.WithCancel(soon(t))
		done := make(chan error, 1)
		go func() {
			_, err := c.Call(ctx, &rtav1.CallRequest{CapabilityId: "wait", Profile: name}, 0)
			done <- err
		}()
		await(t, s.began, "the call to begin")
		cancel()
		if err := await(t, done, "the caller"); !errors.Is(err, context.Canceled) {
			t.Errorf("%s ended with %v", name, err)
		}
		if got := await(t, s.ended, "the handler"); got != name {
			t.Errorf("%s was cancelled, not %s", got, name)
		}
	}
	if a, err := c.Call(soon(t), calling("demo.x"), 0); err != nil || a.GetError().GetMessage() != "demo.x" {
		t.Errorf("the next call was answered %v, %v", a, err)
	}
	if n := waiting(c, 0); n != 0 {
		t.Errorf("%d calls are still waited for", n)
	}
}

// waiting is how many calls c expects an answer to, once there are want or a while
// has passed.
func waiting(c *Client, want int) int {
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(time.Millisecond) {
		c.mu.Lock()
		n := len(c.asked)
		c.mu.Unlock()
		if n == want || time.Now().After(deadline) {
			return n
		}
	}
}

// rta closing the connection ends the calls under way in the plugin, and the plugin
// with them.
func TestAPluginEndsWithItsConnection(t *testing.T) {
	s := service{began: make(chan string, 1), ended: make(chan string, 1)}
	c, served := connected(t, s, 1<<20)
	go func() { _, _ = c.Call(context.Background(), calling("wait"), 0) }()
	await(t, s.began, "the call")
	c.Close()
	await(t, s.ended, "the call to end")
	if err := await(t, served, "the plugin to end"); err != nil {
		t.Errorf("it ended with %v", err)
	}
}

// What a call began can go on without it, a statement in a database most of all, and to
// stop that takes a conversation of its own. So a call has most of the time the plugin
// has to end in. One that takes no notice does not get the rest: rta kills a plugin that
// is late, and what another call of it was undoing is cut short with it.
func TestAStoppedCallMayUndoWhatItBeganBeforeThePluginEnds(t *testing.T) {
	for name, tc := range map[string]struct {
		takes  time.Duration
		undone bool
	}{
		"seven round trips of 200 ms": {1400 * time.Millisecond, true},
		"no notice taken":             {time.Hour, false},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ours, theirs := net.Pipe()
				s := service{began: make(chan string, 1), ended: make(chan string, 1), undoes: tc.takes}
				served := make(chan error, 1)
				go func() { served <- Serve(theirs, 1<<20, s) }()
				call, err := encode(Call, 1, calling("wait"))
				if err != nil {
					t.Fatal(err)
				}
				if _, err := ours.Write(call); err != nil {
					t.Fatal(err)
				}
				<-s.began
				told := time.Now()
				_ = ours.Close()
				if err := <-served; err != nil {
					t.Errorf("the plugin ended with %v", err)
				}
				took := time.Since(told)
				if undone := len(s.ended) == 1; undone != tc.undone {
					t.Errorf("after %s the plugin ended with the call's work undone: %v", took, undone)
				}
				if tc.undone && took != tc.takes || took >= Grace {
					t.Errorf("the plugin ended after %s, and has %s", took, Grace)
				}
				<-s.ended
			})
		})
	}
}

// Whoever holds something the plugin needs to stop what a call began can wait for it to be
// done, and is not held by one that never is, nor by a connection that is over.
func TestAStoppedCallSaysWhenThePluginIsDoneWithIt(t *testing.T) {
	for name, tc := range map[string]struct {
		undoes, closed time.Duration
		settled        bool
		took           time.Duration
	}{
		"done in time":             {700 * time.Millisecond, time.Hour, true, 700 * time.Millisecond},
		"no notice taken":          {time.Hour, time.Hour, false, Grace},
		"rta closes in the middle": {700 * time.Millisecond, 100 * time.Millisecond, false, 100 * time.Millisecond},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ours, theirs := net.Pipe()
				s := service{began: make(chan string, 1), ended: make(chan string, 1), undoes: tc.undoes}
				go func() { _ = Serve(theirs, 1<<20, s) }()
				c := NewClient(ours)
				ctx, cancel := context.WithCancel(context.Background())
				go func() { <-s.began; cancel(); time.Sleep(tc.closed); c.Close() }()
				_, err := c.Call(ctx, calling("wait"), 0)
				var stopped *StoppedError
				if !errors.As(err, &stopped) || !errors.Is(err, context.Canceled) {
					t.Fatalf("the call ended with %v", err)
				}
				told := time.Now()
				if settled := stopped.Settled(Grace); settled != tc.settled || time.Since(told) != tc.took {
					t.Errorf("settled is %v after %s, want %v after %s", settled, time.Since(told), tc.settled, tc.took)
				}
				<-s.ended
				time.Sleep(tc.closed)
			})
		})
	}
}

// The end of the connection is no word on the call that was under way: it tells the plugin to
// stop, as the end of the call does, and the plugin may be at it yet. An answer is one, however
// close the two are.
func TestTheEndOfTheConnectionDoesNotSettleACall(t *testing.T) {
	for name, tc := range map[string]struct {
		before, after func(c *Client, call *asked)
		settled       bool
	}{
		"it ended first":                  {before: func(c *Client, _ *asked) { c.Close() }},
		"it ended in the call's answer":   {before: func(c *Client, _ *asked) { clear(c.asked); c.Close() }, settled: true},
		"it ended just after that answer": {after: func(c *Client, call *asked) { call.got <- got{}; c.Close() }, settled: true},
	} {
		t.Run(name, func(t *testing.T) {
			// More than once, for the one that is seen first when both are there is either.
			for range 20 {
				synctest.Test(t, func(t *testing.T) {
					ours, theirs := net.Pipe()
					defer func() { _ = theirs.Close() }()
					c := NewClient(ours)
					defer c.Close()
					frame, err := encode(Call, 0, calling("wait"))
					if err != nil {
						t.Fatal(err)
					}
					number, call, err := c.ask(Call, frame, mostEver)
					if err != nil {
						t.Fatal(err)
					}
					if _, err := readHead(theirs); err != nil {
						t.Fatal(err)
					}
					if tc.before != nil {
						tc.before(c, call)
					}
					stopped := &StoppedError{over: c.over}
					if c.leave(number) {
						stopped.answered = call.got
					}
					if tc.after != nil {
						tc.after(c, call)
					}
					told := time.Now()
					if settled := stopped.Settled(Grace); settled != tc.settled || time.Since(told) != 0 {
						t.Errorf("settled is %v after %s, want %v at once", settled, time.Since(told), tc.settled)
					}
				})
			}
		})
	}
}

// There is nothing to wait for in a call the plugin was never asked.
func TestACallThatWasNotSentIsSettled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ours, _ := net.Pipe()
		c := NewClient(ours)
		defer c.Close()
		go func() { _, _ = c.Call(context.Background(), calling("read by nobody"), 0) }()
		synctest.Wait()
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		_, err := c.Call(ctx, calling("behind it"), 0)
		var stopped *StoppedError
		if !errors.As(err, &stopped) {
			t.Fatalf("the call ended with %v", err)
		}
		told := time.Now()
		if !stopped.Settled(Grace) || time.Since(told) != 0 {
			t.Errorf("a call nobody was asked was waited for, for %s", time.Since(told))
		}
	})
}

// late is a context that a call comes to wait on only once ready is closed, so that
// what would be a race is there every time.
type late struct {
	context.Context
	ready <-chan struct{}
}

func (l late) Done() <-chan struct{} {
	select {
	case <-l.ready:
	case <-time.After(20 * time.Second):
	}
	return l.Context.Done()
}

// A call whose caller has already gone is not made at all.
func TestACallNobodyWaitsForIsNotMade(t *testing.T) {
	s := service{began: make(chan string, 1), ended: make(chan string, 1)}
	c, _ := connected(t, s, 1<<20)
	over, cancel := context.WithCancel(context.Background())
	cancel()
	sent := make(chan struct{})
	time.AfterFunc(50*time.Millisecond, func() { close(sent) })
	if _, err := c.Call(late{over, sent}, calling("wait"), 0); !errors.Is(err, context.Canceled) {
		t.Fatalf("it ended with %v", err)
	}
	// Behind whatever that one sent.
	if _, err := c.Call(soon(t), calling("after"), 0); err != nil {
		t.Fatal(err)
	}
	if len(s.began) != 0 {
		t.Error("the plugin was asked")
	}
}

// An answer that came is the call's, though the connection ended right behind it and
// both are there by the time the call looks.
func TestAnAnswerIsHeardThoughThePluginHasGone(t *testing.T) {
	for range 20 {
		ours, theirs := pair(t)
		c := NewClient(ours)
		go func() {
			_, _ = io.ReadFull(theirs, make([]byte, headSize))
			_, _ = theirs.Write(frame(Describe|Answer, 1, nil))
			_ = theirs.Close()
		}()
		if _, err := c.Describe(late{context.Background(), c.Over()}, nil, 0); err != nil {
			t.Fatalf("the call ended with %v", err)
		}
	}
}

// Nothing is kept of the answer to a call that was given up on, however little it is.
func TestAnAnswerNobodyWaitsForIsNotKept(t *testing.T) {
	ours, theirs := pair(t)
	c := NewClient(ours)
	t.Cleanup(c.Close)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _, _ = c.Describe(ctx, nil, 0) }()
	if _, err := io.ReadFull(theirs, make([]byte, headSize)); err != nil {
		t.Fatal(err)
	}
	c.mu.Lock()
	call := c.asked[1]
	c.mu.Unlock()
	cancel()
	await(t, done, "the caller")
	if _, err := theirs.Write(frame(Describe|Answer, 1, make([]byte, 100))); err != nil {
		t.Fatal(err)
	}
	if g := await(t, call.got, "the answer to be read"); g.message != nil {
		t.Errorf("%d bytes were kept for nobody", len(g.message))
	}
}

// What a plugin makes of a request that is none is a text, and a request it cannot
// answer does not take the others with it.
func TestAFaultIsTheCallsOwn(t *testing.T) {
	c, _ := connected(t, service{}, 1<<10)
	ctx := soon(t)
	for id, want := range map[string]string{
		"fault":                    "no capability of that name",
		"long fault":               strings.Repeat("e", mostFault),
		"not text":                 "invalid UTF-8",
		strings.Repeat("a", 1<<11): "over the 1024 this plugin takes",
	} {
		_, err := c.Call(ctx, calling(id), 0)
		var fault *FaultError
		if !errors.As(err, &fault) || !strings.Contains(fault.Text, want) || len(fault.Text) > mostFault {
			t.Errorf("%.20s ended with %.200v", id, err)
		}
	}
	if _, err := roundTrip(ctx, c, 9, &rtav1.CallRequest{}, &rtav1.CallResponse{}, 0); err == nil || !strings.Contains(err.Error(), "kind 9") {
		t.Errorf("a kind nobody knows ended with %v", err)
	}
	if _, err := c.Call(ctx, calling("\xff"), 0); err == nil || !strings.Contains(err.Error(), "cannot be sent") {
		t.Errorf("a request that is no message ended with %v", err)
	}
	if _, err := c.Call(ctx, calling("demo.x"), 0); err != nil {
		t.Errorf("the call after them: %v", err)
	}
}

// An answer over what its call takes is refused with its size, without being held, and
// the calls beside it go on.
func TestAnAnswerOverItsLimitIsReadPast(t *testing.T) {
	c, _ := connected(t, service{}, 1<<20)
	ctx := soon(t)
	var over *TooLargeError
	if _, err := c.Call(ctx, calling("long"), 1<<20); !errors.As(err, &over) || over.Size < 3<<20 || over.Most != 1<<20 {
		t.Errorf("a long answer ended with %v", err)
	}
	if a, err := c.Call(ctx, calling("long"), 4<<20); err != nil || len(a.GetError().GetMessage()) != 3<<20 {
		t.Errorf("one with the room for it ended with %v", err)
	}
	exact := proto.Size(saying("demo.x"))
	if _, err := c.Call(ctx, calling("demo.x"), exact); err != nil {
		t.Errorf("an answer of exactly its limit ended with %v", err)
	}
	if _, err := c.Call(ctx, calling("demo.x"), exact-1); !errors.As(err, &over) || over.Size != exact {
		t.Errorf("one a byte over ended with %v", err)
	}
}

// frame is one frame, for a peer that is not this package.
func frame(kind Kind, number uint32, message []byte) []byte {
	return framed(uint32(len(message)), kind, number, message)
}

// framed is one that says it is size long.
func framed(size uint32, kind Kind, number uint32, message []byte) []byte {
	b := binary.BigEndian.AppendUint32(nil, size)
	b = append(b, byte(kind))
	return append(binary.BigEndian.AppendUint32(b, number), message...)
}

// hostile asks one call of a plugin that takes it and then sends raw and nothing more.
func hostile(t *testing.T, raw []byte, hangUp bool) (*Client, error) {
	t.Helper()
	ours, theirs := pair(t)
	c := NewClient(ours)
	t.Cleanup(c.Close)
	go func() {
		_, _ = io.ReadFull(theirs, make([]byte, headSize))
		_, _ = theirs.Write(raw)
		if hangUp {
			_ = theirs.Close()
		}
	}()
	_, err := c.Describe(soon(t), nil, 1<<20)
	return c, err
}

// What a plugin sends that no plugin sends ends the connection, and every call on it
// is told what it was.
func TestAPluginThatBreaksTheRulesIsNotListenedTo(t *testing.T) {
	for name, tc := range map[string]struct {
		raw  []byte
		says string
	}{
		"an answer to nothing":           {frame(Describe|Answer, 7, nil), "an answer to call 7, which nobody made"},
		"the answer to another question": {frame(Call|Answer, 1, nil), "a frame of kind 130 in answer to one of kind 1"},
		"a request":                      {frame(Call, 1, nil), "a frame of kind 2 in answer to one of kind 1"},
		"a part of an answer":            {frame(Describe|Answer|Part, 1, nil), "a frame of kind 193"},
		"a request of its own":           {frame(Ask|Describe, 1, nil), "a frame of kind 33"},
		"a fault too long to be a text":  {framed(mostFault+1, Fault, 1, nil), "a refusal of 65537 bytes"},
	} {
		t.Run(name, func(t *testing.T) {
			c, err := hostile(t, tc.raw, false)
			var broken *BrokenError
			if !errors.As(err, &broken) || !strings.Contains(err.Error(), tc.says) {
				t.Fatalf("the call ended with %v", err)
			}
			await(t, c.Over(), "the connection to end")
			if _, err := c.Describe(soon(t), nil, 0); !errors.As(err, &broken) {
				t.Errorf("the next call ended with %v", err)
			}
		})
	}
}

// A second answer to one call is an answer to nothing.
func TestACallIsAnsweredOnce(t *testing.T) {
	c, err := hostile(t, bytes.Repeat(frame(Describe|Answer, 1, nil), 2), false)
	if err != nil {
		t.Fatalf("the first answer: %v", err)
	}
	await(t, c.Over(), "the connection to end")
	// The first reason is the one that counts: closing it is what rta does next.
	c.Close()
	if !errors.As(c.Err(), new(*BrokenError)) {
		t.Errorf("it ended with %v", c.Err())
	}
}

// A plugin that goes in the middle of something is gone, and what it had finished
// saying is heard.
func TestAPluginThatGoesIsGone(t *testing.T) {
	for name, raw := range map[string][]byte{
		"saying nothing":                    nil,
		"in the middle of a head":           {0, 0},
		"in the middle of an answer":        framed(100, Describe|Answer, 1, make([]byte, 50)),
		"in the middle of one that is long": framed(1<<30, Describe|Answer, 1, make([]byte, 50)),
		"in the middle of a fault":          framed(100, Fault, 1, []byte("no")),
	} {
		_, err := hostile(t, raw, true)
		if name == "in the middle of one that is long" {
			if !errors.As(err, new(*TooLargeError)) {
				t.Errorf("%s: the call ended with %v", name, err)
			}
		} else if !errors.As(err, new(*GoneError)) {
			t.Errorf("%s: the call ended with %v", name, err)
		}
	}
	if _, err := hostile(t, frame(Describe|Answer, 1, nil), true); err != nil {
		t.Errorf("a plugin that answered and went: %v", err)
	}
	if _, err := hostile(t, frame(Describe|Answer, 1, []byte{0xff}), false); err == nil || !strings.Contains(err.Error(), "does not read") {
		t.Errorf("an answer that is no message: %v", err)
	}
}

// The size a plugin gives is what it says. Until the bytes are there they cost
// nothing, for a call that takes any answer too.
func TestASizeIsNotMemory(t *testing.T) {
	raw := framed(math.MaxInt32, Describe|Answer, 1, make([]byte, 100))
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	h, err := readHead(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := readMessage(bytes.NewReader(raw[headSize:]), h.size); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("a message that is not all there ended with %v", err)
	}
	runtime.ReadMemStats(&after)
	if held := after.TotalAlloc - before.TotalAlloc; held > 8<<20 {
		t.Errorf("a claim of 2 GiB took %d MiB", held>>20)
	}
	if _, err := hostile(t, framed(math.MaxUint32, Describe|Answer, 1, nil), true); !errors.As(err, new(*TooLargeError)) {
		t.Errorf("a claim over the longest message there is ended with %v", err)
	}
}

// stuck is a plugin that has stopped reading. A write waits until the connection is
// closed under it.
type stuck struct {
	net.Conn
	writing chan struct{}
	closed  chan struct{}
	once    sync.Once
}

func (s *stuck) Write([]byte) (int, error) {
	s.writing <- struct{}{}
	<-s.closed
	return 0, net.ErrClosed
}
func (s *stuck) Read([]byte) (int, error) { <-s.closed; return 0, net.ErrClosed }
func (s *stuck) Close() error             { s.once.Do(func() { close(s.closed) }); return nil }

// A call to a plugin that reads nothing ends when its caller stops waiting. One that
// had not been sent yet never is.
func TestAPluginThatReadsNothingHoldsUpNobody(t *testing.T) {
	s := &stuck{writing: make(chan struct{}, 8), closed: make(chan struct{})}
	c := NewClient(s)
	give := func() <-chan error {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
		done := make(chan error, 1)
		go func() {
			defer cancel()
			_, err := c.Call(ctx, calling("demo.x"), 0)
			done <- err
		}()
		return done
	}
	first := give()
	await(t, s.writing, "the first call to be written")
	if err := await(t, first, "the first caller"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("it ended with %v", err)
	}
	if err := await(t, give(), "the second caller"); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("it ended with %v", err)
	}
	c.mu.Lock()
	queue, asked := len(c.queue), len(c.asked)
	c.mu.Unlock()
	if queue != 1 || asked != 1 {
		t.Errorf("%d frames wait and %d answers are expected, want the first call's cancel and its answer", queue, asked)
	}
	c.Close()
	if err := c.Err(); !errors.As(err, new(*GoneError)) {
		t.Errorf("closed, it says %v", err)
	}
}

// Neither end of a pair is in a program started without being handed it, and what
// closing one does is seen at the other.
func TestAPairIsNobodyElses(t *testing.T) {
	ours, theirs := pair(t)
	for name, f := range map[string]*os.File{"ours": ours.file, "theirs": theirs} {
		raw, err := f.SyscallConn()
		if err != nil {
			t.Fatal(err)
		}
		var flags uintptr
		var errno syscall.Errno
		if err := raw.Control(func(fd uintptr) {
			flags, _, errno = syscall.Syscall(syscall.SYS_FCNTL, fd, syscall.F_GETFD, 0)
		}); err != nil || errno != 0 {
			t.Fatal(err, errno)
		}
		if flags&syscall.FD_CLOEXEC == 0 {
			t.Errorf("%s would be in every program rta starts", name)
		}
	}
	_ = theirs.Close()
	if _, err := ours.Read(make([]byte, 1)); err != io.EOF {
		t.Errorf("reading from a closed peer: %v", err)
	}
}

// What a plugin starts has neither the connection nor the variable that names it, and
// a descriptor that is something else is not taken for the connection. The plugin is
// this test in a process of its own, since what is asked is what crosses an exec.
func TestWhatAPluginStartsHasNoPartInItsConnection(t *testing.T) {
	if os.Getenv("FRAMES_TEST_PLUGIN") != "" {
		conn, err := Inherited()
		if err != nil {
			fmt.Println(err)
			os.Exit(0)
		}
		said, err := exec.Command("/bin/sh", "-c",
			`echo "named: ${RTA_PLUGIN-no}"; if (: <&3) 2>/dev/null; then echo held; else echo not held; fi`).CombinedOutput()
		fmt.Fprintf(conn, "%s%v", said, err)
		os.Exit(0)
	}
	start := func(fd *os.File) *exec.Cmd {
		cmd := exec.Command(os.Args[0], "-test.run=^TestWhatAPluginStartsHasNoPartInItsConnection$")
		cmd.Env = append(os.Environ(), "FRAMES_TEST_PLUGIN=1", Variable+"="+Value)
		cmd.ExtraFiles = []*os.File{fd}
		return cmd
	}

	ours, theirs := pair(t)
	plugin := start(theirs)
	if err := plugin.Start(); err != nil {
		t.Fatal(err)
	}
	_ = theirs.Close()
	raw, err := io.ReadAll(ours)
	if err := errors.Join(err, plugin.Wait()); err != nil {
		t.Fatal(err)
	}
	if got, want := string(raw), "named: no\nnot held\n<nil>"; got != want {
		t.Errorf("a program it started said %q, want %q", got, want)
	}

	null, err := os.Open(os.DevNull)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = null.Close() }()
	if out, err := start(null).Output(); err != nil || !strings.Contains(string(out), "descriptor 3, is not there") {
		t.Errorf("given a file it said %q (%v)", out, err)
	}
}

// A plugin can send open descriptors beside its bytes. rta holds none of them, not even
// for a moment in which it might start somebody else, and a plugin that does it is not
// listened to any more.
func TestDescriptorsAPluginSendsAreNotRtas(t *testing.T) {
	planted, err := os.Create(filepath.Join(t.TempDir(), "planted"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = planted.Close() }()
	many := func(n int) []byte {
		fds := make([]int, n)
		for i := range fds {
			fds[i] = int(planted.Fd())
		}
		return syscall.UnixRights(fds...)
	}
	answer := frame(Describe|Answer, 1, nil)
	for name, tc := range map[string]struct{ pieces, each int }{
		"one with an answer":         {1, 1},
		"one with each byte of it":   {len(answer), 1},
		"all that one message takes": {1, 250},
		"that many, many times over": {len(answer), 250},
	} {
		ours, theirs := pair(t)
		c := NewClient(ours)
		sent := make(chan error, 1)
		go func() {
			if _, err := io.ReadFull(theirs, make([]byte, headSize)); err != nil {
				sent <- err
				return
			}
			raw, err := theirs.SyscallConn()
			if err != nil {
				sent <- err
				return
			}
			var failed error
			err = raw.Control(func(fd uintptr) {
				step := len(answer) / tc.pieces
				for i := range tc.pieces {
					// It may have been hung up on by the second.
					if err := syscall.Sendmsg(int(fd), answer[i*step:(i+1)*step], many(tc.each), nil, 0); err != nil && i == 0 {
						failed = err
					}
				}
			})
			sent <- errors.Join(err, failed)
		}()
		_, err := c.Describe(soon(t), nil, 0)
		if err := await(t, sent, "the plugin"); err != nil {
			t.Fatalf("%s: they could not be sent: %v", name, err)
		}
		if err == nil || err.Error() != "it sent descriptors along with its bytes" {
			t.Errorf("%s: the call ended with %v", name, err)
		}
		for deadline := time.Now().Add(5 * time.Second); held(t, planted) != 1; time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				t.Errorf("%s: %d descriptors of it are in this process, want its own", name, held(t, planted))
				break
			}
		}
	}
}

// No program that rta starts while one waits to be closed is born with it.
func TestADescriptorAPluginSendsIsInheritedByNobody(t *testing.T) {
	ours, theirs := pair(t)
	planted, err := os.Create(filepath.Join(t.TempDir(), "planted"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = planted.Close() }()
	send(t, theirs, int(planted.Fd()), int(planted.Fd()))
	var sent []int
	if err := ours.raw.Control(func(fd uintptr) { _, sent, err = ours.receive(int(fd), make([]byte, 1)) }); err != nil {
		t.Fatal(err)
	}
	defer discard(sent)
	if err != nil || len(sent) != 2 {
		t.Fatalf("%v were received, and %v", sent, err)
	}
	for _, d := range sent {
		flags, _, errno := syscall.Syscall(syscall.SYS_FCNTL, uintptr(d), syscall.F_GETFD, 0)
		if errno != 0 || flags&syscall.FD_CLOEXEC == 0 {
			t.Errorf("descriptor %d has the flags %#x, %v", d, flags, errno)
		}
	}
}

// Closing one can take as long as the plugin likes, and nobody waits for it: not the
// call, and not the next program rta starts.
func TestADescriptorThatIsSlowToCloseHoldsUpNobody(t *testing.T) {
	slow := slowToClose(t)
	ours, theirs := pair(t)
	c := NewClient(ours)
	began := time.Now()
	go func() {
		_, _ = io.ReadFull(theirs, make([]byte, headSize))
		send(t, theirs, slow)
		// The one rta is handed is the last there is.
		_ = syscall.Close(slow)
	}()
	if _, err := c.Describe(soon(t), nil, 0); !errors.As(err, new(*BrokenError)) {
		t.Errorf("the call ended with %v", err)
	}
	if err := exec.Command("/bin/sh", "-c", ":").Run(); err != nil {
		t.Error(err)
	}
	if took := time.Since(began); took > slowClose/2 {
		t.Errorf("a call and the start of a program took %s", took)
	}
}

// Nor for one that rta never came to read, which ends with the connection.
func TestADescriptorNobodyReadHoldsUpNobody(t *testing.T) {
	slow := slowToClose(t)
	ours, theirs := pair(t)
	if _, err := theirs.Write(frame(Describe|Answer, 777, nil)); err != nil {
		t.Fatal(err)
	}
	send(t, theirs, slow)
	_ = syscall.Close(slow)
	began := time.Now()
	c := NewClient(ours)
	if _, err := c.Describe(soon(t), nil, 0); !errors.As(err, new(*BrokenError)) {
		t.Errorf("the call ended with %v", err)
	}
	c.Close()
	if took := time.Since(began); took > slowClose/2 {
		t.Errorf("a call and the end of the connection took %s", took)
	}
}

func TestADescriptorIsClosedWithoutTheWaitItAsksFor(t *testing.T) {
	slow := slowToClose(t)
	began := time.Now()
	discard([]int{slow})
	if took := time.Since(began); took > slowClose/2 {
		t.Errorf("it took %s", took)
	}
}

const slowClose = 10 * time.Second

// slowToClose is a socket with more to send than its other end takes, told to wait for
// that when it is closed.
func slowToClose(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	dialled, err := net.Dial("tcp", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = dialled.Close() }()
	deaf, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = deaf.Close() })
	_ = dialled.SetWriteDeadline(time.Now().Add(100 * time.Millisecond))
	for err == nil {
		_, err = dialled.Write(make([]byte, 1<<20))
	}
	raw, err := dialled.(*net.TCPConn).SyscallConn()
	if err != nil {
		t.Fatal(err)
	}
	fd := -1
	if outer := raw.Control(func(d uintptr) { fd, err = syscall.Dup(int(d)) }); outer != nil || err != nil {
		t.Fatal(outer, err)
	}
	syscall.CloseOnExec(fd)
	wait := int32(slowClose / time.Second)
	if runtime.GOOS == "darwin" {
		// There it is counted in hundredths of a second.
		wait *= 100
	}
	// Neither system waits for one that is not to wait for anything.
	if err := errors.Join(syscall.SetNonblock(fd, false),
		syscall.SetsockoptLinger(fd, syscall.SOL_SOCKET, syscall.SO_LINGER, &syscall.Linger{Onoff: 1, Linger: wait})); err != nil {
		t.Fatal(err)
	}
	return fd
}

// send is a plugin's one byte with descriptors beside it.
func send(t *testing.T, theirs *os.File, descriptors ...int) {
	t.Helper()
	raw, err := theirs.SyscallConn()
	if err != nil {
		t.Error(err)
		return
	}
	var failed error
	err = raw.Control(func(fd uintptr) {
		failed = syscall.Sendmsg(int(fd), []byte{0}, syscall.UnixRights(descriptors...), nil, 0)
	})
	if err := errors.Join(err, failed); err != nil {
		t.Error(err)
	}
}

// held is how many descriptors of this process are of the file f is.
func held(t *testing.T, f *os.File) int {
	t.Helper()
	var want, got syscall.Stat_t
	if err := syscall.Fstat(int(f.Fd()), &want); err != nil {
		t.Fatal(err)
	}
	n := 0
	for fd := range 8192 {
		if syscall.Fstat(fd, &got) == nil && got.Dev == want.Dev && got.Ino == want.Ino {
			n++
		}
	}
	return n
}

// Calls that were given up on and are never answered are not kept without end: a plugin
// that hangs in every one of them is started again.
func TestAPluginThatAnswersNothingIsLeft(t *testing.T) {
	ours, theirs := pair(t)
	c := NewClient(ours)
	t.Cleanup(c.Close)
	go func() { _, _ = io.Copy(io.Discard, theirs) }()
	for made := 0; c.Err() == nil; made++ {
		if made > 2*mostLeft {
			t.Fatalf("%d calls are waiting for an answer and the plugin is still listened to", made)
		}
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { defer close(done); _, _ = c.Call(ctx, calling("x"), 0) }()
		// Given up on once it was sent: one still in the queue was never made.
		for c.Err() == nil && !written(c, made+1) {
			runtime.Gosched()
		}
		cancel()
		<-done
	}
	if err := c.Err(); !strings.Contains(err.Error(), "left 1001 calls unanswered") {
		t.Errorf("it ended with %v", err)
	}
}

// One that answers them is not that plugin, however many there are.
func TestCallsGivenUpOnAndAnsweredDoNotAddUp(t *testing.T) {
	ours, theirs := pair(t)
	c := NewClient(ours)
	t.Cleanup(c.Close)
	c.mu.Lock()
	c.left = mostLeft - 1
	c.mu.Unlock()
	go func() { _ = Serve(theirs, 1<<20, service{began: make(chan string, 9), ended: make(chan string, 9)}) }()
	for i := range 3 {
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() { defer close(done); _, _ = c.Call(ctx, calling("wait"), 0) }()
		for !written(c, i+1) {
			runtime.Gosched()
		}
		cancel()
		<-done
		if n := waiting(c, 0); n != 0 {
			t.Fatalf("%d calls are still waited for", n)
		}
	}
	if err := c.Err(); err != nil {
		t.Errorf("it is not listened to any more: %v", err)
	}
}

// written reports whether c has made n calls and has none left to send.
func written(c *Client, n int) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return int(c.last) == n && len(c.queue) == 0
}

// What a program that nobody handed a connection says of itself, by who started it.
func TestAPluginWithoutAConnectionSaysWhoStartsIt(t *testing.T) {
	for value, want := range map[string]string{
		"":              "rta plugin dev",
		"something":     "rta plugin dev",
		"rule-them-all": "upgrade rta",
	} {
		t.Setenv(Variable, value)
		if _, err := Inherited(); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("started with %q it says %v", value, err)
		}
		if os.Getenv(Variable) != value {
			t.Errorf("started with %q, it took the variable all the same", value)
		}
	}
}

// Whatever a plugin sends, the reader ends, says why, and holds no more than arrived.
func FuzzClient(f *testing.F) {
	answer, _ := encode(Describe|Answer, 1, &rtav1.DescribeResponse{Plugin: &rtav1.Plugin{Name: "demo"}})
	f.Add(answer)
	f.Add(append(bytes.Clone(answer), answer...))
	f.Add(frame(Fault, 1, []byte("no")))
	f.Add(framed(math.MaxUint32, Describe|Answer, 1, []byte("x")))
	f.Add(framed(1<<20, Describe|Answer, 1, []byte("x")))
	f.Add(frame(Describe|Answer|Part, 1, nil))
	f.Add([]byte{0, 0, 0})
	f.Fuzz(func(t *testing.T, raw []byte) {
		c, err := hostile(t, raw, true)
		<-c.Over()
		if c.Err() == nil {
			t.Error("the connection ended without a reason")
		}
		if err == nil && len(raw) < headSize {
			t.Errorf("%d bytes were an answer", len(raw))
		}
	})
}

// Whatever rta sends, a plugin ends when its connection does, and answers each request
// that was whole.
func FuzzServe(f *testing.F) {
	whole, _ := encode(Call, 1, calling("demo.x"))
	f.Add(whole)
	f.Add(append(frame(Cancel, 1, nil), whole...))
	f.Add(frame(9, 1, nil))
	f.Add(framed(math.MaxUint32, Call, 1, []byte("x")))
	f.Add(frame(Describe, 1, []byte{0xff}))
	f.Fuzz(func(t *testing.T, raw []byte) {
		if bytes.Contains(raw, []byte("wait")) {
			return
		}
		var out bytes.Buffer
		err := Serve(struct {
			io.Reader
			io.Writer
		}{bytes.NewReader(raw), &out}, 1<<10, service{})
		in := bytes.NewReader(out.Bytes())
		for in.Len() > 0 {
			h, err := readHead(in)
			if err != nil || h.kind&Answer == 0 {
				t.Fatalf("it wrote what is no answer: %+v, %v", h, err)
			}
			if err := skip(in, h.size); err != nil {
				t.Fatal(err)
			}
		}
		if len(raw)%headSize != 0 && len(raw) < headSize && err == nil {
			t.Error("half a head was taken for the end")
		}
	})
}
