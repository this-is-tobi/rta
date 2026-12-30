package tui

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	huh "charm.land/huh/v2"
	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/render/measure"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// The app's key vocabulary, declared once.
//
// Coherence is the feature. A key that means one thing on the dashboard and
// another in the catalogue costs a person a trip to the documentation for
// something they should never have had to look up, and every screen that
// spells the same idea differently is a small tax on the same attention. So
// the keys, the words for them and the footer that teaches them all come
// from this table rather than being written out per view — which is how
// "↑↓←→", "↑↓" and "↑/↓" came to mean the same thing in three places, and
// how h/j/k/l, tab, ":", "<", ">" and "x" came to work without any screen
// ever saying so.
//
// A binding declares every key it answers to, not just the pretty one, so
// "which keys does this screen actually handle" is a question the code can
// answer — and a test can check against what the screen claims.
type binding struct {
	// display is what the footer shows: a glyph cluster ("↑↓←→"), a pair
	// ("[ ]"), or the key itself.
	display string
	// keys are every key press this binding answers to. The extras are
	// deliberate aliases for people who already have the habit — vim
	// motions, tab, the shifted forms of the bracket keys.
	keys []string
	// label is the verb, in the same words everywhere.
	label string
	// rank decides what survives a bar that is too narrow for its hints. Lower
	// stays longer. It is deliberately not the display order: how to leave is
	// shown after what the screen is for, which is where the eye expects it, and
	// outlasts it, because being unable to leave is worse than being unable to
	// find a verb.
	rank int
	// group is where the `?` overlay lists the binding.
	group group
	// detail is what the command list says beside a label that names a place
	// and not what is in it: "profiles" is a pane, and "environments, and which
	// is on" is why somebody would open it.
	detail string
	// words are what else somebody types for the verb in the command list,
	// matched as a capability's keywords are: "yank" is how a vim hand says copy.
	words []string
	// verbs are the acts of a binding whose keys do two different things, each
	// with its own keys and word. The overlay shows `[ ]` as one entry, since the
	// two answer in the same places; the command list replays one key, and has to
	// say which way it goes. Aliases of one act (q and ctrl+c) are not two verbs.
	verbs []verb
}

// verb is one of a binding's two acts.
type verb struct {
	keys  []string
	label string
}

// Ranks, lowest survives longest. They are ordered by what a person cannot do
// without. The key that answers a waiting call outlasts everything: an agent is
// blocked on it, and at twenty columns the dashboard's bar said how to leave and
// not that. A confirmation or a refusal comes next because it answers the key
// just pressed, and a bar that dropped it said nothing about a save that had
// happened. Then how to leave, with the two keys that find what is not on the
// bar: at forty columns a pane whose own actions and navigation filled both
// lines dropped esc and q along with the rest of the tail, which left a screen
// that did not say how to get out of it. The zero value stays rankAction so a
// hint built without a rank is the common case.
//
// What a screen's bar holds is picked before any of it is ranked (barItems), so
// past rankLeave the ranks tell apart only the hints of the bars that show every
// key they have: a question, an armed answer, the command list.
const (
	rankAnswer  = iota - 3 // the key that answers a call an agent is blocked on
	rankNotice             // the answer to the key just pressed
	rankLeave              // how to leave a screen, and how to find what is not on its bar
	rankAction             // context-specific: learnable on this screen and nowhere else
	rankPrimary            // the thing this screen is for, and how to move around it
	rankExtra              // everything else the screen can also do
)

// group is the part of the keyboard a hint belongs to, which is how the `?`
// overlay sorts what it lists. They are declared in the order the overlay draws
// them: what the screen's own act keys do differs from screen to screen and is
// what somebody opens the overlay to find, so it comes first, and the keys that
// move a cursor are the same everywhere and learned once.
//
// The zero value is no group, and a test fails on any hint that has it: a key
// added to a screen without saying where it belongs would otherwise land in
// whichever group a default picked, and the overlay would sort it wrongly with
// nobody having decided it.
type group int

const (
	groupNone     group = iota
	groupAct            // what the selection or the screen does: declared actions, run, edit, copy, answer
	groupNavigate       // cursor, scroll, page, ends, fields, and the way out
	groupOpen           // somewhere else: details, search, the panes, the catalogue, help
	groupArrange        // the shape of what is on screen: move, hide, fold, sort, view, add a tile, a view's toggles
)

// groups are the overlay's, in the order it draws them.
var groups = []group{groupAct, groupNavigate, groupOpen, groupArrange}

func (g group) String() string {
	switch g {
	case groupAct:
		return "Act"
	case groupNavigate:
		return "Navigate"
	case groupOpen:
		return "Open"
	case groupArrange:
		return "Arrange"
	}
	return ""
}

