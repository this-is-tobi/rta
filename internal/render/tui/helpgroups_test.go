package tui

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

// overlaySpot is where a word is on a frame of the overlay: its row, and the
// column it starts in, in cells.
type overlaySpot struct{ row, col int }

func spotsOf(frame []string, re *regexp.Regexp) []overlaySpot {
	var out []overlaySpot
	for row, line := range frame {
		for _, at := range re.FindAllStringIndex(line, -1) {
			out = append(out, overlaySpot{row: row, col: ansi.StringWidth(line[:at[0]])})
		}
	}
	return out
}

func overlayFrame(m Model) []string {
	return strings.Split(strings.TrimRight(plain(m.View().Content), "\n"), "\n")
}

// withHelpOff is the model as the overlay reads its keys.
func withHelpOff(m Model) Model {
	m.help = false
	return m
}

// The groups come in one order, a group is whole in one column, and its header
// is the line above its first key. Read back off the frame, in the one column
// where it all fits and in the two where it does not.
func TestTheKeysOverlayGroupsInOrder(t *testing.T) {
	for _, size := range [][2]int{{120, 50}, {80, 20}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			m, _ := realModel(t, size[0], size[1])
			m.selected = 1
			m = press(t, m, "?")
			if !m.help {
				t.Fatal("? did not open the overlay")
			}
			frame := overlayFrame(m)

			headers := map[group]overlaySpot{}
			for _, g := range groups {
				found := spotsOf(frame, regexp.MustCompile(`\b`+g.String()+`\b`))
				if len(found) != 1 {
					t.Fatalf("the header %q is on the overlay %d times, want once:\n%s", g, len(found), strings.Join(frame, "\n"))
				}
				headers[g] = found[0]
			}
			ordered := slices.Clone(groups)
			slices.SortFunc(ordered, func(a, b group) int {
				if headers[a].col != headers[b].col {
					return headers[a].col - headers[b].col
				}
				return headers[a].row - headers[b].row
			})
			if !slices.Equal(ordered, groups) {
				t.Errorf("the groups read %v, want %v:\n%s", ordered, groups, strings.Join(frame, "\n"))
			}
			columns := map[int]bool{}
			for _, h := range headers {
				columns[h.col] = true
			}
			if size[0] == 80 && len(columns) != 2 {
				t.Fatalf("premise: 80x24 holds the list in two columns, the headers are in %d:\n%s", len(columns), strings.Join(frame, "\n"))
			}
			if size[0] == 120 && len(columns) != 1 {
				t.Fatalf("premise: 120x50 holds the list in one column, the headers are in %d:\n%s", len(columns), strings.Join(frame, "\n"))
			}

			for _, it := range withHelpOff(m).footerItems(m.mode) {
				row := regexp.MustCompile(regexp.QuoteMeta(it.display) + `\s+` + regexp.QuoteMeta(plain(it.label)))
				at := spotsOf(frame, row)
				if len(at) == 0 {
					t.Errorf("the overlay does not list %q %q:\n%s", it.display, plain(it.label), strings.Join(frame, "\n"))
					continue
				}
				head := headers[it.group]
				if at[0].col != head.col || at[0].row <= head.row {
					t.Errorf("%q %q is listed at row %d column %d, and its group %q has its header at row %d column %d",
						it.display, plain(it.label), at[0].row, at[0].col, it.group, head.row, head.col)
				}
				for g, other := range headers {
					if g != it.group && other.col == head.col && other.row > head.row && other.row < at[0].row {
						t.Errorf("%q %q is under the header of %q, and belongs to %q", it.display, plain(it.label), g, it.group)
					}
				}
			}
		})
	}
}

