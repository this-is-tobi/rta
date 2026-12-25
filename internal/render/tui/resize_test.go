package tui

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
)

// { and } on the dashboard: the selected tile through the widths the grid has.

// widthOf is the width the file states for the entries of that key, in order.
func widthOf(t *testing.T, key string) []int {
	t.Helper()
	var out []int
	d := savedConfig(t).Dashboard
	for _, e := range slices.Concat(d.Tiles, d.Add) {
		if e.Key() == key {
			out = append(out, e.Width)
		}
	}
	return out
}

// Each press is the next width that leaves room for a tile beside it, and the ends
// say that they are.
func TestTheBracesTakeATileThroughTheWidthsOfTheGrid(t *testing.T) {
	for width, steps := range map[int][]int{
		50:  {12},
		80:  {6, 12},
		100: {6, 12},
		120: {4, 6, 8, 12},
		160: {3, 4, 6, 8, 9, 12},
	} {
		m := arrangedModel(t, config.Dashboard{Tiles: []config.Tile{
			{ID: "alpha.info", Width: steps[0]}, {ID: "beta.info"},
		}}, width)
		m = selectKey(t, m, "alpha.info")
		walk := func(key string, want []int) {
			for _, n := range want {
				m = press(t, m, key)
				if got := widthOf(t, "alpha.info"); refusalOf(m) != "" || m.span(1) != n || !slices.Equal(got, []int{n}) || m.selected != 1 {
					t.Fatalf("%d cells: %s gave %d twelfths, the file %v, with %d selected and %q; want %d", width, key, m.span(1), got, m.selected, m.flash, n)
				}
			}
			file := stated(t, "")
			if m = press(t, m, key); !strings.Contains(refusalOf(m), "alpha.info has ") || stated(t, "") != file {
				t.Errorf("%d cells: %s past the end said %q", width, key, m.flash)
			}
		}
		walk("}", steps[1:])
		back := slices.Clone(steps)
		slices.Reverse(back)
		walk("{", back[1:])
	}
}

// A width between two of them, stated by hand, goes to the one on the side it is asked
// for.
func TestAWidthBetweenTwoGoesToTheNearestOnThatSide(t *testing.T) {
	for key, want := range map[string]int{"{": 6, "}": 8} {
		m := arrangedModel(t, config.Dashboard{Tiles: []config.Tile{{ID: "alpha.info", Width: 7}, {ID: "beta.info"}}}, 120)
		if m = press(t, selectKey(t, m, "alpha.info"), key); m.span(1) != want {
			t.Errorf("%s from 7 of 12 gave %d, want %d", key, m.span(1), want)
		}
	}
}

// What is stepped from is the width on the screen: a third that a narrow terminal draws
// as a half is wider at the whole row, and is not narrower than it is drawn.
func TestResizingGoesByTheWidthATileIsDrawnAt(t *testing.T) {
	m := arrangedModel(t, config.Dashboard{Width: 3, Tiles: []config.Tile{{ID: "alpha.info", Width: 4}, {ID: "beta.info"}}}, 80)
	m = press(t, selectKey(t, m, "alpha.info"), "{")
	if got := widthOf(t, "alpha.info"); refusalOf(m) == "" || got[0] != 4 {
		t.Errorf("{ on the narrowest there is wrote %v and said %q", got, m.flash)
	}
	if m = press(t, m, "}"); widthOf(t, "alpha.info")[0] != 12 {
		t.Errorf("} gave %v, want the whole row", widthOf(t, "alpha.info"))
	}
	// And a default, the screen's here, is what a tile that states none is drawn at.
	m = arrangedModel(t, config.Dashboard{Width: 4, Tiles: []config.Tile{{ID: "alpha.info"}, {ID: "beta.info"}}}, 160)
	m = press(t, selectKey(t, m, "beta.info"), "}")
	if got := widthOf(t, "beta.info"); got[0] != 6 || savedConfig(t).Dashboard.Width != 4 {
		t.Errorf("} from the screen's third gave %v with the screen's at %d", got, savedConfig(t).Dashboard.Width)
	}
}

