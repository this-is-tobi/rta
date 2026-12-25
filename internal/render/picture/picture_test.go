package picture

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/draw"
	"image/gif"
	"image/jpeg"
	"image/png"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/render/viewtest"
	"github.com/this-is-tobi/rta/pkg/view"
)

func asPNG(t testing.TB, img image.Image) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

// claiming is a PNG whose header says it is w by h pixels, and which holds none.
func claiming(w, h uint32) []byte {
	head := binary.BigEndian.AppendUint32([]byte("IHDR"), w)
	head = append(binary.BigEndian.AppendUint32(head, h), 8, 2, 0, 0, 0)
	out := binary.BigEndian.AppendUint32([]byte("\x89PNG\r\n\x1a\n"), uint32(len(head)-4))
	return binary.BigEndian.AppendUint32(append(out, head...), crc32.ChecksumIEEE(head))
}

// only is the one picture of data, which has to be one.
func only(t testing.TB, data []byte) *Picture {
	t.Helper()
	i := view.Image{Data: data}
	p, err := ReadAll(i).Of(i)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// near is whether two colours are the same but for what rounding and a lossy format do.
func near(a, b color.RGBA, by int) bool {
	off := func(x, y uint8) bool { return max(x, y)-min(x, y) > uint8(by) }
	return !off(a.R, b.R) && !off(a.G, b.G) && !off(a.B, b.B) && !off(a.A, b.A)
}

var (
	red    = color.RGBA{R: 200, G: 20, B: 20, A: 255}
	green  = color.RGBA{R: 20, G: 200, B: 20, A: 255}
	blue   = color.RGBA{R: 20, G: 20, B: 200, A: 255}
	yellow = color.RGBA{R: 200, G: 200, B: 20, A: 255}
)

// quarters is a picture with a colour in each corner, which says which way up it is.
func quarters(w, h int) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	fill := func(r image.Rectangle, c color.RGBA) { draw.Draw(img, r, image.NewUniform(c), image.Point{}, draw.Src) }
	fill(image.Rect(0, 0, w/2, h/2), red)
	fill(image.Rect(w/2, 0, w, h/2), green)
	fill(image.Rect(0, h/2, w/2, h), blue)
	fill(image.Rect(w/2, h/2, w, h), yellow)
	return img
}

func checkQuarters(t *testing.T, name string, img *image.RGBA, by int) {
	t.Helper()
	size := img.Rect.Size()
	for _, c := range []struct {
		x, y int
		want color.RGBA
	}{
		{size.X / 4, size.Y / 4, red}, {3 * size.X / 4, size.Y / 4, green},
		{size.X / 4, 3 * size.Y / 4, blue}, {3 * size.X / 4, 3 * size.Y / 4, yellow},
	} {
		if got := img.RGBAAt(c.x, c.y); !near(got, c.want, by) {
			t.Errorf("%s: the pixel at %d,%d is %v, want %v", name, c.x, c.y, got, c.want)
		}
	}
}

func TestAPictureOfEachFormatIsDecoded(t *testing.T) {
	img := quarters(64, 48)
	var asJPEG, asGIF bytes.Buffer
	if err := jpeg.Encode(&asJPEG, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatal(err)
	}
	if err := gif.Encode(&asGIF, img, nil); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string][]byte{"png": asPNG(t, img), "jpeg": asJPEG.Bytes(), "gif": asGIF.Bytes()} {
		p := only(t, data)
		if got := p.pixels.Rect.Size(); got != img.Rect.Size() {
			t.Errorf("a %s is %v, want %v", name, got, img.Rect.Size())
		}
		checkQuarters(t, name, p.pixels, 50) // a GIF has 256 colours, and a JPEG is near
	}
}

