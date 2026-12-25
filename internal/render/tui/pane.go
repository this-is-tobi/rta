package tui

import (
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"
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
	p.change(func(v *viewport.Model) { v.SetContentLines(ls) })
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

func (p pane) View() string           { return p.held().View() }
func (p pane) GetContent() string     { return p.held().GetContent() }
func (p pane) Width() int             { return p.held().Width() }
func (p pane) Height() int            { return p.held().Height() }
func (p pane) YOffset() int           { return p.held().YOffset() }
func (p pane) AtTop() bool            { return p.held().AtTop() }
func (p pane) AtBottom() bool         { return p.held().AtBottom() }
func (p pane) ScrollPercent() float64 { return p.held().ScrollPercent() }
func (p pane) TotalLineCount() int    { return p.held().TotalLineCount() }
