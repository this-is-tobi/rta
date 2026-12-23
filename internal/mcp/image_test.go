package mcp

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/render/viewtest"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A model has no use for a picture's bytes and little room for them. It is told what
// the picture is and what it shows, and that a person can look at it, so it asks
// instead of reading a picture nobody mentions as an answer that failed to arrive.
func TestAModelIsToldOfAPictureAndNotSentIt(t *testing.T) {
	picture := view.Image{Data: viewtest.PNG(900, 700), Alt: "page 2 of invoice.pdf",
		Warnings: []view.Error{{Code: "demo.font", Message: "drawn without its font", Advisory: true}}}
	if len(picture.Data) < maxResultBytes {
		t.Fatalf("the picture is %d bytes, which would fit an answer sent whole", len(picture.Data))
	}
	type told struct {
		Type, Alt, Format    string
		Width, Height, Bytes int
		Data                 *string
		Warnings             []struct {
			Code, Message, Hint string
			Advisory            bool
		}
	}
	check := func(name string, got told) {
		if got.Type != "image" || got.Alt != picture.Alt || got.Format != "png" || got.Width != 900 || got.Height != 700 || got.Bytes != len(picture.Data) {
			t.Errorf("%s is told %+v", name, got)
		}
		if got.Data != nil {
			t.Errorf("%s is sent %d characters of the picture", name, len(*got.Data))
		}
		if len(got.Warnings) != 2 || got.Warnings[0].Code != "demo.font" {
			t.Fatalf("%s is told %+v beside it", name, got.Warnings)
		}
		if w := got.Warnings[1]; w.Code != "core.mcp.image.unsent" || !w.Advisory || w.Hint == "" || !strings.Contains(w.Message, "a person sees it") {
			t.Errorf("%s is not told a person can see it: %+v", name, w)
		}
	}

	text, isErr := sent(t, picture)
	var alone told
	if err := json.Unmarshal([]byte(text), &alone); err != nil || isErr {
		t.Fatalf("error %v, %v: %.200s", isErr, err, text)
	}
	check("a picture", alone)

	text, isErr = sent(t, view.Sections{Items: []view.Section{{ID: "page", Title: "Page", View: picture}, {ID: "of", Title: "Of", View: view.Text{Body: "b"}}}})
	var page struct {
		Items    []struct{ View told }
		Warnings []any
	}
	if err := json.Unmarshal([]byte(text), &page); err != nil || isErr || len(page.Items) != 2 {
		t.Fatalf("error %v, %v: %.200s", isErr, err, text)
	}
	check("a page's picture", page.Items[0].View)
	if len(picture.Warnings) != 1 || !slices.Equal(picture.Data, viewtest.PNG(900, 700)) {
		t.Error("telling a model of the picture changed the picture")
	}
}
