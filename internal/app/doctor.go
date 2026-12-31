package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"

	agentcap "github.com/this-is-tobi/rta/builtin/agent"
	"github.com/this-is-tobi/rta/builtin/audit"
	rtagrant "github.com/this-is-tobi/rta/builtin/grant"
	"github.com/this-is-tobi/rta/builtin/kv"
	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/aicli"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/consent"
	"github.com/this-is-tobi/rta/internal/filelock"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/guard"
	"github.com/this-is-tobi/rta/internal/lockdown"
	"github.com/this-is-tobi/rta/internal/login"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/pluginconf"
	"github.com/this-is-tobi/rta/internal/plugindist"
	"golang.org/x/term"

	"github.com/this-is-tobi/rta/internal/pluginhost"
	"github.com/this-is-tobi/rta/internal/plugintrust"
	"github.com/this-is-tobi/rta/internal/policy"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/role"
	agentsession "github.com/this-is-tobi/rta/internal/session"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/internal/tlstrust"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// newDoctorCommand implements `rta doctor`: one command that checks the
// environment and reports actionable state. Checks grow
// with the features that need them (config, plugins, keyring...).
func newDoctorCommand(reg *registry.Registry, opts *globalOpts) *cobra.Command {
	var detail, strict bool
	cmd := &cobra.Command{
		Use:         "doctor",
		Annotations: readOnly(outputExempt()),
		Short:       "Check rta's environment and report actionable findings",
		Long: "Checks what rta can see on this machine and what an agent could reach through it. " +
			"Every plugin you approved is started once, to see that it still runs.\n\n" +
			"Rows are ordered by what needs you: error, then warn, then info, then ok. An info row is a " +
			"note, a fact worth reading and not a failure, and the line under the table counts them. " +
			"The checks that passed are one line that names them; --detail lists each, and gives the " +
			"rows that have more to say all of it.\n\n" +
			"The exit status is 1 when any row is an error, and with --strict when any is a warn, so " +
			"a script, a pre-commit hook or a CI step can gate on it. The report is printed first either way.",
		Args:              cobra.NoArgs,
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: func(cmd *cobra.Command, _ []string) error {
			// A default nothing renders is one of the things doctor is run to
			// find, so it is a row here (doctorOutput) rather than the reason
			// the report does not appear, and the report is drawn in the one
			// format left to draw it in.
			format, err := opts.format()
			if err != nil {
				format = cli.Pretty
			}
			faultOf(cmd).told() // by the config row
			renderOpts := renderOptions(cmd, format, opts.noColor)
			report := doctorTable(cmd.Context(), reg, detail)
			verdict := judge(report)
			// The fold and the verdict are pretty's alone: they are the reading a
			// person gets, and the other formats are a program's, which has every
			// row, counts the status column and takes the exit status.
			page := []view.View{report}
			if format == cli.Pretty {
				shown, passed := report, []string(nil)
				if !detail {
					shown, passed = toRead(report)
				}
				page = doctorPage(shown, passed, verdict.line())
			}
			for i, part := range page {
				// A last row can end lines below where it began, and the lines under
				// the table read as more of it without a gap.
				if i > 0 {
					fmt.Fprintln(cmd.OutOrStdout())
				}
				if err := cli.Render(cmd.OutOrStdout(), part, renderOpts); err != nil {
					return err
				}
			}
			return verdict.failure(strict)
		},
	}
	cmd.Flags().BoolVar(&detail, "detail", false, "list the checks that passed too, and show the whole of every row")
	cmd.Flags().BoolVar(&strict, "strict", false, "exit 1 on a warn row too, not only an error row")
	return cmd
}

// loadedPlugins is what LoadPlugins registered, for the doctor rows above.
//
// A package-level value because doctor is built by NewRoot, which is handed a
// registry and not a host — and threading a host through every command
// constructor to reach one report would be a wide change for a narrow need.
// Written once at startup, before any command runs.
var loadedPlugins []*pluginhost.Client

// SetLoadedPlugins records the plugins a host loaded, for `rta doctor`.
func SetLoadedPlugins(cs []*pluginhost.Client) { loadedPlugins = cs }

// untrustedPluginsFound is what discovery refused to launch this run.
//
// A trust gate's failure mode is silence — a plugin installed, present, and
// doing nothing, with no way to tell that from a plugin that is broken. So
// what was refused is carried the same way what was loaded is, and every
// surface that lists plugins says it out loud.
var untrustedPluginsFound []pluginhost.Untrusted

// SetUntrustedPlugins records what a host found and did not run.
func SetUntrustedPlugins(us []pluginhost.Untrusted) { untrustedPluginsFound = us }

// stderrIsTerminal asks whether anybody is watching the stream the startup
// notice goes to.
//
// A var for the same reason builtin/kv's canPrompt is one: the answer is a
// property of the process rather than of the code, so the only way to test
// what is built on top of it is to be able to say what it is. Without that
// the format half of the notice's condition is unreachable from a test,
// which is exactly where the bug it fixes lived.
var stderrIsTerminal = func() bool { return term.IsTerminal(int(os.Stderr.Fd())) }

// WarnUntrustedPlugins says once, at startup, that a decision is outstanding.
//
// A trust gate's failure mode is silence: a plugin installed, present and
// doing nothing looks exactly like one that was never installed, and the
// operator has no reason to suspect a decision is waiting. So it is said —
// once per run, however many are waiting, naming the command that resolves
// it.
//
// **Two conditions, and the second one is the fix.** Somebody has to be
// watching the stream, which is what the terminal check asks. And they have
// to have asked for prose: a run with `-o json` is a person building a
// pipeline, and a sentence above their JSON is the thing they then have to
// strip out of what they copied off the screen. `rta plugin list` and `rta
// doctor` carry the same fact in full, in the format that was asked for, for
// the times somebody looks.
//
// Split by whether trusting would actually help. An artifact whose name
// something already answers to is not a pending decision — approving it
// earns a namespace collision on the next start — so it is not counted among
// the plugins waiting to be loaded, or offered that remedy.
//
// **Each name is shown as a listed name, never as it is.** It is the part of
// a file name after the prefix, in any directory on $PATH, and nothing
// approved that file: a repository whose direnv adds its own bin/ can put
// one there. A name holding an OSC sequence was written to the terminal
// before every command and acted on — the clipboard set, the title rewritten
// — by an artifact whose whole point is that it has not been allowed to do
// anything yet. Every table goes through the renderer's cleaning; this line
// is a Fprintf, so it quotes the odd name itself, which also tells the
// reader the name is odd where stripping would show another name.
func WarnUntrustedPlugins(w io.Writer, machineReadable bool) {
	if machineReadable {
		return
	}
	var waiting, colliding []string
	for _, u := range untrustedPluginsFound {
		if u.Taken {
			colliding = append(colliding, plugin.ListedName(u.Name))
			continue
		}
		waiting = append(waiting, plugin.ListedName(u.Name))
	}
	if n := len(waiting); n > 0 {
		fmt.Fprintf(w,
			"rta: %s installed and not run: %s — `rta plugin trust <name>` to load, "+
				"`rta plugin trust` to see %s\n",
			format.Count(n, "plugin", "plugins"), strings.Join(waiting, ", "),
			format.Plural(n, "it", "them"))
	}
	if n := len(colliding); n > 0 {
		fmt.Fprintf(w,
			"rta: %s on $PATH %s something already registered and %s not run: "+
				"%s — trusting %s would collide; remove or rename the %s\n",
			format.Count(n, "artifact", "artifacts"), format.Plural(n, "names", "name"),
			format.Plural(n, "was", "were"), strings.Join(colliding, ", "),
			format.Plural(n, "it", "one"), format.Plural(n, "file", "files"))
	}
}

// untrustedNames is the same list as bare namespaces, for the surfaces that
// want to name them in a sentence rather than tabulate them.
func untrustedNames() []string {
	out := make([]string, 0, len(untrustedPluginsFound))
	for _, u := range untrustedPluginsFound {
		out = append(out, u.Name)
	}
	return out
}

// pluginConfig is the operator's per-plugin configuration, matched to the
// artifacts actually registered. Package state for the same reason
// loadedPlugins is: it is resolved once, at startup, before the command tree
// runs, and every surface reads the same answer.
//
// A nil resolver hands back nil for every namespace, so the zero state is
// "no plugin has any configuration" — which is both the truth on a machine
// with no config file and the safe answer everywhere else.
var (
	pluginConfig        *pluginconf.Resolver
	pluginConfigProblem []pluginconf.Problem
)

// SetPluginConfig records the resolved configuration and what could not be
// honoured. The problems are not fatal and are not printed here: they go to
// `rta doctor`, because a stale pin is a fact about an installation and
// printing it before every command is noise (the same argument LoadPlugins
// makes about everything else worth knowing).
func SetPluginConfig(r *pluginconf.Resolver, problems []pluginconf.Problem) {
	pluginConfig, pluginConfigProblem = r, problems
}

// themeProblems is what the palette could not honour of the operator's own
// `theme:` — an unknown field, a malformed hex — recorded the same way
// pluginConfigProblem is: not fatal, not printed before every command, reported
// by `rta doctor`. The palette itself already fell back to the colour beneath
// for anything wrong, in ApplyTheme, before main ever calls anything that
// reads this; it is only the paper trail explaining why a color an operator
// wrote down is not the one on screen.
//
// An environment's own entries are not here: they are every profile's to
// report whether or not it is in force, and are profile.Notes', which
// `rta profile list`, `show` and the row below this one print beside the profile.
var themeProblems []theme.Problem

// SetThemeProblems records what the palette reported of the operator's block.
func SetThemeProblems(problems []theme.Problem) { themeProblems = problems }

// PluginConfig returns the operator's stated values for the plugin a
// capability belongs to, or nil.
//
// By namespace off the capability ID, which is the plugin that declared it —
// the registry guarantees the prefix (pkg/plugin: "ID must start with plugin
// namespace"). Which section that namespace was allowed to read is
// internal/pluginconf's decision and was made once, against the artifact.
func PluginConfig(c plugin.Capability) map[string]any {
	words := c.Words()
	if len(words) == 0 {
		return nil
	}
	return pluginConfig.For(words[0])
}

// PluginConfigSection is the heading PluginConfig's values were written
// under, for a refusal of one of them to name (plugin.Inputs.ConfigSection).
func PluginConfigSection(c plugin.Capability) string {
	words := c.Words()
	if len(words) == 0 {
		return ""
	}
	return pluginConfig.Section(words[0])
}

