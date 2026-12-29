package tui

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"charm.land/bubbles/v2/cursor"
	"charm.land/bubbles/v2/key"
	tea "charm.land/bubbletea/v2"
	huh "charm.land/huh/v2"
	"charm.land/lipgloss/v2"

	rtagrant "github.com/this-is-tobi/rta/builtin/grant"
	"github.com/this-is-tobi/rta/internal/boxlist"
	"github.com/this-is-tobi/rta/internal/recent"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// suggestTimeout bounds every Suggest call made while building one form.
// Suggestions are a convenience; a form that takes a second to appear is not.
const suggestTimeout = 500 * time.Millisecond

// capForm collects capability inputs interactively. Field values bind to
// strings while editing and convert to their declared types on submit. A
// Prefill-capable capability runs as two capForms: identity fields first,
// then the remaining fields seeded with current values (base carries the
// stage-one answers).
type capForm struct {
	form *huh.Form
	// layout draws the form, and knows how many rows it is given (fitForms).
	layout *formLayout
	// widgets is each field's widget, in the order of fields, kept so the
	// position of the cursor can be told in fields (position): huh knows which
	// widget has the focus and nothing of which field it was built from.
	widgets []huh.Field
	// about is what the panel's title says in place of the capability's
	// summary, for a form that answers one thing in particular: the parked call
	// it would allow (answers.go), the record its key was pressed on
	// (aboutRecord). Empty for every other form.
	about formSubject
	// nameByKind is the name each choice of the kind box stands for, on a lock form opened on
	// a call that came with more than one (lockChoices). Nil for every other form.
	nameByKind map[string]string
	// awhile is set on the form of A, which goes out for a while and never for once
	// (lastsAWhile), and gaveWay while a role stands in place of the time it opened on
	// (roleOrTime).
	awhile, gaveWay bool
	// missed is the refused call that a grant form shows (putOver), nil for every other.
	// goesOn is what the form says of the waiting calls it lets on, and goesOnBy the answers
	// it says that of (sayGoesOn).
	missed   *rtagrant.Missed
	goesOn   string
	goesOnBy map[string]any
	cap      plugin.Capability
	fields   []plugin.Field // the fields this stage collects
	base     map[string]any // request values this form does not collect itself
	final    bool           // completing this form runs the capability
	bindings map[string]*string
	bools    map[string]*bool
	slices   map[string]*[]string // multi-select bindings
	// choices is what each picker offers, by field name: huh hands back neither
	// the words it lists nor how many there are.
	choices map[string][]huh.Option[string]
	// inputs is each free-text widget by field name, kept so a handler can
	// reach one after the form is built — the cluster completion sets a
	// fetched suggestion list on exactly one of them (complete.go), which no
	// binding can express: a binding is the field's value, not its widget.
	//
	// Every huh.Input the form builds, not only the completable ones. It held
	// just those until tab's meaning moved out of huh, and then a map missing
	// the masked and path boxes was a map that could not tell "the cursor is
	// in a box with nothing to complete" from "the cursor is in a picker" —
	// so tab died on exactly the fields it had just been fixed for.
	inputs map[string]*huh.Input
	// offers is the suggestion function each free-text field was built with,
	// kept because tab has to ask the same question the widget answers — does
	// anything on offer extend what is typed — and huh exposes neither the list
	// it last computed nor the ghost it is drawing. Recomputing from a second
	// expression of "what this field suggests" would be a copy free to drift;
	// this is the one the field is wired to.
	offers map[string]func() []string
	// offersAt is the same question asked of a box that is not the one on
	// screen, for the fields that hold a list: what would be on offer if the box
	// read this. The arrows walk a list from the box as it read when the walk
	// began (browseOffers), and offers answers for the box as it reads now, which
	// after the first candidate is placed is a box whose last item is that
	// candidate — so the walk would be over the candidates that begin with the
	// one it is standing on. Absent for every other field, whose box is the
	// whole of what a candidate replaces.
	offersAt map[string]func(box string) []string
	// suggested is what a cluster fetch last offered each field, because the
	// widget cannot be asked: tab's fetch-or-accept split (needsFetch) reads
	// it to know whether anything on offer still extends what is typed.
	suggested map[string][]string
	// fetchedFor is the value each field was last fetched for, which is what
	// turns tab's third answer — "nothing left to do, so move on" — from a
	// guess into a fact. Without it a completing field is the one place in
	// the app where tab does not eventually advance: at the end of a
	// coordinate every press refetches, finds nothing deeper, and stays,
	// which is the inconsistency somebody notices as "tab works on some
	// fields and not others".
	fetchedFor map[string]string
	// browsed is the candidate the arrows last placed in each box (browse.go).
	browsed map[string]browsed
	// fetched is what a fetch last brought back per field, behind its own
	// lock: applyCompletion writes it on the event loop, and suggestion
	// functions read it off the loop — the same split syncs exists for, on
	// data no binding holds. It is how a landed fetch reaches a field that
	// has a suggestion function, and the one way that is safe: huh's
	// Input.Suggestions clears the function, and a reload a keystroke had
	// already queued reads that function when it runs, on another goroutine —
	// a data race, and a call of nil when the clearing came first. A fetch
	// that is merged by the function itself, and announced by fetchGen
	// changing, never touches the widget's own fields. It also keeps the
	// keystroke channel's re-evaluation from clobbering a landed fetch off the
	// widget at the next keystroke.
	fetchMu sync.Mutex
	fetched map[string][]string
	// fetchGen is a string in watched: huh re-evaluates a suggestion function
	// when what it watches changes, and a fetch landing changes nothing the
	// operator typed.
	fetchGen string
	fetchN   int
	// offered is the field list this run form was asked to collect, before
	// forwardDisplays showed a forward's coordinate in what it answers — what a
	// rebuild on the environment the picker now names must start from, since
	// that is exactly what changes with the pick (reseedOnPickerMove).
	offered []plugin.Field
	// builtOn is the picker binding's value when the form was built, which
	// is what "the picker moved" is measured against.
	builtOn string
	// kubeCoord is the connection's `kube:` coordinate when this form edits a
	// credential under one — the context and namespace a Secret reference
	// completes against. Empty everywhere else.
	kubeCoord string
	// syncs is the same string bindings behind their locks, for the one thing
	// that reads them off the event loop: computing a suggestion. See bind.
	syncs map[string]*syncString
	// stood is the answer of each list of one answer as it was before the filter that
	// is open on it, by field name (choose).
	stood map[string]string
	// configTarget is non-empty when completing this form writes a
	// plugins.<section> block instead of running a capability — the plugin
	// config editor (internal/render/tui/pluginconfig.go). It reuses capForm
	// because its fields genuinely are plugin.Field values collected from a
	// plugin's own capabilities; only what happens on submit differs, and
	// configOrigin is what the submit path needs to compute the section
	// heading (bare for a built-in, pinned to the artifact otherwise).
	configTarget string
	configOrigin registry.Origin
	// allowTarget/allowDigest mark the credential-allow editor
	// (internal/render/tui/pluginallow.go), which reuses this form for the
	// same reason the two above do: its fields are one Bool per declared
	// plugin.Need, and only the submit differs. The digest is carried
	// alongside the name because a grant binds to the artifact, never to the
	// name — the same rule `rta plugin trust` and `rta plugin install` hold.
	allowTarget string
	allowDigest string
	// profileTarget/profileEditing mark the profile editor, which reuses this
	// form for the same reason the plugin config editor does: a profile's
	// `set:` block is keyed by Field.Config, and configFields already collects
	// exactly those with their declared types, pickers, bounds and help.
	// profileTarget is the name being edited, empty for a new one — so
	// profileEditing is what distinguishes "creating" from "not a profile
	// form", which an empty name alone could not.
	profileTarget  string
	profileEditing bool
	// credentialEditing marks the credential form, which edits the same
	// profile through a different question: not what it points at, but where
	// its password comes from.
	credentialEditing bool
	// connEditing marks the editor for one plugin inside an environment, whose
	// profileTarget is the plugins: key rather than the profile name.
	connEditing bool
	// adHocFrom is the run form this form was opened from, when it is the one
	// that asks for a connection to state for a single call (adhoc.go). It is
	// what completing or leaving the form returns to, and what marks the form:
	// nothing else in this struct says "this writes nothing and goes back".
	adHocFrom *capForm
	// seed is what the form opened showing, kept so submit can tell an answer
	// somebody gave from a value the form displayed. See displayed.
	seed map[string]any
	// derived names the seeded inputs the FORM put there — resolved from the
	// environment, the operator's config, or the field's own declaration —
	// as opposed to the ones a person gave, now or in a previous run. A
	// derived value is a display: dropped at submit when unchanged, so the
	// run re-derives it from the layer it belongs to, where a layer the form
	// cannot know yet (a port-forward's endpoint, opened per call) can win
	// over the default the box showed. runForm marks everything it seeded
	// that the caller did not give; the connection and config editors mark
	// the fields their file does not state.
	derived map[string]bool
	// used is what this operator has supplied before, read once when the form
	// is built rather than per keystroke: huh re-evaluates every field's
	// suggestions on every message, and eight fields would be eight file
	// reads to learn the same thing. A form is short-lived, so a run that
	// happens while one is open shows up in the next one.
	used recent.Values
	// profile is the connection this form's answers are about, "" for the base
	// configuration, and fence the allowlist it states, nil for none: what was
	// used is offered under the profile it was used under, and completion
	// narrows to the fence (withEnvironment).
	profile string
	fence   plugin.Fence
	// show holds the fields that are only asked about under some condition,
	// keyed by field name. Empty for every form that does not branch, which is
	// all of them but one. See hideUnless.
	show map[string]func(*capForm) bool
	// heads is the section title rendered above a named field, keyed by that
	// field's name. See withSection.
	heads map[string]string
	// origins says who filled each box the form opened with a value in, by field
	// name, and notes what a run will use whatever the box shows: a reference, or a
	// forward (runForm).
	origins, notes map[string]string
	// checks is a rule a field is held to beyond what its declaration says, by
	// field name: the form of a profile's name, which only the profile editor
	// knows. See withCheck.
	checks map[string]func(string) error
	// noColor is whether the terminal shows no colour, as the model learned it
	// (fitForm): a yes/no box is drawn with brackets then, since the fill that
	// said which answer was chosen is not there to say it.
	noColor bool
	// fromResult says `e` opened this form from a result that is still held
	// (resultKeys), so cancelling it puts that result back instead of closing to
	// where the flow began (closeForm). On the form and not on the model, so it
	// dies with the form: a flag on the model outlives a form that is submitted
	// or abandoned some other way, and the next form, opened from the dashboard,
	// would go back to a result it never came from. The forms that replace this
	// one as it goes — its second stage, the same boxes on another environment,
	// the run form behind an ad hoc connection — hand it on.
	fromResult bool
	// byName says the form was opened for a capability somebody chose by name,
	// which is what makes the run it sends one to keep (keptruns.go). Handed on
	// as fromResult is.
	byName bool
	// opened is what every box held when the form was built (state), which is what
	// a box showing its default is told from one somebody has typed in: the text
	// of a default is not kept anywhere else once it is in the widget.
	opened map[string]string
	// engaged names the text boxes a key has reached since the form was built, and
	// a paste. A box that holds its default and is not engaged takes the first
	// character typed as its answer (retype).
	engaged map[string]bool
	// edited is set on a form rebuilt from the answers of one that had been
	// changed, so that rebuilding does not forget it (touched).
	edited bool
	// stepEdited is edited for this step's boxes alone. A second stage inherits
	// edited from the first, whose answer is always something typed, so closing
	// it asks; going back to the first loses only this step's boxes, and asks
	// about them alone (stepTouched).
	stepEdited bool
	// firstStage is the first stage a second stage was opened from — what it
	// carried, what it was answered, how it stood — so esc on the second stage
	// goes back to it (backToStageOne) instead of closing the whole form. Nil on
	// every other form. Handed on with the screen (inherit), since a second
	// stage rebuilt on another environment is still the second stage.
	firstStage *firstStage
	// shown is what the form says over its boxes, a line each: all that sending it lets
	// through, for the grant a refused call lacked (allowfrom.go).
	shown []string
	// refusals is what the form says is wrong with a box that the box's own rule
	// does not (refuse), by field name.
	refusals map[string]refusal
	// cleared names the credential boxes of a form built again after a refusal
	// that the call had been sent with: each refuses to be left empty
	// (answerAgain says why).
	cleared map[string]bool
	// secondAnswers is what the second stage of a form that asks in two was
	// answered with, kept on its first stage when a refusal of the key sent it
	// back there, and laid over what the record holds when the first stage is
	// answered again (afterFormUpdate).
	secondAnswers map[string]any
}

