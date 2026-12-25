package tui

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	rtagrant "github.com/this-is-tobi/rta/builtin/grant"
	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/guard"
	"github.com/this-is-tobi/rta/internal/textclean"
)

// theLog puts calls on a record of the test's own, those with no outcome as refused for
// want of a grant, and opens the list of them with the cursor on the first.
func theLog(t *testing.T, calls ...agentlog.Entry) Model {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("RTA_CONFIG", filepath.Join(dir, "config.yaml"))
	t.Setenv("RTA_DATA_DIR", dir)
	recordCalls(t, calls...)
	return onLogRow(screenOf(t, "agent.log", nil), 0)
}

func recordCalls(t *testing.T, calls ...agentlog.Entry) {
	t.Helper()
	for _, e := range calls {
		if e.Outcome == "" {
			e.Outcome, e.Auth, e.Code = agentlog.Refused, agentlog.Blocked, "core.grant.required"
		}
		if e.Agent == "" {
			e.Agent = "claude"
		}
		e.At = time.Now()
		if err := agentlog.Append(e); err != nil {
			t.Fatal(err)
		}
	}
}

func onLogRow(m Model, row int) Model {
	m.goTo(row)
	m.renderResult()
	return m
}

// inBox is the form with text typed in the box of that name.
func inBox(t *testing.T, form Model, name, text string) Model {
	t.Helper()
	if !form.form.focusField(name) {
		t.Fatalf("the form has no box for %s", name)
	}
	return typed(t, form, text)
}

func asPlain(m Model) string { return ansi.Strip(m.View().Content) }

// The grant that a refused call lacked was typed out again from the row that named it. The
// key fills it in from the call, says over the boxes all that sending it lets through, and
// issues nothing until it is sent.
func TestAOnARefusedCallShowsTheGrantItLackedAndIssuesItWhenSent(t *testing.T) {
	log := theLog(t, agentlog.Entry{Cap: "kv.get", Records: []string{"prod/db-password"}})
	if bar := plainFooter(log); !strings.Contains(bar, "a allow") {
		t.Errorf("the bar does not teach the key: %s", bar)
	}
	form := press(t, log, "a")
	if form.mode != modeForm || form.current.ID != allowCapability {
		t.Fatalf("a left %v on %q with %q, want the form that issues a grant", form.mode, form.current.ID, form.flashBad)
	}
	if got, want := slices.Sorted(maps.Keys(formFields(form))), []string{"max-uses", "note", "rate", "ttl"}; !slices.Equal(got, want) {
		t.Errorf("the form asks %q, want only what the call cannot say: %q", got, want)
	}
	screen := asPlain(form)
	for _, want := range []string{"allow claude kv.get on prod/db-password", "would let claude call kv.get on prod/db-password",
		"asked by call 1, ", "and refused: no grant"} {
		if !strings.Contains(screen, want) {
			t.Errorf("the form does not say %q:\n%s", want, screen)
		}
	}
	if held := grantsHeld(t); len(held) != 0 {
		t.Fatalf("a issued %+v; the form has to be sent first", held)
	}
	after := pump(t, form, pressFor("ctrl+s"))
	held := grantsHeld(t)
	if len(held) != 1 || held[0].Target != "kv.get" || held[0].Scope != "prod/db-password" || held[0].Agent != "claude" || held[0].Profile != "" {
		t.Fatalf("the form issued %+v, want the one grant it showed", held)
	}
	if after.mode != modeResult || after.current.ID != "agent.log" || !strings.Contains(after.flash, "claude may call kv.get on prod/db-password for 15m") {
		t.Errorf("sending it left %v on %q saying %q, want the list again and what stands", after.mode, after.current.ID, after.flash)
	}
}

// The page of the call has the key too, and reads the call's number off itself.
func TestAOnThePageOfARefusedCallIsTheSameForm(t *testing.T) {
	theLog(t, agentlog.Entry{Cap: "note.rm", Records: []string{"1"}}, agentlog.Entry{Cap: "kv.get", Records: []string{"wifi"}})
	page := screenOf(t, "agent.log", map[string]any{"seq": 2})
	if bar := plainFooter(page); !strings.Contains(bar, "a allow") {
		t.Errorf("the page does not teach the key: %s", bar)
	}
	form := press(t, page, "a")
	if form.mode != modeForm || !strings.Contains(asPlain(form), "would let claude call kv.get on wifi") {
		t.Fatalf("a left %v with %q, want the form of the call the page is about", form.mode, form.flashBad)
	}
	pump(t, form, pressFor("ctrl+s"))
	if held := grantsHeld(t); len(held) != 1 || held[0].Target != "kv.get" || held[0].Scope != "wifi" {
		t.Errorf("the page issued %+v", held)
	}
}

