package tui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/internal/consent"
)

// sentTimes makes the parked call id one of n identical ones, as the server that
// parked it writes it once they have joined the question.
func sentTimes(t *testing.T, id string, n int) {
	t.Helper()
	r, ok := consent.Find(id)
	if !ok {
		t.Fatalf("no call %s is waiting", id)
	}
	r.Calls = n
	body, err := json.Marshal(r)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(consent.Dir(), id+".request.json"), body, 0o600); err != nil {
		t.Fatal(err)
	}
}

// A yes to one row is one call of the several it stands for, and the person reads
// that where they say it: on the queue, on the call's page, and beside the key that
// approves.
func TestAnAnswerSaysHowManyIdenticalCallsItIsTo(t *testing.T) {
	id := parkCall(t, "note.rm", "2", "would remove note 2: third note")
	const said = "one of 3 identical calls"
	if bar := barOf(press(t, screenOf(t, "agent.pending", nil), "a")); strings.Contains(bar, "identical") {
		t.Fatalf("a call sent once is said to be several:\n%s", bar)
	}
	sentTimes(t, id, 3)
	queue := screenOf(t, "agent.pending", nil)
	page := screenOf(t, "agent.show", map[string]any{"id": id})
	for name, screen := range map[string]Model{"the queue": queue, "the page": page} {
		small, _ := screen.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
		if shown := plain(small.(Model).View().Content); !strings.Contains(shown, "3") || !strings.Contains(shown, "identical calls") {
			t.Errorf("%s does not say there are three of the call:\n%s", name, shown)
		}
		if bar := barOf(press(t, small.(Model), "a")); !strings.Contains(bar, said) {
			t.Errorf("%s: the confirmation lacks %q:\n%s", name, said, bar)
		}
	}
}

// The agent raises the number by sending the call again, so nothing the person
// needs gives way to it: the call and the keys are the ones of a call sent once, and
// what does not fit is the number.
func TestTheNumberOfIdenticalCallsTakesTheRoomOfNothing(t *testing.T) {
	id := parkCall(t, "note.rm", "2", "would remove note 2: third note, "+strings.Repeat("and more ", 20))
	bars := func() map[int]string {
		out := map[int]string{}
		for _, width := range []int{36, 40, 60, 80, 120} {
			sized, _ := screenOf(t, "agent.pending", nil).Update(tea.WindowSizeMsg{Width: width, Height: 24})
			out[width] = barOf(press(t, sized.(Model), "a"))
		}
		return out
	}
	once := bars()
	sentTimes(t, id, 1<<40)
	for width, bar := range bars() {
		for line := range strings.Lines(bar) {
			if got := lipgloss.Width(strings.TrimRight(line, "\n")); got > width {
				t.Errorf("at %d columns the confirmation is %d cells wide: %q", width, got, line)
			}
		}
		if without := strings.Replace(bar, "● one of 99+ identical calls · ", "", 1); without != once[width] {
			t.Errorf("at %d columns the number changed the confirmation from\n%s\nto\n%s", width, once[width], bar)
		}
	}
	if !strings.Contains(bars()[80], "one of 99+ identical calls") {
		t.Error("the number is not said in the room 80 columns have for it")
	}
}

// Sending the call again while the person reads must not take the answer away from
// them: it is the same call, and enter approves one of it.
func TestAnotherIdenticalCallDoesNotUndoAnArmedAnswer(t *testing.T) {
	id := parkCall(t, "note.rm", "2", "would remove note 2: third note")
	armed := press(t, screenOf(t, "agent.pending", nil), "a")
	sentTimes(t, id, 2)
	if done := press(t, armed, "enter"); done.armed != nil || strings.Contains(done.flash, "changed after it was shown") {
		t.Fatalf("the answer was refused because the call was sent again: %q", done.flash)
	}
}
