package plugin

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/pkg/view"
)

// Registration-time validation: the closed sets a declaration may draw
// from, and every rule a Plugin must satisfy before the registry takes it.
// A plugin that validates is one whose declared surface — inputs, config
// keys, endpoint roles, bounds — can be trusted by every host that reads
// it, which is why the rules live beside the contract they police.

var (
	idRe    = regexp.MustCompile(`^[a-z][a-z0-9-]*(\.[a-z][a-z0-9-]*){1,2}$`)
	nameRe  = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	fieldRe = regexp.MustCompile(`^[a-z][a-z0-9-]*$`)
	// A dotted path of the same segments, so a plugin can nest its own
	// settings. Closed deliberately: no leading dot, no empty segment, no
	// "..", nothing that could be read as a filesystem path by whatever
	// looks at it next.
	configKeyRe = regexp.MustCompile(`^[a-z][a-z0-9-]*(\.[a-z][a-z0-9-]*)*$`)
	// A section's ID, as an action names it (Action.Section): what a page
	// producer writes in view.Section.ID, which plugins already spell like
	// cpu_temp, so the underscore is in. Bounded here rather than by
	// maxIdentifier because it is a label inside one page, not a name
	// anything else is keyed by.
	sectionRe = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,39}$`)
	// A program as $PATH finds it: pg_dump, mariadb-dump, clang++. No
	// separator, so it can only be a name, and no leading dash or dot, so it
	// can be neither an option nor a hidden file wherever it is printed.
	programRe = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._+-]*$`)
	safetySet = map[Safety]bool{Read: true, Write: true, Destructive: true}
	// safeties is safetySet in the order harm increases, which is the order
	// anything listing them should use.
	safeties = []Safety{Read, Write, Destructive}
	// fieldTypes is the closed set an input may declare, in the order the
	// rejection message lists them.
	fieldTypes = []FieldType{String, Int, Bool, Float, StringSlice, Text, Path, Secret, SecretSlice, Duration}
)

// maxIdentifier bounds a plugin name, a capability ID, a field name and a
// config key — every machine-facing identifier idRe, nameRe, fieldRe and
// configKeyRe constrain by character set but not by length. 64 matches the
// bound this codebase already uses for a short, human-typed name elsewhere
// (internal/mcp's client and credential names, internal/grant's agent
// name): generous for anything a person would actually write — the longest
// real capability ID in this repo is under 20 — while still a real ceiling
// on a declaration built to be pathological rather than typed by hand.
const maxIdentifier = 64

// MaxCapabilities bounds how many capabilities a plugin declares. It is no
// judgement on a large one: the largest in use has under thirty, and what many
// of them cost a model is answered downstream, in the MCP bridge (text.go). It
// is there because the host reads a declaration before anybody has decided to
// trust it, and an empty capability is two bytes of one. Exported for the host,
// which counts before it decodes.
const MaxCapabilities = 1000

// maxInputs and maxOptions bound one capability's own input list and one
// field's own enum, and far closer than MaxCapabilities does a plugin's. What
// many capabilities cost is answered downstream, and neither of these has the
// same escape hatch. A single tool's own JSON Schema is one object,
// not a list the bridge can reorder or paginate across, so a capability
// with thousands of inputs or a field with thousands of options has no
// place downstream to absorb the cost the way many capabilities does.
const (
	maxInputs  = 64
	maxOptions = 256
)

// maxKeywords and maxKeyword bound a capability's search words. Search reads
// every capability's words on every keystroke of a person typing into it, and
// a word that long, or a list that long, is a description trying to be found
// by a keyword.
const (
	maxKeywords = 12
	maxKeyword  = 24
)

// maxTitle bounds a capability's title, in characters: the head of a tile has
// to hold it beside the ID, which is what says whose it is.
const maxTitle = 24

// maxRenamed bounds a plugin's table of renamed keys: one entry per key it
// has ever stopped reading, which no plugin comes near, against a declaration
// built to be large.
const maxRenamed = 256

// MaxPrograms bounds Plugin.Runs. The plugins that shell out run one to
// three programs; a declaration listing more is describing a toolbox, not
// what it needs, and every surface prints the list whole. Exported for the same
// reason as MaxCapabilities.
const MaxPrograms = 16

// FieldTypes returns every type an input may declare, in the order the
// rejection message lists them.
//
// The set is closed and the zero value is not a member, so anything
// that maps a declaration onto another representation — a wire enum, a JSON
// Schema, a form widget, a code generator — has a finite set to cover and a
// way to find out when it grows. Exported for exactly that: the alternative is
// every such mapping restating the list from memory, which is how one of them
// ends up missing Secret and rendering a credential as a plain string field.
func FieldTypes() []FieldType { return slices.Clone(fieldTypes) }

// Safeties returns every safety class, in the order harm increases.
func Safeties() []Safety { return slices.Clone(safeties) }

// ValidName reports whether s is a legal plugin namespace. Exported so that
// anything holding a namespace that did not come through Validate — an index
// manifest's claim, before any binary exists to validate — is held to the
// same grammar rather than a restated one: a list has one home.
func ValidName(s string) bool { return nameRe.MatchString(s) }

// ValidID reports whether s is a legal capability ID, for the same reason.
func ValidID(s string) bool { return idRe.MatchString(s) }

// ValidSafety reports whether s names a safety class.
func ValidSafety(s string) bool { return safetySet[Safety(s)] }

// fieldTypeList renders the accepted types for an error message, so a rejected
// plugin is told what to write instead of what not to.
func fieldTypeList() string {
	names := make([]string, len(fieldTypes))
	for i, t := range fieldTypes {
		names[i] = string(t)
	}
	return strings.Join(names, ", ")
}