// The first frame of a GIF is the picture, and where the frame is smaller than the
// picture, what is around it is not the first colour of its palette.
func TestAGIFIsItsFirstFrameWhereItSits(t *testing.T) {
	palette := color.Palette{red, blue, color.Transparent}
	first, second := image.NewPaletted(image.Rect(4, 2, 8, 6), palette), image.NewPaletted(image.Rect(0, 0, 16, 8), palette)
	for i := range first.Pix {
		first.Pix[i] = 1
	}
	var b bytes.Buffer
	if err := gif.EncodeAll(&b, &gif.GIF{
		Image: []*image.Paletted{first, second}, Delay: []int{1, 1},
		Config: image.Config{Width: 16, Height: 8, ColorModel: palette},
	}); err != nil {
		t.Fatal(err)
	}
	p := only(t, b.Bytes())
	if got := p.pixels.Rect.Size(); got != image.Pt(16, 8) {
		t.Fatalf("the picture is %v, want the canvas", got)
	}
	if got := p.pixels.RGBAAt(5, 3); !near(got, blue, 1) {
		t.Errorf("the frame is %v, want blue", got)
	}
	if got := p.pixels.RGBAAt(0, 0); near(got, red, 1) || near(got, blue, 1) || got.A != 255 {
		t.Errorf("around the frame is %v", got)
	}
}

// What a header claims is held to a bound before a decoder makes room for it.
func TestAPictureTooLargeIsRefusedInWords(t *testing.T) {
	for _, c := range []struct {
		w, h uint32
		says string
	}{
		{50_000, 50_000, "50000x50000"},
		{10_001, 5_000, "at most 50 million"},
		// Few enough in all, and no picture: one side is held too.
		{70_000, 10, "70000x10"},
		{10, 70_000, "10x70000"},
		{1<<31 - 1, 1, "2147483647x1"},
	} {
		i := view.Image{Data: claiming(c.w, c.h)}
		p, err := ReadAll(i).Of(i)
		if p != nil || err == nil || err.Code != "core.image.toolarge" || !strings.Contains(err.Message, c.says) || err.Hint == "" {
			t.Errorf("%dx%d: %v, %v", c.w, c.h, p, err)
		}
	}
	// At the bound it is decoded, and found to hold nothing.
	i := view.Image{Data: claiming(40, 25)}
	if _, err := readAll(i, 1000).Of(i); err == nil || err.Code != "core.image.unreadable" {
		t.Errorf("a picture of all there is room for is %v", err)
	}
}

// The bound is an answer's and not a picture's: a page can hold as many as it likes.
func TestAnAnswersPicturesAreHeldToTheBoundTogether(t *testing.T) {
	img := func(shade uint8) view.Image {
		plain := image.NewGray(image.Rect(0, 0, 10, 10))
		plain.Pix[0] = shade
		return view.Image{Data: asPNG(t, plain)}
	}
	one, two, three := img(1), img(2), img(3)
	again := one
	page := view.Sections{Items: []view.Section{
		{View: one}, {View: again}, {View: view.Sections{Items: []view.Section{{View: two}}}}, {View: view.Text{}}, {View: three}, {},
	}}
	s := readAll(page, 250)
	for name, i := range map[string]view.Image{"the first": one, "the same one again": again, "the second": two} {
		if p, err := s.Of(i); p == nil || err != nil {
			t.Errorf("%s is %v, %v", name, p, err)
		}
	}
	if p, err := s.Of(three); p != nil || err == nil || err.Code != "core.image.toolarge" || !strings.Contains(err.Message, "with the others here") {
		t.Errorf("the one past the bound is %v, %v", p, err)
	}
}

// inPasses is a JPEG of w by h pixels written in that many passes, none of which says
// anything: each is a head and a run of nothing for every block there is.
func inPasses(w, h, passes int) []byte {
	var b bytes.Buffer
	segment := func(marker byte, body ...byte) {
		b.Write([]byte{0xff, marker, 0, byte(len(body) + 2)})
		b.Write(body)
	}
	b.Write([]byte{0xff, 0xd8})
	segment(0xdb, append([]byte{0}, bytes.Repeat([]byte{1}, 64)...)...)
	segment(0xc2, 8, byte(h>>8), byte(h), byte(w>>8), byte(w), 1, 1, 0x11, 0)
	// One code of one bit, which is a run of 16,384 blocks and 14 bits more of them.
	segment(0xc4, append(append([]byte{0x10, 1}, make([]byte, 15)...), 0xe0)...)
	runs := (w+7)/8*((h+7)/8)/(1<<14) + 1
	for range passes {
		segment(0xda, 1, 1, 0, 1, 63, 0)
		b.Write(make([]byte, runs*15/8+1))
	}
	b.Write([]byte{0xff, 0xd9})
	return b.Bytes()
}

