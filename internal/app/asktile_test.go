package app

import (
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/config"
)

// `ask: true` is a tile that never runs by itself: it offers its capability, and enter
// opens the form. It is the one tile a capability that has to be told something each
// time can be.

func TestDashboardAddAskWritesATileThatWaitsForEnter(t *testing.T) {
	run := session(t, tileRegistry(t))
	out, errOut, err := run("dashboard", "add", "app.show", "--ask", "--width", "6", "--section", "calls")
	if err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	if !strings.Contains(out, "when asked") || strings.Contains(out, "every ") {
		t.Errorf("the receipt does not say that it waits:\n%s", out)
	}
	want := config.Tile{ID: "app.show", Ask: true, Width: 6, Section: "calls"}
	if add := loadedConfig(t).Dashboard.Add; len(add) != 1 || !reflect.DeepEqual(add[0], want) {
		t.Errorf("add = %+v, want %+v", add, want)
	}
	if text, err := os.ReadFile(config.Path()); err != nil || !strings.Contains(string(text), "ask: true") {
		t.Errorf("%v, the file reads:\n%s", err, text)
	}
	csv, _, err := run("dashboard", "list", "-o", "csv")
	if err != nil {
		t.Fatal(err)
	}
	if row := paceOf(t, csv, "app.show,"); !strings.Contains(row, ",when asked,") {
		t.Errorf("the list says %s", row)
	}

	// The same line again writes nothing, and the one without it is another entry.
	if out, _, _ := run("dashboard", "add", "app.show", "--ask", "--width", "6", "--section", "calls"); !strings.Contains(out, "unchanged") {
		t.Errorf("the same tile again:\n%s", out)
	}
	if _, errOut, err := run("dashboard", "add", "app.show", "--with", "name=web"); err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	if add := loadedConfig(t).Dashboard.Add; len(add) != 1 || add[0].Ask {
		t.Errorf("without --ask the entry is %+v", add)
	}
}

// The line `rm` prints puts the whole entry back.
func TestATileThatAsksIsPutBackByTheLineThatTookItDown(t *testing.T) {
	run := session(t, tileRegistry(t))
	if _, errOut, err := run("dashboard", "add", "app.show", "--ask"); err != nil {
		t.Fatalf("%v %q", err, errOut)
	}
	out, _, err := run("dashboard", "rm", "app.show")
	if err != nil || !strings.Contains(out, "rta dashboard add app.show --ask") {
		t.Errorf("%v, rm says:\n%s", err, out)
	}
}

func TestDashboardAddAskIsForAReadAndTakesNoCredentialOrPace(t *testing.T) {
	run := session(t, tileRegistry(t))
	for _, tc := range []struct {
		name string
		args []string
		says []string
	}{
		{"a write", []string{"app.make", "--ask"}, []string{"core.dashboard.notread"}},
		{"a credential in the entry", []string{"app.decode", "--ask", "--with", "token=x"}, []string{"core.dashboard.with.secret"}},
		{"an input it does not take", []string{"app.show", "--ask", "--with", "label=x"}, []string{"core.dashboard.input.unknown"}},
		{"a pace", []string{"app.show", "--ask", "--refresh", "5m"}, []string{"core.dashboard.refresh.ask", "leave --ask off"}},
		// Without it, what it has to be told is still refused, and the hint names both ways.
		{"an input nobody states", []string{"app.show"},
			[]string{"core.dashboard.needs", "app.show needs name, and a tile has no form to ask with", "`--with name=<value>`", "`--ask`"}},
		{"a credential nobody can state", []string{"app.decode"},
			[]string{"core.dashboard.needs", "token is a credential, which a tile cannot be given", "`--ask`"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, errOut, err := run(append([]string{"dashboard", "add"}, tc.args...)...)
			if err == nil {
				t.Fatalf("accepted %v", tc.args)
			}
			for _, want := range tc.says {
				if !strings.Contains(strings.Join(strings.Fields(errOut), " "), want) {
					t.Errorf("the refusal does not say %q:\n%s", want, errOut)
				}
			}
		})
	}
	if add := loadedConfig(t).Dashboard.Add; len(add) != 0 {
		t.Errorf("a refused add wrote %+v", add)
	}
	if _, errOut, err := run("dashboard", "add", "app.decode", "--ask"); err != nil {
		t.Errorf("a tile that asks for a credential on enter: %v\n%s", err, errOut)
	}
}

