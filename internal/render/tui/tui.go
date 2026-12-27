// Package tui is the interactive shell over the capability registry: one app
// that hosts every plugin's views. Capabilities never own the screen — the
// shell browses the registry, runs capabilities, and renders their Views.
//
// What it hosts: a dashboard of tiles refreshed on a timer with a live
// search bar over the catalogue, the catalogue itself, forms built from each
// capability's declared inputs with completion and an environment picker,
// results with row actions and detail pages composed from other views, the
// dry-run confirmation every destructive run passes through, and the panes
// for plugins, profiles and the theme. One key vocabulary (keys.go) and one
// footer teach all of it.
package tui

import (
	"context"
	"fmt"
	"image"
	"maps"
	"os"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"charm.land/bubbles/v2/key"
	"charm.land/bubbles/v2/list"
	"charm.land/bubbles/v2/spinner"
	"github.com/charmbracelet/colorprofile"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/charset"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/pluginconf"
	"github.com/this-is-tobi/rta/internal/pluginhost"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/render/measure"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/stdio"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// refreshTimeout bounds a run nobody asked for: a dashboard tile, or a live
// view re-running under the reader.
//
// This is the whole of what used to be a deadline on every run, kept here
// because here it is the only terminator. A tile's cancel is deferred inside
// tileCmd's own closure, never stored on the Model and bound to no key, so
// nothing a person can press ends a tile that has stopped answering — and a
// tunnelled tile holds a kubectl port-forward for the length of its call.
//
// It is not one for a handler that waits on something which takes no context,
// which comes back when that does. Such a run is not given up on and not
// started again over itself (runsOut), and the screen says so a tick after
// this has passed.
//
// A var only for the tests, which move it — see completeTimeout for the
// same reason spelled out at length.
var refreshTimeout = 30 * time.Second

// bindTimeout bounds resolving what an environment contributes, which since
// `kube:` secrets can mean a cluster read rather than only a local store.
//
// Shorter than refreshTimeout because nobody asked for it: this runs while
// painting a switch, and an environment that cannot be resolved should leave
// the operator at a dashboard reporting so rather than at one that never
// finishes switching. Failures here are already dropped — the tile that needs
// the credential reports it — so the deadline only bounds how long that takes.
const bindTimeout = 10 * time.Second

type mode int

const (
	modeDashboard mode = iota
	modeBrowse
	modeForm
	modeRunning
	modeResult
	modePlugins
	modeProfiles
	modeProfilePlugins
	modeTheme
	// modePick is a choice between labelled values over the screen it was
	// asked from: a value to copy, a tile's connection (pick.go).
	modePick
	// modeConfirm is the destructive gate: a dry run on screen, and enter is
	// the consent (confirm.go).
	modeConfirm
)

// capItem adapts a capability to the bubbles list.
type capItem struct{ c plugin.Capability }

func (i capItem) FilterValue() string { return filterTarget(i.c) }

// runRef remembers one actionable view — a list, or the page of a single
// record — so actions launched from it can hop out (show/edit/done/remove)
// and land back on it, refreshed.
type runRef struct {
	cap    plugin.Capability
	values map[string]any
	// byName is Model.byName of the view, and rows the ones it was asked for beside its
	// values (paneRows), for the way back to it.
	byName bool
	rows   paneRows
	// What the reader left the result in when another took the screen: its
	// lens, the order and the columns chosen, the row the cursor was on
	// (rowHold) and the place in that row's record, so that coming back from a
	// drill-down shows it as it was left. hidden is the row it was on when a
	// filter hid them all (hiddenRow).
	lens    lens
	cursor  rowHold
	hidden  rowHold
	inspect inspector
	// acts is what the keys of the cursor's row decide on, and next the same of the row
	// that would take its place (decidedOn, decidedNext).
	acts, next string
	// resting and adrift are Model's of it, and top the line its pane was at, which
	// is what a page left where the reader had it goes back to (rests).
	resting, adrift bool
	top             int
}

// PluginConfig is the operator's per-plugin configuration as the shell reads
// it, already matched to the artifact by internal/pluginconf, whose Resolver
// is the implementation: the values stated for a namespace, and the heading
// they were stated under — `pg@1a2b3c4d` for an installed plugin, the bare
// namespace for a built-in — which a refusal of one of them names
// (plugin.Inputs.ConfigSection).
//
// One value answering both rather than two functions, because the two are
// one resolution's answer and must not come from different ones. The plugin
// config editor re-resolves after it saves, and it saves by moving a stale
// pin to the installed digest: a heading kept from the resolution before
// would name the pin the save just removed, beside values read under the
// new one. The same holds for what the resolution refused: a section that
// was not applied refuses the plugin's calls (Withheld) until that save, and
// a run that dropped one for another build (Displaced) keeps the ambient
// credentials off a call aimed nowhere.
type PluginConfig interface {
	For(namespace string) map[string]any
	Section(namespace string) string
	Withheld(namespace string) (pluginconf.Problem, bool)
	Displaced(namespace string) bool
}

// Model is the TUI shell.
type Model struct {
	reg *registry.Registry
	// pluginCfg answers what the operator stated for a namespace, and under
	// which heading. nil means nothing is configured, which is the ordinary
	// state.
	pluginCfg PluginConfig
	// list is the catalogue's, and never changed in place (changedList).
	//
	// Behind a pointer because it is four fifths of a Model by its size, and a Model is
	// copied for every method called on one. A copy on the stack costs more than its
	// making: the compiler writes down which words of it are pointers for every call made
	// while it is there, and those tables were megabytes of the binary.
	list     *list.Model
	viewport pane
	// spinner is behind a pointer as the list is, and replaced, never written through.
	spinner   *spinner.Model
	form      *capForm
	themeForm *themeForm
	// themePick is the choice of whose palette the theme editor is on, which
	// it opens on when there is more than one; nil once it has been made.
	themePick *themePicker
	pick      *pickForm
	// dashOnDisk fingerprints the dashboard block as the file last stated
	// it (dashStamp): what this session read at launch, or wrote itself.
	// The tick compares the file against it, so a tile added from another
	// terminal is adopted and this session's own writes are not re-read
	// as somebody else's (syncDashboard).
	dashOnDisk string
	tiles      []tile
	// tileRaw is what each tile's capability last returned, by rawKey,
	// beside the cleaned copy the tile itself holds — see asReturned.
	tileRaw map[string]returned
	dash    config.Dashboard // the arrangement, edited in place and saved
	// changes are what the keys of this session did to the arrangement of each
	// screen, the last last, for ctrl+z to take back (undo.go).
	changes []change
	// view is the dashboard view dash is: "" for the dashboard: block, else
	// one of its views. Every write of the arrangement goes to it, so what a
	// person hides, moves or adds is what they are looking at.
	view string
	// viewPick is the view this session chose with V or v, or "" to follow the
	// switched-on profile's. A switch clears it: switching is asking for that
	// environment's screen.
	viewPick string
	// selected is the dashboard tile that holds the selection: 0 for the search
	// bar and -1 while the header of a section does, which header names. A header
	// is not a tile, so everything that reads a tile off the selection finds none
	// rather than the first one of the section, which is what a header stored as
	// that tile's index would have handed it.
	selected int
	header   string
	// sought is what the attention line brought the selection to that tile for, which
	// the page of the tile opens on (sought.go).
	sought soughtRow
	// layout is where everything on the dashboard is, for one paint or one move of the
	// window, and nil the rest of the time (grid.go, layoutMemo).
	layout *layoutMemo
	// folds is what this session folded or unfolded, by screen and section name,
	// on top of how the file starts each one (sections.go says why it is not
	// written).
	folds map[foldKey]fold
	// wrap is W: the values of a result's tables wrap inside their columns
	// rather than being cut to a line a row. The session's and never written,
	// as the folds are: it is how this person reads tables for now, and a
	// file that kept it would draw tomorrow's lists in a shape nobody chose
	// for them.
	wrap   bool
	scroll int  // the line of the dashboard's canvas the window starts on (windowTop)
	origin mode // where the current result/form was opened from
	// formBehind says the first screen of this flow was answered by a form,
	// which esc on that result opens again on what it sent — the way `e`
	// opens it, without the credentials (startForm). Cleared by every launch.
	formBehind bool
	// backQuery and backSel are the search the flow on screen was launched
	// from, the box esc opens again on the way back (closeToOrigin), with its
	// match still selected. Empty for a flow the search did not start.
	backQuery string
	backSel   int
	// commands is the command list while it is open over the screen. It is
	// drawn over the mode rather than being one, so the screen under it keeps
	// every state its entries were read from, and the stamp taken on opening
	// can be checked against it on enter (commands.go).
	commands   *commandList
	mode       mode
	current    plugin.Capability // capability being viewed/run
	lastValues map[string]any    // inputs of the last run, reused by re-run
	lastYes    bool
	// submitted is the form the run in flight was sent from, until the run
	// answers, so that a refusal of one of its boxes is answered on the form
	// (reopenOn).
	submitted *submission
	// byName says the page on screen came from a capability somebody chose by
	// name, so that what `e` makes of it is theirs to be offered again
	// (keptruns.go).
	byName     bool
	result     resultMsg
	flash      string // one-shot footer notice (e.g. "copied"), cleared on next key
	flashBad   string // the flash when it reports what did not happen (see refuse)
	flashGuide string // the flash when it says what to do next and reports nothing done (see guide)
	flashWhole string // the flash when it is the receipt of an answer, which is never cut (see answer)
	// armedDelete is the two-press gate on the profile panes' `d`: the first
	// press names what would be removed, the next `y` removes it, and any
	// other key disarms. It exists because `d` sat one mispress from the
	// navigation keys and deleted a whole environment — config entry, active
	// switch and every grant naming it — with less ceremony than the TUI
	// gives a Destructive capability's form, which stops for an explicit
	// confirmation stage. Holds the profile name in modeProfiles and the
	// plugin key in modeProfilePlugins; "" when nothing is armed.
	armedDelete string
	// armed is a one-key answer that has said what it would do and waits for
	// the key that confirms it (answers.go); nil when nothing waits.
	armed *armedAnswer
	// dialog is a question over the screen, modal while it is up (dialog.go); nil
	// when none is asked.
	dialog *dialog
	// keyDown is the key pressed last, which answers nothing that came up while it was
	// down (heldkey.go); nil before the first. Replaced whole and never edited in place.
	keyDown *heldKey
	// came is since when the row is on the screen that came under the cursor with nobody
	// moving it there, zero where none did. For a moment from then nothing is decided on it,
	// or on a row gone to from it (heldkey.go).
	came time.Time
	// newStore is the form the new store's question was asked before, opened
	// with the answer (dialog.go, newStoreAnswer); nil when none waits.
	newStore *newStoreAsk
	// said is what the footer says when the answer that was just given
	// finishes, in place of the capability's own "done" (answers.go).
	said string
	// help is the key overlay (help.go), open over whatever m.mode is.
	help bool
	// helpScroll is how many lines of the overlay are above its window, for a
	// terminal too short to hold the whole list (help.go); 0 whenever it opens.
	helpScroll int
	// width and height are the room a screen has, not the terminal's: the
	// height is less the row the waiting line takes (banner), and the rows of
	// the terminal are height+banner.
	width  int
	height int
	// waiting is the calls parked for an answer, as of the last look at the
	// queue (waiting.go), and banner the rows the line above every screen takes
	// from the height because of them.
	waiting []waitingCall
	banner  int
	// queueMoved says that the queue has been another one since a page of it was last read
	// again for that (followQueue).
	queueMoved bool
	// readWaiting looks at the queue; nil reads the real one, which is what
	// everything but a test wants.
	readWaiting func() []waitingCall

	// Live search bar state (dashboard tile 0).
	searchEditing bool
	query         string
	searchSel     int
	searchInfo    string // idle prompt: plugin/capability inventory

	// noColor is whether the terminal reports no colour at all (NO_COLOR,
	// TERM=dumb, a pipe), told once by tea.ColorProfileMsg. Focus is a border
	// colour, so it is what makes the focused tile heavy-framed instead.
	noColor bool
	// pictures is whether the terminal has the colours to show one, told by the same
	// message, and cell how many pixels a cell of it has, which it says when it is shown
	// its first (withCell).
	pictures bool
	// pictureFit is whether they are drawn whole or as wide as the pane, once the person
	// has said (bindWiden).
	pictureFit cli.PictureFit
	cell       image.Point
	// noColorFlag is --no-color: the person asked for no colour whatever the
	// terminal could show (WithNoColor).
	noColorFlag bool

	// Profiles panes: the operator's environments, which one is switched on,
	// and — one level in — the plugins each one covers.
	profiles      []profileRow
	profileSel    int
	profileScroll int
	// profileOpen is the environment whose plugin list is showing, empty on the
	// outer pane. Kept as the name rather than an index because the rows are
	// rebuilt from disk after every edit, and an index would survive a rename
	// pointing at whatever sorted into that slot.
	profileOpen string
	connSel     int
	connScroll  int

	// adHoc is the connection each plugin was last given by a run form's "ad hoc
	// connection…", keyed by namespace and held until the TUI quits, so one
	// stated once serves the next capability of that plugin and the re-run of
	// this one (adhoc.go). Never read from or written to a file: it is a
	// coordinate and references, and what keeps it from being a profile is that
	// nothing outlives the session. Replaced whole, never edited in place, since
	// a Model is copied on every message.
	adHoc map[string]config.Connection

	// allEnvironments is whether a run form's picker lists the connections of
	// every environment, and not only those of the one that is switched on. Set by
	// choosing the picker's "other environments" entry and cleared by "only", held
	// until the TUI quits like the ad hoc connection above and shared by every form
	// (profilePicker).
	allEnvironments bool

	// active is the environment switched on, refreshed with the tiles rather
	// than read at paint time. The dashboard has to show it — "am I in
	// production" is the question a header answers — and paint runs on every
	// keystroke, which is no place for a file read.
	active      string
	activeUntil *time.Time
	// activeColor is that environment's own colour, or "" for one nobody
	// marked. Cached beside the name and for the same reason: paint runs on
	// every keystroke and must not read a file.
	activeColor string
	// connected is the connections the profiles hold for each plugin, by its
	// namespace, spelled as a grant names them: what an agent has to name one of
	// (needOf). Cached for the same reason.
	connected map[string][]string
	// barred is the capabilities that take a grant and that the policy leaves nobody
	// to issue one for, by ID, and noGrant what refuses it (noteCeiling). Cached for
	// the same reason.
	barred  map[string]bool
	noGrant noGrant
	// stated is the config file as it last read, which the tiles go by while it does
	// not (readStated), and nil until it has read once.
	stated *config.Config
	// bound is the active environment's contribution to each capability, keyed
	// by capability ID.
	//
	// Resolved when the environment changes rather than per refresh, because
	// resolving it can mean unlocking the encrypted store: age's scrypt work
	// factor is about a second, and the dashboard refreshes every five. A
	// credential decrypted once and held for as long as the environment stands
	// is the same exposure the process already has while a capability runs, and
	// the alternative is a dashboard that spends a fifth of its life deriving a
	// key it already derived.
	//
	// nil until the bind lands, and for good when the environment could not be
	// read at all, with bindErr saying why (awaitsBind).
	bound   map[string]envBind
	bindErr *view.Error
	// boundStamp is what bound was resolved from — see environmentStamp. It is
	// the cache key, and it describes the environment rather than naming it,
	// because a profile edited in place keeps its name and changes its meaning.
	boundStamp string
	// pins are the bindings of the profiles tiles are pinned to, keyed by
	// the reference a tile names — see pinBind. The environment's binding
	// above is one per session; these are one per connection on screen.
	pins map[string]pinBind

	// Plugins pane: the inventory, and where a hidden tile comes back from.
	plugins []pluginRow
	// untrusted is what discovery found on $PATH and refused to launch. Held
	// on the Model rather than read from a package variable so two TUIs in one
	// test do not share it.
	untrusted []pluginhost.Untrusted
	// failed is what discovery approved and could not start, held the same way.
	failed []pluginhost.Failed
	// askConfig holds the configuration to what rta reads it for, and configFound is
	// what it said of the files configPrint tells apart (lookAtConfig).
	askConfig   func() ConfigProblems
	configPrint string
	configFound ConfigProblems

	pluginSel int
	// pluginScroll is the first plugin drawn. The pane used to clip instead
	// of scroll, so at 80x24 the last plugin was invisible while `j` still
	// selected it.
	pluginScroll int

	// In-flight run: its cancel func and the sequence number that tells its
	// result apart from one the user has already walked away from.
	cancelRun context.CancelFunc
	runSeq    int
	// runs is the runs nobody asked for that have not come back, a tile's and a
	// live page's (runsOut).
	runs *runsOut
	// previewing says the run in flight is a dry run for the confirmation
	// screen, so the running screen can say so rather than "running".
	previewing bool

	// tickGen names the refresh chain in force: the dashboard's, a live
	// result's, or the catalogue's (watchGate). Every return to the
	// dashboard restarts refreshing (a tile can be stale after any amount of
	// time away) — which, without a generation to check, meant every return
	// left its predecessor's tea.Tick armed and about to re-arm itself
	// forever: nothing about `tickMsg{}` said which visit it belonged to, so
	// a stale chain looked exactly as valid as the current one. Ten trips
	// through browse and back left ten timers alive, each firing every tile
	// on every tick. Bumped by every call that (re)starts refreshing;
	// checked by the tick handler, which drops anything but the newest.
	tickGen int

	// Actionable-view state. trail is the chain of views the user walked
	// into (note.list → note.show); actions run against its last entry and
	// esc pops back up it.
	trail []runRef
	// below says the run under way is a row of the list on screen opening that
	// list's own capability: a folder's row listing the folder. The two share
	// an id, and nothing else tells the page under the list from the list run
	// again (runSeeded).
	below          bool
	row            int  // selected table row of the current list
	resting        bool // nobody has moved the cursor of the page yet (rests)
	adrift         bool // the pager has turned the pane past the cursor's row (rests)
	goalCol        int  // the track of the dashboard's grid vertical movement aims for (aimFrom)
	refreshPending bool // a mutating action ran: reload the view it came from
	subjectGone    bool // …and that action destroyed that view's subject
	// left is what the footer says of the cursor's row when a refresh no
	// longer lists it (leftNotice); asked is the inputs the result on screen
	// was run with, which tell a refresh from the same list asked something
	// else; and ownWrite says the run on its way is the reload after the
	// person's own write: a row that went with it went by their hand, and the
	// footer already says what the write did.
	left     leftNotice
	asked    map[string]any
	ownWrite bool
	// turning is the page that has been asked for from the one on screen (pageturn.go).
	turning pageTurn
	// inspect is the record of the cursor's row, beside the list or over it
	// (inspect.go). Open for the session and never written, as wrap is.
	inspect inspector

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

// Option adjusts a Model at construction. Variadic so that the many call
// sites which need none of them say nothing.
type Option func(*Model)

// WithView says which dashboard view dash is, so a session that opens on one
// writes to it and not to the dashboard: block.
func WithView(view string) Option {
	return func(m *Model) {
		m.view = view
		m.dashOnDisk = dashStamp(view, m.dash)
	}
}

// WithNoColor is --no-color. The program reads NO_COLOR and TERM from the
// environment and nothing else, and the flag is not in the environment, so it
// is handed over here and reaches the program as the colour profile NO_COLOR
// gives it (colorOptions). The model is told at once as well, so that nothing it
// draws before the program's own word on the profile is coloured.
func WithNoColor() Option {
	return func(m *Model) { m.noColor, m.noColorFlag = true, true }
}

// WithUntrusted supplies the plugin artifacts discovery found on $PATH and
// refused to launch, so the inventory can show them instead of leaving a
// person to wonder where a plugin they installed went.
func WithUntrusted(us []pluginhost.Untrusted) Option {
	return func(m *Model) { m.untrusted = us }
}

// WithFailed supplies the plugins discovery launched and could not start, so
// the inventory shows them with the reason instead of leaving the one line
// that said so under the screen the dashboard opened on.
func WithFailed(fs []pluginhost.Failed) Option {
	return func(m *Model) { m.failed = fs }
}

// New builds the shell over a registry. dash configures the dashboard; its
// zero value is the automatic one-tile-per-plugin arrangement. pluginCfg
// answers what the operator stated for a namespace and under which heading;
// nil is a decision the caller has to type, which is the point.
//
// A parameter rather than a setter, for the same reason as
// plugin.Resolve's third argument: Run used to take this and New could not,
// so the value had nowhere to go and was dropped on the floor. Every surface
// that reads it — the form seed, the run, the dashboard refresh — then saw
// nil, and the operator's configuration reached the CLI and no part of the
// TUI. A constructor that can still be called the old way is the same defect
// waiting to be reintroduced. The heading came in later, and inside the same
// parameter for that reason too: taking the values alone, every refusal of
// a pinned plugin's value here named `plugins.<ns>.<key>`, a line its file
// cannot have, where the CLI and mcp serve named the heading.
func New(reg *registry.Registry, dash config.Dashboard,
	pluginCfg PluginConfig, opts ...Option) Model {
	items := catalogueItems(reg)
	l := list.New(items, newCapDelegate(items, Model{}.needOf), 0, 0)
	// Strip the list's own chrome: its help line speaks a different
	// vocabulary from the rest of the app ("↑/k up", "/ filter"), and its
	// title and status bar put four lines between the column header and the
	// first row. browseView draws all three in the app's own terms.
	// Filtering is untouched — the filter input renders on its own row
	// whether or not the title does (bubbles list.titleView).
	l.Filter = catalogueFilter
	// q and ctrl+c quit from browseKeys, and esc goes back; the list's own
	// quit key is one rta never meant to have. bubbles 2.1.1 bound it to q and
	// esc, which browseKeys answered first; 2.2.1 binds it to v, a key nothing
	// here handles, so pressing v in the catalogue ended the program. A binding
	// with no keys matches nothing, however the list enables it, and ctrl+c
	// (ForceQuit) stays, since that is the key a typed filter leaves to the
	// list.
	l.KeyMap.Quit = key.NewBinding()
	l.SetShowHelp(false)
	l.SetShowTitle(false)
	l.SetShowStatusBar(false)
	l.SetShowPagination(false)
	l.SetStatusBarItemName("capability", "capabilities")
	// The first item is a section header, and the cursor must not start on a
	// label: enter would do nothing and the list would look broken.
	for i, item := range l.Items() {
		if _, isHeader := item.(pluginHeader); !isHeader {
			l.Select(i)
			break
		}
	}

	sp := spinner.New(
		spinner.WithSpinner(spinner.MiniDot),
		spinner.WithStyle(spinnerStyle()),
	)
	m := Model{
		reg:        reg,
		pluginCfg:  pluginCfg,
		list:       &l,
		viewport:   newPane(),
		spinner:    &sp,
		cell:       cellUnknown,
		tiles:      buildTiles(reg, dash),
		dash:       dash,
		dashOnDisk: dashStamp("", dash),
		mode:       modeDashboard,
		searchInfo: fmt.Sprintf("%d plugins · %d capabilities",
			len(reg.Plugins()), len(reg.Capabilities())),
	}
	for _, opt := range opts {
		opt(&m)
	}
	// The name, before the first paint, so the header says where this session is
	// from the frame it opens on. The *binding* is Init's job, off the update
	// loop: resolving a `secrets:` reference is a key derivation, and a shell
	// that takes a second to appear is a shell people stop opening.
	m.active = profile.Active()
	m.activeColor = colorOf(m.readStated(), m.active)
	m.boundStamp = environmentStamp(m.active)
	// Resolved again now that the environment is known, since a tile that
	// follows it may expand into its connections; the first build above
	// had no environment in hand.
	m.rebuildTiles()
	m.selected = m.startingTile()
	deferSlowLaunches(m.tiles, time.Now())
	s := readStamps()
	m.noteGate(s)
	m.notePins(s)
	return m
}

// startingTile is where the selection rests when the dashboard opens: the
// first tile on a row, or the search line when there is none.
//
// Not the search line. Selected, it is drawn with the prompt glyph every
// shell and palette uses for a box that takes typing, while its letters are
// commands until / or enter opens it: a first run that typed `cert` at it got
// the theme editor from the t. On a tile the line reads `press / to search`,
// and the first thing that happens to a person typing is what they asked for
// or nothing, never a screen they did not.
func (m Model) startingTile() int {
	for i, t := range m.tiles {
		if !t.search && (t.section == "" || !m.collapsed(t.section)) {
			return i
		}
	}
	return 0
}

// wheelStep is how many rows one notch of the wheel moves. Three is what
// every terminal pager uses, and a list that moves one row per notch reads
// as a list that is resisting.
const wheelStep = 3

func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{refreshTiles(m.tiles, m.tickGen, m.pluginCfg, m.connFor), m.pollWaiting(0), m.lookAtConfig()}
	if m.active != "" {
		cmds = append(cmds, bindCmd(m.reg, m.active, m.boundStamp))
	}
	// The pins New noted, bound here: Init gets a copy of the model, so
	// noting them here would be noting them nowhere, and the refresh above
	// already treats a noted, unbound pin as pending rather than unbound.
	// One to the switched-on environment rides on the bind started above.
	for ref, pin := range m.pins {
		if !pin.ready && !m.servedByEnvironment(ref, pin.stamp) {
			cmds = append(cmds, bindCmd(m.reg, ref, pin.stamp))
		}
	}
	return tea.Batch(cmds...)
}

// isTop reports whether c is the actionable view the trail points at.
func (m Model) isTop(c plugin.Capability) bool {
	return len(m.trail) > 0 && m.trail[len(m.trail)-1].cap.ID == c.ID
}

// atTop reports whether the result on screen is the actionable view the
// trail currently points at — as opposed to a leaf result opened from it.
func (m Model) atTop() bool { return m.isTop(m.current) }

// walked reports whether the result on screen has a row for the cursor to
// stand on: what draws the cursor, counts its row in the line above the
// answer and answers the keys that walk it. Whether a key acts on that row is
// atTop's to say, and the two are apart because a capability with no actions
// answers lists too: sys ps and git log had rows nobody could stand on, while
// an actionable view with no rows is still one to act from (you can add to an
// empty list).
//
// Never on the confirmation, which draws a dry run's answer in the same pane
// (showConfirm): a table there is what a call would do, read before it is
// allowed, and no key of that screen walks it. atTop kept the cursor off it
// while the cursor came with an action, and is no longer asked.
//
// The heading of a folded section is such a place and no row (stopsIn); onRow is
// what asks for a row.
func (m Model) walked() bool {
	return m.mode != modeConfirm && walkedRowCount(m.result.stopsIn(m.result.view)) > 0
}

// listed reports whether the answer on screen has a list with a row in it, folded or
// not: what the cells before every row are kept for, whatever is folded just now.
func (m Model) listed() bool {
	return m.mode != modeConfirm && walkedRowCount(walkedLists(m.result.view)) > 0
}

// rowTable is the table a row action naming no list reads (actionsHere): v
// itself, or the one table on a page (view.Sections) whose other sections are
// what is said around it. at is the table's place among the page's sections,
// -1 for v itself.
//
// **A page, because grant list answers one whenever a role stands.** The
// roles in force lead the roster, and a note follows it when the team's
// policy holds grants back; only a bare table was a list to act on, so the
// roster lost x and n on its rows the moment somebody issued a role — on the
// one screen the docs send people to before they walk away from a machine.
//
// One table and no other anywhere on the page, nested pages included: which
// table an action's columns are is otherwise a guess, and a wrong guess seeds
// one list's record from another's row.
func rowTable(v view.View) (tbl view.Table, at int, ok bool) {
	switch t := v.(type) {
	case view.Table:
		return t, -1, true
	case view.Sections:
		at = -1
		for i, it := range t.Items {
			switch inner := it.View.(type) {
			case view.Table:
				if at >= 0 {
					return view.Table{}, -1, false
				}
				tbl, at = inner, i
			case view.Sections:
				if holdsTable(inner) {
					return view.Table{}, -1, false
				}
			}
		}
		return tbl, at, at >= 0
	}
	return view.Table{}, -1, false
}

// holdsTable reports whether a page has a table anywhere on it.
func holdsTable(s view.Sections) bool {
	for _, it := range s.Items {
		switch inner := it.View.(type) {
		case view.Table:
			return true
		case view.Sections:
			if holdsTable(inner) {
				return true
			}
		}
	}
	return false
}

// enterTrail records the result on screen when it is a view you can act
// from: refreshing the current level, returning to an earlier one, or
// descending into a new one (a list into one record's page), which one of the
// same capability is when a row opened it (below). rows is what its run was to
// ask for beside values.
func (m *Model) enterTrail(c plugin.Capability, values map[string]any, rows paneRows) {
	below := m.below
	m.below = false
	if len(capActions(m.reg, c.ID)) == 0 {
		return // a leaf result: esc simply returns to where it came from
	}
	if i := m.levelOf(c.ID); i >= 0 && !below {
		m.trail = m.trail[:i+1]
		m.trail[i].values, m.trail[i].byName, m.trail[i].rows = values, m.byName, rows
		return
	}
	m.trail = append(m.trail, runRef{cap: c, values: values, byName: m.byName, rows: rows})
}

// refusedInPlace is keepOnTrail for a call refused before it ran, whose reason
// takes the screen as its answer would have. A row's page in the list's own
// capability gets its level all the same (below), or the list would be read as
// that page: r would keep the refusal's state over the list's, and esc would
// leave the list with it.
func (m *Model) refusedInPlace(c plugin.Capability, values map[string]any) {
	m.keepOnTrail()
	if m.below {
		m.enterTrail(c, values, paneRows{})
	}
}

// levelOf is the trail entry of capability id nearest the screen, -1 for none.
// The nearest, because a list and the pages its rows opened can all be the
// same capability, and the one on screen is the last of them.
func (m Model) levelOf(id string) int {
	for i := len(m.trail) - 1; i >= 0; i-- {
		if m.trail[i].cap.ID == id {
			return i
		}
	}
	return -1
}

// releaseRun lets go of a run that has landed. Called only after the
// sequence check — a stale result must not cancel the run the person moved
// on to. An asked-for run's context carries no deadline (startRun), so
// nothing else would ever end it: cancelling here is what releases the
// forward-ceiling timer a tunnelled run armed, and what keeps a finished
// run from being held until the next one replaces it.
func (m *Model) releaseRun() {
	if m.cancelRun != nil {
		m.cancelRun()
		m.cancelRun = nil
	}
}

// reopenTop re-runs the actionable view the trail points at, so it reflects
// whatever the action that just ran changed.
func (m Model) reopenTop() (tea.Model, tea.Cmd) {
	m.below = false
	t := m.trail[len(m.trail)-1]
	m.current = t.cap
	m.lastValues, m.lastYes = t.values, false
	m.byName = t.byName
	return m, m.runForRows(t.values, t.rows.atLeast(m.rowsFor(t.cap, t.values)))
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	came := keysClock()
	m = m.pressed(msg, came)
	next, cmd := m.update(msg)
	if nm, ok := next.(Model); ok {
		nm.keyDown = nm.keyDown.after(keysClock().Sub(came))
		nm.settleBoxes(m)
		nm, watch := nm.watchGate(m.mode)
		fitted, fit := nm.seesRow(m).forgetLeft().forgetFilterBox().fitBanner().fitCatalogue().fitResult().fitInspect().sayGoesOn(msg).fitForms()
		return fitted, tea.Batch(cmd, watch, fit, m.lookOnceAnswered(msg))
	}
	return next, cmd
}

// forgetLeft drops the notice of a row that left (leftNotice) once the cursor
// is off the row it was about or the result is off the screen. After every
// message, and not in each of the ways the cursor moves: the arrows, a page,
// home and end, the wheel, a sort all move it, and a notice one of them forgot
// would name the row beside the one the cursor is on. Before fitResult, which
// measures the bar with the notice in it.
func (m Model) forgetLeft() Model {
	if m.left.text != "" && (m.mode != modeResult || m.left.row != m.row) {
		m.left = leftNotice{}
	}
	return m
}

// fitResult sizes the pane that shows a result, or a confirmation's preview, to
// the room the bar under it leaves. The pane is the window less the panel's two
// borders and the bar, and the bar is one line or two: at two it was one line
// taller than the room, the panel cut the pane's last line, and the final line of
// every answer longer than the screen was out of reach, wherever the pane said it
// was at the bottom. Wrapped at 80 columns for a result with an action of its own
// and for every one at 44.
//
// After every message, for fitCatalogue's reason, and measured without the flash:
// that is gone with the next key, and a pane that grew and shrank by a line with
// it would move what the reader was looking at each time. The size is only set
// when it changed, which leaves the scroll position alone on the many messages
// that change nothing, and a pane at the bottom stays there.
//
// And drawn again when its width did: a record opened or closed beside a list
// (inspectLayout) refits it, and a window resized under a picker or a form left
// the answer drawn for the width it had before.
func (m Model) fitResult() Model {
	if m.height <= 0 || (m.mode != modeResult && m.mode != modeConfirm) {
		return m
	}
	quiet := m
	quiet.flash = ""
	room := max(m.height-2-lipgloss.Height(quiet.footerFor(m.mode)), 1)
	_, listW, _ := m.inspectLayout()
	if m.viewport.Height() == room && m.drawnW == listW-4 {
		return m
	}
	// A page shorter than its pane is at both its ends, and one that rests at
	// its top is at that one.
	atBottom := m.viewport.AtBottom() && (!m.rests() || !m.viewport.AtTop())
	m.viewport.SetHeight(room)
	if atBottom {
		m.viewport.GotoBottom()
	}
	m.renderResult()
	return m
}

// fitCatalogue sizes the catalogue's list to what is left of the window once
// its own column header, the line for the selected row and the hint bar are
// drawn, which is the room it has — otherwise its last rows land under the
// footer and the scroll position lies about what is reachable.
//
// **After every message, because the footer is not one height.** It was done
// once, when the window's size arrived, with whatever the footer said then; a
// message in it, which `+` on the dashboard puts there, makes it two lines,
// and the frame was a line taller than the terminal, so the renderer cut off
// the bottom: the line that had just been put there. The size is only set when
// it changed, which leaves the list's page and cursor alone on the many
// messages that change nothing.
func (m Model) fitCatalogue() Model {
	if m.height <= 0 {
		return m
	}
	h, _ := m.catalogueRows(m.browseFooter())
	w := m.width
	if m.list.Width() != w || m.list.Height() != h {
		m.changedList().SetSize(w, h)
	}
	return m
}

func (m Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	// A click or a paste is no answer to a question in the footer, and is spent on it
	// as a key that is not its answer is (armedKeys), wherever it lands. Each screen
	// let it go on its own terms, so the ones that did not left it up: a click on a tile
	// opened the tile's page with the line still over it, a paste on the dashboard
	// started a search, and the enter that ends either answered the line instead. The
	// wheel keeps it, since what it moves is under the line and not the call it names.
	if m.armed != nil {
		switch msg.(type) {
		case tea.MouseClickMsg, tea.PasteMsg:
			return m.disarm(), nil
		}
	}
	// The open list takes the mouse and a paste before the screen under it,
	// whose clicks open tiles and whose paste starts a search: neither was
	// aimed at it.
	if m.commands != nil {
		switch msg := msg.(type) {
		case tea.MouseClickMsg:
			return m.commandsClick(msg)
		case tea.MouseWheelMsg:
			return m.commandsWheel(msg)
		case tea.MouseMsg:
			return m, nil
		case tea.PasteMsg:
			return m.commandsPaste(msg), nil
		}
	}
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height, m.banner = msg.Width, msg.Height, 0
		return m.settleBanner().fitToWindow(), nil

	case waitingMsg:
		for i, call := range msg.calls {
			msg.calls[i] = m.told(call)
		}
		m.queueMoved = m.queueMoved || !sameQueue(m.waiting, msg.calls)
		m.waiting = msg.calls
		m.retell()
		follow := m.followQueue()
		if msg.once {
			return m, follow
		}
		return m, tea.Batch(m.pollWaiting(waitingPoll), follow)

	case tea.ModeReportMsg:
		if measured(msg) {
			return m.fitToWindow(), nil
		}
		return m, nil
	case tea.ColorProfileMsg:
		m.noColor = msg.Profile <= colorprofile.ASCII
		return m.withColours(msg.Profile), nil
	case tea.ImageSupportMsg:
		return m.withCell(msg), nil
	case tea.MouseWheelMsg:
		return m.wheel(msg)
	case spinner.TickMsg:
		if m.mode == modeRunning {
			turned, cmd := m.spinner.Update(msg)
			m.spinner = &turned
			return m, cmd
		}
		return m, nil

	case completeMsg:
		return m.applyCompletion(msg)

	case editedMsg:
		return m.textEdited(msg)

	case boxRefusedMsg:
		m.refuse(string(msg))
		return m, nil

	case copiedMsg:
		if msg.refusal != "" {
			m.refuse(msg.refusal)
		} else {
			m.flash = msg.flash
		}
		return m, nil

	case tileMsg:
		m.tileBack(msg)
		return m, nil

	case tea.MouseClickMsg:
		if m.dialog != nil {
			return m.dialogClick(msg)
		}
		if m.mode == modeResult {
			return m.resultClick(msg), nil
		}
		if l := m.boxesOnScreen(); l != nil {
			return m.formClick(l, msg)
		}
		if m.mode == modeDashboard && msg.Button == tea.MouseLeft {
			if m.stripShown() && msg.Y == stripRow {
				return m.stripClick(msg.X), nil
			}
			// Asked of a copy with a layout of its own, which goes with the click, and
			// the model kept holds none (layoutMemo).
			at, ok := m.withLayout().stopAt(msg.X, msg.Y-m.banner)
			if !ok {
				return m, nil
			}
			// A click moves focus off the search box as much as a launch
			// from it does, so its query is spent the same way. Left
			// standing, esc back to the dashboard found the box still
			// holding the keyboard with the old query in it, and `q`
			// typed a letter instead of quitting.
			if at != (stop{}) {
				m.searchEditing, m.query, m.searchSel = false, "", 0
			}
			m.selectStop(at)
			// A click on a header folds the section, anywhere along its line, and
			// leaves the selection there: the header is what was pressed.
			if at.header != "" {
				m.setCollapsed(at.header, !m.collapsed(at.header))
				m.clampScroll()
				return m, nil
			}
			return m.openTile(at.tile)
		}
		return m, nil

	case configMsg:
		m.configPrint, m.configFound = msg.print, msg.found
		return m, nil

	case boundMsg:
		// Dropped when the environment has moved on while this was resolving: an
		// operator who flipped twice in a second must not end up with the first
		// environment's values under the second one's name.
		//
		// By stamp, not by name, for the reason the stamp exists at all: an
		// edit to the environment already switched on leaves the name identical
		// and changes the answer, so a bind started before the edit would
		// otherwise be accepted over the one started after it.
		//
		// A pinned profile's bind lands here too, told apart by the stamp
		// it carries — and a profile can be both the switched-on
		// environment and a tile's pin, in which case one landing serves
		// both.
		landed := false
		if msg.stamp == m.boundStamp {
			m.bound, m.bindErr = msg.bound, msg.err
			// Every tile following the environment, whatever pace it
			// declared: the environment just changed, and a tile's answer
			// for the previous one is wrong however recently it was
			// computed.
			resetDue(m.tiles, "")
			landed = true
		}
		if pin, ok := m.pins[msg.name]; ok && pin.stamp == msg.stamp {
			pin.bound, pin.err, pin.ready = msg.bound, msg.err, true
			m.pins[msg.name] = pin
			resetDue(m.tiles, msg.name)
			landed = true
		}
		if !landed || m.mode != modeDashboard {
			return m, nil
		}
		m.tickGen++
		return m, refreshTiles(m.tiles, m.tickGen, m.pluginCfg, m.connFor)

	case tickMsg:
		// A live view under the reader is re-run in place — no spinner, the
		// old rows stay until the new ones land — on the same chain rule as
		// the dashboard's below.
		if m.mode == modeResult && msg.gen == m.tickGen && m.current.Live {
			m.tickGen++
			return m, m.refreshInPlace(m.current, m.lastValues, m.lastYes)
		}
		// The catalogue says what an agent needs for each row, and a profile or
		// a policy written meanwhile changes that. The files are all that is read
		// again: no tile is on the screen, so none is run.
		if m.mode == modeBrowse && msg.gen == m.tickGen {
			m.noteGate(readStamps())
			return m, m.liveTick()
		}
		// Refresh only while the dashboard is visible, and only the chain
		// currently in force — anything else is a return trip's predecessor,
		// left ticking after a later visit already restarted it, and letting
		// it re-arm here is exactly how the count of live timers used to
		// grow with every trip through browse and back.
		if m.mode == modeDashboard && msg.gen == m.tickGen {
			// Re-read the switch on the way past. A deadline lapses without
			// anybody touching the keyboard, and `rta use` in another terminal
			// is somebody changing environments without leaving this one — both
			// have to reach the screen, and this is the only thing that runs
			// while nothing is happening. Cheap unless the name actually moved.
			bind := tea.Batch(m.syncActive(), m.syncTiles())
			m.tickGen++
			run := refreshTiles(m.tiles, m.tickGen, m.pluginCfg, m.connFor)
			m.sayOverdue(time.Now())
			return m, tea.Batch(bind, run)
		}
		return m, nil

	case previewMsg:
		// Dropped on the same rule as a result: a dry run the user walked
		// away from must not become a confirmation over what they walked to.
		if msg.seq != 0 && msg.seq != m.runSeq {
			return m, nil
		}
		m.releaseRun()
		// A dry run that refuses one of the boxes the form sent is answered on
		// the form, as the run's own refusal is (reopenOn).
		if sub := m.submitted; sub != nil && msg.err != nil && msg.seq == sub.seq {
			if nm, cmd, ok := m.reopenOn(sub, msg.cap, msg.err); ok {
				return nm, cmd
			}
		}
		m.showConfirm(resultMsg{cap: msg.cap, view: msg.view, pictures: msg.pictures, err: msg.err, elapsed: msg.elapsed, seq: msg.seq, from: msg.from})
		return m, nil

	case resultMsg:
		m.pageBack(msg)
		// A result the user walked away from must not paint over what they
		// walked to.
		if msg.seq != 0 && msg.seq != m.runSeq {
			return m, nil
		}
		// A live view's refresh is the reader's only while they read it. Its
		// answer to somebody who pressed e or esc meanwhile switched the screen
		// back to the result, over the form, which stayed open and unseen with
		// the next letters typed for it going to the result's keys, which act
		// on the selected row. Dropped, and the run let go, which is all it
		// still held.
		if msg.live && (m.mode != modeResult || m.current.ID != msg.cap.ID) {
			m.releaseRun()
			return m, nil
		}
		turned := m.turning.run != 0 && m.turning.run == msg.seq
		if turned && m.landTurn(msg) {
			return m, nil
		}
		m.releaseRun()
		// A live view's refresh that brought nothing leaves what is on screen,
		// says so over it, and arms the next: the promise refreshInPlace keeps
		// for a resolve failure. One whose connection's credential could not be
		// fetched never ran, and one the service refused did; landed as an
		// answer, a kv sitting that ran out, a slow `kube:` Secret read or a
		// service that restarts put an error page over the rows until a refresh
		// went through.
		if m.result.outlives(msg) {
			m.missRefresh(msg.err)
			return m, m.liveTick()
		}
		// Cleaned once, at the top, rather than at each place a string is
		// drawn — and above every branch below, because the flash path returns
		// early and would otherwise draw a raw one-liner.
		//
		// cli.Render sanitises its own local copy, so everything the TUI draws
		// *around* that copy was raw: resultMeta prepends Sections item titles
		// in rta's own styling, and a title carrying an OSC 8 hyperlink went to
		// the terminal verbatim — a live link with attacker-chosen text and
		// target, inside rta's panel border, in rta's voice.
		//
		// The view the capability returned is kept beside the cleaned one,
		// for everything that acts on the record rather than drawing it —
		// see resultMsg.cleaned. The error is not cleaned here: the one
		// thing that draws it is cli.RenderError, which cleans its own copy.
		msg = msg.cleaned()
		msg.now = m.goesNow(msg.cap, msg.from)
		if msg.err == nil {
			staleAfter(m.tiles, msg.cap)
		}
		// The form this run was sent from, taken off the model with the answer
		// to it, whatever that answer is and whichever branch below takes it:
		// it holds what the form sent, a credential typed into it included.
		sub := m.submitted
		if sub != nil && msg.seq != 0 && msg.seq == sub.seq {
			m.submitted = nil
		} else {
			sub = nil
		}
		// The unlock form answered: back to the dashboard it was opened from,
		// with the tiles that were failing run again at once, and the answer as
		// a footer line. The result page that every other Read gets would hold
		// the tiles still until it was closed.
		if msg.cap.ID == unlockID && msg.err == nil {
			if t, ok := msg.view.(view.Text); ok {
				m.flash = t.Body
			}
			m.origin = modeDashboard
			return m.closeToOrigin()
		}
		// A refusal of the call a form sent, naming one of its boxes, is
		// answered on that form (reopenOn): a passphrase the store refused,
		// on the unlock form, among them.
		if nm, cmd, ok := m.reopenOn(sub, msg.cap, msg.err); ok {
			return nm, cmd
		}
		// A mutating action finished cleanly: flash its outcome and return
		// to the view it was launched from, reloaded. If it destroyed that
		// view's subject (removing the very task whose page we were on),
		// come back one level further instead of reloading a record that no
		// longer exists.
		//
		// Unless its answer carries a warning, which opens the answer as a
		// page like any other: the footer holds one line, the answer's first,
		// and a warning beside it — a part the write could not do, a name it
		// reached that another is listed as — went with the rest of the page.
		// esc from that page goes back to the one the write was launched
		// from, reloaded (a leaf result's esc), so the page it removed leaves
		// the trail first here as well.
		if m.refreshPending && msg.err == nil && !m.isTop(msg.cap) {
			if m.subjectGone {
				m.trail = m.trail[:len(m.trail)-1]
			}
			if len(pageWarnings(msg.view)) == 0 {
				m.refreshPending, m.subjectGone = false, false
				m.flash = flashText(msg)
				if m.said != "" {
					m.flash = m.said
				}
				if m.said != "" || givesAccess(msg.cap) {
					m.flashWhole = m.flash
				}
				m.said = ""
				if len(m.trail) > 0 {
					m.ownWrite = true
					return m.reopenTop()
				}
				return m.closeToOrigin()
			}
		}
		m.refreshPending, m.subjectGone = false, false
		m.said = ""
		m.mode = modeResult
		m.current = msg.cap
		// The order the reader put the table in and the columns they chose
		// stay with it, as a web table keeps its sort when it reloads, and so
		// does the row the cursor was on (heldState).
		m.below = m.below && m.isTop(msg.cap)
		again := !m.below && m.result.again(msg.cap.ID)
		said, own := m.left, m.ownWrite
		refresh := sameInputs(m.asked, m.lastValues) && m.result.rowsAsked == msg.rowsAsked
		m.ownWrite, m.asked = false, maps.Clone(m.lastValues)
		msg.asked = askedFor(msg.cap, m.lastValues)
		older := msg.live && m.readsOlder()
		was, back := m.heldState(msg.cap.ID)
		if !refresh && !back {
			// Another question of the same page, which is not asked whether it is
			// folded as the last answer was, but for what a person folded and the list
			// they are in.
			was.lens.quiet = nil
			if again {
				was.lens = m.readingOpen(was.lens)
			}
		}
		aim, aimed := rowCursor{}, false
		if m.sought.run != 0 && msg.seq == m.sought.run {
			aim, aimed = msg.soughtIn(m.sought.row)
			m.sought.run = 0
		}
		if aimed {
			msg = msg.showing(was.lens, aim)
		} else {
			msg = msg.inLens(was.lens)
		}
		m.result = msg
		// The page that was left, and neither one that is opened nor another question of it,
		// whose rows are all as new and were asked for.
		same := m.levelOf(msg.cap.ID) >= 0 && (back || again && refresh)
		m.enterTrail(msg.cap, m.lastValues, msg.rowsAsked)
		// A run with no form behind it — `r`, a refresh, a live tick — is
		// the same screen again, and keeps what was behind it.
		if sub != nil && (len(m.trail) == 0 || len(m.trail) == 1 && m.isTop(msg.cap)) {
			m.formBehind = true
		}
		// Another capability's answer that no trail holds a row of is a list
		// nobody has stood in, and it opens on its first row (its last for a
		// log, below). Here and not on each way a capability is opened,
		// because the row of the list being left is put away above, from m.row
		// as it stands: a row action's drill-down leaves m.row alone for that,
		// and the page it opened stood on the row its list had been on, which
		// nothing showed while a capability with no actions had no cursor.
		//
		// And a page asked afresh what of it is folded, that nobody has moved in:
		// its first row last time may be behind a fold now, and is no place the
		// person chose to be brought back to.
		//
		// And another page of a list, whose rows are others (pageturn.go).
		_, folds := foldable(msg.returned)
		if turned || !back && (!again || folds && was.resting && was.lens.quiet == nil) {
			m.toFirstRow()
			was.resting, was.adrift, was.cursor = true, false, rowHold{}
		}
		tail, left := false, false
		tables := msg.stopsIn(msg.view)
		m.row, left = rowNamedIn(tables, was.cursor, m.row)
		if same && !left {
			m.row = m.rowDecidedOn(was.acts, m.row)
		}
		m = m.backOnHidden(was.hidden)
		// A log opens where things are now — its last row — and is walked
		// back from there. On a refresh too: the newest row is the one that
		// changed, so the cursor goes to it rather than staying on whatever
		// row it was. In the log's own order, and not back from a drill-down:
		// sorted newest first, its last row is the oldest, and the row
		// somebody opened is the one they return to. A log that is the one
		// list walked: on a page of several, its last row is the middle of
		// the page, and the pane would open on that and not on the top. And one
		// that is open: folded, it has no newest row on screen to go to. Nor at a tick,
		// which nobody asked for, while an older row is being read: a live log could
		// not be read back at all, brought to its end every few seconds.
		if lists := walkedLists(msg.view); len(lists) == 1 && lists[0].table.Tail && !msg.folded(lists[0].at) &&
			was.lens.order == (tableOrder{}) && !back && !older {
			m.row = max(flatIndex(tables, lists[0].section, len(lists[0].table.Rows)-1), 0)
			tail = true
		}
		// Nor any of these where the attention line named a row of this page: that is
		// the one it was opened for.
		if aimed {
			m = m.standOn(aim.section, aim.row)
			was.resting, was.adrift, tail = false, false, false
		}
		if same {
			m.came = m.cameFrom(was, own)
		} else {
			m.came = time.Time{}
		}
		// A row that left is said (leftNotice), and a notice already said is
		// kept on the row it was about where this refresh found that row. On
		// the same list asked the same thing, a refresh, a live tick or the way
		// back, and not where its inputs changed: a toggle, more rows or an
		// edited form ask for other rows, and a row missing from them went
		// nowhere. Not on a log, whose cursor goes to its newest row whatever
		// went, and not after the person's own write, whose going is the
		// write's.
		m.left = leftNotice{}
		switch {
		case tail || own || aimed || !back && !refresh:
		case left:
			// Gone from the rows shown, and still in the answer where a filter
			// is what no longer finds it.
			_, gone := rowNamedIn(walkedLists(msg.returned), was.cursor, 0)
			m.left = leftNotice{text: m.leftSaid(was.cursor, !gone), row: m.row}
		case again && said.text != "" && walkedRowCount(tables) > 0:
			m.left = leftNotice{text: said.text, row: m.row}
		}
		m.inspect = m.inspect.landed(was.inspect, m.onRow())
		// An answer opens at its top, and one read again or come back to is left
		// where the reader had it. A live list was drawn from its top at every tick
		// and scrolled down to the cursor's row, which put the row on the pane's
		// last line with other rows over it than the ones just read. From there the
		// cursor's row is brought into view, but on a page nobody has moved it on or
		// that is turned past it (rests).
		m.resting, m.adrift = was.resting, was.adrift
		m.renderResult()
		switch {
		case tail:
			m.showNewest()
		case turned:
			// Another page is read from its top.
			m.viewport.GotoTop()
		default:
			m.viewport.SetYOffset(was.top)
			m.keepRow()
		}
		if msg.cap.Live {
			return m, m.liveTick()
		}
		return m, nil

	case tea.PasteMsg:
		if m.dialog != nil {
			return m, nil
		}
		if nm, ok := m.pasteIntoSearch(msg); ok {
			return nm, nil
		}
		if nm, ok := m.pasteIntoFilter(msg); ok {
			return nm, nil
		}
		if l := m.boxesOnScreen(); l != nil {
			l.follow()
		}

	case tea.KeyPressMsg:
		// Before anything that answers, since what a key put up is not its to answer while
		// it is down, and before the footer is cleared, which says what it has done
		// (heldkey.go).
		if nm, down := m.stillDown(); down {
			return nm, nil
		}
		m.flash = ""
		if l := m.boxesOnScreen(); l != nil {
			l.follow()
		}
		// Routed per pane (dispatch.go). A key the pane did not consume falls
		// through to its passthrough below — the embedded list, form or
		// viewport — exactly as the unmatched switch arms used to.
		if nm, cmd, done := m.keyPress(msg); done {
			return nm, cmd
		}
	}

	var cmd tea.Cmd
	switch m.mode {
	case modeBrowse:
		before := m.list.Index()
		next, asked := m.list.Update(msg)
		m.list, cmd = &next, asked
		// New matches mean a new list: the cursor starts at its top, because
		// the index it was left at belonged to the catalogue with its section
		// headers in, and in a filtered list that index is the second match.
		if _, matched := msg.(list.FilterMatchesMsg); matched {
			m.changedList().Select(0)
			before = 0
		}
		// Put the cursor somewhere enter can act on: not a section label, and
		// not past the end of a list a filter just shortened.
		m.settleCursor(m.list.Index() >= before)
	case modeForm:
		return m.updateForm(msg)
	case modeTheme:
		if m.themePick != nil {
			return m.updateThemePick(msg)
		}
		return m.updateThemeForm(msg)
	case modePick:
		return m.updatePick(msg)
	case modeResult, modeConfirm:
		m.viewport, cmd = m.viewport.Update(msg)
	}
	return m, cmd
}