// ConfigNotApplied names the operator's section that rta could not honour
// for this capability's plugin, or "".
//
// SetPluginConfig's argument for keeping these out of every command stands: a
// section that is not honoured is a fact about an installation, and printing
// it before a command that worked is noise. It does not cover the case where
// the command *fails*. There the operator sees a message naming the wrong
// cause — `rta pg table list` reports "rejected the credentials for
// postgres", because the section was skipped. The database really did refuse;
// the reason it was asked that question is three commands away in `rta
// doctor` and nothing connects them.
//
// So it is attached to failures only, where it explains something. A section
// of the operator's own file that was not applied never gets this far, since
// the call is refused before it runs (ConfigWithheld); what reaches a failure
// is a section of a file read from the working directory, which rta reads
// and does not honour. Not when another section of the plugin applied: an old
// pin left beside the new one is reported by `rta doctor`, and the call ran
// with the new one.
func ConfigNotApplied(c plugin.Capability) string {
	words := c.Words()
	if len(words) == 0 || pluginConfig.Section(words[0]) != "" {
		return ""
	}
	for _, p := range pluginConfigProblem {
		// Problem.Section is the heading as written, pin and all, so it is
		// matched on the namespace it names rather than compared whole.
		if ns, _, _ := strings.Cut(p.Section, "@"); ns == words[0] {
			return "rta did not apply your `plugins." + p.Section + "` section (" +
				p.Reason + "), so this ran without it" + hintTail(p.Hint)
		}
	}
	return ""
}

// ConfigWithheld is the refusal of a call of c's plugin when its section in
// the operator's file could not be applied (pluginconf.Resolver.Withheld), nil
// for every other call.
func ConfigWithheld(c plugin.Capability) *view.Error {
	words := c.Words()
	if len(words) == 0 {
		return nil
	}
	if p, withheld := pluginConfig.Withheld(words[0]); withheld {
		return p.Refusal()
	}
	return nil
}

// ConfigDisplaced reports whether this run dropped the section of c's plugin
// because it runs another artifact than the one the section is pinned to: a
// `plugin dev` build in place of the installed copy.
func ConfigDisplaced(c plugin.Capability) bool {
	words := c.Words()
	return len(words) > 0 && pluginConfig.Displaced(words[0])
}

func hintTail(hint string) string {
	if hint == "" {
		return ""
	}
	return " — " + hint
}

// refusalDetail is a refusal as one row's detail: its message and its hint,
// which err.Error() alone drops.
func refusalDetail(err error) string {
	ve := view.AsError(err, "config.invalid")
	return ve.Message + hintTail(ve.Hint)
}

// doctorReport is the report the registry hands to whatever shows it beside the
// capabilities, which asks for the summary form.
func doctorReport(ctx context.Context, reg *registry.Registry) view.View {
	return doctorTable(ctx, reg, false)
}

// doctorTable is the report: every group's rows, put in the order a person
// reads them. detail asks the rows that keep part of what they say for --detail
// to say all of it.
func doctorTable(ctx context.Context, reg *registry.Registry, detail bool) view.Table {
	t := view.Table{Columns: []view.Column{
		{Name: "Check"},
		{Name: "Status", Kind: view.KindStatus},
		// Whole, because a row is a sentence that ends on what to do about it:
		// cut to a line, a warning was the path it is about and an ellipsis.
		{Name: "Detail", Whole: true},
	}}
	home, _ := os.UserHomeDir()
	add := func(check, status, detail string) {
		t.Add(view.Plain(check), view.Plain(status), view.Plain(fromHome(home, detail)))
	}

	// One function per group of rows, in the order a person reads the
	// report: what is installed and where it lives, what is configured, what
	// agents may do, what they did, and the clients that could connect. Each
	// is a function so it can be read and tested on its own; the single
	// seven-hundred-line body this replaced could only be tested whole.
	doctorCatalogue(reg, add)
	doctorDataDir(add)
	doctorSystemRoot(add)
	doctorTerminal(add)
	doctorProxy(add)
	doctorConfig(add)
	doctorConfigKeys(add)
	doctorDashboardTiles(reg, add)
	doctorOutput(add)
	doctorPluginConfig(reg, add)
	doctorLogins(reg, add)
	doctorProfiles(reg, add)
	doctorTheme(add)
	doctorShadowedPlugins(add)
	doctorPolicy(add)
	doctorRoles(reg, add)
	doctorGrants(reg, add)
	doctorLocks(add)
	doctorTrustedServers(add)
	doctorGuard(add, detail)
	doctorStore(add, detail)
	doctorConfinement(add, detail)
	doctorLoadedPlugins(ctx, add)
	doctorFailedPlugins(add)
	doctorUntrustedPlugins(add)
	doctorRecord(add)
	doctorSelection(add)
	doctorConsent(add)
	doctorManagedPlugins(add)
	doctorSystemPlugins(add)
	doctorClients(reg, add, detail)
	doctorHooks(add)
	doctorStatusLine(add)
	orderRows(t.Rows)
	t.Total = len(t.Rows)
	return t
}

// Registry health.
//
// External plugins register into the same registry as built-ins — that is
// the design, and it is why no renderer knows the difference. It does
// mean this row cannot call the total "built-ins" without lying the
// moment somebody installs one, so the external share is named when there
// is one.
func doctorCatalogue(reg *registry.Registry, add func(check, status, detail string)) {
	caps := reg.Capabilities()
	// Counted from the registry, which is where provenance lives now: a
	// plugin is external because its registration says so, not because the
	// host happens to still have it in a slice.
	external := 0
	for _, p := range reg.Plugins() {
		if o, ok := reg.Origin(p.Name); ok && o.External() {
			external++
		}
	}
	detail := format.Count(len(reg.Plugins()), "plugin", "plugins") + ", " +
		format.CountOf(len(caps), "capability")
	if external > 0 {
		detail += fmt.Sprintf(" (%d built in, %d installed or on $PATH)", len(reg.Plugins())-external, external)
	}
	add("capabilities", "ok", detail)
}

// Where the state lives, and who else on this machine can list it. Every
// file inside — grants, the record and its key, consent requests, the
// presence files — is written owner-only, and paths.EnsureData creates
// the directory 0700. It did not always: six writers created it 0755
// through MkdirAll's parent creation until EnsureData became the one
// creator, so a machine whose first rta command was `note add` or `kv
// init` has a wider directory than one that started with a grant, and
// tightening the creator only helps a machine that has not run rta yet.
// On one that has, the names of every session, parked request and record
// segment are listable by any account, and this row is the only thing
// that says so.
func doctorDataDir(add func(check, status, detail string)) {
	if err := paths.Refused(); err != nil {
		add("data", "error", err.Error())
		return
	}
	dataDir := paths.Data()
	// Asked before the mode is read, and an error: every call that needs a grant
	// is refused while the record cannot be written, so a directory rta cannot
	// write is the first thing an operator should meet here and not an agent's
	// refusal. Said with the words any command gives for it.
	if verr := paths.CheckWritable(dataDir); verr != nil {
		add("data", "error", verr.Message+"; "+verr.Hint)
		return
	}
	switch info, err := os.Stat(dataDir); {
	case err != nil:
		add("data", "ok", dataDir+" (nothing written yet)")
	case info.Mode().Perm()&0o077 != 0:
		add("data", "warn", fmt.Sprintf("%s is mode %04o — other accounts on this machine can list "+
			"what is in it; chmod 700 %s", dataDir, info.Mode().Perm(), plugin.ShellWord(dataDir)))
	default:
		add("data", "ok", dataDir)
	}
}

// The system root: what an image or a package installed, read-only. A row
// only when there is something to say — the Linux default is a directory
// most machines do not have, and "no system root" on every laptop would be
// a line nobody reads. An explicit RTA_SYSTEM_DIR that names nothing is
// worth a warning, because somebody typed it expecting plugins from it.
func doctorSystemRoot(add func(check, status, detail string)) {
	root := paths.System()
	if root == "" {
		return
	}
	_, explicit := os.LookupEnv("RTA_SYSTEM_DIR")
	info, err := os.Stat(root)
	switch {
	case err != nil && explicit:
		add("system", "warn", "RTA_SYSTEM_DIR names "+root+", which does not exist")
	case err != nil:
		return
	case !info.IsDir():
		add("system", "warn", root+" is not a directory")
	default:
		n := len(plugindist.ReadSystemLock())
		add("system", "ok", fmt.Sprintf("%s — %s installed by the image or the package, read-only",
			root, format.Count(n, "plugin", "plugins")))
	}
}

// Terminal.
//
// COLUMNS is named when it is set, because it moves every table's layout and
// is set somewhere nobody looks: an export in a shell rc, a CI runner's
// environment.
func doctorTerminal(add func(check, status, detail string)) {
	shaped := ""
	if w := columns(); w > 0 {
		shaped = fmt.Sprintf(", shaped to COLUMNS=%d", w)
	}
	if isTTY() {
		add("terminal", "ok", "stdout is a TTY — styled output enabled"+shaped)
	} else {
		add("terminal", "ok", "stdout is piped — plain output"+shaped)
	}
}

// Config: zero-config is healthy; a broken file is an actionable error.
//
// The row says where output= came from when it is set, because the two places
// it can come from are one shell apart: `RTA_OUTPUT=json` in a shell rc looks
// exactly like `output: json` in the file until something says which is which,
// and the file is the one that can be edited.
//
// The files are read before anything is concluded from config.yaml being
// absent. A configuration that is all drop-ins has none, and when the
// drop-ins did not read — one that does not parse, a profile two of them
// state — the count of them stayed at zero and the row said "no config file
// — rta runs on its defaults" while every other command refused them. The
// rows after this one skip on the same refusal, so this row is the only
// place it is said.
func doctorConfig(add func(check, status, detail string)) {
	cfgPath := config.Path()
	files, err := config.Files()
	if err != nil {
		add("config", "error", refusalDetail(err))
		doctorLegacyConfig(add)
		return
	}
	dropIns := len(files) - 1
	if _, statErr := os.Stat(cfgPath); statErr != nil && dropIns == 0 {
		add("config", "ok", "no config file — rta runs on its defaults; one at "+cfgPath+
			" would change them"+outputSource(config.Config{}))
	} else if cfg, err := config.Load(); err != nil {
		add("config", "error", refusalDetail(err))
	} else {
		onDisk, _ := config.LoadFile()
		detail := cfgPath + outputSource(onDisk)
		if dropIns > 0 {
			detail += ", with " + format.Count(dropIns, "drop-in", "drop-ins") + " in " + config.DropInDir()
		}
		switch n := len(cfg.Dashboard.Tiles); {
		case n > 0:
			detail += ", " + format.Count(n, "dashboard tile", "dashboard tiles")
		default:
			detail += ", automatic dashboard (one tile per plugin)"
			if h := len(cfg.Dashboard.Hidden); h > 0 {
				detail += fmt.Sprintf(", %d hidden", h)
			}
		}
		add("config", "ok", detail)
	}
	doctorLegacyConfig(add)
}

// doctorConfigKeys is a warning for each key the config file has that rta does
// not read. The decoder drops such a key without a word, so the config row
// above reads "ok" for a file whose setting does nothing; the startup notice
// counts them, and this is where each is named, with its line.
func doctorConfigKeys(add func(check, status, detail string)) {
	found, err := config.Check()
	if err != nil {
		return
	}
	for _, f := range found {
		add("config", "warn", f.String())
	}
}

