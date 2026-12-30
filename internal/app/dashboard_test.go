package app

import (
	"context"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// `rta dashboard add` and `rm` write the `add:` list `rta profile set` cannot,
// and refuse the shapes buildTiles would have dropped from the file without
// a word.

func TestDashboardAddWritesAnEntryAndTheTUIDrawsIt(t *testing.T) {
	run := session(t, setRegistry(t))
	if _, errOut, err := run("profile", "set", "prod", "--plugin", "db", "--set", "host=prod.internal"); err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	out, errOut, err := run("dashboard", "add", "db.status", "--profile", "prod", "--with", "dbname=shop")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	if !strings.Contains(out, "added db.status@prod") {
		t.Errorf("receipt = %q, want the key it added", out)
	}
	cfg := loadedConfig(t)
	if len(cfg.Dashboard.Add) != 1 {
		t.Fatalf("add = %v, want one entry", cfg.Dashboard.Add)
	}
	entry := cfg.Dashboard.Add[0]
	if entry.ID != "db.status" || entry.Profile != "prod" || entry.With["dbname"] != "shop" {
		t.Errorf("entry = %+v", entry)
	}
	list, _, err := run("dashboard", "list")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(list, "prod") || !strings.Contains(list, "added") {
		t.Errorf("list = %q, want the pinned tile and its source", list)
	}
}

// An option typed in another case runs as the declared spelling, and profile
// set writes it that way; dashboard add wrote it as typed, so the file and
// `dashboard list` showed a spelling the declaration does not have.
func TestDashboardAddWritesAnOptionTheWayItIsDeclared(t *testing.T) {
	run := session(t, setRegistry(t))
	if _, errOut, err := run("dashboard", "add", "db.status", "--with", "sslmode=REQUIRE"); err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	if add := loadedConfig(t).Dashboard.Add; len(add) != 1 || add[0].With["sslmode"] != "require" {
		t.Errorf("add = %+v, want sslmode written as require", add)
	}
}

// Adding the same tile twice replaces it: a script that runs on every boot
// leaves one tile, and the receipt says nothing changed when nothing did.
func TestDashboardAddIsIdempotentPerKey(t *testing.T) {
	run := session(t, setRegistry(t))
	if _, errOut, err := run("dashboard", "add", "db.status", "--with", "dbname=shop"); err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	out, _, err := run("dashboard", "add", "db.status", "--with", "dbname=shop")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "unchanged") {
		t.Errorf("a repeat was not reported as unchanged: %q", out)
	}
	out, _, err = run("dashboard", "add", "db.status", "--with", "dbname=other")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "updated db.status") {
		t.Errorf("a change was not reported as an update: %q", out)
	}
	if add := loadedConfig(t).Dashboard.Add; len(add) != 1 || add[0].With["dbname"] != "other" {
		t.Errorf("add = %v, want one entry carrying the new value", add)
	}
}

// A number and a list are read back from the file as YAML decodes them, a
// uint64 and a []any, and typed from the command line as an int and a
// []string. Compared as Go values the two never matched, so a repeat of a
// tile with either was "updated" and written on every run of a script that
// relies on the add being idempotent.
func TestDashboardAddOfANumberOrAListIsUnchangedTheSecondTime(t *testing.T) {
	reg := setRegistry(t)
	if err := reg.Register(plugin.Plugin{
		Name: "ps", Summary: "processes",
		Capabilities: []plugin.Capability{{
			ID: "ps.list", Summary: "list", Safety: plugin.Read,
			Inputs: []plugin.Field{
				{Name: "limit", Type: plugin.Int, Default: 10, Help: "rows"},
				{Name: "ports", Type: plugin.StringSlice, Help: "ports"},
			},
			Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "ok"}, nil },
		}},
	}); err != nil {
		t.Fatal(err)
	}
	run := session(t, reg)
	for _, args := range [][]string{
		{"--with", "limit=20"},
		{"--with", "ports=22", "--with", "ports=80"},
	} {
		add := append([]string{"dashboard", "add", "ps.list"}, args...)
		if _, errOut, err := run(add...); err != nil {
			t.Fatalf("%v %q", err, errOut)
		}
		before := fileText(t, config.Path())
		for _, dry := range []bool{true, false} {
			again := add
			if dry {
				again = append(slices.Clone(add), "--dry-run")
			}
			out, errOut, err := run(again...)
			if err != nil {
				t.Fatalf("%v %q", err, errOut)
			}
			if !strings.Contains(out, "unchanged") {
				t.Errorf("%v (dry run %v) was not reported as unchanged: %q", args, dry, out)
			}
		}
		if after := fileText(t, config.Path()); after != before {
			t.Errorf("%v: the repeat rewrote the file:\n%s\nwas:\n%s", args, after, before)
		}
	}
}

