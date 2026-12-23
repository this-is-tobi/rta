package tui

import (
	"fmt"
	"maps"
	"slices"

	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// pageInput is the input whose number `[` and `]` turn: the Int called `page`, as `limit`
// is the one M raises (moreRows). A page of a document and a page of a list are both the
// call asked again with the number beside it.
const pageInput = "page"

// pageTurn is the run that turns to another page, while it is out.
//
// The page being read stays on the screen until the next one is here, as a live view's
// does (refreshInPlace), and so do the inputs it was asked with: what is copied, edited or
// run again meanwhile is what is seen. The zero value is no turn.
type pageTurn struct {
	run    int
	to     int
	values map[string]any
}

// turnable is the page the answer on screen is of, and the first one there is, or false
// where the capability has no pages or could not be asked again. While a turn is out it is
// the page that one goes to, so a key pressed three times turns three.
func (m Model) turnable() (at, first int, ok bool) {
	i := slices.IndexFunc(m.current.Inputs, func(f plugin.Field) bool { return f.Name == pageInput && f.Type == plugin.Int })
	if i < 0 || m.result.err != nil || !m.canRerun() {
		return 0, 0, false
	}
	f := m.current.Inputs[i]
	first = 1
	if least, stated := f.Min.(int); stated {
		first = least
	}
	at = first
	for _, stated := range []any{f.Default, m.lastValues[pageInput]} {
		if n, is := stated.(int); is {
			at = n
		}
	}
	if m.turning.run != 0 && m.turning.run == m.runSeq {
		at = m.turning.to
	}
	return at, first, true
}

// turned asks for the page by pages from this one. How many there are is the capability's
// to know, so the last page is found by asking for the one after it (landTurn).
func (m Model) turned(by int) (tea.Model, tea.Cmd) {
	at, first, _ := m.turnable()
	to := at + by
	if to < first {
		m.guide("this is the first page")
		return m, nil
	}
	values := maps.Clone(m.lastValues)
	if values == nil {
		values = map[string]any{}
	}
	values[pageInput] = to
	m.turning = pageTurn{}
	cmd := m.runAgain(values)
	if m.mode == modeRunning {
		m.mode = modeResult
		m.turning = pageTurn{run: m.runSeq, to: to, values: values}
		m.guide(fmt.Sprintf("turning to page %d", to))
	}
	return m, cmd
}

// landTurn takes the answer of a turn that is out, and reports whether there is nothing
// more to do with it: nobody is reading the page it was asked from, or there is no such
// page, which is said under the one that stays.
func (m *Model) landTurn(msg resultMsg) bool {
	turn := m.turning
	m.turning = pageTurn{}
	switch {
	case m.mode != modeResult || m.current.ID != msg.cap.ID:
		m.releaseRun()
		return true
	case noSuchPage(msg.err):
		m.releaseRun()
		m.refuse(msg.err.Message)
		return true
	}
	m.flash, m.lastValues = "", turn.values
	return false
}

// noSuchPage is whether a call failed over the page it was asked for, and nothing else.
func noSuchPage(err *view.Error) bool { return err != nil && err.Input == pageInput }