// The vocabulary. One entry per idea, not per screen.
var (
	bindQuit = binding{display: "q", keys: []string{"q", "ctrl+c"}, label: "quit", rank: rankLeave, group: groupNavigate}
	// Last on the bar, so of the hints that share its rank it is the first
	// to go when even those do not fit.
	bindHelp = binding{display: "?", keys: []string{"?"}, label: "help", rank: rankLeave, group: groupOpen}
	bindBack = binding{
		display: "esc", keys: []string{"esc"}, label: "back", rank: rankLeave, group: groupNavigate,
		words: []string{"close", "leave"},
	}
	bindOpen  = binding{display: "enter", keys: []string{"enter"}, label: "open", rank: rankPrimary, group: groupOpen}
	bindRerun = binding{display: "r", keys: []string{"r"}, label: "re-run", rank: rankPrimary, group: groupAct}
	bindEdit  = binding{display: "e", keys: []string{"e"}, label: "edit inputs", rank: rankExtra, group: groupAct}
	bindCopy  = binding{
		display: "y", keys: []string{"y"}, label: "copy json", rank: rankExtra, group: groupAct,
		words: []string{"yank", "clipboard"},
	}
	bindMove = binding{
		display: "[ ]", keys: []string{"[", "]", "<", ">"}, label: "move", rank: rankExtra, group: groupArrange,
		verbs: []verb{{keys: []string{"[", "<"}, label: "move tile back"}, {keys: []string{"]", ">"}, label: "move tile forward"}},
	}
	// The selected tile's width (resize.go), on the keys beside the ones that move it
	// and with their shift, as V and v are one pair: what is on the left makes less of
	// it and what is on the right more.
	bindSize = binding{
		display: "{ }", keys: []string{"{", "}"}, label: "resize", rank: rankExtra, group: groupArrange,
		detail: "a third, half or all of the row",
		words:  []string{"size", "resize", "width", "shrink", "smaller", "grow", "enlarge", "bigger", "larger", "columns"},
		verbs:  []verb{{keys: []string{"{"}, label: "narrower tile"}, {keys: []string{"}"}, label: "wider tile"}},
	}
	bindHide = binding{display: "H", keys: []string{"H"}, label: "hide", rank: rankExtra, group: groupArrange}
	// Takes back the last thing a key did to the arrangement (undo.go, which says why
	// it is not z).
	bindUndo = binding{
		display: "ctrl+z", keys: []string{"ctrl+z"}, label: "undo", rank: rankExtra, group: groupArrange,
		words: []string{"revert", "restore", "take back", "bring back", "unhide", "mistake"},
	}
	// The dashboard's screens: V walks them forward and v the other way round.
	// One hint for the pair, as [ ] is for moving a tile either way, since the
	// two answer in exactly the same situations and read as one idea; the
	// command list has an entry for each (verbs).
	bindView = binding{
		display: "V/v", keys: []string{"V", "v"}, label: "view", rank: rankExtra, group: groupArrange,
		verbs: []verb{{keys: []string{"V"}, label: "next view"}, {keys: []string{"v"}, label: "previous view"}},
	}
	// Unlocks the encrypted store for this session, and locks it again.
	bindUnlock = binding{
		display: "U", keys: []string{"U"}, label: "unlock store", rank: rankExtra, group: groupAct,
		detail: "open the encrypted store for this session",
	}
	// The login gh or glab holds, for what was read signed out (signin.go). A plugin may
	// bind the letter, and where the screen has its key it is that one's.
	bindSignIn = binding{
		display: "I", keys: []string{"I"}, label: "sign in", rank: rankAction, group: groupAct,
		detail: "act with the login gh or glab holds", words: []string{"login", "token", "account", "anonymous"},
	}
	bindPlugin = binding{
		display: "p", keys: []string{"p"}, label: "plugins", rank: rankExtra, group: groupOpen,
		detail: "installed, and what they show",
	}
	bindTheme = binding{
		display: "t", keys: []string{"t"}, label: "theme", rank: rankExtra, group: groupOpen,
		detail: "the colours of the screen",
	}
	bindConfig = binding{display: "c", keys: []string{"c"}, label: "configure", rank: rankAction, group: groupAct}
	// The profiles pane and its actions. `f` rather than `p`, which the
	// plugins pane already holds — and a profile is a connection, not a
	// plugin, so overloading one key for both would be a lie about what they
	// are.
	bindProfile = binding{
		display: "f", keys: []string{"f"}, label: "profiles", rank: rankExtra, group: groupOpen,
		detail: "environments, and which is on",
	}
	bindUse    = binding{display: "u", keys: []string{"u"}, label: "use", rank: rankPrimary, group: groupAct}
	bindNew    = binding{display: "n", keys: []string{"n"}, label: "new", rank: rankAction, group: groupAct}
	bindRemove = binding{display: "d", keys: []string{"d"}, label: "delete", rank: rankAction, group: groupAct}
	bindSecret = binding{display: "s", keys: []string{"s"}, label: "credential", rank: rankAction, group: groupAct}
	// The run form's environment picker sits above its first box, and the arrows
	// belong to the box, so shift+tab is the way up to it.
	bindEnvironment = binding{display: "⇧tab", keys: []string{"shift+tab"}, label: "environment", rank: rankAction, group: groupNavigate}
	// shift+enter accepts whatever is currently bound across every
	// remaining field, exactly as pressing enter on each in turn would —
	// the shortcut for a form where the defaults are already fine and the
	// rest is not worth tabbing through. Every huh field type answers to
	// plain "enter" for its own Next/Submit key (charm.land/huh/v2's
	// default keymap), and bubbletea v2 requests basic key disambiguation
	// from the terminal by default — the doc for tea.KeyboardEnhancements
	// names "shift+enter" as one of the keys this makes reachable with no
	// further setup. Where the terminal does not support it, this key
	// simply never arrives — plain enter, field by field, still works
	// exactly as it does today.
	//
	// alt+enter is a deliberate second way in, not a display alias — VS
	// Code's integrated terminal needs its own setting for real
	// shift+enter disambiguation (terminal.integrated.enableKittyKeyboard-
	// Protocol), and even with that on, a shift+enter keybinding installed
	// by Claude Code's own /terminal-setup (workbench.action.terminal.
	// sendSequence, sending literal ESC+CR) claims the key first regardless
	// — a real, reported conflict. ESC immediately
	// followed by one more byte is the older, universal "meta sends
	// escape" convention every terminal already speaks with zero protocol
	// negotiation, and github.com/charmbracelet/ultraviolet (bubbletea's
	// own input decoder) already parses that shape as alt+<key> — ESC+CR
	// decodes to alt+enter (`KeyEnter = rune(ansi.CR)`, decoder.go's
	// two-byte ESC-prefix case), a real, distinct key event, not two. That
	// is also exactly what "Option as Meta" produces on a terminal a
	// person enables it on by hand. Recognizing it here means the fallback
	// this feature already had — plain enter, field by field — has one
	// more terminal that needs no setup at all on rta's side, at the cost
	// of nothing: no plain "enter" ever carries ModAlt, so this can never
	// fire from an ordinary keypress.
	//
	// ctrl+s is the third way in and the only one every terminal can send:
	// shift+enter needs the keyboard protocol and alt+enter needs Option as
	// Meta, and Terminal.app has neither out of the box, so for the people
	// using it "submit" was a word in the footer for a key that never arrived.
	// A control byte needs nothing negotiated. Bubble Tea puts the terminal in
	// raw mode, which is what stops ctrl+s being the XOFF it is at a cooked
	// prompt, and no huh or bubbles field binds it, so it cannot be a letter of
	// anything typed.
	//
	// The bar names ctrl+s alone, first among the keys, and the overlay lists
	// the other two beside it as "also". Naming only one never hides a key that
	// works: it is the one every terminal sends, so whoever can press
	// shift+enter or alt+enter can press it too, and the bar no longer spells
	// out all three to teach one verb.
	bindFastSubmit = binding{
		display: "ctrl+s",
		keys:    []string{"ctrl+s", "shift+enter", "alt+enter"},
		label:   "submit", rank: rankExtra,
		group: groupAct,
	}
	bindBrowse = binding{
		display: "b", keys: []string{"b"}, label: "browse", rank: rankExtra, group: groupOpen,
		detail: "every capability, by plugin",
	}
	// The command list (commands.go): every verb of the screen, the panes and
	// every capability in one box that typing narrows. ctrl+k is the key
	// Raycast, Linear and VS Code taught, as a control byte every terminal sends
	// in raw mode, which is ctrl+s's reasoning above; it costs the boxes their
	// kill to the end of the line, which boxes this short rarely need. `:` is
	// the way in wherever letters are commands — where k9s and vim put theirs —
	// and the only one where a multiplexer or an editor's terminal keeps ctrl+k
	// for itself. Ranked with the ways out: it is where every key that is not on
	// the bar is, by name.
	bindCommands = binding{display: "ctrl+k", keys: []string{"ctrl+k", ":"}, label: "commands", rank: rankLeave, group: groupOpen}
	// The catalogue's and the search bar's way onto the dashboard: what
	// `rta dashboard add` does from a shell; on the dashboard itself it
	// opens the catalogue to pick from. `+` rather than `a`, which the
	// plugin pane already spends on allow.
	bindAdd = binding{display: "+", keys: []string{"+"}, label: "add tile", rank: rankExtra, group: groupArrange}
	// The same key inside the open search box, where it adds the highlighted
	// match and does not open the catalogue: two actions, so two words.
	bindAddResult = binding{display: "+", keys: []string{"+"}, label: "add as tile", rank: rankExtra, group: groupArrange}
	bindSearch    = binding{
		display: "/", keys: []string{"/"}, label: "search", rank: rankExtra, group: groupOpen,
		detail: "find a capability by name",
	}
	bindToggle = binding{display: "space", keys: []string{" ", "space", "x"}, label: "show/hide", rank: rankPrimary, group: groupArrange}
	// bindFilter filters the rows of a result's table, or the nodes of its tree, by
	// what is typed (filter.go). The key and the word the catalogue's filter has, for the same
	// thing done to the rows of an answer.
	bindFilter = binding{display: "/", keys: []string{"/"}, label: "filter", rank: rankExtra, group: groupArrange,
		detail: "show only the rows or nodes that hold the words typed", words: []string{"search", "find", "grep", "match"}}
	// bindFind searches a page with no rows to leave out, or the whole of one that has
	// (textfind.go): the key a pager searches with, and the word the dashboard has on it
	// for finding rather than narrowing.
	bindFind = binding{display: "/", keys: []string{"/"}, label: "search", rank: rankExtra, group: groupNavigate,
		detail: "find words on the page and go from one place to the next", words: []string{"find", "grep", "match"}}
	// bindSearchPage makes the line a filter is typed in a search of the page, and back
	// (searchInstead, filterInstead). No letter could, where a letter is typed.
	bindSearchPage = binding{display: "tab", keys: []string{"tab"}, label: "search page", rank: rankPrimary, group: groupNavigate}
	// bindMatch goes from one place a search found to the next and back, on a pager's own
	// letters for it. Not reserved to the shell, as bindCopyField's c is not: a plugin
	// may bind either (grant.list renews on n), and where the page on screen has an
	// action or a toggle on one it is that one's. So tab and shift+tab step as well,
	// which no plugin can bind, and are the ones offered there (matchHint).
	bindMatch = binding{
		display: "n/N", keys: []string{"n", "N", "tab", "shift+tab"}, label: "match", rank: rankPrimary, group: groupNavigate,
		verbs: []verb{{keys: []string{"n", "tab"}, label: "next match"}, {keys: []string{"N", "shift+tab"}, label: "previous match"}},
	}
	// bindSort opens the orders a result's table can be read in (sort.go).
	bindSort = binding{display: "S", keys: []string{"S"}, label: "sort", rank: rankExtra, group: groupArrange,
		detail: "put the table's rows in order by one of its columns", words: []string{"order", "ascending", "descending"}}
	// bindColumns opens the columns of the cursor's table, to turn off the ones
	// not wanted and ask for the ones the pane had no room for (columnpick.go):
	// the CLI's --columns. Shift like S and W, beside
	// which it sits, and for their reason: it changes how a table is read and
	// not what the answer holds, which y and a row's action still read whole.
	bindColumns = binding{display: "C", keys: []string{"C"}, label: "columns", rank: rankExtra, group: groupArrange,
		detail: "choose which of the table's columns are shown", words: []string{"hide", "fields"}}
	// bindWrap lets the values of a result's tables wrap inside their columns
	// rather than be cut to a line a row (cli.Options.Wrap), and back: the
	// CLI's --no-trunc. Shift like S, beside which it sits: both change how a
	// table is read and not what it holds.
	bindWrap = binding{display: "W", keys: []string{"W"}, label: "wrap", rank: rankExtra, group: groupArrange,
		detail: "wrap long values inside their columns, or cut them to a line", words: []string{"truncate", "no-trunc", "lines"}}
	// bindWiden draws the pictures of an answer as wide as the pane, to be scrolled, and
	// whole again (pictures.go). The key a reader of documents and a browser enlarge
	// with, and no letter, which would be some plugin's.
	bindWiden = binding{display: "+", keys: []string{"+"}, label: "full width", rank: rankExtra, group: groupArrange,
		detail: "draw the picture as wide as the pane, or the whole of it", words: []string{"zoom", "enlarge", "larger", "fit", "picture", "page"}}
	// bindTurn is the page before and after of an answer that comes a page at a time
	// (pageturn.go). The keys that move a tile, which is no answer, with the same two
	// beside them for a keyboard that has the brackets behind a chord.
	bindTurn = binding{
		display: "[ ]", keys: []string{"[", "]", "<", ">"}, label: "page", rank: rankPrimary, group: groupNavigate,
		verbs: []verb{{keys: []string{"[", "<"}, label: "previous page"}, {keys: []string{"]", ">"}, label: "next page"}},
	}
	// bindInspect opens the record of the cursor's row, and closes it
	// (inspect.go). A key no plugin can bind, so that it is the same one on
	// every list: a letter is some plugin's already. Of its own, though
	// bindToggle holds space too, whose other key is a row action's on a result.
	bindInspect = binding{display: "space", keys: []string{" ", "space"}, label: "inspect", rank: rankPrimary, group: groupOpen,
		detail: "the row or node whole, every field of it", words: []string{"record", "details", "preview", "peek", "whole"}}
	// bindFields hands the keys from a list to the record beside it and back.
	bindFields = binding{display: "tab", keys: []string{"tab", "shift+tab"}, label: "fields", rank: rankPrimary, group: groupOpen,
		detail: "step into the record beside the list"}
	// bindFull gives what stands beside a list the whole screen, and puts it back
	// (beside.go).
	bindFull = binding{display: "|", keys: []string{"|"}, label: "full screen", rank: rankExtra, group: groupArrange,
		detail: "what stands beside the list alone on the screen, or beside it again", words: []string{"zoom", "wide", "split", "side"}}
	// bindStep is the row before and after, from the record. A notation of its
	// own beside the arrows that move a cursor, because it is another verb: up
	// and down walk the fields there, and this swaps the record they are of.
	bindStep = binding{
		display: "←→", keys: []string{"left", "right", "h", "l"}, label: "row", rank: rankPrimary, group: groupNavigate,
		verbs: []verb{{keys: []string{"left", "h"}, label: "previous row"}, {keys: []string{"right", "l"}, label: "next row"}},
	}
	// bindCopyField and bindCopyRecord are the two copies of a record. c is no key
	// of every screen, and stays a plugin's to bind (plugin.Action): where one
	// does, it is the row's (copiesField).
	bindCopyField = binding{display: "c", keys: []string{"c"}, label: "copy", rank: rankAction, group: groupAct,
		detail: "the field under the cursor, whole", words: []string{"yank", "clipboard", "field"}}
	bindCopyRecord = binding{display: "y", keys: []string{"y"}, label: "copy…", rank: rankExtra, group: groupAct,
		detail: "the record as JSON, or any one field of it", words: []string{"yank", "clipboard", "json"}}
	bindMore = binding{display: "M", keys: []string{"M"}, label: "more rows", rank: rankPrimary, group: groupAct}
	// "approve" rather than "trust", because the footer has to say what the
	// key does and not what the subsystem is called: somebody looking at a
	// row marked "not run" is deciding whether to allow it, and that is the
	// word for it.
	bindTrust = binding{display: "t", keys: []string{"t"}, label: "approve", rank: rankAction, group: groupAct}
	// "access" and not "grant" or "allow": the command (`rta plugin access add`)
	// and the row's own warning both say access, and a footer inventing another
	// word for the thing two other surfaces already name is how somebody comes
	// to look for a `grant` subcommand that does something else. Allow is the
	// standing grant to an agent, which is another act.
	bindAllow = binding{display: "a", keys: []string{"a"}, label: "access", rank: rankAction, group: groupAct}

	// z folds the section of the selected tile or header and Z every section, on a
	// dashboard that has some, and on a result page the section the cursor is in
	// and all of them. Letters rather than enter alone, which opens a tile and a
	// row, and reserved, so that no plugin's action takes them on a page of its own
	// (pkg/plugin).
	bindFold    = binding{display: "z", keys: []string{"z"}, label: "fold", rank: rankExtra, group: groupArrange}
	bindFoldAll = binding{display: "Z", keys: []string{"Z"}, label: "fold all", rank: rankExtra, group: groupArrange}

	// ! goes to the next tile with something on the strip (toNextProblem). One verb,
	// spelled out so that the command list keeps it: a key that only moves a cursor
	// has no entry there, and this one goes to a place.
	bindNextProblem = binding{
		display: "!", keys: []string{"!"}, label: "next problem", rank: rankExtra, group: groupNavigate,
		detail: "the next tile that needs attention", words: []string{"attention", "alert", "warning", "issue"},
		verbs: []verb{{keys: []string{"!"}, label: "next problem"}},
	}

	// One notation for moving a cursor, everywhere. The dashboard is a grid
	// and the others are columns, but "the arrow keys move the thing you are
	// looking at" is one idea and reads worse as three.
	bindSelect = binding{
		display: "↑↓←→",
		keys:    []string{"up", "down", "left", "right", "k", "j", "h", "l", "tab", "shift+tab", "home", "end"},
		label:   "select", rank: rankPrimary,
		group: groupNavigate,
	}
	bindScroll = binding{
		display: "↑↓",
		keys:    []string{"up", "down", "k", "j"},
		label:   "scroll", rank: rankPrimary,
		group: groupNavigate,
	}
	bindColumn = binding{
		display: "↑↓",
		keys:    []string{"up", "down", "k", "j"},
		label:   "select", rank: rankPrimary,
		group: groupNavigate,
	}
	// The catalogue's way through a list that is longer than the screen. The
	// bubbles list answers to these, vim's page and end keys among them, and rta
	// never wrote them, so for as long as nothing named them they were on no bar
	// and in no overlay: eight pages and the only way to the last was down.
	bindPage = binding{
		display: "pgup/pgdn",
		keys:    []string{"pgup", "pgdown", "left", "right", "h", "l", "b", "u", "f", "d"},
		label:   "page", rank: rankExtra,
		group: groupNavigate,
	}
	bindEnds = binding{
		display: "home/end",
		keys:    []string{"home", "end", "g", "G"},
		label:   "first/last", rank: rankExtra,
		group: groupNavigate,
	}
	// The result pane's way through an answer taller than it. The viewport under
	// it is a pager and answers to a pager's keys (a page on pgup and pgdn, the
	// space bar, f and b; half a page on u and d and their ctrl forms), which rta
	// never wrote down, so they were on no bar and in no overlay. Not bindPage:
	// that one is the catalogue's list, which turns its pages on the arrows and
	// on h and l as well, and a result's arrows scroll a line. The space bar is
	// among them on an answer with no row, a text or a tree, as in any pager; on
	// one with rows it opens the row (bindInspect), and pagingHint leaves it out.
	bindPageView = binding{
		display: "pgup/pgdn",
		keys:    []string{"pgup", "pgdown", "space", " ", "f", "b", "u", "d", "ctrl+u", "ctrl+d"},
		label:   "page", rank: rankExtra,
		group: groupNavigate,
	}
)