// A file of a few kilobytes can ask for its pixels to be gone over a thousand times, so
// they are held to the bound as many times as that is, and not refused for the ten times
// a picture that sharpens as it loads takes.
func TestTheTimesAPictureIsWrittenOverCount(t *testing.T) {
	const w, h = 64, 48
	for times, ok := range map[int]bool{1: true, passes: true, passes + 1: false, 40 * passes: false} {
		i := view.Image{Data: inPasses(w, h, times)}
		p, err := readAll(i, w*h).Of(i)
		if ok && (p == nil || err != nil) {
			t.Errorf("written %d times over it is refused: %v", times, err)
		}
		if !ok && (p != nil || err == nil || err.Code != "core.image.toolarge" || !strings.Contains(err.Message, "64x48 pixels written many times over")) {
			t.Errorf("written %d times over it is %v, %v", times, p, err)
		}
	}
	many, plain := view.Image{Data: inPasses(w, h, 3*passes)}, view.Image{Data: asPNG(t, quarters(w, h))}
	s := readAll(view.Sections{Items: []view.Section{{View: many}, {View: plain}}}, 3*w*h)
	if p, err := s.Of(many); p == nil || err != nil {
		t.Errorf("with room for its three times it is %v, %v", p, err)
	}
	if p, err := s.Of(plain); p != nil || err == nil || err.Code != "core.image.toolarge" {
		t.Errorf("the one beside it, with no room left, is %v, %v", p, err)
	}
}

func TestDamagedPicturesAreSaidToBe(t *testing.T) {
	whole := asPNG(t, quarters(64, 48))
	var b bytes.Buffer
	if err := jpeg.Encode(&b, quarters(64, 48), nil); err != nil {
		t.Fatal(err)
	}
	wrong := slices.Clone(whole)
	wrong[len(wrong)/2] ^= 0xff
	for name, c := range map[string]struct {
		data []byte
		says string
	}{
		"a PNG cut short": {whole[:len(whole)/2], "cannot be read"}, "a JPEG cut short": {b.Bytes()[:b.Len()/2], "cut short"},
		"a PNG with a byte wrong": {wrong, "cannot be read"},
	} {
		i := view.Image{Data: c.data}
		if p, err := ReadAll(i).Of(i); p != nil || err == nil || err.Code != "core.image.unreadable" || !strings.Contains(err.Message, c.says) {
			t.Errorf("%s is %v, %v", name, p, err)
		}
	}
	for name, i := range map[string]view.Image{"nothing": {}, "a page": {Data: []byte("<html>")}} {
		if p, err := ReadAll(i).Of(i); p != nil || err == nil {
			t.Errorf("%s is %v, %v", name, p, err)
		}
	}
}

// A picture that was never read is no picture and no error: whoever draws it has words.
func TestAPictureNobodyReadIsNeither(t *testing.T) {
	if s := ReadAll(view.Text{Body: "a"}); s != nil {
		t.Errorf("a text holds %v", s)
	}
	i := view.Image{Data: asPNG(t, quarters(4, 4))}
	for name, s := range map[string]*Set{"no set": nil, "another answer's": ReadAll(view.Image{Data: asPNG(t, quarters(4, 4))})} {
		if p, err := s.Of(i); p != nil || err != nil {
			t.Errorf("%s has %v, %v", name, p, err)
		}
	}
}

