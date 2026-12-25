package tui

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A bar holds five hints at most: what matters most on the screen, the way out,
// and the two keys that find everything else it answers. The bar is picked from
// footerItems, which stays the whole table, so what these tests hold is the
// picking, and that nothing it leaves out is left out of everything.

// barAt is a screen's bar as its footer lays it out at w columns, with nothing
// said beside the hints.
func barAt(m Model, screen mode, w int) string {
	return plain(fitBar(w, footerMaxLines, formScreen(screen), m.barItems(screen)...))
}

// hintsOn are the entries of a drawn bar in the order they read, its "…"
// included.
func hintsOn(bar string) []string {
	var out []string
	for row := range strings.SplitSeq(bar, "\n") {
		for _, h := range strings.Split(strings.TrimSpace(row), " · ") {
			if h != "" {
				out = append(out, h)
			}
		}
	}
	return out
}

// taughtBy is a hint as the bar draws it.
func taughtBy(it hintItem) string { return plain(it.display + " " + it.label) }

// barStates are the states a bar is held to: every one whose hints are read
// back as a keyboard, and the tile whose own key is the answer key.
func barStates() map[string]func(*testing.T) (Model, mode) {
	states := hintStates()
	onAgents := func(t *testing.T) Model {
		m, _ := realModel(t, 120, 40)
		m.selected = tileIndex(t, m, "agent.overview")
		return m
	}
	states["the agent tile"] = func(t *testing.T) (Model, mode) { return onAgents(t), modeDashboard }
	states["the agent tile while a call waits"] = func(t *testing.T) (Model, mode) {
		return learn(t, onAgents(t), oneCall()), modeDashboard
	}
	states["the agent page while a call waits"] = func(t *testing.T) (Model, mode) {
		return learn(t, screenOf(t, "agent.overview", nil), oneCall()), modeResult
	}
	states["the last box of a form"] = gateScreens()["form"]
	return states
}

func TestNoBarHoldsMoreThanFive(t *testing.T) {
	for name, build := range barStates() {
		t.Run(name, func(t *testing.T) {
			m, screen := build(t)
			for _, w := range []int{80, 60} {
				got := hintsOn(barAt(m, screen, w))
				if len(got) > 5 {
					t.Errorf("at %d columns the bar holds %d hints: %v", w, len(got), got)
				}
				if slices.Contains(got, "…") {
					t.Errorf("at %d columns the bar had no room for one of its five: %v", w, got)
				}
			}
		})
	}
}

// What a bar leaves out is found by name in the list and by group in the
// overlay, so every bar ends with the keys that open them, after the way out.
// The gates that offer neither show every key they answer to.
func TestEveryBarEndsWithTheWayOutCommandsAndHelp(t *testing.T) {
	for name, build := range barStates() {
		t.Run(name, func(t *testing.T) {
			m, screen := build(t)
			items := m.footerItems(screen)
			got := hintsOn(barAt(m, screen, 200))
			if !m.commandsOffered(screen) {
				var all []string
				for _, it := range items {
					all = append(all, taughtBy(it))
				}
				if !slices.Equal(got, all) {
					t.Errorf("the bar of a screen that has no list is %v, want every key it answers to: %v", got, all)
				}
				return
			}
			leave := slices.IndexFunc(items, func(it hintItem) bool { return it.rank == rankLeave })
			want := []string{taughtBy(items[leave]), "ctrl+k commands"}
			if m.helpOffered(screen) {
				want = append(want, "? help")
			}
			if len(got) < len(want) || !slices.Equal(got[len(got)-len(want):], want) {
				t.Errorf("the bar is %v, want it to end in %v", got, want)
			}
		})
	}
}