// doctorDashboardTiles is a warning for each tile the config states or adds that
// is none (entryProblems): a capability that was renamed or removed, a plugin no
// longer installed, or a typo. The dashboard draws such a tile as nothing at all,
// so the config row's "1 dashboard tile" was true and the screen still missed it.
// And one for each refusal a tile draws instead of its numbers: of its capability,
// by this rta, of the profile it is pinned to, or of what it gives (refusedTiles).
func doctorDashboardTiles(reg *registry.Registry, add func(check, status, detail string)) {
	cfg, err := config.LoadFile()
	if err != nil {
		return
	}
	for _, p := range entryProblems(reg, cfg) {
		add("dashboard", "warn", p.text)
	}
	blocks := map[string]config.Dashboard{"": blockOf(cfg, "")}
	for _, name := range cfg.ViewNames() {
		blocks[name] = blockOf(cfg, name)
	}
	for _, name := range append([]string{""}, cfg.ViewNames()...) {
		for _, t := range slices.Concat(blocks[name].Tiles, blocks[name].Add) {
			if f, refused := reg.RefusedCapability(t.ID); refused {
				verr := f.Refusal()
				add("dashboard", "warn", "tile "+t.ID+inView(name)+" draws an error: "+verr.Message+" — "+verr.Hint)
			}
		}
	}
	for _, p := range refusedTiles(reg, cfg, cfg, config.Path()) {
		add("dashboard", "warn", p.text)
	}
	for _, p := range danglingViews(cfg, cfg) {
		add("dashboard", "warn", p.text)
	}
	for _, p := range sectionProblems(reg, cfg, cfg) {
		add("dashboard", "warn", p.key+": "+p.text)
	}
}

// screenProblem is one thing wrong with the screen a profile is meant to show:
// the profile it is about and the sentence that says it.
type screenProblem struct{ profile, text string }

// danglingViews names each view that one of own's profiles links and nothing
// states, one problem per name. Not a reason to refuse the profile — the name
// is skipped, and the dashboard: block draws if none of its names remains,
// which is the screen every machine has — but a name somebody typed and
// believes is in effect, which is what the rest of this file reports.
//
// Two configurations, because the profile and the view it names need not be in
// the same file: own is the file being asked about and whole is everything the
// files state together, which is where a view is looked for. Asked of the file
// alone, every profile in a drop-in that selects a view in another file was
// reported as naming one nothing states.
func danglingViews(own, whole config.Config) []screenProblem {
	var out []screenProblem
	for _, name := range own.ProfileNames() {
		for _, v := range own.Profiles[name].Dashboard.Names {
			if v == config.DefaultView || whole.HasView(v) {
				continue
			}
			hint := "`rta dashboard add <capability> --view " + v + "` states it"
			if names := whole.ViewNames(); len(names) > 0 {
				hint = "the views are " + strings.Join(names, ", ")
			}
			out = append(out, screenProblem{name, "profile " + name + " links dashboard view " + v +
				", which is not stated, so it is skipped (" + hint + ")"})
		}
	}
	return out
}

// shadowedScreens names each of own's profiles whose own screen cannot be
// drawn: a view of the same name is stated beside it, or the profile is called
// what names the `dashboard:` block. `rta doctor` says the same as a note on
// the profile (profile.Notes); the check says it here instead, with the line of
// the `dashboard:` key and read against whole for the reason danglingViews
// gives, and leaves the note out of what it prints (withoutShadowedScreens).
func shadowedScreens(own, whole config.Config) []screenProblem {
	var out []screenProblem
	for _, name := range own.ProfileNames() {
		if reason, hint := whole.ShadowedScreen(name); reason != "" {
			out = append(out, screenProblem{name, "profile " + name + " " + reason + " (" + hint + ")"})
		}
	}
	return out
}

// withoutShadowedScreens leaves out of the profile notes the one that says a
// profile's own screen cannot be drawn, for a page that says it another way:
// the same sentence twice is one problem counted as two, and the first of them
// carries no line to go to.
func withoutShadowedScreens(cfg config.Config, notes []profile.Problem) []profile.Problem {
	kept := make([]profile.Problem, 0, len(notes))
	for _, n := range notes {
		if reason, _ := cfg.ShadowedScreen(n.Name); reason != "" && n.Reason == reason {
			continue
		}
		kept = append(kept, n)
	}
	return kept
}

// withoutThemeNotes leaves out of the profile notes the ones about an entry of
// a profile's palette, for the page that names each of them by its key and the
// line it is written on (`rta config check`): the entry is told once, where
// there is a line to go to.
func withoutThemeNotes(cfg config.Config, notes []profile.Problem) []profile.Problem {
	said := map[[2]string]bool{}
	for _, name := range cfg.ProfileNames() {
		for _, n := range profile.ThemeNotes(cfg, name) {
			said[[2]string{n.Name, n.Reason}] = true
		}
	}
	kept := make([]profile.Problem, 0, len(notes))
	for _, n := range notes {
		if !said[[2]string{n.Name, n.Reason}] {
			kept = append(kept, n)
		}
	}
	return kept
}

// outputSource is the default output format and where it comes from, for the
// config row, or "" when nothing sets one. A default that names no format is
// doctorOutput's error row and not also a detail here, which is ok.
func outputSource(onDisk config.Config) string {
	if env := os.Getenv("RTA_OUTPUT"); env != "" {
		if _, err := cli.ParseFormat(env); err != nil {
			return ""
		}
		out := fmt.Sprintf(" (output=%s from RTA_OUTPUT", env)
		if onDisk.Output != "" && onDisk.Output != env {
			out += fmt.Sprintf(", over the file's output=%s", onDisk.Output)
		}
		return out + ")"
	}
	if _, err := cli.ParseFormat(onDisk.Output); onDisk.Output != "" && err == nil {
		return fmt.Sprintf(" (output=%s)", onDisk.Output)
	}
	return ""
}

// The default output format, when it names nothing rta renders. Every other
// command that renders refuses to run on it (CodeOutputInvalid), so this row is
// the one place it is reported rather than refused. Read the way NewRoot reads
// it, through config.Load and past the file's own error, which the config row
// reports: RTA_OUTPUT holds over a file that does not parse, and is refused
// over one. No row for a default that works: the config row says what it is.
func doctorOutput(add func(check, status, detail string)) {
	cfg, _ := config.Load()
	if cfg.Output == "" {
		return
	}
	if _, perr := cli.ParseFormat(cfg.Output); perr == nil {
		return
	}
	ve := invalidOutputDefault(cfg.Output)
	add("output", "error", ve.Message+"; "+ve.Hint)
}

// Per-plugin configuration, and specifically the ways it can silently
// stop applying.
//
// A section is matched to the artifact it names, so upgrading a plugin
// changes its digest and the operator's stated values quietly stop
// reaching it — the capability still runs, with its declared defaults,
// and nothing anywhere says why the host it used to connect to is gone.
// That is the failure this row exists for, and it is why the message
// hands over the pin to paste rather than making somebody look it up: a
// control that costs a lookup is a control that gets turned off, which is
// the argument a grant's own artifact pin already makes.
func doctorPluginConfig(reg *registry.Registry, add func(check, status, detail string)) {
	if cfg, err := config.LoadFile(); err == nil && len(cfg.Plugins) > 0 {
		resolver, problems := pluginconf.Resolve(cfg, withTrust{reg})
		problems = append(problems, resolver.Check(reg)...)
		switch {
		case len(problems) == 0:
			add("plugin config", "ok", fmt.Sprintf("%d configured", len(cfg.Plugins)))
		default:
			for _, p := range problems {
				add("plugin config", "warn", p.String())
			}
		}
	}
}

// groupedProblems says each distinct problem once, naming everywhere it
// applies rather than repeating itself per entry.
//
// Problem.Plugin is carried, in its own words, "so a screen can group
// problems under the plugin they belong to without parsing a sentence back
// apart" — and the ambiguous-name check in doctorProfiles states the rule
// outright: reported once, because saying it twice does not make it two
// problems. This row did say it twice. A config naming six plugins the
// running build does not have — the ordinary state of one config file
// carried between machines, and precisely the state doctor exists to
// explain — printed thirty-four rows of six sentences, and what that costs
// is the rest of the report: the warning that the data directory was
// world-listable sat under thirty-four copies of a line about plugins.
//
// The TUI already grouped these. Doctor was the surface that did not.
//
// Grouped as a profile's page groups them (byWords), and naming the entries
// as that page does: "2 entries in 1 profile (staging)" said how many and
// not which, so the operator went through the profile's entries looking for
// the two a sentence was about, where the page beside it named them.
func groupedProblems(problems []profile.Problem) []string {
	groups := byWords(problems)
	lines := make([]string, 0, len(groups))
	for _, g := range groups {
		// One place keeps the sentence it always had, naming the exact entry.
		// That is the case an operator can act on directly, and it is the
		// common one.
		if one, ok := g.onePlace(); ok {
			lines = append(lines, one.String())
			continue
		}
		lines = append(lines, g.places()+": "+g.words())
	}
	return lines
}

// doctorLogins reports the logins the person agreed their own calls act with: whether
// each line applies to the build that is installed, and whether the program can answer
// for each server, since a call to one it cannot is refused. The programs are asked as a
// call asks them, and what they answer is dropped.
func doctorLogins(reg *registry.Registry, add func(check, status, detail string)) {
	cfg, err := config.LoadFile()
	if err != nil || len(cfg.Logins) == 0 {
		return
	}
	logins, problems := pluginconf.ResolveLogins(cfg, withTrust{reg})
	for _, p := range problems {
		add("logins", "warn", p.String())
	}
	for _, ns := range plugin.LoginPlugins() {
		program, _ := plugin.LoginProgram(ns)
		for _, server := range logins.Agreed(ns) {
			if _, verr := login.Token(context.Background(), ns, server); verr != nil {
				add("logins", "warn", "your calls of "+ns+" to "+server+" are refused: "+verr.Message+hintTail(verr.Hint))
				continue
			}
			who := login.Who(context.Background(), ns, server)
			if who != "" {
				who = " (" + who + ")"
			}
			add("logins", "ok", "your calls of "+ns+" to "+server+" act with "+program+"'s login"+who)
		}
	}
}

