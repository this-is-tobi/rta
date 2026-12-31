package plugin

import (
	"fmt"
	"io/fs"
	"os"

	"github.com/this-is-tobi/rta/pkg/view"
)

// Request is what a handler runs with, and the accessors it reads inputs
// through. Built by plugin.Resolve on every surface, so a handler cannot
// tell a typed value from a defaulted one — which is the point.

// Surface names the renderer a request arrived through.
//
// Handlers must not branch on it to change what they do — one handler
// serving every surface is the point of the whole model,
// and a capability that behaves differently in the TUI than in a pipe is a
// bug. There are two legitimate uses. Trust: a request from SurfaceMCP has
// no human in the loop, so a capability whose blast radius is "an AI agent
// reads your secret" can require that an operator authorized it first. That
// is a question of *whether* the call is allowed, not of what it returns.
// And words: a hint that names a capability or an input names it the way its
// reader reaches it — a flag at a terminal, an argument to an agent, a box
// in a form — which is what the naming helpers beside this type spell from
// it (Surface.CapabilityName, InputName and the rest). That changes how a
// sentence spells a name, never what the call does.
//
// SurfaceUnknown means a direct in-process caller (tests, embedding code),
// which is inside the trust boundary. Every renderer that can be reached
// from outside the process must stamp its surface.
type Surface string

const (
	SurfaceUnknown Surface = ""
	SurfaceCLI     Surface = "cli"
	SurfaceTUI     Surface = "tui"
	SurfaceMCP     Surface = "mcp"
	// SurfaceCompletion is a keystroke rather than a caller: the shell asking
	// what could come next while somebody is still typing the command.
	//
	// It is its own surface because of what is *not* there. Nobody is waiting
	// to answer a question — a passphrase prompt fired by the tab key would
	// hang a shell mid-command-line on a question nobody expects — and the
	// only output that can be seen is a word list. So anything that would
	// prompt, confirm, or take a visible moment must not run here, and
	// checking the surface is how that stays true without every Suggest
	// having to remember it.
	SurfaceCompletion Surface = "completion"
)

// Exits is whether a call on s ends with a status somebody reads, which the command
// line's alone does.
func (s Surface) Exits() bool { return s == SurfaceCLI }

// Tunnel is the kind of forward a call reached its server through, which the
// host opens on a profile's connection for that one call and closes when it
// ends (Request.Tunnel).
type Tunnel string

const (
	// TunnelNone is a call that reached its server directly: no profile, a
	// profile naming no coordinate, or one whose endpoint the caller named
	// themselves, which the host then connects to without a forward.
	TunnelNone Tunnel = ""
	// TunnelKube is a `kube:` coordinate's port-forward.
	TunnelKube Tunnel = "kube"
	// TunnelSSH is an `ssh:` coordinate's jump host.
	TunnelSSH Tunnel = "ssh"
)

// Request carries resolved inputs and invocation context to a handler.
type Request struct {
	values  map[string]any
	origins map[string]origin
	surface Surface
	profile string
	tunnel  Tunnel
	// tunnelStays is a tunnel that is there until the handler returns (TunnelStays).
	tunnelStays bool
	// coordinate is the host's alone (Coordinate), and trusted what the host
	// hands a plugin of what it remembers (Trusted).
	coordinate string
	trusted    [][]byte
	confine    func(field, path string) (string, *view.Error)
	links      map[string]link
	targets    func(dir, target string) string
	bounds     Bounds
	limit      int
	budget     int
	DryRun     bool
	Yes        bool

	pipedPrimary bool
	program      bool
	exact        bool
	confirm      func(card string) bool
	confirmRoom  func(card string) bool
	// temporary is the inputs whose path names a file written for this call
	// alone (Temporary).
	temporary map[string]bool
}

// link is a symbolic link a caller named, which the surface resolved before
// the handler saw the value (Request.Link).
type link struct{ path, target string }

// NewRequest builds a Request from resolved input values.
func NewRequest(values map[string]any, dryRun, yes bool) Request {
	if values == nil {
		values = map[string]any{}
	}
	return Request{values: values, DryRun: dryRun, Yes: yes}
}

// Surface reports which renderer this request came through.
func (r Request) Surface() Surface { return r.surface }

// WithSurface stamps the calling renderer on a request. Renderers call this
// once, at the boundary; handlers only ever read it.
func (r Request) WithSurface(s Surface) Request {
	r.surface = s
	return r
}

