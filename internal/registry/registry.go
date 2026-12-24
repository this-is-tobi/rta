// Package registry holds every loaded capability — built-ins and (later)
// external plugins — and is the single source of truth all renderers and the
// MCP bridge read from.
package registry

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Origin is where a plugin came from: the binary on disk and the digest of
// its bytes, or the zero value for one compiled into rta.
//
// It lives here, beside the registration it describes, because that is the
// only arrangement in which it cannot disagree with what is registered.
// Before this it was a side map built from the plugin host's process cache
// and handed separately to the MCP gate, and the two fell out of step exactly
// once, which was enough: a plugin that stayed registered while dropping out
// of the host's bookkeeping was read by the gate as a built-in, and a
// built-in's authorization carries no digest to check. The artifact binding
// was defeated not by a flaw in the check but by the check asking a
// different component what it was looking at.
//
// It is set by the caller that did the loading and cannot be declared by a
// plugin: pkg/plugin has no field for it, because a value a plugin could
// state about its own provenance is a value a plugin could state falsely.
type Origin struct {
	Path   string
	Digest string
	// Dev marks the build `rta plugin dev` made from a directory for one run.
	// It is registered for that run only, and its binary is deleted when the
	// run ends unless --keep says otherwise, so nothing an operator writes down
	// about it names something installed — a pin names a build that only a run
	// of the same directory will have again — and a hint that calls it "the
	// installed one" says what is not true of it. Like the rest of an Origin it
	// is the loader's to say and not the plugin's, and only registerDev sets it.
	Dev bool
}

// External reports whether this came from a binary on $PATH rather than from
// the rta binary the operator already chose to run.
func (o Origin) External() bool { return o.Path != "" }

// Called is the artifact as a message names the one a pin is compared with:
// the installed plugin, or for a build made for one run, the plugin that run
// built from a directory. A message that spoke of "the installed" plugin
// while a different build answered to the namespace pointed the operator at
// bytes that were not running.
func (o Origin) Called(namespace string) string {
	if o.Dev {
		return fmt.Sprintf("the %q this run built from a directory", namespace)
	}
	return fmt.Sprintf("the installed %q", namespace)
}

// Which is the pin a hint tells an operator to compare theirs with, and for a
// build made for one run, what that pin is worth: it names a build that exists
// for this run only, so it is not one to copy into a file.
func (o Origin) Which(namespace string) string {
	pin := "`" + namespace + "@" + o.Short() + "`"
	if o.Dev {
		return "this run uses " + pin + ", built from a directory for this run only"
	}
	return "the installed one is " + pin
}

// Short is the digest abbreviated for display, and for the prefix match an
// operator's `plugins.<ns>@<digest>` pin is compared against.
func (o Origin) Short() string { return ShortDigest(o.Digest) }

// ShortLen is how much of a digest a person is shown, and so how much they
// copy into a `plugins.<ns>@<digest>` pin, a profile entry or `rta plugin
// trust`. One length for every listing, since a pin is matched against what
// was shown.
const ShortLen = 12

// MinPinLen is the shortest digest prefix any match accepts as naming an
// artifact: a config section's pin, a profile entry's, a trust entry named
// for removal. Short enough to type, long enough that grinding a second
// artifact to answer to it is not something to plan around; below it, a pin
// turns "survives a rebuild without silently re-trusting a different
// artifact", pinning's whole point, back into trusting whatever answers to
// the name.
const MinPinLen = 8

// ShortDigest is a digest as a person is shown it (ShortLen), or all of it
// when it is shorter: a refusal that panicked while formatting its own
// message would be worse than what it was refusing.
func ShortDigest(digest string) string {
	if len(digest) > ShortLen {
		return digest[:ShortLen]
	}
	return digest
}

// Artifact is the digest of the binary behind a namespace, empty for a
// built-in, and known=false for a namespace this registry has never heard
// of. It is what a grant records so its authority binds to a file rather
// than to a name — see grant.Grant.Digest — and it reads the same map the
// MCP gate compares against, so the two cannot disagree about what they are
// looking at.
func (r *Registry) Artifact(namespace string) (string, bool) {
	origin, known := r.Origin(namespace)
	if !known || !origin.External() {
		return "", known
	}
	return origin.Digest, true
}

// Registry indexes plugins and their capabilities by ID.
type Registry struct {
	plugins map[string]plugin.Plugin
	origins map[string]Origin
	caps    map[string]plugin.Capability
	// refused is what the plugins declare and this rta will not run, by ID:
	// beside caps and sharing no ID with it (Refused).
	refused map[string]Refused
}

func New() *Registry {
	return &Registry{
		plugins: map[string]plugin.Plugin{},
		origins: map[string]Origin{},
		caps:    map[string]plugin.Capability{},
		refused: map[string]Refused{},
	}
}