// fitToWindow sizes every pane to the room the screen has, which is the
// window less the row a waiting call's line takes.
func (m Model) fitToWindow() Model {
	_, listW, _ := m.inspectLayout()
	m.viewport.SetWidth(listW - 4)     // result panel: borders + padding
	m.viewport.SetHeight(m.height - 3) // panel top/bottom + footer
	m.clampScroll()
	if m.mode == modeResult {
		m.renderResult() // reflow to the new width
	}
	// A form open across a resize has to be re-fitted too, or it keeps the
	// height of a window that no longer exists.
	m.fitForm()
	m.fitThemeForm()
	m.fitPick()
	return m
}

// closeToOrigin returns to wherever the current form/result was opened from,
// restarting the tile refresh loop when that is the dashboard.
func (m Model) closeToOrigin() (tea.Model, tea.Cmd) {
	// The environment may have moved while this screen was open — often
	// *because* it was open, since every profile editor closes through here.
	// Correctness does not rest on this line (the refresh tick re-reads the
	// stamp, and a run checks it at the point of use), but the window between
	// saving an edit and the screen behind the form agreeing with it does.
	bind := tea.Batch(m.syncActive(), m.syncTiles())
	m.mode = m.origin
	// A page closed is read afresh the next time it opens, so what it folds for having
	// nothing to report is asked again then; what a person folded stays with it.
	m.result.lens.quiet = nil
	if m.origin == modeDashboard && m.backQuery != "" {
		m.searchEditing, m.query, m.searchSel = true, m.backQuery, m.backSel
	}
	m.backQuery, m.backSel, m.formBehind = "", 0, false
	if m.origin == modeDashboard {
		m.tickGen++
		return m, tea.Batch(bind, refreshTiles(m.tiles, m.tickGen, m.pluginCfg, m.connFor))
	}
	return m, bind
}

