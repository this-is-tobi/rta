package grant

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/agentlog"
	core "github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/session"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// builtIn answers the way the registry does for a namespace that ships
// inside the rta binary: registered, with no separate artifact to pin.
func builtIn(string) (string, bool) { return "", true }

// noneRefused is the rest of what a plugin declares, for a catalogue this rta
// reads whole.
func noneRefused(string) []registry.Refused { return nil }

// setup is a machine with one client wired up, which is what every rta
// install looks like: `rta mcp serve` requires --as, so an agent is always
// named, and `grant allow` fills that one name in rather than asking.
// listed is the grant rows out of what `grant list` returns: the flat table
// the dashboard tile refreshes, or the Allowed section of the page a
// ceiling-suppressed grant turns it into.
func listed(t *testing.T, v view.View) view.Table {
	t.Helper()
	switch got := v.(type) {
	case view.Table:
		return got
	case view.Sections:
		for _, item := range got.Items {
			if tbl, ok := item.View.(view.Table); ok && (item.Title == "Allowed" || item.Key() == "granted") {
				return tbl
			}
		}
	}
	t.Fatalf("no grant rows in %s", view.TypeOf(v))
	return view.Table{}
}

func setup(t *testing.T) {
	t.Helper()
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	if err := session.Start(session.Record{
		ID: session.NewID(), Agent: "test", Since: time.Now(), PID: os.Getpid(),
	}); err != nil {
		t.Fatal(err)
	}
}

// req builds a request from a human surface unless told otherwise.
func req(values map[string]any) plugin.Request {
	return plugin.NewRequest(values, false, true).WithSurface(plugin.SurfaceCLI)
}

func run(t *testing.T, h plugin.Handler, values map[string]any) view.View {
	t.Helper()
	v, err := h(context.Background(), req(values))
	if err != nil {
		t.Fatalf("run: %v", err)
	}
	return v
}

// catalog stands in for the registry: a gated capability that names a record
// and completes it, so the grant commands can be checked against something
// shaped like the real thing.
func catalog() []plugin.Capability {
	return []plugin.Capability{
		{
			ID: "kv.get", Summary: "Reveal a stored value", Safety: plugin.Write,
			NeedsGrant: true, Scope: "key",
			Inputs: []plugin.Field{{Name: "key", Type: plugin.String, Suggest: func(context.Context, plugin.Request) []string {
				return []string{"db-password\tthe database", "api-token"}
			}}},
			Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{}, nil },
		},
		{
			ID: "todo.list", Summary: "List tasks", Safety: plugin.Read,
			Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{}, nil },
		},
		{
			ID: "kv.env", Summary: "Export stored values", Safety: plugin.Write, NeedsGrant: true,
			Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{}, nil },
		},
		{
			ID: "todo.rm", Summary: "Remove a task", Safety: plugin.Destructive, Scope: "id",
			Inputs: []plugin.Field{{Name: "id", Type: plugin.Int}},
			Run:    func(context.Context, plugin.Request) (view.View, error) { return view.Text{}, nil },
		},
	}
}

// listH adapts runList the same way allowH does below: closed over the test
// catalog, since the detail page derives what an agent can reach from it.
func listH(ctx context.Context, req plugin.Request) (view.View, error) {
	return runList(ctx, req, catalog, builtIn, noneRefused)
}

// renewH adapts runRenew the same way, with every namespace built in.
func renewH(ctx context.Context, req plugin.Request) (view.View, error) {
	return runRenew(ctx, req, builtIn, noneRefused)
}

// revokeH adapts runRevoke the same way, closed over the test catalog, which
// is what a revoke asks whether a set of grants is a bundle's.
func revokeH(ctx context.Context, req plugin.Request) (view.View, error) {
	return runRevoke(ctx, req, catalog)
}

// allowH adapts runApprove (now closed over catalog, like every other target
// lookup in this package) to the plugin.Handler shape the rest of this file
// drives its capabilities through.
func allowH(ctx context.Context, req plugin.Request) (view.View, error) {
	return runApprove(ctx, req, catalog, builtIn, noneRefused)
}

func TestPluginValidates(t *testing.T) {
	if err := Plugin(catalog, builtIn, noneRefused).Validate(); err != nil {
		t.Fatal(err)
	}
}

// What may be granted is derived from the registry, so a plugin added
// tomorrow is grantable without anyone editing a list here.
func TestTargetCompletionComesFromTheCatalogue(t *testing.T) {
	setup(t)
	f := inputOf(t, "grant.allow", "target")
	got := f.Candidates(context.Background(), req(nil))

	var joined string
	for _, c := range got {
		joined += c + "\n"
	}
	for _, want := range []string{"kv.get\t", "kv\t"} {
		if !strings.Contains(joined, want) {
			t.Errorf("target completion missing %q: %v", want, got)
		}
	}
	// A read needs no grant, so offering it would be offering a no-op.
	if strings.Contains(joined, "todo.list") {
		t.Errorf("an ungated capability was offered as a grant target: %v", got)
	}
}

// The record a grant narrows to is completed by the target itself — nothing
// in this package knows what a kv key is.
func TestScopeCompletionDelegatesToTheTarget(t *testing.T) {
	setup(t)
	f := inputOf(t, "grant.allow", "scope")
	got := f.Candidates(context.Background(), req(map[string]any{"target": "kv.get"}))
	if len(got) != 2 || plugin.CandidateValue(got[0]) != "db-password" {
		t.Errorf("scope completion = %v, want the target's own keys", got)
	}
	// A target that names no record completes to nothing rather than to
	// everything.
	if got := f.Candidates(context.Background(), req(map[string]any{"target": "todo.list"})); len(got) != 0 {
		t.Errorf("scope completion for an unscoped target = %v", got)
	}
}

// Revoking completes from the grants that exist, not from what could exist.
func TestRevokeCompletesFromHeldGrants(t *testing.T) {
	setup(t)
	run(t, allowH, map[string]any{"target": "kv.get", "scope": "db-password"})

	targets := inputOf(t, "grant.revoke", "target").Candidates(context.Background(), req(nil))
	if len(targets) != 1 || targets[0] != "kv.get" {
		t.Errorf("revoke targets = %v, want only what is granted", targets)
	}
	scopes := inputOf(t, "grant.revoke", "scope").
		Candidates(context.Background(), req(map[string]any{"target": "kv.get"}))
	if len(scopes) != 1 || plugin.CandidateValue(scopes[0]) != "db-password" {
		t.Errorf("revoke scopes = %v", scopes)
	}
}