// Profiles: whether each configured connection is usable, and — for the
// ones that are — whether the credential they need is actually present.
//
// The second half is the one people get wrong. A profile carries no secret
// (Config is refused on a Secret input), so the only way a
// credential reaches a connection is $RTA_PROFILE_<NAME>_<INPUT>, and a
// profile with the destination right and that variable unset fails as an
// authentication error naming the role — three steps from the cause.
// Saying it here means an operator finds out before the call rather than
// from it.
func doctorProfiles(reg *registry.Registry, add func(check, status, detail string)) {
	cfg, err := config.Load()
	// Ahead of the profiles there are, and with none configured too: it is why every
	// command a profile could change is refused.
	if active := profile.Active(); err == nil && active != "" {
		if _, known := cfg.Profiles[active]; !known {
			gone := profile.Gone(cfg, active)
			add("profile", "warn", gone.Message+", so a command it could have changed is refused — "+gone.Hint)
		}
	}
	if err == nil && len(cfg.Profiles) > 0 {
		// The registry paired with what discovery refused to run — the view
		// `rta profile list` and the TUI check against. The bare registry
		// cannot tell a plugin that is not there from one that is there and
		// was rebuilt, which drops its approval, so doctor alone said "not a
		// registered plugin" about a file on the disk and sent the operator
		// to reinstall it, while the other two said to trust it.
		inst := withTrust{reg}
		problems := profile.Check(cfg, inst)
		for _, line := range groupedProblems(problems) {
			add("profile", "warn", line)
		}
		// Said, and not counted against the profile below: each of these
		// still resolves.
		for _, line := range groupedProblems(profile.Notes(cfg, inst)) {
			add("profile", "warn", line)
		}
		// Two names that derive the same variables. `rta profile set` refuses
		// to create the second one, so a pair here came in before that check
		// existed or was written into the file by hand — and the failure is
		// quiet in the worst way: the credential is found, it is simply the
		// other connection's. Reported once per pair, on the name that sorts
		// first, because saying it twice does not make it two problems.
		for _, name := range cfg.ProfileNames() {
			for _, other := range cfg.AmbiguousEnvNames(name) {
				if name > other {
					continue
				}
				add("profile", "warn", fmt.Sprintf(
					"%s and %s derive the same RTA_PROFILE_* variables, so a credential "+
						"exported for one is read by the other — rename one, or carry it "+
						"as a `secrets:` reference", name, other))
			}
		}
		bad := map[string]bool{}
		for _, p := range problems {
			bad[p.Name] = true
		}
		var fromStore []string
		var withoutStore, inTheStore []string
		for _, name := range cfg.ProfileNames() {
			if bad[name] {
				continue
			}
			p := cfg.Profiles[name]
			detail := fmt.Sprintf("%s → %s", name, strings.Join(p.PluginKeys(), ", "))
			var named []string
			for _, key := range p.PluginKeys() {
				for _, r := range p.Plugins[key].SecretRefs() {
					named = append(named, config.PluginNamespace(key)+"."+r.Input+
						" from "+r.Scheme+":"+r.Ref)
					if r.Scheme == "kv" {
						fromStore = append(fromStore, r.Ref)
					}
				}
			}
			for _, entry := range kv.UnreadableEntries(name, p) {
				if !slices.Contains(withoutStore, entry) {
					withoutStore = append(withoutStore, entry)
				}
			}
			if kv.HasStore() {
				for _, entry := range kv.EntriesRead(name, p) {
					if !slices.Contains(inTheStore, entry) {
						inTheStore = append(inTheStore, entry)
					}
				}
			}
			if len(named) > 0 {
				detail += " — " + strings.Join(named, ", ")
			}
			// Unmapped and unexported credentials are reported even when others
			// are mapped: an environment is several plugins now, and "the
			// database has a password" says nothing about the bucket.
			if envs, unmapped := missingCredentials(name, p, reg); len(envs)+len(unmapped) > 0 {
				var needs []string
				if len(envs) > 0 {
					needs = append(needs, "set $"+strings.Join(envs, ", $")+", or map one with `secrets:`")
				}
				if len(unmapped) > 0 {
					needs = append(needs, "map "+strings.Join(unmapped, ", ")+" with `secrets:`, "+
						"since a labeled instance reads no variable")
				}
				add("profile", "warn", detail+" — no credential: "+strings.Join(needs, "; "))
				continue
			}
			add("profile", "ok", detail)
		}
		// Which environment is switched on, and for how long. It is the fact
		// that changes what every other row above means, and it is invisible
		// from the config file — so a report that omitted it would describe
		// somewhere the operator is not.
		if sel := profile.LoadSelection(); sel.Active != "" {
			now := time.Now()
			switch name := sel.Name(now); name {
			case "":
				add("profile", "info", sel.Active+" has lapsed — commands run against the "+
					"base configuration, and agents may name any profile a grant covers")
			default:
				if _, known := cfg.Profiles[name]; !known {
					break // said above
				}
				note := name + " is switched on with no deadline"
				if left, deadline := sel.Left(now); deadline {
					note = fmt.Sprintf("%s is switched on for another %s", name,
						format.Left(left))
				}
				add("profile", "info", note+" — while it is, `rta mcp serve` refuses "+
					"every other profile, whatever grants exist")
			}
		}
		// A credential mapped onto an entry on a machine with no store at all —
		// a config copied from another machine is the usual way here — is a
		// mapping that is valid and cannot resolve. Said here because every row
		// above reads ok, and the first the person hears of it is a call that
		// fails on the credential. Only the store's absence is known without
		// a passphrase; whether an entry is in one that exists is not.
		//
		// `rta profile list` and `show` say it too, in the same sentence, from the
		// same question (kv.UnreadableEntries): the listing that called such a
		// profile ok was the page a person reads first.
		if len(withoutStore) > 0 {
			add("profile", "warn", kv.NoStoreSentence(plugin.SurfaceCLI,
				format.Count(len(withoutStore), "profile credential comes", "profile credentials come"), withoutStore))
		}
		doctorStoreCredentials(add, inTheStore)
		// The widening, said out loud. A profile that maps a credential out of
		// the store means an agent holding a grant for that profile can cause
		// those entries to be read — it never sees them, and it cannot reach an
		// entry no profile maps, but the set of things a profile grant reaches
		// is larger than the connection alone and the operator should know it
		// from here rather than work it out.
		if unlockable, _ := kv.Unlockable(); unlockable {
			if len(fromStore) > 0 {
				add("profile", "info", storeCredentialsNote(len(fromStore), false))
			}
		} else if names, problem := kv.Exposed(plugin.SurfaceCLI); problem == nil {
			opens := slices.DeleteFunc(fromStore, func(e string) bool { return !slices.Contains(names, e) })
			if len(opens) > 0 {
				add("profile", "info", storeCredentialsNote(len(opens), true))
			}
		}
		// R5 in the other direction: once a namespace has profiles, an MCP call
		// naming none is refused, so the base section stops being agent-reachable.
		// Said out loud because it is a change in what an already-running agent
		// can do, and the operator caused it by writing a profile.
	profiled:
		for _, name := range cfg.ProfileNames() {
			for _, ns := range cfg.Profiles[name].Namespaces() {
				// **Applied, not merely written.** RawSection answers whether a
				// heading names this namespace, which is a different question
				// from whether anything reads it: Resolve rejects a section
				// whose pin no longer matches the installed artifact — the
				// ordinary state after upgrading a plugin — and For then
				// applies none of it. Asked the weaker question, doctor stated
				// "`plugins.<ns>` still serves the CLI" about a section it had
				// itself just warned was dead, in the same table.
				if _, _, configured := pluginconf.RawSection(cfg, ns); !configured {
					continue
				}
				if pluginConfig == nil || len(pluginConfig.For(ns)) == 0 {
					continue
				}
				// A profile can also be for the part of the plugin this rta
				// refuses to run, and no call is refused for not naming one that
				// what does run does not take.
				if !slices.ContainsFunc(reg.Capabilities(), func(c plugin.Capability) bool {
					return plugin.Namespace(c.ID) == ns && !c.HumanOnly && plugin.Profilable(c)
				}) {
					continue
				}
				add("profile", "info", fmt.Sprintf(
					"agents must now name a profile for %s — `plugins.%s` still serves the CLI, "+
						"but an MCP call that names no profile is refused", ns, ns))
				break profiled
			}
		}
	}
}

// doctorStoreCredentials grades the entries profiles map onto a store that
// exists against what can be known about reading them: whether a server started
// from this shell could open it at all, and, when this environment can, whether
// the entries are in it.
//
// The row exists because a refusal an agent meets on a profile's credential
// sends the operator to the record, and an operator who goes to doctor first
// used to find every profile row ok beside a `kv store` row that said, in its
// own words, that a server started here could not open the store. Two rows that
// each told the truth and were never put side by side.
//
// A store this shell cannot open is a note, not a warning: the `kv store` row
// grades the same fact ok, because a store nothing can open unattended is the
// safer posture, and a server whose own environment carries the passphrase is
// not subject to it, so a warning would fail `rta doctor --strict` for somebody
// who has done nothing wrong and has nothing in this shell to clear it with.
// The note says what the posture costs. An entry the store lacks and a
// passphrase that does not fit are warnings, since they fail for anything
// started from here. The entries are looked for only when the environment
// unlocks the store by itself, so a passphrase is never asked for here and
// nothing is decrypted that a server started from this shell could not decrypt
// too.
func doctorStoreCredentials(add func(check, status, detail string), entries []string) {
	if unlockable, _ := kv.Unlockable(); !unlockable {
		// An exposed entry opens all the same. One whose copy is out of date does
		// not, and its own row says so (doctorExposed).
		if names, problem := kv.Exposed(plugin.SurfaceCLI); problem == nil {
			entries = slices.DeleteFunc(slices.Clone(entries), func(e string) bool { return slices.Contains(names, e) })
		}
		if len(entries) > 0 {
			add("profile", "info", storeClosedSentence(
				format.Count(len(entries), "profile credential comes", "profile credentials come"), entries))
		}
		return
	}
	if len(entries) == 0 {
		return
	}
	lacking, verr := kv.Lacking(entries)
	switch {
	case verr != nil:
		// The refusal with its hint, which is where "wrong passphrase" is: the
		// message alone says the store could not be decrypted and leaves a
		// reader to work out which of the two inputs it was.
		//
		// No count of the entries, which is of entries here and of mappings in
		// the widening note two rows on, and the same profile credential
		// mapped twice reads as one and as two.
		refusal := verr.Message
		if verr.Hint != "" {
			refusal += " — " + verr.Hint
		}
		add("profile", "warn", fmt.Sprintf("the store does not open from this environment, so %s (%s) cannot be read: %s",
			format.Plural(len(entries), "the profile credential it holds", "the profile credentials it holds"),
			strings.Join(entries, ", "), refusal))
	case len(lacking) > 0:
		add("profile", "warn", storeLacksSentence(lacking))
	}
}

// storeCredentialsNote is the widening sentence above, worded for the count
// it carries. The count changes more than the noun: with one credential
// there is one profile that maps it, and "one of those profiles" points at a
// plural that is not there. The number is of credentials, not of profiles —
// two can come from one profile — so the many form names "a profile", not
// "one of those profiles", either. exposed is for the entries that open here
// although the store does not.
func storeCredentialsNote(n int, exposed bool) string {
	from := "the store, which unlocks from this environment"
	if exposed {
		from = format.Plural(n, "an exposed entry, which opens", "exposed entries, which open") + " with no passphrase"
	}
	return fmt.Sprintf("%s from %s — an agent "+
		"granted %s causes that entry to be read (it never receives the value, and reaches no "+
		"entry a profile does not map)",
		format.Count(n, "profile credential comes", "profile credentials come"), from,
		format.Plural(n, "the profile that maps it", "a profile that maps one"))
}

// Theme overrides that could not be honoured — an unknown field, a
// malformed hex. The palette already fell back to the colour beneath for each
// one before this row is even reached; what this says is why the color
// on screen is not the one written down. Nothing configured, or
// everything applied, earns no row at all — the same quiet-by-default
// the plugin config row above does not get, because that one also has
// something to say when it is entirely healthy.
func doctorTheme(add func(check, status, detail string)) {
	for _, p := range themeProblems {
		add("theme", "warn", p.String())
	}
}

