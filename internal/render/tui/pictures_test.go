package tui

import (
	"context"
	"fmt"
	"image"
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/render/picture"
	"github.com/this-is-tobi/rta/internal/render/viewtest"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// drawing is a terminal that draws pixels, in cells of ten by twenty of them.
var drawing = tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty, CellWidth: 10, CellHeight: 20}

// onPictures is v on the result pane of a terminal that draws pictures, decoded as a run
// hands it over.
func onPictures(t *testing.T, v view.View, w, h int) Model {
	t.Helper()
	m := onResult(t, view.Text{Body: "before"})
	m = sent(t, sent(t, m, tea.ColorProfileMsg{Profile: colorprofile.TrueColor}), drawing)
	m = sent(t, m, tea.WindowSizeMsg{Width: w, Height: h})
	return sent(t, m, resultMsg{cap: m.current, view: v, pictures: picture.ReadAll(v)})
}

// smallCells is a terminal whose cells are a few pixels, for pictures to match: what a picture
// covers is a matter of how the two compare, and the time is all in the pixels.
func smallCells() tea.ImageSupportMsg {
	small := drawing
	small.CellWidth, small.CellHeight = 4, 8
	return small
}

func pagePicture() view.Image {
	return view.Image{Data: viewtest.PNG(400, 300), Alt: "page 2 of invoice.pdf"}
}

// seen is the cells of the frame a picture covers.
func seen(i tea.Image) image.Rectangle {
	return image.Rect(i.X, i.Y, i.X+i.Width, i.Y+i.Height).Intersect(*i.Clip)
}

// checkPictures holds every picture of the frame to the lines left for it: what it covers
// is blank, and inside the borders of the pane, whatever has happened to the pane. It
// answers how many are in sight.
func checkPictures(t *testing.T, said string, m Model) (inSight int) {
	t.Helper()
	v := m.View()
	lines := strings.Split(v.Content, "\n")
	for _, i := range v.Images {
		cells := seen(i)
		if cells.Empty() {
			continue
		}
		inSight++
		if cells.Max.Y > len(lines) {
			t.Fatalf("%s: a picture on lines %d to %d of a frame of %d", said, cells.Min.Y, cells.Max.Y, len(lines))
		}
		for y := cells.Min.Y; y < cells.Max.Y; y++ {
			if under := ansi.Strip(ansi.Cut(lines[y], cells.Min.X, cells.Max.X)); strings.TrimSpace(under) != "" {
				t.Fatalf("%s: a picture at %v is over %q, on line %d of\n%s", said, cells, under, y, plain(v.Content))
			}
			if edge := ansi.Strip(ansi.Cut(lines[y], 0, 2)); strings.TrimSpace(edge) == "" {
				t.Fatalf("%s: line %d of a picture at %v is not on the pane:\n%s", said, y, cells, plain(v.Content))
			}
		}
	}
	return inSight
}

// The words, a blank line, and the picture over the lines left for it, one pixel of it to
// one of the screen.
func TestAPictureIsPutOverTheLinesLeftForIt(t *testing.T) {
	m := onPictures(t, pagePicture(), 80, 30)
	v := m.View()
	if len(v.Images) != 1 {
		t.Fatalf("%d pictures on\n%s", len(v.Images), plain(v.Content))
	}
	i, lines := v.Images[0], strings.Split(plain(v.Content), "\n")
	at := -1
	for y, line := range lines {
		if strings.Contains(line, "page 2 of invoice.pdf") {
			at = y
		}
	}
	if at < 0 || !strings.Contains(lines[at+1], "PNG · 400x300 · ") {
		t.Fatalf("the words are not what it shows and what it is:\n%s", plain(v.Content))
	}
	if want := image.Rect(2, at+3, 42, at+18); seen(i) != want {
		t.Errorf("the picture is at %v, want %v", seen(i), want)
	}
	if i.Fit != tea.FitStretch || i.Image.Bounds().Size() != image.Pt(400, 300) {
		t.Errorf("the picture is %v pixels, fitted as %v", i.Image.Bounds().Size(), i.Fit)
	}
	checkPictures(t, "as it came", m)
}

