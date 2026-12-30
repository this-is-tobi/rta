package plugin

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// What the TUI can do with a result, declared by the capability that returns
// it rather than kept in tables the host owns.
//
// Every behaviour a view has beyond "run it and show it" used to live in
// internal/render/tui, in maps keyed by capability ID: which key opens which
// sibling capability from a row, which key flips a filter, which column `c`
// copies, which views re-run on a timer, whose result may be flashed on a
// footer. Those maps named built-ins only, so a third-party pg.table.list got
// none of it — no enter to a detail page, no row action, no copy — while this
// package's own doc promises there are no second-class plugins. The reference
// shape the project names, the Kubernetes API, puts exactly this kind of
// behaviour on the resource: declared, checked at admission, honoured by
// whichever controller reads it. So the maps became the fields below, and
// Validate is the admission.
//
// None of it is a security boundary. An action runs its target through the
// same path a keypress on the catalogue does — the same form, the same
// confirmation screen for a destructive target, no grant because the TUI is
// the person — and a plugin can only name capabilities of its own.

// ActionSource says what an action acts on: nothing, the selected row of the
// table on screen, the selected node of the tree on screen, or the record the
// page on screen is about.
type ActionSource string

const (
	// ActionNone is the zero value: the target needs nobody's identity —
	// "add" from a list.
	ActionNone ActionSource = ""
	// ActionRow seeds the target from the selected row: each input from the
	// column of the same name, or the column Seed maps it to, else the row's
	// first column for the positional identity. A column of names
	// (view.KindName) is read by its value, the name itself, and never by the
	// quoted spelling its cell draws: a row whose name has no value seeds
	// nothing from it, and a bare action on that row is refused.
	ActionRow ActionSource = "row"
	// ActionSelf seeds the target from the record's own page — the pairs a
	// detail view shows — the same way. A pair is read as the page wrote it,
	// so a pair an action reads holds the name itself and not
	// ListedName's drawing of it.
	ActionSelf ActionSource = "self"
	// ActionNode seeds the target's positional identity from the Ref of the
	// selected node of a tree (view.Node.Ref), and nothing else: a node has a
	// name and no columns. A node with no Ref has nothing to open, and does not
	// offer the key.
	ActionNode ActionSource = "node"
)

// picks reports whether an action of source s acts on the one line under the
// cursor, a row of a table or a node of a tree, and so on what that line is about.
func (s ActionSource) picks() bool { return s == ActionRow || s == ActionNode }

// NoColumn is what Seed gives for the input the target takes by its place when
// the row does not hold it: the key opens the target without it.
//
// **Because that input is filled whether or not anything is said of it.** Which
// record a key is for is usually the row's first column, so that is what the
// target's place is given where no column is named. A commit's row is not about
// what `git diff` takes by its place, the file to narrow the diff to: enter on a
// commit handed the hash over as the name of a file.
//
// And for an input of the page on screen that goes along with its keys (Action) where what
// the key opens has no use for it: the log of a branch opens a commit, and the patch of a
// commit is not that of a branch.
//
// A dash, as a cell draws none, and which no column is called. A host that does
// not know the word looks for a column of that name, finds none and leaves the
// input empty, which is what it says.
const NoColumn = "-"

// FromPage is what Seed gives for an input of the target that says which record and
// that the page has and its lines do not: the key hands on what the call on screen had
// for the input of that name, and what a row or a node is called goes to the next one the
// target takes by its place.
//
// **Because a line often names half of its record.** `archive list` is of one file, and
// what enter on an entry opens needs the file and the entry. What a page was read with
// goes along with a key by itself (Action), and never into the first place of the target,
// which is the line's. So each row had to repeat the one path, in a column held for the
// key and for nobody who reads the list.
//
// It is as much of the record as what the line says: a form has it in its title, the line
// of a key that asks names it, and it is what the page was read with, whoever said it,
// and never what the configuration says by the time the key is pressed. A column of the
// input's own name is not read.
//
// A caret, which no column is called.
const FromPage = "^"

