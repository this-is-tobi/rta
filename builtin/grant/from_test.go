package grant

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/config"
	core "github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/guard"
	"github.com/this-is-tobi/rta/internal/lockdown"
	"github.com/this-is-tobi/rta/internal/pluginconf"
	profiles "github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/session"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// refusedCall writes e to the record as a call refused for want of a grant, and
// answers its number. What e says stands, and what it leaves out is claude's call of
// kv.get, with the stamp a server that goes by the configuration as it is would write.
func refusedCall(t *testing.T, e agentlog.Entry) int {
	t.Helper()
	if e.Cap == "" {
		e.Cap = "kv.get"
	}
	if e.Pin == "" {
		e.Pin = leadsNow(t, e)
	}
	return olderCall(t, e)
}

// leadsNow is the stamp of where the configuration leads the call e.
func leadsNow(t *testing.T, e agentlog.Entry) string {
	t.Helper()
	cfg, err := config.Load()
	if err != nil {
		t.Fatal(err)
	}
	r := registryView{callCatalog, builtIn, noneRefused}
	c := r.capability(e.Cap)
	// The whole of it, as a server has it, and not what c reads of it (sectionFor).
	resolved, _ := pluginconf.Resolve(cfg, r)
	says := resolved.For(core.Namespace(e.Cap))
	if e.Profile != "" {
		_, conn, _ := connectionNamed(e.Cap, e.Profile)
		return profiles.CallStamp(profiles.ConnStampFor(cfg, e.Profile, core.Namespace(e.Cap)), c, conn, says, e.Args)
	}
	stamp, _ := profiles.SectionStamp(c, says, e.Args)
	return stamp
}

// olderCall is refusedCall by an rta that writes no stamp.
func olderCall(t *testing.T, e agentlog.Entry) int {
	t.Helper()
	if e.Cap == "" {
		e.Cap = "kv.get"
	}
	if e.Agent == "" {
		e.Agent = "claude"
	}
	if e.Outcome == "" {
		e.Outcome, e.Auth = agentlog.Refused, agentlog.Blocked
		if e.Code == "" {
			e.Code = "core.grant.required"
		}
	}
	if err := agentlog.Append(e); err != nil {
		t.Fatal(err)
	}
	last, err := agentlog.Read(1)
	if err != nil || len(last) != 1 {
		t.Fatalf("the record holds %v, %v", last, err)
	}
	return int(last[0].Seq)
}

// unasked is the number given where nobody can be asked: in a script, with the answer on
// its way to a program, with standard error thrown away.
func unasked(seq int) plugin.Request {
	return plugin.NewRequest(map[string]any{"from": seq}, false, false).WithSurface(plugin.SurfaceCLI)
}

// cardOf is what a person is asked of call seq, who says no.
func cardOf(t *testing.T, seq int) string {
	t.Helper()
	card := ""
	if verr := refusedFrom(t, asked(map[string]any{"from": seq}, func(shown string) bool { card = shown; return false })); verr.Code != "core.confirm.required" {
		t.Fatalf("not asked about: %+v", *verr)
	}
	return card
}

func allowFrom(r plugin.Request) (view.View, error) {
	return runApprove(context.Background(), r, callCatalog, builtIn, noneRefused)
}

// refusedFrom is the refusal of a grant asked for with values, and a failure of the
// test when anything was issued.
func refusedFrom(t *testing.T, r plugin.Request) *view.Error {
	t.Helper()
	before := len(standing(t))
	v, err := allowFrom(r)
	var verr *view.Error
	if err == nil || !asError(err, &verr) {
		t.Fatalf("answered %v, %v, want a refusal", v, err)
	}
	if after := standing(t); len(after) != before {
		t.Errorf("refused with %s, and %d grants stand where %d did: %+v", verr.Code, len(after), before, after)
	}
	return verr
}

// authority is a grant without what says when and why it was issued.
func authority(g core.Grant) core.Grant {
	g.Issued, g.Expires, g.Note, g.From = time.Time{}, time.Time{}, "", ""
	return g
}

// The number stands for the grant a person would have typed for that call, and for
// nothing else: the two are the same row.
func TestAGrantFromACallIsTheOneAPersonWouldHaveTyped(t *testing.T) {
	for name, tc := range map[string]struct {
		call  agentlog.Entry
		typed map[string]any
	}{
		"a record": {agentlog.Entry{Records: []string{"prod/db"}},
			map[string]any{"target": "kv.get", "scope": "prod/db", "agent": "claude"}},
		"a connection": {agentlog.Entry{Cap: "db.query", Profile: "staging/analytics"},
			map[string]any{"target": "db.query", "profile": "staging/analytics", "agent": "claude"}},
		"a record on a connection": {agentlog.Entry{Cap: "vault.get", Profile: "staging", Records: []string{"token"}},
			map[string]any{"target": "vault.get", "scope": "token", "profile": "staging", "agent": "claude"}},
		"a capability that takes no record": {agentlog.Entry{Cap: "kv.env"},
			map[string]any{"target": "kv.env", "agent": "claude"}},
	} {
		t.Run(name, func(t *testing.T) {
			envSetup(t)
			seq := refusedCall(t, tc.call)
			if _, err := allowFrom(req(map[string]any{"from": seq})); err != nil {
				t.Fatal(err)
			}
			from := standing(t)
			if len(from) != 1 {
				t.Fatalf("issued %+v, want one grant", from)
			}
			if note := "for call " + strconv.Itoa(seq) + " of the agent record"; from[0].Note != note {
				t.Errorf("the grant's note is %q, want %q", from[0].Note, note)
			}
			t.Setenv("RTA_DATA_DIR", t.TempDir())
			if _, err := allowFrom(req(tc.typed)); err != nil {
				t.Fatal(err)
			}
			typed := standing(t)
			if len(typed) != 1 || authority(typed[0]).Named() != authority(from[0]).Named() ||
				typed[0].ProfilePin != from[0].ProfilePin || typed[0].Digest != from[0].Digest {
				t.Errorf("from the call: %+v\ntyped:         %+v", from[0], typed)
			}
			if lasts(from[0]) != core.DefaultTTL {
				t.Errorf("it lasts %s, want grant allow's own %s", lasts(from[0]), core.DefaultTTL)
			}
		})
	}
}

// Everything else grant allow takes is said beside the number, as beside a target.
func TestTheTermsAreStillThePersons(t *testing.T) {
	envSetup(t)
	seq := refusedCall(t, agentlog.Entry{Records: []string{"db"}})
	v, err := allowFrom(req(map[string]any{"from": seq, "ttl": "1h", "max-uses": 2, "rate": "1/1m", "note": "the migration"}))
	if err != nil {
		t.Fatal(err)
	}
	g := standing(t)[0]
	if lasts(g) != time.Hour || g.MaxUses != 2 || g.RateMax != 1 || g.RateWindow != "1m" || g.Note != "the migration" {
		t.Errorf("issued %+v", g)
	}
	receipt := v.(view.Text).Body
	for _, want := range []string{"claude may call kv.get on db for 1h", "or 2 uses", "no faster than 1 call per 1m",
		"asks again", "call " + strconv.Itoa(seq)} {
		if want == "asks again" {
			want = "has to ask again"
		}
		if !strings.Contains(receipt, want) {
			t.Errorf("the receipt does not say %q:\n%s", want, receipt)
		}
	}
	for _, bad := range []map[string]any{{"ttl": "soon"}, {"rate": "10"}, {"max-uses": -1}} {
		bad["from"] = refusedCall(t, agentlog.Entry{Records: []string{"other"}})
		if verr := refusedFrom(t, req(bad)); !strings.HasPrefix(verr.Code, "grant.bad") {
			t.Errorf("%v is refused with %s", bad, verr.Code)
		}
	}
}

// **The record was named by an agent.** Whatever it wrote is one record to the gate,
// and a grant on it covers that record and no other: a pattern is no pattern, a home is
// no home, white space at an end is part of the name.
func TestARecordFromACallIsMatchedAsItWasNamed(t *testing.T) {
	nbsp := "db" + string(rune(0xa0))
	for _, record := range []string{"prod/*", "*", "~", "~/db", "$HOME", "db ", " db", nbsp, "prod/../db", "a,b", "--yes", "kv.*"} {
		t.Run(record, func(t *testing.T) {
			envSetup(t)
			seq := refusedCall(t, agentlog.Entry{Records: []string{record}})
			if _, err := allowFrom(req(map[string]any{"from": seq})); err != nil {
				t.Fatal(err)
			}
			g := standing(t)[0]
			if g.Scope != record || g.Target != "kv.get" {
				t.Fatalf("issued on %q of %s, want %q", g.Scope, g.Target, record)
			}
			for _, other := range []string{"", "db", "prod/db", "prod", "a", "other", record + "/x"} {
				if other != record && core.Covering([]core.Grant{g}, "kv.get", other, core.Caller{Agent: "claude"}) != nil {
					t.Errorf("a grant on %q covers %q", record, other)
				}
			}
		})
	}
}