// The key is taught on a call that lacked a grant and on no other, and pressed on another
// it says what became of that one and opens nothing.
func TestAIsTaughtOnTheCallsThatLackedAGrantAlone(t *testing.T) {
	log := theLog(t,
		agentlog.Entry{Cap: "kv.get", Records: []string{"wifi"}},
		agentlog.Entry{Cap: "kv.list", Outcome: agentlog.Ran, Auth: agentlog.Open},
		agentlog.Entry{Cap: "kv.get", Records: []string{"wifi"}, Outcome: agentlog.Refused, Auth: agentlog.Denied, Code: "core.consent.declined"},
		agentlog.Entry{Cap: "kv.get", Records: []string{"wifi"}, Outcome: agentlog.Refused, Auth: agentlog.Blocked, Code: "core.lock.agent"},
	)
	for row, want := range []string{"", "ran, so no grant was missing", "was put to you and declined", "was refused by a lock"} {
		for name, on := range map[string]Model{
			"the list":        onLogRow(log, row),
			"the detail list": onLogRow(screenOf(t, "agent.log", map[string]any{"detail": true}), row),
			"the page":        screenOf(t, "agent.log", map[string]any{"seq": row + 1}),
			"the detail page": screenOf(t, "agent.log", map[string]any{"seq": row + 1, "detail": true}),
		} {
			if taught := strings.Contains(plainFooter(on), "a allow"); taught != (want == "") {
				t.Errorf("%s of call %d teaches the key: %v", name, row+1, taught)
			}
			got := press(t, on, "a")
			if want == "" {
				if got.mode != modeForm {
					t.Errorf("a on %s of call %d left %v with %q", name, row+1, got.mode, got.flashBad)
				}
			} else if got.mode != modeResult || got.current.ID != "agent.log" || !strings.Contains(got.flashBad, want) {
				t.Errorf("a on %s of call %d left %v on %q with %q, want why: %s", name, row+1, got.mode, got.current.ID, got.flashBad, want)
			}
		}
	}
}

// A record that names more than itself, or that the log keeps masked, is not granted by its
// number. The page says so and what to type, and the form behind it holds the names that
// are whole and will not go without a record, since a box left empty is every record.
func TestARecordThatIsNotOneIsGoneOnWithByHand(t *testing.T) {
	masked := "https://user:" + textclean.Masked + "@example.test/a"
	for name, c := range map[string]struct {
		call  agentlog.Entry
		code  string
		scope string
	}{
		"a folder": {agentlog.Entry{Cap: "kv.get", Records: []string{"prod/"}}, "grant.answer.folder", "prod/"},
		"masked":   {agentlog.Entry{Cap: "http.post", Records: []string{masked}}, "grant.from.masked", ""},
	} {
		t.Run(name, func(t *testing.T) {
			page := press(t, theLog(t, c.call), "a")
			if page.mode != modeResult || page.result.err == nil || page.result.err.Code != c.code {
				t.Fatalf("a left %v with %+v, want %s", page.mode, page.result.err, c.code)
			}
			if text := asPlain(page); !strings.Contains(text, "grant.allow "+"target="+c.call.Cap) {
				t.Errorf("the page does not say what to type:\n%s", text)
			}
			if bar := plainFooter(page); !strings.Contains(bar, "e edit inputs") {
				t.Errorf("the page does not teach the key that goes on: %s", bar)
			}
			if back := pump(t, page, pressFor("esc")); back.mode != modeResult || back.current.ID != "agent.log" {
				t.Errorf("esc left %v on %q, want the list the key was pressed on", back.mode, back.current.ID)
			}
			form := press(t, page, "e")
			if form.mode != modeForm {
				t.Fatalf("e left %v", form.mode)
			}
			if got := form.form.textOf("target"); got != c.call.Cap || form.form.textOf("agent") != "claude" || form.form.textOf("scope") != c.scope {
				t.Errorf("the form holds %q for %q on %q", got, form.form.textOf("agent"), form.form.textOf("scope"))
			}
			if c.scope != "" {
				return
			}
			sent := pump(t, form, pressFor("ctrl+s"))
			if held := grantsHeld(t); len(held) != 0 || sent.mode != modeForm {
				t.Errorf("an empty record was sent, left %v and issued %+v", sent.mode, held)
			}
		})
	}
}

