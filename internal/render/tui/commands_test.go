package tui

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// openList is ctrl+k on m, which has to have opened the list.
func openList(t *testing.T, m Model) Model {
	t.Helper()
	open := press(t, m, "ctrl+k")
	if open.commands == nil {
		t.Fatalf("ctrl+k opened no list over %v", m.mode)
	}
	return open
}

// highlight puts the list's highlight on the entry of index i, as the arrows
// would, and fails when a query has left it out.
func highlight(t *testing.T, m Model, i int) Model {
	t.Helper()
	at := slices.Index(m.commands.shown, i)
	if at < 0 {
		t.Fatalf("entry %d (%q) is not shown", i, m.commands.entries[i].label)
	}
	l := *m.commands
	l.highlight = at
	m.commands = &l
	return m
}

// entryNamed is the index of the first entry with that label and source.
func entryNamed(t *testing.T, m Model, label, source string) int {
	t.Helper()
	for i, c := range m.commands.entries {
		if c.label == label && c.source == source {
			return i
		}
	}
	var have []string
	for _, c := range m.commands.entries {
		have = append(have, c.source+":"+c.label)
	}
	t.Fatalf("no %s entry %q among %v", source, label, have)
	return -1
}

// closed is m as the screen under the list is, the list left out: what the
// fingerprint of a screen the list was opened over has to stay.
func closed(m Model) Model {
	m.commands = nil
	return m
}

// gateScreens are the screens the list holds only the gate's own keys over:
// leaving one goes through its own esc and its question.
func gateScreens() map[string]func(*testing.T) (Model, mode) {
	return map[string]func(*testing.T) (Model, mode){
		"form": func(t *testing.T) (Model, mode) {
			var doneLog []int
			m := press(t, listResult(t, listRegistry(t, &doneLog)), "a")
			if m.mode != modeForm {
				t.Fatalf("a on the notes opened %v, want the add form", m.mode)
			}
			return m, modeForm
		},
		"theme": func(t *testing.T) (Model, mode) {
			m, _ := realModel(t, 120, 40)
			m.selected = 1
			return press(t, m, "t"), modeTheme
		},
	}
}

// The list is where every verb of the screen can be found by name, so it has
// to hold every one: whatever the footer, the `?` overlay and the drift test
// read for the screen, outside the keys that only move a cursor, and both
// halves of a hint that teaches two verbs on one key pair.
func TestTheCommandListHoldsEveryVerbTheScreenAnswers(t *testing.T) {
	screens := advertisedScreens()
	for name, build := range gateScreens() {
		screens[name] = build
	}
	for name, build := range screens {
		if name == "dialog" || name == "running" {
			continue // not offered there (TestTheListIsNotOfferedOverAGate)
		}
		t.Run(name, func(t *testing.T) {
			m, screen := build(t)
			gate := commandGate(screen)
			items := m.footerItems(screen)
			open := openList(t, m)
			has := func(key string) bool {
				for _, c := range open.commands.entries {
					if c.kind == commandKey && slices.Contains(c.keys, key) {
						return true
					}
				}
				return false
			}
			for _, it := range items {
				if len(it.keys) == 0 || slices.Contains(it.keys, "ctrl+k") {
					continue
				}
				if !gate && it.group == groupNavigate && it.rank > rankLeave {
					continue
				}
				if len(it.verbs) > 0 {
					for _, v := range it.verbs {
						if !has(v.keys[0]) {
							t.Errorf("%s offers %q %q and the list has no entry for it", name, v.keys[0], v.label)
						}
					}
					continue
				}
				if !slices.ContainsFunc(it.keys, has) {
					t.Errorf("%s offers %q %q and the list has no entry for it", name, it.display, plain(it.label))
				}
			}
			if gate {
				for _, c := range open.commands.entries {
					if c.source != "screen" {
						t.Errorf("over the %s gate the list offers %s %q, want only the gate's own keys", name, c.source, c.label)
					}
				}
			}
		})
	}
	// The two pairs a bar shows as one hint are two entries.
	m, _ := realModel(t, 120, 40)
	m.selected = 1
	open := openList(t, m)
	for _, want := range [][2]string{{"[", "move tile back"}, {"]", "move tile forward"}, {"V", "next view"}, {"v", "previous view"}} {
		i := entryNamed(t, open, want[1], "screen")
		if open.commands.entries[i].key != want[0] {
			t.Errorf("%q runs %q, want %q", want[1], open.commands.entries[i].key, want[0])
		}
	}
}