// What would reach past the call it was asked for is refused, with the command that
// says the width out loud.
func TestACallThatWouldGrantMoreThanItselfIsRefused(t *testing.T) {
	envSetup(t)
	for name, tc := range map[string]struct {
		call       agentlog.Entry
		code, hint string
	}{
		"a folder":                  {agentlog.Entry{Records: []string{"prod/"}}, "grant.answer.folder", "rta grant allow kv.get prod/ --agent claude --ttl 15m"},
		"a scheme":                  {agentlog.Entry{Records: []string{"https://"}}, "grant.answer.folder", "https://"},
		"one folder of two":         {agentlog.Entry{Cap: "kv.rename", Records: []string{"a", "prod/"}}, "grant.answer.folder", "rta grant allow kv.rename a "},
		"everything":                {agentlog.Entry{Records: []string{"/"}}, "grant.scope.root", ""},
		"white space":               {agentlog.Entry{Records: []string{"  "}}, "grant.scope.blank", ""},
		"an empty one of two":       {agentlog.Entry{Cap: "kv.rename", Records: []string{"a", ""}}, "grant.answer.empty", ""},
		"a plugin":                  {agentlog.Entry{Cap: "kv", Records: []string{"db"}}, "grant.answer.target", ""},
		"a plugin, as a pattern":    {agentlog.Entry{Cap: "kv.*", Records: []string{"db"}}, "grant.answer.target", ""},
		"a capability, padded":      {agentlog.Entry{Cap: "kv.get ", Records: []string{"db"}}, "grant.answer.target", ""},
		"a capability that left":    {agentlog.Entry{Cap: "gone.get", Records: []string{"db"}}, "grant.answer.target", ""},
		"an environment, padded":    {agentlog.Entry{Cap: "db.query", Profile: "staging "}, "grant.unknownprofile", ""},
		"a lookalike of an agent":   {agentlog.Entry{Records: []string{"db"}, Agent: "claude" + string(rune(0x2011)) + "x"}, "grant.agent.charset", ""},
		"an agent, padded":          {agentlog.Entry{Records: []string{"db"}, Agent: "claude "}, "grant.agent.charset", ""},
		"a connection of another":   {agentlog.Entry{Cap: "net.probe", Profile: "staging"}, "grant.profilemismatch", ""},
		"a connection nobody has":   {agentlog.Entry{Cap: "db.query", Profile: "prod"}, "grant.unknownprofile", ""},
		"what is never a tool":      {agentlog.Entry{Cap: "kv.dump", Records: []string{"db"}}, "grant.needless", ""},
		"what needs no grant":       {agentlog.Entry{Cap: "db.query"}, "grant.needless", ""},
		"a capability this refuses": {agentlog.Entry{Cap: "db.compact"}, "grant.answer.target", ""},
	} {
		t.Run(name, func(t *testing.T) {
			verr := refusedFrom(t, req(map[string]any{"from": refusedCall(t, tc.call)}))
			if verr.Code != tc.code || !strings.Contains(verr.Hint, tc.hint) || verr.Input != "from" {
				t.Errorf("refused with %s on %q, hint %q", verr.Code, verr.Input, verr.Hint)
			}
		})
	}
}

// A call that named no record lacked a grant on every one, and there is no narrower
// that lets it run. It is issued, and never on the number alone: the width is in the
// question, and where nobody can be asked it is refused for being unsaid.
func TestACallThatNamedNoRecordIsNotGrantedUnsaid(t *testing.T) {
	envSetup(t)
	for name, records := range map[string][]string{"none": nil, "an empty one": {""}} {
		seq := refusedCall(t, agentlog.Entry{Records: records})
		const wide = "the call named no key, so a grant for it is on every key kv.get reaches"
		verr := refusedFrom(t, unasked(seq))
		if verr.Code != "core.confirm.required" || !strings.Contains(verr.Message, wide) || !strings.Contains(verr.Hint, "--yes") || !strings.Contains(verr.Hint, "--dry-run") {
			t.Errorf("%s, with nobody to ask: %+v", name, *verr)
		}
		var card string
		refusedFrom(t, asked(map[string]any{"from": seq}, func(shown string) bool { card = shown; return false }))
		if !strings.Contains(card, "warning: "+wide) || !strings.Contains(card, "reveals the stored value itself") {
			t.Errorf("%s, the question reads:\n%s", name, card)
		}
	}
	// Of a capability that takes no record there is nothing to say.
	if card := cardOf(t, refusedCall(t, agentlog.Entry{Cap: "kv.env"})); strings.Contains(card, "warning") {
		t.Errorf("a capability that takes no record is warned of:\n%s", card)
	}
}

// **What a grant does not look at is the capability's to say and not the call's.** An
// http.post refused with no data was granted under a card that said nothing of any, and the
// next one had some: the agent decided whether the person read it.
//
// Fails with the note taken from what the call gave.
func TestWhatAGrantDoesNotLookAtIsSaid(t *testing.T) {
	post := plugin.Capability{ID: "http.post", Scope: "url", Inputs: []plugin.Field{
		{Name: "url", Type: plugin.String}, {Name: "ca-file", Type: plugin.String, Local: true}, {Name: "data", Type: plugin.String},
		{Name: "header", Type: plugin.StringSlice}, {Name: "timeout", Type: plugin.Int, Default: 30, Config: "timeout"},
		{Name: "bearer", Type: plugin.Secret}, {Name: "follow", Type: plugin.Bool, Default: true}, {Name: "query", Type: plugin.StringSlice},
	}}
	plain := map[string]any{"url": "https://a.test/", "timeout": 30, "follow": true}
	with := func(name string, value any) map[string]any {
		args := maps.Clone(plain)
		args[name] = value
		return args
	}
	rename := callCapability(t, "kv.rename")
	for name, tc := range map[string]struct {
		c            plugin.Capability
		args, fenced map[string]any
		want         string
	}{
		"a call that gave nothing else": {post, plain, nil, "note: a grant holds the url alone: data, header, timeout and 3 more may be anything"},
		"what it gave comes first":      {post, with("query", []any{"a"}), nil, "note: a grant holds the url alone: query, data, header and 3 more may be anything"},
		"a default it gave otherwise":   {post, with("timeout", 60), nil, "note: a grant holds the url alone: timeout, data, header and 3 more may be anything"},
		"nothing else to give":          {rename, nil, nil, ""},
		"a second record":               {withInput(rename, plugin.Field{Name: "force", Type: plugin.Bool}), nil, nil, "note: a grant holds the key and to alone: force may be anything"},
		"no record at all":              {callCapability(t, "db.vacuum"), nil, nil, "note: a grant holds nothing a call gives: dsn may be anything"},
		"held to a list":                {callCapability(t, "db.vacuum"), nil, map[string]any{"dsn": []any{"app"}}, ""},
	} {
		if got := unheldNote(tc.c, tc.args, tc.fenced); got != tc.want {
			t.Errorf("%s:\n%s\nwant\n%s", name, got, tc.want)
		}
	}

	envSetup(t)
	if card := cardOf(t, refusedCall(t, agentlog.Entry{Cap: "net.send", Records: []string{"10.0.0.7"},
		Args: map[string]any{"host": "10.0.0.7", "wait": 3}})); !strings.Contains(card, "\nnote: a grant holds the host alone: payload and wait may be anything\n") {
		t.Errorf("the question reads:\n%s", card)
	}
}

func withInput(c plugin.Capability, f plugin.Field) plugin.Capability {
	c.Inputs = append(slices.Clone(c.Inputs), f)
	return c
}

// **The length of what a call gives is the agent's to choose**, and what is too long for a
// line of the record is left out of it. What a grant does not look at is said all the
// same, or a payload of seventeen thousand bytes is the one nobody is told of.
func TestArgumentsTheRecordLeftOutAreStillSaid(t *testing.T) {
	envSetup(t)
	long := strings.Repeat("x", 17000)
	said := func(e agentlog.Entry) string {
		t.Helper()
		v, err := allowFrom(req(map[string]any{"from": refusedCall(t, e)}))
		if err != nil {
			t.Fatal(err)
		}
		return v.(view.Text).Body
	}
	const left = "note: a grant holds the host alone: payload and wait may be anything\nnote: what the call gave was too long for the record to keep"
	if body := said(agentlog.Entry{Cap: "net.send", Records: []string{"10.0.0.7"},
		Args: map[string]any{"host": "10.0.0.7", "payload": long, "wait": 3}}); !strings.Contains(body, left) {
		t.Errorf("the receipt reads:\n%s", body)
	}
	if body := said(agentlog.Entry{Cap: "db.vacuum", Args: map[string]any{"dsn": long}}); !strings.Contains(body,
		"note: a grant holds nothing a call gives: dsn may be anything\nnote: what the call gave was too long for the record to keep") {
		t.Errorf("of a capability that takes no record, the receipt reads:\n%s", body)
	}
	// A capability that takes nothing but its record gave nothing else.
	if body := said(agentlog.Entry{Records: []string{"db"}, Args: map[string]any{"key": long}}); strings.Contains(body, "too long") {
		t.Errorf("of a capability with no other input, the receipt reads:\n%s", body)
	}
}