// firstStage is what rebuilding a first stage needs: the values it carried and
// did not ask, the answers it was given, and the screen it was on.
type firstStage struct {
	carry, answers map[string]any
	about          formSubject
	touched        bool
}

// formOption tunes a form beyond the fields it collects.
//
// early options say what the form is about rather than what it asks, and are
// applied before any field is built: the fields are built differently for them
// (a box that has an allowlist to offer is a box with suggestions). The rest
// read a binding, and wait until the bindings exist.
type formOption struct {
	apply func(*capForm)
	early bool
}

// withEnvironment tells the form which connection its answers are about: the
// profile as the call will name it, and the allowlist that connection states.
// Completion offers what was used under that profile and nothing the fence
// would refuse (internal/recent, plugin.Fence.Narrow). Both are the
// environment's, resolved when the form was built, and a form rebuilds when its
// picker moves.
func withEnvironment(profile string, fence plugin.Fence) formOption {
	return formOption{early: true, apply: func(cf *capForm) { cf.profile, cf.fence = profile, fence }}
}

// withOrigins says who filled the boxes the form opens with a value in, and what a
// run will use for the ones it only answers then, by field name.
func withOrigins(origins, notes map[string]string) formOption {
	return formOption{early: true, apply: func(cf *capForm) { cf.origins, cf.notes = origins, notes }}
}

// withCheck holds a field to a rule its declaration cannot say: the message is
// under the box as the cursor leaves it. check is called with the value trimmed
// and never empty, since an empty one is the required rule's.
//
// **A rule checked only at the save throws the form away.** The profile
// editor found a bad name or colour after the last box, closed to the pane
// behind it, and said so in a footer line the form was no longer there to be
// corrected from: everything typed was gone. Said at the box, it is the one
// field to fix.
func withCheck(name string, check func(string) error) formOption {
	return formOption{apply: func(cf *capForm) {
		if cf.checks == nil {
			cf.checks = map[string]func(string) error{}
		}
		cf.checks[name] = check
	}}
}

// hideUnless asks about a field only while want holds.
//
// A form that shows a box it will not read is a form that has to explain
// itself — the credential editor used to carry "only used when referencing
// one" and "only used when storing a new one" as help text under two fields
// that were always both there, which is a footnote standing in for a design.
// The question that decides is directly above them, so the honest thing is for
// the follow-up to be the one that question implies.
//
// The predicate takes the form because it reads a *sibling field's live
// binding*, which does not exist until the form is built.
//
// huh hides groups, never single fields (charm.land/huh/v2 Group.WithHideFunc
// is the only hook there is), so this puts the field in a group of its own —
// which is why it is an option rather than something a field could declare:
// grouping changes how the whole form paginates, and that is a decision about
// the form.
func hideUnless(name string, want func(*capForm) bool) formOption {
	return formOption{apply: func(cf *capForm) {
		if cf.show == nil {
			cf.show = map[string]func(*capForm) bool{}
		}
		cf.show[name] = want
	}}
}

// withSection puts a heading above one field, and by doing so puts every
// field after it under that heading.
//
// **A form is a list of questions until something says which of them are the
// same question.** The connection editor asks three unrelated things — which
// plugin, how to reach it, and what this environment changes about it — in one
// flat column of identical-looking boxes, and the operator has to infer the
// boundaries from a `set.` prefix. A heading is one line and it turns the
// column into three short answers.
//
// **The heading is the first row of that field's box**, not a widget of its own
// (formLayout draws it). It was a huh Note between the boxes, and a Note is wrong for
// two reasons that only show once a form scrolls.
//
// A form is scrolled to the box the cursor is in, and a Note above it is not part
// of the box: with the cursor on the first box of a section, which is where a
// person enters it, the heading was the row just scrolled off, and the heading of
// the section the cursor is in was never on screen at all — only the headings of
// the sections still to come. A heading that is a row of the box under it is
// scrolled with it.
//
// And a Note costs what any box in the column costs: the gap huh puts between all
// of them, and the margin its title style carries, so a heading was three rows of
// a screen that has twenty-four. Here it is the one row that is the rule.
//
// A box a condition hides (hideUnless) takes its heading with it, which is right
// for a section that box was the only one of. A section opened by a box that comes
// and goes, with boxes that stay behind it, would lose its name with the box; no
// form is built so, and the heading would have to move to the box after it if one
// were.
//
// Not a group, deliberately: huh renders one group per page, so grouping for
// legibility would have cost an extra keypress between every section — the
// opposite of what this is for.
func withSection(field, title string) formOption {
	return formOption{early: true, apply: func(cf *capForm) {
		if cf.heads == nil {
			cf.heads = map[string]string{}
		}
		cf.heads[field] = title
	}}
}

// sectionRule is what a heading looks like: a named rule.
//
// A box's title is drawn in the same bold primary whatever it says, so a heading
// written as plain words is a field name with no box under it — which is worse
// than no heading at all. Pre-styling it does not work either: a style applied
// over text that already carries ANSI ends at the first reset inside it, the
// lesson profileCovers records. So the distinction is typographic rather than
// chromatic, and it is the one this app already uses for exactly this — the band
// lists draw a section as a rule with a name in it.
func sectionRule(title string) string { return "── " + title + " " + strings.Repeat("─", 4) }

// hidden reports whether a field is currently not being asked about.
func (cf *capForm) hidden(name string) bool {
	want, conditional := cf.show[name]
	return conditional && !want(cf)
}

// groups partitions the built widgets into what huh renders as pages: one for
// everything unconditional, and one of its own for each field that comes and
// goes. Fields keep their declared order, so a form with no conditions is a
// single group exactly as before.
func (cf *capForm) groups(fields []huh.Field, names []string) []*huh.Group {
	if len(cf.show) == 0 {
		return []*huh.Group{huh.NewGroup(fields...)}
	}
	var (
		out []*huh.Group
		run []huh.Field
	)
	flush := func() {
		if len(run) > 0 {
			out = append(out, huh.NewGroup(run...))
			run = nil
		}
	}
	for i, field := range fields {
		var want func(*capForm) bool
		if i < len(names) {
			want = cf.show[names[i]]
		}
		if want == nil {
			run = append(run, field)
			continue
		}
		flush()
		out = append(out, huh.NewGroup(field).WithHideFunc(func() bool { return !want(cf) }))
	}
	flush()
	return out
}

// displayed reports whether raw is still exactly what the *environment* put in
// the box.
//
// Such a box is a display of where the call would go, not an answer somebody
// gave, and the difference decides which server is reached. formSeed fills it
// from the environment the picker at the top of the same form names — and the
// picker can then be changed. A seeded value handed back as a caller value
// beats the profile layer (plugin.Resolve, deliberately: `--profile prod
// --host x` connects to x), so a box nobody touched would pin the call to the
// environment the operator just navigated away from while the picker above it
// named the one they chose. That is the failure profiles exist to prevent,
// rebuilt inside the form that offers them.
//
// Dropping it costs nothing when nothing changed: Resolve re-derives the same
// value from the same layer. An edited box is a real answer and still wins.
//
// Three provenances, three answers. A **derived** value is a display,
// dropped when it still equals what was shown. A **seeded but unmarked**
// value is an answer a person already gave — a previous run's input, a
// prefill record's contents, a file value an editor keeps — and dropping one
// because it happens to match the environment would take a deliberate
// `--host` away on the second run. And an **unmarked, unseeded** box is
// showing the field's own declared default: on a final form that is a
// display too, because the run re-derives the same default when nothing
// outranks it — which is precisely when something should, and the day
// something does (a forward's endpoint, a config key) the displayed default
// handed back as a caller value was what outran it. Text boxes only: a
// picker or a confirm entered through is choosing what it shows, and a
// stage-one form keeps everything, because its values become stage two's
// base rather than being re-derived (see startForm).
func (cf *capForm) displayed(f plugin.Field, current any) bool {
	if cf.derived[f.Name] {
		return cf.asOpened(f, current)
	}
	if _, given := cf.seed[f.Name]; given {
		return false
	}
	if !cf.final || len(f.Options) > 0 || f.Type.Repeatable() {
		return false
	}
	// A toggle nobody seeded and no declaration defaults is showing off, which is
	// the zero of its type and not something anybody chose: handed back it is a
	// caller's `false`, and a form rebuilt on another environment (the picker
	// moved) took it for an answer the person gave — so the environment that
	// sets it on was shown off, and ran off, over its own statement. Turned on
	// it is an answer, and a toggle that was seeded or defaulted is judged as it
	// always was: what it shows is a choice made by entering through it.
	if f.Type == plugin.Bool {
		on, _ := current.(bool)
		return f.Default == nil && !on
	}
	return f.Default != nil && seedString(f.Default) == seedString(current)
}

