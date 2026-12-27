package agent

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// asksFor parks a call of agent's, and never the same one twice. By the time as text: Linux tells
// it to the nanosecond, a number that JSON does not carry whole.
func asksFor(t *testing.T, agent, capID, record string) string {
	t.Helper()
	p, err := consent.Ask(consent.Call{Cap: capID, Safety: "write", Scopes: []string{record}, Agent: agent,
		Args: map[string]any{"key": record, "value": strconv.FormatInt(time.Now().UnixNano(), 10)}, Why: "no active grant"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p.Request.ID
}

// The other calls that a yes lets on run at once, so the person is told of them where they are
// asked and where they look first, and not only by the receipt.
func TestWhatElseGoesOnIsSaidBeforeTheAnswer(t *testing.T) {
	configDir := roleSetup(t)
	ownRole(t, configDir, "  dev:\n    grants:\n      - kv.get\n      - kv.set\n  narrow:\n    grants:\n      - kv.get db-password\n")
	id := asksFor(t, "claude", "kv.get", "db-password")
	same := "claude's kv.get db-password (request " + asksFor(t, "claude", "kv.get", "db-password") + ")"
	asksFor(t, "claude", "kv.get", "api-token")
	asksFor(t, "copilot", "kv.get", "db-password")
	for name, c := range map[string]struct {
		values map[string]any
		want   string
	}{
		"a grant":       {map[string]any{"ttl": "15m"}, "1 other waiting call would go on:\n  " + same},
		"a role":        {map[string]any{"role": "narrow"}, "1 other waiting call would go on:\n  " + same},
		"a wider role":  {map[string]any{"role": "dev"}, "2 other waiting calls would go on:\n  claude's kv.get "},
		"once":          {nil, ""},
		"no such role":  {map[string]any{"role": "gone"}, ""},
		"no such time":  {map[string]any{"ttl": "soon"}, ""},
		"no such grant": {map[string]any{"ttl": "0s"}, ""},
	} {
		values := map[string]any{"id": id}
		for k, v := range c.values {
			values[k] = v
		}
		asked := terminal(t, "n")
		if _, err := allowAt(t, values, false, false); err != nil {
			t.Fatal(err)
		}
		if want := "  waiting     " + strings.ReplaceAll(c.want, "\n", "\n              "); c.want != "" && !strings.Contains(asked.card, want) {
			t.Errorf("%s: the card is\n%s\nwant in it\n%s", name, asked.card, want)
		} else if c.want == "" && strings.Contains(asked.card, "would go on") {
			t.Errorf("%s: the card speaks of others:\n%s", name, asked.card)
		}
		v, err := allowAt(t, values, true, false)
		if name == "no such role" {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if s, ok := v.(view.Sections); ok {
			v = s.Items[0].View
		}
		body := v.(view.Text).Body
		if c.want == "" && strings.Contains(body, "would go on") || !strings.Contains(body, c.want) {
			t.Errorf("%s: the dry run says\n%s\nwant in it\n%s", name, body, c.want)
		}
	}
}

// An approval runs one of the identical calls that wait on a request, and the grant beside it the
// others, so they are others that a yes lets on.
func TestTheIdenticalCallsBesideTheOneApprovedGoOnByItsGrant(t *testing.T) {
	isolate(t)
	call := consent.Call{Cap: "kv.get", Safety: "write", Scopes: []string{"db-password"}, Agent: "claude",
		Args: map[string]any{"key": "db-password"}, Why: "no active grant"}
	var id string
	ctx, stop := context.WithCancel(t.Context())
	var calls sync.WaitGroup
	t.Cleanup(func() { stop(); calls.Wait() })
	for range 3 {
		p, err := consent.Ask(call, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		id = p.Request.ID
		calls.Go(func() { p.Wait(ctx); p.Close() })
	}
	for r, _ := consent.Find(id); r.Identical() != "3"; r, _ = consent.Find(id) {
		time.Sleep(time.Millisecond)
	}
	name := "\n  claude's kv.get db-password (request " + id + ", 2 more identical calls)"
	once, err := allowAt(t, map[string]any{"id": id}, true, false)
	if err != nil || strings.Contains(once.(view.Text).Body, "would go on") {
		t.Errorf("an answer for one call says %+v, %v", once, err)
	}
	dry, err := allowAt(t, map[string]any{"id": id, "ttl": "15m"}, true, false)
	if err != nil || !strings.HasSuffix(dry.(view.Text).Body, "2 other waiting calls would go on:"+name) {
		t.Errorf("a dry run says %+v, %v", dry, err)
	}
	v, err := allowAt(t, map[string]any{"id": id, "ttl": "15m"}, false, true)
	if err != nil {
		t.Fatal(err)
	}
	pairs := v.(view.KeyValue).Pairs
	if last := pairs[len(pairs)-1]; last.Value != "2 other calls that this covers no longer wait:"+name {
		t.Errorf("the receipt says %q", last.Value)
	}
}

// Of the grants of an answer only those that were written let anything on: a call that waits for
// one that was not is no call that should have gone.
func TestACallWhoseGrantWasNotIssuedIsNotSaidToBeStuck(t *testing.T) {
	isolate(t)
	r := park(t, "kv.rename", "prod/db", "scratch/db")
	ask := func(record string) *consent.Parked {
		p, err := consent.Ask(consent.Call{Cap: "kv.rename", Safety: "write", Scopes: []string{record}, Args: map[string]any{"key": record}, Why: "no active grant"}, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.Close)
		return p
	}
	goes, stays := ask("prod/db"), ask("scratch/db")
	issue, gone := issueGrant, make(chan struct{})
	t.Cleanup(func() { issueGrant = issue; <-gone })
	issueGrant = func(held *grant.Held, g grant.Grant) (*grant.Grant, *view.Error) {
		if g.Scope != "prod/db" {
			return nil, view.Errorf("core.grant.full", "no room for another")
		}
		// As the server that holds it lets it go by a grant: under the lock of the queue, so
		// not before the answer is written.
		go func() {
			defer close(gone)
			held, err := consent.Hold(goes.Request.ID, consent.Patience)
			if err != nil {
				t.Error(err)
			}
			goes.Close()
			held.Release()
		}()
		return issue(held, g)
	}
	v, err := run(t, "agent.approve", map[string]any{"id": r.ID, "ttl": "15m"})
	if err != nil {
		t.Fatal(err)
	}
	answer := v.(view.KeyValue)
	if len(answer.Warnings) != 1 || !strings.HasPrefix(answer.Warnings[0].Message, "not every grant was issued: ") {
		t.Errorf("it warns of %+v", answer.Warnings)
	}
	last := answer.Pairs[len(answer.Pairs)-1]
	if said := fmt.Sprint(last.Value); last.Key != "waiting" || !strings.HasPrefix(said, "1 other call that this covers no longer waits:\n") ||
		!strings.Contains(said, goes.Request.ID) || strings.Contains(said, stays.Request.ID) {
		t.Errorf("%s: %s", last.Key, said)
	}
}

// With --yes there is no card, and what a --ttl lets on is said before the passphrase, which is
// the answer then. Where the card was shown it had them.
func TestWhatElseGoesOnIsSaidBeforeThePassphraseOfAnAnswer(t *testing.T) {
	isolate(t)
	guardOn(t)
	id := asksFor(t, "claude", "kv.get", "db-password")
	other := asksFor(t, "claude", "kv.get", "db-password")
	said := func(yes bool) string {
		read, write, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		was := os.Stderr
		os.Stderr = write
		_, err = allowAt(t, map[string]any{"id": id, "ttl": "15m"}, false, yes)
		os.Stderr = was
		_ = write.Close()
		if err == nil {
			t.Error("answered with no passphrase")
		}
		out, _ := io.ReadAll(read)
		return string(out)
	}
	if got, want := said(true), "1 other waiting call would go on:\n  claude's kv.get db-password (request "+other+")\n"; got != want {
		t.Errorf("before the passphrase it says %q, want %q", got, want)
	}
	card := terminal(t, "y")
	if got := said(false); got != "" || !strings.Contains(card.card, other) {
		t.Errorf("the card names the other: %v, and after it %q is said", strings.Contains(card.card, other), got)
	}
}

// The queue is held from the first grant to the answer, and a refusal in between lets it go:
// every other call would wait out its time behind a lock that nobody holds any more.
func TestARefusedAnswerLetsTheQueueGo(t *testing.T) {
	ownRole(t, roleSetup(t), "  dev:\n    grants:\n      - kv.get\n")
	id := asksFor(t, "claude", "kv.get", "db-password")
	grants := filepath.Join(os.Getenv("RTA_DATA_DIR"), "grants.json")
	if err := os.MkdirAll(grants, 0o700); err != nil {
		t.Fatal(err)
	}
	if v, err := run(t, "agent.approve", map[string]any{"id": id, "role": "dev"}); err == nil {
		t.Fatalf("a role that could not be written was answered with %+v", v)
	}
	began := time.Now()
	held, err := consent.Hold(id, consent.Patience)
	if err != nil || time.Since(began) > time.Second {
		t.Fatalf("the queue was taken after %s: %v", time.Since(began), err)
	}
	held.Release()
}

// The form of an answer says what goes on by it, and nothing of an answer that is refused: one to
// a call that the policy forbids, though the role it names covers others, or to one that is gone.
// Nor does an answer to another server let on what waits on this machine.
func TestAFormSaysNothingOfAnAnswerThatIsRefused(t *testing.T) {
	configDir := roleSetup(t)
	ownRole(t, configDir, "  dev:\n    grants:\n      - kv.set\n")
	id := asksFor(t, "claude", "kv.get", "db-password")
	asksFor(t, "claude", "kv.set", "db-password")
	said := func(values map[string]any) string {
		values["role"] = "dev"
		return LetsOn(plugin.NewRequest(values, true, false).WithSurface(plugin.SurfaceTUI), catalog, builtIn, noneRefused).Said()
	}
	if got := said(map[string]any{"id": id}); !strings.HasPrefix(got, "1 other waiting call would go on:\n") {
		t.Fatalf("it says %q", got)
	}
	if got := said(map[string]any{"id": id, "server": "build"}); got != "" {
		t.Errorf("of an answer to another server it says %q", got)
	}
	if got := said(map[string]any{"id": "0123456789ab"}); got != "" {
		t.Errorf("of a call that does not wait it says %q", got)
	}
	withPolicy(t, "never:\n  - kv.get\n")
	t.Setenv("XDG_CONFIG_HOME", configDir)
	if got := said(map[string]any{"id": id}); got != "" {
		t.Errorf("of a call that the policy forbids it says %q", got)
	}
}