// A held record is offered as itself and described as the gate compares it,
// so a padded grant and the bare one beside it are two entries that read
// differently: a shell draws the no-break space in the value as a space.
func TestAHeldRecordIsDescribedAsTheGateComparesIt(t *testing.T) {
	setup(t)
	padded := "db-password" + string(rune(0xa0))
	for _, scope := range []string{"db-password", padded} {
		run(t, allowH, map[string]any{"target": "kv.get", "scope": scope})
	}
	run(t, allowH, map[string]any{"target": "kv.get", "scope": "db-password", "agent": "other"})
	for _, capID := range []string{"grant.revoke", "grant.renew"} {
		got := inputOf(t, capID, "scope").Candidates(context.Background(), req(map[string]any{"target": "kv.get"}))
		want := []string{
			"db-password\tkv.get db-password",
			padded + "\tkv.get " + strconv.QuoteToASCII(padded),
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s scopes = %q, want each record once, described as compared: %q", capID, got, want)
		}
	}
}

// A tab ends a candidate's value, so a record holding one cannot be offered
// as itself: it was offered as the part before the tab, which names another
// record — here the bare one beside it, which accepting it would revoke.
func TestARecordHoldingATabIsNotOfferedAsAnother(t *testing.T) {
	setup(t)
	for _, scope := range []string{"db", "db\tprod"} {
		if verr := core.Issue(core.Grant{Target: "kv.get", Scope: scope, Agent: "test",
			Issued: time.Now(), Expires: time.Now().Add(time.Hour)}, true); verr != nil {
			t.Fatal(verr)
		}
	}
	got := inputOf(t, "grant.revoke", "scope").Candidates(context.Background(), req(map[string]any{"target": "kv.get"}))
	var values []string
	for _, c := range got {
		values = append(values, plugin.CandidateValue(c))
	}
	if !slices.Equal(values, []string{"db"}) {
		t.Errorf("revoke offers %q, want the record that can be offered as itself alone", values)
	}
}

func inputOf(t *testing.T, capID, field string) plugin.Field {
	t.Helper()
	for _, c := range Plugin(catalog, builtIn, noneRefused).Capabilities {
		if c.ID != capID {
			continue
		}
		for _, f := range c.Inputs {
			if f.Name == field {
				return f
			}
		}
	}
	t.Fatalf("no input %s on %s", field, capID)
	return plugin.Field{}
}

func TestAllowThenList(t *testing.T) {
	setup(t)
	run(t, allowH, map[string]any{"target": "kv.get", "scope": "db-password", "ttl": "1h", "note": "deploy"})

	tbl := listed(t, run(t, listH, nil))
	if len(tbl.Rows) != 1 || cell(t, tbl, 0, "Capability") != "kv.get" ||
		cell(t, tbl, 0, "Record") != "db-password" {
		t.Fatalf("rows = %v", tbl.Rows)
	}
	if cell(t, tbl, 0, "Budget Left") != "unlimited" {
		t.Errorf("a grant with no budget should read unlimited: %v", tbl.Rows[0])
	}
	if cell(t, tbl, 0, "Note") != "deploy" {
		t.Errorf("the note is what makes a stale grant explainable: %v", tbl.Rows[0])
	}
}

// An empty roster is still the table, and says so to a person alone.
//
// It answered with its sentence as a Text view, which every format carried:
// `rta grant list -o json | jq '.rows[]'` met a view with no rows, and the
// dashboard tile a text where every refresh after the first grant drew a
// table.
func TestAnEmptyRosterIsATableToAParser(t *testing.T) {
	setup(t)
	v := run(t, listH, nil)
	tbl, ok := v.(view.Table)
	if !ok || len(tbl.Rows) != 0 || tbl.Columns[0].Name != "Capability" {
		t.Fatalf("empty roster = %#v, want the table with no rows", v)
	}
	for _, want := range []string{"guard  off", "No grant is standing", "rta grant allow"} {
		if !strings.Contains(tbl.Empty, want) {
			t.Errorf("empty = %q, want it to say %q", tbl.Empty, want)
		}
	}
	raw, err := view.Marshal(view.Envelope{View: view.Redact(v)})
	if err != nil || !strings.Contains(string(raw), `"rows":[]`) || strings.Contains(string(raw), "No grant") {
		t.Errorf("json = %s (%v), want rows as an empty array and no sentence", raw, err)
	}
}

// An empty roster says how to begin in what its reader can use there: the key
// the list answers on a screen, and at a terminal the command, in the marks
// that set every other command apart from the sentence round it.
func TestAnEmptyRosterSaysHowToAllowOneWhereItIsRead(t *testing.T) {
	setup(t)
	empty := func(sf plugin.Surface) string {
		t.Helper()
		v, err := listH(context.Background(), req(nil).WithSurface(sf))
		if err != nil {
			t.Fatal(err)
		}
		return v.(view.Table).Empty
	}
	if got := empty(plugin.SurfaceTUI); !strings.Contains(got, "Press a to allow one") || strings.Contains(got, "target=") {
		t.Errorf("on a screen: %q, want the key that allows one", got)
	}
	for _, want := range []string{"`rta grant allow <capability> --agent <agent> --ttl 15m`", "`rta grant guard on`"} {
		if got := empty(plugin.SurfaceCLI); !strings.Contains(got, want) {
			t.Errorf("at a terminal: %q, want it to say %s", got, want)
		}
	}
}

