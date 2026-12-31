package wire

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

// safeties and fieldTypes are exhaustive mappings written once and read in
// both directions. Listing them as data rather than as two switch statements
// is what makes the drift test possible: a constant added to one side and not
// the other is a missing row, and a missing row is a failing test rather than
// a value that silently decodes to the zero one.
var safeties = []struct {
	go_ plugin.Safety
	pb  rtav1.Safety
}{
	{plugin.Read, rtav1.Safety_SAFETY_READ},
	{plugin.Write, rtav1.Safety_SAFETY_WRITE},
	{plugin.Destructive, rtav1.Safety_SAFETY_DESTRUCTIVE},
}

var fieldTypes = []struct {
	go_ plugin.FieldType
	pb  rtav1.FieldType
}{
	{plugin.String, rtav1.FieldType_FIELD_TYPE_STRING},
	{plugin.Int, rtav1.FieldType_FIELD_TYPE_INT},
	{plugin.Bool, rtav1.FieldType_FIELD_TYPE_BOOL},
	{plugin.Float, rtav1.FieldType_FIELD_TYPE_FLOAT},
	{plugin.StringSlice, rtav1.FieldType_FIELD_TYPE_STRING_SLICE},
	{plugin.Text, rtav1.FieldType_FIELD_TYPE_TEXT},
	{plugin.Path, rtav1.FieldType_FIELD_TYPE_PATH},
	{plugin.Secret, rtav1.FieldType_FIELD_TYPE_SECRET},
	{plugin.SecretSlice, rtav1.FieldType_FIELD_TYPE_SECRET_SLICE},
	{plugin.Duration, rtav1.FieldType_FIELD_TYPE_DURATION},
}

var endpointRoles = []struct {
	go_ plugin.EndpointRole
	pb  rtav1.EndpointRole
}{
	{plugin.EndpointNone, rtav1.EndpointRole_ENDPOINT_ROLE_UNSPECIFIED},
	{plugin.EndpointHost, rtav1.EndpointRole_ENDPOINT_ROLE_HOST},
	{plugin.EndpointPort, rtav1.EndpointRole_ENDPOINT_ROLE_PORT},
	{plugin.EndpointAddress, rtav1.EndpointRole_ENDPOINT_ROLE_ADDRESS},
	{plugin.EndpointURL, rtav1.EndpointRole_ENDPOINT_ROLE_URL},
	{plugin.EndpointTLS, rtav1.EndpointRole_ENDPOINT_ROLE_TLS},
}

// EndpointRoleToProto encodes which part of a tunnel an input takes.
func EndpointRoleToProto(r plugin.EndpointRole) rtav1.EndpointRole {
	for _, m := range endpointRoles {
		if m.go_ == r {
			return m.pb
		}
	}
	return rtav1.EndpointRole_ENDPOINT_ROLE_UNSPECIFIED
}

// EndpointRoleFromProto decodes it, and an unrecognised role decodes to
// EndpointNone, which is not an answer to run a capability on: a role says that
// the input is a part of the address the call goes to, and a host that does not
// see that cannot tell a call somebody aimed from one they did not
// (plugin.Capability.NamesEndpoint), which is what decides the credential that
// goes with it. CapabilityFromProto reports it (unreadable).
func EndpointRoleFromProto(r rtav1.EndpointRole) plugin.EndpointRole {
	for _, m := range endpointRoles {
		if m.pb == r {
			return m.go_
		}
	}
	return plugin.EndpointNone
}

var fileKinds = []struct {
	go_ plugin.FileKind
	pb  rtav1.FileKind
}{
	{plugin.FileNone, rtav1.FileKind_FILE_KIND_UNSPECIFIED},
	{plugin.FileCertificates, rtav1.FileKind_FILE_KIND_CERTIFICATES},
}

// FileKindToProto encodes what the file a setting names holds.
func FileKindToProto(k plugin.FileKind) rtav1.FileKind {
	for _, m := range fileKinds {
		if m.go_ == k {
			return m.pb
		}
	}
	return rtav1.FileKind_FILE_KIND_UNSPECIFIED
}