// asOpened reports whether current is what the form opened the box with.
func (cf *capForm) asOpened(f plugin.Field, current any) bool {
	seeded, ok := cf.seed[f.Name]
	if !ok {
		seeded = f.Default
	}
	// A toggle holds off when nothing says otherwise, so a Bool with no
	// seed and no declared default is showing `false`, and nil against
	// false compared as a change: the editor wrote `no-owner: false` into
	// a profile whose operator never stated it — where it outranks the
	// base `plugins:` section, so the off silently overrode an `on` the
	// operator had written there for this environment. A text box shows
	// nothing for a missing default and answers nothing, so it never
	// reaches this comparison; the toggle is the one widget that always
	// answers.
	if seeded == nil && f.Type == plugin.Bool {
		seeded = false
	}
	if len(f.Options) > 0 && f.Type.Repeatable() {
		// A multi-select hands its choices back in the order of its
		// options, whatever order it was seeded in, so the same set
		// read as a different answer and the config's list came back
		// as the caller's — which then lost the note of where it came
		// from on the one path that refuses it.
		return sameSet(options(f, seeded), current)
	}
	opened, _ := f.CanonicalOption(seedString(shown(seeded)))
	return opened == seedString(current)
}

// origin is who answers the box when nobody types in it, in the words that go
// beside the answer, and "" for a box nothing answers and one a person has.
func (cf *capForm) origin(f plugin.Field) string {
	if note := cf.notes[f.Name]; note != "" {
		return note
	}
	if words := cf.origins[f.Name]; words != "" {
		return words
	}
	// An editor of a file shows the plugin's default for what the file leaves out,
	// and marks it derived.
	if cf.derived[f.Name] && f.Default != nil {
		return originWords(plugin.Source{Layer: plugin.LayerDefault})
	}
	return ""
}

// from is origin while the box is as the form opened it, or empty, which a run
// answers the same way. What somebody typed over it is theirs.
func (cf *capForm) from(f plugin.Field) string {
	if current, answered := cf.answer(f); answered && !cf.asOpened(f, current) {
		return ""
	}
	return cf.origin(f)
}

// options is a seeded list as the box of a closed set holds it, each value as the option
// it names is declared: a file may write one in another case, and it is that option.
func options(f plugin.Field, seeded any) []string {
	list := listOf(shown(seeded))
	for i, e := range list {
		list[i], _ = f.CanonicalOption(e)
	}
	return list
}

// sameSet reports whether two list values hold the same elements, in any
// order and however often: a list to pick from holds each once, and none
// that is empty (multiSelect).
func sameSet(a, b any) bool {
	set := func(v any) []string {
		held := slices.DeleteFunc(listOf(v), func(e string) bool { return e == "" })
		slices.Sort(held)
		return slices.Compact(held)
	}
	return slices.Equal(set(a), set(b))
}

func listOf(v any) []string {
	if t, one := v.(string); one && t != "" {
		return []string{t}
	}
	list, _ := elements(v)
	return list
}

// elements is a list as the texts of what it holds, and whether v is one. A list read
// from a file is a []any, whatever is in it.
func elements(v any) ([]string, bool) {
	switch t := v.(type) {
	case []string:
		return slices.Clone(t), true
	case []any:
		out := make([]string, len(t))
		for i, e := range t {
			out[i] = nested(e)
		}
		return out, true
	}
	return nil, false
}

// written is one value as a person writes it, in a box or in a file, where Go's own way
// of printing it is neither: a list inside another is `[a, b]` and not `[a b]`, a map is
// `{a: 1}` and not `map[a:1]`, and a million is 1000000 and not 1e+06, which a box for a
// whole number refuses.
func written(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case float64:
		if whole := strconv.FormatFloat(t, 'f', -1, 64); len(whole) <= len("-9007199254740991") {
			return whole
		}
	case map[string]any:
		pairs := make([]string, 0, len(t))
		for _, k := range slices.Sorted(maps.Keys(t)) {
			pairs = append(pairs, k+": "+nested(t[k]))
		}
		return "{" + strings.Join(pairs, ", ") + "}"
	}
	if list, ok := elements(v); ok {
		return "[" + strings.Join(list, ", ") + "]"
	}
	return fmt.Sprint(v)
}

// nested is written for a value inside another, where nothing has to be said: it is a
// place in a list, or a key with a value.
func nested(v any) string {
	if v == nil {
		return "null"
	}
	return written(v)
}

// seedString renders a value the way a widget holds it, so "unchanged" is
// compared against what was actually on screen. It is the comparison
// displayed makes, which is why it is normalised rather than rendered: a seed
// of int 5 and a box holding "5" are the same answer, and so are a
// []string{"a","b"} and the "a, b" it was typed as.
//
// It does not clean. A seed is compared through shown, which is what the box
// was given; the other side is the box's own text, already the display
// spelling, and cleaning that a second time would not give it back.
func seedString(v any) string {
	if t, one := v.(string); one {
		return strings.TrimSpace(t)
	}
	return asTyped(v)
}

// asTyped is a value as the text of the box that holds it.
//
// A list by the grammar the box is read by (boxlist), so two lists are one answer only
// when they hold the same elements: joined at ", " alone, a seed of "a, b" and a box
// holding a and b compared the same, and an element holding a comma went back as two.
func asTyped(v any) string {
	if list, ok := elements(v); ok {
		text, _ := boxlist.Join(list, ", ")
		return text
	}
	return written(v)
}

// shown is a seed as its widget displays it. A Prefill value is a record's
// current contents, which is somebody else's text on its way to the screen,
// so it is cleaned — once, here, rather than at each of the places a default
// is turned into a string for a widget. A list is cleaned value by value,
// the way it is joined into its box, and the list a file holds is one like any
// other. What is left is either no text at all or, for a value of a type no box
// has, the text it is written as.
func shown(v any) any {
	switch v.(type) {
	case nil, bool, int, int64, uint64, float64:
		return v
	}
	if list, ok := elements(v); ok {
		for i, s := range list {
			list[i] = textclean.Terminal(s)
		}
		return list
	}
	return textclean.Terminal(written(v))
}

// asSeeded is v, or the seed it was prefilled with when the box still shows
// nothing but that seed's display spelling.
//
// The box holds shown(seed), and an answer is read back from the box — so a
// record holding a bidi isolate, which i18n stacks insert on their own, came
// back as its backslash-u spelling, and saving an edit form nobody touched
// rewrote the note's title into text it never held. A box that still reads
// exactly as it was seeded is the record's value, unchanged, and hands that
// back. Only when cleaning changed the seed: otherwise the box already holds
// it, and the answer keeps the type the field reads it as.
func (cf *capForm) asSeeded(f plugin.Field, v any) any {
	seed, ok := cf.seed[f.Name]
	if !ok {
		return v
	}
	if t, one := seed.(string); one {
		if f.Type == plugin.Text && *cf.bindings[f.Name] == cf.opened[f.Name] {
			// With the space at its ends, which is the last line's end and how far in
			// the first line begins.
			return t
		}
		if disp := textclean.Terminal(t); disp != t && seedString(disp) == seedString(v) {
			return strings.TrimSpace(t)
		}
		return v
	}
	if list, ok := elements(seed); ok {
		// Each element as it is, space at its ends and all: the box holds
		// such an element quoted (boxlist), so the record's value is what
		// an untouched box reads back, where a string box trims.
		disp := listOf(shown(seed))
		same := seedString(disp) == seedString(v)
		if len(f.Options) > 0 {
			// Handed back in the order it is offered (multiSelect).
			same = sameSet(disp, v)
		}
		if same && !slices.Equal(disp, list) {
			return list
		}
	}
	return v
}

// state is what every box holds right now, as text and by field name: what a
// person can have changed by answering the form, bar the environment picker.
//
// The picker is a choice of where the call goes and not an answer typed into the
// form: moving it rebuilds the boxes on the environment it names, the entry that
// states a connection is a detour that comes back with the pick put as it was, and
// a form only looked at on another environment has lost nothing by being closed.
func (cf *capForm) state() map[string]string {
	out := make(map[string]string, len(cf.bindings)+len(cf.bools)+len(cf.slices))
	for name, text := range cf.bindings {
		if name == profileInput && plugin.Profilable(cf.cap) {
			continue
		}
		out[name] = *text
	}
	for name, on := range cf.bools {
		out[name] = strconv.FormatBool(*on)
	}
	for name, picked := range cf.slices {
		out[name] = strings.Join(*picked, "\x00")
	}
	return out
}

// showsDefault reports whether a text box still holds exactly the default the form
// showed it: derived from the environment, the config or the declaration, and
// not touched since.
//
// A value somebody gave, in a previous run `e` reopens or a record being edited,
// is not a default: it is theirs, and editing it is what they came to do. The
// provenance is displayed's own — a derived mark, or no seed at all — so the two
// agree on which boxes are displays. The time A opens on is neither: nobody gave it, so
// typing replaces it, and an empty box does not stand for it.
func (cf *capForm) showsDefault(name string) bool {
	shown := cf.opened[name]
	bound, ok := cf.bindings[name]
	if shown == "" || !ok || *bound != shown || cf.engaged[name] {
		return false
	}
	_, seeded := cf.seed[name]
	return cf.derived[name] || !seeded || cf.awhile && name == ttlInput && shown == awhileTTL
}

