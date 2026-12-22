package tui

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/builtin/kv"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Which environment this session is in, and what that means for the tiles.
//
// The dashboard is where somebody looks to find out what is going on, so it is
// where being in production has to be visible — and, more than visible, *in
// effect*: a switch that changed which database a command reached but left the
// dashboard showing the old one would be worse than no switch at all, because
// the screen would be quietly answering a question about somewhere else.

// boundMsg carries a finished bind back onto the update loop: what the profile
// contributes, or err, the reason the profile as a whole could not be read. Never
// neither, which is how a bind that has not landed is told from one that has
// (awaitsBind).
type boundMsg struct {
	name  string
	stamp string
	bound map[string]envBind
	err   *view.Error
}

// envBind is what an environment contributes to one capability: the values it
// fills, and the connection they came from.
//
// Named apart from keys.go's `binding`, which is a keystroke.
//
// The connection is carried rather than re-resolved because the cache is
// consulted on the path that starts a run, and a run against a connection
// naming a cluster has to open a forward — which needs the coordinate. Looking
// it up again there would re-read the config file on the one path this cache
// exists to keep off it, and would read a *different* file if the operator
// edited it in between: the values would describe one connection and the
// forward another, which is the silent-wrong-destination failure profiles
// exist to prevent.
type envBind struct {
	values map[string]any
	conn   config.Connection
	// err is set instead of values/conn when the environment names this
	// capability but resolving it failed — a `secrets:` reference against a
	// store nothing has unlocked is the ordinary way, since bindCmd runs off
	// the update loop where no passphrase can be asked for. A capability
	// this failed for used to be dropped from the map entirely, which made
	// it indistinguishable from one the environment never mentioned: absent
	// either way, and "absent" is read everywhere else in this file as
	// "run against the base configuration" — so a broken `pg` binding
	// silently ran every pg tile, and any interactive pg call made while
	// the binding was active, against localhost instead of refusing, with
	// the header badge still reading the environment's name throughout.
	err *view.Error
}

// syncActive re-reads the switch and returns the command that binds it, or nil
// when nothing changed.
//
// The read is a small file and a stat and happens on the update loop; the
// *bind* can be a second of scrypt and happens off it. That split is the whole
// reason this is two functions: an operator switching to production in the TUI
// must not watch the app freeze, and the badge saying where they are should
// appear with the keypress rather than after the credential it does not need.
//
// Called from the refresh tick as well as from the switch itself, so that
// `rta use` in another terminal and a deadline lapsing while nobody is touching
// the keyboard both reach the screen.
//
// **"Nothing changed" is about the environment, not about its name**, and that
// is the correction. This compared names, so an environment edited in place
// never re-bound: switching to proj1-staging resolved it once, and every host,
// endpoint and region it stated stayed frozen at those values for the rest of
// the session. Every form opened from it was seeded with the old connection and
// — worse, because nothing looked wrong — every command *ran against* it. The
// only way to pick up an edit was to quit and relaunch, which is what an
// operator reported after re-pinning s3 and pg following a rebuild.
//
// Comparing a stamp fixes it for every writer at once. Seven places in this
// package write a profile, `rta profile edit` writes one from another terminal,
// and $EDITOR writes one from nowhere in particular; making each of them
// remember to invalidate a cache is the arrangement that produced the bug, and
// the plugin-config editor remembering while the profile editors did not is
// what it looked like.
func (m *Model) syncActive() tea.Cmd {
	sel := profile.LoadSelection()
	name := sel.Name(time.Now())
	stamp := environmentStamp(name)
	if stamp == m.boundStamp {
		m.activeUntil = nil
		if name != "" {
			m.activeUntil = sel.Until
		}
		return nil
	}
	m.active, m.bound, m.bindErr, m.activeUntil, m.boundStamp = name, nil, nil, nil, stamp
	m.activeColor, m.speaksOf = profileColor(name), coveredBy(name)
	// The screen follows the switch too: the environment's own view, unless
	// this session picked one, which a switch undoes.
	m.viewPick = ""
	if cfg, err := config.LoadFile(); err == nil {
		want := m.wantView(cfg)
		m.dash, m.view, m.dashOnDisk = cfg.TrustedDashboardFor(want), want, dashStamp(want, cfg.TrustedDashboardFor(want))
	}
	// The tiles follow the switch in shape as well as in values: one that
	// expanded into the previous environment's connections is one panel
	// again, or this environment's own set — so the arrangement is resolved
	// again here, and the pins those panels need are started with the bind.
	m.rebuildTiles()
	pins := m.syncTiles()
	if name == "" {
		// Nothing to bind, so no landing to ask the tiles again (the boundMsg
		// arm of Update): what they say is the environment that was switched
		// off, for as long as their pace, unless it is let go of here.
		m.connectionChanged("")
		return pins
	}
	m.activeUntil = sel.Until
	return tea.Batch(bindCmd(m.reg, name, stamp), pins)
}

