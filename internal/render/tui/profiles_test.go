package tui

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	teatest "github.com/charmbracelet/x/exp/teatest/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/pluginhost"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// profileModel builds a model over dbPlugin with the given config on disk.
func profileModel(t *testing.T, cfg config.Config) Model {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("RTA_CONFIG", filepath.Join(dir, "config.yaml"))
	t.Setenv("RTA_DATA_DIR", dir)
	if err := config.Write(cfg); err != nil {
		t.Fatal(err)
	}
	reg := registry.New()
	if err := reg.Register(dbPlugin()); err != nil {
		t.Fatal(err)
	}
	m := New(reg, config.Dashboard{}, nil)
	m.plugins = pluginRows(reg, config.Dashboard{}, nil)
	m.profiles = m.profileRows()
	m.width, m.height = 100, 40
	return m
}

// applySwitch runs the switch's binding the way the update loop does: syncActive
// hands back a command, the command resolves off the loop, and the message it
// returns is what installs the values. Driven by hand here so a test asserts
// against the state a real session actually reaches.
func applySwitch(t *testing.T, m *Model) {
	t.Helper()
	cmd := m.syncActive()
	if cmd == nil {
		return
	}
	msg, ok := cmd().(boundMsg)
	if !ok {
		t.Fatalf("binding a switch produced %T, want boundMsg", cmd())
	}
	m.bound = msg.bound
	m.active = msg.name
}

// conn is one plugin entry, the shape almost every fixture here needs.
func conn(set map[string]any) config.Connection { return config.Connection{Set: set} }

func twoProfileConfig() config.Config {
	return config.Config{Profiles: map[string]config.Profile{
		"staging": {
			Note:    "shared",
			Plugins: map[string]config.Connection{"db": conn(map[string]any{"host": "staging.internal"})},
		},
		"prod": {
			Plugins: map[string]config.Connection{"db": conn(map[string]any{"host": "prod.internal"})},
		},
	}}
}

// The pane lists what is configured, which plugins each one covers, and which
// one is switched on.
func TestProfilesPaneListsEnvironments(t *testing.T) {
	m := profileModel(t, twoProfileConfig())
	if len(m.profiles) != 2 {
		t.Fatalf("rows = %d, want 2", len(m.profiles))
	}
	m.mode = modeProfiles
	out := m.profilesView()
	for _, want := range []string{"STAGING", "PROD", "db", "shared"} {
		if !strings.Contains(out, want) {
			t.Errorf("pane does not show %q:\n%s", want, out)
		}
	}
}

// The empty pane teaches the grant that lets an agent reach a profile as this
// screen's reader makes it — grant.allow, found in the catalogue and filled in
// — where it spelled `rta grant allow pg --profile … --ttl 1h`, a command line
// for a terminal the person had just left.
func TestTheEmptyProfilesPaneNamesTheGrantAsTheTUICallsIt(t *testing.T) {
	m := profileModel(t, config.Config{})
	m.mode = modeProfiles
	out := plain(m.profilesView())
	if !strings.Contains(out, "grant.allow target=pg profile=proj1-staging ttl=1h") ||
		strings.Contains(out, "rta grant allow") {
		t.Errorf("the empty pane names the grant as:\n%s", out)
	}
}

// One environment spans several plugins, and the pane says so rather than
// picking one to name.
func TestAnEnvironmentShowsEveryPluginItCovers(t *testing.T) {
	m := profileModel(t, config.Config{Profiles: map[string]config.Profile{
		"proj1-staging": {Plugins: map[string]config.Connection{
			"db":  conn(map[string]any{"host": "staging.internal"}),
			"db2": conn(map[string]any{"host": "other.internal"}),
		}},
	}})
	row := m.profiles[0]
	if got := len(row.conns); got != 2 {
		t.Fatalf("conns = %d, want 2", got)
	}
	if got := profileCovers(row); !strings.Contains(got, "db") || !strings.Contains(got, "db2") {
		t.Errorf("covers line = %q, want both plugins", got)
	}
}

// `u` switches this machine to an environment, and pressing it again switches
// off.
//
// A toggle rather than a one-way switch: the pane is where somebody looks to
// find out what they are in, so it has to be where they can leave — and leaving
// is the fast path that matters, because while an environment is on, agents may
// reach that one and nothing else.
func TestUseSwitchesOnAndOff(t *testing.T) {
	m := profileModel(t, twoProfileConfig())
	// Rows are sorted, so 0 is "prod".
	if got := m.profiles[0].name; got != "prod" {
		t.Fatalf("first row = %q, want prod", got)
	}
	if flash := m.useSelectedProfile(); !strings.Contains(flash, "switched to prod") {
		t.Errorf("flash = %q", flash)
	}
	if got := profile.Active(); got != "prod" {
		t.Errorf("active = %q, want prod", got)
	}
	m.profiles = m.profileRows() // as the key does after every press
	if flash := m.useSelectedProfile(); !strings.Contains(flash, "switched off") {
		t.Errorf("second press did not switch off: %q", flash)
	}
	if got := profile.Active(); got != "" {
		t.Errorf("active = %q, want nothing switched on", got)
	}
}

// A profile carrying `ttl:` brings its own deadline to every switch.
//
// The deadline lives with the profile because the profile is what knows how
// dangerous it is: a deadline that has to be remembered is one that gets
// forgotten exactly when it matters.
func TestAProfileTTLGivesTheSwitchADeadline(t *testing.T) {
	m := profileModel(t, config.Config{Profiles: map[string]config.Profile{
		"prod": {TTL: "1h", Plugins: map[string]config.Connection{
			"db": conn(map[string]any{"host": "prod.internal"}),
		}},
	}})
	if flash := m.useSelectedProfile(); !strings.Contains(flash, "for 1h") {
		t.Errorf("flash = %q, want the window named", flash)
	}
	sel := profile.LoadSelection()
	if sel.Until == nil {
		t.Fatal("a profile with ttl was switched on with no deadline")
	}
	if left, _ := sel.Left(time.Now()); left < 50*time.Minute || left > time.Hour {
		t.Errorf("left = %v, want about an hour", left)
	}

	// And it lapses on its own, without anything running.
	past := time.Now().Add(-time.Minute)
	if verr := profile.SaveSelection(profile.Selection{Active: "prod", Until: &past}); verr != nil {
		t.Fatal(verr)
	}
	if got := profile.Active(); got != "" {
		t.Errorf("active = %q after the deadline passed, want nothing", got)
	}
}

