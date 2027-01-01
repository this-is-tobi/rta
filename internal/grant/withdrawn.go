package grant

import (
	"slices"
	"time"
)

// Withdrawn reports whether one of covering, the grants a call was let through on, stands no
// more: revoked since, come to its end, or held back by the environment that is switched on
// now (by.Active).
//
// For a call that is let through and then waits before it runs, on a store, a forward or a
// login. Its use is spent by then, so the gate cannot be asked again: a grant for one call
// would read as used up by the very call that used it. So what is asked is whether the grant
// is still there, and not whether it has room.
//
// The same grant issued again in the meantime stands for the one it replaced, whose consent it
// renews. Where the grants cannot be read this says yes, as the gate refuses then.
func Withdrawn(covering []Grant, by Caller) bool {
	if len(covering) == 0 {
		return false
	}
	all, verr := loadAll()
	if verr != nil {
		return true
	}
	all = withoutExpired(all, time.Now())
	return slices.ContainsFunc(covering, func(g Grant) bool {
		of := g.identity()
		return !insideActive(g, by) || !slices.ContainsFunc(all, func(held Grant) bool {
			id := held.identity()
			id.issued = of.issued
			return id == of
		})
	})
}
