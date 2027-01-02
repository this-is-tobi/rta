package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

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
// a person, for its row (refusedRows), for a plugin. It holds its arguments for as long, and a
// client that hangs up on the HTTP transport cancels nothing, so calls sent and left piled up
// with no connection open, until the memory of a server that answers everybody was one
// client's.
//
// Counted before anything else is asked of a call, and a call past the bound is refused there,
// with nothing of it read. Keyed as the pace is (refusalKey): what one caller has under way
// takes no place from another.
type underway struct {
	calls, bytes int

	mu      sync.Mutex
	callers map[string]*share
}

// share is what one caller has under way.
type share struct{ calls, bytes int }

const (
	// mostUnderway leaves room for an agent that sends a few dozen reads at once beside the
	// calls it has before a person, of which six are questions (consent.MaxEach). At openRate
	// the last of that many waits for its turn for thirteen seconds, with rows of an ordinary
	// size.
	mostUnderway = 64
	// mostUnderwayBytes is what one request may weigh, so that a call that may be sent at all is
	// one that may be made, and many calls together hold no more than it does. The arguments are
	// held as they came and as they were read, which for a list of small values is some twenty
	// times the size.
	mostUnderwayBytes = maxRequestBody
)

func newUnderway(calls, bytes int) *underway {
	return &underway{calls: calls, bytes: bytes, callers: map[string]*share{}}
}

// begin counts a call of size bytes, until done. It is not to be made where why says so.
//
// A caller with nothing under way is never refused, whatever the call weighs: the hint is to
// wait for the others.
func (u *underway) begin(key string, size int) (done func(), why string) {
	u.mu.Lock()
	defer u.mu.Unlock()
	s := u.callers[key]
	switch {
	case s == nil:
		s = &share{}
		u.callers[key] = s
	case s.calls >= u.calls:
		return nil, fmt.Sprintf("%d calls of this client are under way, which is as many as may be at once", s.calls)
	case s.bytes+size > u.bytes:
		return nil, fmt.Sprintf("the calls of this client that are under way and this one hold more than %s of arguments, "+
			"which is as much as they may at once", format.Bytes(u.bytes))
	}
	s.calls++
	s.bytes += size
	return func() {
		u.mu.Lock()
		defer u.mu.Unlock()
		s.calls--
		s.bytes -= size
		if s.calls == 0 {
			delete(u.callers, key)
		}
	}, ""
}

// weight is how many bytes of p its client chose: the arguments, and whatever else it put in
// the call, which is held for as long.
func weight(p *sdk.CallToolParamsRaw) int {
	besides := *p
	besides.Arguments = nil
	raw, err := json.Marshal(besides)
	if err != nil {
		// What came as JSON goes back to it. Were it not to, it is not taken for nothing.
		return mostUnderwayBytes
	}
	return len(p.Arguments) + len(raw)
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
			done, why := opts.underway.begin(refusalKey(ctx, opts), weight(r.Params))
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
			// Counted: that there are too many is all it says, and it says it of each.
			opts.recordRefused(ctx, rec.Entry, rowCounted)
			return errResult(verr), nil
		}
	}
}