// Register validates and adds a built-in plugin: one compiled into this
// binary, whose artifact is the rta the operator already chose to run.
//
// A setting declared to name a file a profile may read for each call
// (plugin.Field.File) is given its file by the server of a plugin's own process,
// which the wire carries the content to (pkg/sdk). A built-in runs in this one, where
// nothing writes it, and its handler would read the setting as empty: refused here
// rather than met as a connection with no CA. Here and not in RegisterFrom, which is
// also given a plugin that is only described, with no origin (`rta plugin doc`).
func (r *Registry) Register(p plugin.Plugin) error {
	for _, c := range p.Capabilities {
		for _, f := range c.Inputs {
			if f.File != plugin.FileNone {
				return fmt.Errorf("registering plugin: built-in capability %q declares that input %q names "+
					"a file a profile may read for each call, which only a plugin's own process is given",
					c.ID, f.Name)
			}
		}
	}
	return r.RegisterFrom(p, Origin{})
}

// RegisterHeld is Register for a plugin whose declaration a test has held to the same
// rules: builtin/all's, which is the same in every run of one binary, where reading
// every text of it for what forges a frame was most of what the catalogue costs a
// command. What a run decides is still asked: whether the namespace is free.
func (r *Registry) RegisterHeld(p plugin.Plugin) error {
	return r.add(p, Origin{})
}

// RegisterFrom adds a plugin loaded from somewhere, recording where.
// Namespaces are exclusive: two plugins cannot share one.
//
// Two entry points rather than one with a parameter every built-in would pass
// the zero value to, because the distinction is the point: a caller has to
// have an origin in hand to claim one, and `Register` reads as what it is.
//
// refused is the rest of what the plugin declares: the capabilities this rta
// will not run, which are not in p and are kept to be named (Refused). A
// built-in has none, since it is compiled with the contract it is read by.
func (r *Registry) RegisterFrom(p plugin.Plugin, origin Origin, refused ...Refused) error {
	if err := p.Validate(); err != nil {
		return fmt.Errorf("registering plugin: %w", err)
	}
	if err := checkRefused(p, refused); err != nil {
		return fmt.Errorf("registering plugin: %w", err)
	}
	return r.add(p, origin, refused...)
}

// add indexes a plugin whose declaration has been read (RegisterFrom, RegisterHeld).
func (r *Registry) add(p plugin.Plugin, origin Origin, refused ...Refused) error {
	if _, exists := r.plugins[p.Name]; exists {
		return fmt.Errorf("namespace %q already registered", p.Name)
	}
	// Every capability runs behind the host's check of what its inputs
	// declare — closed sets, numeric bounds — so no surface, nor a plugin's
	// own handler, has to remember to make it.
	// A copy of the slice, so the caller's declaration is left as it was.
	//
	// And what each handler returned is read as the runtime reads it
	// (plugin.Outcome), so a built-in returning a nil *view.Error as its
	// error has succeeded on every surface — each of them asks err != nil,
	// and the CLI went on to render the nil pointer it unwrapped — and one
	// whose view is an Error, a plugin's among them, has failed on each.
	caps := make([]plugin.Capability, len(p.Capabilities))
	for i, c := range p.Capabilities {
		c.Run = settled(c.ID, plugin.GuardInputs(c))
		c.Prefill = settledPrefill(c.ID, c.Prefill)
		caps[i] = c
		r.caps[c.ID] = c
	}
	p.Capabilities = caps
	r.plugins[p.Name] = p
	r.origins[p.Name] = origin
	for _, f := range refused {
		r.refused[f.Capability.ID] = f
	}
	return nil
}

// checkRefused holds what p's plugin declares and this rta will not run to the
// two things a surface asks of it: that it is under the plugin's own namespace,
// and that nothing by its ID runs. A declaration naming one ID twice, once in a
// form this rta reads, would otherwise have the capability it says is refused.
func checkRefused(p plugin.Plugin, refused []Refused) error {
	for _, f := range refused {
		id := f.Capability.ID
		if plugin.Namespace(id) != p.Name {
			return fmt.Errorf("capability %q: ID must start with plugin namespace %q", id, p.Name)
		}
		if slices.ContainsFunc(p.Capabilities, func(c plugin.Capability) bool { return c.ID == id }) {
			return fmt.Errorf("duplicate capability ID %q", id)
		}
	}
	return nil
}

// ErrBuiltIn is what RegisterOver answers for a namespace compiled into rta:
// nothing an operator installs or builds takes that one over, for a run or
// otherwise.
var ErrBuiltIn = errors.New("is built into rta")