// An environment that cannot resolve cannot be switched to.
//
// Switching to one would leave every later command failing with a message about
// a connection the operator believes they chose deliberately.
func TestAnInvalidProfileCannotBeSwitchedTo(t *testing.T) {
	m := profileModel(t, config.Config{Profiles: map[string]config.Profile{
		"broken": {Plugins: map[string]config.Connection{
			"nosuchplugin": conn(map[string]any{"host": "x"}),
		}},
	}})
	if m.profiles[0].valid() {
		t.Fatal("a profile naming an unregistered plugin was reported valid")
	}
	if flash := m.useSelectedProfile(); !strings.Contains(flash, "cannot be used") {
		t.Errorf("flash = %q, want a refusal", flash)
	}
	if got := profile.Active(); got != "" {
		t.Errorf("active = %q, want nothing switched on", got)
	}
}

// Editing an environment writes back its own keys and nothing else in the file.
func TestEditingAProfileKeepsTheRestOfTheFile(t *testing.T) {
	cfg := twoProfileConfig()
	cfg.Output = "yaml"
	cfg.Plugins = map[string]map[string]any{"db": {"host": "base.internal"}}
	m := profileModel(t, cfg)

	next, _ := m.startProfileForm("staging")
	nm := next.(Model)
	*nm.form.bindings[profileNoteField] = "edited note"
	_, _ = nm.saveProfileForm()

	onDisk, err := config.LoadFile()
	if err != nil {
		t.Fatal(err)
	}
	if got := onDisk.Profiles["staging"].Note; got != "edited note" {
		t.Errorf("note = %q, want the edited value", got)
	}
	if got := onDisk.Profiles["staging"].Plugins["db"].Set["host"]; got != "staging.internal" {
		t.Error("editing the note emptied the plugins block")
	}
	if _, still := onDisk.Profiles["prod"]; !still {
		t.Error("editing one profile deleted another")
	}
	if onDisk.Output != "yaml" || onDisk.Plugins["db"]["host"] != "base.internal" {
		t.Errorf("editing a profile rewrote the rest of the file: %+v", onDisk)
	}
}

// Editing one plugin's connection must not silently drop its credential.
//
// The two are edited by different forms on purpose, so the form that does not
// collect `secrets:` has to carry it through — otherwise changing a host
// repoints the connection and unsets its password in one keystroke.
func TestEditingAConnectionKeepsItsCredentialMapping(t *testing.T) {
	m := profileModel(t, config.Config{Profiles: map[string]config.Profile{
		"staging": {Plugins: map[string]config.Connection{
			"db": {
				Set:     map[string]any{"host": "staging.internal"},
				Secrets: map[string]string{"password": "kv:staging-db"},
			},
		}},
	}})
	m.profileOpen = "staging"
	next, _ := m.startConnForm("db")
	nm := next.(Model)
	*nm.form.bindings[profileSetPrefix+"host"] = "moved.internal"
	_, _ = nm.saveConnForm()

	onDisk, err := config.LoadFile()
	if err != nil {
		t.Fatal(err)
	}
	got := onDisk.Profiles["staging"].Plugins["db"]
	if got.Secrets["password"] != "kv:staging-db" {
		t.Errorf("secrets = %v, want the mapping carried through", got.Secrets)
	}
	if got.Set["host"] != "moved.internal" {
		t.Errorf("host = %v, want the edited value", got.Set["host"])
	}
}

// Renaming moves the row and takes the switch with it.
//
// The switch, because it also bounds agents: a selection naming a profile that
// no longer exists would refuse every agent call against a name nothing can
// look up.
func TestRenamingAProfileMovesTheSwitch(t *testing.T) {
	m := profileModel(t, twoProfileConfig())
	if verr := profile.SaveSelection(profile.Selection{Active: "staging"}); verr != nil {
		t.Fatal(verr)
	}
	next, _ := m.startProfileForm("staging")
	nm := next.(Model)
	*nm.form.bindings[profileNameField] = "staging-2"
	_, _ = nm.saveProfileForm()

	onDisk, err := config.LoadFile()
	if err != nil {
		t.Fatal(err)
	}
	if _, old := onDisk.Profiles["staging"]; old {
		t.Error("the old name is still in the file after a rename")
	}
	renamed, ok := onDisk.Profiles["staging-2"]
	if !ok {
		t.Fatalf("the renamed profile is missing: %+v", onDisk.Profiles)
	}
	if renamed.Plugins["db"].Set["host"] != "staging.internal" {
		t.Errorf("a rename emptied the plugins block: %+v", renamed)
	}
	if got := profile.Active(); got != "staging-2" {
		t.Errorf("active = %q — a rename left the switch naming a profile that is gone", got)
	}
}

// Deleting an environment revokes the grants that named it.
//
// A grant for a profile that no longer exists authorizes nothing — Lookup
// refuses the name — so leaving it is a row in `rta grant list` that reads
// like access and is not.
func TestDeletingAProfileRevokesItsGrants(t *testing.T) {
	m := profileModel(t, twoProfileConfig())
	now := time.Now()
	if verr := grant.Save([]grant.Grant{
		{Target: "db", Profile: "prod", Issued: now, Expires: now.Add(time.Hour)},
		{Target: "db", Profile: "staging", Issued: now, Expires: now.Add(time.Hour)},
	}); verr != nil {
		t.Fatal(verr)
	}
	flash := m.deleteSelectedProfile() // row 0 is prod
	if !strings.Contains(flash, "deleted profile prod") {
		t.Errorf("flash = %q", flash)
	}
	if !strings.Contains(flash, "revoked 1 grant") {
		t.Errorf("flash does not mention the revoked grant: %q", flash)
	}
	left, verr := grant.Load()
	if verr != nil {
		t.Fatal(verr)
	}
	if len(left) != 1 || left[0].Profile != "staging" {
		t.Errorf("grants left = %+v, want only staging's", left)
	}
}