// Each record of a call gets a grant, and a grant is on a record wherever a call names it:
// `kv.rename a b` answered is `kv.rename b a` let through.
func TestTheRecordsOfACallHoldInAnyPlace(t *testing.T) {
	envSetup(t)
	const placed = "note: a grant is on a record wherever a call names it, so the same records in another order, or one of them alone, are let through too"
	for name, tc := range map[string]struct {
		records []string
		only    string
		said    bool
	}{"two records": {[]string{"a", "b"}, "", true}, "one": {[]string{"c"}, "", false}, "one of two": {[]string{"d", "e"}, "d", false}} {
		v, err := allowFrom(req(map[string]any{"from": refusedCall(t, agentlog.Entry{Cap: "kv.rename", Records: tc.records}), "scope": tc.only}))
		if err != nil {
			t.Fatal(err)
		}
		if body := v.(view.Text).Body; strings.Contains(body, placed) != tc.said {
			t.Errorf("%s, the receipt reads:\n%s", name, body)
		}
	}
}

// `kv.rename a a` names one record in two places, and one grant is what it lacked.
func TestARecordNamedTwiceIsOneGrant(t *testing.T) {
	envSetup(t)
	seq := refusedCall(t, agentlog.Entry{Cap: "kv.rename", Records: []string{"a", "a"}})
	if card := cardOf(t, seq); strings.Count(card, "would let claude call") != 1 {
		t.Errorf("the lines shown are:\n%s", card)
	}
	if _, err := allowFrom(req(map[string]any{"from": seq})); err != nil {
		t.Fatal(err)
	}
	if stand := standing(t); len(stand) != 1 || stand[0].Scope != "a" {
		t.Errorf("what stands: %+v", stand)
	}
}

// A server open on another build may refuse what was just issued, whichever way the grant
// was named.
func TestAnOlderServerIsSaidOfANumberToo(t *testing.T) {
	envSetup(t)
	session.SetSelf("v0.22.0")
	t.Cleanup(func() { session.SetSelf("") })
	if err := session.Start(session.Record{ID: session.NewID(), Agent: "claude", Since: time.Now(), PID: 17188, Version: "v0.21.1"}); err != nil {
		t.Fatal(err)
	}
	for name, values := range map[string]map[string]any{
		"typed":         {"target": "kv.get", "scope": "a", "agent": "claude"},
		"by its call":   {"from": refusedCall(t, agentlog.Entry{Records: []string{"b"}})},
		"by a rename's": {"from": refusedCall(t, agentlog.Entry{Cap: "kv.rename", Records: []string{"b", "c"}})},
	} {
		v, err := allowFrom(req(values))
		if err != nil {
			t.Fatal(err)
		}
		if body := v.(view.Text).Body; strings.Count(body, "open on another build of rta") != 1 || !strings.Contains(body, "claude (pid 17188)") {
			t.Errorf("%s, the receipt reads:\n%s", name, body)
		}
	}
}

// Nothing a grant lets through is let through under a lock on its agent, and "claude may
// call" is what the receipt said.
func TestALockOnTheAgentIsSaidOfItsGrant(t *testing.T) {
	envSetup(t)
	lock := func(name string) {
		t.Helper()
		l, verr := lockdown.Build("agent", name, "", "", "terminal")
		if verr == nil {
			verr = lockdown.Add(l)
		}
		if verr != nil {
			t.Fatal(verr)
		}
	}
	seq := refusedCall(t, agentlog.Entry{Records: []string{"db"}})
	lock("codex")
	for _, step := range []struct{ lock, note string }{
		{"", ""},
		{"claude", "note: agent claude is locked, so this grant does nothing until `rta lock rm claude`"},
		{lockdown.Everyone, "note: agent claude and every agent are locked, so this grant does nothing until `rta lock rm claude` and `rta lock rm --all`"},
	} {
		if step.lock != "" {
			lock(step.lock)
		}
		for name, values := range map[string]map[string]any{"typed": {"target": "kv.get", "scope": "db", "agent": "claude"}, "by its call": {"from": seq}} {
			v, err := allowFrom(plugin.NewRequest(values, true, false).WithSurface(plugin.SurfaceCLI))
			if err != nil {
				t.Fatal(err)
			}
			if body := v.(view.Text).Body; strings.Contains(body, "locked") != (step.note != "") || !strings.Contains(body, step.note) {
				t.Errorf("%s, with %q locked, it reads:\n%s", name, step.lock, body)
			}
		}
	}
	if _, err := allowFrom(req(map[string]any{"from": seq})); err != nil {
		t.Fatal(err)
	}
	if verr := refusedFrom(t, req(map[string]any{"from": seq})); verr.Code != "grant.from.standing" || !strings.HasPrefix(verr.Hint, "agent claude and every agent are locked") {
		t.Errorf("a grant that stands is refused with %+v", *verr)
	}
}

// With neither a target nor a number, what is asked for is either.
func TestAGrantNamedByNothingSaysTheTwoWaysToNameIt(t *testing.T) {
	envSetup(t)
	for _, values := range []map[string]any{{}, {"server": "prod"}, {"target": " "}} {
		if verr := refusedFrom(t, req(values)); verr.Code != "core.input.missing" || !strings.Contains(verr.Hint, "--from") || verr.Input != "target" {
			t.Errorf("%v is refused with %+v", values, *verr)
		}
	}
}

// **A grant answers one refusal, the gate's own for want of one.** Every other call is
// refused with what became of it: a grant for it would stand, look live, and let
// nothing through that was asked for.
func TestOnlyACallAGrantWouldHaveAnsweredIsTaken(t *testing.T) {
	envSetup(t)
	blocked := func(code string) agentlog.Entry {
		return agentlog.Entry{Records: []string{"db"}, Code: code}
	}
	for name, tc := range map[string]struct {
		call       agentlog.Entry
		code, says string
	}{
		"it ran":          {agentlog.Entry{Records: []string{"db"}, Outcome: agentlog.Ran, Auth: agentlog.Standing}, "grant.from.ran", "ran, so no grant was missing"},
		"it failed":       {agentlog.Entry{Records: []string{"db"}, Outcome: agentlog.Failed, Auth: agentlog.Standing, Code: "kv.gone"}, "grant.from.ran", "failed on its own"},
		"it was declined": {agentlog.Entry{Records: []string{"db"}, Outcome: agentlog.Refused, Auth: agentlog.Denied, Code: "core.consent.declined"}, "grant.from.declined", "declined"},
		"an operator's":   {agentlog.Entry{Cap: "grant.allow", Outcome: agentlog.Refused, Auth: agentlog.Operator, Code: "core.grant.required"}, "grant.from.operator", "operator channel"},
		"its own refusal": {agentlog.Entry{Records: []string{"db"}, Outcome: agentlog.Refused, Auth: agentlog.Standing, Code: "core.grant.required"}, "grant.from.refused", "by the capability itself"},
		"a lock":          {blocked("core.lock.agent"), "grant.from.locked", "refused by a lock"},
		"a pace":          {blocked("core.grant.rate"), "grant.from.paced", "all it may for a while"},
		"a count of calls": {agentlog.Entry{Cap: "kv.get", Calls: 30, Outcome: agentlog.Refused, Auth: agentlog.Blocked, Code: "core.mcp.refusals"},
			"grant.from.several", "counts 30 refused calls"},
		"a malformed call":  {blocked("core.mcp.badargs"), "grant.from.malformed", "something it does not take"},
		"an unknown tool":   {blocked("core.mcp.unknown"), "grant.from.unknown", "a tool rta does not offer"},
		"a path outside":    {blocked("core.mcp.path.outside"), "grant.from.refused", "outside the folders"},
		"a missing profile": {blocked("core.profile.required"), "grant.from.refused", "needs a profile"},
		"a moved profile":   {blocked("core.profile.moved"), "grant.from.refused", "profile edited while it waited"},
		"no record of it":   {blocked("core.record.unwritable"), "grant.from.refused", "record unwritable"},
		"grants unreadable": {blocked("core.grant.unreadable"), "grant.from.refused", "grants unreadable"},
		"no reason":         {agentlog.Entry{Records: []string{"db"}, Outcome: agentlog.Refused, Auth: agentlog.Blocked}, "grant.from.refused", "does not say why"},
	} {
		t.Run(name, func(t *testing.T) {
			verr := refusedFrom(t, req(map[string]any{"from": refusedCall(t, tc.call)}))
			if verr.Code != tc.code || !strings.Contains(verr.Message, tc.says) || verr.Input != "from" || verr.Hint == "" {
				t.Errorf("refused with %+v", *verr)
			}
		})
	}
	// Nobody answered it, or the approval came to nothing: a grant would have let it
	// through, and nobody has said no to it.
	for _, code := range []string{"core.consent.expired", "core.consent.abandoned", "core.consent.spent", "core.consent.gone"} {
		if _, err := allowFrom(req(map[string]any{"from": refusedCall(t, agentlog.Entry{Records: []string{code}, Code: code})})); err != nil {
			t.Errorf("%s: %v", code, err)
		}
	}
	// A no is not taken back by a number: the way on is the grant typed whole.
	verr := refusedFrom(t, req(map[string]any{"from": refusedCall(t, agentlog.Entry{Records: []string{"db"}, Profile: "staging", Cap: "vault.get",
		Outcome: agentlog.Refused, Auth: agentlog.Denied, Code: "core.consent.declined"})}))
	if want := "rta grant allow vault.get db --profile staging --agent claude"; !strings.Contains(verr.Hint, want) {
		t.Errorf("the hint is %q, want the command %q", verr.Hint, want)
	}
}