// Validate checks structural correctness of a plugin declaration. It is used
// by the registry at load time and by the sdktest conformance suite.
func (p Plugin) Validate() error {
	if !nameRe.MatchString(p.Name) {
		return fmt.Errorf("plugin name %q: must be lowercase [a-z0-9-]", p.Name)
	}
	if len(p.Name) > maxIdentifier {
		return fmt.Errorf("plugin name %q is %d characters, want at most %d", p.Name, len(p.Name), maxIdentifier)
	}
	if why, reserved := reservedNamespaces[p.Name]; reserved {
		return fmt.Errorf("plugin name %q is reserved by the host (%s); pick another namespace",
			p.Name, why)
	}
	if len(p.Capabilities) == 0 {
		return fmt.Errorf("plugin %q declares no capabilities", p.Name)
	}
	if len(p.Capabilities) > MaxCapabilities {
		return fmt.Errorf("plugin %q declares %d capabilities, want at most %d", p.Name, len(p.Capabilities), MaxCapabilities)
	}
	// Name is already constrained to [a-z0-9-] by nameRe; the prose is not.
	if err := checkLine(fmt.Sprintf("plugin %q summary", p.Name), p.Summary, maxSummary); err != nil {
		return err
	}
	if err := checkLine(fmt.Sprintf("plugin %q version", p.Name), p.Version, maxOption); err != nil {
		return err
	}
	// A need rta does not know is refused rather than ignored: silently
	// dropping it would leave a plugin declaring a requirement no surface can
	// show and no operator can grant, which reads as "asked for and denied"
	// and is really "never asked".
	// Deduplicated for the same reason capability IDs are, one loop down: the
	// set is what every surface counts, prints and grants against. A repeat
	// makes `rta plugin access add` offer one location twice and makes an index's
	// claim about it unrepresentable — a manifest refuses a duplicate — so the
	// plugin that would be unpublishable is refused here, where its author is,
	// rather than later where somebody else is.
	askedFor := map[Need]bool{}
	for _, n := range p.Needs {
		if !KnownNeed(n) {
			return fmt.Errorf("plugin %q: unknown need %q; rta knows %s",
				p.Name, n, needList())
		}
		if askedFor[n] {
			return fmt.Errorf("plugin %q: duplicate need %q", p.Name, n)
		}
		askedFor[n] = true
	}
	// Runs is printed as a sentence on every surface that reads it, so each
	// entry is held to what that sentence claims: a name $PATH can find, said
	// once, and a setting the operator alone controls.
	if len(p.Runs) > MaxPrograms {
		return fmt.Errorf("plugin %q: runs %d programs, want at most %d", p.Name, len(p.Runs), MaxPrograms)
	}
	ran := map[string]bool{}
	for _, r := range p.Runs {
		if !programRe.MatchString(r.Name) || len(r.Name) > maxIdentifier {
			return fmt.Errorf("plugin %q: runs %q; want the program's bare name as $PATH finds it, "+
				"with no directory, at most %d characters", p.Name, r.Name, maxIdentifier)
		}
		if ran[r.Name] {
			return fmt.Errorf("plugin %q: runs %q twice", p.Name, r.Name)
		}
		ran[r.Name] = true
		if r.Setting != "" {
			if err := p.programSetting(r); err != nil {
				return err
			}
		}
	}
	// Renamed only words a refusal, so an entry that names a key in no
	// grammar would only ever mislead; it is refused as a declaration the host
	// cannot read as written. Whether the old key is unread and the new one
	// read is the author's to check (sdktest), not registration's: an entry
	// wrong that way is skipped where it is used, and refusing the plugin for
	// it would take it off the air over a sentence.
	if len(p.Renamed) > maxRenamed {
		return fmt.Errorf("plugin %q: %d renamed keys, want at most %d", p.Name, len(p.Renamed), maxRenamed)
	}
	for _, from := range slices.Sorted(maps.Keys(p.Renamed)) {
		to := p.Renamed[from]
		for _, key := range []string{from, to} {
			if !configKeyRe.MatchString(key) || len(key) > maxIdentifier {
				return fmt.Errorf("plugin %q: renamed key %q; want dot-separated lowercase segments, "+
					"at most %d characters", p.Name, key, maxIdentifier)
			}
		}
		if from == to {
			return fmt.Errorf("plugin %q: renamed key %q names itself", p.Name, from)
		}
	}
	seen := map[string]bool{}
	for _, c := range p.Capabilities {
		if err := c.validate(p.Name); err != nil {
			return err
		}
		if seen[c.ID] {
			return fmt.Errorf("duplicate capability ID %q", c.ID)
		}
		seen[c.ID] = true
	}
	return p.checkActions()
}

// needList renders the accepted needs for an error message, so a rejected
// plugin is told what to write rather than only what not to.
func needList() string {
	names := make([]string, len(needs))
	for i, n := range needs {
		names[i] = string(n)
	}
	return strings.Join(names, ", ")
}