// Wherever a call waits and `w` answers it, the bar says so first, and gives it
// up last: at twenty columns it is still there. Where `w` is a letter or a key
// of the page's own, the line above the screen says how to get to it and the
// bar does not.
func TestTheAnswerKeyLeadsWheneverCallsWait(t *testing.T) {
	for name, build := range barStates() {
		t.Run(name, func(t *testing.T) {
			m, screen := build(t)
			m = learn(t, m, oneCall())
			answers := m.answersWaiting() || slices.ContainsFunc(m.footerItems(screen), func(it hintItem) bool {
				return it.target == queueCapability && slices.Contains(it.keys, "w")
			})
			for _, w := range []int{200, 80, 60, 40, 30, 20} {
				got := hintsOn(barAt(m, screen, w))
				if leads := len(got) > 0 && (got[0] == "w answer" || got[0] == "w waiting"); leads != answers {
					t.Errorf("at %d columns the bar is %v; w answers the call here: %v", w, got, answers)
				}
			}
		})
	}
}

func TestTheBarFitsOneLineAt80(t *testing.T) {
	for name, build := range barStates() {
		t.Run(name, func(t *testing.T) {
			m, screen := build(t)
			for _, calls := range [][]waitingCall{nil, oneCall()} {
				m = learn(t, m, calls)
				if bar := barAt(m, screen, 80); lines(bar) != 1 {
					t.Errorf("with %d calls waiting the bar takes %d lines at 80 columns:\n%s", len(calls), lines(bar), bar)
				}
			}
		})
	}
}

// The five each screen shows. The first of them are what the screen is for and
// nobody would guess: a list's own verbs and never its enter, which people press
// without being told, but enter on a tile, a box or a confirmation, where what it
// does is the question.
func TestTheHintsEachScreenLeadsWith(t *testing.T) {
	const rest = " · ctrl+k commands · ? help"
	want := map[string]string{
		"dashboard":                "enter details · / search · q quit" + rest,
		"dashboard with a problem": "enter details · / search · q quit" + rest,
		// The tile after the one that was hidden, which has a key of its own.
		"dashboard with something to undo":  "enter details · w waiting · q quit" + rest,
		"dashboard with sections":           "enter details · / search · q quit" + rest,
		"dashboard on a header":             "enter fold · Z fold all · q quit" + rest,
		"search bar":                        "enter search · b browse · q quit" + rest,
		"the dashboard while a call waits":  "w answer · enter details · q quit" + rest,
		"the agent tile":                    "enter details · w waiting · q quit" + rest,
		"the agent tile while a call waits": "w waiting · enter details · q quit" + rest,
		"the agent page while a call waits": "w waiting · g log · esc back" + rest,
		"the search box open":               "↑↓ pick · enter run · + add as tile · esc clear · ctrl+k commands",

		"catalogue":                             "enter run · / filter · esc back" + rest,
		"catalogue with a filter applied":       "enter run · / filter · esc clear filter" + rest,
		"the catalogue while a filter is typed": "↑↓ select · enter apply · esc clear · ctrl+k commands",

		"result":                    "a add · u update · esc back" + rest,
		"note.list with its toggle": "a add · A show done · esc back" + rest,
		"a long list":               "d done · space inspect · esc back" + rest,
		"a leaf table":              "space inspect · / filter · esc back" + rest,
		"a long result":             "/ search · y copy text · esc back" + rest,
		"a long text":               "/ search · r re-run · esc back" + rest,
		"a text being searched":     "n/N match · / search · esc end search" + rest,
		"a page being searched":     "n/N match · / search · esc end search" + rest,
		// No match to go to: the search is changed, or ended.
		"a text searched for what is not in it": "/ search · r re-run · esc end search" + rest,
		"queue":                                 "a approve · d deny · esc back" + rest,
		"roster":                                "x revoke · n renew · esc back" + rest,
		"a filtered list":                       "p promote · x roll back · esc clear filter" + rest,
		// No row to act on: what is left is the filter and what asks again.
		"a list filtered to nothing":                 "/ filter · r refresh · esc clear filter" + rest,
		"a list while a filter is typed":             "↑↓ row · enter keep · esc clear · ctrl+k commands",
		"a list of a page while a filter is typed":   "↑↓ row · enter keep · tab search page · esc clear · ctrl+k commands",
		"a page with a list while a search is typed": "↑↓ match · enter go to it · tab filter rows · esc end search · ctrl+k commands",
		"a page with a list being searched":          "n/N match · x remove · esc end search" + rest,
		"a page searched beside a record":            "n/N match · ↑↓ row · space close" + rest,
		"a list beside a record":                     "↑↓ row · tab fields · space close" + rest,
		"a record beside its list":                   "←→ row · c copy · esc close" + rest,
		"a record over its list":                     "←→ row · c copy · esc close" + rest,

		"a page of sections": "o open · space inspect · esc back" + rest,
		// As on a dashboard's header: there is no row for the keys of one.
		"a page on a heading":                   "enter unfold · Z fold all · esc back" + rest,
		"a page on a heading beside its record": "↑↓ row · enter unfold · space close" + rest,

		"plugins":        "space show/hide · enter capabilities · esc back" + rest,
		"profiles":       "u use · enter plugins · esc back" + rest,
		"profilePlugins": "c configure · s credential · esc back" + rest,
		"confirm":        "enter run · e edit inputs · esc cancel" + rest,
		"running":        "esc stop it · ctrl+c quit · ? help",
		"dialog":         "enter lock store · n/esc cancel · tab switch · ctrl+c quit",

		"a form on a plain box":          "enter next · ctrl+s submit · esc cancel · ctrl+k commands",
		"a form on a box that completes": "tab/↑↓ complete · enter next · ctrl+s submit · esc cancel · ctrl+k commands",
		"a form on a picker":             "↑↓ pick · enter next · ctrl+s submit · esc cancel · ctrl+k commands",
		"a form on a multi-picker":       "space toggle · enter next · ctrl+s submit · esc cancel · ctrl+k commands",
		"a form on a yes or no":          "←→ choose · enter next · ctrl+s submit · esc cancel · ctrl+k commands",
		"a form on a body":               "ctrl+e $EDITOR · enter next · ctrl+s submit · esc cancel · ctrl+k commands",
		// Enter submits there, and a second key for it is the list's to teach.
		"the last box of a form": "enter run · esc cancel · ctrl+k commands",
		"a connection picker":    "↑↓ pick · enter add · esc cancel · ctrl+k commands",
		"the theme editor":       "tab/↑↓ complete · enter next · ctrl+s submit · esc cancel · ctrl+k commands",
	}
	states := barStates()
	if missing := slices.DeleteFunc(slices.Collect(maps.Keys(states)), func(name string) bool { return want[name] != "" }); len(missing) > 0 {
		t.Errorf("no bar is written down for %v", missing)
	}
	for name, bar := range want {
		t.Run(name, func(t *testing.T) {
			m, screen := states[name](t)
			if got := strings.Join(hintsOn(barAt(m, screen, 80)), " · "); got != bar {
				t.Errorf("the bar is\n  %s\nwant\n  %s", got, bar)
			}
		})
	}
}