// The line that is left off could be the one that says how wide the grant is, so a window
// with no room for all of them opens no form.
func TestAWindowTooShortForTheWholeOfItOpensNothing(t *testing.T) {
	log := theLog(t, agentlog.Entry{Cap: "kv.get", Records: []string{"wifi"}})
	short, _ := log.Update(tea.WindowSizeMsg{Width: 80, Height: 10})
	got := press(t, short.(Model), "a")
	if got.mode != modeResult || got.current.ID != "agent.log" || !strings.Contains(got.flashBad, "too short") ||
		!strings.Contains(got.flashBad, "rta grant allow --from 1") {
		t.Errorf("a left %v on %q with %q", got.mode, got.current.ID, got.flashBad)
	}
	// At the size of the smallest terminal most people have, it opens, with its boxes.
	usual, _ := log.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	form := press(t, usual.(Model), "a")
	screen := asPlain(form)
	if form.mode != modeForm || !strings.Contains(screen, "would let claude call kv.get on wifi") || !strings.Contains(screen, "note      >") {
		t.Errorf("at 80x24 the form is:\n%s", screen)
	}
	// And at every height it opens in, the lines and the box in hand share the window, with
	// as many boxes as it can have and what they are for on two rows.
	if _, verr := guard.Enable("a passphrase for the test"); verr != nil {
		t.Fatal(verr)
	}
	opened := 0
	for height := 10; height <= 24; height++ {
		window, _ := log.Update(tea.WindowSizeMsg{Width: 44, Height: height})
		form := press(t, window.(Model), "a")
		if form.mode != modeForm {
			continue
		}
		opened++
		screen := asPlain(form)
		if n := strings.Count(screen, "\n") + 1; n > height || !strings.Contains(screen, "would let claude call kv.get on wifi") ||
			!strings.Contains(screen, "how long it lasts") || !strings.Contains(screen, "esc cancel") {
			t.Errorf("on a window of %d rows the form is %d:\n%s", height, n, screen)
		}
		if !strings.Contains(screen, "passphrase  >") && !strings.Contains(screen, " more ") {
			t.Errorf("on a window of %d rows the form leaves boxes out and does not say so:\n%s", height, screen)
		}
		if last := asPlain(inBox(t, form, guard.PassphraseField.Name, "typed")); !strings.Contains(last, "> *****") {
			t.Errorf("on a window of %d rows the last box is written in out of sight:\n%s", height, last)
		}
	}
	if opened < 2 {
		t.Errorf("the form opened at %d of the heights up to 24", opened)
	}
}

// raised is a letter under marks a terminal may draw on the letter they follow or beside it,
// so that all of them take one cell on the first and one each on the second. The name before
// it is short enough for the letter to be in the title of the form.
func raised(mark rune, marks int) string {
	return "https://a.t/#" + string(rune(0x0e01)) + strings.Repeat(string(mark), marks)
}

// Terminals do not agree on how wide a letter is under its marks. A record of one letter and
// a window's worth of them was a single cell to the form, which opened on it and was drawn
// over more rows than the window has, with what the grant lets through gone off its top.
func TestTheFormCountsTheRowsOfTheWidestReading(t *testing.T) {
	for name, mark := range map[string]rune{
		"a vowel some terminals draw beside its letter": 0x0e33, "a mark newer than a terminal's tables": 0x1ab0,
	} {
		t.Run(name, func(t *testing.T) {
			sized := func(marks int) Model {
				log := theLog(t, agentlog.Entry{Cap: "http.post", Records: []string{raised(mark, marks)}})
				window, _ := log.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
				return press(t, window.(Model), "a")
			}
			if form := sized(1500); form.mode != modeResult || !strings.Contains(form.flashBad, "too short") {
				t.Fatalf("on a record of more cells than the window has, a left %v with %q", form.mode, form.flashBad)
			}
			form := sized(200)
			if form.mode != modeForm {
				t.Fatalf("on a record of three rows a left %v with %q", form.mode, form.flashBad)
			}
			rows := strings.Split(asPlain(form), "\n")
			if len(rows) > 24 {
				t.Errorf("the form is %d rows of 24", len(rows))
			}
			for i, row := range rows {
				if cells := textclean.FramedCells(row); cells > 80 {
					t.Errorf("row %d takes %d cells of 80 where each mark takes one:\n%s", i+1, cells, row)
				}
			}
			if first := strings.Trim(rows[1], "│ "); first != "" {
				t.Errorf("under the title the form says a part of what is over its boxes: %q", first)
			}
			if whole := strings.Count(asPlain(form), string(mark)); whole < 200 {
				t.Errorf("%d of the 200 marks are on the screen", whole)
			}
			// A window that is as tall and narrower has more rows to show, and not the room.
			narrow, _ := form.Update(tea.WindowSizeMsg{Width: 30, Height: 24})
			if sent := pump(t, narrow.(Model), pressFor("ctrl+s")); len(grantsHeld(t)) != 0 || !strings.Contains(sent.flashBad, "too short") {
				t.Errorf("sent from 30 columns it left %v with %q and %+v", sent.mode, sent.flashBad, grantsHeld(t))
			}
		})
	}
}

