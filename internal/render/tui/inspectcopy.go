package tui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/render/measure"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Copying from the record of a row (inspect.go), with the keys in it: `c` the
// field under its cursor, `y` whichever part of it is chosen.
//
// **What is copied is what the list returned, after the mask.** Every value is
// read from maskedRow, whole and not as it is drawn: the cut a list makes, the
// line breaks a pane adds and the spelling a name is quoted in are drawings, and
// a paste of one is another value.

// recordCopy is one row of a record's copy picker: what it reads, and the copy
// choosing it makes.
type recordCopy struct {
	label string
	send  tea.Cmd
}

// recordKeys are the keys a record answers after the row's own, which a plugin
// can declare: enter where the row's list has none, and with the keys in the
// record `c` and `y`. Before a key another list of the page declares
// (keyElsewhere), which on this row is nobody's.
func (m Model) recordKeys(pressed string) (tea.Model, tea.Cmd, bool) {
	keyed := m.recordKeyed()
	switch {
	case pressed == "enter" && m.entersRecord():
		if !keyed {
			m = m.takeKeys()
		}
		return m, nil, true
	case pressed == "c" && m.copiesField():
		nm, cmd := m.copyField()
		return nm, cmd, true
	case pressed == "y" && keyed:
		nm, cmd := m.startRecordPick()
		return nm, cmd, true
	}
	return m, nil, false
}

// copiesField reports whether `c` is the record's: with the keys in it, on a row
// whose view declares no `c` of its own. A declared one is the view's wherever
// it is pressed, since what it copies is not what the row shows: kv.list's is
// the secret, read again from the store, where the field under the cursor is
// the secret's name. `y` reaches the fields there.
func (m Model) copiesField() bool {
	if !m.recordKeyed() {
		return false
	}
	_, toggled := m.toggleFor("c")
	return !toggled && !slices.ContainsFunc(m.actionsHere(), func(a capAction) bool { return a.key == "c" })
}

// copyField copies the field under the cursor, and says why not where it
// cannot: a field the view masks is not on this page to be copied, and its mask
// would paste as a value.
func (m Model) copyField() (tea.Model, tea.Cmd) {
	cur, _ := m.cursorIn(m.result.raw)
	p := m.record()
	if p.at < 0 {
		m.refuse("this row has no field to copy — y copies it as JSON")
		return m, nil
	}
	col, one := p.fields[p.at].Column, maskedRow(cur.record())
	label := copyLabel(one, col)
	if one.IsRedacted(one.Columns[col].Name) {
		said := label + " is masked on this page"
		if where := revealedBy(m.result.view); where != "" {
			said += " — " + view.RevealKey + ": " + where
		}
		m.refuse(said)
		return m, nil
	}
	value, escaped := seedCell(one, 0, col)
	if escaped {
		m.refuse(fmt.Sprintf("this row's %s is shown escaped, and the list sent no name to copy with it", label))
		return m, nil
	}
	return m, copyOut(m.current, value, label)
}

// copyLabel is the name of column col of t as a record writes it, on one line.
func copyLabel(t view.Table, col int) string {
	return strings.ToLower(strings.TrimSpace(oneLine(textclean.Terminal(t.Columns[col].Name))))
}

// revealedBy is where the page v says that what it masks can be read
// (view.RevealKey), or "" where it does not say.
func revealedBy(v view.View) string {
	switch t := v.(type) {
	case view.KeyValue:
		for _, p := range t.Pairs {
			if p.Key == view.RevealKey && !t.IsRedacted(p.Key) {
				return oneLine(p.Value)
			}
		}
	case view.Sections:
		for _, it := range t.Items {
			if where := revealedBy(it.View); where != "" {
				return where
			}
		}
	}
	return ""
}

