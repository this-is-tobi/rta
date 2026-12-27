package consent

import (
	"context"
	"os"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/filelock"
)

// aGate is a gate with so many uses of a grant in it, none until one is issued.
type aGate struct {
	uses                    atomic.Int32
	looked, asked, refunded atomic.Int32
	// What happens as the gate is looked at, as it is asked, and as a use is given back.
	onMoved, onOpen, onRefund func()
}

func (g *aGate) Moved() bool {
	g.looked.Add(1)
	if g.onMoved != nil {
		g.onMoved()
	}
	return g.uses.Load() > 0
}

func (g *aGate) Open() (func(), bool) {
	g.asked.Add(1)
	if g.onOpen != nil {
		g.onOpen()
	}
	if g.uses.Add(-1) < 0 {
		g.uses.Add(1)
		return nil, false
	}
	return func() {
		if g.onRefund != nil {
			g.onRefund()
		}
		g.uses.Add(1)
		g.refunded.Add(1)
	}, true
}

// queueIsFree is whether nobody holds the queue at this moment.
func queueIsFree() bool {
	release, err := filelock.Acquire(Dir()+".lock", time.Minute, time.Millisecond, 0)
	if err != nil {
		return false
	}
	release()
	return true
}

// askAt is ask with g as the gate the call was refused by.
func askAt(t *testing.T, g Gate, c Call, wait time.Duration) *Parked {
	t.Helper()
	p := ask(t, c, wait)
	p.Gate = g
	return p
}

func TestAGrantLetsTheCallThatWaitsThrough(t *testing.T) {
	isolate(t)
	g := &aGate{}
	got := answerOf(t.Context(), askAt(t, g, aCall(), time.Minute))
	time.Sleep(2 * PollEvery)
	if g.asked.Load() != 0 {
		t.Error("the gate was asked with nothing issued since it said no")
	}
	g.uses.Store(2)
	if a := collected(t, got); !a.Allowed || !a.Granted || a.Answered || a.Gone || a.By != "" || a.Among != 1 {
		t.Fatalf("answered %+v, want a call let through by a grant and by nobody", a)
	}
	if left := g.uses.Load(); left != 1 {
		t.Errorf("%d uses are left of 2 after one call", left)
	}
	if waiting, err := Pending(); err != nil || len(waiting) != 0 {
		t.Errorf("the queue still holds %+v, %v", waiting, err)
	}
}

// Whoever answers has the last word on the call they answered: an answer that is there is
// what counts, a no and a yes alike, and the grant keeps its use for the next call.
func TestAnAnswerCountsBeforeAGrant(t *testing.T) {
	for name, allow := range map[string]bool{"a no": false, "a yes": true} {
		t.Run(name, func(t *testing.T) {
			isolate(t)
			g := &aGate{}
			p := askAt(t, g, aCall(), time.Minute)
			if err := Decide(p.Request.ID, allow, "test"); err != nil {
				t.Fatal(err)
			}
			g.uses.Store(1)
			// Asked before the answer is looked for, which is the order nothing promises.
			if a, passed := p.passGate(t.Context()); passed {
				t.Fatalf("a grant let the call through past the answer to it: %+v", a)
			}
			if a := p.Wait(t.Context()); a.Allowed != allow || a.Granted || !a.Answered || a.By != "test" {
				t.Errorf("answered %+v", a)
			}
			if left := g.uses.Load(); left != 1 {
				t.Errorf("%d uses are left of 1 that no call was to have", left)
			}
		})
	}
}

// The answer and the grant come at the same moment, over and over: the call goes on once, by
// the one that the use of the grant and the word to the person say it went on by.
func TestACallGoesOnByTheAnswerOrByTheGrant(t *testing.T) {
	isolate(t)
	next := distinct()
	by := map[bool]int{}
	for round := 0; round < 400 && (round < 100 || len(by) < 2); round++ {
		g := &aGate{}
		g.uses.Store(1)
		p := askAt(t, g, next(), time.Minute)
		var refused error
		var a Answer
		var passed bool
		var wg sync.WaitGroup
		wg.Go(func() { refused = Decide(p.Request.ID, true, "test") })
		wg.Go(func() { a, passed = p.passGate(t.Context()) })
		wg.Wait()
		if !passed {
			a = p.Wait(t.Context())
		}
		p.Close()
		if !a.Allowed {
			t.Fatalf("answered %+v", a)
		}
		if spent := g.uses.Load() == 0; a.Granted != spent || a.Granted != (refused != nil) {
			t.Fatalf("answered %+v with the use spent %v, and whoever approved was told %v", a, spent, refused)
		}
		by[a.Granted]++
	}
	if len(by) < 2 {
		t.Errorf("%d went on by the answer and %d by the grant, so one of the two was never first", by[false], by[true])
	}
}

