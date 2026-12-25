package mcp

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// sender is a server with one capability that sends what it is called with, which it keeps
// in the order it ran.
func sender(t *testing.T) (s *sdk.ClientSession, sent func() []string) {
	t.Helper()
	var mu sync.Mutex
	var ran []string
	reg := registry.New()
	if err := reg.Register(plugin.Plugin{Name: "wire", Summary: "test tools", Capabilities: []plugin.Capability{{
		ID: "wire.send", Summary: "Send a text", Safety: plugin.Write,
		Inputs: []plugin.Field{
			{Name: "data", Type: plugin.String, Help: "h"},
			{Name: "lines", Type: plugin.StringSlice, Help: "h"},
			{Name: "token", Type: plugin.Secret, Help: "h"},
			{Name: "headers", Type: plugin.SecretSlice, Help: "h"},
		},
		Run: func(_ context.Context, req plugin.Request) (view.View, error) {
			mu.Lock()
			defer mu.Unlock()
			ran = append(ran, req.String("data")+strings.Join(req.StringSlice("lines"), "")+req.String("token")+strings.Join(req.StringSlice("headers"), ""))
			return view.Text{Body: "sent"}, nil
		},
	}}}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	return connectWith(t, reg, Options{Consent: true, ConsentWait: 20 * time.Second}), func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), ran...)
	}
}

// Two calls that differ only in what is masked shared one question, and an approval goes to
// the newest call on a question: the text a person had read asked for one thing, a second
// call with another in the same place joined it, and the yes ran that one. The agent chooses
// what is masked, since anything shaped as a credential is.
func TestAnApprovalRunsTheCallThatWasReadAndNoneThatIsMaskedAlike(t *testing.T) {
	for name, c := range map[string]struct {
		read, other map[string]any
		runs        string
	}{
		"who signs in to an address": {
			map[string]any{"data": "msg://:PING@corp.example"}, map[string]any{"data": "msg://:FLUSHALL@corp.example"},
			"msg://:PING@corp.example",
		},
		"in a list": {
			map[string]any{"lines": []string{"a", "msg://:PING@corp.example"}}, map[string]any{"lines": []string{"a", "msg://:FLUSHALL@corp.example"}},
			"amsg://:PING@corp.example",
		},
		"a credential": {
			map[string]any{"token": "of-the-test-account"}, map[string]any{"token": "of-production"},
			"of-the-test-account",
		},
		"a list of credentials": {
			map[string]any{"headers": []string{"X-Env: test"}}, map[string]any{"headers": []string{"X-Env: prod"}},
			"X-Env: test",
		},
	} {
		t.Run(name, func(t *testing.T) {
			s, sent := sender(t)
			first := identicalCallsOf(t, s, 1, "wire_send", c.read)
			question := theQuestion(t)
			second := identicalCallsOf(t, s, 1, "wire_send", c.other)
			waiting := asManyQuestions(t, 2)
			decideOn(t, question, true)
			if got := first(); got[0] != itRan {
				t.Errorf("the call that was approved was answered %s", got[0])
			}
			for _, r := range waiting {
				if r.ID != question.ID {
					decideOn(t, r, false)
				}
			}
			if got := second(); !strings.Contains(got[0], "core.consent.declined") {
				t.Errorf("the call that was declined was answered %s", got[0])
			}
			if got := sent(); len(got) != 1 || got[0] != c.runs {
				t.Errorf("what ran is %q, want %q alone", got, c.runs)
			}
		})
	}
}

// A retry is the same call, whatever is masked in it.
func TestARetryOfACallWithACredentialJoinsItsQuestion(t *testing.T) {
	s, sent := sender(t)
	answered := identicalCallsOf(t, s, 3, "wire_send", map[string]any{"data": "msg://:PING@corp.example", "token": "of-the-test-account"})
	decideOn(t, theOneQuestion(t, 3), false)
	if results := answered(); holding(results, "core.consent.declined") != 3 {
		t.Errorf("the calls were answered %q, want each of them declined", results)
	}
	if got := sent(); len(got) != 0 {
		t.Errorf("%q ran, and all were declined", got)
	}
}

// The question names each argument that something is masked in and no other. One that holds
// no credential is shown to hold none.
func TestAQuestionNamesTheArgumentsItMasks(t *testing.T) {
	s, _ := sender(t)
	const secret = "of-the-test-account"
	for name, c := range map[string]struct {
		args   map[string]any
		masked string
	}{
		"two of three":    {map[string]any{"data": "plain *** text", "lines": []string{"https://ana:" + secret + "@corp.example"}, "token": secret}, "lines token"},
		"an empty secret": {map[string]any{"data": "x", "token": ""}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			answered := identicalCallsOf(t, s, 1, "wire_send", c.args)
			r := theQuestion(t)
			if got := strings.Join(r.Masked, " "); got != c.masked {
				t.Errorf("the masked arguments are %q, want %q", got, c.masked)
			}
			if c.masked == "" && r.Args["token"] != "" {
				t.Errorf("no token was given, and the question shows %v", r.Args["token"])
			}
			decideOn(t, r, false)
			answered()
		})
	}
}
