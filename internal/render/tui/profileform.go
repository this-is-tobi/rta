package tui

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	huh "charm.land/huh/v2"

	"github.com/this-is-tobi/rta/builtin/kv"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/pluginconf"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/tunnel"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Creating and editing environments, the plugins inside them, where each
// credential comes from, and the one-key actions beside them.
//
// The plugin editor is capForm — the same form the plugin config editor reuses,
// for a sharper reason than convenience. A connection's `set:` block is keyed by
// Field.Config, which is exactly what configFields already collects and exactly
// what that form already renders with each input's declared type, Options
// picker, bounds and help. Building a second form over the same fields would be
// two things to keep in step, and the first time they drifted the difference
// would be which values an operator can state.

// The form field names. Prefixed and constant so nothing here depends on a
// plugin not happening to declare a config key with the same name.
const (
	profileNameField   = "profile-name"
	profileNoteField   = "profile-note"
	profileTTLField    = "profile-ttl"
	profileColorField  = "profile-color"
	profilePluginField = "profile-plugin"
	// The instance label rides in its own box rather than inside the plugin
	// one, because the plugin box is completed to `name@digest` and a label
	// belongs in the middle of that string — a place completion cannot put
	// it and a person should not have to.
	profileInstanceField = "profile-instance"
	profileKubeField     = "profile-kube"
	profileSSHField      = "profile-ssh"
	profileTLSField      = "profile-tls"
	profileSetPrefix     = "set."

	profileTTLNone = "no deadline"
)

// profileTTLOptions are the windows a switch can carry.
//
// A closed set rather than a free-text duration, because this is the field
// where a typo is expensive in the quiet direction: `2hh` does not parse, and a
// production environment that silently has no deadline is exactly the outcome
// the field exists to prevent. `rta use --for` still takes any duration for the
// one-off case.
var profileTTLOptions = []string{profileTTLNone, "15m", "1h", "4h", "8h", "12h", "24h"}

// startProfileForm opens the environment editor: what it is called, why it
// exists, and how long a switch to it lasts. An empty name creates a new one.
//
// The plugins are edited one level in, not here. A form that collected a name, a
// note and three plugins' worth of connection values would be a form nobody
// finishes, and the two halves change on completely different rhythms — a name
// is written once, a host changes whenever the environment moves.
func (m Model) startProfileForm(name string) (tea.Model, tea.Cmd) {
	cfg, err := config.LoadFile()
	if err != nil {
		m.refuse("config not read: " + err.Error())
		return m, nil
	}
	p := cfg.Profiles[name]

	ttl := profileTTLNone
	if p.TTL != "" {
		ttl = p.TTL
	}
	options := profileTTLOptions
	if !slices.Contains(options, ttl) {
		// Whatever is in the file stays offered, so opening the editor on a
		// hand-written `ttl: 90m` and pressing enter does not quietly round it
		// to something rta happened to list.
		options = append(append([]string{}, options...), ttl)
	}

	fields := []plugin.Field{
		{Name: profileNameField, Type: plugin.String, Required: true,
			Help: "what to call this environment: lowercase letters, digits and dashes"},
		{Name: profileNoteField, Type: plugin.String,
			Help: "why this environment exists — shown wherever it is listed"},
		{Name: profileTTLField, Type: plugin.String, Options: options, Default: ttl,
			Help: "how long switching to it lasts before it lapses on its own"},
		// The badge colour, offered here because a profile's colour is the
		// thing that makes "which environment am I in" legible, and a field
		// the editor does not offer is a field people never learn exists. It is
		// also the primary of the screen while the profile is on, so the help
		// says so: a colour that changed more than the badge is one a person
		// should hear about where they type it. The palette beyond the primary
		// is `t`'s, one picker away.
		{Name: profileColorField, Type: plugin.String,
			Help: "badge and primary colour while it is on — #rrggbb, empty for none; more colours: t"},
	}
	synth := plugin.Capability{
		ID:      "profile.edit",
		Summary: "a named environment",
		Safety:  plugin.Write,
		Inputs:  fields,
	}
	m.current = synth
	m.trail = nil
	m.form = newCapForm(synth, fields, map[string]any{
		profileNameField:  name,
		profileNoteField:  p.Note,
		profileTTLField:   ttl,
		profileColorField: p.Color,
	}, true, nil,
		withCheck(profileNameField, func(s string) error {
			if !config.ValidName(s) {
				return errors.New("not a valid profile name: lowercase letters, digits and dashes")
			}
			return nil
		}),
		withCheck(profileColorField, func(s string) error {
			if (config.Profile{Color: s}).BadColor() {
				return fmt.Errorf("%s is not a colour — write it as #rrggbb, or leave it empty", s)
			}
			return nil
		}))
	m.form.profileTarget = name
	m.form.profileEditing = true
	m.origin = modeProfiles
	m.fitForm()
	m.mode = modeForm
	return m, m.form.form.Init()
}

// saveProfileForm writes the submitted environment back to the config file.
//
// Load-modify-write against the file on disk, never against a copy this
// session read earlier: the same discipline the dashboard arrangement and the
// plugin config editor both hold, because a profile is one part of a file and
// editing it must not rewrite anything else.
func (m Model) saveProfileForm() (tea.Model, tea.Cmd) {
	was := m.form.profileTarget
	values := m.form.values()
	m.form = nil

	name := strings.TrimSpace(str(values[profileNameField]))
	if !config.ValidName(name) {
		m.refuse("not a valid profile name: lowercase letters, digits and dashes")
		return m.closeToOrigin()
	}
	badColor := ""

	if err := config.Mutate(func(cfg config.Config) (config.Config, bool) {
		if cfg.Profiles == nil {
			cfg.Profiles = map[string]config.Profile{}
		}
		// Keep what this form does not collect. The `plugins:` block is
		// written one level in, and losing it by renaming an environment would
		// empty it in a single keystroke.
		p := cfg.Profiles[was]
		p.Note = strings.TrimSpace(str(values[profileNoteField]))
		p.Color = strings.TrimSpace(str(values[profileColorField]))
		if (config.Profile{Color: p.Color}).BadColor() {
			badColor = p.Color
			return cfg, false
		}
		p.TTL = ""
		if ttl := strings.TrimSpace(str(values[profileTTLField])); ttl != "" && ttl != profileTTLNone {
			p.TTL = ttl
		}

		// A rename moves the row rather than leaving two. The switch follows,
		// or this machine would be switched on to a profile that no longer
		// exists — and, because the selection also bounds agents, every agent
		// call would be refused against a name nothing can look up.
		if was != "" && was != name {
			delete(cfg.Profiles, was)
			if sel := profile.LoadSelection(); sel.Active == was {
				sel.Active = name
				_ = profile.SaveSelection(sel)
			}
		}
		cfg.Profiles[name] = p
		return cfg, true
	}); err != nil {
		m.refuse("config not saved: " + err.Error())
		return m.closeToOrigin()
	}
	if badColor != "" {
		m.refuse("not saved: " + badColor + " is not a colour — write it as #rrggbb, or leave it empty")
		return m.closeToOrigin()
	}
	m.profiles = m.profileRows()
	// The cursor follows the profile that was saved. The list is sorted, so a
	// new one lands wherever its name falls and the cursor stayed on whatever
	// row was there: the next key, enter to add its first plugin, opened a
	// different environment from the one just made.
	for i, row := range m.profiles {
		if row.name == name {
			m.profileSel = i
		}
	}
	if m.profileOpen == was {
		m.profileOpen = name
	}
	m.flash = "saved profile " + name
	return m.closeToOrigin()
}