// A grant covers the record it names byte for byte, so the roster shows it
// that way: one on "db-password" and a no-break space — which an answer
// given with --ttl to a padded call issues — read as the grant on
// db-password, and an operator reading the list could not tell that the
// grant they believed in covers nothing they meant. The folder rule and its
// width stay legible beside it.
func TestTheRosterShowsARecordAsTheGrantComparesIt(t *testing.T) {
	setup(t)
	padded := "db-password" + string(rune(0xa0))
	for _, scope := range []string{"db-password", padded, "prod/" + string(rune(0x200b)) + "/"} {
		if verr := core.Issue(core.Grant{Target: "kv.get", Scope: scope, Agent: "test",
			Issued: time.Now(), Expires: time.Now().Add(time.Hour)}, true); verr != nil {
			t.Fatal(verr)
		}
	}
	tbl := listed(t, run(t, listH, nil))
	shown := map[string]bool{}
	for i := range tbl.Rows {
		shown[cell(t, tbl, i, "Record")] = true
	}
	if !shown["db-password"] || len(shown) != 3 {
		t.Fatalf("the roster shows %v, want three records told apart", shown)
	}
	for record := range shown {
		if record == "db-password" {
			continue
		}
		quoted, _, _ := strings.Cut(record, " (all)")
		if back, err := strconv.Unquote(quoted); err != nil || (back != padded && !core.IsFolderScope(back)) {
			t.Errorf("the roster shows %q, which does not read back as a record issued", record)
		}
	}
	if got := describe(core.Grant{Target: "kv.get", Scope: padded}); !strings.Contains(got, `"`) {
		t.Errorf("describe = %q, want the padded record quoted", got)
	}
}

// The roster's word for a grant naming no record is "any", and the plan's is
// a dash, and a record can be named either: a kv key called any read as a
// grant over the whole store, and the other way round. A record spelled like
// the word beside it is quoted.
func TestARecordNamedLikeTheRostersOwnWordIsQuoted(t *testing.T) {
	setup(t)
	for _, scope := range []string{"", "any"} {
		if verr := core.Issue(core.Grant{Target: "kv.get", Scope: scope, Agent: "test",
			Issued: time.Now(), Expires: time.Now().Add(time.Hour)}, true); verr != nil {
			t.Fatal(verr)
		}
	}
	tbl := listed(t, run(t, listH, nil))
	shown := map[string]bool{}
	for i := range tbl.Rows {
		shown[cell(t, tbl, i, "Record")] = true
	}
	if !shown["any"] || !shown[`"any"`] {
		t.Errorf("the roster shows %v, want the whole store as any and the key quoted", shown)
	}
	plan := planTable([]core.Grant{{Target: "kv.get"}, {Target: "kv.get", Scope: "—"}}, []string{"", ""})
	if a, b := plan.Rows[0][1], plan.Rows[1][1]; a == b {
		t.Errorf("the plan shows no record and the record %q alike, as %q", "—", a)
	}
}

// An unscoped grant covers every record, and says so rather than showing a
// blank column that reads like missing data.
func TestUnscopedGrantSaysAny(t *testing.T) {
	setup(t)
	run(t, allowH, map[string]any{"target": "todo"})
	tbl := listed(t, run(t, listH, nil))
	if got := cell(t, tbl, 0, "Record"); got != "any" {
		t.Errorf("record = %q, want \"any\"", got)
	}
}

// An agent that could grant itself access would make the whole mechanism
// theatre, and one that could read the roster would learn what every other
// agent may do. Nothing in this namespace is a tool — the guard verbs
// included, since whether the guard stands is part of that map.
func TestNothingHereAnswersAnAgent(t *testing.T) {
	for _, c := range Plugin(nil, builtIn, noneRefused).Capabilities {
		if !c.HumanOnly {
			t.Errorf("%s is reachable over MCP", c.ID)
		}
	}
}

// The cap is the point: a grant whose whole purpose is expiring should not be
// talked into lasting a week.
func TestTTLIsCapped(t *testing.T) {
	setup(t)
	v := run(t, allowH, map[string]any{"target": "kv.get", "ttl": "72h"})
	body := v.(view.Text).Body
	if !strings.Contains(body, "capped") {
		t.Errorf("a capped grant should say so: %q", body)
	}
	grants, _ := core.Load()
	if len(grants) != 1 || grants[0].Expires.After(time.Now().Add(core.MaxTTL+time.Minute)) {
		t.Errorf("grant outlived the cap: %+v", grants)
	}
}

func TestBadTTLIsRefused(t *testing.T) {
	setup(t)
	for _, ttl := range []string{"soon", "-5m", "0"} {
		if _, err := allowH(context.Background(), req(map[string]any{"target": "kv.get", "ttl": ttl})); err == nil {
			t.Errorf("ttl %q was accepted", ttl)
		}
	}
}

// Re-allowing the same thing extends it rather than stacking two grants whose
// earlier expiry would mean nothing.
func TestReallowingExtends(t *testing.T) {
	setup(t)
	run(t, allowH, map[string]any{"target": "kv.get", "scope": "k", "ttl": "1m"})
	run(t, allowH, map[string]any{"target": "kv.get", "scope": "k", "ttl": "2h"})
	grants, _ := core.Load()
	if len(grants) != 1 {
		t.Fatalf("grants = %+v, want one", grants)
	}
	if time.Until(grants[0].Expires) < time.Hour {
		t.Errorf("the later grant did not win: %+v", grants[0])
	}
}

// Revoking a plugin has to take back everything inside it: the point of
// typing it in a hurry is that nothing kv-shaped survives.
func TestRevokingAPluginTakesBackItsCapabilities(t *testing.T) {
	setup(t)
	run(t, allowH, map[string]any{"target": "kv.get", "scope": "a"})
	run(t, allowH, map[string]any{"target": "kv.env"})
	run(t, allowH, map[string]any{"target": "todo.rm"})

	run(t, revokeH, map[string]any{"target": "kv"})
	grants, _ := core.Load()
	if len(grants) != 1 || grants[0].Target != "todo.rm" {
		t.Errorf("after revoking kv: %+v", grants)
	}
}

func TestRevokeAll(t *testing.T) {
	setup(t)
	run(t, allowH, map[string]any{"target": "kv.get"})
	run(t, allowH, map[string]any{"target": "todo.rm"})
	run(t, revokeH, map[string]any{"all": true})
	if grants, _ := core.Load(); len(grants) != 0 {
		t.Errorf("--all left %+v", grants)
	}
}

