package tui

import (
	"context"
	"fmt"
	"math/rand/v2"
	"regexp"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// What a list shows is what is sent, whichever way the cursor came to stand where it is
// and whichever way it left: a call that runs with another option than the one on the
// screen is one nobody made.

// choiceCap is a form of lists: one of a few options, one of many, one that can be left
// at none, and one that takes several.
func choiceCap() plugin.Capability {
	many := make([]string, 30)
	for i := range many {
		many[i] = fmt.Sprintf("zone-%02d", i)
	}
	return plugin.Capability{
		ID: "demo.choice", Summary: "choose", Safety: plugin.Write,
		Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "ok"}, nil },
		Inputs: []plugin.Field{
			{Name: "target", Type: plugin.String, Required: true},
			{Name: "mode", Type: plugin.String, Options: []string{"dry", "soft", "hard"}, Default: "dry"},
			{Name: "format", Type: plugin.String, Options: []string{"table", "yaml", "json"}},
			{Name: "zone", Type: plugin.String, Options: many, Default: "zone-07"},
			{Name: "kinds", Type: plugin.StringSlice, Options: []string{"view", "index", "sequence"}, Default: []string{"sequence", "view"}},
			{Name: "note", Type: plugin.String},
		},
	}
}

func choiceForm(t *testing.T) Model {
	t.Helper()
	noHistory(t)
	return typed(t, sizedForm(t, choiceCap(), 80, 40), "x")
}

var (
	// aside is what a row says after an answer about where it is from.
	aside = regexp.MustCompile(` \([^()]*\)$`)
	// nothing is what a row of a list with no answer says.
	nothing = []string{"(none)", "(none picked)"}
)

// listsSay is what the screen says each list is answered with, by name: the row of a list
// the cursor is not in, and in the one it is in the option it stands on. A list whose
// answer is not on the screen, out of the window or out of a filter, is not in it.
func listsSay(m Model) map[string]string {
	rows := formLines(m)
	out := map[string]string{}
	for _, f := range m.form.cap.Inputs {
		row, at := rowNamed(rows, f.Name)
		if len(f.Options) == 0 || at < 0 {
			continue
		}
		_, answer, _ := strings.Cut(row, "▾ ")
		if strings.Contains(row, "┃") {
			if _, picked := strings.CutPrefix(strings.TrimSpace(answer), "/"); picked && f.Type.Repeatable() {
				continue
			}
			if !f.Type.Repeatable() {
				at = slices.IndexFunc(rows, func(r string) bool { return strings.Contains(r, "┃") && strings.Contains(r, " > ") })
				if at < 0 {
					continue
				}
				_, answer, _ = strings.Cut(rows[at], " > ")
			}
		}
		answer = strings.TrimSpace(answer)
		if !slices.Contains(nothing, answer) {
			answer = aside.ReplaceAllString(answer, "")
		}
		if slices.Contains(nothing, answer) {
			answer = ""
		}
		out[f.Name] = answer
	}
	return out
}

// given is a value a call has, as a row says it: a list in the order of its options.
func given(f plugin.Field, v any) string {
	switch v := v.(type) {
	case nil:
		return ""
	case []string:
		return strings.Join(slices.DeleteFunc(slices.Clone(f.Options), func(o string) bool { return !slices.Contains(v, o) }), ", ")
	}
	return fmt.Sprint(v)
}

// asSaid fails the test for each list the call was sent another answer for than the
// screen said before the key that sent it. One that is not sent is left to the default
// it showed.
func asSaid(t *testing.T, how string, before map[string]string, sent map[string]any) {
	t.Helper()
	for _, f := range choiceCap().Inputs {
		answer, on := before[f.Name]
		if !on {
			continue
		}
		v, stated := sent[f.Name]
		if !stated {
			v = f.Default
		}
		if got := given(f, v); got != answer {
			t.Errorf("%s: the form said %s is %q and sent %q", how, f.Name, answer, got)
		}
	}
}