// An entry is its key, pressed from a list: whatever the key does on the
// screen, the entry does, through the same handler, the same gates and the same
// guards, because it is the same press. Held for every key entry of every
// screen the drift test knows.
func TestACommandDoesWhatItsKeyDoes(t *testing.T) {
	screens := advertisedScreens()
	for name, build := range gateScreens() {
		screens[name] = build
	}
	for name, build := range screens {
		if name == "dialog" || name == "running" {
			continue
		}
		t.Run(name, func(t *testing.T) {
			m, _ := build(t)
			entries := openList(t, m).commands.entries
			for i, c := range entries {
				if c.kind != commandKey {
					continue
				}
				direct, _ := build(t)
				want := fingerprint(press(t, direct, c.key))
				listed, _ := build(t)
				got := fingerprint(press(t, highlight(t, openList(t, listed), i), "enter"))
				if got != want {
					t.Errorf("%q %q from the list gave\n  %s\nand the key gave\n  %s", c.key, c.label, got, want)
				}
			}
		})
	}
}

// Off the dashboard the panes are still one entry away, and each lands where
// its key lands from the dashboard.
func TestEveryDashboardPaneIsOfferedOffTheDashboard(t *testing.T) {
	for _, pane := range []struct{ label, key string }{
		{"profiles", "f"}, {"plugins", "p"}, {"theme", "t"}, {"browse", "b"}, {"unlock store", "U"}, {"dashboard", ""},
	} {
		t.Run(pane.label, func(t *testing.T) {
			dash, _ := realModel(t, 120, 40)
			dash.selected = 1
			landed := dash
			landed.mode = modeDashboard
			if pane.key != "" {
				landed = press(t, dash, pane.key)
			}
			var doneLog []int
			page := listResult(t, listRegistry(t, &doneLog))
			open := openList(t, page)
			i := entryNamed(t, open, pane.label, "dashboard")
			if c := open.commands.entries[i]; c.live || (pane.key != "" && c.key != pane.key) {
				t.Errorf("%q shows %q live=%v, want %q drawn as the dashboard's", pane.label, c.key, c.live, pane.key)
			}
			ran := press(t, highlight(t, open, i), "enter")
			// A key that leaves the dashboard where it was — U with no store to
			// open, which says so — leaves the page where it was too, saying the
			// same.
			want := landed.mode
			if pane.key != "" && landed.mode == modeDashboard {
				want = modeResult
			}
			if ran.mode != want || (ran.dialog != nil) != (landed.dialog != nil) || ran.flash != landed.flash {
				t.Errorf("%q from a result page landed on %v (dialog %v, %q), and %q on the dashboard on %v (dialog %v, %q)",
					pane.label, ran.mode, ran.dialog != nil, ran.flash, pane.key, landed.mode, landed.dialog != nil, landed.flash)
			}
		})
	}
	// On the dashboard they are its own keys, and not a second entry each.
	dash, _ := realModel(t, 120, 40)
	dash.selected = 1
	for _, c := range openList(t, dash).commands.entries {
		if c.source == "dashboard" {
			t.Errorf("the dashboard offers itself %q", c.label)
		}
	}
}

// Over a question, an armed answer, an armed delete and a running call any
// other key cancels or does nothing, and ctrl+k and `:` are any other key: a
// list opened there would turn a cancel into a place from which enter runs
// something.
func TestTheListIsNotOfferedOverAGate(t *testing.T) {
	gates := map[string]func(*testing.T) Model{
		"dialog": func(t *testing.T) Model {
			m, _ := realModel(t, 120, 40)
			return m.openDialog(lockStoreDialog(time.Hour))
		},
		"armed answer": func(t *testing.T) Model {
			parkCall(t, "note.rm", "2", "would remove note 2")
			m := press(t, screenOf(t, "agent.pending", nil), "a")
			if m.armed == nil {
				t.Fatal("premise: a armed no answer")
			}
			return m
		},
		"armed delete": func(t *testing.T) Model {
			m := profileModel(t, twoProfileConfig())
			m.mode = modeProfiles
			m = press(t, m, "d")
			if m.armedDelete == "" {
				t.Fatal("premise: d armed no delete")
			}
			return m
		},
		"running": func(t *testing.T) Model {
			m, _ := realModel(t, 120, 40)
			m.mode = modeRunning
			return m
		},
	}
	for name, build := range gates {
		t.Run(name, func(t *testing.T) {
			m := build(t)
			if bar := plain(m.footerFor(m.mode)); strings.Contains(bar, "ctrl+k") {
				t.Errorf("the bar offers the list over the %s: %q", name, bar)
			}
			other := fingerprint(press(t, build(t), "%"))
			for _, key := range []string{"ctrl+k", ":"} {
				got := press(t, build(t), key)
				if got.commands != nil {
					t.Errorf("%s opened the list over the %s", key, name)
				}
				if fingerprint(got) != other {
					t.Errorf("%s over the %s did something other than any other key:\n  %s\nwant\n  %s",
						key, name, fingerprint(got), other)
				}
			}
		})
	}
}