// Action is one key a result offers: press it and the target opens, seeded
// from what was on screen. A list's row actions, the actions on a record's
// own page, and the buttons on a dashboard tile are all this.
//
// A capability's empty list may name its own key — `press a to add one` — and
// the dashboard's tile draws that sentence as `select this tile, then press a
// to add one` until the tile is the selection, because a tile's keys answer on
// the selection and the search bar holds every letter before that; the opened
// list, where the key answers at once, keeps the sentence as written. The tile
// finds the key by reading `press <key>` in either case, with the key not run
// into a word after it, so a sentence that says `press a name` for a key `a`
// is read as naming it, and one that already says to select is left alone.
//
// **What the page was read with goes along.** A key that runs its target at once also
// hands it each input somebody gave the page on screen that the target declares under
// the same name and type, unless the row has a column for that input, and never a
// secret, a Local input, one that says which part of a list the page shows (`limit`,
// `since`, `all` and their like, and the one view.Cursor.Input names), nor a switch
// where the target changes something or the switch reads past another input (Widens).
//
// A row of a page read in the namespace `prod` is a record of `prod`, and most rows do
// not say so: without this the key looked for it wherever a call that names no
// namespace looks. So name an input alike on a list and on what its rows open, and
// give the row a column for it where one page holds several. The connection goes by a
// rule of its own, its Local inputs included. Any other Local input the page was given
// is one only a person hands over, so the key opens the target's form with it in its
// box, Bare or not. What the configuration, a profile or a default gave the page is not
// handed on: the target reads its own. An action with no Source is not handed what the
// page takes by its place either, which is the record it is about: the action for that
// record is ActionSelf.
type Action struct {
	// Key is what the person presses: one printable character, or "enter"
	// for a row's or a node's own page. Validate refuses the keys every screen
	// already owns — ReservedActionKeys — because a row action shadows the
	// screen's own binding of the same key.
	Key string
	// Label is the verb the footer shows beside the key: "remove", "why". The
	// title of the form the key opens says it before the record the form is for,
	// `remove: web-1 (namespace shop)`.
	Label string
	// Target is the capability that opens, one of this plugin's own.
	Target string
	Source ActionSource
	// Bare runs the target with what the source seeded and asks for nothing
	// more, where the default is a form for any input still unfilled. It
	// waives only the optional-field form, and a required input the source
	// cannot supply is refused at run time — which is why Validate refuses
	// Bare wherever that could happen. It is the one key that acts without a
	// pause, so it is for the fail-safe direction: a deny, a read.
	//
	// **Onto a Destructive target it runs nothing.** What the press opens is the
	// page every destructive call has, which shows what this one goes out with and,
	// for a capability of rta's own, what it would do: rta does not run a plugin's
	// dry run before somebody has said yes. enter there does it, `e` opens the form
	// with every box, and esc leaves everything as it was. So removing a record is
	// the key and then enter, where a form of boxes nobody came to fill stood in
	// between. The boxes are read by whoever presses `e` and by nobody else, so
	// leave none that has to be answered for the removal to be the safe one: a
	// purge is a box whose default is no.
	//
	// The page has to be enough to say yes to. The form opens before it, Bare or
	// not, where the call goes out with something the page does not show (a dry run
	// is the target's own words, and an input that came along from the list may not
	// be among them), and where a secret it takes is given by nothing, a store's or
	// what signs a call to another machine: a dry run that is refused for the
	// passphrase nobody was asked for is a page about nothing.
	//
	// The source supplies the positional identity, and any required flag
	// Seed names a column (or a page's line) for, when that flag is a
	// String or an Int and not Local (Field.Seedable): a collection lives
	// on one cluster, so a row of clusters' collections is a collection and
	// a cluster, and the cluster is a flag. Such a flag is part of the
	// identity the key acts on, so a row without that column, or with it
	// empty, stops the key there and opens nothing.
	Bare bool
	// Confirm says in one line in the footer what the key is about to do, and does it on
	// enter: `restart web-1 on staging (namespace shop)`. For a key whose target changes
	// something nobody loses anything by, and that ought not happen because a finger
	// slipped: restart, stop, retry, lift a lock.
	//
	// It asks for no more than Bare does, by the same rules: the source supplies what the
	// target requires. The line names the record, every other input the call goes out with
	// that is no secret, and the environment. `e` opens the form for the rest, and any
	// other key does nothing at all. What would have been read off a form is read off the
	// line, so a call with something in it that only a form may show opens the form.
	//
	// Not beside Bare, and not onto a Read, which has nothing to ask about, nor onto a
	// Destructive target, which has a page for the question and shows there what it would
	// do: say Bare for a key that opens that page at once. Not on enter either, which is
	// the yes to the line: pressed twice, it would ask and run.
	Confirm bool
	// Seed maps an input of the target to the column (or the page's key) it
	// is read from, when that is not the column of the same name: lock.add's
	// `name` is the queue's `agent`. An input seeded from a column the row
	// does not carry is left for the form rather than taken from the first
	// column, which is an id and the wrong value — and not from a column of
	// its own name either, since the mapping says that column is not it. A
	// required flag named here is part of the record's identity (see Bare).
	// NoColumn is for an input no column holds, or one of the page's that stays
	// with it, and FromPage for one the page on screen was read with.
	Seed map[string]string
	// Under names an input of the capability on screen, a Path, that the value
	// this key takes from a row or a node is beneath. `fs usage ~/src` lists
	// `docs`, and what the key on it opens is ~/src/docs: without this it was
	// the docs of the folder rta runs in, another folder under the same name.
	//
	// The value is joined to what the call on screen ran with, so the input
	// always has one: Validate wants it Required or with a Default. A value that
	// climbs out of it (`../other`) opens nothing, since nothing beneath a folder
	// is called that. An absolute value is another place, which a listing may
	// well name: it is left as it is and opens the target's form with the path in
	// its box, never the target at once, so whoever wrote the row does not choose
	// where the key goes with nobody reading it.
	Under string
	// Section names the list of a page whose rows this row action reads: the
	// ID (view.Section.ID) of a section holding a table. Empty is the table
	// that is the whole result, or a page's only table. For a key on a node it
	// is the section holding a tree, by the same rules.
	//
	// **Because a page of several lists had no rows anyone could act on.**
	// The TUI walked the one table of a page and no other, since a row is a
	// row of one table and the render's highlight reached every table it
	// drew; a forge's morning page — the pull requests waiting on you, the
	// red runs, the open incidents — was several lists, and enter on a row
	// of any of them could not say which record it meant, a pull request or
	// a run. A section names the list, so each list opens its own detail:
	// the key is unique per section, not per capability.
	//
	// **A key may be bound both on a section and plain**, as a row action,
	// for a list shown bare and inside a detailed page: the section's binding
	// answers that section's rows, and the plain one the table that is the
	// whole result, or a page's only table unless it sits in that section.
	// The most specific binding answers, and no row answers a key twice
	// (checkActions).
	//
	// **An ID and never a title**, because a title is wording, free to change
	// in the next release, and a renamed heading would quietly cut every key
	// on its rows. A page whose rows are acted on sets its sections' IDs.
	//
	// **Not guessed from the columns**, though a table that has the column the key
	// reads looks like the one it is for. A row's first column is what a key takes
	// where none is named, and every table has one: a page of findings has the same
	// columns under each of its headings, and a package's name in one of them only.
	// Which lists a page holds is known when it is run, so what says that a plain
	// key has none is the conformance suite (sdktest.RuleActions).
	Section string
}