// copyOut copies value, what on the answer of c, and says so. Where `y` sends a
// page: to the clipboard program, and to the terminal, which over ssh is the one
// that reaches the person. But to the program alone on an answer that reveals
// what another view masks, and on one made to be copied from (plugin's Copy),
// whose own key sends it nowhere else (copyValueToClipboard): a generated
// password is masked on no page and revealed by none. So no secret travels in
// the terminal's stream, and a program that did not take it is then a refusal:
// it went nowhere.
func copyOut(c plugin.Capability, value, what string) tea.Cmd {
	programOnly := c.Reveals || c.Copy != ""
	program := copyInBackground(value, func(err *view.Error) copiedMsg {
		switch {
		case err == nil:
			return copiedMsg{flash: "copied " + what}
		case programOnly:
			return copiedValue(err)
		}
		return copiedMsg{flash: "sent " + what + " to the terminal — it pastes only where the terminal accepts that"}
	})
	if programOnly {
		return program
	}
	return tea.Batch(program, tea.SetClipboard(value))
}

// startRecordPick asks which part of the record to copy.
func (m Model) startRecordPick() (tea.Model, tea.Cmd) {
	cur, ok := m.cursorIn(m.result.raw)
	if !ok {
		return m, nil
	}
	// What a row of the picker has beside its bar and its cursor.
	room := math.MaxInt
	if m.width > 0 {
		room = formWidth(m.width) - 4
	}
	copies := recordCopies(m.current, maskedRow(cur.record()), room)
	if len(copies) == 0 {
		return m, nil
	}
	options := make([]pickOption, len(copies))
	for i, c := range copies {
		options[i] = pickOption{label: c.label, value: strconv.Itoa(i)}
	}
	next, cmd := m.openCopyPick("copy what of "+m.recordTitle()+"?", options, m.current, modeResult)
	nm, _ := next.(Model)
	nm.pick.copies = copies
	return nm, cmd
}

// recordCopies are what can be copied of the one row of one, an answer of c: the
// row as JSON, then each field that holds something and is not masked, the ones
// its record is headed by among them, and after a rounded figure or a relative
// time the exact one, under its unit. Each reads as one line of room cells, its
// value cut by what it is: wrapped, one long message would push the fields after
// it off the picker, and the pane it is asked over has it whole.
func recordCopies(c plugin.Capability, one view.Table, room int) []recordCopy {
	var out []recordCopy
	if text, err := recordJSON(one); err == nil {
		const whole = "the record as JSON"
		out = append(out, recordCopy{label: whole, send: copyOut(c, text, whole)})
	}
	for col := range one.Columns {
		value, escaped := seedCell(one, 0, col)
		if escaped || namesNone(one, 0, col) || one.IsRedacted(one.Columns[col].Name) {
			continue
		}
		label := copyLabel(one, col)
		shown := strings.TrimSpace(oneLine(textclean.Terminal(one.Rows[0][col])))
		// Never under a few cells, however long the column's own name is.
		left := max(room-measure.Width(label+": "), 8)
		out = append(out, recordCopy{
			label: label + ": " + cli.Shorten(shown, left, cli.ShapeOf(one.Columns[col], shown), false),
			send:  copyOut(c, value, label),
		})
		if beside, more := one.ValueBeside(0, col); more {
			exact := one.Value(0, col)
			named := label
			if unit := strings.TrimSpace(strings.TrimPrefix(beside, exact)); unit != "" {
				named += " (" + unit + ")"
			}
			out = append(out, recordCopy{label: named + ": " + exact, send: copyOut(c, exact, label)})
		}
	}
	return out
}

// recordJSON is the one row of one as `-o json` writes it among a table's
// records: an object keyed by column, a figure a number and a masked field its
// mask.
func recordJSON(one view.Table) (string, error) {
	raw, err := view.MarshalIndent(view.Envelope{View: one, Records: true}, "", "  ")
	if err != nil {
		return "", err
	}
	var listed struct {
		Records []json.RawMessage `json:"records"`
	}
	if err := json.Unmarshal(raw, &listed); err != nil {
		return "", err
	}
	var out bytes.Buffer
	if err := json.Indent(&out, listed.Records[0], "", "  "); err != nil {
		return "", err
	}
	return out.String(), nil
}