// Profile is the operator's connection profile this call came through — the
// one --profile named, `rta use` switched on, or an agent's call carried —
// or "" for none.
//
// For the answer that names the connection again once the call is over. A
// dump taken through a `kube:` profile reached its server through a forward
// on 127.0.0.1 that closed when the call did, and a restore line naming the
// address it was handed named a port nothing listens on any more: the
// profile is what reaches the same server again, as ReachArgs spells it:
//
//	args := append([]plugin.Arg{{Name: "file", Value: out, Positional: true}},
//		req.ReachArgs(plugin.Arg{Name: "host", Value: req.String("host")})...)
//	sf.Call("pg.restore", args...)
//
// with the profile given only when there is one. Given whenever there is,
// through a forward or not, since the credentials the call used may be the
// profile's and no other layer holds them; and the host and port beside it
// only when Tunnel is TunnelNone, since then they are the address the call
// reached — one the caller typed over the profile's, which a line naming the
// profile alone would send through the profile's forward instead. The values
// themselves are no guide to which case it is: a profile fills them the way
// config does, and a handler cannot tell which layer answered, which is the
// point (Resolve).
//
// A profile's name is the operator's configuration, not a secret, and it is
// the whole of what the host says about one — never its coordinate, which of
// the values it filled, or where its credentials come from.
func (r Request) Profile() string { return r.profile }

// Tunnel is the kind of forward the host opened on Profile's connection for
// this call, TunnelNone when it opened none. A handler that is about to name
// the address it connected to asks this first: through a tunnel that address
// is the host's end of a forward, gone once the call ends.
func (r Request) Tunnel() Tunnel { return r.tunnel }

// WithProfile stamps the profile a call came through and the tunnel opened on
// it. ResolveRequest stamps what its Inputs name, and the plugin process's
// server what the host sent; a tunnel without a profile is none, since the
// host opens a forward only on a profile's connection.
func (r Request) WithProfile(name string, t Tunnel) Request {
	if name == "" {
		t = TunnelNone
	}
	r.profile, r.tunnel = name, t
	return r
}

// TunnelStays reports whether the forward this call came through is there until
// the handler returns, though the call was stopped: for two seconds at most.
//
// For a handler that has something left to do at the service once it was stopped,
// as a statement a database goes on with has to be stopped there, over a
// connection of its own (context.WithoutCancel and a timeout). Where Tunnel is
// TunnelNone it connects as it did before. Through a forward it does so only where
// this is true: an rta before this one closed the forward as it stopped the call,
// and what listens on that port next is anybody's, who would be sent the password.
func (r Request) TunnelStays() bool { return r.tunnelStays }

// WithTunnelStays stamps whether the forward WithProfile named stays (TunnelStays).
// ResolveRequest says so of every one the host opens, and the plugin process's
// server says what the host sent.
func (r Request) WithTunnelStays(stays bool) Request {
	r.tunnelStays = stays && r.tunnel != TunnelNone
	return r
}

// Coordinate is the `kube:` or `ssh:` coordinate the host opened Tunnel's
// forward on, scheme and all, as the profile states it — `kube:homelab/vault/
// svc/vault:8200` — and "" for a call that went through none.
//
// **The host's own, never a plugin's.** The plugin is told the profile's name
// and the kind of forward, and never the coordinate (Profile): no field of
// the wire carries it, so in a plugin's process this is always "". The host
// reads it for the one thing the forward's address cannot say: which server
// the call reached, which through a forward is the coordinate and not
// 127.0.0.1 and a port that changes every call — the server a certificate
// trusted on first use is remembered for (internal/tlstrust).
func (r Request) Coordinate() string { return r.coordinate }

// Trusted is the certificates the operator trusted for the server this call
// reaches, DER, as it presented them on first use; nil for a server nothing
// was trusted for. Service.TLS reads it into the tls.Config it plans, and
// Service.Refusal into the refusal of a server presenting anything else.
//
// Filled by the host from what it remembers, never from a value a caller or
// a configuration file states: no input names it, so nothing a call carries
// can widen what it trusts.
func (r Request) Trusted() [][]byte { return r.trusted }

// WithTrusted stamps the certificates trusted for the server this call
// reaches (Trusted): the host does, per call, from what it remembers, and a
// plugin process's server does from what the host sent.
func (r Request) WithTrusted(chain [][]byte) Request {
	r.trusted = chain
	return r
}

