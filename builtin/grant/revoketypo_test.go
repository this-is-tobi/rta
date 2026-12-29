package grant

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	core "github.com/this-is-tobi/rta/internal/grant"
	operatorid "github.com/this-is-tobi/rta/internal/operator"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// "No active grant for X." is true of a name that was mistyped, and it reads
// as all clear: a transposed letter left a destructive grant standing while
// the operator, and any script, took it for gone. A name that no registered
// capability or plugin answers to, and that matched nothing, is refused as
// `grant allow` refuses the same name, with the nearest grant that does stand.
func TestARevokeThatNamesNothingThatExistsIsRefusedAndPointsAtTheNearestGrant(t *testing.T) {
	setup(t)
	run(t, allowH, map[string]any{"target": "kv.get", "agent": "claude"})

	_, err := revokeH(context.Background(), req(map[string]any{"target": "kv.gett"}))
	var ve *view.Error
	if !errors.As(err, &ve) || ve.Code != "grant.unknowntarget" {
		t.Fatalf("error = %v, want grant.unknowntarget", err)
	}
	if !strings.Contains(ve.Hint, "did you mean kv.get") {
		t.Errorf("hint %q does not point at the grant that stands", ve.Hint)
	}
	if grants, _ := core.Load(); len(grants) != 1 {
		t.Errorf("a refused revoke changed the store: %+v", grants)
	}

	// A preview is held to the same: it is how somebody checks before they commit.
	_, err = revokeH(context.Background(),
		plugin.NewRequest(map[string]any{"target": "kv.gett"}, true, true).WithSurface(plugin.SurfaceCLI))
	if !errors.As(err, &ve) || ve.Code != "grant.unknowntarget" {
		t.Errorf("a dry run said %v, want grant.unknowntarget", err)
	}
}

// A grant for a capability that has since left the catalogue (a plugin that
// was removed) is still the operator's to take back, so a name nothing answers
// to is refused only when it also matched no grant.
func TestAGrantForACapabilityThatIsNoLongerRegisteredCanStillBeRevoked(t *testing.T) {
	setup(t)
	if verr := core.Issue(core.Grant{Target: "gone.thing", Agent: "claude",
		Issued: time.Now(), Expires: time.Now().Add(time.Hour)}, true); verr != nil {
		t.Fatal(verr)
	}
	body := run(t, revokeH, map[string]any{"target": "gone.thing"}).(view.Text).Body
	if !strings.HasPrefix(body, "revoked 1 grant") {
		t.Errorf("body = %q", body)
	}
	if grants, _ := core.Load(); len(grants) != 0 {
		t.Errorf("the grant survived: %+v", grants)
	}
}

// **A revoke that names a grant nobody holds fails**, as `kv rm` of a key that is not there
// does: it exited 0, so a script that took back a grant under the wrong name went on as if it
// had. A name that exists is told that it has no grant and never that it is unknown, and so is
// any name when nothing at all is allowed.
func TestARevokeThatNamesWhatNobodyHoldsIsAFailure(t *testing.T) {
	setup(t)
	verr := refusedAs(t, revokeH, req(map[string]any{"target": "kv.gett"}), "grant.notfound")
	// Who is still connected is said too: a second revoke is as likely in an incident as the
	// first, and it stops nobody.
	if want := "no grant is active; test is still connected (reads stay open): `rta lock add test`"; verr.Message != "no active grant for kv.gett" || verr.Hint != want {
		t.Errorf("with nothing allowed, a typo said %q (%q), want the hint %q", verr.Message, verr.Hint, want)
	}
	run(t, allowH, map[string]any{"target": "kv.get", "agent": "claude"})
	verr = refusedAs(t, revokeH, req(map[string]any{"target": "kv.env"}), "grant.notfound")
	if want := "`rta grant list` shows what is currently allowed"; verr.Message != "no active grant for kv.env" || verr.Hint != want {
		t.Errorf("a real name with no grant said %q (%q), want the hint %q", verr.Message, verr.Hint, want)
	}
}