// --all stands in for a --target nobody typed; it is not a second, wider
// meaning of --agent. `rta grant revoke --all --agent ci` has to read as
// "every target, but only ci's" — the same way --all --scope already narrows
// — and must leave a different agent's grants alone.
func TestRevokeAllWithAgentNarrowsToThatAgent(t *testing.T) {
	setup(t)
	now := time.Now()
	if verr := core.Save([]core.Grant{
		{Target: "kv.get", Agent: "ci", Issued: now, Expires: now.Add(time.Hour)},
		{Target: "todo.rm", Agent: "desktop", Issued: now, Expires: now.Add(time.Hour)},
	}); verr != nil {
		t.Fatal(verr)
	}

	body := run(t, revokeH, map[string]any{"all": true, "agent": "ci"}).(view.Text).Body
	if !strings.Contains(body, "revoked 1 grant") {
		t.Errorf("body = %q, want exactly one grant revoked", body)
	}
	grants, _ := core.Load()
	if len(grants) != 1 || grants[0].Agent != "desktop" {
		t.Errorf("--all --agent ci also took desktop's grant: %+v", grants)
	}
}

// The same guarantee for --profile: --all must narrow to the connection
// named and leave grants on another connection standing.
func TestRevokeAllWithProfileNarrowsToThatProfile(t *testing.T) {
	setup(t)
	now := time.Now()
	if verr := core.Save([]core.Grant{
		{Target: "kv.get", Profile: "staging", Issued: now, Expires: now.Add(time.Hour)},
		{Target: "todo.rm", Profile: "prod", Issued: now, Expires: now.Add(time.Hour)},
	}); verr != nil {
		t.Fatal(verr)
	}

	body := run(t, revokeH, map[string]any{"all": true, "profile": "staging"}).(view.Text).Body
	if !strings.Contains(body, "revoked 1 grant") {
		t.Errorf("body = %q, want exactly one grant revoked", body)
	}
	grants, _ := core.Load()
	if len(grants) != 1 || grants[0].Profile != "prod" {
		t.Errorf("--all --profile staging also took the prod grant: %+v", grants)
	}
}

// --all with both narrowing flags at once takes the intersection, not the
// union: only a grant matching *both* the named agent and the named profile.
func TestRevokeAllWithAgentAndProfileNarrowsToBoth(t *testing.T) {
	setup(t)
	now := time.Now()
	if verr := core.Save([]core.Grant{
		{Target: "kv.get", Agent: "ci", Profile: "staging", Issued: now, Expires: now.Add(time.Hour)},
		{Target: "kv.get", Agent: "ci", Profile: "prod", Issued: now, Expires: now.Add(time.Hour)},
		{Target: "todo.rm", Agent: "desktop", Profile: "staging", Issued: now, Expires: now.Add(time.Hour)},
	}); verr != nil {
		t.Fatal(verr)
	}

	run(t, revokeH, map[string]any{"all": true, "agent": "ci", "profile": "staging"})

	grants, _ := core.Load()
	if len(grants) != 2 {
		t.Fatalf("grants = %+v, want the two that are not (ci, staging)", grants)
	}
	for _, g := range grants {
		if g.Agent == "ci" && g.Profile == "staging" {
			t.Errorf("the (ci, staging) grant survived: %+v", g)
		}
	}
}

// A row naming exactly the target can be gone while a wider grant still
// authorizes every call that target would ever make. Reporting only whether
// a matching row existed — without saying whether the target is actually
// still reachable — is a lie by omission: "No active grant" read as "an
// agent cannot do this", and an agent still could, via the untouched
// namespace grant.
func TestRevokeSaysWhenAWiderGrantStillCoversTheTarget(t *testing.T) {
	setup(t)
	run(t, allowH, map[string]any{"target": "kv"})

	verr := refusedAs(t, revokeH, req(map[string]any{"target": "kv.get"}), "grant.notfound")
	if want := "still covered by an active grant on kv (record: any) — revoke that too: `rta grant revoke kv`"; verr.Message != "no grant named exactly kv.get to remove" || verr.Hint != want {
		t.Errorf("no warning about the surviving namespace grant: %q (%q)", verr.Message, verr.Hint)
	}
	// And it must be telling the truth: the namespace grant is untouched.
	grants, _ := core.Load()
	if len(grants) != 1 || grants[0].Target != "kv" {
		t.Errorf("the namespace grant should have survived a revoke of kv.get: %+v", grants)
	}

	// Take the namespace grant too, and the warning must go away — kv.get is
	// genuinely uncovered now.
	body := run(t, revokeH, map[string]any{"target": "kv"}).(view.Text).Body
	if strings.Contains(body, "still covered") {
		t.Errorf("warned about coverage after removing the only covering grant: %q", body)
	}
	if verr := refusedAs(t, revokeH, req(map[string]any{"target": "kv.get"}), "grant.notfound"); strings.Contains(verr.Hint, "still covered") {
		t.Errorf("false warning with nothing left to cover it: %q", verr.Hint)
	}
}

// A --dry-run must warn too: the whole point of previewing is knowing what
// revoking will (and will not) accomplish before committing to it.
func TestRevokeDryRunAlsoWarnsAboutCoverage(t *testing.T) {
	setup(t)
	run(t, allowH, map[string]any{"target": "kv"})

	dry := refusedAs(t, revokeH, plugin.NewRequest(map[string]any{"target": "kv.get"}, true, true).WithSurface(plugin.SurfaceCLI), "grant.notfound")
	if !strings.Contains(dry.Hint, "still covered") {
		t.Errorf("dry-run did not warn about the surviving namespace grant: %q", dry.Hint)
	}
	// And it must actually have changed nothing.
	if grants, _ := core.Load(); len(grants) != 1 {
		t.Errorf("dry-run revoke changed state: %+v", grants)
	}
}

// refusedAs is the error of a call that has to fail with code.
func refusedAs(t *testing.T, h plugin.Handler, r plugin.Request, code string) *view.Error {
	t.Helper()
	v, err := h(context.Background(), r)
	var verr *view.Error
	if !asError(err, &verr) || verr.Code != code {
		t.Fatalf("answered %+v, %v, want the error %s", v, err, code)
	}
	return verr
}