// Toggle is a key that flips one Bool input of the capability whose result
// is on screen and runs it again: the filter on the list in front of you.
// Not an action — nothing else opens — and it is what a capability that
// hides part of its own data by default owes the surface, or the action
// that reopens a checked-off note could never find a row to act on.
type Toggle struct {
	Key   string
	Label string
	// Input is the Bool input flipped, one of the capability's own.
	Input string
}

// reservedActionKeys are the keys every TUI screen answers itself, which an
// action or a toggle therefore cannot take: `j` as an action would take
// "down" away from the list it is on. The TUI's own vocabulary is tested to
// be a subset of this set, so a key the shell claims tomorrow is refused to
// plugins the same day. "enter" is listed and is the one exception, allowed
// for the page of a row or a node and nothing else. `c` is deliberately absent:
// it is the copy key by convention, and an action may bind it to a copying
// sibling — unless the capability declares Copy for the same key, which
// Validate refuses. So are `n` and `N`, the steps of a search of a text: a page
// that is a text and binds one has it, and its search is stepped through with
// tab, which is here.
var reservedActionKeys = map[string]string{
	"q": "quit", "esc": "back", "enter": "open", "r": "re-run", "e": "edit inputs", "y": "copy json",
	"b": "browse", ":": "commands", "/": "search", "?": "help", "tab": "next",
	"h": "left", "j": "down", "k": "up", "l": "right", "S": "sort", "C": "columns", "W": "wrap", "M": "more rows",
	"+": "full width", "[": "previous page", "]": "next page", "<": "previous page", ">": "next page",
	"{": "narrower tile", "}": "wider tile", "z": "fold", "Z": "fold all", "|": "full screen",
}