// startConnForm opens the editor for one plugin inside the open environment. An
// empty key adds a new one.
//
// The plugin field is completed from what is actually installed, already pinned:
// a digest is not something anybody should be asked to type or to look up, and
// typing one wrong is the failure the pin exists to prevent — so the field that
// carries it is exactly where the answer should be offered rather than demanded.
func (m Model) startConnForm(key string) (tea.Model, tea.Cmd) {
	chosen := key
	if key == "" && m.pluginSel < len(m.plugins) {
		// A new entry inherits the plugin under the cursor in the plugins pane
		// when there is one, so the common path — look at what is installed,
		// add it to this environment — needs no typing of a digest. Not an
		// untrusted one: it would seed the form with an entry that cannot
		// resolve.
		if row := m.plugins[m.pluginSel]; row.usable() {
			chosen = row.pinnedName()
		}
	}
	return m.connForm(key, chosen, nil)
}

// connForm builds the editor for one entry. key is the entry as the file holds
// it — empty for a new one — and chosen is the plugin the form is *about*,
// which is the same thing on an existing entry and the seeded or newly typed
// one otherwise.
//
// **Splitting the two is what lets a new entry be configured on the way in.**
// The config boxes come from whichever plugin is named, and the name used to be
// read off the file's key, so a new entry had none: you picked the plugin,
// submitted, reopened the entry you had just made, and filled it in. Nothing
// about that was a decision — the plugin simply was not known at the moment the
// form was built. It is known now, at both moments it can change: seeded from
// the plugins pane when the form opens, and re-read when the operator completes
// the field into a different one (reseedOnConnPluginChange).
//
// seed carries the operator's current answers across a rebuild (standing); nil on a
// fresh open, where the file's own values are the seed.
func (m Model) connForm(key, chosen string, seed map[string]any) (tea.Model, tea.Cmd) {
	row, ok := m.openProfile()
	if !ok {
		return m, nil
	}
	conn := row.p.Plugins[key]
	// A rebuild onto a different plugin keeps the coordinate and drops the
	// `set:` block: those keys belonged to the plugin that is no longer named,
	// and carrying them over would offer one plugin's configuration under
	// another's name.
	//
	// **By namespace, because a key is not an identity.** This compared the
	// whole key, and a key carries two things that change without the plugin
	// changing at all. Re-pinning an entry to the artifact that is actually
	// installed — the ordinary move after an upgrade, and the one the plugin
	// box completes to — reads as `pg@old` becoming `pg@new`, and a labeled
	// entry reads as a different plugin on *every* rebuild, because the box
	// completes to `pg@digest` and never to `pg/analytics@digest`. Both
	// wiped the `set:` block of the plugin still named.
	//
	// It did not merely clear the boxes. Every set. field then had no value
	// in conn.Set, so all of them were marked derived below, which makes them
	// displays of the plugin's declared defaults — and saveConnForm rebuilds
	// conn.Set from the boxes that answered, so submitting deleted from the
	// file what the form had stopped showing. One completion, and an
	// environment's whole configuration for that plugin was gone.
	//
	// A pin names a different build of the same plugin, whose declarations
	// may genuinely have moved; that case is already handled where it belongs,
	// at save, which reports every carried key no declared field offers a box
	// for rather than dropping it silently.
	if config.PluginNamespace(chosen) != config.PluginNamespace(key) {
		conn.Set = nil
	}

	// The chosen plugin's own declaration, when the picker names one that is
	// installed. Everything below depends on it: which boxes exist at all,
	// and which of them a forward would shadow.
	decl, known := m.declarationOf(chosen)
	// **The coordinate boxes are offered only to a plugin a forward can
	// reach.** They used to be offered to everything, which is how a
	// port-forward came to be saved against a plugin that talks to its cluster
	// through kubectl and declares no endpoint input: the box was the most
	// prominent thing on the screen, it completed against the real cluster, so
	// it read as *the* way to point the plugin somewhere — and every run of
	// that profile was then refused by the resolver. Offering a box the
	// runtime will not honour is the page-versus-run drift this codebase keeps
	// removing, in the direction where the operator does the work twice.
	//
	// Offered while the plugin is unknown, because the picker completes to
	// `name@digest` and every prefix on the way there names nothing. The save
	// refuses what this cannot yet judge.
	//
	// Asked of all the plugin declares, the part rta refuses to run included: a
	// forward for that part is what the resolver accepts, and without the box the
	// save would write the entry back without its line.
	forwardable := !known || plugin.Tunnellable(m.reg.DeclaredBy(decl.Name))

	fields := []plugin.Field{
		{Name: profilePluginField, Type: plugin.String, Required: true,
			Suggest: func(context.Context, plugin.Request) []string { return m.installedPlugins() },
			Help:    "which plugin, pinned to its artifact"},
		// Below the plugin, above everything the plugin's declaration
		// contributes: the label is part of *which entry* this form edits,
		// not part of what the entry says. Optional, because one connection
		// per plugin stays the ordinary case.
		{Name: profileInstanceField, Type: plugin.String,
			Help: "optional label when this environment holds several connections " +
				"to the plugin — e.g. analytics; calls pick it as --profile name/label"},
	}
	coordinates := []plugin.Field{
		// Above the set. fields, because it decides where the call goes and
		// they are subordinate to it: a `set.host` beside a coordinate is two
		// statements about the destination, and the forward is the one that
		// wins. Reading them in the other order would suggest the opposite.
		{Name: profileKubeField, Type: plugin.String,
			// Short on purpose: help wraps at the form's width and every
			// wrapped line pushes a field off a small screen. No example —
			// tab completes each segment from the cluster, so the field
			// produces real ones, and the bar says so (fieldHints). The either/or and the "or neither" now live
			// in the heading above both boxes, where they are said once
			// instead of half in each.
			Help: "a port-forward: context/namespace/kind/name:port"},
		{Name: profileSSHField, Type: plugin.String,
			// The suggestions are the aliases in the operator's own ssh config
			// — a local file, so per-keystroke is fine — because
			// an alias is the case this is best at: one word carrying the
			// user, port, key and ProxyJump the config already states.
			Suggest: func(context.Context, plugin.Request) []string { return tunnel.SSHHosts() },
			Help:    "an ssh host: [user@]host[:port]/desthost:destport"},
		// Below both boxes, not beside either: it is a fact about whichever one
		// is filled, not a third destination. Named apart from a plugin's own
		// `set.tls`/`set.sslmode` box below (etcd, pg, mysql, mariadb, qdrant,
		// s3 all declare one) on purpose — config.Connection.TunnelTLS's doc
		// comment has the reasoning, and this screen can show both at once
		// without either explaining the other.
		{Name: profileTLSField, Type: plugin.Bool,
			Help: "the far side of the forward above speaks TLS on its own — fill it as https, not http"},
	}
	if forwardable {
		fields = append(fields, coordinates...)
	}
	// Every config key the plugin declares, when one is already chosen. On a
	// new entry there is nothing to offer yet, and the operator submits once to
	// choose the plugin and reopens to fill it in.
	if known {
		tunnelled := strings.TrimSpace(conn.Kube) != "" || strings.TrimSpace(conn.SSH) != ""
		for _, f := range configFields(decl) {
			// Under a coordinate the endpoint keys are the forward's to
			// fill — Dial lays them over `set:` per call, and checkSet
			// refuses the pair — so the editor does not offer them, even
			// when the file states one. A first cut kept a stated key's
			// box "so it could be cleared", which assumed clearing is
			// something every widget can do: a select always holds one of
			// its Options and a toggle always holds a bool, so a stated
			// `sslmode` or `tls` was a box whose one legal action the
			// widget could not perform — and the save guard then refused
			// every save of the entry. The save is the repair instead:
			// it drops the file's dead endpoint keys and the flash names
			// them (saveConnForm). Decided at open, like the
			// reopen-to-fill flow above: clearing the coordinate reveals
			// the boxes on reopen.
			if tunnelled && f.Endpoint != plugin.EndpointNone {
				continue
			}
			// Said under the box when a value stated here does not reach every
			// capability that reads the key: a namespace is what kube's reads
			// take as their scope, which a call names, so the line is honoured
			// by the one capability that provisions in it and by none of the
			// rest — and the box beside it looks like any other.
			if note := profile.ScopeNote(config.PluginNamespace(chosen), m.installed(), f.Name); note != "" {
				f.Help = strings.TrimSpace(f.Help + " — a value stated here " + note)
			}
			// Prefixed so a plugin's own key can never collide with the
			// field above: a plugin declaring a config key called "plugin"
			// would otherwise silently become the entry's key.
			f.Name = profileSetPrefix + f.Name
			f.Required = false
			fields = append(fields, f)
		}
	}

	// An existing labeled entry opens with the label in its own box and the
	// plugin box carrying the base key, matching how the two are edited —
	// the completion that fills the plugin box produces `name@digest`, never
	// a labeled key.
	chosenNS, chosenInstance, chosenPin := config.SplitKey(chosen)
	chosenBase := chosenNS
	if chosenPin != "" {
		chosenBase += "@" + chosenPin
	}
	defaults := map[string]any{profilePluginField: chosenBase, profileInstanceField: chosenInstance,
		profileKubeField: conn.Kube, profileSSHField: conn.SSH, profileTLSField: conn.TunnelTLS}
	for k, v := range conn.Set {
		defaults[profileSetPrefix+k] = v
	}
	// What the operator has already done to the form wins over the file, so a
	// rebuild is invisible except for the boxes it added: what they typed, and that
	// they emptied a box the file fills.
	for k, v := range seed {
		if s, isString := v.(string); isString && strings.TrimSpace(s) == "" {
			delete(defaults, k)
			continue
		}
		defaults[k] = v
	}

	synth := plugin.Capability{
		ID:      "profile.plugin",
		Summary: "what " + row.name + " changes about one plugin",
		Safety:  plugin.Write,
		Inputs:  fields,
	}
	m.current = synth
	m.trail = nil
	// At most two headings, and never one over the first field: the panel
	// above already says what the form is. The ones that earn their line are
	// the boundaries — "how to reach it" makes the two coordinate boxes read
	// as one either/or question, and the `set.` block below it stops looking
	// like two more of the same. A heading with nothing under it is worse than
	// none, so the first goes when the boxes do.
	opts := []formOption{withCheck(profileInstanceField, checkInstance)}
	if forwardable {
		opts = append(opts, withSection(profileKubeField,
			"how to reach it — one of these, or neither to connect directly"))
	}
	if firstSet := firstSetField(fields); firstSet != "" {
		// The absent coordinate is said here rather than left to be noticed.
		// Every other plugin in the profile has that box, so its absence reads
		// as a missing feature unless the heading names it as a fact about
		// this one — the same reason a column that appears only when a row can
		// fill it still has to announce itself.
		title := "what " + row.name + " changes about it"
		if !forwardable {
			title += " — " + decl.Name + " needs no forward"
		}
		opts = append(opts, withSection(firstSet, title))
	}
	m.form = newCapForm(synth, fields, defaults, true, nil, opts...)
	// The set. fields nobody stated, neither the file nor the operator before a
	// rebuild, are displays of the plugin's own defaults, not statements to keep:
	// submitting them unchanged must not write `set: host: localhost` into an
	// environment whose operator only ever typed a database name — which is what
	// it did, four phantom keys per save, one of them the value that decides where
	// a call goes.
	m.form.derived = map[string]bool{}
	for _, f := range fields {
		if _, stated := defaults[f.Name]; !stated && strings.HasPrefix(f.Name, profileSetPrefix) {
			m.form.derived[f.Name] = true
		}
	}
	// The fence is the entry's own, and an entry re-aimed at another plugin
	// drops it at save (saveConnForm): a list written for the plugin it left is
	// not one to hold a box of the new one to.
	if known && config.PluginNamespace(chosen) == config.PluginNamespace(key) {
		m.form.holdToFence(fields, conn, config.PluginNamespace(chosen), m.installed())
	}
	m.form.profileTarget = key
	m.form.connEditing = true
	m.form.builtOn = chosen
	// A rebuild starts from what the operator typed, so by what it opened with it
	// would read as untouched (touched).
	m.form.edited = seed != nil
	m.origin = modeProfilePlugins
	m.fitForm()
	m.mode = modeForm
	return m, m.form.form.Init()
}