// hintItem is one entry in a footer: a binding, or an ad-hoc pair for the
// per-capability actions, whose keys and words come from the capability
// rather than from the vocabulary.
//
// keys is what this entry teaches, which is not always what it displays: "↑↓"
// stands for six keys and "c" for one. Carrying it is what lets a test ask the
// only question that matters about a footer — does this screen advertise every
// key it answers to — without parsing a rendered bar back into intentions.
type hintItem struct {
	display, label string
	rank           int
	keys           []string
	// group is where the `?` overlay lists the entry. Only a hint for a key has
	// one: the bar's notice (a flash) carries a style and is never listed there.
	group group
	// lead says the bar shows the entry, when it has the room (barItems). It is
	// said where the entry is made (leads) and not in a list of keys per screen,
	// which could name one the screen no longer offers.
	lead bool
	// typed says the entry teaches typing: every printable key the screen has
	// not claimed for something else is a letter of a text. No list of keys can
	// say that, and a test that held a footer to its keys needs to be told.
	typed bool
	// style renders the whole entry when it is not a key hint. Only the flash
	// uses it: a confirmation is an answer rather than something to press, and
	// it has read green since it existed.
	style *lipgloss.Style
	// wrap says the label is a sentence and not a pair of words: a form's
	// refusal, which ends in what to do about it. It is wrapped across the rows
	// the bar has, in place of being cut at the width, and is never the entry
	// dropped to make room.
	wrap bool
	// rows is the label laid out already in more rows than one, for a line about a
	// waiting call, whose start is never cut (inRows). The bar is as much taller.
	rows []string
	// detail, words and verbs are the binding's, for the command list.
	detail string
	words  []string
	verbs  []verb
	// target is the capability a declared action opens, safety its class and
	// onRow whether it acts on the row under the cursor: what the command list
	// says of the entry, and the answer's own key where a call waits.
	target string
	safety plugin.Safety
	onRow  bool
	// inPane says the record beside the bar already teaches the entry
	// (actionLines): it never leads the bar, and everything else that reads the
	// entries, the `?` overlay and the command list, still has it.
	inPane bool
}

