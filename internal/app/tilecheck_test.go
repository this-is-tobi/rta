package app

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/config"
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
		return `unknown capability "` + id + `" — did you mean: db.status, grant.guard.status`
	}
	want := [][]string{
		{"3", "dashboard.add[0].id", "tile db.staus draws nothing: " + unknown("db.staus")},
		{"7", "dashboard.hidden[0]", "hidden db.satus hides nothing: " + unknown("db.satus")},
		{"10", "dashboard.order[1]", "order db.stats@prod places nothing: " + unknown("db.stats")},
		{"16", "dashboard.views.ops.tiles[1].id", "tile dbstatus (view ops) draws nothing: " + unknown("dbstatus")},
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
	if n := strings.Count(drawn, "grant.guard.status"); n != 4 {
		t.Errorf("four lines are near grant.guard.status and %d say so whole:\n%s", n, drawn)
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