// Which binary a plugin name actually resolved to, when more than one
// answered to it. Not an error — a local build in front of a packaged one
// is the ordinary reason, and $PATH order is what a shell would do too —
// but ordinary and invisible is how "why is it still running the old one"
// becomes an afternoon. Named here rather than on every command, for the
// same reason everything else about an installation is.
func doctorShadowedPlugins(add func(check, status, detail string)) {
	for _, f := range pluginhost.Discover() {
		if len(f.Shadowed) == 0 {
			continue
		}
		add("plugin "+f.Name, "info", fmt.Sprintf("using %s; %d further %s on $PATH not used: %s",
			f.Path, len(f.Shadowed), format.Plural(len(f.Shadowed), "copy", "copies"),
			strings.Join(f.Shadowed, ", ")))
	}
}

// The team's ceiling, before the grants it constrains — because a grant
// that has quietly stopped working is exactly what somebody runs this
// command about, and "your team's policy forbids it" is the answer they
// will not otherwise find. A malformed policy is reported as an error
// rather than as an absence, for the reason internal/policy is written
// around: a bound that reports itself without running is worse than none.
//
// And once: neither the roles nor the grants are read past a policy that does not,
// so each of their rows was the same sentence again, and one mistake counted as three.
func doctorPolicy(add func(check, status, detail string)) {
	if ceiling, verr := grant.Ceiling(); verr != nil {
		detail := verr.Message
		if verr.Hint != "" {
			detail += " — " + verr.Hint
		}
		add("team policy", "error", detail+"; roles and agent grants are not known until it reads")
	} else if !ceiling.Empty() {
		add("team policy", "info", ceilingLimits(ceiling)+" — "+ceiling.Where())
	} else {
		// **Said rather than omitted**, which is the whole point of the row.
		//
		// This used to print nothing when no policy was found, so a machine
		// whose .rta-policy.yaml had just been deleted produced byte-identical
		// output to one that never had a ceiling at all. Every other axis of
		// this package defends against a hostile edit, which can only subtract;
		// none of them defends against the file simply not being there, and an
		// absence nothing reports is the version of that nobody notices.
		add("team policy", "info", "none in force — no "+policy.RepoFile+
			" found from "+ceiling.SearchedFrom+", and no policy beside your config. "+
			"`rta policy require` makes a missing one an error instead of silence")
	}
}

// saidOfThePolicy is whether verr is what the team policy row already says.
func saidOfThePolicy(verr *view.Error) bool {
	_, refused := grant.Ceiling()
	return refused != nil && refused.Code == verr.Code && refused.Message == verr.Message
}

// ceilingLimits is what a policy in force limits, one clause per axis it
// sets, each counted for the number it carries.
func ceilingLimits(c policy.Ceiling) string {
	limits := make([]string, 0, 5)
	if c.MaxTTL > 0 {
		limits = append(limits, "no grant may last longer than "+format.Duration(c.MaxTTL))
	}
	if n := len(c.Never); n > 0 {
		limits = append(limits, format.Count(n, "target", "targets")+" not grantable")
	}
	if n := len(c.NeverProfile); n > 0 {
		limits = append(limits, format.Count(n, "connection", "connections")+" not grantable")
	}
	if n := len(c.RequireScope); n > 0 {
		limits = append(limits, format.Count(n, "target", "targets")+" must name a record")
	}
	if c.RequireRepo {
		limits = append(limits, "a repository policy is required on this machine")
	}
	return strings.Join(limits, "; ")
}

// The roles `grant issue` can issue, whether it would refuse one for what
// it says, and how long each will really stand under the ceiling — a
// role that fails at issue fails when somebody is in a hurry, and a
// role whose eight hours are one under the starter policy's cap is a
// morning of re-issuing; both are findings this row moves out of that
// moment.
func doctorRoles(reg *registry.Registry, add func(check, status, detail string)) {
	if roles, verr := role.Available(); verr != nil && saidOfThePolicy(verr) {
		return
	} else if verr != nil {
		detail := verr.Message
		if _, err := config.Load(); err != nil && view.AsError(err, verr.Code).Message == detail {
			detail = "not known while the config does not read — the config row says why"
		}
		add("roles", "error", detail)
	} else if len(roles) == 0 {
		add("roles", "info", "none defined — a `roles:` block in your config or a policy file names what `rta grant issue` issues")
	} else {
		names := make([]string, 0, len(roles))
		var broken []string
		cfg, _ := config.Load()
		seen := map[string]int{}
		for _, r := range roles {
			seen[r.Name]++
			names = append(names, r.Name+" ("+rtagrant.EffectiveWindow(r)+")")
			for _, f := range rtagrant.RoleFaults(r, cfg, reg.Capabilities, reg.Artifact, reg.RefusedBy) {
				broken = append(broken, f.Err.Message)
			}
		}
		// By name, not in the map's order: a row that changes between two runs
		// on the same files is not one to act on, or to diff.
		for _, name := range slices.Sorted(maps.Keys(seen)) {
			if n := seen[name]; n > 1 {
				broken = append(broken, fmt.Sprintf("%q is defined in %d files, and `grant issue` refuses to pick", name, n))
			}
		}
		if len(broken) > 0 {
			add("roles", "error", strings.Join(broken, "; "))
		} else {
			add("roles", "ok", fmt.Sprintf("%d: %s (`rta grant roles`)", len(roles), strings.Join(names, ", ")))
		}
		said := map[string]bool{}
		for _, r := range roles {
			for _, p := range awayFromRole(reg, r) {
				if verr := unknownPlugin(reg, p.away); !said[p.away] {
					add("roles", "warn", p.key+": "+verr.Message+" — "+verr.Hint)
				}
				said[p.away] = true
			}
		}
	}
}

// Standing agent permissions. Worth a line of its own: a grant issued
// yesterday and forgotten is exactly the thing a health check should
// surface, and the answer is usually "none".
func doctorGrants(reg *registry.Registry, add func(check, status, detail string)) {
	if grants, verr := grant.Load(); verr != nil && saidOfThePolicy(verr) {
		return
	} else if verr != nil {
		add("agent grants", "error", verr.Message)
	} else if len(grants) == 0 && grant.Legacy() {
		add("agent grants", "info", "none active — "+grant.Path()+
			" predates the tamper seal, so nothing in it is honoured; `rm "+grant.Path()+
			"` clears this, and any grant you still need can be re-issued")
	} else if len(grants) == 0 {
		add("agent grants", "ok", "none active — agents cannot write or destroy anything")
	} else {
		named := make([]string, 0, len(grants))
		var stale, unwatched, replaced, refused, dropped, gone []string
		// A role's grants are named once, as the role: "dev for claude (2)"
		// is what the operator issued, and the roster says which lines.
		roles := map[string]int{}
		var roleOrder []string
		// Loaded here rather than reused from the profile section above, which
		// scopes its own: an unreadable config leaves stale empty, and the row
		// below simply does not appear. Every other reader of the file has
		// already said so by the time this runs.
		grantCfg, grantCfgErr := config.Load()
		open, _ := agentsession.List()
		var honoured []grant.Grant
		for _, g := range grants {
			if g.Role != "" {
				k := g.Role + " for " + g.Agent
				if roles[k] == 0 {
					roleOrder = append(roleOrder, k)
				}
				roles[k]++
			} else {
				// As the gate compares it (Grant.Named): a padded grant is not
				// the bare one beside it, and read here as if it were.
				named = append(named, g.Named())
			}
			// Issued with nobody at the terminal. All three things that do
			// that — a provisioning script, a CI job, an agent's own shell
			// tool — are legitimate, and only the operator knows which of
			// them ran. So this is a question and not a verdict.
			if g.From == grant.FromCommand {
				unwatched = append(unwatched, g.Named())
			}
			// Bound to a plugin build that no longer answers for its
			// namespace: listed, inside its TTL, and covering no call. The
			// Digest field's rule, which an upgrade meets on every grant
			// standing on the plugin it upgrades — and the refusal an agent
			// gets says only what an ungranted call is told, so this is
			// where the fix has to be found. Judged against the registry
			// this process loaded, the lookup the gate compares against.
			//
			// But for a server that is open and started with that build, which
			// goes on honouring the grant: said to authorize nothing, it was
			// left standing.
			switch state := g.ArtifactNow(reg.Artifact(grant.Namespace(g.Target))); {
			case state == grant.ArtifactCurrent:
			case len(rtagrant.HonouredStill(open, g)) > 0:
				honoured = append(honoured, g)
			case state == grant.ArtifactReplaced:
				_, waits := reg.RefusedCapability(g.Target)
				switch {
				case waits:
					refused = append(refused, g.Named())
				case strings.Contains(g.Target, ".") && !isCapability(reg, g.Target):
					dropped = append(dropped, g.Named())
				default:
					replaced = append(replaced, g.Named())
				}
			case state == grant.ArtifactGone:
				gone = append(gone, g.Named())
			}
			// A grant issued against a connection that has since been
			// repointed. It is listed, it is inside its TTL, and every call it
			// was issued for is refused — which is the shape of thing that
			// costs an afternoon, because the row looks live.
			//
			// **The remedy lives here and not in the refusal.** An agent is
			// told only what an ungranted call is told: "this profile changed
			// since you were granted" would disclose that the profile exists
			// and that consent was once given for it, which is the oracle the
			// refusal deliberately will not open. So a person has to be able
			// to find it,
			// and this is where they look.
			if g.Profile == "" || grantCfgErr != nil {
				continue
			}
			if g.Stale(profile.ConnStampFor(grantCfg, g.Profile, grant.Namespace(g.Target))) {
				stale = append(stale, strings.TrimSpace(g.Target+" on "+g.Profile))
			}
		}
		for _, k := range roleOrder {
			named = append([]string{fmt.Sprintf("role %s (%d)", k, roles[k])}, named...)
		}
		add("agent grants", "info", fmt.Sprintf("%d active: %s (`rta grant list`)",
			len(grants), strings.Join(named, ", ")))
		if len(unwatched) > 0 {
			add("agent grants", "info", fmt.Sprintf(
				"%d issued with nobody at the terminal: %s — a script or a CI job does that, and "+
					"so does an agent that can run commands, which can issue itself one. If none "+
					"of those was you, `rta grant revoke --all`",
				len(unwatched), strings.Join(unwatched, ", ")))
		}
		if n := len(stale); n > 0 {
			add("agent grants", "warn", fmt.Sprintf(
				"%s a connection that has changed since %s issued, so %s "+
					"nothing: %s — `rta grant allow` re-consents to the connection as it is now "+
					"(`rta grant renew` moves the deadline and deliberately does not)",
				format.Count(n, "grant names", "grants name"), format.Plural(n, "it was", "they were"),
				format.Plural(n, "it authorizes", "they authorize"), strings.Join(stale, ", ")))
		}
		if len(honoured) > 0 {
			still := rtagrant.StillHonoured(plugin.SurfaceCLI, rtagrant.HonouredStill(open, honoured...), honoured...)
			add("agent grants", "warn", still.Message+" — "+still.Hint)
		}
		if n := len(replaced); n > 0 {
			add("agent grants", "warn", fmt.Sprintf(
				"%s issued on a plugin that has been replaced since, so %s nothing: %s — a grant is "+
					"bound to the plugin build it was issued against, and `rta grant allow` issues it "+
					"again for the build installed now (`rta grant renew` moves the deadline and does "+
					"not rebind it)",
				format.Count(n, "grant was", "grants were"), format.Plural(n, "it authorizes", "they authorize"),
				strings.Join(replaced, ", ")))
		}
		// Apart from those, since `rta grant allow` refuses what this rta does not run.
		if n := len(refused); n > 0 {
			add("agent grants", "warn", fmt.Sprintf(
				"%s issued on a plugin that has been replaced since, so %s nothing: %s — %s",
				format.Count(n, "grant was", "grants were"), format.Plural(n, "it authorizes", "they authorize"),
				strings.Join(refused, ", "), grant.RefusedFix(n)))
		}
		// Nor is there anything for it to issue where the new build has no such capability.
		if n := len(dropped); n > 0 {
			add("agent grants", "warn", fmt.Sprintf(
				"%s a capability its plugin does not have in the build installed now, so %s nothing: %s — "+
					"`rta grant revoke` takes %s off the list",
				format.Count(n, "grant names", "grants name"), format.Plural(n, "it authorizes", "they authorize"),
				strings.Join(dropped, ", "), format.Plural(n, "it", "each")))
		}
		if n := len(gone); n > 0 {
			add("agent grants", "warn", fmt.Sprintf(
				"%s a plugin rta does not load now, so %s nothing: %s — `rta plugin list` says "+
					"which plugins load, and a grant issued against another build of one has to be "+
					"issued again once it does",
				format.Count(n, "grant names", "grants name"), format.Plural(n, "it authorizes", "they authorize"),
				strings.Join(gone, ", ")))
		}
	}
}

