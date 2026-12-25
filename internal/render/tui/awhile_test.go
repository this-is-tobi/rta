package tui

import (
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// sendIt is ctrl+s on m, and what came of it.
func sendIt(t *testing.T, m Model) Model {
	t.Helper()
	return pump(t, m, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
}

// typeIn is text typed at m, a key at a time.
func typeIn(t *testing.T, m Model, text string) Model {
	t.Helper()
	for _, r := range text {
		m = pump(t, m, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	return m
}

func boxOf(m Model, name string) string { return m.form.textOf(name) }

func issuedNow(t *testing.T) []grant.Grant {
	t.Helper()
	grants, verr := grant.Load()
	if verr != nil {
		t.Fatal(verr)
	}
	return grants
}

// opsRole gives this machine a role of two lines that lasts two hours.
func opsRole(t *testing.T) {
	t.Helper()
	config := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(config, []byte("roles:\n  ops:\n    ttl: 2h\n    grants:\n      - note.rm\n      - note.add\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("RTA_CONFIG", config)
	t.Setenv("RTA_POLICY", "")
	t.Chdir(t.TempDir())
}

// "A approve for a while" opened two empty boxes, and sent as they were they approved the call
// once. It opens on the time a grant lasts where nobody says, wherever A is pressed, and what is
// typed takes the place of that time as it does on the form of grant.allow.
func TestAOpensOnTheTimeAGrantLasts(t *testing.T) {
	declared := ""
	for _, f := range mustCap(t, realRegistry(t), allowCapability).Inputs {
		if f.Name == ttlInput {
			declared = seedString(f.Default)
		}
	}
	if declared == "" {
		t.Fatal("grant.allow declares no time of its own")
	}
	id := parkCall(t, "note.rm", "2", "would remove note 2")
	queue := screenOf(t, "agent.pending", nil)
	for from, form := range map[string]Model{
		"the queue":                press(t, queue, "A"),
		"the question of a":        press(t, press(t, queue, "a"), "A"),
		"the call's own page":      press(t, screenOf(t, "agent.show", map[string]any{"id": id}), "A"),
		"the page of the one tile": press(t, inSection(t, overviewPage(t), "Waiting on you", 0), "A"),
	} {
		if form.mode != modeForm || boxOf(form, ttlInput) != declared || boxOf(form, roleInput) != "" {
			t.Errorf("from %s A left %v on %q and %q, want the form on %s", from, form.mode, boxOf(form, ttlInput), boxOf(form, roleInput), declared)
			continue
		}
		if typed := typeIn(t, form, "1h"); boxOf(typed, ttlInput) != "1h" {
			t.Errorf("from %s, 1h typed into the box made %q", from, boxOf(typed, ttlInput))
		}
	}
	// By its name it is the capability's own form, where a yes to one call is what is asked.
	m, _ := press(t, queue, "A").startForm(mustCap(t, queue.reg, approveCapability), nil)
	if got := boxOf(m.(Model), ttlInput); got != "" {
		t.Errorf("the form of agent.approve opens on %q", got)
	}
}

func TestAGoesOutForAWhile(t *testing.T) {
	for name, c := range map[string]struct {
		fill   func(t *testing.T, form Model) Model
		stands string
		says   string
	}{
		"as it opened": {func(_ *testing.T, form Model) Model { return form }, "15m0s",
			`^approved claude's note\.rm 2, and for the next 15m \(until .*\d\d:\d\d\)$`},
		"on a time that was typed": {func(t *testing.T, form Model) Model { return typeIn(t, form, "2h") }, "2h0m0s",
			`^approved claude's note\.rm 2, and for the next 2h \(until .*\d\d:\d\d\)$`},
	} {
		t.Run(name, func(t *testing.T) {
			id := parkCall(t, "note.rm", "2", "would remove note 2")
			done := sendIt(t, c.fill(t, press(t, screenOf(t, "agent.pending", nil), "A")))
			if _, waiting := consent.Find(id); waiting {
				t.Fatalf("the call still waits, and the screen says %q", done.flash)
			}
			grants := issuedNow(t)
			if len(grants) != 1 || grants[0].Target != "note.rm" || grants[0].Scope != "2" ||
				grants[0].Expires.Sub(grants[0].Issued).String() != c.stands {
				t.Errorf("what stands is %+v, want note.rm 2 for %s", grants, c.stands)
			}
			if !regexp.MustCompile(c.says).MatchString(done.flash) || done.flash != done.flashWhole {
				t.Errorf("the footer says %q, want %s whole", done.flash, c.says)
			}
		})
	}
}

// The form is filled in as it opens, so there is nothing in it for a key to stop at but the rule
// of the last box (decides): enter held a moment too long on the time gave fifteen minutes of it.
func TestEnterHeldOnTheTimeGivesNone(t *testing.T) {
	id := parkCall(t, "note.rm", "2", "would remove note 2")
	form := press(t, screenOf(t, "agent.pending", nil), "A")
	clock := byHand(t)
	held := clock.hold(t, form, "enter")
	if _, waiting := consent.Find(id); !waiting || len(issuedNow(t)) != 0 {
		t.Fatalf("it approved the call, and %+v stands", issuedNow(t))
	}
	if held.mode != modeForm || boxOf(held, ttlInput) != awhileTTL || held.flash != tooSoon("enter") {
		t.Errorf("it left %v on %q, saying %q", held.mode, boxOf(held, ttlInput), held.flash)
	}
	clock.wait(heldFor)
	done := pump(t, held, pressFor("enter"))
	if grants := issuedNow(t); len(grants) != 1 || !strings.Contains(done.flash, "for the next 15m") {
		t.Errorf("pressed on purpose it issued %+v and says %q", grants, done.flash)
	}
}

// Neither is not "once": that is the small letter. Sent with ctrl+s or walked through on enter,
// the form stays up and says so on the box, with the call where it was.
func TestADoesNotGoOutWithNeither(t *testing.T) {
	enter := func(t *testing.T, m Model) Model { return pump(t, m, pressFor("enter")) }
	for name, send := range map[string]func(*testing.T, Model) Model{
		"ctrl+s": sendIt,
		"enter":  func(t *testing.T, m Model) Model { return enter(t, enter(t, m)) },
	} {
		t.Run(name, func(t *testing.T) {
			id := parkCall(t, "note.rm", "2", "would remove note 2")
			form := press(t, screenOf(t, "agent.pending", nil), "A")
			form = pump(t, form, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
			if got := boxOf(form, ttlInput); got != "" {
				t.Fatalf("ctrl+u left %q", got)
			}
			// Twice: the form that was built again on the refusal is A's too.
			for range 2 {
				form = send(t, form)
				if form.mode != modeForm || boxOf(form, ttlInput) != "" {
					t.Fatalf("it left %v on %q, saying %q", form.mode, form.current.ID, form.flash)
				}
				if screen := plain(form.View().Content); !strings.Contains(screen, "say for how long, or as which role") {
					t.Errorf("the box does not say why:\n%s", screen)
				}
			}
			if _, waiting := consent.Find(id); !waiting || len(issuedNow(t)) != 0 {
				t.Error("the call was answered")
			}
			if done := sendIt(t, typeIn(t, form, "5m")); len(issuedNow(t)) != 1 || !strings.Contains(done.flash, "for the next 5m") {
				t.Errorf("with 5m typed it says %q", done.flash)
			}
		})
	}
}

// A role has times of its own. The time the form opened on is nobody's answer beside it, so it
// leaves its box while a role is given; one that was typed is a second answer, the same time
// among them, and the form says to choose with both still in their boxes.
func TestAIssuesARoleInPlaceOfATime(t *testing.T) {
	onRole := func(t *testing.T, m Model) Model { return typeIn(t, pump(t, m, pressFor("tab")), "ops") }
	opsRole(t)
	parkCall(t, "note.rm", "2", "would remove note 2")
	filled := func() Model { return onRole(t, press(t, screenOf(t, "agent.pending", nil), "A")) }
	if ttl := boxOf(filled(), ttlInput); ttl != "" {
		t.Errorf("beside the role the form shows %q, which is not how long it lasts", ttl)
	}
	again := pump(t, pump(t, pump(t, filled(), pressFor("backspace")), pressFor("backspace")), pressFor("backspace"))
	if ttl := boxOf(again, ttlInput); ttl != awhileTTL {
		t.Errorf("with the role taken out the time is %q, want %q again", ttl, awhileTTL)
	}
	if ttl := boxOf(typeIn(t, pump(t, again, pressFor("shift+tab")), "2h"), ttlInput); ttl != "2h" {
		t.Errorf("typed over the time that came back, the box has %q", ttl)
	}
	done := sendIt(t, filled())
	grants := issuedNow(t)
	if len(grants) != 2 || slices.ContainsFunc(grants, func(g grant.Grant) bool { return g.Role != "ops" }) {
		t.Fatalf("what stands is %+v, and the screen says %q:\n%s", grants, done.flash, plain(done.View().Content))
	}
	if !regexp.MustCompile(`^approved claude's note\.rm 2, and issued role ops until .*\d\d:\d\d \(.+\)$`).MatchString(done.flash) {
		t.Errorf("the footer says %q", done.flash)
	}

	parkCall(t, "note.rm", "2", "would remove note 2")
	for _, ttl := range []string{"1h", awhileTTL} {
		// Sent again as it came back, it is as much of a second answer.
		both := sendIt(t, sendIt(t, onRole(t, typeIn(t, press(t, screenOf(t, "agent.pending", nil), "A"), ttl))))
		if both.mode != modeForm || boxOf(both, ttlInput) != ttl || boxOf(both, roleInput) != "ops" {
			t.Fatalf("with %s and a role it left %v on %q and %q", ttl, both.mode, both.current.ID, both.flash)
		}
		if screen := plain(both.View().Content); !strings.Contains(unwrapped(screen), unwrapped("pick one")) {
			t.Errorf("it does not say that they are two answers:\n%s", screen)
		}
	}

	unknown := sendIt(t, typeIn(t, pump(t, press(t, screenOf(t, "agent.pending", nil), "A"), pressFor("tab")), "nosuch"))
	if unknown.mode != modeForm || boxOf(unknown, ttlInput) != "" || boxOf(unknown, roleInput) != "nosuch" {
		t.Errorf("a role there is none of left %v with %q in the box of the time", unknown.mode, unknown.flash)
	}
}

// A queue read from another server is answered there, one call at a time, by a signed call that
// refuses both boxes. A issues what this machine's gate reads.
func TestAIsNotOfferedOnAnotherServersQueue(t *testing.T) {
	_ = parkCall(t, "note.rm", "2", "would remove note 2")
	queue := screenOf(t, "agent.pending", nil)
	if !strings.Contains(plain(queue.helpView()), approveAWhile) {
		t.Fatalf("A is not among the keys of this machine's queue:\n%s", plain(queue.helpView()))
	}
	queue.lastValues = map[string]any{"server": "lab"}
	if strings.Contains(plain(queue.helpView()), approveAWhile) {
		t.Error("the keys of lab's queue have A among them")
	}
	if got := press(t, queue, "A"); got.mode == modeForm || !strings.Contains(got.flash, "another server's") {
		t.Errorf("A left %v and says %q", got.mode, got.flash)
	}
	form := press(t, queue, "a")
	if form.mode != modeForm {
		t.Fatalf("a left %v", form.mode)
	}
	if fields := formFields(form); fields[ttlInput] || fields[roleInput] || !fields["passphrase"] {
		t.Errorf("the form for one call there asks %v", fields)
	}
}

// A denial is signed there as an approval is, and went out at once with nothing to sign it: the
// server refused every one. From the page of the call too, which a remote queue opens as well.
func TestADenialOnAnotherServersQueueAsksForWhatSignsIt(t *testing.T) {
	id := parkCall(t, "note.rm", "2", "would remove note 2")
	boxOfA := press(t, func() Model {
		queue := screenOf(t, queueCapability, nil)
		queue.lastValues = map[string]any{"server": "lab"}
		return queue
	}(), "a").form.fields[0]
	for name, page := range map[string]Model{
		"the queue":       screenOf(t, queueCapability, nil),
		"the call's page": screenOf(t, "agent.show", map[string]any{"id": id}),
	} {
		t.Run(name, func(t *testing.T) {
			page.lastValues = map[string]any{"id": id, "server": "lab", "passphrase": "typed-to-read"}
			form := press(t, page, "d")
			if form.mode != modeForm || form.current.ID != denyCapability {
				t.Fatalf("d left %v on %s and says %q", form.mode, form.current.ID, form.flash)
			}
			if fields := form.form.fields; len(fields) != 1 || fields[0].Name != "passphrase" || fields[0].Help != boxOfA.Help {
				t.Errorf("the form asks %+v, and that of a %+v", fields, boxOfA)
			}
			if got := form.form.values(); got["id"] != id || got["server"] != "lab" || got["passphrase"] == "typed-to-read" {
				t.Errorf("the denial goes out with %v", got)
			}
		})
	}
	// Here nothing is signed, and d is one key.
	if m := pump(t, screenOf(t, queueCapability, nil), pressFor("d")); m.mode == modeForm || len(readWaiting()) != 0 {
		t.Errorf("d on this machine's queue left %v and %d calls", m.mode, len(readWaiting()))
	}
}

// Reading one of its calls is signed too, by what the page it is on was read with: enter sent
// nothing to sign it, and was refused. An answer is still asked for its own.
func TestReadingACallOfAnotherServersQueueIsSignedAsTheQueueWas(t *testing.T) {
	id := parkCall(t, "note.rm", "2", "would remove note 2")
	queue := screenOf(t, queueCapability, nil)
	queue.lastValues = map[string]any{"server": "lab", "passphrase": "typed-to-read"}
	m := press(t, queue, "enter")
	if m.mode == modeForm || m.current.ID != "agent.show" {
		t.Fatalf("enter left %v on %s and says %q", m.mode, m.current.ID, m.flash)
	}
	if got := m.lastValues; got["id"] != id || got["server"] != "lab" || got["passphrase"] != "typed-to-read" {
		t.Errorf("the call is read with %v", slices.Sorted(maps.Keys(got)))
	}
	// What signs goes along to a read, and no other secret does, nor that one to a write or to
	// this machine.
	queue.lastValues["token"] = "typed-for-something-else"
	lab, reads := map[string]any{"server": "lab"}, mustCap(t, m.reg, "agent.show")
	reads.Inputs = append(slices.Clone(reads.Inputs), plugin.Field{Name: "token", Type: plugin.Secret})
	if got := queue.signedAs(reads, lab); len(got) != 1 || got["passphrase"] != "typed-to-read" {
		t.Errorf("a read there is given %v", slices.Sorted(maps.Keys(got)))
	}
	if got := queue.signedAs(mustCap(t, m.reg, denyCapability), lab); len(got) != 0 {
		t.Errorf("a denial is given %v", slices.Sorted(maps.Keys(got)))
	}
	if got := queue.signedAs(reads, nil); len(got) != 0 {
		t.Errorf("a read of this machine is given %v", slices.Sorted(maps.Keys(got)))
	}
}

// Until when is at the end of what the footer says, and is what a narrower terminal cut off.
func TestWhatWasGivenIsNeverCutFromTheFooter(t *testing.T) {
	const said = "claude may call kube.deployment.restart on media/jellyfin via profile homelab for 15m (until 17:39)"
	m, _ := realModel(t, 60, 24)
	for _, id := range []string{allowCapability, approveCapability} {
		c := mustCap(t, m.reg, id)
		m.refreshPending = true
		next, _ := m.Update(resultMsg{cap: c, view: view.Text{Body: said}})
		if bar := plain(next.(Model).View().Content); !strings.Contains(unwrapped(bar), unwrapped(said)) {
			t.Errorf("after %s the footer says\n%s", id, bar)
		}
	}
	// Any other receipt is a sentence of confirmation, and gives way to the keys.
	m.refreshPending = true
	next, _ := m.Update(resultMsg{cap: plugin.Capability{ID: "demo.write", Safety: plugin.Write, Flash: true}, view: view.Text{Body: said}})
	if bar := plain(next.(Model).View().Content); strings.Contains(unwrapped(bar), "17:39") {
		t.Errorf("another receipt is whole too:\n%s", bar)
	}
}