// The whole of a picture is on the pane it came to, however large it is.
func TestAPictureIsNoLargerThanThePane(t *testing.T) {
	for _, size := range []image.Point{{360, 480}, {640, 120}, {400, 400}} {
		m := sent(t, onPictures(t, view.Image{Data: viewtest.PNG(size.X, size.Y), Alt: "large"}, 84, 30), smallCells())
		i := m.View().Images[0]
		if got := seen(i); got.Dx() != i.Width || got.Dy() != i.Height {
			t.Errorf("%v: %v of a picture of %dx%d cells is on the pane", size, got, i.Width, i.Height)
		}
		if m.viewport.TotalLineCount() > m.viewport.Height() {
			t.Errorf("%v: %d lines in a pane of %d", size, m.viewport.TotalLineCount(), m.viewport.Height())
		}
		checkPictures(t, size.String(), m)
	}
}

// A picture goes with the lines left for it, and is cut where the pane is.
func TestAPictureScrollsWithItsLines(t *testing.T) {
	page := view.Sections{Items: []view.Section{
		{ID: "before", Title: "Before", View: view.Text{Body: strings.Repeat("a line\n", 12)}},
		{ID: "page", Title: "Page", View: pagePicture()},
		{ID: "after", Title: "After", View: view.Text{Body: strings.Repeat("a line\n", 40)}},
	}}
	m := onPictures(t, page, 80, 30)
	was, cut, whole, gone := m.View().Images[0], false, false, false
	for step := range 60 {
		checkPictures(t, fmt.Sprintf("scrolled by %d", step), m)
		i := m.View().Images[0]
		if i.Y != was.Y-m.viewport.YOffset() {
			t.Fatalf("scrolled by %d, the picture is at %d and was at %d", m.viewport.YOffset(), i.Y, was.Y)
		}
		if i.Image != was.Image || i.Key != was.Key {
			t.Fatal("a scrolled picture is another one, scaled and sent again")
		}
		switch n := seen(i).Dy(); {
		case n == 0:
			gone = true
		case n < i.Height:
			cut = true
		default:
			whole = true
		}
		m = send(t, m, "down")
	}
	if !cut || !whole || !gone {
		t.Errorf("the walk saw it cut %v, whole %v and gone %v", cut, whole, gone)
	}
}

// What is drawn over the pane is drawn over its pictures, and the terminal keeps them for
// when it is closed.
func TestAPictureIsHiddenBehindWhatIsDrawnOverThePane(t *testing.T) {
	m := onPictures(t, pagePicture(), 100, 40)
	was := m.View().Images[0]
	for name, over := range map[string]Model{
		"the keys": send(t, m, "?"), "the commands": openList(t, m), "a dialog": m.openDialog(dialog{title: "Sure?", confirm: "Yes", cancel: "No"}),
	} {
		if plain(over.View().Content) == plain(m.View().Content) {
			t.Fatalf("%s did not open", name)
		}
		images := over.View().Images
		if len(images) != 1 || images[0].Key != was.Key || !seen(images[0]).Empty() {
			t.Errorf("behind %s the frame has %v", name, images)
		}
		if back := send(t, over, "esc"); len(back.View().Images) != 1 || seen(back.View().Images[0]) != seen(was) {
			t.Errorf("once %s is closed the frame has %v", name, back.View().Images)
		}
	}
}

// Over a list the record of a row takes the pane, and beside one it leaves it narrower.
func TestAPictureMakesRoomForARecord(t *testing.T) {
	page := view.Sections{Items: []view.Section{
		{ID: "page", Title: "Page", View: pagePicture()},
		{ID: "rows", Title: "Rows", View: view.Table{Columns: []view.Column{{Name: "Name"}, {Name: "State"}}, Rows: [][]string{{"orbit", "ok"}, {"relay", "down"}}}},
	}}
	beside := send(t, send(t, onPictures(t, page, 140, 50), "down"), "space")
	if shape, listW, _ := beside.inspectLayout(); shape != inspectSplit {
		t.Fatalf("the record is not beside the list: %v", shape)
	} else if i := beside.View().Images[0]; seen(i).Empty() || seen(i).Max.X > listW-2 {
		t.Errorf("the picture is at %v beside a record from %d on", seen(i), listW)
	}
	checkPictures(t, "beside a record", beside)
	over := send(t, send(t, onPictures(t, page, 100, 50), "down"), "space")
	if shape, _, _ := over.inspectLayout(); shape != inspectSheet {
		t.Fatalf("the record is not over the list: %v", shape)
	}
	if i := over.View().Images[0]; !seen(i).Empty() {
		t.Errorf("behind a record the picture is at %v", seen(i))
	}
}