// item is the entry of a binding.
//
// Never inlined, and neither is anything below that makes an entry: one is a large struct,
// a screen lists a dozen, and the compiler wrote each of them out field by field where it
// is listed.
//
//go:noinline
func item(b binding) hintItem {
	it := labelled(b, b.label)
	it.detail = b.detail
	return it
}

// action is a per-capability shortcut — `a add` on the note tile: the one kind
// of thing on a screen that cannot be guessed from any other screen. It is an
// act, which is what a declared action is, and a key of this shape that is
// something else says so (inGroup).
//
//go:noinline
func action(key, label string) hintItem {
	return hintItem{display: key, label: label, rank: rankAction, keys: []string{key}, group: groupAct}
}

// labelled overrides a binding's word for one screen, for the cases where the
// same key genuinely does a more specific thing worth naming. The binding's
// detail is about the thing it names in general, and is left with it.
//
//go:noinline
func labelled(b binding, label string) hintItem {
	return hintItem{
		display: b.display, label: label, rank: b.rank, keys: b.keys, group: b.group,
		words: b.words, verbs: b.verbs,
	}
}

// inGroup is the entry listed under another group than the one its binding
// or its builder gives it: the same key does a different kind of thing on a
// screen of its own, and the overlay sorts by what it does here.
//
//go:noinline
func inGroup(g group, it hintItem) hintItem {
	it.group = g
	return it
}

// leads is the entry as one of those the bar shows: what a person came to the
// screen for, or could not guess. A screen marks more than its bar has room for,
// and the first of them it offers are the ones shown, so the order it lists them
// in is the order of what matters most there.
//
//go:noinline
func leads(it hintItem) hintItem {
	it.lead = true
	return it
}

// enterActs is enter where it carries out what the screen has been asking for —
// a form's next step, a confirmation's run, a picker's choice — and is an act,
// where bindOpen is the enter that opens something. Both are one key; the
// overlay sorts by what it does where it is pressed.
//
//go:noinline
func enterActs(label string) hintItem {
	return inGroup(groupAct, labelled(bindOpen, label))
}

// alias records that an entry also answers to extra keys it does not have room
// to display — `enter` beside `c configure`, where showing both would spend a
// second slot in the bar to teach the same verb twice.
//
// It is not a licence to hide keys: an alias is a key somebody would try, not
// one they would have to be told. Anything that does something a person could
// not guess from the displayed key belongs in its own entry.
//
//go:noinline
func alias(it hintItem, extra ...string) hintItem {
	it.keys = append(append([]string{}, it.keys...), extra...)
	return it
}

// without is it with the keys in taken left out. A key does one thing on a
// screen, and an entry that teaches the keys of a pager has to leave the ones a
// row action or a toggle of the same screen has already claimed to them: `d`
// pages the pane of a text and checks a note off on the list of notes.
//
//go:noinline
func without(it hintItem, taken []string) hintItem {
	it.keys = slices.DeleteFunc(slices.Clone(it.keys), func(k string) bool { return slices.Contains(taken, k) })
	return it
}

// fitHintBar lays the hints out in at most maxLines lines of the given
// width, dropping the least important only when even that will not hold.
//
// One at a time, and not the whole bar for a shorter one: that is how "[ ] move"
// came to be on some tiles' bars and not on others', when nothing about moving
// changed and the bar just gave up.
//
// A bar that still had to drop something ends in "…", because a footer that
// quietly shows less than the truth is how a key becomes undiscoverable. It
// says that of what the width took and of nothing else: a hint that was never
// among the bar's five (barItems) was not dropped, and `ctrl+k` and `?`, which
// end the bar, are where it is.
func fitHintBar(width, maxLines int, items ...hintItem) string {
	return fitBar(width, maxLines, false, items...)
}

