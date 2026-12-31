package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/this-is-tobi/rta/builtin/audit"
	httpplugin "github.com/this-is-tobi/rta/builtin/http"
	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/lockdown"
	"github.com/this-is-tobi/rta/internal/pathguard"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// What the operator's configuration fills in is what a call runs with, and not something the
// agent that made it is told before a person has let it through.

// watchReg holds one read an agent needs a grant for, whose records the configuration may
// list, and a call of it that a person let through answers with what it ran on.
func watchReg(t *testing.T) (*registry.Registry, plugin.Capability) {
	t.Helper()
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	c := plugin.Capability{
		ID: "watch.sites", Summary: "asks each site", Safety: plugin.Read, NeedsGrant: true, Scope: "urls",
		Inputs: []plugin.Field{{Name: "urls", Type: plugin.StringSlice, Config: "sites", Help: "which"}},
		Run: func(_ context.Context, req plugin.Request) (view.View, error) {
			return view.Text{Body: strings.Join(req.StringSlice("urls"), " ")}, nil
		},
	}
	reg := registry.New()
	if err := reg.Register(plugin.Plugin{Name: "watch", Summary: "watch", Capabilities: []plugin.Capability{c}}); err != nil {
		t.Fatal(err)
	}
	return reg, c
}

// listing is a configuration that holds the sites watchReg's read asks when it is sent none.
func listing(sites ...any) func(string) map[string]any {
	return func(string) map[string]any { return map[string]any{"sites": sites} }
}

const (
	privateSite = "https://vpn.corp.internal/"
	hookedSite  = "http://192.168.1.20:8123/api/webhook/3f1c2d4e"
)

// The same words for every list, since what differs between two of them is what an agent
// would read: how many there are, that one holds a credential or is blank, which of them a
// grant covers. The record says all of it to the operator.
func TestARefusalSaysNothingOfTheRecordsTheConfigurationNames(t *testing.T) {
	const want = "no active grant for watch_sites on the operator's own configured urls"
	for name, c := range map[string]struct {
		sites   []any
		granted string
		reason  string
	}{
		"one":                      {[]any{privateSite}, "", "watch_sites " + privateSite},
		"several":                  {[]any{privateSite, hookedSite, "https://a.example/", "https://b.example/", "https://c.example/"}, "", "watch_sites " + hookedSite},
		"one that holds a token":   {[]any{privateSite + "?token=" + strings.Repeat("s3cr3t", 3)}, "", "token=***"},
		"one of white space":       {[]any{" ", privateSite}, "", privateSite},
		"one spelled as a drawing": {[]any{`"https://vpn.corp.internal/\n"`}, "", "vpn.corp.internal"},
		"one of them granted":      {[]any{privateSite, hookedSite}, hookedSite, "watch_sites " + privateSite},
	} {
		t.Run(name, func(t *testing.T) {
			reg, _ := watchReg(t)
			s := connectWith(t, reg, Options{Agent: "claude", Config: listing(c.sites...)})
			if c.granted != "" {
				issue(t, grant.Grant{Target: "watch.sites", Scope: c.granted, Agent: "claude"})
			}
			said := told(t, callTool(t, s, "watch_sites", nil))
			if said["code"] != "core.grant.required" || said["message"] != want {
				t.Errorf("the agent is told %q (%v), want %q", said["message"], said["code"], want)
			}
			if want := "a person has to allow this first — ask the operator to run `rta agent log --detail`, whose row for this call " +
				"names each record that no grant covers, and ask the operator to run " +
				"`rta grant allow watch.sites '<record>' --agent claude --ttl 15m` for each"; said["hint"] != want {
				t.Errorf("the hint is\n%q, want\n%q", said["hint"], want)
			}
			if rec := lastRecord(t); !strings.Contains(rec.Reason, c.reason) || len(rec.Records) != len(c.sites) {
				t.Errorf("the record does not name what was refused: %q, %q", rec.Reason, rec.Records)
			}
		})
	}
}