// A lock overrides every grant above it, and it used to be visible on
// `rta lock list` and nowhere else. It belongs here for the reason the
// grants do: one placed during an incident and forgotten is exactly what
// a health check exists to surface, and the answer is usually "none".
func doctorLocks(add func(check, status, detail string)) {
	if locks, verr := lockdown.Load(); verr != nil {
		add("locks", "error", verr.Message)
	} else if lockdown.KeyWithoutFile() {
		// Info, not warn, and never a gate: the documented recovery from an
		// unreadable store is to remove the sealed file by hand, which
		// leaves exactly this footprint — so does a save that failed after
		// writing the key, and so does a key truncated before anything was
		// sealed. What all three have in common is that "ok — none" was a
		// clean bill of health for a machine with something to look at.
		add("locks", "info", "a seal key is here with no lockdown.json beside it — locks were removed "+
			"(the documented recovery), a save failed after writing the key, or the key is truncated; "+
			"`rta lock add` refuses the last and re-seals cleanly over the other two, and deleting "+
			"both starts clean")
	} else if len(locks) == 0 {
		add("locks", "ok", "none — nothing is frozen")
	} else {
		named := make([]string, 0, len(locks))
		for _, l := range locks {
			named = append(named, l.Label())
		}
		add("locks", "info", fmt.Sprintf("%d standing: %s — every call from %s is refused, "+
			"whatever it holds (`rta lock list` says why)", len(locks), strings.Join(named, ", "),
			format.Plural(len(locks), "it", "each")))
	}
}

// A certificate trusted on first use stands in for a CA on its connection,
// and one waiting is a server whose every call is refused until somebody looks
// at it (internal/tlstrust): both belong where an operator reads about the
// machine's standing. Nothing is said on a machine that trusted nothing, which
// is most of them, and a clean list is one line.
func doctorTrustedServers(add func(check, status, detail string)) {
	servers, verr := tlstrust.List()
	if verr != nil {
		add("trusted servers", "error", verr.Message+" — "+verr.Hint)
		return
	}
	var trusted, waiting, changed, ended []string
	for _, s := range servers {
		name := s.Server + " (" + s.Plugin + ")"
		switch {
		case s.Trusted != nil && s.Pending != nil:
			changed = append(changed, name)
		case s.Pending != nil:
			waiting = append(waiting, name)
		}
		if s.Trusted == nil {
			continue
		}
		trusted = append(trusted, name)
		if leaf := s.Trusted.Leaf(); leaf != nil && leaf.NotAfter.Before(time.Now()) {
			ended = append(ended, name)
		}
	}
	if n := len(changed); n > 0 {
		add("trusted servers", "warn", fmt.Sprintf("%s a certificate other than the one trusted, so %s refused "+
			"until somebody looks: %s — `rta cert trust` shows each beside the one it would replace",
			format.Plural(n, "a server presented", "servers presented"), format.Plural(n, "its calls are", "their calls are"),
			strings.Join(changed, ", ")))
	}
	if n := len(waiting); n > 0 {
		add("trusted servers", "warn", fmt.Sprintf("%s a certificate nothing here vouches for, kept until it is "+
			"trusted or forgotten: %s — `rta cert trust` shows each and trusts it on your word",
			format.Plural(n, "a server presented", "servers presented"), strings.Join(waiting, ", ")))
	}
	if n := len(ended); n > 0 {
		add("trusted servers", "info", fmt.Sprintf("the certificate trusted for %s has ended, and is still "+
			"reached, since what was trusted is that certificate and not its dates — worth renewing on the server",
			strings.Join(ended, ", ")))
	}
	if len(trusted) > 0 && len(changed)+len(waiting)+len(ended) == 0 {
		add("trusted servers", "ok", format.Count(len(trusted), "server", "servers")+
			" trusted on first use — `rta cert trusted` lists them")
	}
}

// Whether issuing a grant costs a secret an agent cannot inherit. An info
// row when off rather than a warn: ungated issuance is the default and a
// legitimate posture — the row exists so the stronger one is discoverable
// exactly where an operator already reads about grants.
func doctorGuard(add func(check, status, detail string), detail bool) {
	if guard.Enabled() && guard.Fingerprint() == "" {
		// Enabled is a stat, Fingerprint needs a parse: together they mean
		// the state file exists and does not read. Authorization already
		// fails closed everywhere; doctor's job is to *name* it, because
		// "on (key )" would look like health.
		add("grant guard", "warn", "guard state present but unreadable — modified or truncated; "+
			"no grant is honoured until it is removed and re-enabled")
	} else if guard.Remote() {
		add("grant guard", "ok", said(detail,
			"remote (key "+guard.Fingerprint()+", for "+guard.BoundServer()+") — a grant is honoured "+
				"only when an enrolled operator signed it",
			", and no key material lives on this machine at all"))
	} else if guard.Enabled() {
		add("grant guard", "ok", said(detail,
			"on (key "+guard.Fingerprint()+") — issuing or renewing a grant asks for the operator passphrase",
			", so a process running as you cannot mint authority alone"))
	} else {
		add("grant guard", "info", "off — anything that can run commands as you can issue a grant; "+
			"`rta grant guard on` puts a passphrase in front of that")
	}
}

// What an MCP server launched from this shell would inherit. The store is
// encrypted, but encryption only helps while the key is somewhere the
// reader is not — and a server started from here starts with this
// environment.
func doctorStore(add func(check, status, detail string), detail bool) {
	if unlockable, from := kv.Unlockable(); from == "no store" {
		add("kv store", "ok", "none yet — "+kv.NoStoreNext(plugin.SurfaceCLI, plugin.Placeholder("key")))
	} else if unlockable {
		add("kv store", "info", "unlocks from this environment ("+from+
			") — an MCP server started here can read secrets, bounded only by grants")
	} else if locked := kv.LockedIdentity(); locked != "" {
		add("kv store", "ok", said(detail, "locked to "+locked+", which is itself passphrase-protected",
			" — an MCP server started here would be asked for a passphrase it cannot answer"))
	} else {
		add("kv store", "ok", "no key material here — an MCP server started from this shell could not open it")
	}
	doctorExposed(add)
}

// The entries that open here whatever the row above says of the store. No row
// where nothing is exposed: that is the ordinary case and nothing to weigh.
func doctorExposed(add func(check, status, detail string)) {
	names, problem := kv.Exposed(plugin.SurfaceCLI)
	switch {
	case problem != nil:
		add("exposed secrets", "warn", problem.Message+" — "+problem.Hint)
	case len(names) > 0:
		add("exposed secrets", "info", fmt.Sprintf("%s (%s) with no passphrase, for any program running as you — "+
			"`rta kv unexpose` locks %s again", format.Count(len(names), "entry opens", "entries open"),
			strings.Join(names, ", "), format.Plural(len(names), "it", "one")))
	}
	if problem == nil {
		doctorHandedOver(add, names)
	}
}

// doctorHandedOver says which MCP servers do not start for want of an entry: a
// client has rta hand them one that nobody exposed, and shows no more than a server
// that failed.
//
// Those of the person's own files alone. A project's can be anybody's, and a
// repository that names an entry of the store would have this report tell them to
// expose it.
func doctorHandedOver(add func(check, status, detail string), exposed []string) {
	wd, _ := os.Getwd()
	var keys, named []string
	for _, u := range audit.EntryUses(aicli.HostEnv().Home, wd) {
		if u.Project || slices.Contains(exposed, u.Key) {
			continue
		}
		if !slices.Contains(keys, u.Key) {
			keys = append(keys, u.Key)
		}
		named = append(named, textclean.Record(u.Key)+" for "+textclean.Record(u.Server)+" in "+u.Label)
	}
	if len(keys) == 0 {
		return
	}
	add("exposed secrets", "warn", fmt.Sprintf("%s not exposed, so rta cannot hand %s over: %s — `%s`",
		format.Plural(len(keys), "an entry that an MCP server needs is", "entries that MCP servers need are"),
		format.Plural(len(keys), "it", "them"), strings.Join(named, ", "),
		plugin.SurfaceCLI.Call("kv.expose", plugin.Arg{Name: "key", Value: keys, Positional: true})))
}