// Identical calls are one question, so the grant lets through the one an approval would be
// for, and the others are told what became of it: each may ask the gate for itself.
func TestAGrantLetsTheNewestOfIdenticalCallsThrough(t *testing.T) {
	isolate(t)
	const sent = 5
	g := &aGate{}
	var got []chan Answer
	for range sent {
		got = append(got, answerOf(t.Context(), askAt(t, g, aCall(), time.Minute)))
	}
	g.uses.Store(sent)
	for i, ch := range got {
		a := collected(t, ch)
		if newest := i == sent-1; !a.Granted || a.Allowed != newest || a.Spent == newest || a.Answered || a.Gone || a.Among != sent {
			t.Errorf("call %d of %d was answered %+v", i+1, sent, a)
		}
	}
	if left := g.uses.Load(); left != sent-1 {
		t.Errorf("%d uses are left of %d after one question was settled", left, sent)
	}
}

// The call is sent again between the look that finds this one the newest and the queue being
// had, and the grant goes to the one whose client is still there.
func TestAGrantPassesOverACallSentAgainMeanwhile(t *testing.T) {
	isolate(t)
	g := &aGate{}
	g.uses.Store(1)
	first := askAt(t, g, aCall(), time.Minute)
	g.onMoved = func() { ask(t, aCall(), time.Minute) }
	if a, passed := first.passGate(t.Context()); passed || g.asked.Load() != 0 {
		t.Errorf("answered %+v, and the gate was asked %d times for a call that is not the newest", a, g.asked.Load())
	}
}

// What a gate reads and writes takes as long as the disk does, and every call of the process
// looks at its question meanwhile.
func TestNoOtherCallWaitsWhileTheGateIsAsked(t *testing.T) {
	isolate(t)
	g := &aGate{}
	g.uses.Store(1)
	g.onOpen = func() {
		if !sharedMu.TryLock() {
			t.Error("no other call can look at its question while the gate is asked for this one")
			return
		}
		sharedMu.Unlock()
		if queueIsFree() {
			t.Error("an answer could be given while the gate is asked")
		}
	}
	if a, passed := askAt(t, g, aCall(), time.Minute).passGate(t.Context()); !passed || !a.Allowed {
		t.Errorf("answered %+v", a)
	}
}