// The five audits of a cluster take their namespace from the configuration the same way.
func TestARefusalSaysNothingOfTheNamespaceTheConfigurationNames(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	reg := registry.New()
	if err := reg.Register(audit.Plugin(func() []plugin.Capability { return nil }, func(context.Context) view.View { return nil })); err != nil {
		t.Fatal(err)
	}
	s := connectWith(t, reg, Options{Config: func(string) map[string]any { return map[string]any{"namespace": "payroll"} }})
	for _, tool := range []string{"audit_kube_eol", "audit_kube_netpol", "audit_kube_podsecurity", "audit_kube_quotas", "audit_kube_rbac"} {
		text := refusalText(t, callTool(t, s, tool, nil))
		if !strings.Contains(text, "no active grant for "+tool+" on the operator's own configured namespace") || strings.Contains(text, "payroll") {
			t.Errorf("the agent is told %s", text)
		}
		if rec := lastRecord(t); !strings.Contains(rec.Reason, "payroll") {
			t.Errorf("the record does not name the namespace: %q", rec.Reason)
		}
	}
}

// The list of http.watch is the one an operator writes private hosts into, and a grant on one
// site of it tells no more of the others.
func TestAnAgentIsNotToldTheSitesHttpWatchIsConfiguredWith(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	reg := registry.New()
	if err := reg.Register(httpplugin.Plugin()); err != nil {
		t.Fatal(err)
	}
	s := connectWith(t, reg, Options{Config: func(string) map[string]any {
		return map[string]any{"watch": map[string]any{"urls": []any{privateSite, hookedSite}, "local-network": true}}
	}})
	first := refusalText(t, callTool(t, s, "http_watch", nil))
	if !strings.Contains(first, "no active grant for http_watch on the operator's own configured urls") ||
		strings.Contains(first, "vpn.corp") || strings.Contains(first, "192.168") {
		t.Errorf("the agent is told %s", first)
	}
	issue(t, grant.Grant{Target: "http.watch", Scope: privateSite})
	if text := refusalText(t, callTool(t, s, "http_watch", nil)); text != first {
		t.Errorf("with a grant on one of the two the agent is told %s, want what it was told before", text)
	}
	text := refusalText(t, callTool(t, s, "http_watch", map[string]any{"urls": []any{"https://mine.example/"}}))
	if !strings.Contains(text, "no active grant for http_watch https://mine.example/") || strings.Contains(text, "vpn.corp") {
		t.Errorf("of its own address the agent is told %s", text)
	}
}

// What an agent sends takes the place of what is configured, whole, and is named to it as it
// always was. A list the configuration leaves empty names nothing to keep from it either.
func TestARecordTheAgentSentIsNamedInItsRefusal(t *testing.T) {
	reg, _ := watchReg(t)
	s := connectWith(t, reg, Options{Config: listing(privateSite)})
	for _, sent := range []string{"https://mine.example/", privateSite} {
		text := refusalText(t, callTool(t, s, "watch_sites", map[string]any{"urls": []any{sent}}))
		if !strings.Contains(text, "no active grant for watch_sites "+sent) ||
			!strings.Contains(text, "`rta grant allow watch.sites "+sent+" --ttl 15m`") ||
			strings.Contains(text, "configured") || sent != privateSite && strings.Contains(text, privateSite) {
			t.Errorf("sent %s and told %s", sent, text)
		}
	}

	reg, _ = watchReg(t)
	s = connectWith(t, reg, Options{Config: listing()})
	if text := refusalText(t, callTool(t, s, "watch_sites", nil)); !strings.Contains(text, "`rta grant allow watch.sites --ttl 15m`") {
		t.Errorf("an empty list is refused as %s", text)
	}
}

// A grant that ended, or is out of pace, is told of by its own sentence, and that one named
// the record the grant was on.
func TestAGrantThatEndedDoesNotNameTheRecordTheConfigurationDoes(t *testing.T) {
	reg, _ := watchReg(t)
	s := connectWith(t, reg, Options{Config: listing(privateSite)})
	issue(t, grant.Grant{Target: "watch.sites", Scope: privateSite, MaxUses: 1})
	if res := callTool(t, s, "watch_sites", nil); res.IsError {
		t.Fatalf("a granted call was refused: %+v", res.Content)
	}
	if text := refusalText(t, callTool(t, s, "watch_sites", nil)); strings.Contains(text, "vpn.corp") {
		t.Errorf("the agent is told %s", text)
	}
	if rec := lastRecord(t); !strings.Contains(rec.Reason, privateSite) || !strings.Contains(rec.Reason, "1 of 1 use") {
		t.Errorf("the record does not say which grant ended: %q", rec.Reason)
	}

	reg, _ = watchReg(t)
	s = connectWith(t, reg, Options{Config: listing(privateSite)})
	issue(t, grant.Grant{Target: "watch.sites", Scope: privateSite, RateMax: 1, RateWindow: "1h"})
	if res := callTool(t, s, "watch_sites", nil); res.IsError {
		t.Fatalf("a granted call was refused: %+v", res.Content)
	}
	if text := refusalText(t, callTool(t, s, "watch_sites", nil)); !strings.Contains(text, "core.grant.rate") || strings.Contains(text, "vpn.corp") {
		t.Errorf("out of pace, the agent is told %s", text)
	}
}

