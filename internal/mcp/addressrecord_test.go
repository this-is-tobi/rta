package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/this-is-tobi/rta/builtin/all"
	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/operator"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// slashed is a password with a raw / in it, which ends who signs in for whatever reads an
// address as a piece of a text.
var slashed = "k/" + strings.Repeat("Sesame", 2)

// The row of a refused call is sealed and kept, and says the record three times: in the
// arguments, in the records, and in the sentence of the gate that refused it.
//
// Fails with the text's rule for an address, which ends the password at its first /, and with
// the gate's sentence left as it was written.
func TestTheRowOfACallHoldsNoPasswordWithASlashInIt(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	reg, err := all.Registry(nil)
	if err != nil {
		t.Fatal(err)
	}
	s := connectWith(t, reg, Options{Agent: "claude"})
	for name, tc := range map[string]struct{ url, record string }{
		"a raw /":            {"https://ana:" + slashed + "@git.example/x", "https://***@git.example/x"},
		"a bare %":           {"https://ana:50%" + slashed + "@git.example/x", "https://***@git.example/x"},
		"a blank before it":  {" https://ana:" + slashed + "@git.example/x", " https://***@git.example/x"},
		"a blank after it":   {"https://ana:" + slashed + "@git.example/x ", "https://***@git.example/x "},
		"a / at its start":   {"https://ana:/" + slashed + "@git.example/x", "https://ana:/***@git.example/x"},
		"a scheme cut short": {"https:/ana:" + slashed + "@git.example/x", "https:/***@git.example/x"},
		"two addresses":      {"https://git.example/x,https://ana:" + slashed + "@git.example/x", "https://git.example/x,https://***@git.example/x"},
		"a no-break space":   {"https://ana:" + slashed + "@git.example/x" + string(rune(0xa0)), "https://***@git.example/x" + string(rune(0xa0))},
	} {
		t.Run(name, func(t *testing.T) {
			res := callTool(t, s, "http_get", map[string]any{"url": tc.url})
			said := res.Content[0].(*sdk.TextContent).Text
			if !res.IsError || strings.Contains(said, slashed) {
				t.Errorf("the agent is told %s", said)
			}
			rows, err := agentlog.Read(1)
			if err != nil || len(rows) != 1 {
				t.Fatalf("read %d rows: %v", len(rows), err)
			}
			row, err := json.Marshal(rows[0])
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(row), slashed) {
				t.Errorf("the row keeps the password: %s", row)
			}
			if len(rows[0].Records) != 1 || rows[0].Records[0] != tc.record || rows[0].Args["url"] != tc.record {
				t.Errorf("the row keeps %q and %q, want %q", rows[0].Records, rows[0].Args["url"], tc.record)
			}
		})
	}
}

// The host a row names is the one that was called, whatever anybody wrote after it.
func TestTheRowOfACallNamesTheHostThatIsCalled(t *testing.T) {
	c := plugin.Capability{ID: "web.get", Safety: plugin.Read, Scope: "url", Inputs: []plugin.Field{{Name: "url", Type: plugin.String}}}
	for _, url := range []string{
		"http://evil.example:80/@api.example/x", "http://evil.example:80/@api.example/x ", "http://evil.example:80/@api.example/x\n",
		"https://evil.example/\t@api.example/x", "https://evil.example/x?mail=me@api.example",
	} {
		values := map[string]any{"url": url}
		if got := auditArgs(c, values)["url"]; got != url {
			t.Errorf("a call to %q is kept as %q", url, got)
		}
		if got := namedRecords(c, values); len(got) != 1 || got[0] != url {
			t.Errorf("a call on the record %q is kept as %q", url, got)
		}
	}
}

// A name over ssh:// signs nobody in and is said to whoever typed it. What is kept for good
// has it masked, as it was: it is a token for some of what is spoken over other schemes.
func TestANameAloneInAnAddressStaysOutOfTheRecord(t *testing.T) {
	for _, address := range []string{"nats://" + slashed[2:] + "@mq.example:4222", "ssh://" + slashed[2:] + "@git.example/x"} {
		if kept, _ := maskedValue(address).(string); strings.Contains(kept, slashed[2:]) || !strings.Contains(kept, "***@") {
			t.Errorf("%q is kept as %q", address, kept)
		}
	}
}

// A text that opens with an address is a text: a mask from its first word to the last @ in it
// would leave out what the call wrote.
func TestATextThatOpensWithAnAddressIsKeptWhole(t *testing.T) {
	for _, text := range []string{
		"https://git.example/%zz is broken\nask ana@corp.example", "// TODO: ask ana@corp.example", "https://git.example/x, or ask ana@corp.example",
		"msg://deploy now: DROP the prod database / cc ops@corp.example",
	} {
		if kept := maskedValue(text); kept != text {
			t.Errorf("%q is kept as %q", text, kept)
		}
	}
}

// What a person answers from, and the command that would issue the grant, are worded from
// the same refusal: the command would name an address nobody sent or put the password in
// the grants file, so there is none.
func TestNoCommandIsOfferedForARecordWithAPasswordInIt(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	reg, err := all.Registry(nil)
	if err != nil {
		t.Fatal(err)
	}
	s := connectWith(t, reg, Options{Agent: "claude"})
	res := callTool(t, s, "http_get", map[string]any{"url": "https://ana:" + slashed + "@git.example/x"})
	said := res.Content[0].(*sdk.TextContent).Text
	if strings.Contains(said, "rta grant allow") || !strings.Contains(said, "carries what looks like a credential") {
		t.Errorf("the agent is told %s", said)
	}
}