// FileKindFromProto decodes it, and a kind this host does not know decodes to
// FileNone: the setting is then one the host knows nothing of, and a profile
// mapping a reference onto it is refused rather than handed over as a file it
// cannot check.
func FileKindFromProto(k rtav1.FileKind) plugin.FileKind {
	for _, m := range fileKinds {
		if m.pb == k {
			return m.go_
		}
	}
	return plugin.FileNone
}

var checkoutParts = []struct {
	go_ plugin.CheckoutPart
	pb  rtav1.CheckoutPart
}{
	{plugin.CheckoutNone, rtav1.CheckoutPart_CHECKOUT_PART_UNSPECIFIED},
	{plugin.CheckoutRepo, rtav1.CheckoutPart_CHECKOUT_PART_REPO},
}

// CheckoutPartToProto encodes what of the checkout rta works in fills an input.
func CheckoutPartToProto(p plugin.CheckoutPart) rtav1.CheckoutPart {
	for _, m := range checkoutParts {
		if m.go_ == p {
			return m.pb
		}
	}
	return rtav1.CheckoutPart_CHECKOUT_PART_UNSPECIFIED
}

// CheckoutPartFromProto decodes it, and a part this host does not know decodes
// to CheckoutNone: the input is then one the checkout never fills, which is
// what a host that cannot tell what was asked for should do.
func CheckoutPartFromProto(p rtav1.CheckoutPart) plugin.CheckoutPart {
	for _, m := range checkoutParts {
		if m.pb == p {
			return m.go_
		}
	}
	return plugin.CheckoutNone
}

var actionSources = []struct {
	go_ plugin.ActionSource
	pb  rtav1.ActionSource
}{
	{plugin.ActionNone, rtav1.ActionSource_ACTION_SOURCE_UNSPECIFIED},
	{plugin.ActionRow, rtav1.ActionSource_ACTION_SOURCE_ROW},
	{plugin.ActionSelf, rtav1.ActionSource_ACTION_SOURCE_SELF},
	{plugin.ActionNode, rtav1.ActionSource_ACTION_SOURCE_NODE},
}

// ActionSourceToProto encodes what an action acts on.
func ActionSourceToProto(s plugin.ActionSource) rtav1.ActionSource {
	for _, m := range actionSources {
		if m.go_ == s {
			return m.pb
		}
	}
	return rtav1.ActionSource_ACTION_SOURCE_UNSPECIFIED
}

// ActionSourceFromProto decodes it, and a source this host does not know
// decodes to ActionNone — the safe direction, as with EndpointRole: an
// action that seeds nothing opens the target's form and asks, which is
// visible and costs a keystroke, where refusing the whole plugin over one
// key would cost every capability it declares. It is so for a key that needs no
// source, and for no other: Validate refuses enter, bare or a seed on nothing. An
// SDK therefore sends a source added since apart (strict), where an action this
// host cannot read whole is left out.
func ActionSourceFromProto(s rtav1.ActionSource) plugin.ActionSource {
	for _, m := range actionSources {
		if m.pb == s {
			return m.go_
		}
	}
	return plugin.ActionNone
}

// ActionToProto encodes one key a result offers.
func ActionToProto(a plugin.Action) *rtav1.Action {
	seed, fromPage := a.Seed, seededFromPage(a)
	if len(fromPage) > 0 {
		seed = maps.Clone(seed)
		maps.DeleteFunc(seed, func(_, column string) bool { return column == plugin.FromPage })
	}
	return &rtav1.Action{
		Key:      a.Key,
		Label:    a.Label,
		Target:   a.Target,
		Source:   ActionSourceToProto(a.Source),
		Bare:     a.Bare,
		Seed:     seed,
		Section:  a.Section,
		Under:    a.Under,
		Confirm:  a.Confirm,
		FromPage: fromPage,
	}
}

// seededFromPage are the inputs a takes from the page (plugin.FromPage), in a field of
// their own on the wire: a host that reads an action whole or not at all takes a word it
// does not know for the name of a column, and offers a key no row can answer.
func seededFromPage(a plugin.Action) []string {
	var out []string
	for _, input := range slices.Sorted(maps.Keys(a.Seed)) {
		if a.Seed[input] == plugin.FromPage {
			out = append(out, input)
		}
	}
	return out
}