// The picker offers the environments that cover this plugin, plus the base
// configuration — and offers nothing when there is nothing to choose.
func TestThePickerOffersConfiguredEnvironments(t *testing.T) {
	m := profileModel(t, twoProfileConfig())
	c := dbPlugin().Capabilities[0]

	f := m.profilePicker(c, "")
	if f == nil {
		t.Fatal("no picker offered for a capability with two configured environments")
	}
	if f.Options[0] != profileNoneLabel {
		t.Errorf("options = %v, want the base configuration first", f.Options)
	}
	// The entry that states a connection for one call ends the list wherever a
	// forward has an input to fill (adhoc.go).
	if len(f.Options) != 4 || f.Options[3] != adHocPickLabel {
		t.Errorf("options = %v, want base + two profiles + the entry that states a connection", f.Options)
	}

	// Nothing configured: base, and the connection one can state — a question
	// with two answers, which is why it is still asked.
	empty := profileModel(t, config.Config{})
	f = empty.profilePicker(c, "")
	if f == nil || len(f.Options) != 2 || f.Options[1] != adHocPickLabel {
		t.Errorf("nothing configured offered %+v, want base and the ad hoc entry", f)
	}

	// A capability no forward can fill has nothing to state a connection for,
	// and with nothing configured nothing to pick either.
	cfg := adHocModel(t, configOnlyPlugin())
	if f := cfg.profilePicker(cfg.reg.Capabilities()[0], ""); f != nil {
		t.Errorf("a picker was offered with nothing to pick: %v", f.Options)
	}
}

// An invalid environment is left out of the picker: an entry that can only fail
// is worse than an absent one.
func TestThePickerLeavesOutBrokenEnvironments(t *testing.T) {
	m := profileModel(t, config.Config{Profiles: map[string]config.Profile{
		"good":   {Plugins: map[string]config.Connection{"db": conn(map[string]any{"host": "a"})}},
		"broken": {Plugins: map[string]config.Connection{"db": conn(map[string]any{"nosuchkey": "b"})}},
	}})
	f := m.profilePicker(dbPlugin().Capabilities[0], "")
	if f == nil {
		t.Fatal("no picker offered")
	}
	for _, o := range f.Options {
		if o == "broken" {
			t.Errorf("a profile that cannot resolve was offered: %v", f.Options)
		}
	}
}

// The dashboard header says where this session is, because every tile below it
// is showing that environment and every command run from it lands there.
func TestTheDashboardHeaderNamesTheSwitchedOnEnvironment(t *testing.T) {
	m := profileModel(t, twoProfileConfig())
	if got := m.activeBadge(); got != "" {
		t.Errorf("badge = %q with nothing switched on", got)
	}
	m.useSelectedProfile() // prod
	applySwitch(t, &m)
	if got := m.activeBadge(); !strings.Contains(got, "prod") {
		t.Errorf("badge = %q, want it to name prod", got)
	}
	if !strings.Contains(plain(m.dashboardView()), "prod") {
		t.Error("the dashboard header does not say which environment is switched on")
	}
}

// **The colour appears on the badge and nowhere else**, which is the whole of
// what makes it safe to hand an operator an arbitrary hex: a red production
// environment marks the one label that says which environment it is, and never
// a row that says ok.
//
// Green is what an unmarked environment keeps. It says "something is switched
// on", which is all rta knows about one nobody marked.
func TestTheHeaderBadgeTakesTheEnvironmentsOwnColourWhenItHasOne(t *testing.T) {
	m := Model{active: "shop-prod"}

	unmarked := m.paintBadge("shop-prod")
	if !strings.Contains(unmarked, "●") {
		t.Errorf("an unmarked environment lost the bullet it has always had: %q", plain(unmarked))
	}

	m.activeColor = "#FF6B7A"
	marked := m.paintBadge("shop-prod")
	if !strings.Contains(plain(marked), "shop-prod") {
		t.Errorf("the badge lost the name it exists to show: %q", plain(marked))
	}
	if marked == unmarked {
		t.Error("a marked environment painted exactly what an unmarked one does")
	}
	// The filled block replaces the bullet rather than joining it: two markers
	// for one fact is how a header stops being glanceable.
	if strings.Contains(marked, "●") {
		t.Errorf("the badge kept the bullet as well as the fill: %q", plain(marked))
	}
}

// **Under NO_COLOR the badge is not a bare word.** A marked environment's badge
// is a filled block, and with the fill stripped "prod" read as the text of the
// header beside it — less marked than an unmarked environment's bullet. The
// brackets are what the command line already prints in that case, from the one
// function (theme.Mark) both draw it with.
func TestTheHeaderBadgeKeepsItsBracketsWhereTheTerminalHasNoColour(t *testing.T) {
	m := Model{active: "shop-prod", noColor: true}
	for _, color := range []string{"#FF6B7A", ""} {
		m.activeColor = color
		if got := plain(m.paintBadge("shop-prod")); !strings.Contains(got, "[ shop-prod ]") {
			t.Errorf("with colour %q and none to draw it in, the badge is %q, want it bracketed", color, got)
		}
	}
	m.activeColor, m.noColor = "#FF6B7A", false
	if got := plain(m.paintBadge("shop-prod")); strings.Contains(got, "[") {
		t.Errorf("a terminal with colour got brackets as well as the fill: %q", got)
	}
}

// The switched-on environment reaches the tiles, or the dashboard is quietly
// answering a question about somewhere else.
func TestTilesRunAgainstTheSwitchedOnEnvironment(t *testing.T) {
	m := profileModel(t, twoProfileConfig())
	c := dbPlugin().Capabilities[0]
	if name, _, _, _ := m.profileFor(c); name != "" {
		t.Errorf("a tile was bound to %q with nothing switched on", name)
	}
	m.useSelectedProfile() // prod
	applySwitch(t, &m)
	name, filled, _, _ := m.profileFor(c)
	if name != "prod" {
		t.Fatalf("tile profile = %q, want prod", name)
	}
	if filled["host"] != "prod.internal" {
		t.Errorf("tile values = %v, want the environment's host", filled)
	}
}

