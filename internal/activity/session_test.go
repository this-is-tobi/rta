package activity

import (
	"testing"
	"time"
)

func ev(when time.Time, cli, session, event string, set func(*Event)) Event {
	e := Event{V: 1, At: when, CLI: cli, Session: session, Event: event}
	if set != nil {
		set(&e)
	}
	return e
}

func TestSessionsPairsACallWithItsResult(t *testing.T) {
	events := []Event{
		ev(at(19, 10, 0), "claude", "a", EventSessionStart, func(e *Event) { e.Cwd = "/w/rta"; e.Model = "m1"; e.Mode = "default" }),
		ev(at(19, 10, 1), "claude", "a", EventPrompt, func(e *Event) { e.Title = "fix the test" }),
		ev(at(19, 10, 2), "claude", "a", EventCall, func(e *Event) { e.Tool = "Bash"; e.Kind = KindShell; e.Subject = "go test"; e.Call = "t1" }),
		ev(at(19, 10, 3), "claude", "a", EventCall, func(e *Event) { e.Tool = "Read"; e.Kind = KindRead; e.Subject = "a.go"; e.Call = "t2" }),
		ev(at(19, 10, 4), "claude", "a", EventResult, func(e *Event) { e.Call = "t2"; e.Outcome = OutcomeOK }),
		ev(at(19, 10, 9), "claude", "a", EventResult, func(e *Event) { e.Call = "t1"; e.Outcome = OutcomeFailed; e.Millis = 4200 }),
		ev(at(19, 10, 10), "claude", "a", EventTurnEnd, nil),
	}
	got := Sessions(events)
	if len(got) != 1 {
		t.Fatalf("%d sessions, want 1", len(got))
	}
	s := got[0]
	if s.CLI != "claude" || s.ID != "a" || s.Cwd != "/w/rta" || s.Model != "m1" || !s.Started.Equal(at(19, 10, 0)) || !s.Last.Equal(at(19, 10, 10)) {
		t.Fatalf("session %+v", s)
	}
	if s.Turns != 1 || s.Calls != 2 || s.Failed != 1 || s.Kinds[KindShell] != 1 || s.Kinds[KindRead] != 1 {
		t.Fatalf("counts: %d turns, %d calls, %d failed, kinds %v", s.Turns, s.Calls, s.Failed, s.Kinds)
	}
	var shell *Entry
	for i := range s.Timeline {
		if s.Timeline[i].Subject == "go test" {
			shell = &s.Timeline[i]
		}
	}
	if shell == nil || shell.Outcome != OutcomeFailed || shell.Millis != 4200 || !shell.At.Equal(at(19, 10, 2)) {
		t.Fatalf("the shell call is %+v, want it failed after 4.2 s, at its call's time", shell)
	}
}

// A call keeps when its result came, which is when rta's own record of the
// same call was written: what joins the two (builtin/agent). A result with no
// call before it ended when it arrived; a call never answered has no end.
func TestACallKeepsWhenItsResultCame(t *testing.T) {
	s := Sessions([]Event{
		ev(at(19, 12, 0), "claude", "e", EventCall, func(e *Event) { e.Kind = KindMCP; e.Subject = "rta/kv_get"; e.Call = "t1" }),
		ev(at(19, 12, 1), "claude", "e", EventCall, func(e *Event) { e.Kind = KindShell; e.Subject = "sleep 60"; e.Call = "t2" }),
		ev(at(19, 12, 7), "claude", "e", EventResult, func(e *Event) { e.Call = "t1"; e.Outcome = OutcomeOK }),
		ev(at(19, 12, 9), "claude", "e", EventResult, func(e *Event) { e.Kind = KindRead; e.Subject = "a.go"; e.Outcome = OutcomeOK }),
	})[0]
	ended := map[string]time.Time{}
	for _, entry := range s.Timeline {
		ended[entry.Subject] = entry.Ended
	}
	if !ended["rta/kv_get"].Equal(at(19, 12, 7)) || !ended["a.go"].Equal(at(19, 12, 9)) || !ended["sleep 60"].IsZero() {
		t.Fatalf("ends %v: want the kv_get at its result, the lone result at its own time, the open call at none", ended)
	}
}

// Copilot CLI sends no call id and rta hooks only its results: a result is a
// call of its own.
func TestSessionsKeepsAResultWithNoCall(t *testing.T) {
	s := Sessions([]Event{
		ev(at(19, 11, 0), "copilot", "c", EventResult, func(e *Event) {
			e.Tool = "Bash"
			e.Kind = KindShell
			e.Subject = "ls"
			e.Outcome = OutcomeOK
		}),
	})[0]
	if s.Calls != 1 || len(s.Timeline) != 1 || s.Timeline[0].Subject != "ls" || s.Timeline[0].Outcome != OutcomeOK {
		t.Fatalf("got %+v", s)
	}
}

func TestSessionsClosesOpenCallsOnInterrupt(t *testing.T) {
	s := Sessions([]Event{
		ev(at(19, 10, 0), "claude", "a", EventCall, func(e *Event) { e.Kind = KindShell; e.Subject = "sleep 99"; e.Call = "t1" }),
		ev(at(19, 10, 1), "claude", "a", EventCall, func(e *Event) { e.Kind = KindShell; e.Subject = "denied"; e.Call = "t0" }),
		ev(at(19, 10, 5), "claude", "a", EventTurnEnd, func(e *Event) { e.Reason = ReasonInterrupt }),
	})[0]
	for _, entry := range s.Timeline {
		if entry.Event == EventCall && entry.Outcome != OutcomeStopped {
			t.Errorf("%q is %q after an interrupt, want stopped", entry.Subject, entry.Outcome)
		}
	}
}

