package tui

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/lockdown"
	"github.com/this-is-tobi/rta/internal/tlstrust"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// unitBoard is a TUI on the answer of site.unit.list given values, with staging on: a list
// whose rows R restarts and P purges the logs of, each once it was asked about. ran is the
// calls that were made.
func unitBoard(t *testing.T, ran *[]string, values map[string]any) Model {
	t.Helper()
	host := plugin.Field{Name: "host", Type: plugin.String, Default: "localhost", Config: "host", Local: true}
	namespace := plugin.Field{Name: "namespace", Type: plugin.String, Help: "where"}
	did := func(what string) plugin.Handler {
		return func(_ context.Context, req plugin.Request) (view.View, error) {
			*ran = append(*ran, fmt.Sprintf("%s %s/%s at %s grace %d", what, req.String("namespace"),
				req.String("unit"), req.String("host"), req.Int("grace")))
			return view.Text{Body: what + " " + req.String("unit")}, nil
		}
	}
	p := plugin.Plugin{Name: "site", Summary: "sites", Capabilities: []plugin.Capability{
		{ID: "site.unit.list", Summary: "units", Safety: plugin.Read, Inputs: []plugin.Field{host, namespace},
			Actions: []plugin.Action{
				{Key: "R", Label: "restart", Target: "site.unit.restart", Source: plugin.ActionRow, Confirm: true},
				{Key: "P", Label: "purge logs", Target: "site.log.purge", Confirm: true},
				{Key: "a", Label: "add", Target: "site.unit.restart"},
			},
			Run: func(context.Context, plugin.Request) (view.View, error) {
				return view.Table{Columns: []view.Column{{Name: "Unit"}, {Name: "State"}},
					Rows: [][]string{{"web-1", "up"}, {"api-1", "up"}, {"", "gone"}}, Total: 3}, nil
			}},
		{ID: "site.unit.restart", Summary: "restart", Safety: plugin.Write, Flash: true,
			Inputs: []plugin.Field{{Name: "unit", Type: plugin.String, Help: "u", Required: true, Positional: true},
				host, namespace, {Name: "grace", Type: plugin.Int, Help: "seconds", Default: 10}},
			Run: did("restart")},
		{ID: "site.log.purge", Summary: "purge", Safety: plugin.Write, Flash: true, Inputs: []plugin.Field{host},
			Run: did("purge")},
	}}
	m := pinnedModel(t, config.Config{Profiles: map[string]config.Profile{
		"prod":    {Plugins: map[string]config.Connection{"site": conn(map[string]any{"host": "prod.internal"})}},
		"staging": {Plugins: map[string]config.Connection{"site": conn(map[string]any{"host": "staging.internal"})}},
	}}, config.Dashboard{Tiles: []config.Tile{{ID: "site.unit.list"}}}, p)
	switchTo(t, "staging")
	m = tickedOver(t, sent(t, m, tea.WindowSizeMsg{Width: 120, Height: 30}))
	list, _ := m.reg.Capability("site.unit.list")
	m.current, m.lastValues = list, values
	m = delivered(t, m, m.startRun(list, values, false))
	if m.mode != modeResult || !m.walked() {
		t.Fatalf("mode %v with %v, want the list", m.mode, m.result.err)
	}
	return m
}

// footLine is the last rows of the screen, on one line.
func footLine(m Model) string { return strings.Join(strings.Fields(plain(m.footerFor(m.mode))), " ") }

// The one press is a question and the second is the act, on the record that was named and
// where the line said: nothing on the way there runs.
func TestAKeyThatAsksRunsOnEnterAndNotBefore(t *testing.T) {
	var ran []string
	m := pressing(t, unitBoard(t, &ran, nil), "down")
	m = pressing(t, m, "R")
	if len(ran) != 0 || m.mode != modeResult || m.current.ID != "site.unit.list" {
		t.Fatalf("the question ran %q and left mode %v on %s", ran, m.mode, m.current.ID)
	}
	if got := footLine(m); got != "enter restart api-1 on staging · e other inputs · esc cancel" {
		t.Errorf("the footer asks %q", got)
	}
	m = pressing(t, m, "enter")
	if want := []string{"restart /api-1 at staging.internal grace 10"}; !slices.Equal(ran, want) {
		t.Fatalf("enter ran %q, want %q", ran, want)
	}
	if m.mode != modeResult || m.current.ID != "site.unit.list" || !strings.Contains(m.flash, "restart api-1") {
		t.Errorf("it came back to mode %v on %s saying %q, want the list and what was done", m.mode, m.current.ID, m.flash)
	}
}