func (c Capability) validate(ns string) error {
	if !idRe.MatchString(c.ID) {
		return fmt.Errorf("capability ID %q: want 2-3 lowercase dot-separated segments", c.ID)
	}
	if len(c.ID) > maxIdentifier {
		return fmt.Errorf("capability ID %q is %d characters, want at most %d", c.ID, len(c.ID), maxIdentifier)
	}
	if !strings.HasPrefix(c.ID, ns+".") {
		return fmt.Errorf("capability %q: ID must start with plugin namespace %q", c.ID, ns)
	}
	if len(c.Inputs) > maxInputs {
		return fmt.Errorf("capability %q declares %d inputs, want at most %d", c.ID, len(c.Inputs), maxInputs)
	}
	if c.Summary == "" {
		return fmt.Errorf("capability %q: summary is required", c.ID)
	}
	if err := checkLine(fmt.Sprintf("capability %q: summary", c.ID), c.Summary, maxSummary); err != nil {
		return err
	}
	if err := checkText(fmt.Sprintf("capability %q: description", c.ID), c.Description, maxDescription); err != nil {
		return err
	}
	if err := checkText(fmt.Sprintf("capability %q: agent text", c.ID), c.Agent, maxDescription); err != nil {
		return err
	}
	if c.Agent != "" && c.HumanOnly {
		return fmt.Errorf("capability %q: declares Agent text and HumanOnly; a capability that is never a "+
			"tool has no agent to read it", c.ID)
	}
	if !safetySet[c.Safety] {
		return fmt.Errorf("capability %q: invalid safety %q", c.ID, c.Safety)
	}
	if c.Run == nil {
		return fmt.Errorf("capability %q: nil handler", c.ID)
	}
	// A grant is consent for a call an agent may legitimately make; HumanOnly
	// says there is no such call. Declaring both would put a standing entry
	// in `grant list` that means nothing, so it is refused where the author
	// is rather than puzzled over where the operator is.
	if c.HumanOnly && c.NeedsGrant {
		return fmt.Errorf("capability %q: declares NeedsGrant and HumanOnly; a capability that is never a tool "+
			"has no call for a grant to cover", c.ID)
	}
	if err := checkReveals(c); err != nil {
		return err
	}
	if err := checkKeywords(c); err != nil {
		return err
	}
	if err := checkTitle(c); err != nil {
		return err
	}
	if err := checkLine(fmt.Sprintf("capability %q: primary", c.ID), c.Primary, maxOption); err != nil {
		return err
	}
	scoped := c.Scope == ""
	seenInputs := map[string]bool{}
	seenShorts := map[string]string{}
	piped := ""
	for _, f := range c.Inputs {
		if !fieldRe.MatchString(f.Name) {
			return fmt.Errorf("capability %q: field name %q must be lowercase [a-z0-9-]", c.ID, f.Name)
		}
		if len(f.Name) > maxIdentifier {
			return fmt.Errorf("capability %q: field name %q is %d characters, want at most %d",
				c.ID, f.Name, len(f.Name), maxIdentifier)
		}
		// Two fields sharing a name is not a harmless typo: declareFlags
		// registers one pflag.Flag per input in declaration order, and the
		// second AddFlag for the same name panics the whole process at
		// startup — not just for the capability that declared it, since
		// every registered plugin's flags are built into one command tree
		// before any command runs. The same duplicate-check Plugin.Validate
		// already does one level up, for capability IDs.
		if seenInputs[f.Name] {
			return fmt.Errorf("capability %q declares input %q twice", c.ID, f.Name)
		}
		if f.With != "" {
			if f.With == f.Name {
				return fmt.Errorf("capability %q: input %q is declared With itself", c.ID, f.Name)
			}
			sibling := false
			for _, o := range c.Inputs {
				sibling = sibling || o.Name == f.With
			}
			if !sibling {
				return fmt.Errorf("capability %q: input %q is declared With %q, which it does not declare",
					c.ID, f.Name, f.With)
			}
		}
		if err := checkWidens(c, f); err != nil {
			return err
		}
		seenInputs[f.Name] = true
		if err := checkShort(c.ID, f, seenShorts); err != nil {
			return err
		}
		if err := checkGroup(c.ID, f.Name, f.Group); err != nil {
			return err
		}
		if why, reserved := reservedInputs[f.Name]; reserved {
			return fmt.Errorf("capability %q: input %q is reserved by the host (%s); rename it",
				c.ID, f.Name, why)
		}
		// "profile" is reserved only where the host would actually own it.
		//
		// Unlike every name in reservedInputs, this one is conditional, and the
		// condition is the hazard itself: the host declares --profile exactly
		// when Profilable(c) — a capability with an input a profile could fill
		// — so that is exactly the set where a declared "profile" would be
		// shadowed by the host's flag and silently never reach the handler.
		//
		// Where a capability has nothing a profile could fill, no flag is
		// added, nothing is stripped from an MCP call, and the name is
		// ordinary. builtin/grant is the case that proves it has to work this
		// way: `rta grant allow pg --profile staging` takes a profile name as
		// *data* — the thing being granted — and an unconditional reservation
		// would make the command that issues profile grants the one command
		// unable to name a profile.
		if f.Name == "profile" && profilable(c.Inputs, c.Scope, c.ScopeAlso) {
			return fmt.Errorf("capability %q: input %q is reserved by the host on any capability "+
				"a profile can fill (the host resolves which configured connection a call runs "+
				"against, before the grant gate); rename it", c.ID, f.Name)
		}
		// --no-profile is the flag that leaves the environment --profile would
		// name, added on the same condition and shadowing an input of its name
		// the same way: the handler would never be sent it.
		if f.Name == "no-profile" && profilable(c.Inputs, c.Scope, c.ScopeAlso) {
			return fmt.Errorf("capability %q: input %q is reserved by the host on any capability "+
				"a profile can fill (it is the flag that leaves the environment that is switched on "+
				"for one call); rename it", c.ID, f.Name)
		}
		// The three flags that state a connection for one call are reserved on
		// the same condition and for the same reason as "profile": the host adds
		// them exactly where a forward has an address to fill, so that is where a
		// declared input of the name would be shadowed by the host's flag and
		// never reach the handler.
		if connectionFlags[f.Name] && Tunnellable([]Capability{c}) {
			return fmt.Errorf("capability %q: input %q is reserved by the host on any capability "+
				"a forward can fill (it is the flag that states a connection for one call); rename it",
				c.ID, f.Name)
		}
		if f.Endpoint != EndpointNone {
			if !slices.Contains(endpointRoles, f.Endpoint) {
				return fmt.Errorf("capability %q: input %q declares endpoint role %q, which the host "+
					"does not recognise; the roles are host, port, address, url and tls",
					c.ID, f.Name, f.Endpoint)
			}
			// Refused for the reason Config is, one step along. A tunnel fills
			// this with an address it computed; an input that takes a
			// credential taking one instead is a connection pointed somewhere
			// nobody chose, and an author reaching for it has confused the
			// address with what authenticates to it.
			if f.Type.Sensitive() {
				return fmt.Errorf("capability %q: input %q is a %s and cannot take an endpoint role; "+
					"a tunnel fills an address, not a credential — the credential beside it comes from "+
					"the profile's `secrets:` mapping", c.ID, f.Name, f.Type)
			}
			// A tunnel is a destination, and a destination is a destination
			// whether or not it is on this machine. An
			// endpoint input that a caller could supply would let an agent
			// name the address the operator's credential is carried to, which
			// is the hole Local exists to close.
			if !f.Local {
				return fmt.Errorf("capability %q: input %q takes an endpoint role without Local; "+
					"an input that decides where a call goes must not be settable by a remote caller, "+
					"or an agent can point the operator's credential at a machine it chose", c.ID, f.Name)
			}
			// **Config is what keeps this from being a way to widen reach.**
			// pkg/plugin/profile.go's rule is that nothing a *plugin* declares
			// may decide what a profile fills, because a plugin that could
			// mark its own inputs profile-fillable could mark the one naming a
			// file. Endpoint is the first declared thing the host acts on, so
			// it is confined to inputs the author had already opened to the
			// operator: a tunnel fills the same slot a config file fills, with
			// a value the host computed instead of one it read. An input
			// nobody said an operator could set is not one a tunnel may reach,
			// and ProfileFillable — which refuses a Path and refuses the inputs
			// a grant is checked against — is the same gate the fill itself
			// applies.
			if f.Config == "" {
				return fmt.Errorf("capability %q: input %q takes an endpoint role without a Config key; "+
					"a tunnel fills what configuration fills, with a value the host computed rather than "+
					"read, so an input an operator was never offered is not one it may reach", c.ID, f.Name)
			}
			if f.Endpoint == EndpointPort && f.Type != Int {
				return fmt.Errorf("capability %q: input %q takes the port role and is %s; "+
					"a port is an Int", c.ID, f.Name, f.Type)
			}
			// The TLS role is the one where the host has to produce a value
			// the *plugin* understands rather than one the host defines, so
			// what it can say has to be pinned at registration. A Bool is
			// unambiguous. A String is whatever the author's library spells
			// "off", so it has to enumerate its Options and one of them has to
			// be a spelling the host knows — otherwise the host would fill
			// `tls` with a word the plugin rejects, and the failure is an
			// argument error on a call the operator did not know was tunnelled.
			if f.Endpoint == EndpointTLS {
				switch {
				case f.Type == Bool:
				case f.Type == String && tlsOffValue(f) != "":
				case f.Type == String:
					return fmt.Errorf("capability %q: input %q takes the tls role and is a String whose "+
						"Options name no way to turn TLS off; declare Options including one of %s, or "+
						"make it a Bool", c.ID, f.Name, strings.Join(tlsOff, ", "))
				default:
					return fmt.Errorf("capability %q: input %q takes the tls role and is %s; "+
						"the host fills it with a Bool or with one of %s, so it must be one of those two "+
						"types", c.ID, f.Name, f.Type, strings.Join(tlsOff, ", "))
				}
			}
		}
		if f.File != FileNone {
			if !slices.Contains(fileKinds, f.File) {
				return fmt.Errorf("capability %q: input %q declares that its file holds %q, which the host "+
					"does not recognise; the one kind is %q", c.ID, f.Name, f.File, FileCertificates)
			}
			// The shape of a setting the operator states: text, kept from a
			// caller, and offered to configuration. A file a caller names is a
			// Path, which no profile fills, and an input with no Config key is
			// one no profile reaches, so on either the declaration would mean
			// nothing.
			if f.Type != String || !f.Local || f.Config == "" {
				return fmt.Errorf("capability %q: input %q declares that its file holds %s and is not "+
					"a Local String with a Config key; a setting the operator states a file for is all "+
					"three", c.ID, f.Name, f.File)
			}
		}
		if f.Checkout != CheckoutNone {
			if !slices.Contains(checkoutParts, f.Checkout) {
				return fmt.Errorf("capability %q: input %q declares that the checkout fills it with %q, which "+
					"the host does not recognise; the one part is %q", c.ID, f.Name, f.Checkout, CheckoutRepo)
			}
			// The shape of a record a caller names and an operator may state
			// once. Local is the other kind of input — where a call goes and
			// what it carries — and the directory rta stands in must never
			// choose either.
			if f.Type != String || f.Local || f.Config == "" {
				return fmt.Errorf("capability %q: input %q declares that the checkout fills it and is not "+
					"a String a caller may give with a Config key; the checkout names a record, the way "+
					"a caller or the operator's config does", c.ID, f.Name)
			}
			// What keeps a remote from naming a record on another forge: the
			// fill is held to the host this input names.
			if !slices.ContainsFunc(c.Inputs, func(in Field) bool { return in.Endpoint == EndpointURL }) {
				return fmt.Errorf("capability %q: input %q declares that the checkout fills it, and no input "+
					"takes the url endpoint role; the host fills it only from a remote on the server that "+
					"input names, so without one there is nothing to hold the remote to", c.ID, f.Name)
			}
		}
		if f.Config != "" {
			if !configKeyRe.MatchString(f.Config) {
				return fmt.Errorf("capability %q: input %q has config key %q; want dot-separated lowercase segments",
					c.ID, f.Name, f.Config)
			}
			if len(f.Config) > maxIdentifier {
				return fmt.Errorf("capability %q: input %q has config key %q, %d characters, want at most %d",
					c.ID, f.Name, f.Config, len(f.Config), maxIdentifier)
			}
			// Refused rather than quietly ignored, and the message names the
			// alternative, because an author who reaches for this is trying
			// to solve a real problem and needs to be pointed at the path
			// that already solves it.
			if f.Type.Sensitive() {
				return fmt.Errorf("capability %q: input %q is a %s and cannot be filled from config; "+
					"config is a plaintext file read on every invocation and a credential default is "+
					"published in the MCP tool schema — declare Local: true and let the host resolve it "+
					"from its own environment instead", c.ID, f.Name, f.Type)
			}
			if f.Positional {
				return fmt.Errorf("capability %q: input %q is positional and cannot be filled from config; "+
					"CLI argument arity is computed from Required, so a config-satisfied positional changes "+
					"what an argument count means", c.ID, f.Name)
			}
		}
		// A completion list is drawn in plain text next to the box it
		// completes, so the two types whose whole point is that their value is
		// not shown like that may not declare one.
		//
		// Refused rather than dropped by whichever surface happens to render
		// it. It used to be honoured by the shell and by `rta explain`, which
		// prints ", completes" from the declaration, and silently ignored by
		// the TUI — so an author reading the docs was told three different
		// things about the same field. A Secret's list would defeat the mask it
		// is drawn beside; a Text field is a body written in an editor, and huh
		// offers no completion for one at all.
		if f.Suggest != nil && (f.Type.Sensitive() || f.Type == Text) {
			return fmt.Errorf("capability %q: input %q is a %s and cannot declare Suggest; "+
				"a completion list is rendered in plain text beside the field, which defeats a "+
				"Secret's mask, and a Text body is written in an editor rather than completed",
				c.ID, f.Name, f.Type)
		}
		if f.EnvFallback && !f.Local {
			return fmt.Errorf("capability %q: input %q declares EnvFallback without Local; "+
				"EnvFallback only changes how a Local field resolves, and a non-Local field is already "+
				"reachable from a caller directly", c.ID, f.Name)
		}
		if name := LocalEnvVar(c.ID, f.Name); f.EnvFallback && slices.Contains(ownVariables, name) {
			return fmt.Errorf("capability %q: input %q would be read from $%s, which tells rta itself something; "+
				"name the input otherwise", c.ID, f.Name, name)
		}
		// Live is the deliberate-press completion channel (Field.Live), and
		// these rules keep it coherent: it marks a Suggest, so one must
		// exist; a closed set is already the whole answer (Options wins over
		// Suggest in Candidates, so a live one would never run); and live
		// completion types into a text box — a String's, or a StringSlice's,
		// where it completes the one element being typed. The other types have
		// their own machinery, and widening this is a decision for the field
		// that needs it, not a default.
		//
		// A StringSlice is allowed because the plugins that turned a selector
		// into a list (a bucket, a namespace) are exactly the ones whose names
		// live in the service, and refusing it left them with no completion
		// of those names at all.
		if f.Live {
			if f.Suggest == nil {
				return fmt.Errorf("capability %q: input %q declares Live with no Suggest to run",
					c.ID, f.Name)
			}
			if len(f.Options) > 0 {
				return fmt.Errorf("capability %q: input %q declares Live beside Options; "+
					"a closed set is already the whole answer", c.ID, f.Name)
			}
			if f.Type != String && f.Type != StringSlice {
				return fmt.Errorf("capability %q: input %q declares Live but is a %s; "+
					"live completion types into a String or StringSlice box", c.ID, f.Name, f.Type)
			}
		}
		// Every surface switches on Field.Type with a default branch meaning
		// "string", so a type nothing recognises is caught nowhere downstream.
		// Type: "integer" — JSON Schema's spelling, and the obvious thing to
		// reach for — builds a --port string flag, publishes {"type": "string"}
		// in the MCP schema, and hands the handler a value req.Int reads as 0.
		// No error anywhere: the capability just runs against port 0.
		//
		// It has to be rejected here rather than added later. Once pkg/plugin
		// is semver-committed, turning the silent string default into an error
		// breaks every plugin that had come to depend on it.
		//
		// The zero value is rejected too, and that is a deliberate second
		// decision rather than a consequence of the first. Field{Name: "host"}
		// used to validate and behave as a string everywhere, which is exactly
		// how a credential input ends up untyped: Secret is what makes a value
		// masked, Path is what makes it completable, and neither is something
		// the host can infer from a name. Making the author say which one it
		// is costs a word and is the only moment the question gets asked.
		switch {
		case f.Type == "":
			return fmt.Errorf("capability %q: input %q declares no type, want one of %s",
				c.ID, f.Name, fieldTypeList())
		case !slices.Contains(fieldTypes, f.Type):
			return fmt.Errorf("capability %q: input %q has unknown type %q, want one of %s",
				c.ID, f.Name, f.Type, fieldTypeList())
		}
		if err := checkText(fmt.Sprintf("capability %q: input %q help", c.ID, f.Name), f.Help, maxHelp); err != nil {
			return err
		}
		if err := checkPiped(c.ID, f); err != nil {
			return err
		}
		if f.Piped && piped != "" {
			return fmt.Errorf("capability %q declares inputs %q and %q Piped, and a command has one standard "+
				"input: mark the one somebody pipes", c.ID, piped, f.Name)
		}
		if f.Piped {
			piped = f.Name
		}
		if err := checkBounds(c.ID, f); err != nil {
			return err
		}
		if len(f.Options) > maxOptions {
			return fmt.Errorf("capability %q: input %q declares %d options, want at most %d",
				c.ID, f.Name, len(f.Options), maxOptions)
		}
		// Options are a closed set of text. Held on a number or a boolean
		// too, they were one declaration read three ways: the MCP schema
		// published {"type": "integer", "enum": ["1", "2", "4"]}, which no
		// JSON value satisfies, so a client that validates could send
		// nothing; the TUI drew a picker of text and handed a Bool's pick
		// back as the string "true", which the handler read as false; and
		// `rta profile set` wrote a number the profile check then refused.
		// Nothing declared the shape, and a number or a switch already has
		// its own way to say what it takes — Min and Max, or being a switch.
		if len(f.Options) > 0 && f.Type != String && f.Type != StringSlice {
			return fmt.Errorf("capability %q: input %q is %s and declares Options, which are a closed set of "+
				"text for a %s or a %s; a number or a switch bounds itself with Min and Max",
				c.ID, f.Name, f.Type, String, StringSlice)
		}
		for _, o := range f.Options {
			// Options are published as an MCP enum and drawn as a select, so
			// they are as much displayed text as Help is.
			if err := checkLine(fmt.Sprintf("capability %q: input %q option %q", c.ID, f.Name, o), o, maxOption); err != nil {
				return err
			}
		}
		// A Default is printed in `--help`, seeded into every form, and
		// published in the MCP tool schema, so it is displayed text wherever
		// it came from. Both shapes are checked: only the string case was,
		// and a StringSlice input's []string default went to models verbatim
		// — the one declared-text hole left in a function whose whole job is
		// that there are none.
		switch d := f.Default.(type) {
		case string:
			if err := checkLine(fmt.Sprintf("capability %q: input %q default", c.ID, f.Name), d, maxHelp); err != nil {
				return err
			}
		case []string:
			for i, e := range d {
				if err := checkLine(fmt.Sprintf("capability %q: input %q default[%d]", c.ID, f.Name, i), e, maxHelp); err != nil {
					return err
				}
			}
		}
		// The same mismatch StatedTypeProblem reports about an operator's
		// config file, one layer earlier: a Default whose Go type is not the
		// one the field declares is read as the zero by every accessor, so
		// `{Type: Bool, Default: "true"}` ships a capability whose declared
		// default is false. Refused at registration rather than reported,
		// because this is the plugin author's own declaration and they are
		// the only person who can fix it.
		if f.Default != nil {
			if problem, hint := StatedTypeProblem(f, f.Default); problem != "" {
				return fmt.Errorf("capability %q: input %q default %s; %s",
					c.ID, f.Name, problem, hint)
			}
		}
		// Options are a closed set the host holds every value to
		// (CheckInputs), the default included: a default outside it is a
		// capability refused on every call that leaves the input alone. Read
		// the way the guard reads a value, so a list's every element is held
		// too — a check of the string case alone passed
		// `Default: []string{"green"}` beside Options red and blue, and the
		// capability then could not run without the flag.
		if len(f.Options) > 0 {
			for _, d := range optionValues(f, f.Default) {
				if d != "" && !slices.Contains(f.Options, d) {
					return fmt.Errorf("capability %q: input %q defaults to %q, which is not one of its options %v",
						c.ID, f.Name, d, f.Options)
				}
			}
		}
		// And its range, for the same reason.
		if want, ok := f.Range(f.Default); f.Default != nil && !ok {
			return fmt.Errorf("capability %q: input %q defaults to %v, and its range is %s",
				c.ID, f.Name, f.Default, want)
		}
		// Required says a call has to carry the input; a Default says what it
		// is when a call does not. Together they are two answers to one
		// question, and every surface read a different one. The host fills
		// the default before it looks for what is missing (Missing runs
		// on the resolved values), so the refusal Required promises never
		// comes. The MCP schema listed the input as one an agent must send
		// while publishing the value it would get by sending nothing, and the
		// CLI marked the flag required, so a terminal was refused at parse
		// time for leaving out what the default was there to give.
		//
		// An empty default is refused beside Required too, though it fills
		// nothing — Missing counts it as none. It was let through on that
		// ground, and the schema then published "default": "" for an input
		// its "required" list named: a value for leaving the input out, on
		// the list of inputs that cannot be left out. "Required declares no
		// Default" is a rule an author keeps without knowing which values
		// the host counts as empty, and nil is what the wire decodes an
		// undeclared default to, so a plugin that declares none is untouched.
		if f.Required && f.Default != nil {
			if empty(f.Default) {
				return fmt.Errorf("capability %q: input %q declares Required and an empty Default; an empty "+
					"default fills nothing, and published beside \"required\" it names a value for leaving "+
					"out an input that cannot be left out — drop the Default", c.ID, f.Name)
			}
			return fmt.Errorf("capability %q: input %q declares Required and a Default; a required input "+
				"with a default is never missing, since the default fills it before the host looks — "+
				"drop one", c.ID, f.Name)
		}
		if f.Name == c.Scope {
			// A scope is a record's name, and a record's name is written down
			// everywhere a grant is: into the parked consent request, into
			// the grant file, onto `rta grant list`, and into the completion
			// `rta grant revoke <tab>` builds from held scopes. A credential
			// cannot survive that — and it cannot *work* there either, since
			// a value that differs on every call names a grant covering
			// exactly one call, which has already happened by the time
			// anybody could issue it. vault.wrap.get declared Scope on its
			// wrapping token and got both halves: the live token on disk,
			// and a grant nobody could reuse.
			if f.Type.Sensitive() {
				return fmt.Errorf("capability %q: scope %q is a %s; a scope is written to the grant "+
					"file, printed by `rta grant list` and offered as a completion, and a credential "+
					"that differs on every call names a grant covering one call that has already "+
					"happened — scope on the record being acted on, or declare no Scope and let the "+
					"grant cover the capability", c.ID, f.Name, f.Type)
			}
			scoped = true
		}
	}
	// A Scope naming no input is not a harmless typo: grants would silently
	// stop narrowing to a record and start covering the whole capability.
	if !scoped {
		return fmt.Errorf("capability %q: scope %q names no input", c.ID, c.Scope)
	}
	if err := checkScopeAlso(c); err != nil {
		return err
	}
	// The other direction of the same mistake, caught one step earlier: a
	// gated capability that never declares a Scope at all, when one of its
	// own inputs plainly could be one. Every grant issued against it then
	// covers the whole capability with no way to narrow it — a namespace
	// wide open the moment nobody notices the Scope line was never added.
	// A field only counts as a candidate if a grant could actually be
	// checked against it: caller-supplied (Required, so it is never
	// missing), not Local (a field the host itself resolves is not a
	// record the caller named), and not a credential (Scope on a Secret is
	// refused above for the same reason wrapping-token above opts out —
	// authors who deliberately have nothing to scope on, like
	// vault.wrap.set/get wrapping arbitrary caller data rather than acting
	// on an existing record, say so in a comment instead).
	if c.NeedsGrant && c.Scope == "" {
		for _, f := range c.Inputs {
			if f.Required && !f.Local && !f.Type.Sensitive() {
				return fmt.Errorf("capability %q: NeedsGrant with no Scope, but input %q looks like "+
					"the record this call names; declare Scope: %q or, if nothing here should ever "+
					"be narrowed, say why in a comment", c.ID, f.Name, f.Name)
			}
		}
	}
	if err := checkEndpoints(c); err != nil {
		return err
	}
	if err := checkArguments(c); err != nil {
		return err
	}
	return checkExamples(c)
}

