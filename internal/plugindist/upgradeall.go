package plugindist

import (
	"context"
	"slices"

	"github.com/this-is-tobi/rta/pkg/view"
)

// UpgradeOutcome is what a sweep did about one plugin. Exactly one of the
// four shapes is true of it: Problem is set and nothing was attempted past
// the failure, Widenings is set and it was refused before anything landed,
// Older is set and it was held before anything was fetched, or the embedded
// Upgraded says what happened — UpToDate, or moved with a Diff.
type UpgradeOutcome struct {
	Upgraded
	Problem *view.Error
}

// Skipped reports whether the plugin was held back: upgrading it would widen
// what it may do, or move it back. A sweep agrees to no older version, so an
// Older outcome of one is always a hold.
func (o UpgradeOutcome) Skipped() bool { return len(o.Widenings) > 0 || o.Older }

// UpgradeAll upgrades every plugin rta has a record of, or every one that came
// from index when index is not empty, and reports one outcome per plugin in
// name order.
//
// **The candidate set is the lock, never Outdated().** Outdated compares what was
// recorded against manifest claims, and knows another build under an unchanged
// version number only where the record says what was downloaded, which an older rta
// did not write. Picking candidates that way would make a sweep skip precisely the
// event upgrade exists to catch — the same publisher, the same version string,
// different bytes and a wider declaration. So each is gone through, and what an index
// has nothing newer of is held to its claims without a download (unchanged).
//
// Every upgrade is guarded: one that would hand a plugin more than the
// operator last agreed to is refused before its bytes land, and reported. A
// sweep is the one place nobody is reading the declaration diff as it goes,
// which is exactly why the diff has to be able to stop it. Nor does a sweep
// move a plugin back: an index claiming an older version is held, and naming
// the plugin is how somebody agrees to it.
//
// One plugin's failure never ends the run — the rule Manifests and LoadInto
// already follow, applied to an action rather than a listing. An index
// detached months ago must not be why the other nine went un-upgraded.
//
// over is told, before each of them, how many are done; nil is nobody.
func UpgradeAll(ctx context.Context, index string, over func(done, of int)) []UpgradeOutcome {
	return upgradeAll(ctx, index, false, over)
}

// PreviewUpgradeAll is UpgradeAll without the durable writes: every fetch,
// every launch, every verdict, and nothing recorded.
func PreviewUpgradeAll(ctx context.Context, index string, over func(done, of int)) []UpgradeOutcome {
	return upgradeAll(ctx, index, true, over)
}

func upgradeAll(ctx context.Context, index string, dryRun bool, over func(done, of int)) []UpgradeOutcome {
	var out []UpgradeOutcome
	// ReadLock sorts by name, so the report's order is the operator's own
	// alphabetical one rather than whatever order the file happens to hold.
	entries := slices.DeleteFunc(ReadLock(), func(e LockEntry) bool { return index != "" && e.Index != index })
	if over == nil {
		over = func(int, int) {}
	}
	for _, e := range entries {
		// Each of them comes to one outcome.
		over(len(out), len(entries))
		up, verr := upgrade(ctx, e.Name, dryRun, true, "")
		if verr != nil && (len(up.Widenings) > 0 || up.Older) {
			// A refusal by the guard, not a failure: the run did what it was
			// asked to and the answer was no. Carrying the *view.Error along
			// too would put it in the failure column of every report that
			// tells the two apart by looking.
			out = append(out, UpgradeOutcome{Upgraded: up})
			continue
		}
		if verr != nil {
			out = append(out, UpgradeOutcome{
				Upgraded: Upgraded{Report: Report{Name: e.Name, Version: e.Version, Index: e.Index}},
				Problem:  verr})
			continue
		}
		out = append(out, UpgradeOutcome{Upgraded: up})
	}
	return out
}