// Temporary reports whether the file the input name gives the path of was
// written for this call alone, from what the host read for it (FileContent):
// a CA the operator's profile reads from a cluster's Secret. The file is gone
// once the call returns, so an answer that hands its reader a call to make
// next leaves the input out of it rather than give a path that names nothing
// by then. The profile the call ran under fills it again, from where it is
// kept, and that is how a call made next reaches the same server.
func (r Request) Temporary(name string) bool { return r.temporary[name] }

// WithTemporary stamps names as inputs holding the path of a file written for
// this call alone (Temporary). A plugin process's server does, for each value
// the host sent as the content of a file.
func (r Request) WithTemporary(names ...string) Request {
	marked := make(map[string]bool, len(r.temporary)+len(names))
	for k := range r.temporary {
		marked[k] = true
	}
	for _, n := range names {
		marked[n] = true
	}
	r.temporary = marked
	return r
}

// WithConfinement stamps the host's bound on what this call may open. A
// surface that confines paths calls it once, at the boundary, beside
// WithSurface.
func (r Request) WithConfinement(check func(field, path string) (string, *view.Error)) Request {
	r.confine = check
	return r
}

// Confine checks a path the handler *derived* rather than received, and
// returns the form it should open.
//
// The boundary can only check the strings a caller sent. A handler that turns
// one of them into a different path leaves that check behind, and nothing
// downstream knows the derivation happened: builtin/git receives a directory
// inside an allowed root and walks *upward* from it looking for the repository
// that directory belongs to, which is the right behaviour for a person in a
// subdirectory and an escape for an agent — root `~/work/project` with no
// repository in it, and a `.git` two levels up in `~`, means `git.diff`
// returns the contents of files the root was drawn to exclude. The handler is
// the only place that knows a second path exists, so it is the place that has
// to ask.
//
// An unconfined request — every surface with a person behind it, and every
// direct in-process caller — allows everything and returns the path unchanged,
// so a handler may call this unconditionally.
//
// **In a plugin's own process over MCP it refuses every path.** The host
// judges the paths a call names before the call crosses the plugin-host
// wire, and the roots do not cross with it, so nothing on the plugin's side
// can judge a path derived from one (pkg/sdk's refuseDerived). Nor does a
// plugin's sandbox bound it: on Linux a plugin runs unconfined, and on macOS
// its sandbox denies rta's own files and the credential directories and
// knows nothing of the roots. A plugin that opens a derived path without
// asking is bounded by that sandbox alone.
func (r Request) Confine(field, path string) (string, *view.Error) {
	if r.confine == nil {
		return path, nil
	}
	return r.confine(field, path)
}

// WithLink records that the path the caller gave for field was a symbolic
// link at path holding target, which the surface resolved before handing
// the handler the value. A surface that substitutes what it judged for what
// it was given calls it at the boundary, beside WithConfinement.
func (r Request) WithLink(field, path, target string) Request {
	links := make(map[string]link, len(r.links)+1)
	for k, l := range r.links {
		links[k] = l
	}
	links[field] = link{path: path, target: target}
	r.links = links
	return r
}

// Link reports whether the path the caller gave for field was a symbolic
// link the surface resolved before the handler saw it: where the link is,
// and what it holds.
//
// For the handler whose answer is about the name rather than the file behind
// it. The MCP bridge hands a handler the path its guard judged, symlinks
// resolved (checkPaths says why), and that is the one to open; but a
// resolv.conf that is a link into /run is how systemd-resolved says it owns
// the file, and net.resolver.list, handed the file at the far end, told an
// agent "nothing — safe to edit" about a file the CLI rightly said gets
// overwritten. What was named is recorded here instead, for saying, never
// for opening: a link opened again leads wherever it points by then, not to
// what was judged.
//
// ok is false on a surface that hands the path over as it was given — the
// CLI and the TUI — where the handler can ask the filesystem itself, and on
// a plugin's side of the plugin-host wire, which does not carry it.
func (r Request) Link(field string) (path, target string, ok bool) {
	l, ok := r.links[field]
	return l.path, l.target, ok
}

// WithLinkTargets stamps how this surface tells what a symbolic link holds,
// for LinkTarget. A surface that confines paths calls it once, at the
// boundary, beside WithConfinement.
func (r Request) WithLinkTargets(tell func(dir, target string) string) Request {
	r.targets = tell
	return r
}

