package grant

import (
	"os"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	core "github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/guard"
	"github.com/this-is-tobi/rta/internal/session"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The note `grant allow` prints when a server that is open right now will
// decide this grant by rules it was built with.
//
// It had no test, which is how it shipped reading "note: are open on
// another build of rta": builtin/grant's local plural returned the word
// without its number, internal/app's returned both, and they had the same
// name and signature. The count is the whole point of the sentence — one
// stale server and five are different situations — so it is pinned here
// along with the pids, which are what the operator acts on.
func TestTheOlderServerNoteCountsThemInASentence(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	session.SetSelf("v0.22.0")
	t.Cleanup(func() { session.SetSelf("") })

	if got := olderServerNote(); got != "" {
		t.Fatalf("note with no server open = %q, want nothing said", got)
	}

	now := time.Now()
	for _, r := range []session.Record{
		{ID: session.NewID(), Agent: "claude", Since: now, PID: 4242, Version: "v0.22.0"},
		{ID: session.NewID(), Agent: "claude", Since: now, PID: 17188, Version: "v0.21.1"},
	} {
		if err := session.Start(r); err != nil {
			t.Fatal(err)
		}
	}
	one := olderServerNote()
	if !strings.HasPrefix(one, "note: 1 server is open on another build") {
		t.Errorf("one stale server reads %q", one)
	}
	if !strings.Contains(one, "17188") {
		t.Errorf("the note does not name the pid to reconnect: %s", one)
	}
	if strings.Contains(one, "4242") {
		t.Errorf("the server on this build was called stale: %s", one)
	}

	if err := session.Start(session.Record{
		ID: session.NewID(), Agent: "cursor", Since: now, PID: 22451, Version: "v0.20.0",
	}); err != nil {
		t.Fatal(err)
	}
	two := olderServerNote()
	if !strings.HasPrefix(two, "note: 2 servers are open on another build") {
		t.Errorf("two stale servers read %q", two)
	}
}

// The roster is where somebody goes when a grant they can see is refused
// anyway, and until now it was the one surface that said nothing: the rows
// are read from the file and a server that started on another build decides
// by rules the file cannot describe.
//
// A warning rather than a row or a column, because it is not about any one
// grant — which of the open servers takes the next call is not something this
// can know. The count and the pid are what the reader acts on, so both are
// pinned, and so is the quiet case: every server on this build says nothing.
func TestTheRosterWarnsWhenAServerOnAnotherBuildWillDecide(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	session.SetSelf("v0.22.0")
	t.Cleanup(func() { session.SetSelf("") })

	now := time.Now()
	if err := session.Start(session.Record{
		ID: session.NewID(), Agent: "test", Since: now, PID: os.Getpid(), Version: "v0.22.0",
	}); err != nil {
		t.Fatal(err)
	}
	if verr := core.Save([]core.Grant{
		{Target: "kv.get", Issued: now, Expires: now.Add(time.Hour)},
	}); verr != nil {
		t.Fatal(verr)
	}

	quiet, verr := heldTable(plugin.SurfaceCLI, rosterOpts{}, builtIn)
	if verr != nil {
		t.Fatal(verr)
	}
	current, ok := quiet.(view.Table)
	if !ok {
		t.Fatalf("held table = %s, want a Table", view.TypeOf(quiet))
	}
	if len(current.Warnings) != 0 {
		t.Fatalf("warned while every open server is on this build: %+v", current.Warnings)
	}

	if err := session.Start(session.Record{
		ID: session.NewID(), Agent: "claude", Since: now, PID: 17188, Version: "v0.21.1",
	}); err != nil {
		t.Fatal(err)
	}
	loud, verr := heldTable(plugin.SurfaceCLI, rosterOpts{}, builtIn)
	if verr != nil {
		t.Fatal(verr)
	}
	stale, ok := loud.(view.Table)
	if !ok {
		t.Fatalf("held table = %s, want a Table", view.TypeOf(loud))
	}
	if len(stale.Warnings) != 1 {
		t.Fatalf("warnings = %+v, want exactly the older-server one", stale.Warnings)
	}
	w := stale.Warnings[0]
	if w.Code != "core.grant.older.server" {
		t.Errorf("code = %q, want core.grant.older.server", w.Code)
	}
	// Every row is still there, so the roster is headed as warned about and
	// never as partial (view.Error.Advisory).
	if !w.Advisory {
		t.Error("the older-server warning is not advisory, so the roster above it is headed partial")
	}
	if !strings.Contains(w.Message, "1 server is open on another build") {
		t.Errorf("message = %q, want the count in it", w.Message)
	}
	if !strings.Contains(w.Hint, "17188") {
		t.Errorf("hint = %q, want the pid to reconnect", w.Hint)
	}
	if strings.Contains(w.Hint, strconv.Itoa(os.Getpid())) {
		t.Errorf("hint = %q, want the server on this build left out", w.Hint)
	}

	// One set, named twice. The note `grant allow` prints at issue time and
	// the warning the roster carries are the same sentence about the same
	// servers; when they were written separately they drifted, which is how
	// the note above this one came to have a test at all.
	note := olderServerNote()
	if !strings.Contains(note, "17188") || !strings.Contains(w.Hint, "claude") {
		t.Errorf("the two surfaces name different sets: note %q, hint %q", note, w.Hint)
	}
}

// A grant is bound to the build of a plugin that is here when it is issued, and a server
// answers with the build it started with. The one that will be asked to honour the grant is
// named at once, while its clock runs, and only that one: a server of another agent does not
// ask by this grant, and one that says nothing of its plugins may be as it should.
func TestTheReceiptNamesAServerOnAnotherBuildOfThePlugin(t *testing.T) {
	was, is := strings.Repeat("a", 64), strings.Repeat("b", 64)
	weather := core.Grant{Target: "weather.set", Agent: "claude", Digest: is}
	for _, tc := range []struct {
		name   string
		open   []session.Record
		grants []core.Grant
		want   string
	}{
		{"none open", nil, []core.Grant{weather}, ""},
		{"on the build here", []session.Record{{Agent: "claude", PID: 1, Plugins: map[string]string{"weather": is}}}, []core.Grant{weather}, ""},
		{"on another, beside one that is not", []session.Record{
			{Agent: "claude", PID: 4242, Plugins: map[string]string{"weather": is}},
			{Agent: "claude", PID: 17188, Plugins: map[string]string{"weather": was, "tide": was}}},
			[]core.Grant{weather},
			"note: 1 server is open with another build of the plugin than this grant is for, and it covers nothing there — " +
				"reconnect the client: claude (pid 17188, weather)"},
		{"two servers and a role's grants", []session.Record{
			{Agent: "claude", PID: 17188, Plugins: map[string]string{"weather": was, "tide": was}},
			{Agent: "claude", PID: 22451, Plugins: map[string]string{"weather": is, "tide": was}}},
			[]core.Grant{weather, {Target: "weather.clear", Agent: "claude", Digest: is}, {Target: "tide", Agent: "claude", Digest: is}},
			"note: 2 servers are open with another build of the plugin than this grant is for, and it covers nothing there — " +
				"reconnect the client: claude (pid 17188, weather and tide), claude (pid 22451, tide)"},
		{"another agent's", []session.Record{{Agent: "cursor", PID: 1, Plugins: map[string]string{"weather": was}}}, []core.Grant{weather}, ""},
		{"a server with no name", []session.Record{{PID: 1, Plugins: map[string]string{"weather": was}}}, []core.Grant{weather}, ""},
		{"a server that does not say", []session.Record{{Agent: "claude", PID: 1}}, []core.Grant{weather}, ""},
		{"a built-in", []session.Record{{Agent: "claude", PID: 1, Plugins: map[string]string{"weather": was}}},
			[]core.Grant{{Target: "kv.get", Agent: "claude"}}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("RTA_DATA_DIR", t.TempDir())
			for _, r := range tc.open {
				r.ID, r.Since = session.NewID(), time.Now()
				if err := session.Start(r); err != nil {
					t.Fatal(err)
				}
			}
			if got := strings.Join(issuedOnNotes(tc.grants...), "\n"); got != tc.want {
				t.Errorf("note:\n got %q\nwant %q", got, tc.want)
			}
		})
	}
}

