package agent

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The grant a --ttl answer issues stands when the call is released, not some
// time after. The answer was written first, and whoever was waiting read it on
// their next poll: a call that has to know at that moment whether a grant covers
// it was told by how long the file took to write.
func TestAGrantGivenWithAnAnswerStandsWhenTheCallIsReleased(t *testing.T) {
	isolate(t)
	r := park(t, "kv.get", "db-password")
	decided := decide
	t.Cleanup(func() { decide = decided })
	standing := -1
	decide = func(id string, allow bool, by string) error {
		grants, verr := grant.Load()
		if verr != nil {
			t.Error(verr)
		}
		standing = len(grants)
		return decided(id, allow, by)
	}
	if _, err := run(t, "agent.approve", map[string]any{"id": r.ID, "ttl": "15m"}); err != nil {
		t.Fatal(err)
	}
	if standing != 1 {
		t.Fatalf("%d grants stood when the call was released, want the one the answer issues", standing)
	}
}

// A grant issued for a call that then could not be released is said, with the
// call that takes it back, as a role issued the same way is: the answer failed,
// and what it did first still stands.
func TestAGrantIssuedForACallThatCouldNotBeReleasedIsStillReported(t *testing.T) {
	isolate(t)
	r := park(t, "kv.rename", "prod/db", "scratch/db")
	decided := decide
	t.Cleanup(func() { decide = decided })
	decide = func(string, bool, string) error { return errors.New("no request \"" + r.ID + "\" is waiting") }

	v, err := run(t, "agent.approve", map[string]any{"id": r.ID, "ttl": "15m"})
	var ve *view.Error
	if !errors.As(err, &ve) || ve.Code != "agent.approve.unreleased" {
		t.Fatalf("answered %+v, %v — want agent.approve.unreleased", v, err)
	}
	for _, want := range []string{"kv.rename prod/db scratch/db was not released", "no request",
		"the grants on kv.rename prod/db and kv.rename scratch/db were issued and stand"} {
		if !strings.Contains(ve.Message, want) {
			t.Errorf("message = %q, want it to say %q", ve.Message, want)
		}
	}
	for _, want := range []string{"rta grant revoke kv.rename prod/db --exact", "rta grant revoke kv.rename scratch/db --exact"} {
		if !strings.Contains(ve.Hint, want) {
			t.Errorf("hint = %q, want the call that takes the grant back, %q", ve.Hint, want)
		}
	}
	if grants, verr := grant.Load(); verr != nil || len(grants) != 2 {
		t.Fatalf("grants = %+v, %v — want the two issued", grants, verr)
	}
}

// A confirmation lasts as long as the person reading takes, and so does typing a
// passphrase. A call that stopped waiting meanwhile is not one to issue a grant in
// answer to.
func TestNoGrantIsIssuedForACallThatStoppedWaitingWhileThePersonRead(t *testing.T) {
	isolate(t)
	p, err := consent.Ask(consent.Call{Cap: "kv.get", Safety: "write", Scopes: []string{"db-password"}, Why: "no active grant"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	terminal(t, "y")
	yes := putQuestion
	putQuestion = func(card, prompt string) (string, error) {
		p.Close()
		return yes(card, prompt)
	}
	v, err := allowAt(t, map[string]any{"id": p.Request.ID, "ttl": "15m"}, false, false)
	if err == nil || codeOfErr(t, err) != "agent.request.unknown" {
		t.Fatalf("answered %+v, %v — want agent.request.unknown", v, err)
	}
	if grants, verr := grant.Load(); verr != nil || len(grants) != 0 {
		t.Fatalf("grants = %+v, %v — want none for a call nobody was waiting on", grants, verr)
	}
}