// The spaces in a name are the agent's to choose, and enough of them put its own words where
// a line of the form begins. A row that goes on says so in front of them.
func TestARowOverTheBoxesThatGoesOnIsMarked(t *testing.T) {
	const fake = "note: this grants nothing"
	for term, mark := range map[string]string{"xterm-256color": "  │ ", "linux": "  | "} {
		t.Setenv("TERM", term)
		// A row over the boxes has 74 cells, less what the first one says of its own.
		pad := 74 - len(`would let claude call kv.get on "wifi`)
		log := theLog(t, agentlog.Entry{Cap: "kv.get", Records: []string{"wifi" + strings.Repeat(" ", pad) + fake}})
		window, _ := log.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
		form := press(t, window.(Model), "a")
		if form.mode != modeForm {
			t.Fatalf("a left %v with %q", form.mode, form.flashBad)
		}
		rows := strings.Split(asPlain(form), "\n")
		if !slices.ContainsFunc(rows, func(row string) bool { return strings.HasPrefix(row, "│ "+mark+fake) }) {
			t.Errorf("under TERM=%s the words of the record are no row that goes on:\n%s", term, strings.Join(rows, "\n"))
		}
	}
}

// Whatever was on the screen when the form opened, a line that a smaller window hides is
// one that nobody reads before they send it. The answers wait for the window to be tall
// enough again.
func TestAWindowMadeShorterIssuesNothingUntilItIsTallEnoughAgain(t *testing.T) {
	log := theLog(t, agentlog.Entry{Cap: "kv.get", Records: []string{""}})
	sized := func(m Model, height int) Model {
		next, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: height})
		return next.(Model)
	}
	const whole = "name one to allow only that"
	small := func() Model {
		form := inBox(t, press(t, sized(log, 24), "a"), "ttl", "5m")
		if !strings.Contains(asPlain(form), whole) {
			t.Fatalf("at 80x24 the form is:\n%s", asPlain(form))
		}
		form = sized(form, 8)
		if strings.Contains(asPlain(form), whole) {
			t.Fatalf("eight rows show all of it, and there is nothing to test:\n%s", asPlain(form))
		}
		return form
	}
	for name, sent := range map[string]Model{
		"ctrl+s":                pump(t, small(), pressFor("ctrl+s")),
		"enter on the last box": pump(t, inBox(t, small(), "note", "why"), pressFor("enter")),
	} {
		if held := grantsHeld(t); len(held) != 0 {
			t.Fatalf("%s issued %+v from a window that does not show it whole", name, held)
		}
		if sent.mode != modeForm || !strings.Contains(sent.flashBad, "too short") || !strings.Contains(sent.flashBad, "rta grant allow --from 1") {
			t.Fatalf("%s left %v with %q", name, sent.mode, sent.flashBad)
		}
		if again := sized(sent, 24); !strings.Contains(asPlain(again), whole) || again.form.textOf("ttl") != "5m" {
			t.Errorf("%s, and in the window it was the form is:\n%s", name, asPlain(again))
		}
	}
	pump(t, sized(pump(t, small(), pressFor("ctrl+s")), 24), pressFor("ctrl+s"))
	if held := grantsHeld(t); len(held) != 1 || held[0].Scope != "" || held[0].Expires.Sub(held[0].Issued) != 5*time.Minute {
		t.Errorf("in the window it was, the form issued %+v, want the one grant for 5m", held)
	}
}