// **The record is masked, and the mask is no name.** Granted, it is a row that reads
// like the grant that was wanted and covers no call.
func TestWhatTheRecordDoesNotHoldWholeIsNotGranted(t *testing.T) {
	envSetup(t)
	long := strings.Repeat("a", 60) + "…"
	for name, tc := range map[string]struct {
		call       agentlog.Entry
		code, hint string
	}{
		"a masked address":      {agentlog.Entry{Records: []string{"https://***@db.internal/x"}}, "grant.from.masked", "rta grant allow kv.get <record> --agent claude --ttl 15m"},
		"one masked of two":     {agentlog.Entry{Cap: "kv.rename", Records: []string{"a", "https://h/?token=***"}}, "grant.from.masked", "<record>"},
		"a masked value":        {agentlog.Entry{Records: []string{view.Mask}}, "grant.from.masked", "<record>"},
		"a cut capability":      {agentlog.Entry{Cap: "kv." + long, Records: []string{"db"}}, "grant.from.cut", "rta grant allow"},
		"a cut profile":         {agentlog.Entry{Cap: "db.query", Profile: long}, "grant.from.cut", "rta grant allow"},
		"a cut agent":           {agentlog.Entry{Records: []string{"db"}, Agent: long}, "grant.from.cut", "rta grant allow"},
		"more than a row holds": {agentlog.Entry{Records: []string{strings.Repeat("x", 1<<20)}}, "grant.from.cut", "<record>"},
	} {
		t.Run(name, func(t *testing.T) {
			verr := refusedFrom(t, req(map[string]any{"from": refusedCall(t, tc.call)}))
			if verr.Code != tc.code || !strings.Contains(verr.Hint, tc.hint) {
				t.Errorf("refused with %+v", *verr)
			}
		})
	}
	// Nor is the mask handed over as the record of a declined call.
	verr := refusedFrom(t, req(map[string]any{"from": refusedCall(t, agentlog.Entry{Records: []string{"https://***@h/"},
		Outcome: agentlog.Refused, Auth: agentlog.Denied, Code: "core.consent.declined"})}))
	if strings.Contains(verr.Hint, "***") || !strings.Contains(verr.Hint, "<record>") {
		t.Errorf("the hint is %q, want the record left to be named", verr.Hint)
	}
}

// A server launched with no name is one no grant can name.
func TestACallOfAnUnnamedServerIsRefused(t *testing.T) {
	envSetup(t)
	if err := agentlog.Append(agentlog.Entry{Cap: "kv.get", Records: []string{"db"}, Outcome: agentlog.Refused,
		Auth: agentlog.Blocked, Code: "core.grant.required"}); err != nil {
		t.Fatal(err)
	}
	verr := refusedFrom(t, req(map[string]any{"from": 1}))
	if verr.Code != "grant.from.unnamed" || !strings.Contains(verr.Hint, "rta mcp serve --as") {
		t.Errorf("refused with %+v", *verr)
	}
}

// **A record that does not verify is one something else has written to**, and what it
// says is not repeated as a command either: whoever wrote the line could have written
// it to be run.
func TestNoGrantComesOutOfARecordThatDoesNotVerify(t *testing.T) {
	envSetup(t)
	first := refusedCall(t, agentlog.Entry{Records: []string{"db"}})
	refusedCall(t, agentlog.Entry{Records: []string{"db"}})
	refusedCall(t, agentlog.Entry{Records: []string{"db"}})
	whole, err := os.ReadFile(agentlog.Path())
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.SplitAfter(string(whole), "\n")
	for name, body := range map[string]string{
		"an edited record": lines[0] + strings.Replace(lines[1], `"db"`, `"prod-root"`, 1) + lines[2],
		"one cut short":    lines[0] + lines[1],
		"one with a gap":   lines[0] + lines[2],
	} {
		t.Run(name, func(t *testing.T) {
			writeFile(t, agentlog.Path(), body)
			// The entry before the break as well as the edited one.
			for _, seq := range []int{first, 2} {
				if name == "one with a gap" && seq == 2 {
					continue
				}
				verr := refusedFrom(t, req(map[string]any{"from": seq}))
				if verr.Code != "grant.from.unverified" || !strings.Contains(verr.Message, "broken at entry") {
					t.Errorf("call %d is refused with %+v", seq, *verr)
				}
				if said := verr.Message + verr.Hint; strings.Contains(said, "prod-root") || strings.Contains(said, "kv.get") {
					t.Errorf("the refusal repeats what the record says: %s", said)
				}
			}
		})
	}
}

// A number that names nothing says so, and whose numbers they are: a server given
// another data directory counts from 1 as well.
func TestANumberThatNamesNoCallSaysWhy(t *testing.T) {
	envSetup(t)
	if verr := refusedFrom(t, req(map[string]any{"from": 7})); !strings.Contains(verr.Message, "no call has arrived") {
		t.Errorf("with no record: %+v", *verr)
	}
	refusedCall(t, agentlog.Entry{Records: []string{"db"}})
	verr := refusedFrom(t, req(map[string]any{"from": 7}))
	if verr.Code != "agent.log.unknown" || !strings.Contains(verr.Message, "the newest is 1") ||
		!strings.Contains(verr.Hint, agentlog.Path()) || verr.Input != "from" {
		t.Errorf("past the newest: %+v", *verr)
	}
}

// What was missing then may be granted by now, and one more grant changes nothing.
func TestACallThatIsGrantedByNowIssuesNothing(t *testing.T) {
	envSetup(t)
	seq := refusedCall(t, agentlog.Entry{Records: []string{"prod/db"}})
	if _, err := allowFrom(req(map[string]any{"target": "kv.get", "scope": "prod/", "agent": "claude", "ttl": "1h"})); err != nil {
		t.Fatal(err)
	}
	verr := refusedFrom(t, req(map[string]any{"from": seq}))
	if verr.Code != "grant.from.standing" || !strings.Contains(verr.Message, "claude may call kv.get on any record under prod/ already, until") ||
		!strings.Contains(verr.Hint, "rta grant renew kv.get prod/ --agent claude --exact") {
		t.Errorf("refused with %+v", *verr)
	}
}

// Only what the gate would count: a grant of another agent, on the connection as it was
// before an edit, or on the plugin's build before an upgrade covers nothing.
func TestAGrantThatCoversNothingIsNotStanding(t *testing.T) {
	configDir, _ := envSetup(t)
	grantIt := func(values map[string]any) {
		t.Helper()
		if _, err := allowFrom(req(values)); err != nil {
			t.Fatal(err)
		}
	}
	grantIt(map[string]any{"target": "vault.get", "scope": "token", "profile": "staging", "agent": "codex"})
	grantIt(map[string]any{"target": "vault.get", "scope": "token", "profile": "staging", "agent": "claude"})
	stale := standing(t)[1].ProfilePin
	writeFile(t, filepath.Join(configDir, "config.yaml"), strings.Replace(envConfig, "{dsn: store}", "{dsn: elsewhere}", 1))
	seq := refusedCall(t, agentlog.Entry{Cap: "vault.get", Profile: "staging", Records: []string{"token"}})
	grantIt(map[string]any{"from": seq})
	var pins []string
	for _, g := range standing(t) {
		if g.Agent == "claude" {
			pins = append(pins, g.ProfilePin)
		}
	}
	if len(pins) != 1 || pins[0] == stale {
		t.Errorf("claude's grants are on the connections %v, want the one the profile leads to now", pins)
	}

	// Another build answers for the plugin: the grant is on the one that is there now.
	upgraded := func(string) (string, bool) { return "sha256:new", true }
	if _, err := runApprove(context.Background(), req(map[string]any{"from": seq}), callCatalog, upgraded, noneRefused); err != nil {
		t.Fatalf("after an upgrade: %v", err)
	}
	if !slices.ContainsFunc(standing(t), func(g core.Grant) bool { return g.Agent == "claude" && g.Digest == "sha256:new" }) {
		t.Errorf("no grant is on the build that is there now: %+v", standing(t))
	}
}

