package grant

import (
	"slices"
	"time"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// Lacking is what a call of c on records would go without, were it made now with grants to
// spend: the records none of them covers, and the grants that cover the others.
//
// **The gate's own arithmetic (allocate), and not a second reading of what a grant
// covers.** Asked record by record, a grant with one use left covers each of the two a
// call names, and the call is refused all the same: the use is spent on the first. What is
// counted once is counted once here as well, such as both ends of a rename under one
// folder.
//
// A pace that is used up is read as one that has room again. What it held back is waited
// for, and a grant beside it would let through what somebody said may go no faster.
//
// values are the arguments the call was made with, which say how many of records it acts
// on and how many only name where one goes (records). Where they name others than records
// does — the record of a call leaves out arguments that are too long for it — each of
// records is one the call acts on, which asks for a use too many rather than one too few.
func Lacking(c plugin.Capability, values map[string]any, records []string, grants []Grant, by Caller) (missing []string, covering []Grant) {
	c, values = naming(c, values, records)
	rested := slices.Clone(grants)
	for i := range rested {
		rested[i].Recent = nil
	}
	_, at, missing, _ := allocate(c, values, rested, by)
	for _, i := range at {
		covering = append(covering, grants[i])
	}
	return missing, covering
}

// naming is c and values for a call on records, where values are what a record of the call
// kept and may name others.
func naming(c plugin.Capability, values map[string]any, records []string) (plugin.Capability, map[string]any) {
	if slices.Equal(Scopes(c, values), records) {
		return c, values
	}
	const all = "records"
	return plugin.Capability{ID: c.ID, Scope: all}, map[string]any{all: records}
}

// Spend is what is left of grants once a call of c on records was let through, and which of
// them let it, or ok false where they do not. The arithmetic of the gate on grants in hand,
// and nothing is written: for who has to say of a call that waits what a grant about to be
// issued comes to, where ReserveNaming can only be asked of the ones that stand.
//
// grants are as Load gives them, the team's ceiling applied. values are as Lacking takes them.
func Spend(c plugin.Capability, values map[string]any, records []string, grants []Grant, by Caller) (left, covering []Grant, ok bool) {
	c, values = naming(c, values, records)
	now := time.Now()
	view, at := reachable(grants, by)
	tally, used, missing, _ := allocate(c, values, view, by)
	if len(missing) > 0 {
		return grants, nil, false
	}
	left = slices.Clone(grants)
	for i, n := range tally {
		g := &left[at[i]]
		g.Uses += n
		g.Recent = slices.Clone(g.Recent)
		g.mark(now, n)
	}
	return left, pick(view, used), true
}