// fitBar is fitHintBar, and for the bars of the forms, whose rows are shared
// out: see layout.
func fitBar(width, maxLines int, balance bool, items ...hintItem) string {
	if len(items) == 0 {
		return ""
	}
	if maxLines < 1 {
		maxLines = 1
	}
	keep := make([]bool, len(items))
	for i := range keep {
		keep[i] = true
	}
	for {
		bar, lines := layout(items, keep, width, maxLines, balance)
		if width <= 0 || lines <= maxLines {
			return bar
		}
		// Highest rank goes first, and within a rank the rightmost — so the
		// bar shortens from its tail, which is where the eye stops looking. A
		// sentence is not in the running: it is what the bar is saying, and it
		// has already been fitted to the rows the bar has.
		victim, worst := -1, rankAnswer
		for i, k := range keep {
			if k && !items[i].wrap && items[i].rank >= worst {
				victim, worst = i, items[i].rank
			}
		}
		if victim < 0 {
			return bar // nothing left to drop; a long bar beats no bar
		}
		keep[victim] = false
	}
}

// barCell is one piece of a laid-out row. fixed marks a row of a wrapped
// sentence, which is drawn where it fell and is not moved to even a bar out.
type barCell struct {
	text  string
	w     int
	fixed bool
}

// layout packs the kept hints into lines, greedily, and reports how many it
// took. Hints are never split: a half-rendered key is worse than a missing
// one. The ellipsis is packed like any other part, so a bar that had to drop
// something cannot overflow by announcing it.
//
// A sentence (hintItem.wrap) leads its own rows when it takes more than one,
// the first marked and the rest indented under it, and the hints carry on from
// the end of its last row. It is fitted to leave that row room for how to leave
// the screen (rankLeave), since a bar that said what was wrong and not how to
// get out of it is the one the ranks above exist to prevent. Its ellipsis is
// left out when no row is left to put it on: the sentence has filled the bar,
// and "…" on a third row would be the bar's only overflow.
//
// balance shares two rows out when the second would hold a single hint beside
// a first that holds several: `esc cancel` alone under four others reads as a
// different kind of thing from the keys above it, and the last hint moved down
// leaves both rows a plain list. Only the forms ask for it.
func layout(items []hintItem, keep []bool, width, maxLines int, balance bool) (string, int) {
	sep := theme.Subtle.Render(" · ")
	sepW := measure.Width(sep)
	// What a sentence leaves the end of its last row free for: the hints that
	// say how to leave, which are the last of the rest to be dropped. Not the
	// command list's key ranked beside them, which a refusal outranks: the list
	// is where whatever the bar dropped is still found, and the refusal is the
	// answer to the key just pressed, whose remedy is at its end.
	reserve := 0
	for i, it := range items {
		if keep[i] && !it.wrap && it.rank <= rankLeave && !slices.Contains(it.keys, bindCommands.keys[0]) {
			reserve += sepW + measure.Width(it.display+" "+it.label)
		}
	}

	var parts [][]string
	dropped := false
	sentence := false
	for i, it := range items {
		if !keep[i] {
			dropped = true
			continue
		}
		switch {
		case len(it.rows) > 0:
			parts = append(parts, it.styledRows())
		case it.wrap && width > 0:
			parts = append(parts, sentenceRows(it, width, maxLines, reserve))
			sentence = true
		case it.style != nil:
			parts = append(parts, []string{it.style.Render(it.display + " " + it.label)})
		default:
			parts = append(parts, []string{hint(it.display, it.label)})
		}
	}
	if len(parts) == 0 {
		return "", 0
	}

	var (
		rows [][]barCell
		cur  []barCell
		curW int
	)
	flush := func() {
		if len(cur) > 0 {
			rows = append(rows, cur)
			cur, curW = nil, 0
		}
	}
	begin := func(c barCell) {
		cur, curW = append(make([]barCell, 0, 4), c), 1+c.w
	}
	put := func(c barCell) {
		switch {
		case curW == 0:
			begin(c)
		case width > 0 && curW+sepW+c.w > width:
			flush()
			begin(c)
		default:
			cur, curW = append(cur, c), curW+sepW+c.w
		}
	}
	for _, p := range parts {
		if len(p) == 1 {
			put(barCell{text: p[0], w: measure.Width(p[0])})
			continue
		}
		flush()
		for _, r := range p[:len(p)-1] {
			rows = append(rows, []barCell{{text: r, w: measure.Width(r), fixed: true}})
		}
		last := p[len(p)-1]
		begin(barCell{text: last, w: measure.Width(last), fixed: true})
	}
	if dropped {
		more := barCell{text: theme.Subtle.Render("…"), w: 1}
		noRoom := sentence && width > 0 && curW+sepW+more.w > width && len(rows)+1 >= maxLines
		if !noRoom {
			put(more)
		}
	}
	flush()

	if balance && len(rows) >= 2 {
		prev, last := rows[len(rows)-2], rows[len(rows)-1]
		if moved := prev[len(prev)-1]; len(last) == 1 && !last[0].fixed && len(prev) >= 2 && !moved.fixed &&
			(width <= 0 || 1+moved.w+sepW+last[0].w <= width) {
			rows[len(rows)-2] = prev[:len(prev)-1]
			rows[len(rows)-1] = []barCell{moved, last[0]}
		}
	}

	lines := make([]string, len(rows))
	for i, row := range rows {
		texts := make([]string, len(row))
		for j, c := range row {
			texts[j] = c.text
		}
		lines[i] = " " + strings.Join(texts, sep)
	}
	return strings.Join(lines, "\n"), len(lines)
}

// inRows is it with its label in as many rows of w cells as whole, the start of it, takes:
// what comes after whole is what is cut, and the rows break where a table breaks a name. One
// row where that is enough, which is how every label of a bar is drawn, and never more than
// half the window, so that a terminal too small for the line still shows what it is about.
func (m Model) inRows(it hintItem, whole string, w int) hintItem {
	if m.width <= 0 {
		return it
	}
	w = max(w, 8)
	if whole != it.label {
		whole += "…" // which stands after it where the rest is cut
	}
	rows := cli.WrapCell(it.label, w)
	rows = rows[:min(len(rows), len(cli.WrapCell(whole, w)), max(m.height/2, 1))]
	last := it.label
	for _, row := range rows[:len(rows)-1] {
		_, last, _ = strings.Cut(last, row)
	}
	rows[len(rows)-1] = measure.Truncate(strings.TrimLeft(last, " "), w, "…")
	if len(rows) == 1 {
		it.label = rows[0]
		return it
	}
	it.rows = rows
	return it
}

// barLines is the most rows a bar of items may take: the two of every bar, and those a line
// in several rows has beyond its first.
func barLines(items []hintItem) int {
	most := footerMaxLines
	for _, it := range items {
		most += max(len(it.rows)-1, 0)
	}
	return most
}

// styledRows is a label in rows as the bar draws it, the ones after the first indented to
// stand under its words.
func (it hintItem) styledRows() []string {
	first, rest := hint(it.display, it.rows[0]), theme.Subtle
	if it.style != nil {
		first, rest = it.style.Render(it.display+" "+it.rows[0]), *it.style
	}
	styled := make([]string, len(it.rows))
	styled[0] = first
	for i, row := range it.rows[1:] {
		styled[i+1] = strings.Repeat(" ", measure.Width(it.display)+1) + rest.Render(row)
	}
	return styled
}

// sentenceRows is a sentence wrapped to the width, each row styled as the
// entry is, the first led by its mark and the rest indented to stand under the
// words. One that will not fit the rows the bar has loses its middle (elide).
func sentenceRows(it hintItem, width, maxLines, reserve int) []string {
	w := max(width-3, 8) // the bar's lead, and the mark or the indent that stands for it
	if reserve >= w/2 {
		reserve = 0 // no room to keep any: the sentence is what the bar is for
	}
	lines := wrapped(it.label, w, maxLines, reserve)
	if lines == nil {
		lines = wrapped(elide(it.label, w, maxLines, reserve), w, maxLines, 0)
	}
	if lines == nil {
		lines = []string{measure.Truncate(it.label, w, "…")}
	}
	rows := make([]string, len(lines))
	for i, line := range lines {
		lead := "  "
		if i == 0 {
			lead = it.display + " "
		}
		rows[i] = lead + line
		if it.style != nil {
			rows[i] = it.style.Render(rows[i])
		}
	}
	return rows
}

