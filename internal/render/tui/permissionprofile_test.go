package tui

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/toolcall"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// environmentsOver is the config of an operator with one environment for each namespace.
func environmentsOver(namespaces ...string) config.Config {
	cfg := config.Config{Profiles: map[string]config.Profile{}}
	for _, ns := range namespaces {
		cfg.Profiles["for-"+ns] = config.Profile{Plugins: map[string]config.Connection{
			ns: {Set: map[string]any{"host": "db.example.org"}},
		}}
	}
	return cfg
}

// connectedModel is the catalogue of two database plugins and one that takes no
// connection, over the config.
func connectedModel(t *testing.T, cfg config.Config) (Model, *registry.Registry) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("RTA_CONFIG", filepath.Join(dir, "config.yaml"))
	t.Setenv("RTA_DATA_DIR", dir)
	if err := config.Write(cfg); err != nil {
		t.Fatal(err)
	}
	run := func(context.Context, plugin.Request) (view.View, error) { return view.Text{}, nil }
	own := plugin.Plugin{Name: "own", Summary: "takes no connection", Capabilities: []plugin.Capability{
		{ID: "own.read", Summary: "Read what is here", Safety: plugin.Read, Run: run},
		{ID: "own.write", Summary: "Write what is here", Safety: plugin.Write, Run: run},
	}}
	reg := registry.New()
	for _, p := range []plugin.Plugin{dbPlugin(), otherDBPlugin(), own} {
		if err := reg.Register(p); err != nil {
			t.Fatal(err)
		}
	}
	m, _ := New(reg, config.Dashboard{}, nil).Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	return m.(Model), reg
}

// permissionShown is the permission column of the row of a capability, as it is drawn.
func permissionShown(t *testing.T, m Model, id string) string {
	t.Helper()
	line := frameLineWith(t, plain(m.browseView()), " "+id+" ")
	_, after, _ := strings.Cut(line, id)
	words, _, _ := strings.Cut(strings.TrimLeft(after, " "), "  ")
	return words
}

// A read is free on the connection a plugin has by itself, and once a profile names one
// the gate refuses a call that does not say which, and asks a grant for the one it says
// (core.profile.required, grant.Required). So an operator who wrote a profile for their
// database was shown `read` beside every query, and told an agent can call it at once, by
// the column that is there to answer that. The words are the gate's for the config as it
// is, and the capabilities of a plugin no profile names keep theirs.
func TestAReadNeedsAGrantOnceAProfileNamesItsConnection(t *testing.T) {
	m, reg := connectedModel(t, environmentsOver("db"))
	m = press(t, m, "b")
	for _, c := range reg.Capabilities() {
		want := "read"
		switch {
		case c.Safety == plugin.Write:
			want = "write"
		case toolcall.TakesProfile(c, environmentsOver("db").ProfilesFor(plugin.Namespace(c.ID))):
			want = "read by grant"
		}
		if got := permissionShown(t, m, c.ID); got != want {
			t.Errorf("%s is %q with a profile for db, want %q", c.ID, got, want)
		}
	}
	if got := permissionShown(t, m, "db.status"); got != "read by grant" {
		t.Fatalf("premise: a call to db.status has to name a profile, and it is %q", got)
	}

	// The line above the bar says which grant: one for the capability alone covers no call
	// that names a profile.
	for id, want := range map[string]string{
		"db.status":  "status  ·  read · an agent needs a grant for the profile it names",
		"db2.status": "read · an agent can call it at once",
		"own.write":  "write · an agent needs a grant you issue first",
	} {
		if line := strings.TrimRight(lineAboveTheBar(selecting(t, m, id)), " "); !strings.HasSuffix(line, want) {
			t.Errorf("the line for %s is %q, want it to end with %q", id, line, want)
		}
	}
}

// The search box says the same of the same row.
func TestTheSearchSaysAReadNeedsAGrantOnceAProfileNamesItsConnection(t *testing.T) {
	m, _ := connectedModel(t, environmentsOver("db"))
	found := searchingFor(t, m, "status")
	for id, want := range map[string]string{"db.status": "read by grant", "db2.status": "read"} {
		line := strings.TrimRight(frameLineWith(t, plain(found.View().Content), " "+id+"  "), " │↓")
		if !strings.HasSuffix(line, "  "+want) {
			t.Errorf("the row of %s is %q, want it to end with %q", id, line, want)
		}
	}
}

// A profile written or removed while the TUI is open reaches the words with the next
// refresh, and a file that does not read leaves them as they were: the gate refuses every
// call to a plugin that takes a connection then, and none has become free.
func TestThePermissionWordsFollowTheProfilesInTheFile(t *testing.T) {
	m, _ := connectedModel(t, config.Config{})
	if got := permissionShown(t, m, "db.status"); got != "read" {
		t.Fatalf("with no profile db.status is %q", got)
	}
	if err := config.Write(environmentsOver("db")); err != nil {
		t.Fatal(err)
	}
	m.syncTiles()
	if got := permissionShown(t, m, "db.status"); got != "read by grant" {
		t.Errorf("db.status is %q after a profile was written for it", got)
	}
	m.noteConnected(stamps{err: context.Canceled})
	if got := permissionShown(t, m, "db.status"); got != "read by grant" {
		t.Errorf("db.status is %q once the file does not read", got)
	}
	if err := config.Write(environmentsOver("db2")); err != nil {
		t.Fatal(err)
	}
	m.syncTiles()
	if a, b := permissionShown(t, m, "db.status"), permissionShown(t, m, "db2.status"); a != "read" || b != "read by grant" {
		t.Errorf("db.status is %q and db2.status %q after the profile moved from one to the other", a, b)
	}
}