// A key off the bar is not a key nobody can find: it is in the list, or in the
// overlay where there is one. And a bar holds nothing the screen does not
// answer: every hint on it is one of the table's, word for word.
func TestEveryHintOffTheBarIsInTheListOrTheOverlay(t *testing.T) {
	for name, build := range barStates() {
		t.Run(name, func(t *testing.T) {
			m, screen := build(t)
			items := m.footerItems(screen)
			table := map[string]bool{}
			for _, it := range items {
				table[taughtBy(it)] = true
			}
			onBar := map[string]bool{}
			for _, h := range hintsOn(barAt(m, screen, 200)) {
				onBar[h] = true
				if !table[h] {
					t.Errorf("the bar offers %q, which is not a key of the screen", h)
				}
			}
			listed := map[string]bool{}
			if m.commandsOffered(screen) {
				for _, c := range openList(t, m).commands.entries {
					if c.kind == commandKey {
						for _, k := range c.keys {
							listed[k] = true
						}
					}
				}
			}
			missing := map[string]bool{}
			if m.helpOffered(screen) {
				under := m
				under.help = true
				for _, h := range missingFromTheOverlay(under) {
					missing[plain(h)] = true
				}
			}
			for _, it := range items {
				h := taughtBy(it)
				if onBar[h] || m.helpOffered(screen) && !missing[h] {
					continue
				}
				if !slices.ContainsFunc(it.keys, func(k string) bool { return listed[k] }) {
					t.Errorf("%q is off the bar and in neither the list nor the overlay", h)
				}
			}
		})
	}
}