// A tile pinned to a profile is drawn through that profile on every refresh,
// so removing the profile leaves a tile that draws an error for good.
// Removing it said nothing of the tile, and doctor checked only that the
// tile's capability exists.
func TestATilePinnedToARemovedProfileIsNamedByRmAndByDoctor(t *testing.T) {
	reg := setRegistry(t)
	run := session(t, reg)
	if _, errOut, err := run("profile", "set", "prod", "--plugin", "db", "--set", "host=prod.internal"); err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	if _, errOut, err := run("dashboard", "add", "db.status", "--profile", "prod"); err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	takeDown := "`rta dashboard rm db.status --profile prod`"
	for _, dry := range []bool{true, false} {
		args := []string{"profile", "rm", "prod", "--yes"}
		if dry {
			args = append(args, "--dry-run")
		}
		out, errOut, err := run(args...)
		if err != nil {
			t.Fatalf("%v %q", err, errOut)
		}
		if !strings.Contains(out, "db.status@prod") || !strings.Contains(out, takeDown) {
			t.Errorf("dry run %v: the receipt does not name the tile left pinned to prod:\n%s", dry, out)
		}
	}

	warned := dashboardWarnings(reg)
	if len(warned) != 1 || !strings.Contains(warned[0], "db.status@prod") || !strings.Contains(warned[0], takeDown) {
		t.Errorf("doctor's dashboard rows = %q, want one naming the tile and the way to take it down", warned)
	}

	// A tile on the profile's own screen goes with the profile, which the
	// receipt says; it is not also one left behind with a command to take it
	// down. The dry run listed it as both while the real run did not, because
	// the real run's config had already lost the profile through a shared map.
	ownScreen := "profiles:\n  staging:\n    plugins:\n      db/orders:\n        set:\n          host: orders.internal\n" +
		"    dashboard:\n      add:\n      - id: db.status\n        profile: staging/orders\n"
	if err := os.WriteFile(config.Path(), []byte(ownScreen), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, dry := range []bool{true, false} {
		args := []string{"profile", "rm", "staging", "--yes"}
		if dry {
			args = append(args, "--dry-run")
		}
		out, errOut, err := run(args...)
		if err != nil {
			t.Fatalf("%v %q", err, errOut)
		}
		if !strings.Contains(out, "its own screen, 1 tile") || strings.Contains(out, "db.status@staging/orders") {
			t.Errorf("dry run %v: the receipt names a tile of the screen that goes as one left behind:\n%s", dry, out)
		}
	}
}

// Doctor names a tile whose `with:` gives an input its capability does not
// take, in the words the tile draws, since the tile no longer runs without
// the value: a warn for a refusal on screen, and none for a tile that runs.
func TestDoctorNamesATileGivingAnInputItsCapabilityDoesNotTake(t *testing.T) {
	reg := setRegistry(t)
	session(t, reg)
	file := "dashboard:\n  add:\n  - id: db.status\n    with:\n      dbnmae: orders\n  - id: db.status\n    with:\n      dbname: orders\n"
	if err := os.WriteFile(config.Path(), []byte(file), 0o600); err != nil {
		t.Fatal(err)
	}
	warned := dashboardWarnings(reg)
	if len(warned) != 1 || !strings.Contains(warned[0], `gives db.status "dbnmae", an input it does not take`) ||
		!strings.Contains(warned[0], `did you mean dbname?`) {
		t.Fatalf("doctor warned %q", warned)
	}
}

// dashboardWarnings is what doctor warns of the dashboard.
func dashboardWarnings(reg *registry.Registry) []string {
	var warned []string
	doctorDashboardTiles(reg, func(check, status, detail string) {
		if check == "dashboard" && status == "warn" {
			warned = append(warned, detail)
		}
	})
	return warned
}

// Doctor resolves a pinned tile the way the dashboard draws it. A bare name
// over several connections of the plugin is drawn as one panel per
// connection, and `dashboard add` accepts it for that reason; doctor asked
// Lookup of the bare name, which refuses it as a call that must say which,
// and warned of a working tile with the command that takes it down — a warn
// that fails `rta doctor --strict` on a correct config. A refusal that does
// not mean the profile is gone keeps its own remedy.
func TestDoctorResolvesAPinnedTileTheWayTheDashboardDrawsIt(t *testing.T) {
	reg := setRegistry(t)
	run := session(t, reg)
	for _, label := range []string{"one", "two"} {
		if _, errOut, err := run("profile", "set", "lab", "--plugin", "db/"+label, "--set", "host="+label+".internal"); err != nil {
			t.Fatalf("%v %q", err, errOut)
		}
	}
	if _, errOut, err := run("dashboard", "add", "db.status", "--profile", "lab"); err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	if warned := dashboardWarnings(reg); len(warned) != 0 {
		t.Errorf("doctor warns of a tile drawn as one panel per connection: %q", warned)
	}

	badTTL := "profiles:\n  lab:\n    ttl: forever\n    plugins:\n      db:\n        set:\n          host: lab.internal\n" +
		"dashboard:\n  add:\n  - id: db.status\n    profile: lab\n"
	if err := os.WriteFile(config.Path(), []byte(badTTL), 0o600); err != nil {
		t.Fatal(err)
	}
	warned := dashboardWarnings(reg)
	if len(warned) != 1 || !strings.Contains(warned[0], "not a duration") ||
		!strings.Contains(warned[0], "remove it for no deadline") || strings.Contains(warned[0], "dashboard rm") {
		t.Errorf("doctor's dashboard rows = %q, want the profile's own refusal with its own remedy", warned)
	}
}

// An ID that is no capability is refused with what it was near, in the words of the
// commands that name one elsewhere: explain, and doctor and the check of a tile the
// file states.
func TestDashboardAddSaysWhatAnUnknownCapabilityWasNear(t *testing.T) {
	reg, err := NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	run := session(t, reg)
	for id, want := range map[string]string{
		"sys.dsk":      "did you mean sys.disk",
		"pg.overview":  "",
		"zzzzz.qqqqqq": "rta explain",
	} {
		explained := capabilityNotFound(reg, id).Hint
		_, said, err := run("dashboard", "add", id)
		said = strings.Join(strings.Fields(said), " ")
		if refusedUnder(err) != "core.dashboard.unknown" || !strings.Contains(said, want) || !strings.HasSuffix(said, "HINT "+explained) {
			t.Errorf("`rta dashboard add %s` is refused under %q with %q, want the hint %q", id, refusedUnder(err), said, explained)
		}
	}
}

func TestDashboardAddRefusesWhatATileCannotBe(t *testing.T) {
	run := session(t, setRegistry(t))
	cases := []struct {
		name string
		args []string
		code string
	}{
		{"an unknown capability", []string{"nope.here"}, "core.dashboard.unknown"},
		{"a mutation", []string{"grant.allow"}, "core.dashboard.notread"},
		{"a profile nobody configured", []string{"db.status", "--profile", "ghost"}, "core.profile.unknown"},
		{"an input it does not declare", []string{"db.status", "--with", "colour=red"}, "core.dashboard.input.unknown"},
		{"a credential in plaintext", []string{"db.status", "--with", "password=hunter2"}, "core.dashboard.with.secret"},
		{"the profile as an input", []string{"db.status", "--with", "profile=prod"}, "core.dashboard.with.profile"},
		{"a value of the wrong type", []string{"db.status", "--with", "port=many"}, "core.dashboard.with.type"},
		// What every run would refuse, refused before it is written: a tile
		// with either would fail on each refresh with nobody watching.
		{"a number outside its range", []string{"db.status", "--with", "port=70000"}, "core.input.range"},
		{"a value outside its options", []string{"db.status", "--with", "sslmode=allow"}, "core.input.option"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, errOut, err := run(append([]string{"dashboard", "add"}, c.args...)...)
			if err == nil {
				t.Fatalf("accepted %v", c.args)
			}
			if !strings.Contains(errOut, c.code) {
				t.Errorf("refusal = %q, want %s", errOut, c.code)
			}
		})
	}
	if _, err := os.Stat(config.Path()); err == nil {
		t.Errorf("a refused add wrote %s", config.Path())
	}
}

