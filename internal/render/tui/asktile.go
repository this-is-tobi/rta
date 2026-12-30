package tui

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/internal/recent"
	"github.com/this-is-tobi/rta/internal/render/measure"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// A tile that asks (config.Tile.Ask, tile.onDemand): it offers its capability from the
// landing screen, and enter opens the form the catalogue would, with what the entry states
// in its boxes. A person sends a request from there and leaves nothing behind that sends
// it again.
//
// It holds no answer, not even the last one somebody asked for. An answer on a dashboard
// is read as what is true now, and nothing would ever come to replace this one.

// asksNothing is whether enter on t runs it at once: a read with nothing it must be told,
// by the rule the catalogue opens one by (quickRun). An entry that states an input opens on
// its form all the same, since what it states is there to be read and changed.
func (m Model) asksNothing(t tile) bool {
	_, quick := m.quickRun(t.cap)
	return quick && len(t.values) == 0
}

// offered is what a tile that asks draws: what its capability does, what enter does, and
// what the entry states already.
func (t tile) offered(inner int) []string {
	inner = max(inner, 1)
	lines := strings.Split(measure.Wordwrap(oneLine(textclean.Terminal(t.cap.Summary)), inner, ""), "\n")
	lines = append(lines, strings.Split(theme.Subtle.Render(measure.Wordwrap(t.enterSays(), inner, "")), "\n")...)
	for _, name := range slices.Sorted(maps.Keys(t.values)) {
		line := theme.Subtle.Render(textclean.Terminal(name)+"  ") + t.states(name)
		lines = append(lines, measure.Truncate(line, inner, "…"))
	}
	return lines
}

// states is what the entry gives the input called name, as a screen may hold it: masked
// where it is a credential or may be one, which nothing keeps out of a file that is written
// by hand. By the rule of the head over it (saidOf), so the two never disagree on what is
// safe to say, and a list goes whole with one element of it that is not.
func (t tile) states(name string) string {
	list, ok := elements(t.values[name])
	if !ok {
		list = []string{written(t.values[name])}
	}
	for _, f := range t.cap.Inputs {
		if f.Name == name && slices.ContainsFunc(list, func(e string) bool { return recent.Credential(f, e) }) {
			return textclean.Masked
		}
	}
	return oneLine(textclean.Terminal(strings.Join(list, ", ")))
}

// enterSays is what enter does on a tile that asks, which is what openTile then does
// (asksNothing), in a few words: what the form cannot be sent without comes first.
//
// Said from the tile alone, so a credential that something else may supply, the store's
// session or the environment, is one enter may ask for: whether it does is known when the
// key is pressed.
func (t tile) enterSays() string {
	var asks, may []string
	form := len(t.values) > 0
	for _, f := range fieldsAfter(t.cap, t.values) {
		switch {
		case requiredHere(f):
			form = true
			// In its box already, when the form opens on the profile that states it.
			if t.profile == "" || !plugin.ProfileFillable(t.cap, f) {
				asks = append(asks, f.Name)
			}
		case f.Type.Sensitive() && !readsOnlyAcrossAServer(t.cap, f, t.values):
			may = append(may, f.Name)
		}
	}
	switch {
	case len(asks) > 0:
		return "enter asks for " + fewOf(asks)
	case form:
		return "enter opens its form"
	case len(may) > 0:
		return "enter may ask for " + fewOf(may)
	}
	return "enter runs it"
}

// fewOf lists the first few of names, and counts the rest.
func fewOf(names []string) string {
	const few = 3
	if len(names) <= few {
		return strings.Join(names, ", ")
	}
	return fmt.Sprintf("%s + %d more", strings.Join(names[:few], ", "), len(names)-few)
}