// openTile opens the selected dashboard tile: the search bar takes focus,
// capability tiles open their full result with the tile's own inputs.
func (m Model) openTile(idx int) (tea.Model, tea.Cmd) {
	if idx < 0 || idx >= len(m.tiles) {
		return m, nil
	}
	t := m.tiles[idx]
	if t.search {
		m.searchEditing = true
		return m, nil
	}
	// On the line under the tiles: there is no page of a call that is never made. What
	// to do about it comes first, since a narrow screen cuts the rest, which the tile
	// says.
	if t.refusal != nil {
		m.refuse(t.refusal.Hint + ": " + t.refusal.Message)
		return m, nil
	}
	m.origin = modeDashboard
	m.backQuery, m.formBehind = "", false
	// A tile is Read by construction (buildTiles refuses anything else), so
	// this is the fast path rather than the gate. Anything that is not gets
	// the same form-and-confirm every other surface gives it.
	if t.cap.Safety != plugin.Read {
		return m.open(t.cap)
	}
	// The store session answers a kv tile's unlock, as it answers any kv action
	// opened from a list (withStoreSession). A tile does not use it on its timer,
	// and says the store is unlocked in this session instead; this is the use that
	// line promises, a person asking to see, and the one that keeps it warm.
	values := withStoreSession(t.cap, t.runValues())
	m.current = t.cap
	m.lastValues, m.lastYes = values, false
	m.trail = nil
	m.toFirstRow()
	run := m.startRun(t.cap, values, false)
	if m.sought.tile == rawKey(t) && m.sought.row.held {
		m.sought.run = m.runSeq
	}
	return m, run
}