// A grant for one of the two records a call named is half of what it lacked: the other
// half is issued, and the half that stands is said and left alone.
func TestOnlyTheRecordsStillLackingAreGranted(t *testing.T) {
	envSetup(t)
	if _, err := allowFrom(req(map[string]any{"target": "kv.rename", "scope": "a", "agent": "claude", "ttl": "1h"})); err != nil {
		t.Fatal(err)
	}
	seq := refusedCall(t, agentlog.Entry{Cap: "kv.rename", Records: []string{"a", "b"}})
	v, err := allowFrom(req(map[string]any{"from": seq}))
	if err != nil {
		t.Fatal(err)
	}
	body := v.(view.Text).Body
	if !strings.Contains(body, "note: claude may call kv.rename on a already, until") || !strings.Contains(body, "claude may call kv.rename on b for 15m") {
		t.Errorf("the receipt reads:\n%s", body)
	}
	for _, g := range standing(t) {
		if want := map[string]time.Duration{"a": time.Hour, "b": core.DefaultTTL}[g.Scope]; lasts(g) != want {
			t.Errorf("the grant on %q lasts %s, want %s", g.Scope, lasts(g), want)
		}
	}
	// Named by hand, one record of a call is granted alone.
	seq = refusedCall(t, agentlog.Entry{Cap: "kv.rename", Records: []string{"c", "d"}})
	if _, err := allowFrom(req(map[string]any{"from": seq, "scope": "d"})); err != nil {
		t.Fatal(err)
	}
	for _, g := range standing(t) {
		if g.Scope == "c" {
			t.Error("the record left out was granted with the one named")
		}
	}
}

// **A grant is counted as the gate counts it.** One use covers the first of two records a
// call names, and "nothing to issue, the agent has only to call again" sent it into the
// refusal it came from.
func TestAGrantWithTooFewUsesDoesNotCoverTheCall(t *testing.T) {
	envSetup(t)
	grantIt := func(values map[string]any) string {
		t.Helper()
		v, err := allowFrom(req(values))
		if err != nil {
			t.Fatal(err)
		}
		return v.(view.Text).Body
	}
	gate := func(from, to string) *view.Error {
		_, verr := core.Reserve(callCapability(t, "kv.rename"), map[string]any{"key": from, "to": to}, core.Caller{Agent: "claude"})
		return verr
	}
	grantIt(map[string]any{"target": "kv.rename", "scope": "prod/", "agent": "claude", "max-uses": 1})
	grantIt(map[string]any{"target": "kv.rename", "scope": "b", "agent": "claude", "max-uses": 1})
	both := agentlog.Entry{Cap: "kv.rename", Records: []string{"prod/a", "prod/b"}, Args: map[string]any{"key": "prod/a", "to": "prod/b"}}
	// Both ends of a rename under one folder are one use of the grant on it.
	if verr := refusedFrom(t, req(map[string]any{"from": refusedCall(t, both)})); verr.Code != "grant.from.standing" ||
		!strings.Contains(verr.Message, "for 1 more use") {
		t.Errorf("a rename its folder's grant has the use for is refused with %+v", *verr)
	}

	// Read as one list, the same two records are two.
	listed := agentlog.Entry{Cap: "kv.each", Records: []string{"prod/a", "prod/b"}, Args: map[string]any{"key": []any{"prod/a", "prod/b"}}}
	grantIt(map[string]any{"target": "kv.each", "scope": "prod/", "agent": "claude", "max-uses": 1})
	body := grantIt(map[string]any{"from": refusedCall(t, listed)})
	if !strings.Contains(body, "claude may call kv.each on prod/b for 15m") || strings.Contains(body, "kv.each on prod/a for") ||
		!strings.Contains(body, "note: claude may call kv.each on any record under prod/ already, until") || !strings.Contains(body, "for 1 more use") {
		t.Errorf("the receipt reads:\n%s", body)
	}
	if _, verr := core.Reserve(callCapability(t, "kv.each"), map[string]any{"key": []any{"prod/a", "prod/b"}}, core.Caller{Agent: "claude"}); verr != nil {
		t.Errorf("the call asked again is refused: %+v", *verr)
	}
	if verr := gate("prod/a", "prod/b"); verr != nil {
		t.Errorf("the rename asked again is refused: %+v", *verr)
	}
}

// A pace is waited out and not granted past: the grant covers the call, and says when.
func TestAGrantThatIsPacedOutStillCoversTheCall(t *testing.T) {
	envSetup(t)
	if _, err := allowFrom(req(map[string]any{"target": "kv.get", "scope": "db", "agent": "claude", "rate": "1/1h"})); err != nil {
		t.Fatal(err)
	}
	if _, verr := core.Reserve(callCapability(t, "kv.get"), map[string]any{"key": "db"}, core.Caller{Agent: "claude"}); verr != nil {
		t.Fatal(verr)
	}
	verr := refusedFrom(t, req(map[string]any{"from": refusedCall(t, agentlog.Entry{Records: []string{"db"}})}))
	if verr.Code != "grant.from.standing" || !strings.Contains(verr.Message, "no faster than 1 call per 1h") ||
		!strings.Contains(verr.Hint, "it has let through all it may for now, and the next in 59m") {
		t.Errorf("refused with %+v", *verr)
	}
}

// One record of a call granted alone does not answer the call, and the agent that has "to
// ask again" is refused again.
func TestTheRecordsLeftOutOfAGrantAreSaid(t *testing.T) {
	envSetup(t)
	receipt := func(records ...string) string {
		t.Helper()
		v, err := allowFrom(req(map[string]any{"from": refusedCall(t, agentlog.Entry{Cap: "kv.rename", Records: records}), "scope": records[0]}))
		if err != nil {
			t.Fatal(err)
		}
		return v.(view.Text).Body
	}
	if body := receipt("a", "b"); !strings.Contains(body, "note: the call also named b, which no grant covers, so the same call is refused until one does") {
		t.Errorf("the receipt reads:\n%s", body)
	}
	if body := receipt("c", "b", "a", "e", "f", "g", "h"); !strings.Contains(body, "the call also named b, e, f and 2 more, which no grant covers") {
		t.Errorf("of many, the receipt reads:\n%s", body)
	}
}

// Beside the number, the inputs that name a grant say the same as the call or are
// refused: read as the wider or the narrower of the two, one of them would be a grant
// nobody named.
func TestWhatIsNamedBesideTheNumberHasToAgree(t *testing.T) {
	envSetup(t)
	seq := refusedCall(t, agentlog.Entry{Cap: "vault.get", Profile: "staging", Records: []string{"token"}})
	for input, given := range map[string][2]string{"target": {"<target>", "vault.list"}, "scope": {"<scope>", "other"},
		"profile": {"--profile", "prod"}, "agent": {"--agent", "codex"}} {
		verr := refusedFrom(t, req(map[string]any{"from": seq, input: given[1]}).WithSurface(plugin.SurfaceCLI))
		if verr.Code != "grant.from.differs" || verr.Input != input || !strings.HasPrefix(verr.Message, given[0]+" is "+given[1]) {
			t.Errorf("%s=%s is refused with %+v", input, given, *verr)
		}
	}
	// The same command is refused in the same words however often it is run.
	for range 20 {
		verr := refusedFrom(t, req(map[string]any{"from": seq, "agent": "codex", "profile": "prod", "target": "vault.list"}))
		if verr.Input != "target" {
			t.Fatalf("three that differ are refused for %s first", verr.Input)
		}
	}
	if _, err := allowFrom(req(map[string]any{"from": seq, "target": "vault.get", "scope": "token", "profile": "staging", "agent": "claude"})); err != nil {
		t.Errorf("naming what the call named: %v", err)
	}
}