// strict reports whether a says something an rta built before it was sayable would
// read past, and offer another key for: a source it has no name for, a folder its value
// is beneath, a question before it runs, or a part of its record that the page has. What an
// action says that changes what it opens or when joins this, and what is only drawn does not.
func strict(a plugin.Action) bool {
	return a.Source == plugin.ActionNode || a.Under != "" || a.Confirm || len(seededFromPage(a)) > 0
}

// actionsToProto sorts a capability's actions into those any rta may read and those
// one must read whole (Capability.strict_actions), with the place of each of those.
func actionsToProto(all []plugin.Action) (actions, whole []*rtav1.Action, places []uint32) {
	for i, a := range all {
		if strict(a) {
			whole, places = append(whole, ActionToProto(a)), append(places, uint32(i))
		} else {
			actions = append(actions, ActionToProto(a))
		}
	}
	return actions, whole, places
}

// actionsFromProto is both lists as the one an author wrote, less each strict one
// that says something this host has no name for: the key is not offered, where the
// rest of it read alone would be a key that opens something else.
func actionsFromProto(actions, whole []*rtav1.Action, places []uint32) []plugin.Action {
	var all []plugin.Action
	rest := mapSlice(actions, ActionFromProto)
	for i, a := range whole {
		if len(places) == len(whole) {
			// The others the author wrote before this one, less those that are in already.
			placed := len(actions) - len(rest)
			before := min(max(int(places[i])-i-placed, 0), len(rest))
			all, rest = append(all, rest[:before]...), rest[before:]
		}
		if unread("", a.ProtoReflect(), func(string, string) bool { return false }) {
			all = append(all, ActionFromProto(a))
		}
	}
	return append(all, rest...)
}

// ActionFromProto decodes one. An empty seed map comes back nil so that a
// declaration round-trips equal to what its author wrote.
func ActionFromProto(a *rtav1.Action) plugin.Action {
	var seed map[string]string
	if len(a.GetSeed())+len(a.GetFromPage()) > 0 {
		seed = make(map[string]string, len(a.GetSeed())+len(a.GetFromPage()))
		maps.Copy(seed, a.GetSeed())
		for _, input := range a.GetFromPage() {
			seed[input] = plugin.FromPage
		}
	}
	return plugin.Action{
		Key:     a.GetKey(),
		Label:   a.GetLabel(),
		Target:  a.GetTarget(),
		Source:  ActionSourceFromProto(a.GetSource()),
		Bare:    a.GetBare(),
		Seed:    seed,
		Section: a.GetSection(),
		Under:   a.GetUnder(),
		Confirm: a.GetConfirm(),
	}
}

// ToggleToProto encodes one filter key.
func ToggleToProto(t plugin.Toggle) *rtav1.Toggle {
	return &rtav1.Toggle{Key: t.Key, Label: t.Label, Input: t.Input}
}

// ToggleFromProto decodes one.
func ToggleFromProto(t *rtav1.Toggle) plugin.Toggle {
	return plugin.Toggle{Key: t.GetKey(), Label: t.GetLabel(), Input: t.GetInput()}
}

var surfaces = []struct {
	go_ plugin.Surface
	pb  rtav1.Surface
}{
	{plugin.SurfaceCLI, rtav1.Surface_SURFACE_CLI},
	{plugin.SurfaceTUI, rtav1.Surface_SURFACE_TUI},
	{plugin.SurfaceMCP, rtav1.Surface_SURFACE_MCP},
	{plugin.SurfaceCompletion, rtav1.Surface_SURFACE_COMPLETION},
}

// SafetyToProto encodes a safety class. An unrecognised one encodes as
// unspecified, which the far side must refuse: guessing Read for something
// nobody could name would be guessing "harmless" about the one field whose
// whole job is to say how much harm is possible.
func SafetyToProto(s plugin.Safety) rtav1.Safety {
	for _, m := range safeties {
		if m.go_ == s {
			return m.pb
		}
	}
	return rtav1.Safety_SAFETY_UNSPECIFIED
}

// SafetyFromProto decodes a safety class, reporting whether it was one this
// host knows. A caller must not substitute a default for false — see
// SafetyToProto.
func SafetyFromProto(s rtav1.Safety) (plugin.Safety, bool) {
	for _, m := range safeties {
		if m.pb == s {
			return m.go_, true
		}
	}
	return "", false
}

