package mcp

import (
	"context"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/consent"
)

// Two credentials of one server that send the same call are two questions, and each says
// who asked: a person answers the one they mean, and the record of the answer agrees.
func TestAQuestionNamesTheCredentialThatAskedOverHTTP(t *testing.T) {
	tokens := map[string]string{"alice": "tok-a-0123456789abcdef", "bob": "tok-b-0123456789abcdef"}
	addr := startRemote(t, Options{Agent: "gateway", Consent: true, ConsentWait: 20 * time.Second},
		StaticTokenVerifier(map[string]string{tokens["alice"]: "alice", tokens["bob"]: "bob"}))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	type result struct {
		who string
		ran bool
		err error
	}
	results := make(chan result, len(tokens))
	for who, token := range tokens {
		session, err := openSession(ctx, t, "http://"+addr, token)
		if err != nil {
			t.Fatal(err)
		}
		go func() {
			res, err := session.CallTool(ctx, &sdk.CallToolParams{Name: "demo_item_reveal", Arguments: map[string]any{"key": "db-password"}})
			results <- result{who, err == nil && !res.IsError, err}
		}()
	}

	asked := map[string]consent.Request{}
	for len(asked) < len(tokens) {
		waiting, err := consent.Pending()
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range waiting {
			asked[r.Credential] = r
		}
		if ctx.Err() != nil {
			t.Fatalf("the questions that were parked name %v", asked)
		}
		time.Sleep(10 * time.Millisecond)
	}
	for who := range tokens {
		r, ok := asked[who]
		if !ok || r.Agent != "gateway" {
			t.Fatalf("no question names %s: %+v", who, asked)
		}
		if err := consent.Decide(r.ID, who == "bob", "test"); err != nil {
			t.Fatal(err)
		}
	}
	for range tokens {
		if got := <-results; got.err != nil || got.ran != (got.who == "bob") {
			t.Errorf("the answer to bob alone gave %+v", got)
		}
	}
	entries, err := agentlog.Read(0)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if ran := e.Outcome == agentlog.Ran; ran != (e.Credential == "bob") {
			t.Errorf("the record says %s of the call of %q", e.Outcome, e.Credential)
		}
	}
}