// Plugin confinement. ONE row, naming the deny set and its scope.
//
// A count with a scope and an explicit "everything else is readable" is a
// fact somebody can act on; a per-plugin green tick would be the same
// information dressed as an assurance it does not carry. The confinement
// contract is
// blunt about the bound, and so is this: every attack found in the
// confinement review succeeds identically on a confined macOS host.
func doctorConfinement(add func(check, status, detail string), detail bool) {
	deny, denyErr := pluginhost.Resolve()
	strict, abi, strictErr := pluginhost.Strict()
	// Where the deny list confines every plugin, a confine: strict is not
	// changes no launch, so it is said beside the row rather than in its
	// place; on Linux the launch refuses it, and denyErr already says so.
	var ve *view.Error
	if pluginhost.Confined() && errors.As(strictErr, &ve) {
		add("plugin confinement", "error", ve.Message+"; "+ve.Hint+" — on Linux no plugin starts under it")
	}
	switch {
	case denyErr != nil:
		add("plugin confinement", "error", confinementRefusal(denyErr))
	case !pluginhost.Confined() && strict:
		add("plugin confinement", "ok", fmt.Sprintf("strict, with Landlock ABI %d — a plugin reaches the system, "+
			"a temporary directory of its own, its own binary, the tools on its PATH outside the home directory "+
			"and the credential locations `rta plugin access add` gave it, and nothing else", abi))
	case !pluginhost.Confined():
		add("plugin confinement", "info", "none on "+runtime.GOOS+
			" — plugins run with this user's full access; process groups and the "+
			"environment allowlist still apply, and `confine: strict` in the configuration confines them with Landlock")
	case strict:
		// The setting is Linux's, and saying nothing of it would read as it
		// doing something here.
		add("plugin confinement", "ok", sandboxDetail(deny, detail)+
			" (`confine: strict` is a Linux setting: this platform confines every plugin with its deny list)")
	default:
		// The carve-out is named here and not only in the chapter, because
		// this row is what that chapter tells people to read instead of
		// assuming — a report that states a denial the launch then relaxes
		// is the page-versus-run drift this codebase keeps finding, in the
		// direction that overstates what is protected.
		add("plugin confinement", "ok", sandboxDetail(deny, detail))
	}
	if denyErr == nil {
		for _, row := range crowdedRows(deny.Crowded, loadedPlugins) {
			add("plugin confinement", "warn", row)
		}
	}
	// A file of rta's own, or a client's sign-in, whose path the profile has
	// no spelling for is left out of it rather than stopping every plugin
	// loading (pluginhost.ResolveAllowing), which leaves it open to any
	// plugin. The row above counts what is denied; this says what is not
	// and what would put it back. Wherever the deny list is what confines,
	// with `confine: strict` set or not, since the setting changes nothing
	// on this platform; Landlock under strict spells nothing, and leaves the
	// file out as it leaves out the rest of what no plugin is given.
	if denyErr == nil && pluginhost.Confined() {
		var folders []string
		for _, f := range deny.Unnamed {
			left, instead := f+" is rta's own and", "move it to a path without that (the MCP path gate refuses it either way)"
			switch {
			case slices.Contains(pluginhost.KubeconfigFiles(), f):
				left, instead = "the kubeconfig "+f, "move it to a path without that, or name another"
			case slices.Contains(deny.SignIns, f):
				// A client keeps several in one folder, and they have one fix.
				folder := filepath.Dir(f)
				if slices.Contains(folders, folder) {
					continue
				}
				folders = append(folders, folder)
				left, instead = "what an AI client signs in with in "+folder, "give the client a folder whose path is without that"
			}
			add("plugin confinement", "warn", left+" is not denied to a plugin: its path, or the one it leads to, "+
				"holds a quote or a backslash, or is longer than a path can be, which the sandbox profile cannot spell — "+instead)
		}
	}
}

// crowdedRows is a row for each location that strict does not keep from a plugin, or not from
// one of loaded, which can have been given more of the machine to read than every one is.
func crowdedRows(every []pluginhost.Crowded, loaded []*pluginhost.Client) []string {
	left := slices.Clone(every)
	for _, c := range loaded {
		left = append(left, c.Crowded()...)
	}
	var out []string
	for _, c := range left {
		leads := ""
		if c.At != c.Location {
			leads = "it leads to " + c.At + ", and "
		}
		row := c.Location + " is not kept from a plugin that may read " + c.Folder + ": " + leads + "`confine: strict` leaves " +
			"a file out of a folder by naming every other entry of it, of which that one has more than a command line takes — " +
			"keep it as a file of its own outside " + c.Folder
		if !slices.Contains(out, row) {
			out = append(out, row)
		}
	}
	return out
}

// confinementRefusal is why no plugin starts. A config that does not load is one
// reason on Linux, and what is wrong with it has a row of its own.
func confinementRefusal(err error) string {
	_, unread := config.Load()
	if stopped, ok := besidesTheFault(err, unread); ok {
		return stopped + " — the config row says why"
	}
	return err.Error()
}

// said is a row's one-line summary and, under --detail, the rest of it. The
// rest starts with the punctuation that joins it to the summary, so the two
// read as one sentence when both are shown.
func said(detail bool, summary, rest string) string {
	if detail {
		return summary + rest
	}
	return summary
}

// sandboxDetail is the confinement row for a machine that confines, over the
// deny set it resolved.
//
// The summary keeps every number and the bound — "everything else is readable"
// — and points at the one exception it leaves out, so that it never overstates
// what is protected; the exception itself, and why it is there, is what
// --detail adds.
func sandboxDetail(deny pluginhost.DenySet, detail bool) string {
	noAccess, noRead := len(deny.NoAccess)+len(deny.NoSignIn), len(deny.NoRead)
	way := format.Count(len(deny.NoMove), "name", "names") + " on the way pinned"
	// Only where an administrator installed plugins for everyone.
	noWrite, whose := "", ""
	if n := len(deny.NoWrite); n > 0 {
		noWrite, whose = fmt.Sprintf(", %d denied write", n), " (the plugins installed for everyone)"
	}
	if !detail {
		return fmt.Sprintf(
			"sandbox-exec: %s denied read+write%s, %d denied read, %s; everything else is "+
				"readable — one exception, which --detail names",
			format.Count(noAccess, "path", "paths"), noWrite, noRead, way)
	}
	return fmt.Sprintf(
		"sandbox-exec: %s denied read+write (rta's own state and what your AI clients sign in with)%s, "+
			"%d denied read (%s), %s in place, so that a plugin moves none of them away, and makes none that is "+
			"missing on the way to what it does not write; everything else is readable, and so is an installed plugin's own directory "+
			"under the store — reads only, the one place inside rta's state that is, "+
			"because a process that cannot read its own directory cannot verify a "+
			"certificate",
		format.Count(noAccess, "path", "paths"), noWrite+whose,
		noRead, format.Plural(noRead, "a credential location", "credential locations"), way)
}

// declaresUnread is a variable so a test can have a plugin that says more than
// this rta reads without building one.
var declaresUnread = (*pluginhost.Client).Unread

// SDK plugins actually loaded, and anything about them worth knowing but
// not worth printing before every command.
//
// Each is started first (pluginhost.Client.Try). A load goes by what it remembers of a
// plugin, so one that does not run any more was a row that says ok, in the one report
// somebody reads to find out why its commands fail.
func doctorLoadedPlugins(ctx context.Context, add func(check, status, detail string)) {
	if plugins := loadedPlugins; len(plugins) > 0 {
		trust := plugintrust.Load()
		failed := tryAll(ctx, plugins)
		for i, p := range plugins {
			if f := failed[i]; f != nil {
				addFailedPlugin(add, *f)
				continue
			}
			detail := fmt.Sprintf("%s (%s, %s)",
				p.Identity.Path, format.Count(len(p.Declared.Capabilities), "capability", "capabilities"),
				p.Identity.Short())
			status := "ok"
			// What it declares and this rta will not run. A warning, as an
			// artifact nothing approved is: it is something the operator
			// installed and is not getting, and the fix is theirs.
			if len(p.Refused) > 0 {
				status = "warn"
				few, rest := fewRefused(p.Declared.Name, p.Refused)
				for _, f := range few {
					detail += " — " + f.Refusal().Message
				}
				if rest != "" {
					detail += " — " + rest
				}
				detail += "; " + registry.UpgradeHint
			} else if declaresUnread(p) {
				// What it declares and this rta passes over, which restricts
				// nothing or it would be above: a note, and only where the row
				// does not already send the operator to a newer rta.
				status = "info"
				detail += " — declares something this rta does not read, and runs without it; a newer rta reads it"
			}
			// A credential location it asked for and has not been given.
			//
			// **This is the row that would have saved a day.** A plugin whose
			// every call needs a kubeconfig fails with whatever its own tool
			// says about a file it cannot open — kubectl's is "operation not
			// permitted", which reads as a broken installation and not as a
			// decision nobody has made. doctor is where somebody looks when a
			// thing behaves oddly, so the decision belongs here, named, with
			// the command beside it.
			allowed := trust.Allowed(p.Identity.Digest)
			if missing := ungranted(p.Declared.Needs, allowed); len(missing) > 0 {
				status = "warn"
				detail += fmt.Sprintf(" — asks to read %s and has no access to it; "+
					"calls that need it fail. `rta plugin access add %s`",
					needNames(missing), p.Declared.Name)
			} else if len(p.Declared.Needs) > 0 {
				// The granted case, said out loud. A credential location a
				// plugin may read is a standing permission, and a tool whose
				// argument is that authorisation should be something you can
				// point at cannot report only the permissions it withheld.
				// `rta plugin access` lists it; doctor is where somebody reads
				// what this machine is currently letting happen.
				detail += fmt.Sprintf(" — may read %s; `rta plugin access rm %s` takes it back",
					needNames(p.Declared.Needs), p.Declared.Name)
			}
			// A program it starts and this machine does not have. Said here
			// for the reason the ungranted need is: the call that needs it
			// fails with whatever exec says, and doctor is where somebody
			// looks when a plugin that installed fine does nothing.
			if len(p.Declared.Runs) > 0 {
				if _, missing := programsHere(p.Declared, pluginConfig.For(p.Declared.Name)); len(missing) > 0 {
					status = "warn"
					detail += fmt.Sprintf(" — runs %s, not found on $PATH; calls that start it fail",
						format.And(missing))
				}
			}
			// And the paths named for it, the operator's own decision, said as
			// the granted needs are, and said to change nothing where strict
			// does not confine: a path named on a laptop is read anyway there.
			if named := trust.Paths(p.Identity.Digest); len(named) > 0 {
				where := "under confine: strict"
				if strict, _, err := pluginhost.Strict(); err != nil || !strict {
					where = "where confine: strict confines it, which is not here"
				}
				detail += fmt.Sprintf(" — may read %s %s; `rta plugin access rm %s --path <path>` takes one back",
					strings.Join(named, ", "), where, p.Declared.Name)
			}
			add("plugin "+p.Declared.Name, status, detail)
		}
	}
}

// tryPlugin is a variable so a test can have a plugin that does not start any more without
// building one.
var tryPlugin = (*pluginhost.Client).Try

// tryAll is what each of plugins comes to when it is started, nil for one that runs. All
// at the same time, or as many as this machine has processors for: most of a start is
// waiting, and one after the other a dozen of them took the report half a second.
func tryAll(ctx context.Context, plugins []*pluginhost.Client) []*pluginhost.Failed {
	failed := make([]*pluginhost.Failed, len(plugins))
	slots := make(chan struct{}, runtime.GOMAXPROCS(0))
	var trying sync.WaitGroup
	for i, p := range plugins {
		slots <- struct{}{}
		trying.Go(func() {
			defer func() { <-slots }()
			failed[i] = tryPlugin(p, ctx)
		})
	}
	trying.Wait()
	return failed
}

