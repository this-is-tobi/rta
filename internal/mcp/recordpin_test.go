package mcp

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// pinned reports whether row holds stamp, as the record keeps one.
func pinned(t *testing.T, row agentlog.Entry, stamp string) bool {
	t.Helper()
	same, err := row.Pinned(stamp)
	if err != nil {
		t.Fatal(err)
	}
	return same
}

// ledOf is the stamp of where a call of newProfileFixture's pg.query leads that runs on the
// connection stamped pin, its plugin's own section saying says beside that.
func ledOf(pin string, says, args map[string]any) string {
	c := plugin.Capability{ID: "pg.query", Inputs: []plugin.Field{{Name: "host", Type: plugin.String, Default: "localhost", Config: "host", Local: true}}}
	return profile.CallStamp(pin, c, config.Connection{}, says, args)
}

// The row of a call that wanted a grant and had none says where it led, for the person who
// reads it later, by the pin the gate judged it by, which is the one a grant for it holds.
//
// Fails with the row written without it, and with the pin taken after the question was
// answered, which is that of a file edited while the call waited.
func TestARefusedCallsRowHoldsThePinItWasJudgedBy(t *testing.T) {
	f := newProfileFixture(t, twoProfiles)
	assertCode(t, f.call(t, map[string]any{"profile": "staging", "sql": "select 1"}), "core.grant.required")
	if row := lastRecord(t); row.Pin == "" || !pinned(t, row, ledOf(f.pin("staging", "pg"), nil, row.Args)) {
		t.Errorf("the row holds pin %q, and not that of the profile", row.Pin)
	}

	waiting := newProfileFixture(t, twoProfiles, func(o *Options) {
		o.Consent, o.ConsentWait = true, 2*time.Second
	})
	over := t.Context()
	go func() {
		for over.Err() == nil {
			if pending, err := consent.Pending(); err == nil && len(pending) > 0 {
				if err := writeFile(waiting.dir+"/config.yaml", stagingMoved); err != nil {
					t.Error(err)
				}
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	assertCode(t, waiting.call(t, map[string]any{"profile": "staging", "sql": "select 1"}), "core.consent.expired")
	if row := lastRecord(t); !pinned(t, row, ledOf(waiting.pin("staging", "pg"), nil, row.Args)) {
		t.Errorf("a call whose profile was edited while it waited holds pin %q, and not the one it was asked about", row.Pin)
	}
}

// A connection may leave to the plugin section what it does not say, and then the row says
// where that led too: as this server read it, which is what the call would have run with.
//
// Fails with the row stamped by the connection alone, under which an edit of the section goes
// unseen by whoever grants from the refusal.
func TestARefusedCallsRowHoldsWhatTheSectionFilledInBesideTheProfile(t *testing.T) {
	yaml := func(host string) string {
		return "plugins:\n  pg: {host: " + host + "}\nprofiles:\n  staging:\n    plugins:\n      pg:\n        secrets: {password: 'kv:pg-password'}\n"
	}
	f := newProfileFixture(t, yaml("db.internal"))
	if err := writeFile(f.dir+"/config.yaml", yaml("elsewhere.internal")); err != nil {
		t.Fatal(err)
	}
	assertCode(t, f.call(t, map[string]any{"profile": "staging", "sql": "select 1"}), "core.grant.required")
	row, connection := lastRecord(t), f.pin("staging", "pg")
	led := func(host string) string { return ledOf(connection, map[string]any{"host": host}, row.Args) }
	if connection == "" || !pinned(t, row, led("db.internal")) {
		t.Errorf("the row holds %q, and not the stamp of the connection and the section beside it", row.Pin)
	}
	if pinned(t, row, led("elsewhere.internal")) || pinned(t, row, connection) {
		t.Error("a call that would go to another host now has the stamp of this one")
	}
}

// The gated capability of a plugin whose own section says where it goes, over a server that
// read that section when it started.
func sectionServer(t *testing.T, section map[string]any, opts Options) (plugin.Capability, func(args map[string]any) agentlog.Entry) {
	t.Helper()
	c := plugin.Capability{
		ID: "bus.send", Summary: "send a message", Safety: plugin.Read, NeedsGrant: true, Scope: "topic",
		Inputs: []plugin.Field{
			{Name: "topic", Type: plugin.String, Required: true},
			{Name: "broker", Type: plugin.String, Config: "broker", Local: true},
			{Name: "wait", Type: plugin.Int, Default: 3, Config: "wait"},
		},
		Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "ok"}, nil },
	}
	reg := registry.New()
	if err := reg.Register(plugin.Plugin{Name: "bus", Summary: "bus", Capabilities: []plugin.Capability{c}}); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	opts.Config = func(string) map[string]any { return section }
	s := connectWith(t, reg, opts)
	return c, func(args map[string]any) agentlog.Entry {
		t.Helper()
		callTool(t, s, "bus_send", args)
		return lastRecord(t)
	}
}

// A call that names no profile goes where its plugin's section says, as this server read it,
// and the row holds the stamp of that and none of what it says.
func TestARefusedCallsRowHoldsTheStampOfTheSectionItWouldHaveRunWith(t *testing.T) {
	word := strings.Repeat("hunter", 2)
	section := map[string]any{"broker": "amqp://bob:" + word + "@bus.internal", "wait": 9}
	c, call := sectionServer(t, section, Options{})
	row := call(map[string]any{"topic": "orders"})
	if row.Code != "core.grant.required" {
		t.Fatalf("the call was not refused for want of a grant: %+v", row)
	}
	if want, _ := profile.SectionStamp(c, section, row.Args); row.Pin == "" || !pinned(t, row, want) {
		t.Errorf("the row holds %q, and not the stamp of the section", row.Pin)
	}
	moved := map[string]any{"broker": "amqp://bus.elsewhere", "wait": 9}
	if other, _ := profile.SectionStamp(c, moved, row.Args); pinned(t, row, other) {
		t.Error("a section that leads elsewhere has the stamp of the one the call was made under")
	}
	raw, err := os.ReadFile(agentlog.Path())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), word) || strings.Contains(string(raw), "bus.internal") {
		t.Errorf("the record holds what the section says: %s", raw)
	}
}

