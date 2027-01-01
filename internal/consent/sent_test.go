package consent

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// through is a call through a connection: what its client sent, and what it runs with.
func through(sent, runs map[string]any) Call {
	c := aCall()
	c.Profile, c.Pin = "work", "a connection"
	c.Sent, c.Args, c.Runs = sent, runs, fmt.Sprint(sent, runs)
	return c
}

// A client is told whether its call was asked about. Three calls that it spelled differently,
// and that run alike by what the connection sets, are three questions, as they are where there
// is no connection of that name.
func TestHowManyQuestionsAreAlikeGoesByWhatTheClientSent(t *testing.T) {
	isolate(t)
	runs := map[string]any{"repo": "acme/payroll", "limit": 20, "order": "new"}
	for i, sent := range []map[string]any{
		{}, {"repo": "acme/payroll"}, {"limit": 20}, {"limit": 20, "order": "new"},
	} {
		if p := ask(t, through(sent, runs), time.Minute); p.Joined {
			t.Errorf("call %d joined the question of another that was sent otherwise", i+1)
		}
	}
}

// And calls that were sent alike are counted as such whatever they run with by now.
func TestCallsSentAlikeAreCountedWhateverIsFilledIn(t *testing.T) {
	isolate(t)
	sent := map[string]any{"limit": 20}
	for i := range MaxAlike {
		ask(t, through(sent, map[string]any{"limit": 20, "repo": fmt.Sprint(i)}), time.Minute)
	}
	if _, err := Ask(through(sent, map[string]any{"limit": 20, "repo": "another"}), time.Minute); !errors.Is(err, ErrAlike) {
		t.Errorf("one more is answered %v, want %v", err, ErrAlike)
	}
	for name, change := range map[string]func(*Call){
		"of another capability": func(c *Call) { c.Cap = "kv.rm" },
		"on another connection": func(c *Call) { c.Profile = "home" },
		"of another credential": func(c *Call) { c.Credential = "ci" },
		"of another agent":      func(c *Call) { c.Agent = "codex" },
	} {
		c := through(sent, map[string]any{"limit": 20, "repo": "another"})
		change(&c)
		p, err := Ask(c, time.Minute)
		if err != nil {
			t.Errorf("a call %s is answered %v", name, err)
			continue
		}
		p.Close()
	}
}

// How large a call may be is told to its client as well, which could pad one up to it.
func TestHowLargeACallMayBeGoesByWhatTheClientSent(t *testing.T) {
	isolate(t)
	asked := func(n int, filled string) error {
		pad := strings.Repeat("k", n)
		p, err := Ask(through(map[string]any{"pad": pad}, map[string]any{"pad": pad, "repo": filled}), time.Minute)
		if err == nil {
			p.Close()
		}
		return err
	}
	most, over := 0, maxRequest
	for over-most > 1 {
		if mid := (most + over) / 2; asked(mid, "") == nil {
			most = mid
		} else {
			over = mid
		}
	}
	if most < maxSent/2 {
		t.Fatalf("the largest call that is asked about carries %d bytes", most)
	}
	for _, filled := range []string{"acme/payroll", strings.Repeat("r", maxSent/2)} {
		if err := asked(most, filled); err != nil {
			t.Errorf("the largest call is refused where its connection fills %d bytes in: %v", len(filled), err)
		}
		if err := asked(over, filled); !errors.Is(err, ErrTooBig) {
			t.Errorf("one byte more, with %d bytes filled in: %v, want %v", len(filled), err, ErrTooBig)
		}
	}
}