// holdToFence holds each `set.` box that takes typed text to the entry's own
// `only:` list for its key, as the person leaves it.
//
// **A value the list refuses is refused at the box, like a port that is not a
// number.** It was refused by the save, after the whole form was submitted: the
// form it came back to opened on its first field, ninety lines above the box it
// was about, with a footer that was cut at the width of the terminal before it
// reached the values. At the box the cursor stays where the person is, and "must be
// one of app, app-jobs" is on the next row (profile.SetFenceReason, which the save
// asks as well — one rule).
//
// Only boxes that hold typed text. A picker is chosen from and a toggle is
// flipped, and neither runs a validator here; the save still refuses what they
// hold, and puts the cursor back on them (saveConnForm).
//
// And not a box that only displays a default the file never stated: nothing is
// written for it (displayed), so there is nothing for the list to refuse, and
// the plugin's own `localhost` under a list of the hosts a connection reaches is
// what every untouched form shows.
func (cf *capForm) holdToFence(fields []plugin.Field, conn config.Connection, ns string, inst profile.Installed) {
	for _, f := range fields {
		key, isSet := strings.CutPrefix(f.Name, profileSetPrefix)
		if _, fenced := conn.Only[key]; !isSet || !fenced || len(f.Options) > 0 || f.Type == plugin.Bool {
			continue
		}
		if cf.checks == nil {
			cf.checks = map[string]func(string) error{}
		}
		cf.checks[f.Name] = func(typed string) error {
			stated := typedValue(f, typed)
			if cf.derived[f.Name] && cf.displayed(f, stated) {
				return nil
			}
			if why := profile.SetFenceReason(conn, ns, inst, key, stated); why != "" {
				return errors.New(why)
			}
			return nil
		}
	}
}