// ReservedActionKeys lists the keys an action may not bind, with what each
// already means on every screen.
func ReservedActionKeys() map[string]string { return maps.Clone(reservedActionKeys) }

// maxLabel bounds an action's or a toggle's verb: it shares a two-line
// footer with every other key the screen answers.
const maxLabel = 24

// checkActions is the admission for what a plugin declares the TUI may do
// with its results. It runs over the whole plugin rather than one capability
// because a target is resolved against the plugin's own list: an action may
// only open a sibling, so no registry is needed to say whether one exists.
//
// Each rule here used to be a test on the host's own tables — consentpane's
// bare rules, the collision check, the copy-key clash — and a table a plugin
// cannot reach is a rule a plugin cannot break or follow. Refused at
// registration, where the author is, the way an unknown field type is.
func (p Plugin) checkActions() error {
	caps := map[string]Capability{}
	for _, c := range p.Capabilities {
		caps[c.ID] = c
	}
	for _, c := range p.Capabilities {
		taken := map[string]bool{}
		// One key, one meaning on any row, and the most specific binding is
		// the one that answers. A key bound on a section answers that section's
		// rows. A row action bound plain answers the table that is the whole
		// result, or a page's only table, unless that table sits in a section
		// binding the same key, where the section's answers and the plain one
		// is not offered. So a key may be bound both ways, because a list is
		// often shown twice: bare, as a tile refreshes it and a script reads
		// it, and inside a detailed page beside other lists, where a plain
		// binding reads no list, since which it read would be a guess. The
		// pair is how one verb keeps working on both.
		//
		// Not a binding of the whole view, an action off any row or a toggle:
		// it answers on every row, a section's included, and the section's
		// binding of its key would answer the same row a second time.
		viewPlain, sectioned := map[string]bool{}, map[string]bool{}
		for _, a := range c.Actions {
			where := fmt.Sprintf("capability %q: action %q", c.ID, a.Key)
			if a.Section != "" {
				if !a.Source.picks() {
					return fmt.Errorf("%s names section %q, and only a row action or a node action reads what a section lists", where, a.Section)
				}
				if !sectionRe.MatchString(a.Section) {
					return fmt.Errorf("%s names section %q; want a section ID: lower-case letters, digits, '_', '.' or '-', at most 40",
						where, a.Section)
				}
			}
			if err := checkActionKey(c.ID, a.Key, a.Section, a.Source.picks(), taken); err != nil {
				return err
			}
			switch {
			case a.Section != "":
				sectioned[a.Key] = true
			case !a.Source.picks():
				viewPlain[a.Key] = true
			}
			if viewPlain[a.Key] && sectioned[a.Key] {
				return fmt.Errorf("capability %q binds %q on a section's rows and on the whole view; "+
					"a key a section binds may also be bound plain only to a row", c.ID, a.Key)
			}
			if a.Label == "" {
				return fmt.Errorf("%s: label is required", where)
			}
			if err := checkLine(where+" label", a.Label, maxLabel); err != nil {
				return err
			}
			// A target is usually a sibling, and a sibling is resolved here,
			// against the plugin's own list. Another plugin's capability is
			// allowed too — the consent queue offers the host's lock.add from
			// the row of the call that made you want it — and is resolved by
			// the host at run time, since only the host knows what else is
			// installed; an action onto something absent simply does not
			// appear. What is never allowed across plugins is bare: what
			// another plugin runs is always read before it runs, so a list
			// cannot dress up a keypress on its own row as "show" and have it
			// run somebody else's capability on values the row chose. The host
			// holds to that where a row answers every input too, which leaves
			// no form to read: it asks in one line, by the capability's own
			// name.
			target, sibling := caps[a.Target]
			switch {
			case sibling:
			case !idRe.MatchString(a.Target):
				return fmt.Errorf("%s targets %q, which is not a capability ID", where, a.Target)
			case strings.HasPrefix(a.Target, p.Name+"."):
				return fmt.Errorf("%s targets %q, which this plugin does not declare", where, a.Target)
			case a.Bare || a.Confirm:
				return fmt.Errorf("%s is %s onto %q, another plugin's capability, whose key always asks first; declare neither",
					where, a.manner(), a.Target)
			}
			switch a.Source {
			case ActionNone, ActionSelf:
			case ActionRow:
				if err := checkRowAction(where, a, target, sibling); err != nil {
					return err
				}
			case ActionNode:
				if err := checkNodeAction(where, a, target, sibling); err != nil {
					return err
				}
			default:
				return fmt.Errorf("%s: source %q is not one of row, node, self or none", where, a.Source)
			}
			if err := checkUnder(where, a, c, target, sibling); err != nil {
				return err
			}
			// One key, one meaning on one screen: the copy convention and a
			// copying sibling on the same view would be advertised once and
			// answered by whichever the surface checks first.
			if a.Key == "c" && c.Copy != "" {
				return fmt.Errorf("%s binds c, which already copies %q from this view", where, c.Copy)
			}
			if err := checkConfirm(where, a, target, sibling); err != nil {
				return err
			}
			if a.Bare || a.Confirm {
				// bare waives only the optional-field form; a required input
				// it never asks for turns the one-key action into a validation
				// error. Positional identity comes from the row or the page,
				// and so does a required flag Seed names a column for — the
				// TUI reads that column as part of the identity and refuses
				// the key on a row that lacks it — so only an unseeded flag,
				// or any input from nothing, can strand it.
				place, _ := a.place(target)
				for _, f := range target.Inputs {
					// A row may have a column for each place, and a node has one name.
					filled := f.Positional && (a.Source != ActionNode || f.Name == place.Name) || seedsFlag(a, f) || a.Seed[f.Name] == FromPage
					if f.RequiredOn(SurfaceTUI) && (a.Source == ActionNone || !filled) {
						return fmt.Errorf("%s is %s and %q requires %q, which such a key never asks for",
							where, a.manner(), a.Target, f.Name)
					}
				}
			}
			for _, input := range slices.Sorted(maps.Keys(a.Seed)) {
				column := a.Seed[input]
				if a.Source == ActionNone {
					return fmt.Errorf("%s seeds %q from a source it does not have; a seed reads the row or the page",
						where, input)
				}
				if _, declared := inputOf(target, input); sibling && !declared {
					return fmt.Errorf("%s seeds %q, but %q does not declare input %q", where, input, a.Target, input)
				}
				if column == "" {
					return fmt.Errorf("%s seeds %q from an empty column name", where, input)
				}
				switch column {
				case NoColumn:
					if err := checkNoColumn(where, a, c, target, sibling, input); err != nil {
						return err
					}
				case FromPage:
					if err := checkFromPage(where, a, c, target, sibling, input); err != nil {
						return err
					}
				}
			}
		}
		for _, tg := range c.Toggles {
			where := fmt.Sprintf("capability %q: toggle %q", c.ID, tg.Key)
			if err := checkActionKey(c.ID, tg.Key, "", false, taken); err != nil {
				return err
			}
			if sectioned[tg.Key] {
				return fmt.Errorf("capability %q binds %q on a section's rows and to a toggle", c.ID, tg.Key)
			}
			if tg.Label == "" {
				return fmt.Errorf("%s: label is required", where)
			}
			if err := checkLine(where+" label", tg.Label, maxLabel); err != nil {
				return err
			}
			// "detail" is the host's own input on a Detailed capability —
			// never declared, always a Bool — and a page that opens detailed
			// is one a toggle may fold, which is what `D` does on kv.list.
			if tg.Input == "detail" && c.Detailed {
				continue
			}
			f, ok := inputOf(c, tg.Input)
			if !ok {
				return fmt.Errorf("%s flips %q, but %q does not declare input %q", where, tg.Input, c.ID, tg.Input)
			}
			if f.Type != Bool {
				return fmt.Errorf("%s flips %q, which is %s; a toggle flips a Bool", where, tg.Input, f.Type)
			}
		}
		if c.Live && c.Safety != Read {
			return fmt.Errorf("capability %q: Live on a %s capability; a view re-run on a timer must be Read", c.ID, c.Safety)
		}
		if err := checkKeep(c); err != nil {
			return err
		}
		if c.Flash && c.Safety == Read {
			return fmt.Errorf("capability %q: Flash on a Read capability, whose result is always a page", c.ID)
		}
		if c.Copy != "" {
			if err := checkLine(fmt.Sprintf("capability %q: copy", c.ID), c.Copy, maxLabel); err != nil {
				return err
			}
		}
	}
	return nil
}