// What is kept is no more than a terminal shows, whatever came.
func TestWhatIsKeptIsScaledDown(t *testing.T) {
	p := only(t, asPNG(t, quarters(2000, 8000)))
	if got := p.pixels.Rect.Size(); got != image.Pt(1000, 4000) {
		t.Errorf("kept as %v", got)
	}
	checkQuarters(t, "scaled down", p.pixels, 1)
}

// Each pixel of a picture drawn smaller is the average of all it stands for, whatever
// the size it is brought to: a black line in a white page is grey and never gone.
func TestAThinLineIsNotLostInASmallerPicture(t *testing.T) {
	for _, to := range []int{1, 3, 7, 40, 64, 99, 100} {
		img := image.NewGray(image.Rect(0, 0, 100, 100))
		for i := range img.Pix {
			img.Pix[i] = 255
		}
		for i := range 100 {
			img.SetGray(37, i, color.Gray{})
			img.SetGray(i, 71, color.Gray{})
		}
		out := shrunk(img, image.Pt(100, 100), image.Pt(to, to))
		sum := 0
		for i := 0; i < len(out.Pix); i += 4 {
			sum += int(out.Pix[i])
		}
		// 199 of the ten thousand pixels are black, at every size.
		want := 255 * (10_000 - 199) / 10_000
		if got := sum / (to * to); got < want-1 || got > want+1 {
			t.Errorf("at %d a side the page is %d on average, want %d", to, got, want)
		}
		if to < 40 {
			continue
		}
		for name, at := range map[string]color.RGBA{"down": out.RGBAAt(37*to/100, 0), "across": out.RGBAAt(0, 71*to/100)} {
			if at.R > 210 {
				t.Errorf("at %d a side the line %s is %v", to, name, at)
			}
		}
	}
}

// A picture drawn on nothing reads on a terminal of either kind: what is dark in it is
// laid on light, and what is light on dark.
func TestAPictureDrawnOnNothingIsLaidOnWhatItReadsOn(t *testing.T) {
	for name, ink := range map[string]uint8{"dark": 10, "light": 245} {
		img := image.NewNRGBA(image.Rect(0, 0, 20, 20))
		for i := range 20 {
			img.SetNRGBA(i, 10, color.NRGBA{R: ink, G: ink, B: ink, A: 255})
			// A pixel nobody sees has a colour as well, and it is no part of this.
			img.SetNRGBA(i, 2, color.NRGBA{R: 255 - ink, G: 255 - ink, B: 255 - ink})
		}
		p := only(t, asPNG(t, img))
		line, ground := p.pixels.RGBAAt(5, 10), p.pixels.RGBAAt(5, 2)
		if !near(line, color.RGBA{R: ink, G: ink, B: ink, A: 255}, 1) {
			t.Errorf("%s ink became %v", name, line)
		}
		if far := max(line.R, ground.R) - min(line.R, ground.R); far < 150 || ground.A != 255 {
			t.Errorf("%s ink is laid on %v, which is %d from it", name, ground, far)
		}
	}
}