// keywordRe is a search word: one lowercase word, digits and inner hyphens
// allowed ("to-do" is a word a person types). Anything else is a phrase or a
// sentence, and search tokenises its query into words, so a phrase here could
// only ever match by accident.
var keywordRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// checkKeywords holds a capability's search words to being words.
func checkKeywords(c Capability) error {
	if len(c.Keywords) > maxKeywords {
		return fmt.Errorf("capability %q declares %d keywords, want at most %d; a keyword list is for "+
			"the handful of words people search by that the ID and summary lack", c.ID, len(c.Keywords), maxKeywords)
	}
	seen := map[string]bool{}
	for _, k := range c.Keywords {
		switch {
		case !keywordRe.MatchString(k):
			return fmt.Errorf("capability %q: keyword %q must be one lowercase word, [a-z0-9-]; search "+
				"matches the words of a query, so a phrase here would never be found", c.ID, k)
		case len(k) > maxKeyword:
			return fmt.Errorf("capability %q: keyword %q is %d characters, want at most %d",
				c.ID, k, len(k), maxKeyword)
		case seen[k]:
			return fmt.Errorf("capability %q: keyword %q is declared twice", c.ID, k)
		}
		seen[k] = true
	}
	return nil
}

// checkTitle holds a title to being one short line a screen can draw beside
// the ID. Every control and format character is refused, and not only the ones
// checkText takes out of prose: a title is a few words of a name, so a joiner
// or a soft hyphen has no work to do in one. The refusals are coded, so that
// whoever reads one can tell which rule it was without reading its sentence.
func checkTitle(c Capability) error {
	title := c.Title
	refuse := func(code, format string, args ...any) error {
		return view.Errorf(code, "capability %q: title %+q "+format, append([]any{c.ID, title}, args...)...)
	}
	switch {
	case strings.ContainsAny(title, "\n\r\u2028\u2029"):
		return refuse("plugin.title.lines", "must be one line, since it heads a tile")
	case utf8.RuneCountInString(title) > maxTitle:
		return refuse("plugin.title.long", "is %d characters, want at most %d",
			utf8.RuneCountInString(title), maxTitle)
	case strings.ContainsFunc(title, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }):
		return refuse("plugin.title.character", "holds a control or format character, which a screen "+
			"would act on or not show")
	case strings.TrimSpace(title) != title:
		return refuse("plugin.title.space", "has a space at its start or end; the head puts its own")
	}
	return nil
}