func TestAPictureInAFoldedSectionIsSaidOnItsHeading(t *testing.T) {
	page := view.Sections{Items: []view.Section{
		{ID: "page", Title: "Page", View: pagePicture()}, {ID: "text", Title: "Text", View: view.Text{Body: "after"}},
	}}
	m := onPictures(t, page, 80, 40)
	folded := send(t, m, "Z")
	if n := len(folded.View().Images); n != 0 {
		t.Errorf("%d pictures on a page whose sections are folded", n)
	}
	if got := plain(folded.View().Content); !strings.Contains(got, "PNG 400x300") || strings.Contains(got, "invoice.pdf") {
		t.Errorf("the heading does not say what is folded:\n%s", got)
	}
	if n := len(send(t, folded, "Z").View().Images); n != 1 {
		t.Errorf("%d pictures once it is open", n)
	}
}

func TestAPictureGoesWithItsAnswer(t *testing.T) {
	m := onPictures(t, pagePicture(), 80, 30)
	if left := send(t, m, "esc"); left.mode == modeResult || left.View().Images != nil {
		t.Errorf("the picture is still on mode %v", left.mode)
	}
	for name, msg := range map[string]resultMsg{
		"another answer": {cap: m.current, view: view.Text{Body: "after"}},
		"a failure":      {cap: m.current, err: view.Errorf("demo.gone", "it is gone")},
	} {
		if n := len(sent(t, m, msg).View().Images); n != 0 {
			t.Errorf("%s has %d pictures on it", name, n)
		}
	}
}

// With no colour, with sixteen, and where nobody decoded it, a picture is its words, and
// nothing is left blank for one.
func TestAPictureIsSaidInWordsOnAScreenThatCannotDrawIt(t *testing.T) {
	m := onPictures(t, pagePicture(), 80, 30)
	undecoded := sent(t, m, resultMsg{cap: m.current, view: pagePicture()})
	for name, m := range map[string]Model{
		"no colour": sent(t, m, tea.ColorProfileMsg{Profile: colorprofile.ASCII}), "sixteen colours": sent(t, m, tea.ColorProfileMsg{Profile: colorprofile.ANSI}),
		"not decoded": undecoded,
	} {
		if n := len(m.View().Images); n != 0 {
			t.Errorf("%s: %d pictures", name, n)
		}
		if got := m.viewport.TotalLineCount(); got != metaLines+2 {
			t.Errorf("%s: the pane holds %d lines:\n%s", name, got, plain(m.View().Content))
		}
	}
}

// The terminal says how large its cells are once it has been shown a picture, and one
// that draws with characters has two pixels to a cell.
func TestAPictureIsFittedAgainOnceTheTerminalHasSaidWhatACellIs(t *testing.T) {
	m := onPictures(t, pagePicture(), 80, 30)
	small := sent(t, m, tea.ImageSupportMsg{Protocol: tea.ImageProtocolITerm2, CellWidth: 16, CellHeight: 26}).View().Images[0]
	if small.Width != 25 || small.Height != 12 || small.Image.Bounds().Size() != image.Pt(400, 312) {
		t.Errorf("in larger cells it is %dx%d, of %v pixels", small.Width, small.Height, small.Image.Bounds().Size())
	}
	// Twice as many pixels to the inch: as large to the eye, and of twice as many.
	dense := sent(t, m, tea.ImageSupportMsg{Protocol: tea.ImageProtocolITerm2, CellWidth: 20, CellHeight: 40}).View().Images[0]
	if dense.Width != 40 || dense.Height != 15 || dense.Image.Bounds().Size() != image.Pt(800, 600) {
		t.Errorf("on a dense screen it is %dx%d, of %v pixels", dense.Width, dense.Height, dense.Image.Bounds().Size())
	}
	blocks := sent(t, m, tea.ImageSupportMsg{Protocol: tea.ImageProtocolHalfBlocks, CellWidth: 10, CellHeight: 20}).View().Images[0]
	if blocks.Image.Bounds().Size() != image.Pt(blocks.Width, 2*blocks.Height) || blocks.Height != 30-pictureChrome {
		t.Errorf("in half blocks it is %dx%d, of %v pixels", blocks.Width, blocks.Height, blocks.Image.Bounds().Size())
	}
	if small.Key == blocks.Key || small.Key == m.View().Images[0].Key {
		t.Error("a picture of other pixels goes by the same name, and the terminal would keep the old ones")
	}
	silent := sent(t, m, tea.ImageSupportMsg{Protocol: tea.ImageProtocolKitty}).View().Images[0]
	if silent.Width != 40 || silent.Height != 15 {
		t.Errorf("where the terminal does not say it is %dx%d", silent.Width, silent.Height)
	}
}

