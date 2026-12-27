package operator

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A server and the machine that signs for it are upgraded apart. What an issued grant is
// answered with was that grant alone, so the shapes are held to the bytes of both releases
// and not to each other.
func TestWhatGoesOnTravelsBesideTheGrant(t *testing.T) {
	const (
		bare = `{"target":"kv.get","scope":"db-password","agent":"claude","issued":"2026-01-02T03:04:05Z","expires":"2026-01-02T03:19:05Z","maxUses":2,"sig":"c2ln"}`
		full = `{"target":"kv.get","scope":"db-password","agent":"claude","issued":"2026-01-02T03:04:05Z","expires":"2026-01-02T03:19:05Z","maxUses":2,"sig":"c2ln",` +
			`"goesOn":"1 call that this covers no longer waits:\n  one","warnings":[{"code":"grant.still.waiting","message":"1 call still waits","advisory":true}]}`
	)
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	g := grant.Grant{Target: "kv.get", Scope: "db-password", Agent: "claude", Issued: at, Expires: at.Add(15 * time.Minute), MaxUses: 2, Sig: "c2ln"}
	out := IssueOutcome{Grant: g, GoesOn: "1 call that this covers no longer waits:\n  one",
		Warnings: []view.Error{{Code: "grant.still.waiting", Message: "1 call still waits", Advisory: true}}}

	for name, c := range map[string]struct {
		out  IssueOutcome
		want string
	}{"with nothing to say": {IssueOutcome{Grant: g}, bare}, "with calls that went on": {out, full}} {
		if raw, err := json.Marshal(c.out); err != nil || string(raw) != c.want {
			t.Errorf("%s a server answers\n%s, %v, want\n%s", name, raw, err, c.want)
		}
	}
	var older grant.Grant
	if err := json.Unmarshal([]byte(full), &older); err != nil || !reflect.DeepEqual(older, g) {
		t.Errorf("a client older than the lines reads %+v, %v, want the grant", older, err)
	}
	for name, c := range map[string]struct {
		raw  string
		want IssueOutcome
	}{"an older server's answer": {bare, IssueOutcome{Grant: g}}, "an answer with the lines": {full, out}} {
		var got IssueOutcome
		if err := json.Unmarshal([]byte(c.raw), &got); err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s is read as %+v, %v, want %+v", name, got, err, c.want)
		}
	}
	var draft Prepared
	if err := json.Unmarshal([]byte(`{"grant":`+bare+`,"notes":["a note"]}`), &draft); err != nil ||
		!reflect.DeepEqual(draft, Prepared{Grant: g, Notes: []string{"a note"}}) {
		t.Errorf("an older server's draft is read as %+v, %v", draft, err)
	}
}
