// Package picture makes pixels a terminal can be given out of the bytes of a picture
// (view.Image) somebody else sent.
//
// It is the only place that decodes one, and what leaves it is pixels: the bytes are a
// plugin's, or a file off the network, and none of them reaches a terminal as they came.
//
// A picture is measured before it is decoded. A PNG of a kilobyte can say it is fifty
// thousand pixels a side, and a decoder makes room for what the header says before it
// finds nothing behind it, so the header is read alone first (view.Image.Info) and held
// to a bound. It is decoded once, scaled down once to more than a terminal shows, and
// that is kept in place of what was decoded, which can be sixteen times the size.
//
// Nothing here recovers from a panic. The decoders are the standard library's, which are
// fuzzed there and here (FuzzReadingAPicture) and answer damaged bytes with an error;
// one that panicked would be a bug to fix, and a recover would hide it.
package picture

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"slices"

	"github.com/this-is-tobi/rta/pkg/view"
)

const (
	// most is how many pixels are decoded for one answer, its pictures together, since
	// a page can hold as many as it likes. A photograph is 12 to 24 million and as many
	// as 48 out of a phone, a page of a document at the size a printer wants 9. Each
	// takes four bytes decoded, and a few formats more.
	most = 50_000_000
	// mostSide is the most of them on one side. A picture that is one line of the fifty
	// million is no picture, and 65,535 is as long as a JPEG can say it is.
	mostSide = 1<<16 - 1
	// kept is how many pixels are kept of a picture, and so the most there are of it to
	// show. As many as it has to be read by: a page of a document is then 1,680 across,
	// about the pixels a terminal has across a large screen beside what else is on it.
	// Of all of them and not of one side, since a page is taller than it is wide and is
	// read by its width.
	kept = 4_000_000
	// drawn is how many there are at most in one drawn as wide as the room there is
	// (Wide). Four bytes each, and as many again on the way to the terminal.
	drawn = 16_000_000
	// written is how many there are at most in one drawn that way in half blocks, where
	// two of them are a character and the colours it is written in, some forty bytes. It
	// is five thousand lines of a wide terminal, and a hundred pages of a document.
	written = 2_000_000
	// passes is how many times over a JPEG may write its pixels for them to count once.
	// One that sharpens as it loads is written in about ten.
	passes = 20
)

// Set is the pictures of one answer, decoded: each a Picture, or what is wrong with it.
//
// Made off to the side of whatever draws them (ReadAll), and then only read. A picture
// is found by where its bytes are in memory, so the answer can be cleaned, masked and
// taken apart in between, all of which leave the bytes where they were.
type Set struct {
	read map[*byte]reading
}

type reading struct {
	picture *Picture
	err     *view.Error
}

// ReadAll decodes every picture in v, at whatever depth a page holds one, and nil where
// it holds none. It takes as long as decoding does, which for a photograph is long enough
// to notice, so a host with a screen to keep alive calls it where the answer arrives.
func ReadAll(v view.View) *Set { return readAll(v, most) }

func readAll(v view.View, left int) *Set {
	var s *Set
	eachImage(v, func(i view.Image) {
		if s == nil {
			s = &Set{read: map[*byte]reading{}}
		}
		if len(i.Data) == 0 {
			return
		}
		at := &i.Data[0]
		if _, done := s.read[at]; done {
			return
		}
		p, pixels, err := read(i, left)
		left -= pixels
		s.read[at] = reading{p, err}
	})
	return s
}

func eachImage(v view.View, f func(view.Image)) {
	switch t := v.(type) {
	case view.Image:
		f(t)
	case view.Sections:
		for _, s := range t.Items {
			eachImage(s.View, f)
		}
	}
}

// Of is the picture i is, or what is wrong with it. Neither, for one that is not of the
// answer s was made from, which a host then says in words.
func (s *Set) Of(i view.Image) (*Picture, *view.Error) {
	if _, err := i.Info(); err != nil {
		return nil, err
	}
	if s == nil || len(i.Data) == 0 {
		return nil, nil
	}
	r := s.read[&i.Data[0]]
	return r.picture, r.err
}

