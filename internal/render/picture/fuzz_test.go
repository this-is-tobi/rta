package picture

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/gif"
	"image/jpeg"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// Whatever the bytes, they are a picture of the size they said or an error that says
// why not, and never a panic: a plugin sent them, or a file somebody was given.
//
// Held to fewer pixels than an answer is, so a header that claims fifty million is
// refused by the same rule and does not spend the run making room for them.
func FuzzReadingAPicture(f *testing.F) {
	whole := asPNG(f, quarters(9, 5))
	f.Add(whole)
	f.Add(whole[:len(whole)/2])
	f.Add(claiming(500, 500))
	f.Add(claiming(1<<31-1, 1<<31-1))
	for _, encode := range []func(*bytes.Buffer) error{
		func(b *bytes.Buffer) error { return jpeg.Encode(b, quarters(9, 5), nil) },
		func(b *bytes.Buffer) error { return gif.Encode(b, quarters(9, 5), nil) },
	} {
		var b bytes.Buffer
		if err := encode(&b); err != nil {
			f.Fatal(err)
		}
		f.Add(b.Bytes())
	}
	f.Add(taken(f, quarters(9, 5), 6, binary.LittleEndian))
	f.Fuzz(func(t *testing.T, data []byte) {
		const room = 1 << 16
		i := view.Image{Data: data}
		p, err := readAll(i, room).Of(i)
		if (p == nil) == (err == nil) {
			t.Fatalf("%d bytes are %v and %v", len(data), p, err)
		}
		if err != nil {
			if err.Code == "" || err.Message == "" {
				t.Fatalf("an error that says nothing: %+v", err)
			}
			return
		}
		info, err := i.Info()
		if err != nil {
			t.Fatal(err)
		}
		if info.Width*info.Height > room {
			t.Fatalf("%dx%d was decoded", info.Width, info.Height)
		}
		// On its side where the file says it was taken so.
		if got, want := p.pixels.Rect.Size(), within(image.Pt(info.Width, info.Height), image.Pt(keptSide, keptSide)); got != want && got != image.Pt(want.Y, want.X) {
			t.Fatalf("a picture of %dx%d is kept as %v, want %v", info.Width, info.Height, got, want)
		}
		for at := 3; at < len(p.pixels.Pix); at += 4 {
			if p.pixels.Pix[at] != 0xff {
				t.Fatalf("pixel %d is see-through", at/4)
			}
		}
		pixels, cells := p.Fitted(image.Pt(40, 12), image.Pt(3, 7))
		if cells.X < 1 || cells.Y < 1 || cells.X > 40 || cells.Y > 12 || pixels.Rect.Size() != image.Pt(3*cells.X, 7*cells.Y) {
			t.Fatalf("%v pixels in %v cells", pixels.Rect.Size(), cells)
		}
	})
}