// environmentStamp is the switched-on environment's stamp (stamps.of).
//
// Nothing switched on stamps as the empty string, which is stable — and is
// also the initial value of Model.boundStamp, so a session that starts with no
// environment does not bind on its first tick.
func environmentStamp(name string) string {
	if name == "" {
		return ""
	}
	stamp, _ := readStamps().of(name)
	return stamp
}

// stamps is one read of everything a profile's stamp depends on — the
// config file, and the identity of the credential store — for stamping any
// number of profile references from it. The tick stamps the switched-on
// environment and every profile a tile is pinned to, and each of those
// used to read the file for itself: a dashboard of five expanded panels
// parsed the config six times every five seconds to learn that nothing had
// changed.
type stamps struct {
	cfg   config.Config
	err   error
	store string
}

func readStamps() stamps {
	cfg, err := config.LoadFile()
	return stamps{cfg: cfg, err: err, store: kv.StoreStamp()}
}

// of is everything a bind of the referenced profile depends on: which
// profile it is, what it currently states, and the identity of the store
// its `secrets:` references are read from. The two states that are not a
// profile — the file unreadable, the name absent — stamp as themselves and
// come back as the error a pinned tile should show, since a pinned profile
// that is not there is a fact about the person's config and not a
// transient.
//
// An unreadable config stamps as its own error rather than as "no
// environment". Answering "" there would read as *switched off* to a screen
// that is showing the badge, and the next repair of the file would then
// have to fight a cache that believes it already knows the answer.
func (s stamps) of(ref string) (string, *view.Error) {
	if s.err != nil {
		return "unreadable:" + s.err.Error(), view.AsError(s.err, "core.profile.config")
	}
	p, ok := s.cfg.Profiles[config.RefName(ref)]
	if !ok {
		return ref + ":absent", view.Errorf("core.profile.unknown",
			"no profile named %q", config.RefName(ref)).
			WithHint("`rta profile list` shows the ones configured")
	}
	return ref + ":" + profile.Stamp(p) + ":" + s.store, nil
}

// bindCmd resolves what the environment contributes to each capability, keyed
// by capability ID, off the update loop.
//
// Fill rather than Bind, so a `secrets:` reference is actually fetched: a tile
// that cannot authenticate shows an error, and an operator who mapped a
// credential expects the dashboard to use it. This is a place where handlers
// are about to run with somebody watching, which is exactly the line Fill draws.
//
// **The reader is memoised for the length of one bind.** Fill fetches per
// capability, `pg` has six, and every fetch unlocks the store — age's scrypt
// work factor is about a second, so binding one profile would have cost six of
// them for one entry. Memoising by entry name makes it one per distinct entry,
// which is the number of secrets the operator actually mapped.
//
// A capability whose environment says nothing about its plugin gets no entry,
// and runs against the base configuration — the same fall-through the CLI does,
// for the same reason: an environment does not have to contain every plugin.
//
// A failure is recorded, not dropped — see envBind.err — because an absent
// entry already means something else (the environment says nothing about
// this plugin), and the two must not read the same: reaching a caller as
// "no profile" ran a call or a tile against the base configuration while
// the header kept naming the environment that was supposed to be in force.
// This runs while painting a switch, not while running a command, so the
// failure surfaces where a caller reaching for this capability's binding
// asks for it — a tile through refreshTiles, an interactive run through
// resolveProfile — each in the place somebody can act on it.
//
// **Fill and not Dial, so no forward is opened here.** This loop covers every
// capability the environment mentions — `pg` alone has six — so dialling would
// raise one port-forward per capability and hold them all for as long as the
// environment stood. A forward is per call by decision and a hole
// in a cluster's network boundary the rest of the time; startRun opens exactly
// one, for the call being made, and closes it when that call ends.
//
// The cost of that split is that this cache is not the whole answer for a
// connection naming a cluster, and startRun knows it: a run adds the dialled
// values on top of whatever was cached here.
func bindCmd(reg *registry.Registry, name, stamp string) tea.Cmd {
	return func() tea.Msg {
		// The bind's own deadline. Reading a Secret out of a cluster is a
		// network call on a path whose failure mode is "the dashboard never
		// finishes switching", and this runs off the update loop where nothing
		// else would ever cancel it.
		ctx, cancel := context.WithTimeout(context.Background(), bindTimeout)
		defer cancel()
		s := readStamps()
		if _, verr := s.of(name); verr != nil {
			return boundMsg{name: name, stamp: stamp, err: verr}
		}
		// By the name half: a pinned tile binds a reference, `staging` or
		// `staging/analytics`, and Lookup below is what resolves the
		// instance. A switch is always a bare name, so this is the same
		// line for the environment.
		cfg, p := s.cfg, s.cfg.Profiles[config.RefName(name)]
		read := memoRead(kv.RevealAs(plugin.SurfaceTUI))
		out := map[string]envBind{}
		for _, c := range reg.Capabilities() {
			if !plugin.Profilable(c) || !p.Covers(plugin.Namespace(c.ID)) {
				continue
			}
			conn, verr := profile.Lookup(cfg, c, name, reg)
			if verr != nil {
				// Same reasoning as Fill's own failure below: the environment
				// names this capability, so a coordinate that fails to
				// resolve — an instance the environment refers to that is
				// not declared, the ordinary way — is recorded rather than
				// left indistinguishable from a plugin this environment
				// never mentioned.
				out[c.ID] = envBind{err: verr}
				continue
			}
			filled, verr := profile.Fill(ctx, name, conn, c, nil, os.LookupEnv, read)
			if verr != nil {
				// Recorded rather than dropped — see envBind.err — so a
				// caller reading the cache can tell "this environment says
				// nothing about this capability" apart from "it does, and
				// resolving it failed", which an absent map entry cannot.
				out[c.ID] = envBind{err: verr}
				continue
			}
			out[c.ID] = envBind{values: filled, conn: conn}
		}
		return boundMsg{name: name, stamp: stamp, bound: out}
	}
}

