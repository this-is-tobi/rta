package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The title of a result was the summary of its capability, the same words over the answer
// about one host as over the answer about another.

// probed is a capability that takes one of each kind of input, its connection's among them.
var probed = plugin.Capability{ID: "demo.probe", Summary: "probe a host", Safety: plugin.Read, Idempotent: true,
	Inputs: []plugin.Field{
		{Name: "server", Type: plugin.String, Config: "server", Local: true, Help: "s"},
		{Name: "ports", Type: plugin.StringSlice, Help: "p"},
		{Name: "tls", Type: plugin.Bool, Help: "t"},
		{Name: "retry", Type: plugin.Bool, Default: true, Help: "t"},
		{Name: "tries", Type: plugin.Int, Help: "t"},
		{Name: "host", Type: plugin.String, Positional: true, Help: "h"},
		{Name: "url", Type: plugin.String, Help: "u"},
		{Name: "value", Type: plugin.Secret, Help: "v"},
		{Name: "entries", Type: plugin.SecretSlice, Help: "e"},
		{Name: "api-token", Type: plugin.String, Help: "p"},
		{Name: "body", Type: plugin.Text, Help: "b"},
	},
	Run: func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "probed"}, nil },
}

func TestWhatWasAskedIsSaidInTheOrderOfAForm(t *testing.T) {
	token := "gh" + "p_" + strings.Repeat("n0", 18)
	for name, tc := range map[string]struct {
		values map[string]any
		want   string
	}{
		"nothing":                    {nil, ""},
		"what is given by its place": {map[string]any{"host": "web-1"}, "web-1"},
		"a list": {map[string]any{"host": "localhost", "ports": []string{"22", "80"}},
			"localhost · ports 22 80"},
		"the connection last": {map[string]any{"server": "db.internal", "tries": 3, "host": "web-1"},
			"web-1 · tries 3 · server db.internal"},
		"a switch that is on":                 {map[string]any{"host": "web-1", "tls": true}, "web-1 · tls"},
		"one that is off as it is by default": {map[string]any{"host": "web-1", "tls": false}, "web-1"},
		"one that is on by default, off":      {map[string]any{"retry": false}, "retry false"},
		"one that is on as it is by default":  {map[string]any{"retry": true}, ""},
		"an empty box":                        {map[string]any{"host": " ", "ports": []string{}, "url": nil}, ""},
		"a value that would read as two": {map[string]any{"host": "web-1 · tls"},
			`"web-1 · tls"`},
		"an element that would read as two": {map[string]any{"ports": []string{"22", "9 0"}}, `ports 22 "9 0"`},
		"a switch as a row holds one":       {map[string]any{"tls": "true", "retry": "true"}, "tls"},
		"a value with colours in it":        {map[string]any{"host": "web\x1b[31m-1"}, "\"web\\u001b[31m-1\""},
		"what no input is called":           {map[string]any{"detail": true, "profile": "prod"}, ""},
		"a secret":                          {map[string]any{"host": "web-1", "value": "notreal"}, "web-1"},
		"a list of them":                    {map[string]any{"host": "web-1", "entries": []string{"notreal"}}, "web-1"},
		"an input named for one":            {map[string]any{"host": "web-1", "api-token": "notreal"}, "web-1"},
		"a token in another box":            {map[string]any{"host": token, "tries": 3}, "tries 3"},
		"a token in a list":                 {map[string]any{"host": "web-1", "ports": []string{"22", token}}, "web-1"},
		"an address with a password":        {map[string]any{"url": "https://user:notreal@example.com/", "tries": 3}, "tries 3"},
		"a body":                            {map[string]any{"host": "web-1", "body": "hello"}, "web-1"},
	} {
		if got := askedFor(probed, tc.values); got != tc.want {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
}

// A value can be as long as whoever filled it in made it, and a title is a line.
func TestATitleHoldsTheStartOfALongValue(t *testing.T) {
	long := strings.Repeat("é", 1<<20)
	many := make([]string, 1<<18)
	for i := range many {
		many[i] = "22"
	}
	for name, values := range map[string]map[string]any{
		"a value": {"host": long}, "a list": {"ports": many}, "one element": {"ports": []string{long}},
	} {
		got := askedFor(probed, values)
		if len(got) > 2*longestSaid || !strings.HasSuffix(got, "…") || strings.ContainsRune(got, '�') {
			t.Errorf("%s: a title of %d bytes that ends in %q", name, len(got), got[max(len(got)-12, 0):])
		}
	}
	// Whatever is past the part that is said, the whole of it is looked at for a credential.
	hidden := strings.Repeat("a", 2*longestSaid) + " PASSWORD=" + "notreal"
	if got := askedFor(probed, map[string]any{"host": hidden}); got != "" {
		t.Errorf("a value with a credential past what is said of it is drawn as %q", got)
	}
}

func titleSays(t *testing.T, m Model, want, never string) {
	t.Helper()
	if top := topBorderOf(m); !strings.Contains(top, want) || never != "" && strings.Contains(top, never) {
		t.Errorf("the title is %q, want %q in it", top, want)
	}
}

func TestAResultIsTitledWithWhatWasAsked(t *testing.T) {
	reg := registry.New()
	if err := reg.Register(plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{probed}}); err != nil {
		t.Fatal(err)
	}
	sized, _ := New(reg, config.Dashboard{}, nil).Update(tea.WindowSizeMsg{Width: 60, Height: 24})
	m := sized.(Model)
	ask := func(values map[string]any) Model {
		asked := m
		asked.current, asked.lastValues = probed, values
		asked.startRun(probed, values, false)
		return runLanded(t, asked)
	}
	titleSays(t, ask(nil), "demo.probe  probe a host ─", "")
	titleSays(t, ask(map[string]any{"value": "notreal"}), "demo.probe  probe a host ─", "notreal")
	titleSays(t, ask(map[string]any{"host": "web-1", "tries": 3}), "demo.probe  web-1 · tries 3 ─", "probe a host")
	titleSays(t, ask(map[string]any{"host": strings.Repeat("web-", 30), "tries": 3}), "demo.probe  web-web-web-", "tries")
	if top := topBorderOf(ask(map[string]any{"host": strings.Repeat("web-", 30)})); !strings.Contains(top, "…") || len([]rune(top)) != 60 {
		t.Errorf("a title with no room is %q", top)
	}
}

// A page that a key of another opened is where the title matters most, since nobody typed
// what it is about.
func TestAPageAKeyOpenedIsTitledWithItsRow(t *testing.T) {
	m := opensLed(t, 3)
	titleSays(t, m, "demo.home  home ─", "")
	opened := runLanded(t, press(t, press(t, m, "end"), "enter"))
	if opened.current.ID != "demo.run.show" {
		t.Fatalf("enter opened %s", opened.current.ID)
	}
	titleSays(t, opened, "demo.run.show  2 ─", "")
	back := runLanded(t, press(t, opened, "esc"))
	titleSays(t, back, "demo.home  home ─", "")
}

// Asked something else, by a toggle or a form, a page says the new question, and the one
// it was asked while the answer to the new one is on its way.
func TestTheTitleIsOfTheAnswerOnTheScreen(t *testing.T) {
	m := runLanded(t, press(t, pressAll(t, foldersOn(t, nil), keyDown), "enter"))
	titleSays(t, m, "demo.ls  srv · scope srv ─", "")
	m.lastValues = map[string]any{"path": "etc"}
	titleSays(t, m, "demo.ls  srv · scope srv ─", "etc")
	m = runLanded(t, press(t, m, "r"))
	titleSays(t, m, "demo.ls  etc ─", "srv")
}

// A call that was refused before it was sent is titled with what it was given too: which of
// two hosts could not be reached is what the page is read for.
func TestARefusalIsTitledWithWhatWasAsked(t *testing.T) {
	m := opensLed(t, 3)
	next, _ := m.formError(probed, map[string]any{"host": "web-1"}, view.Errorf("demo.none", "no such host"))
	titleSays(t, next.(Model), "demo.probe  web-1 ─", "probe a host")

	noHistory(t)
	fenced := fencedStagingModel(t, []any{"app"})
	switchOn(t, &fenced, "staging")
	c, values := dbPlugin().Capabilities[1], map[string]any{"schema": "prod"}
	run := fenced
	run.current, run.lastValues = c, values
	run.startRun(c, values, false)
	preview := fenced
	preview.startConfirm(c, values)
	for name, m := range map[string]Model{"a run": run, "a preview": preview} {
		if m.mode != modeResult || m.result.err == nil {
			t.Fatalf("%s outside what the environment reaches was not refused", name)
		}
		titleSays(t, m, "db.list  schema prod ─", "")
	}
}
