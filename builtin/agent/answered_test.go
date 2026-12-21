package agent

import (
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func overviewPairs(t *testing.T) map[string]string {
	t.Helper()
	v, err := run(t, "agent.overview", nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, p := range v.(view.KeyValue).Pairs {
		got[p.Key] = p.Value
	}
	return got
}

func appendAll(t *testing.T, entries ...agentlog.Entry) {
	t.Helper()
	for _, e := range entries {
		if err := agentlog.Append(e); err != nil {
			t.Fatal(err)
		}
	}
}

func refusedForAGrant(capID string, records ...string) agentlog.Entry {
	return agentlog.Entry{Cap: capID, Agent: "claude", Records: records, Outcome: agentlog.Refused,
		Auth: agentlog.Blocked, Code: "core.grant.required"}
}

// A refusal for want of a grant stops asking once the operator has answered
// it: the agent's retry of the same call got past the gate, whatever it did
// then, or a grant stands that covers it. The tile went on saying "2 need
// grant" after both, beside the grant list holding the grants.
func TestARefusalTheOperatorAnsweredIsNoLongerPending(t *testing.T) {
	isolate(t)
	appendAll(t,
		refusedForAGrant("note.add"),
		refusedForAGrant("kv.get", "db/password"),
		agentlog.Entry{Cap: "note.add", Agent: "claude", Outcome: agentlog.Ran, Auth: agentlog.Standing},
	)
	now := time.Now()
	if verr := grant.Issue(grant.Grant{Target: "kv.get", Agent: "claude", Scope: "db/password",
		Issued: now, Expires: now.Add(time.Hour)}, true); verr != nil {
		t.Fatal(verr)
	}
	got := overviewPairs(t)
	if want := "0 · 2 answered"; got["needs your grant"] != want {
		t.Fatalf("needs your grant = %q, want %q", got["needs your grant"], want)
	}
	if status := got["status"]; !strings.HasPrefix(status, "ok") {
		t.Fatalf("status = %q: an answered refusal is no warning", status)
	}
}

// A tile says the refusals still to answer and leaves the answered ones to the
// page: "warn — 1 refused · 1 answered" is two lines beside its key in a tile,
// and the warning is the part to act on. With nothing left to answer, the count
// of the answered ones is what says the zero is not a refusal forgotten, and it
// fits.
func TestATileSaysTheAnsweredCountOnlyWhenNothingIsLeft(t *testing.T) {
	isolate(t)
	appendAll(t,
		refusedForAGrant("note.add"),
		refusedForAGrant("kv.get", "db/password"),
		agentlog.Entry{Cap: "note.add", Agent: "claude", Outcome: agentlog.Ran, Auth: agentlog.Standing},
	)
	tile := pairsOf(t, overviewOn(t, plugin.SurfaceTUI, nil))
	if got := valueOf(t, tile, "needs grant"); got != "warn — 1 refused" {
		t.Errorf("tile: needs grant = %q, want the one left and not the one answered", got)
	}
	page := pairsOf(t, overviewOn(t, plugin.SurfaceCLI, nil))
	if got := valueOf(t, page, "needs your grant"); !strings.HasSuffix(got, " · 1 answered") {
		t.Errorf("page: needs your grant = %q, want the answered count kept", got)
	}

	now := time.Now()
	if verr := grant.Issue(grant.Grant{Target: "kv.get", Agent: "claude", Scope: "db/password",
		Issued: now, Expires: now.Add(time.Hour)}, true); verr != nil {
		t.Fatal(verr)
	}
	tile = pairsOf(t, overviewOn(t, plugin.SurfaceTUI, nil))
	if got := valueOf(t, tile, "needs grant"); got != "0 · 2 answered" {
		t.Errorf("tile: needs grant = %q, want the answered count once nothing is left", got)
	}
}

// What has not been answered stays pending: a retry refused for the same want,
// a retry of a different call, and a grant for a different record.
func TestARefusalNothingAnsweredStaysPending(t *testing.T) {
	isolate(t)
	appendAll(t,
		refusedForAGrant("note.add"),
		refusedForAGrant("note.add"),
		refusedForAGrant("kv.get", "db/password"),
		agentlog.Entry{Cap: "kv.get", Agent: "claude", Records: []string{"db/other"}, Outcome: agentlog.Ran,
			Auth: agentlog.Standing},
	)
	now := time.Now()
	if verr := grant.Issue(grant.Grant{Target: "kv.get", Agent: "claude", Scope: "db/other",
		Issued: now, Expires: now.Add(time.Hour)}, true); verr != nil {
		t.Fatal(verr)
	}
	got := overviewPairs(t)
	if want := "warn — 3 refused"; !strings.HasPrefix(got["needs your grant"], want) {
		t.Fatalf("needs your grant = %q, want it to begin %q", got["needs your grant"], want)
	}
}
