package mcp

import (
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/lockdown"
	"github.com/this-is-tobi/rta/internal/operator"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A locked agent is refused on every tool — the ungated read tier
// included, which is the surface revoking grants never touched — the lock
// lands live on a running server, and lifting it restores the ordinary
// gates. The pin re-reads per call, so no restart appears anywhere in this
// test.
func TestALockedAgentIsRefusedEverythingUntilLifted(t *testing.T) {
	s := connect(t, Options{Agent: "claude"})

	if res := callTool(t, s, "demo_item_list", map[string]any{"name": "x"}); res.IsError {
		t.Fatalf("the read tier is closed before any lock exists: %s", res.Content[0].(*sdk.TextContent).Text)
	}
	l, verr := lockdown.Build("agent", "claude", "runaway loop", "", "terminal")
	if verr != nil {
		t.Fatal(verr)
	}
	if verr := lockdown.Add(l); verr != nil {
		t.Fatal(verr)
	}
	res := callTool(t, s, "demo_item_list", map[string]any{"name": "x"})
	if !res.IsError {
		t.Fatal("a locked agent's read went through")
	}
	text := res.Content[0].(*sdk.TextContent).Text
	if !strings.Contains(text, "core.lock.frozen") || !strings.Contains(text, "runaway loop") {
		t.Fatalf("the refusal neither names the lock nor carries its note: %s", text)
	}
	if _, _, verr := lockdown.Remove(lockdown.KindAgent, "claude"); verr != nil {
		t.Fatal(verr)
	}
	if res := callTool(t, s, "demo_item_list", map[string]any{"name": "x"}); res.IsError {
		t.Fatalf("the lifted lock still refuses: %s", res.Content[0].(*sdk.TextContent).Text)
	}
}

// A client starts a fresh server at every session, so a lock file written
// over after the lock was placed was an unlock for the next one: the pin had
// no verified set to hold and served the agent it was aimed at, with a line on
// a stderr nobody reads. Nothing is let through until the file verifies.
func TestAServerStartedOverACorruptLockFileRefusesEveryCall(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	l, verr := lockdown.Build("agent", "claude", "runaway loop", "", "terminal")
	if verr != nil {
		t.Fatal(verr)
	}
	if verr := lockdown.Add(l); verr != nil {
		t.Fatal(verr)
	}
	if err := os.WriteFile(lockdown.Path(), []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := connectWith(t, testRegistry(t), Options{Agent: "claude"})

	res := callTool(t, s, "demo_item_list", map[string]any{"name": "x"})
	if !res.IsError {
		t.Fatal("an agent was served by a server that could not verify the lock on it")
	}
	if text := res.Content[0].(*sdk.TextContent).Text; !strings.Contains(text, "core.lock.unverified") {
		t.Fatalf("the refusal does not say the locks are what do not verify: %s", text)
	}
}

// A lock is the "stop asking me" control: with consent on, a locked
// agent's call is refused outright, never parked as a question for the
// operator who just locked it.
func TestALockedAgentsCallIsNeverParked(t *testing.T) {
	s := connect(t, Options{
		Consent:     true,
		ConsentWait: 5 * time.Second,
		Agent:       "claude",
	})
	l, _ := lockdown.Build("agent", "claude", "", "", "terminal")
	if verr := lockdown.Add(l); verr != nil {
		t.Fatal(verr)
	}
	res := callTool(t, s, "demo_item_reveal", map[string]any{"key": "db-password"})
	if !res.IsError || !strings.Contains(res.Content[0].(*sdk.TextContent).Text, "core.lock.frozen") {
		t.Fatalf("a locked agent's call was not refused as locked: %+v", res)
	}
	pending, err := consent.Pending()
	if err != nil || len(pending) != 0 {
		t.Fatalf("the refused call parked anyway: %+v, %v", pending, err)
	}
}

// The lock verbs over the operator channel, end to end: place a lock on an
// agent from an enrolled operator's key, see it listed, lift it — and the
// stored row is attributed to the operator who placed it, not to the
// machine it landed on.
func TestLockVerbsFreezeAndLiftOverTheChannel(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	signer, roster := enrolled(t, "tobi")
	addr := startOperatorWith(t, OperatorConfig{Roster: roster, Agent: "claude"})
	at := "http://" + addr
	call := func(verb string, payload []byte) (int, []byte) {
		return postEnvelope(t, addr, signer.Sign(at, fetchChallenge(t, addr), verb, payload))
	}

	status, body := call(operator.VerbLockAdd, []byte(`{"kind":"agent","name":"claude","note":"incident 42"}`))
	if status != http.StatusOK {
		t.Fatalf("lock.add: %d — %s", status, body)
	}
	locks, verr := lockdown.Load()
	if verr != nil || len(locks) != 1 || locks[0].By != grant.FromOperatorPrefix+"tobi" {
		t.Fatalf("the placed lock is not attributed to the operator: %+v, %v", locks, verr)
	}

	status, body = call(operator.VerbLockList, nil)
	if status != http.StatusOK || !strings.Contains(string(body), "incident 42") {
		t.Fatalf("lock.list: %d — %s", status, body)
	}

	if _, body := call(operator.VerbLockAdd, []byte(`{"kind":"agnet","name":"x"}`)); errCode(t, body) != "core.lock.kind" {
		t.Fatalf("a typo'd kind was accepted over the wire: %s", body)
	}

	status, body = call(operator.VerbLockRm, []byte(`{"kind":"agent","name":"claude"}`))
	if status != http.StatusOK || !strings.Contains(string(body), `"removed":true`) {
		t.Fatalf("lock.rm: %d — %s", status, body)
	}
	if locks, _ := lockdown.Load(); len(locks) != 0 {
		t.Fatalf("the lifted lock survives: %+v", locks)
	}
}

// A locked operator key gets no verb at all — the check sits past the
// signature and before the role gate, so even lock.rm is refused: first
// lock wins, and recovery for a fully locked-out roster is a person at the
// machine's own terminal, which is where lockdown.Remove runs directly.
func TestALockedOperatorKeyGetsNoVerb(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	signer, roster := enrolled(t, "tobi")
	addr := startOperatorWith(t, OperatorConfig{Roster: roster})
	at := "http://" + addr
	call := func(verb string, payload []byte) (int, []byte) {
		return postEnvelope(t, addr, signer.Sign(at, fetchChallenge(t, addr), verb, payload))
	}

	l, _ := lockdown.Build("operator", "tobi", "key reported stolen", "", "terminal")
	if verr := lockdown.Add(l); verr != nil {
		t.Fatal(verr)
	}
	for _, verb := range []string{operator.VerbStatus, operator.VerbLockRm} {
		status, body := call(verb, []byte(`{"kind":"operator","name":"tobi"}`))
		if errCode(t, body) != "core.lock.operator" {
			t.Fatalf("%s from a locked key: %s", verb, body)
		}
		if status != http.StatusForbidden {
			t.Fatalf("%s from a locked key: HTTP %d, want 403", verb, status)
		}
		if !strings.Contains(string(body), "key reported stolen") {
			t.Fatalf("the refusal does not carry the note written for the locked party: %s", body)
		}
		var refused struct{ Error view.Error }
		if err := json.Unmarshal(body, &refused); err != nil {
			t.Fatal(err)
		}
		if want := "a person at this server's machine lifts it with `rta lock rm tobi --kind operator`"; refused.Error.Hint != want {
			t.Fatalf("the refusal hands on another command than %s: %s", want, refused.Error.Hint)
		}
	}

	// The terminal is the recovery path.
	if _, _, verr := lockdown.Remove(lockdown.KindOperator, "tobi"); verr != nil {
		t.Fatal(verr)
	}
	if status, body := call(operator.VerbStatus, nil); status != http.StatusOK {
		t.Fatalf("the lifted operator lock still refuses: %d — %s", status, body)
	}
}

// What an approval says of the locks is what this process will do to the call, and it
// remembers the locks it saw when their file is gone (lockdown.Pin): read afresh, the file
// that was deleted would say that nothing holds the call it is about to refuse.
func TestAnApprovalNamesTheLocksTheServerStillHolds(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	signer, roster := enrolled(t, "tobi")
	addr := startOperatorWith(t, OperatorConfig{
		Roster: roster, Agent: "gateway", Consent: true,
		Answer: func(operator.AnswerSpec, string) (operator.AnswerOutcome, *view.Error) {
			return operator.AnswerOutcome{Cap: "note.rm", Credential: "ci-bot"}, nil
		},
	})
	at := "http://" + addr
	answer := func(allow bool) (held []string) {
		t.Helper()
		payload, err := json.Marshal(operator.AnswerSpec{ID: "a1", Digest: "d", Allow: allow})
		if err != nil {
			t.Fatal(err)
		}
		status, body := postEnvelope(t, addr, signer.Sign(at, fetchChallenge(t, addr), operator.VerbConsentAnswer, payload))
		var out operator.AnswerOutcome
		if err := json.Unmarshal(body, &out); err != nil || status != http.StatusOK {
			t.Fatalf("the answer came back as %d: %s", status, body)
		}
		for _, l := range out.Locks {
			held = append(held, l.Said())
		}
		return held
	}
	if held := answer(true); len(held) > 0 {
		t.Errorf("with no lock placed the approval names %v", held)
	}
	for _, l := range [][2]string{{"credential", "ci-bot"}, {"agent", "gateway"}, {"agent", "another"}} {
		lock, verr := lockdown.Build(l[0], l[1], "", "", "terminal")
		if verr != nil {
			t.Fatal(verr)
		}
		if verr := lockdown.Add(lock); verr != nil {
			t.Fatal(verr)
		}
	}
	const want = "agent gateway, credential ci-bot"
	if held := strings.Join(answer(true), ", "); held != want {
		t.Errorf("the approval names %q, want %q", held, want)
	}
	if held := answer(false); len(held) > 0 {
		t.Errorf("a denial, which releases nothing, names %v", held)
	}
	if err := os.Remove(lockdown.Path()); err != nil {
		t.Fatal(err)
	}
	if held := strings.Join(answer(true), ", "); held != want {
		t.Errorf("with the file of the locks deleted under it the server names %q, want %q", held, want)
	}
}

// lockdown's credential-name bound must track this package's
// maxCredentialName: the bridge matches locks against credentialName's
// bounded output, so any name the bridge can present must be one Add
// accepts — both constants are visible here, which makes this the one
// place the agreement can be pinned.
func TestACredentialLockCanNameEverythingTheBridgePresents(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	longest := strings.Repeat("a", maxCredentialName)
	if _, verr := lockdown.Build("credential", longest, "", "", "terminal"); verr != nil {
		t.Fatalf("a name at the bridge's own bound refused: %v", verr)
	}
	if _, verr := lockdown.Build("credential", longest+"a", "", "", "terminal"); verr == nil {
		t.Fatal("a name past the bridge's bound enrolled — it could never match")
	}
}

// A lock placed while a call sits parked must poison that call: the top
// check ran before it parked, so the pin is consulted again on the way out
// of consent — an approval races a lock, the lock wins.
func TestALockPlacedWhileParkedPoisonsTheApproval(t *testing.T) {
	s := connect(t, Options{
		Consent:     true,
		ConsentWait: 20 * time.Second,
		Agent:       "claude",
	})
	over := t.Context()
	go func() {
		deadline := time.Now().Add(15 * time.Second)
		for time.Now().Before(deadline) && over.Err() == nil {
			pending, err := consent.Pending()
			if err == nil && len(pending) > 0 {
				l, _ := lockdown.Build("agent", "claude", "locked mid-park", "", "terminal")
				if verr := lockdown.Add(l); verr != nil {
					t.Errorf("Add: %v", verr)
				}
				if err := consent.Decide(pending[0].ID, true, "test"); err != nil {
					t.Errorf("Decide: %v", err)
				}
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		if over.Err() == nil {
			t.Error("no request was ever parked")
		}
	}()
	res := callTool(t, s, "demo_item_reveal", map[string]any{"key": "db-password"})
	if !res.IsError {
		t.Fatal("an approval that raced a lock ran the call")
	}
	if text := res.Content[0].(*sdk.TextContent).Text; !strings.Contains(text, "core.lock.frozen") {
		t.Fatalf("the poisoned approval is not refused as locked: %s", text)
	}
}
