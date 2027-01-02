// Package turn lets work that takes much memory have it one call at a time, or a few.
//
// An MCP server answers calls side by side, and what one of them may hold is not what sixteen
// may: a laptop swapping, or a pod killed, over calls nobody chose to make at once. A plugin
// that can hold hundreds of megabytes for one answer has a Turn, and each such call waits for
// it.
package turn

import (
	"context"
	"runtime"
	"runtime/debug"
)

// Turn is held by as many calls at a time as it has places.
type Turn chan struct{}

// New is a turn of one place that nobody has.
func New() Turn { return Of(1) }

// Of is New, of so many places: for work of which a few calls at once may hold what each does.
func Of(places int) Turn { return make(Turn, places) }

// Take waits for the turn and returns its release: the memory the call took handed back to the
// system, then the turn. That is what holds the peak at one call's. Without it sixteen
// passphrase derivations (builtin/kv) taking turns still peaked at 551 MiB against 293 MiB for
// one alone, and a collection alone (runtime.GC) only some of the time: the freed 256 MiB
// stayed resident until the background scavenger came round, and once anything small was placed
// in it the next derivation was given fresh pages beside it. A few milliseconds against the
// derivation's few hundred.
//
// Only for a call that took handBack or more. Handing memory back collects first, and a
// collection costs what the whole process holds, whatever the call did: a store made at a lower
// work factor takes a megabyte, and paid for a walk of everything else to give that back.
//
// A call whose context ends while it waits gives its place up and returns ctx's error. The wait
// used to know nothing of the call: an MCP client that sent a burst of kv.list and then
// cancelled them, or closed its session, left every one queued, and each ran its derivation in
// turn, a second apiece, for nobody, while the calls behind them waited. Work already running
// is the caller's to stop; work that has not started need not start.
func (t Turn) Take(ctx context.Context) (release func(), err error) {
	select {
	case t <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	before := allocated()
	return func() {
		if allocated()-before >= handBack {
			debug.FreeOSMemory()
		}
		<-t
	}, nil
}

// handBack is how much a turn has to have allocated for its memory to be handed back at once:
// an eighth of what a passphrase derivation takes at age's own work factor.
const handBack = 32 << 20

// allocated is every byte this process has allocated so far, freed since or not. What other
// calls allocate meanwhile counts too, which at worst hands back a small turn's.
func allocated() uint64 {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	return m.TotalAlloc
}
