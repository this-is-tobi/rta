package tui

import (
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Every kind of answer that carries warnings is headed by them above the
// fold, as a table and a page are, and a tile is graded by the ones that say
// something is missing. A key/value list, a text, a tree and a chart carried
// none until they could: a line above a value that a lookalike name stands
// beside has to say so, or the warning under the value is below the fold.
func TestEveryKindIsHeadedAndGradedByItsWarnings(t *testing.T) {
	c := plugin.Capability{ID: "demo.get", Safety: plugin.Read}
	advisory := []view.Error{{Code: "demo.look.alike", Message: "another name is drawn the same", Advisory: true}}
	missing := []view.Error{{Code: "demo.walk", Message: "a folder was not entered"}}
	kinds := map[string]func([]view.Error) view.View{
		"text": func(ws []view.Error) view.View { return view.Text{Body: "value", Warnings: ws} },
		"keyvalue": func(ws []view.Error) view.View {
			return view.KeyValue{Pairs: []view.Pair{{Key: "k", Value: "v"}}, Warnings: ws}
		},
		"tree": func(ws []view.Error) view.View { return view.Tree{Roots: []view.Node{{Label: "root"}}, Warnings: ws} },
		"chart": func(ws []view.Error) view.View {
			return view.Chart{Kind: view.ChartBar, Series: []view.Series{{Name: "cpu", Points: []float64{1}}}, Warnings: ws}
		},
	}
	for name, kind := range kinds {
		m := Model{current: c, result: resultMsg{cap: c, view: kind(advisory)}}
		if got := plain(m.resultMeta()); !strings.Contains(got, "⚠ 1 warning") || strings.Contains(got, "partial") {
			t.Errorf("%s with an advisory: meta = %q, want \"⚠ 1 warning\"", name, got)
		}
		if g := gradedFacts(kind(advisory)).grade; g != gradeNone {
			t.Errorf("%s with an advisory grades %v, want none", name, g)
		}
		m.result.view = kind(missing)
		if got := plain(m.resultMeta()); !strings.Contains(got, "⚠ partial (1 warning)") {
			t.Errorf("%s with a missing part: meta = %q, want it headed partial", name, got)
		}
		if g := gradedFacts(kind(missing)).grade; g != gradeWarn {
			t.Errorf("%s with a missing part grades %v, want a warning", name, g)
		}
		m.result.view = kind(nil)
		if got := plain(m.resultMeta()); strings.Contains(got, "⚠") {
			t.Errorf("%s with nothing to warn of: meta = %q", name, got)
		}
	}
}
