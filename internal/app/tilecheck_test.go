package app

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// misspelledTiles names what is no capability in each of the lists a screen has, on
// each of the three screens a file can state, beside entries that are right and
// entries of plugins this machine does not have.
const misspelledTiles = `dashboard:
  add:
  - id: db.staus
  - id: db.status
  - id: kube.overview
    profile: prod
  hidden: [db.satus, grant.list, redis.overview]
  order:
  - db.status@prod
  - db.stats@prod
  - kube.overview@prod
  views:
    ops:
      tiles:
      - id: db.status
      - id: dbstatus
profiles:
  staging:
    plugins:
      db:
        set:
          host: staging.internal
    dashboard:
      add:
      - id: grant.allow
`

// checkRows is what `rta config check` lists: the line, the key and the problem.
func checkRows(t *testing.T, run func(args ...string) (string, string, error)) [][]string {
	t.Helper()
	out, errOut, _ := run("config", "check", "-o", "json")
	var table struct {
		Rows [][]string `json:"rows"`
	}
	if err := json.Unmarshal([]byte(out), &table); err != nil {
		t.Fatalf("%v\n%s%s", err, out, errOut)
	}
	return table.Rows
}

// The check named no tile that draws nothing, and passed a file whose dashboard was
// missing what it stated. Each is named with its key, its line and what the id was near.
func TestConfigCheckNamesAnIDOfAScreenThatIsNoCapability(t *testing.T) {
	run := session(t, setRegistry(t))
	if err := os.WriteFile(config.Path(), []byte(misspelledTiles), 0o600); err != nil {
		t.Fatal(err)
	}
	unknown := func(id string) string {
		return `unknown capability "` + id + `" — did you mean db.status?`
	}
	want := [][]string{
		{"3", "dashboard.add[0].id", "tile db.staus draws nothing: " + unknown("db.staus")},
		{"7", "dashboard.hidden[0]", "hidden db.satus hides nothing: " + unknown("db.satus")},
		{"10", "dashboard.order[1]", "order db.stats@prod places nothing: " + unknown("db.stats")},
		{"16", "dashboard.views.ops.tiles[1].id", "tile dbstatus (view ops) draws nothing: unknown capability \"dbstatus\" — did you mean db.status or grant.guard.status?"},
		{"25", "profiles.staging.dashboard.add[0].id", "tile grant.allow (view staging) draws nothing: grant.allow is not a read, " +
			"and a tile runs on a timer with no confirmation — only a read can be a tile — `rta explain grant.allow` names its safety class"},
	}
	got := checkRows(t, run)
	if !slices.EqualFunc(got, want, slices.Equal) {
		t.Errorf("the check lists\n%s\nwant\n%s", rowLines(got), rowLines(want))
	}
	if _, _, err := run("config", "check"); ExitCode(err) != 1 {
		t.Errorf("exit %d, want 1", ExitCode(err))
	}
	// The ID it was near ends the sentence, which is what a terminal of eighty columns
	// cut off.
	onATerminal(t)
	drawn, _, _ := run("config", "check")
	if n := strings.Count(drawn, ".status?"); n != 4 {
		t.Errorf("four lines are near an ID that ends in status and %d say so whole:\n%s", n, drawn)
	}
}

func rowLines(rows [][]string) string {
	lines := make([]string, len(rows))
	for i, r := range rows {
		lines[i] = strings.Join(r, " | ")
	}
	return strings.Join(lines, "\n")
}

// Doctor and the check name what a screen states and is no capability in one set of
// words: the doctor says every sentence the check does, and besides them the tiles of
// a plugin this machine does not have, which is no fault of the file.
func TestDoctorAndTheCheckSayTheSameOfATileThatDrawsNothing(t *testing.T) {
	reg := setRegistry(t)
	run := session(t, reg)
	if err := os.WriteFile(config.Path(), []byte(misspelledTiles), 0o600); err != nil {
		t.Fatal(err)
	}
	warned := dashboardWarnings(reg)
	checked := checkRows(t, run)
	for _, row := range checked {
		if !slices.Contains(warned, row[2]) {
			t.Errorf("the check says %q and doctor does not:\n%s", row[2], strings.Join(warned, "\n"))
		}
	}
	missing := slices.DeleteFunc(slices.Clone(warned), func(line string) bool {
		return slices.ContainsFunc(checked, func(row []string) bool { return row[2] == line })
	})
	if len(missing) != 1 || !strings.HasPrefix(missing[0], "tile kube.overview draws nothing: ") {
		t.Errorf("besides what the check says, doctor says\n%s\nwant the tile of the plugin that is not here, and "+
			"nothing of a line that hides or places one", strings.Join(missing, "\n"))
	}
}