// A revoke naming no target, only who or where, that matches nothing says
// what it looked for: it said "No active grant for ." — the sentence for a
// target, with the target it did not have.
func TestARevokeWithNoTargetThatMatchesNothingSaysWhatItNamed(t *testing.T) {
	setup(t)
	run(t, allowH, map[string]any{"target": "kv.get", "agent": "claude"})
	for _, c := range []struct {
		values map[string]any
		want   string
	}{
		{map[string]any{"agent": "nobody"}, "no active grant for agent nobody"},
		{map[string]any{"agent": "claude", "role": "dev"}, "no active grant for agent claude under role dev"},
		{map[string]any{"all": true, "profile": "prod"}, "no active grant via profile prod"},
	} {
		if verr := refusedAs(t, revokeH, req(c.values), "grant.notfound"); verr.Message != c.want {
			t.Errorf("%v: said %q, want %q", c.values, verr.Message, c.want)
		}
	}
	if grants, _ := core.Load(); len(grants) != 1 {
		t.Errorf("a revoke matching nothing changed the store: %+v", grants)
	}
}

// A revoke that names a target and is narrowed to an agent, a connection or a
// role says so when it matches nothing. "No active grant for kv.get" after
// `--agent nobody` read as no grant on kv.get at all, beside the one another
// agent holds: a mistyped agent name, and an operator told access was gone
// that was not.
func TestARevokeOfATargetNarrowedToSomethingThatMatchesNothingSaysWhatItWasNarrowedTo(t *testing.T) {
	setup(t)
	run(t, allowH, map[string]any{"target": "kv.get", "agent": "claude"})
	for _, c := range []struct {
		values map[string]any
		want   string
	}{
		{map[string]any{"target": "kv.get", "agent": "nobody"}, "no active grant for kv.get, for agent nobody"},
		{map[string]any{"target": "kv.get", "agent": "nobody", "profile": "prod"}, "no active grant for kv.get, for agent nobody via profile prod"},
		{map[string]any{"target": "kv.env", "agent": "claude"}, "no active grant for kv.env, for agent claude"},
		{map[string]any{"target": "kv.env"}, "no active grant for kv.env"},
	} {
		if verr := refusedAs(t, revokeH, req(c.values), "grant.notfound"); verr.Message != c.want {
			t.Errorf("%v: said %q, want %q", c.values, verr.Message, c.want)
		}
	}
	if grants, _ := core.Load(); len(grants) != 1 {
		t.Errorf("a revoke matching nothing changed the store: %+v", grants)
	}
}

func TestRevokeNeedsATarget(t *testing.T) {
	setup(t)
	if _, err := revokeH(context.Background(), req(nil)); err == nil {
		t.Error("revoke with no target and no --all was accepted")
	}
}

// A dry run must not change what an agent may do.
func TestDryRunGrantsNothing(t *testing.T) {
	setup(t)
	_, err := allowH(context.Background(),
		plugin.NewRequest(map[string]any{"target": "kv.get"}, true, true).WithSurface(plugin.SurfaceCLI))
	if err != nil {
		t.Fatal(err)
	}
	if grants, _ := core.Load(); len(grants) != 0 {
		t.Errorf("dry run wrote %+v", grants)
	}
}

// A grant that authorizes nothing is worse than an error: `grant list`
// would show it looking exactly like a working one, so a typo reads back as
// "done" right up until the agent's call is refused anyway.
func TestUnknownTargetIsRefused(t *testing.T) {
	setup(t)
	_, err := allowH(context.Background(), req(map[string]any{"target": "kv.gett"}))
	var verr *view.Error
	if !asError(err, &verr) || verr.Code != "grant.unknowntarget" {
		t.Fatalf("err = %v, want a refusal naming the unknown target", err)
	}
	if grants, _ := core.Load(); len(grants) != 0 {
		t.Errorf("the refused grant was written anyway: %+v", grants)
	}
	// The closest name leads the hint, as it does for a mistyped command; a
	// name close to nothing gets none.
	if !strings.HasPrefix(verr.Hint, "did you mean kv.get? ") {
		t.Errorf("hint = %q, want it to offer kv.get", verr.Hint)
	}
	_, err = allowH(context.Background(), req(map[string]any{"target": "zzzzzzzz"}))
	if !asError(err, &verr) || strings.Contains(verr.Hint, "did you mean") {
		t.Errorf("a target near nothing = %v, want no suggestion", err)
	}
}

// A grant or a role line of a capability that went is told what does its work now, as
// `rta explain` tells it, and not the name with the most letters in the same places.
func TestATargetThatWentIsToldWhatDoesItsWork(t *testing.T) {
	cluster := func() []plugin.Capability {
		return []plugin.Capability{
			{ID: "kube.event.list", Summary: "What the cluster said lately"},
			{ID: "kube.workload.list", Summary: "Deployments, StatefulSets and Jobs, and what is ready"},
		}
	}
	for typed, want := range map[string]string{
		"kube.deployment.list": "kube.workload.list",
		"kube.evnt.list":       "kube.event.list",
		"kubee":                "kube",
	} {
		if got := nearestTarget(cluster, typed); got != want {
			t.Errorf("%s is told %q, want %q", typed, got, want)
		}
	}
}

// A namespace target is not itself a capability ID, and must not be treated
// as an unknown one.
func TestNamespaceTargetIsStillAccepted(t *testing.T) {
	setup(t)
	if _, err := allowH(context.Background(), req(map[string]any{"target": "kv"})); err != nil {
		t.Fatalf("a real namespace was refused: %v", err)
	}
}

// Consent state belongs to the person at the terminal in both directions —
// an agent that can erase a grant is exactly as much of a hole as one that
// can issue itself one.
func TestMaxUsesIsRecordedAndShownInList(t *testing.T) {
	setup(t)
	v := run(t, allowH, map[string]any{"target": "kv.get", "scope": "db-password", "max-uses": 1})
	if !strings.Contains(v.(view.Text).Body, "once") {
		t.Errorf("a --max-uses 1 grant should say so plainly: %q", v.(view.Text).Body)
	}
	grants, _ := core.Load()
	if len(grants) != 1 || grants[0].MaxUses != 1 {
		t.Fatalf("grants = %+v, want MaxUses 1", grants)
	}
	// The noun agrees with the cap: a single-use grant has "1 of 1 use"
	// left, and this test used to pin "1 of 1 uses" as the intended text.
	tbl := listed(t, run(t, listH, nil))
	if got := cell(t, tbl, 0, "Budget Left"); got != "1 of 1 use" {
		t.Errorf("budget left = %q, want the count and the cap", got)
	}
	run(t, allowH, map[string]any{"target": "kv.get", "scope": "db-password", "max-uses": 3})
	if got := cell(t, listed(t, run(t, listH, nil)), 0, "Budget Left"); got != "3 of 3 uses" {
		t.Errorf("budget left = %q, want the plural for a cap of three", got)
	}
}

