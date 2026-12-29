package mcp

import (
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/lockdown"
	"github.com/this-is-tobi/rta/internal/operator"
)

// The lock file is every server's of this account, and a roster is one
// server's trust decision. An operator enrolled only on a staging server
// (--as staging) lifted the lock the terminal had placed on the prod server's
// agent and on one of prod's operators, and read every lock on the machine.
// The lock verbs act on what the server they reach owns: its own agent, its
// own operators, and the machine-wide locks, which are lifted only where they
// were placed.
func TestAnOperatorOfOneServerCannotLiftAnotherServersLocks(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	signer, roster := enrolled(t, "contractor")
	addr := startOperatorWith(t, OperatorConfig{Roster: roster, Agent: "staging"})
	at := "http://" + addr
	call := func(verb string, payload []byte) (int, []byte) {
		return postEnvelope(t, addr, signer.Sign(at, fetchChallenge(t, addr), verb, payload))
	}
	place := func(kind, name string) {
		t.Helper()
		lk, verr := lockdown.Build(kind, name, "incident", "", "terminal")
		if verr != nil {
			t.Fatal(verr)
		}
		if verr := lockdown.Add(lk); verr != nil {
			t.Fatal(verr)
		}
	}
	place("agent", "prod")
	place("operator", "prod-oncall")

	if _, body := call(operator.VerbLockList, nil); strings.Contains(string(body), `"prod`) {
		t.Errorf("staging's operator reads the prod server's locks: %s", body)
	}
	for _, p := range []string{`{"kind":"agent","name":"prod"}`, `{"kind":"operator","name":"prod-oncall"}`} {
		if _, body := call(operator.VerbLockRm, []byte(p)); errCode(t, body) != "core.operator.lock.scope" {
			t.Errorf("lifting %s: %s, want core.operator.lock.scope", p, body)
		}
		if _, body := call(operator.VerbLockAdd, []byte(p)); errCode(t, body) != "core.operator.lock.scope" {
			t.Errorf("placing %s: %s, want core.operator.lock.scope", p, body)
		}
	}
	if locks, _ := lockdown.Load(); len(locks) != 2 {
		t.Fatalf("locks left after staging's operator acted: %+v", locks)
	}

	// Its own agent and its own operators are its to lock and lift, whoever
	// placed the lock.
	place("agent", "staging")
	if status, body := call(operator.VerbLockRm, []byte(`{"kind":"agent","name":"staging"}`)); status != http.StatusOK ||
		!strings.Contains(string(body), `"removed":true`) {
		t.Errorf("staging's operator could not lift the terminal's lock on staging: %d %s", status, body)
	}

	// A lock on every agent may be placed through any server and is lifted
	// through the one that placed it — not one the terminal placed.
	if status, body := call(operator.VerbLockAdd, []byte(`{"kind":"agent","name":"*"}`)); status != http.StatusOK {
		t.Fatalf("placing a lock on every agent: %d %s", status, body)
	}
	if status, body := call(operator.VerbLockRm, []byte(`{"kind":"agent","name":"*"}`)); status != http.StatusOK ||
		!strings.Contains(string(body), `"removed":true`) {
		t.Errorf("staging could not lift the lock on every agent it placed: %d %s", status, body)
	}
	place("agent", lockdown.Everyone)
	if _, body := call(operator.VerbLockList, nil); !strings.Contains(string(body), `"name":"*"`) {
		t.Errorf("a lock on every agent, which holds here too, is not listed: %s", body)
	}
	if _, body := call(operator.VerbLockRm, []byte(`{"kind":"agent","name":"*"}`)); errCode(t, body) != "core.operator.lock.scope" {
		t.Errorf("staging lifted the terminal's lock on every agent: %s", body)
	}
}

