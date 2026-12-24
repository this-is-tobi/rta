package tui

import (
	"cmp"
	"fmt"
	"maps"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/profile"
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
	// said is the line, and whole the start of it that is never cut: what is done, to
	// which record and where.
	said, whole string
	// at is where the call is made, nil for one that is made nowhere in particular.
	at *callPlace
	// more says the call takes inputs the line does not hold, which `e` opens the form for.
	more bool
	// tile is the one the key was pressed on, nil on a page.
	tile *tile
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
func (m *Model) lineFor(a capAction, c plugin.Capability, values map[string]any) *askedLine {
	whole := a.label
	if a.foreign() {
		whole = c.ID
	}
	var rest []string
	named := false
	for _, f := range c.Inputs {
		v, given := values[f.Name]
		text := fmt.Sprint(v)
		switch {
		case !given, v == nil, text == "", v == false:
			continue
		case f.Type.Sensitive():
			rest = append(rest, "with a "+f.Name)
		case f.Positional && !named:
			whole, named = whole+" "+plugin.ListedName(text), true
		case v == true:
			rest = append(rest, f.Name)
		default:
			if list, ok := v.([]string); ok {
				text = strings.Join(list, ", ")
			}
			rest = append(rest, f.Name+" "+plugin.ListedName(text))
		}
	}
	at := m.madeAt(c, values, profile.Active())
	if at != nil && at.name() != "" {
		whole += " on " + textclean.Terminal(at.name())
	}
	said := whole
	if len(rest) > 0 {
		said += " (" + strings.Join(rest, ", ") + ")"
	}
	return &askedLine{said: said, whole: whole, at: at}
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
		if why := l.at.insteadOf(*was.at); why != "" {
			return why
		}
	}
	if l.said != was.said {
		return "the call is another one by now; enter runs it as it is said here"
	}
	return ""
}

// insteadOf is why a call that goes to p now is not the one that was to go to from, and
// "" when it is.
func (p callPlace) insteadOf(from callPlace) string {
	switch {
	case p.of == from.of:
		return ""
	case p.name() != from.name():
		return "it would go to " + cmp.Or(p.name(), baseName) + " now; enter runs it there"
	}
	return "its connection was edited; enter runs it as it is now"
}

// askedItems is the footer while the question is up.
func (m Model) askedItems(line *askedLine) []hintItem {
	items := []hintItem{m.inRows(hintItem{display: "enter", label: line.said, rank: rankAction, keys: []string{"enter"}, group: groupAct},
		line.whole, m.width-8)}
	if line.more {
		items = append(items, hintItem{display: "e", label: "other inputs", rank: rankAction, keys: []string{"e"}, group: groupAct})
	}
	return append(items, labelled(bindBack, "cancel"))
}