func TestARateIsRecordedAndShownInList(t *testing.T) {
	setup(t)
	v := run(t, allowH, map[string]any{"target": "kv.get", "scope": "db", "rate": "10/1h"})
	if body := v.(view.Text).Body; !strings.Contains(body, "no faster than 10 calls per 1h") {
		t.Errorf("the pace was not said out loud: %q", body)
	}
	grants, _ := core.Load()
	if len(grants) != 1 || grants[0].RateMax != 10 || grants[0].RateWindow != "1h" {
		t.Fatalf("grants = %+v", grants)
	}
	tbl := listed(t, run(t, listH, nil))
	if got := cell(t, tbl, 0, "Budget Left"); got != "10 of 10 per 1h" {
		t.Errorf("budget left = %q", got)
	}
}

func TestABadRateIsRefusedWithTheFormatItWanted(t *testing.T) {
	setup(t)
	// The message matters as much as the refusal: somebody typing --rate is
	// getting the format wrong, and a message naming the half they got wrong
	// is the difference between one more attempt and three.
	for _, tc := range []struct{ in, says string }{
		{"10", "it needs a window, after a slash"},
		{"10/", "the window has to be a duration"},
		{"/1h", "the number of calls has to be a positive whole number"},
		{"ten/1h", "the number of calls has to be a positive whole number"},
		{"0/1h", "positive"},
		{"-1/1h", "positive"},
		{"10/soon", "the window has to be a duration"},
		{"10/0s", "the window has to be a duration"},
		{"10/48h", "longer than the 24h a grant can live is --max-uses 10 in disguise"},
		{"100000/1h", "the most rta will pace"},
		{"10 per hour/1h", "the number of calls has to be a positive whole number"},
	} {
		_, err := allowH(context.Background(), req(map[string]any{"target": "kv.get", "rate": tc.in}))
		if err == nil {
			t.Errorf("--rate %q was accepted", tc.in)
			continue
		}
		ve, ok := err.(*view.Error)
		if !ok || ve.Code != "grant.badrate" {
			t.Errorf("--rate %q refused with %v", tc.in, err)
			continue
		}
		if !strings.Contains(ve.Message, tc.says) || strings.Contains(ve.Message, "0m0s") {
			t.Errorf("--rate %q said %q, want it to name %q, a duration as it is typed", tc.in, ve.Message, tc.says)
		}
		if !strings.Contains(ve.Hint, "calls/window") {
			t.Errorf("--rate %q did not say the format: %q", tc.in, ve.Hint)
		}
	}
}

func TestARenewalCarriesThePaceForward(t *testing.T) {
	// The same rule --max-uses already has: renew extends time and nothing
	// else, or re-running it would be the way to quietly drop a budget.
	setup(t)
	run(t, allowH, map[string]any{"target": "kv.get", "rate": "3/1h", "ttl": "1m"})
	run(t, renewH, map[string]any{"target": "kv.get"})
	grants, _ := core.Load()
	if len(grants) != 1 {
		t.Fatalf("grants = %+v", grants)
	}
	if grants[0].RateMax != 3 || grants[0].RateWindow != "1h" {
		t.Fatalf("the renewal dropped the pace: %+v", grants[0])
	}
}

func TestNegativeMaxUsesIsRefused(t *testing.T) {
	setup(t)
	if _, err := allowH(context.Background(), req(map[string]any{"target": "kv.get", "max-uses": -1})); err == nil {
		t.Fatal("a negative --max-uses was accepted")
	}
}

func TestMaxUsesGrantIsSpentAfterASuccessfulCall(t *testing.T) {
	setup(t)
	run(t, allowH, map[string]any{"target": "kv.get", "scope": "db-password", "max-uses": 1})
	c := catalog()[0] // kv.get
	values := map[string]any{"key": "db-password"}

	// Reserve, the way the bridge calls it: authorize and spend in one step,
	// keeping the use because the call succeeded.
	if _, verr := core.Reserve(c, values, core.Caller{Agent: "test"}); verr != nil {
		t.Fatalf("the fresh grant was refused: %v", verr)
	}
	if _, verr := core.Reserve(c, values, core.Caller{Agent: "test"}); verr == nil {
		t.Fatal("a one-time grant still authorized a second call")
	}
}

func asError(err error, target **view.Error) bool {
	ve, ok := err.(*view.Error)
	if ok {
		*target = ve
	}
	return ok
}

// "What did I allow" is only half of "what can an agent do here". The detail
// page answers both, and the two halves must together account for every
// capability in the catalogue — a capability in neither is one nobody can
// see the permissions of.
func TestDetailedListSplitsEveryCapabilityByWhetherItNeedsAGrant(t *testing.T) {
	setup(t)
	v := run(t, listH, map[string]any{"detail": true})
	s, ok := v.(view.Sections)
	if !ok {
		t.Fatalf("detailed list = %s, want Sections", view.TypeOf(v))
	}
	seen := map[string]string{}
	for _, item := range s.Items {
		tbl, ok := item.View.(view.Table)
		if !ok || item.Title == "granted" {
			continue
		}
		for _, row := range tbl.Rows {
			if prev, dup := seen[row[0]]; dup {
				t.Errorf("%s appears in both %q and %q", row[0], prev, item.Title)
			}
			seen[row[0]] = item.Title
		}
	}
	for _, c := range catalog() {
		where, ok := seen[c.ID]
		if !ok {
			t.Errorf("%s is in neither half of the page", c.ID)
			continue
		}
		want := "reachable by default"
		if core.Required(c, "") {
			want = "needs a grant a person issues"
		}
		if where != want {
			t.Errorf("%s listed under %q, want %q", c.ID, where, want)
		}
	}
}

// The compact view is what the dashboard tile refreshes; it must stay the
// plain table and never expand into the page.
func TestCompactListIsNotAPage(t *testing.T) {
	setup(t)
	run(t, allowH, map[string]any{"target": "kv.get", "scope": "db-password", "ttl": "15m"})
	if v := run(t, listH, nil); view.TypeOf(v) == view.TypeOf(view.Sections{}) {
		t.Fatalf("compact list = %s, want the flat table", view.TypeOf(v))
	}
}