// wrapped is text in rows of w cells, or nil when it needs more than maxLines of
// them or would leave the last of those less than reserve cells short of w.
func wrapped(text string, w, maxLines, reserve int) []string {
	lines := strings.Split(measure.Wrap(text, w, ""), "\n")
	if len(lines) > maxLines || (len(lines) == maxLines && measure.Width(lines[len(lines)-1]) > w-reserve) {
		return nil
	}
	return lines
}

// elide cuts the middle out of text until what is left wraps into maxLines rows
// of w cells, the last with reserve cells free. The start stays, since it says
// what went wrong, and so does more of the end, since that is where a remedy
// goes; the cut is marked, and made between words where there is a word to cut
// at.
//
// A refusal is "what went wrong — its hint", and a third of the room is about
// what a short message takes, so the start ended with the message and the cut
// began on the first words of the hint: "drop the trailing slash" went, and
// the reasons after it stayed. When the message fits in half the room it is
// kept whole and the start goes on into the hint by a third of what is left.
func elide(text string, w, maxLines, reserve int) string {
	capacity := maxLines*w - reserve - 2 // the mark of the cut and the space after it
	headCells := capacity / 3
	if message, _, ok := strings.Cut(text, " — "); ok {
		if lead := measure.Width(message) + 3; lead <= capacity/2 { // 3 for the dash and its spaces
			headCells = lead + (capacity-lead)/3
		}
	}
	total := measure.Width(text)
	head := measure.Truncate(text, headCells, "")
	if len(head) < len(text) && text[len(head)] != ' ' {
		if i := strings.LastIndexByte(head, ' '); i > 0 {
			head = head[:i]
		}
	}
	for tailCells := capacity - headCells; tailCells > 0; tailCells-- {
		tail := measure.TruncateLeft(text, total-tailCells, "")
		if from := len(text) - len(tail); from > 0 && text[from-1] != ' ' {
			if i := strings.IndexByte(tail, ' '); i >= 0 {
				tail = tail[i+1:]
			}
		}
		cut := strings.TrimRight(head, " ") + "… " + strings.TrimLeft(tail, " ")
		if wrapped(cut, w, maxLines, reserve) != nil {
			return cut
		}
	}
	return measure.Truncate(text, w*maxLines-reserve, "…")
}

// footerMaxLines bounds how tall a hint bar may grow. Two lines is enough
// for every screen in the app at any width people actually use, and a third
// would start eating the content the footer exists to explain.
const footerMaxLines = 2

// footerItems is every key the screen currently on show answers — every screen,
// in one table. The bar shows the few of them that matter most (barItems), and
// the `?` overlay and the command list have them all.
//
// It used to be seven expressions written at the seven places a bar was
// painted, and the profiles pane is what that cost: `f` opened it from the day
// it was written and the dashboard's footer never learned to say so. A key
// nobody can see is a key nobody has, however well it works.
//
// One table also makes the guarantee testable. Every entry carries the keys it
// teaches, so a test can put the model in each screen, press everything, and
// fail on anything that does something without appearing here — which is the
// only way this stops drifting again the next time a pane gains an action. And
// a key that is off the bar is still in it, so that shortening the bar takes no
// key away from anybody who looks for one.
func (m Model) footerItems(screen mode) []hintItem {
	if m.dialog != nil && screen == m.mode {
		return m.dialogItems()
	}
	items := m.screenItems(screen)
	// A call waiting is the one thing every screen that can answer it leads
	// with, and gives up last: the line above says it, and this is the key that
	// answers. The agent tile's own `w waiting`, and its page's, already is that,
	// and says it once.
	if screen == m.mode && len(m.waiting) > 0 {
		own := slices.IndexFunc(items, func(it hintItem) bool {
			return it.target == queueCapability && slices.Contains(it.keys, "w")
		})
		switch {
		case own >= 0:
			items[own].rank = rankAnswer
		case m.answersWaiting():
			answer := action("w", "answer")
			answer.target, answer.rank = queueCapability, rankAnswer
			items = append([]hintItem{answer}, items...)
		}
	}
	// The list's key at the end the ways out are at, before `?`: both are where
	// a key that is not on the bar is found, the one by name and the other by
	// group. `:` is one of its keys only where letters are commands.
	if m.commandsOffered(screen) {
		commands := item(bindCommands)
		if !m.helpOffered(screen) {
			commands = without(commands, []string{":"})
		}
		items = append(items, commands)
	}
	// The overlay's key is advertised on exactly the screens that answer it
	// (help.go), last so that of the three that share its rank it is the first to
	// go: it is the fallback for what is not on the bar, not a thing to keep at
	// their expense.
	if m.helpOffered(screen) {
		items = append(items, item(bindHelp))
	}
	return items
}

// barHeads is how many entries a bar has room for before the three that end it:
// the way out, the command list and `?`.
const barHeads = 2

// barItems is the bar of a screen: of the keys it answers (footerItems), five at
// most. A person reads five words at the foot of a screen and searches a dozen,
// and a bar of two full lines ended in "…" on the screens that had the most to
// say, so what it did show was whatever had been ranked over the rest.
//
// The key that answers a waiting call and the notice of a row that left come
// first, wherever they apply. Then the screen's leads, in the order it lists
// them, while there is room among the heads. Then the way out, and the two keys
// that find everything else: by name in the command list, and by group in the
// overlay, where a box does not type `?`. A form's bar has no `?` and shows one
// lead more.
//
// A screen that offers no command list is a question, an armed answer or a call
// that runs (commandsOffered). There nothing else would find a key that was left
// off, so nothing is.
func (m Model) barItems(screen mode) []hintItem {
	items := m.footerItems(screen)
	var bar []hintItem
	if left, ok := m.leftItem(screen); ok {
		bar = append(bar, left)
	}
	if !m.commandsOffered(screen) {
		return append(bar, items...)
	}
	heads := barHeads
	if !m.helpOffered(screen) {
		heads++
	}
	for _, it := range items {
		if it.rank < rankLeave {
			bar = append(bar, it)
		}
	}
	for _, it := range items {
		if it.lead && !it.inPane && it.rank > rankLeave && len(bar) < heads {
			// Every lead gives way as an act does, whatever its binding's rank, so
			// that a narrow bar loses the last of them first.
			it.rank = rankAction
			bar = append(bar, it)
		}
	}
	leaves := false
	for _, it := range items {
		if it.rank != rankLeave {
			continue
		}
		if finds := slices.Contains(it.keys, bindCommands.keys[0]) || slices.Contains(it.keys, bindHelp.keys[0]); !finds {
			// One way out: `esc back` where there is somewhere to go back to, with
			// `q quit` found where the rest is.
			if leaves {
				continue
			}
			leaves = true
		}
		bar = append(bar, it)
	}
	return bar
}

// leftItem is the notice of a row that left on a refresh (leftNotice), said in
// the bar where the flash is and ranked with it, in the warning colour since it
// is not an answer to any key. After the flash, which answers the key just
// pressed: a write cancelled at its question says "nothing ran" first, and the
// row that went on the reload went by somebody else's hand. It stands in a
// lead's place, as the key that answers a call does. Not beside a record, which
// says it over the row that took the place (recordHead).
func (m Model) leftItem(screen mode) (hintItem, bool) {
	if screen != modeResult || !m.leftHere() || m.inspecting() {
		return hintItem{}, false
	}
	warn := theme.WarnText
	said := m.left.text
	if m.width > 0 {
		said = measure.Truncate(said, max(m.width-3, 8), "…")
	}
	return hintItem{display: "⚠", label: said, rank: rankNotice, style: &warn}, true
}