// D1. A capability the environment names, whose bind failed — a locked
// secrets store is the ordinary way, since bindCmd runs off the update loop
// where no passphrase can be asked for — must refuse, not read as an
// environment silent about that plugin. Silent is what every caller here
// reads as "run against the base configuration", so before this fix a
// broken pg binding ran every pg tile, and any interactive pg call made
// while the binding was active, against localhost — with the header badge
// still reading the environment's name throughout.
func TestABrokenBindingRefusesRatherThanFallingBackToTheBaseConnection(t *testing.T) {
	m := profileModel(t, twoProfileConfig())
	m.useSelectedProfile() // prod
	applySwitch(t, &m)
	c := dbPlugin().Capabilities[0]

	failure := view.Errorf("core.secrets.locked", "the store is locked")
	m.bound[c.ID] = envBind{err: failure}

	if name, filled, _, verr := m.profileFor(c); verr != failure || name != "" || filled != nil {
		t.Errorf("profileFor = (%q, %v, err=%v), want (\"\", nil, %v)", name, filled, verr, failure)
	}

	if _, _, _, verr := m.resolveProfile(c, map[string]any{}); verr != failure {
		t.Errorf("resolveProfile's verr = %v, want the recorded failure — an interactive call would "+
			"have run against the base connection under the environment's own badge", verr)
	}

	// profileSeed takes a different route on purpose (Ambient, not Fill: a
	// form never shows a secret's value, so the failed reveal is not a
	// reason to seed it as if no environment were switched on either) —
	// but it must take that route by falling through, not by reading the
	// failed entry's empty values as a real, if unprofiled, answer.
	name, _, conn := m.profileSeed(c, m.active)
	if name != "prod" {
		t.Errorf("profileSeed = %q, want prod — the fallback exists precisely so the box and the "+
			"picker still agree while the secret itself stays unrevealed", name)
	}
	if conn.Set["host"] != "prod.internal" {
		t.Errorf("profileSeed's connection = %+v, want prod's own host — read straight from the "+
			"failed entry's empty values instead of falling through", conn)
	}
}

// A command started before the binding lands still reaches the environment.
//
// The bind runs off the update loop so switching does not freeze the app, and
// a person can start a command inside that window. The quiet answer — "nothing
// bound, so no profile" — is the wrong one: the call would reach the plugin's
// base connection while the header says staging, which is the whole failure
// profiles exist to prevent.
func TestACommandInsideTheBindWindowStillReachesTheEnvironment(t *testing.T) {
	m := profileModel(t, twoProfileConfig())
	m.useSelectedProfile() // prod
	m.active, m.bound = "prod", nil

	c := dbPlugin().Capabilities[0]
	name, filled, _, verr := resolvedRun(m, c, map[string]any{})
	if verr != nil {
		t.Fatal(verr)
	}
	if name != "prod" {
		t.Fatalf("profile = %q, want prod — the call would have gone to the base connection", name)
	}
	if filled["host"] != "prod.internal" {
		t.Errorf("values = %v, want the environment's host", filled)
	}
}

// A binding that lands after the environment has moved on is dropped.
//
// Two ways it can move, and the second is the one that used to get through.
// Flipping twice in a second must not leave the first environment's values
// installed under the second one's name — and *editing* the environment
// already switched on must not let the bind started before the edit win over
// the one started after it, which name comparison could never have caught
// because both binds carry the same name.
func TestALateBindingForAnOldEnvironmentIsDropped(t *testing.T) {
	stale := map[string]envBind{"db.list": {values: map[string]any{"host": "prod.internal"}}}

	t.Run("another environment", func(t *testing.T) {
		m := profileModel(t, twoProfileConfig())
		m.active, m.boundStamp = "staging", environmentStamp("staging")
		next, _ := m.Update(boundMsg{name: "prod", stamp: environmentStamp("prod"), bound: stale})
		if got := next.(Model).bound; got != nil {
			t.Errorf("bound = %v — a stale bind was installed under the current name", got)
		}
	})

	t.Run("the same environment, edited", func(t *testing.T) {
		m := profileModel(t, twoProfileConfig())
		before := environmentStamp("prod")
		m.active, m.boundStamp = "prod", before

		// The edit, through the same writer the profiles pane uses.
		cfg, err := config.LoadFile()
		if err != nil {
			t.Fatal(err)
		}
		conn := cfg.Profiles["prod"].Plugins["db"]
		conn.Set = map[string]any{"host": "prod-2.internal"}
		cfg.Profiles["prod"].Plugins["db"] = conn
		if err := config.Write(cfg); err != nil {
			t.Fatal(err)
		}
		m.boundStamp = environmentStamp("prod")
		if m.boundStamp == before {
			t.Fatal("editing the environment did not change its stamp, so nothing here can be proven")
		}
		next, _ := m.Update(boundMsg{name: "prod", stamp: before, bound: stale})
		if got := next.(Model).bound; got != nil {
			t.Errorf("bound = %v — a bind from before the edit was installed after it", got)
		}
	})
}

// The plugin editor is built from the inventory, so the inventory has to be
// loaded before somebody can reach the editor.
//
// Opening the profiles pane without passing through the plugins pane first used
// to reach an editor with no fields and nothing to complete.
func TestOpeningTheProfilesPaneLoadsThePluginInventory(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("RTA_CONFIG", filepath.Join(dir, "config.yaml"))
	t.Setenv("RTA_DATA_DIR", dir)
	if err := config.Write(twoProfileConfig()); err != nil {
		t.Fatal(err)
	}
	reg := registry.New()
	if err := reg.Register(dbPlugin()); err != nil {
		t.Fatal(err)
	}
	m := New(reg, config.Dashboard{}, nil)
	m.width, m.height = 100, 40
	if len(m.plugins) != 0 {
		t.Fatalf("the inventory was already loaded, so this proves nothing")
	}
	m.selected = 1
	opened := press(t, m, "f")
	if len(opened.plugins) == 0 {
		t.Fatal("the profiles pane opened without the inventory its editor is built from")
	}
	if len(opened.installedPlugins()) == 0 {
		t.Error("the plugin field has nothing to complete from")
	}
}

// One bind opens the store once per entry, not once per capability.
//
// Fill fetches per capability and `pg` has six of them, while every fetch
// unlocks the store — measured at ~0.5s of scrypt on this machine. Without the
// memo, switching to an environment with one mapped credential cost three
// seconds of key derivation to learn the same six-character string six times.
// Failures are memoised too: a store that cannot be opened will not open on the
// fourth try, and retrying costs another derivation to find that out.
func TestOneBindOpensTheStoreOncePerEntry(t *testing.T) {
	calls := map[string]int{}
	read := memoRead(func(ref string) (string, *view.Error) {
		calls[ref]++
		if ref == "missing" {
			return "", view.Errorf("kv.notfound", "no entry")
		}
		return "value-of-" + ref, nil
	})
	for range 6 {
		if got, _ := read("db-password"); got != "value-of-db-password" {
			t.Fatalf("memoised reader answered %q", got)
		}
		if _, verr := read("missing"); verr == nil {
			t.Fatal("a memoised failure came back as a success")
		}
	}
	if calls["db-password"] != 1 || calls["missing"] != 1 {
		t.Errorf("opened the store %d/%d times, want once each", calls["db-password"], calls["missing"])
	}
}