// codec.jwt's token stopped being Required so a pipe could supply it, and
// `rta dashboard add codec.jwt` then wrote a tile answering "no token to
// read" on every refresh: a tile reads no pipe, `--with` refuses a
// credential, and no profile fills it. Refused as it was before, with a hint
// that does not send the reader to a `--with` refusing the same thing, and
// the card offers the command only with `--ask`, whose tile asks for the token.
// A capability that reveals a stored value is kept off the dashboard for what it
// hands over, and its card says that: kv.get's said "nothing is changed" and
// then "this mutates". One that changes something says it mutates.
func TestTheCardSaysWhyARevealIsNeverATile(t *testing.T) {
	reg, err := NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"kv.get": "reveals a stored value", "kv.rm": "mutates"} {
		c, ok := reg.Capability(id)
		if !ok {
			t.Fatalf("no %s in the built-ins", id)
		}
		if got := dashboardRow(reg, c).Value; !strings.HasSuffix(got, want) {
			t.Errorf("%s: card says %q, want it to end %q", id, got, want)
		}
	}
}

func TestDashboardAddRefusesACredentialATileCannotBeGiven(t *testing.T) {
	reg, err := NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	run := session(t, reg)
	for _, id := range []string{"codec.jwt", "codec.jwk"} {
		_, errOut, err := run("dashboard", "add", id, "--dry-run")
		if err == nil || !strings.Contains(errOut, "core.dashboard.needs") {
			t.Errorf("%s: err = %v, output %q; want core.dashboard.needs", id, err, errOut)
		}
		if strings.Contains(errOut, "--with") && !strings.Contains(errOut, "a tile cannot be given") {
			t.Errorf("%s: the hint points at --set: %q", id, errOut)
		}
		c, _ := reg.Capability(id)
		if got := dashboardRow(reg, c).Value; !strings.Contains(got, "only a tile that asks") {
			t.Errorf("%s: card says %q, want only a tile that asks", id, got)
		}
	}
	// And `--with token=…`, refused as a credential, is not sent on to a
	// profile's `secrets:`: no profile fills the token, and the `profile
	// set` that hint named is refused in turn.
	_, errOut, err := run("dashboard", "add", "codec.jwt", "--with", "token=abc", "--dry-run")
	if err == nil || !strings.Contains(errOut, "core.dashboard.with.secret") ||
		strings.Contains(errOut, "profile set") || !strings.Contains(errOut, "`rta codec jwt`") {
		t.Errorf("err = %v, output %q; want core.dashboard.with.secret naming the command, not a profile", err, errOut)
	}
}