// Placing a lock over one that stands replaces it, so a server that may not lift a
// machine-wide lock may not place one over it either: the new one could be shorter,
// and it would be that server's to lift. What stands keeps its window, its note and
// who placed it, and the operator is told whose it is.
func TestAnOperatorOfOneServerCannotReplaceALockItCannotLift(t *testing.T) {
	const elsewhere = "https://prod.example/rta"
	for _, c := range []struct{ kind, name, by, via, told string }{
		{"agent", lockdown.Everyone, "terminal", "", "every agent is already locked (by terminal)"},
		{"credential", "ci-token", "terminal", "", "credential ci-token is already locked (by terminal)"},
		{"agent", lockdown.Everyone, "operator:alice", elsewhere, "(by operator:alice through " + elsewhere + ")"},
		{"credential", "ci-token", "operator:alice", elsewhere, "(by operator:alice through " + elsewhere + ")"},
	} {
		t.Run(c.kind+" "+c.by, func(t *testing.T) {
			t.Setenv("RTA_DATA_DIR", t.TempDir())
			signer, roster := enrolled(t, "contractor")
			addr := startOperatorWith(t, OperatorConfig{Roster: roster, Agent: "staging"})
			standing, verr := lockdown.Build(c.kind, c.name, "incident 42", "", c.by)
			if verr != nil {
				t.Fatal(verr)
			}
			standing.Via = c.via
			if verr := lockdown.Add(standing); verr != nil {
				t.Fatal(verr)
			}
			before, _ := lockdown.Load()

			status, body := postEnvelope(t, addr, signer.Sign("http://"+addr, fetchChallenge(t, addr), operator.VerbLockAdd,
				[]byte(`{"kind":"`+c.kind+`","name":"`+c.name+`","ttl":"1s"}`)))
			if status != http.StatusForbidden || errCode(t, body) != "core.operator.lock.scope" {
				t.Errorf("placing over it: %d %s, want core.operator.lock.scope", status, body)
			}
			if !strings.Contains(string(body), c.told) {
				t.Errorf("the refusal does not say %q: %s", c.told, body)
			}
			if after, _ := lockdown.Load(); !reflect.DeepEqual(after, before) {
				t.Errorf("the lock that stood is now %+v, want %+v", after, before)
			}
		})
	}
}

// What a server may lift it may replace, whoever placed it, and a lock that has run
// out is none, though its row is on disk until the next write.
func TestAnOperatorReplacesTheLocksItsServerMayLift(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	signer, roster := enrolled(t, "contractor")
	addr := startOperatorWith(t, OperatorConfig{Roster: roster, Agent: "staging"})
	add := func(what, payload string) {
		t.Helper()
		status, body := postEnvelope(t, addr, signer.Sign("http://"+addr, fetchChallenge(t, addr), operator.VerbLockAdd, []byte(payload)))
		if status != http.StatusOK {
			t.Errorf("%s: %d %s", what, status, body)
		}
		locks, _ := lockdown.Load()
		if len(locks) != 1 || locks[0].Note != "mine" {
			t.Errorf("%s: the locks are now %+v, want the new one alone", what, locks)
		}
		for _, l := range locks {
			if _, _, verr := lockdown.Remove(l.Kind, l.Name); verr != nil {
				t.Fatal(verr)
			}
		}
	}
	place := func(kind, name, via string, expires time.Time) {
		t.Helper()
		l, verr := lockdown.Build(kind, name, "theirs", "", "terminal")
		if verr != nil {
			t.Fatal(verr)
		}
		l.Via, l.Expires = via, expires
		if verr := lockdown.Add(l); verr != nil {
			t.Fatal(verr)
		}
	}

	place("agent", "staging", "", time.Time{})
	add("the terminal's lock on this server's own agent", `{"kind":"agent","name":"staging","note":"mine"}`)
	place("agent", lockdown.Everyone, "http://"+addr, time.Time{})
	add("a lock on every agent placed through this server", `{"kind":"agent","name":"*","note":"mine"}`)
	place("agent", lockdown.Everyone, "", time.Now().Add(-time.Minute))
	add("a lock of the terminal's that has run out", `{"kind":"agent","name":"*","note":"mine"}`)
}
