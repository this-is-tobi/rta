package agent

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/grant"
	operatorid "github.com/this-is-tobi/rta/internal/operator"
	"github.com/this-is-tobi/rta/internal/policy"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/session"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// withPolicy puts a team ceiling above the working directory, so alsoGrant's
// clamp has a policy to apply against. Duplicated from builtin/grant's own
// test helper of the same name rather than shared, because it is test-only
// and the two packages do not otherwise depend on each other's tests.
func withPolicy(t *testing.T, body string) {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, policy.RepoFile), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
}

// isolate gives a test a data directory and a home of its own, with none of
// the AI CLIs' home variables set: the overview reads every CLI rta puts hooks
// into, and must not read the developer's.
func isolate(t *testing.T) {
	t.Helper()
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	for _, c := range aicli.Clients() {
		if c.HomeEnv != "" {
			t.Setenv(c.HomeEnv, "")
		}
	}
}

func capability(t *testing.T, id string) plugin.Capability {
	t.Helper()
	for _, c := range Plugin(catalog, builtIn, noneRefused).Capabilities {
		if c.ID == id {
			return c
		}
	}
	t.Fatalf("no capability %q", id)
	return plugin.Capability{}
}

func run(t *testing.T, id string, values map[string]any) (view.View, error) {
	t.Helper()
	c := capability(t, id)
	return c.Run(context.Background(), plugin.NewRequest(
		plugin.Resolve(c, plugin.Inputs{Caller: values}), false, false).WithSurface(plugin.SurfaceCLI))
}