// `w` is the key the line above every screen points at, and the overlay was
// built with the model's help flag still on, which is when nothing answers it.
func TestTheKeysOverlayListsTheAnswerKey(t *testing.T) {
	answer := regexp.MustCompile(`\bw\s+answer\b`)
	m, _ := realModel(t, 100, 40)
	m.selected = 1
	m = learn(t, m, oneCall())
	for name, screen := range map[string]Model{"the dashboard": m, "the plugin inventory": press(t, m, "p")} {
		open := press(t, screen, "?")
		if !open.help {
			t.Fatalf("%s: ? did not open the overlay", name)
		}
		got := plain(open.View().Content)
		if !answer.MatchString(got) {
			t.Errorf("%s: the overlay does not list w while a call waits:\n%s", name, got)
		}
		if line := firstLine(open.View().Content); !strings.Contains(line, "esc, then w") {
			t.Errorf("%s: the line over the overlay says %q, want it to keep \"esc, then w\"", name, line)
		}
	}

	quiet, _ := realModel(t, 100, 40)
	if got := plain(press(t, quiet, "?").View().Content); answer.MatchString(got) {
		t.Errorf("the overlay lists w with nothing waiting:\n%s", got)
	}
}

// The overlay's own window onto the list: the lines of its body between the
// borders, and the border's mark.
func overlayWindow(m Model) (body []string, top, bottom string) {
	frame := overlayFrame(m)
	first, last := -1, -1
	for i, line := range frame {
		switch {
		case strings.Contains(line, "╭"):
			first = i
		case strings.Contains(line, "╰"):
			last = i
		}
	}
	if first < 0 || last < 0 {
		return nil, "", ""
	}
	return frame[first+1 : last], frame[first], frame[last]
}

func markOfOverlay(bottom string) int {
	found := percentMark.FindStringSubmatch(bottom)
	if found == nil {
		return -1
	}
	n, _ := strconv.Atoi(found[1])
	return n
}

