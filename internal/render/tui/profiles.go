package tui

import (
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/this-is-tobi/rta/builtin/kv"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/plugindist"
	"github.com/this-is-tobi/rta/internal/pluginhost"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The profiles panes: the environments an operator has, which one is switched
// on, what each covers, and where each credential comes from.
//
// Two levels, because a profile is two things. The outer pane is the list of
// environments — the thing somebody switches between, several times a day, and
// the thing a grant is issued against. The inner pane is one environment's
// plugins, which is where the values actually live and where nobody goes except
// to change something.
//
// It exists for the reason the plugins pane exists: the alternative was
// hand-editing YAML and guessing. A profile is the unit an agent's permission is
// granted against and the bound on what agents may reach, so "which
// environments do I have, what does each reach, and which one am I in" is a
// question somebody has to be able to answer *before* issuing consent — and
// answering it by opening a config file is exactly the friction that makes
// people not bother.

// The picker's field name and the entry meaning "no profile".
//
// `profile` is reserved on any capability a profile can fill (Capability
// validate), so a synthetic field of that name can never collide with an
// input a plugin declared — which is what makes taking it back out of the
// form's values safe rather than a guess about names.
const (
	profileInput     = "profile"
	profileNoneLabel = "— base configuration —"

	// The two entries that move the picker between the environment that is
	// switched on and all of them. Like the ad hoc entry they ask and are never an
	// answer: a profile reference cannot hold a space or a dash (config.ValidRef),
	// so neither can be mistaken for one.
	otherEnvironmentsPrefix = "— other environments ("
	onlyEnvironmentPrefix   = "— only "
)

// otherEnvironmentsLabel is the entry that adds the connections of every other
// environment to the list, with how many there are.
func otherEnvironmentsLabel(n int) string {
	return fmt.Sprintf("%s%d) —", otherEnvironmentsPrefix, n)
}

// onlyEnvironmentLabel is the entry that takes them off again.
func onlyEnvironmentLabel(active string) string {
	return onlyEnvironmentPrefix + active + " —"
}

// isScopePick reports whether a picker answer is one of the two entries that
// change which environments the list shows, and not an environment.
func isScopePick(s string) bool {
	return strings.HasPrefix(s, otherEnvironmentsPrefix) || strings.HasPrefix(s, onlyEnvironmentPrefix)
}

// profilePicker is the field that chooses an environment at the moment somebody
// runs something, or nil when there is nothing to choose.
//
// A picker rather than a text box, for the same reason every closed-set input
// in rta is one: the answers are known and typing one is a chance to get it
// wrong. Invalid profiles are left out — an entry that can only fail is worse
// than an absent one — and "base configuration" is always first, because a
// list where the ordinary case is not offered makes the ordinary case feel
// like a mistake.
//
// **With an environment switched on, the list is that environment's.** A list
// that also holds every other environment's connections — production's, while
// the person is working in their homelab — is a screenful of targets they are not
// working in, one keystroke from the wrong one, so those wait behind one last
// entry that says how many there are (otherEnvironmentsLabel). Choosing it lists
// them, the switched-on environment's still first, and ends the list with the
// entry that goes back (onlyEnvironmentLabel); the choice is the session's, held
// like the ad hoc connection, because a person who went looking for another
// environment once is going to again, and it is not written anywhere.
//
// **A way to keep a reflex off the wrong target, and not a boundary.** Nothing
// here fences anything: the call names its profile, a grant is for that profile,
// and what the selection holds an agent to is read from the selection by the
// code that runs the call. The other environments are one entry away on purpose.
//
// With nothing switched on there is nothing to isolate to, and the list is every
// environment in its own order.
//
// **A choice made earlier is still shown.** The connection a tile is pinned to,
// or the one the last run went through, can belong to an environment that is not
// the one switched on, and listing it only after the person had gone looking would
// open the form on the base configuration under a choice they made deliberately.
// The list is expanded for that form, and the session's switch is left alone.
func (m Model) profilePicker(c plugin.Capability, on string) *plugin.Field {
	if !plugin.Profilable(c) {
		return nil
	}
	cfg, err := config.LoadFile()
	if err != nil {
		return nil
	}
	active, here, elsewhere := m.environmentRefs(cfg, c)
	options := append([]string{profileNoneLabel}, here...)
	wide := len(elsewhere) > 0 && (m.allEnvironments || slices.Contains(elsewhere, on))
	if wide {
		options = append(options, elsewhere...)
	}
	// Last, after every environment the operator keeps: a connection stated for
	// one call is the exception to the list above and the list is not what it
	// is the exception to when nothing is configured (adhoc.go).
	adHoc := m.adHocOptions(c)
	options = append(options, adHoc...)
	switch {
	case wide:
		options = append(options, onlyEnvironmentLabel(active))
	case len(elsewhere) > 0:
		options = append(options, otherEnvironmentsLabel(len(elsewhere)))
	}
	if len(options) == 1 {
		// Nothing configured for this plugin: a picker with one entry is a
		// question with one answer, which is not a question.
		return nil
	}
	// Membership, not name-validity: the options already exclude broken
	// profiles and already spell out which refs are answerable, so a
	// remembered choice that is no longer among them — renamed, broken, or
	// a bare name that has since grown labeled instances — falls back to
	// the base configuration rather than seeding a Select with an answer
	// it does not offer.
	if !slices.Contains(options, on) {
		on = profileNoneLabel
	}
	help := "which configured environment to run against"
	if len(adHoc) > 0 {
		help += ", or a connection you state here, held until you quit"
	}
	return &plugin.Field{
		Name: profileInput, Type: plugin.String, Options: options, Default: on,
		Help: help,
	}
}

// environmentRefs are the connections to c's plugin a picker may offer, split at
// the environment that is switched on: here are its, elsewhere are every other
// environment's, each environment's in the order the configuration keeps them.
// With nothing switched on everything is here, and there is no elsewhere.
//
// The refs a call would accept: an environment holding several connections to
// this plugin lists as staging/analytics beside staging, because a bare name over
// several labeled entries is exactly what Lookup refuses — a picker option that
// can only fail is worse than an absent one. An environment that cannot be used is
// in neither list.
func (m Model) environmentRefs(cfg config.Config, c plugin.Capability) (active string, here, elsewhere []string) {
	ns := plugin.Namespace(c.ID)
	bad := map[string]bool{}
	for _, p := range profile.Check(cfg, m.installed()) {
		bad[p.Name] = true
	}
	active = profile.Active()
	for _, name := range cfg.ProfilesFor(ns) {
		if bad[name] {
			continue
		}
		refs := profile.InstanceRefs(cfg.Profiles[name], name, ns)
		if active == "" || name == active {
			here = append(here, refs...)
		} else {
			elsewhere = append(elsewhere, refs...)
		}
	}
	return active, here, elsewhere
}

// changeEnvironmentScope answers the choice of "other environments" or "only":
// the picker lists every environment's connections or just the switched-on
// one's, and the same form is built again with what was typed in it kept, the
// cursor on the first connection the new list is about.
//
// That is the first connection of another environment when they were just brought
// in, which is what the person went looking for, and the switched-on environment's
// first when they are put away again. The boxes are seeded from it as from any
// other pick, so the form never shows one environment's values under another's
// name.
func (m Model) changeEnvironmentScope(cf *capForm, entry string) (tea.Model, tea.Cmd) {
	m.allEnvironments = strings.HasPrefix(entry, otherEnvironmentsPrefix)
	landing := profileNoneLabel
	if cfg, err := config.LoadFile(); err == nil {
		_, here, elsewhere := m.environmentRefs(cfg, cf.cap)
		switch {
		case m.allEnvironments && len(elsewhere) > 0:
			landing = elsewhere[0]
		case !m.allEnvironments && len(here) > 0:
			landing = here[0]
		}
	}
	return m.backToRunForm(cf, landing)
}

// withoutPicker is values as a handler must see them: without the environment
// question, which is rta's and not the capability's.
//
// **Only where the name is rta's to take.** `profile` is reserved on a
// capability a profile can fill and nowhere else (Capability.validate), because
// builtin/grant legitimately declares it as *data* — `grant revoke pg
// --profile staging` names the grant to take back. Stripping it unconditionally
// handed runRevoke an empty profile, which skips its own narrowing filter and
// revokes every grant on pg across every connection: the widest possible
// reading of the narrowest possible request, from a form that showed the
// narrow one. The guard is Profilable, the same question profilePicker asks
// before offering the field at all.
//
// A copy rather than a delete, because the map it is given is the one the shell
// keeps for `r` and `e` — see startRun.
func withoutPicker(c plugin.Capability, values map[string]any) map[string]any {
	if !plugin.Profilable(c) {
		return values
	}
	if _, ok := values[profileInput]; !ok {
		return values
	}
	out := make(map[string]any, len(values))
	for k, v := range values {
		if k == profileInput {
			continue
		}
		out[k] = v
	}
	return out
}

// pickedProfile is the environment a run form should open on: whichever one the
// last run of this capability was aimed at, or else whatever is switched on.
//
// Reading base rather than only the switch is what makes `e` — edit the inputs
// of the result you are looking at — stay on the connection that produced it.
// Re-seeding from the switch instead would take somebody who deliberately ran
// against prod, and put their next edit somewhere else without saying so.
func (m Model) pickedProfile(c plugin.Capability, base map[string]any) string {
	if !plugin.Profilable(c) {
		return ""
	}
	if raw, ok := base[profileInput]; ok {
		if s, isStr := raw.(string); isStr {
			// The entry that asks is never an answer to start on: a form that
			// reopened with the cursor on it (`e` after a run that was refused)
			// would be built on the entry, and nothing could move it off to ask.
			if s == profileNoneLabel || s == adHocPickLabel || isScopePick(s) {
				return ""
			}
			return s
		}
	}
	// Nothing picked, so the answer is whatever is switched on *now* — read
	// from the selection rather than from m.active, which is only as fresh as
	// the last refresh tick and the tick does not run while a form is open.
	// That minute is exactly where a deadline lapses: without this the boxes
	// went on showing production's host while the run correctly went
	// unprofiled, which is the screen and the call disagreeing again, in the
	// safe direction and still a lie.
	return profile.Active()
}

// withPicker appends the environment picker to a run form's fields, defaulted
// to on.
//
// Applied only where a form is about to *run* something, and only to real
// capabilities: the plugin-config and profile editors reuse capForm over
// synthetic capabilities whose fields carry Config keys, so an unguarded rule
// would offer to pick an environment while editing the environment itself.
func (m Model) withPicker(c plugin.Capability, fs []plugin.Field, on string, forwarded []string, conn config.Connection) []plugin.Field {
	picker := m.profilePicker(c, on)
	if picker == nil {
		return fs
	}
	// The environment's port-forward fills fields this form therefore does not
	// ask about (forwardFilled), and the picker is where that is said: it is
	// the field that made it true, and one help line here costs less screen
	// than the boxes it explains away did.
	//
	// The forward's own coordinate is named here and shown in the boxes it
	// fills (forwardDisplays); the two say the same thing so that a screen
	// scrolled to either still tells where the run is going.
	if len(forwarded) > 0 {
		picker.Help = "runs through " + tunnelText(conn) + ", which fills " + strings.Join(forwarded, ", ")
	}
	// First, because it changes what every other answer means: a host typed
	// under one environment is not the same value under another, and a picker
	// at the bottom of the form is one you notice after filling it in.
	return append([]plugin.Field{*picker}, fs...)
}

// environmentNotes says, in the box and by field name, when the environment the
// picker names is the thing that answers it.
//
// Two kinds of box open empty under an environment that has an answer for
// them, for two unrelated reasons, and on screen they are the same box: a
// credential, which profileSeed drops on purpose rather than paint a
// passphrase's length in dots, and any input a `secrets:` mapping fills,
// which is empty because Bind is pure — a reference is not resolved until the
// run, and a form seed may neither unlock a store nor reach a cluster to find
// out. The operator's question at either one is "do I have to type this", and
// until this the form could not answer it: an empty password box under
// staging looked identical whether staging supplied the password or nobody
// did.
//
// **The reference is named, the value never is.** `kv:prod-db-password` is
// the name of an entry — configuration this operator wrote, already legible
// one pane over — while the value behind it is the thing the store exists to
// keep off screens. Nothing here could fetch one by mistake even if it tried:
// Fill is the only half that resolves a reference, and it is unreachable from
// a form seed by construction.
//
// settled is the values nothing a reference names can change: the caller's, and
// what the environment states itself (formEnv.settled). A box showing a default, or
// what the base configuration states, is not among them. The reference is what the
// run goes on, over the value on the screen.
//
// Silence when the environment has no answer, which is most boxes on most
// screens. A "not set" under every unconfigured credential is what would make
// the one line that does say something get skipped.
func environmentNotes(c plugin.Capability, fs []plugin.Field, settled map[string]any,
	name string, conn config.Connection,
) map[string]string {
	notes := map[string]string{}
	if name == "" {
		return notes
	}
	refs := map[string]config.SecretRef{}
	for _, r := range conn.SecretRefs() {
		refs[r.Input] = r
	}
	// Beside the fields and not in their help: it is about where the answer comes
	// from and not about what the box is for, so it is said on the row of a box the
	// cursor is not in, where the help is not.
	for _, f := range fs {
		if note := environmentNote(c, f, settled, name, refs); note != "" {
			notes[f.Name] = note
		}
	}
	return notes
}

// environmentNote is one box's clause, or "".
func environmentNote(c plugin.Capability, f plugin.Field, settled map[string]any,
	name string, refs map[string]config.SecretRef,
) string {
	// A box whose value is settled needs no note about where a value would come
	// from: it is what won, and Fill applies that same precedence when the call is
	// finally made.
	//
	// Credentials are the exception, and by construction rather than by
	// choice: profileSeed strips them, so a masked box is empty whether or
	// not the environment fills it — the ambiguity this whole function
	// exists to remove. One does reach the seed, from a plugin's own
	// configuration, and it is the case that most needs the line: the box
	// shows that value in dots while a `secrets:` reference at the profile
	// layer is what the run will actually use.
	if _, won := settled[f.Name]; won && !f.Type.Sensitive() {
		return ""
	}
	if !plugin.ProfileFillable(c, f) {
		return ""
	}
	row := credentialRow{input: f.Name, ref: refs[f.Name]}
	// No environment channel for a labeled instance — see Bind, and
	// credentialRows, which reads the same emptiness the same way. Nor for a
	// connection stated for one call, which Bind gives none for the same reason.
	if config.RefInstance(name) == "" && name != profile.AdHocName {
		row.env = plugin.ProfileEnvVar(name, f.Name)
		_, row.exported = os.LookupEnv(row.env)
	}
	// Cleaned because the reference comes out of the config file, which nothing
	// held to plain text.
	return textclean.Terminal(row.formNote(name))
}

// profileRow is one configured environment and everything the outer pane shows
// about it.
type profileRow struct {
	name string
	p    config.Profile
	// problem is the first reason this environment cannot be used, or "".
	problem string
	// fix is what mends a problem of the environment itself. One of a plugin in it
	// says its own in the inner pane (connRow.fix), one key away.
	fix string
	// note is the first thing worth saying about an environment that works,
	// and not as written — profile.Notes — or "". Never a reason to refuse
	// it, which is what keeps it apart from problem: valid() does not read it.
	note string
	// active is true when this is the one switched on right now.
	active bool
	// until is when the switch lapses, nil for no deadline. Only meaningful
	// while active.
	until *time.Time
	// conns is one entry per plugin this environment configures.
	conns []connRow
	// themed is how many colours of its own the environment applies: the entries
	// of its `theme:` that stand, and not the block as written (profile.ThemeStanding).
	themed int
}

func (r profileRow) valid() bool { return r.problem == "" }

// on says whether the row reads switched on at now, as its state column draws
// it: active, and its window, where it has one, not yet run out.
func (r profileRow) on(now time.Time) bool {
	return r.active && (r.until == nil || now.Before(*r.until))
}

// connRow is one plugin inside an environment: what it sets and where its
// credentials come from.
type connRow struct {
	key     string
	conn    config.Connection
	problem string
	// fix is what mends problem, as `rta profile show` says it after the reason.
	fix string
	// declared is all that the entry's plugin declares, which says what of conn a
	// screen may hold (profile.Shown). Nothing for a plugin that is not registered.
	declared []plugin.Capability
	// note is profileRow.note for this one entry, led by what to write
	// instead.
	note string
	// credentials is one line per Secret input the plugin declares, saying
	// where this environment's value for it comes from.
	credentials []credentialRow
}

func (r connRow) valid() bool { return r.problem == "" }

// credentialRow is where one Secret input's value comes from, if anywhere.
//
// The whole point of the row is that "nowhere" is a legitimate and common
// answer that must not look like an error: an environment pointed at a database
// that trusts the local socket needs no password at all.
type credentialRow struct {
	input string
	// env is the RTA_PROFILE_<NAME>_<INPUT> name — the answer to "how do I
	// give this thing its password", readable whether or not it happens to
	// be set. Empty for a labeled instance, which has no environment
	// channel at all (see Bind); source() and the export-line copy both
	// read the emptiness as "steer at `secrets:` instead".
	env      string
	exported bool
	// ref is the `secrets:` mapping, empty when there is none.
	ref config.SecretRef
}

// unreadable reports whether the reference this environment would read the
// credential from points at a store that does not exist, with nothing exported
// to read it from instead.
//
// The one thing about a mapping the pane can know without a passphrase, asked
// as every other page asks it (kv.RefUnreadable). Whether an entry is in a
// store that exists is not known, which is why the pane says a credential is
// mapped and never that it is resolved: only Fill resolves a reference.
func (c credentialRow) unreadable() bool {
	return kv.RefUnreadable(c.ref, c.exported)
}

// winner names the channel this environment actually reads the credential
// from, and the one it beats — both empty when nothing supplies it.
//
// The decision, split from the wording, because two screens ask it and phrase
// the answer differently: a table cell in this pane, and a clause in the box
// on a run form. Written out twice, the day a third credential channel
// arrives is the day one of them goes on naming a channel that no longer
// wins — and a form whose help disagrees with what the run does is the exact
// failure the picker and the seed were made to agree about.
func (c credentialRow) winner() (won, beaten string) {
	ref := ""
	if c.ref.Scheme != "" {
		ref = profile.ShownRef(c.ref)
	}
	switch {
	case c.exported && ref != "":
		return "$" + c.env, ref
	case c.exported:
		return "$" + c.env, ""
	case ref != "":
		return ref, ""
	}
	return "", ""
}

// source names where the value actually comes from, in resolution order.
func (c credentialRow) source() string {
	won, beaten := c.winner()
	switch {
	case beaten != "":
		return won + " (set — wins over " + beaten + ")"
	case c.exported:
		return won + " (set)"
	case c.unreadable():
		return won + " — no store on this machine yet"
	case won != "":
		return won
	case c.env == "":
		return "not set — a labeled instance takes a `secrets:` reference"
	default:
		return "not set"
	}
}

// formNote is the same answer as a clause in a form's box: what fills this
// input, named rather than shown, or "" when nothing does.
func (c credentialRow) formNote(name string) string {
	won, beaten := c.winner()
	if won == "" {
		return ""
	}
	if c.unreadable() {
		return name + " maps it to " + won + ", and there is no store on this machine yet"
	}
	note := name + " fills it from " + won
	if beaten != "" {
		// Named too, and named as the loser. An operator reading their own
		// `secrets:` line expects it to be the answer, so the box saying only
		// "$RTA_PROFILE_PROD_PASSWORD" would leave them to work out for
		// themselves that a variable in this shell is quietly outranking the
		// file — which is the whole reason the pane spells this precedence
		// out as well.
		note += ", not " + beaten
	}
	return note
}

func (c credentialRow) satisfied() bool {
	won, _ := c.winner()
	return won != ""
}

// profileRows builds the outer pane's contents from the config on disk.
func (m Model) profileRows() []profileRow {
	cfg, err := config.LoadFile()
	if err != nil {
		return nil
	}
	whole := map[string]profile.Problem{}
	perPlugin := map[string]map[string]profile.Problem{}
	for _, p := range profile.Check(cfg, m.installed()) {
		if p.Plugin == "" {
			if _, already := whole[p.Name]; !already {
				whole[p.Name] = p
			}
			continue
		}
		if perPlugin[p.Name] == nil {
			perPlugin[p.Name] = map[string]profile.Problem{}
		}
		if _, already := perPlugin[p.Name][p.Plugin]; !already {
			perPlugin[p.Name][p.Plugin] = p
		}
	}
	// What `rta profile list`, `rta profile show` and `rta doctor` say beside
	// those problems, said here too. Without it this was the one screen
	// calling such an environment ok: `set: db: 20` against a plugin reading
	// 0 to 15 ran database 15 on every call, and the pane an operator opens
	// to see what an environment reaches had no word against it.
	wholeNote := map[string]string{}
	pluginNote := map[string]map[string]string{}
	for _, n := range profile.Notes(cfg, m.installed()) {
		if n.Plugin == "" {
			if _, already := wholeNote[n.Name]; !already {
				wholeNote[n.Name] = n.Reason
				if n.Hint != "" {
					wholeNote[n.Name] += " — " + n.Hint
				}
			}
			continue
		}
		if pluginNote[n.Name] == nil {
			pluginNote[n.Name] = map[string]string{}
		}
		if _, already := pluginNote[n.Name][n.Plugin]; !already {
			// The fix first, then why. The line is cut at the pane's edge,
			// and the reason runs past a hundred columns on its own: in the
			// order `rta profile show` prints them, the value to write was
			// the part no terminal showed.
			pluginNote[n.Name][n.Plugin] = n.Reason
			if n.Hint != "" {
				pluginNote[n.Name][n.Plugin] = n.Hint + " — " + n.Reason
			}
		}
		// The outer pane names the entry and gives the reason alone, as it
		// does a problem; the hint is the inner pane's, one key away, where
		// the band has room for it and the value it is about.
		if _, already := wholeNote[n.Name]; !already {
			wholeNote[n.Name] = n.Plugin + ": " + n.Reason
		}
	}
	sel := profile.LoadSelection()
	active := sel.Name(time.Now())

	rows := make([]profileRow, 0, len(cfg.Profiles))
	for _, name := range cfg.ProfileNames() {
		p := cfg.Profiles[name]
		problem, fix := whole[name].Reason, whole[name].Hint
		conns := make([]connRow, 0, len(p.Plugins))
		for _, key := range p.PluginKeys() {
			conn := p.Plugins[key]
			conns = append(conns, connRow{
				key: key, conn: conn, note: pluginNote[name][key],
				problem: perPlugin[name][key].Reason, fix: perPlugin[name][key].Hint,
				declared:    m.reg.DeclaredBy(config.PluginNamespace(key)),
				credentials: m.credentialRows(name, key, conn),
			})
			if problem == "" && perPlugin[name][key].Reason != "" {
				problem = key + ": " + perPlugin[name][key].Reason
			}
		}
		row := profileRow{name: name, p: p, problem: problem, fix: fix, note: wholeNote[name],
			active: name == active, conns: conns, themed: len(profile.ThemeStanding(cfg, name))}
		// An environment that resolves and cannot be used is graded as `rta
		// profile list` grades it, from the same question and in its sentence: a
		// credential mapped onto a store this machine has not made fails the
		// first call through it, and this pane called it ok beside a third line
		// that said so. Said beside whatever else is noted, since both are true
		// of it, and not for an invalid one, whose problem is the thing to fix.
		if entries := kv.UnreadableEntries(name, p); row.valid() && len(entries) > 0 {
			reason := kv.NoStoreReason(plugin.SurfaceTUI, entries)
			if row.note != "" {
				reason = row.note + "; " + reason
			}
			row.note = reason
		}
		if row.active {
			row.until = sel.Until
		}
		rows = append(rows, row)
	}
	return rows
}

// installed is the registry as a profile check reads it, paired with what
// discovery found and refused to launch — internal/app's withTrust, for the
// same sentence. An entry naming an artifact that is installed and not
// approved is told so, and not that the plugin is missing: a rebuild is what
// produces it, since trust is keyed on the digest, and the pane called it
// "not a registered plugin" where `rta profile list` said to trust it.
func (m Model) installed() profile.Installed {
	return withUntrusted{Registry: m.reg, untrusted: m.untrusted, failed: m.failed}
}

type withUntrusted struct {
	*registry.Registry
	untrusted []pluginhost.Untrusted
	failed    []pluginhost.Failed
}

// MissingHint is what a plugin that is not registered needs, said as the
// command line says it (plugindist.MissingHint). Without it the check's own
// reason carried only the generic pointer at `rta plugin list`, where
// `rta profile set` names the command.
func (w withUntrusted) MissingHint(namespace string) string {
	return plugindist.MissingHint(namespace, w.Plugins(), w.untrusted, w.failed)
}

// Untrusted reports whether discovery found an artifact by this name and did
// not run it.
func (w withUntrusted) Untrusted(namespace string) bool {
	for _, u := range w.untrusted {
		if u.Name == namespace {
			return true
		}
	}
	return false
}

// credentialRows lists every Secret input this plugin declares, and where this
// environment gets it.
//
// Driven off the declaration rather than off what the profile happens to set,
// because the useful thing to show is the credential the connection *needs* —
// an environment with none is the case somebody has to see.
func (m Model) credentialRows(name, key string, conn config.Connection) []credentialRow {
	refs := map[string]config.SecretRef{}
	for _, r := range conn.SecretRefs() {
		refs[r.Input] = r
	}
	inputs := m.credentialInputs(config.PluginNamespace(key))
	out := make([]credentialRow, 0, len(inputs))
	for _, input := range inputs {
		// A labeled instance has no environment channel — see Bind: a
		// variable for `staging/analytics` would be forgeable by naming
		// a profile carefully, so none exists, and showing one here
		// would teach an export that fills the default instead. The
		// empty env is what tells source() and the export-line copy to
		// steer at `secrets:` references.
		env, exported := "", false
		if _, instance, _ := config.SplitKey(key); instance == "" {
			env = plugin.ProfileEnvVar(name, input)
			_, exported = os.LookupEnv(env)
		}
		out = append(out, credentialRow{
			input: input, env: env, exported: exported, ref: refs[input],
		})
	}
	return out
}

// credentialInputs is every Secret input a profile may carry a credential for,
// across the capabilities of one plugin, sorted — what the credentials band of
// the profile pane lists and what an ad hoc connection asks a reference for.
// One question, so the two cannot disagree about which inputs are credentials.
func (m Model) credentialInputs(ns string) []string {
	var out []string
	seen := map[string]bool{}
	for _, c := range m.reg.Capabilities() {
		if plugin.Namespace(c.ID) != ns {
			continue
		}
		for _, f := range c.Inputs {
			if f.Type != plugin.Secret || !plugin.ProfileFillable(c, f) || seen[f.Name] {
				continue
			}
			seen[f.Name] = true
			out = append(out, f.Name)
		}
	}
	sort.Strings(out)
	return out
}

// fillableInputs is every input a `secrets:` mapping may target for this
// plugin, sorted, credentials first.
//
// Wider than credentialRows, deliberately. That list is what a page *about
// credentials* should show — the Secret inputs, the ones with nowhere else to
// come from. What a mapping may actually fill is whatever
// plugin.ProfileFillable admits, which is the same rule internal/profile.Fill
// applies: `user` from a cluster Secret's `username` key is an ordinary thing
// to want, and offering only the Secrets made it unreachable from this screen
// while working perfectly in the file.
//
// Credentials first because they are why somebody opens this, and because a
// picker whose first entry is `database` invites filling in the wrong one.
//
// tunnelled narrows the list to what a mapping can still reach: under a
// `kube:` coordinate the endpoint-role inputs are the forward's — Dial lays
// the endpoint over everything Fill resolved, and checkSecretRefs refuses
// the pair — so offering `host` there is offering a mapping that is fetched
// and discarded on every call.
func (m Model) fillableInputs(key string, tunnelled bool) []string {
	ns := config.PluginNamespace(key)
	creds, others := []string{}, []string{}
	seen := map[string]bool{}
	for _, c := range m.reg.Capabilities() {
		if plugin.Namespace(c.ID) != ns {
			continue
		}
		for _, f := range c.Inputs {
			if !plugin.ProfileFillable(c, f) || seen[f.Name] {
				continue
			}
			seen[f.Name] = true
			if tunnelled && f.Endpoint != plugin.EndpointNone {
				continue
			}
			// A mapping delivers text, and the request readers do not coerce
			// — checkSecretRefs refuses a number or bool target, so offering
			// one invites a file the next screen refuses.
			if f.Type == plugin.Int || f.Type == plugin.Bool || f.Type == plugin.Float {
				continue
			}
			if f.Type.Sensitive() {
				creds = append(creds, f.Name)
			} else {
				others = append(others, f.Name)
			}
		}
	}
	sort.Strings(creds)
	sort.Strings(others)
	return append(creds, others...)
}

// missing counts the credentials this environment needs and does not have.
func (r profileRow) missing() (needed, unset int) {
	for _, c := range r.conns {
		for _, cr := range c.credentials {
			needed++
			if !cr.satisfied() {
				unset++
			}
		}
	}
	return needed, unset
}

// storeless counts the credentials whose only source is a reference into a store
// this machine does not have.
func (r profileRow) storeless() int {
	n := 0
	for _, c := range r.conns {
		for _, cr := range c.credentials {
			if cr.satisfied() && cr.unreadable() {
				n++
			}
		}
	}
	return n
}

// openProfile is the row the inner pane is showing, or the zero value.
func (m Model) openProfile() (profileRow, bool) {
	for _, r := range m.profiles {
		if r.name == m.profileOpen {
			return r, true
		}
	}
	return profileRow{}, false
}

func (m Model) profileFooter() string { return m.footerFor(modeProfiles) }

// profileFooterItems is every key the profiles pane answers.
//
// **`y export lines` was the one hint in the app that named an artifact
// instead of an action.** Every other entry reads as a verb — `u use`, `n
// new`, `d delete` — and `y` is the copy key on every screen that has one, so
// a label that dropped the verb read as though the key exported something,
// or as a stray line of output.
//
// It is also conditional now, on the same reasoning the panes already apply to
// a column: the key copies `export VAR=…` for credentials nothing has set, so
// on an environment where nothing is unset it advertised an action whose whole
// answer was "nothing to export".
func (m Model) profileFooterItems() []hintItem {
	// With nothing configured the pane says "Press n to make one", and the bar
	// offered to select, use, configure and delete what is not there.
	if len(m.profiles) == 0 {
		return []hintItem{leads(item(bindNew)), alias(item(bindBack), "f"), item(bindQuit)}
	}
	// u on the environment that is on switches it off (useSelectedProfile),
	// and a bar that called it "use" there was read as `rta use`, which renews
	// the window: pressed to keep an environment going, it took every
	// profiled reach away mid-task. The toggle stays, the fail-safe direction
	// one keystroke away, and the bar says which way it goes, from what the
	// row's state column says beside it.
	use := item(bindUse)
	if m.profileSel < len(m.profiles) && m.profiles[m.profileSel].on(time.Now()) {
		use = labelled(bindUse, "switch off")
	}
	items := []hintItem{
		item(bindColumn), leads(use), leads(alias(labelled(bindOpen, "plugins"), "right", "l")),
		alias(item(bindConfig), "e"), item(bindNew), item(bindRemove),
	}
	if m.selectedProfileHasUnsetCredential() {
		items = append(items, labelled(bindCopy, "copy export lines"))
	}
	return append(items, alias(item(bindBack), "f"), item(bindQuit))
}

// selectedProfileHasUnsetCredential reports whether the environment under the
// cursor needs a credential that neither the environment nor a mapping
// supplies — which is exactly what `y` writes a line for.
func (m Model) selectedProfileHasUnsetCredential() bool {
	if m.profileSel >= len(m.profiles) {
		return false
	}
	row := m.profiles[m.profileSel]
	if !row.valid() {
		return false
	}
	for _, c := range row.conns {
		for _, cr := range c.credentials {
			// The same rule copyExportLine applies: a labeled instance's
			// credential has no export line to offer, so it must not be
			// what makes the key appear.
			if !cr.satisfied() && cr.env != "" {
				return true
			}
		}
	}
	return false
}

// profileBodyHeight is the room the bands of one of the two panes have, which is
// what that pane's own bar leaves.
func (m Model) profileBodyHeight(screen mode) int {
	return max(m.height-1-lipgloss.Height(m.footerFor(screen))-2, bandHeight)
}

func (m *Model) clampProfileScroll(bodyHeight int) {
	clampBand(m.profileSel, &m.profileScroll, profileBands(m.profiles), bodyHeight, m.paneInner())
}

func (m *Model) clampConnScroll(bodyHeight int) {
	row, _ := m.openProfile()
	clampBand(m.connSel, &m.connScroll, connBands(row), bodyHeight, m.paneInner())
}

// paneInner is the width a band list is drawn at: the pane's, less the border
// its panel keeps. The width is 80 until the terminal says otherwise, as the
// views draw it.
func (m Model) paneInner() int {
	if m.width <= 0 {
		return 80 - 4
	}
	return m.width - 4
}

// profilesView is the outer pane: one band per environment.
func (m Model) profilesView() string {
	header := theme.Title.Render(" rta") + theme.Subtle.Render("  profiles")
	footer := m.profileFooter()

	width := m.width
	if width <= 0 {
		width = 80
	}

	if len(m.profiles) == 0 {
		// The empty state carries the whole idea, because this is where
		// somebody arrives who has never made one. Two sentences and the key
		// that starts it beats a blank pane and a footer.
		body := panel(panelHead{Title: "profiles", Right: "none yet"},
			// The newlines stay outside the styled string: lipgloss pads a
			// multi-line block to its widest line, so a trailing "\n\n"
			// inside Render carries 29 cells of padding into whatever is
			// concatenated after it — the paragraph below used to start a
			// third of the way across the pane.
			theme.Subtle.Render("  No environments configured.")+"\n\n"+
				"  A profile is one environment across every plugin that has\n"+
				"  something in it: "+theme.Key.Render("rta use proj1-staging")+" points pg, s3\n"+
				"  and vault at staging at once, and\n  "+
				theme.Key.Render(plugin.SurfaceTUI.Call("grant.allow",
					plugin.Arg{Name: "target", Value: "pg", Positional: true},
					plugin.Arg{Name: "profile", Value: "proj1-staging"},
					plugin.Arg{Name: "ttl", Value: "1h"}))+"\n"+
				"  lets an agent reach that one for an hour.\n\n  Press "+
				theme.AccentTxt.Render("n")+" to make one.",
			width, m.height-1-lipgloss.Height(footer), true)
		return header + "\n" + body + "\n" + footer
	}

	bands := profileBands(m.profiles)
	inner := width - 4
	scroll := min(max(m.profileScroll, 0), maxBandScroll(bands, m.profileBodyHeight(modeProfiles), inner))
	visible := bandsFit(bands, scroll, m.profileBodyHeight(modeProfiles), inner)

	right := fmt.Sprintf("%d configured", len(m.profiles))
	if scroll > 0 || scroll+visible < len(m.profiles) {
		right = fmt.Sprintf("%d-%d of %d", scroll+1,
			min(scroll+visible, len(m.profiles)), len(m.profiles))
	}
	body := panel(panelHead{Title: "profiles", Right: right},
		renderBands(bands, m.profileSel, scroll, visible, inner),
		width, m.height-1-lipgloss.Height(footer), true)
	return header + "\n" + body + "\n" + footer
}

// profileBands is the outer pane's list: one band per environment, and under the
// band of one that runs otherwise than it was written the whole of why.
func profileBands(rows []profileRow) []band {
	bands := make([]band, 0, len(rows))
	for _, row := range rows {
		b := band{
			name:    row.name,
			right:   []string{profileState(row), profileStatus(row)},
			detail:  []string{profileCovers(row)},
			problem: row.problem,
			note:    row.fix,
		}
		// The problem wins when there is one. An environment that cannot resolve has
		// nothing useful to say about its credentials, and showing both invites
		// somebody to fix the wrong thing.
		if row.valid() {
			b.detail, b.note = append(b.detail, profileDetail(row)), row.note
		}
		bands = append(bands, b)
	}
	return bands
}

// warnNote is the reason an environment is `warn`, which is the one thing the
// word does not say: the entry that does not do what its file states, and how.
// An environment that cannot be used says its problem on the line a note would
// take, and has no note of its own.
func warnNote(row profileRow) string {
	if row.valid() {
		return row.note
	}
	return ""
}

// profileState is the "am I in production" fact, and the one somebody scans
// for. A deadline is shown as time remaining rather than a timestamp, because
// "23m left" is the form of the answer to the question being asked.
func profileState(row profileRow) string {
	if !row.active {
		return theme.Subtle.Render("—")
	}
	if row.until == nil {
		return theme.GoodText.Render("[on]")
	}
	left := time.Until(*row.until)
	if left <= 0 {
		return theme.Subtle.Render("—")
	}
	return theme.GoodText.Render("[on · " + format.Left(left) + " left]")
}

// profileStatus is the word `rta profile list` gives the same environment:
// invalid, warn for one that runs otherwise than written or reads a store this
// machine has not made, ok.
func profileStatus(row profileRow) string {
	if !row.valid() {
		return theme.Grade(view.GradeFail).Render("invalid")
	}
	if row.note != "" {
		return theme.Grade(view.GradeWarn).Render("warn")
	}
	return theme.Grade(view.GradeOK).Render("ok")
}

// profileCovers is the second line: which plugins this environment reaches.
func profileCovers(row profileRow) string {
	if len(row.p.Plugins) == 0 {
		return theme.WarnText.Render("covers nothing — no plugins configured")
	}
	// **Styled per segment, never as one assembled string.** A style applied
	// over text that already carries ANSI ends at the first reset inside it:
	// the separator emits its own colour and then `ESC[m`, so wrapping the
	// joined string left the first plugin faded and every one after it in the
	// terminal's default — `pg@…` dim, `s3@…` and `vault@…` bright white,
	// which read as a status difference between plugins that does not exist.
	//
	// Cleaned per segment for the same reason it is styled per segment: a
	// plugin key and a note are whatever the config file holds, and a band's
	// detail line is documented as already styled, so the renderer cannot
	// clean it afterwards without stripping the colour this function just
	// applied. The data is cleaned; the styling is added after.
	keys := row.p.PluginKeys()
	styled := make([]string, 0, len(keys))
	for _, key := range keys {
		styled = append(styled, theme.Subtle.Render(textclean.Terminal(key)))
	}
	detail := strings.Join(styled, theme.Subtle.Render(" · "))
	// The screen the environment shows, when it states one, because the pane
	// that lists what an environment is would otherwise be silent about the one
	// thing in it that is not a connection — and a block written in the entry
	// is then a part of the entry nobody can see from here.
	//
	// First, because the line is cut at the edge of the pane and the connections
	// are as long as the environment has them, pins included: after them the screen
	// was the part that fell off, on the environment with the most to say.
	if screen := profileScreen(row.p.Dashboard); screen != "" {
		detail = theme.Subtle.Render(textclean.Terminal(screen)) + theme.Subtle.Render(" · ") + detail
	}
	// That switching to it changes what the screen looks like, said where the
	// profile is listed. Counted and not spelled: which colours is `show`'s, and
	// the pane has the one line. What is applied is counted: an entry the palette
	// leaves out paints nothing, and the note beside this says so.
	if row.themed > 0 {
		detail += theme.Subtle.Render(" · ") + theme.Subtle.Render(format.CountOf(row.themed, "theme colour"))
	}
	// A note takes the place of the operator's own, as it takes the Note
	// column in `rta profile list`: the credential line under this one is
	// still true of an environment that works, where a problem replaces it,
	// and "the shared cache" says less than the database it is not reading.
	//
	// The note is not on this line. It ran to a hundred columns and was cut at
	// the edge of the pane, where the clause that says what to do was; the band
	// draws it under its lines, wrapped (band.note).
	if row.p.Note != "" && warnNote(row) == "" {
		detail += theme.Subtle.Render(" · " + textclean.Terminal(row.p.Note))
	}
	return detail
}

// profileScreen is what an environment shows on the dashboard, in the words the
// pane's second line has room for: the view it selects, or the count of tiles on
// the screen it writes in its own entry. Nothing when it states neither.
func profileScreen(d config.ProfileDashboard) string {
	switch {
	case d.Inline != nil:
		return "own screen, " + format.Count(len(d.Inline.Tiles)+len(d.Inline.Add), "tile", "tiles")
	case len(d.Names) > 1:
		return format.Count(len(d.Names), "screen", "screens") + ", first " + d.Names[0]
	case len(d.Names) == 1:
		return "screen " + d.Names[0]
	}
	return ""
}

// profileDetail is the third line of an environment that works: how much of it is
// ready.
func profileDetail(row profileRow) string {
	needed, unset := row.missing()
	storeless := row.storeless()
	// **Mapped, never resolved.** This pane is offline by design — a reference is
	// fetched by Fill and by nothing that draws a screen — so what it can say is
	// that every credential has a source named, and that a reference into the
	// store has somewhere to point. It said "resolved", and one pointing at a
	// store this machine does not have read as ready beside a call that then
	// failed on it.
	switch {
	case needed == 0:
		return theme.Subtle.Render("no credential needed")
	case unset == 0 && storeless == 0:
		return theme.Subtle.Render(format.CountOf(needed, "credential") + " mapped")
	case unset == 0:
		return theme.WarnText.Render(fmt.Sprintf("%s mapped · no store on this machine yet",
			format.CountOf(needed, "credential")))
	default:
		return theme.WarnText.Render(fmt.Sprintf("%s · %d not set",
			format.CountOf(needed, "credential"), unset))
	}
}

// connsView is the inner pane: one band per plugin in an environment.
func (m Model) connsView() string {
	row, ok := m.openProfile()
	if !ok {
		return m.profilesView()
	}
	header := theme.Title.Render(" rta") +
		theme.Subtle.Render("  profiles · ") + theme.Key.Render(textclean.Terminal(row.name))
	footer := m.footerFor(modeProfilePlugins)

	width := m.width
	if width <= 0 {
		width = 80
	}

	if len(row.conns) == 0 {
		body := panel(panelHead{Title: row.name, Right: "no plugins"},
			theme.Subtle.Render("  This environment configures no plugin yet.")+"\n\n"+
				"  Press "+theme.AccentTxt.Render("n")+" to add one — pick the plugin, then\n"+
				"  fill in what this environment changes about it.",
			width, m.height-1-lipgloss.Height(footer), true)
		return header + "\n" + body + "\n" + footer
	}

	bands := connBands(row)
	inner := width - 4
	scroll := min(max(m.connScroll, 0), maxBandScroll(bands, m.profileBodyHeight(modeProfilePlugins), inner))
	visible := bandsFit(bands, scroll, m.profileBodyHeight(modeProfilePlugins), inner)

	right := fmt.Sprintf("%d configured", len(row.conns))
	if scroll > 0 || scroll+visible < len(row.conns) {
		right = fmt.Sprintf("%d-%d of %d", scroll+1,
			min(scroll+visible, len(row.conns)), len(row.conns))
	}
	body := panel(panelHead{Title: row.name, Right: right},
		renderBands(bands, m.connSel, scroll, visible, inner),
		width, m.height-1-lipgloss.Height(footer), true)
	return header + "\n" + body + "\n" + footer
}

// connBands is the inner pane's list: one band per plugin the environment
// configures, with the whole of the note, or of the problem and what mends it, under
// the one that has it.
func connBands(row profileRow) []band {
	bands := make([]band, 0, len(row.conns))
	for _, c := range row.conns {
		status := theme.Grade(view.GradeOK).Render("ok")
		b := band{name: c.key, detail: []string{connSummary(c)}, problem: c.problem, note: c.note}
		switch {
		case !c.valid():
			status, b.note = theme.Grade(view.GradeFail).Render("invalid"), c.fix
		case c.note != "":
			status = theme.Grade(view.GradeWarn).Render("warn")
		}
		if c.valid() {
			b.detail = append(b.detail, connDetail(c))
		}
		b.right = []string{status}
		bands = append(bands, b)
	}
	return bands
}

// connSummary renders the overlay compactly: the values, not the key names,
// because "host=prod.db.internal" is what tells somebody which connection this
// is and "host, port, database" tells them nothing they did not already know.
func connSummary(c connRow) string {
	keys := make([]string, 0, len(c.conn.Set))
	for k := range c.conn.Set {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	fenced := make([]string, 0, len(c.conn.Only))
	for k := range c.conn.Only {
		fenced = append(fenced, k)
	}
	sort.Strings(fenced)
	if len(keys) == 0 && len(fenced) == 0 {
		return theme.Subtle.Render("sets nothing — the plugin's own configuration applies")
	}
	parts := make([]string, 0, len(keys)+len(fenced))
	for _, k := range keys {
		shown, _ := profile.Shown(c.declared, k, c.conn.Set[k])
		parts = append(parts, textclean.Terminal(fmt.Sprintf("%s=%v", k, shown)))
	}
	// After the defaults and said as what it is: a list nothing outside can be
	// named from. Shown because the form beside this pane does not edit it, so
	// the pane is the one place in the TUI that says a connection is fenced.
	for _, k := range fenced {
		shown, _ := profile.Shown(c.declared, k, c.conn.Only[k])
		parts = append(parts, textclean.Terminal("only "+k+"="+fenceText(shown)))
	}
	return theme.Subtle.Render(strings.Join(parts, " "))
}

// fenceText is an allowlist as the pane prints it: its entries joined by a
// bar, so "staging|staging-jobs" reads as the alternatives it is.
func fenceText(list any) string {
	entries, isList := plugin.FenceList(list)
	if !isList {
		return fmt.Sprint(list)
	}
	parts := make([]string, len(entries))
	for i, e := range entries {
		parts[i] = fmt.Sprint(e)
	}
	return strings.Join(parts, "|")
}

// connDetail is the credential line under one plugin whose entry works. Cleaned
// before it is styled, for profileCovers's reason; a credential's source is a
// `secrets:` reference exactly as the file has it.
//
// A note is not here: it used to take this line as a problem does, so that the
// value to write instead was what the pane showed, and the credentials it covered
// were counted one pane out. It has lines of its own under the band now, wrapped,
// and the line says where each credential comes from for an entry that works
// otherwise than written as for any other.
func connDetail(c connRow) string {
	if len(c.credentials) == 0 {
		return theme.Subtle.Render("no credential needed")
	}
	parts := make([]string, 0, len(c.credentials))
	for _, cr := range c.credentials {
		text := textclean.Terminal(cr.input + ": " + cr.source())
		if !cr.satisfied() || cr.unreadable() {
			parts = append(parts, theme.WarnText.Render(text))
			continue
		}
		parts = append(parts, theme.Subtle.Render(text))
	}
	return strings.Join(parts, theme.Subtle.Render(" · "))
}

// tunnelText names a connection's forward the way its profile states it:
// "the kube forward to prod/svc/db:5432", "the ssh forward via bastion".
func tunnelText(conn config.Connection) string {
	switch conn.TunnelKey() {
	case "kube":
		return "the kube forward to " + textclean.Setting(conn.Kube)
	case "ssh":
		return "the ssh forward via " + textclean.Setting(conn.SSH)
	}
	return "a tunnel"
}
