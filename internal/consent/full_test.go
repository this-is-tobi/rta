package consent

import (
	"errors"
	"maps"
	"os"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

// filled has as many questions wait as may, each of a call that next hands out.
func filled(t *testing.T, next func() Call) (waiting []*Parked) {
	t.Helper()
	for range MaxParked {
		waiting = append(waiting, ask(t, next(), time.Minute))
	}
	return waiting
}

// queueInUse is the lock of the queue as another process has it.
func queueInUse(t *testing.T) (letGo func()) {
	t.Helper()
	release, err := lockQueue()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	return release
}

// A call that there is no place for is told so at once, without a wait for the lock that whoever
// answers a question needs: refused in a loop, it kept them from it.
func TestAFullQueueRefusesWithoutItsLock(t *testing.T) {
	for name, tc := range map[string]struct {
		places int
		of     func(next func() Call) Call
		want   error
	}{
		"every place taken": {MaxParked, func(next func() Call) Call { return next() }, ErrTooMany},
		"every place of one agent": {MaxEach, func(next func() Call) Call {
			c := next()
			c.Agent = "one"
			return c
		}, ErrTooManyOfOne},
		"every place of what was sent alike": {MaxAlike, func(next func() Call) Call { return maskedCall(next().Scopes[0]) }, ErrAlike},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				isolate(t)
				next := distinct()
				for range tc.places {
					ask(t, tc.of(next), time.Minute)
				}
				queueInUse(t)
				began := time.Now()
				if p, err := Ask(tc.of(next), time.Minute); !errors.Is(err, tc.want) {
					t.Errorf("answered %+v, %v while another process has the queue, want %v", p, err, tc.want)
				}
				if took := time.Since(began); took != 0 {
					t.Errorf("it took %s", took)
				}
			})
		})
	}
}

// What the look without the lock counts is what the one under it does: a question whose time is
// up holds no place, though its file is there for a minute more, and nor does one that is
// answered. There the lock is asked for, and the call has its place.
func TestALookWithoutTheLockCountsWhatTheLockWould(t *testing.T) {
	for name, frees := range map[string]func(t *testing.T, p *Parked){
		"past its deadline": func(t *testing.T, _ *Parked) { time.Sleep(time.Minute + time.Second) },
		"answered": func(t *testing.T, p *Parked) {
			if err := Decide(p.Request.ID, true, "test"); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				isolate(t)
				next := distinct()
				frees(t, filled(t, next)[0])
				if _, err := os.Stat(requestPath(ask(t, next(), time.Minute).Request.ID)); err != nil {
					t.Error(err)
				}
			})
		})
	}
}

// Identical calls sent together all look before the first of them can be joined: its question is
// on the disk by then and may have taken the last place, which the others do not need.
func TestACallThatWouldJoinIsNotRefusedForAFullQueue(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		isolate(t)
		next := distinct()
		for range MaxParked - 1 {
			ask(t, next(), time.Minute)
		}
		c := next()
		type asked struct {
			p   *Parked
			err error
		}
		done := make(chan asked, 1)
		written := writeRequest
		t.Cleanup(func() { writeRequest = written })
		writeRequest = func(path string, body []byte, mode os.FileMode) error {
			err := written(path, body, mode)
			go func() {
				p, err := Ask(c, time.Minute)
				done <- asked{p, err}
			}()
			synctest.Wait()
			return err
		}
		first := ask(t, c, time.Minute)
		got := <-done
		if got.err != nil || !got.p.Joined || got.p.Request.ID != first.Request.ID {
			t.Fatalf("answered %+v, %v, want a place on question %s", got.p, got.err, first.Request.ID)
		}
		// Nor one that looked for it before it was parked, and at the queue after.
		if err := full(c, first.question.slot); err != nil {
			t.Errorf("of a question that it can join by now it says %v", err)
		}
		got.p.Close()
	})
}