// open decides what Enter does for a capability: a read with nothing it must
// be told runs at once (quick.go), a form opens when there is anything to ask
// (inputs or a destructive confirmation), and the rest runs directly.
func (m Model) open(c plugin.Capability) (tea.Model, tea.Cmd) {
	m.current = c
	m.trail = nil
	m.formBehind = false
	m.toFirstRow()
	m.refreshPending = false
	if values, ok := m.quickRun(c); ok {
		m.lastValues, m.lastYes = values, false
		return m, m.startRun(c, values, false)
	}
	if hasInputs(c) {
		return m.startForm(c, nil)
	}
	if c.Safety == plugin.Destructive {
		// Nothing to ask, and still nothing runs unseen: the confirmation
		// screen is the gate, with the dry run on it.
		return m, m.startConfirm(c, nil)
	}
	m.lastValues, m.lastYes = nil, false
	return m, m.startRun(c, nil, false)
}

func (m Model) View() tea.View {
	v := m.screen()
	if m.banner > 0 && v.Content != "" {
		v.SetContent(m.bannerLine() + "\n" + v.Content)
	}
	v.Images = m.picturesShown()
	// The one place every screen goes through. The pages have spelled their values out by
	// now (cli.Options.Spell); this is for the frames round them, and for what a screen
	// writes of a value by itself.
	if spelledOut() {
		v.SetContent(charset.Framed(v.Content))
	}
	return v
}