// retype is what a box that shows its default does with a message before the
// widget sees it: the first character typed replaces the default.
//
// A default is text in the box, and typing into text adds to it, so a timeout
// showing 5 became 59 when 9 was pressed, and `now` in a time box became
// `nowEurope/Paris`. A browser selects the text on entering a box; this is the
// same expectation met without a selection, which huh's input has no notion of.
// Any other key, a paste included, edits the text as it always did, and so ends
// the replacing: arrows and home and end are somebody positioning the cursor in
// what is there, and once the box has been touched it is a box like any other,
// whatever it reads. Enter and tab move between boxes without editing one, so the
// default is still there to be replaced when the cursor comes back.
//
// The box is emptied through its accessor, which is how huh reloads the widget's
// text: the input has no way to set it directly.
func (cf *capForm) retype(name string, msg tea.Msg) {
	switch k := msg.(type) {
	case tea.KeyPressMsg:
		switch k.String() {
		case "enter", "tab", "shift+tab":
			return
		}
		if k.Text != "" && k.Mod&(tea.ModCtrl|tea.ModAlt) == 0 && cf.showsDefault(name) {
			cf.fill(name, "")
		}
		cf.engaged[name] = true
	case tea.PasteMsg:
		cf.engaged[name] = true
	}
}

// fill puts text in a text box that is on the screen.
func (cf *capForm) fill(name, text string) {
	cf.syncs[name].Set(text)
	cf.inputs[name].Accessor(cf.syncs[name])
}

// pastedLine is a paste into a one-line box without the line endings it ends
// with.
//
// A line copied from a terminal, or put on the clipboard from a file, comes
// with the line's own newline, and the box's text input turns every line ending
// it is given into a space (bubbles' textinput sanitizer). Every box was once
// read trimmed, which took that space away; a secret keeps its edges now
// (boxAnswer), and the same paste was saved as `s3cr3t ` from a form where `rta
// kv set`'s prompt saves `s3cr3t`, and a passphrase pasted into U was refused.
// The prompt reads one line, and a copied line's newline is no second line
// (stdio.ReadSecretLine).
//
// Taken off the paste, before the input turns it into a space, and not off the
// value: once it is a space nothing tells it from a space that is the secret's
// last character, which is kept, typed or pasted. Only line endings go, CR or
// LF as the terminal sends them and both as a file written elsewhere has them,
// and only at the end; one inside the paste is still the space the input makes
// of it. Every one-line box takes the paste this way and not only a masked one:
// any other drops the space around its value anyway, so what it answers is the
// same, and the box no longer shows a space nobody typed.
func pastedLine(msg tea.Msg) tea.Msg {
	if p, ok := msg.(tea.PasteMsg); ok {
		p.Content = strings.TrimRight(p.Content, "\r\n")
		return p
	}
	return msg
}

// touched reports whether the form differs from what it opened with: something typed,
// a choice made or a switch flipped, and not undone. A box typed in and emptied
// again is the box it was, which is why this compares the form with how it
// opened and does not count the keys that were pressed.
//
// A form rebuilt under the person's hands starts from what they typed, so by what
// it opened with it would read as untouched; edited carries the answer from the
// form it replaced (inherit).
func (cf *capForm) touched() bool { return cf.edited || !maps.Equal(cf.state(), cf.opened) }

// stepTouched is touched for this step's boxes alone, which is what going back
// from a second stage forgets: the first stage's answer goes back with it.
func (cf *capForm) stepTouched() bool { return cf.stepEdited || !maps.Equal(cf.state(), cf.opened) }

// inherit takes from the form this one replaces what is about the screen and
// not about the boxes, so a form rebuilt under the person's hands (its second
// stage, the same boxes on another environment, the run form behind an ad hoc
// connection) is still the one they were on: where esc goes back to, and what
// the head says it is about.
func (cf *capForm) inherit(from *capForm) {
	cf.fromResult = from.fromResult
	cf.byName = from.byName
	cf.about, cf.shown, cf.missed = from.about, from.shown, from.missed
	cf.nameByKind, cf.awhile, cf.gaveWay = from.nameByKind, from.awhile, from.gaveWay
	if cf.awhile && from.engaged[ttlInput] {
		// Typed, though it is the time A opens on: a refusal brings the form back with it, and a
		// role beside it is refused as often as it is sent (roleOrTime).
		cf.engaged[ttlInput] = true
	}
	cf.edited = from.touched()
	cf.stepEdited = from.stepTouched()
	cf.firstStage = from.firstStage
}

// hasInputs reports whether opening this capability warrants a form: any
// field the user might want to set (required or optional).
func hasInputs(c plugin.Capability) bool { return len(c.Inputs) > 0 }

// newCapForm builds the huh form for a subset of a capability's inputs.
// defaults (from Prefill) override declared field defaults. A destructive
// capability's final stage is followed by the confirmation screen
// (confirm.go), which shows the dry run and takes the consent — never by a
// field of its own.
//
// base is everything the request already carries that this form will not ask
// about — a previous stage's answers, and the reserved inputs no field can
// hold. It used to be taken here only to give Suggest its context, while
// values() read a field two callers had to remember to set separately; a third
// caller passing base and nothing else silently dropped it, which is exactly
// how the `e` form lost the detail toggle.
func newCapForm(c plugin.Capability, fs []plugin.Field, defaults map[string]any, final bool,
	base map[string]any, opts ...formOption) *capForm {
	cf := &capForm{
		cap:        c,
		fields:     fs,
		final:      final,
		base:       base,
		seed:       defaults,
		bindings:   map[string]*string{},
		bools:      map[string]*bool{},
		slices:     map[string]*[]string{},
		inputs:     map[string]*huh.Input{},
		offers:     map[string]func() []string{},
		offersAt:   map[string]func(string) []string{},
		suggested:  map[string][]string{},
		fetchedFor: map[string]string{},
		browsed:    map[string]browsed{},
		syncs:      map[string]*syncString{},
		stood:      map[string]string{},
		engaged:    map[string]bool{},
		choices:    map[string][]huh.Option[string]{},
		used:       recent.Load(),
	}
	for _, opt := range opts {
		if opt.early {
			opt.apply(cf)
		}
	}
	var (
		fields []huh.Field
		// names[i] is the plugin field fields[i] was built from, which is what
		// groups needs to find the conditional ones again.
		names []string
	)
	for _, f := range fs {
		f := f
		names = append(names, f.Name)
		if v, ok := defaults[f.Name]; ok {
			// A Prefill default is a runtime value — the record's current
			// contents — and replaces the declared one that Validate checked.
			// The widget gets its display spelling; cf.seed keeps the value,
			// which is what an untouched box hands back (asSeeded).
			f.Default = shown(v)
		}
		// A closed set is a list to pick from, not a string to spell. This is
		// the surface where that difference is free: nothing invalid can be
		// submitted, and nobody has to read the help text to learn the words.
		if len(f.Options) > 0 {
			switch f.Type {
			case plugin.StringSlice, plugin.SecretSlice:
				fields = append(fields, undrawn{cf.multiSelect(f)})
			default:
				fields = append(fields, undrawn{cf.selectOne(f)})
			}
			continue
		}
		switch f.Type {
		case plugin.Bool:
			v := false
			if d, ok := f.Default.(bool); ok {
				v = d
			}
			cf.bools[f.Name] = &v
			// Left, where every other box's answer begins: huh centres a toggle's
			// buttons, so the toggles of one form each began at a different column
			// and the eye had to hunt for every one.
			fields = append(fields, huh.NewConfirm().
				Affirmative("yes").Negative("no").
				WithButtonAlignment(lipgloss.Left).
				Value(&v))
		case plugin.Text:
			// No suggestion list: huh's Text has no Suggestions of any kind
			// (charm.land/huh/v2, field_text.go), and a body written in five
			// lines with $EDITOR behind it is not a field anybody completes.
			// Capability.validate refuses Suggest on a Text input, so nothing
			// is being dropped here — see pkg/plugin.
			typed := cf.bind(f.Name, "")
			typed.tabbed = true
			typed.hold(defaultString(f))
			fields = append(fields, textBox{undrawn{huh.NewText().
				// ctrl+e opens an editor on the body, which is how a note gets
				// written in the tool you write in; the bar says so (fieldHints).
				// rta opens it and not the widget (formeditor.go).
				ExternalEditor(false).
				Lines(textRows).
				ShowLineNumbers(false).
				Accessor(typed).
				Validate(cf.validator(f))}, typed})
		case plugin.StringSlice:
			// A []string default (from a declared Field.Default or a
			// Prefill result, e.g. a task's current tags) must render as
			// "a, b" — fmt.Sprint would print "[a b]" and break re-submission.
			typed := cf.bind(f.Name, defaultString(f))
			fields = append(fields, cf.record(f.Name, cf.completing(huh.NewInput().
				Accessor(typed).
				Validate(cf.validator(f)), f, typed, lastItem)))
		case plugin.Path:
			// The filesystem is re-read on every keystroke, which is what
			// makes it a completion rather than a list, and whatever the field
			// declared for itself goes first.
			typed := cf.bind(f.Name, defaultString(f))
			fields = append(fields, cf.record(f.Name, cf.completing(huh.NewInput().
				Accessor(typed).
				Validate(cf.validator(f)), f, typed, walkingDisk)))
		case plugin.Secret, plugin.SecretSlice:
			// Never completed, and that is a rule rather than an omission: a
			// suggestion list renders in plain text beside a box that is
			// masked precisely so the value is not on screen. Capability
			// validate refuses Suggest on a Secret for the same reason.
			//
			// A SecretSlice is masked rather than comma-hinted, which is the
			// arm it shares with Secret and not the one it shares with
			// StringSlice: the box takes the same comma-separated text — the
			// same typedValue splits it — but it must not be on screen while
			// somebody types it, and its shape in words (shapeWord) is the only
			// thing telling them so. That trade is the reason this is
			// masked-and-terse rather than legible-and-visible.
			fields = append(fields, cf.record(f.Name, huh.NewInput().
				EchoMode(huh.EchoModePassword).
				Accessor(cf.bind(f.Name, defaultString(f))).
				Validate(cf.validator(f))))
		default:
			typed := cf.bind(f.Name, defaultString(f))
			fields = append(fields, cf.record(f.Name, cf.completing(huh.NewInput().
				Accessor(typed).
				Validate(cf.validator(f)), f, typed, wholeBox)))
		}
	}
	cf.widgets = fields
	cf.layout = newFormLayout(cf.boxes())
	// After the bindings exist, because a condition reads one of them.
	for _, opt := range opts {
		if !opt.early {
			opt.apply(cf)
		}
	}
	// huh's own help line is off: the footer under the frame speaks for the
	// focused field instead (fieldHints), in the one vocabulary every other
	// screen uses. Its error line is off with it, since the message is drawn under
	// the box it is about (formLayout).
	cf.opened = cf.state()
	cf.form = huh.NewForm(cf.groups(fields, names)...).WithKeyMap(formKeyMap()).
		WithTheme(cf.theme()).WithShowHelp(false).WithShowErrors(false).WithLayout(cf.layout)
	return cf
}