// A question that reads the same and that this process does not wait on is one like any other: it
// is another server's, or was left by one that is gone, and no call here can join it. Such a call
// was left to the lock, so an agent had only to send what somebody else had asked.
func TestAQuestionOfAnotherServerIsNotWaitedForToJoin(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		isolate(t)
		other := filled(t, distinct())[0]
		sharedMu.Lock()
		delete(shared, other.question.slot)
		sharedMu.Unlock()
		c := distinct()()
		if c.Digest() != other.Request.Digest {
			t.Fatal("the first of the calls is not the one sent again")
		}
		queueInUse(t)
		began := time.Now()
		if p, err := Ask(c, time.Minute); !errors.Is(err, ErrTooMany) || time.Since(began) != 0 {
			t.Errorf("answered %+v, %v after %s, want %v at once", p, err, time.Since(began), ErrTooMany)
		}
	})
}

// A question that could not be written is nothing to join, and the next call asks its own.
func TestAQuestionThatCouldNotBeWrittenIsNotKept(t *testing.T) {
	isolate(t)
	written := writeRequest
	t.Cleanup(func() { writeRequest = written })
	full := errors.New("no space left")
	writeRequest = func(string, []byte, os.FileMode) error { return full }
	c := distinct()()
	if p, err := Ask(c, time.Minute); !errors.Is(err, full) {
		t.Fatalf("answered %+v, %v, want %v", p, err, full)
	}
	if len(writing) != 0 {
		t.Errorf("%v are still said to be written", writing)
	}
	writeRequest = written
	if ask(t, c, time.Minute).Joined || len(writing) != 0 {
		t.Errorf("the next one joined, with %v said to be written", writing)
	}
}

// A call that is too large takes no place whatever the queue holds, and is told so without its
// lock as well. The one that just fits is asked about: both looks measure the same.
func TestACallTooLargeToShowIsRefusedWithoutTheLock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		isolate(t)
		sized := func(n int) Call {
			c := aCall()
			c.Why, c.Args = "", map[string]any{"key": strings.Repeat("k", n)}
			c.Sent = map[string]any{"key": n}
			return c
		}
		path := requestPath(ask(t, sized(0), time.Minute).Request.ID)
		empty, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		most := maxRequest - int(empty.Size())
		fits, err := os.Stat(requestPath(ask(t, sized(most), time.Minute).Request.ID))
		if err != nil || fits.Size() != maxRequest {
			t.Fatalf("the largest that fits is %v, %v, want %d bytes", fits, err, maxRequest)
		}
		queueInUse(t)
		began := time.Now()
		if p, err := Ask(sized(most+1), time.Minute); !errors.Is(err, ErrTooBig) || time.Since(began) != 0 {
			t.Errorf("answered %+v, %v after %s, want %v at once", p, err, time.Since(began), ErrTooBig)
		}
	})
}

// A call that is refused leaves the queue as it was, what nobody waits for any more included.
func TestALookWithoutTheLockSweepsNothing(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		isolate(t)
		next := distinct()
		old := ask(t, next(), time.Second)
		time.Sleep(2 * time.Minute)
		filled(t, next)
		for path, body := range map[string]string{
			requestPath("0badc0de"):  "not a request",
			decisionPath("0badc0de"): "nor its answer",
			decisionPath("feedbeef"): "an answer to nothing",
		} {
			if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		// Swept as the queue was asked for a place, and put back.
		body := []byte(`{"id":"` + old.Request.ID + `","deadline":"2000-01-01T00:00:00Z"}`)
		if err := os.WriteFile(requestPath(old.Request.ID), body, 0o600); err != nil {
			t.Fatal(err)
		}
		files := func() map[string]string {
			held := map[string]string{}
			entries, err := os.ReadDir(Dir())
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range entries {
				raw, err := os.ReadFile(Dir() + "/" + e.Name())
				if err != nil {
					t.Fatal(err)
				}
				held[e.Name()] = string(raw)
			}
			return held
		}
		before := files()
		if _, err := Ask(next(), time.Minute); !errors.Is(err, ErrTooMany) {
			t.Fatalf("answered %v, want %v", err, ErrTooMany)
		}
		if after := files(); !maps.Equal(before, after) {
			t.Errorf("the queue holds\n%v\nafter a call was refused, and held\n%v", after, before)
		}
		// The look of whoever answers sweeps them as before.
		if _, err := Scan(); err != nil {
			t.Fatal(err)
		}
		if after := files(); len(after) != MaxParked {
			t.Errorf("%d files are left, want the %d questions", len(after), MaxParked)
		}
	})
}
