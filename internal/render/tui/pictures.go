package tui

import (
	"image"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"

	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/render/picture"
)

// The pictures of an answer, on the pane.
//
// A picture is not text, and the pane scrolls text. So the answer's drawing leaves blank
// lines where a picture goes and says where they are (cli.Drawing.Pictures), the pane
// scrolls those lines as it does any others, and the picture is put over them as each
// frame is drawn, cut where the pane is. What is drawn over the pane, a dialog, the
// commands or the keys, hides the pictures whole: a terminal that draws pixels draws them
// over its text, whatever the text under them has become.
//
// Decoding is done where the answer is fetched (runCmd), off the loop that keeps the
// screen alive, and what the loop has left to do is to scale each picture to the pane
// when the answer is drawn, once and not a frame at a time (keptDrawing).

// cellUnknown is the size of a cell in pixels until the terminal has said, as Bubble Tea
// has it until then (tea.ImageSupportMsg). It asks with the first picture that is shown.
var cellUnknown = image.Pt(10, 20)

const (
	// pictureChrome is the lines of the screen a picture does not have: the two borders
	// of the pane, the bar at its tallest, the line over the answer and the one under it,
	// the words for the picture on a line, what it is on another and the blank after
	// them. Less all that, the whole of a picture is on the pane under its words.
	pictureChrome = 9
	// pictureLeast is the fewest lines one is drawn in, on a screen with fewer to give:
	// the pane scrolls, and a picture two lines tall is of nothing.
	pictureLeast = 6
)

// picturesAsked is how the pane draws the pictures of the answer on it: in words where
// the terminal has too few colours for one, or nobody has decoded any.
func (m Model) picturesAsked() cli.Pictures {
	if !m.pictures || m.result.pictures == nil {
		return cli.Pictures{}
	}
	return cli.Pictures{Held: m.result.pictures, Rows: max(m.height-pictureChrome, pictureLeast), Fit: m.pictureFit, Cell: m.cell}
}

// withColours is m told what colours the terminal has. A picture takes 256 of them: with
// sixteen, a palette chosen for text, a photograph is a pattern.
func (m Model) withColours(profile colorprofile.Profile) Model {
	m.pictures = profile >= colorprofile.ANSI256
	return m.redrawnPictures()
}

// withCell is m told how the terminal draws pictures, and so how many pixels a cell has
// for one: two, where it draws them with characters.
func (m Model) withCell(msg tea.ImageSupportMsg) Model {
	m.cell = image.Pt(msg.CellWidth, msg.CellHeight)
	switch {
	case msg.Protocol == tea.ImageProtocolHalfBlocks:
		m.cell = picture.Half
	case m.cell.X <= 0 || m.cell.Y <= 0:
		m.cell = cellUnknown
	}
	return m.redrawnPictures()
}

func (m Model) redrawnPictures() Model {
	if m.result.pictures != nil {
		m.renderResult()
	}
	return m
}

// widens reports whether bindWiden does something to a picture on the page, and whether
// they are drawn as wide as the pane now. A picture that is that wide seen whole has
// nothing to gain, and a page with none has nothing to widen.
func (m Model) widens() (offered, wide bool) {
	for _, p := range m.placed {
		wide = wide || p.Wide
		offered = offered || p.Wide || p.Size.X < m.viewport.Width()
	}
	return offered, wide
}

// widened draws every picture as wide as the pane, or all of them whole where one is that
// wide already. It holds for the next answers as well: whoever turns the pages of a
// document has said how to read it once.
func (m Model) widened(wide bool) Model {
	m.pictureFit = cli.PictureFitsRows
	if wide {
		m.pictureFit = cli.PictureFitsWidth
	}
	return m.redrawnPictures()
}

// picturesShown are the pictures of the answer where the frame has them, each over the
// lines left for it and cut at the edges of the pane.
//
// One that is out of sight, scrolled past or behind something, is among them and cut to
// nothing: the terminal then keeps what it was sent, and closing a dialog does not send a
// photograph again. Off the result's screen there are none, and the terminal lets go.
//
// Of both sides, where two answers are on the screen: the lines left for a picture on the
// side without the keys are as empty without it.
func (m Model) picturesShown() []tea.Image {
	other := m.split() && len(m.beside.placed) > 0
	if len(m.placed) == 0 && !other || (m.mode != modeResult && m.mode != modeConfirm) || m.height <= 0 {
		return nil
	}
	foot := m.height - lipgloss.Height(m.footerFor(m.mode)) - 1
	out := m.picturesAbove(foot)
	if other {
		out = append(out, m.swapped().picturesAbove(foot)...)
	}
	return out
}

// picturesAbove are those of the answer that has the keys, with the bar from line foot on.
func (m Model) picturesAbove(foot int) []tea.Image {
	if len(m.placed) == 0 {
		return nil
	}
	pane, x := m.pictureRoom(foot), m.sideX()+paneLeft
	out := make([]tea.Image, len(m.placed))
	for i, p := range m.placed {
		out[i] = tea.Image{
			Image: p.Pixels, Key: p.Key,
			X: x, Y: m.banner + paneTop + p.Line - m.viewport.YOffset(),
			Width: p.Size.X, Height: p.Size.Y, Fit: tea.FitStretch, Clip: &pane,
		}
	}
	return out
}

// Where the first cell of a pane's content is in the panel around it: past the border and
// the space after it, and under the border.
const (
	paneLeft = 2
	paneTop  = 1
)

// pictureRoom is the cells of the frame a picture can be on: the pane, less the lines
// kept over its top (pinnedAt) and what a message in the bar takes from its foot, and
// nothing while something else is drawn over it.
func (m Model) pictureRoom(foot int) image.Rectangle {
	shape, listW, _ := m.inspectLayout()
	if m.help || m.commands != nil || m.dialog != nil || shape == inspectSheet || listW < 10 {
		return image.Rectangle{}
	}
	top, left := paneTop, m.sideX()+paneLeft
	if m.mode == modeResult {
		top += len(m.pinnedAt(m.viewport.YOffset()))
	}
	pane := image.Rect(left, top, left+m.viewport.Width(), min(paneTop+m.viewport.Height(), foot))
	return pane.Add(image.Pt(0, m.banner))
}