// boxes is what the layout draws of each field, in their order, which is the order
// they are declared in and the command line takes them in.
func (cf *capForm) boxes() []formBox {
	out := make([]formBox, len(cf.fields))
	for i, f := range cf.fields {
		out[i] = formBox{
			widget: bare(cf.widgets[i]), typed: cf.syncs[f.Name], name: fieldTitle(f.Name), head: cf.heads[f.Name],
			required: requiredHere(f), masked: f.Type.Sensitive(), choices: cf.choices[f.Name],
			help:    func() string { return cf.help(f) },
			hint:    func() string { return cf.hint(f) },
			from:    func() string { return cf.from(f) },
			refused: func() string { return cf.refused(i) },
			hidden:  func() bool { return cf.hidden(f.Name) },
		}
	}
	return out
}

// formKeyMap is huh's default with tab moved: it completes, and it is no
// longer also the key that leaves the field.
//
// huh binds AcceptSuggestion to ctrl+e (charm.land/huh/v2, keymap.go). rta has
// been telling people to press tab since the first Path field, so every completion
// this app computes was reachable only by a key nothing mentions. Tab is the
// completion key in every shell and every editor, which is why the
// documentation kept saying so.
//
// **Binding it to Next as well looked like the way to keep both meanings, and
// it silently destroyed the first one.** Input.Update tests Next before
// AcceptSuggestion and returns early when the value does not validate
// (field_input.go), so on a required box that is still empty the textinput
// never saw the key at all: no completion, no move, nothing — which is a
// plugin picker whose own help says "press tab" and does not respond to it.
// Where the value did validate, the two meanings fired on the same press, so
// accepting a path threw the cursor out of the field and there was no way to
// take the next segment.
//
// So huh no longer decides. Tab arrives at completeLocally, which asks the one
// question that separates the meanings — is there anything on offer that
// extends what is typed — and either hands the key to the widget or advances
// the form itself. Enter keeps Next, on every field, as it always did.
func formKeyMap() *huh.KeyMap {
	km := huh.NewDefaultKeyMap()
	km.Input.AcceptSuggestion = key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "complete"))
	km.Input.Next = key.NewBinding(key.WithKeys("enter"), key.WithHelp("enter", "next"))
	return km
}

// record files one widget under the field it was built for and hands it back,
// so a construction stays one expression. Every free-text box goes in,
// completable or not: the map is how tab tells a box from a picker.
func (cf *capForm) record(name string, in *huh.Input) *huh.Input {
	cf.inputs[name] = in
	return in
}

// syncString is a huh.Accessor guarding one field's value with a mutex.
//
// mirror is the plain string the rest of the form reads — cf.values() when the
// form is submitted, and huh's own change detection, both on the event loop
// goroutine that writes it. Only Get crosses a goroutine boundary, and only it
// needs the lock on the read side.
//
// tabbed is a text whose widget holds spaces for its tabs, put what is being pasted into it,
// "" for nothing, and beyond the end of it that the widget has no room for (formtext.go).
type syncString struct {
	mu     sync.Mutex
	value  string
	mirror *string
	tabbed bool
	put    string
	beyond string
}

// putting says what the message the widget is given next puts into the text.
func (s *syncString) putting(text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.put = text
}

func (s *syncString) Get() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.value
}

func (s *syncString) Set(value string) {
	s.mu.Lock()
	if s.tabbed {
		value = retabbed(s.value, value, s.put)
	}
	s.value = value
	s.mu.Unlock()
	*s.mirror = value + s.beyond
}

// defaultString renders a field's default the way its widget shows it.
func defaultString(f plugin.Field) string { return asTyped(f.Default) }

// bind registers one string-valued field and returns the accessor huh writes
// through.
//
// Every such field is reached through a locked accessor rather than a bare
// pointer, because two goroutines touch it: huh writes on the event loop as
// you type, and runs the suggestion function in a bubbletea command. Only the
// Path field used to do this, which was enough while suggestions were computed
// once at build time; now that a suggestion reads the rest of the form, a plain
// `Value(&v)` on any of them is a data race on a string — caught by `go test
// -race`, and quite capable of tearing a header in a real session.
//
// The plain pointer stays as the mirror, because everything else in the form
// reads it on the event loop and only Get crosses a goroutine boundary.
func (cf *capForm) bind(name, initial string) *syncString {
	v := initial
	cf.bindings[name] = &v
	s := &syncString{value: initial, mirror: &v}
	cf.syncs[name] = s
	return s
}

// matchOn says which part of what has been typed a suggestion has to extend.
type matchOn int

const (
	// wholeBox: the field holds one value, so a suggestion is a whole answer.
	wholeBox matchOn = iota
	// lastItem: a comma-separated list, so only the item being typed matters.
	// bubbles matches a suggestion against the *entire* box (textinput.go), so
	// without this `note add --tag` typing "recipe, ita" matches nothing —
	// completion silently stopped working after the first item.
	lastItem
	// walkingDisk: a path, completed directory by directory off the filesystem.
	walkingDisk
)

// completing attaches live completion to a free-text input: tab completes it,
// and nothing is taken away — a suggestion list is not a validator.
//
// Recomputed as the form is filled in rather than once when it is built, which
// is what lets a suggestion depend on a sibling. Field.Suggest is documented to
// receive "what the caller has supplied so far"; the CLI honours that
// (internal/app.candidates rebuilds the request per keystroke) and the TUI froze
// one request at build time, so a capability like `grant allow`, whose `scope`
// completes from whichever `target` was named, offered nothing here while
// completing perfectly from a shell.
//
// huh re-evaluates when the hash of the bound values changes, so the binding is
// every string in the form: typing in any box refreshes what the others offer.
func (cf *capForm) completing(in *huh.Input, f plugin.Field, typed *syncString, how matchOn) *huh.Input {
	// Nothing declared, nothing to walk and nothing remembered: no list, and
	// no per-keystroke work for a field that will never have one.
	//
	// The remembered half is not an optimisation, it is the whole feature.
	// Without it this returned early for every plain String with no Suggest —
	// which is exactly the set internal/recent exists for, a bucket and a
	// database and a schema and a vault path — so the values were recorded on
	// every run and offered on none of them.
	//
	// Nor for a field the connection's fence names: the operator already wrote
	// down what it reaches, which is a list to offer even when nothing else is.
	if how == wholeBox && f.Suggest == nil && len(cf.used.For(cf.profile, cf.cap.ID, f.Name)) == 0 && !cf.fence.Fenced(f) {
		return in
	}
	offerAt := func(box string) []string {
		declared := cf.candidates(f)
		switch how {
		case walkingDisk:
			return pathSuggestions(box, declared)
		case lastItem:
			return boxlist.Extend(box, declared)
		default:
			return declared
		}
	}
	offer := func() []string { return offerAt(typed.Get()) }
	cf.offers[f.Name] = offer
	if how == lastItem {
		cf.offersAt[f.Name] = offerAt
	}
	return in.SuggestionsFunc(offer, cf.watched())
}

// watched is what huh hashes to decide a suggestion is stale: every string the
// form currently holds, and the generation of the last fetch.
//
// Read on the event loop by huh itself, so the pointers rather than the locked
// accessors — the lock is for the suggestion function, which runs elsewhere.
func (cf *capForm) watched() []*string {
	out := make([]*string, 0, len(cf.fields)+1)
	out = append(out, &cf.fetchGen)
	for _, f := range cf.fields {
		if b, ok := cf.bindings[f.Name]; ok {
			out = append(out, b)
		}
	}
	return out
}

// candidates asks a field what it can be completed to, given what the rest of
// the form currently holds, with what this operator has actually used behind
// whatever the field declared for itself — when recent.Behind says it belongs
// there, the rule the command line asks as well, so a list of what exists is
// not padded with a hostname or a note id that was removed last week.
func (cf *capForm) candidates(f plugin.Field) []string {
	ctx, cancel := context.WithTimeout(context.Background(), suggestTimeout)
	defer cancel()
	// SurfaceCompletion, and without any credential the form is holding — see
	// plugin.CompletionRequest. This is the tab key with nobody waiting to
	// answer anything, and a Suggest that would otherwise prompt or take a
	// visible moment must be able to tell the difference.
	req := plugin.CompletionRequest(cf.cap, cf.snapshot())
	// Narrowed to the connection's fence — and for a field with nothing of its
	// own to offer, the fence is the offer. Everything that joins it below is
	// narrowed too: a listing from the service and a shortlist of what was used
	// before are exactly where the connection's other namespaces would come from.
	out := cf.fence.Narrow(f, candidateValues(f, ctx, req))
	// A listing arrives on the deliberate channel and lands in fetched
	// (applyCompletion); this merge is what puts it on the widget, and keeps
	// it there when the keystroke channel re-evaluates. In front of the
	// recents, because it is what the service said exists right now.
	seen := make(map[string]bool, len(out))
	for _, v := range out {
		seen[v] = true
	}
	// Said once: a listing that holds what the fence offers beside it is the
	// same entry, and the box would draw it twice.
	for _, v := range cf.fence.Filter(f, cf.fetchedItems(f.Name)) {
		if !seen[v] {
			out = append(out, v)
			seen[v] = true
		}
	}
	if !recent.Behind(f) {
		return out
	}
	for _, v := range cf.fence.Filter(f, cf.used.For(cf.profile, cf.cap.ID, f.Name)) {
		if !seen[v] {
			out = append(out, v)
		}
	}
	return out
}

