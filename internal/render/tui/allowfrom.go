package tui

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	rtagrant "github.com/this-is-tobi/rta/builtin/grant"
	"github.com/this-is-tobi/rta/internal/charset"
	"github.com/this-is-tobi/rta/internal/clock"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/guard"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Allowing what a refused call lacked: `a` on a call of the agent record, in the list of
// them, on its own page and on the overview's list of the grants that are missing.
//
// **The key hands over a number and reads nothing else off the screen.** A row is drawn to
// be read: its record is cut to a cell, a credential in it is masked, and every word of it
// is an agent's. The call is read from the record it was sealed in (grant.Missing), which
// also says whether that record verifies and whether a grant was what the call lacked, and
// the form shows what came of that reading over its boxes, before there is anything to
// send. What it asks is what the call cannot say: for how long, how often, and why.
//
// The run is handed what was shown (grant.ShownInput) and issues nothing else.

const (
	fromInput  = "from"
	scopeInput = "scope"
)

// shownBoxRows is what the form needs under the lines that say what is being allowed: the
// box the cursor is in, what it is for, and a box on either side of it.
const shownBoxRows = 6

// allowsCall reports whether a issues the grant that a call of the agent record lacked,
// which it names by the call's number.
func (a capAction) allowsCall() bool { return a.cap.ID == allowCapability && a.seed[fromInput] != "" }

// onPageOf is a as the page of one call answers it. The list and the page of a call are one
// capability's, and its key reads a row on the first and has the page's own line to read on
// the second.
func (m Model) onPageOf(a capAction) capAction {
	page, ok := m.result.raw.(view.KeyValue)
	if !ok || !a.allowsCall() || a.section != "" {
		return a
	}
	if seq, _ := pageLine(page, a.seed[fromInput]); seq != "" {
		a.src = srcSelf
	}
	return a
}

// lacksGrant reports whether the call a would act on was refused for want of a grant, by
// what the row or the page says became of it: where the key is taught, and not where it is
// answered, which is grant.Missing's to say of the call itself. A list that does not say
// is a list of nothing else.
func (m Model) lacksGrant(a capAction, at rowCursor) bool {
	says := false
	for _, name := range []string{"result", "code"} {
		var said string
		if a.src == srcSelf {
			said, _ = pageLine(pageRecord(m.result.raw), name)
		} else if at.row >= 0 && at.row < len(at.table.Rows) {
			row := at.table.Rows[at.row]
			col := columnNamed(at.table, row, name)
			if col < 0 {
				continue
			}
			said, says = row[col], true
		}
		if rtagrant.SaysMissing(said) {
			return true
		}
	}
	return a.src != srcSelf && !says
}

// allowCall opens the form that issues what the call under a lacked, with all that a yes
// here is a yes to over its boxes, or says why there is nothing to issue.
func (m Model) allowCall(a capAction, base map[string]any, unread seedGap, at rowCursor) (tea.Model, tea.Cmd) {
	seq, numbered := base[fromInput].(int)
	record := ""
	if column := a.seed[scopeInput]; column != "" {
		// Left out, a record that could not be read back would widen the grant from the
		// row's one to every record the call named.
		if unread != (seedGap{}) {
			m.refuse(fmt.Sprintf("this row's %s cannot be read back, so nothing is allowed from it — the call's own page has the key too", unread.column))
			return m, nil
		}
		record, _ = base[scopeInput].(string)
	}
	if !numbered {
		m.refuse("this " + a.src.line() + " shows no call to allow")
		return m, nil
	}
	missed, verr := m.missing(seq, record)
	if verr != nil {
		if !m.lacksGrant(a, at) {
			m.refuse(verr.Message)
			return m, nil
		}
		return m.goOnByHand(a.cap, seq, missed, verr)
	}
	given := callBase(missed, record)
	a.cap.Inputs = termsOf(a.cap.Inputs, given)
	next, cmd := m.runSeeded(a, given)
	form := next.(Model)
	if !form.putOver(missed) {
		m.refuse(tooShort(missed.Seq))
		return m, nil
	}
	return form, cmd
}

// missing is grant.Missing asked of what this shell runs on.
func (m Model) missing(seq int, record string) (rtagrant.Missed, *view.Error) {
	return rtagrant.Missing(plugin.SurfaceTUI, m.reg.Capabilities, m.reg.Artifact, m.reg.RefusedBy, int64(seq), record)
}

// callBase is what the form of a grant for missed is given in place of asking: the call by
// its number, what it was shown as, and the names the call gave, which the run holds to the
// call's own. record is the one the row was about, where it was about one of several.
func callBase(missed rtagrant.Missed, record string) map[string]any {
	base := map[string]any{fromInput: int(missed.Seq), rtagrant.ShownInput: missed.Shown(), "target": missed.Cap, "agent": missed.Agent}
	if record != "" {
		base[scopeInput] = record
	}
	if missed.Profile != "" {
		base[profileInput] = missed.Profile
	}
	return base
}