// spelledOut reports whether this session is drawn in ASCII, values and all, because its
// terminal reads something other than UTF-8 (charset.Shown).
func spelledOut() bool { return charset.NotUTF8(os.Getenv) }

// screen is whatever the current mode draws, in the height it was given.
func (m Model) screen() tea.View {
	// Bubble Tea paints the initial model before it delivers the first
	// WindowSizeMsg — the size goes out from a goroutine and the first view
	// is rendered synchronously right after — so every run has at least one
	// frame where this model does not know how big the terminal is. Nothing
	// below degrades gracefully at zero: panel hands the body back unframed
	// under ten cells, cli.Render reads a non-positive width as "no limit",
	// and the window is the whole canvas when the height is unknown, so
	// the dashboard's zero-size frame is an unframed, unwrapped,
	// screen-height-ignoring dump of every tile, one per row.
	//
	// Emitting it costs more than the frame itself. The renderer paints each
	// frame as a difference against the one before, and in the alt screen it
	// may realise a vertical move as an insert-line or a scroll region and
	// then record the moved lines as needing no repaint. A garbage first
	// frame is a near-miss vertical match for the real one — exactly what
	// that optimisation looks for — so one tile's body can land inside
	// another tile's border and stay there until something repaints the
	// screen whole.
	//
	// An empty frame has the opposite effect: the renderer sizes its buffer
	// to the content, so the first frame that does have a size is a different
	// shape and forces a full repaint from an erased screen. Nothing can be
	// laid out honestly without a size, so nothing is.
	if m.width <= 0 || m.height <= 0 {
		v := tea.NewView("")
		v.AltScreen = true
		return v
	}
	var v tea.View
	if m.help {
		v = tea.NewView(m.helpView())
		v.AltScreen = true
		return v
	}
	switch m.mode {
	case modeDashboard:
		v = tea.NewView(m.dashboardView())
		v.MouseMode = tea.MouseModeCellMotion // clickable tiles
	case modeForm:
		v = tea.NewView(m.formView())
		v.MouseMode = tea.MouseModeCellMotion // a box can be clicked, and the wheel scrolls
	case modeRunning:
		verb := "running"
		if m.previewing {
			verb = "previewing"
		}
		body := measure.Center(m.width, m.height,
			fmt.Sprintf("%s %s %s …\n\n%s",
				m.spinner.View(), verb, theme.Key.Render(m.current.ID), m.footerFor(modeRunning)))
		v = tea.NewView(body)
	case modePlugins:
		v = tea.NewView(m.pluginsView())
	case modeProfiles:
		v = tea.NewView(m.profilesView())
	case modeProfilePlugins:
		v = tea.NewView(m.connsView())
	case modeTheme:
		v = tea.NewView(m.themeView())
		if m.boxesOnScreen() != nil {
			v.MouseMode = tea.MouseModeCellMotion
		}
	case modePick:
		v = tea.NewView(m.pickView())
	case modeResult:
		v = tea.NewView(m.resultView())
		v.MouseMode = tea.MouseModeCellMotion // rows and fields can be clicked, and the wheel scrolls
	case modeConfirm:
		v = tea.NewView(m.confirmView())
		v.MouseMode = tea.MouseModeCellMotion
	case modeBrowse:
		v = tea.NewView(m.browseView())
		v.MouseMode = tea.MouseModeCellMotion
	default:
		v = tea.NewView(m.list.View())
		v.MouseMode = tea.MouseModeCellMotion
	}
	if m.commands != nil {
		v.SetContent(m.commandsView(v.Content))
		v.MouseMode = tea.MouseModeCellMotion // an entry can be clicked
	}
	if m.dialog != nil {
		v.SetContent(m.overlayDialog(v.Content))
		v.MouseMode = tea.MouseModeCellMotion // a button can be clicked
	}
	v.AltScreen = true
	return v
}