// manner is how a runs its target without the form, in the words of a refusal.
func (a Action) manner() string {
	if a.Confirm {
		return "a key that confirms"
	}
	return "bare"
}

// checkConfirm refuses a question about nothing: beside Bare, which says not to ask, and
// onto a target that only reads. One asked twice: a destructive target has a page that
// asks, and a line before it would be a yes to less than the page says. And one on enter,
// which is the key that says yes to it: a press that slips into two, or a key held down,
// would ask and then answer, the slipped finger the line is there to stop.
func checkConfirm(where string, a Action, target Capability, sibling bool) error {
	switch {
	case !a.Confirm:
	case a.Bare:
		return fmt.Errorf("%s is Bare, which runs at once, and Confirm, which asks first; say one", where)
	case sibling && target.Safety == Read:
		return fmt.Errorf("%s asks before %q, which only reads; say Bare for one that runs at once", where, a.Target)
	case sibling && target.Safety == Destructive:
		return fmt.Errorf("%s asks before destructive %q, which has a page that asks; say Bare for a key that opens it at once",
			where, a.Target)
	case a.Key == "enter":
		return fmt.Errorf("%s asks first on enter, and enter is the key that says yes to the line, so a double press "+
			"would ask and run; bind it to another key", where)
	}
	return nil
}