// The entry that is on the screen is the one that takes the width, with everything else
// it states, and not another of its key.
func TestResizingWritesTheWidthOfTheSelectedEntryAlone(t *testing.T) {
	entries := []config.Tile{
		{ID: "zeta.inspect", With: map[string]any{"host": "two.example.org"}, Refresh: "1m", Section: "hosts", Height: 6},
		{ID: "zeta.inspect", With: map[string]any{"host": "one.example.org"}},
		{ID: "alpha.info"},
	}
	for name, dash := range map[string]config.Dashboard{
		"stated": {Tiles: entries},
		"added":  {Tiles: []config.Tile{{ID: "beta.info"}}, Add: entries[:2]},
	} {
		t.Run(name, func(t *testing.T) {
			m := arrangedModel(t, dash, 120)
			i := slices.IndexFunc(m.tiles, func(ti tile) bool { return ti.values["host"] == "two.example.org" })
			m.selectStop(stop{tile: i})
			before := savedConfig(t).Dashboard
			m = press(t, m, "}")
			want := entries[0]
			want.Width = 6
			after := savedConfig(t).Dashboard
			for k, e := range slices.Concat(after.Tiles, after.Add) {
				was := slices.Concat(before.Tiles, before.Add)[k]
				if was.With["host"] == "two.example.org" {
					was.Width = 6
				}
				if !reflect.DeepEqual(e, was) {
					t.Errorf("entry %d is %+v, want %+v", k, e, was)
				}
			}
			if !reflect.DeepEqual(m.tiles[m.selected].stated, want) {
				t.Errorf("the selected tile is %+v, want %+v", m.tiles[m.selected].stated, want)
			}
		})
	}
}

// An automatic tile has nothing to state a width in, so it is given an entry, which
// stands where it stood, as `rta dashboard add --width` gives it one, and the note says
// so. ctrl+z makes it the automatic tile again.
func TestResizingAnAutomaticTileGivesItAnEntryInItsPlace(t *testing.T) {
	m := arrangedModel(t, config.Dashboard{}, 80)
	ids, file := tileIDs(m.tiles), stated(t, "")
	m = press(t, selectKey(t, m, "alpha.info"), "}")
	d := savedConfig(t).Dashboard
	if want := []config.Tile{{ID: "alpha.info", Width: 12}}; !reflect.DeepEqual(d.Add, want) || len(d.Tiles) != 0 || len(d.Hidden) != 0 {
		t.Errorf("the file states %+v, want %+v added", d, want)
	}
	if got := tileIDs(m.tiles); !slices.Equal(got, ids) || m.tiles[1].source != tileAdded || m.tiles[2].source != tileAuto {
		t.Errorf("screen %v, sources %v %v", got, m.tiles[1].source, m.tiles[2].source)
	}
	if m.flash != "alpha.info takes the whole row · its own entry in the config now" {
		t.Errorf("note = %q", m.flash)
	}
	m = press(t, m, "ctrl+z")
	if stated(t, "") != file || m.tiles[1].source != tileAuto || m.selected != 1 || m.flash != "alpha.info takes half the row again" {
		t.Errorf("after ctrl+z the file states %s, the tile is %v and the note %q", stated(t, ""), m.tiles[1].source, m.flash)
	}
	// Said once: it is an entry from then on.
	m = press(t, press(t, m, "}"), "{")
	if m.flash != "alpha.info takes half the row" {
		t.Errorf("note = %q", m.flash)
	}
}

// The panels of one entry are the entry's: its width is all of theirs.
func TestResizingOnePanelOfAnEntryResizesThemAll(t *testing.T) {
	m := pinnedModel(t, twoInstanceConfig(), config.Dashboard{Add: []config.Tile{{ID: "db.status", Profile: "prod"}}})
	m = press(t, selectKey(t, m, "db.status@prod/analytics"), "}")
	if got := widthOf(t, "db.status@prod"); !slices.Equal(got, []int{12}) {
		t.Fatalf("the entry's width is %v", got)
	}
	for i, ti := range m.tiles {
		if want := 12; strings.HasPrefix(ti.key(), "db.status@prod") && m.span(i) != want {
			t.Errorf("%s is %d wide, want %d", ti.key(), m.span(i), want)
		}
	}
	if m.tiles[m.selected].key() != "db.status@prod/analytics" || m.flash != "each panel of db.status@prod takes the whole row" {
		t.Errorf("selected %s, note %q", m.tiles[m.selected].key(), m.flash)
	}
}

