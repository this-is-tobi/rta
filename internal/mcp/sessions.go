package mcp

import (
	"cmp"
	"net/http"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/modelcontextprotocol/go-sdk/auth"
	sdk "github.com/modelcontextprotocol/go-sdk/mcp"
)

// maxSessions is how many sessions one bearer credential holds open at once on
// the HTTP listener. An agent client holds one, or one per window it runs.
const maxSessions = 16

// limitSessions keeps each bearer credential to maxSessions open sessions on the
// HTTP listener, closing its oldest when it opens one more.
//
// The SDK keeps a session until its client deletes it, and opening one is a
// single POST: 5000 initialize requests on one valid token took 0.8 s and held
// 64 MiB that nothing ever gave back (measured on `rta mcp serve --http`), so
// any holder of a credential, the least-privileged agent included, could
// exhaust the server's memory, and the backoff on failed attempts never saw it,
// the token being valid.
//
// Closed, never refused: a client that crashed and came back owns the sessions
// it left behind, and turning it away over them would punish the wrong one.
// Counted per credential, so one holder's sessions never close another's. And
// no idle timeout (the SDK's SessionTimeout) on top: the cap already bounds what
// a credential holds, and a session closed under a client that is merely quiet
// costs that client a failed call wherever it does not open a new one on the
// 404, as the specification asks.
//
// It runs inside the bearer check, which is what puts the credential on the
// request, and looks only at what opens a session: a POST that names none. The
// session is counted once the SDK has opened it, from the header it answers
// with, so a burst of them is cut back to the cap as each one lands.
//
// **Oldest is the first asked for, not the first counted.** A client has its
// session as soon as the answer to its initialize is written, which is before
// the SDK's handler returns and this one counts it, so on a loaded machine the
// client's next session opened and was counted first: counted in that order,
// the cap closed the second session a credential had opened and kept the first.
// Each opening is stamped as it arrives, before the SDK sees it, and the oldest
// is the lowest stamp.
//
// **What is still live is read under the lock.** Read before it, a session that
// another opening counted while this one waited for the lock looked closed, and
// was dropped from the count: never counted again, it was never closed either,
// and a credential that opened its sessions all at once held more than the cap,
// one more each time the race was lost.
func limitSessions(server *sdk.Server, next http.Handler) http.Handler {
	type opening struct {
		id    string
		stamp uint64
	}
	var (
		arrived atomic.Uint64
		mu      sync.Mutex
		opened  = map[string][]opening{} // credential → its sessions, by stamp
	)
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodPost || req.Header.Get("Mcp-Session-Id") != "" {
			next.ServeHTTP(w, req)
			return
		}
		stamp := arrived.Add(1)
		next.ServeHTTP(w, req)
		id := w.Header().Get("Mcp-Session-Id")
		if id == "" {
			return
		}
		var who string
		if info := auth.TokenInfoFromContext(req.Context()); info != nil {
			who = info.UserID
		}
		mu.Lock()
		live := map[string]*sdk.ServerSession{}
		for ss := range server.Sessions() {
			live[ss.ID()] = ss
		}
		held := opened[who]
		at, _ := slices.BinarySearchFunc(held, stamp, func(o opening, stamp uint64) int { return cmp.Compare(o.stamp, stamp) })
		held = slices.DeleteFunc(slices.Insert(held, at, opening{id, stamp}), func(o opening) bool { return live[o.id] == nil })
		var oldest []opening
		if over := len(held) - maxSessions; over > 0 {
			oldest, held = slices.Clone(held[:over]), held[over:]
		}
		opened[who] = held
		mu.Unlock()
		for _, o := range oldest {
			_ = live[o.id].Close()
		}
	})
}