// declarationOf is the installed plugin a profile key names, and whether it
// names one at all.
//
// The key is `name@digest` and the picker completes toward it one keystroke
// at a time, so "not installed" is the ordinary state while somebody is still
// typing — the caller decides what an unknown plugin means rather than being
// handed a zero value that looks like an answer.
func (m Model) declarationOf(key string) (plugin.Plugin, bool) {
	ns := config.PluginNamespace(key)
	if ns == "" {
		return plugin.Plugin{}, false
	}
	for _, prow := range m.plugins {
		if prow.plugin.Name == ns {
			return prow.plugin, true
		}
	}
	return plugin.Plugin{}, false
}

// reseedOnConnPluginChange rebuilds the connection editor when the plugin it
// is about has changed under the cursor — the same move the run form makes
// when its environment picker moves (reseedOnPickerMove), for the same reason:
// the boxes below depend on the answer above, so they have to be rebuilt when
// it changes rather than describe the plugin that was named a keystroke ago.
//
// Only on a *registered* plugin, and that is the whole guard. The field
// completes to `name@digest`, so every intermediate prefix somebody types is a
// name that resolves to nothing — rebuilding on those would throw the form away
// on almost every keystroke. Waiting until the value names something installed
// means the rebuild happens exactly once, on the press that finishes the name.
func (m Model) reseedOnConnPluginChange() (tea.Model, tea.Cmd, bool) {
	cf := m.form
	if cf == nil || !cf.connEditing || cf.form.State != huh.StateNormal {
		return m, nil, false
	}
	b, bound := cf.bindings[profilePluginField]
	if !bound {
		return m, nil, false
	}
	chosen := strings.TrimSpace(*b)
	if chosen == cf.builtOn {
		return m, nil, false
	}
	ns := config.PluginNamespace(chosen)
	if ns == "" || !m.registered(ns) {
		return m, nil, false
	}
	typed := cf.standing()
	// What was typed for the plugin that is no longer named is not this one's,
	// whatever the two call their settings.
	if ns != config.PluginNamespace(cf.builtOn) {
		maps.DeleteFunc(typed, func(name string, _ any) bool { return strings.HasPrefix(name, profileSetPrefix) })
	}
	nm, cmd := m.connForm(cf.profileTarget, chosen, typed)
	return nm, cmd, true
}

// registered reports whether a namespace is one of the plugins loaded now.
func (m Model) registered(ns string) bool {
	for _, row := range m.plugins {
		if row.plugin.Name == ns && row.usable() {
			return true
		}
	}
	return false
}

// checkInstance is the rule for the label of a connection, asked at its box and by
// the save.
func checkInstance(label string) error {
	if config.ValidInstance(label) {
		return nil
	}
	return errors.New(label + " is not a valid instance label — " +
		"lowercase letters, digits and dashes, starting with a letter")
}