// A terminal too short for the list used to lose its tail, and the tail is where
// the way out was. It scrolls instead, on the keys a pager answers to, says how
// far down it is in its bottom border, and keeps the way to close it in the top.
func TestTheKeysOverlayScrollsToItsLastKey(t *testing.T) {
	m, _ := realModel(t, 80, 12)
	m.selected = 1
	m = press(t, m, "?")
	items := withHelpOff(m).footerItems(m.mode)
	var lastGroup group
	for _, it := range items {
		lastGroup = max(lastGroup, it.group)
	}
	var last hintItem
	for _, it := range items {
		if it.group == lastGroup {
			last = it
		}
	}
	lastRow := regexp.MustCompile(regexp.QuoteMeta(last.display) + `\s+` + regexp.QuoteMeta(plain(last.label)))

	shows := func(m Model) bool { return lastRow.MatchString(strings.Join(overlayFrame(m), "\n")) }
	closes := func(m Model, where string) {
		t.Helper()
		if _, top, _ := overlayWindow(m); !strings.Contains(top, "esc or ? closes") {
			t.Errorf("%s: the top border no longer says how to close the overlay: %q", where, top)
		}
		frame := overlayFrame(m)
		if len(frame) > 12 {
			t.Errorf("%s: the frame is %d lines on a 12-line terminal", where, len(frame))
		}
		for i, line := range frame {
			if w := ansi.StringWidth(line); w > 80 {
				t.Errorf("%s: line %d is %d cells wide", where, i, w)
			}
		}
	}

	if shows(m) {
		t.Fatalf("premise: at 80x12 the last key, %q %q, is on screen before any scrolling:\n%s",
			last.display, last.label, strings.Join(overlayFrame(m), "\n"))
	}
	if _, _, bottom := overlayWindow(m); markOfOverlay(bottom) != 0 {
		t.Errorf("the bottom border at the top says %q, want 0%%", bottom)
	}
	closes(m, "at the top")

	// One line at a time on j and down, and back on k and up.
	down := send(t, m, "j")
	if down.helpScroll != 1 || down.mode != m.mode || !down.help {
		t.Errorf("j left the overlay at line %d in mode %v (open %v), want line 1 of the same screen", down.helpScroll, down.mode, down.help)
	}
	if mark := func() int { _, _, b := overlayWindow(down); return markOfOverlay(b) }(); mark < 1 || mark > 99 {
		t.Errorf("a line down the border says %d%%, want a mark between 1 and 99", mark)
	}
	if again := send(t, down, "down"); again.helpScroll != 2 {
		t.Errorf("down from line 1 is line %d, want 2", again.helpScroll)
	} else if back := send(t, again, "up"); back.helpScroll != 1 {
		t.Errorf("up from line 2 is line %d, want 1", back.helpScroll)
	}
	if back := send(t, down, "k"); back.helpScroll != 0 {
		t.Errorf("k from line 1 is line %d, want 0", back.helpScroll)
	}
	if up := send(t, m, "k"); up.helpScroll != 0 {
		t.Errorf("k at the top is line %d, want 0", up.helpScroll)
	}

	// A page at a time reaches the end, and every key of the screen shows on the way.
	seen := strings.Join(overlayFrame(m), "\n")
	paged := m
	for i := 0; i < 20 && markOfOverlay(func() string { _, _, b := overlayWindow(paged); return b }()) != 100; i++ {
		paged = send(t, paged, "pgdown")
		seen += "\n" + strings.Join(overlayFrame(paged), "\n")
		closes(paged, fmt.Sprintf("paged to line %d", paged.helpScroll))
	}
	if !shows(paged) {
		t.Errorf("the last key, %q %q, is not on screen at the end of the list:\n%s", last.display, last.label, strings.Join(overlayFrame(paged), "\n"))
	}
	if _, _, bottom := overlayWindow(paged); markOfOverlay(bottom) != 100 {
		t.Errorf("the bottom border at the end says %q, want 100%%", bottom)
	}
	for _, it := range items {
		row := regexp.MustCompile(regexp.QuoteMeta(it.display) + `\s+` + regexp.QuoteMeta(plain(it.label)))
		if !row.MatchString(seen) {
			t.Errorf("%q %q was never on screen while paging through the list", it.display, plain(it.label))
		}
	}
	if past := send(t, paged, "pgdown"); past.helpScroll != paged.helpScroll {
		t.Errorf("pgdown at the end moved from line %d to %d", paged.helpScroll, past.helpScroll)
	}

	// The ends, and the way back.
	if end := send(t, m, "end"); !shows(end) || markOfOverlay(func() string { _, _, b := overlayWindow(end); return b }()) != 100 {
		t.Errorf("end did not reach the last key:\n%s", strings.Join(overlayFrame(end), "\n"))
	}
	if home := send(t, send(t, m, "end"), "home"); home.helpScroll != 0 || shows(home) {
		t.Errorf("home from the end is line %d, want 0", home.helpScroll)
	}
	if up := send(t, send(t, m, "end"), "pgup"); up.helpScroll >= send(t, m, "end").helpScroll {
		t.Errorf("pgup from the end did not move up: line %d", up.helpScroll)
	}

	// Closed and opened again, it is at the top.
	reopened := press(t, press(t, send(t, m, "end"), "esc"), "?")
	if !reopened.help || reopened.helpScroll != 0 {
		t.Errorf("reopened at line %d (open %v), want 0", reopened.helpScroll, reopened.help)
	}
	closed := press(t, send(t, m, "end"), "?")
	if closed.help {
		t.Error("? did not close the overlay from the middle of its list")
	}
}

// A list that fits has nothing to scroll: the keys do nothing and the border
// has no mark.
func TestTheKeysOverlayThatFitsDoesNotScroll(t *testing.T) {
	m, _ := realModel(t, 120, 50)
	m.selected = 1
	m = press(t, m, "?")
	for _, key := range []string{"j", "down", "pgdown", "end"} {
		if got := send(t, m, key); got.helpScroll != 0 {
			t.Errorf("%s moved a list that fits to line %d", key, got.helpScroll)
		}
	}
	if _, _, bottom := overlayWindow(m); strings.Contains(bottom, "%") {
		t.Errorf("a list that fits has a mark in its border: %q", bottom)
	}
}