// Codex says that a call ended and not how: such a call is neither ok nor
// failed, and the session counts it apart from both.
func TestACallThatOnlyEndedIsNeitherOKNorFailed(t *testing.T) {
	s := Sessions([]Event{
		ev(at(19, 10, 0), "codex", "a", EventCall, func(e *Event) { e.Kind = KindShell; e.Call = "c1" }),
		ev(at(19, 10, 1), "codex", "a", EventResult, func(e *Event) { e.Call = "c1"; e.Outcome = OutcomeEnded }),
		ev(at(19, 10, 2), "codex", "a", EventCall, func(e *Event) { e.Kind = KindShell; e.Call = "c2" }),
		ev(at(19, 10, 3), "codex", "a", EventCall, func(e *Event) { e.Kind = KindEdit; e.Call = "c3" }),
		ev(at(19, 10, 4), "codex", "a", EventResult, func(e *Event) { e.Call = "c3"; e.Outcome = OutcomeEnded }),
	})[0]
	if s.Calls != 3 || s.Failed != 0 || s.Untold != 2 {
		t.Errorf("%d calls, %d failed, %d untold; want 3, 0 and 2", s.Calls, s.Failed, s.Untold)
	}
	if got := s.Timeline[0].Outcome; got != OutcomeEnded {
		t.Errorf("the first call's outcome is %q, want ended", got)
	}
}

// Antigravity reports its prompt before each model call: the calls of one turn
// are one turn, and the same words after the turn ended are a new one.
func TestARepeatedPromptInOneTurnIsOneTurn(t *testing.T) {
	prompt := func(minute int, title string) Event {
		return ev(at(19, 10, minute), "antigravity", "a", EventPrompt, func(e *Event) { e.Title = title; e.Reason = ReasonEachCall })
	}
	for _, titles := range []bool{true, false} {
		word := func(s string) string {
			if titles {
				return s
			}
			return ""
		}
		s := Sessions([]Event{
			prompt(0, word("fix the test")),
			ev(at(19, 10, 1), "antigravity", "a", EventCall, func(e *Event) { e.Kind = KindShell; e.Call = "t1" }),
			prompt(2, word("fix the test")),
			prompt(3, word("fix the test")),
			ev(at(19, 10, 4), "antigravity", "a", EventTurnEnd, nil),
			prompt(5, word("fix the test")),
			ev(at(19, 10, 6), "antigravity", "a", EventTurnEnd, nil),
		})[0]
		var prompts int
		for _, entry := range s.Timeline {
			if entry.Event == EventPrompt {
				prompts++
			}
		}
		if s.Turns != 2 || prompts != 2 {
			t.Errorf("titles kept %v: %d turns and %d prompts shown, want 2 of each", titles, s.Turns, prompts)
		}
		if !s.Last.Equal(at(19, 10, 6)) {
			t.Errorf("titles kept %v: last spoke %v", titles, s.Last)
		}
	}
	// A turn whose end was never heard is not taken for the next one when the
	// words differ, and a CLI that reports a prompt once a turn has each
	// counted, the same words or not.
	s := Sessions([]Event{
		prompt(0, "fix the test"),
		prompt(1, "now the docs"),
		ev(at(19, 10, 2), "claude", "b", EventPrompt, func(e *Event) { e.Title = "again" }),
		ev(at(19, 10, 3), "claude", "b", EventPrompt, func(e *Event) { e.Title = "again" }),
	})
	for _, s := range s {
		if s.Turns != 2 {
			t.Errorf("%s: %d turns, want 2", s.CLI, s.Turns)
		}
	}
}

func TestSessionsAreNewestFirstAndKeepEachMode(t *testing.T) {
	got := Sessions([]Event{
		ev(at(19, 9, 0), "claude", "old", EventPrompt, func(e *Event) { e.Mode = "default" }),
		ev(at(19, 9, 5), "claude", "old", EventPrompt, func(e *Event) { e.Mode = "bypassPermissions" }),
		ev(at(19, 9, 6), "claude", "old", EventPrompt, func(e *Event) { e.Mode = "default" }),
		ev(at(19, 12, 0), "copilot", "new", EventSessionStart, nil),
		ev(at(19, 12, 0), "claude", "", EventCall, nil),
	})
	if len(got) != 2 || got[0].ID != "new" || got[1].ID != "old" {
		t.Fatalf("got %+v, want new then old, and nothing for an event with no session", got)
	}
	if modes := got[1].Modes; len(modes) != 2 || modes[0] != "default" || modes[1] != "bypassPermissions" {
		t.Fatalf("modes %v, want each one once, in order", modes)
	}
}

func TestSessionLiveForTenMinutesAfterItLastSpoke(t *testing.T) {
	s := Session{Last: at(19, 10, 0)}
	if !s.Live(at(19, 10, 9)) || s.Live(at(19, 10, 11)) {
		t.Fatal("live means it spoke in the last ten minutes")
	}
	s.Ended = true
	if s.Live(at(19, 10, 1)) {
		t.Fatal("an ended session is not live")
	}
}
