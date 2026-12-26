package tui

import (
	"strconv"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// parkOn parks a call of claude's on a record, in the data directory of the test.
func parkOn(t *testing.T, capID, record string) *consent.Parked {
	t.Helper()
	p, err := consent.Ask(consent.Call{Cap: capID, Safety: "write", Scopes: []string{record}, Agent: "claude",
		Args: map[string]any{"id": record}, Why: "no active grant"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

// overTheBoxes is what m says of the waiting calls that go on, a call to each line and what
// surrounds the lines left out.
func overTheBoxes(m Model) string {
	var said []string
	for line := range strings.SplitSeq(asPlain(m), "\n") {
		line = strings.TrimRight(strings.Trim(line, "\u2502"), " ")
		if strings.Contains(line, "would go on") || len(said) > 0 && strings.HasPrefix(line, "   ") {
			said = append(said, strings.TrimSpace(line))
		} else if len(said) > 0 {
			break
		}
	}
	return strings.Join(said, "\n")
}

// formOn is the form of capID opened by its name on values, in a window of 80 columns.
func formOn(t *testing.T, m Model, capID string, values map[string]any) Model {
	t.Helper()
	m.current = mustCap(t, m.reg, capID)
	opened, _ := m.startForm(m.current, values)
	sized, _ := opened.Update(tea.WindowSizeMsg{Width: 80, Height: 40})
	return sized.(Model)
}

// onAnswering is the form of A on the call id, at 80x24.
func onAnswering(t *testing.T, id string) Model {
	t.Helper()
	queue := screenOf(t, queueCapability, nil)
	sized, _ := queue.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	for at := range 8 {
		if form := press(t, sized.(Model).standOn("", at), "A"); form.mode == modeForm && form.form.base["id"] == id {
			return form
		}
	}
	t.Fatalf("the queue has no row for %s", id)
	return Model{}
}

// `A` answers one call, and the grant it issues lets every other call that it covers go on at
// once. The form says which before it is sent, as what is in its boxes changes them: a role
// covers other calls, and with neither, or with both, nothing is issued.
func TestTheFormOfASaysWhichOtherCallsGoOn(t *testing.T) {
	opsRole(t)
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	id := parkWith(t, "note.add", map[string]any{"title": "first"})
	second := "claude's note.add (request " + parkWith(t, "note.add", map[string]any{"title": "second", "body": "of two"}) + `) with title "second", bod`
	two := "claude's note.rm 2 (request " + parkOn(t, "note.rm", "2").Request.ID + ")"
	form := onAnswering(t, id)
	if got, want := overTheBoxes(form), "1 other waiting call would go on:\n"+second; !strings.HasPrefix(got, want) || strings.Count(got, "\n") != 1 {
		t.Errorf("as it opens it says\n%s\nwant\n%s\n%s", got, want, asPlain(form))
	}
	if !strings.Contains(asPlain(form), "ttl") || !strings.Contains(asPlain(form), "role") {
		t.Errorf("the boxes went out of sight:\n%s", asPlain(form))
	}
	role := inBox(t, form, roleInput, "ops")
	if got := overTheBoxes(role); !strings.HasPrefix(got, "2 other waiting calls would go on:\n") || !strings.Contains(got, two) || !strings.Contains(got, second) {
		t.Errorf("as a role it says\n%s", got)
	}
	if got := overTheBoxes(inBox(t, role, ttlInput, "1h")); got != "" {
		t.Errorf("with a time beside the role, which is refused, it says %q", got)
	}
	if got := overTheBoxes(inBox(t, onAnswering(t, id), roleInput, "nobody's")); got != "" {
		t.Errorf("of a role that does not exist it says %q", got)
	}
}

// Nothing is added to a form that lets nothing else on, and what comes to wait while it is
// open is said as soon as the queue is read.
func TestTheFormFollowsTheQueue(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	id := parkWith(t, "note.add", map[string]any{"title": "first"})
	parkOn(t, "note.rm", "2")
	form := onAnswering(t, id)
	if got := overTheBoxes(form); got != "" {
		t.Errorf("with nothing else to let on it says %q", got)
	}
	later := parkWith(t, "note.add", map[string]any{"title": "second"})
	if got := overTheBoxes(lookedAgain(t, form)); !strings.Contains(got, later) {
		t.Errorf("once the queue was read it says %q, want %s", got, later)
	}
}

// The form of a grant says it for what is typed: the capability, the record, the number of uses
// and the pace, and that of a refused call for the terms it asks for.
func TestTheFormOfAGrantSaysWhichCallsGoOn(t *testing.T) {
	log := theLog(t, agentlog.Entry{Cap: "note.rm", Records: []string{"1"}})
	one, two := parkOn(t, "note.rm", "1").Request.ID, parkOn(t, "note.rm", "2").Request.ID
	next, _ := log.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	from := press(t, next.(Model), "a")
	if got, want := overTheBoxes(from), "1 waiting call would go on:\nclaude's note.rm 1 (request "+one+")"; got != want {
		t.Errorf("for a refused call it says\n%s\nwant\n%s\n%s", got, want, asPlain(from))
	}
	if got := overTheBoxes(inBox(t, from, "ttl", "gibberish")); got != "" {
		t.Errorf("for a time that is none it says %q", got)
	}

	form := formOn(t, log, allowCapability, map[string]any{"target": "note.rm", "agent": "claude"})
	if got := overTheBoxes(form); !strings.HasPrefix(got, "2 waiting calls would go on:\n") {
		t.Errorf("for the capability it says\n%s", got)
	}
	if got := overTheBoxes(inBox(t, form, "max-uses", "1")); !strings.HasPrefix(got, "1 of 2 waiting calls would go on, which is all there are uses for:\n") {
		t.Errorf("for one use it says\n%s", got)
	}
	if got := overTheBoxes(formOn(t, log, allowCapability, map[string]any{"target": "note.rm", "agent": "claude", "rate": "1/3s"})); !strings.HasPrefix(got, "1 of 2 waiting calls would go on; 1 more can follow, 1 per 3s:\n") {
		t.Errorf("for a pace it says\n%s", got)
	}
	if got := overTheBoxes(formOn(t, log, allowCapability, map[string]any{"target": "note.rm", "agent": "claude", "scope": "2"})); got != "1 waiting call would go on:\nclaude's note.rm 2 (request "+two+")" {
		t.Errorf("for the record it says\n%s", got)
	}
}

// A role issued by its name says it as the answer to a call does.
func TestTheFormOfARoleSaysWhichCallsGoOn(t *testing.T) {
	opsRole(t)
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	id := parkOn(t, "note.rm", "2").Request.ID
	if got := overTheBoxes(formOn(t, screenOf(t, queueCapability, nil), issueCapability, map[string]any{"role": "ops", "agent": "claude"})); got != "1 waiting call would go on:\nclaude's note.rm 2 (request "+id+")" {
		t.Errorf("it says\n%s", got)
	}
}

// Where the window is too short for the calls beside the boxes, how many they are is said still.
func TestAShortWindowStillSaysHowManyGoOn(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	id := parkWith(t, "note.add", map[string]any{"title": "first"})
	for i := range 4 {
		parkWith(t, "note.add", map[string]any{"title": strings.Repeat("s\u00e9cond ", 20), "at": strconv.Itoa(i)})
	}
	form := onAnswering(t, id)
	if got := overTheBoxes(form); strings.Count(got, "\n") != 4 || strings.Count(got, "\u2026\n") != 3 || !strings.HasSuffix(got, "\nand 1 more") {
		t.Errorf("at 80x24 it says\n%s\nwant three of the calls, each cut to a row and said to be, and that there is 1 more", got)
	}
	for _, row := range form.goesOnRows(formWidth(80), 0) {
		if n := textclean.Cells(ansi.Strip(row)); n > formWidth(80) {
			t.Errorf("a terminal can draw this row over %d cells, more than the %d it has:\n%s", n, formWidth(80), row)
		}
	}
	short, _ := form.Update(tea.WindowSizeMsg{Width: 80, Height: 13})
	if got := overTheBoxes(short.(Model)); got != "4 other waiting calls would go on" {
		t.Errorf("at 80x13 it says\n%s\n%s", got, asPlain(short.(Model)))
	}
}

// What goes on stands beside the lines of a refused call, all of which have to be in view, so the
// room for the form is measured with it: one that opened without would be refused as it is sent.
func TestAFormThatOpensHasTheRoomForWhatGoesOn(t *testing.T) {
	log := theLog(t, agentlog.Entry{Cap: "note.rm", Records: []string{"1"}})
	parkOn(t, "note.rm", "1")
	opened := 0
	for height := 10; height <= 24; height++ {
		window, _ := log.Update(tea.WindowSizeMsg{Width: 80, Height: height})
		form := press(t, window.(Model), "a")
		if form.mode != modeForm {
			continue
		}
		opened++
		if !form.shownFits() || !strings.Contains(overTheBoxes(form), "1 waiting call would go on") {
			t.Errorf("on a window of %d rows it opened without the room:\n%s", height, asPlain(form))
		}
	}
	if opened == 0 || opened == 15 {
		t.Errorf("the form opened in %d of the 15 windows, want the taller ones", opened)
	}
}

// A call that should have gone on and still waits is on a page with what to do, since the footer
// that a receipt goes to holds one line. The looks that find it are the run's and not the
// screen's, which draws and takes keys meanwhile.
func TestACallThatStaysOpensTheAnswerAsAPage(t *testing.T) {
	now := time.Now()
	synctest.Test(t, func(t *testing.T) {
		// A test before this one can have left a reader of the queue behind, on the real clock: to it
		// a call of the year this one starts in is long past its time, and is swept.
		time.Sleep(time.Until(now))
		t.Setenv("RTA_DATA_DIR", t.TempDir())
		id := parkWith(t, "note.add", map[string]any{"title": "first"})
		stays := parkWith(t, "note.add", map[string]any{"title": "second"})
		form := onAnswering(t, id)
		began := time.Now()
		next, _ := form.Update(pressFor("ctrl+s"))
		if running := next.(Model); running.mode != modeRunning || time.Since(began) != 0 {
			t.Fatalf("sending it left %v after %s, want a run", running.mode, time.Since(began))
		}
		c, base := mustCap(t, form.reg, approveCapability), form.form.values()
		v, err := c.Run(t.Context(), plugin.NewRequest(base, false, false).WithSurface(plugin.SurfaceTUI))
		if err != nil {
			t.Fatal(err)
		}
		running := next.(Model)
		answered, _ := running.Update(resultMsg{cap: c, view: v, seq: running.runSeq})
		page := strings.Join(strings.Fields(strings.ReplaceAll(asPlain(answered.(Model)), "\u2502", " ")), " ")
		for _, want := range []string{"1 other call should have gone on with this and still waits", stays, "reconnect the client that asked", "rta doctor"} {
			if !strings.Contains(page, want) {
				t.Errorf("the page does not say %q:\n%s", want, asPlain(answered.(Model)))
			}
		}
	})
}
