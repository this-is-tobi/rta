package grant

import (
	"context"
	"strings"
	"testing"
	"time"

	core "github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/mcp"
	operatorid "github.com/this-is-tobi/rta/internal/operator"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A plugin build's digest, as the registry records one, and the build that
// replaced it.
const (
	helloBuild   = "5dae737f8845c0ffee0123456789abcdef0123456789abcdef0123456789abcd"
	helloRebuilt = "9f1c2e3d4b5a60718293a4b5c6d7e8f90123456789abcdef0123456789abcdef"
)

// answering is a registry in which hello is the external plugin built as
// digest, and everything else is built in; with digest empty, nothing
// answers for hello at all.
func answering(digest string) func(string) (string, bool) {
	return func(ns string) (string, bool) {
		if ns != "hello" {
			return "", true
		}
		return digest, digest != ""
	}
}

// helloGrants stands a grant on the built-in kv.get beside one on hello.wipe
// issued against helloBuild.
func helloGrants(t *testing.T) {
	t.Helper()
	now := time.Now()
	for _, g := range []core.Grant{
		{Target: "kv.get", Scope: "db-password", Agent: "test", Issued: now, Expires: now.Add(time.Hour)},
		{Target: "hello.wipe", Agent: "test", Digest: helloBuild, Issued: now, Expires: now.Add(time.Hour)},
	} {
		if verr := core.Issue(g, true); verr != nil {
			t.Fatal(verr)
		}
	}
}

func listWith(t *testing.T, artifact func(string) (string, bool), detail bool) view.Table {
	t.Helper()
	v, err := runList(context.Background(), req(map[string]any{"detail": detail}), catalog, artifact, noneRefused)
	if err != nil {
		t.Fatal(err)
	}
	if !detail {
		return listed(t, v)
	}
	for _, s := range v.(view.Sections).Items {
		if s.ID == "granted" {
			return listed(t, s.View)
		}
	}
	t.Fatal("the detail page has no granted section")
	return view.Table{}
}

func hasColumn(tbl view.Table, name string) bool {
	for _, c := range tbl.Columns {
		if c.Name == name {
			return true
		}
	}
	return false
}

// rowFor is the row whose Capability is target.
func rowFor(t *testing.T, tbl view.Table, target string) int {
	t.Helper()
	for i := range tbl.Rows {
		if cell(t, tbl, i, "Capability") == target {
			return i
		}
	}
	t.Fatalf("no row for %s in %q", target, tbl.Rows)
	return -1
}

// --detail names the build each grant is bound to: the short digest of a
// plugin's artifact, and "built in" for a namespace the rta binary answers
// for itself. The compact roster, the dashboard tile's, leaves the column
// out while every grant's build is the one answering.
func TestTheDetailPageNamesTheBuildEachGrantIsBoundTo(t *testing.T) {
	setup(t)
	helloGrants(t)
	tbl := listWith(t, answering(helloBuild), true)
	if got := cell(t, tbl, rowFor(t, tbl, "hello.wipe"), "Artifact"); got != helloBuild[:12] {
		t.Errorf("hello.wipe's artifact reads %q, want the short digest %q", got, helloBuild[:12])
	}
	if got := cell(t, tbl, rowFor(t, tbl, "kv.get"), "Artifact"); got != "built in" {
		t.Errorf("kv.get's artifact reads %q, want built in", got)
	}
	if len(tbl.Warnings) != 0 {
		t.Errorf("a roster whose builds all answer warns %v", tbl.Warnings)
	}
	if compact := listWith(t, answering(helloBuild), false); hasColumn(compact, "Artifact") {
		t.Errorf("the compact roster shows the Artifact column with nothing to report: %v", compact.Columns)
	}
}

// Upgrading a plugin invalidates the grants standing on it, and the roster
// said nothing: each read as live while every call it was issued for was
// refused. It is marked where it stands, on the compact roster too, and the
// warning beside the rows says the fix is issuing it again — coded, so -o
// json carries it.
func TestAGrantOnAReplacedPluginIsMarkedWithTheFix(t *testing.T) {
	setup(t)
	helloGrants(t)
	for _, detail := range []bool{false, true} {
		tbl := listWith(t, answering(helloRebuilt), detail)
		if got := cell(t, tbl, rowFor(t, tbl, "hello.wipe"), "Artifact"); got != helloBuild[:12]+" (replaced)" {
			t.Errorf("detail=%v: hello.wipe's artifact reads %q, want its build marked replaced", detail, got)
		}
		if got := cell(t, tbl, rowFor(t, tbl, "kv.get"), "Artifact"); got != "built in" {
			t.Errorf("detail=%v: kv.get's artifact reads %q, want built in, unmarked", detail, got)
		}
		if cell(t, tbl, rowFor(t, tbl, "hello.wipe"), "Capability") != "hello.wipe" || tbl.Columns[0].Name != "Capability" {
			t.Errorf("detail=%v: the capability is no longer the row's first cell: %v", detail, tbl.Columns)
		}
		w := warning(t, tbl, "grant.artifact.replaced")
		if !w.Advisory {
			t.Errorf("detail=%v: the warning is not advisory, so a roster missing nothing is headed partial", detail)
		}
		for _, want := range []string{"1 grant was issued on a plugin that has been replaced", "authorizes nothing", "hello.wipe"} {
			if !strings.Contains(w.Message, want) {
				t.Errorf("detail=%v: the warning reads %q, want it to say %q", detail, w.Message, want)
			}
		}
		for _, want := range []string{"issue it again after the upgrade", "`rta grant allow`", "`rta grant renew` moves a deadline"} {
			if !strings.Contains(w.Hint, want) {
				t.Errorf("detail=%v: the hint reads %q, want it to say %q", detail, w.Hint, want)
			}
		}
	}
	raw, err := view.Marshal(view.Envelope{View: view.Redact(listWith(t, answering(helloRebuilt), false))})
	if err != nil || !strings.Contains(string(raw), `"grant.artifact.replaced"`) || !strings.Contains(string(raw), "(replaced)") ||
		!strings.Contains(string(raw), `"advisory":true`) {
		t.Errorf("json = %s (%v), want the mark and the coded warning", raw, err)
	}
}

// A grant standing on a plugin with no build recorded was never bound to one:
// "after the upgrade" would send its owner looking for an upgrade that did not
// happen, so the warning says what it is, and that issuing it again is the fix.
// A row with a build recorded keeps the plain wording.
func TestAGrantWithNoBuildOnAPluginIsExplainedAsUnbound(t *testing.T) {
	setup(t)
	now := time.Now()
	if verr := core.Issue(core.Grant{Target: "hello.wipe", Agent: "test", Issued: now, Expires: now.Add(time.Hour)}, true); verr != nil {
		t.Fatal(verr)
	}
	tbl := listWith(t, answering(helloBuild), false)
	if got := cell(t, tbl, rowFor(t, tbl, "hello.wipe"), "Artifact"); got != "built in (replaced)" {
		t.Errorf("hello.wipe's artifact reads %q, want the mark a grant with no build carries", got)
	}
	w := warning(t, tbl, "grant.artifact.replaced")
	for _, want := range []string{"no plugin build to bind to", "no upgrade explains it", "issuing it again is the same fix"} {
		if !strings.Contains(w.Hint, want) {
			t.Errorf("the hint reads %q, want it to say %q", w.Hint, want)
		}
	}

	setup(t)
	helloGrants(t)
	tbl = listWith(t, answering(helloRebuilt), false)
	if w := warning(t, tbl, "grant.artifact.replaced"); strings.Contains(w.Hint, "no plugin build") {
		t.Errorf("a grant that records its build is told it has none: %q", w.Hint)
	}
}

// A grant on a plugin nothing answers for now is marked apart from one on a
// replaced build: the fix starts with the plugin loading at all.
func TestAGrantOnAPluginThatDoesNotLoadIsMarkedSo(t *testing.T) {
	setup(t)
	helloGrants(t)
	tbl := listWith(t, answering(""), false)
	if got := cell(t, tbl, rowFor(t, tbl, "hello.wipe"), "Artifact"); got != helloBuild[:12]+" (not loaded)" {
		t.Errorf("hello.wipe's artifact reads %q, want its build marked not loaded", got)
	}
	w := warning(t, tbl, "grant.artifact.gone")
	if !w.Advisory {
		t.Error("the warning is not advisory, so a roster missing nothing is headed partial")
	}
	if !strings.Contains(w.Message, "hello.wipe") || !strings.Contains(w.Hint, "rta plugin list") {
		t.Errorf("the warning reads %q / %q, want the grant named and where to look", w.Message, w.Hint)
	}
}

// remoteRoster is grant list --server lab, as a person runs it.
func remoteRoster(t *testing.T) view.Table {
	t.Helper()
	v, err := listCap(t).Run(context.Background(),
		reqTUI(map[string]any{"server": "lab", "passphrase": "correct horse"}))
	if err != nil {
		t.Fatal(err)
	}
	tbl, ok := v.(view.Table)
	if !ok {
		t.Fatalf("the remote roster is %s, want a Table", view.TypeOf(v))
	}
	return tbl
}

// A remote roster is judged by the server that holds it, against its own
// plugins — this machine's say nothing about that server's — and drawn as
// the local one is: it marked no build at all, so a grant a plugin upgrade
// on the server had left covering nothing read there as live.
func TestARemoteRosterIsMarkedAsTheServerJudgesIt(t *testing.T) {
	setup(t)
	remoteLabAs(t, mcp.OperatorConfig{Agent: "test", Artifact: answering(helloRebuilt)})
	helloGrants(t)
	tbl := remoteRoster(t)
	if got := cell(t, tbl, rowFor(t, tbl, "hello.wipe"), "Artifact"); got != helloBuild[:12]+" (replaced)" {
		t.Errorf("hello.wipe's artifact reads %q, want its build marked replaced by the server", got)
	}
	if got := cell(t, tbl, rowFor(t, tbl, "kv.get"), "Artifact"); got != "built in" {
		t.Errorf("kv.get's artifact reads %q, want built in, unmarked", got)
	}
	if tbl.Columns[0].Name != "Capability" {
		t.Errorf("the capability is no longer the row's first cell: %v", tbl.Columns)
	}
	w := warning(t, tbl, "grant.artifact.replaced")
	if !w.Advisory || !strings.Contains(w.Message, "1 grant on lab was issued on a plugin that has been replaced there") {
		t.Errorf("the warning reads %q (advisory %v), want it to name the server", w.Message, w.Advisory)
	}
	issue := plugin.SurfaceTUI.Call("grant.allow", plugin.Arg{Name: "server", Value: "lab"})
	if !strings.Contains(w.Hint, issue) || strings.Contains(w.Hint, "renew") {
		t.Errorf("the hint reads %q, want the fix issued there, and no renew, which takes no server", w.Hint)
	}
}

// A grant naming a plugin the server does not load is marked so, the server
// named in the warning; with the server's own builds answering there is
// nothing to mark, and no column on the compact roster, as here.
func TestARemoteRosterMarksWhatTheServerDoesNotLoad(t *testing.T) {
	setup(t)
	remoteLabAs(t, mcp.OperatorConfig{Agent: "test", Artifact: answering("")})
	helloGrants(t)
	if w := warning(t, remoteRoster(t), "grant.artifact.gone"); !strings.Contains(w.Message, "1 grant on lab names") ||
		!strings.Contains(w.Hint, "`rta plugin list` on lab") {
		t.Errorf("the warning reads %q / %q, want the server named", w.Message, w.Hint)
	}

	setup(t)
	remoteLabAs(t, mcp.OperatorConfig{Agent: "test", Artifact: answering(helloBuild)})
	helloGrants(t)
	if tbl := remoteRoster(t); hasColumn(tbl, "Artifact") || len(tbl.Warnings) != 0 {
		t.Errorf("a remote roster whose builds all answer = %v / %v, want no column and no warning", tbl.Columns, tbl.Warnings)
	}
}

// A server older than the verdict sends none, and the roster cannot say
// which build answers there: every row says unknown, once, rather than
// drawing its grants as live or as dead.
func TestARemoteRosterWithNoVerdictSaysUnknown(t *testing.T) {
	setup(t)
	remoteLabAs(t, mcp.OperatorConfig{Agent: "test"})
	helloGrants(t)
	tbl := remoteRoster(t)
	for target, want := range map[string]string{"hello.wipe": helloBuild[:12] + " (unknown)", "kv.get": "built in (unknown)"} {
		if got := cell(t, tbl, rowFor(t, tbl, target), "Artifact"); got != want {
			t.Errorf("%s's artifact reads %q, want %q", target, got, want)
		}
	}
	w := warning(t, tbl, "grant.artifact.unknown")
	if !w.Advisory || !strings.Contains(w.Message, "lab does not say") || !strings.Contains(w.Hint, plugin.SurfaceTUI.Call("operator.status", plugin.Arg{Name: "server", Value: "lab"})) {
		t.Errorf("the warning = %+v, want it to name the server and how to see its build", w)
	}
	if len(tbl.Warnings) != 1 {
		t.Errorf("warnings = %v, want the one unknown warning", tbl.Warnings)
	}
	// A list of verdicts the roster's length is not says nothing about
	// which grant is whose, and is read as none.
	grants := []core.Grant{{Target: "kv.get"}, {Target: "hello.wipe"}}
	short := operatorid.GrantList{Grants: grants, Artifacts: []core.ArtifactState{core.ArtifactReplaced}}
	for i, s := range remoteStates(short) {
		if s != core.ArtifactUnknown {
			t.Errorf("row %d of a mismatched list reads %v, want unknown", i, s)
		}
	}
}

// renew moves a deadline and never rebinds a grant, so renewing one whose
// plugin was replaced printed a fresh deadline on a grant that covers no
// call. It says so, and what fixes it.
func TestRenewSaysWhichGrantsNoLongerMatchTheirPlugin(t *testing.T) {
	setup(t)
	helloGrants(t)
	v, err := runRenew(context.Background(), req(nil), answering(helloRebuilt), noneRefused)
	if err != nil {
		t.Fatal(err)
	}
	body := v.(view.Text).Body
	for _, want := range []string{"note: 1 of these is bound to a plugin build that no longer answers (hello.wipe)",
		"so the deadline moved and it still authorizes nothing — `rta grant allow` issues it again"} {
		if !strings.Contains(body, want) {
			t.Errorf("renew said %q, want it to say %q", body, want)
		}
	}
	if v, _ := runRenew(context.Background(), req(nil), answering(helloBuild), noneRefused); strings.Contains(v.(view.Text).Body, "no longer answers") {
		t.Errorf("renew warned with every build answering: %q", v.(view.Text).Body)
	}
}

func warning(t *testing.T, tbl view.Table, code string) view.Error {
	t.Helper()
	for _, w := range tbl.Warnings {
		if w.Code == code {
			return w
		}
	}
	t.Fatalf("no %s warning in %v", code, tbl.Warnings)
	return view.Error{}
}