// Both panes open from the dashboard and come back, through the real loop.
func TestTheProfilesPanesOpenFromTheDashboard(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("RTA_CONFIG", filepath.Join(dir, "config.yaml"))
	t.Setenv("RTA_DATA_DIR", dir)
	if err := config.Write(twoProfileConfig()); err != nil {
		t.Fatal(err)
	}
	reg := registry.New()
	if err := reg.Register(dbPlugin()); err != nil {
		t.Fatal(err)
	}
	tm := newTestModel(t, New(reg, config.Dashboard{}, nil),
		teatest.WithInitialTermSize(100, 40))
	tm.Send(tea.KeyPressMsg{Code: tea.KeyDown})
	tm.Send(tea.KeyPressMsg{Code: 'f', Text: "f"})
	waitFor(t, tm, "STAGING")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEnter})
	waitFor(t, tm, "host=prod.internal")
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEscape})
	tm.Send(tea.KeyPressMsg{Code: tea.KeyEscape})
	tm.Send(tea.KeyPressMsg{Code: 'q', Text: "q"})
	tm.WaitFinished(t)
}

// The reported bug, end to end: an environment edited while it is switched on
// has to reach both the screen and the next command, without quitting.
//
// The cache key used to be the environment's *name*, which is the one thing
// about an environment that does not change when its meaning does. So
// switching to an environment resolved it once and nothing resolved it again:
// a form opened afterwards showed the host, endpoint or region as it stood at
// the switch, and — the half that had no symptom — the command ran against it
// too. Relaunching was the only way out.
func TestEditingTheSwitchedOnEnvironmentTakesEffectWithoutRestarting(t *testing.T) {
	m := profileModel(t, twoProfileConfig())
	if verr := profile.SaveSelection(profile.Selection{Active: "prod"}); verr != nil {
		t.Fatal(verr)
	}
	applySwitch(t, &m)

	c := dbPlugin().Capabilities[0]
	if _, filled, _, _ := resolvedRun(m, c, map[string]any{}); filled["host"] != "prod.internal" {
		t.Fatalf("the switch did not take: %v", filled)
	}

	// The edit, exactly as the profiles pane makes it: load, change, write.
	cfg, err := config.LoadFile()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Profiles["prod"].Plugins["db"] = conn(map[string]any{"host": "prod-2.internal"})
	if err := config.Write(cfg); err != nil {
		t.Fatal(err)
	}

	// One refresh tick later — no keystroke, no relaunch, nothing that knows
	// an edit happened.
	applySwitch(t, &m)

	name, filled, _, verr := resolvedRun(m, c, map[string]any{})
	if verr != nil {
		t.Fatal(verr)
	}
	if name != "prod" {
		t.Fatalf("profile = %q, want prod", name)
	}
	if filled["host"] != "prod-2.internal" {
		t.Errorf("the command would run against %v — the edit did not reach it", filled)
	}
	// And the form seeded from it, which is the half the operator could see.
	_, seeded, _ := m.profileSeed(c, "prod")
	if seeded["host"] != "prod-2.internal" {
		t.Errorf("the form would open on %v — the screen and the call disagree", seeded)
	}
}

// Only when something actually moved. The stamp is read on every refresh tick,
// and a tick that re-bound an unchanged environment would spend a second of
// scrypt every five for nothing.
func TestAnUnchangedEnvironmentDoesNotRebind(t *testing.T) {
	m := profileModel(t, twoProfileConfig())
	if verr := profile.SaveSelection(profile.Selection{Active: "prod"}); verr != nil {
		t.Fatal(verr)
	}
	applySwitch(t, &m)

	for i := 0; i < 3; i++ {
		if cmd := m.syncActive(); cmd != nil {
			t.Fatalf("tick %d re-bound an environment nothing had changed", i)
		}
	}
	// A write that leaves the environment saying the same thing is not a
	// change either: the stamp describes what it states, not when it was
	// written.
	cfg, err := config.LoadFile()
	if err != nil {
		t.Fatal(err)
	}
	if err := config.Write(cfg); err != nil {
		t.Fatal(err)
	}
	if cmd := m.syncActive(); cmd != nil {
		t.Error("rewriting the file unchanged re-bound the environment")
	}
}

// A run started between two refresh ticks is exact, not merely five seconds
// out of date. Editing an environment and pressing enter a second later is an
// ordinary sequence, and the five seconds between refreshes were five seconds
// of the previous connection.
func TestARunBetweenTicksSeesTheEdit(t *testing.T) {
	m := profileModel(t, twoProfileConfig())
	if verr := profile.SaveSelection(profile.Selection{Active: "prod"}); verr != nil {
		t.Fatal(verr)
	}
	applySwitch(t, &m)

	cfg, err := config.LoadFile()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Profiles["prod"].Plugins["db"] = conn(map[string]any{"host": "prod-2.internal"})
	if err := config.Write(cfg); err != nil {
		t.Fatal(err)
	}

	// No tick, no screen transition, nothing that knows an edit happened —
	// the state a session is in one second after saving.
	c := dbPlugin().Capabilities[0]
	name, filled, _, verr := resolvedRun(m, c, map[string]any{})
	if verr != nil {
		t.Fatal(verr)
	}
	if name != "prod" {
		t.Fatalf("profile = %q, want prod", name)
	}
	if filled["host"] != "prod-2.internal" {
		t.Errorf("the command ran against %v — a cached bind outlived what it described", filled)
	}
	if seeded := mustSeed(t, m, c); seeded["host"] != "prod-2.internal" {
		t.Errorf("the form would open on %v", seeded)
	}
}

func mustSeed(t *testing.T, m Model, c plugin.Capability) map[string]any {
	t.Helper()
	_, seeded, _ := m.profileSeed(c, "prod")
	return seeded
}