// checkReveals couples a reveal to the gate that already exists, so that
// declaring one cannot be a way around it.
//
// Not Read: handing back the value another view withholds is the sensitive
// act, and a Read capability is the class that needs nobody's say-so — the
// bridge would run it for any registered agent with no grant. And one of the
// two ways a capability is kept from a caller who has not been given leave: a
// HumanOnly capability is never a tool, and the rest need a grant, narrowed by
// a Scope to the record the value belongs to. Without the Scope a grant on the
// reveal covers every record it can reach, which is the "read the staging
// token" that turns out to mean "read every secret I own" that Scope exists
// to prevent, and the NeedsGrant check below would only have found it when an
// input happened to look like a record. Destructive implies a grant on the
// host's side, but the declaration says so itself: what a reader of this file
// sees is what the host enforces.
func checkReveals(c Capability) error {
	if !c.Reveals {
		return nil
	}
	if c.Safety == Read {
		return fmt.Errorf("capability %q: declares Reveals and is %s; returning the value another view "+
			"withholds is not a read — declare it %s or %s, so a caller needs a grant for it",
			c.ID, Read, Write, Destructive)
	}
	if !c.HumanOnly && (!c.NeedsGrant || c.Scope == "") {
		return fmt.Errorf("capability %q: declares Reveals without a gate that names the record — "+
			"declare NeedsGrant with a Scope (the input naming what is revealed), or HumanOnly if only the "+
			"person at the terminal may see it", c.ID)
	}
	return nil
}

