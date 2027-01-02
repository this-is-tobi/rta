package mcp

import (
	"context"
	"fmt"
	"net/http"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// underway is how much each caller has under way: its calls from the moment they arrive until
// they are answered, and what they were sent with.
//
// **Every call waits somewhere that has no end of its own**: for its turn behind the pace, for
// a person, for its row (refusedRows), for a plugin. It holds what it was sent as for as long, and a
// client that hangs up on the HTTP transport cancels nothing, so calls sent and left piled up
// with no connection open, until the memory of a server that answers everybody was one
// client's.
//
// Counted before anything else is asked of a call, and a call past the bound is refused there,
// with nothing of it read. Keyed as the pace is (refusalKey): what one caller has under way
// takes no place from another.
type underway struct {
	calls int
	load  load

	mu      sync.Mutex
	callers map[string]*share
}

// share is what one caller has under way.
type share struct {
	calls int
	load  load
}

// load is what a call is held with: the bytes it was sent as, and the JSON values they are
// (valueCount).
type load struct{ bytes, values int }

const (
	// mostUnderway leaves room for an agent that sends a few dozen reads at once beside the
	// calls it has before a person, of which six are questions (consent.MaxEach). At openRate
	// the last of that many waits for its turn for thirteen seconds, with rows of an ordinary
	// size.
	mostUnderway = 64
)

// mostLoad is what one request may be, so that a call that may be sent at all is one that may be
// made, and many calls together hold no more than it does.
var mostLoad = load{bytes: maxRequestBody, values: maxValues}

func newUnderway(calls int, most load) *underway {
	return &underway{calls: calls, load: most, callers: map[string]*share{}}
}

// begin counts a call with what it is held with, until done. It is not to be made where why says
// so.
//
// A caller with nothing under way is never refused, whatever the call weighs: the hint is to
// wait for the others.
func (u *underway) begin(key string, with load) (done func(), why string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	s := u.callers[key]
	switch {
	case s == nil:
		s = &share{}
		u.callers[key] = s
	case s.calls >= u.calls:
		return nil, fmt.Sprintf("%d calls of this client are under way, which is as many as may be at once", s.calls)
	case s.load.bytes+with.bytes > u.load.bytes:
		return nil, fmt.Sprintf("the calls of this client that are under way and this one are more than %s as they were sent, "+
			"which is as much as they may be at once", format.Bytes(u.load.bytes))
	case s.load.values+with.values > u.load.values:
		return nil, fmt.Sprintf("the calls of this client that are under way and this one hold more than %d JSON values, "+
			"which is as many as they may at once", u.load.values)
	}
	s.calls++
	s.load.bytes += with.bytes
	s.load.values += with.values
	return func() {
		u.mu.Lock()
		defer u.mu.Unlock()
		s.calls--
		s.load.bytes -= with.bytes
		s.load.values -= with.values
		if s.calls == 0 {
			delete(u.callers, key)
		}
	}, ""
}

// loadHeader is how a call comes to be known by what it was sent with, in the one thing the SDK
// hands from a request to each call in it.
//
// **The SDK keeps a call as it was read, and shows it as it understood it**: a member that the
// protocol does not know and white space are held until the call is answered, and a handler is
// not given them. So a call is weighed where it is read.
const loadHeader = "Rta-Request-Load"

// toldIn puts l where loadOf finds it, in place of what a client put there.
func (l load) toldIn(h http.Header) { h.Set(loadHeader, fmt.Sprintf("%d %d", l.bytes, l.values)) }

// loadOf is what a call was sent with. One that came past whoever weighs them is taken for the
// largest there is, and not for nothing.
func loadOf(extra *sdk.RequestExtra) load {
	var l load
	if extra == nil {
		return mostLoad
	}
	if _, err := fmt.Sscanf(extra.Header.Get(loadHeader), "%d %d", &l.bytes, &l.values); err != nil {
		return mostLoad
	}
	return l
}

// weighed is a transport whose requests come with their load. The listener's do from
// bodyLimit.read, and this is for the one session of stdio.
//
// The SDK's own transport refuses a batch once the protocol has none, and is not told of the
// protocol through this. A batch is taken there whatever was agreed, each of its calls counted.
type weighed struct{ sdk.Transport }

func (t weighed) Connect(ctx context.Context) (sdk.Connection, error) {
	c, err := t.Transport.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return weighedConn{c}, nil
}

type weighedConn struct{ sdk.Connection }

func (c weighedConn) Read(ctx context.Context) (jsonrpc.Message, error) {
	msg, err := c.Connection.Read(ctx)
	if r, ok := msg.(*jsonrpc.Request); ok {
		var params valueCount
		params.add(r.Params)
		id, _ := r.ID.Raw().(string)
		told := http.Header{}
		load{bytes: len(r.Params) + len(id), values: params.n}.toldIn(told)
		r.Extra = &sdk.RequestExtra{Header: told}
	}
	return msg, err
}

// boundCalls refuses the calls of a caller that has too much under way (underway). ids is the
// capability of each tool that is offered.
func boundCalls(ids map[string]string, opts Options) sdk.Middleware {
	return func(next sdk.MethodHandler) sdk.MethodHandler {
		return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
			r, ok := req.(*sdk.CallToolRequest)
			if !ok || r.Params == nil {
				return next(ctx, method, req)
			}
			done, why := opts.underway.begin(refusalKey(ctx, opts), loadOf(r.Extra))
			if why == "" {
				defer done()
				return next(ctx, method, req)
			}
			name := agentlog.Clip(textclean.Terminal(r.Params.Name), maxClientName)
			id, offered := ids[r.Params.Name]
			if !offered {
				id = name
			}
			verr := view.Errorf("core.mcp.underway", "%s was not run: %s", name, why).
				WithHint("wait for the answers to the calls that were already sent, then send this one again")
			rec := row{Entry: agentlog.Entry{
				Cap: id, Tool: name, Auth: agentlog.Blocked,
				Agent: opts.Agent, Client: clientName(r), Credential: credentialName(ctx), Session: opts.Session,
			}}
			refusedBy(&rec, verr)
			// It is not counted with the others, and its row may wait as long as they do (refusedRows):
			// what was read of it is let go first.
			*r.Params = sdk.CallToolParamsRaw{}
			// Counted: that there are too many is all it says, and it says it of each.
			opts.recordRefused(ctx, rec.Entry, rowCounted)
			return errResult(verr), nil
		}
	}
}