func TestWhatAListShowsIsWhatIsSent(t *testing.T) {
	for _, path := range [][]string{
		{"end"},
		{"G"},
		{"/", "h"},
		{"/", "o"},
		{"/", "o", "down"},
		{"/", "h", "enter", "shift+tab"},
		{"/", "o", "tab", "shift+tab"},
		{"/", "o", "esc"},
		{"end", "/", "q", "esc"},
		{"end", "tab"},
		{"end", "shift+tab"},
		{"end", "ctrl+u"},
		{"/", "o", "enter", "shift+tab", "down", "esc"},
	} {
		m := choiceForm(t)
		m = pump(t, m, pressFor("tab"))
		for _, key := range path {
			m = pump(t, m, pressFor(key))
		}
		how := strings.Join(path, " ")
		before := listsSay(m)
		if before["mode"] == "" {
			t.Fatalf("%s: premise: the screen says what mode is:\n%s", how, strings.Join(formLines(m), "\n"))
		}
		if m = pump(t, m, pressFor("ctrl+s")); m.mode == modeForm {
			t.Fatalf("%s: ctrl+s did not send the form: %s", how, m.flash)
		}
		asSaid(t, how, before, m.lastValues)
	}
}

// A form sent back to a box it needs sends the list as the row then reads, and not as it
// read before: the option was written on the way through the list.
func TestAListReadsTheSameBeforeAndAfterAFormIsSentBack(t *testing.T) {
	noHistory(t)
	m := sizedForm(t, choiceCap(), 80, 40)
	m = pump(t, m, pressFor("tab"))
	m = pump(t, m, pressFor("end"))
	m = pump(t, m, pressFor("ctrl+s"))
	m = typed(t, m, "x")
	before := listsSay(m)
	if before["mode"] != "hard" {
		t.Errorf("the list was left on hard and reads %q", before["mode"])
	}
	asSaid(t, "sent again", before, pump(t, m, pressFor("enter")).lastValues)
}

// A filter that finds nothing hides the answer, and what is not on the screen is not
// sent: the list comes back with the answer that stands, and says so.
func TestAFilterThatFindsNothingIsLetGoBeforeTheFormIsSent(t *testing.T) {
	m := choiceForm(t)
	for _, key := range []string{"tab", "down", "/", "h", "q"} {
		m = pump(t, m, pressFor(key))
	}
	m = pump(t, m, pressFor("ctrl+s"))
	if m.mode != modeForm || !strings.Contains(m.flash, "found nothing") {
		t.Fatalf("mode %v, flash %q: want the form still open, and why", m.mode, m.flash)
	}
	before := listsSay(m)
	if before["mode"] != "soft" {
		t.Errorf("the list reads %q, want the soft it was on:\n%s", before["mode"], strings.Join(formLines(m), "\n"))
	}
	if m = pump(t, m, pressFor("ctrl+s")); m.mode == modeForm {
		t.Fatal("a second ctrl+s did not send the form")
	}
	asSaid(t, "sent after the filter", before, m.lastValues)
}

// Nor does a key that goes on from such a list do nothing, as if it were stuck: it lets
// the filter go, and the next one goes on from the answer that is on the screen again.
func TestAFilterThatFindsNothingIsLetGoByTheKeyThatGoesOn(t *testing.T) {
	for _, on := range []string{"enter", "tab"} {
		m := choiceForm(t)
		for _, key := range []string{"tab", "down", "/", "h", "q", "backspace"} {
			m = pump(t, m, pressFor(key))
		}
		if !filterHoldsEsc(m.form.form) {
			t.Errorf("%s: a letter taken back let the filter go", on)
		}
		m = pump(t, m, pressFor("q"))
		m = pump(t, m, pressFor(on))
		if !strings.Contains(m.flash, "found nothing") || filterHoldsEsc(m.form.form) {
			t.Errorf("%s: flash %q, a filter still open %v: want it let go, and why", on, m.flash, filterHoldsEsc(m.form.form))
		}
		if says := listsSay(m)["mode"]; says != "soft" || m.form.layout.position(m.form.form) != "2 of 6" {
			t.Errorf("%s: the list reads %q at %s, want the soft it was on, in its box", on, says, m.form.layout.position(m.form.form))
		}
		if m = pump(t, m, pressFor(on)); m.form.layout.position(m.form.form) != "3 of 6" {
			t.Errorf("%s: a second one stayed at %s", on, m.form.layout.position(m.form.form))
		}
		m.form.focusField("kinds")
		at := m.form.layout.position(m.form.form)
		for _, key := range []string{"/", "h", "q"} {
			m = pump(t, m, pressFor(key))
		}
		if m = pump(t, m, pressFor("backspace")); !filterHoldsEsc(m.form.form) {
			t.Errorf("%s: a letter taken back let the filter of a list of several go", on)
		}
		m = pump(t, m, pressFor("q"))
		if m = pump(t, m, pressFor(on)); filterHoldsEsc(m.form.form) || m.form.layout.position(m.form.form) != at {
			t.Errorf("%s: a list of several is at %s, a filter still open %v: want it let go, at %s",
				on, m.form.layout.position(m.form.form), filterHoldsEsc(m.form.form), at)
		}
	}
}