// Decoding is the run's, which the screen does not wait for, and not the frame's.
func TestARunDecodesThePicturesOfItsAnswer(t *testing.T) {
	c := plugin.Capability{ID: "demo.page.show", Summary: "a page", Safety: plugin.Read,
		Run: func(context.Context, plugin.Request) (view.View, error) { return pagePicture(), nil }}
	for _, dryRun := range []bool{false, true} {
		msg := runCmd(context.Background(), 1, c, nil, false, statedConfig{}, "", nil, config.Connection{}, dryRun)()
		var set *picture.Set
		switch msg := msg.(type) {
		case resultMsg:
			set = msg.pictures
		case previewMsg:
			set = msg.pictures
		}
		if set == nil {
			t.Errorf("dry run %v: %T has nothing decoded", dryRun, msg)
		}
	}
	m := onPictures(t, view.Text{Body: "a"}, 80, 30)
	m = sent(t, m, previewMsg{cap: m.current, view: pagePicture(), pictures: picture.ReadAll(pagePicture())})
	if m.mode != modeConfirm {
		t.Fatalf("on mode %v", m.mode)
	}
	// Of another array than the one decoded, so in words.
	if n := len(m.View().Images); n != 0 {
		t.Errorf("%d pictures", n)
	}
	i := pagePicture()
	m = sent(t, m, previewMsg{cap: m.current, view: i, pictures: picture.ReadAll(i)})
	if images := m.View().Images; len(images) != 1 || seen(images[0]).Empty() {
		t.Errorf("a preview has %v", images)
	}
	checkPictures(t, "a preview", m)
}

func TestCopyingAnAnswerLeavesItsPicturesOut(t *testing.T) {
	stdin := fakeClipboard(t)
	m := onPictures(t, pagePicture(), 80, 30)
	next, cmd := m.Update(pressFor("y"))
	got := settleCopy(t, next.(Model), cmd)
	raw, err := os.ReadFile(stdin)
	if err != nil {
		t.Fatal(err)
	}
	if copied := string(raw); strings.Contains(copied, `"data"`) || !strings.Contains(copied, `"width": 400`) || !strings.Contains(copied, "invoice.pdf") {
		t.Errorf("copied %.300q", copied)
	}
	if got.flash != "copied the answer without its pictures as JSON" {
		t.Errorf("said %q", got.flash)
	}
}

// Whatever the answer, and whatever is pressed, scrolled, clicked, resized, asked and
// opened over it, a picture is over the lines left for it and nothing else.
func TestAPictureIsNeverOverAnythingButItsLines(t *testing.T) {
	keys := []string{
		"down", "down", "up", "pgdown", "pgup", "ctrl+d", "ctrl+u", "home", "end", "space", "tab", "W", "+", "z", "Z", "wheel", "wheel", "click", "click",
		"resize", "sort", "filter", "columns", "?", "ctrl+k", "esc", "cell", "waiting", "flash", "refresh",
	}
	drawn := 0
	for seed := range uint64(40) {
		r := viewtest.Rand(1000 + seed)
		page := view.Sections{Items: []view.Section{
			{Title: "First", View: viewtest.Answer(r, 6)},
			{Title: "Picture", View: view.Image{Data: viewtest.PNG(1+r.IntN(360), 1+r.IntN(360)), Alt: "a picture\nof two lines"}},
			{Title: "Last", View: viewtest.Answer(r, 6)},
		}}
		size := anyWindow(r)
		m := sent(t, onPictures(t, page, size.Width, size.Height), smallCells())
		var said []string
		for range 30 {
			key := keys[r.IntN(len(keys))]
			said = append(said, key)
			switch {
			case key == "cell":
				m = sent(t, m, tea.ImageSupportMsg{Protocol: tea.ImageProtocolSixel, CellWidth: 1 + r.IntN(8), CellHeight: 1 + r.IntN(16)})
			case key == "waiting":
				m.waiting = make([]waitingCall, r.IntN(2))
				m = m.settleBanner().fitToWindow()
			case key == "flash":
				m.flash = strings.Repeat("something to say ", r.IntN(12))
			case key == "refresh":
				m = sent(t, m, resultMsg{cap: m.current, view: page, pictures: picture.ReadAll(page), live: true})
			case key == "esc" && !m.help && m.commands == nil && m.mode == modeResult && !m.recordKeyed():
				continue // off the page, where there is nothing more to see
			default:
				m = stepped(t, m, r, nil, key)
			}
			if m.mode != modeResult {
				break
			}
			drawn += checkPictures(t, fmt.Sprintf("seed %d after %v at %dx%d", seed, said, m.width, m.height), m)
		}
	}
	if drawn < 200 {
		t.Errorf("%d pictures were in sight, too few to say much", drawn)
	}
}

