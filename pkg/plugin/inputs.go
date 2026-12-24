package plugin

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/pkg/view"
)

// What a declaration says an input accepts, held to by the host on every
// surface, before any handler runs.
//
// Two declared constraints, and each was kept by some surfaces and not
// others. Options "enumerates every value this input accepts": the TUI offered
// a picker and MCP an enum, but the CLI and the operator's config passed
// whatever was written, so each handler decided alone what an unlisted value
// meant — net.dns refused one by name while `gen token --encoding b64` printed
// hex and `net listen --proto tpc` said nothing was listening. Min and Max were
// held to everywhere, by clamping: which kept a handler from ever seeing
// `--timeout 0`, the value that once took `mcp serve` down, and answered
// questions nobody asked — `net listen --port 70000` reported on port 65535,
// and `sys ps --limit 0` printed one row.
//
// Both are refusals now, naming what was declared. A value that names an
// option in another case has already been rewritten to the declared spelling
// by Resolve, so what reaches this is a value naming none of them; and a
// number from the operator's config or a profile has already been held inside
// this capability's range by Resolve, because one key there serves several
// capabilities that bound it differently (clampInt has the cases). What is
// refused for its range is what the caller sent on this call.
//
// And a third thing, which neither constraint covered: a value the input's
// accessor cannot read as its type. Every accessor is a type assertion, so
// such a value is not refused and not ignored — it is read as the zero.
// Request.Int reads a string, a boolean or an integer past what int holds as
// 0, so a check that let those through — "there is nothing here to hold them
// to" — handed the handler the one value the bounds exist to keep from it:
// `net ping` over MCP with a timeout of 2^63 passed the schema (int64 of it
// saturates on arm64, so the integer check held), was left alone as a number
// that does not fit, and reached time.NewTicker(0), and `rta mcp serve`
// exited on one call. Request.String reads a boolean as "", which is how
// mysql's `tls: true` in the config — a String offering false, preferred,
// true and skip-verify — reached go-sql-driver as no TLS at all; and
// Request.Bool reads `tls: "true"` or `tls: yes` as false, which ran a redis
// connection, AUTH password and all, in plaintext. Every shape is refused
// now, on every type.

// CheckInputs reports the first input whose value is outside what its field
// declares — of a shape its accessor cannot read, not one of its Options, or
// outside its Min and Max — or nil. An input nobody supplied is not its
// question, nor one present as nil, which says the same thing: whether the
// call may go without it is CheckRequired's, and for an input the call may go
// without, the handler is where a field with no Default decides what nothing
// means. Kept apart because this one is also asked of a single value, before
// the rest of the call is known (internal/toolcall).
func CheckInputs(c Capability, req Request) *view.Error {
	values, s := req.Values(), req.Surface()
	for _, f := range c.Inputs {
		v, present := values[f.Name]
		if !present || v == nil {
			continue
		}
		verr, how := checkShape(c, f, v, s)
		if verr == nil {
			verr = checkOptions(c, f, v, s)
		}
		if verr == nil {
			verr = checkBoundsOf(c, f, v, s)
		}
		if _, stated := req.origins[f.Name]; verr == nil && stated {
			verr, how = checkKeyText(c, f, v, s)
		}
		if verr != nil {
			return fromSource(verr.WithInput(f.Name), how, c, f, req)
		}
	}
	return nil
}

// checkKeyText refuses a PEM private key that the operator's config or a
// profile gives an input that is no credential, before any handler reads it.
//
// **A key read as a setting is a key repeated in an error.** A `secrets:`
// reference delivers text, and mapped onto a file setting — a `key-file`, pg's
// `sslkey` — the key's whole text was read as the file's path, and the open
// that failed on it put that text into its refusal. A refusal reaches the
// person who made the call, the agent when an agent made it, and the agent log,
// which keeps a failure's message. Refused here, for every plugin and on every
// surface, before a handler can repeat it, and named by its shape and never by
// its text.
//
// Only a value the operator's config or a profile states. A person who types a
// key at their own terminal reads it back on their own screen, an agent that
// sends one already holds it, and an input that carries a payload — the text a
// call stores — is a caller's to fill. And only an input that is no credential:
// a Secret input is where a key belongs, and its value is never shown.
func checkKeyText(c Capability, f Field, v any, s Surface) (*view.Error, string) {
	text, ok := v.(string)
	if !ok || f.Type.Sensitive() || !pemPrivateKey.MatchString(text) {
		return nil, ""
	}
	return view.Errorf("core.input.privatekey", "%s takes no credential for %s, and was given a PEM private key",
		s.CapabilityName(c.ID), refusedInput(s, f)), "name the file that holds the key there instead"
}