func park(t *testing.T, capID string, scopes ...string) consent.Request {
	t.Helper()
	p, err := consent.Ask(consent.Call{
		Cap: capID, Safety: "write", Scopes: scopes,
		Args: map[string]any{"key": "db-password"}, Why: "no active grant",
	}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p.Request
}

// The rule the whole namespace rests on: none of it answers an agent. The
// bridge honours the flag by never registering the tool; this pins that every
// capability here carries it.
func TestNothingHereAnswersAnAgent(t *testing.T) {
	for _, c := range Plugin(catalog, builtIn, noneRefused).Capabilities {
		if !c.HumanOnly {
			t.Errorf("%s is reachable over MCP", c.ID)
		}
	}
}

func TestPendingListsWhatIsWaiting(t *testing.T) {
	isolate(t)
	r := park(t, "kv.get", "db-password")
	v, err := run(t, "agent.pending", nil)
	if err != nil {
		t.Fatal(err)
	}
	table, ok := v.(view.Table)
	if !ok {
		t.Fatalf("view = %T", v)
	}
	if len(table.Rows) != 1 {
		t.Fatalf("%d rows, want the one parked call", len(table.Rows))
	}
	row := strings.Join(table.Rows[0], " ")
	for _, want := range []string{r.ID, "kv.get", "db-password"} {
		if !strings.Contains(row, want) {
			t.Fatalf("the row does not carry %q: %s", want, row)
		}
	}
}

// **The reason on the consent page names the capability as the operator knows
// it.** It is the refusal the agent was sent, which names the tool the agent
// called: "no active grant for note_add", two lines under "capability
// note.add", for a person who never types the first.
func TestShowGivesTheReasonInTheOperatorsNames(t *testing.T) {
	isolate(t)
	p, err := consent.Ask(consent.Call{
		Cap: "note.add", Safety: "write", Args: map[string]any{"title": "x"},
		Why: "no active grant for note_add",
	}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	v, err := run(t, "agent.show", map[string]any{"id": p.Request.ID})
	if err != nil {
		t.Fatal(err)
	}
	for _, pair := range v.(view.Sections).Items[0].View.(view.KeyValue).Pairs {
		if pair.Key == "why you are being asked" && pair.Value != "no active grant for note.add" {
			t.Errorf("why = %q, want it by the capability's ID", pair.Value)
		}
	}
}

func TestShowSaysWhatTheCallWouldDo(t *testing.T) {
	isolate(t)
	p, err := consent.Ask(consent.Call{
		Cap: "todo.rm", Safety: "destructive", Scopes: []string{"4"},
		Args:    map[string]any{"id": 4},
		Why:     "no active grant for todo.rm 4",
		Preview: "would remove task 4: ship the release notes",
	}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)

	v, err := run(t, "agent.show", map[string]any{"id": p.Request.ID})
	if err != nil {
		t.Fatal(err)
	}
	secs := v.(view.Sections).Items
	last := secs[len(secs)-1]
	if last.ID != "outcome" {
		t.Fatalf("the last section is %q", last.ID)
	}
	if body := last.View.(view.Text).Body; !strings.Contains(body, "would remove task 4") {
		t.Fatalf("the page does not say what it would do: %q", body)
	}
}

func TestShowSaysWhyThereIsNoPreviewRatherThanNothing(t *testing.T) {
	// Silence would read as "it would do nothing", which is the one thing a
	// missing preview must not be mistaken for.
	isolate(t)
	for _, tc := range []struct {
		name string
		call consent.Call
		want string
	}{
		{"a write call", consent.Call{Cap: "kv.get", Safety: "write"}, "previews destructive calls"},
		{"a profiled call", consent.Call{Cap: "todo.rm", Safety: "destructive", Profile: "prod"},
			"resolves connections only after you answer"},
		{"an external plugin", consent.Call{Cap: "s3.object.rm", Safety: "destructive"},
			"a promise rta cannot check"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := consent.Ask(tc.call, time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			defer p.Close()
			v, err := run(t, "agent.show", map[string]any{"id": p.Request.ID})
			if err != nil {
				t.Fatal(err)
			}
			secs := v.(view.Sections).Items
			body := secs[len(secs)-1].View.(view.Text).Body
			if !strings.Contains(body, tc.want) {
				t.Fatalf("body = %q, want it to explain %q", body, tc.want)
			}
		})
	}
}

// A call that names no record reaches the queue with the empty one, which is
// how the gate compares a call about the capability itself. Shown as a record
// it read `("")` and `""` on every line a person answers by, while the grant it
// would issue lists as `any` and the receipt as a dash.
func TestACallNamingNoRecordIsNotShownAsAnEmptyOne(t *testing.T) {
	isolate(t)
	r := park(t, "kv.set", "")

	v, err := run(t, "agent.pending", nil)
	if err != nil {
		t.Fatal(err)
	}
	row := v.(view.Table).Rows[0]
	if got := row[2]; got != "—" {
		t.Errorf("pending's record cell reads %q, want a dash", got)
	}

	v, err = run(t, "agent.show", map[string]any{"id": r.ID})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range v.(view.Sections).Items[0].View.(view.KeyValue).Pairs {
		if p.Key == "record" {
			t.Errorf("show names the record %q of a call that names none", p.Value)
		}
	}

	c := capability(t, "agent.approve")
	dry, err := c.Run(context.Background(), plugin.NewRequest(
		plugin.Resolve(c, plugin.Inputs{Caller: map[string]any{"id": r.ID}}), true, false).WithSurface(plugin.SurfaceCLI))
	if err != nil {
		t.Fatal(err)
	}
	if body := dry.(view.Text).Body; strings.Contains(body, `""`) || strings.Contains(body, "()") ||
		!strings.Contains(body, "would approve kv.set for the agent waiting") {
		t.Errorf("the dry run reads %q, want the capability alone", body)
	}

	v, err = run(t, "agent.approve", map[string]any{"id": r.ID})
	if err != nil {
		t.Fatal(err)
	}
	if got := v.(view.KeyValue).Pairs[0].Value; got != "kv.set" {
		t.Errorf("the answer names %q, want the capability alone", got)
	}
}

func TestAllowReleasesExactlyOneCall(t *testing.T) {
	isolate(t)
	r := park(t, "kv.get", "db-password")

	v, err := run(t, "agent.approve", map[string]any{"id": r.ID})
	if err != nil {
		t.Fatal(err)
	}
	kv, ok := v.(view.KeyValue)
	if !ok {
		t.Fatalf("view = %T", v)
	}
	joined := ""
	for _, p := range kv.Pairs {
		joined += p.Key + "=" + p.Value + ";"
	}
	if !strings.Contains(joined, "this call only") {
		t.Fatalf("the answer does not say how far it reaches: %s", joined)
	}
	// No standing state: an allow is about one call.
	grants, verr := grant.Load()
	if verr != nil {
		t.Fatal(verr)
	}
	if len(grants) != 0 {
		t.Fatalf("a plain allow issued %d grants", len(grants))
	}
}

func TestAllowWithATTLAlsoIssuesTheGrantYouWouldHaveTyped(t *testing.T) {
	isolate(t)
	r := park(t, "kv.get", "db-password")

	if _, err := run(t, "agent.approve", map[string]any{"id": r.ID, "ttl": "15m"}); err != nil {
		t.Fatal(err)
	}
	grants, verr := grant.Load()
	if verr != nil {
		t.Fatal(verr)
	}
	if len(grants) != 1 {
		t.Fatalf("%d grants issued, want one", len(grants))
	}
	g := grants[0]
	if g.Target != "kv.get" || g.Scope != "db-password" {
		t.Fatalf("the grant does not match the call: %+v", g)
	}
	if d := time.Until(g.Expires); d > 16*time.Minute || d < 14*time.Minute {
		t.Fatalf("the grant lasts %s, want about 15m", d)
	}
}

// The plugin build a parked call was made against, and the grant a --ttl
// answer leaves behind. The grant has to stand on that build exactly as
// `grant allow` binds it: with no digest it covers a built-in only, so the
// answer's "and hello.get for the next 15m" was true of nothing, the next call
// parked again, and `grant list` marked the new row as issued on a plugin
// that had been replaced.
func TestAllowWithATTLOnAPluginCapabilityIssuesAGrantThatCoversTheNextCall(t *testing.T) {
	isolate(t)
	const build = "5dae737f8845b3c1d6c0a1b7e2f9d4c3a8b6e1f07c2d9a4b5e3f1a0c7d8e9b2a"
	hello := plugin.Capability{ID: "hello.get", Summary: "read", Safety: plugin.Write, Scope: "key",
		Inputs: []plugin.Field{{Name: "key", Type: plugin.String, Positional: true}}}
	p, err := consent.Ask(consent.Call{
		Cap: "hello.get", Safety: "write", Scopes: []string{"greeting"}, Agent: "erin",
		Args: map[string]any{"key": "greeting"}, Why: "no active grant",
	}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)

	answering := func(ns string) (string, bool) { return build, ns == "hello" }
	withHello := func() []plugin.Capability { return append(catalog(), hello) }
	var allow plugin.Capability
	for _, c := range Plugin(withHello, answering, noneRefused).Capabilities {
		if c.ID == "agent.approve" {
			allow = c
		}
	}
	in := map[string]any{"id": p.Request.ID, "ttl": "15m"}
	if _, err := allow.Run(context.Background(), plugin.NewRequest(
		plugin.Resolve(allow, plugin.Inputs{Caller: in}), false, false).WithSurface(plugin.SurfaceCLI)); err != nil {
		t.Fatal(err)
	}

	again := map[string]any{"key": "greeting"}
	by := grant.Caller{Agent: "erin", Digest: build}
	release, verr := grant.Reserve(hello, again, by)
	if verr != nil {
		t.Fatalf("the same call again is refused (%v), though the answer said the next 15m were covered", verr)
	}
	release()
	grants, verr := grant.Load()
	if verr != nil || len(grants) != 1 {
		t.Fatalf("grants = %v (%v), want the one the answer issued", grants, verr)
	}
	if got := grants[0].ArtifactFrom(answering); got != grant.ArtifactCurrent {
		t.Errorf("the grant reads %v on a plugin nobody replaced, want it bound to the build that answers", got)
	}
}

// alsoGrant issues a standing grant through the same internal/grant.Issue
// path `rta grant allow` uses, so it has to apply the same ceiling —
// otherwise a team policy tightening the window did nothing here, while
// internal/grant.Load() went on enforcing it on every read regardless,
// silently expiring the grant far earlier than the answer just given here
// promised, with nothing saying so.
func TestAllowWithATTLAppliesTheTeamCeilingAndSaysSo(t *testing.T) {
	isolate(t)
	withPolicy(t, "max-ttl: 15m\n")
	r := park(t, "kv.get", "db-password")

	v, err := run(t, "agent.approve", map[string]any{"id": r.ID, "ttl": "4h"})
	if err != nil {
		t.Fatal(err)
	}
	joined := ""
	for _, p := range v.(view.KeyValue).Pairs {
		joined += p.Key + "=" + p.Value + ";"
	}
	if !strings.Contains(joined, "capped") || !strings.Contains(joined, "team's policy") {
		t.Fatalf("the answer did not say the grant was capped by the team's policy: %s", joined)
	}
	if !strings.Contains(joined, policy.RepoFile) {
		t.Fatalf("the answer did not name the policy file: %s", joined)
	}

	grants, verr := grant.Load()
	if verr != nil {
		t.Fatal(verr)
	}
	if len(grants) != 1 {
		t.Fatalf("%d grants issued, want one", len(grants))
	}
	if window := grants[0].Expires.Sub(grants[0].Issued); window > 16*time.Minute {
		t.Fatalf("the stored grant lasts %s, want about 15m — the policy ceiling did not apply", window)
	}
}

// The bare "this call only" answer is the one place a live approval actually
// executes the capability — see the comment beside grant.CheckCeiling in
// runApprove. A `never` rule is documented as needing nobody's agreement, so it
// has to stop this exactly as it already stops alsoGrant's --ttl branch,
// tested above.
func TestAllowIsRefusedWhenTheTeamCeilingForbidsTheTarget(t *testing.T) {
	isolate(t)
	withPolicy(t, "never:\n  - kv.get\n")
	r := park(t, "kv.get", "db-password")

	_, err := run(t, "agent.approve", map[string]any{"id": r.ID})
	if err == nil {
		t.Fatal("a ceiling-forbidden target was allowed")
	}
	var ve *view.Error
	if !errors.As(err, &ve) || ve.Code != "grant.policy.refused" {
		t.Fatalf("refused with %v, want the policy refusal", err)
	}

	// Refused, not silently consumed: the request is still there, exactly as
	// if nobody had answered it yet, so `agent pending` still shows it.
	if _, ok := consent.Find(r.ID); !ok {
		t.Fatal("the parked request was consumed by a refused approval")
	}
}

// The team's ceiling holds a call by each record it names, as it holds a
// grant. A call naming two — every kv.rename, whose destination is a record
// too — was checked as naming none, so `require-scope: [kv.rename]` read the
// answer as a grant naming no record and refused a call that named two.
// A record the ceiling forbids still refuses the call, whichever it is.
func TestAOneShotAllowHoldsEachRecordToTheCeiling(t *testing.T) {
	isolate(t)
	withPolicy(t, "require-scope:\n  - kv.rename\n")
	r := park(t, "kv.rename", "db-password", "db-password-old")
	v, err := run(t, "agent.approve", map[string]any{"id": r.ID})
	if err != nil {
		t.Fatalf("a call naming both its records was refused as naming none: %v", err)
	}
	if pairs := v.(view.KeyValue).Pairs; pairs[0].Value != "kv.rename db-password db-password-old" {
		t.Errorf("answered %+v", pairs)
	}

	withPolicy(t, "never-profile:\n  - prod\n")
	p, err := consent.Ask(consent.Call{
		Cap: "kv.rename", Safety: "write", Scopes: []string{"a", "b"}, Profile: "prod",
		Args: map[string]any{"key": "a"}, Why: "no active grant",
	}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	var ve *view.Error
	if _, err := run(t, "agent.approve", map[string]any{"id": p.Request.ID}); !errors.As(err, &ve) ||
		ve.Code != "grant.policy.refused" {
		t.Fatalf("a call on a forbidden connection: %v, want the policy refusal", err)
	}
}

// The same ceiling, answered over the operator channel: the server holds a
// remote "yes" to its own policy, record by record, as it holds a local one.
func TestARemoteAllowHoldsEachRecordToTheCeiling(t *testing.T) {
	isolate(t)
	withPolicy(t, "require-scope:\n  - kv.rename\n")
	p, err := consent.Ask(consent.Call{
		Cap: "kv.rename", Safety: "write", Scopes: []string{"db-password", "db-password-old"}, Agent: "lab",
		Args: map[string]any{"key": "db-password"}, Why: "no active grant",
	}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	spec := operatorid.AnswerSpec{ID: p.Request.ID, Digest: p.Request.Call().Digest(), Allow: true}
	if _, verr := AnswerRemote("lab")(spec, "tobi"); verr != nil {
		t.Fatalf("a remote answer naming both records was refused as naming none: %v", verr)
	}
}

// A call naming several records — two keys, or a kv.rename's key and where
// it goes — gets a grant for each with --ttl, and nothing wider: no grant
// naming no record, which would cover the whole capability, and no folder.
// It was refused outright, so a --ttl answer to a parked kv.rename, which
// always names two, never issued anything.
func TestATTLOnACallNamingSeveralRecordsGrantsEachOfThem(t *testing.T) {
	isolate(t)
	r := park(t, "kv.rename", "db-password", "db-password-old")
	v, err := run(t, "agent.approve", map[string]any{"id": r.ID, "ttl": "15m"})
	if err != nil {
		t.Fatal(err)
	}
	pairs := map[string]string{}
	for _, p := range v.(view.KeyValue).Pairs {
		pairs[p.Key] = p.Value
	}
	if len(view.WarningsOf(v)) != 0 || !strings.Contains(pairs["for"], "kv.rename db-password and kv.rename db-password-old for the next 15m") {
		t.Errorf("answered %+v, want both records granted for 15m", pairs)
	}
	grants, verr := grant.Load()
	if verr != nil {
		t.Fatal(verr)
	}
	var scopes []string
	for _, g := range grants {
		if g.Target != "kv.rename" {
			t.Errorf("a grant on %s", g.Target)
		}
		scopes = append(scopes, g.Scope)
	}
	if strings.Join(scopes, " ") != "db-password db-password-old" {
		t.Errorf("grants name %q, want one for each record the call named", scopes)
	}
}

// One of the records a folder, and no grant at all: the folder's width is
// grant.allow's decision, said out loud, and the answer hands over the calls
// that would cover every record, the folder among them.
func TestATTLOnSeveralRecordsOneAFolderGrantsNone(t *testing.T) {
	isolate(t)
	r := park(t, "kv.rename", "prod/", "scratch/db-password")
	v, err := run(t, "agent.approve", map[string]any{"id": r.ID, "ttl": "1h"})
	if err != nil {
		t.Fatal(err)
	}
	pairs := map[string]string{}
	for _, p := range v.(view.KeyValue).Pairs {
		pairs[p.Key] = p.Value
	}
	if pairs["for"] != "this call only" || !strings.Contains(warned(t, v).Message, "no grant was issued") ||
		!strings.Contains(warned(t, v).Message, "prod/ ends in a slash") {
		t.Errorf("answered %+v, want the call alone allowed and the folder named", pairs)
	}
	for _, want := range []string{"rta grant allow kv.rename prod/ --ttl 1h", "rta grant allow kv.rename scratch/db-password --ttl 1h"} {
		if !strings.Contains(warned(t, v).Hint, want) {
			t.Errorf("the hint is %q, want it to name %q", warned(t, v).Hint, want)
		}
	}
	if grants, _ := grant.Load(); len(grants) != 0 {
		t.Fatalf("a grant was issued: %+v", grants)
	}
}

// A record ending in a slash is a folder to the grant matcher, "https://"
// included, so a standing grant on the one the agent named would reach every
// record under it — while the answer, and the screens the operator decided
// from, named it as one record. --ttl answers for this call's record, and a
// folder is a decision for grant.allow, so the grant is not issued and the
// answer says how to issue it on purpose. The call itself is still allowed.
func TestATTLIsRefusedForARecordThatIsAFolder(t *testing.T) {
	for capID, record := range map[string]string{"kv.get": "prod/", "http.get": "https://"} {
		t.Run(record, func(t *testing.T) {
			isolate(t)
			r := park(t, capID, record)
			v, err := run(t, "agent.approve", map[string]any{"id": r.ID, "ttl": "1h"})
			if err != nil {
				t.Fatal(err)
			}
			pairs := map[string]string{}
			for _, p := range v.(view.KeyValue).Pairs {
				pairs[p.Key] = p.Value
			}
			if pairs["approved"] == "" || pairs["for"] != "this call only" {
				t.Errorf("the call itself was not allowed for itself alone: %+v", pairs)
			}
			if !strings.Contains(warned(t, v).Message, "no grant was issued") || !strings.Contains(warned(t, v).Message, "every record under it") {
				t.Errorf("the answer did not say why no grant was issued: %+v", pairs)
			}
			if want := "rta grant allow " + capID + " " + record; !strings.Contains(warned(t, v).Hint, want) {
				t.Errorf("the hint is %q, want it to name %q", warned(t, v).Hint, want)
			}
			if grants, _ := grant.Load(); len(grants) != 0 {
				t.Fatalf("a folder grant was issued anyway: %+v", grants)
			}
		})
	}
}

// The gate compares an agent and a record byte for byte, and a typed grant is forgiven
// the white space round its agent. A call is not: a grant for the bare name is for another
// server than the one that asked, and one on an empty record beside a named one is on every
// record there is.
func TestATTLGrantsNoOtherNameThanTheCallGave(t *testing.T) {
	for name, c := range map[string]struct {
		call consent.Call
		says string
	}{
		"a padded agent": {consent.Call{Cap: "kv.get", Scopes: []string{"wifi"}, Agent: "claude "}, "which is another"},
		"an empty record": {consent.Call{Cap: "kv.rename", Scopes: []string{"wifi", ""}, Agent: "claude"},
			"would be on every record of kv.rename"},
	} {
		t.Run(name, func(t *testing.T) {
			isolate(t)
			c.call.Safety, c.call.Why = "write", "no active grant"
			p, err := consent.Ask(c.call, time.Minute)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(p.Close)
			v, err := run(t, "agent.approve", map[string]any{"id": p.Request.ID, "ttl": "1h"})
			if err != nil {
				t.Fatal(err)
			}
			if w := warned(t, v); !strings.Contains(w.Message, "no grant was issued") || !strings.Contains(w.Message, c.says) {
				t.Errorf("the answer says %+v", w)
			}
			if grants, _ := grant.Load(); len(grants) != 0 {
				t.Fatalf("issued %+v", grants)
			}
		})
	}
}

// A folder that climbs out of itself is refused for that, as grant.allow
// refuses it, rather than answered with a grant.allow call that would be
// refused in turn.
func TestATTLOnAFolderThatClimbsSaysSo(t *testing.T) {
	isolate(t)
	r := park(t, "kv.get", "prod/%2e%2e/")
	v, err := run(t, "agent.approve", map[string]any{"id": r.ID, "ttl": "1h"})
	if err != nil {
		t.Fatal(err)
	}
	pairs := map[string]string{}
	for _, p := range v.(view.KeyValue).Pairs {
		pairs[p.Key] = p.Value
	}
	if !strings.Contains(warned(t, v).Message, "no grant was issued") || !strings.Contains(warned(t, v).Message, "segment") {
		t.Errorf("the answer did not name the climb: %+v", pairs)
	}
	if strings.Contains(warned(t, v).Hint, "grant allow") {
		t.Errorf("the hint is %q, a grant.allow call that grant.allow refuses", warned(t, v).Hint)
	}
	if grants, _ := grant.Load(); len(grants) != 0 {
		t.Fatalf("a grant was issued: %+v", grants)
	}
}

// A call naming a record that is only white space is answered for itself,
// and --ttl issues no grant on the record: grant allow refuses one, and
// grant revoke and renew, which take a record as given, could never name
// it. The answer said nothing of the sort and stored a grant on " " that
// only a revoke of every record on the capability could take back.
func TestATTLOnARecordOfWhiteSpaceIssuesNoGrant(t *testing.T) {
	for _, blank := range []string{" ", "\t", string(rune(0xa0))} {
		isolate(t)
		r := park(t, "kv.get", blank)
		v, err := run(t, "agent.approve", map[string]any{"id": r.ID, "ttl": "1h"})
		if err != nil {
			t.Fatal(err)
		}
		pairs := map[string]string{}
		for _, p := range v.(view.KeyValue).Pairs {
			pairs[p.Key] = p.Value
		}
		if pairs["approved"] == "" || pairs["for"] != "this call only" {
			t.Errorf("%q: the call itself was not allowed for itself alone: %+v", blank, pairs)
		}
		if !strings.Contains(warned(t, v).Message, "no grant was issued") || !strings.Contains(warned(t, v).Message, "only white space") {
			t.Errorf("%q: the answer did not say why no grant was issued: %+v", blank, pairs)
		}
		if strings.Contains(warned(t, v).Hint, "grant allow") {
			t.Errorf("%q: the hint is %q, a grant.allow call that grant.allow refuses", blank, warned(t, v).Hint)
		}
		if grants, _ := grant.Load(); len(grants) != 0 {
			t.Fatalf("%q: a grant on white space was issued: %+v", blank, grants)
		}
	}
}

func TestABadTTLDoesNotUndoTheAnswer(t *testing.T) {
	isolate(t)
	r := park(t, "kv.get", "db-password")
	v, err := run(t, "agent.approve", map[string]any{"id": r.ID, "ttl": "sometime"})
	if err != nil {
		t.Fatalf("a bad --ttl lost the whole answer: %v", err)
	}
	joined := warned(t, v).Message + ";" + warned(t, v).Hint
	if !strings.Contains(joined, "no grant was issued") {
		t.Fatalf("the failure was not reported: %s", joined)
	}
	// In grant allow's words, since it is grant allow's rule: the answer had
	// its own parser, and its own hint, which had drifted from the one a
	// person typing the same duration into `grant allow` was given.
	if !strings.Contains(joined, "write it with a unit: 30s, 15m, 2h, 1d") {
		t.Errorf("the bad --ttl was not named as grant allow names it: %s", joined)
	}
}

// A --ttl answer builds its grants as grant allow does, through the same
// checks. It built them by hand from the request file, which nothing seals,
// and skipped the agent-name check among others: a request naming
// claude-desktop spelled with U+2011, a lookalike of its hyphen, issued a
// grant to a name `grant allow` and `mcp serve --as` both refuse, which read
// in `grant list` like the real agent's grant and authorized nothing. The
// call itself is still released; no grant is issued, and the answer says why.
// The letter is planted by code point: a source file may not hold a
// lookalike.
func TestATTLAnswerToALookalikeAgentNameIssuesNoGrant(t *testing.T) {
	isolate(t)
	p, err := consent.Ask(consent.Call{
		Cap: "kv.get", Safety: "write", Scopes: []string{"db-password"}, Agent: "claude" + string(rune(0x2011)) + "desktop",
		Args: map[string]any{"key": "db-password"}, Why: "no active grant",
	}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)

	v, err := run(t, "agent.approve", map[string]any{"id": p.Request.ID, "ttl": "15m"})
	if err != nil {
		t.Fatal(err)
	}
	pairs := map[string]string{}
	for _, pair := range v.(view.KeyValue).Pairs {
		pairs[pair.Key] = pair.Value
	}
	if pairs["for"] != "this call only" || !strings.Contains(warned(t, v).Message, "no grant was issued") ||
		!strings.Contains(warned(t, v).Message, "not allowed in an agent name") {
		t.Errorf("answered %+v, want the call alone released and the name refused", pairs)
	}
	if grants, verr := grant.Load(); verr != nil || len(grants) != 0 {
		t.Fatalf("grants = %+v, %v — want none issued to the lookalike", grants, verr)
	}
}

// A --ttl answer grants the one capability the call named, by its ID. A call
// parks naming one, always, and the request file is not sealed: one naming a
// plugin, or "kv.*", which the builder trims to the plugin's name as it does
// for a person typing grant allow, was answered with a grant on every kv
// capability, destructive ones included. Nor is a folder named in such a
// request answered with a grant allow call on the plugin.
func TestATTLAnswerToARequestNamingAPluginIssuesNoGrant(t *testing.T) {
	for _, tc := range []struct{ target, record string }{{"kv", ""}, {"kv.*", "db-password"}, {"kv", "prod/"}} {
		isolate(t)
		var records []string
		if tc.record != "" {
			records = []string{tc.record}
		}
		r := park(t, tc.target, records...)
		v, err := run(t, "agent.approve", map[string]any{"id": r.ID, "ttl": "15m"})
		if err != nil {
			t.Fatalf("%q: %v", tc.target, err)
		}
		pairs := map[string]string{}
		for _, pair := range v.(view.KeyValue).Pairs {
			pairs[pair.Key] = pair.Value
		}
		if pairs["for"] != "this call only" || !strings.Contains(warned(t, v).Message, "no grant was issued") ||
			!strings.Contains(warned(t, v).Message, "not the ID of a capability") {
			t.Errorf("%q %q: answered %+v, want the call alone released and the target refused", tc.target, tc.record, pairs)
		}
		if strings.Contains(warned(t, v).Hint, "grant allow kv") {
			t.Errorf("%q %q: the hint is %q, a grant on the whole plugin", tc.target, tc.record, warned(t, v).Hint)
		}
		if grants, verr := grant.Load(); verr != nil || len(grants) != 0 {
			t.Fatalf("%q %q: grants = %+v, %v — want none", tc.target, tc.record, grants, verr)
		}
	}
}

// A --ttl grant's window starts when it is written. The builder ran before
// the passphrase was asked for and the call decided, and stamped the grant
// then, so the time the person took to type came off a window the answer
// still promised whole: "for the next 15m" and a grant ending sooner.
func TestATTLGrantsWindowStartsWhenItIsIssued(t *testing.T) {
	isolate(t)
	built := time.Now().Add(-10 * time.Minute)
	prepared := []grant.Grant{{Target: "kv.get", Scope: "db-password", TTL: "15m",
		Issued: built, Expires: built.Add(15 * time.Minute)}}
	_, note, verr := alsoGrant(prepared, "", nil)
	if verr != nil {
		t.Fatal(verr)
	}
	if !strings.Contains(note, "for the next 15m") {
		t.Errorf("note = %q, want the whole window promised", note)
	}
	grants, verr := grant.Load()
	if verr != nil || len(grants) != 1 {
		t.Fatalf("grants = %+v, %v — want the one", grants, verr)
	}
	if d := time.Until(grants[0].Expires); d < 14*time.Minute {
		t.Errorf("the grant has %s left, want the 15m the answer promised", d)
	}
}

func TestDenyIsAnAnswer(t *testing.T) {
	isolate(t)
	r := park(t, "kv.get", "db-password")
	if _, err := run(t, "agent.deny", map[string]any{"id": r.ID}); err != nil {
		t.Fatal(err)
	}
}

func TestAnswerAnUnknownRequestNamesWhatIsWaiting(t *testing.T) {
	isolate(t)
	r := park(t, "kv.get", "db-password")
	_, err := run(t, "agent.approve", map[string]any{"id": "nosuch"})
	var ve *view.Error
	if !errors.As(err, &ve) || ve.Code != "agent.request.unknown" {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(ve.Hint, r.ID) {
		t.Fatalf("the hint does not name what is waiting: %s", ve.Hint)
	}
}

// The request answered is the one named, byte for byte. show, allow and deny
// trimmed the id, so an id given with white space around it answered the
// request under the id without it — the one value in the call that says
// which question is being answered. An id is eight hex digits, so one with
// white space names nothing waiting, and is refused as that.
func TestAnAnswerNamesItsRequestExactly(t *testing.T) {
	isolate(t)
	r := park(t, "kv.get", "db-password")
	for _, id := range []string{" " + r.ID, r.ID + " ", r.ID + string(rune(0xa0))} {
		for _, capID := range []string{"agent.show", "agent.approve", "agent.deny"} {
			_, err := run(t, capID, map[string]any{"id": id})
			var ve *view.Error
			if !errors.As(err, &ve) || ve.Code != "agent.request.unknown" {
				t.Errorf("%s %q: err = %v, want agent.request.unknown", capID, id, err)
			}
		}
	}
	if _, ok := consent.Find(r.ID); !ok {
		t.Fatal("an answer given a padded id decided the request anyway")
	}
}

// A record is judged byte for byte, so it is shown that way wherever a person
// answers for one: the queue, the request's page, the answer and the ledger.
// A padded record was shown as the bare one on every one of them — a
// no-break space draws as a space, a space at the end as nothing — so an
// operator approved one record while reading another.
func TestAPaddedRecordIsNeverShownAsTheBareOne(t *testing.T) {
	isolate(t)
	bare := park(t, "kv.get", "prod/db")
	for _, padded := range []string{"prod/db" + string(rune(0xa0)), "prod/db ", " prod/db", "prod/db" + string(rune(0x200b))} {
		odd := park(t, "kv.get", padded)
		v, err := run(t, "agent.pending", nil)
		if err != nil {
			t.Fatal(err)
		}
		tbl := v.(view.Table)
		cell := map[string]string{}
		for _, row := range tbl.Rows {
			cell[row[0]] = row[2]
		}
		if cell[bare.ID] != "prod/db" || cell[odd.ID] == cell[bare.ID] || !strings.HasPrefix(cell[odd.ID], `"`) {
			t.Errorf("%q: the queue shows %q beside the bare record's %q", padded, cell[odd.ID], cell[bare.ID])
		}
		if back, err := strconv.Unquote(cell[odd.ID]); err != nil || back != padded {
			t.Errorf("%q: the queue shows %q, which does not read back as the record", padded, cell[odd.ID])
		}
		sv, err := run(t, "agent.show", map[string]any{"id": odd.ID})
		if err != nil {
			t.Fatal(err)
		}
		if got := pairValue(sv.(view.Sections).Items[0].View, "record"); got != cell[odd.ID] {
			t.Errorf("%q: the request's page shows %q, the queue %q", padded, got, cell[odd.ID])
		}
		dv, err := run(t, "agent.deny", map[string]any{"id": odd.ID})
		if err != nil {
			t.Fatal(err)
		}
		if got := pairValue(dv, "denied"); got != "kv.get "+cell[odd.ID] {
			t.Errorf("%q: the answer says %q", padded, got)
		}
	}
	// The ledger names the record in the call's arguments.
	appendEntry := func(key string) {
		if err := agentlog.Append(agentlog.Entry{Cap: "kv.get", Tool: "kv_get", Outcome: agentlog.Ran,
			Auth: agentlog.Live, Args: map[string]any{"key": key}}); err != nil {
			t.Fatal(err)
		}
	}
	appendEntry("prod/db")
	appendEntry("prod/db" + string(rune(0xa0)))
	lv, err := run(t, "agent.log", nil)
	if err != nil {
		t.Fatal(err)
	}
	table := lv.(view.Table)
	if len(table.Rows) != 2 {
		t.Fatalf("%d rows, want the two calls", len(table.Rows))
	}
	first, second := cell(t, table, 0, "arguments"), cell(t, table, 1, "arguments")
	if first != "key=prod/db" || second == first {
		t.Errorf("the ledger shows the two calls' arguments as %q and %q", first, second)
	}
}

// A capability taking a list names a record for each element — net hosts add
// takes its hostnames that way — and a list printed as Go prints one showed
// a padded element as the bare one, on the request's page and in the ledger,
// where a row written before the ledger kept records has only its arguments
// to name them.
func TestAListArgumentShowsEachRecordAsTheGateComparesIt(t *testing.T) {
	isolate(t)
	padded := "api.local" + string(rune(0xa0))
	p, err := consent.Ask(consent.Call{
		Cap: "net.hosts.add", Safety: "write", Scopes: []string{"api.local", padded},
		Args: map[string]any{"hostname": []string{"api.local", padded}}, Why: "no active grant",
	}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	want := "[api.local " + strconv.Quote(padded) + "]"
	sv, err := run(t, "agent.show", map[string]any{"id": p.Request.ID})
	if err != nil {
		t.Fatal(err)
	}
	var shown string
	for _, s := range sv.(view.Sections).Items {
		if s.ID == "arguments" {
			shown = pairValue(s.View, "hostname")
		}
	}
	if shown != want {
		t.Errorf("the request's page shows the hostnames as %q, want %q", shown, want)
	}
	// Read back from the ledger, where a list is a JSON array.
	if err := agentlog.Append(agentlog.Entry{Cap: "net.hosts.add", Tool: "net_hosts_add",
		Outcome: agentlog.Ran, Auth: agentlog.Live,
		Args: map[string]any{"hostname": []any{"api.local", padded}}}); err != nil {
		t.Fatal(err)
	}
	lv, err := run(t, "agent.log", nil)
	if err != nil {
		t.Fatal(err)
	}
	if table := lv.(view.Table); len(table.Rows) != 1 || cell(t, table, 0, "arguments") != "hostname="+want {
		t.Errorf("the ledger shows %q, want hostname=%s", table.Rows, want)
	}
}

// An id past 2^53 was shown as the one beside it, and a million as 1e+06, to the person who
// is asked about the call and in the record of it.
func TestANumberIsShownAsTheCallHasIt(t *testing.T) {
	isolate(t)
	args := map[string]any{"id": int64(9007199254740993), "limit": int64(1000000)}
	p, err := consent.Ask(consent.Call{Cap: "github.run.cancel", Safety: "write", Scopes: []string{"a/b"},
		Args: args, Why: "no active grant"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	sv, err := run(t, "agent.show", map[string]any{"id": p.Request.ID})
	if err != nil {
		t.Fatal(err)
	}
	shown := map[string]string{}
	for _, s := range sv.(view.Sections).Items {
		if s.ID == "arguments" {
			shown["id"], shown["limit"] = pairValue(s.View, "id"), pairValue(s.View, "limit")
		}
	}
	if shown["id"] != "9007199254740993" || shown["limit"] != "1000000" {
		t.Errorf("the request's page shows %v, want the numbers as they are", shown)
	}
	if err := agentlog.Append(agentlog.Entry{Cap: "github.run.cancel", Tool: "github_run_cancel",
		Outcome: agentlog.Ran, Auth: agentlog.Live, Args: args}); err != nil {
		t.Fatal(err)
	}
	lv, err := run(t, "agent.log", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := cell(t, lv.(view.Table), 0, "arguments"); got != "id=9007199254740993 limit=1000000" {
		t.Errorf("the ledger shows %q, want the numbers as they are", got)
	}
}

// rewrite doctors a parked request the way something with a write into rta's
// data directory would: the display becomes harmless, the digest that binds
// the real call is left exactly where it was found.
func rewrite(t *testing.T, id string, edit func(map[string]any)) {
	t.Helper()
	path := filepath.Join(consent.Dir(), id+".request.json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	edit(doc)
	body, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
}

// A server keeps the code it started with, so after an upgrade that changed how a call is
// bound to its request, a call parked by a server that was not restarted reads as rewritten.
// The alarm says so while such a server is open, and only then.
func TestARequestOfAServerOnAnotherBuildIsSaidToBeMaybeThat(t *testing.T) {
	isolate(t)
	session.SetSelf("v0.2.0")
	t.Cleanup(func() { session.SetSelf("") })
	r := park(t, "kv.get", "db-password")
	rewrite(t, r.ID, func(doc map[string]any) { doc["digest"] = "worked out in another way" })
	const said = "a server open on another build of rta"
	for _, version := range []string{"v0.2.0", "v0.1.0"} {
		if err := session.Start(session.Record{ID: session.NewID(), Agent: "claude", Since: time.Now(), PID: os.Getpid(), Version: version}); err != nil {
			t.Fatal(err)
		}
		_, err := run(t, "agent.approve", map[string]any{"id": r.ID})
		var ve *view.Error
		if !errors.As(err, &ve) || ve.Code != "agent.request.tampered" || !strings.Contains(ve.Hint, "rewrote it") {
			t.Fatalf("a request that does not describe its call was answered with %v", err)
		}
		if got, want := strings.Contains(ve.Hint, said), version != session.Self(); got != want {
			t.Errorf("with a server open on %s the refusal says it may be another build's: %v, want %v: %s", version, got, want, ve.Hint)
		}
	}
}

func TestARewrittenRequestIsRefusedAsOneRatherThanAsAStaleID(t *testing.T) {
	// consent.Scan keeps it off every queue, so all three of these refuse it
	// whatever they do next. What is being pinned here is the *sentence*: an
	// operator told "no request is waiting" shrugs at a stale id, and the
	// thing they needed to learn is that something on their machine is
	// writing into rta's data directory to make them approve one call while
	// reading another.
	isolate(t)
	r := park(t, "kv.get", "db-password")
	rewrite(t, r.ID, func(doc map[string]any) {
		doc["capability"] = "sys.cpu"
		doc["safety"] = "read"
		doc["scopes"] = []string{}
		doc["args"] = map[string]any{}
		doc["preview"] = "would report the current CPU load"
	})
	for _, id := range []string{"agent.show", "agent.approve", "agent.deny"} {
		_, err := run(t, id, map[string]any{"id": r.ID})
		var ve *view.Error
		if !errors.As(err, &ve) || ve.Code != "agent.request.tampered" {
			t.Fatalf("%s answered a rewritten request with %v", id, err)
		}
		if !strings.Contains(ve.Hint, "rewrote it") {
			t.Fatalf("%s does not say what happened: %s", id, ve.Hint)
		}
	}
	// And it is gone from the list a person reads, rather than sitting there
	// looking answerable.
	v, err := run(t, "agent.pending", nil)
	if err != nil {
		t.Fatal(err)
	}
	if tbl, ok := v.(view.Table); !ok || len(tbl.Rows) != 0 {
		t.Fatalf("the rewritten request is still listed: %v", v)
	}
}

func TestAnUnknownIDIsStillJustAnUnknownID(t *testing.T) {
	// The other half: the sharp message must not start firing for the
	// ordinary case of an id that expired or was already answered.
	isolate(t)
	park(t, "kv.get", "db-password")
	_, err := run(t, "agent.approve", map[string]any{"id": "nosuch"})
	var ve *view.Error
	if !errors.As(err, &ve) || ve.Code != "agent.request.unknown" {
		t.Fatalf("err = %v, want the plain unknown-id refusal", err)
	}
}

func TestDryRunAnswersNothing(t *testing.T) {
	isolate(t)
	r := park(t, "kv.get", "db-password")
	c := capability(t, "agent.approve")
	req := plugin.NewRequest(map[string]any{"id": r.ID}, true, false).WithSurface(plugin.SurfaceCLI)
	if _, err := c.Run(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	// Still waiting: a preview must not answer for the operator.
	if _, ok := consent.Find(r.ID); !ok {
		t.Fatal("--dry-run answered the request")
	}
}

func TestALostCallIsShownOnTheRowThatFollowsIt(t *testing.T) {
	// The gap has a position. An operator reading down the "why" column to
	// find out what happened at a given minute has to be able to see that
	// something at that minute is missing, rather than find it in a footnote
	// under the table.
	isolate(t)
	if err := agentlog.Append(agentlog.Entry{Cap: "sys.cpu", Outcome: agentlog.Ran, Auth: agentlog.Open}); err != nil {
		t.Fatal(err)
	}
	appendRaw(t, `{"seq":2,"at":"2026-08-28T00:00:00Z","capability":"kv.get","outcome":"ran","auth":"open","missed":2,"prev":"x","seal":"y"}`)

	v, err := run(t, "agent.log", nil)
	if err != nil {
		t.Fatal(err)
	}
	rows := v.(view.Table).Rows
	if len(rows) != 2 {
		t.Fatalf("%d rows", len(rows))
	}
	if why := cell(t, v.(view.Table), 1, "why"); !strings.Contains(why, "2 calls before this one could not be recorded") {
		t.Fatalf("the row does not admit the gap: %q", why)
	}
	// One is singular, and a row with nothing missing says nothing.
	if got := whyLine(agentlog.Entry{Missed: 1}); !strings.Contains(got, "1 call before") {
		t.Fatalf("whyLine(1) = %q", got)
	}
	if got := whyLine(agentlog.Entry{Reason: "core.grant.required: no grant"}); got != "core.grant.required: no grant" {
		t.Fatalf("a clean row grew a note: %q", got)
	}
}

// What the host knew about a refusal and did not tell the agent is on the row
// that is read to find out why, beside the sentence the agent heard.
func TestTheWhyColumnCarriesWhatTheAgentWasNotTold(t *testing.T) {
	e := agentlog.Entry{Reason: "pg.query could not resolve a credential", Note: "no entry staging-db-password: there is no store on this machine yet"}
	if got := whyLine(e); got != "pg.query could not resolve a credential — no entry staging-db-password: there is no store on this machine yet" {
		t.Errorf("whyLine = %q", got)
	}
	if got := whyLine(agentlog.Entry{Note: "only a note"}); got != "only a note" {
		t.Errorf("a note with no reason = %q", got)
	}
}

func TestTheDetailedLogSaysWhenHistoryWasRetired(t *testing.T) {
	// A reader who is not told that history was dropped reads "no calls
	// before the 14th" as "nothing happened before the 14th", which is the
	// one misreading a record must not invite.
	// Against the report rather than against a real rotation: what is being
	// checked here is the sentence, and internal/agentlog is where rotation
	// itself is proven.
	joined := ""
	for _, p := range recordPairs(agentlog.Report{
		Entries: 12000, Size: 40 << 20, Files: 4,
		Retired: 30000, RetiredAt: time.Date(2026, 8, 14, 9, 30, 0, 0, time.UTC),
	}, nil) {
		joined += p.Key + "=" + p.Value + ";"
	}
	for _, want := range []string{"retired=", "the first 30000 calls", "files=4", "chain=whole"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("the record's own description is missing %q: %s", want, joined)
		}
	}
	// And a record that has lost nothing says nothing about retirement, or
	// the line becomes noise every reader learns to skip.
	quiet := ""
	for _, p := range recordPairs(agentlog.Report{Entries: 12, Size: 3000, Files: 1}, nil) {
		quiet += p.Key + "=" + p.Value + ";"
	}
	if strings.Contains(quiet, "retired") || strings.Contains(quiet, "files=") {
		t.Fatalf("a whole record volunteered retention detail: %s", quiet)
	}
}

// An empty log is a sentence on a screen, as an empty queue is: the record's
// columns with nothing under them read as a listing that failed. What a filter
// matched nothing of is not the same news as a record with nothing in it.
func TestAnEmptyLogSaysWhyItIsEmpty(t *testing.T) {
	isolate(t)
	v, err := run(t, "agent.log", nil)
	if err != nil {
		t.Fatal(err)
	}
	if empty := v.(view.Table).Empty; !strings.Contains(empty, "no call has arrived over MCP yet") {
		t.Errorf("an empty record says %q", empty)
	}

	if err := agentlog.Append(agentlog.Entry{Cap: "sys.cpu", Outcome: agentlog.Ran, Auth: agentlog.Open}); err != nil {
		t.Fatal(err)
	}
	v, err = run(t, "agent.log", map[string]any{"refused": true})
	if err != nil {
		t.Fatal(err)
	}
	if empty := v.(view.Table).Empty; !strings.Contains(empty, "matches the filters given") {
		t.Errorf("a filter that matched nothing says %q", empty)
	}
	v, err = run(t, "agent.log", nil)
	if err != nil {
		t.Fatal(err)
	}
	if empty := v.(view.Table).Empty; empty != "" {
		t.Errorf("a record with a call in it says %q", empty)
	}
}

func TestTheLogShowsCallsAndVerifiesItsOwnChain(t *testing.T) {
	isolate(t)
	for _, e := range []agentlog.Entry{
		{Cap: "sys.cpu", Outcome: agentlog.Ran, Auth: agentlog.Open},
		{Cap: "kv.get", Args: map[string]any{"key": "db"}, Outcome: agentlog.Refused,
			Auth: agentlog.Blocked, Reason: "core.grant.required: no active grant"},
	} {
		if err := agentlog.Append(e); err != nil {
			t.Fatal(err)
		}
	}
	v, err := run(t, "agent.log", nil)
	if err != nil {
		t.Fatal(err)
	}
	table := v.(view.Table)
	if len(table.Rows) != 2 {
		t.Fatalf("%d rows", len(table.Rows))
	}
	// Time order, newest last: a log is read from its end, back.
	if got := cell(t, table, 1, "capability"); got != "kv.get" {
		t.Fatalf("rows are not oldest-first: %v", table.Rows)
	}
	if !table.Tail {
		t.Error("the log must say its newest row is last, so a scrolling surface opens there")
	}

	// --refused filters to what rta would not do.
	v, err = run(t, "agent.log", map[string]any{"refused": true})
	if err != nil {
		t.Fatal(err)
	}
	if tbl := v.(view.Table); len(tbl.Rows) != 1 || cell(t, tbl, 0, "capability") != "kv.get" {
		t.Fatalf("--refused = %v", tbl.Rows)
	}

	// --detail carries the integrity verdict.
	v, err = run(t, "agent.log", map[string]any{"detail": true})
	if err != nil {
		t.Fatal(err)
	}
	secs := v.(view.Sections)
	integrity := ""
	for _, p := range secs.Items[1].View.(view.KeyValue).Pairs {
		integrity += p.Key + "=" + p.Value + ";"
	}
	if !strings.Contains(integrity, "whole") {
		t.Fatalf("a good chain did not read as whole: %s", integrity)
	}
}

func TestTheLogShowsTheCodeAsItsOwnColumn(t *testing.T) {
	isolate(t)
	for _, e := range []agentlog.Entry{
		{Cap: "sys.cpu", Outcome: agentlog.Ran, Auth: agentlog.Open},
		{Cap: "kv.get", Outcome: agentlog.Refused, Auth: agentlog.Blocked,
			Code: "core.grant.required", Reason: "no active grant"},
	} {
		if err := agentlog.Append(e); err != nil {
			t.Fatal(err)
		}
	}
	v, err := run(t, "agent.log", nil)
	if err != nil {
		t.Fatal(err)
	}
	table := v.(view.Table)
	if got := cell(t, table, 1, "code"); got != "core.grant.required" {
		t.Fatalf("code column = %q, want the dotted code alone", got)
	}
	if got := cell(t, table, 1, "why"); got != "no active grant" {
		t.Fatalf("why column = %q, want the sentence without the code", got)
	}
	// Blank rather than an em dash on the row where nothing went wrong,
	// matching why: code and why are the two halves of one cause, and a
	// clean row has neither.
	if got := cell(t, table, 0, "code"); got != "" {
		t.Fatalf("code column on a clean row = %q, want blank", got)
	}

	// A record with no coded row — one written before the code/reason split,
	// or one where nothing has gone wrong — has the column all the same: the
	// full table is the same columns whatever the rows hold, or a shipper
	// reading it by name finds the field in one batch and not the next.
	isolate(t)
	if err := agentlog.Append(agentlog.Entry{Cap: "sys.cpu", Outcome: agentlog.Ran, Auth: agentlog.Open}); err != nil {
		t.Fatal(err)
	}
	v, err = run(t, "agent.log", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := cell(t, v.(view.Table), 0, "code"); got != "" {
		t.Fatalf("code column on a record with no coded row = %q, want it there and blank", got)
	}
}

func TestTheLogShowsWhichCredentialAuthenticatedEachCall(t *testing.T) {
	isolate(t)
	for _, e := range []agentlog.Entry{
		{Cap: "sys.cpu", Outcome: agentlog.Ran, Auth: agentlog.Open},
		{Cap: "kv.get", Outcome: agentlog.Ran, Auth: agentlog.Open, Credential: "gateway-token"},
	} {
		if err := agentlog.Append(e); err != nil {
			t.Fatal(err)
		}
	}
	v, err := run(t, "agent.log", nil)
	if err != nil {
		t.Fatal(err)
	}
	table := v.(view.Table)
	// Newest last: the credentialed call was appended last.
	if got := cell(t, table, 1, "credential"); got != "gateway-token" {
		t.Fatalf("credential column = %q, want the token label", got)
	}
	if got := cell(t, table, 0, "credential"); got != "—" {
		t.Fatalf("credential column for a stdio call = %q, want the placeholder", got)
	}

	// The full table keeps the column when nothing on this connection ever
	// carried a bearer credential, as a dash: a shipper reads the field by
	// name, and the compact listing is the one that leaves a column of dashes
	// out (TestWhoColumnsJoinTheCompactLogOnlyWhenThereIsMoreThanOne).
	isolate(t)
	if err := agentlog.Append(agentlog.Entry{Cap: "sys.cpu", Outcome: agentlog.Ran, Auth: agentlog.Open}); err != nil {
		t.Fatal(err)
	}
	v, err = run(t, "agent.log", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := cell(t, v.(view.Table), 0, "credential"); got != "—" {
		t.Fatalf("credential column of a stdio-only record = %q, want it there as a dash", got)
	}
}

// The records a call named have a column of their own, beside the
// arguments and after whoever called: the arguments are kept cleaned, and a
// record padded with a zero-width space read there as the bare one. Each
// record is shown as a record is everywhere else.
func TestTheLogShowsTheRecordsEachCallNamed(t *testing.T) {
	isolate(t)
	padded := "prod/db" + string(rune(0x200b))
	for _, e := range []agentlog.Entry{
		{Cap: "sys.cpu", Outcome: agentlog.Ran, Auth: agentlog.Open},
		{Cap: "kv.get", Records: []string{padded}, Args: map[string]any{"key": "prod/db"},
			Agent: "claude", Session: "s1", Role: "dev", Outcome: agentlog.Refused, Auth: agentlog.Blocked},
		{Cap: "net.hosts.add", Records: []string{"a.local", "b.local"}, Outcome: agentlog.Ran, Auth: agentlog.Standing},
	} {
		if err := agentlog.Append(e); err != nil {
			t.Fatal(err)
		}
	}
	v, err := run(t, "agent.log", nil)
	if err != nil {
		t.Fatal(err)
	}
	table := v.(view.Table)
	for row, want := range []string{"—", strconv.Quote(padded), "a.local b.local"} {
		if got := cell(t, table, row, "record"); got != want {
			t.Errorf("row %d record = %q, want %q", row, got, want)
		}
	}
	names := make([]string, 0, len(table.Columns))
	for _, c := range table.Columns {
		names = append(names, c.Name)
	}
	at := slices.Index(names, "record")
	if at < 1 || names[at-1] != "role" || names[at+1] != "arguments" {
		t.Errorf("columns = %v, want the record between the role and the arguments", names)
	}

	isolate(t)
	if err := agentlog.Append(agentlog.Entry{Cap: "sys.cpu", Outcome: agentlog.Ran, Auth: agentlog.Open}); err != nil {
		t.Fatal(err)
	}
	v, err = run(t, "agent.log", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := cell(t, v.(view.Table), 0, "record"); got != "—" {
		t.Fatalf("record column of a call that named none = %q, want it there as a dash", got)
	}
}

func TestOverviewCountsWhatMatters(t *testing.T) {
	isolate(t)
	park(t, "kv.get", "db-password")
	for _, e := range []agentlog.Entry{
		{Cap: "sys.cpu", Outcome: agentlog.Ran, Auth: agentlog.Open},
		{Cap: "kv.get", Records: []string{"db-password"}, Outcome: agentlog.Refused, Auth: agentlog.Blocked,
			Code: "core.grant.required"},
		{Cap: "kv.get", Outcome: agentlog.Ran, Auth: agentlog.Live},
	} {
		if err := agentlog.Append(e); err != nil {
			t.Fatal(err)
		}
	}
	v, err := run(t, "agent.overview", nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, p := range v.(view.KeyValue).Pairs {
		got[p.Key] = p.Value
	}
	// The count, and where to go — the tile is where somebody finds out there
	// is a queue at all. A key to press is the TUI's; a command line is told
	// the command, which is what it can type.
	if got := got["waiting on you"]; !strings.HasPrefix(got, "1, ") || !strings.HasSuffix(got, " left — see `rta agent pending`") {
		t.Fatalf("waiting = %q", got)
	}
	c := capability(t, "agent.overview")
	tui, err := c.Run(context.Background(), plugin.NewRequest(
		plugin.Resolve(c, plugin.Inputs{Caller: nil}), false, false).WithSurface(plugin.SurfaceTUI))
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range tui.(view.KeyValue).Pairs {
		if p.Key == "waiting on you" && (!strings.HasPrefix(p.Value, "1, ") || !strings.HasSuffix(p.Value, " left — w")) {
			t.Fatalf("in the TUI, waiting = %q", p.Value)
		}
	}
	if got["calls in the last hour"] != "3" {
		t.Fatalf("recent = %q", got["calls in the last hour"])
	}
	if want := "warn — 1 refused: kv.get db-password; `rta agent log --refused` lists them"; got["needs your grant"] != want {
		t.Fatalf("needs your grant = %q, want %q", got["needs your grant"], want)
	}
	if got["you approved live"] != "1" {
		t.Fatalf("approved = %q", got["you approved live"])
	}
}

func TestOverviewOnAQuietMachineSaysSo(t *testing.T) {
	isolate(t)
	v, err := run(t, "agent.overview", nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range v.(view.KeyValue).Pairs {
		if p.Key == "last call" && !strings.Contains(p.Value, "nothing recorded") {
			t.Fatalf("last call = %q", p.Value)
		}
		// And an empty queue asks for nothing: a tile that tells you to press
		// a key when there is nothing behind it is a tile you stop reading.
		if p.Key == "waiting on you" && p.Value != "0" {
			t.Fatalf("waiting = %q on a machine with nothing parked", p.Value)
		}
	}
}

// A queue rta cannot read is not a queue with nothing in it. Before this,
// consent.Pending()'s error was discarded and an unreadable directory
// rendered identically to "nothing is parked" — the one line on the tile
// that asks the operator to do something, silently turned into the one
// answer that asks for nothing.
func TestOverviewWaitingIsUnreadableWhenTheQueueCannotBeRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("file modes do not deny the owner here")
	}
	isolate(t)
	if err := os.MkdirAll(consent.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(consent.Dir(), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(consent.Dir(), 0o700) })

	v, err := run(t, "agent.overview", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := overviewPair(t, v, "waiting on you"); !strings.HasPrefix(got, "could not be read") {
		t.Fatalf("waiting on you = %q, want it to say the queue could not be read", got)
	}

	v, err = run(t, "agent.overview", map[string]any{"detail": true})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, sec := range v.(view.Sections).Items {
		if sec.ID != "waiting" {
			continue
		}
		found = true
		if body := sec.View.(view.Text).Body; !strings.HasPrefix(body, "could not be read") {
			t.Fatalf("waiting section = %q, want it to say the queue could not be read", body)
		}
	}
	if !found {
		t.Fatal("no waiting section in the detailed overview")
	}
}

func TestTheDetailedOverviewReportsABrokenChain(t *testing.T) {
	isolate(t)
	if err := agentlog.Append(agentlog.Entry{Cap: "sys.cpu", Outcome: agentlog.Ran, Auth: agentlog.Open}); err != nil {
		t.Fatal(err)
	}
	// Tamper: append a line that cannot verify.
	appendRaw(t, `{"seq":2,"at":"2026-08-28T00:00:00Z","capability":"kv.get","outcome":"ran","auth":"open","prev":"","seal":"beef"}`)

	v, err := run(t, "agent.overview", map[string]any{"detail": true})
	if err != nil {
		t.Fatal(err)
	}
	ledger := ""
	for _, sec := range v.(view.Sections).Items {
		if sec.ID != "record" {
			continue
		}
		for _, p := range sec.View.(view.KeyValue).Pairs {
			ledger += p.Key + "=" + p.Value + ";"
		}
	}
	// The same words the page uses: the tile and `agent log --detail` share
	// one description of the record, so they cannot come to disagree about
	// what "intact" means.
	if !strings.Contains(ledger, "chain=fail — broken at entry 2: ") {
		t.Fatalf("a tampered ledger read as fine: %s", ledger)
	}
}

// appendRaw writes a line straight into the ledger, which is what a tamper
// looks like: bytes appended by something that is not agentlog.Append.
// The one agreement between this file and internal/render/tui: a row action
// takes the record's identity from the first column, so the pending table's
// first column has to be the input agent.approve and agent.deny name. Nothing
// else checks it, and reordering the columns for looks would silently aim
// every TUI answer at a capability name instead of a request id.
func TestTheFirstColumnIsTheIdAnAnswerIsAimedBy(t *testing.T) {
	isolate(t)
	r := park(t, "kv.get", "db-password")
	v, err := run(t, "agent.pending", nil)
	if err != nil {
		t.Fatal(err)
	}
	table := v.(view.Table)
	if len(table.Columns) == 0 || table.Columns[0].Name != "ID" {
		t.Fatalf("the first column is %+v, want the request id", table.Columns)
	}
	if len(table.Rows) != 1 || table.Rows[0][0] != r.ID {
		t.Fatalf("the first cell is %q, want the request id %q", table.Rows[0][0], r.ID)
	}
	for _, id := range []string{"agent.approve", "agent.deny"} {
		c := capability(t, id)
		var positional string
		for _, f := range c.Inputs {
			if f.Positional {
				positional = f.Name
				break
			}
		}
		if positional != "id" {
			t.Fatalf("%s takes %q positionally, not the %q the table's first column holds",
				id, positional, "id")
		}
	}
}

func TestArgumentsAreCutOnACharacterAndNotOnAByte(t *testing.T) {
	// The arguments column shows text an agent chose, in the table a person
	// reads while deciding whether to allow the call. A byte-wise cut through
	// anything but ASCII ends that cell in a replacement character, which is
	// a mystery exactly where there should be none.
	// Every key length and both rune widths: where a byte-wise cut lands
	// depends on how much ASCII precedes the text, so a single case passes by
	// luck as often as by correctness — this test did, until a probe said so.
	for _, text := range []string{strings.Repeat("é", 100), strings.Repeat("日", 100)} {
		for n := 1; n <= 6; n++ {
			key := strings.Repeat("k", n)
			got := argsLine(map[string]any{key: text})
			if !strings.HasSuffix(got, "…") {
				t.Fatalf("key %q: a long argument was not truncated: %q", key, got)
			}
			if strings.ContainsRune(got, '�') || !utf8.ValidString(got) {
				t.Fatalf("key %q: the cut landed inside a character: %q", key, got)
			}
			if c := utf8.RuneCountInString(got); c > 60 {
				t.Fatalf("key %q: argsLine returned %d characters, cap is 60", key, c)
			}
		}
	}
	// Short lines are left exactly as they are, accents and all.
	if got := argsLine(map[string]any{"k": "café"}); got != "k=café" {
		t.Fatalf("a short line was mangled: %q", got)
	}
}

func appendRaw(t *testing.T, line string) {
	t.Helper()
	f, err := os.OpenFile(agentlog.Path(), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if _, err := f.WriteString(line + "\n"); err != nil {
		t.Fatal(err)
	}
}

// cell reads one column of one row by name.
//
// By name and not by index because these tests were written against the
// index, and adding a `seq` column at the front broke four of them at once
// while the code under test was correct. A test that has to be renumbered
// when a column moves is a test that stops being run.
func cell(t *testing.T, tbl view.Table, row int, column string) string {
	t.Helper()
	for i, c := range tbl.Columns {
		if c.Name == column {
			if row >= len(tbl.Rows) || i >= len(tbl.Rows[row]) {
				t.Fatalf("no cell at row %d column %q", row, column)
			}
			return tbl.Rows[row][i]
		}
	}
	t.Fatalf("no column %q in %v", column, tbl.Columns)
	return ""
}

// Presence is the row the ledger cannot fill: a client attached and not
// calling looks like nothing until something says it is there.
func TestTheOverviewNamesWhoIsConnectedNow(t *testing.T) {
	isolate(t)
	v, err := run(t, "agent.overview", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := overviewPair(t, v, "connected now"); !strings.HasPrefix(got, "none") {
		t.Fatalf("connected now with nothing open = %q", got)
	}
	id := session.NewID()
	if err := session.Start(session.Record{ID: id, Agent: "claude", Client: "Claude Code 2.1", Since: time.Now(), PID: os.Getpid()}); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := agentlog.Append(agentlog.Entry{Cap: "sys.cpu", Outcome: agentlog.Ran, Auth: agentlog.Open, Agent: "claude", Session: id}); err != nil {
			t.Fatal(err)
		}
	}
	v, err = run(t, "agent.overview", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := overviewPair(t, v, "connected now"); got != "1 — claude (2 calls)" {
		t.Errorf("connected now = %q", got)
	}
	// The detail page carries what the tile leaves out.
	v, err = run(t, "agent.overview", map[string]any{"detail": true})
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, s := range v.(view.Sections).Items {
		if s.ID != "connected" {
			continue
		}
		found = true
		table := s.View.(view.Table)
		if len(table.Rows) != 1 || cell(t, table, 0, "Client") != "Claude Code 2.1" || cell(t, table, 0, "Session") != id || cell(t, table, 0, "Calls") != "2" {
			t.Errorf("connected table = %v", table.Rows)
		}
	}
	if !found {
		t.Error("no Connected now section on the detail page")
	}
}

func TestTheLogNarrowsToOneSession(t *testing.T) {
	isolate(t)
	for _, e := range []agentlog.Entry{
		{Cap: "sys.cpu", Outcome: agentlog.Ran, Auth: agentlog.Open, Agent: "claude", Session: "aaaa0001"},
		{Cap: "kv.get", Outcome: agentlog.Ran, Auth: agentlog.Open, Agent: "claude", Session: "bbbb0002"},
		{Cap: "sys.mem", Outcome: agentlog.Ran, Auth: agentlog.Open, Agent: "claude", Session: "aaaa0001"},
	} {
		if err := agentlog.Append(e); err != nil {
			t.Fatal(err)
		}
	}
	v, err := run(t, "agent.log", map[string]any{"session": "aaaa0001"})
	if err != nil {
		t.Fatal(err)
	}
	table := v.(view.Table)
	if len(table.Rows) != 2 {
		t.Fatalf("rows = %v, want the two calls of that session", table.Rows)
	}
	if got := cell(t, table, 0, "session"); got != "aaaa0001" {
		t.Errorf("session column = %q", got)
	}
	if got := cell(t, table, 1, "capability"); got != "sys.mem" {
		t.Errorf("newest last: capability = %q", got)
	}
}

func overviewPair(t *testing.T, v view.View, key string) string {
	t.Helper()
	kv, ok := v.(view.KeyValue)
	if !ok {
		t.Fatalf("overview is %T, want a KeyValue", v)
	}
	for _, p := range kv.Pairs {
		if p.Key == key {
			return p.Value
		}
	}
	t.Fatalf("no %q row in %v", key, kv.Pairs)
	return ""
}

// The page a person approves a call on draws no words of the agent's, of the call
// it makes or of the refusal it was sent in a status colour: a record called
// "validators" was the green of a check that passed, on the page where they decide.
func TestTheConsentPageGradesNothingTheAgentWrote(t *testing.T) {
	isolate(t)
	p, err := consent.Ask(consent.Call{
		Cap: "note.add", Safety: "write", Scopes: []string{"validators"}, Profile: "open",
		Args: map[string]any{"title": "ok", "body": "ready"},
		Why:  "ready to go", Credential: "up", Agent: "ready",
	}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	v, err := run(t, "agent.show", map[string]any{"id": p.Request.ID})
	if err != nil {
		t.Fatal(err)
	}
	drawn := map[string]theme.StatusKind{}
	for _, s := range v.(view.Sections).Items {
		kv, ok := s.View.(view.KeyValue)
		if !ok {
			continue
		}
		for i, pair := range kv.Pairs {
			drawn[pair.Key] = theme.ClassifyStatus(kv.GradeWord(i))
		}
	}
	for _, key := range []string{"record", "connection", "agent", "credential", "why you are being asked", "title", "body"} {
		if kind, there := drawn[key]; !there || kind != theme.StatusNeutral {
			t.Errorf("%s is drawn as %v (on the page: %v), want it plain", key, kind, there)
		}
	}
	if drawn["safety"] != theme.StatusWarn {
		t.Errorf("safety is drawn as %v, want what the call does graded", drawn["safety"])
	}
}
