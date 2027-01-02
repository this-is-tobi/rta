package mcp

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/this-is-tobi/rta/internal/agentlog"
)

// maxSessions is how many sessions one bearer credential holds open at once on
// the HTTP listener. An agent client holds one, or one per window it runs.
const maxSessions = 16

// logLevels is what a client may name as one, by the protocol.
var logLevels = []string{"debug", "info", "notice", "warning", "error", "critical", "alert", "emergency"}

// limitSessions keeps each bearer credential to maxSessions sessions on the HTTP
// listener, closing its oldest before it opens one more.
//
// The SDK keeps a session until its client deletes it, and opening one is a
// single POST: 5000 initialize requests on one valid token took 0.8 s and held
// 64 MiB that nothing ever gave back (measured on `rta mcp serve --http`), so
// any holder of a credential, the least-privileged agent included, could
// exhaust the server's memory, and the backoff on failed attempts never saw it,
// the token being valid.
//
// Closed rather than refused: a client that crashed and came back owns the
// sessions it left behind, and turning it away over them would punish the wrong
// one. Counted per credential, so one holder's sessions never close another's.
// And no idle timeout (the SDK's SessionTimeout) on top: the cap already bounds
// what a credential holds, and a session closed under a client that is merely
// quiet costs that client a failed call wherever it does not open a new one on
// the 404, as the specification asks.
//
// **A session counts until it is gone, and one with a call under way is not
// closed for another.** Closing waits for the call, for as long as that takes, and
// a session that had left the count by then was held all the same: a credential
// whose sessions each had one had as many as it cared to open. Nor is the call
// ended to have the session gone: it may be half way through a change, and the
// client that waits for its answer did nothing but open its next window. So the
// one closed is the oldest with no call under way, and only a credential that has
// one in every session it may have is refused another, until one is answered.
//
// It runs inside the bearer check, which is what puts the credential on the
// request, and looks only at what opens a session: a POST that names none.
//
// **Counted from the moment it is asked for**, which is the order they are closed
// in too, and not once it is open. A client has its session as soon as the answer
// to its initialize is written, which is before the SDK's handler returns: counted
// then, on a loaded machine, the client's next session was counted first and the
// cap closed the second it had opened, and a burst of them was over the cap for as
// long as it took to count. So as many as are asked for at once and have no older
// one to close are refused as well: they would have closed each other.
func limitSessions(server *sdk.Server, next http.Handler) http.Handler {
	l := &sessionLimit{server: server, held: map[string][]*heldSession{}, calls: map[string]int{}}
	server.AddReceivingMiddleware(l.watch)
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodPost || req.Header.Get("Mcp-Session-Id") != "" {
			next.ServeHTTP(w, req)
			return
		}
		who := credentialOf(req)
		s, oldest, ok := l.admit(who)
		if !ok {
			w.Header().Set("Retry-After", "1")
			http.Error(w, fmt.Sprintf("this credential has %d sessions, the most one may have, and a call under way in each: "+
				"wait for one to be answered", maxSessions), http.StatusTooManyRequests)
			return
		}
		defer l.answered(who, s)
		if oldest != nil {
			_ = oldest.Close()
		}
		next.ServeHTTP(w, req.WithContext(context.WithValue(req.Context(), heldKey{}, s)))
	})
}

// sessionLimit is the sessions limitSessions counts.
type sessionLimit struct {
	server *sdk.Server

	mu    sync.Mutex
	held  map[string][]*heldSession // credential → its sessions, as they were asked for
	calls map[string]int            // session → its calls under way
}

// heldSession is a session from the request that asks for it until it is gone.
type heldSession struct {
	// id is empty until the SDK has one.
	id string
	// open is whether its initialize has been answered, and it can be closed.
	open bool
	// closing is set once it is chosen to be closed, for one other session and no more.
	// It is counted until it is gone all the same: a call may have come in between.
	closing bool
}

// heldKey is where the context of a session, which is the one of the request that
// opened it, holds its heldSession.
type heldKey struct{}

// watch learns which session a request opened, and counts the calls under way in each.
// What else a client asks for is answered at once, or is a stream that closing ends.
//
// **What a session keeps of its client until it ends is what opened it**, which
// maxOpening bounds, and nothing of what is sent later: the SDK holds on to what comes with
// the word that the client is ready, where nothing is meant to, and to whatever is named as a
// log level. Each could be as large as a call, and what is held for a call is given back.
func (l *sessionLimit) watch(next sdk.MethodHandler) sdk.MethodHandler {
	return func(ctx context.Context, method string, req sdk.Request) (sdk.Result, error) {
		switch r := req.(type) {
		case *sdk.ServerRequest[*sdk.InitializeParams]:
			if s, ok := ctx.Value(heldKey{}).(*heldSession); ok {
				l.set(func() { s.id = r.Session.ID() })
				defer l.set(func() { s.open = true })
			}
		case *sdk.ServerRequest[*sdk.InitializedParams]:
			r.Params = &sdk.InitializedParams{}
		case *sdk.ServerRequest[*sdk.SetLoggingLevelParams]: //nolint:staticcheck // on its way out of the protocol, and still answered
			if !slices.Contains(logLevels, string(r.Params.Level)) {
				return nil, &jsonrpc.Error{Code: jsonrpc.CodeInvalidParams, Message: fmt.Sprintf("no such log level: use one of %v", logLevels)}
			}
		case *sdk.ServerRequest[*sdk.ReadResourceParams]:
			// There is no resource, which the SDK says with all of the address that was asked for. Of
			// some characters it makes six, so the answer held far more than was reckoned for its request.
			r.Params.URI = agentlog.Clip(r.Params.URI, maxClientName)
		case *sdk.CallToolRequest:
			id := r.Session.ID()
			l.set(func() { l.calls[id]++ })
			defer l.set(func() {
				if l.calls[id]--; l.calls[id] == 0 {
					delete(l.calls, id)
				}
			})
		}
		return next(ctx, method, req)
	}
}

func (l *sessionLimit) set(what func()) {
	l.mu.Lock()
	defer l.mu.Unlock()
	what()
}

// admit counts one more session of who, and returns the one to close first where that is
// one too many: the oldest that is open and has no call under way. With none to close,
// the new one is refused.
func (l *sessionLimit) admit(who string) (s *heldSession, oldest *sdk.ServerSession, ok bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	live := map[string]*sdk.ServerSession{}
	for ss := range l.server.Sessions() {
		live[ss.ID()] = ss
	}
	held := slices.DeleteFunc(l.held[who], func(s *heldSession) bool { return s.id != "" && live[s.id] == nil })
	l.held[who] = held
	if len(held) >= maxSessions {
		i := slices.IndexFunc(held, func(s *heldSession) bool { return s.open && !s.closing && l.calls[s.id] == 0 })
		if i < 0 {
			return nil, nil, false
		}
		held[i].closing, oldest = true, live[held[i].id]
	}
	s = &heldSession{}
	l.held[who] = append(held, s)
	return s, oldest, true
}

// answered is the end of the request that asked for s, which is not counted any more where
// that opened none: the SDK has closed a session with no initialize by then.
func (l *sessionLimit) answered(who string, s *heldSession) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if s.id == "" {
		l.held[who] = slices.DeleteFunc(l.held[who], func(o *heldSession) bool { return o == s })
	}
}
