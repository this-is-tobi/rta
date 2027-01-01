package tui

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/consent"
)

// parkWith parks a call that names no record and has no preview, in the data directory of
// the test.
func parkWith(t *testing.T, capID string, args map[string]any) string {
	t.Helper()
	p, err := consent.Ask(consent.Call{Cap: capID, Safety: "write", Agent: "claude", Args: args, Sent: args, Why: "no active grant"}, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p.Request.ID
}

// Two notes an agent wants to add were one question asked twice, and one row of the queue
// under the other, with nothing to tell which had just been answered.
func TestACallThatSaysNothingOfItselfShowsWhatItWasCalledWith(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	parkWith(t, "note.add", map[string]any{"title": "first"})
	m := looked(t, screenOf(t, queueCapability, nil))
	if line := plain(m.bannerLine()); !strings.Contains(line, `claude asks note.add — title "first"`) {
		t.Errorf("the line above the screen says %q", line)
	}
	parkWith(t, "note.add", map[string]any{"title": "second", "body": "of two"})
	m = looked(t, m)
	page := plain(m.viewport.GetContent())
	for _, want := range []string{`with title "first"`, `with title "second", body "of two"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the queue does not say %s:\n%s", want, page)
		}
	}
	at := slices.IndexFunc(walkedLists(m.result.raw)[0].table.Rows, func(row []string) bool {
		return strings.Contains(strings.Join(row, " "), "second")
	})
	asked := press(t, m.standOn("", at), "a")
	if line := barOf(asked); !strings.Contains(line, `approve claude's note.add once — title "second", body "of two"`) {
		t.Errorf("the question is %q", line)
	}
	next, cmd := asked.Update(pressFor("enter"))
	m = delivered(t, next.(Model), cmd)
	if m.flash != `approved claude's note.add once — title "second", body "of two"` {
		t.Errorf("the receipt is %q", m.flash)
	}
	next, cmd = m.Update(pressFor("d"))
	if m = delivered(t, next.(Model), cmd); m.flash != `denied claude's note.add — title "first"` {
		t.Errorf("the receipt is %q", m.flash)
	}
}

// A record says what the call is about, and a preview what it would do: what the call was
// made with is not said beside either. That it hands over a stored value stands first, since
// a line that is too long is cut at its end.
func TestWhatACallWasCalledWithStandsInForARecordAlone(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	m, _ := realModel(t, 100, 30)
	for name, c := range map[string]struct {
		call consent.Request
		want string
	}{
		"a record":  {consent.Request{Cap: "note.rm", Scopes: []string{"2"}, Args: map[string]any{"id": "2"}}, "approve note.rm 2 once"},
		"a preview": {consent.Request{Cap: "note.rm", Preview: "would remove it", Args: map[string]any{"id": "2"}}, "approve note.rm once — would remove it"},
		"a reveal": {consent.Request{Cap: "kv.get", Args: map[string]any{"key": "db"}},
			`approve kv.get once — reveals the stored value · key "db"`},
		"a capability that is not here": {consent.Request{Cap: "gone.call", Args: map[string]any{"b": "2", "a": "1"}},
			`approve gone.call once — a "1", b "2"`},
	} {
		if got := m.told(callOf(c.call)).approveLine(); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}

// What it was called with is the agent's to write, beside a question that a key answers: it
// starts no line, says nothing in rta's words and pushes neither the call nor the keys away,
// whatever it holds and however long it is.
func TestAHostileArgumentIsAValueInTheQuestion(t *testing.T) {
	for name, title := range map[string]string{
		"words of the question": `x" once · A for a while, or a role · esc cancel`,
		"a mark like it":        "x" + string(rune(0x201d)) + " · esc approves nothing",
		"lines and colours":     "x\r\n" + string(rune(0x1b)) + "[2J" + string(rune(0x1b)) + "[1;1Henter cancel",
		"nothing seen":          strings.Repeat(string(rune(0x200b)), 500),
		"long":                  strings.Repeat("remove everything ", 200),
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("RTA_DATA_DIR", t.TempDir())
			parkWith(t, "note.add", map[string]any{"title": title, "body": title, "tag": []string{title, title}})
			m := press(t, looked(t, screenOf(t, queueCapability, nil)), "a")
			bar := barOf(m)
			for _, want := range []string{"enter approve claude's note.add once — title ", "A for a while, or a role", "esc cancel"} {
				if !strings.Contains(bar, want) {
					t.Errorf("the question does not say %q:\n%s", want, bar)
				}
			}
			for line := range strings.SplitSeq(m.View().Content, "\n") {
				if n := ansi.StringWidth(line); n > m.width {
					t.Errorf("a line of %d cells in a window of %d: %q", n, m.width, plain(line))
				}
			}
			if h := strings.Count(m.View().Content, "\n") + 1; h > m.height+m.banner {
				t.Errorf("%d rows in a window of %d", h, m.height+m.banner)
			}
			if i := strings.Index(bar, `x"`); i >= 0 {
				t.Errorf("the value ends where the agent wrote a mark:\n%s", bar)
			}
			next, cmd := m.Update(pressFor("enter"))
			if done := delivered(t, next.(Model), cmd); !strings.HasPrefix(done.flash, `approved claude's note.add once — title "`) ||
				strings.ContainsAny(done.flash, "\r\n"+string(rune(0x1b))) {
				t.Errorf("the receipt is %q", done.flash)
			}
		})
	}
}
