package agent

import (
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/filelock"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// severalWithAnAnswer is the answers that issue more than one grant, to a call that names two
// records and that both of the role's lines are about.
func severalWithAnAnswer(t *testing.T, test func(t *testing.T, id string, answer map[string]any)) {
	t.Helper()
	for name, values := range map[string]map[string]any{
		"grants": {"ttl": "15m"},
		"a role": {"role": "dev"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ownRole(t, roleSetup(t), "  dev:\n    grants:\n      - kv.rename prod/db\n      - kv.rename scratch/db\n")
				id := parkedAs(t, "claude", "", "kv.rename", "prod/db", "scratch/db")
				answer := map[string]any{"id": id}
				for k, v := range values {
					answer[k] = v
				}
				test(t, id, answer)
			})
		})
	}
}

// inUse is the grants as another process has them that is writing them: on the lease the grants
// have, since one that is renewed at the pace of a longer lease looks abandoned to who waits.
func inUse(t *testing.T) (letGo func()) {
	t.Helper()
	release, err := filelock.Acquire(filepath.Join(paths.Data(), "grants.json.lock"), 5*time.Second, filelock.DefaultRetry, filelock.DefaultTimeout)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	return release
}

// An approval that waits for the grants holds nobody up meanwhile: another call is asked about
// and answered at once. It had the queue from before the first grant, and waited for the lock of
// the grants again for each.
func TestNoCallWaitsForTheGrantsOfAnApproval(t *testing.T) {
	severalWithAnAnswer(t, func(t *testing.T, id string, answer map[string]any) {
		letGo := inUse(t)
		approved := make(chan error, 1)
		go func() {
			_, err := run(t, "agent.approve", answer)
			approved <- err
		}()
		// It has got as far as it can.
		synctest.Wait()

		began := time.Now()
		other := parkedAs(t, "cursor", "", "kv.get", "db-password")
		if err := consent.Decide(other, false, "test"); err != nil {
			t.Error(err)
		}
		if took := time.Since(began); took != 0 {
			t.Errorf("another call was asked about and answered after %s", took)
		}
		letGo()
		if err := <-approved; err != nil {
			t.Fatal(err)
		}
		if grants, verr := grant.Load(); verr != nil || len(grants) != 2 {
			t.Errorf("grants = %+v, %v — want both", grants, verr)
		}
		if _, waits := consent.Find(id); waits {
			t.Error("the call was not answered")
		}
	})
}

// Where the grants stay in use, nothing has been done by the time that is known: no grant
// stands and the call still waits, so the same command can be run again. The person waited once
// and not once for each grant.
func TestAnApprovalWhoseGrantsStayInUseDoesNothing(t *testing.T) {
	severalWithAnAnswer(t, func(t *testing.T, id string, answer map[string]any) {
		letGo := inUse(t)
		began := time.Now()
		v, err := run(t, "agent.approve", answer)
		took := time.Since(began)
		if ve := view.AsError(err, ""); err == nil || ve.Code != "core.grant.lock" || !strings.HasPrefix(ve.Hint, "nothing was issued") {
			t.Fatalf("answered %+v, %v — want core.grant.lock, and that nothing was issued", v, err)
		}
		if took > 3*time.Second {
			t.Errorf("it took %s, longer than one wait for the grants", took)
		}
		if grants, verr := grant.Load(); verr != nil || len(grants) != 0 {
			t.Errorf("grants = %+v, %v — want none", grants, verr)
		}
		if _, waits := consent.Find(id); !waits {
			t.Error("the call no longer waits, and nobody was told that it was answered")
		}
		letGo()
		if _, err := run(t, "agent.approve", answer); err != nil {
			t.Errorf("run again: %v", err)
		}
	})
}

// The wait for the grants is one more in which the call can go away, and no grant is issued in
// answer to one that has.
func TestNoGrantIsIssuedForACallThatLeftWhileTheGrantsWereInUse(t *testing.T) {
	severalWithAnAnswer(t, func(t *testing.T, id string, answer map[string]any) {
		letGo := inUse(t)
		approved := make(chan error, 1)
		go func() {
			_, err := run(t, "agent.approve", answer)
			approved <- err
		}()
		synctest.Wait()
		if err := consent.Decide(id, false, "test"); err != nil {
			t.Fatal(err)
		}
		letGo()
		if err := <-approved; err == nil || view.AsError(err, "").Code != "agent.request.unknown" {
			t.Errorf("it says %v, want agent.request.unknown", err)
		}
		if grants, verr := grant.Load(); verr != nil || len(grants) != 0 {
			t.Errorf("grants = %+v, %v — want none", grants, verr)
		}
		// Neither lock is left behind by an approval that was refused with both.
		if !grant.Unlocked() {
			t.Error("the grants are still held")
		}
		held, err := consent.Hold(parkedAs(t, "claude", "", "kv.get", "db-password"), consent.Patience)
		if err != nil {
			t.Fatal(err)
		}
		held.Release()
	})
}