// Every key that is not the answer is a no, and does nothing else: a key that also moved
// the cursor, or ran the action of its own, would make the safe answer do something.
func TestAnyOtherKeyIsANo(t *testing.T) {
	for _, key := range []string{"esc", "down", "R", "P", "A", "y", "q", "?"} {
		var ran []string
		m := pressing(t, pressing(t, unitBoard(t, &ran, nil), "R"), key)
		if len(ran) != 0 || m.armed != nil || m.mode != modeResult || m.row != 0 || m.help {
			t.Errorf("%s ran %q, armed %v, mode %v, row %d", key, ran, m.armed != nil, m.mode, m.row)
		}
		if m.flashBad != "nothing ran" {
			t.Errorf("%s said %q", key, m.flashBad)
		}
	}
}

// What goes along from the page is read by nobody before a key that runs at once runs. The
// line is where it is read.
func TestTheLineSaysEverythingTheCallGoesOutWith(t *testing.T) {
	var ran []string
	m := pressing(t, unitBoard(t, &ran, map[string]any{"namespace": "shop"}), "R")
	if got := footLine(m); !strings.HasPrefix(got, "enter restart web-1 on staging (namespace shop) · e ") {
		t.Errorf("the footer asks %q", got)
	}
	pressing(t, m, "enter")
	if want := []string{"restart shop/web-1 at staging.internal grace 10"}; !slices.Equal(ran, want) {
		t.Errorf("enter ran %q, want %q", ran, want)
	}
	c := plugin.Capability{Inputs: []plugin.Field{{Name: "unit", Type: plugin.String, Positional: true},
		{Name: "to", Type: plugin.String, Positional: true}, {Name: "token", Type: plugin.Secret},
		{Name: "force", Type: plugin.Bool}, {Name: "quiet", Type: plugin.Bool}, {Name: "note", Type: plugin.String},
		{Name: "tags", Type: plugin.StringSlice}, {Name: "grace", Type: plugin.Int}}}
	line := m.lineFor(capAction{label: "move", from: c.ID}, c, map[string]any{"unit": "web 1\x1b[2J", "to": "b", "token": "hunter2", "force": true,
		"quiet": false, "note": "", "tags": []string{"x", "y"}, "grace": 5})
	if want := `move "web 1\u001b[2J" (to b, with a token, force, tags x, y, grace 5)`; line.said() != want {
		t.Errorf("the line is %q, want %q", line.said(), want)
	}
	if start := line.start(-1); !strings.HasPrefix(line.said(), start) || strings.Contains(start, "(") {
		t.Errorf("the start of the line is %q", start)
	}
}

// `rta use` in another terminal between the question and the answer: the line said
// staging, so a yes to it is no yes to prod.
func TestAYesIsToWhatTheLineSaid(t *testing.T) {
	for name, tc := range map[string]struct {
		then func(*testing.T)
		why  string
		at   string
		line string
	}{
		"another environment on": {func(t *testing.T) { switchTo(t, "prod") }, "it would go to prod now", "prod.internal", "web-1 on prod · e"},
		"switched off":           {func(t *testing.T) { switchTo(t, "") }, "it would go to base now", "localhost", "web-1 · e"},
		"its connection edited": {func(t *testing.T) { editProfile(t, "staging", moveHost("moved.internal")) },
			"its connection was edited", "moved.internal", "web-1 on staging · e"},
	} {
		t.Run(name, func(t *testing.T) {
			var ran []string
			m := pressing(t, unitBoard(t, &ran, nil), "R")
			tc.then(t)
			m = pressing(t, m, "enter")
			if len(ran) != 0 || m.armed == nil {
				t.Fatalf("enter ran %q, and asks again: %v", ran, m.armed != nil)
			}
			if !strings.Contains(m.flashBad, "nothing ran") || !strings.Contains(m.flashBad, tc.why) {
				t.Errorf("it says %q, want %q", m.flashBad, tc.why)
			}
			if got := footLine(m); !strings.Contains(got, tc.line) {
				t.Errorf("the footer asks %q, want %q in it", got, tc.line)
			}
			pressing(t, m, "enter")
			if want := []string{"restart /web-1 at " + tc.at + " grace 10"}; !slices.Equal(ran, want) {
				t.Errorf("the second enter ran %q, want %q", ran, want)
			}
		})
	}
}