// LinkTarget is what a handler may say a symbolic link in dir holds, given
// target, the text os.Readlink read from it: that text, or a phrase that
// says the link leads outside what this caller may look at, without the
// name.
//
// For the handler that shows links it came across rather than ones it was
// given — fs.tree lists a directory's links with what each holds. Link says
// the same for a path the caller named, and the surface answers both by one
// rule: a link's text is a name, and one outside the roots is a name the
// caller may not read, whether or not the link leads back inside.
//
// An unconfined request — every surface with a person behind it, and every
// direct in-process caller — tells every target as it is, so a handler may
// call this unconditionally. In a plugin's own process over MCP it tells no
// target, for Confine's reason: whether one leads outside the roots is the
// host's to say, and the roots are not there.
func (r Request) LinkTarget(dir, target string) string {
	if r.targets == nil {
		return target
	}
	return r.targets(dir, target)
}

// Bounds is the reach a surface that confines paths gives a call, for
// opening what a path names inside it rather than by name.
//
// Judging a path and then opening it by name are two steps, and a caller
// who can write inside a root owns the moment between them: the file judged,
// or any directory above it, can be swapped for a symbolic link out before
// the open follows the name. No amount of judging closes that, because the
// judgement is over before the open begins. What closes it is opening from
// the root itself — each component reached from a directory already open
// (os.Root), nothing followed that was not there when the path was judged —
// so what is read is what was judged, or nothing. builtin/internal/pathin is
// that open for the built-ins, and the only reader of this.
//
// The zero Bounds is every surface with a person behind it and every direct
// in-process caller: nothing to confine, and a path opens by name. It is
// also what a plugin's own process has over MCP, since an *os.Root of the
// host's does not cross the plugin-host wire: a plugin opens by name the
// path the host judged, and a caller who can write inside a root can swap it
// for a link between the two, which nothing on either side sees.
type Bounds struct {
	// Root judges path as the surface judges any path it is given, and
	// returns the root it lies under, opened, and where it lies in it,
	// symbolic links resolved: a relative path through real directories,
	// "." for the root itself. The caller closes the root.
	Root func(path string) (*os.Root, string, error)
	// Refuse reports why a walk may not enter or open what info describes,
	// at path, though it lies under a root — rta's own state — or nil. The
	// walk asks it at every directory and file it reaches, since a walk
	// reaches paths nobody judged, and every opener asks it again of what it
	// opened, with the open file's own Stat: rta's state is known by its
	// files' identity as well as their names, and a hard link under a root,
	// or a file of it moved onto a name already judged, is a name the rule by
	// name never sees. A call's bounds read what that identity covers once,
	// when first asked, so asking at every entry costs a lookup.
	Refuse func(path string, info fs.FileInfo) error
	// Each judges one of the many paths a call derives as Request.Confine does,
	// by the same rules and in the same words, for a call that derives one for
	// every file it shows. It finds out where rta's own state is once, for the
	// first of them, since following every link on the way to it for each cost
	// more than the judging. What leads the state elsewhere meanwhile is for the
	// next call to see, as with Refuse. nil where a surface gives a call none,
	// and Request.Confine is what judges them.
	Each func(field, path string) (string, *view.Error)
}

// WithBounds stamps the reach a surface that confines paths gives this call.
// Called once, at the boundary, beside WithConfinement.
func (r Request) WithBounds(b Bounds) Request {
	r.bounds = b
	return r
}

// WithResultLimit stamps the most a result of this call may be, in bytes, for a
// surface that hands results to something that cannot take any size. The host
// that runs a plugin holds the plugin's answer to it as it receives it, so the
// bound is on what is allocated for an answer and not only on what is shown;
// zero is no bound, which is what every call is given that did not ask.
func (r Request) WithResultLimit(bytes int) Request {
	r.limit = bytes
	return r
}

// ResultLimit is the bound WithResultLimit stamped, or 0.
func (r Request) ResultLimit() int { return r.limit }

// WithAnswerBudget stamps how much of an answer the surface hands on, in bytes of the
// JSON it is sent as. It is far less than WithResultLimit, which is what the host can
// take: this is what a reader can.
//
// The surface cuts a table or a text to it and says it did. A tree cannot be cut from
// outside, since half of one reads as a whole one, so a handler that walks something to
// answer with a tree stops at the budget itself and says what it left out. One that does
// not look has its answer refused when it is over, after all of it was walked. Not
// carried across the plugin-host wire.
func (r Request) WithAnswerBudget(bytes int) Request {
	r.budget = bytes
	return r
}