// pemPrivateKey is the line a PEM private key opens with, of every kind —
// PRIVATE KEY, RSA, EC, ENCRYPTED, OPENSSH — matched on that line alone, so a
// key whose line breaks did not survive the way to the setting is still one.
var pemPrivateKey = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----`)

// fromSource readdresses a refusal of a value the caller did not send.
// Worded for the caller, it read as a flag somebody typed — `encoding: b64`
// in the config answered a bare `rta gen token` with "gen.token takes one of
// hex, base64, base64url, base32 for encoding, not "b64"" — and its hint
// sent them to `rta explain` for a set the message had already named, while
// the file holding the value went unmentioned. Over MCP it told an agent
// about a value only the operator can change.
//
// So it says which layer set the value, and the hint says who can change it
// and how the caller can step round it for one call: a value given on the
// call beats both layers. Only a Request built by ResolveRequest knows; one
// built from a bare map is refused in the caller's words as before.
//
// Except for a Local input over MCP, which is nearly every connection
// setting: the bridge strips an argument naming one unread, so "an argument
// naming port overrides it for this call" sent an agent to retry with an
// input its schema hides, into the identical refusal. Only the operator can
// change that one, and the hint says so and no more.
//
// how is what to write there instead, for a value whose shape is the
// problem — "write it there as a bare number, without quotes" — and "" for
// one whose content is, where "change it there" is the whole instruction.
// The caller's hint said it and this replaced it, so the one sentence the
// operator needed was dropped from the case it was written for.
func fromSource(verr *view.Error, how string, c Capability, f Field, req Request) *view.Error {
	o, ok := req.origins[f.Name]
	if !ok {
		return verr
	}
	where := "the profile " + strconv.Quote(o.profile)
	change := "`rta profile show " + o.profile + "` shows the block it is set in"
	if o.profile == "" {
		where, change = "the profile in use", "`rta profile list` names it"
	}
	if o.key != "" {
		section := o.section
		if section == "" {
			section = Namespace(c.ID)
		}
		where = "the config's plugins." + section + "." + o.key
		change = "`rta explain " + c.ID + "` names the file"
	}
	if o.checkout {
		where = "a remote of the git checkout rta works in"
		change = "`git remote -v` lists them"
	}
	out := *verr
	out.Message += ", which " + where + " sets"
	s := req.Surface()
	if s == SurfaceMCP {
		out.Hint = "the operator can change it (" + where + "); " + s.InputName(f.Name) +
			" overrides it for this call"
		if f.Local {
			out.Hint = "only the operator can change it (" + where + ")"
		}
		return &out
	}
	if how == "" {
		how = "change it there"
	}
	give := "give " + s.FieldName(f) + " on the call"
	if s == SurfaceTUI {
		give = "fill in " + s.InputName(f.Name)
	}
	out.Hint = how + " — " + change + " — or " + give + " to override it for one run"
	return &out
}

// refusedInput names f in a refusal of a value given for it, the way the
// caller on s gives it (FieldName): --grant or <kind> at a terminal, the
// "grant" argument to an agent, the grant box in a form. Except a Local input
// over MCP, which the tool's schema hides and the bridge strips unread: named
// as an argument, it sent an agent looking for one its schema does not have,
// and it is named bare there, as MissingInput names it.
//
// The capability beside it is Surface.CapabilityName's. The shape and option
// refusals named both by their declaration, kube.serviceaccount.provision
// and grant, on every surface, with the request's surface in hand: a
// terminal was told about an ID it never typed and a flag without its dashes.
func refusedInput(s Surface, f Field) string {
	if s == SurfaceMCP && f.Local {
		return f.Name
	}
	return s.FieldName(f)
}

// declared says where the caller on s reads what c declares about an input —
// its options, its bounds — for a refusal that holds a value to them.
//
// `rta explain` at a terminal, which prints them beside the input. Over MCP
// the tool's own input schema, which already carries every option as an enum
// and every bound as a minimum or a maximum: an agent can run no command,
// and was handed the answer with the tool. The TUI reads the CLI's pointer,
// since it has no page of its own for a declaration and the person using it
// is at a terminal.
func declared(s Surface, c Capability, what string) string {
	if s == SurfaceMCP {
		return "the tool's input schema " + what
	}
	return "`rta explain " + c.ID + "` " + what + " beside the input"
}

// checkShape refuses a value the field's accessor cannot read as its type,
// which it would hand the handler as the zero. Refused, never coerced, for
// StatedTypeProblem's reason: reading "yes" as true is a guess about a value
// that may decide whether a connection is encrypted, and the operator is the
// one who knows what they meant.
//
// Named by the value's shape, never by the value: this runs over the
// operator's config and profiles, and a file is one mistyped block away from
// a credential. how is fromSource's, what to write in the file instead.
func checkShape(c Capability, f Field, v any, s Surface) (verr *view.Error, how string) {
	var want, give string
	switch f.Type {
	case Int, Float:
		return checkNumber(c, f, v, s)
	case Duration:
		return checkDuration(c, f, v, s)
	case String, Text, Path, Secret:
		if _, ok := v.(string); ok {
			return nil, ""
		}
		// The content of the file a setting names, read by the host for this
		// call (FileContent): the plugin's server hands the handler a path to
		// it. Only on a setting declared to name one, which is the only input
		// a profile reads one for.
		if _, ok := v.(FileContent); ok && f.File == FileCertificates {
			return nil, ""
		}
		want = "text"
		give, how = "give it as text — in YAML, quoted, so it is not read as a number, a boolean or a date",
			"quote it there"
	case Bool:
		if _, ok := v.(bool); ok {
			return nil, ""
		}
		want = "true or false"
		give, how = "give it as `true` or `false`, unquoted — a quoted `\"true\"` is text, and so is a bare `yes`",
			"write it there unquoted, as `true` or `false`"
	case StringSlice, SecretSlice:
		switch v.(type) {
		case []string, []any, string:
			return nil, ""
		}
		want = "a list"
		give, how = "give it as a list, `[a, b]`, or as one value", "write it there as `[a, b]`, or as one value"
	default:
		// A type Validate would have refused. No opinion, as
		// StatedTypeProblem has none.
		return nil, ""
	}
	return view.Errorf("core.input.type", "%s takes %s for %s, not %s",
		s.CapabilityName(c.ID), want, refusedInput(s, f), statedShape(v)).
		WithHint(give), how
}