// The boxes the line has nothing of are one key away, on the same record.
func TestTheOtherInputsAreOneKeyAway(t *testing.T) {
	var ran []string
	m := pressing(t, pressing(t, unitBoard(t, &ran, nil), "R"), "e")
	if m.mode != modeForm || m.form == nil || m.current.ID != "site.unit.restart" || len(ran) != 0 {
		t.Fatalf("mode %v on %s, ran %q, want the form", m.mode, m.current.ID, ran)
	}
	if got := m.form.values()["unit"]; got != "web-1" {
		t.Errorf("the form is about %v", got)
	}
	if _, asks := m.form.bindings["grace"]; !asks {
		t.Error("the form has no box for grace")
	}
}

// A call to another machine is signed, and the passphrase that signs it is a box: the key
// opens the form, where a line would send the call without one.
func TestAKeyThatAsksOpensTheFormForACallToAnotherMachine(t *testing.T) {
	m := remoteStoreModel(t)
	m.current, _ = m.reg.Capability("store.list")
	m.lastValues = map[string]any{"server": "prod", "bucket": "mine"}
	rm := mustCap(t, m.reg, "store.rm")
	rm.Safety = plugin.Write
	next, _ := m.runAction(capAction{key: "x", label: "remove", cap: rm, src: srcRow, from: m.current.ID, bare: true, confirm: true},
		rowCursor{table: view.Table{Columns: []view.Column{{Name: "Name"}}, Rows: [][]string{{"one"}}}})
	if got := next.(Model); got.armed != nil || got.form == nil || got.form.values()["server"] != "prod" {
		t.Errorf("mode %v, asked %v, want the form of the call to prod", got.mode, got.armed != nil)
	}
}

// A row that names no record has nothing to ask about.
func TestAKeyThatAsksIsRefusedOnARowWithNoName(t *testing.T) {
	var ran []string
	m := pressing(t, pressing(t, unitBoard(t, &ran, nil), "down"), "down")
	if m = pressing(t, m, "R"); m.armed != nil || m.mode != modeResult || !strings.Contains(m.flashBad, "no Unit to restart") {
		t.Errorf("armed %v, mode %v, said %q", m.armed != nil, m.mode, m.flashBad)
	}
}

// A tile pinned to prod is about prod whatever is switched on, and so is what its key asks.
func TestAKeyThatAsksOnAPinnedTileSaysWhereTheTileIs(t *testing.T) {
	var ran []string
	m := pressing(t, unitBoard(t, &ran, nil), "esc")
	m.selected = slices.IndexFunc(m.tiles, func(tl tile) bool { return tl.cap.ID == "site.unit.list" })
	m.tiles[m.selected].profile = "prod"
	m = pressing(t, m, "P")
	if got := footLine(m); !strings.HasPrefix(got, "enter purge logs on prod · ") {
		t.Errorf("the footer asks %q", got)
	}
	if pressing(t, m, "enter"); !slices.Equal(ran, []string{"purge / at prod.internal grace 0"}) {
		t.Errorf("enter ran %q", ran)
	}
}

// A tile offers the keys that read no row, and one that asks asks there too.
func TestAKeyOnATileAsksOverTheTiles(t *testing.T) {
	var ran []string
	m := pressing(t, unitBoard(t, &ran, nil), "esc")
	m.selected = slices.IndexFunc(m.tiles, func(tl tile) bool { return tl.cap.ID == "site.unit.list" })
	// What was open before the dashboard is left as it was, since a no does nothing.
	m.current = mustCap(t, m.reg, "site.log.purge")
	m = pressing(t, m, "P")
	if m.mode != modeDashboard || len(ran) != 0 || m.current.ID != "site.log.purge" {
		t.Fatalf("mode %v on %s, ran %q", m.mode, m.current.ID, ran)
	}
	if got := footLine(m); !strings.HasPrefix(got, "enter purge logs on staging · e other inputs · esc") {
		t.Errorf("the footer asks %q", got)
	}
	if no := pressing(t, m, "esc"); no.mode != modeDashboard || no.armed != nil || len(ran) != 0 {
		t.Errorf("esc left mode %v and ran %q", no.mode, ran)
	}
	switchTo(t, "prod")
	m = pressing(t, m, "enter")
	if len(ran) != 0 || m.mode != modeDashboard || !strings.Contains(footLine(m), "purge logs on prod") {
		t.Fatalf("enter ran %q on mode %v asking %q", ran, m.mode, footLine(m))
	}
	m = pressing(t, m, "enter")
	if want := []string{"purge / at prod.internal grace 0"}; !slices.Equal(ran, want) || m.mode != modeDashboard {
		t.Errorf("enter ran %q and left mode %v, want %q", ran, m.mode, want)
	}
}