// Nothing the list does short of enter runs anything: not the keys that move
// its highlight, not typing, not a paste, not a click on an entry, not the
// wheel, and not closing it. The screen under it is what it was.
func TestNothingRunsWithoutEnter(t *testing.T) {
	sources := map[string]func(*testing.T) Model{
		"dashboard": func(t *testing.T) Model {
			m, _ := realModel(t, 120, 40)
			m.selected = 1
			return m
		},
		"result": func(t *testing.T) Model {
			var doneLog []int
			return listResult(t, listRegistry(t, &doneLog))
		},
		"queue": func(t *testing.T) Model {
			parkCall(t, "note.rm", "2", "would remove note 2")
			return screenOf(t, "agent.pending", nil)
		},
		"catalogue": func(t *testing.T) Model {
			m, _ := realModel(t, 120, 40)
			m.mode = modeBrowse
			return m
		},
	}
	for name, build := range sources {
		t.Run(name, func(t *testing.T) {
			base := build(t)
			before := fingerprint(base)
			m := openList(t, base)
			step := func(what string, msg tea.Msg) {
				t.Helper()
				out, cmd := m.Update(msg)
				m = out.(Model)
				if cmd != nil || m.mode != base.mode || fingerprint(closed(m)) != before {
					t.Fatalf("%s on the list over the %s did something: mode %v, cmd %v\n  %s\nwas\n  %s",
						what, name, m.mode, cmd != nil, fingerprint(closed(m)), before)
				}
				if m.commands == nil {
					t.Fatalf("%s closed the list", what)
				}
			}
			for _, key := range []string{
				"down", "down", "up", "pgdown", "pgup", "end", "home", "tab", "shift+tab", "ctrl+n", "ctrl+p",
				"x", "d", "a", "w", "q", "space", "backspace", "r", "m", "ctrl+w", "n", "o", "t", "e", "ctrl+u",
			} {
				step(key, pressFor(key))
			}
			step("a paste", tea.PasteMsg{Content: "note.rm\nid=2\x1b[2J"})
			if strings.ContainsAny(m.commands.query, "\n\x1b") {
				t.Errorf("a paste put %q in the query", m.commands.query)
			}
			step("ctrl+u", pressFor("ctrl+u"))
			box := m.commandsGeometry()
			step("a click on an entry", tea.MouseClickMsg{X: box.x + 4, Y: box.first + 1 + m.banner, Button: tea.MouseLeft})
			if m.commands.highlight != 1 {
				t.Errorf("a click on the second entry left the highlight on %d", m.commands.highlight)
			}
			step("the wheel", tea.MouseWheelMsg{X: box.x + 4, Y: box.first + m.banner, Button: tea.MouseWheelDown})
			step("the wheel", tea.MouseWheelMsg{X: box.x + 4, Y: box.first + m.banner, Button: tea.MouseWheelUp})

			// A click outside the box closes it and is not the screen's click:
			// on the dashboard the last row is a tile, and a click there opens
			// one.
			out, cmd := m.Update(tea.MouseClickMsg{X: 2, Y: m.height - 3 + m.banner, Button: tea.MouseLeft})
			if got := out.(Model); got.commands != nil || cmd != nil || fingerprint(got) != before {
				t.Errorf("a click outside the box: list open %v, cmd %v\n  %s\nwas\n  %s",
					got.commands != nil, cmd != nil, fingerprint(got), before)
			}
			for _, key := range []string{"esc", "ctrl+k"} {
				out, cmd := openList(t, base).Update(pressFor(key))
				if got := out.(Model); got.commands != nil || cmd != nil || fingerprint(got) != before {
					t.Errorf("%s left the list open %v or ran something", key, got.commands != nil)
				}
			}
			emptied := openList(t, base)
			if out, _ := emptied.Update(pressFor("backspace")); out.(Model).commands != nil {
				t.Error("backspace on an empty query left the list open")
			}
		})
	}
}