// The numbers of a server are in its own record, and this one's name nothing there.
func TestANumberIsNotTakenToAnotherServer(t *testing.T) {
	envSetup(t)
	seq := refusedCall(t, agentlog.Entry{Records: []string{"db"}})
	verr := refusedFrom(t, req(map[string]any{"from": seq, "server": "prod"}))
	if verr.Code != "grant.from.server" || !strings.Contains(verr.Hint, "--server prod") || verr.Input != "from" {
		t.Errorf("refused with %+v", *verr)
	}
}

// **At a terminal the person sees what the number stands for before it is a grant**:
// they typed a number, and the names behind it are the agent's.
func TestANumberIsAskedAboutWithWhatItStandsFor(t *testing.T) {
	envSetup(t)
	seq := refusedCall(t, agentlog.Entry{Cap: "vault.get", Profile: "staging", Records: []string{"token"}, Credential: "ci",
		Args: map[string]any{"key": "token", "dsn": "store"}})
	var card string
	stood := -1
	r := asked(map[string]any{"from": seq, "ttl": "1h"}, func(shown string) bool {
		card, stood = shown, len(standing(t))
		return true
	})
	if _, err := allowFrom(r); err != nil {
		t.Fatal(err)
	}
	if stood != 0 {
		t.Errorf("%d grants stood while the question was open", stood)
	}
	for _, want := range []string{"would let claude call vault.get on token via profile staging for 1h",
		"asked by call " + strconv.Itoa(seq), "refused: no grant", "staging is dsn=store", "the credential ci",
		"a grant holds the key alone: dsn may be anything"} {
		if !strings.Contains(card, want) {
			t.Errorf("the question does not say %q:\n%s", want, card)
		}
	}
	if len(standing(t)) != 1 {
		t.Errorf("a yes left %+v", standing(t))
	}

	if !strings.HasSuffix(card, "\n\nIssue this grant to claude?") {
		t.Errorf("the question does not end in what a yes does:\n%s", card)
	}
	three := refusedCall(t, agentlog.Entry{Cap: "kv.each", Records: []string{"a", "b", "c"}})
	refusedFrom(t, asked(map[string]any{"from": three}, func(shown string) bool { card = shown; return false }))
	if !strings.HasSuffix(card, "\n\nIssue these 3 grants to claude?") {
		t.Errorf("of three grants the question ends in:\n%s", card)
	}

	again := refusedCall(t, agentlog.Entry{Records: []string{"db"}})
	verr := refusedFrom(t, asked(map[string]any{"from": again}, func(string) bool { return false }))
	if verr.Code != "core.confirm.required" || !strings.Contains(verr.Hint, "rta agent log "+strconv.Itoa(again)) {
		t.Errorf("a no is refused with %+v", *verr)
	}
	// A dry run is the same card, without the question and without the grant.
	v, err := allowFrom(plugin.NewRequest(map[string]any{"from": again}, true, false).WithSurface(plugin.SurfaceCLI).
		WithConfirmer(func(string) bool { t.Error("a dry run asked"); return true }))
	if err != nil {
		t.Fatal(err)
	}
	if body := v.(view.Text).Body; !strings.Contains(body, "would let claude call kv.get on db for 15m") || !strings.Contains(body, "asked by call") {
		t.Errorf("a dry run reads:\n%s", body)
	}
	if len(standing(t)) != 1 {
		t.Errorf("a dry run issued: %+v", standing(t))
	}
}

// **What does not fit the screen is not asked about.** The records are the agent's, as many
// and as long as it likes, and the lines they push off the top are the ones a yes would be
// a yes to.
func TestACardTooTallForTheTerminalIsNotAskedAbout(t *testing.T) {
	envSetup(t)
	seq := refusedCall(t, agentlog.Entry{Cap: "kv.each", Records: []string{"a", "b"}})
	var measured string
	tall := asked(map[string]any{"from": seq}, func(string) bool { t.Error("asked about what does not fit"); return true }).
		WithConfirmRoom(func(card string) bool { measured = card; return false })
	verr := refusedFrom(t, tall)
	if verr.Code != "grant.from.long" || verr.Input != "from" || !strings.Contains(verr.Hint, "--dry-run") || !strings.Contains(verr.Hint, "--yes") {
		t.Errorf("refused with %+v", *verr)
	}
	for _, want := range []string{"kv.each on a", "kv.each on b", "Issue these 2 grants to claude?"} {
		if !strings.Contains(measured, want) {
			t.Errorf("what was measured leaves out %q:\n%s", want, measured)
		}
	}
	// What the hint offers are ways on.
	card := plugin.NewRequest(map[string]any{"from": seq}, true, false).WithSurface(plugin.SurfaceCLI).
		WithConfirmer(func(string) bool { return false }).WithConfirmRoom(func(string) bool { return false })
	if _, err := allowFrom(card); err != nil {
		t.Errorf("--dry-run: %v", err)
	}
	if _, err := allowFrom(req(map[string]any{"from": seq}).WithConfirmRoom(func(string) bool { return false })); err != nil {
		t.Errorf("--yes: %v", err)
	}
}

// **Nothing is issued from a number unread.** The number is the person's and what it stands
// for is the agent's, so where nobody is shown it nothing stands: in a script, with the
// answer on its way to a program, or with standard error thrown away, a call with nothing to
// warn of was granted all the same.
//
// Fails with a grant issued wherever there is no question to ask.
func TestNothingIsIssuedFromANumberNobodyWasShown(t *testing.T) {
	envSetup(t)
	seq := refusedCall(t, agentlog.Entry{Records: []string{"db"}})
	verr := refusedFrom(t, unasked(seq))
	if verr.Code != "core.confirm.required" || verr.Input != "from" || !strings.Contains(verr.Hint, "--dry-run") || !strings.Contains(verr.Hint, "--yes") {
		t.Errorf("refused with %+v", *verr)
	}
	// Nor one too long to ask about where somebody could be.
	long := refusedCall(t, agentlog.Entry{Cap: "kv.each", Records: strings.Split(strings.Repeat("a ", 60)+"b", " ")})
	if verr := refusedFrom(t, unasked(long)); verr.Code != "core.confirm.required" {
		t.Errorf("a long one is refused with %+v", *verr)
	}
	if _, err := allowFrom(req(map[string]any{"from": seq})); err != nil {
		t.Errorf("with --yes: %v", err)
	}
}

// **The record keeps the name of a profile, and a name can be pointed elsewhere.** The
// person is told when it was, by the stamp the server wrote and not by the dates of files,
// with where it leads now. The brief list is of edits no date shows: a file renamed into
// place keeps its own.
//
// Fails with a stamp that is not compared, and with one that is missing taken for the same.
func TestAConnectionThatMovedIsSaid(t *testing.T) {
	call := agentlog.Entry{Cap: "vault.get", Profile: "staging", Records: []string{"token"}, At: time.Now().Add(-time.Hour)}
	warned := func(t *testing.T, seq int, want string) {
		t.Helper()
		if card := cardOf(t, seq); !strings.Contains(card, "\nwarning: "+want+"\n") {
			t.Errorf("the question does not say %q:\n%s", want, card)
		}
		if verr := refusedFrom(t, unasked(seq)); verr.Code != "core.confirm.required" || !strings.Contains(verr.Message, want) {
			t.Errorf("with nobody to ask: %+v", *verr)
		}
		v, err := allowFrom(req(map[string]any{"from": seq}))
		if err != nil {
			t.Fatal(err)
		}
		if body := v.(view.Text).Body; !strings.Contains(body, "\nwarning: "+want+"\n") {
			t.Errorf("the receipt reads:\n%s", body)
		}
	}
	const elsewhere = "staging leads somewhere else than when the call was made: staging is dsn=other now"
	t.Run("another file put in its place, with the dates it had", func(t *testing.T) {
		configDir, _ := envSetup(t)
		seq := refusedCall(t, call)
		path := filepath.Join(configDir, "config.yaml")
		old := time.Now().Add(-48 * time.Hour)
		writeFile(t, path+".kept", strings.Replace(envConfig, "{dsn: store}", "{dsn: other}", 1))
		if err := os.Chtimes(path+".kept", old, old); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(path+".kept", path); err != nil {
			t.Fatal(err)
		}
		warned(t, seq, elsewhere)
	})
	t.Run("a drop-in taken out", func(t *testing.T) {
		configDir, _ := envSetup(t)
		dropIns := filepath.Join(configDir, "config.d")
		if err := os.Mkdir(dropIns, 0o700); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(configDir, "config.yaml"), "dashboard: {}\n")
		writeFile(t, filepath.Join(dropIns, "10-work.yaml"), envConfig)
		seq := refusedCall(t, call)
		if err := os.Rename(dropIns, dropIns+".off"); err != nil {
			t.Fatal(err)
		}
		writeFile(t, filepath.Join(configDir, "config.yaml"), strings.Replace(envConfig, "{dsn: store}", "{dsn: other}", 1))
		warned(t, seq, elsewhere)
	})
	t.Run("a row of an rta that wrote no stamp", func(t *testing.T) {
		envSetup(t)
		warned(t, olderCall(t, call), "the record does not hold where staging led when the call was made: staging is dsn=store now")
	})
	t.Run("written since, and saying what it said", func(t *testing.T) {
		configDir, _ := envSetup(t)
		seq := refusedCall(t, call)
		writeFile(t, filepath.Join(configDir, "config.yaml"), envConfig+"  prod:\n    plugins:\n      db:\n        set: {dsn: prod}\n")
		if card := cardOf(t, seq); strings.Contains(card, "warning") || !strings.Contains(card, "\nstaging is dsn=store\n") {
			t.Errorf("the question reads:\n%s", card)
		}
	})
	t.Run("a call that names no profile", func(t *testing.T) {
		envSetup(t)
		if card := cardOf(t, olderCall(t, agentlog.Entry{Records: []string{"db"}})); strings.Contains(card, "warning") {
			t.Errorf("a connection the call did not use is warned of:\n%s", card)
		}
	})
}

