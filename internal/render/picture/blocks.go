package picture

import (
	"fmt"
	"image"
	"image/color"
	"strings"
)

// Half is the cell of a picture drawn in half blocks: one pixel wide and two tall, the
// upper one the character's colour and the lower its background's.
var Half = image.Pt(1, 2)

// Blocks is pixels, as Fitted gives them for a cell of Half, drawn in half blocks: a line
// for each two rows of them. For a terminal of 256 colours or more, whose writer brings
// the colours down to what it has.
//
// Each line ends with the colours put back, since a background left on is painted to the
// edge of the window by a terminal that scrolls.
func Blocks(pixels *image.RGBA) string {
	const none, put = "\x1b[49m", "\x1b[0m"
	var b strings.Builder
	size := pixels.Rect.Size()
	for y := 0; y < size.Y; y += 2 {
		var fore, back string
		for x := range size.X {
			top, under := pixels.RGBAAt(x, y), color.RGBA{}
			if y+1 < size.Y {
				under = pixels.RGBAAt(x, y+1)
			}
			f, k := fmt.Sprintf("\x1b[38;2;%d;%d;%dm", top.R, top.G, top.B), none
			if under.A > 0 {
				k = fmt.Sprintf("\x1b[48;2;%d;%d;%dm", under.R, under.G, under.B)
			}
			if f != fore {
				b.WriteString(f)
				fore = f
			}
			if k != back {
				b.WriteString(k)
				back = k
			}
			b.WriteString("▀")
		}
		b.WriteString(put + "\n")
	}
	return b.String()
}