// A form that opened is one that can be sent, from every box and with whatever its bar says
// there: the bar is a row or two by the box the cursor is in, and the room is the same.
func TestAFormThatOpenedCanBeSentFromEachOfItsBoxes(t *testing.T) {
	for _, width := range []int{44, 60, 80} {
		for height := 10; height <= 24; height++ {
			for _, box := range []string{"ttl", "max-uses", "rate", "note"} {
				log := theLog(t, agentlog.Entry{Cap: "kv.get", Records: []string{"wifi"}})
				window, _ := log.Update(tea.WindowSizeMsg{Width: width, Height: height})
				form := press(t, window.(Model), "a")
				if form.mode != modeForm {
					continue
				}
				if !form.form.focusField(box) {
					t.Fatalf("no box for %s", box)
				}
				if sent := pump(t, form, pressFor("ctrl+s")); len(grantsHeld(t)) != 1 {
					t.Errorf("at %dx%d, sent from %s, nothing was issued: %q", width, height, box, sent.flashBad)
				}
			}
		}
	}
}

// The bar holds one line, and what stands, for whom and until when is said there however
// long the record is.
func TestTheReceiptOfALongRecordIsSaid(t *testing.T) {
	log := theLog(t, agentlog.Entry{Cap: "kv.get", Records: []string{strings.Repeat("team/", 20) + "wifi"}})
	after := pump(t, press(t, log, "a"), pressFor("ctrl+s"))
	if held := grantsHeld(t); len(held) != 1 || !strings.Contains(after.flash, "1 grant issued to claude for 15m") {
		t.Errorf("with %d issued, the bar says %q and %q", len(held), after.flash, after.flashBad)
	}
}

// A call that names two records lacked a grant on each. The title names both, and not the
// "any record" that naming none would be.
func TestACallOnTwoRecordsIsShownWithBoth(t *testing.T) {
	log := theLog(t, agentlog.Entry{Cap: "kv.rename", Records: []string{"old", "new"}})
	form := press(t, log, "a")
	if got, want := form.formAbout(), "allow claude kv.rename on old new"; got != want {
		t.Errorf("the form is about %q, want %q", got, want)
	}
	for _, record := range []string{"old", "new"} {
		if want := "would let claude call kv.rename on " + record; !strings.Contains(asPlain(form), want) {
			t.Errorf("the form does not say %q", want)
		}
	}
	pump(t, form, pressFor("ctrl+s"))
	held := grantsHeld(t)
	if len(held) != 2 || held[0].Scope == held[1].Scope || held[0].Scope == "" || held[1].Scope == "" {
		t.Errorf("the form issued %+v, want a grant on each record", held)
	}
}

// A row of the overview is one record of a call, and the grant is on that one alone.
func TestARowOfTheOverviewIsAllowedOnItsRecordAlone(t *testing.T) {
	page := refusedCalls(t, agentlog.Entry{Cap: "kv.rename", Agent: "claude", Records: []string{"old", "new"}})
	row := inSection(t, page, "Needs your grant", 0)
	at, _ := row.cursorIn(row.result.raw)
	named, _ := cellNamed(at.table, at.table.Rows[at.row], "record")
	pump(t, press(t, row, "a"), pressFor("ctrl+s"))
	if held := grantsHeld(t); len(held) != 1 || held[0].Scope != named {
		t.Errorf("the row on %q issued %+v", named, held)
	}
}

// A record that the row cannot hand back, drawn with no name beside it, would leave the
// call its every record, so the key says so on that row and opens nothing.
func TestARowWhoseRecordCannotBeReadBackAllowsNothing(t *testing.T) {
	page := inSection(t, refusedCalls(t, agentlog.Entry{Cap: "kv.rename", Agent: "claude", Records: []string{"old", "new"}}), "Needs your grant", 0)
	at, _ := page.cursorIn(page.result.raw)
	acts := capActions(page.reg, "agent.overview")
	a := acts[slices.IndexFunc(acts, capAction.allowsCall)]
	opened, _ := page.allowCall(a, map[string]any{"from": 1}, seedGap{column: "Record", escaped: true}, at)
	if got := opened.(Model); got.mode != modeResult || !strings.Contains(got.flashBad, "Record cannot be read back") {
		t.Errorf("the key left %v with %q", got.mode, got.flashBad)
	}
}