// The list is a snapshot of the screen it was opened over, and the screen goes
// on changing under it: a live page refreshes, a tile moves, a plugin sweep
// changes the digest under `t approve`. An entry acts on what was shown when
// the list opened or not at all.
// The highlight stops at the first entry and at the last, by every key that moves
// it. up on the list as it opens is the first key many people press in one.
func TestTheHighlightStopsAtBothEndsOfTheList(t *testing.T) {
	for _, c := range []struct {
		keys []string
		last bool
	}{
		{[]string{"up"}, false},
		{[]string{"ctrl+p"}, false},
		{[]string{"shift+tab"}, false},
		{[]string{"pgup"}, false},
		{[]string{"end", "down"}, true},
		{[]string{"end", "ctrl+n"}, true},
		{[]string{"end", "tab"}, true},
		{[]string{"end", "pgdown"}, true},
	} {
		t.Run(strings.Join(c.keys, " "), func(t *testing.T) {
			m := keysOn(t, openList(t, deploysOn(t, 3, 100, 30)), c.keys...)
			want := 0
			if c.last {
				want = len(m.commands.shown) - 1
			}
			if m.commands.highlight != want {
				t.Errorf("the highlight is on %d of %d, want %d", m.commands.highlight, len(m.commands.shown), want)
			}
			if _, ok := m.commands.highlighted(); !ok || !strings.Contains(plain(m.View().Content), "pick") {
				t.Errorf("nothing is highlighted, or the list is not drawn:\n%s", plain(m.View().Content))
			}
		})
	}
}

func TestAChangedScreenRefusesTheCommand(t *testing.T) {
	const refusal = "the screen changed under the list — nothing ran"
	t.Run("a refresh removed the row", func(t *testing.T) {
		var doneLog []int
		m := press(t, listResult(t, listRegistry(t, &doneLog)), "down")
		m = openList(t, m)
		i := entryNamed(t, m, "done", "row")
		gone, _ := m.Update(resultMsg{cap: m.current, view: view.Table{
			Columns: []view.Column{{Name: "ID", Kind: view.KindNumber}, {Name: "Task"}},
			Rows:    [][]string{{"1", "first"}},
			Total:   1,
		}})
		out, cmd := highlight(t, gone.(Model), i).Update(pressFor("enter"))
		got := out.(Model)
		if got.flash != refusal || got.mode != modeResult || cmd != nil || got.commands != nil {
			t.Errorf("enter after the row left: mode %v, cmd %v, flash %q", got.mode, cmd != nil, got.flash)
		}
	})
	t.Run("the tile selection moved", func(t *testing.T) {
		m, _ := realModel(t, 120, 40)
		m.selected = 1
		m = openList(t, m)
		i := slices.IndexFunc(m.commands.entries, func(c command) bool { return c.source == "screen" && c.key == "enter" })
		if i < 0 {
			t.Fatal("no enter entry on the dashboard")
		}
		m.selected = 2
		out, cmd := highlight(t, m, i).Update(pressFor("enter"))
		if got := out.(Model); got.flash != refusal || got.mode != modeDashboard || cmd != nil {
			t.Errorf("enter after the selection moved: mode %v, cmd %v, flash %q", got.mode, cmd != nil, got.flash)
		}
	})
	t.Run("the plugin's digest changed", func(t *testing.T) {
		m := paneWithUntrusted(t)
		m.mode = modePlugins
		m = openList(t, m)
		i := entryNamed(t, m, "approve", "screen")
		plugins := slices.Clone(m.plugins)
		plugins[m.pluginSel].origin.Digest = "sha256:" + strings.Repeat("0", 64)
		m.plugins = plugins
		before := m.plugins[m.pluginSel].decided
		out, _ := highlight(t, m, i).Update(pressFor("enter"))
		if got := out.(Model); got.flash != refusal || got.plugins[got.pluginSel].decided != before {
			t.Errorf("t after the digest changed: decided %v, flash %q", got.plugins[got.pluginSel].decided, got.flash)
		}
	})
}