// A list that takes several opens on the option its cursor is on, as one that takes a
// single answer does: a key pressed there acts on a row that can be seen.
func TestAListOfSeveralOpensWhereItsCursorIs(t *testing.T) {
	noHistory(t)
	c := choiceCap()
	c.Inputs[4].Options, c.Inputs[4].Default = c.Inputs[3].Options, []string{"zone-21"}
	m := sizedForm(t, c, 80, 16)
	m.form.focusField("kinds")
	m = pump(t, m, tea.WindowSizeMsg{Width: 80, Height: 16})
	if view := strings.Join(formLines(m), "\n"); !regexp.MustCompile(`> .*zone-21`).MatchString(view) {
		t.Errorf("the option under the cursor is out of sight:\n%s", view)
	}
	m = pump(t, m, tea.WindowSizeMsg{Width: 80, Height: 13})
	if view := strings.Join(formLines(m), "\n"); !regexp.MustCompile(`> .*zone-21`).MatchString(view) {
		t.Errorf("on a terminal made shorter the option under the cursor is out of sight:\n%s", view)
	}

	c = choiceCap()
	c.Inputs[4].Required, c.Inputs[4].Default = true, nil
	m = sizedForm(t, c, 80, 40)
	m.form.focusField("kinds")
	m = pump(t, m, pressFor("enter"))
	for _, height := range []int{40, 20} {
		m = pump(t, m, tea.WindowSizeMsg{Width: 80, Height: height})
		if view := strings.Join(formLines(m), "\n"); !strings.Contains(view, "kinds is required") {
			t.Errorf("a list drawn again at %d rows no longer says what it refuses:\n%s", height, view)
		}
	}
}

// An option a file spells in another case is the option all the same: the box is as the
// form opened it, says who filled it, and is not sent as the caller's.
func TestAnOptionInAnotherCaseIsStillTheFiles(t *testing.T) {
	noHistory(t)
	c := choiceCap()
	m := New(fastFormRegistry(t, c), config.Dashboard{}, nil)
	m.width, m.height, m.current, m.mode = 80, 40, c, modeForm
	config := map[string]string{"mode": "from the config", "kinds": "from the config"}
	m.form = newCapForm(c, c.Inputs, map[string]any{"target": "x", "mode": "SOFT", "kinds": []any{"View", "INDEX"}}, true, nil, withOrigins(config, nil))
	m.form.derived = map[string]bool{"mode": true, "kinds": true}
	m.form.form = startedForm(m.form)
	m.fitForm()
	for name, want := range map[string]string{"mode": "soft (from the config)", "kinds": "view, index (from the config)"} {
		if row, _ := rowNamed(formLines(m), name); !strings.Contains(row, "▾ "+want) {
			t.Errorf("the row reads %q, want %q on it", row, want)
		}
		if v, sent := m.form.values()[name]; sent {
			t.Errorf("%s nobody touched is sent as the caller's %v", name, v)
		}
	}
	if m.form.touched() {
		t.Error("a form nobody touched says it was")
	}
}

// A box holds what the list has ticked, from the moment it opens: each once, in the
// order they are offered, whatever a file wrote.
func TestAListOfSeveralReadsAsItIsSentBeforeTheCursorHasBeenThere(t *testing.T) {
	noHistory(t)
	c := choiceCap()
	c.Inputs[4].Default = nil
	m := New(fastFormRegistry(t, c), config.Dashboard{}, nil)
	m.width, m.height, m.current, m.mode = 80, 40, c, modeForm
	m.form = newCapForm(c, c.Inputs, map[string]any{
		"target": "x", "kinds": []string{"sequence", "", "view", "elsewhere", "view", "elsewhere"},
	}, true, nil)
	m.form.form = startedForm(m.form)
	m.fitForm()
	opened := listsSay(m)
	if want := "elsewhere (not an option), view, sequence"; opened["kinds"] != want {
		t.Errorf("the row opens on %q, want %q", opened["kinds"], want)
	}
	if m.form.touched() {
		t.Error("a form nobody touched says it was")
	}
	m.form.focusField("kinds")
	m.form.focusField("note")
	if left := listsSay(m); left["kinds"] != opened["kinds"] || m.form.touched() {
		t.Errorf("only looked at, the row went from %q to %q (touched %v)", opened["kinds"], left["kinds"], m.form.touched())
	}
}