// A number typed in the form is nothing anybody read. Sending it shows what it stands for,
// and sending that issues it.
func TestANumberTypedInTheFormIsShownBeforeItIsIssued(t *testing.T) {
	log := theLog(t, agentlog.Entry{Cap: "kv.get", Records: []string{"wifi"}})
	sent := func(boxes map[string]string) Model {
		opened, _ := log.open(mustCap(t, log.reg, allowCapability))
		form := opened.(Model)
		for name, value := range boxes {
			form = inBox(t, form, name, value)
		}
		return pump(t, form, pressFor("ctrl+s"))
	}
	// What does not name the call is refused on its box, and nothing is shown or issued.
	other := sent(map[string]string{"from": "1", "agent": "codex"})
	if other.mode != modeForm || len(other.form.shown) != 0 || !strings.Contains(asPlain(other), "the agent box is codex, and call 1 names claude") {
		t.Errorf("a number beside another agent left %v:\n%s", other.mode, asPlain(other))
	}
	if held := grantsHeld(t); len(held) != 0 {
		t.Errorf("a number beside another agent issued %+v", held)
	}

	shown := sent(map[string]string{"from": "1", "ttl": "5m"})
	if held := grantsHeld(t); len(held) != 0 {
		t.Fatalf("a typed number issued %+v unseen", held)
	}
	if shown.mode != modeForm || !strings.Contains(asPlain(shown), "would let claude call kv.get on wifi") || shown.form.textOf("ttl") != "5m" {
		t.Fatalf("sending a number left %v with %q:\n%s", shown.mode, shown.flashBad, asPlain(shown))
	}
	pump(t, letGo(shown), pressFor("ctrl+s"))
	held := grantsHeld(t)
	if len(held) != 1 || held[0].Scope != "wifi" || held[0].Expires.Sub(held[0].Issued) != 5*time.Minute {
		t.Errorf("sending what was shown issued %+v, want the one grant for 5m", held)
	}
}

// letGo is the shown form of m once the key that opened it has been up for a while.
func letGo(m Model) Model {
	m.form.opener.at = m.form.opener.at.Add(-heldFor)
	return m
}

// **The key that sent a number does not answer what the number stands for.** A terminal
// sends a key that is held down as so many presses of it, and the first of them after the
// form has opened issued a grant that nobody had read a line of.
func TestAKeyHeldDownIssuesNothingUnread(t *testing.T) {
	for _, key := range []string{"ctrl+s", "enter"} {
		t.Run(key, func(t *testing.T) {
			log := theLog(t, agentlog.Entry{Cap: "kv.get", Records: []string{"wifi"}})
			opened, _ := log.open(mustCap(t, log.reg, allowCapability))
			form := inBox(t, opened.(Model), "from", "1")
			for range 40 {
				form = pump(t, form, pressFor(key))
			}
			if held := grantsHeld(t); len(held) != 0 {
				t.Fatalf("%s held down issued %+v", key, held)
			}
			if form.mode != modeForm || len(form.form.shown) == 0 || !strings.Contains(form.flashBad, "nothing is allowed yet") {
				t.Fatalf("%s held down left %v with %q:\n%s", key, form.mode, form.flashBad, asPlain(form))
			}
			if key != "ctrl+s" {
				// The key is a press again as soon as it is not that one held on.
				was := form.form.layout.focused(form.form.form)
				form = pump(t, letGo(form), pressFor(key))
				if at := form.form.layout.focused(form.form.form); at == was {
					t.Errorf("%s, pressed after a while, moved nothing from %v", key, at)
				}
			}
			pump(t, pump(t, form, pressFor("down")), pressFor("ctrl+s"))
			if held := grantsHeld(t); len(held) != 1 {
				t.Errorf("sent after another key, the form issued %+v", held)
			}
		})
	}
}

// A key is held for as long as it goes on coming, and let go of by another one or by a while
// without it.
func TestAKeyIsHeldUntilItStopsComing(t *testing.T) {
	now := time.Now()
	form := &capForm{opener: keyPress{key: "ctrl+s", at: now}}
	for range 5 {
		now = now.Add(heldFor * 3 / 4)
		if !form.stillDown("ctrl+s", now) {
			t.Fatal("a key that went on coming was taken for another press of it")
		}
	}
	if form.stillDown("ctrl+s", now.Add(heldFor)) {
		t.Error("a key pressed after a while is held still")
	}
	form.opener = keyPress{key: "ctrl+s", at: now}
	if form.stillDown("down", now) || form.stillDown("ctrl+s", now) {
		t.Error("a key pressed after another one is held still")
	}
}