// A capability picked by name is opened as typing its name opens it: fresh,
// with every input, wherever the page under the list was aimed. Only a row
// entry acts on the row, and only where the footer offers it.
func TestACapabilityFromTheListIsNeverAimed(t *testing.T) {
	roster := twoGrants(t)
	roster.lastValues = map[string]any{"server": "lab"}
	if len(roster.aimedElsewhere(roster.current)) == 0 {
		t.Fatal("premise: the roster is not aimed at another server")
	}
	m := typed(t, openList(t, roster), "grant.revoke")
	i := slices.IndexFunc(m.commands.entries, func(c command) bool {
		return c.kind == commandCapability && c.cap.ID == "grant.revoke"
	})
	if i < 0 {
		t.Fatal("no catalogue entry for grant.revoke")
	}
	ran := press(t, highlight(t, m, i), "enter")
	if ran.mode != modeForm || ran.form == nil || ran.current.ID != "grant.revoke" {
		t.Fatalf("grant.revoke from the list opened %v on %q, want its form", ran.mode, ran.current.ID)
	}
	if v := ran.form.values()["server"]; v != nil && v != "" {
		t.Errorf("grant.revoke from the list was aimed at %v", v)
	}
	if len(ran.lastValues) != 0 || len(ran.trail) != 0 || ran.origin != modeDashboard {
		t.Errorf("the page under the list was carried: last values %v, trail %d, origin %v",
			ran.lastValues, len(ran.trail), ran.origin)
	}
}

// `:` is the list's key wherever letters are commands, and a letter of the
// text wherever they are not: the search box, the catalogue's filter and a
// form's boxes type it.
func TestColonOpensTheListWhereLettersAreCommands(t *testing.T) {
	for name, build := range advertisedScreens() {
		if name == "dialog" || name == "running" {
			continue
		}
		t.Run(name, func(t *testing.T) {
			m, screen := build(t)
			if !m.helpOffered(screen) {
				t.Fatalf("premise: letters are commands on %s", name)
			}
			if got := press(t, m, ":"); got.commands == nil {
				t.Errorf(": opened no list on %s", name)
			}
		})
	}
	t.Run("search box", func(t *testing.T) {
		m, _ := realModel(t, 120, 40)
		m = typed(t, press(t, m, "/"), "kv")
		got := press(t, m, ":")
		if got.commands != nil || got.query != "kv:" {
			t.Errorf(": in the search box opened the list %v, query %q", got.commands != nil, got.query)
		}
		open := openList(t, m)
		if open.commands.query != "kv" {
			t.Errorf("ctrl+k over the search box took %q as its query, want the words typed", open.commands.query)
		}
	})
	t.Run("catalogue filter", func(t *testing.T) {
		m := filterFor(t, browsing(t), "demo")
		got := press(t, m, ":")
		if got.commands != nil || !strings.HasSuffix(got.list.FilterValue(), ":") {
			t.Errorf(": in the filter opened the list %v, filter %q", got.commands != nil, got.list.FilterValue())
		}
		if open := openList(t, m); open.commands.query != "demo" {
			t.Errorf("ctrl+k over the filter took %q as its query, want the filter's words", open.commands.query)
		}
	})
	t.Run("form", func(t *testing.T) {
		m, _ := gateScreens()["form"](t)
		got := press(t, m, ":")
		if got.commands != nil || got.mode != modeForm || !strings.Contains(*got.form.bindings["title"], ":") {
			t.Errorf(": on the form opened the list %v or typed nothing", got.commands != nil)
		}
		openList(t, m)
	})
	// b alone browses now.
	m, _ := realModel(t, 120, 40)
	m.selected = 1
	if got := press(t, m, "b"); got.mode != modeBrowse {
		t.Errorf("b went to %v, want the catalogue", got.mode)
	}
	if got := press(t, m, ":"); got.mode == modeBrowse {
		t.Error(": still browses")
	}
}

