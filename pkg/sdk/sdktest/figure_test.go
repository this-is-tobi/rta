package sdktest

import (
	"context"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A figure that names no number of its page is a line a dashboard can never
// draw a trend for, and nothing else would say so: the page reads the same.
func TestAFigureThatNamesNoNumberIsAFinding(t *testing.T) {
	check := func(kv view.KeyValue) *recorder {
		c := ok()
		c.Run = func(context.Context, plugin.Request) (view.View, error) { return kv, nil }
		rec := &recorder{}
		p := plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{c}}
		checkViews(rec, drive(rec, p, noConfig(), t.TempDir(), nil), noConfig())
		return rec
	}
	stray := view.KeyValue{
		Pairs:   []view.Pair{{Key: "mem", Value: "79%", Figure: "memory_percent"}},
		Numbers: map[string]float64{"mem_percent": 79},
	}
	if rec := check(stray); !strings.Contains(rec.errText(), `"memory_percent"`) {
		t.Errorf("a figure naming no number was accepted: %q", rec.errText())
	}
	named := view.KeyValue{
		Pairs:   []view.Pair{{Key: "mem", Value: "79%", Figure: "mem_percent"}},
		Numbers: map[string]float64{"mem_percent": 79},
	}
	if rec := check(named); len(rec.errs) > 0 {
		t.Errorf("a figure naming its number was refused: %s", rec.errText())
	}
}