// A credential a profile does fill is still pointed at one.
func TestDashboardAddPointsAFillableCredentialAtAProfile(t *testing.T) {
	run := session(t, setRegistry(t))
	_, errOut, err := run("dashboard", "add", "db.status", "--with", "password=hunter2")
	if err == nil || !strings.Contains(errOut, "--secret password=kv:") {
		t.Errorf("err = %v, output %q; want the profile's secrets: hint", err, errOut)
	}
}

func TestDashboardAddDryRunWritesNothing(t *testing.T) {
	run := session(t, setRegistry(t))
	out, errOut, err := run("dashboard", "add", "db.status", "--with", "dbname=shop", "--dry-run")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	if !strings.Contains(out, "would") {
		t.Errorf("dry run did not say would: %q", out)
	}
	if _, err := os.Stat(config.Path()); err == nil {
		t.Errorf("--dry-run wrote %s", config.Path())
	}
}

func TestDashboardRemoveTakesDownOneKeyAndNamesTheOthers(t *testing.T) {
	run := session(t, setRegistry(t))
	for _, p := range []string{"prod", "staging"} {
		if _, errOut, err := run("profile", "set", p, "--plugin", "db", "--set", "host="+p+".internal"); err != nil {
			t.Fatalf("%v %q", err, errOut)
		}
		if _, errOut, err := run("dashboard", "add", "db.status", "--profile", p); err != nil {
			t.Fatalf("%v %q", err, errOut)
		}
	}
	out, errOut, err := run("dashboard", "rm", "db.status", "--profile", "prod")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	if !strings.Contains(out, "rta dashboard add db.status --profile prod`") {
		t.Errorf("receipt = %q, want the way back to name the reference removed", out)
	}
	if add := loadedConfig(t).Dashboard.Add; len(add) != 1 || add[0].Profile != "staging" {
		t.Errorf("add = %v, want only the staging tile left", add)
	}
	_, errOut, err = run("dashboard", "rm", "db.status")
	if err == nil {
		t.Fatal("removing a tile that was never added succeeded")
	}
	if !strings.Contains(errOut, "core.dashboard.absent") || !strings.Contains(errOut, "db.status@staging") {
		t.Errorf("refusal = %q, want the code and the keys that are there", errOut)
	}
}