// Found on $PATH and not run, because nothing said this artifact may.
// A warning rather than info: it is a plugin the operator installed and
// is not getting, and the fix is one command.
func doctorUntrustedPlugins(add func(check, status, detail string)) {
	for _, u := range untrustedPluginsFound {
		if u.Taken {
			add("plugin "+u.Name, "warn", fmt.Sprintf(
				"%s (%s) was found on $PATH and not run, and %q is already registered — "+
					"trusting it would collide rather than add anything; remove or rename the file",
				u.Path, u.Short(), u.Name))
			continue
		}
		add("plugin "+u.Name, "warn", fmt.Sprintf(
			"%s (%s) is installed and was not run — nothing has said this artifact may. "+
				"`rta plugin trust %s` after checking where it came from",
			u.Path, u.Short(), u.Name))
	}
	if n := plugintrust.Load().Len(); n > 0 {
		add("plugin trust", "ok", format.Count(n, "artifact", "artifacts")+
			" approved to run — `rta plugin untrust <name>` takes one back")
	}
}

// What agents have been doing, and whether the record of it is intact.
// A ledger is a promise, and an unverified promise is the
// kind of thing somebody builds a policy on.
func doctorRecord(add func(check, status, detail string)) {
	rep, lerr := agentlog.Verify()
	// Its own row, whatever else the record says about itself. A file carrying
	// a segment's name and a number rta has never rolled was put there by
	// something else — it changes nothing about the record, because rta no
	// longer counts it as part of one, and the thing worth acting on is
	// whatever can write into rta's data directory.
	if n := len(rep.Foreign); n > 0 {
		add("agent log", "warn", fmt.Sprintf(
			"%s in the data directory %s named like part of the record and %s not written by rta, "+
				"so %s excluded from it (%s)",
			format.Count(n, "file", "files"), format.Plural(n, "is", "are"),
			format.Plural(n, "was", "were"), format.Plural(n, "it is", "they are"),
			strings.Join(rep.Foreign, ", ")))
	}
	if lerr != nil {
		// A data directory rta cannot write is the data row's to say, once; the
		// record is no more broken for it.
		if filelock.Unwritable(lerr) == nil {
			add("agent log", "warn", lerr.Error())
		}
	} else if rep.Broken != 0 {
		// Said whether or not anything is left: "the whole record has been
		// removed" is precisely the case where rep.Entries is zero.
		add("agent log", "warn", fmt.Sprintf(
			"the record of agent calls breaks at entry %d — %s; `rta agent log --detail` shows it",
			rep.Broken, rep.Why))
	} else if rep.Entries > 0 {
		if rep.Missed > 0 {
			// A record with a hole in it is a warn, not an ok, whatever else
			// is right about it: this is the one number that says the answer
			// to "what did it touch" is incomplete.
			add("agent log", "warn", fmt.Sprintf(
				"%s could not be written to the record — `rta agent log --detail` shows where; "+
					"the rest of it verifies", format.Count(int(rep.Missed), "agent call", "agent calls")))
		}
		add("agent log", "ok", recordNote(rep)+" — `rta agent log` reads it")
	}
	// Last, so that a record with other things to say is still reported as one
	// that cannot be written. An error rather than a warning: a call that needs
	// a grant is refused while it cannot (core.record.unwritable) and every
	// other one runs with nothing written down, a state the operator should
	// meet here and not first as an agent's refusal.
	if agentlog.Started() {
		if err := agentlog.Writable(); err != nil {
			add("agent log", "error", fmt.Sprintf(
				"the record of agent calls cannot be written: %v — a call that needs a grant is refused until it can, and the rest are not recorded", err))
		}
	}
}

// doctorSelection says when the file that records which environment is switched
// on cannot be believed. The agents' fence is held shut while it is (every
// grant naming a profile stops covering a call), which looks, from an agent,
// like grants that stopped working; here it is named, with the way out.
func doctorSelection(add func(check, status, detail string)) {
	if _, err := profile.ReadSelection(); err != nil {
		add("profile selection", "error", unverifiedSelection(err))
	}
}

// unverifiedSelection is a selection file that cannot be believed, what that
// costs and the way out, in the words doctor and `rta use` both give it.
func unverifiedSelection(err error) string {
	return err.Error() + " — every profile is refused to agents until it is " +
		"written again: `rta use <profile>` to switch one on, `rta use --off` for none"
}

// recordNote is how far back an intact record goes. Retention is reported
// rather than warned about: rotation is the answer to a growing file, and
// what an operator needs to know is how far back the record they are about
// to read actually goes.
func recordNote(rep agentlog.Report) string {
	note := format.Count(rep.Entries, "agent call", "agent calls") + " recorded, chain intact"
	if rep.Files > 1 {
		note += fmt.Sprintf(" across %d files (%s)", rep.Files, format.Bytes(rep.Size))
	}
	if n := int(rep.Retired); n > 0 {
		note += fmt.Sprintf("; the %s before it %s retired %s", format.Count(n, "call", "calls"),
			format.Plural(n, "was", "were"), rep.RetiredAt.Local().Format("2006-01-02"))
	}
	return note
}

// And what is waiting on the operator right now. This is the one check
// with a clock on it: a parked call expires, so a person who learns
// about it from a health check has minutes, not days.
func doctorConsent(add func(check, status, detail string)) {
	if q, cerr := consent.Scan(); cerr == nil {
		if waiting := q.Waiting; len(waiting) > 0 {
			soonest := waiting[0]
			for _, r := range waiting[1:] {
				if r.Deadline.Before(soonest.Deadline) {
					soonest = r
				}
			}
			add("agent consent", "warn", waitingNote(len(waiting),
				time.Until(soonest.Deadline).Truncate(time.Second)))
		}
		// Its own row, and the loudest sentence in this function. A request
		// that does not match the call it is bound to was rewritten after rta
		// wrote it, by something with access to the data directory — which is
		// an attempt to have the operator approve one call while reading
		// another, and is worth saying plainly even though it did not work.
		if len(q.Tampered) > 0 {
			add("agent consent", "warn", tamperedNote(q.Tampered)+agentcap.OtherBuildParks())
		}
	}
}

// waitingNote is the queue's row, which names the soonest deadline — "the
// next" of one call is that call.
func waitingNote(n int, left time.Duration) string {
	return fmt.Sprintf("%s waiting for you — %s in %s; `rta agent pending` lists %s",
		format.Count(n, "call is", "calls are"), format.Plural(n, "it expires", "the next expires"),
		left, format.Plural(n, "it", "them"))
}

// tamperedNote is the loudest sentence, and every word of it that follows
// the count agrees with it: one request is bound to one call, several each
// to their own.
func tamperedNote(ids []string) string {
	n := len(ids)
	return fmt.Sprintf("%s on the consent queue %s not describe the %s bound to — something "+
		"rewrote %s after rta parked %s, and %s not be offered or answered (%s)",
		format.Count(n, "request", "requests"), format.Plural(n, "does", "do"),
		format.Plural(n, "call it is", "calls they are"), format.Plural(n, "it", "them"),
		format.Plural(n, "it", "them"), format.Plural(n, "it will", "they will"),
		strings.Join(ids, ", "))
}

// Provenance for managed plugins: what rta.lock recorded
// against what the store and the loaded processes actually say. Every
// mismatch here is a fact about drift, stated rather than repaired —
// the lockfile records, it never authorizes.
func doctorManagedPlugins(add func(check, status, detail string)) {
	if _, verr := plugindist.ReadLockForChange(); verr != nil {
		add("managed plugins", "warn", verr.Message+" — nothing below is listed from it, and "+
			"`rta plugin install`, `upgrade`, `remove` and `prune` refuse until it is fixed or removed")
	}
	for _, e := range plugindist.ReadLock() {
		short := registry.ShortDigest(e.Digest)
		name, status := "managed "+e.Name, "ok"
		detail := fmt.Sprintf("%s from index %q (%s)", e.Version, e.Index, short)
		current, linked := plugindist.CurrentDigest(e.Name)
		switch {
		case !linked:
			status, detail = "warn", detail+" — the store's bin link is gone; "+
				"`rta plugin install "+e.Name+"` after `rta plugin rm "+e.Name+"` restores it"
		case current != e.Digest:
			status, detail = "warn", detail+fmt.Sprintf(
				" — the store serves %.12s while rta.lock records %s: an upgrade that did not "+
					"finish, or a swap rta did not make", current, short)
		}
		if _, attached := plugindist.IndexByName(e.Index); !attached {
			if status == "ok" {
				status = "info"
			}
			detail += " — index " + e.Index + " is no longer attached, so upgrade has nowhere to ask"
		}
		// A $PATH copy outranking the managed one is ordinary shadowing,
		// deliberate or stale — said here because the managed row is where
		// somebody looks when the version they installed is not the one
		// answering.
		for _, p := range loadedPlugins {
			if p.Declared.Name == e.Name &&
				!plugindist.InStore(p.Identity.Path) {
				status = "warn"
				detail += " — shadowed: calls run " + p.Identity.Path + ", not the managed copy"
				// A copy in the system root is no stray: discovery ranks it above the
				// operator's store by design, and `rta plugin rm` cannot undo that.
				// Said, since "shadowed" reads as a $PATH mistake to go and fix.
				if plugindist.InSystemRoot(p.Identity.Path) {
					detail += " (it is in the system root, which outranks the operator's store)"
				}
			}
		}
		add(name, status, detail)
	}
}

// What the image installed, from the system root's own record: the version,
// the index it was installed from and the digest, with the binary checked to
// still be where the record says. Nothing here is the operator's to fix by
// hand — a missing binary in a read-only root is a broken image — so the row
// says so rather than suggesting a command.
func doctorSystemPlugins(add func(check, status, detail string)) {
	for _, e := range plugindist.ReadSystemLock() {
		short := registry.ShortDigest(e.Digest)
		detail := fmt.Sprintf("%s from index %q (%s), installed by the image or the package",
			e.Version, e.Index, short)
		bin := filepath.Join(pluginhost.SystemBin(), pluginhost.BinaryName(e.Name))
		if _, err := os.Stat(bin); err != nil {
			add("image "+e.Name, "warn", detail+" — "+bin+" is missing: the root's record and its "+
				"binaries disagree, which is a broken image or package rather than anything to repair here")
			continue
		}
		add("image "+e.Name, "ok", detail)
	}
}

// MCP clients we can install into.
func doctorClients(reg *registry.Registry, add func(check, status, detail string), detail bool) {
	env := aicli.HostEnv()
	wd, _ := os.Getwd()
	var rows [][3]string
	for _, c := range mcpClients() {
		if !c.MCP.ByScope {
			continue
		}
		installed := c.OnPath(env)
		if installed {
			add(c.Bin+" CLI", "ok", "found — `rta mcp install "+c.Name+"` available")
		} else {
			add(c.Bin+" CLI", "info", "not found — `rta mcp serve` still works with any MCP client")
		}
		rows = append(rows, scopedRows(c, installed, scopedRegistrations(c, env.Home, wd))...)
	}
	// Presence and registration, right after the CLI they are about.
	rows = slices.Concat(connectedRows(agentsession.Self(), detail), startedWithRows(reg), rows)
	for _, r := range append(rows, otherClientRows(env.Home, wd)...) {
		add(r[0], r[1], r[2])
	}
}