// memoRead answers each entry once. Failures are memoised too: a store that
// cannot be opened will not open on the fourth try either, and retrying costs
// another key derivation to learn the same thing.
func memoRead(read profile.Reader) profile.Reader {
	type answer struct {
		value string
		verr  *view.Error
	}
	seen := map[string]answer{}
	return func(ref string) (string, *view.Error) {
		if a, ok := seen[ref]; ok {
			return a.value, a.verr
		}
		v, verr := read(ref)
		seen[ref] = answer{v, verr}
		return v, verr
	}
}

// profileFor is what the active environment contributes to one capability: its
// name, and the values, or "" and nil when it is silent about that plugin —
// and a refusal, never silently absorbed, when the environment names this
// capability but resolving it failed (envBind.err).
//
// Reads the cache directly rather than through currentBind: a tile refresh is
// a display on a five-second timer, and an environment edited in place is
// noticed by the tick, and by closeToOrigin on the way out of every editor,
// before the tiles are run. The paths where the answer becomes a command the
// operator asked for go through currentBind, which is exact.
//
// Only for a bind that has landed. An empty cache reads here as an environment
// silent about every plugin, so connFor asks awaitsBind first.
func (m Model) profileFor(c plugin.Capability) (string, map[string]any, config.Connection, *view.Error) {
	b, ok := m.bound[c.ID]
	if !ok {
		return "", nil, config.Connection{}, nil
	}
	if b.err != nil {
		return "", nil, config.Connection{}, b.err
	}
	return m.active, b.values, b.conn, nil
}

// awaitsBind says a call to c cannot be placed yet: an environment is switched
// on that could state where c goes, and its bind has not landed, or landed with
// the reason there is none (bindErr).
//
// A tile run in that window went to the plugin's base configuration, which is a
// real connection to a possibly different server, at every launch and every
// switch, under a header that already named the environment. Holding it costs
// nothing either: the landing runs every one of these tiles (the boundMsg arm of
// Update), so the run it is spared is one whose answer was thrown away. The tiles
// no environment can speak to do not wait for a bind that is not about them.
func (m Model) awaitsBind(c plugin.Capability) bool {
	return m.active != "" && m.bound == nil && plugin.Profilable(c)
}