// checkRowAction refuses a key on a row whose target has nothing for the row to say: no
// input given by its place, and none that Seed names a column for. Such a key was offered
// on every row and did nothing on any, with no word of why.
//
// An optional flag is filled from its column beside the input that says which record the
// key is for. It is that input where the target has no other: `git log` can be called with
// no `range`, and enter on a branch is about nothing else. The key then needs the column as
// it needs a place, since a call made without it is one about another record.
func checkRowAction(where string, a Action, target Capability, sibling bool) error {
	if !sibling {
		return nil
	}
	if _, ok := a.place(target); ok {
		return nil
	}
	if slices.ContainsFunc(target.Inputs, func(f Field) bool { return seedsFlag(a, f) }) {
		return nil
	}
	return fmt.Errorf("%s acts on a row, and %q takes nothing a row can fill: a positional input, or one Seed names a column for",
		where, a.Target)
}

// checkNoColumn admits a key that leaves the target's place unfilled: one on a row,
// the only source that fills it unasked, for that input alone, onto a target that can
// be called without it, and not one that runs at once, which stops on a row that does
// not say what it is for.
//
// And a key that leaves behind an optional input the page c hands along, whichever way it
// runs: the row says what it is for by another.
func checkNoColumn(where string, a Action, c, target Capability, sibling bool, input string) error {
	refuse := func(why string) error { return fmt.Errorf("%s seeds %q from no column, and %s", where, input, why) }
	first, _ := a.place(target)
	page, onPage := inputOf(c, input)
	taken, _ := inputOf(target, input)
	switch {
	case a.Source != ActionRow:
		return refuse("only a row fills an input nobody named a column for")
	case sibling && first.Name != input && onPage && page.Type == taken.Type && !taken.Required:
		return nil
	case a.Bare || a.Confirm:
		return refuse("is " + a.manner() + ", which needs the row to say what it is for")
	case !sibling:
		return nil
	}
	switch {
	case first.Name != input:
		return refuse(fmt.Sprintf("a row fills no input of %q unasked but the first it takes by its place, and the page hands on none "+
			"but an optional one that both declare alike", a.Target))
	case first.Required:
		return refuse(fmt.Sprintf("%q cannot be called without it", a.Target))
	}
	return nil
}