// checkArguments refuses a list argument the command line does not end on.
// The CLI binds a Repeatable positional to every argument after its slot, so
// an argument after it in Arguments' order is one nothing typed ever reaches:
// it loaded, the usage line drew its slot, and the value always went to the
// list. The order is Arguments', not the declaration's — required before
// optional — so a required list beside any optional argument is refused too,
// wherever each is declared. Only the CLI takes arguments by place; every
// other surface names each input, so a flag is the way out.
func checkArguments(c Capability) error {
	args := c.Arguments()
	for i, f := range args {
		if f.Type.Repeatable() && i < len(args)-1 {
			return fmt.Errorf("capability %q: input %q is a list argument, which takes every argument after it "+
				"on the command line, so %q after it could never be given — make %q a flag, or %q the last "+
				"argument (required ones come first, then the optional ones)",
				c.ID, f.Name, args[i+1].Name, args[i+1].Name, f.Name)
		}
	}
	return nil
}

// checkScopeAlso holds each of ScopeAlso's names to what Scope is held to: it
// names a declared input, and not a credential. A name that dangles is the
// same silent widening a dangling Scope is — the record it was meant to put
// in front of a grant is never read — and one that repeats Scope, or itself,
// is a declaration that has not said what it meant. With no Scope there is
// no record for these to add to, and a grant would stay unable to narrow to
// the one the call acts on.
func checkScopeAlso(c Capability) error {
	if len(c.ScopeAlso) == 0 {
		return nil
	}
	if c.Scope == "" {
		return fmt.Errorf("capability %q: ScopeAlso %v with no Scope; declare the record the call acts on "+
			"as Scope first", c.ID, c.ScopeAlso)
	}
	seen := map[string]bool{c.Scope: true}
	for _, name := range c.ScopeAlso {
		if seen[name] {
			return fmt.Errorf("capability %q: ScopeAlso names %q twice, counting Scope", c.ID, name)
		}
		seen[name] = true
		i := slices.IndexFunc(c.Inputs, func(f Field) bool { return f.Name == name })
		if i < 0 {
			return fmt.Errorf("capability %q: ScopeAlso %q names no input", c.ID, name)
		}
		if f := c.Inputs[i]; f.Type.Sensitive() {
			return fmt.Errorf("capability %q: ScopeAlso %q is a %s; a scope is written to the grant file "+
				"and printed by `rta grant list`, which a credential cannot be", c.ID, name, f.Type)
		}
	}
	return nil
}

// checkEndpoints enforces the two rules that are about the set of endpoint
// inputs rather than any one of them.
//
// Both are refusals at registration rather than surprises at dial time,
// because the thing that goes wrong is *where a call goes*, and the operator
// who would have to diagnose it is holding a connection error that names
// nothing. A plugin declaring these wrongly is a bug in the plugin, and it is
// found by loading it.
func checkEndpoints(c Capability) error {
	claimed := map[EndpointRole]string{}
	for _, f := range c.Inputs {
		if f.Endpoint == EndpointNone {
			continue
		}
		// Two inputs claiming one role has no defensible reading: the host
		// would fill whichever it walked into first, so the capability's
		// behaviour would depend on declaration order.
		if first, dup := claimed[f.Endpoint]; dup {
			return fmt.Errorf("capability %q: inputs %q and %q both take the %s endpoint role; "+
				"at most one input may take each", c.ID, first, f.Name, f.Endpoint)
		}
		claimed[f.Endpoint] = f.Name
	}
	// Half an address is not a connection. A plugin declaring only the host
	// would be pointed at 127.0.0.1 on whatever port its own default names —
	// which is a live port on the operator's machine often enough to connect
	// to the wrong thing rather than fail.
	host, hasHost := claimed[EndpointHost]
	port, hasPort := claimed[EndpointPort]
	if hasHost != hasPort {
		have, missing := host, "port"
		if hasPort {
			have, missing = port, "host"
		}
		return fmt.Errorf("capability %q: input %q takes an endpoint role but no input takes %s; "+
			"a tunnel fills an address, and half of one would point the call at %s on this machine "+
			"— declare both, or use the address role for a single input holding host:port",
			c.ID, have, missing, map[bool]string{true: "the plugin's default port", false: "127.0.0.1"}[hasHost])
	}
	return nil
}

// checkWidens holds a Widens declaration to what the host can act on: a Bool
// naming another input of the same capability.
//
// Each rule is one a call would otherwise break in silence. A Widens that
// names nothing is a fence the author believes is closed and no call ever
// consults — the failure Field.Widens exists to remove, so it is refused where
// the author is. One that names itself would read "this switch widens this
// switch". And one on anything but a Bool describes a value rather than a
// switch: a number or a name that widens another input is a second input to
// pin, which is what a fence on it already does, and Widens would then refuse
// calls on a value the fence could have checked.
func checkWidens(c Capability, f Field) error {
	if f.Widens == "" {
		return nil
	}
	if f.Type != Bool {
		return fmt.Errorf("capability %q: input %q declares Widens but is a %s; "+
			"only a Bool switch widens another input — a value is fenced as itself",
			c.ID, f.Name, f.Type)
	}
	if f.Widens == f.Name {
		return fmt.Errorf("capability %q: input %q is declared to widen itself", c.ID, f.Name)
	}
	if !slices.ContainsFunc(c.Inputs, func(o Field) bool { return o.Name == f.Widens }) {
		return fmt.Errorf("capability %q: input %q is declared to widen %q, which it does not declare",
			c.ID, f.Name, f.Widens)
	}
	return nil
}