// A preview says what the run would do, as `config set --dry-run` does ("would
// set"): the dashboard's said "would have added", and hide's "would have hid".
func TestADashboardPreviewSaysWhatItWouldDo(t *testing.T) {
	reg, err := NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	run := session(t, reg)
	if _, errOut, err := run("dashboard", "add", "sys.mem"); err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	for args, want := range map[string]string{
		"dashboard add sys.cpu --dry-run":           "would add sys.cpu",
		"dashboard add sys.mem --width 2 --dry-run": "would update sys.mem",
		"dashboard rm sys.mem --dry-run":            "would remove sys.mem",
		"dashboard hide sys.overview --dry-run":     "would hide sys.overview",
	} {
		out, errOut, err := run(strings.Fields(args)...)
		if err != nil {
			t.Fatalf("%s: %v %q", args, err, errOut)
		}
		if !strings.Contains(out, want) || strings.Contains(out, "would have") {
			t.Errorf("`rta %s` = %q, want %q", args, out, want)
		}
	}
}

// A read of this machine runs at the host's pace and its receipt speaks of no
// connection: an added sys.cpu ran every thirty seconds beside sys.mem's five
// and was promised a panel per sys connection, because its one setting is an
// input a profile can fill.
func TestAnAddedReadOfThisMachineRunsAtTheHostsPace(t *testing.T) {
	reg, err := NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	run := session(t, reg)
	for _, id := range []string{"sys.cpu", "sys.disk", "sys.ps"} {
		out, errOut, err := run("dashboard", "add", id, "--dry-run")
		if err != nil {
			t.Fatalf("%s: %v %q", id, err, errOut)
		}
		if !strings.Contains(out, "every 5s") || strings.Contains(out, "connection") {
			t.Errorf("%s: receipt = %q, want every 5s and no connection", id, out)
		}
	}
}

// A profile holding several connections to the plugin expands: the receipt
// names every panel, and `list` shows each one. hide takes one panel down
// by its connection and unhide brings it back; an added tile is withdrawn,
// not hidden, and the refusal names the command.
func TestDashboardAddExpandsAndHideTakesOnePanelDown(t *testing.T) {
	run := session(t, setRegistry(t))
	for _, args := range [][]string{
		{"profile", "set", "prod", "--plugin", "db", "--set", "host=prod.internal"},
		{"profile", "set", "prod", "--plugin", "db/analytics", "--set", "host=analytics.prod.internal"},
	} {
		if _, errOut, err := run(args...); err != nil {
			t.Fatalf("%v %q", err, errOut)
		}
	}
	out, errOut, err := run("dashboard", "add", "db.status", "--profile", "prod")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	if !strings.Contains(out, "one panel per db connection") || !strings.Contains(out, "prod/analytics") {
		t.Errorf("receipt = %q, want the expansion named", out)
	}
	list, _, err := run("dashboard", "list", "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(list, "prod/analytics") || !strings.Contains(list, "one of several") {
		t.Errorf("list = %q, want both panels, marked as one of several", list)
	}

	if _, errOut, err := run("dashboard", "hide", "db.status", "--profile", "prod/analytics"); err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	if h := loadedConfig(t).Dashboard.Hidden; len(h) != 1 || h[0] != "db.status@prod/analytics" {
		t.Errorf("hidden = %v, want the panel's key", h)
	}
	list, _, _ = run("dashboard", "list", "-o", "json")
	if !strings.Contains(list, "hidden") {
		t.Errorf("list = %q, want the hidden panel marked", list)
	}
	if _, errOut, err := run("dashboard", "unhide", "db.status", "--profile", "prod/analytics"); err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	if h := loadedConfig(t).Dashboard.Hidden; len(h) != 0 {
		t.Errorf("hidden = %v, want it empty again", h)
	}

	_, errOut, err = run("dashboard", "hide", "db.status", "--profile", "ghost")
	if err == nil || !strings.Contains(errOut, "core.dashboard.absent") {
		t.Errorf("hiding a panel that is not on the dashboard: err=%v %q", err, errOut)
	}
	// An added tile that did not expand is withdrawn, not hidden: with the
	// expanding entry gone, the pinned one is the only panel of that key.
	for _, args := range [][]string{
		{"dashboard", "rm", "db.status", "--profile", "prod"},
		{"dashboard", "add", "db.status", "--profile", "prod/analytics"},
	} {
		if _, errOut, err := run(args...); err != nil {
			t.Fatalf("%v %q", err, errOut)
		}
	}
	_, errOut, err = run("dashboard", "hide", "db.status", "--profile", "prod/analytics")
	if err == nil || !strings.Contains(errOut, "core.dashboard.notautomatic") {
		t.Errorf("hiding an added tile must point at rm: err=%v %q", err, errOut)
	}
	_, errOut, err = run("dashboard", "unhide", "db.status", "--profile", "prod/analytics")
	if err == nil || !strings.Contains(errOut, "core.dashboard.nothidden") {
		t.Errorf("unhiding what is not hidden: err=%v %q", err, errOut)
	}
	// The automatic tile hides by its capability, as H does, and comes back.
	if _, errOut, err := run("dashboard", "hide", "db.status"); err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	if h := loadedConfig(t).Dashboard.Hidden; len(h) != 1 || h[0] != "db.status" {
		t.Errorf("hidden = %v, want the automatic tile's capability", h)
	}
	if _, errOut, err := run("dashboard", "unhide", "db.status"); err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
}