// FieldTypeToProto encodes an input's type.
func FieldTypeToProto(t plugin.FieldType) rtav1.FieldType {
	for _, m := range fieldTypes {
		if m.go_ == t {
			return m.pb
		}
	}
	return rtav1.FieldType_FIELD_TYPE_UNSPECIFIED
}

// FieldTypeFromProto decodes an input's type, reporting whether it was one
// this host knows.
//
// The bool is the point. Every surface switches on the type to build a flag,
// a form field and a schema property, and the branch that means "string" is
// the default one — so a type this host has never heard of, from a plugin
// built against a newer contract, would quietly become a string flag holding
// what the plugin declared as a secret. Validate rejects the zero value in Go
// for the same reason; this is that rule at the wire.
func FieldTypeFromProto(t rtav1.FieldType) (plugin.FieldType, bool) {
	for _, m := range fieldTypes {
		if m.pb == t {
			return m.go_, true
		}
	}
	return "", false
}

// SurfaceToProto encodes the renderer a request arrived through.
func SurfaceToProto(s plugin.Surface) rtav1.Surface {
	for _, m := range surfaces {
		if m.go_ == s {
			return m.pb
		}
	}
	return rtav1.Surface_SURFACE_UNSPECIFIED
}

// SurfaceFromProto decodes the calling surface.
//
// An unknown surface decodes to SurfaceUnknown rather than to a guess, and
// that is the safe direction: the only legitimate use of this field is trust,
// and every check reads "is this MCP" rather than "is this a human", so a
// surface nobody recognises fails closed on the checks that matter.
func SurfaceFromProto(s rtav1.Surface) plugin.Surface {
	for _, m := range surfaces {
		if m.pb == s {
			return m.go_
		}
	}
	return plugin.SurfaceUnknown
}

var tunnels = []struct {
	go_ plugin.Tunnel
	pb  rtav1.Tunnel
}{
	{plugin.TunnelKube, rtav1.Tunnel_TUNNEL_KUBE},
	{plugin.TunnelSSH, rtav1.Tunnel_TUNNEL_SSH},
}

// TunnelToProto encodes the forward a call reached its server through.
func TunnelToProto(t plugin.Tunnel) rtav1.Tunnel {
	for _, m := range tunnels {
		if m.go_ == t {
			return m.pb
		}
	}
	return rtav1.Tunnel_TUNNEL_UNSPECIFIED
}

// TunnelFromProto decodes the forward a call reached its server through. One
// nobody recognises decodes to none, as a host older than the field sends:
// what a plugin does with it is word a receipt, and a guess at the kind of
// forward would be a guess in that sentence.
func TunnelFromProto(t rtav1.Tunnel) plugin.Tunnel {
	for _, m := range tunnels {
		if m.pb == t {
			return m.go_
		}
	}
	return plugin.TunnelNone
}

// FieldToProto encodes one input declaration.
func FieldToProto(f plugin.Field) *rtav1.Field {
	return &rtav1.Field{
		Name:    f.Name,
		Type:    FieldTypeToProto(f.Type),
		Help:    f.Help,
		Default: ValueToProto(f.Default),
		// Beside ReadsPipe, for a host that does not know it: see the contract.
		Required:    f.Required || f.Piped,
		Positional:  f.Positional,
		Local:       f.Local,
		Remote:      f.Remote,
		With:        f.With,
		Widens:      f.Widens,
		EnvFallback: f.EnvFallback,
		Endpoint:    EndpointRoleToProto(f.Endpoint),
		File:        FileKindToProto(f.File),
		Checkout:    CheckoutPartToProto(f.Checkout),
		Config:      f.Config,
		Options:     f.Options,
		Min:         ValueToProto(f.Min),
		Max:         ValueToProto(f.Max),
		// Suggest is a function, so what crosses is that there is one. The
		// values are fetched on demand: they are information in their own
		// right — the names of somebody's secrets are worth something without
		// the values — and shipping them with the declaration would send them
		// to every caller including the ones that must never see them.
		HasSuggest: f.Suggest != nil,
		Live:       f.Live,
		ReadsPipe:  f.Piped,
		Short:      f.Short,
		Group:      f.Group,
	}
}