// fetchedItems and setFetched are fetched behind its lock — see the field.
func (cf *capForm) fetchedItems(name string) []string {
	cf.fetchMu.Lock()
	defer cf.fetchMu.Unlock()
	return append([]string(nil), cf.fetched[name]...)
}

// setFetched lands a fetch and says so to every suggestion function: the
// generation changes, and what huh watches changes with it. Event loop only,
// like every write to a binding.
func (cf *capForm) setFetched(name string, items []string) {
	cf.fetchMu.Lock()
	if cf.fetched == nil {
		cf.fetched = map[string][]string{}
	}
	cf.fetched[name] = append([]string(nil), items...)
	cf.fetchMu.Unlock()
	cf.fetchN++
	cf.fetchGen = strconv.Itoa(cf.fetchN)
}

// snapshot is what the form holds right now, safe to read off the event loop.
//
// Strings only, plus whatever earlier stages already answered. A Confirm's bool
// and a MultiSelect's slice are bound by plain pointer and would be a race to
// read here; no suggestion in the repo depends on one, and the day one does the
// answer is to give those two an accessor as well rather than to read them
// unlocked.
func (cf *capForm) snapshot() map[string]any {
	out := make(map[string]any, len(cf.base)+len(cf.syncs))
	for k, v := range cf.base {
		out[k] = v
	}
	for _, f := range cf.fields {
		s, bound := cf.syncs[f.Name]
		if !bound || cf.hidden(f.Name) {
			continue
		}
		if v, ok := boxAnswer(f, s.Get()); ok {
			out[f.Name] = v
		}
	}
	return out
}

// candidateValues asks a field what it can be completed to, stripped of the
// descriptions that belong to shell completion — it has a column for them,
// whereas here they would be typed into the field.
func candidateValues(f plugin.Field, ctx context.Context, req plugin.Request) []string {
	raw := f.Candidates(ctx, req)
	if len(raw) == 0 {
		return nil
	}
	// Suggest runs at form time and returns whatever is out there right now —
	// tags from a store, hostnames from a file, keys somebody else wrote. It
	// never passes through Validate, which only sees the declaration, so this
	// is the one place those strings can be looked at.
	//
	// One that would display as something other than what it is is dropped,
	// not cleaned: a suggestion is typed into the box as it is offered, so a
	// cleaned one is a different value — an s3 key holding an override was
	// offered as its backslash-u spelling, and accepting it removed or wrote
	// a key that was never there. internal/recent keeps the same rule for
	// the same reason, and a value like that can still be typed.
	values := make([]string, 0, len(raw))
	for _, entry := range raw {
		if v := plugin.CandidateValue(entry); !textclean.Deceives(v) {
			values = append(values, v)
		}
	}
	return values
}

// selectOne renders a closed set as a picker.
//
// An optional field with no default gets an explicit empty choice, because
// "none of these" has to be expressible and leaving the cursor somewhere is
// not a way to say it. A field that has a default already offers that: the
// default is the "leave it alone" answer, and a "(none)" beside it would only
// raise the question of which one means what. Optional is requiredHere's
// answer, the one the description under the picker states, so a Piped input
// described as required is not also offered as leavable — pkg/plugin refuses
// Options beside Piped, and the picker keeps the rule without leaning on it.
//
// A seed the list does not offer — a config value the host refuses, or one the
// environment does not reach — is offered as itself, marked. Left out, huh
// found no option matching the binding, moved the cursor to the first and wrote
// that back into it, so the form handed the first option back as the caller's
// choice: `sslmode: verify_full` in the config, a typo for verify-full, ran as
// disable, and mysql's `tls` would have run as false, where the CLI refuses the
// file's value by name. Kept, the picker shows what the file says, an untouched
// form hands nothing back, and the run is refused the way the CLI's is.
func (cf *capForm) selectOne(f plugin.Field) huh.Field {
	// huh matches its options exactly, so a seed in another case — a record's
	// own spelling — is shown as the option it names.
	seed, _ := f.CanonicalOption(defaultString(f))
	// Through bind like every other string field, so a picker's answer is
	// visible to a sibling's suggestion — which is the common shape: choose the
	// thing, then complete something about it.
	typed := cf.bind(f.Name, seed)

	opts := make([]huh.Option[string], 0, len(f.Options)+2)
	if !requiredHere(f) && f.Default == nil {
		opts = append(opts, huh.NewOption("(none)", ""))
	}
	offered := cf.fence.Filter(f, f.Options)
	if seed != "" && !slices.Contains(offered, seed) {
		opts = append(opts, huh.NewOption(optionWords(seed)+cf.unlisted(f, seed), seed))
	}
	for _, o := range offered {
		opts = append(opts, huh.NewOption(optionWords(o), o))
	}
	cf.choices[f.Name], cf.stood[f.Name] = opts, seed
	return huh.NewSelect[string]().
		Options(opts...).
		Accessor(typed)
}

// notAnOption marks a seeded value a closed set does not offer.
const notAnOption = " (not an option)"

// unlisted is what marks a value that box f opens with and its list does not offer: no
// option at all, or one the environment does not reach (Fence). It stays the answer, and
// the call is refused over it. The value the list begins with is nobody's choice, and in
// its place it would be sent as the caller's.
func (cf *capForm) unlisted(f plugin.Field, value string) string {
	switch _, named := f.CanonicalOption(value); {
	case !named:
		return notAnOption
	case cf.profile == "":
		return " (outside this environment)"
	}
	return " (outside " + textclean.Terminal(cf.profile) + ")"
}

// optionWords is an option as its row says it, in a list and beside the name of the box:
// clean, and on the one row it has. The option itself is the value.
func optionWords(o string) string { return oneLine(textclean.Terminal(o)) }

// multiSelect renders a closed set that takes several values at once.
//
// A seeded element naming none of the options is offered as itself, marked
// and selected, for selectOne's reason: huh writes back only the options it
// holds, so the element was dropped the first time the field was focused,
// and `kinds: [table, x]` in the config ran as kinds table where the CLI
// refuses it. A list from YAML is []any, which this read as nothing
// selected at all.
//
// The box holds from the start what huh writes when the cursor first comes or goes: each
// value once, in the order the options are offered. Holding the seed as it was written,
// the row read one list until the cursor had been there and another after.
//
// A required one refuses to be left with nothing picked, as every other
// required box does through validatorFor. It had no validator, so enter
// submitted the form without the list, and nothing after the form checks
// presence: the handler ran without an input the CLI and MCP refuse to leave
// out.
func (cf *capForm) multiSelect(f plugin.Field) huh.Field {
	seeded := options(f, f.Default)
	offered := cf.fence.Filter(f, f.Options)
	opts := make([]huh.Option[string], 0, len(seeded)+len(offered))
	var v []string
	for _, e := range seeded {
		if e != "" && !slices.Contains(offered, e) && !slices.Contains(v, e) {
			v = append(v, e)
			opts = append(opts, huh.NewOption(optionWords(e)+cf.unlisted(f, e), e).Selected(true))
		}
	}
	for _, o := range offered {
		on := slices.Contains(seeded, o)
		if on {
			v = append(v, o)
		}
		opts = append(opts, huh.NewOption(optionWords(o), o).Selected(on))
	}
	cf.choices[f.Name], cf.slices[f.Name] = opts, &v
	return huh.NewMultiSelect[string]().
		Options(opts...).
		Value(&v).
		Validate(func(picked []string) error {
			if len(picked) == 0 && requiredHere(f) && !cf.layout.walking {
				return fmt.Errorf("%s is required: pick at least one", fieldTitle(f.Name))
			}
			return nil
		})
}

// fieldTitle is what a field's box is headed with — f.Name for a capability's
// own input, which is also its CLI flag name and MCP schema property, so the
// three already agree without help. It only does anything for the three
// prefixes this package itself adds to keep a synthesized form's internal
// binding keys from colliding with a real plugin's own field names
// (profileform.go's "profile-"/"credential-" constants, and the "set."
// rename configFields() gives a plugin's own key when it rides inside a
// connection editor) — those prefixes exist for cf.bindings/cf.bools, a map
// keyed across every field on the form at once, and were never meant to be
// read. Before this, they were: a box titled "set.host" or "profile-kube" is
// an implementation detail on screen instead of the word an operator typed.
//
// A real plugin field spelled with one of these prefixes on purpose is not a
// case this codebase has (see the audit behind config.Connection.TunnelTLS's
// naming), and stripping a prefix nothing declared is a no-op, so this is
// safe to apply unconditionally rather than only inside profileform.go.
func fieldTitle(name string) string {
	for _, prefix := range []string{profileSetPrefix, "profile-", "credential-", adHocSecretPrefix, "adhoc-"} {
		if rest, ok := strings.CutPrefix(name, prefix); ok {
			return rest
		}
	}
	return name
}

// requiredHere is whether a form must have f before it submits: a Required
// input, and a Piped one, which only the CLI can leave out — it reads a pipe
// then, and a form has none behind it. Asked of the host's rule for this
// surface, the one its guard refuses a run by, so a form never submits what
// the guard then refuses and the two cannot drift.
func requiredHere(f plugin.Field) bool { return f.RequiredOn(plugin.SurfaceTUI) }

// exampleMark leads a placeholder so it reads as the example it is. A muted
// colour says so on a terminal that has one, and with none (NO_COLOR, a copy of
// the screen) the same text would read as an answer already typed: a box that
// shows `select 1` and a box that was typed `select 1` look alike, and enter on
// the first would seem to submit it. The words say what the colour does not.
const exampleMark = "e.g. "