// Width takes the leads first, the last of them before the first, then `?`,
// ctrl+k and the way out, and the key that answers a waiting call after
// everything. At any width the bar is what is left of that order, so that no
// terminal shows a verb and not how to leave.
func TestTheOrderANarrowBarLosesItsHintsIn(t *testing.T) {
	m, _ := barStates()["the dashboard while a call waits"](t)
	order := []string{"w answer", "q quit", "ctrl+k commands", "? help", "enter details"}
	quiet, _ := barStates()["dashboard"](t)
	quietly := []string{"q quit", "ctrl+k commands", "? help", "enter details", "/ search"}
	for w := 80; w >= 12; w-- {
		for _, tc := range []struct {
			m     Model
			order []string
		}{{m, order}, {quiet, quietly}} {
			bar := barAt(tc.m, modeDashboard, w)
			got := hintsOn(bar)
			kept := slices.DeleteFunc(slices.Clone(got), func(h string) bool { return h == "…" })
			if len(kept) > len(tc.order) {
				t.Fatalf("at %d columns the bar holds %v, want no more than %v", w, kept, tc.order)
			}
			want := slices.Clone(tc.order[:len(kept)])
			slices.Sort(want)
			if slices.Sort(kept); !slices.Equal(kept, want) {
				t.Errorf("at %d columns the bar keeps %v, want the first %d of %v", w, kept, len(want), tc.order)
			}
			if dropped := len(kept) < len(tc.order); dropped != slices.Contains(got, "…") {
				t.Errorf("at %d columns the bar dropped hints: %v, and says so: %v\n%s", w, dropped, !dropped, bar)
			}
			for row := range strings.SplitSeq(bar, "\n") {
				if lipgloss.Width(row) > w {
					t.Errorf("at %d columns a row is %d cells: %q", w, lipgloss.Width(row), row)
				}
			}
		}
	}
	for w, want := range map[int]string{
		60: "w answer · enter details · q quit · ctrl+k commands\n? help",
		40: "w answer · enter details · q quit\nctrl+k commands · ? help",
		30: "w answer · q quit\nctrl+k commands · ? help · …",
		20: "w answer · q quit\nctrl+k commands · …",
	} {
		var rows []string
		for row := range strings.SplitSeq(barAt(m, modeDashboard, w), "\n") {
			rows = append(rows, strings.TrimSpace(row))
		}
		if got := strings.Join(rows, "\n"); got != want {
			t.Errorf("at %d columns the bar is\n%s\nwant\n%s", w, got, want)
		}
	}
}

// What the last key did shares the bar and is no hint: it takes the room of
// some, in the same order, and never the answer key's.
func TestAFlashTakesTheRoomOfTheHintsAndNotOfTheAnswerKey(t *testing.T) {
	order := []string{"w answer", "q quit", "ctrl+k commands", "? help", "enter details"}
	for _, said := range []string{"saved the new order", "saved profile proj1-staging — covers pg, s3 and vault, and the switch lapses in 8h"} {
		for _, w := range []int{80, 60, 40, 30, 20} {
			m, _ := barStates()["the dashboard while a call waits"](t)
			m.width, m.flash = w, said
			bar := plain(m.dashFooter())
			if lines(bar) > footerMaxLines {
				t.Errorf("at %d columns the bar takes %d lines:\n%s", w, lines(bar), bar)
			}
			if !strings.HasPrefix(strings.TrimSpace(bar), "✓ saved") {
				t.Errorf("at %d columns the bar does not lead with what the key did:\n%s", w, bar)
			}
			var kept []string
			for _, h := range hintsOn(bar)[1:] {
				if h != "…" {
					kept = append(kept, h)
				}
			}
			if len(kept) == 0 || !slices.Contains(kept, "w answer") {
				t.Fatalf("at %d columns the flash took the answer key's room:\n%s", w, bar)
			}
			if len(kept) > len(order) {
				t.Fatalf("at %d columns beside a flash the bar holds %v, want no more than %v", w, kept, order)
			}
			want := slices.Clone(order[:len(kept)])
			slices.Sort(want)
			if slices.Sort(kept); !slices.Equal(kept, want) {
				t.Errorf("at %d columns beside a flash the bar keeps %v, want %v", w, kept, want)
			}
		}
	}
}