// FieldFromProto decodes one input declaration.
//
// It reports the unknown-type case rather than swallowing it, and does not
// attach Suggest: the host wraps HasSuggest in a function that makes the RPC,
// because only the host has the connection.
func FieldFromProto(f *rtav1.Field) (plugin.Field, bool) {
	t, ok := FieldTypeFromProto(f.GetType())
	return plugin.Field{
		Name:        f.GetName(),
		Type:        t,
		Help:        f.GetHelp(),
		Default:     ValueFromProto(f.GetDefault()),
		Required:    f.GetRequired() && !f.GetReadsPipe(),
		Positional:  f.GetPositional(),
		Local:       f.GetLocal(),
		Remote:      f.GetRemote(),
		With:        f.GetWith(),
		Widens:      f.GetWidens(),
		EnvFallback: f.GetEnvFallback(),
		Endpoint:    EndpointRoleFromProto(f.GetEndpoint()),
		File:        FileKindFromProto(f.GetFile()),
		Checkout:    CheckoutPartFromProto(f.GetCheckout()),
		Config:      f.GetConfig(),
		Options:     f.GetOptions(),
		Min:         ValueFromProto(f.GetMin()),
		Max:         ValueFromProto(f.GetMax()),
		Live:        f.GetLive(),
		Piped:       f.GetReadsPipe(),
		Short:       f.GetShort(),
		Group:       f.GetGroup(),
	}, ok
}

// ExampleToProto encodes one example call. Its values cross as a declared
// default's do, so an example reads the same on both sides of the wire.
func ExampleToProto(e plugin.Example) *rtav1.Example {
	values := make(map[string]*rtav1.Value, len(e.Inputs))
	for name, v := range e.Inputs {
		values[name] = ValueToProto(v)
	}
	return &rtav1.Example{Title: e.Title, Values: values}
}

// ExampleFromProto decodes one. An example giving no inputs comes back with
// none, nil rather than empty, so a declaration round-trips equal to what its
// author wrote.
func ExampleFromProto(e *rtav1.Example) plugin.Example {
	var inputs map[string]any
	if len(e.GetValues()) > 0 {
		inputs = make(map[string]any, len(e.GetValues()))
		for name, v := range e.GetValues() {
			inputs[name] = ValueFromProto(v)
		}
	}
	return plugin.Example{Title: e.GetTitle(), Inputs: inputs}
}

// restrictions are the fields of a declaration a host must not pass over: each
// narrows who may call the capability, what a caller may hand it, or what a host
// runs unasked, so a host that dropped one would let through a call the
// declaration says cannot be made. An input's are written after "inputs.".
//
// **One list, read on both sides.** The SDK names those a declaration sets
// (restrictionsOf), and a host refuses to run a capability naming one that is not
// here, which is how it learns of a restriction added after it was built: the
// field itself arrives as bytes under a number it has no name for, exactly as a
// new drawing hint does. Every other field is in the test beside this file, with
// what a host without it does instead, and a field in neither fails there.
var restrictions = []string{
	"needs_grant", "human_only", "scope", "scope_also", "reveals",
	// Kept off a server other machines reach, and off a dashboard that runs what
	// it shows with nobody asking.
	"host_specific", "no_preview",
	// Never taken from a remote caller, checked before the handler sees it, or
	// fenced by the profile that fences another input.
	"inputs.local", "inputs.required", "inputs.options", "inputs.min", "inputs.max", "inputs.widens",
	// The address a call goes to, which decides whether the credential
	// configured for another one goes with it.
	"inputs.endpoint",
	// A listing that reads the service.
	"inputs.live",
}

// restrictionsOf is the restrictions c makes, by name, in the order of the list.
func restrictionsOf(c *rtav1.Capability) []string {
	var out []string
	for _, name := range restrictions {
		if sets(c.ProtoReflect(), name) {
			out = append(out, name)
		}
	}
	return out
}

// sets reports whether m has the field at path, or whether any message of the
// list it opens with has the rest of it.
func sets(m protoreflect.Message, path string) bool {
	name, rest, nested := strings.Cut(path, ".")
	field := m.Descriptor().Fields().ByName(protoreflect.Name(name))
	if field == nil || !m.Has(field) {
		return false
	}
	if !nested {
		return true
	}
	items := m.Get(field).List()
	for i := range items.Len() {
		if sets(items.Get(i).Message(), rest) {
			return true
		}
	}
	return false
}