// checkFromPage admits a key that takes part of its record from the page: one on a line
// of it, since the page's own key has the page's record already, for an input that both
// capabilities take alike and that every call of c has a value for.
//
// One that names a record, so not a switch, a list or a secret, and not what a person alone
// gives: a Local input has the key open its form or, where it is part of the connection,
// goes along with its credential or not at all. Nor onto another plugin's capability, whose
// inputs are known to the host alone.
func checkFromPage(where string, a Action, c, target Capability, sibling bool, input string) error {
	refuse := func(why string) error { return fmt.Errorf("%s seeds %q from the page, and %s", where, input, why) }
	if !a.Source.picks() {
		return refuse("only a key on a row or a node has a page beside what it is on")
	}
	if !sibling {
		return refuse(fmt.Sprintf("opens %q, another plugin's capability, whose inputs are not known here", a.Target))
	}
	page, ok := inputOf(c, input)
	taken, _ := inputOf(target, input)
	switch {
	case !ok:
		return refuse(fmt.Sprintf("%q does not declare it", c.ID))
	case page.Local || taken.Local:
		return refuse("it is Local, which only a person gives")
	case page.Type != taken.Type:
		return refuse(fmt.Sprintf("it is of type %s there and %s here", page.Type, taken.Type))
	case page.Type != String && page.Type != Path && page.Type != Int:
		return refuse(fmt.Sprintf("a %s names no record", page.Type))
	case !page.RequiredOn(SurfaceTUI) && (page.Default == nil || page.Default == ""):
		return refuse("it is neither required nor given a default, so a call may have no value to hand on")
	}
	return nil
}

// checkNodeAction admits what is asked of a key on a node beyond what a key on a
// row is: a node has one name and no columns, so the target has to take a name by
// its place, and nothing else of it can be read off the line.
func checkNodeAction(where string, a Action, target Capability, sibling bool) error {
	for _, input := range slices.Sorted(maps.Keys(a.Seed)) {
		if a.Seed[input] != FromPage {
			return fmt.Errorf("%s seeds %q; a node has its Ref and no columns", where, input)
		}
	}
	if _, ok := a.place(target); sibling && !ok {
		return fmt.Errorf("%s acts on a node, and %q takes no positional input to hold what it is called", where, a.Target)
	}
	return nil
}

// checkUnder admits the input an action's value is beneath: one every call of c has
// a value for, and a path on both sides, since a path beneath a word is not one.
//
// Not onto another plugin's capability. What that takes is known to the host alone,
// and a name joined to a folder for an input that is no path would open something
// nobody listed.
func checkUnder(where string, a Action, c, target Capability, sibling bool) error {
	if a.Under == "" {
		return nil
	}
	if !a.Source.picks() {
		return fmt.Errorf("%s is under %q, and only a key on a row or a node takes a value to put there", where, a.Under)
	}
	root, ok := inputOf(c, a.Under)
	if !ok {
		return fmt.Errorf("%s is under %q, but %q does not declare input %q", where, a.Under, c.ID, a.Under)
	}
	if root.Type != Path {
		return fmt.Errorf("%s is under %q, and %q is a %s; a value is beneath a path", where, a.Under, a.Under, root.Type)
	}
	if standard, _ := root.Default.(string); !root.Required && standard == "" {
		return fmt.Errorf("%s is under %q, which is neither required nor given a default, so a call may have no value to put it beneath",
			where, a.Under)
	}
	if !sibling {
		return fmt.Errorf("%s is under %q and opens %q, another plugin's capability, whose inputs are not known here",
			where, a.Under, a.Target)
	}
	seeded, ok := a.place(target)
	if !ok {
		return fmt.Errorf("%s is under %q, and %q takes no positional input to hold the path", where, a.Under, a.Target)
	}
	if seeded.Type != Path {
		return fmt.Errorf("%s is under %q, and %q takes %q as a %s, not a path", where, a.Under, a.Target, seeded.Name, seeded.Type)
	}
	return nil
}