func TestAPictureIsFittedToItsRoom(t *testing.T) {
	screen := image.Pt(10, 20)
	for _, c := range []struct {
		name       string
		w, h       int
		room, cell image.Point
		cells      image.Point
	}{
		{name: "as it is", w: 200, h: 100, room: image.Pt(80, 24), cell: screen, cells: image.Pt(20, 5)},
		{name: "not a whole number of cells", w: 205, h: 101, room: image.Pt(80, 24), cell: screen, cells: image.Pt(21, 6)},
		{name: "wide", w: 1600, h: 400, room: image.Pt(80, 24), cell: screen, cells: image.Pt(80, 10)},
		{name: "tall", w: 400, h: 1600, room: image.Pt(80, 24), cell: screen, cells: image.Pt(12, 24)},
		{name: "in half blocks", w: 1000, h: 1000, room: image.Pt(80, 24), cell: Half, cells: image.Pt(48, 24)},
		{name: "an icon", w: 16, h: 16, room: image.Pt(80, 24), cell: screen, cells: image.Pt(16, 8)},
		{name: "a line", w: 1600, h: 1, room: image.Pt(80, 24), cell: screen, cells: image.Pt(80, 1)},
		// Twice as many pixels to the inch, and a pixel is drawn as two by two while it fits.
		{name: "on a dense screen", w: 200, h: 100, room: image.Pt(80, 24), cell: image.Pt(16, 32), cells: image.Pt(25, 7)},
		{name: "on a dense screen with no room for twice", w: 700, h: 100, room: image.Pt(80, 24), cell: image.Pt(16, 32), cells: image.Pt(44, 4)},
		{name: "on a dense screen with no height for twice", w: 100, h: 400, room: image.Pt(80, 24), cell: image.Pt(16, 32), cells: image.Pt(7, 13)},
		{name: "in no room", w: 200, h: 100, room: image.Pt(0, -3), cell: screen, cells: image.Pt(1, 1)},
	} {
		p := only(t, asPNG(t, quarters(c.w, c.h)))
		pixels, cells := p.Fitted(c.room, c.cell)
		if cells != c.cells {
			t.Errorf("%s: takes %v cells, want %v", c.name, cells, c.cells)
		}
		if want := image.Pt(cells.X*c.cell.X, cells.Y*c.cell.Y); pixels.Rect.Size() != want {
			t.Errorf("%s: %v pixels for %v cells", c.name, pixels.Rect.Size(), cells)
		}
	}
	// What a whole number of cells has over is left see-through, and the picture is not
	// stretched into it.
	pixels, _ := only(t, asPNG(t, quarters(205, 101))).Fitted(image.Pt(80, 24), screen)
	if a, b := pixels.RGBAAt(204, 100).A, pixels.RGBAAt(205, 101).A; a != 255 || b != 0 {
		t.Errorf("the last pixel is %d solid and the one past it %d", a, b)
	}
	dense, _ := only(t, asPNG(t, quarters(200, 100))).Fitted(image.Pt(80, 24), image.Pt(16, 32))
	if a, b := dense.RGBAAt(199, 0), dense.RGBAAt(200, 0); a != red || b != green {
		t.Errorf("the edge of one drawn twice as large is %v and %v", a, b)
	}
	// An icon grows by a whole number of times, so its edges stay where they were.
	icon, _ := only(t, asPNG(t, quarters(16, 16))).Fitted(image.Pt(80, 24), screen)
	checkQuarters(t, "an icon", icon, 0)
	if a, b := icon.RGBAAt(79, 0), icon.RGBAAt(80, 0); a != red || b != green {
		t.Errorf("the edge of an icon is %v and %v", a, b)
	}
}

func TestHalfBlocksAreAPixelOverAnother(t *testing.T) {
	pixels, cells := only(t, asPNG(t, quarters(16, 15))).Fitted(image.Pt(80, 24), Half)
	if cells != image.Pt(16, 8) {
		t.Fatalf("%v cells", cells)
	}
	lines := strings.Split(strings.TrimSuffix(Blocks(pixels), "\n"), "\n")
	if len(lines) != 8 {
		t.Fatalf("%d lines", len(lines))
	}
	for i, line := range lines {
		if got := ansi.Strip(line); got != strings.Repeat("▀", 16) {
			t.Errorf("line %d is %q", i, got)
		}
		if !strings.HasSuffix(line, "\x1b[0m") {
			t.Errorf("line %d leaves its colours on: %q", i, line)
		}
	}
	// The row on the border of the two halves, whose upper pixel is of the one and whose
	// lower is of the other; a colour is written when it changes and not for each cell.
	want := "\x1b[38;2;200;20;20m\x1b[48;2;20;20;200m▀▀▀▀▀▀▀▀\x1b[38;2;20;200;20m\x1b[48;2;200;200;20m▀▀▀▀▀▀▀▀\x1b[0m"
	if lines[3] != want {
		t.Errorf("the border is\n%q\nwant\n%q", lines[3], want)
	}
	if !strings.Contains(lines[7], "\x1b[49m") {
		t.Errorf("half a line with no picture in it has a background: %q", lines[7])
	}
}