// hint is what an empty box says of itself, on its own row: what fills it, or what
// the call takes when it is left so, or how the capability's own example fills it,
// or else the shape of what it takes.
//
// In brackets, but for an example, which has words of its own to say it is none:
// with no colour nothing else tells it from an answer. And only ever a placeholder:
// it is drawn while the box is empty and never read back, so enter on an untouched
// box answers nothing and a required one still refuses to be empty (validatorFor).
func (cf *capForm) hint(f plugin.Field) string {
	if note := cf.notes[f.Name]; note != "" {
		return "(" + note + ")"
	}
	def, origin := cf.fallback(f), cf.origin(f)
	switch {
	case def != "" && strings.HasPrefix(origin, "from "):
		return "(" + def + " " + origin + ")"
	case def != "":
		return "(default " + def + ")"
	case origin != "":
		return "(" + origin + ")"
	case f.Type.Repeatable() && len(f.Options) > 0:
		return "(none picked)"
	}
	if example := cf.example(f); example != "" {
		return example
	}
	if shape := shapeWord(f); shape != "" {
		return "(" + shape + ")"
	}
	return ""
}

// fallback is the text of what an emptied box is answered with: what the form
// itself put there, or the default the field declares. Never a credential's, nor the part of
// an address that is one.
func (cf *capForm) fallback(f plugin.Field) string {
	if f.Type.Sensitive() {
		return ""
	}
	def := f.Default
	if v, seeded := cf.seed[f.Name]; seeded && cf.derived[f.Name] {
		def = v
	}
	return textclean.Input(seedString(shown(def)))
}

// help is what is said under the box the cursor is in. The shape is left to the
// box's own row while that says it (hint), and is under the box again once
// something is typed over it.
func (cf *capForm) help(f plugin.Field) string {
	bound, text := cf.bindings[f.Name]
	if shape := shapeWord(f); shape != "" && text && *bound == "" && cf.hint(f) == "("+shape+")" {
		return f.Help
	}
	return fieldDescription(f)
}

// example is what an empty box shows of the capability's examples: the
// value the first of them gives the box, which is the one declared first
// because it is the one written to be pasted first. Nothing for a box no
// example speaks of, none is wanted for a picker, which shows its choices, and a
// masked box is shown no value to copy.
//
// Declared text on its way to a terminal, so it is cleaned like any other.
func (cf *capForm) example(f plugin.Field) string {
	if f.Type.Sensitive() {
		return ""
	}
	for _, e := range cf.cap.Examples {
		v, given := e.Inputs[f.Name]
		if !given {
			continue
		}
		if text := asTyped(shown(v)); text != "" {
			return exampleMark + text
		}
	}
	return ""
}

// fieldDescription is what a box is for in words: the field's help and, when the
// box takes something the help does not already tell, what shape.
func fieldDescription(f plugin.Field) string {
	word := shapeWord(f)
	switch {
	case word == "":
		return f.Help
	case f.Help == "":
		return word
	}
	return f.Help + " (" + word + ")"
}

// shapeWord says what a box takes in the words of whoever is filling it in, and
// nothing for the boxes that need no telling.
//
// Not the declared type's name, which is a word for the plugin author: a
// stringSlice is a list written with commas, and a text is more than one line.
// A picker says its choices by being a picker, a bool by its yes and no, and a
// string by being the thing a box holds, so none of the three is told its
// type. A duration, a path and a secret keep theirs, since each narrows what
// the box accepts or what happens to it, and a number says which kind. A SecretSlice cannot
// carry the completion hint a StringSlice gets, since nothing is completed
// into a masked box, so the shape has to be said in words or it is not said at
// all.
func shapeWord(f plugin.Field) string {
	if len(f.Options) > 0 {
		return ""
	}
	switch f.Type {
	case plugin.String, plugin.Bool:
		return ""
	case plugin.StringSlice:
		return "list, comma-separated"
	case plugin.SecretSlice:
		return "secret list, comma-separated"
	case plugin.Text:
		return "multi-line"
	case plugin.Int:
		return "whole number"
	case plugin.Float:
		return "number"
	}
	return string(f.Type)
}

// validator is validatorFor plus the form's own rule for the field, if it has
// one (withCheck). Looked up as the box is validated, not when it is built,
// because the options that set it are applied after the boxes are.
func (cf *capForm) validator(f plugin.Field) func(string) error {
	base := validatorFor(f)
	return func(s string) error {
		if cf.layout.walking {
			return nil
		}
		if cf.cleared[f.Name] && strings.TrimSpace(s) == "" {
			return errors.New(clearedText(f))
		}
		if err := base(s); err != nil {
			return err
		}
		if check := cf.checks[f.Name]; check != nil {
			if s = strings.TrimSpace(s); s != "" {
				return check(s)
			}
		}
		return nil
	}
}

// clearedText is what a credential box says that the form came back without
// (answerAgain).
func clearedText(f plugin.Field) string {
	return fieldTitle(f.Name) + " was cleared when the form came back — give it again"
}

// validatorFor enforces required presence and type shape while typing.
func validatorFor(f plugin.Field) func(string) error {
	return func(s string) error {
		s = strings.TrimSpace(s)
		if s == "" {
			if requiredHere(f) {
				return fmt.Errorf("%s is required", fieldTitle(f.Name))
			}
			return nil
		}
		// The range, checked as the value is typed, by the rule the host
		// refuses a run with — so the form says it before the run does.
		switch f.Type {
		case plugin.Int:
			n, err := strconv.Atoi(s)
			if err != nil {
				return fmt.Errorf("must be an integer")
			}
			if want, ok := f.Range(n); !ok {
				return fmt.Errorf("must be %s", strings.TrimPrefix(want, "of "))
			}
		case plugin.Float:
			x, err := strconv.ParseFloat(s, 64)
			if err != nil {
				return fmt.Errorf("must be a number")
			}
			if want, ok := f.Range(x); !ok {
				return fmt.Errorf("must be %s", strings.TrimPrefix(want, "of "))
			}
		case plugin.Duration:
			// The grammar the host reads (plugin.ParseDuration), so a box says
			// "30" has no unit the moment it is typed and not after a run
			// that was always going to be refused.
			if _, err := plugin.ParseDuration(s); err != nil {
				if _, readAsNumber := strconv.ParseFloat(s, 64); readAsNumber == nil {
					return fmt.Errorf("needs a unit, such as %ss, %sm or %sh", s, s, s)
				}
				return fmt.Errorf("must be a duration with its unit, such as 30s, 5m or 1d")
			}
			if want, ok := f.Range(s); !ok {
				return fmt.Errorf("must be %s", strings.TrimPrefix(want, "of "))
			}
		case plugin.StringSlice, plugin.SecretSlice:
			// What the list is cannot be told from text with a quote left
			// open, so the form says so rather than the run taking a
			// reading of it nobody typed. Worded without the value, which
			// in a SecretSlice is masked.
			if _, err := boxlist.Split(s); err != nil {
				return err
			}
		}
		return nil
	}
}

// formAdvanceLimit bounds advanceFormBySyntheticEnter's field-by-field
// loop — generous for any form this app builds (capForm's longest is pg's
// connection fields plus a handful more), and a defensive cap rather than
// a number any real form is meant to reach.
const formAdvanceLimit = 32

// settleLimit bounds settleForm's own message-cascade loop — one field's
// worth of huh-internal messaging (see settleForm's comment for why that
// is itself more than one message), generous enough for the deepest
// group this app builds.
const settleLimit = 64

// advanceFormBySyntheticEnter drives f forward exactly as a real, repeated
// Enter press would — the only way to advance a huh.Form field by field
// that still runs each field's own validation.
//
// Deliberately not Form.NextField: that sends nextFieldMsg straight to the
// active group, which blurs the current field (which does validate, on
// every field type) and advances the selector unconditionally — nothing
// checks the result. A real Enter reaches the *focused field's own*
// Update first, and every field type's default keymap matches its
// Next/Submit binding on "enter" (charm.land/huh/v2, keymap.go): Input,
// Select, MultiSelect, Confirm, Text, FilePicker and Note all validate on
// that key and only emit NextField if it passed. Sending the same key
// synthetically is what preserves that gate — bypassing it would mean
// "quickly submit" could silently carry forward whatever partial or
// invalid text a field was left holding.
//
// Stops the moment the currently focused field reports an error — the
// same thing a person pressing Enter on it would see — or once the form
// completes or aborts. A two-stage prefill form stops at the boundary
// for a more basic reason than any of that: afterFormUpdate builds the
// second stage's capForm (and its *huh.Form) only once the first
// completes, so there is nothing of the second stage yet for this
// function to have advanced through — the caller drives it again,
// separately, against whatever afterFormUpdate swapped in.
func advanceFormBySyntheticEnter(f *huh.Form) *huh.Form {
	for i := 0; i < formAdvanceLimit && f.State == huh.StateNormal; i++ {
		f = settleForm(f, tea.KeyPressMsg{Code: tea.KeyEnter})
		// The focused field's own error, which is what Enter on it would have
		// shown. One left on a field behind the cursor is looked for before this is
		// called (formLayout.check).
		if f.State == huh.StateNormal && f.GetFocusedField().Error() != nil {
			break
		}
	}
	return f
}

// focusField puts the cursor on the named field, by moving it there a field at a time
// as the person would (formLayout.goTo), and says whether it got there.
//
// For a form rebuilt to say a save or a run was refused, which opens on its
// first field: of a form ninety lines long, the one the refusal is about may be
// out of sight, and every other refused box already keeps the cursor.
func (cf *capForm) focusField(name string) bool {
	at := slices.IndexFunc(cf.fields, func(f plugin.Field) bool { return f.Name == name })
	form, there := cf.layout.goTo(cf.form, at)
	cf.form = form
	return there
}

// refusal is what a call or a save this form sent was refused for, about one of its
// boxes, and what the box held then.
type refusal struct{ why, held string }

// refuse says why the named box is refused under it, for as long as it holds what it
// does (stillRefused). It is not the box's own rule, which is asked again and again:
// nothing here knows whether another answer would be taken, so the one it was said of
// can be sent again and any other is not accused of it.
func (cf *capForm) refuse(name, why string) {
	if cf.refusals == nil {
		cf.refusals = map[string]refusal{}
	}
	cf.refusals[name] = refusal{why: why, held: cf.state()[name]}
}

// stillRefused forgets the refusals of the boxes that have been changed since.
func (cf *capForm) stillRefused() {
	if len(cf.refusals) == 0 {
		return
	}
	now := cf.state()
	maps.DeleteFunc(cf.refusals, func(name string, r refusal) bool { return now[name] != r.held })
}

