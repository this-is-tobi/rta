package tui

import (
	"time"

	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// answerState is what a person has of one answer: the answer, how it was asked for, how
// they have it in view and where in it they are. A Model holds the one whose keys are
// pressed by embedding it, and the one beside it as this too (beside.go).
//
// Together and apart from the rest of a Model, so that an answer is put aside and taken
// up again whole: a field that belongs to the answer and is not here would be the next
// answer's after that, and a cursor or a filter of one list over the rows of another has
// the next key act on a row nobody chose. What is the session's (wrap), the flow's
// (origin) or the call's that is under way (below) is the Model's own.
type answerState struct {
	viewport   pane
	current    plugin.Capability // capability being viewed/run
	lastValues map[string]any    // inputs of the last run, reused by re-run
	lastYes    bool
	// byName says the page on screen came from a capability somebody chose by
	// name, so that what `e` makes of it is theirs to be offered again
	// (keptruns.go).
	byName bool
	result resultMsg
	// asked is the inputs the result on screen was run with, which tell a refresh from
	// the same list asked something else.
	asked map[string]any
	// trail is the chain of views the user walked into (note.list → note.show);
	// actions run against its last entry and esc pops back up it.
	trail   []runRef
	row     int  // selected table row of the current list
	resting bool // nobody has moved the cursor of the page yet (rests)
	adrift  bool // the pager has turned the pane past the cursor's row (rests)
	// came is since when the row is on the screen that came under the cursor with nobody
	// moving it there, zero where none did. For a moment from then nothing is decided on it,
	// or on a row gone to from it (heldkey.go).
	came time.Time
	// left is what the footer says of the cursor's row when a refresh no
	// longer lists it (leftNotice).
	left leftNotice
	// inspect is the record of the cursor's row, beside the list or over it
	// (inspect.go). Open for the session and never written, as wrap is.
	inspect inspector
	// of is the row of the list this was opened from, for a page beside that list
	// (withoutGone); outdated says that a call that may have changed something has
	// answered since this did (afterWrite); and idle that the other side has the keys, and
	// nothing reads this again meanwhile (fitted).
	of             rowHold
	outdated, idle bool

	// heads are the lines of the result on the pane that the pane keeps over
	// its top while what they head scrolls under them (pinned), found each
	// time the result is drawn (renderResult).
	heads []pinned
	// held are the lines of it that say a filter is on, kept over the pane's top
	// at every scroll (heldLines) and found with the headings; filter is the box
	// one is typed into while it is open (filter.go), and readAt where the page was
	// being read when it was opened on a list with no filter on it, nil for one that had.
	held   []int
	filter filterBox
	readAt *readingAt
	// placed are the pictures of the answer, each at the line of the pane's content that
	// is left for it (picturesShown), found with the headings too.
	placed []cli.PlacedPicture
	// lineDrawn is the line over the answer as the pane holds it (retell).
	lineDrawn string
	// drawnW is the width the result on the pane was last drawn at, which a
	// resize while another screen is up leaves behind (fitResult).
	drawnW int
}