// A capability this rta refuses is declared by the plugin that is there, and its tile
// says so where it is drawn. The file has it right.
func TestConfigCheckPassesATileOfARefusedCapability(t *testing.T) {
	repinSession(t)
	reg, _ := partly(t)
	text := "dashboard:\n  add:\n  - id: demo.thing.wipe\n  hidden: [demo.thing.wipe]\n"
	if problems := configProblems(reg, config.Path(), []byte(text)); len(problems) != 0 {
		t.Errorf("the check says %+v", problems)
	}
}

// tileRegistry is setRegistry beside `app`, whose reads take a namespace as their scope,
// need an input no file can fill, and read a credential only a caller has.
func tileRegistry(t *testing.T) *registry.Registry {
	t.Helper()
	reg := setRegistry(t)
	run := func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "ran"}, nil }
	namespace := plugin.Field{Name: "namespace", Type: plugin.String, Config: "namespace", Help: "namespace"}
	if err := reg.Register(plugin.Plugin{Name: "app", Summary: "app", Capabilities: []plugin.Capability{
		{ID: "app.list", Summary: "list", Safety: plugin.Read, Run: run, Scope: "namespace", Inputs: []plugin.Field{namespace,
			{Name: "context", Type: plugin.String, Config: "context", Local: true, Help: "context"}}},
		{ID: "app.make", Summary: "make", Safety: plugin.Write, Run: run, Inputs: []plugin.Field{namespace}},
		{ID: "app.show", Summary: "show", Safety: plugin.Read, Run: run, Inputs: []plugin.Field{
			{Name: "name", Type: plugin.String, Required: true, Help: "name"}}},
		{ID: "app.decode", Summary: "decode", Safety: plugin.Read, Run: run, Inputs: []plugin.Field{
			{Name: "token", Type: plugin.Secret, Piped: true, Help: "token"}}},
		{ID: "app.login", Summary: "login", Safety: plugin.Read, Run: run, Inputs: []plugin.Field{
			{Name: "password", Type: plugin.Secret, Required: true, Local: true, EnvFallback: true, Help: "password"}}},
	}}); err != nil {
		t.Fatal(err)
	}
	return reg
}

// brokenTiles is a file with a tile for each thing that is refused where the tile is drawn,
// on the three screens a file states, beside tiles that are right. Its credential is put
// in by the test.
const brokenTiles = `dashboard:
  tiles:
  - id: db.status
    with: {port: 70000}
  - id: db.status
    with:
      sslmode: allow
  - id: db.status
    with: {tls: "yes"}
  - id: db.status
    with: {prot: 5433}
  - id: db.status
    with:
      password: CREDENTIAL
  - id: app.show
  - id: app.show
    with: {name: ""}
  - id: app.decode
  - id: db.status
    with: {port: 5433, sslmode: REQUIRE}
  - id: app.show
    with: {name: web}
  views:
    ops:
      add:
      - id: db.status
        profile: prdo
      - id: db.status
        profile: prod/analytisc
      - id: db.status
        profile: apps
      - id: app.show
        profile: apps
        with: {name: web}
      - id: app.list
        profile: apps
        with: {namespace: billing}
      - id: app.list
        profile: apps
      - id: db.status
        profile: prod
      - id: app.list
        profile: apps
        with: {namespace: web}
profiles:
  prod:
    plugins:
      db: {set: {host: prod.internal}}
      db/analytics: {set: {host: analytics.internal}}
  apps:
    plugins:
      app: {only: {namespace: [web, shop]}}
    dashboard:
      add:
      - id: app.login
      - id: app.list
        with: {cluster: one}
`