// pressFor is the press the keyboard sends for a key named as a handler names
// it (msg.String()), which is how a key is replayed on a screen that did not see
// it pressed.
//
// As the terminal's decoder builds it, and not as a name with the name for its
// text: a modifier is a flag on the key, a named key carries no text, and a
// capital is its letter with shift. A press of shift+tab whose text was
// "shift+tab" read as the key to rta's own switches and as nine letters to the
// box a screen hands a key on to. A name no key has is the empty press.
func pressFor(key string) tea.KeyPressMsg {
	var mod tea.KeyMod
	name := key
	// In the order String writes them, so one press can carry several.
	for _, m := range []struct {
		prefix string
		mod    tea.KeyMod
	}{{"ctrl+", tea.ModCtrl}, {"alt+", tea.ModAlt}, {"shift+", tea.ModShift}} {
		if rest, ok := strings.CutPrefix(name, m.prefix); ok && rest != "" {
			mod, name = mod|m.mod, rest
		}
	}
	if code := keyCode(name); code != 0 {
		p := tea.KeyPressMsg{Code: code, Mod: mod}
		if code == tea.KeySpace && mod == 0 {
			p.Text = " "
		}
		return p
	}
	r, size := utf8.DecodeRuneInString(name)
	if size == 0 || size != len(name) {
		return tea.KeyPressMsg{}
	}
	if mod != 0 {
		return tea.KeyPressMsg{Code: r, Mod: mod}
	}
	p := tea.KeyPressMsg{Code: r, Text: name}
	if unicode.IsUpper(r) {
		p.Code, p.ShiftedCode, p.Mod = unicode.ToLower(r), r, tea.ModShift
	}
	return p
}

// keyCode is the code of a key that has a name rather than a character, and 0
// for any other.
func keyCode(name string) rune {
	switch name {
	case "up":
		return tea.KeyUp
	case "down":
		return tea.KeyDown
	case "left":
		return tea.KeyLeft
	case "right":
		return tea.KeyRight
	case "enter":
		return tea.KeyEnter
	case "esc":
		return tea.KeyEscape
	case "tab":
		return tea.KeyTab
	case "home":
		return tea.KeyHome
	case "end":
		return tea.KeyEnd
	case "pgup":
		return tea.KeyPgUp
	case "pgdown":
		return tea.KeyPgDown
	case "backspace":
		return tea.KeyBackspace
	case "delete":
		return tea.KeyDelete
	case " ", "space":
		return tea.KeySpace
	}
	return 0
}

// teachesKey is whether some entry teaches key.
func teachesKey(items []hintItem, key string) bool {
	for _, it := range items {
		for _, k := range it.keys {
			if k == key {
				return true
			}
		}
	}
	return false
}

// screenItems is one screen's own vocabulary, before the overlay's key.
func (m Model) screenItems(screen mode) []hintItem {
	switch screen {
	case modeDashboard:
		return m.dashFooterItems()
	case modeResult:
		return m.resultFooterItems()
	case modePlugins:
		return m.pluginFooterItems()
	case modeProfiles:
		return m.profileFooterItems()
	case modeProfilePlugins:
		// An environment holding no plugin says "Press n to add one", and the
		// bar offered to configure, set a credential for and delete nothing.
		if row, ok := m.openProfile(); ok && len(row.conns) == 0 {
			return []hintItem{leads(item(bindNew)), alias(item(bindBack), "left", "h"), item(bindQuit)}
		}
		// What the row under the cursor is for. Another plugin is `n`, which leads
		// where there is no row.
		return []hintItem{
			item(bindColumn), leads(alias(item(bindConfig), "enter", "e")), item(bindNew),
			leads(item(bindSecret)), item(bindRemove),
			alias(item(bindBack), "left", "h"), item(bindQuit),
		}
	case modeBrowse:
		if m.list.FilterState() == list.Filtering {
			return filteringItems()
		}
		// While a filter is applied the first esc clears it and a second leaves
		// (browseKeys), so the one word "back" was untrue for the first press.
		back := item(bindBack)
		if m.list.FilterState() == list.FilterApplied {
			back = labelled(bindBack, "clear filter")
		}
		return []hintItem{
			item(bindColumn), item(bindPage), item(bindEnds), leads(enterActs("run")), item(bindAdd),
			leads(labelled(bindSearch, "filter")), back, item(bindQuit),
		}
	case modeForm:
		var hints []hintItem
		escWord, fastWord := "cancel", "submit"
		if m.form != nil {
			hints = fieldHints(m.form.form, len(m.form.fields), m.offering)
			// A box with a key of its own keeps the bar for it: what completes a box
			// is said nowhere else, and the picker is a row on the screen above.
			if m.form.environmentAbove() {
				up := item(bindEnvironment)
				if len(hints) == 0 {
					up = leads(up)
				}
				hints = append(hints, up)
			}
			escWord = escLabel(m.form.form)
			if escWord == "cancel" && m.form.firstStage != nil {
				escWord = "back"
			}
			// The first stage of a form that asks in two only moves on to the
			// second, whichever of the keys is pressed.
			if !m.form.final {
				fastWord = "next step"
			}
		}
		enter := leads(enterActs(m.formEnterWord()))
		// Where enter and the fast keys do the same, one entry teaches both
		// (alias): the last box of a first stage read "enter next ·
		// ctrl+s next".
		if enter.label == fastWord {
			return append(hints, alias(enter, bindFastSubmit.keys...), labelled(bindBack, escWord))
		}
		// And where enter submits under the word for what that does, the bar has no
		// need of a second key for it.
		fast := labelled(bindFastSubmit, fastWord)
		if !m.enterSubmits() {
			fast = leads(fast)
		}
		return append(hints, enter, fast, labelled(bindBack, escWord))
	case modeTheme:
		var hints []hintItem
		if m.themePick != nil {
			return append(fieldHints(m.themePick.form, 1, nil),
				leads(enterActs("edit")), item(bindFastSubmit), labelled(bindBack, escLabel(m.themePick.form)),
			)
		}
		if m.themeForm != nil {
			// Every box in the theme editor completes — the palette names
			// and the current values — so the predicate is a constant.
			hints = fieldHints(m.themeForm.form, len(themeFieldOrder), func(*huh.Input) offering { return offersList })
		}
		// The editor ends in a save, which is what enter does on its last box.
		word, fast := "next", leads(item(bindFastSubmit))
		if m.themeForm != nil && onLastField(m.themeForm.form) {
			word, fast = "save", item(bindFastSubmit)
		}
		return append(hints, leads(enterActs(word)), fast, labelled(bindBack, "cancel"))
	case modePick:
		var hints []hintItem
		verb, esc := "choose", "cancel"
		if m.pick != nil {
			hints = fieldHints(m.pick.form, 1, nil)
			verb, esc = m.pick.kind.verb(), escLabel(m.pick.form)
		}
		return append(hints,
			leads(enterActs(verb)), item(bindFastSubmit), labelled(bindBack, esc),
		)
	case modeRunning:
		// "stop it" over "cancel": cancel is already this binding's label
		// on the form screens, where it means "discard what I typed", and
		// what is stopped here is a call that may already have reached the
		// far end. "leave it running" was the old label, and esc never did
		// that — runningKeys cancels the context and flashes "cancelled".
		return []hintItem{
			alias(labelled(bindBack, "stop it"), "q"),
			inGroup(groupNavigate, action("ctrl+c", "quit")),
		}
	case modeConfirm:
		return m.confirmFooterItems()
	}
	return nil
}