// checkNumber refuses a value for an Int or a Float that no accessor reads as
// a number, which Request.Int would hand the handler as the zero —
// core.input.range when the field is bounded, core.input.type when it is not.
//
// Worded by what the value is, not by the range. `limit: "3"` in the config
// was told sys.ps "takes a limit from 1 to 1000, not "3"": 3 is inside that
// range, and the quotes — the one thing wrong — were left for the operator to
// spot, who would sooner edit the number. The CLI's flag parser and MCP's
// type check refuse text before this runs, so text reaching it came from a
// file, and is named by its shape: never echoed, since a file is one
// mistyped block away from a credential. A number is shown, since what is
// wrong with it is its value.
//
// how is fromSource's: what to write in the file instead.
func checkNumber(c Capability, f Field, v any, s Surface) (verr *view.Error, how string) {
	var readable bool
	want := numberOf(f.Type)
	switch f.Type {
	case Int:
		_, readable = toInt(v)
	case Float:
		_, readable = toFloat(v)
	default:
		return nil, ""
	}
	if readable {
		return nil, ""
	}
	code := "core.input.type"
	if bounds := f.Bounds(); bounds != "" {
		code, want = "core.input.range", want+" "+bounds
	}
	got, capability, input := statedShape(v), s.CapabilityName(c.ID), refusedInput(s, f)
	if f.Type == Int && fractional(v) {
		return view.Errorf(code, "%s takes %s for %s, not %v", capability, want, input, v).
			WithHint("give it as a whole number"), "write it there as a whole number"
	}
	if got == "a number" {
		return view.Errorf(code, "%s takes %s for %s, not %v", capability, want, input, v).
			WithHint(declared(s, c, "names what it takes")), ""
	}
	bare := "a bare number"
	if got == "text" {
		bare += ", without quotes"
	}
	return view.Errorf(code, "%s takes %s for %s, not %s", capability, want, input, got).
		WithHint("give it as " + bare), "write it there as " + bare
}