// foreignBoard is a TUI on a list whose keys open what another plugin declares, all under
// the word "show": a write (u), a read (g) and a removal (x) the row answers whole, a read
// with a box of its own (o), a write off nothing (n), and one that has the name of an answer
// to a waiting call (v). ran is the calls that were made.
func foreignBoard(t *testing.T, ran *[]string) Model {
	t.Helper()
	unit := plugin.Field{Name: "unit", Type: plugin.String, Help: "u", Required: true, Positional: true}
	did := func(what string) plugin.Handler {
		return func(_ context.Context, req plugin.Request) (view.View, error) {
			*ran = append(*ran, strings.TrimSpace(what+" "+req.String("unit")))
			return view.Text{Body: what}, nil
		}
	}
	onRow := func(key, target string) plugin.Action {
		return plugin.Action{Key: key, Label: "show", Target: target, Source: plugin.ActionRow}
	}
	list := plugin.Plugin{Name: "board", Summary: "boards", Capabilities: []plugin.Capability{
		{ID: "board.list", Summary: "units", Safety: plugin.Read, Actions: []plugin.Action{
			onRow("u", "gate.lift"), onRow("g", "gate.show"), onRow("x", "gate.rm"), onRow("o", "gate.log"),
			onRow("v", approveCapability),
			{Key: "n", Label: "show", Target: "gate.open"},
		}, Run: func(context.Context, plugin.Request) (view.View, error) {
			return view.Table{Columns: []view.Column{{Name: "Unit"}}, Rows: [][]string{{"web-1"}}, Total: 1}, nil
		}},
	}}
	gate := plugin.Plugin{Name: "gate", Summary: "gates", Capabilities: []plugin.Capability{
		{ID: "gate.lift", Summary: "lift", Safety: plugin.Write, Inputs: []plugin.Field{unit}, Run: did("lift")},
		{ID: "gate.show", Summary: "show", Safety: plugin.Read, Inputs: []plugin.Field{unit}, Run: did("read")},
		{ID: "gate.rm", Summary: "remove", Safety: plugin.Destructive, Inputs: []plugin.Field{unit}, Run: did("rm")},
		{ID: "gate.log", Summary: "log", Safety: plugin.Read, Run: did("log"),
			Inputs: []plugin.Field{unit, {Name: "lines", Type: plugin.Int, Help: "how many", Default: 10}}},
		{ID: "gate.open", Summary: "open", Safety: plugin.Write, Run: did("open")},
	}}
	agent := plugin.Plugin{Name: "agent", Summary: "agents", Capabilities: []plugin.Capability{
		{ID: approveCapability, Summary: "approve", Safety: plugin.Write, Inputs: []plugin.Field{unit}, Run: did("approve")},
	}}
	m := pinnedModel(t, config.Config{}, config.Dashboard{Tiles: []config.Tile{{ID: "board.list"}}}, list, gate, agent)
	c, _ := m.reg.Capability("board.list")
	m.current = c
	m = delivered(t, m, m.startRun(c, nil, false))
	if m.mode != modeResult || !m.walked() {
		t.Fatalf("mode %v with %v, want the list", m.mode, m.result.err)
	}
	return m
}