// A tile has a few lines to say what there is, and they are words.
func TestATileSaysAPictureInWords(t *testing.T) {
	drawn := tileBody(pagePicture(), 40, everyLine, nil)
	if len(drawn.Pictures) != 0 {
		t.Errorf("a tile left lines for %d pictures", len(drawn.Pictures))
	}
	if got := plain(drawn.Text); !strings.Contains(got, "invoice.pdf") || !strings.Contains(got, "400x300") || strings.Contains(got, "▀") {
		t.Errorf("a tile says\n%s", got)
	}
}

// A photograph is seen whole and a page is read by its width, and one key turns either
// into the other.
func TestAPictureIsDrawnAcrossThePane(t *testing.T) {
	photograph := view.Image{Data: viewtest.PNG(600, 900), Alt: "a tower"}
	page := photograph
	page.Page = true
	for name, i := range map[string]view.Image{"a photograph": photograph, "a page": page} {
		m := onPictures(t, i, 84, 30)
		offered := func(m Model) bool { return strings.Contains(plainFooter(m), "+ full width") }
		checked := func(m Model) bool { return strings.Contains(plainFooter(m), "+ ✓ full width") }
		wide := func(m Model) bool { return seen(m.View().Images[0]).Dx() == m.viewport.Width() }
		if wide(m) != i.Page || checked(m) != i.Page || offered(m) == i.Page {
			t.Errorf("%s comes as wide as the pane %v:\n%s", name, wide(m), plainFooter(m))
		}
		turned := send(t, m, "+")
		if wide(turned) == i.Page || checked(turned) == i.Page {
			t.Errorf("%s is then as wide as the pane %v:\n%s", name, wide(turned), plainFooter(turned))
		}
		if next := sent(t, turned, resultMsg{cap: m.current, view: i, pictures: picture.ReadAll(i)}); wide(next) != wide(turned) {
			t.Errorf("%s: the next answer is not read as this one was", name)
		}
		if back := send(t, turned, "+"); seen(back.View().Images[0]) != seen(m.View().Images[0]) {
			t.Errorf("%s is at %v once turned back, and was at %v", name, seen(back.View().Images[0]), seen(m.View().Images[0]))
		}
	}
}

// All of a page is reached by scrolling, a pane at a time.
func TestAPageIsReadToItsEnd(t *testing.T) {
	m := onPictures(t, view.Image{Data: viewtest.PNG(600, 900), Alt: "page 1 of 3", Page: true}, 84, 30)
	size := m.View().Images[0].Height
	if size != 60 {
		t.Fatalf("a page in 80 columns is %d lines", size)
	}
	read := map[int]bool{}
	for range 10 {
		checkPictures(t, "reading", m)
		i := m.View().Images[0]
		for y := seen(i).Min.Y; y < seen(i).Max.Y; y++ {
			read[y-i.Y] = true
		}
		m = send(t, m, "pgdown")
	}
	if len(read) != size {
		t.Errorf("%d lines of %d were on the pane", len(read), size)
	}
}

func TestOnlyAPictureThatGainsFromItIsWidened(t *testing.T) {
	for name, v := range map[string]view.View{
		"a text": view.Text{Body: "nothing to see"}, "a panorama": view.Image{Data: viewtest.PNG(1600, 200), Alt: "a panorama"},
	} {
		m := onPictures(t, v, 84, 30)
		if strings.Contains(plainFooter(m), "full width") {
			t.Errorf("%s is offered the width of the pane", name)
		}
		if after := send(t, m, "+"); after.View().Content != m.View().Content {
			t.Errorf("+ does something to %s", name)
		}
	}
}