// The roster says it too, of the grants it lists as good. One it marks replaced has a
// warning of its own: on the build the old server has it still lets calls through there, and
// on neither build it covers nothing.
func TestTheRosterNamesAServerOnAnotherBuildOfAPlugin(t *testing.T) {
	was, is := strings.Repeat("a", 64), strings.Repeat("b", 64)
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	here := func(ns string) (string, bool) { return is, ns == "weather" }
	now := time.Now()
	if err := session.Start(session.Record{ID: session.NewID(), Agent: "claude", Since: now, PID: 17188,
		Plugins: map[string]string{"weather": was}}); err != nil {
		t.Fatal(err)
	}
	warnings := func(digest string) []view.Error {
		t.Helper()
		if verr := core.Save([]core.Grant{
			{Target: "weather.set", Agent: "claude", Digest: digest, Issued: now, Expires: now.Add(time.Hour)},
		}); verr != nil {
			t.Fatal(verr)
		}
		held, verr := heldTable(plugin.SurfaceCLI, rosterOpts{}, here)
		if verr != nil {
			t.Fatal(verr)
		}
		return held.(view.Table).Warnings
	}
	got := warnings(is)
	if len(got) != 1 || got[0].Code != "core.grant.older.plugin" || !got[0].Advisory {
		t.Fatalf("warnings = %+v, want the one about the server's plugin, advisory", got)
	}
	if want := "1 server is open with another build of a plugin than a grant listed here is for, and it covers nothing there"; got[0].Message != want {
		t.Errorf("message = %q, want %q", got[0].Message, want)
	}
	if want := "reconnect the client: claude (pid 17188, weather)"; got[0].Hint != want {
		t.Errorf("hint = %q, want %q", got[0].Hint, want)
	}
	for digest, code := range map[string]string{
		was:                     "grant.artifact.open",
		strings.Repeat("c", 64): "grant.artifact.replaced",
	} {
		if got := warnings(digest); len(got) != 1 || got[0].Code != code {
			t.Errorf("a grant on the build %.1s… is warned of as %+v, want %s alone", digest, got, code)
		}
	}
}