// Nothing a person presses to read the keys acts on the screen under them.
func TestTheKeysOverlayKeepsTheScreenUnderItStill(t *testing.T) {
	m, _ := realModel(t, 80, 12)
	m.selected = 1
	open := press(t, m, "?")
	before := fingerprint(open)
	for _, key := range []string{"j", "k", "down", "up", "pgdown", "pgup", "end", "home"} {
		open = send(t, open, key)
	}
	open.helpScroll = 0
	if fingerprint(open) != before {
		t.Errorf("scrolling the overlay moved the screen under it:\n%s\nwas\n%s", fingerprint(open), before)
	}
}

// ctrl+s is the one of the three submit keys every terminal sends, so naming it
// alone on the bar never hides one that works for somebody; the others are in
// the overlay as the aliases they are.
func TestTheSubmitKeyShowsAsCtrlS(t *testing.T) {
	if bindFastSubmit.display != "ctrl+s" {
		t.Errorf("the submit binding is displayed as %q, want ctrl+s", bindFastSubmit.display)
	}
	if len(bindFastSubmit.keys) == 0 || bindFastSubmit.keys[0] != "ctrl+s" {
		t.Errorf("the submit binding's keys are %v, want ctrl+s first", bindFastSubmit.keys)
	}
	for _, want := range []string{"shift+enter", "alt+enter", "ctrl+s"} {
		if !slices.Contains(bindFastSubmit.keys, want) {
			t.Errorf("the submit binding no longer answers to %s", want)
		}
	}
	if got := hiddenKeys(item(bindFastSubmit)); !slices.Equal(got, []string{"shift+enter", "alt+enter"}) {
		t.Errorf("the overlay lists %v beside ctrl+s, want shift+enter and alt+enter", got)
	}

	m, _ := formStates()["a form on a plain box"](t)
	bar := plain(m.footerFor(modeForm))
	if !strings.Contains(bar, "ctrl+s submit") {
		t.Errorf("the form's bar does not name ctrl+s:\n%s", bar)
	}
	for _, never := range []string{"alt+enter", "⇧enter", "shift+enter"} {
		if strings.Contains(bar, never) {
			t.Errorf("the form's bar names %s as well as ctrl+s:\n%s", never, bar)
		}
	}

	m.help = true
	if got := plain(m.helpView()); !regexp.MustCompile(`ctrl\+s\s+submit\s+also shift\+enter alt\+enter`).MatchString(got) {
		t.Errorf("the overlay does not read \"ctrl+s submit also shift+enter alt+enter\":\n%s", got)
	}
}

// An arrow's own name is not an alias of the glyph that already stands for it.
func TestTheOverlayDoesNotListAnArrowsNameBesideItsGlyph(t *testing.T) {
	m, _ := realModel(t, 120, 50)
	m.selected = 1
	for name, open := range map[string]Model{"the dashboard": press(t, m, "?"), "a result": press(t, longList(t, 120, 50, 20), "?")} {
		got := plain(open.View().Content)
		for _, bad := range []string{"up down", "left right", "also up", "also down"} {
			if strings.Contains(got, bad) {
				t.Errorf("%s: the overlay lists an arrow by its name (%q):\n%s", name, bad, got)
			}
		}
	}
	if got := plain(press(t, m, "?").View().Content); !strings.Contains(got, "also k j h l tab shift+tab home end") {
		t.Errorf("the dashboard's overlay lost the aliases that are not arrows:\n%s", got)
	}
	if got := hiddenKeys(item(bindEnvironment)); len(got) != 0 {
		t.Errorf("the environment key lists %v beside its own glyph", got)
	}
	if got := hiddenKeys(item(bindSelect)); !slices.Contains(got, "shift+tab") {
		t.Errorf("select lost shift+tab, which its display does not spell: %v", got)
	}
}