// What another plugin declares is read before it runs, whatever the word on the key: a row
// that answered every input of it left no form to read that on, and it ran on the press.
// The line names the capability, since the word of the key is the list's.
func TestAKeyOntoAnotherPluginNeverRunsOnThePress(t *testing.T) {
	for key, want := range map[string]struct{ asked, ran string }{
		"u": {"enter gate.lift web-1 · esc cancel", "lift web-1"},
		"g": {"enter gate.show web-1 · esc cancel", "read web-1"},
		"n": {"enter gate.open · esc cancel", "open"},
		"v": {"enter agent.approve web-1 · esc cancel", "approve web-1"},
	} {
		var ran []string
		m := pressing(t, foreignBoard(t, &ran), key)
		if len(ran) != 0 || m.current.ID != "board.list" {
			t.Fatalf("%s ran %q and is on %s", key, ran, m.current.ID)
		}
		if got := footLine(m); got != want.asked {
			t.Errorf("%s asks %q, want %q", key, got, want.asked)
		}
		// e opens the form where there are other inputs to give, and there are none.
		for _, other := range []string{"down", "e"} {
			if no := pressing(t, m, other); no.armed != nil || no.mode != modeResult || len(ran) != 0 {
				t.Errorf("%s then %s: the question is up %v, mode %v, ran %q", key, other, no.armed != nil, no.mode, ran)
			}
		}
		if pressing(t, m, "enter"); !slices.Equal(ran, []string{want.ran}) {
			t.Errorf("%s then enter ran %q, want %q", key, ran, want.ran)
		}
	}
}

// A form or a confirmation says as much as the line would, so where there is one it is
// that: a read with a box left to fill opens on it where a read of its own plugin runs.
func TestAKeyOntoAnotherPluginOpensTheFormOrTheConfirmationThereIs(t *testing.T) {
	for key, want := range map[string]mode{"o": modeForm, "x": modeConfirm} {
		var ran []string
		m := pressing(t, foreignBoard(t, &ran), key)
		if m.mode != want || m.armed != nil {
			t.Errorf("%s left mode %v, want %v; armed %v", key, m.mode, want, m.armed != nil)
		}
	}
}

// On a tile as on its page.
func TestAKeyOfATileOntoAnotherPluginAsks(t *testing.T) {
	var ran []string
	m := pressing(t, foreignBoard(t, &ran), "esc")
	m.selected = slices.IndexFunc(m.tiles, func(tl tile) bool { return tl.cap.ID == "board.list" })
	m = pressing(t, m, "n")
	if m.mode != modeDashboard || len(ran) != 0 || footLine(m) != "enter gate.open · esc cancel" {
		t.Fatalf("mode %v, ran %q, the footer says %q", m.mode, ran, footLine(m))
	}
	if pressing(t, m, "enter"); !slices.Equal(ran, []string{"open"}) {
		t.Errorf("enter ran %q", ran)
	}
}

// builtinPage is a TUI of the size given on the answer of id, a built-in capability.
func builtinPage(t *testing.T, id string, width int) Model {
	t.Helper()
	reg := realRegistry(t)
	m := sent(t, New(reg, config.Dashboard{}, nil), tea.WindowSizeMsg{Width: width, Height: 30})
	c, _ := reg.Capability(id)
	m.current = c
	m = delivered(t, m, m.startRun(c, nil, false))
	if m.mode != modeResult || !m.walked() {
		t.Fatalf("mode %v with %v, want %s", m.mode, m.result.err, id)
	}
	return m
}

// The line of a key onto another plugin's capability, as the docs show it: a row that
// answers every input of cert.forget asks in cert's words, whatever the key is labelled.
// The docs' example was one no key could ask, since lock.rm's `all` is a box a row never
// answers, so a key onto it opens the form.
func TestAKeyOntoAnotherPluginsCapabilityAsksInItsWords(t *testing.T) {
	reg := realRegistry(t)
	if err := reg.Register(plugin.Plugin{Name: "gate", Summary: "gates", Capabilities: []plugin.Capability{
		{ID: "gate.server.list", Summary: "servers", Safety: plugin.Read,
			Actions: []plugin.Action{{Key: "f", Label: "drop", Target: "cert.forget", Source: plugin.ActionRow}},
			Run: func(context.Context, plugin.Request) (view.View, error) {
				return view.Table{Columns: []view.Column{{Name: "Server"}, {Name: "Plugin"}}, Rows: [][]string{{"vault.internal:8200", "vault"}}, Total: 1}, nil
			}},
		{ID: "gate.lock.list", Summary: "locks", Safety: plugin.Read,
			Actions: []plugin.Action{{Key: "L", Label: "lift", Target: "lock.rm", Source: plugin.ActionRow}},
			Run: func(context.Context, plugin.Request) (view.View, error) {
				return view.Table{Columns: []view.Column{{Name: "Kind"}, {Name: "Name"}}, Rows: [][]string{{"agent", "ci-bot"}}, Total: 1}, nil
			}},
	}}); err != nil {
		t.Fatal(err)
	}
	m := sent(t, New(reg, config.Dashboard{}, nil), tea.WindowSizeMsg{Width: 100, Height: 30})
	m.current = mustCap(t, reg, "gate.server.list")
	m = delivered(t, m, m.startRun(m.current, nil, false))
	if got := footLine(pressing(t, m, "f")); got != "enter cert.forget vault.internal:8200 (plugin vault) · esc cancel" {
		t.Errorf("f asks %q", got)
	}
	m.current = mustCap(t, reg, "gate.lock.list")
	m = delivered(t, m, m.startRun(m.current, nil, false))
	if lift := pressing(t, m, "L"); lift.armed != nil || lift.mode != modeForm {
		t.Errorf("L onto lock.rm asked %v in mode %v, want its form", lift.armed != nil, lift.mode)
	}
}