// checkActionKey admits one key: a single printable character nobody's
// screen owns, or enter for a line's own page, and not one this capability
// has already bound in the same section — taken is keyed by both, so enter
// may open a different detail from each list of a page.
func checkActionKey(capID, key, section string, detailPage bool, taken map[string]bool) error {
	where := fmt.Sprintf("capability %q", capID)
	if key == "enter" {
		if !detailPage {
			return fmt.Errorf("%s: enter opens a row's own page, or a node's, and nothing else; an action bound to it reads the row or the node", where)
		}
	} else {
		r, size := utf8.DecodeRuneInString(key)
		if size == 0 || size != len(key) || !unicode.IsGraphic(r) || unicode.IsSpace(r) {
			return fmt.Errorf("%s: key %q; want one printable character, or enter for the page of a row or a node", where, key)
		}
		if why, reserved := reservedActionKeys[key]; reserved {
			return fmt.Errorf("%s binds %q, which every screen already uses for %s", where, key, why)
		}
	}
	slot := section + "\x00" + key
	if taken[slot] {
		if section != "" {
			return fmt.Errorf("%s binds %q twice in section %q", where, key, section)
		}
		return fmt.Errorf("%s binds %q twice", where, key)
	}
	taken[slot] = true
	return nil
}

// Seedable reports whether an action may fill f from a cell of a row or a
// line of a page: a String or an Int, which one cell spells whole. A list or
// a switch has no single cell that says it. A Local input is never read from
// one, because what a row or a page shows is what the server on the other
// end chose, and a Local input is where a call goes or what unlocks it — a
// box the person fills, not one a server's answer fills for them.
func (f Field) Seedable() bool {
	return !f.Local && (f.Type == String || f.Type == Int)
}

// seedsFlag reports whether a reads the non-positional input f from a column
// Seed names for it, which makes f part of the identity the action needs
// rather than a box left for a form.
func seedsFlag(a Action, f Field) bool {
	column := a.Seed[f.Name]
	return column != "" && column != FromPage && column != NoColumn && f.Seedable()
}

// place is the input of target that a fills with what a row or a node is called: the
// first that is given by its place and that the page does not give.
func (a Action) place(target Capability) (Field, bool) {
	for _, f := range target.Inputs {
		if f.Positional && a.Seed[f.Name] != FromPage {
			return f, true
		}
	}
	return Field{}, false
}

func inputOf(c Capability, name string) (Field, bool) {
	for _, f := range c.Inputs {
		if f.Name == name {
			return f, true
		}
	}
	return Field{}, false
}

// checkKeep holds Keep to an answer a dashboard would show again: one of a Read, which
// reveals nothing (validate), slow enough to be left unrun at a launch.
func checkKeep(c Capability) error {
	switch {
	case !c.Keep:
		return nil
	case c.Safety != Read:
		return fmt.Errorf("capability %q: Keep on a %s capability; only a view is shown again", c.ID, c.Safety)
	case c.Refresh < SlowPace:
		return fmt.Errorf("capability %q: Keep with a Refresh of %s; it is for one of %s or more, which a dashboard does not run as it opens",
			c.ID, c.Refresh, SlowPace)
	}
	for _, f := range c.Inputs {
		if f.Checkout != "" {
			return fmt.Errorf("capability %q: Keep beside the input %q, which the checkout fills; a dashboard opened in another folder would show the answer about this one",
				c.ID, f.Name)
		}
	}
	return nil
}