// checkBounds rejects a Min/Max the host will never enforce.
//
// The field exists because "remember to clamp" is not a rule a third-party
// author can be expected to follow — `net ping --timeout 0` reached
// time.NewTicker(0) inside a library goroutine and took the process down, and
// over MCP that is one schema-valid call from an unprivileged agent killing
// `rta mcp serve` for every tool attached to it. A bound that is declared and
// silently not applied is worse than no bound at all: the author believes the
// input is checked and stops checking, and nothing anywhere says otherwise.
//
// Three ways to declare one that does nothing, all of them quiet:
//
//   - A non-numeric value. CheckInputs reads Min through toInt/toFloat, which
//     return not-ok for a string, so `Min: "1"` means "no minimum" — and the
//     MCP bridge publishes it as the JSON Schema "minimum" keyword regardless,
//     where a string is not a legal value, so the tool schema every connected
//     agent reads is malformed as well.
//   - A bound on a type the host does not check. Only Int and Float are, so
//     a Min on a string is a promise nothing made.
//   - Min above Max, which no value could ever satisfy: every call refused.
//
// All three were conformance-suite findings, which meant a plugin could fail
// `sdktest` and still register and run. They belong here instead: this is the
// gate every surface goes through, and the suite reports what this returns.
func checkBounds(id string, f Field) error {
	if f.Min == nil && f.Max == nil {
		return nil
	}
	if f.Type != Int && f.Type != Float && f.Type != Duration {
		return fmt.Errorf("capability %q: input %q is %s and declares Min/Max, which apply only to %s, %s and %s",
			id, f.Name, f.Type, Int, Float, Duration)
	}
	if f.Type == Duration {
		return checkDurationBounds(id, f)
	}
	lo, loOK := toFloat(f.Min)
	hi, hiOK := toFloat(f.Max)
	if f.Min != nil && !loOK {
		return fmt.Errorf("capability %q: input %q has a non-numeric Min (%#v), which is not a bound the host can apply",
			id, f.Name, f.Min)
	}
	if f.Max != nil && !hiOK {
		return fmt.Errorf("capability %q: input %q has a non-numeric Max (%#v), which is not a bound the host can apply",
			id, f.Name, f.Max)
	}
	if loOK && hiOK && lo > hi {
		return fmt.Errorf("capability %q: input %q has Min %v above Max %v, so no value could ever be accepted",
			id, f.Name, f.Min, f.Max)
	}
	// An Int reads only whole numbers (toInt), a bound included: `Min: 0.5`
	// held a value from the operator's config to nothing, since the clamp
	// could not read it, while the range check refused anything under it —
	// a config value refused where the rule is that it is held.
	if f.Type == Int && (fractional(f.Min) || fractional(f.Max)) {
		return fmt.Errorf("capability %q: input %q is an Int with a fractional bound (Min %v, Max %v); "+
			"an Int's bounds are whole numbers", id, f.Name, f.Min, f.Max)
	}
	return nil
}

// checkDurationBounds is checkBounds for a Duration: the bounds are text with
// a unit like the value they bound, and the same three quiet failures apply — a
// bound the host cannot read (a bare number, or the time.Duration a Go author
// reaches for, which every surface would print as nanoseconds), and a Min
// above a Max.
func checkDurationBounds(id string, f Field) error {
	var lo, hi time.Duration
	var loOK, hiOK bool
	for _, b := range []struct {
		what string
		v    any
		d    *time.Duration
		ok   *bool
	}{{"Min", f.Min, &lo, &loOK}, {"Max", f.Max, &hi, &hiOK}} {
		if b.v == nil {
			continue
		}
		text, isText := b.v.(string)
		if !isText {
			return fmt.Errorf("capability %q: input %q has a %s of %#v; a %s's bounds are text with a unit, "+
				"as in %q, because that is what --help prints and the schema publishes",
				id, f.Name, b.what, b.v, Duration, "30s")
		}
		d, err := ParseDuration(text)
		if err != nil {
			return fmt.Errorf("capability %q: input %q has a %s of %q, which is not a duration (%w); %s",
				id, f.Name, b.what, text, err, durationHint)
		}
		*b.d, *b.ok = d, true
	}
	if loOK && hiOK && lo > hi {
		return fmt.Errorf("capability %q: input %q has Min %v above Max %v, so no value could ever be accepted",
			id, f.Name, f.Min, f.Max)
	}
	return nil
}

// checkPiped refuses a Piped input whose pipe could never be read, or whose
// requirement off the CLI could never be met. Piped says two things (see
// Field.Piped): the CLI reads the pipe when the input is left out, and every
// other surface requires it. Required contradicts the first, since a required
// input is never left out; a Default or a Config key fills it before the
// pipe is looked at; Local takes it off MCP, where it would be required; and
// a pipe carries text, which a number, a switch or a list of words does not read as. A
// list of credentials does, whole and as its one element (Field.Piped).
//
// Nor Options. The host holds what was piped to the set as it holds an
// argument, and `echo json | rta …` would still be refused for the line break
// echo ends with.
func checkPiped(id string, f Field) error {
	if !f.Piped {
		return nil
	}
	switch {
	case f.Required:
		return fmt.Errorf("capability %q: input %q declares Piped and Required; a required input is never "+
			"left out, so the pipe is never read — drop Required, and every surface but the CLI requires it "+
			"anyway", id, f.Name)
	case f.Default != nil || f.Config != "":
		return fmt.Errorf("capability %q: input %q declares Piped beside a Default or a Config key; either "+
			"fills the input before the pipe is read", id, f.Name)
	case f.Local:
		return fmt.Errorf("capability %q: input %q declares Piped and Local; a Piped input is required over "+
			"MCP, where a Local one is never offered", id, f.Name)
	case f.Type != String && f.Type != Text && !f.Type.Sensitive():
		return fmt.Errorf("capability %q: input %q declares Piped but is a %s; a pipe carries text, so it "+
			"fills a %s, a %s, a %s or a %s", id, f.Name, f.Type, String, Text, Secret, SecretSlice)
	case len(f.Options) > 0:
		return fmt.Errorf("capability %q: input %q declares Piped beside Options; a pipe carries free text, "+
			"line break and all, and not one of a few words — drop one of them", id, f.Name)
	}
	return nil
}

// reservedInputs are names the host owns on a capability's command line, so a
// capability may not also declare them. Each carries why, because a rule with
// no stated reason is one nobody can check and nobody dares extend.
//
// The failure mode is silence, not a collision. cobra resolves a subcommand's
// own flag before an inherited one, so an input named "dry-run" does not
// conflict with the root's persistent --dry-run: it quietly *becomes* it, and
// the host's copy is never set. `rta acme wipe --yes --dry-run` against such a
// plugin exits 0, reports success, and performs the wipe — the operator asked
// for a preview and the one flag that promised nothing would happen is the
// flag that stopped working.
//
// This map cannot derive the CLI's flag set: it lives in the SDK, which knows
// nothing about cobra or internal/app. So it is the *contract* — the host
// declares what it reserves, and internal/app is tested to stay inside it by
// TestTheCLIReservesEveryNameItOwns. That test is the only thing keeping the
// two in step, which is exactly why this map had one entry while the CLI had
// grown five more names.
//
// Single letters are deliberately absent: an input named "o" registers the
// long flag --o, and pflag keeps long names and shorthands in separate
// namespaces, so -o still reaches --output. Verified, not assumed —
// over-reserving would refuse legitimate names for a collision that does not
// happen.
var reservedInputs = map[string]string{
	"detail": "the host sets it on any surface that owns the whole screen, and Page clears it for embedded sections",
	"dry-run": "the host's promise that a write or destructive capability changed nothing; " +
		"an input of this name makes that promise unkeepable",
	"yes":      "the host's record that a human confirmed a destructive operation",
	"output":   "chooses the renderer, so shadowing it means a caller cannot ask for JSON",
	"no-color": "disables styling, which is what makes rta's output safe to pipe",
	"wide":     "draws every column of a table whole, the one way to see what a narrow terminal hid",
	"no-trunc": "wraps a table's long values where a narrow terminal cuts them, the one way to read them whole at its width",
	"columns":  "narrows every table of an answer to the columns named, in every format, the one way to choose what a table shows",
	"fail-on":  "makes what an answer found the exit status, for a job; shadowed, the job would pass on whatever it found",
	"help":     "cobra's; shadowing it makes `rta <ns> <cap> --help` unreachable",
}