// CapabilityToProto encodes one capability declaration, naming the restrictions
// it makes (restrictions).
//
// Run, Prefill and Suggest do not cross — they are what the service's methods
// are for. What crosses is whether the optional two exist, so a host knows
// whether calling them would mean anything.
func CapabilityToProto(c plugin.Capability) *rtav1.Capability {
	pb := declared(c)
	pb.Requires = restrictionsOf(pb)
	return pb
}

// declared is c field by field, before what it requires is read off it.
func declared(c plugin.Capability) *rtav1.Capability {
	actions, whole, places := actionsToProto(c.Actions)
	return &rtav1.Capability{
		Id:            c.ID,
		Summary:       c.Summary,
		Description:   c.Description,
		Safety:        SafetyToProto(c.Safety),
		Idempotent:    c.Idempotent,
		Inputs:        mapSlice(c.Inputs, FieldToProto),
		MinWidth:      int32Of(c.MinWidth),
		Detailed:      c.Detailed,
		NoPreview:     c.NoPreview,
		NeedsGrant:    c.NeedsGrant,
		Scope:         c.Scope,
		ScopeAlso:     c.ScopeAlso,
		HasPrefill:    c.Prefill != nil,
		HostSpecific:  c.HostSpecific,
		HumanOnly:     c.HumanOnly,
		Reveals:       c.Reveals,
		Keywords:      c.Keywords,
		Examples:      mapSlice(c.Examples, ExampleToProto),
		Primary:       c.Primary,
		Agent:         c.Agent,
		Title:         c.Title,
		Actions:       actions,
		StrictActions: whole,
		StrictPlaces:  places,
		Toggles:       mapSlice(c.Toggles, ToggleToProto),
		Copy:          c.Copy,
		Live:          c.Live,
		Flash:         c.Flash,
		// Whole seconds: a tile's pace is minutes or hours, and a duration
		// finer than that on the wire would be precision nothing reads.
		RefreshSeconds: int64(c.Refresh / time.Second),
		Keep:           c.Keep,
	}
}

// CapabilityFromProto decodes one capability declaration, without handlers.
//
// The returned Capability has a nil Run and will not pass Validate as it
// stands. That is deliberate and is the host's job: only the host has the
// connection the handler has to call over, so it attaches Run — and Prefill
// and Suggest where the declaration says they exist — and validates after.
// Returning something already runnable would mean this package holding the
// connection, which is the wrong thing for a package a plugin author also links.
//
// unknown lists what c declares and this host does not know, each as a sentence
// names it after "it declares": a restriction, a safety class, the type of one
// input or a value of one of its restrictions (unreadable). Every one is a thing
// added to the contract after this host was built, and a capability with any must
// not run here. It is not an error because what becomes of the plugin's other
// capabilities is the host's to decide. It is not silence either, which is the
// option that ends with a secret in a string flag.
//
// A class or a type that was not given at all is not one of them. No newer rta
// reads that either, so it is left empty for Validate to refuse.
func CapabilityFromProto(c *rtav1.Capability) (plugin.Capability, []string) {
	var unknown []string
	for _, name := range c.GetRequires() {
		if !slices.Contains(restrictions, name) {
			unknown = append(unknown, "the restriction "+printable(name))
		}
	}
	safety, ok := SafetyFromProto(c.GetSafety())
	if !ok && c.GetSafety() != rtav1.Safety_SAFETY_UNSPECIFIED {
		unknown = append(unknown, "a safety class")
	}
	inputs := mapSlice(c.GetInputs(), func(f *rtav1.Field) plugin.Field {
		field, ok := FieldFromProto(f)
		if !ok && f.GetType() != rtav1.FieldType_FIELD_TYPE_UNSPECIFIED {
			unknown = append(unknown, "a type for its input "+printable(f.GetName()))
		}
		for _, what := range unreadable(f, field) {
			unknown = append(unknown, what+" for its input "+printable(f.GetName()))
		}
		return field
	})
	return plugin.Capability{
		ID:           c.GetId(),
		Summary:      c.GetSummary(),
		Description:  c.GetDescription(),
		Safety:       safety,
		Idempotent:   c.GetIdempotent(),
		Inputs:       inputs,
		MinWidth:     int(c.GetMinWidth()),
		Detailed:     c.GetDetailed(),
		NoPreview:    c.GetNoPreview(),
		NeedsGrant:   c.GetNeedsGrant(),
		Scope:        c.GetScope(),
		ScopeAlso:    c.GetScopeAlso(),
		HostSpecific: c.GetHostSpecific(),
		HumanOnly:    c.GetHumanOnly(),
		Reveals:      c.GetReveals(),
		Keywords:     c.GetKeywords(),
		Examples:     mapSlice(c.GetExamples(), ExampleFromProto),
		Primary:      c.GetPrimary(),
		Agent:        c.GetAgent(),
		Title:        c.GetTitle(),
		Actions:      actionsFromProto(c.GetActions(), c.GetStrictActions(), c.GetStrictPlaces()),
		Toggles:      mapSlice(c.GetToggles(), ToggleFromProto),
		Copy:         c.GetCopy(),
		Live:         c.GetLive(),
		Flash:        c.GetFlash(),
		Refresh:      time.Duration(c.GetRefreshSeconds()) * time.Second,
		Keep:         c.GetKeep(),
	}, unknown
}