// A server holds to the guard it started under and refuses every grant once that is gone or has
// another key, so a grant issued after a new passphrase was listed as good and let nothing
// through, with nothing beside it that said so.
func TestAGrantNamesTheServersThatRefuseEveryGrant(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	was := guard.ScryptWorkFactor
	guard.ScryptWorkFactor = 10
	t.Cleanup(func() { guard.ScryptWorkFactor = was })
	now := time.Now()
	for pid, r := range map[int]session.Record{
		17188: {Agent: "claude", Guard: "0a1b2c3d"},
		22451: {Agent: "cursor", Guard: "0a1b2c3d"},
		30001: {Agent: "claude", Guard: guard.Off},
		30002: {Agent: "claude"},
	} {
		r.ID, r.Since, r.PID = session.NewID(), now, pid
		if err := session.Start(r); err != nil {
			t.Fatal(err)
		}
	}
	grant := core.Grant{Target: "kv.get", Agent: "claude", Issued: now, Expires: now.Add(time.Hour)}
	want := view.Error{
		Code: "core.grant.other.guard",
		Message: "1 server is open that started under another grant guard than the one now, and it refuses every call " +
			"that needs a grant",
		Hint: "if you changed the guard, reconnect the client: claude (pid 17188); if you did not, something else did, " +
			"and `rta agent log` is where to look first",
		Advisory: true,
	}
	said := func(when string) {
		t.Helper()
		if got := IssuedOn(grant); !reflect.DeepEqual(got, []view.Error{want}) {
			t.Errorf("%s, a receipt says\n%+v, want\n%+v", when, got, want)
		}
	}
	said("with the guard off")
	if verr := core.Save([]core.Grant{grant}); verr != nil {
		t.Fatal(verr)
	}
	held, verr := heldTable(plugin.SurfaceCLI, rosterOpts{}, builtIn)
	if verr != nil {
		t.Fatal(verr)
	}
	if got := held.(view.Table).Warnings; len(got) != 1 || !reflect.DeepEqual(got[0], want) {
		t.Errorf("the roster says\n%+v, want\n%+v", got, want)
	}
	if _, verr := guard.Enable("another horse"); verr != nil {
		t.Fatal(verr)
	}
	said("under another key")
	// The guard's own answer has the way out of this one, and reconnecting before it changes nothing.
	if err := os.WriteFile(guard.Path(), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := IssuedOn(grant); len(got) != 0 {
		t.Errorf("with a guard that does not read, a receipt says %+v, want nothing of the servers", got)
	}
}

// A server on another build of rta was named as one grant was issued, and not as the grants of a
// role or of an environment were. It is said once, whatever is issued and wherever it is read:
// before, for the passphrase, and beside the grants, where the TUI shows an answer as a page that
// was "grant.issue done" in its footer.
func TestAnOlderServerIsSaidOnceOfGrantsIssuedTogether(t *testing.T) {
	want := view.Error{
		Code: "core.grant.older.server",
		Message: "1 server is open on another build of rta, and a server decides by the build it started with, " +
			"so a grant listed here can still be refused",
		Hint:     "reconnect the client: claude (pid 17188)",
		Advisory: true,
	}
	for name, values := range map[string]map[string]any{
		"a role":         {"role": "dev", "agent": "claude"},
		"an environment": {"profile": "staging", "agent": "claude"},
	} {
		t.Run(name, func(t *testing.T) {
			issue := bundleHandler
			if values["role"] != nil {
				configDir, _ := roleSetup(t)
				ownRole(t, configDir, "  dev:\n    grants:\n      - kv.get db-password\n      - kv.env\n")
				issue = func(req plugin.Request) (view.View, error) { return issueH(t.Context(), req) }
			} else {
				envSetup(t)
			}
			session.SetSelf("v0.22.0")
			t.Cleanup(func() { session.SetSelf("") })
			// The fixture's own says nothing of its build.
			open, err := session.List()
			if err != nil || len(open) != 1 {
				t.Fatalf("the open servers are %+v, %v", open, err)
			}
			if err := session.End(open[0].ID); err != nil {
				t.Fatal(err)
			}
			said := func(sf plugin.Surface, dry bool) []view.Error {
				t.Helper()
				v, err := issue(issueReq(values, dry, false).WithSurface(sf))
				if err != nil {
					t.Fatal(err)
				}
				return view.WarningsOf(v)
			}
			if got := said(plugin.SurfaceCLI, false); len(got) != 0 {
				t.Errorf("with no server open it warns %+v", got)
			}
			if err := session.Start(session.Record{ID: session.NewID(), Agent: "claude", Since: time.Now(), PID: 17188, Version: "v0.21.1"}); err != nil {
				t.Fatal(err)
			}
			for _, sf := range []plugin.Surface{plugin.SurfaceCLI, plugin.SurfaceTUI} {
				for _, dry := range []bool{true, false} {
					if got := said(sf, dry); !reflect.DeepEqual(got, []view.Error{want}) {
						t.Errorf("%s, dry run %v: it warns\n%+v, want\n%+v", sf, dry, got, want)
					}
				}
			}
			guardOn(t, "correct horse")
			listed := captureStderr(t, func() {
				if v, err := issue(issueReq(values, false, false)); err == nil {
					t.Errorf("issued without the passphrase: %v", v)
				}
			})
			if strings.Count(listed, "open on another build of rta") != 1 || !strings.Contains(listed, "claude (pid 17188)") {
				t.Errorf("before the passphrase it says\n%s", listed)
			}
		})
	}
}