// environmentOf is the environment tile t is about: the switched-on one for a tile that
// follows it, where it states anything of the tile's plugin, and "" for every other. It
// is what an answer is kept as an answer of, and what one that is kept is held against.
//
// "" is an environment here as much as a name is. What the base configuration answered is
// as wrong under prod as what staging did, and a tile that no environment speaks of is
// about the base configuration in all of them, so a switch says nothing of its answer.
func (m Model) environmentOf(t tile) string {
	switch {
	case t.profile != "" || !plugin.Profilable(t.cap):
		return ""
	case m.speaksOf != nil && !m.speaksOf(plugin.Namespace(t.cap.ID)):
		return ""
	}
	return m.active
}

// coveredBy is the namespaces the environment states something of, nil where that cannot
// be told: a profile that is not there or a file that does not read, whose tiles say so
// and do not run against anything else (awaitsBind).
//
// From the file at the switch, and not from the bind, which says the same a second later:
// until then every tile of a plugin the environment never mentions would be drawn as
// another one's, and then as its own again.
func coveredBy(name string) func(namespace string) bool {
	cfg, err := config.LoadFile()
	if err != nil {
		return nil
	}
	p, ok := cfg.Profiles[config.RefName(name)]
	if !ok {
		return nil
	}
	return p.Covers
}

// pinBind is one pinned profile's binding: what m.bound is for the
// switched-on environment, kept per profile a tile names, under the same
// stamp rule and the same off-the-loop bind. A tile pinned to prod is about
// prod for as long as it is on screen, whatever is switched on, so its
// connection cannot come from the environment cache — and it cannot be
// resolved on every refresh either, because resolving is where a `secrets:`
// reference unlocks the store, and the dashboard refreshes every five
// seconds.
type pinBind struct {
	stamp string
	// ready says the bind has landed, or that err says why it never will.
	ready bool
	// err is a profile that cannot be bound at all — not in the file, or
	// the file unreadable — kept here so every tile pinned to it says so
	// in the tile, rather than "loading…" forever.
	err   *view.Error
	bound map[string]envBind
}

// syncTiles brings the tiles in line with the file — the dashboard block,
// and the bindings of the profiles tiles are pinned to — and returns the
// binds to run. Called from the refresh tick beside syncActive, for the
// same reasons: an edit in another terminal has to reach the screen, and
// this is what runs while nothing is happening.
//
// Two things can have moved. The block itself: `rta dashboard add` in
// another terminal, or a hand in the file, writes a tile this session has
// never seen, and until this ran it appeared on the next launch. And a
// pinned profile, which is what changes how many panels an entry expands
// into — the ohmlab that gained a sixth database. Either has the
// arrangement resolved again first, the way syncActive does for the
// switch, and the pins are noted over the tiles that result.
func (m *Model) syncTiles() tea.Cmd {
	s := readStamps()
	m.noteConnected(s)
	m.syncPalette(s)
	if m.syncDashboard(s) || m.pinsMoved(s) {
		m.rebuildTiles()
	}
	start := m.notePins(s)
	cmds := make([]tea.Cmd, 0, len(start))
	for _, ref := range start {
		cmds = append(cmds, bindCmd(m.reg, ref, m.pins[ref].stamp))
	}
	return tea.Batch(cmds...)
}

// syncPalette paints the screen in the colours of the environment in force, and
// reports whether that moved anything.
//
// **Compared with the palette that is live, not with a note of what was last
// applied.** The question is whether the screen shows what the file says for
// this environment, and a stored key answers a different one: it would not
// notice a palette some other path moved, and it would be one more thing every
// writer of a profile had to keep in step — the arrangement the profile stamp
// was made to end. Applying changes nothing when nothing differs, so this runs
// on every tick for the price of reading a config the tick has read already.
//
// Rides on the read syncTiles makes rather than on the stamp syncActive
// compares: the stamp is what a *binding* depends on, and an environment's
// colours bind nothing — a recolour that rebound it would unlock the store for
// a cosmetic edit. So a profile edited in the profile form, `rta profile set
// --theme` from another terminal and `rta use` in one all reach the screen
// here, on the next tick at the latest.
//
// An unreadable file leaves the palette where it is: the colours of a screen
// are no reason for it to change in the middle of a typo.
func (m *Model) syncPalette(s stamps) bool {
	if s.err != nil {
		return false
	}
	overrides, _ := theme.Resolve(profile.ThemeLayers(s.cfg, m.active)...)
	if !theme.Changes(overrides) {
		return false
	}
	theme.Apply(overrides)
	m.repaint()
	return true
}

// paint applies the palette of the environment in force from a configuration in
// hand — the one a save has just written — and answers what could not be used
// in it, for a caller that has something to say about it.
func (m *Model) paint(cfg config.Config) []theme.Problem {
	problems := theme.ApplyLayers(profile.ThemeLayers(cfg, m.active)...)
	m.repaint()
	return problems
}