// One press trusted whatever waited for the server of the row, which the list said
// nothing of but that it was another certificate. The yes is to the one on the row.
func TestTrustingACertificateAsksAboutTheOneOnTheRow(t *testing.T) {
	const server = "vault.internal:8200"
	presents := func(auto bool) string {
		t.Helper()
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			t.Fatal(err)
		}
		tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "vault"},
			NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
		der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
		if err != nil {
			t.Fatal(err)
		}
		if _, _, verr := tlstrust.Record("vault", server, "", [][]byte{der}, auto); verr != nil {
			t.Fatal(verr)
		}
		return tlstrust.Fingerprint([][]byte{der})
	}
	trusted := func() string {
		chain, verr := tlstrust.Trusted("vault", server)
		if verr != nil {
			t.Fatal(verr)
		}
		return tlstrust.Fingerprint(chain)
	}
	first, second := presents(true), presents(false)

	page := builtinPage(t, "cert.trusted", 160)
	// What it answers stands beside the list, and a sentence of it is read off the whole width.
	yes := func(m Model) Model { return pressing(t, pressing(t, m, "enter"), "|") }
	onTheOld := yes(pressing(t, page, "t"))
	if trusted() != first || onTheOld.mode != modeResult || !strings.Contains(plain(onTheOld.resultView()), "already trusted for "+server) {
		t.Errorf("t on the row of the certificate that is trusted already:\n%s", plain(onTheOld.resultView()))
	}

	asked := pressing(t, pressing(t, page, "down"), "t")
	if got := footLine(asked); !strings.HasPrefix(got, "enter trust "+server+" (plugin vault, sha256 "+second[:16]) || trusted() != first {
		t.Fatalf("the footer asks %q", got)
	}
	third := presents(false)
	late := yes(asked)
	if trusted() != first || !strings.Contains(plain(late.resultView()), "is another certificate than that") {
		t.Errorf("a yes to the one trusted what came after it (%v):\n%s", trusted() == third, plain(late.resultView()))
	}

	page = pressing(t, pressing(t, builtinPage(t, "cert.trusted", 160), "down"), "t")
	if pressing(t, page, "enter"); trusted() != third {
		t.Error("a yes trusted nothing")
	}
	if forget := pressing(t, builtinPage(t, "cert.trusted", 160), "x"); footLine(forget) != "enter forget "+server+" (plugin vault) · esc cancel" {
		t.Errorf("x asks %q", footLine(forget))
	}
}

// `x` on the list of locks opened a form whose one box was for another lock than the
// row's: a form about the one that is on every agent.
func TestLiftingALockAsksInOneLine(t *testing.T) {
	for _, name := range []string{"claude", "codex"} {
		l, verr := lockdown.Build("agent", name, "", "", "test")
		if verr == nil {
			verr = lockdown.Add(l)
		}
		if verr != nil {
			t.Fatal(verr)
		}
	}
	m := pressing(t, builtinPage(t, "lock.list", 120), "x")
	row := m.result.view.(view.Table).Rows[0]
	name := row[slices.IndexFunc(m.result.view.(view.Table).Columns, func(c view.Column) bool { return strings.EqualFold(c.Name, "name") })]
	if got := footLine(m); !strings.HasPrefix(got, "enter lift "+name+" (kind agent) · ") {
		t.Fatalf("the footer asks %q", got)
	}
	m = pressing(t, m, "enter")
	left, verr := lockdown.Load()
	if verr != nil || len(left) != 1 || left[0].Name == name {
		t.Errorf("after lifting %s: %+v, %v", name, left, verr)
	}
	if m.mode != modeResult || m.current.ID != "lock.list" {
		t.Errorf("it came back to mode %v on %s", m.mode, m.current.ID)
	}
}