// Run starts the TUI program.
func Run(ctx context.Context, reg *registry.Registry, dash config.Dashboard,
	pluginCfg PluginConfig, opts ...Option) error {
	// Explicit input: main() has pointed os.Stdin at /dev/null so that no
	// plugin inherits the user's keyboard, and bubbletea's default is
	// os.Stdin — without this the TUI would open and answer no key at all.
	m := New(reg, dash, pluginCfg, opts...)
	// The colours of the environment this session opens in, before the first
	// frame. The CLI has painted them already, from the same file and the same
	// switch, and this is a no-op then; it is here because a session must not
	// depend on its caller having done so, and so that what the model believes
	// about the palette is true from its first paint on.
	m.syncPalette(readStamps())
	// As the renderer does, which goes by it until the terminal says otherwise (measured).
	measure.By(ansi.WcWidth)
	defer measure.By(ansi.GraphemeWidth)
	program := []tea.ProgramOption{tea.WithContext(ctx), tea.WithInput(stdio.Real())}
	_, err := tea.NewProgram(m, append(program, colorOptions(m)...)...).Run()
	return err
}

// measured takes what the terminal says of how it counts cells, and reports whether that is
// another count than the frames are laid out by. The answers that the renderer goes by the
// second count for, and those alone: laid out by one and drawn by the other, a row is as
// many cells too long as the two differ by.
func measured(msg tea.ModeReportMsg) bool {
	if msg.Mode != ansi.ModeUnicodeCore {
		return false
	}
	switch msg.Value {
	case ansi.ModeReset, ansi.ModeSet, ansi.ModePermanentlySet:
		return measure.By(ansi.GraphemeWidth)
	}
	return false
}

// colorOptions say to the program what --no-color said. ASCII is the profile
// NO_COLOR gives on a terminal: the renderer drops every colour from every frame
// and keeps the text attributes (bold, reverse) that stand in for it, which is
// what the model's heavy borders and bracketed answers rely on. It is set on the
// program and not through the process environment: NO_COLOR set here would reach
// every plugin launched afterwards, which the flag does not ask for.
func colorOptions(m Model) []tea.ProgramOption {
	if !m.noColorFlag {
		return nil
	}
	return []tea.ProgramOption{tea.WithColorProfile(colorprofile.ASCII)}
}