// checkDuration refuses a value for a Duration that is not a length of time
// with its unit, which Request.Duration would hand the handler as zero. A bare
// number is the common one — `timeout: 30` in a config file, YAML reading it as
// a number — and is named as what it is, never echoed back, for checkShape's
// reason: this runs over a file that is one mistyped block from a credential.
//
// how is fromSource's: what to write in the file instead.
func checkDuration(c Capability, f Field, v any, s Surface) (verr *view.Error, how string) {
	if _, ok := toDuration(v); ok {
		return nil, ""
	}
	code, want := "core.input.type", "a duration"
	if bounds := f.Bounds(); bounds != "" {
		code, want = "core.input.range", want+" "+bounds
	}
	capability, input := s.CapabilityName(c.ID), refusedInput(s, f)
	if bareNumber(v) {
		return view.Errorf(code, "%s takes %s for %s, not a bare number", capability, want, input).
				WithHint("a number does not say its unit — " + durationHint),
			"write it there with a unit, as `" + exampleDuration(f) + "`"
	}
	how = "write it there with a unit, as `" + exampleDuration(f) + "`"
	if _, isText := v.(string); isText {
		return view.Errorf(code, "%s takes %s for %s; the value given is not one", capability, want, input).
			WithHint(durationHint), how
	}
	return view.Errorf(code, "%s takes %s for %s, not %s", capability, want, input, statedShape(v)).
		WithHint(durationHint), how
}

// exampleDuration is a duration for a hint to show, one the field takes: its
// default, or an edge of its range, or "30s".
func exampleDuration(f Field) string {
	for _, v := range []any{f.Default, f.Min, f.Max} {
		if _, ok := f.Range(v); v != nil && ok {
			if text, isText := v.(string); isText {
				return text
			}
		}
	}
	return "30s"
}

func checkOptions(c Capability, f Field, given any, s Surface) *view.Error {
	if len(f.Options) == 0 {
		return nil
	}
	for _, v := range optionValues(f, given) {
		if v == "" || slices.Contains(f.Options, v) {
			continue
		}
		return view.Errorf("core.input.option", "%s takes one of %s for %s, not %q",
			s.CapabilityName(c.ID), strings.Join(f.Options, ", "), refusedInput(s, f), v).
			WithHint("the set is closed: " + declared(s, c, "lists it"))
	}
	return nil
}

// optionValues is v as the strings an Options list is compared with: what the
// field's accessor reads it as. Only the two text types, because Validate
// refuses Options on any other. Validate reads a Default through this too, so
// a declaration cannot default to a value it would refuse.
//
// Nothing for a value the accessor would not read as the declared type:
// checkShape has refused it before this is asked.
func optionValues(f Field, v any) []string {
	switch f.Type {
	case String:
		if s, ok := v.(string); ok {
			return []string{s}
		}
	case StringSlice:
		return stringSlice(v)
	}
	return nil
}

// numberOf is what an Int or a Float takes, as a refusal says it.
func numberOf(t FieldType) string {
	switch t {
	case Float:
		return "a number"
	case Duration:
		return "a duration"
	}
	return "a whole number"
}

// checkBoundsOf refuses a number outside the bounds f declares, in the words
// checkNumber refuses one that is no number at all: the call and the input as
// the caller's surface spells them. It said "gen.password takes a length from
// 1 to 1024" on every surface, the declaration's ID and the input's bare name
// standing in for a noun, beside a type refusal of the same input that named
// `rta gen password` and --length.
func checkBoundsOf(c Capability, f Field, v any, s Surface) *view.Error {
	if want, ok := f.Range(v); !ok {
		verr := view.Errorf("core.input.range", "%s takes %s %s for %s, not %v",
			s.CapabilityName(c.ID), numberOf(f.Type), want, refusedInput(s, f), v)
		if f.Type == Duration {
			// A tool's schema types a duration as text and carries no minimum or
			// maximum for it, so pointing there would send a model to a page that
			// does not say. The refusal has already named the range; what is left
			// to say is a value inside it.
			return verr.WithHint("give a value inside it, such as " + exampleDuration(f))
		}
		return verr.WithHint("the range is declared: " + declared(s, c, "names it"))
	}
	return nil
}

