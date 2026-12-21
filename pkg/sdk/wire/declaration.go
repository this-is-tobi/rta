package wire

import (
	"maps"
	"time"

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
// EndpointNone.
//
// **Unspecified is the safe default here, unlike FieldType's.** A type this
// host does not know had to be reported, because the branch meaning "string"
// is the default one and a plugin's secret would quietly become a string flag.
// A *role* this host does not know means only that the host will not fill that
// input from a tunnel — the input keeps its declared default and the call goes
// where it would have gone with no tunnel at all. Failing to fill is visible
// (the call reaches the plugin's default rather than the cluster) and failing
// closed here would mean refusing to load a plugin over one input the host
// merely cannot point at a forward.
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
// key would cost every capability it declares.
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
	return &rtav1.Action{
		Key:     a.Key,
		Label:   a.Label,
		Target:  a.Target,
		Source:  ActionSourceToProto(a.Source),
		Bare:    a.Bare,
		Seed:    a.Seed,
		Section: a.Section,
	}
}

// ActionFromProto decodes one. An empty seed map comes back nil so that a
// declaration round-trips equal to what its author wrote.
func ActionFromProto(a *rtav1.Action) plugin.Action {
	var seed map[string]string
	if len(a.GetSeed()) > 0 {
		seed = a.GetSeed()
	}
	return plugin.Action{
		Key:     a.GetKey(),
		Label:   a.GetLabel(),
		Target:  a.GetTarget(),
		Source:  ActionSourceFromProto(a.GetSource()),
		Bare:    a.GetBare(),
		Seed:    seed,
		Section: a.GetSection(),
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
		Name:        f.Name,
		Type:        FieldTypeToProto(f.Type),
		Help:        f.Help,
		Default:     ValueToProto(f.Default),
		Required:    f.Required,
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
		Piped:      f.Piped,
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
		Required:    f.GetRequired(),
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
		Piped:       f.GetPiped(),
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

// CapabilityToProto encodes one capability declaration.
//
// Run, Prefill and Suggest do not cross — they are what the service's methods
// are for. What crosses is whether the optional two exist, so a host knows
// whether calling them would mean anything.
func CapabilityToProto(c plugin.Capability) *rtav1.Capability {
	return &rtav1.Capability{
		Id:           c.ID,
		Summary:      c.Summary,
		Description:  c.Description,
		Safety:       SafetyToProto(c.Safety),
		Idempotent:   c.Idempotent,
		Inputs:       mapSlice(c.Inputs, FieldToProto),
		MinWidth:     int32Of(c.MinWidth),
		Detailed:     c.Detailed,
		NoPreview:    c.NoPreview,
		NeedsGrant:   c.NeedsGrant,
		Scope:        c.Scope,
		ScopeAlso:    c.ScopeAlso,
		HasPrefill:   c.Prefill != nil,
		HostSpecific: c.HostSpecific,
		HumanOnly:    c.HumanOnly,
		Reveals:      c.Reveals,
		Keywords:     c.Keywords,
		Examples:     mapSlice(c.Examples, ExampleToProto),
		Primary:      c.Primary,
		Agent:        c.Agent,
		Title:        c.Title,
		Actions:      mapSlice(c.Actions, ActionToProto),
		Toggles:      mapSlice(c.Toggles, ToggleToProto),
		Copy:         c.Copy,
		Live:         c.Live,
		Flash:        c.Flash,
		// Whole seconds: a tile's pace is minutes or hours, and a duration
		// finer than that on the wire would be precision nothing reads.
		RefreshSeconds: int64(c.Refresh / time.Second),
	}
}

// CapabilityFromProto decodes one capability declaration, without handlers.
//
// The returned Capability has a nil Run and will not pass Validate as it
// stands. That is deliberate and is the host's job: only the host has the
// connection the handler has to call over, so it attaches Run — and Prefill
// and Suggest where the declaration says they exist — and validates after.
// Returning something already runnable would mean this package holding a gRPC
// client, which is the wrong thing for a package a plugin author also links.
//
// unknown lists what this host could not interpret, by field name, with the
// capability's own safety under the empty string. It is not an error here
// because deciding what to do about it is a policy question — refuse the
// capability, refuse the whole plugin, warn — and policy belongs to the host.
// It is not silence either, which is the option that ends with a secret in a
// string flag.
func CapabilityFromProto(c *rtav1.Capability) (plugin.Capability, []string) {
	var unknown []string
	safety, ok := SafetyFromProto(c.GetSafety())
	if !ok {
		unknown = append(unknown, "")
	}
	inputs := mapSlice(c.GetInputs(), func(f *rtav1.Field) plugin.Field {
		field, ok := FieldFromProto(f)
		if !ok {
			unknown = append(unknown, f.GetName())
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
		Actions:      mapSlice(c.GetActions(), ActionFromProto),
		Toggles:      mapSlice(c.GetToggles(), ToggleFromProto),
		Copy:         c.GetCopy(),
		Live:         c.GetLive(),
		Flash:        c.GetFlash(),
		Refresh:      time.Duration(c.GetRefreshSeconds()) * time.Second,
	}, unknown
}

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
