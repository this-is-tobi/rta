package agent

import (
	"context"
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
	decide = func(held *consent.Held, id string, allow bool, by string) error {
		grants, verr := grant.Load()
		if verr != nil {
			t.Error(verr)
		}
		standing = len(grants)
		return decided(held, id, allow, by)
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
	decide = func(*consent.Held, string, bool, string) error {
		return errors.New("no request \"" + r.ID + "\" is waiting")
	}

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

// onAnyGrant is a call's gate that lets it through as soon as a grant stands.
type onAnyGrant struct{}

func (onAnyGrant) Moved() bool { return true }

func (onAnyGrant) Open() (func(), bool) {
	grants, verr := grant.Load()
	return func() {}, verr == nil && len(grants) > 0
}

// A person who approves a call and issues a grant with the answer approved it, and the call
// goes on by that however long the two take to write: let through by the grant in between,
// it was recorded as one nobody had answered, and the answer said the call was gone.
func TestACallApprovedWithAGrantGoesOnByTheApproval(t *testing.T) {
	for name, answer := range map[string]map[string]any{
		"a grant": {"ttl": "15m"},
		"a role":  {"role": "dev"},
	} {
		configDir := roleSetup(t)
		ownRole(t, configDir, "  dev:\n    grants:\n      - kv.get\n")
		call := consent.Call{Cap: "kv.get", Safety: "write", Scopes: []string{"db-password"}, Agent: "claude", Why: "no active grant"}
		p, err := consent.Ask(call, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(p.Close)
		p.Gate = onAnyGrant{}
		call.Args = map[string]any{"key": "db-password", "reveal": true}
		other, err := consent.Ask(call, time.Minute)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(other.Close)
		answered := make(chan consent.Answer, 1)
		go func() { answered <- p.Wait(context.Background()) }()

		decided := decide
		decide = func(held *consent.Held, id string, allow bool, by string) error {
			time.Sleep(time.Second)
			return decided(held, id, allow, by)
		}
		answer["id"] = p.Request.ID
		v, err := run(t, "agent.approve", answer)
		decide = decided
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := <-answered; !got.Allowed || !got.Answered || got.Granted {
			t.Errorf("%s: the call went on by %+v, want the person's own answer", name, got)
		}
		// The receipt names the call that the grant is an answer to, and not the one answered.
		if got := goesOnLine(v); !strings.Contains(got, other.Request.ID) || strings.Contains(got, p.Request.ID) {
			t.Errorf("%s: the receipt says %q of what else waits, want %s", name, got, other.Request.ID)
		}
	}
}

func goesOnLine(v view.View) string {
	switch v := v.(type) {
	case view.KeyValue:
		return pairValue(v, "waiting")
	case view.Sections:
		for _, item := range v.Items {
			if got := goesOnLine(item.View); got != "" {
				return got
			}
		}
	}
	return ""
}
