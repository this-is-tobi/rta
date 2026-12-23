package sdktest

import (
	"context"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/render/viewtest"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A picture nobody can be shown, or nobody is told of, is right on the author's screen
// and wrong on every other, so the author is told of it here.
func TestAPictureNobodyIsToldOfIsAFinding(t *testing.T) {
	check := func(v view.View) *recorder {
		c := ok()
		c.Run = func(context.Context, plugin.Request) (view.View, error) { return v, nil }
		rec := &recorder{}
		p := plugin.Plugin{Name: "demo", Summary: "demo", Capabilities: []plugin.Capability{c}}
		checkViews(rec, drive(rec, p, noConfig(), t.TempDir(), nil), noConfig())
		return rec
	}
	whole := viewtest.PNG(8, 8)
	for name, c := range map[string]struct {
		v    view.View
		says string
	}{
		"no words":     {view.Image{Data: whole, Alt: " "}, "no Alt"},
		"no bytes":     {view.Image{Alt: "a cat"}, "no bytes"},
		"another file": {view.Image{Data: []byte("RIFF....WEBP"), Alt: "a cat"}, "not a PNG"},
		"half a file":  {view.Image{Data: whole[:len(whole)/2], Alt: "a cat"}, "cannot be read to its end"},
		"in a page": {view.Sections{Items: []view.Section{
			{ID: "a", Title: "A", View: view.Image{Data: whole}},
		}}, "no Alt"},
	} {
		if rec := check(c.v); !strings.Contains(rec.errText(), c.says) {
			t.Errorf("%s: want a finding saying %q, got %q", name, c.says, rec.errText())
		}
	}
	if rec := check(view.Image{Data: whole, Alt: "a cat"}); len(rec.errs) > 0 {
		t.Errorf("a whole picture was refused: %s", rec.errText())
	}
}