// read decodes one picture of at most left pixels, and says how many it decoded.
func read(i view.Image, left int) (*Picture, int, *view.Error) {
	info, err := i.Info()
	if err != nil {
		return nil, 0, err
	}
	pixels := info.Width * info.Height
	over := 1
	if info.Format == "jpeg" {
		over = timesOver(i.Data)
	}
	if info.Width > mostSide || info.Height > mostSide || pixels > left {
		say := "and rta draws at most 50 million of them"
		if left < most && pixels <= most {
			say = "and with the others here that is more than the 50 million rta draws of one answer"
		}
		return nil, 0, view.Errorf("core.image.toolarge", "the picture is %dx%d pixels, %s", info.Width, info.Height, say).
			WithHint("ask for a smaller one, or open the file in a program made for one this large")
	}
	if pixels *= over; pixels > left {
		return nil, 0, view.Errorf("core.image.toolarge", "the picture is %dx%d pixels written many times over, which takes too long to decode", info.Width, info.Height).
			WithHint("no program writes one so; if it is yours, save it again as a plain JPEG or a PNG")
	}
	img, derr := decode(info.Format, i.Data)
	if derr != nil {
		why := derr.Error()
		if errors.Is(derr, io.EOF) || errors.Is(derr, io.ErrUnexpectedEOF) {
			why = "it is cut short"
		}
		return nil, 0, view.Errorf("core.image.unreadable", "the picture cannot be read to its end: %s", why).
			WithHint("its bytes are damaged; ask for it again, or tell whoever made it")
	}
	size := image.Pt(info.Width, info.Height)
	held := laid(shrunk(img, size, ofAtMost(size, kept)))
	if info.Format == "jpeg" {
		held = upright(held, i.Data)
	}
	sum := sha256.Sum256(i.Data)
	return &Picture{ID: hex.EncodeToString(sum[:]), pixels: held}, pixels, nil
}

// timesOver is how many times the pixels of a JPEG count, for the passes it is written in.
//
// A pass goes over the whole picture and can be written in a hundred bytes, so a file of a
// megabyte can ask for ten thousand of them, which is minutes of work that its size in
// pixels says nothing of. A pass begins with these two bytes, and what is compressed never
// holds them. A preview or a profile in the head of the file can, a few times, which the
// room there is before a second one counts takes in.
func timesOver(data []byte) int {
	return max(1, (bytes.Count(data, []byte{0xff, 0xda})+passes-1)/passes)
}

// decode is the picture data holds, by the decoder of the format it was measured as.
// Of a GIF the first frame alone, which can be smaller than the picture and sit anywhere
// in it, as its bounds say.
func decode(format string, data []byte) (image.Image, error) {
	r := bytes.NewReader(data)
	switch format {
	case "png":
		return png.Decode(r)
	case "jpeg":
		return jpeg.Decode(r)
	case "gif":
		return gif.Decode(r)
	}
	return nil, errors.New("no decoder for " + format)
}

// Picture is a picture decoded and scaled down to be kept, with no pixel of it see-through.
type Picture struct {
	// ID is another for a picture of other bytes, and the same for the same ones.
	ID     string
	pixels *image.RGBA
}

// A picture too small to make out is drawn larger, up to this many cells a side: an icon
// of sixteen pixels is a cell and a half on a screen that draws pixels.
//
// denseCell is how many pixels tall a cell is on a screen that has twice as many to the
// inch as one that was made to show a pixel, or a larger letter on any: 14 for each time.
const (
	tinyCols  = 16
	tinyRows  = 8
	denseCell = 14
)

// Fitted is the picture in the room there is, in cells, of a terminal whose cell is cell
// pixels: the cells it takes, and its pixels, exactly as many as those cells have. What
// the last column and row have over is see-through.
//
// Never larger than one pixel of the picture to one of the screen, since what that adds
// is blur, except by a whole number of times, which leaves it as sharp as it was: a tiny
// one, and one with room to spare on a dense screen, where a pixel is too small to see
// and a diagram drawn one to one is half the size its author read it at.
func (p *Picture) Fitted(room, cell image.Point) (*image.RGBA, image.Point) {
	have := p.pixels.Rect.Size()
	times := max(1, min(tinyCols*cell.X/have.X, tinyRows*cell.Y/have.Y))
	space := image.Pt(max(1, room.X)*cell.X, max(1, room.Y)*cell.Y)
	for times < cell.Y/denseCell && have.X*(times+1) <= space.X && have.Y*(times+1) <= space.Y {
		times++
	}
	size := within(have.Mul(times), space)
	switch {
	case size == have:
		return inCells(p.pixels, cell)
	case size.X > have.X || size.Y > have.Y:
		return inCells(grown(p.pixels, size), cell)
	}
	return inCells(shrunk(p.pixels, have, size), cell)
}

