package tui

import (
	"context"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	huh "charm.land/huh/v2"

	"github.com/this-is-tobi/rta/builtin/kv"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/inputgroup"
	"github.com/this-is-tobi/rta/internal/ownlogin"
	"github.com/this-is-tobi/rta/internal/pluginconf"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/recent"
	"github.com/this-is-tobi/rta/internal/render/picture"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Executing a capability: the seed a run form opens on, the pipeline a
// submitted one goes down — resolve the environment, open the forward, lay
// the layers, run the handler — and what bounds it.

// forwardCeiling bounds a run that opened a port-forward, and only such a
// run.
//
// The run's context is the forward's lifetime, but for the moment a stopped
// call has yet to stop through it what it began (profile.Dial), so whatever
// ends the context ends the hole into the operator's cluster. The running
// screen is modal to the keyboard, not to the clock — a person can leave the
// room — and an external plugin whose handler never returns (pluginhost adds
// no deadline of its own) would otherwise hold that forward open until
// somebody came back and pressed esc. This bounds how long a forward can stay
// open with nobody watching, which is a number rta can know, unlike a ceiling
// on how long a capability may run, which it cannot (see startRun). Generous,
// because it is not bounding anybody's patience: fifteen minutes is longer
// than any built-in lets a caller state and short enough that an abandoned
// forward closes within the hour.
const forwardCeiling = 15 * time.Minute

// formSeed is what a form opens showing: declared defaults, the operator's
// configuration over them, the environment named by on over that, and whatever
// the caller already had on top.
//
// plugin.Resolve rather than a second precedence rule written out here — it
// is the same layered question every surface asks, and two implementations
// of it would disagree on the day one of them was corrected. Seeding rather
// than substituting at submit time is also the better screen: an operator who
// stated a host sees db.internal in the box and can edit it, instead of an
// empty box that silently fills in with something else.
//
// Everything seeded that the caller did not give comes back marked derived —
// see capForm.derived. The caller's own values are theirs whatever the
// environment says, because Resolve gives the caller precedence and this has
// to agree with it; everything else is the form displaying a derivation, and
// a derivation handed back as a caller value outranks the layer it came from
// — which is how a box showing the plugin's default `localhost` beat the
// port-forward a `kube:` connection had just opened. Marked for every layer,
// not only the environment's: the failure is the same whichever layer the
// display came from, and the seed-time environment is not even the one the
// run uses when the picker moves.
// The third return is the environment the seed came from, which runForm needs
// twice over: a connection that tunnels fills the endpoint fields per call and
// shows its coordinate in them (forwardDisplays), and one that references
// credentials answers boxes the seed had to leave empty (environmentNotes).
func (m Model) formSeed(c plugin.Capability, defaults map[string]any, on string) (map[string]any, map[string]bool, formEnv) {
	name, filled, conn := m.profileSeed(c, on)
	cfg := m.configFor(c)
	in := cfg.inputs(profile.Hold(plugin.Inputs{
		Caller: defaults, Profile: filled, ProfileName: name,
	}, conn, c, plugin.SurfaceTUI))
	// Named and not asked for: a form is drawn on the update loop, and what the login
	// is made of is nothing it could show.
	agreed, _ := ownlogin.For(config.Load, cfg.pins, c, in)
	in.Login.Program = agreed.Program
	seed := plugin.Resolve(c, in)
	derived := map[string]bool{}
	for input := range seed {
		if _, given := defaults[input]; !given {
			derived[input] = true
		}
	}
	return seed, derived, formEnv{name: name, conn: conn, sources: plugin.Sources(c, in), server: agreed.Server}
}

// formEnv is the environment a form was seeded from: the name profileSeed
// settled on — which is not always the ref the picker shows, since an ambient
// environment resolves through profile.Ambient — and the connection behind it, with
// the layer each seeded value came from.
type formEnv struct {
	name    string
	conn    config.Connection
	sources map[string]plugin.Source
	// server is the one the login a run would act with is for, "" without one.
	server string
}

// origins says who filled each seeded box, by input name, and nothing of one the
// caller gave.
func (e formEnv) origins() map[string]string {
	out := make(map[string]string, len(e.sources))
	for input, from := range e.sources {
		if words := originWords(from); words != "" {
			out[input] = words
		}
	}
	return out
}

// settled is the seeded inputs whose value a run keeps whatever the connection
// refers to: the caller's, and what the environment itself states. A reference the
// environment maps is fetched at the run and answers over every layer below.
func (e formEnv) settled(seed map[string]any) map[string]any {
	out := map[string]any{}
	for input, from := range e.sources {
		if from.Layer == plugin.LayerCaller || from.Layer == plugin.LayerProfile {
			out[input] = seed[input]
		}
	}
	return out
}

// originWords is a layer as a form says it beside the value it gave: few words,
// since they share a row with the value.
func originWords(from plugin.Source) string {
	switch from.Layer {
	case plugin.LayerProfile:
		if from.Name == profile.AdHocName {
			return "from the ad hoc connection"
		}
		return "from " + textclean.Terminal(from.Name)
	case plugin.LayerCheckout:
		return "from the git remote"
	case plugin.LayerEnvironment:
		return "from $" + from.Name
	case plugin.LayerLogin:
		return "from " + from.Name + "'s login"
	case plugin.LayerConfig:
		return "from the config"
	case plugin.LayerDefault:
		return "default"
	}
	return ""
}

// blocked orders a run form's inputs the way a person reads them, and names the
// box that opens each block of them.
//
// The call's own inputs come first, as declared: the one or two a caller came to
// answer, which a database declares among a dozen settings (pg.table.list showed
// its schema and its limit among eleven boxes of the same look, and vault.kv.get
// opened on its optional mount with the path it needs second). Then the blocks, one
// per group, in the order each name first appears in the declaration: the call's
// own inputs that declare a group, and after them the connection — a host, a port,
// a database, how to verify the server, and the credential the environment
// supplies, each in the group it declares or the one inputgroup.Of falls back to.
// The inputs of one name are one block wherever they came from, so a call's input
// that names a group a connection input is in sits with it.
//
// A block of one box is headed too: the name says what the box is a part of, and a
// box with no heading under a column of headed ones reads as belonging to the
// block above it. An input in no group, a call's own, is under none.
//
// A connection input is one the operator's config states or the environment
// supplies (inputgroup.Connection), and an input with a default from the config that an
// agent may also give (a limit, a prefix) is the call's own: it is only in a block
// when it says so.
func blocked(c plugin.Capability, fs []plugin.Field) (ordered []plugin.Field, firsts map[string]string) {
	var (
		own     []plugin.Field
		names   []string
		members = map[string][]plugin.Field{}
	)
	join := func(name string, f plugin.Field) {
		if _, seen := members[name]; !seen {
			names = append(names, name)
		}
		members[name] = append(members[name], f)
	}
	for _, f := range fs {
		if inputgroup.Connection(c, f) {
			continue
		}
		if group := inputgroup.Of(c, f); group != "" {
			join(group, f)
		} else {
			own = append(own, f)
		}
	}
	for _, f := range fs {
		if inputgroup.Connection(c, f) {
			join(inputgroup.Of(c, f), f)
		}
	}
	if len(names) == 0 {
		return fs, nil
	}
	ordered = own
	firsts = make(map[string]string, len(names))
	for _, name := range names {
		firsts[members[name][0].Name] = name
		ordered = append(ordered, members[name]...)
	}
	return ordered, firsts
}

// runForm builds a form whose completion runs c.
//
// One constructor rather than the picker and the seed being assembled side by
// side at four call sites, because they have to agree: the fields are seeded
// from an environment and the picker at the top of the same form names it, and
// two of those built from different answers is a form that shows one
// connection and reaches another.
func (m Model) runForm(c plugin.Capability, fs []plugin.Field, defaults, base map[string]any) *capForm {
	on := m.pickedProfile(c, base)
	seed, derived, env := m.formSeed(c, defaults, on)
	shown := fs
	origins := env.origins()
	notes := environmentNotes(c, fs, env.settled(seed), env.name, env.conn)
	for input, from := range env.sources {
		// With its server, since the address is a box of the same form: typed over, it
		// is another server's, and the run goes there without this login.
		if from.Layer == plugin.LayerLogin {
			notes[input] = originWords(from) + " for " + env.server
		}
	}
	var forwarded []string
	if env.conn.Tunnelled() {
		var shows map[string]any
		shown, shows, forwarded = forwardDisplays(c, fs, defaults, env.conn)
		for _, name := range forwarded {
			v, coordinate := shows[name]
			if !coordinate {
				notes[name] = "the forward sets it"
				continue
			}
			seed[name] = v
			derived[name] = true
			delete(notes, name)
			origins[name] = originWords(plugin.Source{Layer: plugin.LayerProfile, Name: env.name})
		}
	}
	shown, firsts := blocked(c, shown)
	opts := make([]formOption, 0, 2+len(firsts))
	opts = append(opts, withEnvironment(env.name, profile.FenceOf(env.conn)), withOrigins(origins, notes))
	for field, group := range firsts {
		opts = append(opts, withSection(field, group))
	}
	cf := newCapForm(c, m.withPicker(c, shown, on, forwarded, env.conn), seed, true, base, opts...)
	cf.derived = derived
	cf.offered = fs
	if b, ok := cf.bindings[profileInput]; ok {
		cf.builtOn = *b
	}
	return cf
}

// reseedOnPickerMove rebuilds the run form on the environment the picker now
// names, the moment it moves.
//
// The picker is at the top because it changes what every other answer means
// — and until this, changing it changed nothing on screen: boxes kept the
// old environment's seeds, hidden endpoint fields stayed hidden under a pick
// that connects directly, and the derived marks were the only thing keeping
// the stale display from becoming the destination. Rebuilding through
// runForm makes the screen the truth again: seeds re-derive from the new
// environment, forwardFilled re-decides what is asked, and a live listing
// fetched under the old environment's credentials dies with the old form
// rather than being offered against the new one. What the person typed is
// exactly what survives — values() already separates their answers from
// displays — and the cursor stays in the box it is in: the picker, the first,
// where a new form begins, or the box that was clicked while the picker's
// filter was open.
func (m Model) reseedOnPickerMove() (tea.Model, tea.Cmd, bool) {
	cf := m.form
	if cf == nil || !cf.final {
		return m, nil, false
	}
	// **Only where the box named `profile` is rta's picker.** A capability no
	// profile can fill is free to declare an input of that name for itself — it
	// is the data grant.issue, grant.allow, grant.renew and grant.revoke work
	// on, and withoutPicker, pickedProfile and profilePicker already ask
	// Profilable before treating the name as theirs. Without the question here,
	// the first character typed into that box read as the picker having moved:
	// the form was rebuilt on an "environment" called `s`, the cursor went back
	// to the first field, and the rest of the word was typed into it.
	if !plugin.Profilable(cf.cap) {
		return m, nil, false
	}
	b, ok := cf.bindings[profileInput]
	if !ok || *b == cf.builtOn {
		return m, nil, false
	}
	// Nor while its filter is being typed: the option at the top of what `/pr` finds is
	// the answer, and a form built again on it would take the filter away under the rest
	// of the word.
	picker := slices.IndexFunc(cf.fields, func(f plugin.Field) bool { return f.Name == profileInput })
	if list := cf.choiceAt(picker); list != nil && list.GetFiltering() {
		return m, nil, false
	}
	// Not an environment: an entry that asks. One asks for a connection, and the
	// boxes cannot be seeded from an answer nobody has given yet, so it is
	// asked first and the form is rebuilt on what it states (adhoc.go). The
	// two others change which environments the list shows, and the form is
	// rebuilt on the new list (profiles.go).
	//
	// Asked when the entry is chosen and not when the cursor lands on it: the
	// binding is written on every move (choose), so a form that acted on the
	// landing would act on the way past, and the entry below the ad hoc one could
	// not be walked to.
	//
	// Before the state is looked at, because a form can complete on it: a
	// fast submit (ctrl+s) accepts every field at the cursor's value. That form
	// used to run with the entry as its environment and fail with "not held any
	// more".
	if cf.onEntry() {
		if !cf.choseEntry() {
			return m, nil, false
		}
		var nm tea.Model
		var cmd tea.Cmd
		if isScopePick(*b) {
			nm, cmd = m.changeEnvironmentScope(cf, *b)
		} else {
			nm, cmd = m.startAdHocForm(cf, nil)
		}
		return nm, cmd, true
	}
	if cf.form.State != huh.StateNormal {
		return m, nil, false
	}
	values := cf.values()
	at := cf.layout.focused(cf.form)
	m.form = m.runForm(cf.cap, cf.offered, withoutPicker(cf.cap, values), values)
	m.form.inherit(cf)
	m.fitForm()
	cmd := m.form.form.Init()
	if at >= 0 && at != picker {
		m.form.focusField(cf.fields[at].Name)
	}
	return m, cmd, true
}

// onEntry reports whether the environment picker stands on an entry that asks for
// something, and not on an environment.
func (cf *capForm) onEntry() bool {
	b, ok := cf.bindings[profileInput]
	return ok && plugin.Profilable(cf.cap) && (*b == adHocPickLabel || isScopePick(*b))
}

// choseEntry reports whether the picker's entry that asks has been chosen, as
// opposed to the cursor being on it: the form completed with the cursor there, or
// the cursor has moved on to the next box, which is what enter or tab on the
// picker does. An aborted form chose nothing.
//
// The move off the picker arrives a message after the key (huh's Select answers
// enter with a command that advances the focus), so a form seen right after the
// key is still on the picker and the next update is the one that sees it leave.
func (cf *capForm) choseEntry() bool {
	switch cf.form.State {
	case huh.StateCompleted:
		return true
	case huh.StateNormal:
		for i, f := range cf.fields {
			if f.Name == profileInput && i < len(cf.widgets) {
				return cf.widgets[i] != cf.form.GetFocusedField()
			}
		}
	}
	return false
}

// forwardDisplays is what the endpoint boxes show under a connection that
// tunnels: the forward's own coordinate, in the box, as a display.
//
// The forward fills host, port and the TLS switch per call, and for a while
// this dropped those boxes — an empty box is a question, and three questions
// the operator must not answer outweighed three lines of help. What that gave
// up was the override: under a coordinate that is wrong, the only way to
// reach the service was to leave the form, fix the profile, and come back.
// The boxes are back, and they show where the run is going in the profile's
// own words — `kube:homelab/databases/svc/postgres` in the host box, `5432`
// in the port box, the coordinate split at its port so nothing is shown
// twice — marked derived, so an untouched
// box is a display that values() drops and the forward answers; a box
// somebody typed over is a caller value, which Dial reads as "straight to
// where I said, no forward". A value the caller already gave keeps its
// field and its value, because Resolve gives the caller precedence and a
// winning answer must stay on screen to be seen and edited.
//
// The TLS switch is a picker and gets the note only: a picker entered
// through is choosing what it shows, so there is no display to drop.
func forwardDisplays(c plugin.Capability, fs []plugin.Field, given map[string]any, conn config.Connection) ([]plugin.Field, map[string]any, []string) {
	out := make([]plugin.Field, 0, len(fs))
	shows := map[string]any{}
	var filled []string
	port := coordinatePort(conn)
	target := tunnelCoordinate(conn)
	if port != 0 {
		target = strings.TrimSuffix(target, ":"+strconv.Itoa(port))
	}
	coordinate := conn.TunnelKey() + ":" + textclean.Setting(target)
	for _, f := range fs {
		if f.Endpoint != plugin.EndpointNone && plugin.ProfileFillable(c, f) {
			if _, ok := given[f.Name]; !ok {
				switch f.Endpoint {
				case plugin.EndpointHost, plugin.EndpointAddress, plugin.EndpointURL:
					shows[f.Name] = coordinate
				case plugin.EndpointPort:
					if port != 0 {
						shows[f.Name] = port
					}
				}
				f.Help = strings.TrimSpace(f.Help + " — filled by " + tunnelText(conn) +
					"; type over it to connect directly, without the forward")
				filled = append(filled, f.Name)
			}
		}
		out = append(out, f)
	}
	return out, shows, filled
}

// tunnelCoordinate is the profile's own spelling of the target.
func tunnelCoordinate(conn config.Connection) string {
	if conn.Kube != "" {
		return conn.Kube
	}
	return conn.SSH
}

// coordinatePort is the target port at the end of a coordinate — the
// service's port, which is what a person expects to see in the port box even
// though the forward's local port is what the call dials.
func coordinatePort(conn config.Connection) int {
	coord := tunnelCoordinate(conn)
	i := strings.LastIndexByte(coord, ':')
	if i < 0 {
		return 0
	}
	n := 0
	for _, ch := range coord[i+1:] {
		if ch < '0' || ch > '9' {
			return 0
		}
		n = n*10 + int(ch-'0')
	}
	return n
}

// statedConfig is what the operator's config states for the plugin a
// capability belongs to: the values, and the heading they were read under.
// One value from lookup to request, so no request the shell builds can carry
// the first without the second — see PluginConfig.
type statedConfig struct {
	values  map[string]any
	section string
	// withheld is the refusal of the plugin's calls when its section could
	// not be applied (PluginConfig.Withheld), nil when it was or none exists.
	withheld *view.Error
	// displaced is a run that dropped the section for another build
	// (PluginConfig.Displaced), for plugin.Inputs.HoldAmbient.
	displaced bool
	// pins is what a line of `logins:` is matched against (signed).
	pins pluginconf.Pins
}

// configFor is the operator's stated config for the plugin a capability
// belongs to.
func (m Model) configFor(c plugin.Capability) statedConfig {
	return configOf(m.pluginCfg, c)
}

// configOf is configFor for the paths that hold the resolver and no Model —
// the dashboard's refresh. By namespace off the ID, which the registry
// guarantees is the plugin that declared it.
func configOf(pc PluginConfig, c plugin.Capability) statedConfig {
	words := c.Words()
	if pc == nil || len(words) == 0 {
		return statedConfig{}
	}
	cfg := statedConfig{values: pc.For(words[0]), section: pc.Section(words[0]), displaced: pc.Displaced(words[0]), pins: pc}
	if p, withheld := pc.Withheld(words[0]); withheld {
		cfg.withheld = p.Refusal()
	}
	return cfg
}

// inputs lays the config half of a call's inputs over in: the values, the
// heading they were read under, and HoldAmbient for a run that displaced the
// section. One method for every place this package assembles a call — the run
// and its preview, a tile, a form's seed, a tab — because the half a site
// writes out by hand is the half the next site leaves out: tab completion
// carried neither HoldAmbient nor the withheld refusal beside it, so one tab
// after an upgrade sent the credential the environment exports to the
// plugin's default address, the call the run had been refusing to make.
func (cfg statedConfig) inputs(in plugin.Inputs) plugin.Inputs {
	in.Config, in.ConfigSection, in.HoldAmbient = cfg.values, cfg.section, cfg.displaced
	return in
}

// signed is inputs for a call that is about to be made, with the login its connection
// names, or the one the person agreed it acts with, or why that cannot be had. It
// starts another program, so it is for the paths off the update loop alone: a run and
// its preview, a tile, a tab. The file is read for the call and not at the start, as it
// is for a profile, so a login taken back in another terminal is taken back here.
func (cfg statedConfig) signed(ctx context.Context, conn config.Connection, c plugin.Capability, in plugin.Inputs,
) (plugin.Inputs, *view.Error) {
	in, verr := profile.WithLogin(ctx, in.ProfileName, conn, c, cfg.inputs(in))
	if verr != nil {
		return in, verr
	}
	return ownlogin.Add(ctx, config.Load, cfg.pins, c, in)
}

// runCmd executes a capability off the update loop. yes reflects an explicit
// in-TUI confirmation for destructive capabilities. The result pane owns the
// whole screen, so detail-capable capabilities are asked for their full view
// unless somebody asked for the other one.
//
// **The forward is opened here and nowhere else in this package.** conn is the
// connection resolveProfile settled on; if it names a cluster, this raises the
// port-forward for the length of this one call and closes it when the call
// ends. It happens inside the returned tea.Msg func because that runs off the
// update loop — an open costs ~54 ms against a real cluster, which is a
// visible stall if it happens on a keypress — and because "as long as the
// call" is the tunnel's whole lifetime rule, which is exactly
// the scope of this function.
//
// **And the connection's references are fetched here**, when filled is nil for
// a named environment (resolveProfile): a `kube:` Secret is a cluster round
// trip and a store held by a passphrase a second of scrypt, which on the update
// loop froze the screen before the running one was drawn, with esc unanswered
// until it came back. Here it is under the spinner and the run's own context,
// so esc ends it. Its refusal is the call's failure, a result even for a dry
// run, as it was when it was fetched before the run: there is nothing to
// confirm about a call that cannot be made.
//
// dryRun asks the capability what it would do instead of doing it, and hands
// the answer back as a previewMsg for the confirmation screen (confirm.go)
// rather than as a result: same resolution, same forward, same request shape
// with DryRun set — so what is previewed is what would run — and nothing
// remembered, because a dry run is not a choice anybody made.
func runCmd(ctx context.Context, seq int, c plugin.Capability, values map[string]any, yes bool,
	cfg statedConfig, profileName string, filled map[string]any, conn config.Connection, dryRun bool) tea.Cmd {
	return runWithRows(ctx, seq, c, values, yes, cfg, profileName, filled, conn, dryRun, paneRows{})
}

// runWithRows is runCmd for a page, which has rows of its own to ask for beside what
// values say (paneRows).
func runWithRows(ctx context.Context, seq int, c plugin.Capability, values map[string]any, yes bool,
	cfg statedConfig, profileName string, filled map[string]any, conn config.Connection, dryRun bool, rows paneRows,
) tea.Cmd {
	// What the form actually collected, before Resolve lays defaults, config
	// and the environment over it, and without the rows nobody typed.
	collected := values
	values = rows.inCall(values)
	return func() tea.Msg {
		// A plugin whose section rta could not apply does not run on its own
		// defaults instead, a dry run included: refused before anything is
		// fetched or opened, as at a terminal.
		if cfg.withheld != nil {
			if dryRun {
				return previewMsg{cap: c, err: cfg.withheld, seq: seq}
			}
			return resultMsg{cap: c, err: cfg.withheld, seq: seq}
		}
		if profileName != "" && filled == nil {
			var verr *view.Error
			if filled, verr = fillRefs(ctx, profileName, conn, c, collected); verr != nil {
				return resultMsg{cap: c, err: verr, seq: seq, unfilled: true}
			}
		}
		dialled, via, closeTunnel, verr := profile.Dial(ctx, profileName, conn, c, collected, plugin.SurfaceTUI)
		defer closeTunnel()
		if verr != nil {
			if dryRun {
				return previewMsg{cap: c, err: verr, seq: seq}
			}
			return resultMsg{cap: c, err: verr, seq: seq}
		}
		if len(dialled) > 0 {
			// A forward is open: from here the context is also its lifetime,
			// and gets the ceiling forwardCeiling explains. Derived here, at
			// the one point that knows a forward opened, rather than on every
			// run — a run with no forward has nothing to bound.
			var cancelForward context.CancelFunc
			ctx, cancelForward = context.WithTimeout(ctx, forwardCeiling)
			defer cancelForward()
			// Copied rather than written through: filled is the environment
			// bind, which is cached and shared across every run made while
			// that environment stands. Writing this call's endpoint into it
			// would leave a dead forward's address in the cache for the next
			// one, which dials a port nothing is listening on any more.
			merged := make(map[string]any, len(filled)+len(dialled))
			for k, v := range filled {
				merged[k] = v
			}
			for k, v := range dialled {
				merged[k] = v
			}
			filled = merged
		}
		// Resolve rather than "fill defaults only when nothing was given":
		// a caller who supplies one value must not lose the other defaults.
		inputs, verr := cfg.signed(ctx, conn, c, profile.Hold(plugin.Inputs{
			Caller: values, Profile: filled, ProfileName: profileName, Tunnel: via,
			Coordinate: profile.Coordinate(conn, via),
		}, conn, c, plugin.SurfaceTUI))
		if verr != nil {
			if dryRun {
				return previewMsg{cap: c, err: verr, seq: seq}
			}
			return resultMsg{cap: c, err: verr, seq: seq}
		}
		req := rows.fill(c, inputs, plugin.ResolveRequest(c, inputs, dryRun, yes).WithSurface(plugin.SurfaceTUI))
		// A default, not an override. Forcing detail on unconditionally made
		// the D toggle on kv.list dead: toggleView set detail=false, this put
		// it back to true one line later, and the handler only ever saw true.
		// The footer checkmark flipped on every press and the pane below it
		// re-rendered the identical detailed page.
		//
		// With copies: tile values are reused by refreshes, which stay compact.
		_, given := req.Values()["detail"]
		detailed := c.Detailed && !given
		if detailed {
			req = req.With(map[string]any{"detail": true})
		}
		offer := cfg.offer(c, inputs)
		start := time.Now()
		v, err := c.Run(ctx, req)
		if err == nil && detailed && !dryRun {
			v = withGlance(ctx, c, req, v)
		}
		elapsed := time.Since(start)
		if dryRun {
			var verr *view.Error
			if err != nil {
				verr = view.AsError(err, c.ID+".failed")
			}
			return previewMsg{cap: c, view: v, pictures: picture.ReadAll(v), err: verr, elapsed: elapsed, seq: seq}
		}
		if err != nil {
			return resultMsg{cap: c, elapsed: elapsed, err: view.AsError(err, c.ID+".failed"), seq: seq, via: via, offer: offer}
		}
		// Remembered after it worked, from what the form collected rather than
		// from the resolved request — see internal/recent. Tile refreshes do
		// not come through here, which is what keeps a five-second timer from
		// rewriting the file with the same values forever.
		recent.Record(plugin.SurfaceTUI, c, profileName, collected)
		return resultMsg{
			cap: c, view: v, pictures: picture.ReadAll(v), elapsed: elapsed, seq: seq, via: via,
			pageOf: pageOf(c, req), checkout: checkoutGave(c, inputs), offer: offer,
		}
	}
}

// withGlance is a detailed page with the capability's compact answer above it,
// when the page does not open with a verdict of its own.
//
// A tile is the compact answer and enter opens the detailed one, and the two are
// different pages: a tile said "warn — memory pressure" and its page opened on the
// host's name and fourteen CPU bars, with the word "pressure" nowhere on it. The
// person who pressed enter asked why the tile was amber and was told what the
// machine is called. Asking every capability to repeat its compact answer on its
// own page works for the ones that do (sys's, net's, kv's, git's and the agent's
// open with their summary, which a terminal and an agent need of them, since
// neither is given this glance) and for no plugin that did not think of it, so the
// shell does it here, for every capability, from the answer the capability already
// gives.
//
// Run again rather than taken from the tile, so the verdict and the breakdown
// under it are one moment: the tile's answer is up to a refresh old when enter
// is pressed and older at every `r`, and a page that is amber above and calm
// below would be the page contradicting itself. A second run is only free for a
// capability the dashboard may run on its own every few seconds (previewable),
// so nothing else gets one: a web audit's page is not worth a second audit.
//
// Not when the page already opens with its verdict, which is the line every
// overview leads with in a word the screen grades: those pages already say it,
// and asking for the compact answer to throw it away would cost the run — a
// second scrypt on the page of a store opened with its passphrase. And not
// when the compact answer's first line is already on the page under the same
// key, which says it twice as surely.
func withGlance(ctx context.Context, c plugin.Capability, req plugin.Request, v view.View) view.View {
	page, ok := v.(view.Sections)
	if !ok || len(page.Items) == 0 || !previewable(c) || opensWithVerdict(page) {
		return v
	}
	g, err := c.Run(ctx, req.With(map[string]any{"detail": false}))
	glance, ok := g.(view.KeyValue)
	if err != nil || !ok || len(glance.Pairs) == 0 || saysKey(page, glance.Pairs[0].Key) {
		return v
	}
	items := make([]view.Section, 0, len(page.Items)+1)
	page.Items = append(append(items, view.Section{ID: glanceSection, Title: "summary", View: glance}), page.Items...)
	return page
}

// glanceSection is the key of the section withGlance adds, named for what it
// is so that no capability's own section is mistaken for it.
const glanceSection = "glance"

// opensWithVerdict reports whether a page's first line grades: its first
// section is a key/value block whose first unmasked line has a grade, as `status  ok` is and `hostname  pear` is not.
func opensWithVerdict(page view.Sections) bool {
	kv, ok := page.Items[0].View.(view.KeyValue)
	if !ok {
		return false
	}
	for i, p := range kv.Pairs {
		if slices.Contains(kv.Redacted, p.Key) {
			continue
		}
		return kv.Grade(i) != view.GradePlain
	}
	return false
}

// saysKey reports whether any key/value section of a page has a line under key.
func saysKey(page view.Sections, key string) bool {
	for _, s := range page.Items {
		if kv, ok := s.View.(view.KeyValue); ok && slices.ContainsFunc(kv.Pairs, func(p view.Pair) bool { return p.Key == key }) {
			return true
		}
	}
	return false
}

// refreshInPlace re-runs the view under the reader without taking the
// screen away: no running state, no spinner, the result already shown stays
// until the new one lands. The run is sequenced and cancellable as startRun's,
// and its answer is marked live as well: the sequence moves on when another run
// starts, and leaving the result for the dashboard, a form or a picker starts
// none, so the sequence alone let an answer that came after the reader left
// paint the result over wherever they went (the resultMsg case).
//
// Nor is it started over one that has not come back, or beside too many that nobody
// waits for (runsOut). The tick goes on instead, and the page says so once that has
// lasted: the next one was armed only by the answer, so a refresh that never came
// back was a live page that had stopped being one without a word, and the form and
// back armed it again, over the run that was out.
func (m *Model) refreshInPlace(c plugin.Capability, values map[string]any, yes bool) tea.Cmd {
	asks, now := m.pageAsks(c, values), time.Now()
	if !m.runs.pageMay(asks, c.ID, now) {
		m.sayPageOverdue(asks, c.ID, now)
		return m.liveTick()
	}
	if m.cancelRun != nil {
		m.cancelRun()
	}
	rows := m.rowsAgain(values)
	name, filled, conn, verr := m.resolveProfile(c, rows.inCall(values))
	if verr != nil {
		// The next tick is normally scheduled from a completed run's own
		// resultMsg (tui.go), which returning nil here — no run launched —
		// means never arrives: a resolve failure on one tick used to stop a
		// live view refreshing forever, silently, until the reader left and
		// came back. Rescheduled by hand instead, so a transient failure
		// costs one missed refresh and not the rest of the session, and
		// said over what is on screen rather than put in its place: a live
		// view's own promise is that the result already shown stays until a
		// new one lands, which a resolve failure is not a reason to break on
		// top of everything else.
		m.missRefresh(verr)
		return m.liveTick()
	}
	ctx, cancel := context.WithTimeout(context.Background(), refreshTimeout)
	m.cancelRun = cancel
	m.runSeq++
	run := madeWith(m.madeAt(c, values, name),
		runWithRows(ctx, m.runSeq, c, withoutPicker(c, values), yes, m.configFor(c), name, filled, conn, false, rows))
	m.runs.started(asks, c.ID, nil, now)
	// The clock beside it is what notices that it has not come back. The answer, when
	// there is one, arms a chain of its own (liveTick), and this one is then nobody's.
	return tea.Batch(func() tea.Msg {
		msg := run()
		if r, ok := msg.(resultMsg); ok {
			r.live, r.asks, r.fired, r.rowsAsked = true, asks, now, rows
			return r
		}
		return msg
	}, m.tickIn(overdueAfter()))
}

// startRun launches a capability and puts the shell in its running state.
//
// The run gets a cancellable context and a sequence number, which is what
// makes "esc" mean something while it is in flight: a traceroute is thirty
// hops of two seconds, and a shell you cannot leave until it finishes is a
// shell that has taken your terminal hostage. Cancelling bumps the sequence,
// so the result that eventually arrives is recognised as belonging to a run
// nobody is waiting for any more, and is dropped instead of painted over
// whatever the user moved on to.
//
// Cancellable and *not* bounded, which is the CLI's contract and MCP's: a
// capability's deadline is the capability's own. This used to be
// WithTimeout(30s), and thirty seconds is shorter than several capabilities'
// own declared, host-validated budgets — net.trace's defaults are thirty
// hops times three probes times two seconds, and http.* lets a caller state
// six hundred — so the host was cutting runs off at a number the operator
// had already overruled and reporting it as "context deadline exceeded".
// Picking a bigger number does not fix that: the ceiling would have to
// exceed the largest timeout any capability lets a caller state, and with
// third-party plugins in the registry that number is not ours to know. What
// bounds a run here is what bounds it everywhere else — the capability's
// own timeout input, its own internal deadlines — plus esc, which the
// running screen advertises and which the modal keymap (runningKeys) makes
// the only way off that screen short of quitting. Two exceptions keep a
// deadline, each for a reason written where it lives: a run that opened a
// port-forward (forwardCeiling), and the refresh paths (refreshTimeout).
func (m *Model) startRun(c plugin.Capability, values map[string]any, yes bool) tea.Cmd {
	return m.startRunThen(c, values, yes, m.rowsFor(c, values), nil)
}

// startRunThen is startRun for the rows it asks for beside values, and with
// something to do once the run has worked, told which connection it went to
// (keepRun); nil for nothing, which is every run but the one a form sends. Done
// where the run is, off the update loop and before its answer is on screen, as
// the shortlists are written.
func (m *Model) startRunThen(c plugin.Capability, values map[string]any, yes bool, rows paneRows,
	then func(profileName string),
) tea.Cmd {
	// A run of anything is not the run a recorded form sent, whose record goes,
	// a credential typed into it with it: the two that do send one, a form's
	// last box and enter on its confirmation, record it again after this. Nor
	// does the page it answers on come from a name, until its caller says so.
	m.submitted, m.byName = nil, false
	if m.cancelRun != nil {
		m.cancelRun()
	}
	// The connection this run goes to. `profile` is the host's question, not
	// the capability's, so it is taken out of what reaches the handler — but
	// left in what the caller keeps, because that map is what `r` re-runs and
	// `e` reopens, and dropping the answer there would quietly aim the next
	// one at whatever happens to be switched on instead. Every run in the TUI
	// goes through here, which is what makes one extraction enough.
	name, filled, conn, verr := m.resolveProfile(c, rows.inCall(values))
	if verr != nil {
		// Surfaced as the run's own result rather than a flash, because it is
		// the answer to what the person just asked for and belongs on the same
		// screen the output would have been on.
		m.runSeq++
		m.mode = modeResult
		m.refusedInPlace(c, values)
		m.result = resultMsg{cap: c, err: verr, seq: m.runSeq, asked: askedFor(c, values), rowsAsked: rows}
		// Without this, m.result held the refusal but View() kept drawing
		// whatever renderResult last produced — the previous run's body under
		// this one's title, or a blank one on a session's first run — because
		// setting m.result is not what puts anything on screen; renderResult
		// is. formError (formflow.go) already pairs the two the same way.
		m.renderResult()
		m.viewport.GotoTop()
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	m.cancelRun = cancel
	m.runSeq++
	m.mode = modeRunning
	m.previewing = false
	run := madeWith(m.madeAt(c, values, name),
		runWithRows(ctx, m.runSeq, c, withoutPicker(c, values), yes, m.configFor(c), name, filled, conn, false, rows))
	return tea.Batch(m.spinner.Tick, func() tea.Msg {
		msg := run()
		r, ok := msg.(resultMsg)
		if !ok {
			return msg
		}
		if r.err == nil && then != nil {
			then(name)
		}
		r.rowsAsked = rows
		return r
	})
}

// resolveProfile takes the picker's answer out of values and binds it.
//
// The precedence is the CLI's: an explicit pick beats whatever is switched on,
// and picking "the base configuration" means exactly that rather than falling
// back to the switch — otherwise the one entry in the list that says "no
// profile" would be the one entry that cannot be chosen.
//
// With nothing picked, the switched-on environment applies where it covers this
// plugin and is silent elsewhere, which is Ambient's rule and the CLI's.
//
// The connection comes back alongside the values because a run against one
// naming a cluster still has to open a forward, and that happens off the update
// loop in runCmd rather than here — this function is called from Update, where
// blocking for the ~54 ms an open costs would be a visible stall on a keypress.
//
// For the same reason the values are nil for a named environment whose
// references are still to be fetched, which runCmd does: only the standing
// bind's answer, already fetched, comes back filled. What is decided here is
// what can be decided from the config file alone, which environment and
// whether its fence lets the call through, so a refusal is still answered
// before anything is fetched.
func (m Model) resolveProfile(c plugin.Capability, values map[string]any,
) (string, map[string]any, config.Connection, *view.Error) {
	name, conn, filled, verr := m.pickedConn(c, values)
	if verr != nil || name == "" {
		return name, filled, conn, verr
	}
	// Held to the connection's fence on every run, the cached bind included —
	// the cache is what the environment *is*, and the fence is about what this
	// call asks of it — and before anything is fetched or opened for it.
	if verr := profile.Fenced(name, conn, c, m.configFor(c).inputs(plugin.Inputs{
		Caller: withoutPicker(c, values),
	}), os.LookupEnv, plugin.SurfaceTUI); verr != nil {
		return "", nil, config.Connection{}, verr
	}
	return name, filled, conn, nil
}

// pickOf is what the picker among a form's values names: an environment, a
// connection stated for this session, or "" for the base configuration. picked is
// whether it was answered at all, which "" does not tell.
func pickOf(values map[string]any) (name string, picked bool) {
	if name, picked = values[profileInput].(string); name == profileNoneLabel {
		name = ""
	}
	return name, picked
}

// pickedConn answers which environment this form's values name and what its
// connection states — everything resolveProfile knows before anything is
// fetched, from the picker, the switch and the config file alone. filled is
// non-nil only when the standing bind already resolved this environment (the
// cache), in which case it is the complete answer and nothing need be
// fetched at all.
//
// Split from the fetching half so a caller can look at the connection before
// resolving its references: completeFromService refuses a coordinate, and a
// refusal that had already read a `kube:` credential would be a Secret
// access in the cluster's audit log caused by a tab that then did nothing —
// plus a stall on the update loop, for nothing.
func (m Model) pickedConn(c plugin.Capability, values map[string]any,
) (string, config.Connection, map[string]any, *view.Error) {
	var none config.Connection
	if !plugin.Profilable(c) {
		return "", none, nil, nil
	}
	name, picked := pickOf(values)
	if isAdHocPick(name) {
		return m.adHocPicked(c, name)
	}
	if !picked {
		// The selection decides, not the cached name. A deadline lapses with
		// nobody touching the keyboard and `rta use --off` happens in another
		// terminal, and m.active is only as fresh as the last refresh tick —
		// which does not run while a form is open, which is exactly where a
		// person spends the minute before pressing enter.
		live := profile.Active()
		// Read once. Two calls each parse the config file and stat the
		// credential store, and — the reason it matters rather than being
		// merely wasteful — the file can change between them: the branch would
		// be entered on the first answer and index a nil map on the second,
		// yielding "not covered", which sends the command to the plugin's base
		// connection while the header says staging. Silently running somewhere
		// else is the failure this whole path exists to prevent.
		bound := m.currentBind()
		switch {
		case live == "":
			return "", none, nil, nil
		case live == m.active && bound != nil:
			// Bound, still in force, and the binding still describes the
			// environment as it now stands: the answer is already resolved,
			// including whether this plugin is one the environment says
			// anything about. No second unlock of the store.
			b, covered := bound[c.ID]
			if !covered {
				return "", none, nil, nil
			}
			// A covered entry can be the failure itself — see envBind.err —
			// and answering that with "no profile" ran the call against the
			// base configuration while the picker and the header still read
			// the environment's name.
			if b.err != nil {
				return "", none, nil, b.err
			}
			return m.active, b.conn, b.values, nil
		default:
			// Switched on but not bound yet — the bind runs off the update loop
			// and a person can start a command inside that window. Resolved here
			// and now rather than treated as "no profile", because the quiet
			// answer is the wrong one: the call would reach the plugin's base
			// connection while the header says staging.
			name = live
		}
	}
	if name == "" {
		return "", none, nil, nil
	}
	cfg, err := config.Load()
	if err != nil {
		return "", none, nil, view.AsError(err, "core.profile.config")
	}
	var (
		conn config.Connection
		verr *view.Error
	)
	if picked {
		conn, verr = profile.Lookup(cfg, c, name, m.reg)
	} else {
		// Ambient, so an environment that says nothing about this plugin falls
		// through to the base configuration instead of failing — the same
		// difference the CLI draws between a flag and a switch.
		name, conn, verr = profile.Ambient(cfg, c, name, m.reg)
	}
	if verr != nil {
		return "", none, nil, verr
	}
	if name == "" {
		return "", none, nil, nil
	}
	return name, conn, nil, nil
}

// fillRefs resolves the connection's references for one call — the half of
// resolveProfile with fetching in it, which a run (runCmd) and a tab's listing
// (completeFromService) make off the update loop, bounded at bindTimeout
// within the context they are made in.
//
// Fill, not Bind: a person is waiting, so a `secrets:` reference is
// fetched. The TUI owns the screen, so kv can ask for a passphrase with a
// masked field rather than a terminal prompt — kv.Reveal never prompts, so
// what this gets is the environment's answer or a clear failure.
//
// Fill and not Dial: the forward is the run's to open, for the length of the
// call (runCmd).
func fillRefs(ctx context.Context, name string, conn config.Connection, c plugin.Capability,
	values map[string]any) (map[string]any, *view.Error) {
	ctx, cancel := context.WithTimeout(ctx, bindTimeout)
	defer cancel()
	return profile.Fill(ctx, name, conn, c, values, os.LookupEnv, kv.RevealAs(plugin.SurfaceTUI))
}