// askedOverTheTiles is the dashboard of unitBoard with P asked about over its tile.
func askedOverTheTiles(t *testing.T, ran *[]string) Model {
	t.Helper()
	m := pressing(t, unitBoard(t, ran, nil), "esc")
	m.selected = slices.IndexFunc(m.tiles, func(tl tile) bool { return tl.cap.ID == "site.unit.list" })
	if m = pressing(t, m, "P"); m.armed == nil || m.mode != modeDashboard {
		t.Fatalf("P asked nothing over the tiles: mode %v", m.mode)
	}
	return m
}

// tilePlace is a place of the dashboard a click opens a tile at.
func tilePlace(t *testing.T, m Model) (x, y int) {
	t.Helper()
	for y := range m.height {
		for x := range m.width {
			if at, ok := m.withLayout().stopAt(x, y-m.banner); ok && at.header == "" && at != (stop{}) {
				return x, y
			}
		}
	}
	t.Fatal("no tile is drawn")
	return 0, 0
}

// A click or a paste is no answer either, wherever it lands, and it is spent on the
// question as a key that is not the answer is. A click on a tile opened the tile's page
// with the question still up over it, and enter there purged; a paste on the dashboard
// started a search, and enter purged.
func TestAClickOrAPasteTakesTheQuestionAway(t *testing.T) {
	for name, input := range map[string]func(Model) tea.Msg{
		"a click on a tile": func(m Model) tea.Msg {
			x, y := tilePlace(t, m)
			return tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft}
		},
		"a right click": func(m Model) tea.Msg {
			x, y := tilePlace(t, m)
			return tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseRight}
		},
		"a click on the bar": func(m Model) tea.Msg { return tea.MouseClickMsg{X: 3, Y: m.height - 1, Button: tea.MouseLeft} },
		"a paste":            func(Model) tea.Msg { return tea.PasteMsg{Content: "site"} },
	} {
		t.Run(name, func(t *testing.T) {
			var ran []string
			m := askedOverTheTiles(t, &ran)
			next, cmd := m.Update(input(m))
			m = delivered(t, next.(Model), cmd)
			if m.armed != nil || m.mode != modeDashboard || m.searchEditing || m.query != "" || m.flashBad != "nothing ran" {
				t.Errorf("the question is up %v, mode %v, searching %v %q, saying %q", m.armed != nil, m.mode, m.searchEditing, m.query, m.flashBad)
			}
			if m = pressing(t, m, "enter"); len(ran) != 0 {
				t.Errorf("enter after it ran %q", ran)
			}
		})
	}
	// On a page as over the tiles.
	var ran []string
	m := pressing(t, unitBoard(t, &ran, nil), "R")
	if m = sent(t, m, tea.PasteMsg{Content: "web"}); m.armed != nil || m.flashBad != "nothing ran" {
		t.Errorf("a paste on the list left the question up %v, saying %q", m.armed != nil, m.flashBad)
	}
	if pressing(t, m, "enter"); slices.ContainsFunc(ran, func(r string) bool { return strings.HasPrefix(r, "restart") }) {
		t.Errorf("enter after a paste ran %q", ran)
	}
}

// The wheel moves what is under the question and not the call it names, so it leaves the
// question up.
func TestTheWheelLeavesTheQuestionUp(t *testing.T) {
	var ran []string
	m := askedOverTheTiles(t, &ran)
	x, y := tilePlace(t, m)
	if m = sent(t, m, tea.MouseWheelMsg{X: x, Y: y, Button: tea.MouseWheelDown}); m.armed == nil {
		t.Fatal("the wheel took the question away")
	}
	if pressing(t, m, "enter"); !slices.Equal(ran, []string{"purge / at staging.internal grace 0"}) {
		t.Errorf("enter after the wheel ran %q", ran)
	}
}
