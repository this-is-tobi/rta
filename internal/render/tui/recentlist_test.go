package tui

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/recent"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// had keeps a run of id as the TUI would have.
func had(t *testing.T, m Model, id, profileName string, values map[string]any) {
	t.Helper()
	c, ok := m.reg.Capability(id)
	if !ok {
		t.Fatalf("no capability %s", id)
	}
	recent.RecordRun(plugin.SurfaceTUI, c, profileName, values)
}

// recentShownBy is the recent entries the open list shows, each as its label
// and its detail.
func recentShownBy(m Model) []string {
	var out []string
	for _, i := range m.commands.shown {
		if c := m.commands.entries[i]; c.source == sourceRecent {
			out = append(out, c.label+" "+c.detail)
		}
	}
	return out
}

// boxesOf is what the boxes of the form on screen hold, the empty ones left out.
func boxesOf(m Model) map[string]string {
	out := map[string]string{}
	for name, b := range m.form.bindings {
		if *b != "" {
			out[name] = *b
		}
	}
	for name, b := range m.form.bools {
		if *b {
			out[name] = "yes"
		}
	}
	return out
}

// enter on a run opens its form with what it was given in the boxes, and runs
// nothing: not a read that would have run on enter from the catalogue, and not
// a removal, which still has its confirmation to go through once it is sent.
func TestARecentRunOpensItsFormAndNeverRuns(t *testing.T) {
	for id, tc := range map[string]struct {
		values map[string]any
		boxes  map[string]string
		sent   mode
	}{
		"shop.list": {
			map[string]any{"team": "ops", "limit": 9, "all": true},
			map[string]string{"team": "ops", "limit": "9", "all": "yes"}, modeResult,
		},
		"shop.status": {map[string]any{"region": "west"}, map[string]string{"region": "west"}, modeResult},
		"shop.add":    {map[string]any{"title": "tea"}, map[string]string{"title": "tea"}, modeResult},
		"shop.rm": {
			map[string]any{"id": 2, "reason": "late"},
			map[string]string{"id": "2", "reason": "late"}, modeConfirm,
		},
	} {
		t.Run(id, func(t *testing.T) {
			m := shop(t)
			had(t, m, id, "", tc.values)
			had(t, m, "shop.sync", "", map[string]any{"from": "elsewhere"})

			opened := fromList(t, m, id, sourceRecent)
			if opened.mode != modeForm || opened.form.cap.ID != id || opened.runSeq != m.runSeq {
				t.Fatalf("enter on the run of %s led to %v, %d runs started; want its form and none",
					id, opened.mode, opened.runSeq-m.runSeq)
			}
			if got := boxesOf(opened); !reflect.DeepEqual(got, tc.boxes) {
				t.Errorf("the boxes hold %v, want %v", got, tc.boxes)
			}
			if opened.lastYes {
				t.Error("the form opened on a yes already given")
			}

			sent := sendForm(t, opened)
			if sent.mode != tc.sent {
				t.Errorf("sent, it led to %v, want %v", sent.mode, tc.sent)
			}
			if tc.sent == modeConfirm {
				sent = play(t, sent, "enter")
			}
			if got := kept(t, sent); len(got) != 2 || !strings.HasPrefix(got[0], id) {
				t.Errorf("kept %q, want the run sent again first and once", got)
			}
		})
	}
}

// A value the run was not kept with is an empty box, and neither the entry nor
// the form says there was one.
func TestARecentRunAsksAgainForWhatWasNotKept(t *testing.T) {
	m := shop(t)
	m = fillBox(t, fromSearch(t, m, "shop.list"), "team", "ops")
	m = sendForm(t, fillBox(t, m, "token", "not kept"))
	open := openList(t, m)
	if got := recentShownBy(open); !reflect.DeepEqual(got, []string{"shop.list team=ops"}) {
		t.Errorf("the list shows %q, want the team and nothing about a token", got)
	}
	opened := play(t, highlight(t, open, entryNamed(t, open, "shop.list", sourceRecent)), "enter")
	if got := boxesOf(opened); !reflect.DeepEqual(got, map[string]string{"team": "ops", "limit": "2"}) {
		t.Errorf("the boxes hold %v, want the team and the default", got)
	}
}