// A question that stays on the queue is still there to be answered, by the person and by
// nobody's grant.
func TestAQuestionThatCannotBeTakenGoesOnWaiting(t *testing.T) {
	isolate(t)
	g := &aGate{}
	g.uses.Store(1)
	p := askAt(t, g, aCall(), time.Minute)
	path := requestPath(p.Request.ID)
	g.onOpen = func() {
		if err := os.Rename(path, path+".aside"); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(path+"/in-the-way", 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if a, passed := p.passGate(t.Context()); passed || g.refunded.Load() != 1 {
		t.Fatalf("the wait ended with %+v, and the use was given back %d times", a, g.refunded.Load())
	}
	if err := os.RemoveAll(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(path+".aside", path); err != nil {
		t.Fatal(err)
	}
	g.uses.Store(0)
	if err := Decide(p.Request.ID, true, "test"); err != nil {
		t.Fatal(err)
	}
	if a := p.Wait(t.Context()); !a.Allowed || !a.Answered || a.Granted || a.By != "test" {
		t.Errorf("answered %+v, want the approval", a)
	}
}

// Every call that waits looks five times a second, and an agent sends as many as it likes: of
// those on one question one asks the gate.
func TestOnlyTheNewestOfIdenticalCallsAsksTheGate(t *testing.T) {
	isolate(t)
	quiet, asks := &aGate{}, &aGate{}
	var got []chan Answer
	for range 20 {
		got = append(got, answerOf(t.Context(), askAt(t, quiet, aCall(), time.Minute)))
	}
	newest := askAt(t, asks, aCall(), time.Minute)
	got = append(got, answerOf(t.Context(), newest))
	time.Sleep(PollEvery)
	before := quiet.looked.Load()
	time.Sleep(4 * PollEvery)
	if after := quiet.looked.Load(); after != before || asks.looked.Load() == 0 {
		t.Errorf("the calls that are not the newest looked at the gate %d times, and the newest %d", after-before, asks.looked.Load())
	}
	if err := Decide(newest.Request.ID, false, "test"); err != nil {
		t.Fatal(err)
	}
	for _, ch := range got {
		collected(t, ch)
	}
}

// The person is told that the grant lets the call through, so one issued as its time runs
// out does.
func TestAGrantOnTheLastSecondIsLookedFor(t *testing.T) {
	isolate(t)
	g := &aGate{}
	p := askAt(t, g, aCall(), time.Minute)
	p.Request.Deadline = time.Now()
	g.uses.Store(1)
	if a := p.giveUp(t.Context()); !a.Allowed || !a.Granted {
		t.Errorf("answered %+v", a)
	}
}

func TestAGrantRunsNothingForAClientThatIsGone(t *testing.T) {
	isolate(t)
	g := &aGate{}
	gone, hangUp := context.WithCancel(t.Context())
	hangUp()
	p := askAt(t, g, aCall(), time.Minute)
	g.uses.Store(1)
	if a := p.Wait(gone); a.Allowed || a.Granted {
		t.Errorf("answered %+v", a)
	}
	if left := g.uses.Load(); left != 1 {
		t.Errorf("%d uses are left of 1", left)
	}
}

// A question that something took off the queue may have been answered for another process,
// so the call does not go on by it, and what was spent for it is given back.
func TestAUseIsGivenBackWhereTheQuestionIsGone(t *testing.T) {
	isolate(t)
	g := &aGate{}
	older, p := askAt(t, g, aCall(), time.Minute), askAt(t, g, aCall(), time.Minute)
	if err := os.Remove(requestPath(p.Request.ID)); err != nil {
		t.Fatal(err)
	}
	g.uses.Store(1)
	for _, call := range []*Parked{p, older} {
		if a := call.Wait(t.Context()); a.Allowed || !a.Spent || !a.Granted || !a.Gone {
			t.Errorf("answered %+v", a)
		}
	}
	if left, back := g.uses.Load(), g.refunded.Load(); left != 1 || back != 1 {
		t.Errorf("%d uses are left of 1, given back %d times", left, back)
	}
}

// Giving a use back waits for the grants, and everybody who answers a call waits for the queue.
func TestAUseIsGivenBackWithTheQueueLetGo(t *testing.T) {
	for name, end := range map[string]func(*Parked, context.Context){
		"at a look":       func(p *Parked, ctx context.Context) { p.passGate(ctx) },
		"at the last one": func(p *Parked, ctx context.Context) { p.giveUp(ctx) },
	} {
		t.Run(name, func(t *testing.T) {
			isolate(t)
			g := &aGate{}
			g.uses.Store(1)
			g.onRefund = func() {
				if !queueIsFree() {
					t.Error("the queue is held while a use is given back")
				}
			}
			p := askAt(t, g, aCall(), time.Minute)
			if err := os.Remove(requestPath(p.Request.ID)); err != nil {
				t.Fatal(err)
			}
			end(p, t.Context())
			if back := g.refunded.Load(); back != 1 {
				t.Errorf("the use was given back %d times", back)
			}
		})
	}
}

// The grants of an answer are written before it, and a call that waits is let through by a
// grant: held, the queue settles nothing between the two, and the call goes on by the answer.
func TestNothingIsLetThroughWhileTheGrantsOfAnAnswerAreWritten(t *testing.T) {
	isolate(t)
	g := &aGate{}
	p := askAt(t, g, aCall(), time.Minute)
	got := answerOf(t.Context(), p)
	held, err := Hold(p.Request.ID, Patience)
	if err != nil {
		t.Fatal(err)
	}
	g.uses.Store(1)
	time.Sleep(3 * PollEvery)
	select {
	case a := <-got:
		t.Fatalf("the call went on before it was answered: %+v", a)
	default:
	}
	if err := held.Decide(p.Request.ID, true, "test"); err != nil {
		t.Fatal(err)
	}
	held.Release()
	held.Release()
	if a := collected(t, got); !a.Allowed || a.Granted || a.By != "test" {
		t.Errorf("answered %+v, want the approval", a)
	}
	if left := g.uses.Load(); left != 1 {
		t.Errorf("%d uses are left of the grant issued with the answer", left)
	}
	if _, err := Hold(p.Request.ID, Patience); err == nil {
		t.Error("the queue is held for an answer to a question that is gone")
	}
	if waiting, err := Pending(); err != nil || slices.ContainsFunc(waiting, func(r Request) bool { return r.ID == p.Request.ID }) {
		t.Errorf("the queue holds %+v, %v", waiting, err)
	}
}

// The lock of the queue is a lease, which a process that was stopped for a while has lost: whoever
// answers then is told that it counts. So it does, a no as well as a yes, and the use is given back.
func TestAnAnswerCountsThoughTheQueueWasLostMeanwhile(t *testing.T) {
	for _, allow := range []bool{false, true} {
		isolate(t)
		g := &aGate{}
		g.uses.Store(1)
		p := askAt(t, g, aCall(), time.Minute)
		g.onOpen = func() {
			g.onOpen = nil
			if err := os.Remove(Dir() + ".lock"); err != nil {
				t.Fatal(err)
			}
			if err := Decide(p.Request.ID, allow, "me"); err != nil {
				t.Fatal(err)
			}
		}
		if a := p.Wait(t.Context()); a.Allowed != allow || !a.Answered || a.Granted || a.By != "me" {
			t.Errorf("answered with %v while the gate was asked, the call heard %+v", allow, a)
		}
		if g.uses.Load() != 1 {
			t.Errorf("answered with %v, the grant has %d uses left, want the one it had", allow, g.uses.Load())
		}
	}
}