// listFrame is the frame with the list open, and fails when a line of it is
// wider than the terminal or the frame taller.
func listFrame(t *testing.T, m Model) []string {
	t.Helper()
	lines := strings.Split(m.View().Content, "\n")
	if len(lines) != m.height+m.banner {
		t.Errorf("the frame is %d lines on a terminal of %d", len(lines), m.height+m.banner)
	}
	for _, line := range lines {
		if w := ansi.StringWidth(line); w > m.width {
			t.Errorf("a line is %d cells on a terminal of %d: %q", w, m.width, plain(line))
		}
	}
	return lines
}

// The box at the sizes people use: under the header, the query on its first
// line, the highlight marked by more than a colour, and the list's own keys on
// the bar.
func TestTheCommandListIsDrawnAt80x24And60Columns(t *testing.T) {
	for _, width := range []int{80, 60} {
		m, _ := realModel(t, width, 24)
		m.selected = 1
		lines := listFrame(t, openList(t, m))
		// Under the header and the strip, which is where a waiting call is said.
		box := lines[stripRow+1:]
		if !strings.Contains(plain(box[0]), "commands") {
			t.Errorf("%d: the box's top border is not under the strip: %q", width, plain(box[0]))
		}
		if !strings.Contains(plain(box[1]), "› ") {
			t.Errorf("%d: no query line under the border: %q", width, plain(box[1]))
		}
		if !strings.Contains(plain(box[3]), "▸ ") {
			t.Errorf("%d: the first entry is not marked: %q", width, plain(box[3]))
		}
		if bar := plain(lines[len(lines)-1]); !strings.Contains(bar, "enter run") || !strings.Contains(bar, "esc close") {
			t.Errorf("%d: the bar is not the list's: %q", width, bar)
		}

		// A key typed is that key's entry, first.
		var doneLog []int
		page := listResult(t, listRegistry(t, &doneLog))
		sized, _ := page.Update(tea.WindowSizeMsg{Width: width, Height: 24})
		exact := typed(t, openList(t, sized.(Model)), "x")
		first := exact.commands.entries[exact.commands.shown[0]]
		if first.key != "x" || first.source != "row" {
			t.Errorf("%d: x put %q %q first", width, first.key, first.label)
		}
		lines = listFrame(t, exact)
		if line := plain(lines[4]); !strings.Contains(line, "▸ remove ⚠") || !strings.Contains(line, " x ") || !strings.Contains(line, "row") {
			t.Errorf("%d: the exact match is drawn %q", width, line)
		}
	}
}

// The columns are of everything the query finds, so nothing moves as the list scrolls: what
// is said of an entry began further left or right on each page, by the longest name on it.
func TestTheColumnsOfTheCommandListStayAsItScrolls(t *testing.T) {
	for _, width := range []int{80, 120} {
		for _, query := range []string{"", "s"} {
			m, _ := realModel(t, width, 24)
			m.selected = 1
			m = typed(t, openList(t, m), query)
			starts := map[int]bool{}
			for range 20 {
				entries, lines := commandRowsDrawn(m)
				for i, c := range entries {
					if at := strings.Index(plain(lines[i]), " "+strings.SplitN(c.detail, " ", 2)[0]+" "); c.detail != "" && c.cap.Title == "" && at > 0 {
						starts[lipgloss.Width(plain(lines[i])[:at])] = true
					}
				}
				m = press(t, m, "pgdown")
			}
			if len(starts) != 1 {
				t.Errorf("%d columns, %q: the details begin at the cells %v as the list scrolls", width, query, starts)
			}
		}
	}

	// And of what this query finds: a list of short names gives the details the room.
	installed, _ := realModel(t, 120, 24)
	all := openList(t, installed)
	if few := typed(t, all, "gen."); few.commandsGeometry().label >= all.commandsGeometry().label {
		t.Errorf("the names of gen have %d cells, and those of everything %d", few.commandsGeometry().label, all.commandsGeometry().label)
	}

	// A name that leaves the details no room costs them where it is drawn and nowhere else.
	m := columnsModel(t, 80, 14)
	m.mode, m.selected = modeDashboard, 1
	m = openList(t, m)
	details, long := 0, false
	for range 20 {
		entries, lines := commandRowsDrawn(m)
		beside := slices.ContainsFunc(entries, func(c command) bool { return strings.HasPrefix(c.cap.ID, longNamed) })
		long = long || beside
		for i, c := range entries {
			if c.detail == "" || beside {
				continue
			}
			details++
			if !strings.Contains(plain(lines[i]), " "+strings.SplitN(c.detail, " ", 2)[0]+" ") {
				t.Errorf("at 80 columns %q does not say what it does, for a long name on another page: %q", c.label, plain(lines[i]))
			}
		}
		m = press(t, m, "pgdown")
	}
	if details == 0 || !long {
		t.Errorf("premise: %d entries with a detail are on a page without a long name, and one is on another: %v", details, long)
	}
}