// termsOf is the inputs of a grant that a person answers when a call answers the rest, and
// those given holds: how long, how often and why, and the passphrase of a guard that is on
// (guardIdle).
func termsOf(fields []plugin.Field, given map[string]any) []plugin.Field {
	return slices.DeleteFunc(slices.Clone(fields), func(f plugin.Field) bool {
		switch f.Name {
		case "ttl", "max-uses", "rate", "note":
			return false
		case guard.PassphraseField.Name:
			return !guard.Enabled()
		}
		_, held := given[f.Name]
		return !held
	})
}

// putOver puts what missed lets through over the boxes of the form m just opened, and reports
// whether the window has the room for it.
//
// All of it or none: what is left off is as likely the line that says how wide the grant is
// as any other, and the length of the lines is the agent's to choose, who named the records
// in them.
func (m *Model) putOver(missed rtagrant.Missed) bool {
	if m.form == nil {
		return false
	}
	m.form.shown = missed.Lines()
	m.form.about = formSubject{said: m.allowTitle(missed)}
	if !m.shownFits() {
		return false
	}
	m.fitForm()
	return true
}

// shownFits reports whether the window has the room for all that stands over the boxes of
// the form, with a box to answer under it. True of a form that has nothing to say there.
func (m Model) shownFits() bool {
	return m.height <= 0 || len(m.form.shown) == 0 ||
		m.panelRows(modeForm)-lipgloss.Height(m.shownStrip())-1 >= shownBoxRows
}

// tooShort is why the form for call seq did not open, or was not sent.
func tooShort(seq any) string {
	return fmt.Sprintf("this window is too short to show all that allowing call %v lets through — make it taller, or run `%s`",
		seq, plugin.SurfaceCLI.Call(allowCapability, plugin.Arg{Name: fromInput, Value: seq}))
}

// outOfView answers a grant form that was sent from a window made too short, since it
// opened, for all that stands over its boxes. Nothing is issued: the line that went out of
// view is as likely the one that says how wide the grant is, and whoever comes back to the
// form an hour later reads what is left. The form stays with its answers, to be sent again
// once the window has the room.
func (m Model) outOfView(values map[string]any) (tea.Model, tea.Cmd, bool) {
	if m.shownFits() {
		return m, nil, false
	}
	why := tooShort(values[fromInput])
	again := m.againFrom(&submission{form: m.form, values: values})
	if again == nil {
		m.form = nil
		next, cmd := m.formError(m.current, values, view.Errorf("grant.from.unseen", "%s", why))
		return next, cmd, true
	}
	m.form = again
	m.fitForm()
	m.refuse(why)
	return m, m.firstFocus(), true
}

// allowTitle is what the title of that form says: whom a yes here allows what, and on which
// records, or that it is on any. The agent, the capability and the connection come first,
// since a title is cut from its end and a record can be any length.
func (m Model) allowTitle(missed rtagrant.Missed) string {
	said := "allow " + plugin.ListedName(missed.Agent) + " " + textclean.Terminal(missed.Cap)
	if missed.Profile != "" {
		said += " via profile " + plugin.ListedName(missed.Profile)
	}
	if named := strings.Join(missed.Records, ""); named != "" {
		if len(missed.Records) == 1 {
			return said + " on " + grant.ShownRecord(named, "—")
		}
		return said + " on " + textclean.CallRecords(missed.Records)
	}
	if c, known := m.reg.Capability(missed.Cap); known && c.Scope != "" {
		return said + " on any record"
	}
	return said
}

// goOnByHand is the page that says why call seq cannot be allowed by its number, where the
// key was offered on it. What a person may still go on from by hand (grant.Missing) is what
// `e` there opens the form with, and the record is one they have to write: left empty, that
// box is every record there is.
func (m Model) goOnByHand(c plugin.Capability, seq int, missed rtagrant.Missed, verr *view.Error) (tea.Model, tea.Cmd) {
	c.Inputs = hereOnly(c.Inputs)
	values := map[string]any{fromInput: seq}
	if missed.Cap != "" {
		c.Inputs = slices.DeleteFunc(slices.Clone(c.Inputs), func(f plugin.Field) bool { return f.Name == fromInput })
		for i, f := range c.Inputs {
			if f.Name == scopeInput {
				c.Inputs[i].Required = true
			}
		}
		values = map[string]any{"target": missed.Cap, "agent": missed.Agent}
		if missed.Profile != "" {
			values[profileInput] = missed.Profile
		}
		if len(missed.Records) == 1 {
			values[scopeInput] = missed.Records[0]
		}
	}
	return m.formError(c, values, verr)
}