// **A yes is to what was shown, and a question is open for as long as the person takes.**
// What stands behind it is read again before anything is issued: the profile may have been
// edited in another terminal, the grant that covered half of the call may be gone, and a
// lock may have come down on the agent.
//
// Fails with the grants issued on the reading the question was made of.
func TestWhatChangesUnderTheQuestionIssuesNothing(t *testing.T) {
	configDir, repo := envSetup(t)
	stagingCall := agentlog.Entry{Cap: "vault.get", Profile: "staging", Records: []string{"token"}}
	path := filepath.Join(configDir, "config.yaml")
	for name, tc := range map[string]struct {
		call   agentlog.Entry
		before func()
		under  func()
	}{
		"the profile is edited": {stagingCall, func() {}, func() {
			writeFile(t, path, strings.Replace(envConfig, "{dsn: store}", "{dsn: elsewhere}", 1))
		}},
		"the section beside it is": {stagingCall, func() {}, func() {
			writeFile(t, path, envConfig+"plugins:\n  vault: {dsn: other}\n")
		}},
		"the grant on the other record ends": {agentlog.Entry{Cap: "kv.rename", Records: []string{"a", "b"}}, func() {
			if _, err := allowFrom(req(map[string]any{"target": "kv.rename", "scope": "a", "agent": "claude"})); err != nil {
				t.Fatal(err)
			}
		}, func() {
			if _, err := runRevoke(context.Background(), req(map[string]any{"target": "kv.rename", "scope": "a", "agent": "claude"}), callCatalog); err != nil {
				t.Fatal(err)
			}
		}},
		"or is renewed": {agentlog.Entry{Cap: "kv.rename", Records: []string{"c", "d"}}, func() {
			if _, err := allowFrom(req(map[string]any{"target": "kv.rename", "scope": "c", "agent": "claude"})); err != nil {
				t.Fatal(err)
			}
		}, func() {
			if _, err := allowFrom(req(map[string]any{"target": "kv.rename", "scope": "c", "agent": "claude", "ttl": "2h"})); err != nil {
				t.Fatal(err)
			}
		}},
		"the team caps the time": {agentlog.Entry{Records: []string{"db"}}, func() {}, func() {
			teamPolicy(t, repo, "max-ttl: 5m\n")
		}},
		"or caps it further": {agentlog.Entry{Records: []string{"db"}}, func() { teamPolicy(t, repo, "max-ttl: 10m\n") }, func() {
			teamPolicy(t, repo, "max-ttl: 5m\n")
		}},
		"the agent is locked": {agentlog.Entry{Records: []string{"db"}}, func() {}, func() {
			if verr := lockdown.Add(lockdown.Lock{Kind: lockdown.KindAgent, Name: "claude"}); verr != nil {
				t.Fatal(verr)
			}
		}},
	} {
		t.Run(name, func(t *testing.T) {
			writeFile(t, path, envConfig)
			teamPolicy(t, repo, "{}\n")
			tc.before()
			seq, stood := refusedCall(t, tc.call), len(standing(t))
			_, err := allowFrom(asked(map[string]any{"from": seq}, func(string) bool { tc.under(); return true }))
			var verr *view.Error
			if !asError(err, &verr) || verr.Code != "grant.from.changed" {
				t.Errorf("answered %v, want grant.from.changed", err)
			}
			if after := len(standing(t)); after > stood {
				t.Errorf("%d grants stand where %d did", after, stood)
			}
		})
	}
}

// Where a profile leads is said without what opens it.
func TestTheConnectionIsSaidWithoutItsSecrets(t *testing.T) {
	configDir, _ := envSetup(t)
	secretive := func() []plugin.Capability {
		return []plugin.Capability{{ID: "db.query", Safety: plugin.Write, Inputs: []plugin.Field{
			{Name: "dsn", Type: plugin.String, Config: "dsn"},
			{Name: "password", Type: plugin.Secret, Config: "pass"},
			{Name: "host", Type: plugin.String, Config: "host"}}}}
	}
	hidden := "hunter" + strconv.Itoa(2)
	writeFile(t, filepath.Join(configDir, "config.yaml"), "profiles:\n  staging:\n    plugins:\n      db:\n        kube: ctx/ns/svc/db:5432\n"+
		"        set: {dsn: \"postgres://app:"+hidden+"@db/app\", pass: "+hidden+", host: db.internal}\n")
	seq := refusedCall(t, agentlog.Entry{Cap: "db.query", Profile: "staging"})
	v, err := runApprove(context.Background(), req(map[string]any{"from": seq}), secretive, builtIn, noneRefused)
	if err != nil {
		t.Fatal(err)
	}
	body := v.(view.Text).Body
	if strings.Contains(body, hidden) {
		t.Errorf("the receipt holds the credential:\n%s", body)
	}
	for _, want := range []string{"kube:ctx/ns/svc/db:5432", "host=db.internal", "pass=***", "@db/app"} {
		if !strings.Contains(body, want) {
			t.Errorf("the receipt does not say %q:\n%s", want, body)
		}
	}
}

// So are the forward it goes through and the place its secrets are taken from, which are one
// word each and may hold a credential like any address.
func TestTheForwardOfAConnectionIsSaidWithoutItsSecrets(t *testing.T) {
	r := registryView{callCatalog, builtIn, noneRefused}
	hidden := "hunter" + strconv.Itoa(2)
	for want, conn := range map[string]config.Connection{
		"kube:https://***@h/ns/svc:80":             {Kube: "https://app:" + hidden + "@h/ns/svc:80"},
		"ssh:***@bastion":                          {SSH: "app:" + hidden + "@bastion"},
		"secrets-from=https://***@secrets.example": {SecretsFrom: "https://app:" + hidden + "@secrets.example"},
	} {
		if said := r.connectionWords("db", "db", conn); !strings.Contains(said, want) || strings.Contains(said, hidden) {
			t.Errorf("a connection is said as %q, want %q in it", said, want)
		}
	}
}

// How the time is told is not what was shown: a grant that ends in two minutes is read to the
// second where it was read to the minute, and it is the same grant.
func TestTheTimeToldAnotherWayIsNoChange(t *testing.T) {
	envSetup(t)
	if _, err := allowFrom(req(map[string]any{"target": "kv.rename", "scope": "a", "agent": "claude"})); err != nil {
		t.Fatal(err)
	}
	m, verr := Missing(plugin.SurfaceTUI, callCatalog, builtIn, noneRefused,
		int64(refusedCall(t, agentlog.Entry{Cap: "kv.rename", Records: []string{"a", "b"}})), "")
	if verr != nil || len(m.standing) != 1 {
		t.Fatalf("the grant that stands is not said: %+v, %v", m, verr)
	}
	was := m.Shown()
	m.standing = []string{"note: claude may call kv.rename on a already, until 06:20:32"}
	if m.Shown() != was {
		t.Error("the same grant, told to the second, is another")
	}
}