// A row that left the list is said in the place of a lead, and so is the key
// that answers a waiting call: with both, both show and no lead does. Where
// there is no room for the two of them beside a flash it is the row that goes.
func TestTheNoticeOfARowThatLeftTakesALeadsPlace(t *testing.T) {
	m := psOn(t, func() view.View { return deploysOf("dep_03", "dep_02", "dep_01") }, 120, 20)
	m = answer(t, pressAll(t, m, keyDown), "demo.ps", deploysOf("dep_03", "dep_01"))
	notice := "⚠ " + m.left.text
	if !strings.Contains(notice, "dep_02 "+leftSaid) {
		t.Fatalf("premise: the notice reads %q", notice)
	}
	tail := []string{"esc back", "ctrl+k commands", "? help"}
	if got, want := hintsOn(barAt(m, modeResult, 120)), append([]string{notice, "space inspect"}, tail...); !slices.Equal(got, want) {
		t.Errorf("the bar is %v, want %v", got, want)
	}
	if err := m.reg.Register(plugin.Plugin{Name: "agent", Summary: "s", Capabilities: []plugin.Capability{{
		ID: queueCapability, Summary: "s", Safety: plugin.Read,
		Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{}, nil },
	}}}); err != nil {
		t.Fatal(err)
	}
	m = learn(t, m, oneCall())
	if got, want := hintsOn(barAt(m, modeResult, 120)), append([]string{notice, "w answer"}, tail...); !slices.Equal(got, want) {
		t.Errorf("with a call waiting the bar is %v, want %v", got, want)
	}
	m.width, m.flash = 40, strings.Repeat("copied the whole of it ", 4)
	if bar := plain(m.footerFor(modeResult)); !strings.Contains(bar, "w answer") || strings.Contains(bar, leftSaid) || lines(bar) > footerMaxLines {
		t.Errorf("beside a flash as wide as the bar:\n%s", bar)
	}
}

// tenActions is a plugin whose page and tile declare ten keys, each under a
// verb as long as a declaration may carry.
func tenActions(t *testing.T) *registry.Registry {
	t.Helper()
	run := func(context.Context, plugin.Request) (view.View, error) {
		return view.KeyValue{Pairs: []view.Pair{{Key: "state", Value: "ready"}}}, nil
	}
	var actions []plugin.Action
	for i, key := range []string{"a", "d", "g", "i", "m", "n", "o", "u", "v", "x"} {
		label := fmt.Sprintf("%02d %s", i, strings.Repeat("x", 21))
		actions = append(actions, plugin.Action{Key: key, Label: label, Target: "relay.act"})
	}
	reg := registry.New()
	if err := reg.Register(plugin.Plugin{Name: "relay", Summary: "s", Capabilities: []plugin.Capability{
		{ID: "relay.overview", Summary: "s", Safety: plugin.Read, Idempotent: true, Actions: actions, Run: run},
		{ID: "relay.act", Summary: "s", Safety: plugin.Read, Run: run},
	}}); err != nil {
		t.Fatal(err)
	}
	return reg
}