// A capability the automatic dashboard already shows is not added twice:
// bare, the add is refused and points at unhide when that is what was
// meant; with --span or --set, the entry takes the automatic tile's place.
func TestDashboardAddOfAnAutomaticTileIsRefusedOrTakesItsPlace(t *testing.T) {
	run := session(t, setRegistry(t))
	_, errOut, err := run("dashboard", "add", "db.status")
	if err == nil || !strings.Contains(errOut, "core.dashboard.automatic") {
		t.Fatalf("a bare add of the automatic tile: err=%v %q", err, errOut)
	}
	if _, errOut, err := run("dashboard", "hide", "db.status"); err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	if _, errOut, _ := run("dashboard", "add", "db.status"); !strings.Contains(errOut, "rta dashboard unhide db.status") {
		t.Errorf("refusal = %q, want the way back for a hidden tile", errOut)
	}
	out, errOut, err := run("dashboard", "add", "db.status", "--width", "6")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	if !strings.Contains(out, "in place of") {
		t.Errorf("receipt = %q, want it to say the entry takes the automatic tile's place", out)
	}
	list, _, err := run("dashboard", "list", "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	if rowsMentioning(t, list, "db.status") != 1 || !strings.Contains(list, "added") {
		t.Errorf("list = %q, want one db.status row, the added one", list)
	}
	out, errOut, err = run("dashboard", "rm", "db.status")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	if !strings.Contains(out, "rta dashboard add db.status --width 6`") {
		t.Errorf("receipt = %q, want the whole entry as the way back, since the bare add is refused", out)
	}
}

// With the switch on and the automatic tile expanded into that
// environment's connections, hide by the capability takes every panel
// down, as H on an automatic tile does.
func TestDashboardHideByCapabilityCoversAnExpandedAutomaticTile(t *testing.T) {
	run := session(t, setRegistry(t))
	for _, args := range [][]string{
		{"profile", "set", "prod", "--plugin", "db", "--set", "host=prod.internal"},
		{"profile", "set", "prod", "--plugin", "db/analytics", "--set", "host=analytics.prod.internal"},
		{"use", "prod"},
	} {
		if _, errOut, err := run(args...); err != nil {
			t.Fatalf("%v %q", err, errOut)
		}
	}
	list, _, err := run("dashboard", "list", "-o", "json")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(list, "prod/analytics") {
		t.Fatalf("list = %q, want the automatic tile expanded under prod", list)
	}
	if _, errOut, err := run("dashboard", "hide", "db.status"); err != nil {
		t.Fatalf("hiding the expanded automatic tile by its capability: %v %q", err, errOut)
	}
	if h := loadedConfig(t).Dashboard.Hidden; len(h) != 1 || h[0] != "db.status" {
		t.Errorf("hidden = %v, want the capability", h)
	}
	list, _, _ = run("dashboard", "list", "-o", "json")
	if strings.Count(list, "hidden") < 2 {
		t.Errorf("list = %q, want both panels hidden", list)
	}
}

func loadedConfig(t *testing.T) config.Config {
	t.Helper()
	cfg, err := config.LoadFile()
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}