// The operator answers for what will run, so the page names it. Whatever becomes of the
// question, the agent hears of its call and not of the list.
func TestTheConsentPageNamesTheConfiguredRecordsAndTheAnswerDoesNot(t *testing.T) {
	for name, c := range map[string]struct {
		wait time.Duration
		code string
	}{
		"declined":        {20 * time.Second, "core.consent.declined"},
		"nobody answered": {time.Second, "core.consent.expired"},
	} {
		t.Run(name, func(t *testing.T) {
			reg, _ := watchReg(t)
			s := connectWith(t, reg, Options{Consent: true, ConsentWait: c.wait, Config: listing(privateSite, hookedSite)})
			answered := make(chan *sdk.CallToolResult, 1)
			go func() { answered <- callTool(t, s, "watch_sites", nil) }()
			question := theQuestion(t)
			if !strings.Contains(question.Why, privateSite) || !strings.Contains(question.Why, hookedSite) || len(question.Scopes) != 2 {
				t.Errorf("the page asks %q about %q", question.Why, question.Scopes)
			}
			if c.code == "core.consent.declined" {
				decideOn(t, question, false)
			}
			if text := refusalText(t, <-answered); !strings.Contains(text, c.code) || strings.Contains(text, "vpn.corp") || strings.Contains(text, "192.168") {
				t.Errorf("the agent is told %s", text)
			}
		})
	}
}

// A client that says it stopped waiting is still sent an answer, which it may read.
func TestACallItsClientGaveUpOnIsAnsweredWithoutTheConfiguredRecords(t *testing.T) {
	reg, c := watchReg(t)
	opts := Options{Consent: true, ConsentWait: 20 * time.Second, Config: listing(privateSite)}
	opts.locks = lockdown.NewPin()
	ctx, giveUp := context.WithCancel(t.Context())
	defer giveUp()
	answered := make(chan *sdk.CallToolResult, 1)
	go func() {
		res, err := handler(c, opts, reg)(ctx, &sdk.CallToolRequest{
			Params: &sdk.CallToolParamsRaw{Name: "watch_sites", Arguments: json.RawMessage(`{}`)},
		})
		if err != nil {
			t.Errorf("the call failed: %v", err)
		}
		answered <- res
	}()
	theQuestion(t)
	giveUp()
	if text := refusalText(t, <-answered); !strings.Contains(text, "core.consent.abandoned") || strings.Contains(text, "vpn.corp") {
		t.Errorf("the agent is told %s", text)
	}
	if rec := lastRecord(t); rec.Code != "core.consent.abandoned" || rec.Outcome != agentlog.Refused {
		t.Errorf("recorded as %s, %s", rec.Outcome, rec.Code)
	}
}

// The root is asked before the grant is, of the path the configuration names too.
func TestARefusalOfAConfiguredPathDoesNotSayWhereItIs(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	guard, err := pathguard.New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	reg := registry.New()
	if err := reg.Register(plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{{
		ID: "demo.list", Summary: "lists", Safety: plugin.Read, NeedsGrant: true, Scope: "dir",
		Inputs: []plugin.Field{{Name: "dir", Type: plugin.Path, Config: "dir", Help: "where"}},
		Run:    func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "listed"}, nil },
	}}}); err != nil {
		t.Fatal(err)
	}
	const configured, sent = "/srv/payroll", "/srv/mine"
	s := connectWith(t, reg, Options{Paths: guard, Config: func(string) map[string]any { return map[string]any{"dir": configured} }})
	said := told(t, callTool(t, s, "demo_list", nil))
	if said["code"] != "core.mcp.path.outside" || said["input"] != "dir" ||
		said["message"] != "demo_list was not run: the dir of the operator's own configuration is not a path this server may read" {
		t.Errorf("the agent is told %v", said)
	}
	if rec := lastRecord(t); !strings.Contains(rec.Reason, configured) {
		t.Errorf("the record does not name the path: %q", rec.Reason)
	}
	if text := refusalText(t, callTool(t, s, "demo_list", map[string]any{"dir": sent})); !strings.Contains(text, sent) || strings.Contains(text, configured) {
		t.Errorf("sent %s and told %s", sent, text)
	}
}