// showsFirst answers a grant form that was sent with the number of a call typed in it: a
// number is nothing anybody read, so the form that shows what it stands for opens over it,
// with the terms already given in their boxes, and is sent again from there.
//
// False for a form that showed it, and for one the run refuses, which says why in its own
// words: a number that names nothing to issue, a name beside it that is not the call's.
func (m Model) showsFirst(values map[string]any) (tea.Model, tea.Cmd, bool) {
	if m.current.ID != allowCapability || len(m.form.shown) > 0 || values["server"] != nil && fmt.Sprint(values["server"]) != "" {
		return m, nil, false
	}
	seq, err := strconv.Atoi(strings.TrimSpace(fmt.Sprint(values[fromInput])))
	if err != nil || seq == 0 {
		return m, nil, false
	}
	record, _ := values[scopeInput].(string)
	missed, verr := m.missing(seq, record)
	if verr != nil {
		return m, nil, false
	}
	for input, named := range map[string]string{"target": missed.Cap, "agent": missed.Agent, profileInput: missed.Profile} {
		if given, _ := values[input].(string); given != "" && given != named {
			return m, nil, false
		}
	}
	typed := m.form
	again := m.againFrom(&submission{form: typed, values: values})
	if again == nil {
		return m, nil, false
	}
	c, given := m.current, callBase(missed, record)
	c.Inputs = termsOf(c.Inputs, given)
	next, cmd := m.startFormWith(c, given, asked(c, values))
	form := next.(Model)
	form.form.inherit(typed)
	form.form.opener = keyPress{key: typed.pressed, at: time.Now()}
	if !form.putOver(missed) {
		m.form = again
		m.fitForm()
		m.refuse(tooShort(missed.Seq))
		return m, m.firstFocus(), true
	}
	form.guide(fmt.Sprintf("this is what call %d was refused — ctrl+s allows it", seq))
	return form, cmd, true
}

// keyPress is a key, and when it came.
type keyPress struct {
	key string
	at  time.Time
}

// heldFor is how long after a key put a form up the same key is that press of it still:
// longer than any wait a system is set to before a key that is held down begins to repeat.
const heldFor = 2 * time.Second

// stillDown reports whether key is the one that put the form up, held down since, and takes
// note of it. The first other key ends that, and so does a while without this one.
//
// By the time between two of them, and not by what the terminal says of a press
// (tea.KeyPressMsg.IsRepeat): one says so only where it was asked to and can, and every
// other sends a key that is held down as so many presses. Whoever presses it too soon is
// told, and what they lose is a moment; the other way round a grant was issued that nobody
// had read a line of.
func (cf *capForm) stillDown(key string, now time.Time) bool {
	cf.pressed = key
	if cf.opener.key != key || clock.Since(cf.opener.at, now) >= heldFor {
		cf.opener = keyPress{}
		return false
	}
	cf.opener.at = now
	return true
}

// notYet is why key did nothing on the form it had just put up.
func notYet(key string) string {
	return fmt.Sprintf("nothing is allowed yet — read it, then press %s once it has been up for %s", key, format.Duration(heldFor))
}

// byNumber reports whether the result on screen is of a grant that was to be issued for the
// number of a call. It is not run again, whatever came of it: the number says nothing of
// what it stands for, and what was read of it once is not what is read now.
func (m Model) byNumber() bool {
	seq, given := m.lastValues[fromInput]
	return m.current.ID == allowCapability && given && fmt.Sprint(seq) != "0"
}

// shownStrip is what a form says over its boxes: every line whole, on the rows of the panel
// it takes at most, and those that warn in the colour of one. Empty for a form that has
// nothing to say.
//
// Laid out as the question of the same grant is at a terminal (textclean.Rows), which marks
// a row that carries a line on: what is in these lines is an agent's to write.
func (m Model) shownStrip() string {
	if m.form == nil || len(m.form.shown) == 0 {
		return ""
	}
	width := formWidth(m.width)
	if m.width <= 0 {
		width = 0
	}
	lines := make([]string, 0, len(m.form.shown))
	ascii := charset.ASCIIOnly(os.Getenv)
	for i, line := range m.form.shown {
		line = textclean.Rows(terminalText(textclean.Terminal(line)), width, ascii)
		style := theme.Subtle
		switch {
		case strings.HasPrefix(line, "warning: "):
			style = theme.WarnText
		case i == 0 || strings.HasPrefix(line, "would let "):
			style = lipgloss.NewStyle()
		}
		for row := range strings.SplitSeq(line, "\n") {
			lines = append(lines, style.Render(row))
		}
	}
	return strings.Join(lines, "\n")
}

// terminalText is s as this session's terminal is written it, for what a screen lays out
// past the renderer and has to say whole.
func terminalText(s string) string { return charset.Shown(os.Getenv, s) }

// overBoxes is what stands over the boxes of the form a screen shows: the preview of a
// palette, or what the form is about to let through.
func (m Model) overBoxes(screen mode) string {
	switch {
	case screen == modeTheme && m.themePick == nil:
		return m.themeStrip()
	case screen == modeForm:
		return m.shownStrip()
	}
	return ""
}
