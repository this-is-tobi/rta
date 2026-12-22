package consent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"testing"
	"time"
)

// said waits until the queue says want of the one question in it.
func said(t *testing.T, want string) Request {
	t.Helper()
	var r Request
	for deadline := time.Now().Add(15 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		waiting, err := Pending()
		if err != nil || len(waiting) != 1 {
			t.Fatalf("the queue holds %+v, %v; want the one question", waiting, err)
		}
		if r = waiting[0]; r.Identical() == want {
			return r
		}
	}
	t.Fatalf("the question says %q identical calls wait, want %q", r.Identical(), want)
	return r
}

// The person answers one question for several calls, so the queue says how many
// there are, as they come and as they go, and the answer is to the same call as it
// was before anybody was counted.
func TestTheQueueSaysHowManyIdenticalCallsWait(t *testing.T) {
	isolate(t)
	first := ask(t, aCall(), time.Minute)
	got := []chan Answer{answerOf(t.Context(), first)}
	time.Sleep(3 * pollEvery / 2)
	said(t, "")

	gone, hangUp := context.WithCancel(t.Context())
	left := answerOf(gone, ask(t, aCall(), time.Minute))
	got = append(got, answerOf(t.Context(), ask(t, aCall(), time.Minute)))
	three := said(t, "3")
	if !three.Honest() || three.Digest != first.Request.Digest || three.Why != first.Request.Why || !three.Deadline.Equal(first.Request.Deadline) {
		t.Fatalf("counting the calls changed the question: %+v, asked as %+v", three, first.Request)
	}
	hangUp()
	collected(t, left)
	said(t, "2")
	if err := DecideBound(first.Request.ID, three.Digest, true, "test"); err != nil {
		t.Fatalf("an answer to the call as it was read is refused: %v", err)
	}
	if older, newest := collected(t, got[0]), collected(t, got[1]); !older.Spent || !newest.Allowed || newest.Among != 2 {
		t.Fatalf("the calls got %+v and %+v", older, newest)
	}
}

// The number is most use while an agent keeps sending the call, and that is when no
// call stays the newest for as long as it takes to look: whichever call looks brings
// the number up to date.
func TestTheNumberIsSaidWhileTheCallKeepsBeingSent(t *testing.T) {
	isolate(t)
	ctx, stop := context.WithCancel(t.Context())
	var got []chan Answer
	defer func() {
		stop()
		for _, a := range got {
			collected(t, a)
		}
	}()
	for end := time.Now().Add(20 * pollEvery); time.Now().Before(end); time.Sleep(pollEvery / 2) {
		p := ask(t, aCall(), time.Minute)
		got = append(got, answerOf(ctx, p))
		if r, ok := Find(p.Request.ID); ok && r.Calls > 1 {
			return
		}
	}
	t.Fatalf("%d identical calls wait, and the person is told of one", len(got))
}

// Every waiting call looks, and an agent can have the number change between any two
// looks: the question is written over at a pace of its own, and the look after says
// what the one before left out.
func TestTheNumberIsNotWrittenAtEveryLook(t *testing.T) {
	isolate(t)
	first := ask(t, aCall(), time.Minute)
	ask(t, aCall(), time.Minute)
	first.count()
	said(t, "2")
	third := ask(t, aCall(), time.Minute)
	first.question.counted = time.Now().Add(time.Minute)
	third.count()
	if r, ok := Find(first.Request.ID); !ok || r.Calls != 2 {
		t.Fatalf("the question was written over again at once: %+v", r)
	}
	first.question.counted = time.Now().Add(-pollEvery)
	third.count()
	said(t, "3")
}

// The number is the agent's to raise and the file is another writer's to change, so
// what is said of it is three cells at most, whatever it holds.
func TestTheNumberOfIdenticalCallsIsShortWhateverItIs(t *testing.T) {
	for n, want := range map[int]string{-5: "", 0: "", 1: "", 2: "2", 99: "99", 100: "99+", 1 << 60: "99+"} {
		if got := (Request{Calls: n}).Identical(); got != want {
			t.Errorf("%d calls are said as %q, want %q", n, got, want)
		}
	}
}

// Counting rewrites the question, and a question something else rewrote is
// evidence: it is left as it was found, and stays off the queue.
func TestCountingLeavesATamperedQuestionAsItIs(t *testing.T) {
	isolate(t)
	first := ask(t, aCall(), time.Minute)
	tampered := first.Request
	tampered.Cap = "sys.cpu"
	body, err := json.Marshal(tampered)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(requestPath(tampered.ID), body, 0o600); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithTimeout(t.Context(), 3*pollEvery)
	defer stop()
	got := answerOf(ctx, ask(t, aCall(), time.Minute))
	defer collected(t, got)
	<-ctx.Done()
	if q, err := Scan(); err != nil || len(q.Tampered) != 1 || len(q.Waiting) != 0 {
		t.Fatalf("the queue reads %+v, %v; want the rewritten question reported still", q, err)
	}
}

// A question is written over while it waits, and a look at the queue that falls in
// that moment can list the directory without it. The answer beside it is swept as
// an orphan only when the question is really gone: it is the one the person gave.
func TestAnAnswerIsNotSweptWhileItsQuestionIsBeingWritten(t *testing.T) {
	isolate(t)
	p := ask(t, aCall(), time.Minute)
	if err := Decide(p.Request.ID, true, "test"); err != nil {
		t.Fatal(err)
	}
	if orphaned(p.Request.ID) {
		t.Fatal("an answer to a question that is there reads as an orphan")
	}
	if err := os.Remove(requestPath(p.Request.ID)); err != nil {
		t.Fatal(err)
	}
	if !orphaned(p.Request.ID) {
		t.Fatal("an answer whose question is gone does not read as an orphan")
	}
	if _, err := Scan(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(decisionPath(p.Request.ID)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the orphan was not swept: %v", err)
	}
}
