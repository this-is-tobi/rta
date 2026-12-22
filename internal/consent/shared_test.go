package consent

import (
	"context"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"
)

// ask parks c for the test's lifetime.
func ask(t *testing.T, c Call, wait time.Duration) *Parked {
	t.Helper()
	p, err := Ask(c, wait)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

// answerOf waits for p's answer in the background, so that several calls wait at
// once as they do behind a server.
func answerOf(ctx context.Context, p *Parked) chan Answer {
	got := make(chan Answer, 1)
	go func() { got <- p.Wait(ctx); p.Close() }()
	return got
}

func collected(t *testing.T, got chan Answer) Answer {
	t.Helper()
	select {
	case a := <-got:
		return a
	case <-time.After(20 * time.Second):
		t.Fatal("a call is still waiting for an answer that was given")
		return Answer{}
	}
}

// An agent retrying a parked call asked the same question again, up to the
// queue's cap. Inside one process the retry joins the first question: one row,
// whatever the number of calls behind it.
func TestARetryOfAParkedCallJoinsTheSameQuestion(t *testing.T) {
	isolate(t)
	first, second := ask(t, aCall(), time.Minute), ask(t, aCall(), time.Minute)
	if second.Request.ID != first.Request.ID {
		t.Fatalf("the retry parked a second question: %s and %s", first.Request.ID, second.Request.ID)
	}
	if first.Joined || !second.Joined {
		t.Errorf("joined: first %v, second %v; want the retry alone", first.Joined, second.Joined)
	}
	if waiting, _ := Pending(); len(waiting) != 1 {
		t.Fatalf("%d questions waiting, want 1", len(waiting))
	}
	other := aCall()
	other.Scopes = []string{"another"}
	if third := ask(t, other, time.Minute); third.Request.ID == first.Request.ID {
		t.Fatal("a different call joined the first question")
	}
}

// One server can answer several clients, and the same call from two of them is not
// one client's retry: each is asked about, and answered, on its own.
func TestTheSameCallWithAnotherCredentialIsAnotherQuestion(t *testing.T) {
	isolate(t)
	from := func(credential string) Call {
		c := aCall()
		c.Credential = credential
		return c
	}
	alice, bob, retried := ask(t, from("alice"), time.Minute), ask(t, from("bob"), time.Minute), ask(t, from("alice"), time.Minute)
	if bob.Joined || bob.Request.ID == alice.Request.ID {
		t.Fatal("the call of one credential joined the question of another")
	}
	if !retried.Joined || retried.Request.ID != alice.Request.ID {
		t.Fatal("a credential's retry did not join its own question")
	}
	if alice.Request.Credential != "alice" || bob.Request.Credential != "bob" {
		t.Errorf("the questions say %q and %q asked", alice.Request.Credential, bob.Request.Credential)
	}
	if err := Decide(bob.Request.ID, true, "test"); err != nil {
		t.Fatal(err)
	}
	if a := bob.Wait(t.Context()); !a.Allowed || a.Among != 1 {
		t.Fatalf("the approved credential got %+v", a)
	}
	if _, waiting := Find(alice.Request.ID); !waiting {
		t.Fatal("an answer to one credential took the question of the other off the queue")
	}
}

// A no is about the call and not about one sending of it: every identical call
// that waits is refused by it, and the last one out leaves nothing behind.
func TestADenialRefusesEveryIdenticalCall(t *testing.T) {
	isolate(t)
	first, second := ask(t, aCall(), time.Minute), ask(t, aCall(), time.Minute)
	if err := Decide(first.Request.ID, false, "test"); err != nil {
		t.Fatal(err)
	}
	for i, p := range []*Parked{first, second} {
		if a := p.Wait(t.Context()); !a.Answered || a.Allowed || a.Spent {
			t.Fatalf("call %d got %+v, want the denial", i+1, a)
		}
		p.Close()
		if _, err := os.Stat(requestPath(p.Request.ID)); (err == nil) != (i == 0) {
			t.Fatalf("after call %d left, the question on disk: %v", i+1, err)
		}
	}
}

// One yes is one call. The newest reads it, because a client that gave up on its
// first try and sent the call again is reading the last one; the others are told
// the approval was used, which is neither a no nor silence.
func TestAnApprovalReleasesTheNewestIdenticalCallAndNoOther(t *testing.T) {
	isolate(t)
	var parked []*Parked
	var got []chan Answer
	for range 5 {
		p := ask(t, aCall(), time.Minute)
		parked, got = append(parked, p), append(got, answerOf(t.Context(), p))
	}
	if err := Decide(parked[0].Request.ID, true, "test"); err != nil {
		t.Fatal(err)
	}
	for i, c := range got {
		a, newest := collected(t, c), i == len(got)-1
		if !a.Answered || a.Allowed != newest || a.Spent == newest || a.By != "test" || a.Among != 5 {
			t.Errorf("call %d of %d got %+v, want the newest allowed and the others told it is spent, of 5", i+1, len(got), a)
		}
	}
	for _, path := range []string{requestPath(parked[0].Request.ID), decisionPath(parked[0].Request.ID)} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("%s outlived the call it released", path)
		}
	}
}