// mostTimes is how many times its size a picture is drawn at most for the width of the
// room. An icon as wide as the screen is no easier to see than one a quarter of it.
const mostTimes = 4

// Wide is the picture as wide as cols cells, however tall that makes it, for a page that
// is read and scrolled: the cells it takes and its pixels, as Fitted says them.
//
// Larger than it is where it has to be, and by any amount, so what Fitted keeps clear of
// is done here: a letter too small to read is not made better by being sharp.
func (p *Picture) Wide(cols int, cell image.Point) (*image.RGBA, image.Point) {
	have := p.pixels.Rect.Size()
	across := min(max(1, cols)*cell.X, mostTimes*have.X)
	room := drawn
	if cell == Half {
		room = written
	}
	size := ofAtMost(image.Pt(across, max(1, (have.Y*across+have.X/2)/have.X)), room)
	switch {
	case size == have:
		return inCells(p.pixels, cell)
	case size.X > have.X || size.Y > have.Y:
		return inCells(smoothed(p.pixels, size), cell)
	}
	return inCells(shrunk(p.pixels, have, size), cell)
}

// inCells is pixels on as many whole cells as they take, and how many those are.
func inCells(pixels *image.RGBA, cell image.Point) (*image.RGBA, image.Point) {
	size := pixels.Rect.Size()
	cells := image.Pt((size.X+cell.X-1)/cell.X, (size.Y+cell.Y-1)/cell.Y)
	out := image.NewRGBA(image.Rect(0, 0, cells.X*cell.X, cells.Y*cell.Y))
	draw.Draw(out, pixels.Rect, pixels, image.Point{}, draw.Src)
	return out, cells
}

// ofAtMost is size made to have at most that many pixels with its proportions kept, and
// as it is where it has no more already. No side of it is less than one.
func ofAtMost(size image.Point, pixels int) image.Point {
	if size.X*size.Y <= pixels {
		return size
	}
	by := math.Sqrt(float64(pixels) / float64(size.X*size.Y))
	// A line many times as long as the bound allows stays a pixel thick, and is held to
	// the bound by its length.
	return image.Pt(min(max(1, int(float64(size.X)*by)), pixels), min(max(1, int(float64(size.Y)*by)), pixels))
}

// within is size made to fit in room with its proportions kept, and as it is where it
// fits already. No side of it is less than one.
func within(size, room image.Point) image.Point {
	if size.X <= room.X && size.Y <= room.Y {
		return size
	}
	if size.X*room.Y > size.Y*room.X {
		return image.Pt(room.X, max(1, (size.Y*room.X+size.X/2)/size.X))
	}
	return image.Pt(max(1, (size.X*room.Y+size.Y/2)/size.Y), room.Y)
}

// grown is src drawn larger, each of its pixels as a block of one colour.
func grown(src *image.RGBA, to image.Point) *image.RGBA {
	have := src.Rect.Size()
	out := image.NewRGBA(image.Rectangle{Max: to})
	for y := range to.Y {
		for x := range to.X {
			out.SetRGBA(x, y, src.RGBAAt(x*have.X/to.X, y*have.Y/to.Y))
		}
	}
	return out
}

// smoothed is src drawn larger, each pixel between those of src that are nearest to it.
func smoothed(src *image.RGBA, to image.Point) *image.RGBA {
	have := src.Rect.Size()
	out := image.NewRGBA(image.Rectangle{Max: to})
	across := between(have.X, to.X)
	for y, down := range between(have.Y, to.Y) {
		above, below := src.Pix[down.first*src.Stride:], src.Pix[down.second*src.Stride:]
		row := out.Pix[y*out.Stride:]
		for x, at := range across {
			for c := range 4 {
				top := int(above[4*at.first+c])*(whole-at.share) + int(above[4*at.second+c])*at.share
				foot := int(below[4*at.first+c])*(whole-at.share) + int(below[4*at.second+c])*at.share
				row[4*x+c] = uint8((top*(whole-down.share) + foot*down.share + whole*whole/2) / (whole * whole)) //nolint:gosec // an average of bytes
			}
		}
	}
	return out
}

// whole is what the shares of two neighbours add up to (neighbours).
const whole = 256

// neighbours are the two pixels of a line one of a longer line is between, and how much
// of it is the second, of whole.
type neighbours struct{ first, second, share int }