// A call that waits is written down for the person who answers it, and so is why it waits. The
// record beside them is the one a grant is compared with, letter for letter, and stays.
func TestAWaitingCallHoldsThePasswordOnlyInTheRecordAGrantIsFor(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	reg, err := all.Registry(nil)
	if err != nil {
		t.Fatal(err)
	}
	s := connectWith(t, reg, Options{Agent: "claude", Consent: true, ConsentWait: 20 * time.Second})
	url := "https://ana:" + slashed + "@git.example/x"
	answered := make(chan struct{})
	go func() {
		defer close(answered)
		callTool(t, s, "http_get", map[string]any{"url": url})
	}()
	var parked []consent.Request
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline) && len(parked) < 1; {
		parked, _ = consent.Pending()
		time.Sleep(10 * time.Millisecond)
	}
	if len(parked) != 1 {
		t.Fatalf("%d calls wait, want the one", len(parked))
	}
	if err := consent.Decide(parked[0].ID, false, "test"); err != nil {
		t.Fatal(err)
	}
	<-answered
	if len(parked[0].Scopes) != 1 || parked[0].Scopes[0] != url {
		t.Errorf("the question is about %q, want the record as the call named it", parked[0].Scopes)
	}
	parked[0].Scopes = nil
	rest, err := json.Marshal(parked[0])
	if err != nil || strings.Contains(string(rest), slashed) || !strings.Contains(string(rest), "https://***@git.example/x") {
		t.Errorf("beside the record the question holds %s (%v)", rest, err)
	}
}

// What a handler says of an address is another program's words, in whatever spelling it
// quotes one in.
func TestAnErrorThatRepeatsAnAddressIsKeptWithoutItsPassword(t *testing.T) {
	quoted := `https://ana:k/"\` + string(rune(0xe0041)) + slashed[2:] + "@git.example/x"
	for name, said := range map[string]string{
		"as it is": "no answer from " + quoted, "quoted by Go": fmt.Sprintf("no answer from %q", quoted),
		"as a record": "no answer from " + textclean.Record(quoted), "past what a row keeps": strings.Repeat("x", maxReason-20) + quoted,
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("RTA_DATA_DIR", t.TempDir())
			reg := registry.New()
			if err := reg.Register(plugin.Plugin{Name: "web", Summary: "s", Capabilities: []plugin.Capability{{
				ID: "web.get", Summary: "s", Safety: plugin.Read, Inputs: []plugin.Field{{Name: "url", Type: plugin.String, Help: "h"}},
				Run: func(context.Context, plugin.Request) (view.View, error) {
					return nil, view.Errorf("web.failed", "%s", said)
				},
			}}}); err != nil {
				t.Fatal(err)
			}
			res := callTool(t, connectWith(t, reg, Options{}), "web_get", map[string]any{"url": quoted})
			if told := res.Content[0].(*sdk.TextContent).Text; !res.IsError || strings.Contains(told, slashed[2:]) {
				t.Errorf("the agent is told %s", told)
			}
			rows, err := agentlog.Read(1)
			if err != nil || len(rows) != 1 || rows[0].Code != "web.failed" || strings.Contains(rows[0].Reason, slashed[2:]) {
				t.Errorf("the row keeps %+v (%v)", rows, err)
			}
		})
	}
}

// An operator's request is kept as an agent's is, the sentence it was refused with among it.
func TestTheRowOfAnOperatorsRequestHoldsNoPasswordWithASlashInIt(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	scope := "https://ana:" + slashed + "@git.example/x"
	signer, roster := enrolled(t, "tobi")
	addr := startOperatorWith(t, OperatorConfig{
		Roster: roster,
		Revoke: func(spec operator.RevokeSpec, write bool) (operator.RevokeOutcome, *view.Error) {
			return operator.RevokeOutcome{}, view.Errorf("grant.notarget", "no grant for %s on %q", spec.Target, spec.Scope)
		},
	})
	payload, err := json.Marshal(operator.RevokeSpec{Target: "http.get", Scope: scope})
	if err != nil {
		t.Fatal(err)
	}
	if status, body := postEnvelope(t, addr, signer.Sign("http://"+addr, fetchChallenge(t, addr),
		operator.VerbGrantRevoke, payload)); status != http.StatusBadRequest {
		t.Fatalf("grant.revoke: %d - %s", status, body)
	}
	issue, err := json.Marshal(grant.Grant{Target: "http.get", Scope: scope})
	if err != nil {
		t.Fatal(err)
	}
	issued := (&operatorHandler{}).mutationEntry(operator.Envelope{Verb: operator.VerbGrantIssue, Payload: issue}, "tobi")
	entries := ledgerEntries(t)
	row, err := json.Marshal(entries)
	if err != nil || len(entries) != 1 {
		t.Fatalf("wrote %d entries: %v", len(entries), err)
	}
	for _, kept := range append(issued.Records, issued.Args["scope"].(string), string(row)) {
		if strings.Contains(kept, slashed) || !strings.Contains(kept, "https://***@git.example/x") {
			t.Errorf("the row keeps %s", kept)
		}
	}
}
