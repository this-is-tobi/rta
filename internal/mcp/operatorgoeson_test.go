package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/guard"
	"github.com/this-is-tobi/rta/internal/operator"
	"github.com/this-is-tobi/rta/pkg/view"
)

const wentOn = "1 call that this covers no longer waits:\n  demo-agent's demo.item.reveal"

// issuing is a server that issues grants for the operator tobi, as cfg has it say what they
// let on, and calls to it: prepare, and issue of a grant that is as good as a prepared one.
func issuing(t *testing.T, cfg OperatorConfig) (addr string, prepare, issue func() (int, []byte), sign func(verb string, payload any) operator.Envelope) {
	t.Helper()
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	signer, roster := enrolled(t, "tobi")
	cfg.Roster = roster
	cfg.Prepare = func(operator.IssueSpec, string) (operator.Prepared, *view.Error) {
		return operator.Prepared{Grant: grant.Grant{Target: "demo.item.reveal", Agent: "demo-agent"}}, nil
	}
	addr = startOperatorWith(t, cfg)
	at := "http://" + addr
	if verr := guard.EnableRemote(roster.Entries(), at); verr != nil {
		t.Fatal(verr)
	}
	sign = func(verb string, payload any) operator.Envelope {
		raw, err := json.Marshal(payload)
		if err != nil {
			t.Error(err)
		}
		return signer.Sign(at, fetchChallenge(t, addr), verb, raw)
	}
	prepare = func() (int, []byte) {
		return postEnvelope(t, addr, sign(operator.VerbGrantPrepare, operator.IssueSpec{}))
	}
	issue = func() (int, []byte) {
		now := time.Now()
		g := grant.Grant{Target: "demo.item.reveal", Agent: "demo-agent", From: grant.FromOperatorPrefix + "tobi",
			Issued: now, Expires: now.Add(15 * time.Minute), Server: at}
		grant.SignWith(signer.GrantSigner(), &g)
		return postEnvelope(t, addr, sign(operator.VerbGrantIssue, g))
	}
	return addr, prepare, issue, sign
}

// What goes on by a grant names the calls in the queue and what they were made with, so a
// server that does not show its operators the queue does not read it out beside a grant
// either: it is not so much as asked. The grant is issued as ever.
func TestWhatGoesOnIsSaidOnlyWhereTheQueueIsShown(t *testing.T) {
	for name, shown := range map[string]bool{"with --consent": true, "without": false} {
		t.Run(name, func(t *testing.T) {
			asked := 0
			_, prepare, issue, _ := issuing(t, OperatorConfig{Consent: shown, LetsOn: func(grant.Grant, func(string, string) bool) (string, func(context.Context) (string, []view.Error)) {
				asked++
				return "1 waiting call would go on", func(context.Context) (string, []view.Error) {
					return wentOn, []view.Error{{Code: "grant.still.waiting", Message: "one waits"}}
				}
			}})
			var draft operator.Prepared
			if status, body := prepare(); status != http.StatusOK || json.Unmarshal(body, &draft) != nil || (draft.GoesOn == "1 waiting call would go on") != shown {
				t.Errorf("a draft is answered %d %s", status, body)
			}
			var out operator.IssueOutcome
			status, body := issue()
			if status != http.StatusOK || json.Unmarshal(body, &out) != nil || out.Target != "demo.item.reveal" ||
				(out.GoesOn == wentOn) != shown || (len(out.Warnings) == 1) != shown {
				t.Errorf("the issued grant is answered %d %s", status, body)
			}
			if !shown && (asked != 0 || strings.Contains(string(body), "goesOn") || strings.Contains(string(body), "warnings")) {
				t.Errorf("asked %d times with the queue kept from its operators, and answered %s", asked, body)
			}
			if held, verr := grant.Load(); verr != nil || len(held) != 1 {
				t.Errorf("held = %+v, %v", held, verr)
			}
		})
	}
}

// Nothing to say, or nobody to ask, is the grant alone, which is all an older client knows.
func TestAGrantIsIssuedWhateverIsKnownOfTheQueue(t *testing.T) {
	for name, letsOn := range map[string]func(grant.Grant, func(string, string) bool) (string, func(context.Context) (string, []view.Error)){
		"unwired": nil,
		"nothing to say": func(grant.Grant, func(string, string) bool) (string, func(context.Context) (string, []view.Error)) {
			return "", func(context.Context) (string, []view.Error) { return "", nil }
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, prepare, issue, _ := issuing(t, OperatorConfig{Consent: true, LetsOn: letsOn})
			for of, call := range map[string]func() (int, []byte){"a draft": prepare, "an issued grant": issue} {
				if status, body := call(); status != http.StatusOK || strings.Contains(string(body), "goesOn") || strings.Contains(string(body), "warnings") {
					t.Errorf("%s is answered %d %s", of, status, body)
				}
			}
		})
	}
}