// A query that finds nothing says so, and one long enough to be a misspelling
// is answered with what it most likely misspells, under a line that says that
// is what they are.
func TestAQueryThatFindsNothingOffersTheClosest(t *testing.T) {
	m, _ := realModel(t, 100, 30)
	m.selected = 1
	none := typed(t, openList(t, m), "xyzzy")
	if len(none.commands.shown) != 0 {
		t.Fatalf("xyzzy found %d entries", len(none.commands.shown))
	}
	if frame := plain(none.View().Content); !strings.Contains(frame, `nothing here answers to "xyzzy"`) {
		t.Errorf("no match is not said:\n%s", frame)
	}
	near := typed(t, openList(t, m), "pasword")
	if !near.commands.closest || len(near.commands.shown) == 0 {
		t.Fatalf("pasword offered nothing close: %v", near.commands.shown)
	}
	if frame := plain(near.View().Content); !strings.Contains(frame, `nothing answers to "pasword" — closest:`) {
		t.Errorf("the closest are not said to be:\n%s", frame)
	}
	if !slices.ContainsFunc(near.commands.shown, func(i int) bool { return near.commands.entries[i].cap.ID == "gen.password" }) {
		t.Errorf("pasword is not offered gen.password")
	}
}

// A call typed as the hints write one opens its form with what it stated, as
// the search bar does, and a secret typed into the list's line is refused there.
func TestACallTypedIntoTheListOpensItsFormFilled(t *testing.T) {
	m, _ := realModel(t, 120, 40)
	m.selected = 1
	open := typed(t, openList(t, m), "note.add title=standup")
	first := open.commands.entries[open.commands.shown[0]]
	if first.kind != commandCapability || first.cap.ID != "note.add" {
		t.Fatalf("the call found %q first", first.label)
	}
	ran := press(t, open, "enter")
	if ran.mode != modeForm || *ran.form.bindings["title"] != "standup" {
		t.Errorf("enter opened %v without the stated title", ran.mode)
	}
	secret := typed(t, openList(t, m), "kv.set key=a value=b")
	if c := secret.commands.entries[secret.commands.shown[0]]; c.cap.ID != "kv.set" || !slices.ContainsFunc(c.cap.Inputs, func(f plugin.Field) bool {
		return f.Name == "value" && f.Type.Sensitive()
	}) {
		t.Fatalf("premise: kv.set takes its value as a secret (%q)", c.cap.ID)
	}
	refused := press(t, secret, "enter")
	if refused.commands == nil || refused.mode != modeDashboard || refused.flash != refused.flashBad {
		t.Errorf("a secret typed into the line was taken: mode %v, flash %q", refused.mode, refused.flash)
	}
}

// The keys that change how a table is read are found by what they do, in the
// words somebody would type for it, and say what they do beside their name:
// "sort", "wrap" and "columns" are each one word, and the list is searched
// for what a person wants done.
func TestTheTableKeysAreFoundByWhatTheyDo(t *testing.T) {
	var drained []string
	m := hostsOn(t, &drained, 120, 30)
	for _, c := range []struct{ query, label string }{
		{"order", "sort"}, {"descending", "sort"},
		{"truncate", "wrap"}, {"long values", "wrap"},
		{"hide", "columns"}, {"fields", "columns"},
		{"search", "filter"}, {"only the rows", "filter"},
	} {
		open := typed(t, openList(t, m), c.query)
		if !slices.ContainsFunc(open.commands.shown, func(i int) bool {
			e := open.commands.entries[i]
			return e.kind == commandKey && e.label == c.label
		}) {
			t.Errorf("%q does not find %s", c.query, c.label)
		}
	}
	open := openList(t, m)
	for _, label := range []string{"filter", "sort", "wrap", "columns"} {
		if e := open.commands.entries[entryNamed(t, open, label, sourceScreen)]; e.detail == "" {
			t.Errorf("%s says nothing of what it does", label)
		}
	}
}