// DefaultInt is the default of an integer input as a number, whatever shape it
// arrived in: a plugin's declaration crosses the wire as JSON, where every
// number is a float64, and a bare `f.Default.(int)` on one is a confident zero —
// which is how seventy defaults were left out of --help, since a flag whose
// default is zero shows none. 0 when there is no default or it is not a number.
func (f Field) DefaultInt() int {
	n, _ := toInt(f.Default)
	return n
}

// Range reports whether v is inside f's Min and Max, and when it is not, what
// the declaration allows — "from 1 to 65535", "of at least 1". A field that is
// not numeric or declares no bound is in range: there is nothing here to hold
// a value to. A value no accessor reads as a number is outside a bounded
// field's range, because the zero it would be read as is not a value anybody
// sent, and may well be the one the bound exists to keep out.
//
// One definition for every place that holds a value to its bounds: the host,
// before a handler runs, and a TUI form, as the value is typed.
func (f Field) Range(v any) (want string, ok bool) {
	bounds := f.Bounds()
	if bounds == "" {
		return "", true
	}
	var n float64
	switch f.Type {
	case Duration:
		return f.rangeOfDuration(v, bounds)
	case Int:
		i, isInt := toInt(v)
		if !isInt {
			return bounds, false
		}
		n = float64(i)
	case Float:
		x, isFloat := toFloat(v)
		if !isFloat {
			return bounds, false
		}
		n = x
	}
	lo, hasLo := toFloat(f.Min)
	hi, hasHi := toFloat(f.Max)
	if (!hasLo || n >= lo) && (!hasHi || n <= hi) {
		return "", true
	}
	return bounds, false
}

// Bounds is what f's Min and Max allow, in the words a refusal uses — "from
// 1 to 65535", "of at least 1" — or "" for a field that is not numeric or
// declares neither. `rta explain` prints it beside the input, which is where
// every range refusal sends the person reading it.
func (f Field) Bounds() string {
	if f.Type == Duration {
		return f.durationBounds()
	}
	if f.Type != Int && f.Type != Float {
		return ""
	}
	_, hasLo := toFloat(f.Min)
	_, hasHi := toFloat(f.Max)
	switch {
	case hasLo && hasHi:
		return "from " + NumberText(f.Min) + " to " + NumberText(f.Max)
	case hasLo:
		return "of at least " + NumberText(f.Min)
	case hasHi:
		return "of at most " + NumberText(f.Max)
	}
	return ""
}

// NumberText spells a declared number the way a person types it back. %v
// writes a float64 of a million — which is what an untyped 1e6 in a
// declaration arrives as — as "1e+06", a spelling no flag parser takes, so a
// hint quoting it would hand the person a value they cannot type. A whole
// number is written as one, from its integer form so a bound near the int64
// edge keeps every digit, and anything else in the shortest form that reads
// back the same.
func NumberText(v any) string {
	if i, ok := toInt(v); ok {
		return strconv.Itoa(i)
	}
	if n, ok := toFloat(v); ok {
		return strconv.FormatFloat(n, 'f', -1, 64)
	}
	return fmt.Sprint(v)
}

// What a call must have, held to by the host on every surface, before any
// handler runs.
//
// Each surface held presence its own way, and nothing stood behind them:
// cobra's required flags and the positional arity on the CLI, a check of
// the resolved values there for an input the config can fill, the schema's
// "required" list over MCP, a validator on each box in a TUI form. The TUI's
// list picker had no validator, so enter submitted a form with nothing
// picked, and the handler ran without an input the CLI and MCP refuse to
// leave out — reading it, as every accessor reads an input nobody gave, as
// the zero. The surfaces keep their own checks, because each refuses sooner
// and in its own medium: at parse time with the usage beside it, before a
// grant is spent, in the box as it is typed. This is what holds a surface
// that forgot.
//
// Asked of the values the handler is about to run with, after every layer —
// the caller, the profile and the forward it opens, the host's environment,
// the config, the declared default — so a layer that fills an input fills it
// before this looks, and nothing after this fills one: the handler is next.