// `r` on the receipt of a number shows the call again and runs nothing: the grant that was
// issued for it may have run out or been revoked since.
func TestRunningANumberAgainShowsItAgain(t *testing.T) {
	log := theLog(t, agentlog.Entry{Cap: "kv.get", Records: []string{"wifi"}})
	opened, _ := log.open(mustCap(t, log.reg, allowCapability))
	shown := pump(t, inBox(t, opened.(Model), "from", "1"), pressFor("ctrl+s"))
	receipt := pump(t, letGo(shown), pressFor("ctrl+s"))
	if held := grantsHeld(t); len(held) != 1 || receipt.mode != modeResult {
		t.Fatalf("the form left %v and %+v", receipt.mode, held)
	}
	// While it stands there is nothing to show, and the boxes say so when they are sent.
	standing := pump(t, pump(t, receipt, pressFor("r")), pressFor("ctrl+s"))
	if standing.mode != modeForm || !strings.Contains(asPlain(standing), "nothing to issue for call 1") {
		t.Errorf("a call whose grant stands is answered:\n%s", asPlain(standing))
	}
	for _, key := range []string{"r", "e"} {
		if verr := grant.Save(nil); verr != nil {
			t.Fatal(verr)
		}
		again := pump(t, receipt, pressFor(key))
		if held := grantsHeld(t); len(held) != 0 {
			t.Fatalf("%s issued %+v", key, held)
		}
		if again.mode != modeForm || !strings.Contains(asPlain(again), "would let claude call kv.get on wifi") {
			t.Fatalf("%s left %v:\n%s", key, again.mode, asPlain(again))
		}
		if back := pump(t, again, pressFor("esc")); back.mode != modeResult {
			t.Errorf("esc on it leads to %v, want the receipt", back.mode)
		}
		pump(t, again, pressFor("ctrl+s"))
		if held := grantsHeld(t); len(held) != 1 {
			t.Errorf("sent, it issued %+v", held)
		}
	}
}

