package tui

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/pluginconf"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// ghSays is a gh that answers each question the way the real one does.
func ghSays() string {
	return `case "$*" in
  "auth token"*) printf '` + inventedToken() + `\n' ;;
  "config get user"*) echo octocat ;;
  "auth status"*) echo '{"hosts":{"github.com":[{"state":"success","active":true,"host":"github.com","login":"octocat","scopes":"repo, workflow"}]}}' ;;
esac`
}

// signedOutTile is a dashboard with the plugin's tile selected and answered, and nobody
// having agreed to anything.
func signedOutTile(t *testing.T, gh string) (Model, plugin.Capability) {
	t.Helper()
	m, c, _, _ := signedInModel(t, gh)
	stateConfig(t, "{}\n")
	m.mode = modeDashboard
	m.tiles = []tile{{search: true}, {cap: c}}
	m.ask(m.tiles, config.Config{})
	m.selected = 1
	return tilesRun(t, m), c
}

// tilesRun is m once every tile that is due has answered.
func tilesRun(t *testing.T, m Model) Model {
	t.Helper()
	return landed(m, refreshTiles(m.tiles, m.tickGen, m.pluginCfg, m.connFor), 2)
}

func saidIn(v view.View) string {
	text, _ := v.(view.Text)
	return text.Body
}

func offersSignIn(m Model) bool { return teachesKey(m.footerItems(m.mode), "I") }

func loginsInFile(t *testing.T) string {
	t.Helper()
	text, err := os.ReadFile(os.Getenv("RTA_CONFIG"))
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

func TestATileReadSignedOutAsksForTheLoginOnItsMachine(t *testing.T) {
	m, _ := signedOutTile(t, ghSays())
	if got := saidIn(m.tiles[1].view); got != "signed out" {
		t.Fatalf("the tile says %q", got)
	}
	if !offersSignIn(m) {
		t.Fatal("the bar of a tile read signed out has no key to sign in")
	}
	m = pump(t, m, pressFor("I"))
	if m.dialog == nil {
		t.Fatalf("no question came: %q", m.flash)
	}
	for _, want := range []string{"gh's login", "octocat", "github.com", "repo, workflow", "rta logout github"} {
		if !strings.Contains(m.dialog.title+" "+m.dialog.body, want) {
			t.Errorf("the question does not say %q: %s %s", want, m.dialog.title, m.dialog.body)
		}
	}
	if strings.Contains(m.dialog.title+m.dialog.body, inventedToken()) {
		t.Error("the question holds the token")
	}
	if m.flash != "" {
		t.Errorf("the bar still says %q under the question", m.flash)
	}
	if m.dialog.focus != focusCancel {
		t.Error("the question opens on the answer that gives something away")
	}
	if got := loginsInFile(t); got != "{}\n" {
		t.Errorf("the file was written before anybody answered:\n%s", got)
	}

	if no := press(t, m, "n"); loginsInFile(t) != "{}\n" || !strings.Contains(no.flash, "signed out") {
		t.Errorf("a no left %q and said %q", loginsInFile(t), no.flash)
	}

	yes := pump(t, m, pressFor("y"))
	if got := loginsInFile(t); !strings.Contains(got, "github@aaaaaaaaaaaa") || !strings.Contains(got, "github.com") {
		t.Errorf("a yes wrote\n%s", got)
	}
	if !strings.Contains(yes.flash, "rta logout github") {
		t.Errorf("a yes does not say how to take it back: %q", yes.flash)
	}
	if got := saidIn(yes.tiles[1].view); got != "signed in" {
		t.Errorf("after a yes the tile says %q", got)
	}
	if offersSignIn(yes) {
		t.Error("a tile that acts with the login is still offered it")
	}
}

func TestAPageReadSignedOutAsksForTheLoginAndIsReadAgain(t *testing.T) {
	m, c := signedOutTile(t, ghSays())
	out := runCmd(context.Background(), 0, c, map[string]any{"repo": "octo/one"}, false, m.configFor(c), "", nil, config.Connection{}, false)()
	m.current, m.lastValues = c, map[string]any{"repo": "octo/one"}
	m = sent(t, m, out)
	if m.mode != modeResult || !offersSignIn(m) {
		t.Fatalf("mode %v offers the key: %v", m.mode, offersSignIn(m))
	}
	m = pump(t, m, pressFor("I"))
	if m.dialog == nil {
		t.Fatalf("no question came: %q", m.flash)
	}
	yes := pump(t, m, pressFor("y"))
	if got := saidIn(yes.result.view); got != "signed in" || yes.lastValues["repo"] != "octo/one" {
		t.Errorf("after a yes the page says %q, asked with %v", got, yes.lastValues)
	}
	if offersSignIn(yes) {
		t.Error("a page that acts with the login is still offered it")
	}
}

// The program takes its time, and the server one of its questions goes to takes more. A
// question that came up under a person who went on would be answered by a key meant for
// something else.
func TestTheQuestionDoesNotComeUpUnderAPersonWhoWentOn(t *testing.T) {
	for name, on := range map[string]func(Model) Model{
		"a key was pressed":    func(m Model) Model { return press(t, m, "down") },
		"the search is open":   func(m Model) Model { return press(t, m, "/") },
		"something was pasted": func(m Model) Model { return sent(t, m, tea.PasteMsg{Content: "ke"}) },
		"another question": func(m Model) Model {
			return m.openDialog(discardFormDialog())
		},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := signedOutTile(t, ghSays())
			next, cmd := m.Update(pressFor("I"))
			m = on(next.(Model))
			before := m.dialog
			if m = landed(m, cmd, 2); m.dialog != before {
				t.Errorf("it came up all the same: %+v", m.dialog)
			}
		})
	}
}