// A plugin's words are as long as it declares them and as many, and they take
// the room of each other alone: how to leave and how to find the rest are whole
// beside them, and so is the key that answers a waiting call.
func TestAPluginsWordsNeverTakeTheRoomOfTheWayOut(t *testing.T) {
	dash, _ := New(tenActions(t), config.Dashboard{}, nil).Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	tile := dash.(Model)
	tile.selected = tileIndex(t, tile, "relay.overview")
	for name, tc := range map[string]struct {
		m      Model
		screen mode
		leave  string
	}{
		"its page": {leafOn(t, tenActions(t), "relay.overview", 80, 24), modeResult, "esc back"},
		"its tile": {tile, modeDashboard, "q quit"},
	} {
		if n := len(tc.m.footerItems(tc.screen)); n < 12 {
			t.Fatalf("%s offers %d hints, want its ten actions among them", name, n)
		}
		for _, w := range []int{80, 60} {
			got := hintsOn(barAt(tc.m, tc.screen, w))
			if want := []string{tc.leave, "ctrl+k commands", "? help"}; len(got) != 5 || !slices.Equal(got[2:], want) {
				t.Errorf("at %d columns the bar of %s is %v, want two of its verbs and %v", w, name, got, want)
			}
		}
		for w := 80; w >= 20; w -= 5 {
			bar := barAt(tc.m, tc.screen, w)
			if !strings.Contains(bar, tc.leave) || !strings.Contains(bar, "ctrl+k commands") {
				t.Errorf("at %d columns the verbs of %s took the way out's room:\n%s", w, name, bar)
			}
		}
	}
}

// manyBoxes is a capability of more boxes than a short window shows, whose first has
// something to complete, a hint more, and whose last takes a number and refuses a word.
func manyBoxes() plugin.Capability {
	var fields []plugin.Field
	for i := 1; i <= 11; i++ {
		fields = append(fields, plugin.Field{Name: fmt.Sprintf("box%02d", i), Type: plugin.String})
	}
	fields[0].Suggest = func(context.Context, plugin.Request) []string { return []string{"one"} }
	fields = append(fields, plugin.Field{Name: "count", Type: plugin.Int})
	return plugin.Capability{ID: "demo.many", Summary: "s", Safety: plugin.Write, Inputs: fields,
		Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "ran"}, nil }}
}

// manyColumns is a table whose picker of orders is longer than a short window.
func manyColumns() view.Table {
	t := view.Table{Rows: [][]string{{}, {}}}
	for i := range 20 {
		t.Columns = append(t.Columns, view.Column{Name: fmt.Sprintf("col%02d", i)})
		t.Rows[0], t.Rows[1] = append(t.Rows[0], "a"), append(t.Rows[1], "b")
	}
	return t
}

// footOf fails unless the open form is drawn down to the last row of its frame,
// and whole: a row short leaves a blank one over the border, and a row too many
// loses its last, which is where the box the cursor is in can be.
func footOf(t *testing.T, m Model, form *huh.Form, when string) {
	t.Helper()
	bare := func(row string) string { return strings.Trim(row, " │┃") }
	rows := screenLines(m)
	if len(rows) != m.height {
		t.Errorf("%s: the screen is %d lines on a window of %d", when, len(rows), m.height)
	}
	frame := rows[1 : len(rows)-lines(m.footerFor(m.mode))-1]
	var inner, drawn []string
	for _, row := range frame {
		inner = append(inner, bare(row))
	}
	for row := range strings.SplitSeq(plain(form.View()), "\n") {
		drawn = append(drawn, bare(row))
	}
	if len(drawn) > len(inner) || !slices.Equal(inner[len(inner)-len(drawn):], drawn) {
		t.Errorf("%s: the form is %d rows and is not the foot of its frame of %d:\n%s",
			when, len(drawn), len(inner), strings.Join(rows, "\n"))
	}
}