// What is issued is what was on the screen: a connection edited while the form was open is
// another grant than the one that was read.
func TestAGrantThatReadsDifferentlyThanItWasShownIsNotIssued(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	t.Setenv("RTA_CONFIG", path)
	t.Setenv("RTA_DATA_DIR", dir)
	connection := func(url string) {
		text := fmt.Sprintf("profiles:\n  prod:\n    active: true\n    plugins:\n      http:\n        set:\n          url: %s\n", url)
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	connection("https://one.example.test")
	if _, err := config.Load(); err != nil {
		t.Fatal(err)
	}
	recordCalls(t, agentlog.Entry{Cap: "http.post", Records: []string{"https://one.example.test"}, Profile: "prod"})
	form := press(t, onLogRow(screenOf(t, "agent.log", nil), 0), "a")
	if form.mode != modeForm || !strings.Contains(asPlain(form), "prod is url=https://one.example.test") {
		t.Fatalf("the form of a call through a profile is %v with %q and does not say where it leads:\n%s", form.mode, form.flashBad, asPlain(form))
	}
	connection("https://two.example.test")
	after := pump(t, form, pressFor("ctrl+s"))
	if held := grantsHeld(t); len(held) != 0 {
		t.Fatalf("the grant for another connection than was shown was issued: %+v", held)
	}
	if after.result.err == nil || after.result.err.Code != "grant.from.changed" {
		t.Errorf("sending it left %v with %+v, want what changed", after.mode, after.result.err)
	}
	again := pump(t, after, pressFor("r"))
	if held := grantsHeld(t); len(held) != 0 || again.mode != modeForm || !strings.Contains(asPlain(again), "prod is url=https://two.example.test") {
		t.Errorf("r on what changed issued %+v and left %v:\n%s", held, again.mode, asPlain(again))
	}
}

// A refused answer brings the form back with what it lets through still over its boxes, and
// a click lands on the box under it and not on the one so many rows further down.
func TestWhatIsBeingAllowedStaysOverTheBoxes(t *testing.T) {
	form := press(t, theLog(t, agentlog.Entry{Cap: "kv.get", Records: []string{"wifi"}}), "a")
	again := pump(t, inBox(t, form, "rate", "often"), pressFor("ctrl+s"))
	screen := asPlain(again)
	if again.mode != modeForm || !strings.Contains(screen, "would let claude call kv.get on wifi") {
		t.Fatalf("a refused pace left %v:\n%s", again.mode, screen)
	}
	if held := grantsHeld(t); len(held) != 0 {
		t.Fatalf("a refused pace issued %+v", held)
	}
	row := slices.IndexFunc(strings.Split(screen, "\n"), func(line string) bool { return strings.Contains(line, "max-uses") })
	clicked, _ := again.Update(tea.MouseClickMsg{X: 6, Y: row, Button: tea.MouseLeft})
	if name, _ := clicked.(Model).focusedInput(); name != "max-uses" {
		t.Errorf("a click on the row of max-uses put the cursor in %q", name)
	}
}

// The guard's passphrase is asked here as for every other grant, and a grant that it did
// not sign is not issued.
func TestTheGrantOfARefusedCallIsStillTheGuards(t *testing.T) {
	log := theLog(t, agentlog.Entry{Cap: "kv.get", Records: []string{"wifi"}})
	if _, verr := guard.Enable("a passphrase for the test"); verr != nil {
		t.Fatal(verr)
	}
	form := press(t, log, "a")
	if !formFields(form)[guard.PassphraseField.Name] {
		t.Fatalf("the guard is on and the form does not ask for its passphrase: %v", formFields(form))
	}
	pump(t, form, pressFor("ctrl+s"))
	if held := grantsHeld(t); len(held) != 0 {
		t.Errorf("a grant was issued with no passphrase: %+v", held)
	}
}

// A call the record keeps in a file that does not verify is no basis for a grant, and the
// form that is filled from nothing holds nothing of what it says.
func TestNothingIsAllowedFromARecordThatDoesNotVerify(t *testing.T) {
	log := theLog(t, agentlog.Entry{Cap: "kv.get", Records: []string{"wifi"}}, agentlog.Entry{Cap: "kv.get", Records: []string{"wifi"}})
	raw, err := os.ReadFile(agentlog.Path())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(agentlog.Path(), []byte(strings.Replace(string(raw), "wifi", "root", 1)), 0o600); err != nil {
		t.Fatal(err)
	}
	page := press(t, onLogRow(log, 1), "a")
	if page.mode != modeResult || page.result.err == nil || page.result.err.Code != "grant.from.unverified" {
		t.Fatalf("a left %v with %+v", page.mode, page.result.err)
	}
	for name, v := range page.lastValues {
		if name != "from" {
			t.Errorf("the form behind the refusal is given %s = %v", name, v)
		}
	}
	if held := grantsHeld(t); len(held) != 0 {
		t.Errorf("issued %+v", held)
	}
}

// What the form says over its boxes is an agent's words, and is drawn as text.
func TestWhatIsShownOverTheBoxesDrawsNothingOfItsOwn(t *testing.T) {
	escape := "wifi" + string(rune(27)) + "[2J"
	form := press(t, theLog(t, agentlog.Entry{Cap: "kv.get", Records: []string{escape}}), "a")
	if form.mode != modeForm {
		t.Fatalf("a left %v with %q", form.mode, form.flashBad)
	}
	if strings.Contains(form.View().Content, string(rune(27))+"[2J") {
		t.Error("the record's escape sequence reached the screen")
	}
}

// The key leads to grant.allow by the call's number on both screens, and to nothing that an
// agent's cell fills.
func TestTheActionNamesTheCallByItsNumber(t *testing.T) {
	reg := realRegistry(t)
	for id, column := range map[string]string{"agent.log": "seq", "agent.overview": "call"} {
		i := slices.IndexFunc(capActions(reg, id), capAction.allowsCall)
		if i < 0 {
			t.Errorf("%s has no key that allows a refused call", id)
			continue
		}
		if a := capActions(reg, id)[i]; a.key != "a" || a.label != "allow" || a.seed[fromInput] != column {
			t.Errorf("%s allows a call with %q %q, by %q", id, a.key, a.label, a.seed[fromInput])
		}
	}
}

// What the run is handed is the reading the screen drew and not one of its own.
func TestTheFormHandsOnWhatItShowed(t *testing.T) {
	form := press(t, theLog(t, agentlog.Entry{Cap: "kv.get", Records: []string{"wifi"}}), "a")
	missed, verr := form.missing(1, "")
	if verr != nil {
		t.Fatal(verr)
	}
	if got := form.form.values()[rtagrant.ShownInput]; got != missed.Shown() {
		t.Errorf("the form hands on %v, want %s", got, missed.Shown())
	}
}

// What is spelled out is counted as it is drawn, so the rows over the boxes are the rows
// there are, and the record is there to read.
func TestTheFormSpellsARecordOutWhereTheTerminalReadsNoUTF8(t *testing.T) {
	t.Setenv("LC_ALL", "C")
	log := theLog(t, agentlog.Entry{Cap: "kv.get", Records: []string{clears}})
	window, _ := log.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	form := press(t, window.(Model), "a")
	if form.mode != modeForm {
		t.Fatalf("a left %v with %q", form.mode, form.flashBad)
	}
	if plain := asASCII(t, "the form", form); !strings.Contains(plain, `would let claude call kv.get on x\u00dbH\u00db2J `) {
		t.Errorf("the form does not say what it lets through:\n%s", plain)
	}
}