func TestAProgramThatIsSignedOutSaysHowToSignIn(t *testing.T) {
	m, _ := signedOutTile(t, "echo no oauth token found >&2; exit 1")
	if m = pump(t, m, pressFor("I")); m.dialog != nil || m.flashBad == "" || !strings.Contains(m.flash, "gh auth login") {
		t.Errorf("the question is %+v and the bar says %q", m.dialog, m.flash)
	}
}

// Agreed in another terminal meanwhile, there is nothing to ask: the tile is read again.
func TestALoginAgreedElsewhereIsActedWithAndNotAskedForAgain(t *testing.T) {
	m, _ := signedOutTile(t, ghSays())
	stateConfig(t, agreedLogin)
	m = pump(t, m, pressFor("I"))
	if m.dialog != nil || saidIn(m.tiles[1].view) != "signed in" || !strings.Contains(m.flash, "act with gh's login") {
		t.Errorf("the question is %+v, the tile says %q and the bar %q", m.dialog, saidIn(m.tiles[1].view), m.flash)
	}
}

func TestATileThatHasNoLoginToActWithIsNotOfferedOne(t *testing.T) {
	m, c := signedOutTile(t, ghSays())
	m.tiles[1].values = map[string]any{"token": inventedToken()}
	m.ask(m.tiles, config.Config{})
	m.tiles[1].resume()
	if m = tilesRun(t, m); offersSignIn(m) {
		t.Errorf("%s with a token of its own is offered a login", c.ID)
	}
	if next, cmd := m.Update(pressFor("I")); cmd != nil || next.(Model).dialog != nil {
		t.Error("the key does something where it is not offered")
	}
}

// A tile keeps the answer of the environment that was switched from until the new one has
// answered, and whether that one acts with a login is not known before it has.
func TestATileThatStillShowsAnotherEnvironmentIsNotOfferedALogin(t *testing.T) {
	m, _ := signedOutTile(t, ghSays())
	m.tiles[1].from.env += "-before"
	if offersSignIn(m) {
		t.Error("the key is offered for a call that was made somewhere else")
	}
}

// It comes up by itself, a while after the key, over a screen that y copies on and enter
// opens a row of. What was on its way to that screen is no answer to a question nobody has
// read.
func TestAYesThatComesWithTheQuestionIsNone(t *testing.T) {
	clock := byHand(t)
	for name, yes := range map[string]func(Model) Model{
		"y": func(m Model) Model { return press(t, m, "y") },
		"enter on the button": func(m Model) Model {
			if m.dialog.focus == focusCancel {
				m = press(t, m, "tab")
			}
			return press(t, m, "enter")
		},
		"a click": func(m Model) Model {
			g := m.dialogGeometry()
			return sent(t, m, tea.MouseClickMsg{X: g.confirm[0] + 1, Y: g.buttonRow + m.banner, Button: tea.MouseLeft})
		},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := signedOutTile(t, ghSays())
			next, cmd := m.Update(pressFor("I"))
			clock.wait(5 * time.Second)
			if m = landed(next.(Model), cmd, 1); m.dialog == nil {
				t.Fatal("no question came")
			}
			clock.wait(5 * time.Millisecond)
			m = yes(m)
			if got := loginsInFile(t); got != "{}\n" || m.dialog == nil || !strings.Contains(m.flash, "too soon") {
				t.Fatalf("at once it wrote %q, left the question %v and said %q", got, m.dialog != nil, m.flash)
			}
			clock.wait(heldFor)
			if m = yes(m); m.dialog != nil || !strings.Contains(loginsInFile(t), "github.com") {
				t.Errorf("once it could be read a yes left the question %v and the file %q", m.dialog != nil, loginsInFile(t))
			}
		})
	}
	t.Run("a no is one at once", func(t *testing.T) {
		m, _ := signedOutTile(t, ghSays())
		next, cmd := m.Update(pressFor("I"))
		if m = press(t, landed(next.(Model), cmd, 1), "n"); m.dialog != nil || loginsInFile(t) != "{}\n" {
			t.Errorf("a no left the question %v", m.dialog != nil)
		}
	})
}

