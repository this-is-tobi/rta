package tui

import (
	"slices"
	"strings"

	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"

	"github.com/this-is-tobi/rta/internal/render/measure"
)

// pane is what an answer is read in: a viewport behind a pointer, for a Model is copied for
// every method called on one (Model.list) and a viewport's styles and keys were the most of
// what was copied.
//
// A copy of a Model has the same viewport, so none is ever changed in place: a change is
// made to a copy, which this pane holds from there on, and the Models it was copied from
// keep theirs. That is why what can be done with one is written out here, and the viewport
// not embedded: one of its own changes, reached through the pointer, would turn the pane of
// every Model there is.
//
// The zero pane is an empty one, as the zero viewport is.
type pane struct {
	port *viewport.Model
	// lines are the ones the viewport holds, which it gives back as one string only.
	lines []string
	// KeyMap is the keys that turn a pane, which nothing changes.
	KeyMap *viewport.KeyMap
}

func newPane() pane {
	port := viewport.New()
	return pane{port: &port, KeyMap: &port.KeyMap}
}

var emptyPort viewport.Model

// held is the viewport, to be read and not changed.
func (p pane) held() *viewport.Model {
	if p.port == nil {
		return &emptyPort
	}
	return p.port
}

func (p *pane) change(how func(*viewport.Model)) {
	port := *p.held()
	how(&port)
	p.port = &port
}

func (p *pane) SetWidth(w int)   { p.change(func(v *viewport.Model) { v.SetWidth(w) }) }
func (p *pane) SetHeight(h int)  { p.change(func(v *viewport.Model) { v.SetHeight(h) }) }
func (p *pane) SetYOffset(n int) { p.change(func(v *viewport.Model) { v.SetYOffset(n) }) }
func (p *pane) SetContentLines(ls []string) {
	// The viewport parts a line with an end of one in it, and these have to be its lines.
	if slices.ContainsFunc(ls, func(l string) bool { return strings.Contains(l, "\n") }) {
		ls = strings.Split(strings.ReplaceAll(strings.Join(ls, "\n"), "\r\n", "\n"), "\n")
	}
	p.change(func(v *viewport.Model) { v.SetContentLines(ls) })
	p.lines = ls
}
func (p *pane) ScrollUp(n int)   { p.change(func(v *viewport.Model) { v.ScrollUp(n) }) }
func (p *pane) ScrollDown(n int) { p.change(func(v *viewport.Model) { v.ScrollDown(n) }) }
func (p *pane) GotoTop()         { p.change(func(v *viewport.Model) { v.GotoTop() }) }
func (p *pane) GotoBottom()      { p.change(func(v *viewport.Model) { v.GotoBottom() }) }

func (p pane) Update(msg tea.Msg) (pane, tea.Cmd) {
	port, cmd := p.held().Update(msg)
	p.port = &port
	return p, cmd
}

// View is the lines of the pane that are in sight, each as wide as it is.
//
// Drawn here and not by the viewport, which goes by lipgloss's count: on a terminal that has
// another (measure) it filled a line up to more cells than the pane has, and the frame around
// it cut the end off that line to make it fit.
func (p pane) View() string {
	w, h := p.Width(), p.Height()
	if w <= 0 || h <= 0 {
		return ""
	}
	from := min(max(p.YOffset(), 0), len(p.lines))
	shown := p.lines[from:min(from+h, len(p.lines))]
	aside := p.held().XOffset()
	out := make([]string, h)
	for i := range out {
		if i < len(shown) {
			// Four, as lipgloss draws a tab.
			out[i] = strings.ReplaceAll(shown[i], "\t", "    ")
		}
		out[i] = measure.Truncate(measure.TruncateLeft(out[i], aside, ""), w, "")
		out[i] += strings.Repeat(" ", max(w-measure.Width(out[i]), 0))
	}
	return strings.Join(out, "\n")
}

func (p pane) GetContent() string     { return p.held().GetContent() }
func (p pane) Width() int             { return p.held().Width() }
func (p pane) Height() int            { return p.held().Height() }
func (p pane) YOffset() int           { return p.held().YOffset() }
func (p pane) AtTop() bool            { return p.held().AtTop() }
func (p pane) AtBottom() bool         { return p.held().AtBottom() }
func (p pane) ScrollPercent() float64 { return p.held().ScrollPercent() }
func (p pane) TotalLineCount() int    { return p.held().TotalLineCount() }