// Asked in two stages, a run opens on the first with its answer in it, and the
// second shows what the record holds now: an edit is of the record as it is.
func TestARecentRunOfTwoStagesOpensOnItsFirst(t *testing.T) {
	m := shop(t)
	had(t, m, "shop.edit", "", map[string]any{"id": 1, "title": "last week's"})
	m = fromList(t, m, "shop.edit", sourceRecent)
	if m.mode != modeForm || m.form.final || boxesOf(m)["id"] != "1" {
		t.Fatalf("it opened on %v holding %v, want the first stage on order 1", m.mode, boxesOf(m))
	}
	if m = sendForm(t, m); boxesOf(m)["title"] != "current-1" {
		t.Errorf("the second stage holds %v, want what the order is called now", boxesOf(m))
	}
}

// Nothing of the page under the list goes into the form: not its inputs, not
// the way back to it, and not a yes given on it.
func TestARecentRunTakesNothingFromThePageUnderTheList(t *testing.T) {
	m := orders(t, shop(t))
	had(t, m, "shop.list", "", map[string]any{"limit": 9})
	m.lastValues = map[string]any{"team": "ops", "detail": true, profileInput: "staging"}
	m.lastYes = true
	opened := fromList(t, m, "shop.list", sourceRecent)
	if got := boxesOf(opened); !reflect.DeepEqual(got, map[string]string{"limit": "9"}) {
		t.Errorf("the boxes hold %v, want the run's own limit", got)
	}
	if len(opened.form.base) != 0 || len(opened.trail) != 0 || opened.lastValues != nil || opened.lastYes {
		t.Errorf("the form carries %v, a trail of %d, %v and a yes %v; want none of it",
			opened.form.base, len(opened.trail), opened.lastValues, opened.lastYes)
	}
	if back := press(t, opened, "esc"); back.mode != modeDashboard {
		t.Errorf("esc went to %v, want the dashboard", back.mode)
	}
}

// Five on an empty query, newest first, after what the screen itself can do and
// before where else there is to go; and any of them by a word it was given.
func TestTheLastFiveRunsAreShownAndEveryOneIsFound(t *testing.T) {
	m := shop(t)
	for i := range 12 {
		had(t, m, "shop.add", "", map[string]any{"title": fmt.Sprintf("tea-%02d", i)})
	}
	m = onTile(t, m, "shop.list")
	open := openList(t, m)
	want := []string{"shop.add title=tea-11", "shop.add title=tea-10", "shop.add title=tea-09", "shop.add title=tea-08", "shop.add title=tea-07"}
	if got := recentShownBy(open); !reflect.DeepEqual(got, want) {
		t.Errorf("an empty query shows %q, want the last five", got)
	}
	var places []commandPlace
	for _, i := range open.commands.shown {
		places = append(places, open.commands.entries[i].place)
	}
	if !slices.IsSorted(places) || placeAct >= placeRecent || placeRecent >= placeOpen {
		t.Errorf("the entries stand in the order %v", places)
	}

	if got := recentShownBy(typed(t, open, "02")); !reflect.DeepEqual(got, []string{"shop.add title=tea-02"}) {
		t.Errorf("02 finds %q, want the run that was given it", got)
	}
	if got := recentShownBy(typed(t, open, "tea")); len(got) != 12 {
		t.Errorf("tea finds %d runs, want all twelve", len(got))
	}
	// Emptied again it is the five, not whatever the words had found.
	if got := recentShownBy(press(t, typed(t, open, "tea"), "ctrl+u")); !reflect.DeepEqual(got, want) {
		t.Errorf("the query cleared shows %q, want the last five", got)
	}

	// By name the run stands before the capability, and a call typed out is a
	// call of its own and not one made before.
	byName := typed(t, open, "shop.add")
	first := byName.commands.entries[byName.commands.shown[0]]
	if first.source != sourceRecent || first.detail != "title=tea-11" {
		t.Errorf("shop.add puts %s %q first, want its last run", first.source, first.detail)
	}
	if got := recentShownBy(typed(t, open, "shop.add title=x")); len(got) != 0 {
		t.Errorf("a call typed out shows %q, want the capability alone", got)
	}
}

// Over a form, a picker or a confirmation the list is that screen's own keys,
// and a run is a way past it like any other.
func TestNoRunIsOfferedOverAGate(t *testing.T) {
	for name, build := range gateScreens() {
		t.Run(name, func(t *testing.T) {
			m, _ := build(t)
			if c, ok := m.reg.Capability("note.add"); ok {
				recent.RecordRun(plugin.SurfaceTUI, c, "", map[string]any{"title": "x"})
			}
			if got := recentShownBy(openList(t, m)); len(got) != 0 {
				t.Errorf("the list over a %s offers %q", name, got)
			}
		})
	}
}