// An environment that is no longer switched on stops supplying its
// connection, whether the deadline lapsed or somebody switched off elsewhere.
//
// The stamp answers "does this binding still describe what the environment
// says" and cannot answer "is that environment still in force": both of those
// change the *selection* and touch no profile. Selection.Until documents
// itself as enforced on every read, and a command deciding which server it
// reaches is a read — so without this a production activation went on
// handing out its credentials after it expired, for as long as the session
// stayed off the dashboard, which is where the tick that would have noticed
// lives.
func TestALapsedEnvironmentStopsSupplyingItsConnection(t *testing.T) {
	c := dbPlugin().Capabilities[0]

	t.Run("the deadline lapsed", func(t *testing.T) {
		m := profileModel(t, twoProfileConfig())
		if verr := profile.SaveSelection(profile.Selection{Active: "prod"}); verr != nil {
			t.Fatal(verr)
		}
		applySwitch(t, &m)
		if _, filled, _, _ := resolvedRun(m, c, map[string]any{}); filled["host"] != "prod.internal" {
			t.Fatalf("the switch did not take: %v", filled)
		}

		past := time.Now().Add(-time.Minute)
		if verr := profile.SaveSelection(profile.Selection{Active: "prod", Until: &past}); verr != nil {
			t.Fatal(verr)
		}
		if got := profile.Active(); got != "" {
			t.Fatalf("the fixture did not lapse: profile.Active() = %q", got)
		}
		name, filled, _, verr := resolvedRun(m, c, map[string]any{})
		if verr != nil {
			t.Fatal(verr)
		}
		if name != "" || filled != nil {
			t.Errorf("an expired activation still supplied %q %v", name, filled)
		}
	})

	t.Run("switched off from another terminal", func(t *testing.T) {
		m := profileModel(t, twoProfileConfig())
		if verr := profile.SaveSelection(profile.Selection{Active: "prod"}); verr != nil {
			t.Fatal(verr)
		}
		applySwitch(t, &m)
		if verr := profile.SaveSelection(profile.Selection{}); verr != nil {
			t.Fatal(verr)
		}
		if name, filled, _, _ := m.resolveProfile(c, map[string]any{}); name != "" || filled != nil {
			t.Errorf("`rta use --off` elsewhere still supplied %q %v", name, filled)
		}
		// And the form agrees, or the screen and the call part company in the
		// other direction — boxes showing production's host over a run that
		// correctly went nowhere near it. Through pickedProfile, because that
		// is what decides a form's environment when nobody picked one; an
		// explicit pick is a different question and still wins.
		on := m.pickedProfile(c, nil)
		if on != "" {
			t.Errorf("a form would open on %q after it was switched off", on)
		}
		if _, seeded, _ := m.profileSeed(c, on); seeded != nil {
			t.Errorf("a form still opened on a switched-off environment: %v", seeded)
		}
	})
}

// A command must never be sent to the plugin's base connection because a
// cache lookup happened twice and the file moved in between. Running silently
// somewhere else is the failure this whole path exists to prevent.
func TestAConfigWriteMidResolveDoesNotUnprofileTheCall(t *testing.T) {
	m := profileModel(t, twoProfileConfig())
	if verr := profile.SaveSelection(profile.Selection{Active: "prod"}); verr != nil {
		t.Fatal(verr)
	}
	applySwitch(t, &m)

	// The shape of the race, made deterministic: the environment's text
	// changes between what would have been the two lookups.
	cfg, err := config.LoadFile()
	if err != nil {
		t.Fatal(err)
	}
	cfg.Profiles["prod"].Plugins["db"] = conn(map[string]any{"host": "prod-2.internal"})
	if err := config.Write(cfg); err != nil {
		t.Fatal(err)
	}

	c := dbPlugin().Capabilities[0]
	name, filled, _, verr := resolvedRun(m, c, map[string]any{})
	if verr != nil {
		t.Fatal(verr)
	}
	if name != "prod" {
		t.Fatalf("profile = %q — the call went out unprofiled", name)
	}
	if filled["host"] != "prod-2.internal" {
		t.Errorf("values = %v, want the environment as it now stands", filled)
	}
}

// `d` deletes nothing on its own: it arms a question in the footer, and only
// `y` answers it. This pane once removed a whole environment — config entry,
// active switch and every grant naming it — on that single keypress, one row
// mispick away from the navigation keys, while a Destructive capability's
// form stops for an explicit confirmation stage.
func TestDeleteAsksBeforeRemovingAProfile(t *testing.T) {
	m := profileModel(t, twoProfileConfig())
	m.mode = modeProfiles

	m = press(t, m, "d")
	if m.armedDelete != "prod" { // row 0 is prod
		t.Fatalf("armedDelete = %q, want prod", m.armedDelete)
	}
	onDisk, err := config.LoadFile()
	if err != nil {
		t.Fatal(err)
	}
	if len(onDisk.Profiles) != 2 {
		t.Fatalf("d alone already changed the file: %+v", onDisk.Profiles)
	}
	bar := plain(m.profileFooter())
	if !strings.Contains(bar, "delete profile prod") || !strings.Contains(bar, "cancels") {
		t.Errorf("armed footer does not name what y would do: %q", bar)
	}

	m = press(t, m, "y")
	if m.armedDelete != "" {
		t.Errorf("armedDelete = %q after firing, want empty", m.armedDelete)
	}
	onDisk, err = config.LoadFile()
	if err != nil {
		t.Fatal(err)
	}
	if _, still := onDisk.Profiles["prod"]; still || len(onDisk.Profiles) != 1 {
		t.Errorf("profiles on disk = %+v, want only staging", onDisk.Profiles)
	}
}

// Any key that is not `y` disarms, and is spent doing so: a cancel that also
// moved the cursor or left the pane would make the safe answer do something.
// Swallowing is also what freezes the selection between the two presses, so
// what `y` deletes is exactly what the bar named.
func TestAnyOtherKeyCancelsAnArmedDelete(t *testing.T) {
	m := profileModel(t, twoProfileConfig())
	m.mode = modeProfiles
	m = press(t, m, "d")
	m = press(t, m, "j")
	if m.armedDelete != "" {
		t.Errorf("armedDelete = %q, want disarmed", m.armedDelete)
	}
	if m.profileSel != 0 {
		t.Errorf("the cancelling key also moved the cursor, to row %d", m.profileSel)
	}
	if m.mode != modeProfiles {
		t.Errorf("the cancelling key also changed screens, to %v", m.mode)
	}
	onDisk, err := config.LoadFile()
	if err != nil {
		t.Fatal(err)
	}
	if len(onDisk.Profiles) != 2 {
		t.Errorf("a cancelled delete changed the file: %+v", onDisk.Profiles)
	}
	if bar := plain(m.profileFooter()); strings.Contains(bar, "cancels") {
		t.Errorf("footer still shows the armed question: %q", bar)
	}
}