// Every way a call ends for want of a yes leaves the stamp, and nothing else does: a call
// that ran is no question about where one would go, and one refused for its arguments never
// had the gate's word.
func TestOnlyACallThatWasLetNoFurtherHoldsAPin(t *testing.T) {
	_, call := sectionServer(t, map[string]any{"wait": 9}, Options{Consent: true, ConsentWait: time.Second})
	if row := call(map[string]any{"topic": "orders"}); row.Code != "core.consent.expired" || row.Pin == "" {
		t.Errorf("nobody answered, and the row is %+v", row)
	}
	if row := call(map[string]any{"topic": "orders", "wait": "soon"}); row.Code == "" || row.Pin != "" {
		t.Errorf("a call refused for its arguments holds a pin: %+v", row)
	}
	issue(t, grant.Grant{Target: "bus.send", Scope: "orders"})
	if row := call(map[string]any{"topic": "orders"}); row.Outcome != agentlog.Ran || row.Pin != "" {
		t.Errorf("a call that ran holds a pin: %+v", row)
	}
	if b, err := json.Marshal(agentlog.Entry{Cap: "sys.cpu"}); err != nil || strings.Contains(string(b), "pin") {
		t.Errorf("a row with no pin writes one, so no row from before the field would verify: %s, %v", b, err)
	}
}

func TestACallRefusedAfterAnotherTookItsApprovalHoldsAPin(t *testing.T) {
	s := connect(t, Options{Consent: true, ConsentWait: 20 * time.Second})
	answered := identicalCalls(t, s, 2)
	decideOn(t, theOneQuestion(t, 2), true)
	answered()
	for _, e := range recorded(t, 2) {
		if (e.Code == "core.consent.spent") != (e.Pin != "") {
			t.Errorf("row %+v: only the call that was not run holds a pin", e)
		}
	}
}