// walkLists drives forms of lists by keys (and what else do adds) taken at random, and
// holds each to the rule at every step: the call that is sent is the one the screen had.
func walkLists(t *testing.T, seed uint64, do map[string]func(Model, *rand.Rand) Model) {
	t.Helper()
	keys := []string{
		"tab", "tab", "shift+tab", "down", "up", "end", "home", "G", "g", "ctrl+d", "ctrl+u",
		"/", "/", "o", "h", "e", "q", "1", "backspace", "enter", "space", "esc", "ctrl+s",
	}
	names := slices.Clone(keys)
	for name := range do {
		names = append(names, name, name, name)
	}
	slices.Sort(names)
	r := rand.New(rand.NewPCG(seed, 1))
	runs := 0
	for range 12 {
		m := choiceForm(t)
		var path []string
		before := listsSay(m)
		for range 60 {
			name := names[r.IntN(len(names))]
			path = append(path, name)
			if act := do[name]; act != nil {
				m = act(m, r)
			} else {
				m = pump(t, m, pressFor(name))
			}
			if m.dialog != nil {
				m = pump(t, m, pressFor("esc"))
			}
			if m.mode != modeForm {
				if m.lastValues != nil {
					runs++
					asSaid(t, fmt.Sprintf("seed %d, %v", seed, path), before, m.lastValues)
				}
				break
			}
			before = listsSay(m)
			for list, answer := range before {
				f := m.form.fields[slices.IndexFunc(m.form.fields, func(f plugin.Field) bool { return f.Name == list })]
				if v, _ := m.form.answer(f); given(f, v) != answer {
					t.Errorf("seed %d, %v: %s reads %q and holds %q", seed, path, list, answer, given(f, v))
				}
			}
			if t.Failed() {
				t.Logf("the form:\n%s", strings.Join(formLines(m), "\n"))
				return
			}
		}
	}
	if runs < 4 {
		t.Errorf("only %d of the walks sent their form, which proves little", runs)
	}
}

// environmentForm is a run form on staging, with prod in its picker's list, and the
// cursor on the picker.
func environmentForm(t *testing.T) Model {
	t.Helper()
	m := profileModel(t, twoProfileConfig())
	switchOn(t, &m, "staging")
	m.allEnvironments = true
	m = openedOn(t, m, "db.list")
	m.form.focusField(profileInput)
	return m
}

// on is the environment a form names and the one whose values are in its boxes.
func on(m Model) string { return boxText(m, profileInput) + " with " + boxText(m, "host") }

// Every option of the environment picker is another form, and the option a filter finds
// first changes with each character of it: the form is built on the one it is left on.
func TestTheEnvironmentPickersFilterIsTypedToItsEnd(t *testing.T) {
	m := typed(t, environmentForm(t), "/pro")
	if got := on(m); got != "prod with staging.internal" || !filterHoldsEsc(m.form.form) {
		t.Fatalf("mid-word the form is on %s, want its boxes left alone and the filter still open", got)
	}
	m = pump(t, m, pressFor("tab"))
	if got := on(m); got != "prod with prod.internal" {
		t.Errorf("left on prod, the form is on %s", got)
	}

	m = pump(t, typed(t, environmentForm(t), "/pro"), pressFor("esc"))
	if got := on(m); got != "staging with staging.internal" {
		t.Errorf("a filter given up left the form on %s", got)
	}
}

// What is sent has been on the screen: ctrl+s with the filter still open shows the boxes
// of the environment it found, and sends them the next time.
func TestAFormIsNotSentOnAnEnvironmentWhoseBoxesWereNeverShown(t *testing.T) {
	m := pump(t, typed(t, environmentForm(t), "/pro"), pressFor("ctrl+s"))
	if m.mode != modeForm || !strings.Contains(m.flash, "on prod now") {
		t.Fatalf("mode %v, flash %q: want the form still open, and why", m.mode, m.flash)
	}
	if got := on(m); got != "prod with prod.internal" {
		t.Errorf("the form is on %s", got)
	}
	m = pump(t, m, pressFor("ctrl+s"))
	if m.mode == modeForm || m.lastValues[profileInput] != "prod" {
		t.Errorf("mode %v, sent %v: want the call on prod", m.mode, m.lastValues)
	}
}

func TestEveryWayThroughAFormOfListsSendsWhatItShows(t *testing.T) {
	for seed := range uint64(2) {
		walkLists(t, seed, nil)
	}
}