// AnswerBudget is what WithAnswerBudget stamped, or 0 for a surface that shows an
// answer of any size.
func (r Request) AnswerBudget() int { return r.budget }

// WithPipedPrimary stamps that the command line will write this call's Primary
// value to a pipe or a file, and nothing else of the answer. Called once, at the
// boundary, by the one surface that knows where its output goes.
//
// A handler that shapes its Primary value for a screen — cuts a long body to
// what can be read at a glance, lays a document out — gives it whole instead,
// because a pipe is a program's and is handed what was fetched, not a view of
// it. Not carried across the plugin-host wire: a plugin in its own process
// shapes for the screen, as it always has.
func (r Request) WithPipedPrimary() Request {
	r.pipedPrimary = true
	return r
}

// PipedPrimary is whether WithPipedPrimary was stamped.
func (r Request) PipedPrimary() bool { return r.pipedPrimary }

// WithProgramReading stamps that a program reads this call's answer: it goes to a pipe or
// a file, or in a format made for one. exact is whether that format holds every character
// of a text, as JSON does; the others are written without what a terminal acts on, a
// carriage return among it. Called once, at the boundary, by the one surface that knows
// where its output goes.
//
// A person told beside a value that part of it is not shown knows not to copy it. A program
// reads the value and never the note, so a handler whose answer is a value as it is stored
// refuses the call instead (ReadByProgram). Not carried across the plugin-host wire, as
// WithPipedPrimary is not.
func (r Request) WithProgramReading(exact bool) Request {
	r.program, r.exact = true, exact
	return r
}

// ReadByProgram is whether WithProgramReading was stamped, and with what.
func (r Request) ReadByProgram() (program, exact bool) { return r.program, r.exact }

// WithConfirmer stamps a way to put a yes-or-no question to the person running
// this call. Called once, at the boundary, by the command line, and only when
// somebody is there to answer: standard input and standard error a terminal, and
// the answer drawn for a screen rather than for a program.
//
// It is for a handler about to do something whose reach the person may not have
// read, and it is never a gate: nothing is refused because it cannot ask. --yes,
// a script, an agent's shell, the TUI, MCP and a plugin in its own process (the
// plugin-host wire does not carry it) all go on as they would have, so a handler
// asks only where CanConfirm says it can.
func (r Request) WithConfirmer(ask func(card string) bool) Request {
	r.confirm = ask
	return r
}

// WithConfirmRoom stamps a way to tell whether a card is on the person's screen whole when
// they answer. Called by the boundary that stamps WithConfirmer, which draws the card and
// alone knows how it wraps and how tall the screen is.
//
// It is for a handler whose card is as long as somebody other than the person makes it. A
// question is answered at the bottom of the screen, and what a long card pushes off the top
// is agreed to unread.
func (r Request) WithConfirmRoom(fits func(card string) bool) Request {
	r.confirmRoom = fits
	return r
}

// CanConfirm is whether WithConfirmer was stamped: whether anyone can be asked.
func (r Request) CanConfirm() bool { return r.confirm != nil }

// ConfirmFits is whether card, with the question under it, is on the screen whole. True
// where nothing says how tall the screen is, as Confirm then asks as it always did.
func (r Request) ConfirmFits(card string) bool { return r.confirmRoom == nil || r.confirmRoom(card) }

// Confirm shows card to the person and reports whether they said yes. It is false
// when nobody can be asked, which a handler tells apart with CanConfirm.
func (r Request) Confirm(card string) bool { return r.confirm != nil && r.confirm(card) }

// Bounds is the reach this call was given, the zero Bounds when it was given
// none. For the package that opens what a path names (Bounds says which);
// a handler opens through that, not through this.
func (r Request) Bounds() Bounds { return r.bounds }

