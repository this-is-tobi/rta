package tui

import (
	"cmp"
	"fmt"
	"maps"
	"net/url"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// A key that asks in one line before it runs (plugin.Action.Confirm): the footer says
// what enter would do, and enter does it.
//
// Between the two there were. A key that runs at once trusted the certificate of the row
// under the cursor, another one than the server had yesterday included, on one press. A
// key that opens a form asked a person about a box the row had nothing to say to, and a
// form somebody walks through on enter is not read either. So a list of containers had no
// key to stop one, by either.

// askedLine is what the footer asks, and of which call.
type askedLine struct {
	// word is what is done, record the record it is done to as a record is shown, and
	// where the environment, " on prod": the start of the line, of which only the record
	// is ever shortened (start). rest is every other input the call goes out with, each as
	// the line says it.
	word, record, where string
	rest                []string
	// boxed is every value the line says, for the boxes of the form `e` opens where the
	// line leaves some out. Not a secret, which the line does not show either.
	boxed map[string]any
	// at is where the call is made, nil for one that is made nowhere in particular.
	at *callPlace
	// more says the call takes inputs the line does not hold, which `e` opens the form for.
	more bool
	// tile is the one the key was pressed on, nil on a page.
	tile *tile
	// yes is the key that answers: enter, and y for a line enter put up, which a press of
	// enter that slipped into two would otherwise ask and answer. A key of a plugin's own
	// that asks is refused on enter (plugin.Action.Confirm); one onto another plugin's
	// capability always asks, and enter opens a row.
	yes string
}

// lineFor is what a key says it is about to do: its own word, the record and where, then
// every other input the call goes out with. Not set apart by the dot between two keys of a
// bar, which this is one of.
//
// Every one of them, since what goes along with a key was read by nobody (goesAlong), and
// this is where it is. Not the value of a secret, which is said to be given and no more,
// nor a switch that is off or a box that is empty, which are what the call is without.
//
// What another plugin declares goes by its own name and not by the word of the key, which
// is the word of whoever drew the list.
//
// Each value as a record is shown to whoever decides about it (valueSaid), as a form's
// title says it (aboutRecord): quoted where it holds a space. Whoever named the record
// chose its spelling, and drawn as a list draws a name, the record `web-1 on staging
// (namespace shop)` read as web-1, in staging, in the namespace shop: the line said where
// the call went in the words of the row it was about.
func (m *Model) lineFor(a capAction, c plugin.Capability, values map[string]any) *askedLine {
	line := &askedLine{word: a.label, boxed: map[string]any{}, yes: "enter"}
	if a.key == "enter" {
		line.yes = "y"
	}
	if a.foreign() {
		line.word = c.ID
	}
	named := false
	for _, f := range c.Inputs {
		v, given := values[f.Name]
		text := fmt.Sprint(v)
		switch {
		case !given, v == nil, text == "", v == false:
			continue
		case f.Type.Sensitive():
			line.rest = append(line.rest, "with a "+f.Name)
			continue
		}
		line.boxed[f.Name] = v
		switch {
		case f.Positional && !named:
			line.record, named = valueSaid(text), true
		case v == true:
			line.rest = append(line.rest, f.Name)
		default:
			shown := []string{valueSaid(text)}
			if list, ok := v.([]string); ok {
				shown = make([]string, len(list))
				for i, s := range list {
					shown[i] = valueSaid(s)
				}
			}
			line.rest = append(line.rest, f.Name+" "+strings.Join(shown, ", "))
		}
	}
	line.at = m.madeAt(c, values, profile.Active())
	if line.at != nil && line.at.name() != "" {
		line.where = " on " + textclean.Terminal(line.at.name())
	}
	return line
}

// valueSaid is a value as the line says it: as a record is shown (textclean.Record), with
// the password of a URL left out.
//
// **A URL is a box that may hold a credential, and only its value says so.** A Secret is
// said to be given and no more; a host or an endpoint is not one, and the line said `host
// https://bob:hunter2@db.internal`, typed into a form by the person, on a footer whoever
// stands behind them reads. The password goes as url.URL.Redacted puts it and the user
// stays, since who the call goes as is part of what a yes is to. A value url.Parse refuses
// for its userinfo, a space in the password, which clients percent-encode and send all the
// same, loses the whole of it (textclean.Userinfo): which part of it is the password,
// nothing but that parse would have said.
func valueSaid(v string) string {
	u, err := url.Parse(v)
	switch {
	case err == nil && u.User != nil:
		if _, set := u.User.Password(); set {
			v = u.Redacted()
		}
	case err != nil:
		if i := strings.Index(v, "://"); i > 0 && strings.Contains(v[i:], "@") {
			v = textclean.Userinfo(v)
		}
	}
	return textclean.Record(v)
}

// said is the whole of the line, whatever of it the footer has room for: what a yes is to.
func (l *askedLine) said() string { return l.start(-1) + inputsSaid(l.rest, 0) }

// start is what is done, to which record and where, with the record in room cells, or
// whole for a room below 0.
//
// **The record is the one part shortened**, and in its middle, as a form's title cuts it
// (formSubject.in). Shortened by the end, as the rest of a bar is, the environment went
// with it: a name of 900 characters took every row the line may have, and `on prod` was
// on one the screen did not draw. The word is the key's and the environment a profile's,
// both short; the record is whoever named it's.
func (l *askedLine) start(room int) string {
	s := l.word
	if l.record != "" {
		record := l.record
		if room >= 0 {
			record = cutMiddle(record, room, room/2)
		}
		s += " " + record
	}
	return s + l.where
}

// inputsSaid is the inputs of a line as it says them, and how many more it leaves out.
func inputsSaid(rest []string, left int) string {
	if left > 0 {
		rest = append(rest[:len(rest):len(rest)], strconv.Itoa(left)+" more")
	}
	if len(rest) == 0 {
		return ""
	}
	return " (" + strings.Join(rest, ", ") + ")"
}

// asks is m with the question of a up and nothing done: base is the record the key was
// pressed on, and values what the call would go out with.
func (m Model) asks(a capAction, c plugin.Capability, base, values map[string]any, more bool) Model {
	line := m.lineFor(a, c, values)
	line.more = more
	m.armed = &armedAnswer{act: a, base: base, line: line}
	return m
}

// goAhead is enter on the question: the call, if it is still the one the line is about.
//
// The question is put together again first, as the key did it. A run settles its
// connection as it is sent, so `rta use` in another terminal is followed, and the line
// said staging: what is asked again is asked about prod.
func (m Model) goAhead(armed *armedAnswer) (tea.Model, tea.Cmd) {
	if armed.line.tile != nil {
		m = m.onTile(*armed.line.tile)
	}
	next, cmd := m.runSeeded(armed.act, maps.Clone(armed.base))
	asked, ok := next.(Model)
	if !ok || asked.armed == nil {
		return next, cmd
	}
	if why := asked.armed.line.unlike(armed.line); why != "" {
		asked.armed.line.tile = armed.line.tile
		asked.refuse("nothing ran — " + why)
		return asked, cmd
	}
	armed.act.sure = true
	return m.runSeeded(armed.act, armed.base)
}

// unlike is why l is not the question that was up, and "" when it is.
func (l *askedLine) unlike(was *askedLine) string {
	if l.at != nil && was.at != nil {
		if why := l.at.insteadOf(*was.at, l.yes); why != "" {
			return why
		}
	}
	if l.said() != was.said() {
		return "the call is another one by now; " + l.yes + " runs it as it is said here"
	}
	return ""
}

// insteadOf is why a call that goes to p now is not the one that was to go to from, and
// "" when it is, said for yes the key that makes it.
func (p callPlace) insteadOf(from callPlace, yes string) string {
	switch {
	case p.of == from.of:
		return ""
	case p.name() != from.name():
		return "it would go to " + cmp.Or(p.name(), baseName) + " now; " + yes + " runs it there"
	}
	return "its connection was edited; " + yes + " runs it as it is now"
}

// askedItems is the footer while the question is up.
func (m Model) askedItems(line *askedLine) []hintItem {
	label, left := m.askedLabel(line)
	said := hintItem{display: line.yes, label: label, rank: rankAction, keys: []string{line.yes}, group: groupAct}
	return append([]hintItem{m.inRows(said, label, m.width-8)}, askedKeys(line, left > 0)...)
}

// askedKeys are the keys of the footer beside the line, given whether it leaves inputs out.
func askedKeys(line *askedLine, leaves bool) []hintItem {
	var keys []hintItem
	switch {
	case leaves:
		keys = append(keys, hintItem{display: "e", label: "all inputs", rank: rankAction, keys: []string{"e"}, group: groupAct})
	case line.more:
		keys = append(keys, hintItem{display: "e", label: "other inputs", rank: rankAction, keys: []string{"e"}, group: groupAct})
	}
	return append(keys, labelled(bindBack, "cancel"))
}

// askedLabel is the line in the rows the footer has for it, and how many of its inputs it
// leaves out.
//
// The record has the room the first row leaves beside the word, the environment and the
// other keys, or recordRoom where that is less. The inputs have as many rows as a line in
// the footer may take (inRows), and are each shown whole or not at all: one cut at the edge
// read as the value the call goes out with, and it went out with the rest of it. So where
// they still do not fit, the last ones give their place to how many are left out, and `e`
// opens the form that shows them all (armedKeys).
func (m Model) askedLabel(line *askedLine) (label string, left int) {
	if m.width <= 0 {
		return line.said(), 0
	}
	w, most := max(m.width-8, 8), max(m.height/2, 1)
	room := w - lipgloss.Width(line.word) - 1 - lipgloss.Width(line.where)
	for _, k := range askedKeys(line, false) {
		room -= lipgloss.Width(" · " + k.display + " " + k.label)
	}
	start := line.start(max(room, recordRoom))
	for shown := len(line.rest); ; shown-- {
		label = start + inputsSaid(line.rest[:shown], len(line.rest)-shown)
		if shown == 0 || len(cli.WrapCell(label, w)) <= most {
			return label, len(line.rest) - shown
		}
	}
}

// recordRoom is the fewest cells a record of the line is shortened to: enough for both
// ends of it to tell one from another.
const recordRoom = 12