// filteringItems is the bar while the catalogue's filter box holds the
// keyboard, where q, / and + are letters of a query and esc clears it rather
// than leaving: the dashboard's search bar has the same bar for the same
// reason (searchEditingItems), and the catalogue went on advertising "q quit"
// and "esc back" over a box that typed one and cancelled the other.
func filteringItems() []hintItem {
	return []hintItem{
		leads(hintItem{display: "↑↓", label: "select", rank: rankPrimary, keys: []string{"up", "down"}, group: groupNavigate}),
		leads(enterActs("apply")), labelled(bindBack, "clear"),
		{display: "ctrl+c", label: "quit", rank: rankLeave, keys: []string{"ctrl+c"}, group: groupNavigate},
	}
}

// footerFor renders one screen's bar, with the flash beside it.
//
// It takes the screen rather than reading m.mode so that a view function is
// self-contained: pluginsView asks for the plugin pane's keys and gets them,
// whatever state the model happens to be in. Reading m.mode here would make
// every view's footer depend on a field none of them otherwise touch, which is
// the kind of coupling that makes a test render the right pane under the wrong
// bar and still pass.
//
// The flash lives here because it is the answer to the key just pressed, and
// the bar is where the key was advertised — putting the confirmation anywhere
// else makes somebody look for it.
func (m Model) footerFor(screen mode) string {
	// An armed delete replaces the whole bar rather than joining it. While
	// the removal is one key away every other hint is a distraction, and `y`
	// must not keep the meaning this pane's own vocabulary gives it — in
	// modeProfiles it copies export lines. The bar is also what makes the
	// gate honest: it names exactly what `y` would remove, in the place the
	// key that armed it was advertised. Gated on m.mode as well as the armed
	// string so a view rendered for another screen under this state — which
	// no key sequence reaches, but tests do — keeps its own bar.
	if m.armedDelete != "" && screen == m.mode {
		// The names as a listing shows them (textclean.Name), and not drawn raw:
		// a profile's name and a plugin key are a config file's, which a drop-in
		// or a repository can bring, and this is the line read to know exactly
		// what goes. A right-to-left override reordered what followed it and an
		// escape sequence could hide it; quoted, the oddness is what is seen.
		label := "delete profile " + textclean.Name(m.armedDelete) + " and revoke the grants naming it"
		if screen == modeProfilePlugins {
			label = "remove " + textclean.Name(m.armedDelete) + " from " + textclean.Name(m.profileOpen)
		}
		if m.width > 0 {
			label = measure.Truncate(label, max(m.width-3, 8), "…")
		}
		bad := theme.BadText
		return m.questionBar([]hintItem{
			{display: "y", label: label, rank: rankAction, keys: []string{"y"}, group: groupAct},
			{display: "✗", label: "any other key cancels", rank: rankAction, style: &bad},
		})
	}
	// An armed answer replaces the bar for the same reason: while one key
	// answers, the line that names the call is what the screen is for.
	if m.armed != nil && screen == m.mode {
		return m.questionBar(m.armedItems())
	}
	items := m.barItems(screen)
	if m.flash != "" {
		// Packed with everything else rather than appended after it, which is
		// the whole fix: it used to be glued on past the width fitHintBar had
		// just packed to, so a long confirmation ran off the edge or soft
		// wrapped — and tilesRoom measures the window over the tiles from
		// lipgloss.Height(dashFooter()), which then reported one line while
		// the terminal drew two. A saved-profile message stole a row the grid
		// had already given to a tile and scrolled the header off the top.
		//
		// rankNotice, so nothing but the key that answers a waiting call outlasts
		// it: it is the answer to the key just pressed, which is more use in that
		// moment than any hint beside it, the way out included. Both fit: the flash
		// is cut to one line and the bar has two.
		//
		// And first rather than last. A long flash fills its line, and the
		// ellipsis of a bar that dropped something is packed after the final
		// part, so with the flash at the end "…" took a line of its own, the
		// bar was three lines, and fitHintBar dropped how to leave to get
		// back to two. Ahead of the hints, the rest of the bar and its "…"
		// share the second line.
		//
		// A refusal on a form is the one flash with a remedy at its end, the
		// connection editor's most of all (`rta plugin install pg installs it`),
		// and is wrapped across the rows the bar has, not cut at the width: the
		// end of it is what to do about it. The receipt of an answer is the other
		// that is not cut, and the bar grows for it. Any other is a sentence of
		// confirmation, and is cut.
		items = append([]hintItem{m.flashItem(m.flash == m.flashBad && formScreen(screen))}, items...)
	}
	return fitBar(m.width, barLines(items), formScreen(screen), items...)
}

// questionBar is the bar a question in the footer takes the whole of: items, under what the
// key just pressed did not do. A press that was no answer yet, and a call that goes
// somewhere else by now, leave the question up and say why, and the bar has that row more.
func (m Model) questionBar(items []hintItem) string {
	most := barLines(items)
	if m.flash != "" && m.flash == m.flashBad {
		said := m.flashItem(false)
		items, most = append([]hintItem{said}, items...), most+max(len(said.rows), 1)
	}
	return fitHintBar(m.width, most, items...)
}

// flashItem is the flash as an entry of a bar, wrapped across the bar's rows
// when wrap says it is a refusal whose end is its remedy, whole in the rows it
// takes when it is the receipt of an answer, and cut to one line otherwise.
func (m Model) flashItem(wrap bool) hintItem {
	mark, style := "✓", theme.GoodText
	switch m.flash {
	case m.flashBad:
		mark, style = "✗", theme.BadText
	case m.flashGuide:
		mark, style = "→", theme.Subtle
	}
	// Truncated as well as packed. Every other entry is two words and is never
	// split — "a half-rendered key is worse than a missing one" — but a
	// confirmation is a sentence, so the one that does not fit has to give
	// ground rather than run off the edge.
	//
	// And cleaned first, as every pane cleans the data it draws. A flash is
	// often somebody else's words: an error's message, kubectl's first line of
	// stderr, which can be an API server's own text, the names a listing found.
	// It was drawn as it came, so an override in a server's error reordered the
	// footer. Display only, so a character that reorders text is spelled out
	// rather than dropped.
	it := hintItem{display: mark, label: textclean.Terminal(m.flash), rank: rankNotice, style: &style, wrap: wrap}
	switch {
	case wrap:
		return it
	case m.flash == m.flashWhole:
		return m.inRows(it, it.label, m.width-3)
	}
	return m.inRows(it, "", m.width-3)
}

// formScreen is whether the screen is a form, whose bar speaks of the boxes and
// whose refusals are about what was typed in them.
func formScreen(screen mode) bool {
	switch screen {
	case modeForm, modeTheme, modePick:
		return true
	}
	return false
}

// refuse is a flash that says what the key just pressed did not do: a save
// that failed, a copy that found nothing, a row that cannot take the action.
//
// **It is drawn as a refusal, with the cross a form's error gets.** Every
// flash wore the green check mark of success, so "config not saved: permission
// denied" read as the confirmation of the save beside it. The mark follows the
// text and not a flag that outlives it: a later flash is a different string,
// and a key clears it, so a refusal can never colour what replaced it.
func (m *Model) refuse(msg string) {
	m.flash, m.flashBad = msg, msg
}

// guide is a flash that says what to do next and reports nothing done: "pick a
// row, then d done". It wore the green check of a success, which read as the
// confirmation of a press that had only opened a list; the same rule as refuse,
// that the mark follows the text.
func (m *Model) guide(msg string) {
	m.flash, m.flashGuide = msg, msg
}

// refused is refuse for the helpers that hand their line back to be assigned,
// `m.flash = m.trustSelected()`: the mark follows the text, and the text that
// comes back is the one that was refused.
func (m *Model) refused(msg string) string {
	m.refuse(msg)
	return msg
}