// MaxPiped is the most the CLI reads for a Piped input, in bytes. A document
// somebody converts is the largest thing worth piping whole; what is a stream
// has no end to read to. A handler that takes less holds the value to its own
// bound, on every surface alike.
const MaxPiped = 64 << 20

// RequiredOn reports whether a call arriving through s must carry a value for
// f: a Required input on every surface, and a Piped one on the surfaces with
// no pipe behind them — MCP, whose standard input is the agent's request
// stream, and the TUI, which owns the terminal. The CLI reads the pipe when a
// Piped input is left out, and an in-process caller is left to the handler,
// which reads no pipe off the CLI and answers an empty one itself.
func (f Field) RequiredOn(s Surface) bool {
	if f.Required {
		return true
	}
	return f.Piped && (s == SurfaceMCP || s == SurfaceTUI)
}

// Missing is every input a call arriving through s must carry and does not,
// in declared order: absent, nil, empty text, or a list with nothing in it.
// Each of those reaches a handler exactly as an input nobody gave — String
// reads "" and StringSlice reads nil for all four — so a check that counted
// an empty one as present held the handler to nothing it could tell apart.
// A number or a switch is never empty: 0 and false are values somebody gave.
//
// A required list with a blank entry among its words is missing that entry,
// for the same reason: `rta cert expiry "$HOST"` with $HOST unset hands the
// handler one empty target, which is a list with something in it, and it was
// dialled as ":443" on this machine.
func Missing(c Capability, values map[string]any, s Surface) []Field {
	var out []Field
	for _, f := range c.Inputs {
		if !f.RequiredOn(s) {
			continue
		}
		if v, present := values[f.Name]; present && !empty(v) && !hasBlankEntry(v) {
			continue
		}
		out = append(out, f)
	}
	return out
}

func hasBlankEntry(v any) bool {
	blank := func(s string) bool { return strings.TrimSpace(s) == "" }
	switch v := v.(type) {
	case []string:
		return slices.ContainsFunc(v, blank)
	case []any:
		return slices.ContainsFunc(v, func(e any) bool {
			s, isText := e.(string)
			return isText && blank(s)
		})
	}
	return false
}

func empty(v any) bool {
	switch v := v.(type) {
	case nil:
		return true
	case string:
		return v == ""
	case []string:
		return len(v) == 0
	case []any:
		return len(v) == 0
	}
	return false
}

// OperatorOnlyInput is the first input of c that nothing but a person at a
// terminal can give: Required, Local — so an agent's schema does not have it
// and the bridge drops it unread — and with neither a Config key nor an
// EnvFallback, so no operator can set it ahead of time either. It is the third
// answer MissingInput gives for a Local input an MCP call lacks ("ask the
// operator to run it from their own terminal"), asked of the declaration
// instead of of a call.
//
// A capability that has one is listed to every agent and refused on every
// call. The host's refusal is the right answer to a call, and the question an
// author has is earlier: whether that is what they meant, or whether the
// capability is for the person at the terminal and is HumanOnly.
func (c Capability) OperatorOnlyInput() (Field, bool) {
	for _, f := range c.Inputs {
		if f.Required && f.Local && f.Config == "" && !f.EnvFallback {
			return f, true
		}
	}
	return Field{}, false
}

// AgentSecretInputs are the inputs of c that hold a credential and that an
// agent is offered: a Secret or SecretSlice that is not Local. An agent's
// schema has the input, so the model is asked to carry the value in its tool
// call and to have it in its context, which is what Local keeps a credential
// out of. It is legitimate for a value an agent is meant to give and have
// stored, and the commonest way to ask a model to hold a credential it should
// never see; so it is something to say to an author and not a declaration to
// refuse. A capability that is HumanOnly is no tool, and offers nothing.
func (c Capability) AgentSecretInputs() []Field {
	return c.agentInputs(func(f Field) bool { return f.Type.Sensitive() })
}

// AgentInputsWithoutHelp are the inputs of c that an agent is offered and
// that say nothing of themselves: Help is what an agent reads of an input,
// word for word, as the description of its property, and a bool or a string
// with none is a name and a type for the model to guess the meaning of.
func (c Capability) AgentInputsWithoutHelp() []Field {
	return c.agentInputs(func(f Field) bool { return strings.TrimSpace(f.Help) == "" })
}