// A run is offered while the connection it went to is the one a call would
// reach now, and at no other time. An instance of the environment that is on is
// in force with it; the base configuration is while nothing is on, or where
// what is on says nothing about the plugin.
func TestARunIsOfferedOnlyWhileItsProfileIsInForce(t *testing.T) {
	cfg := scopeConfig()
	cfg.Profiles["web"] = config.Profile{Plugins: map[string]config.Connection{"db2": conn(map[string]any{"addr": "web:1"})}}
	cfg.Profiles["broken"] = config.Profile{Plugins: map[string]config.Connection{"db": conn(map[string]any{"host": 5})}}
	model := func(t *testing.T) Model {
		m := profileModel(t, cfg)
		if err := m.reg.Register(otherDBPlugin()); err != nil {
			t.Fatal(err)
		}
		m.profiles = m.profileRows()
		for _, on := range []string{"", "homelab/main", "prod", "prod/analytics", "preprod", "web", "broken", "gone", "gone/db"} {
			had(t, m, "db.list", on, map[string]any{"schema": "of-" + strings.ReplaceAll(on, "/", "-")})
		}
		return m
	}
	for on, want := range map[string][]string{
		"":        {"db.list schema=of-"},
		"prod":    {"db.list schema=of-prod-analytics · on prod/analytics", "db.list schema=of-prod · on prod"},
		"homelab": {"db.list schema=of-homelab-main · on homelab/main"},
		"preprod": {"db.list schema=of-preprod · on preprod"},
		"web":     {"db.list schema=of-"},
		"broken":  nil,
	} {
		t.Run("on "+on, func(t *testing.T) {
			m := model(t)
			selectEnvironment(t, on)
			open := openList(t, m)
			if got := recentShownBy(open); !reflect.DeepEqual(got, want) {
				t.Fatalf("offered %q, want %q", got, want)
			}
			for _, line := range want {
				i := slices.IndexFunc(open.commands.entries, func(c command) bool { return c.source == sourceRecent && line == c.label+" "+c.detail })
				opened := play(t, highlight(t, open, i), "enter")
				if opened.mode != modeForm {
					t.Fatalf("%s opened %v, want its form", line, opened.mode)
				}
				_, wants, named := strings.Cut(line, "· on ")
				if !named {
					wants = profileNoneLabel
				}
				if got := *opened.form.bindings[profileInput]; got != wants {
					t.Errorf("%s opened a form aimed at %q, want %q", line, got, wants)
				}
			}
		})
	}
}