// repaint brings what the model itself holds in step with a palette that has
// just changed.
//
// Everything drawn from a style at View time follows by itself, because the
// styles are rebuilt by the palette (theme.rebuildStyles) and read when they
// are drawn. What does not follow is what was made from a colour once and kept:
// the spinner's style, built when the model was, and the text a result pane
// holds, rendered when the result landed and not since. Those are redone here,
// which is the whole list — what the dashboard's tiles and a result's answer were
// drawn as says which palette it was in (tileDrawings, keptDrawing), and the lists,
// forms and panes draw each time.
func (m *Model) repaint() {
	m.spinner.Style = spinnerStyle()
	if m.mode == modeResult || m.mode == modeConfirm {
		m.renderResult()
	}
}

// spinnerStyle is the spinner's style: the identity colour, as it is now.
func spinnerStyle() lipgloss.Style { return lipgloss.NewStyle().Foreground(theme.Primary) }

// syncDashboard adopts a dashboard block written since this session last
// read one, and reports whether it did. Compared with what was last read
// from the file rather than with what the session holds, so an edit this
// session could not write — "this session only" — is not undone by the
// next tick: the file still reads as it did, so nothing moved.
func (m *Model) syncDashboard(s stamps) bool {
	if s.err != nil {
		return false
	}
	want := m.wantView(s.cfg)
	dash := s.cfg.TrustedDashboardFor(want)
	stamp := dashStamp(want, dash)
	if stamp == m.dashOnDisk {
		return false
	}
	m.dash, m.view, m.dashOnDisk = dash, want, stamp
	return true
}

// wantView is the view this session should be drawing: the one it picked with
// V, if the file still states it, else the one the switched-on profile selects.
func (m Model) wantView(cfg config.Config) string {
	if m.viewPick != "" {
		if offered, _ := cfg.ScreensFor(m.active); slices.Contains(offered, m.viewPick) {
			if m.viewPick == config.DefaultView {
				return ""
			}
			return m.viewPick
		}
	}
	return cfg.ViewFor(m.active)
}

// dashStamp fingerprints a dashboard block as the file states it, with the
// view it is the block of: the JSON form, whose omitempty makes a nil list
// and an empty one the same text, and an integer read from YAML the same as
// one typed on the CLI — the differences a block round-tripped through this
// session's own save carries, and that are not edits.
func dashStamp(view string, d config.Dashboard) string {
	b, err := json.Marshal(d)
	if err != nil {
		return ""
	}
	return view + "\x00" + string(b)
}

// pinsMoved reports whether any pinned profile no longer stands at the
// stamp it was noted under.
func (m Model) pinsMoved(s stamps) bool {
	for ref, pin := range m.pins {
		if stamp, _ := s.of(ref); stamp != pin.stamp {
			return true
		}
	}
	return false
}

// notePins records, for every profile a tile is pinned to, the stamp it
// stands at, and forgets one no tile names any more. It returns the
// references whose bind has to start: named by a tile, not yet noted under
// the stamp the profile now has, and not served by the environment's own
// bind (servedByEnvironment). Split from syncTiles because New cannot
// return a command — it notes, and Init binds what it noted.
func (m *Model) notePins(s stamps) []string {
	var start []string
	named := map[string]bool{}
	for i, t := range m.tiles {
		// Nor for a tile that will not run: a bind reads the store, for credentials
		// nothing would use.
		if t.profile == "" || t.refusal != nil {
			continue
		}
		named[t.profile] = true
		stamp, verr := s.of(t.profile)
		if pin, ok := m.pins[t.profile]; ok && pin.stamp == stamp {
			continue
		}
		if m.pins == nil {
			m.pins = map[string]pinBind{}
		}
		pin := pinBind{stamp: stamp}
		switch {
		case verr != nil:
			pin.ready, pin.err = true, verr
		case m.servedByEnvironment(t.profile, stamp):
			pin.ready, pin.bound = m.bound != nil, m.bound
		default:
			start = append(start, t.profile)
		}
		m.pins[t.profile] = pin
		// The colour rides on the stamp: it is part of the profile's text,
		// so an edit that changes it is an edit that changes the stamp.
		m.tiles[i].color = colorOf(s.cfg, config.RefName(t.profile))
	}
	for ref := range m.pins {
		if !named[ref] {
			delete(m.pins, ref)
		}
	}
	return start
}