// With returns a copy of r carrying values overlaid on the inputs it already
// holds. It is how a composed detail page hands its own inputs down to the
// capabilities it embeds (see Page): a section built from kv.list needs the
// unlock key the page was given, and a section built from a per-host check
// needs the host. The receiver is unchanged, so a handler cannot reshape the
// request its caller is still holding.
func (r Request) With(values map[string]any) Request {
	merged := make(map[string]any, len(r.values)+len(values))
	for k, v := range r.values {
		merged[k] = v
	}
	for k, v := range values {
		merged[k] = v
	}
	r.values = merged
	// An overlaid value is the embedding page's, not the operator's, so it
	// loses the note of where the value it replaced came from.
	if len(r.origins) > 0 {
		kept := make(map[string]origin, len(r.origins))
		for k, o := range r.origins {
			if _, over := values[k]; !over {
				kept[k] = o
			}
		}
		r.origins = kept
	}
	// And the note of a link it named: the value is no longer that path.
	if len(r.links) > 0 {
		kept := make(map[string]link, len(r.links))
		for k, l := range r.links {
			if _, over := values[k]; !over {
				kept[k] = l
			}
		}
		r.links = kept
	}
	// And of a file written for the call: the value no longer names it.
	if len(r.temporary) > 0 {
		kept := make(map[string]bool, len(r.temporary))
		for k := range r.temporary {
			if _, over := values[k]; !over {
				kept[k] = true
			}
		}
		r.temporary = kept
	}
	return r
}

// Values returns every resolved input, as a copy.
//
// The typed accessors below are what a handler wants: they name one input and
// coerce it. This is for the one caller that cannot name them — the plugin
// host, which has to put the whole request on a wire without knowing what any
// of it means. A copy rather than the map itself, for the same reason With
// returns a new Request: a handler must not be able to reshape a request its
// caller is still holding, and neither must a transport.
func (r Request) Values() map[string]any {
	out := make(map[string]any, len(r.values))
	for k, v := range r.values {
		out[k] = v
	}
	return out
}

// OperatorStated returns, by input name, the value of each Local input of c
// that the operator's own config or a profile supplied for this request, as a
// copy. Not a default, not the environment's fallback, and never anything the
// caller sent: Local inputs are refused from a remote caller, so what is left
// is where the operator pointed the connection.
//
// For the host's one reader of it, the MCP bridge, which names these values by
// what they are in an error it hands an agent: an error says where a connection
// went ("no address for db.prod.internal") for the person at the terminal, and
// an agent is not told the operator's network. A handler must not read it; it
// cannot tell which layer answered, which is the point of Resolve.
func (r Request) OperatorStated(c Capability) map[string]any {
	out := map[string]any{}
	for _, f := range c.Inputs {
		if _, stated := r.origins[f.Name]; !stated || !f.Local {
			continue
		}
		if v, ok := r.values[f.Name]; ok && v != nil {
			out[f.Name] = v
		}
	}
	return out
}

func (r Request) String(name string) string {
	v, _ := r.values[name].(string)
	return v
}

func (r Request) Int(name string) int {
	n, _ := toInt(r.values[name])
	return n
}

func (r Request) Bool(name string) bool {
	v, _ := r.values[name].(bool)
	return v
}

func (r Request) Float(name string) float64 {
	n, _ := toFloat(r.values[name])
	return n
}

// StringSlice reads a StringSlice input. A bare string is treated as one
// value rather than none: a caller passing a scalar where a list is declared
// almost always means "just this one" — --tag work is not a wordy way of
// saying no tags — and an MCP client is not schema-checked before its
// arguments reach here (the SDK's own contract makes validation the
// caller's responsibility), so a model that sends {"key": "x"} instead of
// {"key": ["x"]} is a case this has to get right, not just a style
// preference.
//
// This one behavior is now the single source of truth for what a scalar
// means in a list slot. It used to be answered twice — this accessor said
// "nothing", while internal/grant read the same raw value and said "exactly
// this one thing" — and the two answers did not agree. A per-key grant on
// kv.env, scoped to db-password, was satisfied by the string form of the
// call (the gate's reading), while the handler's nil (its own reading) took
// the "no keys named" branch and exported the entire store. Two readers of
// one untyped value must not be free to disagree about what it means.
func (r Request) StringSlice(name string) []string {
	return stringSlice(r.values[name])
}

// stringSlice is StringSlice's reading of one value, for the readers that
// hold a value rather than a Request — the input guard among them, which has
// to see a list exactly as the handler will.
func stringSlice(v any) []string {
	switch v := v.(type) {
	case []string:
		return v
	case []any:
		out := make([]string, 0, len(v))
		for _, e := range v {
			out = append(out, fmt.Sprint(e))
		}
		return out
	case string:
		if v == "" {
			return nil
		}
		return []string{v}
	}
	return nil
}