// saveConnForm writes one plugin entry back into the open environment.
func (m Model) saveConnForm() (tea.Model, tea.Cmd) {
	was := m.form.profileTarget
	values, typed := m.form.values(), m.form.standing()
	m.form = nil

	key := strings.TrimSpace(str(values[profilePluginField]))
	if key == "" {
		m.refuse("nothing saved: no plugin named")
		return m.closeToOrigin()
	}
	// The label box wins over one typed into the plugin box, and recomposes
	// the key the file will hold: `pg@pin` + `analytics` = `pg/analytics@pin`.
	if instance := strings.TrimSpace(str(values[profileInstanceField])); instance != "" {
		if err := checkInstance(instance); err != nil {
			m.refuse("nothing saved: " + err.Error())
			return m.closeToOrigin()
		}
		ns, _, pin := config.SplitKey(key)
		key = ns + "/" + instance
		if pin != "" {
			key += "@" + pin
		}
	}

	var (
		gone    bool
		refusal string
		// refusedAt is the form field a refusal is about, when it is about one:
		// the rebuilt form puts the cursor there.
		refusedAt string
		freed     []string
		unread    []string
	)
	// The whole load-mutate-write under one lock, like every other writer of
	// this file: the gap between reading it and writing it back is where a
	// concurrent save is lost, and this form is one of nine places that had
	// that gap. A decision to refuse mid-edit returns false rather than
	// returning early, so nothing is written and the lock is released on the
	// ordinary path.
	if err := config.Mutate(func(cfg config.Config) (config.Config, bool) {
		p, ok := cfg.Profiles[m.profileOpen]
		if !ok {
			gone = true
			return cfg, false
		}
		if p.Plugins == nil {
			p.Plugins = map[string]config.Connection{}
		}
		// Keep what this form does not collect. A `secrets:` mapping is written by
		// the credential action rather than here, and losing it by editing a host
		// would repoint the connection and silently drop its credential in one
		// keystroke.
		conn := p.Plugins[was]
		decl, known := m.declarationOf(key)
		// Refused here rather than written and reported later. This is the one
		// screen where somebody is typing a coordinate, so it is where a typo
		// should be caught — `rta doctor` finding it afterwards means the profile
		// was saved broken and the operator has moved on.
		kube := strings.TrimSpace(str(values[profileKubeField]))
		ssh := strings.TrimSpace(str(values[profileSSHField]))
		// A refusal, unlike the endpoint-key repair below, because it is honest
		// here: both boxes are plain text, so "empty one of them" is an action
		// the widget can always perform — the select trap below cannot occur on
		// these two plain-text fields.
		if kube != "" && ssh != "" {
			refusal = "one tunnel: keep `kube:` or `ssh:`, and empty the other"
			return cfg, false
		}
		if kube != "" {
			if verr := tunnel.CheckKube(kube); verr != nil {
				refusal = verr.Message
				return cfg, false
			}
		}
		if ssh != "" {
			if verr := tunnel.CheckSSH(ssh); verr != nil {
				refusal = verr.Message
				return cfg, false
			}
		}
		// And whether this plugin can use a forward at all. connForm does not
		// offer the boxes to one that cannot, so this catches the two ways a
		// value arrives anyway: typed before the picker finished resolving the
		// name, and already in the file from an artifact since rebuilt without
		// its endpoint roles. Refused rather than repaired — unlike a shadowed
		// endpoint key there is nothing to salvage, and writing it would save a
		// profile every run then refuses.
		if (kube != "" || ssh != "") && known && !plugin.Tunnellable(m.reg.DeclaredBy(decl.Name)) {
			refusal = decl.Name + " declares no input a tunnel can fill — empty the coordinate"
			return cfg, false
		}
		conn.Kube = kube
		conn.SSH = ssh
		tunnelled := kube != "" || ssh != ""
		// Repaired rather than refused, the same reason the endpoint-key
		// removal below is: a Bool toggle has no empty to choose, so an
		// operator who clears the coordinate while a previously-saved TLS
		// toggle still reads on (this screen does not react live to a
		// sibling box the way a rebuild between opens would) would find the
		// form unsaveable until they also flipped a switch nothing drew
		// their eye to. internal/profile.checkTunnel would refuse this
		// combination outright if it reached a file, so cleared is the only
		// value worth writing — named in the flash so it is not a mystery.
		tlsOn, _ := values[profileTLSField].(bool)
		conn.TunnelTLS = tlsOn && tunnelled
		if tlsOn && !tunnelled {
			unread = append(unread, "tunnel-tls")
		}
		// Remembered before the rebuild, so the endpoint-key repair below can
		// name what the file loses even when no box carried it: under a
		// coordinate startConnForm offers no endpoint boxes at all, so a stated
		// key vanishes through this rebuild — silently, without this.
		prior := conn.Set
		conn.Set = map[string]any{}
		for k, v := range values {
			name, isSet := strings.CutPrefix(k, profileSetPrefix)
			if !isSet {
				continue
			}
			if s, isStr := v.(string); isStr && strings.TrimSpace(s) == "" {
				continue
			}
			conn.Set[name] = v
		}
		// An endpoint key beside a coordinate is removed here, and the flash says
		// so — repaired at save for CheckKube's reason: this is the one screen
		// that knows both halves, and writing the pair would save a profile
		// checkSet then refuses everywhere. Removed rather than refused, which a
		// first cut tried: refusal assumed the operator could empty the box, and
		// an Options or Bool endpoint input has no empty to choose — the entry
		// became unsaveable while the coordinate stood. The keys reach here from
		// the file (startConnForm offers no endpoint boxes under a coordinate)
		// or from boxes visible while the coordinate was being typed; either
		// way every possible value is one the forward overrides, so the only
		// honest file is one without the key — and the flash is the receipt.
		if known {
			declared := map[string]bool{}
			for _, f := range configFields(decl) {
				declared[f.Name] = true
				if !tunnelled || f.Endpoint == plugin.EndpointNone {
					continue
				}
				_, stated := conn.Set[f.Name]
				_, had := prior[f.Name]
				if stated || had {
					delete(conn.Set, f.Name)
					freed = append(freed, "set."+f.Name)
				}
				// A fence on the same key is as dead — it fences a value the
				// forward fills for every call — and the form has no box to
				// empty it with, so the repair is the same one.
				if _, fenced := conn.Only[f.Name]; fenced {
					delete(conn.Only, f.Name)
					freed = append(freed, "only."+f.Name)
				}
			}
			// A prior key no declared field offered a box for vanishes through
			// the rebuild whatever this save was about — it is a key nothing
			// reads (checkSet refuses the profile over it), usually left behind
			// by a plugin rebuilt without it. Removing it is the same
			// repair-at-save the endpoint keys get, and the receipt below is
			// what keeps it from being a mystery.
			//
			// Not one a capability rta refuses to run reads: it has no box either,
			// because what that capability says of it is held to no rule, and it is
			// the file's own statement (pluginconf.Unused).
			unused := pluginconf.Unused(m.reg.RefusedBy(decl.Name), pluginconf.ReadersOf(decl))
			stale := make([]string, 0, len(prior))
			for k, v := range prior {
				if _, waits := unused[k]; waits {
					conn.Set[k] = v
				} else if !declared[k] {
					stale = append(stale, k)
				}
			}
			sort.Strings(stale)
			for _, k := range stale {
				unread = append(unread, "set."+k)
			}
			if tunnelled {
				// And the `secrets:` mappings aimed at the same inputs, which the
				// forward shadows identically (checkSecretRefs) — keyed by input
				// name, so walked off the raw declarations rather than
				// configFields' config-key renames. This form keeps Secrets
				// untouched otherwise, so the file's map is what is repaired.
				seen := map[string]bool{}
				for _, c := range decl.Capabilities {
					for _, f := range c.Inputs {
						if f.Endpoint == plugin.EndpointNone || !plugin.ProfileFillable(c, f) ||
							seen[f.Name] {
							continue
						}
						seen[f.Name] = true
						if _, mapped := conn.Secrets[f.Name]; mapped {
							delete(conn.Secrets, f.Name)
							freed = append(freed, "secrets."+f.Name)
						}
					}
				}
			}
		}
		if !known {
			// The plugin is not installed, so this form offered no `set.` boxes
			// and nothing here can tell a statement from a leftover. A form must
			// not rewrite what it could not show: the file's own block stands,
			// exactly as Secrets always has.
			conn.Set = prior
		}
		if len(conn.Set) == 0 {
			conn.Set = nil
		}
		// The fence belongs to the plugin it was written for, as the `set:` block
		// does: its keys are that plugin's config keys, and an entry re-aimed at
		// another one would carry a list the new plugin reads nothing from —
		// which Lookup then refuses whole.
		if was != "" && config.PluginNamespace(was) != config.PluginNamespace(key) {
			for _, k := range sortedOnlyKeys(conn.Only) {
				unread = append(unread, "only."+k)
			}
			conn.Only = nil
		}
		if len(conn.Only) == 0 {
			conn.Only = nil
		}
		// **This form edits `set:` and keeps `only:` as it found it**, so the
		// one thing it can do to a fence is write a default the fence refuses on
		// every call. Refused here, where the person is looking at the box,
		// rather than saved and refused by every run — and said with the way
		// out, since a form has no box for the list. Only for a plugin it could
		// read: an unknown one offered no `set.` boxes and wrote nothing new.
		//
		// The typed boxes are refused where the person is, before the form is
		// submitted (holdToFence); this is what a picker and a toggle reach, and
		// it says the same thing — the values first, since the flash is cut at the
		// edge of the terminal and what the list holds is the answer — and puts
		// the cursor back on the box.
		if known {
			ns := config.PluginNamespace(key)
			if outside := profile.SetOutsideFence(conn, ns, m.installed()); len(outside) > 0 {
				why := profile.SetFenceReason(conn, ns, m.installed(), outside[0], conn.Set[outside[0]])
				refusal = "set." + outside[0] + " " + why + " — this entry's `only:` list, which this form " +
					"does not edit: `rta profile set " + m.profileOpen + " --plugin " + ns +
					" --only " + outside[0] + "=…` changes it"
				refusedAt = profileSetPrefix + outside[0]
				return cfg, false
			}
		}
		// **A plugin that is not registered is refused for a new entry**, as `rta
		// profile set` refuses it (the same profile.CheckConnection): the form
		// said "saved pg in dev" over an entry every run then refused, and the
		// row beside it read "invalid" with the reason and not the command that
		// fixes it. Said where the name was typed, with that command. An entry
		// that already stands under the key is edited as before, since this form
		// keeps the file's own block for a plugin it cannot read (above) and a
		// person with the artifact missing from this machine can still correct
		// the coordinate.
		if !known && was != key {
			if problems := profile.CheckConnection(m.profileOpen, key, conn, m.installed()); len(problems) > 0 {
				refusal = problems[0].Reason
				if problems[0].Hint != "" {
					refusal += " — " + problems[0].Hint
				}
				refusedAt = profilePluginField
				return cfg, false
			}
		}
		if was != "" && was != key {
			delete(p.Plugins, was)
		}
		p.Plugins[key] = conn
		cfg.Profiles[m.profileOpen] = p
		return cfg, true
	}); err != nil {
		m.refuse("config not saved: " + err.Error())
		return m.closeToOrigin()
	}
	if gone {
		m.refuse("profile " + m.profileOpen + " is gone")
		return m.closeToOrigin()
	}
	if refusal != "" {
		// Stays on the form: the operator has a coordinate to correct and the
		// boxes are in front of them. The form that was submitted is finished —
		// huh will not take another answer from a completed one, and this method
		// dropped it before it knew the save would be refused — so what comes
		// back is the editor rebuilt on what was typed, the way a change of
		// plugin rebuilds it (reseedOnConnPluginChange).
		rebuilt, cmd := m.connForm(was, key, typed)
		if nm, ok := rebuilt.(Model); ok {
			nm.refuseAt(refusedAt, refusal)
			return nm, cmd
		}
		return rebuilt, cmd
	}
	m.profiles = m.profileRows()
	m.flash = "saved " + key + " in " + m.profileOpen
	if len(freed) > 0 {
		what := "it"
		if len(freed) > 1 {
			what = "these"
		}
		m.flash += " — removed " + strings.Join(freed, ", ") + ": the forward fills " + what
	}
	if len(unread) > 0 {
		what := "nothing reads it"
		if len(unread) > 1 {
			what = "nothing reads them"
		}
		m.flash += " — dropped " + strings.Join(unread, ", ") + ": " + what
	}
	if was == "" {
		if nm, cmd, asked := m.credentialAfterAdding(key); asked {
			return nm, cmd
		}
	}
	return m.closeToOrigin()
}