// What waits is read before the grant is written, since a call that it lets on is gone a moment
// later. The look at what became of them takes its time, and nothing waits for it: the grant
// stands, its row is in the record ahead of those of the calls it let on, and the server
// answers its other operators.
func TestTheQueueIsLookedAtOnceTheGrantIsOnTheRecord(t *testing.T) {
	looking, seen := make(chan struct{}), make(chan struct{})
	t.Cleanup(func() {
		select {
		case <-seen:
		default:
			close(seen)
		}
	})
	addr, _, issue, sign := issuing(t, OperatorConfig{Consent: true, LetsOn: func(g grant.Grant, _ func(string, string) bool) (string, func(context.Context) (string, []view.Error)) {
		if held, verr := grant.Load(); verr != nil || len(held) != 0 {
			t.Errorf("asked what a grant lets on with %+v standing, %v, want it before that", held, verr)
		}
		if g.Target != "demo.item.reveal" || g.Agent != "demo-agent" {
			t.Errorf("asked about %+v", g)
		}
		return "", func(context.Context) (string, []view.Error) {
			close(looking)
			<-seen
			return wentOn, nil
		}
	}})
	answered := make(chan string, 1)
	go func() {
		_, body := issue()
		answered <- string(body)
	}()
	select {
	case <-looking:
	case <-time.After(20 * time.Second):
		t.Fatal("nobody looked at the queue")
	}
	if held, verr := grant.Load(); verr != nil || len(held) != 1 {
		t.Errorf("held = %+v, %v while the queue is looked at", held, verr)
	}
	if rows := ledgerEntries(t); len(rows) != 1 || rows[0].Cap != "operator.grant.issue" || rows[0].Outcome != "ran" {
		t.Errorf("the record has %+v while the queue is looked at, want the grant", rows)
	}
	meanwhile := make(chan int, 1)
	go func() {
		status, _ := postEnvelope(t, addr, sign(operator.VerbStatus, nil))
		meanwhile <- status
	}()
	select {
	case status := <-meanwhile:
		if status != http.StatusOK {
			t.Errorf("another call meanwhile is answered %d", status)
		}
	case <-time.After(10 * time.Second):
		t.Error("another call waits for the look to be over")
	}
	select {
	case body := <-answered:
		t.Fatalf("answered before the look was over: %s", body)
	default:
	}
	close(seen)
	if body := <-answered; !strings.Contains(body, "no longer waits") {
		t.Errorf("answered %s", body)
	}
}

// A look is for whoever asked, and ends with their request.
func TestTheLookAtTheQueueEndsWithTheRequest(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	signer, roster := enrolled(t, "tobi")
	const at = "https://rta.example.com"
	if verr := guard.EnableRemote(roster.Entries(), at); verr != nil {
		t.Fatal(verr)
	}
	ctx, hangUp := context.WithCancel(context.Background())
	defer hangUp()
	h := NewOperatorHandler(OperatorConfig{Roster: roster, URL: at, Agent: "demo-agent", Consent: true,
		LetsOn: func(grant.Grant, func(string, string) bool) (string, func(context.Context) (string, []view.Error)) {
			return "", func(looks context.Context) (string, []view.Error) {
				hangUp()
				if looks.Err() == nil {
					t.Error("the look goes on for a request that is over")
				}
				return "", nil
			}
		}})
	challenge := httptest.NewRecorder()
	h.ServeHTTP(challenge, httptest.NewRequest(http.MethodPost, "/operator/v1/challenge", nil))
	var minted struct{ Nonce string }
	if err := json.Unmarshal(challenge.Body.Bytes(), &minted); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	g := grant.Grant{Target: "demo.item.reveal", Agent: "demo-agent", From: grant.FromOperatorPrefix + "tobi",
		Issued: now, Expires: now.Add(15 * time.Minute), Server: at}
	grant.SignWith(signer.GrantSigner(), &g)
	raw, err := json.Marshal(g)
	if err != nil {
		t.Fatal(err)
	}
	env, err := json.Marshal(signer.Sign(at, minted.Nonce, operator.VerbGrantIssue, raw))
	if err != nil {
		t.Fatal(err)
	}
	res := httptest.NewRecorder()
	h.ServeHTTP(res, httptest.NewRequest(http.MethodPost, "/operator/v1/call", bytes.NewReader(env)).WithContext(ctx))
	if res.Code != http.StatusOK || ctx.Err() == nil {
		t.Errorf("answered %d %s, and looked: %v", res.Code, res.Body, ctx.Err() != nil)
	}
}