// servedByEnvironment says a pin to the switched-on environment, at the
// stamp the environment is bound under, has its bind already: the
// environment's own, in flight or landed, whose landing marks both (the
// boundMsg arm of Update). The default-instance panel of a tile that
// expanded into the switched-on environment is pinned to exactly that
// profile, and binding it again was a second unlock of the store for the
// same answer on every switch.
func (m Model) servedByEnvironment(ref, stamp string) bool {
	return ref == m.active && stamp == m.boundStamp
}

// takeDown adds the way out to a pin's error: the profile it names is the
// whole profile's problem, but the command that takes this tile down is
// about this tile, and only here is the capability known.
func takeDown(verr *view.Error, t tile) *view.Error {
	out := *verr
	out.Hint = strings.TrimSuffix(out.Hint, ".") + "; `rta dashboard rm " + t.cap.ID +
		" --profile " + t.profile + "` takes this tile down"
	return &out
}

// connFor is what a tile runs against: the switched-on environment's
// contribution for a tile that follows it (profileFor), and the pinned
// profile's own binding for one that names it.
//
// A pinned profile that says nothing about the tile's plugin is an error
// on the tile, not a silent run against the base configuration — the same
// rule envBind.err states for the environment, for the same reason: the
// title would name prod while the numbers came from localhost.
func (m Model) connFor(t tile) tileConn {
	if t.profile == "" {
		env := m.environmentOf(t)
		if m.awaitsBind(t.cap) {
			return tileConn{pending: m.bindErr == nil, err: m.bindErr, env: env}
		}
		name, filled, conn, verr := m.profileFor(t.cap)
		return tileConn{name: name, filled: filled, conn: conn, err: verr, env: env}
	}
	pin, ok := m.pins[t.profile]
	if !ok || !pin.ready {
		return tileConn{pending: true}
	}
	if pin.err != nil {
		return tileConn{err: takeDown(pin.err, t)}
	}
	b, ok := pin.bound[t.cap.ID]
	if !ok {
		ns := plugin.Namespace(t.cap.ID)
		return tileConn{err: view.Errorf("tui.tile.profile",
			"%s says nothing about %s", t.profile, ns).
			WithHint("`rta profile set " + config.RefName(t.profile) + " --plugin " + ns +
				" --set …` gives it a " + ns + " connection")}
	}
	if b.err != nil {
		return tileConn{err: b.err}
	}
	return tileConn{name: t.profile, filled: b.values, conn: b.conn}
}

// currentBind is the resolved environment, or nil when what is cached no
// longer describes the environment as it now stands.
//
// The check lives at the point of use as well as in syncActive because a
// command does not wait for a tick. An operator can edit an environment in the
// profiles pane and press enter on a capability a second later, and the five
// seconds between refreshes are five seconds in which the cached values are
// the ones from before the edit.
//
// A caller that finds nothing here falls through to resolving synchronously,
// which is not a degraded answer — it is the same Lookup and Fill the bind
// itself does, and it is the path that already existed for the window between
// a switch and its binding landing. All it costs is the key derivation the
// cache exists to avoid, on the one call that could not use the cache.
//
// **Two questions, and the first one is not about the profile's text.** The
// stamp answers "does this binding still describe what the environment says";
// it cannot answer "is that environment still in force", because a deadline
// lapsing and an `rta use --off` in another terminal both change the selection
// and touch no profile. Selection.Until documents itself as enforced on every
// read, and this is a read: without the first check a production activation
// went on supplying its credentials to every command after it expired, for as
// long as the session stayed off the dashboard — which is where the refresh
// tick that would have noticed lives.
func (m Model) currentBind() map[string]envBind {
	if m.bound == nil || m.active == "" {
		return nil
	}
	if profile.Active() != m.active {
		return nil
	}
	if environmentStamp(m.active) != m.boundStamp {
		return nil
	}
	return m.bound
}