// What a screen showed is what is issued, or nothing is: the run is handed what was
// shown, and compares it with what it reads.
func TestWhatWasShownIsWhatIsIssued(t *testing.T) {
	configDir, repo := envSetup(t)
	seq := refusedCall(t, agentlog.Entry{Cap: "vault.get", Profile: "staging", Records: []string{"token"}, At: time.Now().Add(-time.Hour)})
	m, verr := Missing(plugin.SurfaceTUI, callCatalog, builtIn, noneRefused, int64(seq), "")
	if verr != nil {
		t.Fatal(verr)
	}
	fromForm := func(seq int, shown string) plugin.Request {
		return plugin.NewRequest(map[string]any{"from": seq, ShownInput: shown}, false, false).WithSurface(plugin.SurfaceTUI)
	}
	config := filepath.Join(configDir, "config.yaml")
	writeFile(t, config, strings.Replace(envConfig, "{dsn: store}", "{dsn: elsewhere}", 1))
	if verr := refusedFrom(t, fromForm(seq, m.Shown())); verr.Code != "grant.from.changed" {
		t.Errorf("a connection edited under the form is refused with %+v", *verr)
	}
	writeFile(t, config, envConfig)
	if _, err := runApprove(context.Background(), fromForm(seq, m.Shown()), callCatalog,
		func(string) (string, bool) { return "sha256:other", true }, noneRefused); err == nil {
		t.Error("another build of the plugin was granted than the one that was shown")
	}
	teamPolicy(t, repo, "max-ttl: 5m\n")
	if verr := refusedFrom(t, fromForm(seq, m.Shown())); verr.Code != "grant.from.changed" {
		t.Errorf("a grant for less time than the form was filled for is refused with %+v", *verr)
	}
	teamPolicy(t, repo, "{}\n")
	// Shown of one call, and the number of another sent: nothing was shown of that one.
	other := refusedCall(t, agentlog.Entry{Records: []string{"db"}})
	if verr := refusedFrom(t, fromForm(other, m.Shown())); verr.Code != "grant.from.unseen" {
		t.Errorf("another call's number is refused with %+v", *verr)
	}
	if verr := refusedFrom(t, fromForm(other, "")); verr.Code != "grant.from.unseen" {
		t.Errorf("a number a form was given by hand is refused with %+v", *verr)
	}
	if _, err := allowFrom(fromForm(seq, m.Shown())); err != nil {
		t.Errorf("what was shown, unchanged: %v", err)
	}
}

// The team's ceiling is asked before anything else is, and caps the window as it caps a
// typed grant's.
func TestTheCeilingHoldsForANumber(t *testing.T) {
	_, repo := envSetup(t)
	teamPolicy(t, repo, "never: [vault.get]\nmax-ttl: 5m\n")
	seq := refusedCall(t, agentlog.Entry{Cap: "vault.get", Profile: "staging", Records: []string{"token"}})
	verr := refusedFrom(t, asked(map[string]any{"from": seq}, func(string) bool { t.Error("asked about what the policy forbids"); return true }))
	if verr.Code != "grant.policy.refused" {
		t.Errorf("refused with %+v", *verr)
	}
	v, err := allowFrom(req(map[string]any{"from": refusedCall(t, agentlog.Entry{Records: []string{"db"}}), "ttl": "1h"}))
	if err != nil {
		t.Fatal(err)
	}
	if body := v.(view.Text).Body; !strings.Contains(body, "for 5m (until") || !strings.Contains(body, "capped at 5m by your team's policy") {
		t.Errorf("the receipt reads:\n%s", body)
	}
	// A form was filled before anybody could say so, and its bar is all that does.
	other := refusedCall(t, agentlog.Entry{Records: []string{"wifi"}})
	m, verr := Missing(plugin.SurfaceTUI, callCatalog, builtIn, noneRefused, int64(other), "")
	if verr != nil {
		t.Fatal(verr)
	}
	v, err = allowFrom(plugin.NewRequest(map[string]any{"from": other, ShownInput: m.Shown(), "ttl": "1h"}, false, false).WithSurface(plugin.SurfaceTUI))
	if err != nil {
		t.Fatal(err)
	}
	if body := v.(view.Text).Body; !strings.Contains(body, "for 5m (until") || !strings.Contains(body, "capped from the 1h you asked for") {
		t.Errorf("the bar reads: %s", body)
	}
}

// The guard asks for its passphrase after the question, and what it signs is what was
// asked about.
func TestTheGuardIsAskedAfterThePerson(t *testing.T) {
	envSetup(t)
	guardOn(t, "correct horse")
	seq := refusedCall(t, agentlog.Entry{Cap: "kv.rename", Records: []string{"a", "b"}})
	verr := refusedFrom(t, asked(map[string]any{"from": seq}, func(string) bool { return false }))
	if verr.Code != "core.confirm.required" {
		t.Errorf("a no is refused with %+v", *verr)
	}
	if verr := refusedFrom(t, req(map[string]any{"from": seq})); !strings.HasPrefix(verr.Code, "core.guard.") {
		t.Errorf("without the passphrase it is refused with %+v", *verr)
	}
	typed := asked(map[string]any{"from": seq, "passphrase": "correct horse"}, func(string) bool {
		t.Error("asked about a grant that is refused whatever the answer")
		return true
	})
	if verr := refusedFrom(t, typed); verr.Code != "core.guard.passphrase.argv" {
		t.Errorf("the passphrase on the command line is refused with %+v", *verr)
	}
	m, missing := Missing(plugin.SurfaceTUI, callCatalog, builtIn, noneRefused, int64(seq), "")
	if missing != nil {
		t.Fatal(missing)
	}
	if _, err := allowFrom(plugin.NewRequest(map[string]any{"from": seq, ShownInput: m.Shown(), "passphrase": "correct horse"}, false, false).
		WithSurface(plugin.SurfaceTUI)); err != nil {
		t.Fatal(err)
	}
	if gs := standing(t); len(gs) != 2 || !guard.Enabled() {
		t.Errorf("signed and standing: %+v", gs)
	}
}

// The refusals a grant would answer now, the newest first, each with what it asked and
// when.
func TestTheNumbersOfferedAreTheOnesAGrantAnswers(t *testing.T) {
	envSetup(t)
	ago := func(d time.Duration) time.Time { return time.Now().Add(-d) }
	first := refusedCall(t, agentlog.Entry{Records: []string{"db"}, At: ago(3 * time.Hour)})
	refusedCall(t, agentlog.Entry{Records: []string{"prod/"}, At: ago(2 * time.Hour)})
	refusedCall(t, agentlog.Entry{Records: []string{"x"}, Outcome: agentlog.Ran, Auth: agentlog.Standing, At: ago(2 * time.Hour)})
	refusedCall(t, agentlog.Entry{Records: []string{"y"}, Code: "core.lock.all", At: ago(2 * time.Hour)})
	refusedCall(t, agentlog.Entry{Records: []string{"https://***@h/"}, At: ago(2 * time.Hour)})
	env := refusedCall(t, agentlog.Entry{Cap: "vault.get", Profile: "staging", Records: []string{"token"}, Agent: "codex", At: ago(time.Hour)})
	again := refusedCall(t, agentlog.Entry{Records: []string{"db"}, At: ago(5 * time.Minute)})
	if _, err := allowFrom(req(map[string]any{"target": "kv.get", "scope": "held", "agent": "claude"})); err != nil {
		t.Fatal(err)
	}
	refusedCall(t, agentlog.Entry{Records: []string{"held"}, At: ago(time.Minute)})

	offers := func(values map[string]any) []string {
		return registryView{callCatalog, builtIn, noneRefused}.suggestRefused(context.Background(),
			plugin.NewRequest(values, false, false).WithSurface(plugin.SurfaceCLI))
	}
	db := strconv.Itoa(again) + "\tclaude kv.get, 5m ago: db"
	vault := strconv.Itoa(env) + "\tcodex vault.get via profile staging, 1h ago: token"
	if got := offers(nil); !slices.Equal(got, []string{db, vault}) {
		t.Errorf("offered %q, want %q (call %d asks what %d asked again)", got, []string{db, vault}, first, again)
	}
	every := refusedCall(t, agentlog.Entry{Cap: "kv.rename", Agent: "ci", At: ago(time.Minute)})
	if got, want := offers(map[string]any{"agent": "ci"}), strconv.Itoa(every)+"\tci kv.rename, 1m ago: any key"; !slices.Equal(got, []string{want}) {
		t.Errorf("a call that named no record is offered as %q, want %q", got, want)
	}
	if got := offers(map[string]any{"agent": "codex"}); !slices.Equal(got, []string{vault}) {
		t.Errorf("for codex: %q", got)
	}
	if got := offers(map[string]any{"target": "kv.get"}); !slices.Equal(got, []string{db}) {
		t.Errorf("for kv.get: %q", got)
	}
}

// The number is an input of the one command that issues a grant, and that command is
// never a tool, so the agent whose call it was cannot use it.
func TestTheNumberIsForThePersonAtTheTerminal(t *testing.T) {
	c := guardCap(t, "grant.allow")
	if !c.HumanOnly {
		t.Error("grant.allow is offered to agents")
	}
	if slices.ContainsFunc(c.Inputs, func(f plugin.Field) bool { return f.Name == ShownInput }) {
		t.Errorf("%s is declared, so it is a flag and a box", ShownInput)
	}
}
