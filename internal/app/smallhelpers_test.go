package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/policy"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The small helpers behind the command tree's sentences and completions,
// which no test called: each is one rule, and a wrong one prints a wrong
// word to a person or seeds a wrong value into a form.

func TestAConnectionsAddressIsTheMostAddressLikeThingItStates(t *testing.T) {
	word := strings.Repeat("hunter", 2)
	for _, tc := range []struct {
		conn config.Connection
		want string
	}{
		{config.Connection{Kube: "homelab/db/svc/pg:5432", Set: map[string]any{"host": "x"}}, "homelab/db/svc/pg:5432"},
		{config.Connection{SSH: "bastion/pg:5432"}, "bastion/pg:5432"},
		{config.Connection{Set: map[string]any{"port": 5432, "host": "prod.internal"}}, "prod.internal"},
		{config.Connection{Set: map[string]any{"bucket": "backups", "url": "https://s3"}}, "https://s3"},
		{config.Connection{Set: map[string]any{"port": 5432}}, "the default"},
		{config.Connection{}, "the default"},
		{config.Connection{Kube: "https://app:" + word + "@h/ns/svc:80"}, "https://***@h/ns/svc:80"},
		{config.Connection{SSH: "app:" + word + "@bastion"}, "***@bastion"},
	} {
		if got := connAddress("pg", nil, tc.conn, "the default"); got != tc.want {
			t.Errorf("connAddress(%+v) = %q, want %q", tc.conn, got, tc.want)
		}
	}
}

// The keys a connection is told apart by are the ones its plugin declares as
// where it points. redis, etcd, qdrant and s3 call theirs `address`, which a
// fixed list of likely names did not hold, so two instances of one were both
// described by the profile's note.
func TestAConnectionsAddressIsTheKeyItsPluginDeclaresAsTheEndpoint(t *testing.T) {
	caps := []plugin.Capability{
		{ID: "redis.key.list", Inputs: []plugin.Field{
			{Name: "address", Type: plugin.String, Config: "address", Endpoint: plugin.EndpointAddress},
			{Name: "db", Type: plugin.Int, Config: "db"},
		}},
		{ID: "other.list", Inputs: []plugin.Field{
			{Name: "db", Type: plugin.String, Config: "db", Endpoint: plugin.EndpointURL},
		}},
	}
	sessions := config.Connection{Set: map[string]any{"address": "10.0.0.5:6379", "db": 2}}
	if got := connAddress("redis", caps, sessions, "the note"); got != "10.0.0.5:6379" {
		t.Errorf("connAddress = %q, want the address redis declares as its endpoint", got)
	}
	// Another namespace's declaration says nothing about this one's keys.
	if got := connAddress("redis", caps, config.Connection{Set: map[string]any{"db": 2}}, "the note"); got != "the note" {
		t.Errorf("connAddress = %q, want the note: db is an endpoint of another plugin only", got)
	}
}