// unreadable is the restrictions f makes in a value this host cannot read, as
// read decoded them: a bound of a kind of value added since, a part of the
// address added since. Each decodes to the restriction not being there. The host
// knows it by name, so requires stops nothing, and without this the call the
// bound forbids is let through by a host that was told of the bound.
func unreadable(f *rtav1.Field, read plugin.Field) []string {
	var out []string
	if f.GetMin() != nil && read.Min == nil {
		out = append(out, "a min")
	}
	if f.GetMax() != nil && read.Max == nil {
		out = append(out, "a max")
	}
	if f.GetEndpoint() != rtav1.EndpointRole_ENDPOINT_ROLE_UNSPECIFIED && read.Endpoint == plugin.EndpointNone {
		out = append(out, "an endpoint")
	}
	return out
}

// printable is a name out of a declaration no rule here has checked, quoted and
// kept to the length of a name: it goes into a sentence on a terminal.
func printable(name string) string { return fmt.Sprintf("%q", format.Clip(name, 48)) }

// PluginToProto encodes a whole declaration.
func PluginToProto(p plugin.Plugin) *rtav1.Plugin {
	return &rtav1.Plugin{
		Name:         p.Name,
		Summary:      p.Summary,
		Version:      p.Version,
		Capabilities: mapSlice(p.Capabilities, CapabilityToProto),
		Needs:        mapSlice(p.Needs, func(n plugin.Need) string { return string(n) }),
		Renamed:      maps.Clone(p.Renamed),
		Runs: mapSlice(p.Runs, func(r plugin.Program) *rtav1.Program {
			return &rtav1.Program{Name: r.Name, Setting: r.Setting}
		}),
	}
}

// PluginFromProto decodes a whole declaration, without handlers. See
// CapabilityFromProto for why, and for what unknown carries.
func PluginFromProto(p *rtav1.Plugin) (plugin.Plugin, map[string][]string) {
	var unknown map[string][]string
	caps := mapSlice(p.GetCapabilities(), func(c *rtav1.Capability) plugin.Capability {
		decoded, u := CapabilityFromProto(c)
		if len(u) > 0 {
			if unknown == nil {
				unknown = map[string][]string{}
			}
			unknown[c.GetId()] = u
		}
		return decoded
	})
	return plugin.Plugin{
		Name:         p.GetName(),
		Summary:      p.GetSummary(),
		Version:      p.GetVersion(),
		Capabilities: caps,
		// Carried across verbatim, unknown members included. Registration is
		// what refuses a need rta does not know, and it must refuse it rather
		// than find it already silently dropped here — a plugin asking for
		// something this build has never heard of is a fact the operator
		// should be told, not one the codec should tidy away.
		Needs:   mapSlice(p.GetNeeds(), func(n string) plugin.Need { return plugin.Need(n) }),
		Renamed: maps.Clone(p.GetRenamed()),
		Runs: mapSlice(p.GetRuns(), func(r *rtav1.Program) plugin.Program {
			return plugin.Program{Name: r.GetName(), Setting: r.GetSetting()}
		}),
	}, unknown
}
