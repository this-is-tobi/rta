package shutdown

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/this-is-tobi/rta/internal/waitline"
)

// returns reports whether fn returns within a short wait, running it on its
// own goroutine so a test can go on while it blocks.
func returns(fn func()) <-chan struct{} {
	done := make(chan struct{})
	go func() { fn(); close(done) }()
	return done
}

func within(done <-chan struct{}) bool {
	select {
	case <-done:
		return true
	case <-time.After(200 * time.Millisecond):
		return false
	}
}

// Settle waits for every Hold, a nested one taken while it waits among them,
// and keeps a new one waiting until resumed.
func TestSettleWaitsForEveryHoldAndKeepsNewOnesOut(t *testing.T) {
	outer := Hold()
	var resume func()
	settled := returns(func() { resume = Settle() })
	if within(settled) {
		t.Fatal("Settle returned with a Hold still out")
	}
	// Inside the outer one: let through, or the outer one could never end.
	inner := Hold()
	inner()
	outer()
	if !within(settled) {
		t.Fatal("Settle did not return once nothing was held")
	}
	late := returns(func() { Hold()() })
	if within(late) {
		t.Fatal("a Hold began while the process was settled")
	}
	resume()
	if !within(late) {
		t.Fatal("resume did not let the waiting Hold through")
	}
	// Releasing twice is releasing once.
	release := Hold()
	release()
	release()
	resume = Settle()
	resume()
}

// An exit runs what is still registered, once, and nothing a command already
// did for itself.
func TestExitingRunsWhatIsStillRegistered(t *testing.T) {
	var ran []string
	done := OnExit(func() { ran = append(ran, "done by the command") })
	OnExit(func() { ran = append(ran, "left to the exit") })
	done()
	Exiting()
	Exiting()
	if len(ran) != 1 || ran[0] != "left to the exit" {
		t.Errorf("ran %v, want the one hook left, once", ran)
	}
}

func TestLendingTheTerminalIsCountedAndTakenBack(t *testing.T) {
	if TerminalLent() {
		t.Fatal("lent before anything lent it")
	}
	first, second := LendTerminal(), LendTerminal()
	first()
	first()
	if !TerminalLent() {
		t.Error("taken back while a second child still has it")
	}
	second()
	if TerminalLent() {
		t.Error("still lent after every child gave it back")
	}
}

func TestAnOpenPromptIsCountedAndAnswered(t *testing.T) {
	if PromptOpen() {
		t.Fatal("open before anything asked")
	}
	first, second := Prompting(), Prompting()
	first()
	first()
	if !PromptOpen() {
		t.Error("answered while a second prompt still waits")
	}
	second()
	if PromptOpen() {
		t.Error("still open after every prompt was answered")
	}
}

// A prompt is open while it waits, and only one that cannot hear its command's
// context being cancelled is a deaf one: the interrupt has no answer to wait for
// from that kind (internal/app's Interrupts).
func TestAPromptIsDeafUnlessItHearsTheContext(t *testing.T) {
	if PromptOpen() || DeafPromptOpen() {
		t.Fatal("a prompt open before any was asked")
	}
	deaf := Prompting()
	if !PromptOpen() || !DeafPromptOpen() {
		t.Error("a prompt that cannot hear the context is not deaf")
	}
	deaf()
	deaf()
	if PromptOpen() || DeafPromptOpen() {
		t.Error("answered twice is answered once, and the count went below zero")
	}
	hearing := PromptingWithContext()
	if !PromptOpen() || DeafPromptOpen() {
		t.Errorf("open %v, deaf %v: a prompt that hears the context is open and not deaf", PromptOpen(), DeafPromptOpen())
	}
	both := Prompting()
	if !DeafPromptOpen() {
		t.Error("a deaf prompt beside a hearing one is hidden by it")
	}
	both()
	hearing()
	if PromptOpen() {
		t.Error("a prompt is open after all were answered")
	}
}

// A command that waits for a person, or for the program it gave the terminal to, draws
// nothing over them, and goes on saying that it runs once they are done.
func TestAPromptTakesTheLineAwayOfACommandThatIsRunning(t *testing.T) {
	for name, open := range map[string]func() func(){
		"a prompt":                      Prompting,
		"a prompt with a context":       PromptingWithContext,
		"a terminal that has been lent": LendTerminal,
	} {
		synctest.Test(t, func(t *testing.T) {
			var out strings.Builder
			stop := waitline.Line{
				Out: &out, Free: func() bool { return true },
				Say: func(time.Duration) string { return "LINE" },
			}.Start(t.Context())
			defer stop()
			time.Sleep(waitline.Quiet)
			synctest.Wait()
			done := open()
			if got := out.String(); got != "\rLINE\x1b[K\r\x1b[K" {
				t.Errorf("%s: %q was written before it, want the line and then nothing of it", name, got)
			}
			before := out.Len()
			time.Sleep(time.Minute)
			synctest.Wait()
			if out.Len() != before {
				t.Errorf("%s: drawn over while it is open: %q", name, out.String()[before:])
			}
			done()
			time.Sleep(waitline.Quiet)
			synctest.Wait()
			if got := out.String()[before:]; got != "\rLINE\x1b[K" {
				t.Errorf("%s: %q was written after it, want the line", name, got)
			}
		})
	}
}

func TestAStopIsMarkedUntilItIsTakenBack(t *testing.T) {
	if Asked() {
		t.Fatal("asked to stop before anybody asked")
	}
	first, second := Ask(), Ask()
	first()
	first()
	if !Asked() {
		t.Error("taken back while a second one still asks")
	}
	second()
	if Asked() {
		t.Error("still asked to stop after both were taken back")
	}
}

func TestLastWordsAreWaitedForButNotForGood(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		began, said := time.Now(), false
		LastWords(func() { time.Sleep(time.Second); said = true })
		if took := time.Since(began); !said || took != time.Second {
			t.Errorf("said %v after %s, want it waited for", said, took)
		}
		stuck := make(chan struct{})
		defer close(stuck)
		began = time.Now()
		LastWords(func() { <-stuck })
		if took := time.Since(began); took < 2*time.Second || took > 5*time.Second {
			t.Errorf("waited %s for words that nobody reads", took)
		}
	})
}

func TestWhetherAnythingIsHeldIsToBeSeen(t *testing.T) {
	if Held() {
		t.Fatal("held before anybody did")
	}
	outer, inner := Hold(), Hold()
	inner()
	if !Held() {
		t.Error("not held, with one still out")
	}
	outer()
	if Held() {
		t.Error("held after both were given back")
	}
}