// A row with one tile on it is drawn over the whole of it whatever the tile's width is,
// which a key that made it a half has to say: nothing moved on the screen.
func TestResizingSaysWhenTheRowIsDrawnWholeAllTheSame(t *testing.T) {
	m := arrangedModel(t, config.Dashboard{Tiles: []config.Tile{
		{ID: "alpha.info", Width: 12}, {ID: "beta.info", Width: 12},
	}}, 80)
	m = press(t, selectKey(t, m, "alpha.info"), "{")
	if m.flash != "alpha.info takes half the row · alone on it, so drawn over all of it" {
		t.Errorf("note = %q", m.flash)
	}
	m = press(t, selectKey(t, m, "beta.info"), "{")
	if m.flash != "beta.info takes half the row" {
		t.Errorf("note = %q", m.flash)
	}
}

// The tile goes on with what it says: it asks the same of the same place.
func TestResizingKeepsWhatTheTileSays(t *testing.T) {
	m := sectioned(t, grouped(), 120, 60)
	i := 4
	said := m.tiles[i].view
	m.selectStop(stop{tile: i})
	m = press(t, m, "}")
	if said == nil || m.tiles[i].view == nil || !reflect.DeepEqual(m.tiles[i].view, said) {
		t.Errorf("the tile said %v and says %v", said, m.tiles[i].view)
	}
}

func TestResizingIsOfATileAndNothingElse(t *testing.T) {
	m := sectioned(t, grouped(), 120, 60)
	file := stated(t, "")
	for _, key := range []string{"{", "}"} {
		if h := press(t, selectHeader(m, "databases"), key); !strings.Contains(refusalOf(h), "one tile at a time") || stated(t, "") != file {
			t.Errorf("%s on a header said %q", key, h.flash)
		}
		if s := press(t, onSearchLine(m), key); s.flash != "" || stated(t, "") != file {
			t.Errorf("%s on the search line said %q", key, s.flash)
		}
	}
}

// Taken for this session where the file cannot be written, as every change is.
func TestResizingWithoutAFileToWriteIsForThisSession(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("RTA_CONFIG", filepath.Join(dir, "readonly", "config.yaml"))
	if err := os.WriteFile(filepath.Join(dir, "readonly"), nil, 0o400); err != nil {
		t.Fatal(err)
	}
	m := sizedModel(t, New(multiRegistry(t), config.Dashboard{}, nil), 80, 40)
	m = press(t, selectKey(t, m, "alpha.info"), "}")
	if !strings.HasPrefix(refusalOf(m), "not saved: alpha.info takes the whole row (this session only") || m.span(1) != 12 {
		t.Errorf("note %q with the tile %d wide", m.flash, m.span(1))
	}
}

func TestTheCommandListFindsTheResizeByWhatPeopleCallIt(t *testing.T) {
	m := arrangedModel(t, config.Dashboard{}, 80)
	m = selectKey(t, m, "alpha.info")
	for typed, want := range map[string][]string{
		"size": {"{", "}"}, "resize": {"{", "}"}, "width": {"{", "}"}, "wider": {"}"}, "narrower": {"{"},
	} {
		list := m.openCommands("")
		for _, r := range typed {
			next, _ := list.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
			list = next.(Model)
		}
		var found []string
		for _, i := range list.commands.shown {
			if key := list.commands.entries[i].key; key == "{" || key == "}" {
				found = append(found, key)
			}
		}
		slices.Sort(found)
		if !slices.Equal(found, want) {
			t.Errorf("%q finds %v, want %v", typed, found, want)
		}
	}
}
