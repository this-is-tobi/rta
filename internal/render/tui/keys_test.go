package tui

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

var ansiSeq = regexp.MustCompile("\x1b\\[[0-9;]*m")

func plain(s string) string { return ansiSeq.ReplaceAllString(s, "") }

func realModel(t *testing.T, w, h int) (Model, *registry.Registry) {
	t.Helper()
	// The model reads the configuration and the data directory on its own
	// (the switched-on environment, the profiles pane, the theme), so a test
	// that did not point them somewhere would pass or fail with what is in the
	// home directory of whoever runs it.
	t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	reg := realRegistry(t)
	m := New(reg, config.Dashboard{}, nil)
	um, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return um.(Model), reg
}

// footerOf returns the hint bar, which may occupy more than one line.
func footerOf(view string, lines int) string {
	all := strings.Split(strings.TrimRight(view, "\n"), "\n")
	if lines > len(all) {
		lines = len(all)
	}
	return plain(strings.Join(all[len(all)-lines:], "\n"))
}

// documentedKeys are the keys the TUI page's table under heading puts in code in
// its first column, one row each: what a reader looking a key up finds.
func documentedKeys(t *testing.T, heading string) map[string]bool {
	t.Helper()
	dir, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	for {
		if _, statErr := os.Stat(filepath.Join(dir, "go.mod")); statErr == nil {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			t.Fatal("no go.mod above the test's directory")
		}
		dir = parent
	}
	raw, err := os.ReadFile(filepath.Join(dir, "docs", "20-using", "20-tui.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, after, found := strings.Cut(string(raw), heading)
	if !found {
		t.Fatalf("docs/20-using/20-tui.md no longer has a section called %q", heading)
	}
	section, _, _ := strings.Cut(after, "\n##")
	documented := map[string]bool{}
	code := regexp.MustCompile("`([^`]+)`")
	for _, line := range strings.Split(section, "\n") {
		if !strings.HasPrefix(line, "| `") {
			continue
		}
		cell, _, _ := strings.Cut(strings.TrimPrefix(line, "|"), " |")
		for _, m := range code.FindAllStringSubmatch(cell, -1) {
			documented[strings.ReplaceAll(m[1], `\|`, "|")] = true // as a table has to spell it
		}
	}
	if len(documented) < 5 {
		t.Fatalf("found only %d keys in the table under %q; the test no longer reads it", len(documented), heading)
	}
	return documented
}

// The docs' table of the dashboard's keys named `c` as "Configure" — which is
// the plugin inventory's key, one screen over; on the dashboard it copies a
// tile's value — and left out `f` and `b`, the two keys that open the profiles
// pane and the catalogue. A reader learning the screen from the page was told
// of a key that does something else and not told of two that do.
//
// The footer is what the screen answers, so the table is held to it: every key
// in the footer's entries for the dashboard, the arrows aside, is a row of the
// table.
func TestTheDocsTableOfTheDashboardsKeysHasEveryKeyTheFooterOffers(t *testing.T) {
	documented := documentedKeys(t, "## The landing dashboard")

	m, _ := realModel(t, 200, 40)
	// And the one it offers once there is a change to take back.
	for _, it := range append(m.footerItems(modeDashboard), item(bindUndo)) {
		if it.typed {
			continue
		}
		for _, key := range strings.Fields(it.display) {
			if strings.ContainsAny(key, "↑↓←→") || documented[key] {
				continue
			}
			t.Errorf("the dashboard offers %q (%s) and the docs' table of its keys does not list it", key, it.label)
		}
	}
	// The arrows stand for a dozen keys in the footer and the table never lists
	// them, but the named keys among them — tab, shift+tab, home, end — are keys a
	// hand has to be told about, and the footer's glyph does not.
	for _, key := range bindSelect.keys {
		if len([]rune(key)) == 1 || slices.Contains([]string{"up", "down", "left", "right"}, key) || documented[key] {
			continue
		}
		t.Errorf("the dashboard selects with %q and the docs' table of its keys does not list it", key)
	}
}

// The bug this pins down, in the reporter's words: "why don't all tiles get
// the [ ] move?". Nothing about moving differed between tiles — the footer
// measured itself whole, and any tile carrying actions of its own pushed it
// over, at which point the old code swapped the entire navigation half for a
// hardcoded three-hint stub. Five hints vanished at once, on a terminal with
// columns to spare.
//
// The bar has none of them now, on any tile: what every tile's bar has is the
// same end, which is where the rest is. So it is the keys the screen answers and
// the list ctrl+k opens that hold them all, whatever tile is selected.
func TestEveryTileOffersTheSameNavigation(t *testing.T) {
	m, _ := realModel(t, 120, 40)
	if len(m.tiles) < 3 {
		t.Fatalf("need several tiles to compare, got %d", len(m.tiles))
	}
	for i := range m.tiles {
		m.selected = i
		id := "search"
		if !m.tiles[i].search {
			id = m.tiles[i].cap.ID
		}
		// The bar holds the letters while it holds the selection, so what
		// moves or hides a tile is not among its keys until a tile is selected.
		wants := []string{"move", "hide", "select", "plugins", "quit"}
		if m.tiles[i].search {
			wants = []string{"select", "plugins", "quit"}
		}
		var listed []string
		for _, e := range m.commandEntries() {
			listed = append(listed, e.label)
		}
		for _, want := range wants {
			if keys := plainFooter(m); !strings.Contains(keys, want) {
				t.Errorf("tile %s does not offer %q\n  %s", id, want, keys)
			}
			// The arrows are the reader's own hands and no command to run.
			if want != "select" && !strings.Contains(strings.Join(listed, "\n"), want) {
				t.Errorf("the command list over tile %s is missing %q\n  %v", id, want, listed)
			}
		}
		bar := hintsOn(footerOf(m.dashboardView(), 1))
		if end := []string{"q quit", "ctrl+k commands", "? help"}; len(bar) != 5 || !slices.Equal(bar[2:], end) {
			t.Errorf("tile %s: the bar is %v, want two hints and %v", id, bar, end)
		}
	}
}

// A tile's own actions are the one thing on the screen that cannot be
// learned from any other screen, so the first of them is on the bar beside what
// opens the tile, down to a bar too narrow for its hints on one line. The others
// are the tile's to offer still, and in the list.
func TestATilesOwnActionsSurviveANarrowFooter(t *testing.T) {
	m, _ := realModel(t, 120, 40)
	idx := -1
	for i, ti := range m.tiles {
		if len(ti.actions) > 2 {
			idx = i
			break
		}
	}
	if idx < 0 {
		t.Skip("no tile with several actions")
	}
	m.selected = idx
	// The actions the dashboard actually offers, not every action the
	// capability declares: one whose key a pane key already claims is
	// deliberately absent, because pressing it opens the pane instead.
	// TestNoScreenAdvertisesOneKeyAsTwoVerbs is what holds that line.
	offered := m.offeredTileActions(idx)
	keys := plainFooter(m)
	for _, a := range offered {
		if !strings.Contains(keys, a.key+" "+a.label) {
			t.Errorf("action %q (%s) is not among the keys of its tile\n  %s", a.label, a.key, keys)
		}
	}
	for _, width := range []int{200, 120, 90, 60} {
		m.width = width
		footer := footerOf(m.dashboardView(), footerMaxLines)
		if first := offered[0]; !strings.Contains(footer, first.key+" "+first.label) {
			t.Errorf("width %d: %q (%s), the tile's first action, is not on the bar\n  %s", width, first.label, first.key, footer)
		}
	}
}

// A footer that runs past the edge of the terminal is the same class of bug
// as one that gives up too early: what it says is not what the reader sees.
func TestNoFooterOverflowsTheTerminal(t *testing.T) {
	for _, width := range []int{200, 120, 100, 80, 60, 40} {
		m, _ := realModel(t, width, 40)
		for i := range m.tiles {
			m.selected = i
			if got := lipgloss.Width(footerOf(m.dashboardView(), footerMaxLines)); got > width {
				t.Errorf("dashboard tile %d at width %d: footer is %d cells", i, width, got)
			}
		}
		if got := lipgloss.Width(footerOf(m.pluginsView(), footerMaxLines)); got > width {
			t.Errorf("plugins at width %d: footer is %d cells", width, got)
		}
	}
}

// When a hint genuinely cannot fit, the bar has to admit it. A footer that
// silently shows less than the truth is how a key becomes undiscoverable —
// which is the whole failure this file exists to prevent.
func TestATruncatedFooterSaysSo(t *testing.T) {
	items := []hintItem{
		action("a", "add"), item(bindSelect), item(bindMove), item(bindHide),
		item(bindPlugin), item(bindBrowse), item(bindSearch), item(bindQuit),
	}
	full := plain(fitHintBar(0, footerMaxLines, items...))
	if strings.Contains(full, "…") {
		t.Errorf("an unconstrained bar must not claim truncation: %s", full)
	}
	// Two lines of 30 cells cannot hold eight hints, so something has to go —
	// and the bar has to say that it did.
	short := plain(fitHintBar(30, footerMaxLines, items...))
	if !strings.Contains(short, "…") {
		t.Errorf("a truncated bar must end in an ellipsis: %s", short)
	}
	if !strings.Contains(short, "add") {
		t.Errorf("the tile's own action should outlast generic navigation: %s", short)
	}
	// The same hints in a bar allowed to wrap keep everything, on two lines.
	wrapped := plain(fitHintBar(70, footerMaxLines, items...))
	if strings.Contains(wrapped, "…") {
		t.Errorf("two lines of 70 cells should hold every hint: %q", wrapped)
	}
	if got := strings.Count(wrapped, "\n") + 1; got != 2 {
		t.Errorf("wrapped bar took %d lines, want 2: %q", got, wrapped)
	}
}

// advertisedScreens are the screens whose keys rta writes itself, shared by
// the two tests that hold a footer to what its screen does.
//
// The form-driven modes — modeForm, modeTheme, modePick,
// modeBrowse-while-filtering — hand every key to huh or to the bubbles list,
// which answer to the whole alphabet by typing it into a field; advertising
// that is not a thing a footer can do or should try to.
func advertisedScreens() map[string]func(*testing.T) (Model, mode) {
	return map[string]func(*testing.T) (Model, mode){
		"dashboard": func(t *testing.T) (Model, mode) {
			m, _ := realModel(t, 120, 40)
			m.selected = 1 // a real tile, so its own actions are in play
			return m, modeDashboard
		},
		// A tile was hidden, so there is a change to take back.
		"dashboard with something to undo": func(t *testing.T) (Model, mode) {
			m, _ := realModel(t, 120, 40)
			m.selected = 1
			m = press(t, m, "H")
			m.flash = "" // which any key clears
			return m, modeDashboard
		},
		// Something is wrong on it, whatever is wrong on the machine the tests run on.
		"dashboard with a problem": func(t *testing.T) (Model, mode) {
			m := board(t, 120, 40, nil, troubled()...)
			m.selected = 1
			return m, modeDashboard
		},
		// The selection on the search line, one step up from the first tile: what
		// it advertises is what it answers, which is not move and not hide
		// (typing.go, grid.go dashOwnItems).
		"search bar": func(t *testing.T) (Model, mode) {
			m, _ := realModel(t, 120, 40)
			return onSearchLine(m), modeDashboard
		},
		// A question over the dashboard: modal, so its own few keys and nothing of
		// the screen underneath (dialog.go).
		"dialog": func(t *testing.T) (Model, mode) {
			m, _ := realModel(t, 120, 40)
			return m.openDialog(lockStoreDialog(time.Hour)), modeDashboard
		},
		// A dashboard with sections: the keys that fold are on its bar, and the
		// selection can be on a tile of one or on a header, which is a different
		// screen to the keys — enter folds there, and H is not offered.
		"dashboard with sections": func(t *testing.T) (Model, mode) {
			m := sectioned(t, grouped(), 120, 40)
			m.selected = 1
			return m, modeDashboard
		},
		"dashboard on a header": func(t *testing.T) (Model, mode) {
			m := sectioned(t, grouped(), 120, 40)
			m.selectStop(stop{header: "databases"})
			return m, modeDashboard
		},
		"plugins": func(t *testing.T) (Model, mode) {
			m, _ := realModel(t, 120, 40)
			m.selected = 1
			return press(t, m, "p"), modePlugins
		},
		"profiles": func(t *testing.T) (Model, mode) {
			m := profileModel(t, twoProfileConfig())
			m.mode = modeProfiles
			return m, modeProfiles
		},
		"running": func(t *testing.T) (Model, mode) {
			m, _ := realModel(t, 120, 40)
			m.mode = modeRunning
			return m, modeRunning
		},
		// rta's own key-by-key dispatch with capability-declared and
		// row-conditional keys layered on top of the shared vocabulary —
		// exactly the shape most prone to the drift this test exists to
		// catch (see the "e" key that used to silently shadow "edit
		// inputs" on several capabilities at once). An interactive,
		// at-top result so the row-navigation and capAction branches are
		// actually in play, not skipped.
		"result": func(t *testing.T) (Model, mode) {
			var doneLog []int
			m := listResult(t, listRegistry(t, &doneLog))
			return m, modeResult
		},
		// An answer taller than the pane, as a page and as a list: the pane is a
		// pager and answers to the pager's keys, and a list's cursor to the ends.
		// What they move is the pane's scroll and the cursor's row, which the
		// fingerprint reads.
		"a long result": func(t *testing.T) (Model, mode) {
			return longModel(t, 100, 14, 40), modeResult
		},
		"a long list": func(t *testing.T) (Model, mode) {
			return longList(t, 100, 14, 30), modeResult
		},
		// A table whose capability has no actions: a cursor walks it all the
		// same, and the arrows scroll the pane past its ends.
		"a leaf table": func(t *testing.T) (Model, mode) {
			return psOn(t, func() view.View { return withNotes(procs(30), 10) }, 100, 14), modeResult
		},
		// A list with a filter on, where esc clears it before it leaves, and one
		// whose filter leaves no row, which answers to no key of a row.
		"a filtered list": func(t *testing.T) (Model, mode) {
			return send(t, filterRows(t, deploysOn(t, 60, 100, 14), "orbit"), "enter"), modeResult
		},
		// A text longer than the screen, and the same while it is searched, where the
		// steps from match to match are keys and esc ends the search before it leaves.
		"a long text": func(t *testing.T) (Model, mode) {
			return readingText(t, lined(300, nil), 100, 24), modeResult
		},
		"a text being searched": func(t *testing.T) (Model, mode) {
			return press(t, lookFor(t, readingText(t, lined(300, nil), 100, 24), "line 1"), "enter"), modeResult
		},
		"a text searched for what is not in it": func(t *testing.T) (Model, mode) {
			return press(t, lookFor(t, readingText(t, lined(300, nil), 100, 24), "nowhere"), "enter"), modeResult
		},
		// The same on a page that is no text, fields and sections of them.
		"a page being searched": func(t *testing.T) (Model, mode) {
			return press(t, lookFor(t, readingPage(t, pageWithNoList(), 100, 24), "harbour"), "enter"), modeResult
		},
		// And on a page with a list, which `/` filters, with and without the record.
		"a page with a list being searched": func(t *testing.T) (Model, mode) {
			return press(t, searchFor(t, machineOn(t, machinePage(), 100, 24), "core1"), "enter"), modeResult
		},
		"a page searched beside a record": func(t *testing.T) (Model, mode) {
			return send(t, press(t, searchFor(t, machineOn(t, machinePage(), 140, 24), "core1"), "enter"), "space"), modeResult
		},
		"a list filtered to nothing": func(t *testing.T) (Model, mode) {
			return send(t, filterRows(t, deploysOn(t, 60, 100, 14), "nowhere"), "enter"), modeResult
		},
		// A page whose sections fold, with the cursor on a row and on the heading of
		// a folded one, where enter and space fold and no key of a row answers.
		"a page of sections": func(t *testing.T) (Model, mode) {
			return machineOn(t, machinePage(), 100, 14), modeResult
		},
		"a page on a heading": func(t *testing.T) (Model, mode) {
			return send(t, machineOn(t, machinePage(), 100, 14), "home"), modeResult
		},
		"a page on a heading beside its record": func(t *testing.T) (Model, mode) {
			return keysOn(t, machineOn(t, machinePage(), 140, 14), "space", "home"), modeResult
		},
		// The record of a row, in its three states: beside the list with the list
		// keeping the keys, beside it with the keys in the record, and over it
		// where the terminal has no room for both. Short enough for the list and
		// the record both to be paged.
		"a list beside a record": func(t *testing.T) (Model, mode) {
			return keysOn(t, deploysOn(t, 30, 120, 16), "space"), modeResult
		},
		"a record beside its list": func(t *testing.T) (Model, mode) {
			return keysOn(t, deploysOn(t, 30, 120, 16), "down", "space", "tab"), modeResult
		},
		"a record over its list": func(t *testing.T) (Model, mode) {
			return keysOn(t, deploysOn(t, 30, 80, 16), "down", "space"), modeResult
		},
		// The two screens where something is answered, against the real
		// catalogue: the capitals beside their lower-case keys, and what each
		// does without a form.
		"queue": func(t *testing.T) (Model, mode) {
			parkCall(t, "note.rm", "2", "would remove note 2")
			return screenOf(t, "agent.pending", nil), modeResult
		},
		"roster": func(t *testing.T) (Model, mode) {
			return twoGrants(t), modeResult
		},
		// The catalogue, whole and with a filter applied: the bubbles list answers
		// to keys of its own (pages, the ends, hjkl) that nothing in rta writes,
		// which is exactly how they went unadvertised. Typing a filter is the one
		// state left out, for the reason above.
		"catalogue": func(t *testing.T) (Model, mode) {
			m, _ := realModel(t, 120, 40)
			m.mode = modeBrowse
			return m, modeBrowse
		},
		"catalogue with a filter applied": func(t *testing.T) (Model, mode) {
			m := filterFor(t, browsing(t), "demo")
			return pump(t, m, tea.KeyPressMsg{Code: tea.KeyEnter}), modeBrowse
		},
		"profilePlugins": func(t *testing.T) (Model, mode) {
			m := profileModel(t, twoProfileConfig())
			m.profileOpen = "staging"
			m.mode = modeProfilePlugins
			return m, modeProfilePlugins
		},
		// The destructive gate: enter runs, e reopens the inputs, esc
		// cancels — reached here as `x` on a list reaches it, with the dry
		// run fed back in as the confirmation body.
		"confirm": func(t *testing.T) (Model, mode) {
			var doneLog []int
			m := listResult(t, listRegistry(t, &doneLog))
			removed, _ := m.Update(tea.KeyPressMsg{Code: 'x', Text: "x"})
			rm := removed.(Model)
			shown, _ := rm.Update(previewMsg{cap: rm.current, view: view.Text{Body: "would remove"}, seq: rm.runSeq})
			return shown.(Model), modeConfirm
		},
	}
}

// The reported bug, in the reporter's words: "I don't see the profile action".
//
// `f` opened the profiles pane from the day it was written and the dashboard's
// footer never learned to say so, because each screen built its own bar at the
// place it painted it and a new pane touched neither. A key nobody can see is a
// key nobody has.
//
// So this is the general form rather than an assertion about `f`: put the model
// in a screen, press everything a keyboard offers, and fail on anything that
// does something the footer never mentions. The next pane to arrive gets the
// same treatment for free.
func TestEveryKeyAScreenAnswersToIsAdvertised(t *testing.T) {
	for name, build := range advertisedScreens() {
		t.Run(name, func(t *testing.T) {
			base, screen := build(t)
			advertised := map[string]bool{}
			typed := false
			for _, it := range base.footerItems(screen) {
				typed = typed || it.typed
				for _, k := range it.keys {
					advertised[k] = true
				}
			}
			if len(advertised) == 0 && !typed {
				t.Fatalf("%s advertises nothing at all", name)
			}
			for _, key := range everyKey() {
				// What a screen that says "type" does with a printable key is
				// type it, which is the whole of what that hint teaches.
				if advertised[key] || (typed && len([]rune(key)) == 1) {
					continue
				}
				before := fingerprint(base)
				after, cmd := base.Update(pressFor(key))
				// A refusal is a key that did nothing and said why — H on a section's
				// header, where it would take several entries down at once — so it is
				// not an action that has to be taught in the footer.
				done := after.(Model)
				if done.flash != "" && done.flash == done.flashBad {
					done.flash = ""
				}
				if fingerprint(done) == before && cmd == nil {
					continue
				}
				// Every key is pressed on the same screen, since one that does nothing
				// leaves nothing of itself for the next. This one did: `d` deletes a
				// profile, and the keys after it would be pressed on another screen.
				base, _ = build(t)
				t.Errorf("%s answers to %q but its footer never says so:\n  %s",
					name, key, plain(fitHintBar(0, footerMaxLines, base.footerItems(screen)...)))
			}
		})
	}
}

// The converse of the test above: a key the footer explains twice.
//
// A hint bar can hide a collision when the two entries land eight slots and a
// line-wrap apart, and only one of them runs. The dashboard printed `t
// to-do/note` among the note tile's actions and `t theme` among its own pane
// keys, on two lines of the same bar — and dashboardKeys answers `t` in its
// own switch and returns handled, so the theme form opened and the tile's
// declared action was unreachable. One key, two verbs on screen, one of them
// a lie.
//
// Over the same screens as the advertisement test, because a collision is
// only a collision on a screen that shows both halves.
func TestNoScreenAdvertisesOneKeyAsTwoVerbs(t *testing.T) {
	for name, build := range advertisedScreens() {
		t.Run(name, func(t *testing.T) {
			m, screen := build(t)
			verbs := map[string]string{}
			for _, it := range m.footerItems(screen) {
				for _, k := range it.keys {
					if prev, seen := verbs[k]; seen && prev != it.label {
						t.Errorf("%s advertises %q as both %q and %q:\n  %s",
							name, k, prev, it.label,
							plain(fitHintBar(0, footerMaxLines, m.footerItems(screen)...)))
						continue
					}
					verbs[k] = it.label
				}
			}
		})
	}
}

// everyKey is what a person can press without contorting: the alphabet in both
// cases, the punctuation this app has ever bound, and the named keys.
func everyKey() []string {
	var out []string
	for c := 'a'; c <= 'z'; c++ {
		out = append(out, string(c), strings.ToUpper(string(c)))
	}
	out = append(out,
		"[", "]", "{", "}", "<", ">", "/", ":", ".", ",", "-", "=", "?", "!", "@", "#", "$", "%",
		"up", "down", "left", "right", "enter", "esc", "tab", "shift+tab", "home", "end", "pgup", "pgdown", " ",
		"ctrl+c", "ctrl+k", "ctrl+u", "ctrl+d", "ctrl+z",
	)
	return out
}

// A key a screen advertises is replayed through Update by the press built for
// it, so the press has to be the one the keyboard sends: the same name back from
// String, which is what every handler switches on, and no text for a key that is
// not a character. A press of shift+tab carrying "shift+tab" as its text reads as
// the key to rta's own switches and as nine typed letters to the box under them,
// which is where a replayed key goes when the screen hands it on.
//
// Every key a binding names, every key a built-in's actions and toggles take, and
// every key a screen's bar teaches. The space bar is left out: the vocabulary
// spells it " " beside "space", and the keyboard reports it as "space" alone.
func TestAPressReplaysAsTheKeyboardSendsIt(t *testing.T) {
	keys := map[string]bool{}
	for _, b := range []binding{
		bindQuit, bindHelp, bindBack, bindOpen, bindRerun, bindEdit, bindCopy, bindMove, bindHide, bindView,
		bindUnlock, bindPlugin, bindTheme, bindConfig, bindProfile, bindUse, bindNew, bindRemove, bindSecret,
		bindEnvironment, bindFastSubmit, bindBrowse, bindAdd, bindAddResult, bindSearch, bindToggle, bindSort,
		bindFilter, bindColumns, bindWrap, bindWiden, bindTurn, bindInspect, bindFields, bindStep, bindCopyField, bindCopyRecord,
		bindMore, bindTrust, bindAllow, bindFold, bindFoldAll, bindSelect, bindScroll, bindColumn, bindPage,
		bindEnds, bindPageView, bindCommands, bindNextProblem, bindUndo, bindSize, bindFind, bindSearchPage, bindMatch,
	} {
		for _, k := range b.keys {
			keys[k] = true
		}
	}
	for _, c := range realRegistry(t).Capabilities() {
		for _, a := range c.Actions {
			keys[a.Key] = true
		}
		for _, tg := range c.Toggles {
			keys[tg.Key] = true
		}
	}
	for _, build := range advertisedScreens() {
		m, screen := build(t)
		for _, it := range m.footerItems(screen) {
			for _, k := range it.keys {
				keys[k] = true
			}
		}
	}
	for k := range keys {
		if strings.TrimSpace(k) == "" {
			continue
		}
		p := pressFor(k)
		if p.String() != k {
			t.Errorf("the press for %q reads back as %q", k, p.String())
		}
		switch {
		case len([]rune(k)) == 1 && p.Text != k:
			t.Errorf("the press for %q carries the text %q", k, p.Text)
		case len([]rune(k)) > 1 && k != "space" && p.Text != "":
			t.Errorf("the press for %q carries the text %q, which a box would type", k, p.Text)
		}
	}
}

// fingerprint is everything a key press could visibly move. Compared rather
// than inspected: the question is only "did that do anything", and listing
// what each key is allowed to change would be the same drift this test exists
// to catch, written twice.
func fingerprint(m Model) string {
	asked := "-"
	if m.dialog != nil {
		asked = fmt.Sprintf("%d:%d", m.dialog.id, m.dialog.focus)
	}
	return fmt.Sprintf("%v|%d|%d|%d|%d|%d|%d|%q|%v|%v|%v|%v|%d|%q|%d|%q|%v|%v|%q|%v|%s|%d|%v|%d|%v|%v|%v|%v|%d|%v|%v|%v|%v|%v|%v",
		m.mode, m.selected, m.pluginSel, m.pluginScroll, m.profileSel, m.profileScroll,
		m.row, m.query, m.searchEditing, m.form != nil, m.themeForm != nil,
		m.pick != nil, len(m.trail), m.flash, m.tickGen, m.armedDelete, m.armed != nil, m.previewing,
		m.header, m.folds, asked, m.list.Index(), m.list.FilterState(), m.viewport.YOffset(), m.commands != nil,
		m.inspect.open, m.inspect.focus, m.inspect.field, m.inspect.top, m.filter, m.result.lens.filters, m.result.lens.find,
		m.full, m.beside != nil, m.beside != nil && m.beside.list)
}

// One idea, one word, one notation — everywhere. Three spellings of "the
// arrow keys move the cursor" (↑↓←→, ↑↓, ↑/↓) is the kind of small
// incoherence that makes a person check the documentation for something they
// already knew.
//
// The record of a row adds the one that is another idea: its up and down move the
// field cursor, and its left and right swap the row it is of. Drawn as the
// dashboard's four arrows, they would promise a cursor that moves four ways.
func TestOneNotationForMovingACursor(t *testing.T) {
	m, _ := realModel(t, 120, 40)
	seen := map[string]bool{}
	collect := func(footer string) {
		for _, f := range strings.Fields(footer) {
			if strings.ContainsAny(f, "↑↓←→") {
				seen[f] = true
			}
		}
	}
	collect(footerOf(m.dashboardView(), footerMaxLines))
	collect(footerOf(m.pluginsView(), footerMaxLines))
	record := keysOn(t, deploysOn(t, 12, 160, 40), "space")
	collect(barOf(record))
	if seen[bindStep.display] {
		t.Errorf("a list beside its record, whose rows the arrows walk, has %q", bindStep.display)
	}
	collect(barOf(keysOn(t, record, "tab")))
	for glyph := range seen {
		if glyph != bindSelect.display && glyph != bindScroll.display && glyph != bindStep.display {
			t.Errorf("another arrow notation appeared: %q (vocabulary has %q, %q and %q)",
				glyph, bindSelect.display, bindScroll.display, bindStep.display)
		}
	}
}

// The vocabulary is only worth having if it is unambiguous: two bindings
// answering to the same key would make "what does this key do" depend on
// which switch statement happened to see it first.
func TestNoTwoBindingsClaimTheSameKeyWithDifferentWords(t *testing.T) {
	all := map[string]binding{
		"quit": bindQuit, "back": bindBack, "open": bindOpen, "rerun": bindRerun,
		"edit": bindEdit, "copy": bindCopy, "move": bindMove, "hide": bindHide,
		"plugins": bindPlugin, "browse": bindBrowse, "search": bindSearch,
		"toggle": bindToggle, "commands": bindCommands, "next problem": bindNextProblem,
		"undo": bindUndo, "resize": bindSize,
	}
	owner := map[string]string{}
	for name, b := range all {
		if b.display == "" || b.label == "" {
			t.Errorf("%s has no display or label", name)
		}
		for _, k := range b.keys {
			if prev, dup := owner[k]; dup {
				t.Errorf("key %q is claimed by both %s and %s", k, prev, name)
			}
			owner[k] = name
		}
	}
}

// Every alias the vocabulary advertises has to actually work, or the table
// is documentation that lies. These are the habits people arrive with — vim
// motions, tab, the shifted bracket keys — and they were all implemented
// without any screen or comment saying so.
func TestDeclaredAliasesActuallyDoTheSameThing(t *testing.T) {
	cases := []struct {
		name     string
		primary  string
		aliases  []string
		observe  func(Model) any
		setupNav bool
	}{
		{
			name: "move selection right", primary: "right", aliases: []string{"l", "tab"},
			observe: func(m Model) any { return m.selected },
		},
		{
			name: "move selection down", primary: "down", aliases: []string{"j"},
			observe: func(m Model) any { return m.selected },
		},
		{
			name: "open the command list", primary: "ctrl+k", aliases: []string{":"},
			observe: func(m Model) any { return m.commands != nil },
		},
	}
	for _, tc := range cases {
		base, _ := realModel(t, 120, 40)
		// On a tile, where every one of these keys has something to act on.
		base.selected = 1
		want := tc.observe(press(t, base, tc.primary))
		for _, alias := range tc.aliases {
			if got := tc.observe(press(t, base, alias)); got != want {
				t.Errorf("%s: %q gave %v but its alias %q gave %v",
					tc.name, tc.primary, want, alias, got)
			}
		}
	}
}

// Leaving works the same way from every screen that has somewhere to go
// back to. A person who learns esc on one screen must not have to re-learn
// it on the next.
func TestEscapeGoesBackFromEveryScreenThatHasABack(t *testing.T) {
	base, _ := realModel(t, 120, 40)
	base.selected = 1
	plugins := press(t, base, "p")
	if plugins.mode != modePlugins {
		t.Fatalf("p did not open the plugin inventory: %v", plugins.mode)
	}
	if back := press(t, plugins, "esc"); back.mode != modeDashboard {
		t.Errorf("esc from plugins went to %v, want the dashboard", back.mode)
	}
	browse := press(t, base, "b")
	if browse.mode != modeBrowse {
		t.Fatalf("b did not open the catalogue: %v", browse.mode)
	}
	if back := press(t, browse, "esc"); back.mode != modeDashboard {
		t.Errorf("esc from the catalogue went to %v, want the dashboard", back.mode)
	}
	th := press(t, base, "t")
	if th.mode != modeTheme {
		t.Fatalf("t did not open the theme editor: %v", th.mode)
	}
	if back := press(t, th, "esc"); back.mode != modeDashboard {
		t.Errorf("esc from the theme editor went to %v, want the dashboard", back.mode)
	}

	// The copy picker returns to the result it was opened from, not the
	// dashboard — unlike the screens above, it is reached from modeResult,
	// never from base directly.
	withResult, _ := base.Update(resultMsg{
		cap: plugin.Capability{ID: "gen.password", Safety: plugin.Read, Copy: "Password"},
		view: view.Table{
			Columns: []view.Column{{Name: "Password"}},
			Rows:    [][]string{{"a"}, {"b"}},
		},
	})
	pick := press(t, withResult.(Model), "c")
	if pick.mode != modePick {
		t.Fatalf("c did not open the copy picker: %v", pick.mode)
	}
	if back := press(t, pick, "esc"); back.mode != modeResult {
		t.Errorf("esc from the copy picker went to %v, want the result it was opened from", back.mode)
	}
}

// q quits from everywhere, because the one key nobody should have to look
// up is the one that gets you out.
func TestQuitWorksFromEveryScreen(t *testing.T) {
	base, _ := realModel(t, 120, 40)
	base.selected = 1
	screens := map[string]Model{
		"dashboard": base,
		"plugins":   press(t, base, "p"),
		"browse":    press(t, base, "b"),
	}
	for name, m := range screens {
		if _, cmd := m.Update(tea.KeyPressMsg{Code: 'q', Text: "q"}); cmd == nil {
			t.Errorf("q on the %s screen did not quit", name)
		}
	}
}

// Tab is advertised as a way to select a tile, and shift+tab did nothing: a
// hand that reaches for the reverse of a key the footer teaches got silence, and
// the way back to the search bar from the last tile of a long dashboard was one
// arrow at a time. It walks the same stops backwards and ends on the bar.
func TestShiftTabWalksBackWhatTabWalks(t *testing.T) {
	m, _ := realModel(t, 120, 40)
	step := func(m Model, k tea.KeyPressMsg) Model {
		out, _ := m.Update(k)
		return out.(Model)
	}
	tab := tea.KeyPressMsg{Code: tea.KeyTab}
	back := tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift}

	m = onSearchLine(m)
	one := step(m, tab)
	two := step(one, tab)
	if one.currentStop() == m.currentStop() || two.currentStop() == one.currentStop() {
		t.Fatalf("tab did not move the selection: %v, %v, %v", m.currentStop(), one.currentStop(), two.currentStop())
	}
	if got := step(two, back); got.currentStop() != one.currentStop() {
		t.Errorf("shift+tab from the second stop is on %v, want the first, %v", got.currentStop(), one.currentStop())
	}
	if got := step(one, back); got.selected != 0 {
		t.Errorf("shift+tab from the first stop is on %v, want the search bar", got.currentStop())
	}
	if got := step(m, back); got.selected != 0 {
		t.Errorf("shift+tab on the search bar moved the selection to %v", got.currentStop())
	}
}

// Home and end are the first and the last place the selection rests: what a hand
// reaches for on a dashboard longer than the screen, where the last tile was one
// arrow per row away. They answer from the search bar as tab does, scroll the
// window to the tile they select, and are no letters of a query, so the box that
// holds the keyboard leaves them alone.
func TestHomeAndEndSelectTheFirstAndTheLastTile(t *testing.T) {
	m, _ := realModel(t, 60, 24)
	step := func(m Model, code rune) Model {
		out, _ := m.Update(tea.KeyPressMsg{Code: code})
		return out.(Model)
	}
	m = onSearchLine(m)
	if m.selected != 0 || len(m.tiles) < 5 {
		t.Fatalf("the test needs the cold start over several tiles: selected %d of %d", m.selected, len(m.tiles))
	}
	if m.maxScroll() == 0 {
		t.Fatal("every tile is on screen, so nothing here scrolls")
	}

	last := step(m, tea.KeyEnd)
	if want := len(m.tiles) - 1; last.selected != want {
		t.Fatalf("end from the search bar selected %d, want the last tile, %d", last.selected, want)
	}
	if !selectionIsWhole(last) {
		t.Errorf("the last tile is not in the window: %s", canvasOf(last))
	}
	if again := step(last, tea.KeyEnd); again.selected != last.selected || again.scroll != last.scroll {
		t.Errorf("end on the last tile moved the selection to %d, scroll %d", again.selected, again.scroll)
	}

	first := step(last, tea.KeyHome)
	if first.selected != 1 || first.scroll != 0 {
		t.Errorf("home from the last tile selected %d with scroll %d, want the first tile with the window at the top", first.selected, first.scroll)
	}
	middle := step(step(m, tea.KeyDown), tea.KeyDown)
	if got := step(middle, tea.KeyEnd); got.selected != len(m.tiles)-1 {
		t.Errorf("end from tile %d selected %d, want the last", middle.selected, got.selected)
	}

	typing := m
	typing.searchEditing, typing.query = true, "ab"
	for _, code := range []rune{tea.KeyHome, tea.KeyEnd} {
		if got := step(typing, code); got.selected != 0 || got.query != "ab" || !got.searchEditing {
			t.Errorf("a key that is no letter changed the search being typed: selected %d, query %q, editing %v", got.selected, got.query, got.searchEditing)
		}
	}
}

// On a dashboard that groups its tiles the places the selection rests include
// the headers, and a folded section at the end holds no tile to rest on.
func TestHomeAndEndRestOnTheHeadersOfSectionsAtTheEdges(t *testing.T) {
	dash := config.Dashboard{Tiles: []config.Tile{
		{ID: "alpha.status", Section: "databases"}, {ID: "beta.status", Section: "databases"}, {ID: "gamma.status", Section: "edge"},
	}}
	m := sectioned(t, dash, 120, 40)
	step := func(m Model, code rune) Model {
		out, _ := m.Update(tea.KeyPressMsg{Code: code})
		return out.(Model)
	}
	if got := step(m, tea.KeyEnd); got.selected != len(m.tiles)-1 {
		t.Errorf("end selected %d with every section open, want the last tile, %d", got.selected, len(m.tiles)-1)
	}
	folded := press(t, step(m, tea.KeyEnd), "Z")
	if end := step(folded, tea.KeyEnd); end.selected != -1 || end.header != "edge" {
		t.Errorf("end with every section folded rests on tile %d, header %q, want the header of the last section", end.selected, end.header)
	}
	if home := step(folded, tea.KeyHome); home.selected != -1 || home.header != "databases" {
		t.Errorf("home rests on tile %d, header %q, want the header of the first section", home.selected, home.header)
	}
}

func press(t *testing.T, m Model, key string) Model {
	t.Helper()
	out, _ := m.Update(pressFor(key))
	return out.(Model)
}

// What the bars offer is listed in more than a hundred places, and a hint is a large struct:
// what makes one is short enough for the compiler to write it out in each of them.
func TestAHintIsNotWrittenOutWhereItIsListed(t *testing.T) {
	file, err := parser.ParseFile(token.NewFileSet(), "keys.go", nil, parser.ParseComments)
	if err != nil {
		t.Fatal(err)
	}
	makes := 0
	for _, decl := range file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Type.Results == nil || len(fn.Type.Results.List) != 1 {
			continue
		}
		if made, ok := fn.Type.Results.List[0].Type.(*ast.Ident); !ok || made.Name != "hintItem" {
			continue
		}
		makes++
		if fn.Doc == nil || !slices.ContainsFunc(fn.Doc.List, func(c *ast.Comment) bool { return c.Text == "//go:noinline" }) {
			t.Errorf("%s makes a hint and has no //go:noinline (item says why)", fn.Name.Name)
		}
	}
	if makes < 8 {
		t.Errorf("found %d functions that make a hint, want the eight there are at least", makes)
	}
}