// What the login may do is what is agreed to, so none of it may be missing from a yes. The
// window can be made larger, and shows the rest then.
func TestNoYesIsTakenWhileTheQuestionIsCut(t *testing.T) {
	m, _ := signedOutTile(t, strings.ReplaceAll(ghSays(), "repo, workflow",
		"admin:org, admin:public_key, admin:repo_hook, delete:packages, gist, notifications, project, read:user, repo, user, workflow, write:packages, delete_repo"))
	m = sent(t, m, tea.WindowSizeMsg{Width: 40, Height: 15})
	m = pump(t, m, pressFor("I"))
	if m.dialog == nil || !m.dialogGeometry().cut {
		t.Fatalf("premise: the question is whole in 40x15: %+v", m.dialog)
	}
	if m = press(t, m, "y"); m.dialog == nil || loginsInFile(t) != "{}\n" || !strings.Contains(m.flash, "rta login github") {
		t.Errorf("with some of it cut a yes wrote %q and said %q", loginsInFile(t), m.flash)
	}
	m = sent(t, m, tea.WindowSizeMsg{Width: 80, Height: 24})
	if g := m.dialogGeometry(); g.cut || !strings.Contains(plain(strings.Join(g.lines, "\n")), "delete_repo") {
		t.Fatal("80x24 does not hold the whole of it")
	}
	if m = press(t, m, "y"); m.dialog != nil || !strings.Contains(loginsInFile(t), "github.com") {
		t.Errorf("whole again, a yes wrote %q", loginsInFile(t))
	}
}

// A yes to the login is no yes to the call that was refused for want of it: a job that
// deploys deploys again.
func TestAYesToTheLoginSendsNoWriteAgain(t *testing.T) {
	for name, safety := range map[string]plugin.Safety{"a write": plugin.Write, "a destructive call": plugin.Destructive} {
		for _, elsewhere := range []bool{false, true} {
			t.Run(name, func(t *testing.T) {
				m, sent := refusedWrite(t, safety)
				if elsewhere {
					stateConfig(t, agreedLogin)
				}
				if m = pump(t, m, pressFor("I")); !elsewhere {
					m = pump(t, m, pressFor("y"))
				}
				if *sent != 1 {
					t.Errorf("it was sent %d times", *sent)
				}
				if m.result.err == nil || !strings.Contains(m.flash, "r sends this again") || offersSignIn(m) {
					t.Errorf("the page has error %v, and the bar says %q", m.result.err, m.flash)
				}
			})
		}
	}
}

// refusedWrite is the page of a call that changes something, confirmed and refused for want
// of a login, and how often it was sent.
func refusedWrite(t *testing.T, safety plugin.Safety) (Model, *int) {
	t.Helper()
	signedInModel(t, ghSays())
	stateConfig(t, "{}\n")
	sends := 0
	reg := registry.New()
	if err := reg.RegisterFrom(plugin.Plugin{Name: "github", Summary: "github", Capabilities: []plugin.Capability{{
		ID: "github.act", Summary: "does a thing", Safety: safety,
		Inputs: []plugin.Field{
			{Name: "url", Type: plugin.String, Default: "https://api.github.com", Config: "url", Local: true, Endpoint: plugin.EndpointURL},
			{Name: "token", Type: plugin.Secret, Local: true, EnvFallback: true},
		},
		Run: func(_ context.Context, req plugin.Request) (view.View, error) {
			if sends++; req.String("token") == "" {
				return nil, view.Errorf("github.auth", "needs a login")
			}
			return view.Text{Body: "done"}, nil
		},
	}}}, registry.Origin{Path: "/usr/local/bin/rta-plugin-github", Digest: strings.Repeat("a", 64)}); err != nil {
		t.Fatal(err)
	}
	resolver, _ := pluginconf.Resolve(config.Config{}, reg)
	m := New(reg, config.Dashboard{}, resolver)
	m.width, m.height = 100, 40
	c := capNamed(t, m, "github.act")
	m.current, m.lastValues, m.lastYes = c, map[string]any{}, true
	cmd := m.startRunThen(c, m.lastValues, true, paneRows{}, nil)
	if m = landed(m, cmd, 2); m.mode != modeResult || m.result.err == nil || sends != 1 || !offersSignIn(m) {
		t.Fatalf("mode %v, error %v, sent %d times", m.mode, m.result.err, sends)
	}
	return m, &sends
}

func TestTheProgramIsAskedOnceHoweverOftenTheKeyIsPressed(t *testing.T) {
	m, c, _, starts := signedInModel(t, ghSays())
	stateConfig(t, "{}\n")
	m.mode, m.tiles, m.selected = modeDashboard, []tile{{search: true}, {cap: c}}, 1
	m.ask(m.tiles, config.Config{})
	m = tilesRun(t, m)
	var asks []tea.Cmd
	for range 10 {
		next, cmd := m.Update(pressFor("I"))
		if m = next.(Model); cmd != nil {
			asks = append(asks, cmd)
		}
	}
	if len(asks) != 1 || !strings.Contains(m.flash, "asking gh") {
		t.Fatalf("ten presses asked %d times, and the bar says %q", len(asks), m.flash)
	}
	// And nobody waits for the answer any more.
	m = press(t, m, "down")
	if m = landed(m, asks[0], 1); m.dialog != nil || starts() != 0 {
		t.Errorf("after the person went on the program was started %d times", starts())
	}
}