// refused is what the form says under box i when it does not accept it, by the box's
// own rule before what a call was refused for.
func (cf *capForm) refused(i int) string {
	err := cf.widgets[i].Error()
	if r, ok := cf.refusals[cf.fields[i].Name]; ok && err == nil {
		err = errors.New(r.why)
	}
	return refusedWords(fieldTitle(cf.fields[i].Name), err)
}

// refusedWords is err as the form says it under the box called name, and "" for none.
// The sentence names the box, by the name on its row: a rule about a number is written
// for any number ("must be an integer").
//
// Cleaned as a flash is, since a validator can quote what was typed or pasted.
func refusedWords(name string, err error) string {
	if err == nil {
		return ""
	}
	if why := textclean.Terminal(err.Error()); saysWord(why, name) {
		return why
	}
	return name + ": " + textclean.Terminal(err.Error())
}

// saysWord reports whether text says word, and not only a longer one it is part of.
func saysWord(text, word string) bool {
	part := func(r rune) bool { return r == '-' || r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }
	return slices.Contains(strings.FieldsFunc(text, func(r rune) bool { return !part(r) }), word)
}

// settleForm feeds msg through f and, for as long as doing so produces a
// further Cmd, runs that Cmd and feeds its own resulting Msg through f in
// turn — the settling a real tea.Program gives every message for free (a
// Cmd's effect lands only once its Msg reaches Update) and a single,
// direct call to Form.Update does not.
//
// This is not a hypothetical gap: submitting a huh field on its own Enter
// key does not flip the form's State within that one Update call. It
// returns a Cmd (NextField) whose *message*, once fed back through
// Update, is what actually advances the group's selector; advancing past
// a group's *last* field needs a second such round (nextGroupMsg) before
// the form's own State finally changes. Both are ordinary huh-internal
// messages, unexported and invisible outside this package, so there is no
// way to fast-forward past them except running the same loop a real
// Program does: execute what Update asks for, and feed the result back in
// (BatchMsg fans out to more than one such result at once — walked here
// rather than left to bubbletea's own goroutine-per-command executor,
// whose ordering across *separate* messages is exactly the thing this
// function exists to not depend on).
func settleForm(f *huh.Form, msg tea.Msg) *huh.Form {
	queue := []tea.Msg{msg}
	for i := 0; i < settleLimit && len(queue) > 0; i++ {
		next := queue[0]
		queue = queue[1:]
		if next == nil {
			continue
		}
		model, cmd := f.Update(next)
		if nf, ok := model.(*huh.Form); ok {
			f = nf
		}
		if cmd == nil {
			continue
		}
		resolved, ok := resolveCmd(cmd)
		if !ok {
			continue
		}
		if batch, ok := resolved.(tea.BatchMsg); ok {
			for _, sub := range batch {
				if sub == nil {
					continue
				}
				if m, ok := resolveCmd(sub); ok {
					queue = append(queue, m)
				}
			}
			continue
		}
		queue = append(queue, resolved)
	}
	return f
}

// resolveCmd runs cmd where the caller runs and returns the message it
// answers with — unless cmd is a clock, a command whose only answer is a
// timer firing, which is not run at all: ok is false.
//
// **Every other command is waited for, however long it takes.** This used
// to race each command against a 20ms budget and drop whatever missed it,
// on the reasoning that only a timer is that slow. Nothing in the cascade
// is, but each command ran on a goroutine of its own, and a loaded machine
// can leave a goroutine waiting longer than that for a CPU to run on:
// under four busy loops and -race, a huh Input's suggestion reload missed
// the budget and was dropped. Whatever misses is lost, not late — a
// NextField cost the walk a step, a suggestion reload left tab completing
// from the box as it was a keystroke earlier — and every test that drives
// a form through settleForm then reported the machine rather than the
// form. Run here, nothing can miss anything. A command that really is slow
// — a Suggest, which suggestTimeout bounds — holds the update loop for as
// long as it runs, which a settle that wants its answer was always going
// to wait out; and no goroutine is left running against a form the caller
// has already moved on from.
//
// A clock must not be waited for: a cursor's blink waits half a second and
// then asks for another, so a settle that waited would never finish. It is
// told apart by the code it runs rather than by how long it takes, which is
// what clockCode holds.
func resolveCmd(cmd tea.Cmd) (tea.Msg, bool) {
	if clockCode()[reflect.ValueOf(cmd).Pointer()] {
		return nil, false
	}
	return cmd(), true
}

// clockCode is the code of the commands resolveCmd leaves alone, as the
// address reflect reports for a func value: a text box's cursor blink —
// Focus starts one, perpetual by design, and every keystroke restarts it —
// and bubbletea's Tick, which a Select's loading spinner runs on.
//
// A blink is a fresh closure every time, so the value itself compares to
// nothing; but a closure's address is the code of the function literal that
// built it, and every blink is built by the one literal in cursor's Blink,
// every tick by the one in bubbletea's Tick. One each even where either
// function is inlined: Go 1.27, which this module builds with, gives every
// copy of a literal that inlining makes the one address (1.26 gave each call
// site's copy an address of its own, and this held then only because neither
// function was small enough to inline). Taken by asking the two libraries
// for one of each rather than by naming them, so a release that moves or
// renames either literal still lands here.
// TestAClockIsToldApartByTheCodeItRuns holds it to a blink a real text box
// builds and a tick built in the test, call sites of their own, so a
// toolchain that went back to an address per copy, or a release that builds
// either clock some other way, fails there rather than leaving every settle
// waiting out a clock. Taken on first use and not when the package loads,
// because asking a cursor for a blink starts that blink's own half-second
// timer, and every rta process loads this package whether or not it ever
// opens a form.
var clockCode = sync.OnceValue(func() map[uintptr]bool {
	blinking := cursor.New()
	return map[uintptr]bool{
		reflect.ValueOf(blinking.Blink()).Pointer(): true,
		reflect.ValueOf(tea.Tick(0, nil)).Pointer(): true,
	}
})

// values converts the collected bindings into a typed request value map,
// including anything an earlier stage already collected.
func (cf *capForm) values() map[string]any {
	out := map[string]any{}
	for k, v := range cf.base {
		out[k] = v
	}
	for _, f := range cf.fields {
		// A question nobody was asked has no answer. Nothing depends on this
		// today — the credential editor recomputes what it needs — but a form
		// that hands back a hidden field's default is a form that acts on an
		// answer the operator never gave, which is worth not having.
		if cf.hidden(f.Name) {
			continue
		}
		v, given := cf.answer(f)
		// Checked for every kind of widget, not only the text boxes. The three
		// branches used to return before reaching it, so a Bool the
		// environment had filled in — s3's `tls`, whose own declaration calls
		// plaintext-against-a-configured-HTTPS-endpoint the downgrade it
		// exists to prevent — came back as a caller value and beat the profile
		// layer. Changing the picker from a local MinIO to production then
		// moved the endpoint and left the transport setting behind, which is
		// worse than either half on its own.
		if !given || cf.displayed(f, v) {
			continue
		}
		out[f.Name] = cf.asSeeded(f, v)
	}
	if name, ok := cf.nameByKind[seedString(out["kind"])]; ok {
		out["name"] = name
	}
	return out
}

// standing is values for a form that is built again on them: with an empty answer for
// each box that holds nothing, which values says nothing of. A box somebody emptied and
// one nobody was asked are the same silence to a run, and to a form built again the
// first is an edit, which the value the box opened with must not undo.
func (cf *capForm) standing() map[string]any {
	out := cf.values()
	for _, f := range cf.fields {
		if _, given := cf.answer(f); !given && !cf.hidden(f.Name) {
			out[f.Name] = ""
		}
	}
	return out
}

// answer is what one widget currently holds, in the type its field declared,
// and whether it holds anything at all.
func (cf *capForm) answer(f plugin.Field) (any, bool) {
	if b, ok := cf.bools[f.Name]; ok {
		return *b, true
	}
	if sl, ok := cf.slices[f.Name]; ok {
		return *sl, len(*sl) > 0
	}
	bound, ok := cf.bindings[f.Name]
	if !ok {
		return nil, false
	}
	if v, ok := boxAnswer(f, *bound); ok {
		return v, true
	}
	// An emptied box answers nothing. The declared default used to stand in
	// here, and it stood in as a *caller* value — which beat the environment
	// the picker names, and in the config editor, where absent means
	// cleared, resurrected the very value the operator had just deleted.
	// Resolve lays the default at its own layer, so silence loses nothing:
	// the run gets the same default when nothing outranks it, which is
	// exactly when something should.
	return nil, false
}

// boxAnswer is what a box holding text answers, in the type its field
// declared, and false for one holding nothing but space.
//
// Read without the space around it, except a secret, which is what was typed:
// the command line and an agent's call keep a value exactly, and kv stores the
// bytes it is given. Trimmed here, `  s3cr3t ` set from a form was stored as
// another secret than the same command stored, and a store whose passphrase was
// chosen at the prompt with a space at an end could never be unlocked from the
// TUI. A list of secrets is the list grammar's to read (typedValue), which
// decides about the space at an element's ends as the CLI's list flag does. And a
// text of several lines keeps how far in its first one begins (withoutEmptyEnds).
func boxAnswer(f plugin.Field, text string) (any, bool) {
	raw := strings.TrimSpace(text)
	switch {
	case raw == "":
		return nil, false
	case f.Type == plugin.Secret:
		return text, true
	case f.Type == plugin.Text:
		return withoutEmptyEnds(text), true
	}
	return typedValue(f, raw), true
}

// typedValue converts one box's text to the type its field declared. Shared by
// submit and by the snapshot a suggestion reads, so a Suggest sees a sibling
// exactly as the handler will.
func typedValue(f plugin.Field, raw string) any {
	switch f.Type {
	case plugin.Int:
		v, _ := strconv.Atoi(raw)
		return v
	case plugin.Float:
		v, _ := strconv.ParseFloat(raw, 64)
		return v
	case plugin.StringSlice, plugin.SecretSlice:
		// By the grammar the CLI's list flag reads (boxlist): split at every
		// comma, no text typed here gave an element holding one, or space at
		// an end. Its refusal is the validator's to say; here, which also
		// feeds a suggestion while the box is half typed, the reading stands.
		list, _ := boxlist.Split(raw)
		return list
	default:
		return raw
	}
}