// The same gate, one level down: removing one plugin from an environment.
func TestDeleteAsksBeforeRemovingAConnection(t *testing.T) {
	m := profileModel(t, twoProfileConfig())
	m.profileOpen = "staging"
	m.mode = modeProfilePlugins

	m = press(t, m, "d")
	if m.armedDelete != "db" {
		t.Fatalf("armedDelete = %q, want db", m.armedDelete)
	}
	bar := plain(m.footerFor(modeProfilePlugins))
	if !strings.Contains(bar, "remove db from staging") {
		t.Errorf("armed footer does not name what y would do: %q", bar)
	}

	m = press(t, m, "y")
	onDisk, err := config.LoadFile()
	if err != nil {
		t.Fatal(err)
	}
	if got := onDisk.Profiles["staging"].Plugins; len(got) != 0 {
		t.Errorf("staging still has %+v after a confirmed remove", got)
	}
}

// An environment naming a plugin that is installed and not approved is told
// so, as `rta profile list` and `rta use` tell it — not that the plugin is
// missing. A rebuild is what produces this, since trust is keyed on the
// digest, and "not a registered plugin" sends the operator to reinstall
// something that is on disk and waiting on `rta plugin trust`. The pane
// asked with the bare registry, which cannot tell the two apart.
func TestAnEnvironmentNamingAnUnapprovedPluginSaysSo(t *testing.T) {
	m := profileModel(t, config.Config{Profiles: map[string]config.Profile{
		"staging": {Plugins: map[string]config.Connection{
			"db":                  conn(map[string]any{"host": "staging.internal"}),
			"vaulty@1a2b3c4d5e6f": {},
		}},
	}})
	m.untrusted = []pluginhost.Untrusted{{Name: "vaulty", Path: "/bin/rta-plugin-vaulty", Digest: "1a2b3c4d5e6f"}}
	m.profiles = m.profileRows()
	const want = "installed and has not been run"
	if got := m.profiles[0].problem; !strings.Contains(got, want) {
		t.Errorf("%q, want it to say %q", got, want)
	}
}

// cachePlugin reads a numbered database from 0 to 15, so a profile's `set:`
// can name one no capability takes.
func cachePlugin() plugin.Plugin {
	run := func(context.Context, plugin.Request) (view.View, error) { return view.Text{}, nil }
	return plugin.Plugin{Name: "cache", Summary: "a cache with numbered databases",
		Capabilities: []plugin.Capability{{
			ID: "cache.get", Summary: "get", Safety: plugin.Read, Run: run,
			Inputs: []plugin.Field{{Name: "db", Type: plugin.Int, Default: 0, Min: 0, Max: 15,
				Config: "db", Help: "the database number"}},
		}}}
}

// What `rta profile list`, `rta profile show` and `rta doctor` say about an
// environment that works and not as written, the panes say too: a `set:`
// number outside every reader's range, which each capability runs with its
// own nearest bound instead, and a colour that paints nothing. Both panes
// called such an environment ok and said nothing else, so `set: db: 20`
// read database 15 from a screen that had no word against it.
func TestTheProfilePanesSayWhatRunsOtherwiseThanWritten(t *testing.T) {
	m := profileModel(t, config.Config{Profiles: map[string]config.Profile{
		"cache-prod": {Note: "the shared cache",
			Plugins: map[string]config.Connection{"cache": conn(map[string]any{"db": 20})}},
		"tinted": {Color: "red",
			Plugins: map[string]config.Connection{"db": conn(map[string]any{"host": "x"})}},
	}})
	if err := m.reg.Register(cachePlugin()); err != nil {
		t.Fatal(err)
	}
	m.profiles = m.profileRows()
	for _, row := range m.profiles {
		if !row.valid() {
			t.Fatalf("%s: %s — a note is not a reason to refuse the environment", row.name, row.problem)
		}
	}

	m.mode = modeProfiles
	out := plain(m.profilesView())
	for _, want := range []string{
		"cache: `set: db` is outside what every capability reading it takes",
		"has color red, which is not a colour",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("the environments pane does not say %q:\n%s", want, out)
		}
	}
	if got := strings.Count(out, "warn"); got != 2 {
		t.Errorf("%d environments marked warn, want both:\n%s", got, out)
	}

	m.profileOpen, m.mode = "cache-prod", modeProfilePlugins
	out = plain(m.connsView())
	for _, want := range []string{"warn", "write a value from 0 to 15",
		"`set: db` is outside what every capability reading it takes"} {
		if !strings.Contains(out, want) {
			t.Errorf("the plugins pane does not say %q:\n%s", want, out)
		}
	}
}

// paneText is a pane read as the sentence it holds: the border and the
// indentation dropped and every line joined to the next, so a note that wraps is
// found as it was written.
func paneText(pane string) string {
	var words []string
	for _, line := range strings.Split(pane, "\n") {
		words = append(words, strings.Fields(strings.Trim(line, "│"))...)
	}
	return strings.Join(words, " ")
}