// sortedOnlyKeys is the keys of an entry's `only:` block, sorted.
func sortedOnlyKeys(only map[string]any) []string {
	keys := make([]string, 0, len(only))
	for k := range only {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// credentialAfterAdding opens the credential editor on an entry that has just
// been added and cannot be used without one.
//
// **Only after adding, and only when nothing supplies it.** An environment's
// plugin entry that needs a credential and has none is not a half-finished
// thing the operator can come back to — it is the state the pane reports as
// "1 not set" and every call through it refuses. Making that the next screen
// costs no keystroke and removes three: close the form, find the entry again,
// press `s`. Editing an existing entry does not do this, because there the
// operator came to change a host and being taken somewhere else is a different
// experience from being taken further.
//
// Esc is still the answer: the entry is already written, so leaving is
// declining to finish rather than losing the work.
func (m Model) credentialAfterAdding(key string) (tea.Model, tea.Cmd, bool) {
	row, ok := m.openProfile()
	if !ok {
		return m, nil, false
	}
	for i, c := range row.conns {
		if c.key != key {
			continue
		}
		unset := false
		for _, cr := range c.credentials {
			if !cr.satisfied() {
				unset = true
			}
		}
		if !unset {
			return m, nil, false
		}
		m.connSel = i
		m.mode = modeProfilePlugins
		m.flash += " — it needs a credential"
		nm, cmd := m.startCredentialForm()
		return nm, cmd, true
	}
	return m, nil, false
}

// installedPlugins is every registered plugin in the form a profile must name
// it: bare for a built-in, pinned to the installed artifact otherwise. The
// summary rides along as the completion's description, so a list of digests
// reads as a list of plugins.
func (m Model) installedPlugins() []string {
	out := make([]string, 0, len(m.plugins))
	for _, row := range m.plugins {
		// An untrusted artifact is not offered. A profile naming one cannot
		// resolve — the plugin is not registered, so `rta use` refuses the
		// whole environment — and completing to it would hand the operator a
		// broken entry from rta's own suggestion list.
		if !row.usable() {
			continue
		}
		out = append(out, row.pinnedName()+"\t"+row.plugin.Summary)
	}
	sort.Strings(out)
	return out
}

// useSelectedProfile switches this machine to the selected environment, or off
// it when it is already on.
//
// A toggle rather than a one-way switch: the pane is where somebody looks to
// find out what they are in, so it has to be where they can leave. And leaving
// is the fast path that matters — while an environment is on, agents may reach
// that one and nothing else, so switching off is how somebody takes every
// profiled reach away from every agent in one keystroke.
func (m *Model) useSelectedProfile() string {
	if m.profileSel >= len(m.profiles) {
		return ""
	}
	row := m.profiles[m.profileSel]
	on := profile.LoadSelection().Name(time.Now()) == row.name
	// u does what the screen says it does, and the screen says what the rows
	// said when they were last built, on a key: no tick runs on this pane. A
	// window that ran out, or `rta use --off` or `rta use other` in another
	// terminal, left a row reading on with the bar teaching u as switch off,
	// and the press switched the environment on for a fresh window, the
	// opposite of the fail-safe direction the bar promised; `rta use` run
	// elsewhere left one reading off, and u as use switched it off. A row that
	// no longer says what is in force switches nothing: the key puts the rows
	// right (profilesKeys rebuilds them), and the next press acts on what the
	// screen then shows.
	if on != row.active {
		note := row.name + " is on now, switched on elsewhere — u switches it off"
		if !on {
			note = row.name + " is not on any more — its window ran out or it was switched off elsewhere; u switches it on"
		}
		m.guide(note)
		return note
	}
	if on {
		if verr := profile.SaveSelection(profile.Selection{}); verr != nil {
			return m.refused("not saved: " + verr.Error())
		}
		return "switched off " + row.name + " — commands run against the base configuration"
	}
	if !row.valid() {
		// Switching to an environment that cannot resolve would leave every
		// later command failing with a message about a connection the operator
		// believes they chose deliberately.
		return m.refused(row.name + " cannot be used: " + row.problem)
	}
	sel := profile.Selection{Active: row.name}
	note := "switched to " + row.name
	if d, has := row.p.Window(); has {
		until := time.Now().Add(d)
		sel.Until = &until
		note += " for " + row.p.TTL
	}
	if verr := profile.SaveSelection(sel); verr != nil {
		return m.refused("not saved: " + verr.Error())
	}
	return note + " — covers " + strings.Join(row.p.Namespaces(), ", ")
}

// deleteSelectedProfile removes the selected environment from the config file.
//
// It also drops any grant naming it, and says so. A grant for a profile that
// no longer exists authorizes nothing — Lookup refuses the name — so leaving
// it would be a row in `rta grant list` that reads like access and is not.
func (m *Model) deleteSelectedProfile() string {
	if m.profileSel >= len(m.profiles) {
		return ""
	}
	row := m.profiles[m.profileSel]
	if err := config.Mutate(func(cfg config.Config) (config.Config, bool) {
		delete(cfg.Profiles, row.name)
		return cfg, true
	}); err != nil {
		return m.refused("not deleted: " + err.Error())
	}
	if sel := profile.LoadSelection(); sel.Active == row.name {
		_ = profile.SaveSelection(profile.Selection{})
	}
	note := "deleted profile " + row.name
	if n := grant.RevokeProfile(row.name, time.Now()); n > 0 {
		note += ", and revoked " + format.CountOf(n, "grant") + " naming it"
	}
	return note
}

// deleteSelectedConn removes one plugin from the open environment.
func (m *Model) deleteSelectedConn() string {
	row, ok := m.openProfile()
	if !ok || m.connSel >= len(row.conns) {
		return ""
	}
	key := row.conns[m.connSel].key
	gone := false
	if err := config.Mutate(func(cfg config.Config) (config.Config, bool) {
		p, exists := cfg.Profiles[m.profileOpen]
		if !exists {
			gone = true
			return cfg, false
		}
		delete(p.Plugins, key)
		cfg.Profiles[m.profileOpen] = p
		return cfg, true
	}); err != nil {
		return m.refused("not removed: " + err.Error())
	}
	if gone {
		return m.refused("profile " + m.profileOpen + " is gone")
	}
	return "removed " + key + " from " + m.profileOpen
}

// copyExportLine puts the exports for the open environment's unset credentials
// on the clipboard.
//
// rta cannot set a variable in the operator's shell — a child process does not
// reach its parent's environment — so the honest thing is to hand over the
// lines to paste. The values are deliberately left as placeholders: this is a
// screen, and a credential belongs on it no more than in a config file.
//
// **An environment rta has already called invalid does not get to write a
// command.** The variable name is derived from the profile's name, and a name
// that never passed ValidName can be anything a config file holds — so this
// pane once printed "not a valid profile name" in red on the band and then,
// on the very next keypress, put a line built out of that name on the
// clipboard under "fill in the value and run it". envToken now makes the name
// an identifier whatever it was given, and this refuses on top of it: two
// independent reasons the paste is safe, because the one that was relied on
// lived in another package.
//
// What is said at once is the string, and a copy that has to be made comes
// back as a command that reports through copiedMsg when the clipboard program
// has answered (see copiedMsg).
func (m *Model) copyExportLine() (string, tea.Cmd) {
	if m.profileSel >= len(m.profiles) {
		return "", nil
	}
	row := m.profiles[m.profileSel]
	if !row.valid() {
		return m.refused(row.name + " is not usable — " + row.problem), nil
	}
	var missing []string
	for _, c := range row.conns {
		for _, cr := range c.credentials {
			// No line for a labeled instance's credential: the variable
			// does not exist as a channel, and a pasted export that fills
			// nothing — or worse, fills the default instance — is exactly
			// the confident wrong answer this pane exists to prevent.
			if !cr.satisfied() && cr.env != "" {
				missing = append(missing, "export "+cr.env+"=…")
			}
		}
	}
	if len(missing) == 0 {
		if needed, _ := row.missing(); needed == 0 {
			return m.refused(row.name + " needs no credential"), nil
		}
		return m.refused(row.name + "'s credentials are already resolved — nothing to export"), nil
	}
	sort.Strings(missing)
	return "", copyInBackground(strings.Join(missing, "\n")+"\n", func(err *view.Error) copiedMsg {
		if err != nil {
			return copiedMsg{refusal: "no clipboard here — " + strings.Join(missing, "; ")}
		}
		return copiedMsg{flash: "copied " + format.CountOf(len(missing), "export line") + " — fill in the value and run it"}
	})
}

// firstSetField names the first config box, which is where the second heading
// goes. Empty when the plugin has nothing to configure, or when none is chosen
// yet — in both cases there is no block to head.
func firstSetField(fields []plugin.Field) string {
	for _, f := range fields {
		if strings.HasPrefix(f.Name, profileSetPrefix) {
			return f.Name
		}
	}
	return ""
}

// str renders a form value as the string a config key should hold.
func str(v any) string {
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// The credential form's field names.
const (
	credInputField  = "credential-input"
	credSourceField = "credential-source"
	credEntryField  = "credential-entry"
	credValueField  = "credential-value"
	credKubeField   = "credential-kube"

	credSourceRef   = "reference an entry already in the store"
	credSourceStore = "store a new value and reference it"
	credSourceKube  = "read it from a Secret in the cluster"
	credSourceEnv   = "use an environment variable instead"
)

// startCredentialForm maps one of the selected plugin's credentials onto the
// store, or onto a new entry in it.
//
// rta cannot set a variable in somebody's shell — a child process does not
// reach its parent's environment — so "export this line" is as far as the
// environment path can go. The store is the path that can be finished here,
// which is why it is offered: a credential an operator can attach without
// leaving the screen is one they will actually attach.
func (m Model) startCredentialForm() (tea.Model, tea.Cmd) {
	row, ok := m.openProfile()
	if !ok || m.connSel >= len(row.conns) {
		return m, nil
	}
	conn := row.conns[m.connSel]
	if len(conn.credentials) == 0 {
		m.refuse(conn.key + " needs no credential")
		return m, nil
	}

	// Every input a mapping may fill, not only the credentials. `user` from a
	// cluster Secret's `username` key works in the file and was unreachable
	// from here — see fillableInputs. Minus the endpoint-role inputs when the
	// connection names a coordinate, for the same reason the conn editor
	// hides their `set.*` boxes there: the forward fills them.
	inputs := m.fillableInputs(conn.key, conn.conn.Tunnelled())
	if len(inputs) == 0 {
		m.refuse(conn.key + " has no input a connection can fill")
		return m, nil
	}
	sources := []string{credSourceRef, credSourceStore, credSourceEnv}
	// Referencing needs something to reference. Offering the option against an
	// empty store is offering a choice that dead-ends.
	entries := kv.Names()
	if len(entries) == 0 {
		sources = []string{credSourceStore, credSourceEnv}
	}
	// The cluster, and only when this connection names one. A Secret is read
	// from the namespace the coordinate already gives, so without a coordinate
	// there is nowhere to read from and the option would dead-end the same way
	// referencing an empty store does.
	if conn.conn.Kube != "" {
		sources = append(sources, credSourceKube)
	}

	var (
		fields []plugin.Field
		base   map[string]any
	)
	// Asked only when there is something to choose. Most plugins declare one
	// credential, and a picker with one entry is a question with one answer —
	// the same reason the environment picker is not asked when it has one
	// answer.
	if len(inputs) > 1 {
		fields = append(fields, plugin.Field{Name: credInputField, Type: plugin.String,
			Options: inputs, Default: inputs[0],
			Help: "which input this fills"})
	} else {
		base = map[string]any{credInputField: inputs[0]}
	}
	fields = append(fields, plugin.Field{Name: credSourceField, Type: plugin.String,
		Options: sources, Default: sources[0],
		Help: "where its value comes from"})
	if len(entries) > 0 {
		fields = append(fields, plugin.Field{
			Name: credEntryField, Type: plugin.String, Options: entries, Default: entries[0],
			Help: "which stored entry to point it at",
		})
	}
	if conn.conn.Kube != "" {
		fields = append(fields, plugin.Field{
			Name: credKubeField, Type: plugin.String,
			// <secret>/<key>, not a whole coordinate: the namespace comes from
			// this connection's own `kube:` line. Letting a credential name a
			// different namespace would turn a coordinate for one service into
			// a general-purpose cluster reader.
			//
			// The help says out loud that key completion reads the Secret,
			// because it does: there is no keys-only read in the API, so the
			// listing is a real `get secret` in the cluster's audit log —
			// which is why it happens on tab and never as typing.
			// The values stay in kubectl's process either way.
			Help: "which Secret and key, as <secret>/<key> — " +
				"listing keys reads the Secret from the coordinate's namespace",
		})
	}
	fields = append(fields, plugin.Field{
		// Secret, so huh masks it and no credential is ever painted on a
		// screen somebody may be sharing.
		Name: credValueField, Type: plugin.Secret,
		Help: "kept in rta's encrypted store — the config file only ever holds the reference",
	})

	what := conn.key + " credential"
	if len(inputs) == 1 {
		what = conn.key + "'s " + inputs[0]
	}
	synth := plugin.Capability{
		ID: "profile.credential", Summary: "where " + row.name + "'s " + what + " comes from",
		Safety: plugin.Write, Inputs: fields,
	}
	m.current = synth
	m.trail = nil
	// Each follow-up appears only for the answer that needs it, so nobody is
	// shown a box that will be ignored — and picking the environment variable
	// asks nothing further, because there is nothing further rta can do.
	m.form = newCapForm(synth, fields, nil, true, base,
		hideUnless(credEntryField, sourceIs(credSourceRef)),
		hideUnless(credValueField, sourceIs(credSourceStore)),
		hideUnless(credKubeField, sourceIs(credSourceKube)))
	m.form.kubeCoord = conn.conn.Kube
	m.form.profileTarget = conn.key
	m.form.credentialEditing = true
	m.origin = modeProfilePlugins
	m.fitForm()
	m.mode = modeForm
	return m, m.form.form.Init()
}

// sourceIs holds while the credential form's source field reads want.
func sourceIs(want string) func(*capForm) bool {
	return func(cf *capForm) bool {
		bound, ok := cf.bindings[credSourceField]
		return ok && *bound == want
	}
}

// saveCredentialForm writes the chosen mapping back to the config file.
func (m Model) saveCredentialForm() (tea.Model, tea.Cmd) {
	key := m.form.profileTarget
	name := m.profileOpen
	values := m.form.values()
	m.form = nil

	input := str(values[credInputField])
	source := str(values[credSourceField])
	entry := strings.TrimSpace(str(values[credEntryField]))
	secret := str(values[credValueField])
	// ref is what gets written under `secrets:`, scheme included. Built here
	// rather than at the write below, so the two sources that produce one —
	// the store and the cluster — cannot disagree about the grammar.
	ref := ""

	if source == credSourceKube {
		kubeRef := strings.TrimSpace(str(values[credKubeField]))
		// Checked here because this is where somebody is typing it. The same
		// shape internal/profile.kubeSecrets refuses at resolution time, said
		// at the keystroke instead of at the call.
		name, k, ok := strings.Cut(kubeRef, "/")
		if !ok || strings.TrimSpace(name) == "" || strings.TrimSpace(k) == "" {
			m.refuse("write it as <secret>/<key>, e.g. pg-creds/password")
			return m, nil
		}
		ref = "kube:" + kubeRef
	}

	if source == credSourceEnv {
		// Nothing to write: the environment path is the operator's shell, and
		// the honest end of it is the line to paste.
		m.guide("press y on the environment to copy the export line for " + input)
		return m.closeToOrigin()
	}

	// What went wrong with the exposed copy although the value was stored.
	var copyProblem *view.Error
	if source == credSourceStore {
		if secret == "" {
			m.refuse("nothing stored: no value given")
			return m.closeToOrigin()
		}
		// The entry is named after the environment, the plugin and the input
		// rather than asked for. One less field, and a name that says what it is
		// wherever it is later seen in `rta kv list`.
		entry = name + "-" + config.PluginNamespace(key) + "-" + input
		problem, verr := kv.Store(entry, secret, "credential for profile "+name, "profile:"+name)
		if verr != nil {
			m.refuse("not stored: " + verr.Message)
			return m.closeToOrigin()
		}
		copyProblem = problem
	}
	if ref == "" {
		if entry == "" {
			m.refuse("nothing changed: no entry chosen")
			return m.closeToOrigin()
		}
		ref = "kv:" + entry
	}

	missing := ""
	if err := config.Mutate(func(cfg config.Config) (config.Config, bool) {
		p, ok := cfg.Profiles[name]
		if !ok {
			missing = "profile " + name + " is gone"
			return cfg, false
		}
		conn, has := p.Plugins[key]
		if !has {
			missing = key + " is no longer in " + name
			return cfg, false
		}
		if conn.Secrets == nil {
			conn.Secrets = map[string]string{}
		}
		conn.Secrets[input] = ref
		p.Plugins[key] = conn
		cfg.Profiles[name] = p
		return cfg, true
	}); err != nil {
		m.refuse("config not saved: " + err.Error())
		return m.closeToOrigin()
	}
	if missing != "" {
		// The entry was stored before this point and stays stored: it is a
		// real credential under a name `rta kv list` shows, and deleting it
		// because the profile moved would be destroying the thing the
		// operator just typed.
		m.refuse(missing)
		return m.closeToOrigin()
	}
	m.profiles = m.profileRows()
	m.flash = input + " now comes from " + ref
	if copyProblem != nil {
		m.guide(m.flash + " — " + copyProblem.Message)
	}
	return m.closeToOrigin()
}
