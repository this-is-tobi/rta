package app

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/pkg/view"
)

// checkNotes is what `rta config check` says beside its rows, and how it ended.
func checkNotes(t *testing.T, run func(args ...string) (string, string, error)) (notes []string, err error) {
	t.Helper()
	out, errOut, err := run("config", "check", "-o", "json")
	var table struct {
		Warnings []view.Error `json:"warnings"`
	}
	if jerr := json.Unmarshal([]byte(out), &table); jerr != nil {
		t.Fatalf("%v\n%s%s", jerr, out, errOut)
	}
	for _, w := range table.Warnings {
		notes = append(notes, w.Message+" — "+w.Hint)
	}
	return notes, err
}

// A misspelled plugin in a tile or in a role's line reads as one that another machine has.
// The file passes, and the name is said once for all the files, with the one it is near or
// how to get it.
func TestConfigCheckNotesAPluginThatIsNotHereAndPasses(t *testing.T) {
	run := session(t, setRegistry(t))
	if err := os.WriteFile(config.Path(), []byte(`dashboard:
  tiles:
  - {id: db.status}
  - {id: dbb.status}
  - {id: dbb.list}
  views:
    ops:
      add: [{id: pg.status}]
roles:
  dev:
    grants:
    - dbb.status
    - ghost.*
    - away.thing --for claude
`), 0o600); err != nil {
		t.Fatal(err)
	}
	dropIn(t, "10-night.yaml", "roles:\n  night:\n    grants: [ghost.now, redis]\n")
	if notes, err := checkNotes(t, run); len(notes) != 4 || !strings.HasPrefix(view.AsError(err, "").Message, "1 problem in ") {
		t.Errorf("beside a line that does not read, the check says %v and notes %q, want one problem and the four", err, notes)
	}
	text, err := os.ReadFile(config.Path())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(config.Path(), []byte(strings.ReplaceAll(string(text), "    - away.thing --for claude\n", "")), 0o600); err != nil {
		t.Fatal(err)
	}
	note := func(name, at, hint string) string {
		return `no plugin named "` + name + `" is registered, so what names it is not checked (` + at + ") — " + hint
	}
	want := []string{
		note("dbb", "config.yaml line 4, dashboard.tiles[1].id", "did you mean `db`?"),
		note("pg", "config.yaml line 8, dashboard.views.ops.add[0].id", "pg is a first-party plugin — `rta plugin install pg` installs it"),
		note("ghost", "config.yaml line 13, roles.dev.grants[1]", "`rta plugin list` shows what is installed"),
		note("redis", "config.d/10-night.yaml line 3, roles.night.grants[1]", "redis is a first-party plugin — `rta plugin install redis` installs it"),
	}
	got, err := checkNotes(t, run)
	if err != nil {
		t.Errorf("the check fails a file that is right where the plugins are: %v", err)
	}
	if !slices.Equal(got, want) {
		t.Errorf("the check notes\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if rows := checkRows(t, run); len(rows) != 0 {
		t.Errorf("a note is listed as a problem:\n%s", rowLines(rows))
	}
	if out, _, _ := run("config", "check", "-o", "pretty"); !strings.Contains(out, "did you mean `db`?") {
		t.Errorf("a person is told\n%s", out)
	}
}

func TestConfigEditSavesATileOfAPluginThatIsNotHereWithTheNote(t *testing.T) {
	editing(t, func(shown string) string { return shown + "dashboard:\n  add: [{id: nett.ping}]\n" })
	out, errOut, file, err := configRun(t, configRegistry(t), "output: json\n", "config", "edit", "-o", "pretty")
	if err != nil || !strings.Contains(file, "nett.ping") {
		t.Fatalf("not saved: %v\n%s\n%s", err, errOut, file)
	}
	if !strings.Contains(out, "(line 3, dashboard.add[0].id)") || !strings.Contains(out, "did you mean `net`?") || strings.Contains(out, "problem") {
		t.Errorf("the receipt is\n%s\nwant the note, and no problem", out)
	}
}