// The row a shorter bar leaves is the form's: one sized for a bar of two lines
// kept a blank row at its foot over a bar of one, with boxes below it that nobody
// saw.
func TestAFormIsAsTallAsTheRoomItsBarLeaves(t *testing.T) {
	noHistory(t)
	resetTheme(t)
	const h = 17
	bars := map[int]bool{}
	sized := func(m Model, w int) Model {
		next, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
		return next.(Model)
	}
	for _, w := range []int{100, 60} {
		at := func(what string) string { return fmt.Sprintf("%s at %d columns", what, w) }

		c := manyBoxes()
		opened, _ := sized(New(fastFormRegistry(t, c), config.Dashboard{}, nil), w).open(c)
		m := pump(t, opened.(Model), nil)
		footOf(t, m, m.form.form, at("a form"))
		bars[lines(m.footerFor(modeForm))] = true
		for !onLastField(m.form.form) {
			m = pump(t, m, pressFor("enter"))
		}
		footOf(t, m, m.form.form, at("a form on its last box"))
		m = pump(t, typed(t, m, "many"), pressFor("enter"))
		if frame := plain(m.formView()); m.mode != modeForm || !strings.Contains(frame, "must be an integer") {
			t.Fatalf("premise: a word in a box for a number is refused under it: mode %v\n%s", m.mode, frame)
		}
		bars[lines(m.footerFor(modeForm))] = true
		footOf(t, m, m.form.form, at("a form that refused"))
		if !strings.Contains(plain(m.formView()), "> many") {
			t.Errorf("%s: the refusal hid the box it is about:\n%s", at("a form"), plain(m.formView()))
		}

		// What a key was refused for, which is gone with the next one, takes the
		// blank row over a form that fills its panel and leaves the form where it was.
		m = press(t, m, "backspace")
		before := m.form.layout.rows
		m.refuse(installRefusal)
		footOf(t, m, m.form.form, at("a form whose key was refused"))
		if m, _ = m.fitForms(); m.form.layout.rows != before {
			t.Errorf("%s: a flash took the form from %d rows to %d", at("a form"), before, m.form.layout.rows)
		}

		p := press(t, sized(onResult(t, manyColumns()), w), "S")
		if p.mode != modePick {
			t.Fatalf("premise: S opens the orders, mode %v", p.mode)
		}
		footOf(t, p, p.pick.form, at("a picker"))
		p = press(t, p, "down")
		footOf(t, p, p.pick.form, at("a picker, a row down"))

		var targets []themeTarget
		for i := range 20 {
			targets = append(targets, themeTarget{name: fmt.Sprintf("env%02d", i), source: "profile"})
		}
		e := sized(New(registry.New(), config.Dashboard{}, nil), w)
		e.themePick, e.mode = newThemePicker(targets, ""), modeTheme
		e.themePick.form.Init()
		e = press(t, e, "down")
		footOf(t, e, e.themePick.form, at("the picker of palettes"))
		e.themePick = nil
		e.themeForm = newThemeForm(globalTarget(nil))
		e.themeForm.form.Init()
		e = press(t, e, "tab")
		footOf(t, e, e.themeForm.form, at("the palette's form"))
	}
	if len(bars) < 2 {
		t.Errorf("premise: the bars of these forms are all as tall as each other: %v", bars)
	}
}

// Each of the two environment panes scrolls by the room its own bar leaves. They
// were both measured against the outer one's, whose bar can take a line less.
func TestEachEnvironmentPaneIsMeasuredAgainstItsOwnBar(t *testing.T) {
	m := profileModel(t, twoProfileConfig())
	m.profileOpen = m.profiles[0].name
	conn := m.profiles[0].conns[0]
	m.profiles[0].conns = nil
	for i := range 12 {
		conn.key = fmt.Sprintf("plugin%02d", i)
		m.profiles[0].conns = append(m.profiles[0].conns, conn)
	}
	m.height = 24
	apart := false
	for w := 40; w <= 100; w++ {
		m.width = w
		bars := map[mode]int{}
		for _, screen := range []mode{modeProfiles, modeProfilePlugins} {
			m.mode = screen
			bars[screen] = lines(m.footerFor(screen))
			if got, want := m.profileBodyHeight(screen), m.height-1-bars[screen]-2; got != want {
				t.Errorf("%s at %d columns scrolls by %d lines and has %d", screenName(screen), w, got, want)
			}
		}
		apart = apart || bars[modeProfiles] != bars[modeProfilePlugins]
	}
	if !apart {
		t.Error("premise: the two bars are never of different heights")
	}
}