// profileSeed is what the environment called on contributes to c, in the shape
// a form may open showing it.
//
// A form used to open on the base configuration while the run went to the
// environment — the box said prod.db.internal, the picker above it said
// staging, and the call went to staging. A screen that disagrees with what the
// next keypress does is worse than a blank one, because it is believed.
//
// Two differences from profileFor, and both are about this being a screen:
//
//   - Credentials are left out. Seeding a masked input paints the passphrase's
//     length in dots, which is something to know about somebody's credential
//     and nothing the box needs to say — an empty Secret field already means
//     "the environment supplies it", and Fill supplies it when the command runs.
//   - It answers during the bind window. Binding happens off the update loop
//     and a form can be opened inside that second; falling back to Bind here is
//     the same synchronous, pure answer resolveProfile already falls back to,
//     for the same reason.
func (m Model) profileSeed(c plugin.Capability, on string) (string, map[string]any, config.Connection) {
	none := config.Connection{}
	if on == "" || !plugin.Profilable(c) {
		return "", nil, none
	}
	// The connection stated for this session's calls is not in the file, so
	// nothing below could find it: it is answered from what it states, and
	// from nothing else.
	if conn, held := m.heldPick(c, on); held {
		return profile.AdHocName,
			withoutSecrets(c, profile.Bind(profile.AdHocName, conn, c, os.LookupEnv)), conn
	}
	if bound := m.currentBind(); on == m.active && bound != nil {
		// Only when the bind actually holds this capability, and falling
		// through when it does not rather than answering "no environment".
		//
		// A missing entry is two unrelated things. One is an environment
		// silent about this plugin, which really does mean the base
		// configuration. The other is an environment that names it and whose
		// bind failed — a `secrets:` reference against a store nothing has
		// unlocked is the ordinary way, since bindCmd runs off the update
		// loop where no passphrase can be asked for — and answering that with
		// the base configuration put the base configuration's host in the box
		// under a picker still reading the environment's name, which is the
		// disagreement this function exists to remove. The run was never
		// misdirected (it fails on the same reference), but the screen said
		// otherwise until it did.
		//
		// Falling through re-asks the pure question, which tells them apart:
		// Ambient is silent about the first and answers the second, so what
		// the environment *states* is on screen either way and
		// environmentNotes can name the reference that is about to be needed.
		// covered alone used to be the whole check, back when a failed bind
		// was dropped from the map rather than recorded in it (envBind.err)
		// — now a covered entry can still be the failure this fallback
		// exists to re-ask about, so it takes the same path an absent entry
		// always did.
		if filled, covered := bound[c.ID]; covered && filled.err == nil {
			return on, withoutSecrets(c, filled.values), filled.conn
		}
	}
	cfg, err := config.LoadFile()
	if err != nil {
		return "", nil, none
	}
	// Ambient, not Lookup: an environment that says nothing about this plugin
	// leaves the form on the base configuration rather than showing an error in
	// a place that has nowhere to put one.
	name, conn, verr := profile.Ambient(cfg, c, on, m.reg)
	if verr != nil || name == "" {
		return "", nil, none
	}
	return name, withoutSecrets(c, profile.Bind(name, conn, c, os.LookupEnv)), conn
}

// withoutSecrets drops whatever would land on a masked input.
func withoutSecrets(c plugin.Capability, filled map[string]any) map[string]any {
	out := make(map[string]any, len(filled))
	for k, v := range filled {
		out[k] = v
	}
	for _, f := range c.Inputs {
		if f.Type.Sensitive() {
			delete(out, f.Name)
		}
	}
	return out
}

// backToDashboard leaves a pane, re-reading the switch on the way.
//
// Every return to the dashboard restarts the refresh chain anyway (a tile can
// be stale after any amount of time away), and the switch is exactly the kind
// of thing that changed while somebody was on another screen — including by
// their own hand, one keypress ago.
func (m Model) backToDashboard() (tea.Model, tea.Cmd) {
	m.mode = modeDashboard
	bind := tea.Batch(m.syncActive(), m.syncTiles())
	m.tickGen++
	return m, tea.Batch(bind, refreshTiles(m.tiles, m.tickGen, m.pluginCfg, m.connFor))
}

// activeBadge is the header's "where am I" line, or "" when nothing is on.
//
// Deliberately loud and deliberately short. The whole value of a switch is that
// somebody can tell at a glance which environment their next keystroke lands
// in, and a badge that has to be read carefully is one that gets read after the
// command rather than before it.
func (m Model) activeBadge() string {
	if m.active == "" {
		return ""
	}
	badge := m.active
	if m.activeUntil != nil {
		if left := time.Until(*m.activeUntil); left > 0 {
			badge += " · " + format.Left(left) + " left"
		}
	}
	return badge
}