// With a configuration nobody can read there is no telling which connection a
// call would use, so no run of a capability that takes one is offered. One that
// takes none goes where it always went.
func TestAConfigNobodyCanReadIsInForceForNothing(t *testing.T) {
	m := scopedModel(t, "prod")
	if err := m.reg.Register(shopPlugin()); err != nil {
		t.Fatal(err)
	}
	had(t, m, "db.list", "", map[string]any{"schema": "base"})
	had(t, m, "db.list", "prod", map[string]any{"schema": "public"})
	had(t, m, "shop.add", "", map[string]any{"title": "tea"})
	if err := os.WriteFile(os.Getenv("RTA_CONFIG"), []byte("profiles: ["), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := recentShownBy(openList(t, m)); !reflect.DeepEqual(got, []string{"shop.add title=tea"}) {
		t.Errorf("the list shows %q, want the run no profile could change", got)
	}
}

// The environment can move while the list is open, when a deadline lapses or
// from another terminal, and a run is held to the one that is on at enter.
func TestARunWhoseProfileLeftUnderTheListOpensNothing(t *testing.T) {
	m := scopedModel(t, "prod")
	had(t, m, "db.list", "prod", map[string]any{"schema": "public"})
	open := openList(t, m)
	open = highlight(t, open, entryNamed(t, open, "db.list", sourceRecent))
	selectEnvironment(t, "preprod")
	after := press(t, open, "enter")
	if after.mode != m.mode || after.commands != nil || !strings.Contains(after.flash, "nothing opened") {
		t.Errorf("enter led to %v saying %q, want the screen it was and why", after.mode, after.flash)
	}
}

// With the store open, a run that was given its key and nothing else has no box
// left to open on.
func TestARunWithNothingLeftToAskIsNotOffered(t *testing.T) {
	m, _ := kvModel(t)
	had(t, m, "kv.status", "", map[string]any{"identity": "./key"})
	if got := recentShownBy(openList(t, closed(m))); !reflect.DeepEqual(got, []string{"kv.status identity=./key"}) {
		t.Fatalf("while the store is locked the list shows %q, want the run", got)
	}
	warmStore(t, m)
	if got := recentShownBy(openList(t, closed(m))); len(got) != 0 {
		t.Errorf("while the store is open the list shows %q, want nothing", got)
	}
}

// The file may have been written by something else, and an entry of it is a
// line on this screen and an answer in a box. What a run may not hold is in
// neither, and the file being gone is every run forgotten.
func TestAPlantedRunShowsAndFillsInOnlyWhatARunMayHold(t *testing.T) {
	m := shop(t)
	const esc = 0x1b
	const override = 0x202e
	escape := string(rune(esc)) + "]0;taken" + string(rune(7)) + "x"
	entries := []any{
		map[string]any{"capability": "shop.list", "profile": "prod" + escape, "values": map[string]any{"team": "a"}},
		map[string]any{"capability": "shop.gone" + escape, "values": map[string]any{"team": "b"}},
		map[string]any{"capability": "shop.list", "values": map[string]any{"team": escape}},
		map[string]any{"capability": "shop.list", "values": map[string]any{"team": "x" + string(rune(override)) + "y", "token": "planted"}},
		map[string]any{"capability": "shop.rm", "yes": true, "values": map[string]any{
			"id": 2, "reason": strings.Repeat("r", 200), "detail": true, "yes": true, profileInput: "prod", "gone" + escape: escape,
		}},
	}
	raw, err := json.Marshal(map[string]any{"runs": entries})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(recent.Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(recent.Path(), raw, 0o600); err != nil {
		t.Fatal(err)
	}

	open := openList(t, m)
	if got := recentShownBy(open); !reflect.DeepEqual(got, []string{"shop.rm id=2"}) {
		t.Fatalf("the list shows %q, want the one entry that has something left", got)
	}
	frame := strings.Join(listFrame(t, open), "\n")
	if strings.Contains(frame, "taken") || strings.ContainsRune(frame, override) || strings.Contains(frame, "planted") {
		t.Error("the frame draws something the file planted")
	}
	opened := play(t, highlight(t, open, entryNamed(t, open, "shop.rm", sourceRecent)), "enter")
	if opened.mode != modeForm || opened.lastYes || len(opened.form.base) != 0 {
		t.Fatalf("it opened %v on %v with a yes %v, want its form and nothing beside it", opened.mode, opened.form.base, opened.lastYes)
	}
	if got := boxesOf(opened); !reflect.DeepEqual(got, map[string]string{"id": "2"}) {
		t.Errorf("the boxes hold %v, want the id alone", got)
	}

	if err := os.Remove(recent.Path()); err != nil {
		t.Fatal(err)
	}
	if got := recentShownBy(openList(t, m)); len(got) != 0 {
		t.Errorf("with the file gone the list still shows %q", got)
	}
}

// A run on the terminals people use: its capability, what it was given and
// where it went, with no key of its own. Cut short, it loses the end of what it
// was given before it loses where it went.
func TestARecentRunIsDrawnAt80And60Columns(t *testing.T) {
	for width, want := range map[int]string{
		80: "db.list           schema=public · port=64… · on prod         recent ",
		60: "db.list                                  recent",
	} {
		m := scopedModel(t, "prod")
		sized, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: 24})
		m = sized.(Model)
		had(t, m, "db.list", "prod", map[string]any{"schema": "public", "port": 6432})
		lines := listFrame(t, openList(t, m))
		i := slices.IndexFunc(lines, func(l string) bool {
			return strings.Contains(plain(l), "db.list") && strings.Contains(plain(l), " recent ")
		})
		if i < 0 {
			t.Fatalf("%d: no line of the frame is the run:\n%s", width, plain(strings.Join(lines, "\n")))
		}
		if line := plain(lines[i]); !strings.Contains(line, want) {
			t.Errorf("%d: the run is drawn %q, want %q in it", width, line, want)
		}
	}
}

// The bar says what enter does to the entry the cursor is on: a run already made
// is opened and not run, and somebody who reads "run" there does not press it.
func TestTheBarSaysARecentRunIsOpenedAndNotRun(t *testing.T) {
	m := shop(t)
	had(t, m, "shop.rm", "", map[string]any{"id": 2, "reason": "late"})
	m = m.openCommands("shop.rm")
	said := map[commandKind]string{}
	for i := range m.commands.shown {
		m.commands.highlight = i
		c, _ := m.commands.highlighted()
		said[c.kind] = plain(m.commandsBar())
	}
	if got := said[commandRecent]; !strings.Contains(got, "enter open its form") || strings.Contains(got, "enter run") {
		t.Errorf("on a recent run the bar says %q", got)
	}
	if got := said[commandCapability]; !strings.Contains(got, "enter run") {
		t.Errorf("on a capability the bar says %q", got)
	}
}