// between is, of a line of n pixels drawn in to of them, no fewer, the two each is
// between, measured from the middle of a pixel to the middle of a pixel: measured from
// their edges, the picture would sit half a pixel off to one side.
func between(n, to int) []neighbours {
	out := make([]neighbours, to)
	for i := range out {
		at := max(0, ((2*i+1)*n-to)*whole/(2*to))
		first := min(at/whole, n-1)
		out[i] = neighbours{first, min(first+1, n-1), at % whole}
	}
	return out
}

// shrunk is src, a picture of size pixels, drawn in to of them, no more either way: each
// pixel the average of all that it stands for, a pixel on the border of two counted in
// each by as much of it as is there. Sampling a few of them instead, which is what a
// terminal library does with a picture it is handed whole, loses the thin lines a page
// of a document is made of.
//
// The average is of colours weighted by how solid they are, as image.RGBA holds them, so
// a pixel nobody sees lends none of its colour to the edge beside it.
//
// src is read through strips of image.RGBA, since asking it for one pixel at a time
// takes several times as long, and what is outside its bounds is see-through.
func shrunk(src image.Image, size, to image.Point) *image.RGBA {
	const lines = 16
	cols, rows := shares(size.X, to.X), shares(size.Y, to.Y)
	strip := image.NewRGBA(image.Rect(0, 0, size.X, min(lines, size.Y)))
	out := image.NewRGBA(image.Rectangle{Max: to})
	// The row being summed and the one after it, which a line on their border is part
	// of, each with room for a share past the last column, which is none.
	here, next := make([]float32, 4*(to.X+1)), make([]float32, 4*(to.X+1))
	line := make([]float32, 4*(to.X+1))
	at := 0
	for y := range size.Y {
		if y%lines == 0 {
			clear(strip.Pix)
			draw.Draw(strip, strip.Rect, src, image.Pt(0, y), draw.Src)
		}
		clear(line)
		px := strip.Pix[(y%lines)*strip.Stride:]
		for x, c := range cols {
			for i := range 4 {
				v := float32(px[4*x+i])
				line[4*c.to+i] += v * c.here
				line[4*c.to+4+i] += v * c.next
			}
		}
		if rows[y].to != at {
			settle(out, at, here)
			at, here, next = rows[y].to, next, here
			clear(next)
		}
		for i, v := range line {
			here[i] += v * rows[y].here
			next[i] += v * rows[y].next
		}
	}
	settle(out, at, here)
	return out
}

// share is how much of one pixel of a picture falls in pixel to of the smaller one, and
// how much in the one after it.
type share struct {
	to         int
	here, next float32
}

// shares is the share of each of n pixels in a row of to, no more than n. What falls in
// one of those adds up to one.
func shares(n, to int) []share {
	out := make([]share, n)
	for i := range out {
		// In units of a pixel cut in n: the pixel is to of them long, and one of the
		// smaller picture's is n.
		start := i * to
		cell := start / n
		here := min(to, (cell+1)*n-start)
		out[i] = share{to: cell, here: float32(here) / float32(n), next: float32(to-here) / float32(n)}
	}
	return out
}

func settle(out *image.RGBA, y int, sums []float32) {
	row := out.Pix[y*out.Stride : (y+1)*out.Stride]
	for i := range row {
		row[i] = uint8(min(sums[i]+0.5, 255))
	}
}

// laid is pixels over a ground of one colour where any of them is see-through, and as
// they are where none is.
//
// A diagram on nothing is drawn in black by whoever had a white page in mind, and in
// white by whoever had a dark one, and on a terminal of the other kind it is not there at
// all. What the terminal's own background is cannot be known on every one, so the ground
// is chosen by the picture: light under a dark one and dark under a light one, and it
// reads on both.
func laid(pixels *image.RGBA) *image.RGBA {
	var light, solid int
	whole := true
	for p := range slices.Chunk(pixels.Pix, 4) {
		light += 299*int(p[0]) + 587*int(p[1]) + 114*int(p[2])
		solid += int(p[3])
		whole = whole && p[3] == 0xff
	}
	if whole {
		return pixels
	}
	ground := 0xf4
	if light > 1000*solid/2 {
		ground = 0x1e
	}
	for p := range slices.Chunk(pixels.Pix, 4) {
		under := ground * (0xff - int(p[3])) / 0xff
		for i := range 3 {
			p[i] = uint8(min(int(p[i])+under, 0xff)) //nolint:gosec // held to a byte beside it
		}
		p[3] = 0xff
	}
	return pixels
}