// Taking back everything is asked of whatever there is, and there may be nothing.
func TestARevokeOfEverythingWithNothingToTakeBackIsNoFailure(t *testing.T) {
	setup(t)
	for _, dry := range []bool{true, false} {
		if body := revokeAt(t, map[string]any{"all": true}, dry); !strings.HasPrefix(body, "Nothing to revoke — no grant is active.") {
			t.Errorf("dry run %v: said %q", dry, body)
		}
	}
}

// A typo too far from anything that stands gets no guess, only the way to see
// what does.
func TestARevokeNamingNothingNearAnyGrantOnlyPointsAtTheList(t *testing.T) {
	setup(t)
	run(t, allowH, map[string]any{"target": "kv.get", "agent": "claude"})
	_, err := revokeH(context.Background(), req(map[string]any{"target": "zzzzzzzz"}))
	var ve *view.Error
	if !errors.As(err, &ve) || ve.Code != "grant.unknowntarget" {
		t.Fatalf("error = %v", err)
	}
	if strings.Contains(ve.Hint, "did you mean") || !strings.Contains(ve.Hint, "grant list") {
		t.Errorf("hint = %q", ve.Hint)
	}
}

// "No grant is held under it" has to be true, so the refusal is made only
// when nothing stands under the name whatever else the revoke narrowed itself
// by. A grant for a name nothing answers to any more, missed by --agent or by
// --exact, is the plain sentence naming what the revoke was narrowed to — and
// never a hint that offers back the name that was just typed.
func TestARevokeNarrowedPastAGrantForAnUnregisteredNameIsNotToldNoGrantIsHeld(t *testing.T) {
	setup(t)
	if verr := core.Issue(core.Grant{Target: "gone.thing", Agent: "claude",
		Issued: time.Now(), Expires: time.Now().Add(time.Hour)}, true); verr != nil {
		t.Fatal(verr)
	}
	for name, values := range map[string]map[string]any{
		"another agent":          {"target": "gone.thing", "agent": "codex"},
		"exact, naming no agent": {"target": "gone.thing", "exact": true},
	} {
		if verr := refusedAs(t, revokeH, req(values), "grant.notfound"); !strings.HasPrefix(verr.Message, "no active grant") {
			t.Errorf("%s: said %q, want the plain no-grant sentence", name, verr.Message)
		}
	}
	if grants, _ := core.Load(); len(grants) != 1 {
		t.Errorf("a revoke that matched nothing changed the store: %+v", grants)
	}
}

// The operator channel's revoke is the same revoke on another machine, and the
// mistyped name that read as all clear there is the costlier one: the server is
// the one other people's agents are on. It is refused from the server's own
// catalogue, as a dry run and as the real thing, with the command that takes
// the nearest grant back — which says whose server.
func TestTheOperatorChannelsRevokeRefusesAMistypedNameToo(t *testing.T) {
	setup(t)
	run(t, allowH, map[string]any{"target": "kv.get", "agent": "claude"})
	revoke := RevokeRemote("claude", catalog)

	for _, write := range []bool{true, false} {
		_, verr := revoke(operatorid.RevokeSpec{Target: "kv.gett"}, write)
		if verr == nil || verr.Code != "grant.unknowntarget" {
			t.Fatalf("write=%v: error = %v, want grant.unknowntarget", write, verr)
		}
		if !strings.Contains(verr.Hint, "did you mean kv.get") || !strings.Contains(verr.Hint, "--server <name>") {
			t.Errorf("write=%v: hint %q does not name the nearest grant and the server", write, verr.Hint)
		}
	}
	if grants, _ := core.Load(); len(grants) != 1 {
		t.Errorf("a refused revoke changed the store: %+v", grants)
	}

	// What a real name is told is as before, a grant for it taken back or not.
	if out, verr := revoke(operatorid.RevokeSpec{Target: "kv.env"}, true); verr != nil || out.Revoked != 0 {
		t.Errorf("a real name with no grant: %+v, %v", out, verr)
	}
	if out, verr := revoke(operatorid.RevokeSpec{Target: "kv.get"}, true); verr != nil || out.Revoked != 1 {
		t.Errorf("a real name with a grant: %+v, %v", out, verr)
	}
}
