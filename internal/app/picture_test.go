package app

import (
	"context"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/render/viewtest"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// `rta … > page.png` is the page, and only where the answer is the picture and goes to a
// pipe: a dry run's is a picture of what would be made, and a terminal is never handed
// bytes somebody else chose.
func TestAPictureGoesToAPipeAsTheFile(t *testing.T) {
	data := viewtest.PNG(12, 9)
	reg := registry.New()
	err := reg.Register(plugin.Plugin{
		Name: "draw", Summary: "draws",
		Capabilities: []plugin.Capability{{
			ID: "draw.page.show", Summary: "draw a page", Safety: plugin.Write,
			Run: func(context.Context, plugin.Request) (view.View, error) {
				return view.Image{Data: data, Alt: "a page", Warnings: []view.Error{{Code: "draw.font.missing", Message: "no font", Advisory: true}}}, nil
			},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	out, errOut, err := run(t, reg, "draw", "page", "show")
	if err != nil {
		t.Fatal(err)
	}
	if out != string(data) || !strings.Contains(errOut, "# draw.font.missing no font\n") {
		t.Errorf("a pipe is handed %d bytes of %d, and told %q", len(out), len(data), errOut)
	}
	words := func(name string, args ...string) {
		t.Helper()
		out, _, err := run(t, reg, append([]string{"draw", "page", "show"}, args...)...)
		if err != nil || strings.Contains(out, "PNG\r") || !strings.Contains(out, "a page") {
			t.Errorf("%s answers %q, %v", name, out, err)
		}
	}
	words("a dry run", "--dry-run")
	words("a report", "-o", "md")
	onATerminal(t)
	words("a terminal")
}