// The same bytes are the same picture, and others are another, which is what a terminal
// that keeps what it was sent tells them apart by.
func TestAPictureIsKnownByItsBytes(t *testing.T) {
	a, again, b := only(t, viewtest.PNG(20, 10)), only(t, viewtest.PNG(20, 10)), only(t, viewtest.PNG(20, 11))
	if a.ID == "" || a.ID != again.ID || a.ID == b.ID {
		t.Errorf("%q, %q and %q", a.ID, again.ID, b.ID)
	}
}

// A page is read by its width, so it has the whole of it, however tall that makes it.
func TestAPageIsAsWideAsItsRoom(t *testing.T) {
	screen := image.Pt(10, 20)
	for _, c := range []struct {
		name   string
		w, h   int
		cols   int
		cell   image.Point
		pixels image.Point // of the picture, without what its last cells have over
	}{
		{"wider than the room", 1200, 1800, 80, screen, image.Pt(800, 1200)},
		{"as wide", 800, 1010, 80, screen, image.Pt(800, 1010)},
		{"narrower", 600, 900, 80, screen, image.Pt(800, 1200)},
		{"by less than a whole number of times", 700, 700, 80, image.Pt(16, 32), image.Pt(1280, 1280)},
		{"an icon", 16, 16, 80, screen, image.Pt(64, 64)},
		{"in half blocks", 1000, 1000, 80, Half, image.Pt(80, 80)},
		{"in no room", 200, 100, -4, screen, image.Pt(10, 5)},
		{"past what is drawn", 1000, 4000, 400, screen, image.Pt(2000, 8000)},
		{"a line", 3, 9000, 80, screen, image.Pt(12, 36000)},
		{"past what is written in half blocks", 100, 10000, 200, Half, image.Pt(141, 14142)},
	} {
		pixels, cells := only(t, asPNG(t, quarters(c.w, c.h))).Wide(c.cols, c.cell)
		if want := image.Pt((c.pixels.X+c.cell.X-1)/c.cell.X, (c.pixels.Y+c.cell.Y-1)/c.cell.Y); cells != want {
			t.Errorf("%s: takes %v cells, want %v", c.name, cells, want)
			continue
		}
		if want := image.Pt(cells.X*c.cell.X, cells.Y*c.cell.Y); pixels.Rect.Size() != want {
			t.Errorf("%s: %v pixels for %v cells", c.name, pixels.Rect.Size(), cells)
		}
		in, over := pixels.RGBAAt(c.pixels.X-1, c.pixels.Y-1), pixels.RGBAAt(c.pixels.X, c.pixels.Y)
		if in.A != 255 || over.A != 0 {
			t.Errorf("%s: the last pixel is %v and the one past it %v", c.name, in, over)
		}
	}
}

// Drawn larger by any amount, a picture keeps its place and has no steps in it: each
// pixel is between the ones it came from.
func TestALargerPictureIsSmooth(t *testing.T) {
	src := image.NewRGBA(image.Rect(0, 0, 2, 2))
	copy(src.Pix, []byte{0, 0, 0, 255, 200, 200, 200, 255, 0, 0, 0, 255, 200, 200, 200, 255})
	got := smoothed(src, image.Pt(8, 5))
	for y := range 5 {
		was := -1
		for x, want := range []int{0, 0, 25, 75, 125, 175, 200, 200} {
			c := got.RGBAAt(x, y)
			if d := int(c.R) - want; d < -1 || d > 1 || c.A != 255 || c.R != c.G || c.G != c.B {
				t.Errorf("%d,%d is %v, want %d", x, y, c, want)
			}
			if int(c.R) < was {
				t.Errorf("%d,%d goes back to %d after %d", x, y, c.R, was)
			}
			was = int(c.R)
		}
	}
	large, _ := only(t, asPNG(t, quarters(60, 44))).Wide(17, image.Pt(10, 20))
	checkQuarters(t, "drawn larger", large.SubImage(image.Rect(0, 0, 170, 125)).(*image.RGBA), 0)
}