// connectionFlags are the flags the host adds to a capability whose inputs a
// forward can fill, to state a connection on one command line: --kube,
// --secret and --secrets-from. Reserved where the host would own them, as
// "profile" is, and nowhere else, so that a capability with no address for a
// forward to fill keeps every name it had.
var connectionFlags = map[string]bool{"kube": true, "secret": true, "secrets-from": true}

// reservedShorts are the one-letter flags the host owns on every command, so
// an input may not also take one. The same silence as reservedInputs, with the
// same ending: cobra resolves a command's own shorthand before an inherited
// one, so an input declaring -o would quietly become `rta … -o`, and the
// person who wrote `-o json` would be handing the plugin a value for an input
// it never asked about.
//
// -v is not here: it is root's own (--version), which no capability command
// inherits, so an input taking it collides with nothing, and refusing it would
// take the natural letter for "verbose" or "invert" away from a plugin for no
// reason. internal/app holds this list against the flags a capability command
// really resolves, both ways.
var reservedShorts = map[string]string{
	"h": "cobra's --help",
	"o": "--output, which chooses the renderer",
	"y": "--yes, the host's record that a human confirmed a destructive operation",
}

// ReservedShorts lists the one-letter flags the host owns, sorted. Exported
// for the reason ReservedInputs is: the flag set lives in internal/app and the
// list lives here, and only a test holds them together.
func ReservedShorts() []string {
	out := make([]string, 0, len(reservedShorts))
	for letter := range reservedShorts {
		out = append(out, letter)
	}
	slices.Sort(out)
	return out
}

var shortRe = regexp.MustCompile(`^[A-Za-z]$`)

// checkShort holds a declared one-letter flag to being one the command line
// can give this input: a single letter, a flag at all, not the host's, and
// not another input's. taken carries the letters earlier inputs of the same
// capability claimed.
func checkShort(id string, f Field, taken map[string]string) error {
	if f.Short == "" {
		return nil
	}
	switch {
	case !shortRe.MatchString(f.Short):
		return fmt.Errorf("capability %q: input %q declares short flag %q; want one ASCII letter",
			id, f.Name, f.Short)
	case f.Positional:
		return fmt.Errorf("capability %q: input %q is positional and declares short flag -%s; a positional "+
			"input is given by its place and has no flag", id, f.Name, f.Short)
	}
	if why, reserved := reservedShorts[f.Short]; reserved {
		return fmt.Errorf("capability %q: input %q declares short flag -%s, which the host owns (%s); "+
			"choose another letter", id, f.Name, f.Short, why)
	}
	if first, dup := taken[f.Short]; dup {
		return fmt.Errorf("capability %q: inputs %q and %q both declare short flag -%s", id, first, f.Name, f.Short)
	}
	taken[f.Short] = f.Name
	return nil
}

// ReservedInputs lists the names the host owns, sorted.
//
// Exported so the CLI can be tested against it rather than expected to
// remember it: the flag set and this list live in different packages and
// neither derives from the other, so nothing but a test can hold them
// together.
func ReservedInputs() []string {
	out := make([]string, 0, len(reservedInputs))
	for name := range reservedInputs {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

// reservedNamespaces are rta's own top-level commands, so a plugin may not
// take one as its namespace.
//
// The same defect as reservedInputs, one level up, and it fails the same way:
// a namespace becomes a top-level command, so a plugin called "doctor"
// *replaces* `rta doctor` — which then prints the plugin's usage and exits 0,
// having run none of the checks an operator ran it for. The check most likely
// to reveal a hostile plugin is the one a hostile plugin can switch off, and
// nothing anywhere says it happened.
//
// RegisterFrom already refuses a namespace another *plugin* holds, which is
// why sys and kv cannot be taken. rta's own commands are not plugins and were
// protected by nothing.
//
// "help" and "completion" are cobra's rather than rta's; they are reserved
// for the same reason and kept in the same list, because the operator does
// not care whose command it is, only that it stopped working.
var reservedNamespaces = map[string]string{
	"completion": "generates the shell completion script",
	"config": "rta's own `rta config` commands — the file every profile, credential " +
		"reference and plugin section lives in; a plugin shadowing the command that " +
		"describes that file would sit exactly where an operator goes to check it",
	"dashboard": "rta's own `rta dashboard` commands, which write what the TUI runs on a " +
		"timer with no confirmation — a plugin shadowing the command that puts a tile on " +
		"the landing screen would sit where an operator decides what runs unasked",
	"doctor":  "diagnoses the installation, plugins included — the one command that must not be maskable",
	"explain": "prints what a capability takes and what it is allowed to do",
	"help":    "cobra's help command",
	"hook": "rta's own `rta hook` commands, which write into the AI CLIs' directories the hooks " +
		"those CLIs run on every tool call — a plugin shadowing the command that installs them, " +
		"or says whether they report, would sit where an operator decides what every agent runs",
	"init": "writes a starter configuration",
	"login": "says whose login a plugin may act with and asks before it is used — a plugin " +
		"shadowing the command that asks would be the one answering",
	"logout": "takes such a login back — a plugin shadowing it could answer that it had",
	"mcp":    "serves and installs the MCP server",
	"plugin": "lists, installs and scaffolds plugins",
	"policy": "reads and writes the ceiling no grant may exceed — a plugin taking this " +
		"name would shadow the command that reports whether a ceiling is in force, which is " +
		"the one answer that must not come from something an operator has not audited",
	"profile": "rta's own `rta profile` commands, and the RTA_PROFILE_* prefix a " +
		"profile-scoped credential is read from — a plugin namespace of this name could " +
		"produce a LocalEnvVar colliding with one, and would shadow the commands that " +
		"write where a connection goes and which stored entry fills its credential",
	"use": "selects which configured connection this machine's commands run against",
}

// ownVariables are the variables the host and its container's entrypoint read for
// themselves and whose names an input could be given too (LocalEnvVar), for want of a
// command of rta's that holds the namespace. What the operator says to rta with one is
// not said to a plugin. TestNoInputIsReadFromAVariableOfTheHosts finds one that is missing.
var ownVariables = []string{"RTA_ALLOW_PLUGINS", "RTA_DATA_DIR", "RTA_SYSTEM_DIR"}

// ReservedNamespaces lists the names rta's own commands hold, sorted. Exported
// for the same reason as ReservedInputs: the command tree lives in
// internal/app and this list lives here, so only a test can hold them
// together — TestTheCLIReservesEveryTopLevelCommandItOwns.
func ReservedNamespaces() []string {
	out := make([]string, 0, len(reservedNamespaces))
	for name := range reservedNamespaces {
		out = append(out, name)
	}
	slices.Sort(out)
	return out
}

// programSetting checks that r.Setting is an input the operator alone sets:
// read from config, and Local on every capability that reads it.
//
// Every capability is asked, not the first found. A key two capabilities
// read is one setting, and one of them offering it to MCP would let a
// caller choose the program for the other: the host resolves config per
// capability, but the README sentence and doctor speak for the key.
func (p Plugin) programSetting(r Program) error {
	read := false
	for _, c := range p.Capabilities {
		for _, f := range c.Inputs {
			if f.Config != r.Setting {
				continue
			}
			if !f.Local {
				return fmt.Errorf("plugin %q: runs %q in place of the %q setting, which %s offers to MCP "+
					"callers as input %q; declare it Local — which program runs is the operator's to name, "+
					"never a caller's", p.Name, r.Name, r.Setting, c.ID, f.Name)
			}
			read = true
		}
	}
	if !read {
		return fmt.Errorf("plugin %q: runs %q in place of the %q setting, which no input reads from config",
			p.Name, r.Name, r.Setting)
	}
	return nil
}
