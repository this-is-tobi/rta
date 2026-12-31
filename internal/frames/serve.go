package frames

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
	"syscall"
	"time"

	"google.golang.org/protobuf/proto"

	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

// Service is what a plugin answers: PluginService, as the contract has it. An error is
// a request that made no sense (Fault), never an operation that failed.
type Service interface {
	Describe(context.Context, *rtav1.DescribeRequest) (*rtav1.DescribeResponse, error)
	Call(context.Context, *rtav1.CallRequest) (*rtav1.CallResponse, error)
	Prefill(context.Context, *rtav1.PrefillRequest) (*rtav1.PrefillResponse, error)
	Suggest(context.Context, *rtav1.SuggestRequest) (*rtav1.SuggestResponse, error)
}

// former is what the variable held for a plugin built before this package, and what an
// rta from before it still sets.
const former = "rule-them-all"

// Inherited is the connection rta started this process with.
//
// The variable is taken out of the environment and the descriptor kept from what the
// plugin starts: a kubectl that had it would hold the connection open after the plugin
// has gone, and could speak for it.
func Inherited() (io.ReadWriteCloser, error) {
	switch os.Getenv(Variable) {
	case Value:
	case former:
		return nil, errors.New("it needs a newer rta than the one that started it: upgrade rta")
	default:
		return nil, errors.New("rta starts this program and holds the other end of its connection, so it does nothing " +
			"by itself: try it with `rta plugin dev`")
	}
	// Asked what it is, since a number names something in most programs: one started
	// by a wrapper that dropped the connection has a descriptor of its own there.
	if _, err := syscall.GetsockoptInt(Descriptor, syscall.SOL_SOCKET, syscall.SO_TYPE); err != nil {
		return nil, fmt.Errorf("the connection to rta, descriptor %d, is not there: %w", Descriptor, err)
	}
	_ = os.Unsetenv(Variable)
	syscall.CloseOnExec(Descriptor)
	if err := syscall.SetNonblock(Descriptor, true); err != nil {
		return nil, fmt.Errorf("the connection to rta: %w", err)
	}
	return os.NewFile(Descriptor, "rta"), nil
}

// Keep reports whether rta started this process, and sees to it then that the connection
// is not in what the plugin starts before it comes to Inherited: what it declares is made
// first, and may run a program to find out. That one would be born with the
// connection, and could read a call or answer it.
func Keep() (started bool) {
	if os.Getenv(Variable) != Value {
		return false
	}
	syscall.CloseOnExec(Descriptor)
	return true
}

// settle is how long Serve waits, once rta has gone, for the calls that were running
// to come back. Their contexts are over by then. It is for what they undo on the way
// out: a temporary file, and most of all what goes on somewhere else without them. A
// database runs a statement to its end after its client has hung up, and what stops it
// is said over a connection of its own, some seven round trips away where the server
// speaks TLS. A quarter of a second was over before that for a server 60 ms away.
//
// It is Grace less what the process then needs to end, so that no call loses to rta what
// it was in the middle of undoing. Whoever stopped rta waits as long as a call takes and
// no longer, which for one that listens to its context and has nothing to undo is no
// time at all.
const settle = Grace - 500*time.Millisecond

// Serve answers what rta asks on conn until rta closes it, which is how a plugin is
// told to end and is no error. A request over most bytes is refused, and the ones
// after it are answered.
func Serve(conn io.ReadWriter, most int, s Service) error {
	ctx, end := context.WithCancel(context.Background())
	p := &peer{conn: conn, service: s, running: map[uint32]context.CancelFunc{}}
	defer func() {
		end()
		done := make(chan struct{})
		go func() { p.calls.Wait(); close(done) }()
		select {
		case <-done:
		case <-time.After(settle):
		}
	}()

	in := bufio.NewReader(conn)
	for {
		h, err := readHead(in)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("reading from rta: %w", err)
		}
		if h.kind == Cancel || int64(h.size) > int64(most) {
			if err := skip(in, h.size); err != nil {
				return fmt.Errorf("reading from rta: %w", err)
			}
			if h.kind == Cancel {
				p.cancel(h.number)
			} else {
				p.answer(h, nil, fmt.Errorf("a request of %d bytes is over the %d this plugin takes", h.size, most))
			}
			continue
		}
		message, err := readMessage(in, h.size)
		if err != nil {
			return fmt.Errorf("reading from rta: %w", err)
		}
		p.start(ctx, h, message)
	}
}

// peer is one connection to rta, from the plugin's side.
type peer struct {
	service Service
	calls   sync.WaitGroup

	writing sync.Mutex
	conn    io.ReadWriter

	mu      sync.Mutex
	running map[uint32]context.CancelFunc
}

func (p *peer) start(ctx context.Context, h head, message []byte) {
	ctx, stop := context.WithCancel(ctx)
	p.mu.Lock()
	p.running[h.number] = stop
	p.mu.Unlock()
	p.calls.Go(func() {
		m, err := p.serve(ctx, h.kind, message)
		p.mu.Lock()
		delete(p.running, h.number)
		p.mu.Unlock()
		stop()
		p.answer(h, m, err)
	})
}

func (p *peer) cancel(number uint32) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if stop := p.running[number]; stop != nil {
		stop()
	}
}

func (p *peer) serve(ctx context.Context, kind Kind, message []byte) (proto.Message, error) {
	switch kind {
	case Describe:
		return ask(ctx, message, &rtav1.DescribeRequest{}, p.service.Describe)
	case Call:
		return ask(ctx, message, &rtav1.CallRequest{}, p.service.Call)
	case Prefill:
		return ask(ctx, message, &rtav1.PrefillRequest{}, p.service.Prefill)
	case Suggest:
		return ask(ctx, message, &rtav1.SuggestRequest{}, p.service.Suggest)
	}
	return nil, fmt.Errorf("a request of kind %d is none this plugin knows", kind)
}

func ask[Q, A proto.Message](ctx context.Context, message []byte, q Q, handle func(context.Context, Q) (A, error)) (proto.Message, error) {
	if err := proto.Unmarshal(message, q); err != nil {
		return nil, fmt.Errorf("the request does not read: %w", err)
	}
	return handle(ctx, q)
}

// answer writes what a request came to. What cannot be written is not said anywhere:
// rta has gone, and Serve's own read says so.
func (p *peer) answer(h head, m proto.Message, err error) {
	var frame []byte
	if err == nil {
		frame, err = encode(h.kind|Answer, h.number, m)
	}
	if err != nil {
		text := err.Error()
		frame, _ = sealed(append(make([]byte, headSize), text[:min(len(text), mostFault)]...), Fault, h.number)
	}
	p.writing.Lock()
	defer p.writing.Unlock()
	_, _ = p.conn.Write(frame)
}