// A revocation has to survive a call that is being authorized at the same
// instant. runRevoke read the grant file, filtered it and wrote it back with
// no lock, while core.Reserve held one across its own read-modify-write: a
// revoke that landed inside Reserve's window was overwritten by the snapshot
// Reserve had taken before it, so the grant the operator had just been told
// was revoked was in the file again a millisecond later, still authorizing
// calls and still listed by `grant list`.
func TestRevokeIsNotUndoneByAConcurrentReserve(t *testing.T) {
	setup(t)
	c := catalog()[0] // kv.get: needs a grant, and names a record
	values := map[string]any{"key": "db-password"}

	for round := range 30 {
		// --max-uses is what makes Reserve write at all: with no use-limited
		// grant in the file it never takes the lock and never saves, which is
		// exactly why this was a coincidence rather than a certainty.
		run(t, allowH, map[string]any{"target": "kv.get", "scope": "db-password", "max-uses": 32})

		var wg sync.WaitGroup
		for range 6 {
			wg.Add(1)
			go func() {
				defer wg.Done()
				// The release is dropped on purpose: these stand for calls
				// that succeeded, and a refund would only put uses back into
				// a file this test reads for presence, not for arithmetic.
				// Being refused is the correct outcome once the revoke lands.
				_, _ = core.Reserve(c, values, core.Caller{})
			}()
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := revokeH(context.Background(), req(map[string]any{"target": "kv.get"})); err != nil {
				t.Errorf("revoke: %v", err)
			}
		}()
		wg.Wait()

		grants, verr := core.Load()
		if verr != nil {
			t.Fatalf("round %d: %v", round, verr)
		}
		if len(grants) != 0 {
			t.Fatalf("round %d: a revoked grant was still authorizing calls afterwards: %+v", round, grants)
		}
	}
}