// A call whose client went away reads no answer, so the approval passes it over.
func TestAnApprovalPassesOverACallWhoseClientIsGone(t *testing.T) {
	isolate(t)
	first, second, newest := ask(t, aCall(), time.Minute), ask(t, aCall(), time.Minute), ask(t, aCall(), time.Minute)
	gone, hangUp := context.WithCancel(t.Context())
	hangUp()
	if err := Decide(first.Request.ID, true, "test"); err != nil {
		t.Fatal(err)
	}
	if a := collected(t, answerOf(gone, newest)); a.Allowed || a.Answered {
		t.Fatalf("the call nobody reads got %+v, want nothing", a)
	}
	older := answerOf(t.Context(), first)
	if a := collected(t, answerOf(t.Context(), second)); !a.Allowed {
		t.Fatalf("the newest call still waiting got %+v, want the approval", a)
	}
	if a := collected(t, older); !a.Spent {
		t.Fatalf("the oldest call got %+v, want it spent", a)
	}
}

// Asking again asks the person again, from the moment the approval is taken: a
// call that joined the question while the calls it left behind were still being
// told would have read an answer that was used.
func TestACallSentAfterTheApprovalIsUsedIsAskedAboutAnew(t *testing.T) {
	isolate(t)
	first, second := ask(t, aCall(), time.Minute), ask(t, aCall(), time.Minute)
	if err := Decide(first.Request.ID, true, "test"); err != nil {
		t.Fatal(err)
	}
	if a := second.Wait(t.Context()); !a.Allowed {
		t.Fatalf("the newest call got %+v", a)
	}
	again := ask(t, aCall(), time.Minute)
	if again.Joined || again.Request.ID == first.Request.ID {
		t.Fatalf("a call sent after the approval was used joined the question it answered")
	}
	if waiting, _ := Pending(); len(waiting) != 1 || waiting[0].ID != again.Request.ID {
		t.Fatalf("the queue holds %+v, want the new question alone", waiting)
	}
	if a := first.Wait(t.Context()); !a.Spent {
		t.Fatalf("the call left behind got %+v, want it spent", a)
	}
	first.Close()
	if _, ok := Find(again.Request.ID); !ok {
		t.Fatal("the last call of the used question took the new one off the queue")
	}
}

// The person said yes and nobody was there: the one who approved was told the
// call was released, so what became of it is not "nobody answered".
func TestAnApprovalNobodyIsLeftToTakeIsReportedAsUnused(t *testing.T) {
	isolate(t)
	p := ask(t, aCall(), time.Minute)
	gone, hangUp := context.WithCancel(t.Context())
	hangUp()
	if err := Decide(p.Request.ID, true, "test"); err != nil {
		t.Fatal(err)
	}
	if a := p.Wait(gone); a.Allowed || !a.Unused || a.By != "test" {
		t.Fatalf("got %+v, want an approval that ran nothing", a)
	}
}

// An answer and the last caller leaving are settled one after the other. Between
// them they could cross: the asker looked, found nothing and removed the
// question, while the answer to it was being written, and the person was told a
// call was released that nobody was waiting on.
func TestAnAnswerAndTheLastCallerLeavingNeverCross(t *testing.T) {
	isolate(t)
	for i := range 60 {
		c := aCall()
		c.Scopes = []string{fmt.Sprintf("record-%d", i)}
		p, err := Ask(c, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		ctx, hangUp := context.WithCancel(t.Context())
		got := answerOf(ctx, p)
		decided := make(chan error, 1)
		go func() { decided <- Decide(p.Request.ID, true, "test") }()
		time.Sleep(time.Duration(i%6) * 100 * time.Microsecond)
		hangUp()
		derr, a := <-decided, collected(t, got)
		if (derr == nil) != (a.Allowed || a.Unused) {
			t.Fatalf("round %d: the person was told %v and the call got %+v", i, derr, a)
		}
	}
}

// Every call shares the question's deadline, and an approval on the last second is
// for the newest: an older call that looks first is not told nobody answered.
func TestAnApprovalOnTheLastSecondIsNotReadAsSilence(t *testing.T) {
	isolate(t)
	// Two seconds, since a deadline is cut to a whole one: of a single second a few
	// milliseconds could be left, and the second call would find the question over
	// and ask one of its own.
	older, newest := ask(t, aCall(), 2*time.Second), ask(t, aCall(), 2*time.Second)
	if err := Decide(older.Request.ID, true, "test"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Until(older.Request.Deadline) + 50*time.Millisecond)
	if a := older.Wait(t.Context()); a.Allowed || !a.Spent {
		t.Fatalf("the older call got %+v, want the approval said to be another's", a)
	}
	if a := newest.Wait(t.Context()); !a.Allowed {
		t.Fatalf("the newest call got %+v, want the approval", a)
	}
}

// Identical calls that arrive together are one question too. Each looked for a
// question to join before any of them had parked one, found none, and parked its
// own as soon as it had the queue's lock: a burst of retries was a row each, up
// to the cap, which is the flood joining is there to stop.
func TestIdenticalCallsThatArriveTogetherAreOneQuestion(t *testing.T) {
	isolate(t)
	const sent = 25
	start := make(chan struct{})
	parked := make([]*Parked, sent)
	var wg sync.WaitGroup
	for i := range sent {
		wg.Go(func() {
			<-start
			p, err := Ask(aCall(), time.Minute)
			if err != nil {
				t.Errorf("Ask: %v", err)
				return
			}
			parked[i] = p
		})
	}
	close(start)
	wg.Wait()
	for _, p := range parked {
		defer p.Close()
	}
	if waiting, err := Pending(); err != nil || len(waiting) != 1 {
		t.Fatalf("%d identical calls at once are %d questions, %v; want one", sent, len(waiting), err)
	}
}
