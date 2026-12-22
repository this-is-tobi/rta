package tui

import (
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/lockdown"
)

// `L` on a queue row seeds the name from the row, and a form does not ask for
// what it was given, so the lock form that opened said nothing of whom it was
// about. It held kind, all, note and ttl, and a person in a hurry pressed
// ctrl+s over whichever row the cursor happened to be on. The `A` form beside
// it has always said which call it answers.
func TestTheLockFormNamesWhomItWillLock(t *testing.T) {
	_ = parkCall(t, "note.rm", "2", "would remove note 2")
	form := press(t, screenOf(t, "agent.pending", nil), "L")
	if form.mode != modeForm || form.current.ID != lockCapability {
		t.Fatalf("L left %v on %q, want the lock form", form.mode, form.current.ID)
	}
	if formFields(form)["name"] {
		t.Fatalf("the form asks for the name the row gave it: %v", formFields(form))
	}
	if got := form.formAbout(); got != "lock agent claude" {
		t.Errorf("the form is about %q, want the agent the row named", got)
	}
	if title := plain(form.formView()); !strings.Contains(title, "lock agent claude") {
		t.Errorf("the form's title does not say whom it locks:\n%s", firstLine(title))
	}
}

// The page of one call is drawn in sections, the call first and then what it was sent with,
// and L on it opened the form with nothing filled in, on the page that says who asked. The
// agent is read from the call and never from its arguments, which the agent chose.
func TestTheLockKeyOnACallsOwnPageKnowsWhoAsked(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	parked, err := consent.Ask(consent.Call{
		Cap: "note.add", Safety: "write", Agent: "claude", Why: "no grant",
		Args: map[string]any{"agent": "somebody-else", "title": "a note"},
	}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	defer parked.Close()
	form := press(t, screenOf(t, "agent.show", map[string]any{"id": parked.Request.ID}), "L")
	if form.mode != modeForm || form.current.ID != lockCapability {
		t.Fatalf("L left %v on %q, want the lock form", form.mode, form.current.ID)
	}
	if got := form.formAbout(); got != "lock agent claude" {
		t.Errorf("the form is about %q, want the agent that made the call", got)
	}
}

// The kind is one of the boxes, and the title follows it: one that went on
// saying "agent" after the box was moved to credential would be a line that
// lies on the one screen added to be trusted.
func TestTheLockFormTitleFollowsTheKindBox(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	parkFrom(t, "gateway", "ci-bot")
	form := press(t, screenOf(t, "agent.pending", nil), "L")
	bound, ok := form.form.bindings["kind"]
	if !ok {
		t.Fatalf("the form has no kind box: %v", formFields(form))
	}
	*bound = string(lockdown.KindAgent)
	if got := form.formAbout(); got != "lock agent gateway" {
		t.Errorf("with the kind moved to agent the form is about %q", got)
	}
}

// A waiting call names the agent its server runs as and the credential it came with, and a
// lock is on one of the two under that one own name. The form took the name of the agent
// whichever kind was picked, and a lock on a credential nobody has stops nobody while the
// screen says locked. It asks only for a kind the call gives a name for.
func TestTheLockFormOffersEachNameTheCallCameWith(t *testing.T) {
	for name, screen := range map[string]func(t *testing.T, id string) Model{
		"the row of the queue": func(t *testing.T, _ string) Model { return screenOf(t, "agent.pending", nil) },
		"the page of the call": func(t *testing.T, id string) Model {
			return screenOf(t, "agent.show", map[string]any{"id": id})
		},
	} {
		for _, c := range []struct {
			said, agent, credential string
			keys                    []string
			asks                    []string
			want                    lockdown.Lock
		}{
			{"the credential first", "gateway", "ci-bot", nil,
				[]string{"kind", "note", "ttl"}, lockdown.Lock{Kind: lockdown.KindCredential, Name: "ci-bot"}},
			{"the agent one key below", "gateway", "ci-bot", []string{"down"},
				[]string{"kind", "note", "ttl"}, lockdown.Lock{Kind: lockdown.KindAgent, Name: "gateway"}},
			{"an agent alone", "claude", "", nil,
				[]string{"note", "ttl"}, lockdown.Lock{Kind: lockdown.KindAgent, Name: "claude"}},
			{"a credential of a server with no name", "", "ci-bot", nil,
				[]string{"note", "ttl"}, lockdown.Lock{Kind: lockdown.KindCredential, Name: "ci-bot"}},
		} {
			t.Run(name+", "+c.said, func(t *testing.T) {
				t.Setenv("RTA_DATA_DIR", t.TempDir())
				id := parkFrom(t, c.agent, c.credential)
				form := press(t, screen(t, id), "L")
				if form.mode != modeForm || form.current.ID != lockCapability {
					t.Fatalf("L left %v on %q, want the lock form", form.mode, form.current.ID)
				}
				if got := slices.Sorted(maps.Keys(formFields(form))); !slices.Equal(got, c.asks) {
					t.Errorf("the form asks for %v, want %v", got, c.asks)
				}
				for _, key := range c.keys {
					form = press(t, form, key)
				}
				if got, want := form.formAbout(), "lock "+string(c.want.Kind)+" "+c.want.Name; got != want {
					t.Errorf("the form is about %q, want %q", got, want)
				}
				done := pump(t, form, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
				locks, verr := lockdown.Load()
				if verr != nil || len(locks) != 1 || locks[0].Kind != c.want.Kind || locks[0].Name != c.want.Name {
					t.Errorf("the lock on disk is %+v %v, want %s %s; the footer says %q",
						locks, verr, c.want.Kind, c.want.Name, done.flash)
				}
			})
		}
	}
}

// A lock refused for one of its boxes brings the form back with the answers in it, and it is
// still about the two names of the same call.
func TestTheLockFormThatComesBackKeepsBothNames(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	parkFrom(t, "gateway", "ci-bot")
	form := press(t, screenOf(t, "agent.pending", nil), "L")
	for _, key := range []string{"down", "enter"} {
		form = pump(t, form, pressFor(key))
	}
	form = pump(t, form, tea.PasteMsg{Content: strings.Repeat("a document and not a sentence ", 100)})
	submit := tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl}
	refused := pump(t, form, submit)
	if refused.mode != modeForm || refused.form == form.form {
		t.Fatalf("the refused lock left %v, want its form again: %q", refused.mode, refused.flash)
	}
	if got := refused.formAbout(); got != "lock agent gateway" {
		t.Errorf("the form came back about %q", got)
	}
	again := pump(t, refused, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	for _, key := range []string{"shift+tab", "up"} {
		again = pump(t, again, pressFor(key))
	}
	pump(t, again, submit)
	locks, verr := lockdown.Load()
	if verr != nil || len(locks) != 1 || locks[0].Kind != lockdown.KindCredential || locks[0].Name != "ci-bot" {
		t.Errorf("the lock on disk is %+v %v, want credential ci-bot", locks, verr)
	}
}

// Which of the two to lock is the question the box asks, and what tells them apart is whom
// each one stops. A lock on a credential is on its name, which another server can answer to
// as well, and the client there is stopped with the one that asked.
func TestTheLockFormSaysWhomEachKindStops(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	parkFrom(t, "gateway", "ci-bot")
	form := press(t, screenOf(t, "agent.pending", nil), "L")
	screen := unwrapped(form.View().Content)
	for _, want := range []string{"credential stops ci-bot on every server that answers it", "agent stops every credential gateway is called with"} {
		if !strings.Contains(screen, unwrapped(want)) {
			t.Errorf("the form does not say %q:\n%s", want, plain(form.View().Content))
		}
	}
	pump(t, form, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	for server, stopped := range map[[2]string]bool{
		{"gateway", "ci-bot"}: true, {"staging", "ci-bot"}: true, {"gateway", "alice"}: false,
	} {
		if lock, _ := lockdown.NewPin().Check(server[0], server[1]); (lock != nil) != stopped {
			t.Errorf("after the lock on the credential, %s on %s is held by %+v", server[1], server[0], lock)
		}
	}
}

// A form that asks for the name itself has it on screen: its title stays the
// capability's own summary.
func TestTheLockFormThatAsksForTheNameKeepsItsSummary(t *testing.T) {
	m, _ := realModel(t, 120, 40)
	opened, _ := m.startForm(mustCap(t, m.reg, lockCapability), nil)
	form := opened.(Model)
	if !formFields(form)["name"] {
		t.Fatalf("the form does not ask for the name: %v", formFields(form))
	}
	if got := form.formAbout(); got != "" {
		t.Errorf("the form is about %q although it shows the name box", got)
	}
}

// The footer after a lock said "lock.add done", and the row that was locked was
// known only to `rta lock list`. It says what the capability answered.
func TestTheFooterSaysWhoWasLocked(t *testing.T) {
	_ = parkCall(t, "note.rm", "2", "would remove note 2")
	form := press(t, screenOf(t, "agent.pending", nil), "L")
	done := pump(t, form, tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if !strings.Contains(done.flash, "locked agent claude") || strings.Contains(done.flash, "lock.add done") {
		t.Errorf("the footer says %q after the lock, want whom it locked", done.flash)
	}
	locks, verr := lockdown.Load()
	if verr != nil || len(locks) != 1 || locks[0].Name != "claude" {
		t.Errorf("the lock the footer reports is not the one on disk: %v %v", locks, verr)
	}
}