// Revoking one target must not quietly delete another target's spent grant.
// A row spent to its last use is invisible to Load, so a revoke that
// round-tripped through Load erased it just by saving — and refund, the only
// thing that can give that use back after the guarded call fails, then found
// nothing to give it back to.
func TestRevokingOneTargetKeepsTheSpentGrantAnotherCallCanStillRefund(t *testing.T) {
	setup(t)
	run(t, allowH, map[string]any{"target": "kv.get", "scope": "db-password"})
	// grant.allow only ever issues fresh grants, so the spent row goes in
	// through core.Save, the way a call that used its last use left it.
	held, verr := core.Load()
	if verr != nil {
		t.Fatal(verr)
	}
	now := time.Now()
	spent := core.Grant{Target: "todo.rm", Scope: "7", Issued: now, Expires: now.Add(time.Hour), MaxUses: 1, Uses: 1}
	if verr := core.Save(append(held, spent)); verr != nil {
		t.Fatal(verr)
	}

	run(t, revokeH, map[string]any{"target": "kv.get"})

	data, err := os.ReadFile(core.Path())
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Grants []core.Grant `json:"grants"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	stored := doc.Grants
	if len(stored) != 1 || stored[0].Target != "todo.rm" || stored[0].Uses != 1 {
		t.Fatalf("revoking kv.get left the file as %+v", stored)
	}
}

// The file now keeps rows Load hides, so the coverage warning has to filter
// them itself. An expired namespace grant authorizes nothing, and telling an
// operator that kv.get is "still covered by an active grant on kv" would send
// them off to revoke something that had already lapsed.
func TestALapsedGrantIsNotReportedAsStillCovering(t *testing.T) {
	setup(t)
	run(t, allowH, map[string]any{"target": "kv.get", "scope": "db-password"})
	held, verr := core.Load()
	if verr != nil {
		t.Fatal(verr)
	}
	now := time.Now()
	lapsed := core.Grant{Target: "kv", Issued: now.Add(-time.Hour), Expires: now.Add(-time.Minute)}
	if verr := core.Save(append(held, lapsed)); verr != nil {
		t.Fatal(verr)
	}

	body := run(t, revokeH, map[string]any{"target": "kv.get", "scope": "db-password"}).(view.Text).Body
	if strings.Contains(body, "still covered") {
		t.Errorf("an expired namespace grant was reported as covering kv.get: %q", body)
	}
}

// cell reads a table cell by column NAME.
//
// These assertions indexed by position, and adding the Profile column shifted
// every one of them — so a test about what "uses left" says started asserting
// on a duration and failing for a reason that had nothing to do with its
// subject. A column's position is a rendering detail; its name is the contract.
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
	t.Fatalf("no column named %q; have %v", column, tbl.Columns)
	return ""
}

// The windows `--ttl` offers are the ones it will actually accept.
//
// Written as literals so they read the way somebody types them, which means
// the constants and the list can drift apart in silence — this is what stops
// that: every entry parses, the one called "the default" is the default, and
// the one called the maximum is the maximum.
func TestTheOfferedWindowsMatchTheRealBounds(t *testing.T) {
	offered := suggestTTL(context.Background(), plugin.Request{})
	if len(offered) == 0 {
		t.Fatal("no windows offered")
	}
	labelled := map[string]time.Duration{}
	for _, entry := range offered {
		value, desc, found := strings.Cut(entry, "\t")
		if !found {
			t.Errorf("%q has no description", entry)
		}
		d, err := time.ParseDuration(value)
		if err != nil {
			t.Errorf("%q is offered and does not parse: %v", value, err)
			continue
		}
		if d <= 0 || d > core.MaxTTL {
			t.Errorf("%q is offered and would be refused or capped", value)
		}
		labelled[desc] = d
	}
	if got := labelled["the default"]; got != core.DefaultTTL {
		t.Errorf("the entry called the default is %s, want %s", got, core.DefaultTTL)
	}
	if got := labelled["the most a grant can last"]; got != core.MaxTTL {
		t.Errorf("the entry called the maximum is %s, want %s", got, core.MaxTTL)
	}
}

// A grant is stamped from the config file; the server asked to honour it is
// a process that may have started days earlier, and a process keeps the code
// it started with. When the two are different builds the grant can be listed
// healthy here and refused there under the words an ungranted call gets —
// which sends the operator back to issue the grant they already hold.
//
// Said at issue time for the reason the notes beside it are: the clock on a
// 15-minute grant is already running, and finding this out afterwards is
// most of the grant gone.
func TestAllowSaysWhenAnOpenServerIsOnAnotherBuild(t *testing.T) {
	setup(t) // its one open server recorded no version, so it is not this build
	session.SetSelf("v0.22.0")
	t.Cleanup(func() { session.SetSelf("") })

	body := run(t, allowH, map[string]any{"target": "kv.get"}).(view.Text).Body
	if !strings.Contains(body, "reconnect") {
		t.Errorf("issuing said nothing about the server that will refuse it: %q", body)
	}
}

// And says nothing when every open server is this build, because a note on
// the ordinary case is one people stop reading.
func TestAllowIsQuietWhenTheOpenServerIsThisBuild(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	if err := session.Start(session.Record{
		ID: session.NewID(), Agent: "test", Since: time.Now(), PID: os.Getpid(), Version: "v0.22.0",
	}); err != nil {
		t.Fatal(err)
	}
	session.SetSelf("v0.22.0")
	t.Cleanup(func() { session.SetSelf("") })

	body := run(t, allowH, map[string]any{"target": "kv.get"}).(view.Text).Body
	if strings.Contains(body, "reconnect") {
		t.Errorf("warned about a server on this very build: %q", body)
	}
}

// A ttl that is no duration is refused in the tool's own words, not Go's.
func TestABadTTLIsRefusedWithoutGoSentenceAndSaysWhatToWrite(t *testing.T) {
	for _, c := range []struct{ raw, hint string }{
		{"abc", "write it with a unit"},
		{"90", "write it with a unit"},
		{"2 hours", "write it with a unit"},
		{"dd", "write it with a unit"},
		{"1x", "30s, 15m, 2h, 1d"},
	} {
		_, _, _, _, verr := parseTTL(plugin.SurfaceCLI, c.raw, "cert.expiry")
		if verr == nil || verr.Code != "grant.badttl" || strings.Contains(verr.Message, "time:") ||
			!strings.Contains(verr.Hint, c.hint) {
			t.Errorf("%q: %+v, want grant.badttl with no Go sentence and a hint saying %q", c.raw, verr, c.hint)
		}
	}
}

// A day is written the way it is everywhere else: a lock takes `1d`, a profile's
// deadline takes it, and a grant does too. What a grant may last is its own bound,
// a day, and a longer ask is held to it with the ask kept for the receipt — the
// parser never said "there is no day unit" for the spelling people reach for first.
func TestADayIsAValidTTLAndTheCeilingStillHolds(t *testing.T) {
	for raw, want := range map[string]time.Duration{"1d": 24 * time.Hour, "0.5d": 12 * time.Hour} {
		ttl, asked, _, _, verr := parseTTL(plugin.SurfaceCLI, raw, "cert.expiry")
		if verr != nil || ttl != want || asked != want {
			t.Errorf("%q: ttl %v asked %v err %+v, want %v", raw, ttl, asked, verr, want)
		}
	}
	ttl, asked, _, _, verr := parseTTL(plugin.SurfaceCLI, "3d", "cert.expiry")
	if verr != nil || ttl != core.MaxTTL || asked != 72*time.Hour {
		t.Errorf("3d: ttl %v asked %v err %+v, want it held to %v with the ask kept", ttl, asked, verr, core.MaxTTL)
	}
}

// With no agent connected and no grant standing, the refusal to guess whom a
// grant is for says so truthfully, and names the agents the log has seen. It
// said "no agent has connected" to an operator whose agent had called an hour
// ago, and left them hunting for a name they had already used.
func TestTheRefusalToGuessTheAgentNamesThoseTheLogHasSeen(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	_, verr := resolveAgent(plugin.SurfaceCLI, "")
	if verr == nil || verr.Code != "grant.noagent" || strings.Contains(verr.Hint, "has seen") {
		t.Fatalf("on a machine that has seen no agent: %+v", verr)
	}

	for _, agent := range []string{"zed", "claude", "claude", ""} {
		if err := agentlog.Append(agentlog.Entry{Cap: "sys.cpu", Agent: agent, Outcome: agentlog.Ran, Auth: agentlog.Open}); err != nil {
			t.Fatal(err)
		}
	}
	_, verr = resolveAgent(plugin.SurfaceCLI, "")
	if verr == nil || verr.Code != "grant.noagent" {
		t.Fatalf("an agent that is not connected was guessed at: %+v", verr)
	}
	if !strings.Contains(verr.Hint, "the log has seen claude, zed") || strings.Contains(verr.Hint, "has connected") {
		t.Errorf("hint = %q, want it to name the agents the log has seen and not claim none connected", verr.Hint)
	}
	if got, verr := resolveAgent(plugin.SurfaceCLI, " claude "); verr != nil || got != "claude" {
		t.Errorf("a named agent = %q, %v", got, verr)
	}
}

// **A grant naming no agent is a question when the record has seen another.**
// claude was refused, and codex, named once on a grant and never connected,
// held the only grant: `grant allow kv.get prod/db/password` with no --agent
// issued the password to codex, one line after rta had said this machine knows
// claude. With another agent in the record the guess is a question naming both;
// with none, the one agent holding a grant is still the answer.
func TestAGrantNamingNoAgentIsAQuestionWhenTheRecordHasSeenAnother(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	now := time.Now()
	if verr := core.Issue(core.Grant{Target: "note.add", Agent: "codex", Issued: now, Expires: now.Add(time.Hour)}, true); verr != nil {
		t.Fatal(verr)
	}
	if got, verr := resolveAgent(plugin.SurfaceCLI, ""); verr != nil || got != "codex" {
		t.Fatalf("one agent holding a grant and none other seen = %q, %v, want codex", got, verr)
	}

	if err := agentlog.Append(agentlog.Entry{Cap: "kv.get", Agent: "claude", Outcome: agentlog.Refused}); err != nil {
		t.Fatal(err)
	}
	got, verr := resolveAgent(plugin.SurfaceCLI, "")
	if verr == nil || verr.Code != "grant.whichagent" || !strings.Contains(verr.Message, "claude, codex") {
		t.Errorf("with claude refused in the record = %q, %+v, want grant.whichagent naming claude and codex", got, verr)
	}
}