// RegisterOver is RegisterFrom for a plugin that may take the namespace an
// installed one holds. It drops that plugin — its capabilities with it — and
// registers p in its place, and says whose origin it displaced: the zero
// Origin when the namespace was free, the installed copy's when it was not.
//
// It exists for `rta plugin dev`, which runs a directory the author named in
// the command they just typed. A refusal there read "namespace already
// registered", and an installed copy of the very plugin being written is the
// usual way to meet it: the loop the docs teach ends in `go build` onto $PATH
// and `rta plugin trust`, and the next edit-and-run was refused, with a hint
// that sent the author off to rename a plugin that is theirs.
//
// **Everything about the displaced plugin goes, and nothing of it is
// inherited.** The origin is replaced with the capabilities, in one step, so
// what is read off the registry afterwards — a profile's pin, a grant's
// digest, the MCP gate's artifact check — compares against the bytes that are
// running and not against the ones that were installed. A pin names a build,
// so a connection stated for the installed copy meets a stale pin when a
// different build answers to its namespace, which is the refusal a pin is
// for. What a registry cannot do is reach what was already resolved by
// namespace alone before this ran, and the caller owns that: the operator's
// pinned configuration is internal/pluginconf's Resolver.Without.
//
// **A built-in is never displaced.** Its namespace is compiled into the
// binary the operator chose to run, its configuration is unpinned because it
// has no separate artifact, and a plugin standing in for one would be handed
// that configuration. The answer is ErrBuiltIn, as `plugin new` refuses the
// same name.
//
// A declaration that fails Validate displaces nothing: it is checked before
// the namespace is touched, so a plugin that cannot be registered does not
// leave its namespace empty on the way to saying so.
func (r *Registry) RegisterOver(p plugin.Plugin, origin Origin, refused ...Refused) (Origin, error) {
	if err := p.Validate(); err != nil {
		return Origin{}, fmt.Errorf("registering plugin: %w", err)
	}
	if err := checkRefused(p, refused); err != nil {
		return Origin{}, fmt.Errorf("registering plugin: %w", err)
	}
	held, taken := r.origins[p.Name]
	if !taken {
		return Origin{}, r.RegisterFrom(p, origin, refused...)
	}
	if !held.External() {
		return Origin{}, fmt.Errorf("namespace %q %w", p.Name, ErrBuiltIn)
	}
	for _, c := range r.plugins[p.Name].Capabilities {
		delete(r.caps, c.ID)
	}
	for _, f := range r.RefusedBy(p.Name) {
		delete(r.refused, f.Capability.ID)
	}
	delete(r.plugins, p.Name)
	delete(r.origins, p.Name)
	return held, r.RegisterFrom(p, origin, refused...)
}

// settled is run, capability id's handler, with what it returned read through
// plugin.Outcome and a failure handed on as a surface can say it (worded).
func settled(id string, run plugin.Handler) plugin.Handler {
	if run == nil {
		return nil
	}
	return func(ctx context.Context, req plugin.Request) (view.View, error) {
		v, err := run(ctx, req)
		v, err = plugin.Outcome(req.Surface().Exits(), v, err)
		return v, worded(err, id, id+".failed")
	}
}

// settledPrefill is settled for a Prefill.
func settledPrefill(id string, prefill func(context.Context, plugin.Request) (map[string]any, error),
) func(context.Context, plugin.Request) (map[string]any, error) {
	if prefill == nil {
		return nil
	}
	return func(ctx context.Context, req plugin.Request) (map[string]any, error) {
		values, err := prefill(ctx, req)
		return values, worded(plugin.Failure(err), id+"'s prefill", id+".prefill.failed")
	}
}

// worded is a handler's failure of what as every surface reads it: err as it
// came when it has a code and words to say — a coded Error, or any other
// error, which a surface codes under its own fallback and words by its text
// — and otherwise coded under fallback and worded (plugin.HandlerFailure),
// as the plugin process's server sends one.
//
// A built-in's &view.Error{} it never filled in reached the CLI, the TUI and
// an agent as ERROR with no code and no message after it, where the same
// handler in a plugin's process was coded and worded before it left. err is
// kept as it came wherever it says something, so what a surface asks of it
// — a cancellation, a refusal's code — is still there to ask.
func worded(err error, what, fallback string) error {
	if err == nil {
		return nil
	}
	if verr := view.AsError(err, fallback); verr != nil && verr.Code != "" && verr.Message != "" {
		return err
	}
	return plugin.HandlerFailure(err, what, fallback)
}

// Origin reports where the named plugin came from, and whether that namespace
// is registered at all.
//
// The bool is not decoration: a gate that cannot tell "built in" from "never
// heard of it" is a gate that classifies an unknown namespace as the safer of
// the two, and the safer-looking one — built in — is the one that needs no
// digest pin.
func (r *Registry) Origin(namespace string) (Origin, bool) {
	o, ok := r.origins[namespace]
	return o, ok
}

// Capability returns the capability with the given ID.
func (r *Registry) Capability(id string) (plugin.Capability, bool) {
	c, ok := r.caps[id]
	return c, ok
}

// Plugins returns all registered plugins, sorted by name.
func (r *Registry) Plugins() []plugin.Plugin {
	out := make([]plugin.Plugin, 0, len(r.plugins))
	for _, p := range r.plugins {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Capabilities returns all capabilities, sorted by ID.
func (r *Registry) Capabilities() []plugin.Capability {
	out := make([]plugin.Capability, 0, len(r.caps))
	for _, c := range r.caps {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
