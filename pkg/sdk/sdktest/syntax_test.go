package sdktest

import (
	"context"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The host drops a word that names no language and draws the text plain, so the author
// is told, and told of a text that is said to be prose and code both.
func TestASyntaxTheHostDropsIsAFinding(t *testing.T) {
	check := func(v view.View) *recorder {
		c := ok()
		c.Run = func(context.Context, plugin.Request) (view.View, error) { return v, nil }
		rec := &recorder{}
		p := plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{c}}
		checkViews(rec, drive(rec, p, noConfig(), t.TempDir(), nil), noConfig())
		return rec
	}
	line := func(syntax string) view.View {
		return view.KeyValue{Pairs: []view.Pair{{Key: "body", Value: "{}", Syntax: syntax}}}
	}
	for name, v := range map[string]view.View{
		"a text": view.Text{Body: "{}", Syntax: "JSON"}, "a line": line("JSON"),
		"a section": view.Sections{Items: []view.Section{{ID: "a", Title: "A", View: view.Text{Body: "{}", Syntax: "JSON"}}}},
	} {
		if rec := check(v); !strings.Contains(rec.errText(), `"JSON"`) {
			t.Errorf("%s in no language was accepted: %q", name, rec.errText())
		}
	}
	if rec := check(view.Text{Body: "# a", Markdown: true, Syntax: "yaml"}); !strings.Contains(rec.errText(), "Markdown") {
		t.Errorf("a text that is markdown and yaml was accepted: %q", rec.errText())
	}
	for _, v := range []view.View{view.Text{Body: "{}", Syntax: "json"}, view.Text{Body: "# a", Markdown: true}, view.Text{Body: "a"}, line("json"), line("")} {
		if rec := check(v); len(rec.errs) > 0 {
			t.Errorf("%+v was refused: %s", v, rec.errText())
		}
	}
}