// agentInputs is the inputs an agent is offered, as the schema builds its
// properties (a Local input is left out), that keep accepts.
func (c Capability) agentInputs(keep func(Field) bool) []Field {
	if c.HumanOnly {
		return nil
	}
	var out []Field
	for _, f := range c.Inputs {
		if !f.Local && keep(f) {
			out = append(out, f)
		}
	}
	return out
}

// ErrorInput is the input of c that verr says it is about (view.Error.Input),
// and false when it names none, or names one c does not declare: a plugin's
// error crosses the wire holding whatever name its handler wrote, so this is
// the question every surface asks before it acts on one — a form reopening on
// that box, an agent told which argument to change.
func (c Capability) ErrorInput(verr *view.Error) (Field, bool) {
	if verr == nil || verr.Input == "" {
		return Field{}, false
	}
	return inputOf(c, verr.Input)
}

// HeldWarnings is v with the input every warning in it names — the page's and
// each section's, at any depth — held to c as an error's is (ErrorInput): kept
// for an input c declares that keep allows, and cleared otherwise. A warning
// crosses the plugin wire as an error does, holding whatever name its handler
// wrote, and no surface acts on one, so what a reader is told of it is held to
// what a reader is told of an error.
func (c Capability) HeldWarnings(v view.View, keep func(Field) bool) view.View {
	if page, ok := v.(view.Sections); ok && len(page.Items) > 0 {
		items := make([]view.Section, len(page.Items))
		for i, s := range page.Items {
			s.View = c.HeldWarnings(s.View, keep)
			items[i] = s
		}
		page.Items = items
		v = page
	}
	if held, changed := c.heldWarnings(view.WarningsOf(v), keep); changed {
		return view.WithWarnings(v, held)
	}
	return v
}

// heldWarnings is ws with each input c does not let a reader be told cleared,
// and whether any was: a copy when one was, and ws itself when none.
func (c Capability) heldWarnings(ws []view.Error, keep func(Field) bool) ([]view.Error, bool) {
	var out []view.Error
	for i, w := range ws {
		if w.Input == "" {
			continue
		}
		if f, ok := c.ErrorInput(&w); ok && keep(f) {
			continue
		}
		if out == nil {
			out = slices.Clone(ws)
		}
		out[i].Input = ""
	}
	if out == nil {
		return ws, false
	}
	return out, true
}

// CheckRequired reports the first input a request must carry and does not —
// see Missing — or nil, named the way the request's surface names it.
func CheckRequired(c Capability, req Request) *view.Error {
	if missing := Missing(c, req.Values(), req.Surface()); len(missing) > 0 {
		return MissingInput(c, missing[0], req.Surface())
	}
	return nil
}

// MissingInput is the host's refusal of a call arriving through s without f.
// One code on every surface, core.input.missing, beside core.input.type,
// .option and .range: the CLI's refusal of a config-backed input nothing
// supplied already had it, and MCP's refusal of a left-out argument answered
// the same mistake with core.mcp.badargs — the code for a value of the wrong
// shape — so a caller branching on the code heard two different mistakes.
//
// The input is named as the surface names it (Surface.InputName), because
// the name is what the reader has to type back: --host or <key> at a
// terminal, the "key" argument to an agent, the box in a form. And the hint
// says who can give it. An agent
// is never told to pass a Local input: the schema hides it and the bridge
// drops it unread, so "pass it" would send the agent round into this same
// refusal, and only the operator can supply one.
//
// The capability is named as the surface names it too (CapabilityName). It
// was the ID on every surface, "kube.serviceaccount.provision needs --grant"
// at a terminal that had typed `rta kube serviceaccount provision`, and a
// refusal of the value that same flag was given named the command.
//
// And it names f to whatever acts on it (view.Error.Input), on every surface:
// a form reopens on the box, and an agent is told the argument — except one
// that is Local, which the bridge leaves out of what it tells an agent for
// the reason the hint above names no argument.
func MissingInput(c Capability, f Field, s Surface) *view.Error {
	return missingWords(c, f, s).WithInput(f.Name)
}

