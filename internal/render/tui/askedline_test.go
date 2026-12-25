package tui

import (
	"context"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// lineColumns are the columns of rowBoard's list after its unit, each an input of what R
// runs.
var lineColumns = []string{"namespace", "node", "zone", "rack", "owner", "team"}

// rowBoard is a TUI of width by height on a list of one row, cells by column, with prod
// on: R restarts the unit of the row, asking first. ran is the calls that were made, each
// with every input it went out with.
func rowBoard(t *testing.T, ran *[]string, width, height int, cells map[string]string, values map[string]any) Model {
	t.Helper()
	host := plugin.Field{Name: "host", Type: plugin.String, Default: "localhost", Config: "host", Local: true}
	inputs := []plugin.Field{{Name: "unit", Type: plugin.String, Help: "u", Required: true, Positional: true}, host}
	columns := []view.Column{{Name: "Unit", Kind: view.KindName}}
	row := []view.Cell{view.Name(cells["unit"])}
	for _, name := range lineColumns {
		inputs = append(inputs, plugin.Field{Name: name, Type: plugin.String, Help: name})
		columns = append(columns, view.Column{Name: name, Priority: 3})
		row = append(row, view.Plain(cells[name]))
	}
	restart := func(_ context.Context, req plugin.Request) (view.View, error) {
		said := []string{"unit=" + req.String("unit"), "host=" + req.String("host")}
		for _, name := range lineColumns {
			said = append(said, name+"="+req.String(name))
		}
		*ran = append(*ran, strings.Join(said, " "))
		return view.Text{Body: "done"}, nil
	}
	p := plugin.Plugin{Name: "site", Summary: "sites", Capabilities: []plugin.Capability{
		{ID: "site.unit.list", Summary: "units", Safety: plugin.Read, Inputs: []plugin.Field{host},
			Actions: []plugin.Action{{Key: "R", Label: "restart", Target: "site.unit.restart", Source: plugin.ActionRow, Confirm: true}},
			Run: func(context.Context, plugin.Request) (view.View, error) {
				tb := view.Table{Columns: columns}
				tb.Add(row...)
				return tb, nil
			}},
		{ID: "site.unit.restart", Summary: "restart", Safety: plugin.Write, Flash: true, Inputs: inputs, Run: restart},
	}}
	m := pinnedModel(t, config.Config{Profiles: map[string]config.Profile{
		"prod": {Plugins: map[string]config.Connection{"site": conn(map[string]any{"host": "prod.internal"})}},
	}}, config.Dashboard{Tiles: []config.Tile{{ID: "site.unit.list"}}}, p)
	switchTo(t, "prod")
	m = tickedOver(t, sent(t, m, tea.WindowSizeMsg{Width: width, Height: height}))
	list, _ := m.reg.Capability("site.unit.list")
	m.current, m.lastValues = list, values
	m = delivered(t, m, m.startRun(list, values, false))
	if m.mode != modeResult || !m.walked() {
		t.Fatalf("mode %v with %v, want the list", m.mode, m.result.err)
	}
	return m
}

// screenSays is the screen as it is drawn, every row of it, with its runs of spaces made one.
func screenSays(m Model) string {
	rows := strings.Split(plain(m.View().Content), "\n")
	for i, row := range rows {
		rows[i] = strings.Join(strings.Fields(row), " ")
	}
	return strings.Join(rows, "\n")
}

// The record is whoever named it's to write, so a name cannot read as more of the line: it
// is shown as a record is, quoted where it holds a space, and one too long for the line
// loses its middle. The environment is never cut, nor put on a row the screen does not
// draw, whatever the name is.
func TestTheRecordCannotSpeakForTheLine(t *testing.T) {
	forged := "web-1 on staging (namespace shop)"
	for what, name := range map[string]string{
		"a name that reads as the line": forged,
		"a run of spaces in it":         "web-1 on" + strings.Repeat(" ", 400) + "staging (namespace shop)",
		"a long name":                   "web-1-" + strings.Repeat("a", 900) + "-end",
	} {
		for _, size := range [][2]int{{36, 12}, {60, 16}, {80, 24}} {
			t.Run(fmt.Sprintf("%s at %d", what, size[0]), func(t *testing.T) {
				var ran []string
				m := pressing(t, rowBoard(t, &ran, size[0], size[1], map[string]string{"unit": name}, nil), "R")
				drawn := screenSays(m)
				if !strings.Contains(drawn, " on prod") {
					t.Errorf("the screen does not say where:\n%s", drawn)
				}
				if strings.Contains(name, " ") && !strings.Contains(footLine(m), `restart "web-1`) {
					t.Errorf("the name reads as the line: %q", footLine(m))
				}
				if strings.Count(plain(m.footerFor(m.mode)), "\n")+1 > size[1]/2+1 {
					t.Errorf("the line takes more rows than half the screen:\n%s", plain(m.footerFor(m.mode)))
				}
				if len(name) > size[0] && !strings.Contains(footLine(m), "…") {
					t.Errorf("a name longer than the screen is not shortened: %q", footLine(m))
				}
				// The record has what the keys leave, so where there is room for both they
				// share the row: given the whole of it, the record put the keys under it.
				if size[0] == 80 && strings.Contains(plain(m.footerFor(m.mode)), "\n") {
					t.Errorf("the record took the row of the keys:\n%s", plain(m.footerFor(m.mode)))
				}
				if !strings.Contains(footLine(m), "web-1") || !strings.Contains(footLine(m), name[len(name)-3:]) {
					t.Errorf("the name has lost one of its ends: %q", footLine(m))
				}
				if pressing(t, m, "enter"); len(ran) != 1 || !strings.HasPrefix(ran[0], "unit="+name+" host=prod.internal") {
					t.Errorf("enter ran %q", ran)
				}
			})
		}
	}
}

// joined is the footer of m with no space in it, which is where its rows broke a value.
func joined(m Model) string { return strings.Join(strings.Fields(plain(m.footerFor(m.mode))), "") }

// What the call goes out with is what the line is for, so an input the line has rows for
// is shown whole: one was cut at the end of the line's first row, where the record and
// the environment were, and enter sent it as nobody had read it.
func TestTheLineShowsEveryInputItHasRowsFor(t *testing.T) {
	cells := map[string]string{"unit": "web-1", "namespace": "payments-" + strings.Repeat("x", 30), "node": "the-real-node"}
	for _, size := range [][2]int{{36, 12}, {60, 16}, {80, 24}} {
		var ran []string
		m := pressing(t, rowBoard(t, &ran, size[0], size[1], cells, nil), "R")
		if got := joined(m); !strings.Contains(got, "namespace"+cells["namespace"]+",nodethe-real-node)") || strings.Contains(got, "…") {
			t.Errorf("at %d the line says:\n%s", size[0], plain(m.footerFor(m.mode)))
		}
		if !strings.Contains(screenSays(m), "esc cancel") {
			t.Errorf("at %d the line put the keys off the screen:\n%s", size[0], plain(m.View().Content))
		}
	}
}

// Where the rows are not enough the line says how many inputs it leaves out, and e opens
// the form with every value in its box, whatever else it has to ask.
func TestTheLineCountsWhatItCannotShow(t *testing.T) {
	cells := map[string]string{"unit": "web-1"}
	for _, name := range lineColumns {
		cells[name] = name + "-" + strings.Repeat("v", 14)
	}
	var ran []string
	m := pressing(t, rowBoard(t, &ran, 36, 8, cells, nil), "R")
	foot := joined(m)
	left := 0
	for _, name := range lineColumns {
		if !strings.Contains(foot, name+cells[name]) {
			left++
		}
	}
	if left == 0 || !strings.Contains(foot, fmt.Sprintf(",%dmore)", left)) || !strings.Contains(foot, "eallinputs") {
		t.Fatalf("with %d inputs left out the line says:\n%s", left, plain(m.footerFor(m.mode)))
	}
	if rows := strings.Count(plain(m.footerFor(m.mode)), "\n") + 1; rows > 8/2+1 {
		t.Errorf("the line takes %d rows of a screen of 8", rows)
	}
	all := pressing(t, m, "e")
	if all.mode != modeForm || all.form == nil || len(ran) != 0 {
		t.Fatalf("e left mode %v and ran %q, want the form", all.mode, ran)
	}
	for name, value := range cells {
		if box, ok := all.form.bindings[name]; !ok || *box != value {
			t.Errorf("the box of %s is %v, want %q", name, box, value)
		}
	}
}

// A key held down sends itself again and again, and the terminal says so: the press that
// put the line up, or one that went on past it, is no answer, nor a no.
func TestAHeldKeyNeverAnswersTheLine(t *testing.T) {
	var ran []string
	m := pressing(t, unitBoard(t, &ran, nil), "R")
	for _, held := range []tea.KeyPressMsg{{Code: tea.KeyEnter, IsRepeat: true}, {Text: "R", Code: 'R', IsRepeat: true}} {
		next, cmd := m.Update(held)
		if m = delivered(t, next.(Model), cmd); len(ran) != 0 || m.armed == nil {
			t.Fatalf("a held %s ran %q, and the line is up %v", held.String(), ran, m.armed != nil)
		}
	}
	if pressing(t, m, "enter"); len(ran) != 1 {
		t.Errorf("enter after the held keys ran %q", ran)
	}
}

// A key onto another plugin's capability may be enter, the key that opens a row, and then
// enter is no yes: pressed twice, it asked and ran. Its line is answered by y.
func TestALineEnterAskedIsAnsweredByY(t *testing.T) {
	unit := plugin.Field{Name: "unit", Type: plugin.String, Help: "u", Required: true, Positional: true}
	var ran []string
	list := plugin.Plugin{Name: "board", Summary: "boards", Capabilities: []plugin.Capability{
		{ID: "board.list", Summary: "units", Safety: plugin.Read,
			Actions: []plugin.Action{{Key: "enter", Label: "open", Target: "gate.lift", Source: plugin.ActionRow}},
			Run: func(context.Context, plugin.Request) (view.View, error) {
				return view.Table{Columns: []view.Column{{Name: "Unit"}}, Rows: [][]string{{"web-1"}}, Total: 1}, nil
			}},
	}}
	gate := plugin.Plugin{Name: "gate", Summary: "gates", Capabilities: []plugin.Capability{
		{ID: "gate.lift", Summary: "lift", Safety: plugin.Write, Inputs: []plugin.Field{unit},
			Run: func(_ context.Context, req plugin.Request) (view.View, error) {
				ran = append(ran, req.String("unit"))
				return view.Text{Body: "lifted"}, nil
			}},
	}}
	m := sent(t, pinnedModel(t, config.Config{}, config.Dashboard{}, list, gate), tea.WindowSizeMsg{Width: 100, Height: 20})
	m.current = mustCap(t, m.reg, "board.list")
	m = delivered(t, m, m.startRun(m.current, nil, false))
	asked := pressing(t, m, "enter")
	if asked.armed == nil || footLine(asked) != "y gate.lift web-1 · esc cancel" {
		t.Fatalf("enter asks %q", footLine(asked))
	}
	if again := pressing(t, asked, "enter"); len(ran) != 0 || again.armed != nil || again.flashBad != "nothing ran" {
		t.Errorf("enter on the line enter asked ran %q, and left it up %v", ran, again.armed != nil)
	}
	if pressing(t, asked, "y"); len(ran) != 1 || ran[0] != "web-1" {
		t.Errorf("y on the line ran %q", ran)
	}
}

// A name the row shows escaped has no value to send, and a key that runs with what the row
// says has no form to leave its box to: the line asked about web-1 and nothing else, and
// the yes restarted it in no namespace, which is the default one of whatever restarts it.
// It stops, saying why, and a key that opens a form leaves the box to the person.
func TestAKeyThatRunsAtOnceStopsOnACellShownEscaped(t *testing.T) {
	unit := plugin.Field{Name: "unit", Type: plugin.String, Help: "u", Required: true, Positional: true}
	var ran []string
	p := plugin.Plugin{Name: "site", Summary: "sites", Capabilities: []plugin.Capability{
		{ID: "site.unit.list", Summary: "units", Safety: plugin.Read,
			Actions: []plugin.Action{
				{Key: "R", Label: "restart", Target: "site.unit.restart", Source: plugin.ActionRow, Confirm: true},
				{Key: "B", Label: "bounce", Target: "site.unit.restart", Source: plugin.ActionRow, Bare: true},
				{Key: "o", Label: "open", Target: "site.unit.restart", Source: plugin.ActionRow},
			},
			Run: func(context.Context, plugin.Request) (view.View, error) {
				tb := view.Table{Columns: []view.Column{{Name: "Unit", Kind: view.KindName}, {Name: "Namespace", Kind: view.KindName}}}
				tb.Add(view.Name("web-1"), view.Name("sh\xffop"))
				return tb, nil
			}},
		{ID: "site.unit.restart", Summary: "restart", Safety: plugin.Write, Flash: true,
			Inputs: []plugin.Field{unit, {Name: "namespace", Type: plugin.String, Help: "where"}},
			Run: func(_ context.Context, req plugin.Request) (view.View, error) {
				ran = append(ran, req.String("namespace")+"/"+req.String("unit"))
				return view.Text{Body: "done"}, nil
			}},
	}}
	m := sent(t, pinnedModel(t, config.Config{}, config.Dashboard{}, p), tea.WindowSizeMsg{Width: 100, Height: 20})
	m.current = mustCap(t, m.reg, "site.unit.list")
	m = delivered(t, m, m.startRun(m.current, nil, false))
	for key, label := range map[string]string{"R": "restart", "B": "bounce"} {
		got := pressing(t, m, key)
		if got.armed != nil || len(ran) != 0 || got.flashBad != "this row's Namespace is shown escaped, and the list sent no name to "+label+" with it" {
			t.Errorf("%s on a row whose namespace is shown escaped: asked %v, ran %q, said %q", key, got.armed != nil, ran, got.flashBad)
		}
	}
	form := pressing(t, m, "o")
	if form.mode != modeForm || form.form == nil {
		t.Fatalf("o left mode %v, want the form", form.mode)
	}
	if box := form.form.bindings["namespace"]; box != nil && *box != "" {
		t.Errorf("the form read the escaped namespace into its box as %q", *box)
	}
}

// A URL may carry a password, and the line is on a screen whoever stands behind the person
// reads: what signs in is left out, and the call goes out with it.
func TestTheLineNeverShowsThePasswordOfAURL(t *testing.T) {
	word := "hunt" + "er2"
	host := "https://bob:" + word + "@db.internal"
	var ran []string
	cells := map[string]string{"unit": "web-1", "node": "https://ops:a " + word + "@n1.internal"}
	m := pressing(t, rowBoard(t, &ran, 160, 24, cells, map[string]any{"host": host}), "R")
	foot := plain(m.footerFor(m.mode))
	if strings.Contains(foot, word) || !strings.Contains(foot, "host https://***@db.internal") || !strings.Contains(foot, "node https://***@n1.internal") {
		t.Fatalf("the line says %q", foot)
	}
	if pressing(t, m, "enter"); len(ran) != 1 || !strings.Contains(ran[0], "host="+host) || !strings.Contains(ran[0], "node="+cells["node"]) {
		t.Errorf("enter ran %q", ran)
	}
}

// The yes is to the host that is called, and an @ after it is anybody's to write.
func TestTheLineNamesTheHostThatIsCalled(t *testing.T) {
	for _, tc := range []struct{ host, said string }{
		{"http://evil.invalid:18934/@api.github.com/x", "host http://evil.invalid:18934/@api.github.com/x"},
		{"https://evil.invalid:443/?mail=me@bank.example", "host https://evil.invalid:443/?mail=me@bank.example"},
		{"https://bob:" + "hunt" + "er2@evil.invalid/x@bank.example", "host https://***@evil.invalid/x@bank.example"},
	} {
		var ran []string
		cells := map[string]string{"unit": "web-1", "node": "n1"}
		m := pressing(t, rowBoard(t, &ran, 160, 24, cells, map[string]any{"host": tc.host}), "R")
		if foot := plain(m.footerFor(m.mode)); !strings.Contains(foot, tc.said) {
			t.Errorf("%s is asked about as %q", tc.host, foot)
		}
	}
}

// What signs in with an address is left out of it wherever it is said, and a text or a
// record that only looks like one is said as it is.
func TestAValueIsSaidWithoutWhatSignsIn(t *testing.T) {
	word := "hunt" + "er2"
	for value, want := range map[string]string{
		"//bob:" + word + "@db.internal/x":                  "//***@db.internal/x",
		"ssh://git@db.internal/x":                           "ssh://git@db.internal/x",
		"see https://bob:" + word + "@db.internal and mail": `"see https://***@db.internal and mail"`,
		"user:ana@corp.example":                             "user:ana@corp.example",
		"mail ana@corp.example, or see https://db.internal": `"mail ana@corp.example, or see https://db.internal"`,
	} {
		if got := valueSaid(value); got != want {
			t.Errorf("said as %q, want %q", got, want)
		}
	}
}

// What a call runs with is listed where a plugin has no preview to show, and an address in it
// names the host that is called and nothing that signs in there.
func TestWhatACallRunsWithIsListedWithoutWhatSignsIn(t *testing.T) {
	word := "hunt" + "er2"
	c := plugin.Capability{ID: "far.thing.rm", Inputs: []plugin.Field{{Name: "server"}, {Name: "from"}}}
	body := inputsOnly(c, map[string]any{"server": "https://bob:" + word + "@db.internal/x", "from": "http://evil.invalid:80/@db.internal"}, true)
	kv := body.(view.Sections).Items[0].View.(view.KeyValue)
	if len(kv.Pairs) != 2 || kv.Pairs[0].Value != "https://***@db.internal/x" || kv.Pairs[1].Value != "http://evil.invalid:80/@db.internal" {
		t.Errorf("listed as %+v", kv.Pairs)
	}
}