// The automatic tile of a plugin can be told to ask, which is something its entry says.
func TestDashboardAddAskTakesTheAutomaticTilesPlace(t *testing.T) {
	run := session(t, paceRegistry(t))
	if _, errOut, err := run("dashboard", "add", "slow.watch"); err == nil || !strings.Contains(errOut, "core.dashboard.automatic") {
		t.Fatalf("%v, slow.watch is not the automatic tile this is about:\n%s", err, errOut)
	}
	out, errOut, err := run("dashboard", "add", "slow.watch", "--ask")
	if err != nil || !strings.Contains(out, "in place of") {
		t.Fatalf("%v %q\n%s", err, errOut, out)
	}
	csv, _, _ := run("dashboard", "list", "-o", "csv")
	if row := paceOf(t, csv, "slow.watch,"); !strings.Contains(row, "when asked") || strings.Count(csv, "slow.watch,") != 1 {
		t.Errorf("the list says:\n%s", csv)
	}
}

// What the form asks for is no fault of the entry, and what the entry states still is.
func TestConfigCheckOfATileThatAsks(t *testing.T) {
	run := session(t, tileRegistry(t))
	text := strings.ReplaceAll(`dashboard:
  refresh: 1m
  add:
  - id: app.show
    ask: true
  - id: app.decode
    ask: true
  - id: app.list
    profile: apps
    ask: true
  - id: app.list
    profile: apps
    ask: true
    with: {namespace: billing}
  - id: app.show
    ask: true
    refresh: 5m
  - id: app.show
    ask: true
    with: {label: web}
  - id: app.decode
    ask: true
    with:
      token: CREDENTIAL
  - id: db.status
    ask: true
    with: {port: 70000}
profiles:
  apps:
    plugins:
      app: {only: {namespace: [web, shop]}}
`, "CREDENTIAL", strings.Join([]string{"hunter", "2"}, ""))
	if err := os.WriteFile(config.Path(), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"14", "dashboard.add[3].with.namespace", "tile app.list@apps draws an error: the tile's `namespace` is outside what profile \"apps\" reaches"},
		{"17", "dashboard.add[4].refresh", "refresh 5m does nothing on a tile with `ask: true`, which never runs by itself"},
		{"20", "dashboard.add[5].with.label", "tile app.show draws an error: the tile's `with:` gives app.show \"label\""},
		{"24", "dashboard.add[6].with.token", "tile app.decode: \"token\" is a credential"},
		{"27", "dashboard.add[7].with.port", "tile db.status draws an error: `db.status` takes a whole number"},
	}
	got := checkRows(t, run)
	slices.SortFunc(got, func(a, b []string) int { return strings.Compare(a[0], b[0]) })
	if !slices.EqualFunc(got, want, func(got, want []string) bool {
		return slices.Equal(got[:2], want[:2]) && strings.HasPrefix(got[2], want[2])
	}) {
		t.Errorf("the check lists\n%s\nwant\n%s", rowLines(got), rowLines(want))
	}
}

// An entry with the input it needs left out is still refused, by a word that says there
// is another tile it could be.
func TestConfigCheckOfATileThatNeedsAnInputNamesBothWays(t *testing.T) {
	run := session(t, tileRegistry(t))
	if err := os.WriteFile(config.Path(), []byte("dashboard:\n  add:\n  - id: app.show\n  - id: app.decode\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := checkRows(t, run)
	if len(got) != 2 || !strings.Contains(got[0][2], "`with: {name: <value>}`") || !strings.Contains(got[0][2], "`ask: true`") ||
		!strings.Contains(got[1][2], "`ask: true`") {
		t.Errorf("the check lists\n%s", rowLines(got))
	}
}

// The card says both of the tiles a capability that needs an input can be, and the one
// that a capability reading a credential can.
func TestTheCardSaysHowATileIsAsked(t *testing.T) {
	reg, err := NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string][]string{
		"http.get":  {"`rta dashboard add http.get --with url=…` puts it there, re-run every", "`rta dashboard add http.get --ask`, or + on it in the TUI", "asks for url on enter"},
		"codec.jwt": {"only a tile that asks", "it reads token, a credential", "`rta dashboard add codec.jwt --ask`"},
	} {
		c, ok := reg.Capability(id)
		if !ok {
			t.Fatalf("no %s in the built-ins", id)
		}
		row := dashboardRow(reg, c).Value
		for _, part := range want {
			if !strings.Contains(row, part) {
				t.Errorf("%s: the card does not say %q: %s", id, part, row)
			}
		}
	}
	// One that needs nothing is offered as it was.
	c, _ := reg.Capability("eol.watch")
	if row := dashboardRow(reg, c).Value; strings.Contains(row, "--ask") {
		t.Errorf("eol.watch: %s", row)
	}
}