// writeBrokenTiles makes brokenTiles the config file, and answers its text.
func writeBrokenTiles(t *testing.T) string {
	t.Helper()
	text := strings.ReplaceAll(brokenTiles, "CREDENTIAL", strings.Join([]string{"hunter", "2"}, ""))
	if err := os.WriteFile(config.Path(), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	return text
}

// A tile that would draw a refusal on every refresh passed the check, and the refusal was
// read by whoever opened that screen. Each is named with its key, its line and what the
// tile would say, and a tile that runs is not.
func TestConfigCheckNamesATileThatWouldDrawARefusal(t *testing.T) {
	run := session(t, tileRegistry(t))
	text := writeBrokenTiles(t)
	want := [][]string{
		{"4", "dashboard.tiles[0].with.port", "tile db.status draws an error: `db.status` takes a whole number from 1 to 65535 for the tile's `port`, not 70000"},
		{"7", "dashboard.tiles[1].with.sslmode", "tile db.status draws an error: `db.status` takes one of disable, require for the tile's `sslmode`, not \"allow\""},
		{"9", "dashboard.tiles[2].with.tls", "tile db.status draws an error: `db.status` takes true or false for the tile's `tls`, not text"},
		{"11", "dashboard.tiles[3].with.prot", "tile db.status draws an error: the tile's `with:` gives db.status \"prot\", an input it does not take — did you mean port?"},
		{"14", "dashboard.tiles[4].with.password", "tile db.status: \"password\" is a credential, and a tile's inputs are written into " + config.Path() + " in plaintext"},
		{"15", "dashboard.tiles[5].id", "tile app.show draws an error: app.show needs name, and a tile has no form to ask with — `with: {name: <value>}` in its dashboard entry"},
		{"17", "dashboard.tiles[6].with.name", "tile app.show draws an error: app.show needs name, and a tile has no form to ask with"},
		{"18", "dashboard.tiles[7].id", "tile app.decode draws an error: app.decode needs token, and a tile has no form to ask with — token is a credential, which a tile cannot be given"},
		{"27", "dashboard.views.ops.add[0].profile", "tile db.status@prdo (view ops) draws an error: no profile named \"prdo\" — configured for db: prod; `rta dashboard rm db.status --profile prdo --view ops` takes it down"},
		{"29", "dashboard.views.ops.add[1].profile", "tile db.status@prod/analytisc (view ops) draws an error: profile \"prod\" has no db instance called \"analytisc\" — it has: prod, prod/analytics"},
		{"31", "dashboard.views.ops.add[2].profile", "tile db.status@apps (view ops) draws an error: profile \"apps\" says nothing about db"},
		{"33", "dashboard.views.ops.add[3].profile", "tile app.show@apps (view ops) draws an error: app.show takes no connection a profile could fill — leave `profile:` out"},
		{"37", "dashboard.views.ops.add[4].with.namespace", "tile app.list@apps (view ops) draws an error: the tile's `namespace` is outside what profile \"apps\" reaches: web, shop"},
		{"38", "dashboard.views.ops.add[5].id", "tile app.list@apps (view ops) draws an error: the config's `plugins.app.namespace` is blank, and profile \"apps\" reaches only: web, shop"},
		{"57", "profiles.apps.dashboard.add[1].with.cluster", "tile app.list (view apps) draws an error: the tile's `with:` gives app.list \"cluster\", an input it does not take"},
	}
	got := checkRows(t, run)
	if !slices.EqualFunc(got, want, func(got, want []string) bool {
		return slices.Equal(got[:2], want[:2]) && strings.HasPrefix(got[2], want[2])
	}) {
		t.Errorf("the check lists\n%s\nwant\n%s", rowLines(got), rowLines(want))
	}
	// Each is on the screen for whoever draws it, but for the credential, which works.
	for _, p := range configProblems(tileRegistry(t), config.Path(), []byte(text)) {
		if silent := strings.HasSuffix(p.Key, ".password"); p.Refused == silent {
			t.Errorf("%s: met where it is used = %v, want %v", p.Key, p.Refused, !silent)
		}
	}
}

// One function holds a tile to what it can be, for the command that writes one and for the
// check of one somebody wrote: what either passes the other does. The one difference is an
// input that only the environment, or a profile that is switched on, fills. The command
// does not write a tile that waits for one, and the file may have it for good reason.
func TestDashboardAddRefusesTheTilesTheCheckNames(t *testing.T) {
	reg := tileRegistry(t)
	run := session(t, reg)
	text := writeBrokenTiles(t)
	named := map[string]bool{}
	for _, row := range checkRows(t, run) {
		entry, _, _ := strings.Cut(row[1], "].")
		named[entry+"]"] = true
	}
	cfg, err := config.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	passed := 0
	for _, screen := range screenBlocks(cfg) {
		for list, tiles := range map[string][]config.Tile{"tiles": screen.d.Tiles, "add": screen.d.Add} {
			for i, tile := range tiles {
				key := fmt.Sprintf("%s.%s[%d]", screen.prefix, list, i)
				_, said, err := run(addTileArgs(tile)...)
				if refused := err != nil; refused != (named[key] || tile.ID == "app.login") {
					t.Errorf("%s: refused by `rta dashboard add` = %v, named by the check = %v\n%s", key, refused, named[key], said)
				} else if !refused {
					passed++
				}
			}
		}
	}
	if passed != 4 {
		t.Errorf("%d tiles pass both, want the four that are right", passed)
	}
}

// What is wrong with the profile and not with the name a tile gives it is told once, where
// the profile is, however many tiles are drawn through it. The doctor speaks of the screen,
// and says each tile that draws it.
func TestConfigCheckNamesAProfilesOwnFaultOnceAndNotOnEachTile(t *testing.T) {
	reg := tileRegistry(t)
	run := session(t, reg)
	if err := os.WriteFile(config.Path(), []byte(`dashboard:
  add:
  - {id: db.status, profile: prod}
  - {id: db.status, profile: prod, width: 6}
profiles:
  prod: {plugins: {db: {set: {hsot: prod.internal}}}}
`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := checkRows(t, run); len(got) != 1 || got[0][0] != "6" || got[0][1] != "profiles.prod.plugins.db" {
		t.Errorf("the check lists\n%s\nwant the profile, once", rowLines(got))
	}
	if warned := dashboardWarnings(reg); len(warned) == 0 || !strings.Contains(warned[0], "tile db.status@prod draws an error") {
		t.Errorf("doctor says nothing of the tile: %q", warned)
	}
}

// The profile a tile names is looked for in every file, and one no other file states either
// is named in the file that has the tile.
func TestConfigCheckLooksForATilesProfileInTheOtherFiles(t *testing.T) {
	run := session(t, setRegistry(t))
	twoProfiles(t, run)
	dropIn(t, "10-ops.yaml", "dashboard:\n  views:\n    ops:\n      add:\n      - id: db.status\n        profile: prod\n"+
		"      - id: db.status\n        profile: ghost\n")
	got := checkRows(t, run)
	if len(got) != 1 || got[0][0] != filepath.Join("config.d", "10-ops.yaml") || got[0][2] != "dashboard.views.ops.add[1].profile" {
		t.Errorf("the check lists\n%s\nwant the tile of the profile that no file states", rowLines(got))
	}
}

// What a tile gives is held to the fence with the operator's own settings under it, as the
// tile runs: a value the config fills is one the profile may not reach.
func TestATilesFenceIsAskedWithTheOperatorsOwnSettings(t *testing.T) {
	run := session(t, tileRegistry(t))
	text := `plugins:
  app: {namespace: %s}
dashboard:
  add:
  - {id: app.list, profile: apps}
profiles:
  apps: {plugins: {app: {only: {namespace: [web, shop]}}}}
`
	for namespace, want := range map[string]int{"web": 0, "billing": 1} {
		if err := os.WriteFile(config.Path(), fmt.Appendf(nil, text, namespace), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := checkRows(t, run); len(got) != want {
			t.Errorf("with the config's namespace %s the check lists\n%s\nwant %d", namespace, rowLines(got), want)
		}
	}
}