// The reason for `warn` is the one thing that says why, and both panes cut it at
// their edge — at 120 columns and at 220 — where the clause that says what to
// write instead was. A row with a note takes the lines the note needs, under what
// it qualifies, and a row with none is as tall as it ever was.
func TestAWarnRowsReasonIsReadWholeOnBothProfilePanes(t *testing.T) {
	m := profileModel(t, config.Config{Profiles: map[string]config.Profile{
		"cache-prod": {Note: "the shared cache",
			Plugins: map[string]config.Connection{"cache": conn(map[string]any{"db": 20})}},
		"plain": {Note: "the quiet one",
			Plugins: map[string]config.Connection{"db": conn(map[string]any{"host": "x"})}},
	}})
	if err := m.reg.Register(cachePlugin()); err != nil {
		t.Fatal(err)
	}
	m.profiles = m.profileRows()
	var warn profileRow
	for _, row := range m.profiles {
		if row.name == "cache-prod" {
			warn = row
		}
	}
	if len(warn.note) < 100 || len(warn.conns) != 1 || len(warn.conns[0].note) < 100 {
		t.Fatalf("the test needs a note longer than a pane is wide: %q and %+v", warn.note, warn.conns)
	}

	for _, width := range []int{120, 80, 60, 40} {
		m.width, m.height = width, 40
		m.mode = modeProfiles
		if out := paneText(plain(m.profilesView())); !strings.Contains(out, warn.note) {
			t.Errorf("width %d: the environments pane cuts the reason:\n%s\nwant %q whole", width, plain(m.profilesView()), warn.note)
		}
		if out := plain(m.profilesView()); !strings.Contains(out, "the quiet one") {
			t.Errorf("width %d: an environment with no warning lost the operator's own note:\n%s", width, out)
		}

		m.profileOpen, m.mode = "cache-prod", modeProfilePlugins
		out := paneText(plain(m.connsView()))
		if !strings.Contains(out, warn.conns[0].note) {
			t.Errorf("width %d: the plugins pane cuts the reason:\n%s\nwant %q whole", width, plain(m.connsView()), warn.conns[0].note)
		}
		if !strings.Contains(out, "no credential needed") {
			t.Errorf("width %d: the note took the line that says where the credentials come from:\n%s", width, plain(m.connsView()))
		}
		m.profileOpen = ""
	}

	inner := 80 - 4
	for _, row := range m.profiles {
		got := profileBands([]profileRow{row})[0].height(inner)
		if want := bandHeight; row.note == "" && got != want {
			t.Errorf("%s has no note and is %d lines tall, want the %d every band had", row.name, got, want)
		}
		if row.note != "" && got <= bandHeight {
			t.Errorf("%s has a note and is %d lines tall, want more than %d", row.name, got, bandHeight)
		}
	}
}

// A band is no longer a fixed three lines, so the window is a walk over what the
// bands draw: the one selected is on screen with the whole of its note, from the
// first to the last, and the count in the border says which of them are.
func TestTheProfilesPaneScrollsByTheLinesItDrawsWhenABandIsTaller(t *testing.T) {
	m := profileModel(t, config.Config{})
	note := func(name string) string {
		return "the reason for " + name + " is a sentence long enough to take several lines of a narrow pane"
	}
	for _, name := range []string{"env-a", "env-b", "env-c", "env-d", "env-e", "env-f"} {
		row := profileRow{name: name}
		if name == "env-b" || name == "env-d" || name == "env-f" {
			row.note = note(name)
		}
		m.profiles = append(m.profiles, row)
	}
	m.width, m.height, m.mode = 60, 15, modeProfiles
	if got, want := m.profileBodyHeight(modeProfiles), 11; got != want {
		t.Fatalf("the body is %d lines, want %d, which holds three plain bands and not six", got, want)
	}

	for sel, row := range m.profiles {
		m.profileSel = sel
		m.clampProfileScroll(m.profileBodyHeight(modeProfiles))
		out := plain(m.profilesView())
		if !strings.Contains(out, strings.ToUpper(row.name)) {
			t.Errorf("env %d selected and its band is not on screen (scroll %d):\n%s", sel, m.profileScroll, out)
		}
		if row.note != "" && !strings.Contains(paneText(out), row.note) {
			t.Errorf("env %d selected and its note is not whole on screen (scroll %d):\n%s", sel, m.profileScroll, out)
		}
		if lines := strings.Count(out, "\n") + 1; lines > m.height {
			t.Errorf("env %d selected and the pane is %d lines on a %d-line terminal", sel, lines, m.height)
		}
	}
	// The end of the list is reached with the window full, not with the last
	// band alone above dead space.
	m.profileSel = len(m.profiles) - 1
	m.clampProfileScroll(m.profileBodyHeight(modeProfiles))
	out := plain(m.profilesView())
	if !strings.Contains(out, "ENV-F") || !strings.Contains(out, "ENV-E") || !strings.Contains(out, "of 6") {
		t.Errorf("the last band is alone, or the border does not count the list:\n%s", out)
	}
}

// The renderer cleans a band's name and nothing under it, because the detail
// lines arrive styled. What those lines quote from the config file has to be
// cleaned before it is styled: a ttl, an entry's key or a `secrets:`
// reference holding ESC [2J cleared the screen from inside the pane, by way
// of the problem naming it or the credential line and form note naming the
// reference.
func TestTheProfilePanesDrawWhatTheFileSaysClean(t *testing.T) {
	clearScreen := string(rune(0x1b)) + "[2J"
	m := profileModel(t, config.Config{Profiles: map[string]config.Profile{
		"staging": {TTL: "1h" + clearScreen,
			Plugins: map[string]config.Connection{"db": conn(map[string]any{"host": "x"})}},
		"prod": {Plugins: map[string]config.Connection{
			"db/a" + clearScreen: conn(map[string]any{"host": "x"}),
			"vaulty":             {Secrets: map[string]string{"token": "kv:prod" + clearScreen}},
		}},
	}})
	if err := m.reg.Register(credentialPlugin()); err != nil {
		t.Fatal(err)
	}
	m.profiles = m.profileRows()

	m.mode = modeProfiles
	if out := m.profilesView(); strings.Contains(out, clearScreen) {
		t.Errorf("the environments pane drew the ttl's escape raw:\n%q", out)
	}
	m.profileOpen, m.mode = "prod", modeProfilePlugins
	if out := m.connsView(); strings.Contains(out, clearScreen) {
		t.Errorf("the plugins pane drew an entry key or a reference raw:\n%q", out)
	}

	c, _ := m.reg.Capability("vaulty.get")
	refs := map[string]config.SecretRef{"token": {Input: "token", Scheme: "kv", Ref: "prod" + clearScreen}}
	if note := environmentNote(c, c.Inputs[0], nil, "prod", refs); strings.Contains(note, clearScreen) {
		t.Errorf("a form box's note quoted the reference raw: %q", note)
	}
}

// A profile just made is the one the cursor is on. The list is sorted, so a
// new name lands wherever it falls and the cursor stayed on the row it was on:
// enter, the next step of making an environment useful, then opened another.
func TestTheCursorFollowsAProfileJustSaved(t *testing.T) {
	m := profileModel(t, twoProfileConfig())
	m.profileSel = 0
	next, _ := m.startProfileForm("")
	nm := next.(Model)
	*nm.form.bindings[profileNameField] = "zeta"
	saved, _ := nm.saveProfileForm()
	sm := saved.(Model)
	if sm.profileSel >= len(sm.profiles) || sm.profiles[sm.profileSel].name != "zeta" {
		t.Errorf("the cursor is on row %d of %d, not on zeta", sm.profileSel, len(sm.profiles))
	}
}