func TestTheOneWordHelpersSayTheRightWord(t *testing.T) {
	if yesNo(true) != "yes" || yesNo(false) != "no" {
		t.Error("yesNo")
	}
	if !containsArg([]string{"--all", "-v"}, "--all") || containsArg([]string{"--all"}, "-v") {
		t.Error("containsArg")
	}
	if got := needLine(plugin.Need("nothing-of-the-kind")); got != "nothing-of-the-kind" {
		t.Errorf("needLine of a need with no path = %q, want the bare need", got)
	}
	dir := t.TempDir()
	present := filepath.Join(dir, "policy.yaml")
	if err := os.WriteFile(present, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := presentText(present); got != present {
		t.Errorf("presentText of a present file = %q", got)
	}
	missing := filepath.Join(dir, "absent.yaml")
	if got := presentText(missing); got != missing+" (not present)" {
		t.Errorf("presentText of a missing file = %q", got)
	}
	if got := repoPolicyText(policy.Ceiling{Repo: []string{"a", "b"}, From: []string{"a", "b", "own"}}); got != "a, b" {
		t.Errorf("repoPolicyText found = %q", got)
	}
	if got := repoPolicyText(policy.Ceiling{SearchedFrom: "/work"}); got != "none found walking up from /work" {
		t.Errorf("repoPolicyText absent = %q", got)
	}
}

func TestAnInstallReportDescribesWhatAPluginDeclares(t *testing.T) {
	reads := plugin.Plugin{Name: "db", Capabilities: []plugin.Capability{
		{ID: "db.status", Safety: plugin.Read},
		{ID: "db.list", Safety: plugin.Read},
	}}
	if got := declaresLine(reads); got != "db.list, db.status — all read · none needs a grant" {
		t.Errorf("declaresLine(all read) = %q", got)
	}
	// Reads that take a profile need a grant the moment a call names one, and
	// "none needs a grant" said otherwise of a plugin that talks to a service.
	conn := []plugin.Field{{Name: "dsn", Type: plugin.String, Config: "dsn"}}
	connected := plugin.Plugin{Name: "dir", Capabilities: []plugin.Capability{
		{ID: "dir.user.list", Safety: plugin.Read, Inputs: conn},
		{ID: "dir.group.list", Safety: plugin.Read},
		{ID: "dir.dump", Safety: plugin.Write, HumanOnly: true, Inputs: conn},
	}}
	if got, want := declaresLine(connected), "dir.dump, dir.group.list, dir.user.list — 2 read · 1 write · none needs a grant until a profile names one · 1 is for a person at a terminal"; got != want {
		t.Errorf("declaresLine(reads that take a profile) = %q, want %q", got, want)
	}
	humanOnly := plugin.Plugin{Name: "dir", Capabilities: []plugin.Capability{
		{ID: "dir.user.list", Safety: plugin.Read},
		{ID: "dir.dump", Safety: plugin.Read, HumanOnly: true, Inputs: conn},
	}}
	if got := declaresLine(humanOnly); strings.Contains(got, "until a profile") {
		t.Errorf("declaresLine = %q: the only capability that takes a profile is never a tool, so none names one", got)
	}
	mixed := plugin.Plugin{Name: "db", Capabilities: []plugin.Capability{
		{ID: "db.status", Safety: plugin.Read},
		{ID: "db.drop", Safety: plugin.Destructive, NeedsGrant: true},
	}}
	got := declaresLine(mixed)
	if !strings.HasPrefix(got, "db.drop, db.status — ") || !strings.Contains(got, "1 read") ||
		!strings.Contains(got, "1 destructive") || !strings.HasSuffix(got, "1 needs a grant") {
		t.Errorf("declaresLine(mixed) = %q", got)
	}
	// A write needs a grant without saying so, and a capability only a person
	// can run needs none: the line counts what the gate asks.
	gated := plugin.Plugin{Name: "db", Capabilities: []plugin.Capability{
		{ID: "db.status", Safety: plugin.Read},
		{ID: "db.insert", Safety: plugin.Write},
		{ID: "db.edit", Safety: plugin.Write, HumanOnly: true},
	}}
	if got := declaresLine(gated); !strings.HasSuffix(got, "1 needs a grant · 1 is for a person at a terminal") {
		t.Errorf("declaresLine(gated) = %q, want one capability that needs a grant and one only a person runs", got)
	}
	// The search row counts every capability that is not a read, so what an
	// agent can be granted and what only a person runs add up to that number:
	// five there, three and two here, and not bytes that differ from the claim.
	pg := plugin.Plugin{Name: "pg", Capabilities: []plugin.Capability{
		{ID: "pg.query", Safety: plugin.Write}, {ID: "pg.exec", Safety: plugin.Write}, {ID: "pg.drop", Safety: plugin.Destructive},
		{ID: "pg.dump", Safety: plugin.Write, HumanOnly: true}, {ID: "pg.restore", Safety: plugin.Destructive, HumanOnly: true},
	}}
	if got := declaresLine(pg); !strings.HasSuffix(got, "3 need a grant · 2 are for a person at a terminal") {
		t.Errorf("declaresLine(pg) = %q", got)
	}
	// A read only a person can run is in no row's count of what needs a grant.
	if got := declaresLine(humanOnly); strings.Contains(got, "for a person") {
		t.Errorf("declaresLine(humanOnly) = %q: a read needed no grant, so there is nothing to reconcile", got)
	}
	if firstCapability(mixed) != "db.drop" || firstCapability(plugin.Plugin{Name: "empty"}) != "empty" {
		t.Error("firstCapability")
	}
}

func TestTheCredentialVariablesAreTheOnesSomethingReads(t *testing.T) {
	p := plugin.Plugin{Name: "db", Capabilities: []plugin.Capability{
		{ID: "db.query", Inputs: []plugin.Field{
			{Name: "password", Type: plugin.Secret, Local: true, EnvFallback: true},
			{Name: "token", Type: plugin.Secret, Local: true},
			{Name: "host", Type: plugin.String, Local: true, EnvFallback: true},
		}},
		{ID: "db.dump", Inputs: []plugin.Field{
			{Name: "password", Type: plugin.Secret, Local: true, EnvFallback: true},
		}},
	}}
	// One variable, not two: it is derived per plugin, so the same input on
	// two capabilities is one channel and is named once.
	want := "$" + plugin.LocalEnvVar("db.query", "password")
	if got := credentialVars(p); strings.Join(got, " ") != want {
		t.Errorf("credentialVars = %v, want [%s] — the secret input with an environment fallback, once", got, want)
	}
}

func TestTheFirstIndexProblemIsRaisedWithTheCountOfTheRest(t *testing.T) {
	one := view.Errorf("plugin.index.unreadable", "community is not an index").WithHint("run `rta plugin index update`")
	if got := withOthers([]*view.Error{one}); got.Hint != one.Hint {
		t.Errorf("one problem: hint = %q, want it untouched", got.Hint)
	}
	// "2 more problems", the word alone after the number: the hint used to
	// read "2 more attached 2 indexes". And problems, not indexes: a problem
	// is a manifest as often as an index, and three manifests of one index
	// that this rta is too old for were counted as two more indexes.
	got := withOthers([]*view.Error{one, view.Errorf("x", "y"), view.Errorf("z", "w")})
	if !strings.HasPrefix(got.Hint, one.Hint+". ") || !strings.Contains(got.Hint, "2 more problems in the attached indexes") ||
		strings.Contains(got.Hint, "2 more attached") {
		t.Errorf("three problems: hint = %q", got.Hint)
	}
	two := withOthers([]*view.Error{one, view.Errorf("x", "y")})
	if !strings.Contains(two.Hint, "1 more problem in the attached indexes") {
		t.Errorf("two problems: hint = %q", two.Hint)
	}
	if got := asWarnings([]*view.Error{one}); len(got) != 1 || got[0].Code != one.Code {
		t.Errorf("asWarnings = %+v", got)
	}
}

func TestAnUnknownProfileNamesTheConfiguredOnes(t *testing.T) {
	none := unknownProfile(config.Config{}, "prod")
	if none.Code != "core.profile.unknown" || !strings.Contains(none.Hint, "no profiles are configured") {
		t.Errorf("no profiles: %+v", none)
	}
	some := unknownProfile(config.Config{Profiles: map[string]config.Profile{"staging": {}, "lab": {}}}, "prod")
	if some.Hint != "configured: lab, staging" {
		t.Errorf("some profiles: hint = %q", some.Hint)
	}
}