// missingWords is MissingInput's refusal in the words of the surface.
func missingWords(c Capability, f Field, s Surface) *view.Error {
	const code = "core.input.missing"
	config := ""
	if f.Config != "" {
		config = ", or set " + f.Config + " in your rta config"
	}
	call := s.CapabilityName(c.ID)
	switch s {
	case SurfaceCLI:
		if f.Piped {
			// Not on the command line, for a credential: that is the shell's
			// history, and the CLI asks for one at a terminal.
			give, also := "give it on the command line, or ", ""
			if f.Type.Sensitive() {
				give, also = "", ", or run it at a terminal and type it when it is asked for"
			}
			return view.Errorf(code, "%s needs %s", call, s.FieldName(f)).
				WithHint(give + "pipe it in: `… | " + commandLine(c.ID) + "`" + also)
		}
		if f.Positional {
			return view.Errorf(code, "%s needs %s", call, s.ArgumentName(f.Name)).
				WithHint("give it as an argument — `rta " + strings.Join(c.Words(), " ") +
					" --help` says where")
		}
		hint := "pass " + s.InputName(f.Name) + config
		if f.Local && f.EnvFallback {
			hint += ", or export $" + LocalEnvVar(c.ID, f.Name)
		}
		return view.Errorf(code, "%s needs %s", call, s.InputName(f.Name)).WithHint(hint)
	case SurfaceMCP:
		if f.Local {
			// With neither a config key nor a variable, nothing but a
			// person at a terminal gives it — as a flag or an argument,
			// whichever it is, so the hint names neither.
			hint := "ask the operator to run it from their own terminal"
			switch {
			case f.Config != "":
				hint = "ask the operator to set it in the rta config"
			case f.EnvFallback:
				hint = "ask the operator to set it in the environment rta mcp serve runs in"
			}
			return view.Errorf(code, "%s needs %s, which only the operator can give", call, f.Name).
				WithHint(hint)
		}
		return view.Errorf(code, "%s needs %s", call, s.InputName(f.Name)).
			WithHint(fmt.Sprintf("pass %q in the arguments", f.Name))
	case SurfaceTUI:
		return view.Errorf(code, "%s needs %s", call, f.Name).
			WithHint("fill in " + s.InputName(f.Name) + config)
	}
	return view.Errorf(code, "%s needs %s", call, s.FieldName(f))
}

// CheckRequest is everything GuardInputs holds a call to — what it must carry,
// then what each value declares — for a caller that has to refuse before the
// handler rather than through it: the MCP bridge, which refunds a grant's use
// for a call no handler ran, and sdktest, which drives a declaration with no
// registry in front of it.
func CheckRequest(c Capability, req Request) *view.Error {
	if verr := CheckRequired(c, req); verr != nil {
		return verr
	}
	return CheckInputs(c, req)
}

// GuardInputs is c's handler with CheckRequest in front of it, or the handler
// itself when c declares no input, since there is then nothing to carry and
// nothing to hold. The registry installs it on every capability it holds,
// which is what makes the check the host's rather than something each
// surface has to remember.
func GuardInputs(c Capability) Handler {
	run := c.Run
	if run == nil || len(c.Inputs) == 0 {
		return run
	}
	return func(ctx context.Context, req Request) (view.View, error) {
		if verr := CheckRequest(c, req); verr != nil {
			return nil, verr
		}
		return run(ctx, req)
	}
}

// durationBounds is Bounds for a Duration: the declared text of each bound as
// its author wrote it, so a refusal quotes "from 1s to 1h" and not the
// nanoseconds they are.
func (f Field) durationBounds() string {
	lo, hasLo := f.Min.(string)
	hi, hasHi := f.Max.(string)
	switch {
	case hasLo && hasHi:
		return "from " + lo + " to " + hi
	case hasLo:
		return "of at least " + lo
	case hasHi:
		return "of at most " + hi
	}
	return ""
}

// rangeOfDuration is Range for a Duration. A value that is no duration is
// outside a bounded field's range, as a value no accessor reads as a number is.
func (f Field) rangeOfDuration(v any, bounds string) (string, bool) {
	d, ok := toDuration(v)
	if !ok {
		return bounds, false
	}
	if lo, ok := toDuration(f.Min); ok && d < lo {
		return bounds, false
	}
	if hi, ok := toDuration(f.Max); ok && d > hi {
		return bounds, false
	}
	return "", true
}