// paintBadge draws it: the environment's own colour when it has one, and the
// bulleted green this has always been when it does not.
//
// **Green was never wrong and is still the right default.** It says "something
// is switched on", which is all rta knows about an environment nobody marked.
// A colour is the operator saying *which* something, and the badge is where it
// appears as itself: everywhere else it is the palette's primary, which the
// palette will not let be a status colour (theme.Resolve), so a mark cannot be
// misread as ok, warn or failed in either place.
//
// Drawn by the function the command line draws its own line with (theme.Mark),
// so a terminal with no colour (NO_COLOR, TERM=dumb) gets the name in brackets
// for either: a marked environment's badge is a filled block, and with the fill
// stripped it was a bare word, less marked than an unmarked environment's bullet.
func (m Model) paintBadge(badge string) string {
	mark := theme.Mark(badge, m.activeColor, m.noColor, false)
	if !m.noColor && !theme.HexColor.MatchString(m.activeColor) {
		return " " + mark
	}
	return mark
}

// profileColor is the active environment's colour, or "" — read here, off the
// paint path, for the same reason the name is. A colour that is not a colour
// reads as none at all: `rta doctor` is where that gets reported, and a header
// is no place to raise it.
func profileColor(name string) string {
	if name == "" {
		return ""
	}
	cfg, err := config.LoadFile()
	if err != nil {
		return ""
	}
	return colorOf(cfg, name)
}

// colorOf is profileColor from a config already in hand.
func colorOf(cfg config.Config, name string) string {
	p, ok := cfg.Profiles[name]
	if !ok || p.BadColor() {
		return ""
	}
	return p.Color
}

// cycleView draws the next screen when step is 1 and the one before when it is
// -1, and round again at either end: V and v are one walk in its two directions,
// the way tab and shift+tab are, so a person who went one screen too far comes
// back with one key and not with a trip round the whole list. The walk is the
// screens the switched-on environment links, in the order it lists them, or the
// dashboard: block and then each view by name when it links none
// (Config.ScreensFor), and v takes exactly that order reversed.
//
// Which one is drawn is this session's own (viewPick) until a switch, and
// nothing is written, since a picture is not an edit.
//
// It says what happened itself, through refuse and guide, because only one of
// its four answers is a switch and the mark follows the text: "no views yet" is
// a pointer to the command that makes one, and was drawn with the green check of
// a view that had just been shown.
func (m *Model) cycleView(step int) tea.Cmd {
	cfg, err := config.LoadFile()
	if err != nil {
		m.refuse("the config cannot be read, so there are no views to show: " + err.Error())
		return nil
	}
	// A file found in the working directory arranges no screen, so every view in
	// it would draw the automatic dashboard under a name that says otherwise.
	if !config.TrustedPath() {
		m.refuse("this config file arranges no screen, so there are no views to show — set $RTA_CONFIG to the file you mean")
		return nil
	}
	if len(cfg.ViewNames()) == 0 {
		m.guide("no views yet — `rta dashboard add <capability> --view <name>` makes one")
		return nil
	}
	order, linked := cfg.ScreensFor(m.active)
	if len(order) == 0 {
		m.refuse(m.active + " links views that nothing states — `rta doctor` names them")
		return nil
	}
	current := m.view
	if current == "" {
		current = config.DefaultView
	}
	if linked && len(order) == 1 && order[0] == current {
		if cfg.Profiles[m.active].Dashboard.Inline != nil {
			m.guide(m.active + " writes its own screen, so V and v have nowhere else to go — move it under `dashboard: views:` and list views in the entry (`rta profile set " + m.active + " --dashboard <view> --dashboard <view>`)")
			return nil
		}
		m.guide(m.active + " links one screen, " + current + " — `rta profile set " + m.active + " --dashboard " + current + " --dashboard <view>` links another")
		return nil
	}
	return m.drawView(cfg, walkFrom(order, current, step))
}

// walkFrom is the screen a step of 1 or -1 lands on from current, round the ends
// of order. A screen the walk does not list is not a place to count from — the
// links were edited under a running session, say — so there V goes to the first
// and v to the last, each entering the list from its own end rather than from
// the position -1 would make up.
func walkFrom(order []string, current string, step int) string {
	at := slices.Index(order, current)
	switch {
	case at >= 0:
		return order[(at+step+len(order))%len(order)]
	case step < 0:
		return order[len(order)-1]
	default:
		return order[0]
	}
}

// drawView puts a screen on.
func (m *Model) drawView(cfg config.Config, next string) tea.Cmd {
	m.viewPick = next
	want := m.wantView(cfg)
	m.dash, m.view, m.dashOnDisk = cfg.TrustedDashboardFor(want), want, dashStamp(want, cfg.TrustedDashboardFor(want))
	m.rebuildTiles()
	m.flash = "view: " + next
	return m.syncTiles()
}