// Nor does anybody wait for the queue of an approval: while that is in use, whoever needs the
// grants has them in a moment. They were held for as long as the queue was waited for, which is
// longer than anybody waits for them: a counted call and a revoke were refused, and the use that a
// failed call gave back stayed spent, for a call that never ran.
func TestNobodyIsRefusedTheGrantsWhileAnApprovalWaitsForTheQueue(t *testing.T) {
	reads := plugin.Capability{ID: "kv.get", Safety: plugin.Read, NeedsGrant: true, Scope: "key", Inputs: []plugin.Field{{Name: "key"}}}
	severalWithAnAnswer(t, func(t *testing.T, id string, answer map[string]any) {
		now := time.Now()
		if verr := grant.Issue(grant.Grant{Target: "kv.get", Scope: "token", Agent: "other", MaxUses: 2, Issued: now, Expires: now.Add(time.Hour)}, true); verr != nil {
			t.Fatal(verr)
		}
		spend := func() (func(), *view.Error) {
			return grant.Reserve(reads, map[string]any{"key": "token"}, grant.Caller{Agent: "other"})
		}
		giveBack, verr := spend()
		if verr != nil {
			t.Fatal(verr)
		}
		queue, err := consent.Hold(id, consent.Patience)
		if err != nil {
			t.Fatal(err)
		}
		approved := make(chan error, 1)
		go func() {
			_, err := run(t, "agent.approve", answer)
			approved <- err
		}()
		// It has the grants, and waits for the queue.
		synctest.Wait()
		var others sync.WaitGroup
		for what, do := range map[string]func() *view.Error{
			"a use given back": func() *view.Error { giveBack(); return nil },
			"a counted call":   func() *view.Error { _, verr := spend(); return verr },
			"a revoke": func() *view.Error {
				return grant.Mutate(func(all []grant.Grant) ([]grant.Grant, bool) { return all, true })
			},
		} {
			others.Go(func() {
				began := time.Now()
				if verr := do(); verr != nil {
					t.Errorf("%s is refused: %v", what, verr)
				}
				if took := time.Since(began); took > time.Second {
					t.Errorf("%s took %s", what, took)
				}
			})
		}
		others.Wait()
		uses := -1
		if verr := grant.Mutate(func(all []grant.Grant) ([]grant.Grant, bool) { uses = all[0].Uses; return all, false }); verr != nil || uses != 1 {
			t.Errorf("%d uses are spent, %v, want the one of the call that ran", uses, verr)
		}
		// Late, and within what the queue is waited for.
		time.Sleep(consent.Patience - time.Second - time.Since(now))
		queue.Release()
		if err := <-approved; err != nil {
			t.Error(err)
		}
	})
}

// Where the queue stays in use nothing has been done either, after the wait it always had: no
// grant stands, neither lock is left behind, and the call still waits.
func TestAnApprovalWhoseQueueStaysInUseDoesNothing(t *testing.T) {
	severalWithAnAnswer(t, func(t *testing.T, id string, answer map[string]any) {
		queue, err := consent.Hold(id, consent.Patience)
		if err != nil {
			t.Fatal(err)
		}
		began := time.Now()
		v, err := run(t, "agent.approve", answer)
		took := time.Since(began)
		if ve := view.AsError(err, ""); err == nil || ve.Code != "agent.approve.failed" || !strings.HasPrefix(ve.Message, "the request queue is busy: ") {
			t.Errorf("answered %+v, %v, want that the queue is busy", v, err)
		}
		if took < consent.Patience-time.Second/2 || took > consent.Patience+time.Second/2 {
			t.Errorf("it gave up after %s, want about %s", took, consent.Patience)
		}
		if grants, verr := grant.Load(); verr != nil || len(grants) != 0 || !grant.Unlocked() {
			t.Errorf("grants = %+v, %v, free %v, want none, and free", grants, verr, grant.Unlocked())
		}
		queue.Release()
		if _, waits := consent.Find(id); !waits {
			t.Error("the call no longer waits, and nobody was told that it was answered")
		}
		if _, err := run(t, "agent.approve", answer); err != nil {
			t.Errorf("run again: %v", err)
		}
	})
}

// Two approvals that each have to wait for both, for longer than one try, come through one after
// the other.
func TestTwoApprovalsWithGrantsDoNotWaitForEachOther(t *testing.T) {
	severalWithAnAnswer(t, func(t *testing.T, id string, answer map[string]any) {
		other := map[string]any{"id": parkedAs(t, "claude", "", "kv.rename", "scratch/db", "prod/db"), "ttl": "15m"}
		held, err := consent.Hold(id, consent.Patience)
		if err != nil {
			t.Fatal(err)
		}
		done := make(chan error, 2)
		for _, values := range []map[string]any{answer, other} {
			go func() {
				_, err := run(t, "agent.approve", values)
				done <- err
			}()
		}
		time.Sleep(4 * (queueTry + queuePause))
		held.Release()
		for range 2 {
			if err := <-done; err != nil {
				t.Error(err)
			}
		}
	})
}

// By the time the call is answered the grants are free again: a call that goes on by one with a
// number of uses takes its use under the same lock.
func TestTheGrantsAreLetGoBeforeTheCallIsAnswered(t *testing.T) {
	severalWithAnAnswer(t, func(t *testing.T, _ string, answer map[string]any) {
		decided, free := decide, false
		t.Cleanup(func() { decide = decided })
		decide = func(held *consent.Held, id string, allow bool, by string) error {
			free = grant.Unlocked()
			return decided(held, id, allow, by)
		}
		if _, err := run(t, "agent.approve", answer); err != nil || !free {
			t.Errorf("the grants are free as the call is answered: %v, %v", free, err)
		}
	})
}
