package app

import (
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/this-is-tobi/rta/internal/activity"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/hook"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// `rta hook`: rta beside the AI CLIs a person already uses.
//
// The CLIs keep running as they are, with their own permissions and their own
// hooks; rta adds one of its own to each, which reports every session, prompt
// and tool call into a record on this machine (internal/activity) that the
// agent views read. What a hook can and cannot be is internal/hook's: it
// hardens and correlates and never gates. What this file adds is the part a
// person meets — what is written where, asked once, said plainly, and taken
// out again by one command.
//
// The receivers themselves, `rta hook <cli> <event>`, never reach this tree:
// cmd/rta hands them to internal/hook before the registry or a plugin is
// loaded, because every CLI runs one for every tool call an agent makes.

// codeHookNotFound is a CLI named, or looked for, that is not on this machine.
const codeHookNotFound = "core.hook.not_found"

func newHookCommand(opts *globalOpts) *cobra.Command {
	cmd := &cobra.Command{
		Use:   "hook",
		Short: "Hear what your AI CLIs do: put rta's hooks into them, see that they report, or take them out",
		Long: "rta keeps a record, on this machine, of what the AI CLIs you already use " +
			"report through their hooks: each session, prompt and tool call, and how it ended, " +
			"secrets masked. `rta hook install` puts rta's hooks into the CLIs found here, " +
			"writing only files of its own; `rta hook status` says which report and when each " +
			"was last heard; `rta hook uninstall` takes them out again. `rta agent session list` " +
			"shows the sessions they reported; `rta hook rules` says what the rules do in each.\n\n" +
			"A hook runs inside the CLI and is the CLI's to run: it never blocks or changes a call, " +
			"and what it records is what the CLI said. Off, which is the default, every rule leaves " +
			"the hooks in the background; on, the hook before a call waits for rta's answer, about " +
			"ten milliseconds, and an ask is yours to answer in the CLI's own prompt.",
		RunE: groupRunE,
	}
	cmd.AddCommand(newHookInstallCommand(opts), newHookUninstallCommand(opts), newHookStatusCommand(opts),
		newHookRulesCommand(opts))
	return cmd
}

// installableCLIs is every CLI rta puts hooks into, in the table's order.
func installableCLIs() []hook.CLI {
	var out []hook.CLI
	for _, c := range hook.CLIs() {
		if c.Install != nil {
			out = append(out, c)
		}
	}
	return out
}

func hookCompletions() []cobra.Completion {
	clis := installableCLIs()
	out := make([]cobra.Completion, 0, len(clis))
	for _, c := range clis {
		out = append(out, cobra.CompletionWithDesc(c.Name, c.Label))
	}
	return out
}

func cliNames(clis []hook.CLI) []string {
	names := make([]string, len(clis))
	for i, c := range clis {
		names[i] = c.Name
	}
	return names
}

func cliLabels(clis []hook.CLI) []string {
	labels := make([]string, len(clis))
	for i, c := range clis {
		labels[i] = c.Label
	}
	return labels
}

// hookTargets is the CLIs a command acts on: the ones named, each once, or
// every CLI rta puts hooks into. With found, an install's rule, a CLI must be
// on this machine: named and not here is refused, and unnamed ones not here
// are notHere, for the plan to say.
func hookTargets(env hook.Env, names []string, found bool) (targets, notHere []hook.CLI, verr *view.Error) {
	all := installableCLIs()
	if len(names) == 0 {
		for _, c := range all {
			if !found || c.Found(env) {
				targets = append(targets, c)
			} else {
				notHere = append(notHere, c)
			}
		}
		if len(targets) == 0 {
			return nil, nil, view.Errorf(codeHookNotFound, "no AI CLI rta puts hooks into is on this machine").
				WithHint("rta looks for " + lookedFor(env, all))
		}
		return targets, notHere, nil
	}
	for _, name := range names {
		i := slices.IndexFunc(all, func(c hook.CLI) bool { return c.Name == name })
		if i < 0 {
			return nil, nil, &view.Error{Code: CodeUsage,
				Message: fmt.Sprintf("rta puts no hooks into %q", name),
				Hint:    "it puts them into " + format.And(cliNames(all))}
		}
		c := all[i]
		if slices.ContainsFunc(targets, func(t hook.CLI) bool { return t.Name == c.Name }) {
			continue
		}
		if found && !c.Found(env) {
			return nil, nil, view.Errorf(codeHookNotFound, "%s is not on this machine", c.Label).
				WithHint("rta looks for " + lookedFor(env, []hook.CLI{c}) + "; install it first")
		}
		targets = append(targets, c)
	}
	return targets, nil, nil
}

// lookedFor says where each CLI is looked for: `claude on PATH or ~/.claude`.
func lookedFor(env hook.Env, clis []hook.CLI) string {
	each := make([]string, 0, len(clis))
	for _, c := range clis {
		where := c.Bin + " on PATH"
		if home := c.HomeIn(env); home != "" {
			where += " or " + env.Shown(home)
		}
		each = append(each, where)
	}
	return format.And(each)
}

// hookParams is what this rta writes into a hook: its own path, as `rta mcp
// install` registers it, and the data directory it reads, made absolute — a
// relative RTA_DATA_DIR would be read from wherever the agent works.
func hookParams(titles bool) (hook.Params, *view.Error) {
	p, err := hook.HostParams(titles)
	if err != nil {
		return hook.Params{}, view.Errorf("core.hook.params", "%v", err)
	}
	return p, nil
}

// refuseUnreadRules refuses what is written for the rules that are on, or says what
// they are, over a configuration that does not read. Taken as every rule off, it
// has an install write the hooks without the rules, which stay out of them once the
// file is mended, and the rules' page call each one off.
func refuseUnreadRules(unread error) *view.Error {
	if unread == nil {
		return nil
	}
	refusal := *view.AsError(unread, "config.invalid")
	refusal.Message = "which of rta's rules are on is not known: " + refusal.Message
	return &refusal
}

func loadHookRecord(dataDir string) (hook.Record, *view.Error) {
	rec, err := hook.LoadRecord(dataDir)
	if err != nil {
		return hook.Record{}, view.Errorf("core.hook.record", "the record of the files rta wrote into the CLIs: %v", err).
			WithHint("until it reads, rta changes none of them; deleted, every one of them reads as " +
				"somebody else's and is left as it is")
	}
	return rec, nil
}

// hookPlan is one CLI as an install finds it.
type hookPlan struct {
	cli    hook.CLI
	home   string
	files  []hook.File
	states []hook.FileState
}

func (h hookPlan) pending() bool {
	return slices.Contains(h.states, hook.StateAbsent) || slices.Contains(h.states, hook.StateOutdated)
}

// shownAs is the plan's name for the files: the one file, or the directory
// they share.
func (h hookPlan) shownAs(env hook.Env) string {
	if len(h.files) == 1 {
		return env.Shown(filepath.Join(h.home, h.files[0].Path))
	}
	dir := path.Dir(h.files[0].Path)
	for _, f := range h.files[1:] {
		for !strings.HasPrefix(f.Path, dir+"/") && dir != "." {
			dir = path.Dir(dir)
		}
	}
	return env.Shown(filepath.Join(h.home, dir)) + "/"
}

func (h hookPlan) pathsIn(env hook.Env, states ...hook.FileState) []string {
	var out []string
	for i, f := range h.files {
		if slices.Contains(states, h.states[i]) {
			out = append(out, env.Shown(filepath.Join(h.home, f.Path)))
		}
	}
	return out
}

func recordsLine(env hook.Env, p hook.Params) string {
	what := "sessions, prompt titles, tool calls and how they ended"
	if !p.PromptTitles {
		what = "sessions, that a prompt was sent, tool calls and how they ended"
	}
	return what + " — secrets masked, kept on this machine in " + env.Shown(activity.Dir(p.DataDir))
}

// planView is what an install would do, CLI by CLI: what it writes, what it
// records, what each rule that is on does there, what it never does, and how
// to undo it.
func planView(env hook.Env, plans []hookPlan, installed, notHere []hook.CLI, p hook.Params) view.Sections {
	var page view.Sections
	place := herePlace(env)
	for _, h := range plans {
		var kv view.KeyValue
		if every(h.states, hook.StateAbsent) {
			kv.Pairs = append(kv.Pairs, view.Pair{Key: "writes", Value: h.shownAs(env) + " — " + h.cli.Install.Writes})
		} else {
			for _, f := range h.pathsIn(env, hook.StateAbsent) {
				kv.Pairs = append(kv.Pairs, view.Pair{Key: "writes", Value: f})
			}
			for _, f := range h.pathsIn(env, hook.StateOutdated) {
				kv.Pairs = append(kv.Pairs, view.Pair{Key: "updates", Value: f + " — rta's own, unedited, from an older install"})
			}
		}
		for _, f := range h.pathsIn(env, hook.StateChanged) {
			kv.Pairs = append(kv.Pairs, view.Pair{Key: "keeps", Value: f + keptNote(env, h.cli, p.DataDir)})
		}
		yours := false
		for i, f := range h.files {
			if s := h.states[i]; s == hook.StatePartial || s == hook.StateTheirs {
				kv.Pairs = append(kv.Pairs, view.Pair{Key: "add to",
					Value: env.Shown(filepath.Join(h.home, f.Path)) + yoursNote(env, h.cli, p.DataDir, s)})
				yours = true
			}
		}
		if !h.pending() && !yours {
			// Every file is there and edited: the install writes nothing, so
			// there is no record, no promise and no undo to speak of.
			page.Items = append(page.Items, view.Section{ID: h.cli.Name, Title: h.cli.Label, View: kv})
			continue
		}
		if needs := h.cli.Install.Needs; needs != "" {
			kv.Pairs = append(kv.Pairs, view.Pair{Key: "needs", Value: needs + "; an older one reads none of it"})
		}
		// Entries a person adds by hand are theirs to take out again, so an
		// undo is said only for what rta writes; what they record and never do
		// is the same however they got there, and is what they decide on.
		kv.Pairs = append(kv.Pairs, view.Pair{Key: "records", Value: recordsLine(env, p)})
		never := h.cli.Install.Never
		ruled := false
		for _, rule := range config.HookRuleNames() {
			value := p.Rules.Get(rule)
			line := h.cli.RuleLine(rule, value)
			if line == "" {
				continue
			}
			if unserved(env, place, h.cli, rule, value) {
				line += " — once `rta mcp install " + h.cli.Name + "` adds rta's MCP server there"
			}
			kv.Pairs = append(kv.Pairs, view.Pair{Key: config.HookRuleLabel(rule), Value: line})
			ruled = true
		}
		if ruled {
			kv.Pairs = append(kv.Pairs, view.Pair{Key: "waits", Value: h.cli.Install.Waits})
			never = h.cli.Install.NeverRules
		}
		kv.Pairs = append(kv.Pairs, view.Pair{Key: "never", Value: never})
		if h.pending() {
			kv.Pairs = append(kv.Pairs, view.Pair{Key: "undo", Value: "rta hook uninstall " + h.cli.Name})
		}
		page.Items = append(page.Items, view.Section{ID: h.cli.Name, Title: h.cli.Label, View: kv})
	}
	clis := make([]hook.CLI, 0, len(plans)+len(installed))
	for _, h := range plans {
		clis = append(clis, h.cli)
	}
	if sec, ok := statusLineSection(env, append(clis, installed...), p); ok {
		page.Items = append(page.Items, sec)
	}
	if len(installed) > 0 {
		page.Items = append(page.Items, view.Section{ID: "installed", Title: "Already installed",
			View: view.Text{Body: format.And(cliLabels(installed))}})
	}
	if len(notHere) > 0 {
		page.Items = append(page.Items, view.Section{ID: "not-here", Title: "Not on this machine",
			View: view.Text{Body: format.And(cliLabels(notHere))}})
	}
	return page
}

func every(states []hook.FileState, s hook.FileState) bool {
	for _, got := range states {
		if got != s {
			return false
		}
	}
	return len(states) > 0
}

// yoursNote follows the path of a hooks file of the person's an install
// leaves, wherever it names one: rta never writes it, so the note says what
// of rta's is in it and how this rta's go there instead.
func yoursNote(env hook.Env, c hook.CLI, dataDir string, s hook.FileState) string {
	show := "`rta hook install " + c.Name + " --show` prints "
	if s == hook.StateTheirs {
		return " — your own hooks file, which rta never writes: " + show + "rta's entries; " + c.Install.Merge
	}
	holds := "entries of rta's that are not the ones this rta writes"
	if dir := elsewhere(env, c, dataDir); dir != "" {
		holds = "entries of rta's that record to " + env.Shown(dir) + ", which this rta does not read"
	}
	return " — your own hooks file, which rta never writes, holds " + holds + ": " + show +
		"this rta's; take those out of it, then " + c.Install.Merge
}

// shownFile is one file --show prints: where it goes and what it holds, and,
// for a hooks file of the person's, how what it holds goes into theirs.
type shownFile struct {
	path, content, merge string
}

// filesView is --show: every file an install writes, whole, by where it goes —
// a pair each in files, so that a script lifts one file out of -o json by its
// path, as it lifts `rta mcp install --show`'s block. A hooks file of the
// person's is the same pair, and the entries rta's file holds are what goes
// into theirs; a terminal says so (renderFiles).
func filesView(env hook.Env, targets []hook.CLI, p hook.Params, rec hook.Record) ([]shownFile, *view.Error) {
	var shown []shownFile
	for _, c := range targets {
		rendered, states, err := hook.Check(c, env, p, rec)
		if err != nil {
			return nil, view.Errorf("core.hook.params", "%v", err)
		}
		for i, f := range rendered {
			file := shownFile{path: filepath.Join(c.HomeIn(env), f.Path), content: string(f.Content)}
			switch states[i] {
			case hook.StateTheirs:
				file.merge = c.Install.Merge
			case hook.StatePartial:
				file.merge = "take the entries of rta's out of yours, then " + c.Install.Merge
			case hook.StateMerged:
				file.merge = "yours holds them already"
			}
			shown = append(shown, file)
		}
	}
	return shown, nil
}

// renderFiles draws --show. At a terminal each file is its path and then its
// lines as they are, unwrapped, which is how a file is read before it is
// trusted, or, for a hooks file of the person's, where the lines go and how;
// anywhere else it is the key/value answer, for a program.
func renderFiles(cmd *cobra.Command, opts *globalOpts, env hook.Env, shown []shownFile) error {
	f, err := opts.format()
	if err != nil {
		return err
	}
	if f != cli.Pretty {
		var files view.KeyValue
		for _, s := range shown {
			files.Pairs = append(files.Pairs, view.Pair{Key: s.path, Value: s.content, Syntax: view.SyntaxOf(s.path)})
		}
		return renderView(cmd, opts, files)
	}
	out := cmd.OutOrStdout()
	o := renderOptions(cmd, f, opts.noColor)
	for i, s := range shown {
		if i > 0 {
			if _, err := fmt.Fprintln(out); err != nil {
				return err
			}
		}
		head := []view.Pair{{Key: "file", Value: env.Shown(s.path)}}
		if s.merge != "" {
			head = []view.Pair{{Key: "add to", Value: env.Shown(s.path) + " — your own hooks file, which rta never writes"},
				{Key: "how", Value: s.merge}}
		}
		if err := cli.Render(out, view.KeyValue{Pairs: head}, o); err != nil {
			return err
		}
		block := o
		block.Width = 0
		if err := cli.Render(out, view.TextOf(s.path, s.content), block); err != nil {
			return err
		}
	}
	return nil
}

func newHookInstallCommand(opts *globalOpts) *cobra.Command {
	var show, noTitles bool
	names := cliNames(installableCLIs())
	var own, theirs []string
	for _, c := range installableCLIs() {
		if c.Install.Merge == "" {
			own = append(own, c.Install.Into)
		} else {
			theirs = append(theirs, c.Label+" ("+c.Install.Into+")")
		}
	}
	cmd := &cobra.Command{
		Use:   "install [cli...]",
		Short: "Put rta's hooks into the AI CLIs found here, or the ones named (" + strings.Join(names, ", ") + ")",
		Long: "Puts rta's hooks into each AI CLI found on this machine, or into the ones named, " +
			"so that each reports its sessions, prompts and tool calls into rta's record.\n\n" +
			"Only files of rta's own are written: " + strings.Join(own, ", ") + ", and the hooks file " +
			format.Or(theirs) + " reads where there is none yet. No CLI's settings " +
			"file is touched, and a file somebody edited since rta wrote it is left as it is. A hooks " +
			"file of yours is never written: --show prints rta's entries for you to add, and status " +
			"reads them there once you have. Each hook names this rta's path and its data directory, " +
			"so a CLI started from another environment still records here.\n\n" +
			"At a terminal it shows what it would write and asks; --yes answers for a script, " +
			"--dry-run shows the plan, and --show prints the files themselves. Run again, it " +
			"rewrites only rta's own files that an older rta wrote.",
		ValidArgs: hookCompletions(),
		RunE: func(cmd *cobra.Command, args []string) error {
			env := hook.HostEnv()
			targets, notHere, verr := hookTargets(env, args, true)
			if verr != nil {
				return verr
			}
			p, verr := hookParams(!noTitles)
			if verr != nil {
				return verr
			}
			if verr := refuseUnreadRules(p.RulesUnread); verr != nil {
				return verr
			}
			rec, verr := loadHookRecord(p.DataDir)
			if show {
				// --show writes nothing, so a record that does not read only
				// costs telling rta's own outdated file from one of the
				// person's, which is not worth refusing to print the files.
				if verr != nil {
					rec = hook.Record{}
				}
				files, verr := filesView(env, targets, p, rec)
				if verr != nil {
					return verr
				}
				return renderFiles(cmd, opts, env, files)
			}
			if verr != nil {
				return verr
			}
			// plans are the CLIs the plan has something to say about: pending
			// the ones with files to write, and beside them the ones whose files
			// are there and edited, which an install keeps, or are the person's,
			// to add rta's entries to. installed are the ones holding the hooks
			// this rta would write.
			var plans, pending []hookPlan
			var installed []hook.CLI
			for _, c := range targets {
				files, states, err := hook.Check(c, env, p, rec)
				if err != nil {
					return view.Errorf("core.hook.params", "%v", err)
				}
				h := hookPlan{cli: c, home: c.HomeIn(env), files: files, states: states}
				switch {
				case h.pending():
					plans, pending = append(plans, h), append(pending, h)
				case hook.AllInstalled(states):
					installed = append(installed, c)
				default:
					plans = append(plans, h)
				}
			}
			// A dry run returns here whatever there is to do: with nothing to
			// write, going on would answer as an install and save the record.
			if opts.dryRun {
				return renderView(cmd, opts, planView(env, plans, installed, notHere, p))
			}
			if len(pending) > 0 && !opts.yes {
				labels := format.And(cliLabels(pendingCLIs(pending)))
				if !confirmTerminal() {
					return &view.Error{Code: CodeConfirmRequired,
						Message: "putting rta's hooks into " + labels + " writes files into their directories and needs confirmation",
						Hint:    "re-run with --yes to confirm, or --dry-run to preview"}
				}
				w := cmd.ErrOrStderr()
				_ = cli.Render(w, planView(env, plans, installed, notHere, p), questionOptions(cmd, opts.noColor))
				if !askYes(cmd.Context(), w, "Install rta's hooks into "+labels+"? [y/N] ") {
					return declinedConfirmation(w)
				}
			}
			return applyHooks(cmd, opts, env, targets, p, rec)
		},
	}
	cmd.Flags().BoolVar(&show, "show", false, "print every file the install writes, whole, and write nothing")
	cmd.Flags().BoolVar(&noTitles, "no-prompt-titles", false,
		"record only that a prompt was sent, not its first line")
	return cmd
}

// keptNote follows the path of a file an install leaves, wherever it names
// one: why it is left, and what puts rta's there again. A file rta wrote for
// another data directory is rta's and not an edit, and an uninstall from that
// directory, as `rta hook status` says, takes it out and off that directory's
// record, where deleting it by hand would leave it listed there.
func keptNote(env hook.Env, c hook.CLI, dataDir string) string {
	if dir := elsewhere(env, c, dataDir); dir != "" {
		return " — rta's, recording to " + env.Shown(dir) + ", which this rta does not read; RTA_DATA_DIR=" + dir +
			" rta hook uninstall " + c.Name + ", then rta hook install " + c.Name + ", moves it here"
	}
	return " — edited since rta wrote it, so left as it is; delete it, then run rta hook install " + c.Name +
		" to have rta's"
}

// elsewhere is the data directory the CLI's hooks on disk record to when it is
// not dataDir — hooks rta wrote from a shell with another RTA_DATA_DIR — and ""
// when they record here or name none. Status says such hooks record
// elsewhere, and so does every answer that leaves them.
func elsewhere(env hook.Env, c hook.CLI, dataDir string) string {
	if dir := hook.RecordsTo(c, env); dir != "" && dir != dataDir {
		return dir
	}
	return ""
}

// unrecorded is the CLI's hook files on disk that are not among known: the
// ones the record of this data directory does not hold.
func unrecorded(env hook.Env, c hook.CLI, known []string) []string {
	var out []string
	for _, path := range hook.Present(c, env) {
		if !slices.Contains(known, path) {
			out = append(out, path)
		}
	}
	return out
}

// leftRows name each hook file an uninstall leaves, and why. One the record
// holds is edited since rta wrote it. One it does not hold is rta's for
// another data directory, which the uninstall run from there takes out —
// `rta hook status` says those hooks record elsewhere — or a file rta has no
// record of writing: the person's, or rta's from before its record was
// deleted, which it cannot tell apart and so leaves to them. Unnamed, either
// read as "not installed" while the hooks went on running.
//
// A hooks file of the person's is never edited, by an uninstall from here or
// from another data directory: what is left of rta's in it is theirs to take
// out, and the row says which entries those are.
func leftRows(env hook.Env, c hook.CLI, dataDir string, kept, left []string) []view.Pair {
	rows := make([]view.Pair, 0, len(kept)+len(left))
	if c.Install.Merge != "" {
		for _, path := range append(slices.Clone(kept), left...) {
			rows = append(rows, view.Pair{Key: "kept", Value: env.Shown(path) +
				" — your own hooks file, which rta never edits: take out the entries in it that run `rta hook " + c.Name + "`"})
		}
		return rows
	}
	for _, k := range kept {
		rows = append(rows, view.Pair{Key: "kept", Value: env.Shown(k) + " — edited since rta wrote it, so left for you to remove"})
	}
	note := " — not in rta's record of the files it wrote, so left for you to remove"
	if dir := elsewhere(env, c, dataDir); dir != "" {
		note = " — rta's, recording to " + env.Shown(dir) + ", which this rta does not read; RTA_DATA_DIR=" + dir +
			" rta hook uninstall " + c.Name + " takes it out"
	}
	for _, l := range left {
		rows = append(rows, view.Pair{Key: "kept", Value: env.Shown(l) + note})
	}
	return rows
}

func pendingCLIs(plans []hookPlan) []hook.CLI {
	out := make([]hook.CLI, len(plans))
	for i, h := range plans {
		out[i] = h.cli
	}
	return out
}

// applyHooks writes what each CLI needs and records it, and answers what
// happened, CLI by CLI. The record is saved whatever happened, so a file
// written before a later one failed is still known as rta's.
func applyHooks(cmd *cobra.Command, opts *globalOpts, env hook.Env, targets []hook.CLI, p hook.Params,
	rec hook.Record,
) error {
	if _, err := paths.EnsureData(); err != nil {
		return view.AsError(err, "core.hook.data")
	}
	var answer view.KeyValue
	var failed error
	reports := false
	for _, c := range targets {
		// What each file was before the install, for what is said of the
		// ones it keeps: an edit of rta's file, or a hooks file of the
		// person's, which it never writes either way.
		files, states, err := hook.Check(c, env, p, rec)
		if err != nil {
			failed = view.Errorf("core.hook.params", "%v", err)
			break
		}
		was := map[string]hook.FileState{}
		for i, f := range files {
			was[filepath.Join(c.HomeIn(env), f.Path)] = states[i]
		}
		written, kept, err := hook.Apply(c, env, p, &rec)
		if err != nil {
			failed = view.Errorf("core.hook.write", "writing %s's hooks: %v", c.Label, err)
			break
		}
		keptAs := func(s hook.FileState) bool {
			return slices.ContainsFunc(kept, func(k string) bool { return was[k] == s })
		}
		// A file kept is the CLI's hooks as `rta hook status` will name them,
		// whatever else was written beside it, and the kept row says why.
		state := "already installed"
		switch {
		case len(kept) > 0 && elsewhere(env, c, p.DataDir) != "":
			state = "records elsewhere"
		case keptAs(hook.StateChanged):
			state = "edited"
		case keptAs(hook.StatePartial):
			state = "outdated"
		case keptAs(hook.StateTheirs):
			state = "not installed"
		case len(written) > 0:
			state = "installed: " + c.Install.Takes
		}
		if c.Install.Needs != "" {
			state += "; needs " + c.Install.Needs
		}
		answer.Pairs = append(answer.Pairs, view.Pair{Key: c.Label, Value: state})
		for _, k := range kept {
			if s := was[k]; s.Yours() {
				answer.Pairs = append(answer.Pairs, view.Pair{Key: "add to", Value: env.Shown(k) + yoursNote(env, c, p.DataDir, s)})
				continue
			}
			answer.Pairs = append(answer.Pairs, view.Pair{Key: "kept", Value: env.Shown(k) + keptNote(env, c, p.DataDir)})
		}
		// Here as well as in the plan: an install run with --yes shows no plan.
		if s, ok := c.StatusLineIn(env, p); ok && s.State != hook.LineRTA {
			answer.Pairs = append(answer.Pairs, view.Pair{Key: "status line",
				Value: statusLineState(env, c, s) + ", which rta does not write — " + showLine([]string{c.Name})})
		}
		reports = reports || len(kept) == 0
	}
	if err := rec.Save(p.DataDir); err != nil && failed == nil {
		failed = view.Errorf("core.hook.record", "saving the record of the files rta wrote: %v", err)
	}
	if failed != nil {
		if len(answer.Pairs) > 0 {
			_ = renderView(cmd, opts, answer)
		}
		return failed
	}
	// The sessions to read are the ones rta's hooks report: when every CLI's
	// were kept as they were, none will, and each kept row says what to do
	// instead. Status is named beside them because an install can succeed
	// and a CLI still not run its hooks, and status is where that shows.
	if reports {
		answer.Pairs = append(answer.Pairs, view.Pair{Key: "next",
			Value: "use the CLIs as you do; `rta agent session list` shows the sessions they report, " +
				"and `rta hook status` says whether each one does"})
	}
	return renderView(cmd, opts, answer)
}

func newHookUninstallCommand(opts *globalOpts) *cobra.Command {
	return &cobra.Command{
		Use:   "uninstall [cli...]",
		Short: "Take rta's hooks out of the AI CLIs, or the ones named",
		Long: "Removes the files `rta hook install` wrote, each only while it is byte for byte " +
			"what rta wrote, and the directories it made once they are empty. A file somebody " +
			"edited since is left, and named, and so are hooks rta wrote for another data " +
			"directory, with the uninstall that takes them out, and a hook file rta has no " +
			"record of writing. A hooks file of yours that holds rta's entries is never edited: " +
			"it is named, with the entries to take out. Nothing else in the CLI's directory is " +
			"touched, so nothing is asked.\n\n" +
			"The record of what the CLIs reported stays: it goes as hooks.keep and hooks.max_mb " +
			"say, or with the data directory.",
		ValidArgs: hookCompletions(),
		RunE: func(cmd *cobra.Command, args []string) error {
			env := hook.HostEnv()
			targets, _, verr := hookTargets(env, args, false)
			if verr != nil {
				return verr
			}
			dir, err := filepath.Abs(paths.Data())
			if err != nil {
				return view.Errorf("core.hook.data", "the data directory %s: %v", paths.Data(), err)
			}
			rec, verr := loadHookRecord(dir)
			if verr != nil {
				return verr
			}
			if opts.dryRun {
				return renderView(cmd, opts, uninstallPlan(env, targets, rec, dir))
			}
			var answer view.KeyValue
			changed := false
			for _, c := range targets {
				removed, kept, err := hook.Remove(c, env, &rec)
				if err != nil {
					return view.Errorf("core.hook.remove", "removing %s's hooks: %v", c.Label, err)
				}
				changed = changed || len(removed) > 0
				left := unrecorded(env, c, kept)
				state := "not installed"
				switch {
				case len(removed) > 0:
					state = "removed " + format.CountOf(len(removed), "file")
				case len(kept) == 0 && len(left) > 0 && elsewhere(env, c, dir) != "":
					state = "records elsewhere"
				case len(kept) > 0 || len(left) > 0:
					state = "left as it is"
				}
				answer.Pairs = append(answer.Pairs, view.Pair{Key: c.Label, Value: state})
				answer.Pairs = append(answer.Pairs, leftRows(env, c, dir, kept, left)...)
			}
			if changed {
				if err := rec.Save(dir); err != nil {
					return view.Errorf("core.hook.record", "saving the record of the files rta wrote: %v", err)
				}
			}
			return renderView(cmd, opts, answer)
		},
	}
}

// uninstallPlan is what an uninstall would take out of each CLI, file by file,
// and what it would leave, read and nothing else.
func uninstallPlan(env hook.Env, targets []hook.CLI, rec hook.Record, dataDir string) view.KeyValue {
	var plan view.KeyValue
	for _, c := range targets {
		remove, kept, err := hook.Removable(c, env, rec)
		if err != nil {
			plan.Pairs = append(plan.Pairs, view.Pair{Key: c.Label, Value: view.CouldNotRead(err.Error())})
			continue
		}
		left := unrecorded(env, c, append(slices.Clone(remove), kept...))
		state := "nothing to remove"
		switch {
		case len(remove) > 0:
			state = "would remove " + format.CountOf(len(remove), "file")
		case len(kept) == 0 && len(left) > 0 && elsewhere(env, c, dataDir) != "":
			state = "records elsewhere"
		}
		plan.Pairs = append(plan.Pairs, view.Pair{Key: c.Label, Value: state})
		for _, f := range remove {
			plan.Pairs = append(plan.Pairs, view.Pair{Key: "removes", Value: env.Shown(f)})
		}
		plan.Pairs = append(plan.Pairs, leftRows(env, c, dataDir, kept, left)...)
	}
	return plan
}

// hookCondition is one CLI's hooks as status and the doctor read them, when
// the CLI was last heard, and when it was last used.
type hookCondition struct {
	hook.Condition
	heard activity.Heard
	used  time.Time
}

// hookConditions reads every CLI rta puts hooks into, when each was last heard
// within what the record keeps, and when each CLI on this machine was last
// used, hooks or none.
func hookConditions(env hook.Env, p hook.Params, rec hook.Record, keep time.Duration, now time.Time) ([]hookCondition, error) {
	conds, err := hook.Conditions(env, p, rec)
	if err != nil {
		return nil, err
	}
	heard, err := activity.LastHeard(p.DataDir, cliNames(installableCLIs()), now.Add(-keep), now)
	out := make([]hookCondition, len(conds))
	for i, c := range conds {
		out[i] = hookCondition{Condition: c, heard: heard[c.CLI.Name]}
		if c.Health() != hook.NotHere {
			out[i].used = c.CLI.LastUsed(env)
		}
	}
	return out, err
}

// hookRetention is what the config file keeps of the record, or the defaults
// when it does not read.
func hookRetention(load func() (config.Config, error)) activity.Retention {
	cfg, err := load()
	if err != nil {
		return activity.DefaultRetention()
	}
	return hook.Retention(cfg)
}

// statusOf is one CLI's row of `rta hook status`: the hook's state, the
// command that fixes it, and, when a command is not the whole story, the
// sentence that is.
func (h hookCondition) statusOf(env hook.Env, dataDir string) (state view.Cell, next string, warning *view.Error) {
	name := h.CLI.Name
	yours := h.Yours(env)
	switch h.Health() {
	case hook.NotHere:
		return view.Status("not on this machine", view.GradeInfo), "", nil
	case hook.NotInstalled:
		return view.Status("not installed", view.GradeInfo), "rta hook install " + name, nil
	case hook.Elsewhere:
		if yours != "" {
			// An uninstall from that directory never edits the person's file:
			// the install from here says what to put in place of the entries.
			return view.Status("records elsewhere", view.GradeWarn), "rta hook install " + name,
				&view.Error{Code: "core.hook.elsewhere", Advisory: true,
					Message: fmt.Sprintf("%s's entries in %s record to %s, which this rta does not read (it reads %s)",
						h.CLI.Label, yours, env.Shown(h.RecordsTo), env.Shown(dataDir)),
					Hint: "`rta hook install " + name + "` says what to put in their place"}
		}
		return view.Status("records elsewhere", view.GradeWarn), "RTA_DATA_DIR=" + h.RecordsTo + " rta hook uninstall " + name,
			&view.Error{Code: "core.hook.elsewhere", Advisory: true,
				Message: fmt.Sprintf("%s's hooks record to %s, which this rta does not read (it reads %s)",
					h.CLI.Label, env.Shown(h.RecordsTo), env.Shown(dataDir)),
				Hint: "`RTA_DATA_DIR=" + h.RecordsTo + " rta hook uninstall " + name + "`, then `rta hook install " + name +
					"`, moves them here"}
	case hook.Edited:
		return view.Status("edited", view.GradeWarn), "delete it, then rta hook install " + name,
			&view.Error{Code: "core.hook.edited", Advisory: true,
				Message: fmt.Sprintf("%s was edited since rta wrote it, so rta leaves it as it is", format.And(h.Edited(env))),
				Hint:    "delete it, then `rta hook install " + name + "` writes rta's again"}
	case hook.Outdated:
		return view.Status("outdated", view.GradeWarn), "rta hook install " + name, nil
	}
	if h.Unheard(h.used, h.heard.Last) {
		u := h.CLI.Install.Unheard
		return view.Status("not reporting", view.GradeWarn), u.Next, &view.Error{Code: "core.hook.unheard", Advisory: true,
			Message: h.UnheardLine(h.used, h.heard.Last), Hint: u.Hint}
	}
	if h.RulesUnread {
		return view.Status("rules not read", view.GradeWarn), "rta config check", nil
	}
	if yours != "" {
		return view.Status("installed (in your hooks file)", view.GradeOK), "", nil
	}
	return view.Status("installed ("+h.CLI.Install.Kind+")", view.GradeOK), "", nil
}

// statusTable is status's rows. A terminal too narrow for them gives up the
// count first, then when the CLI was used, then when it was heard: the state
// says what the times add up to, and the next step is the reason to look. That is
// wrapped and never cut (view.Column.Whole), since it is copied and run, and with
// its middle left out it is a command for another data directory.
func statusTable(env hook.Env, conds []hookCondition, p hook.Params) view.Table {
	t := view.Table{Columns: []view.Column{
		{Name: "CLI"},
		{Name: "Hook", Kind: view.KindStatus},
		{Name: "Last Used", Kind: view.KindTimestamp, Priority: 2},
		{Name: "Last Heard", Kind: view.KindTimestamp, Priority: 1},
		{Name: "Today", Kind: view.KindNumber, Priority: 3},
		{Name: "Status Line", Kind: view.KindStatus, Priority: 2},
		{Name: "Next", Whole: true},
	}}
	for _, h := range conds {
		state, next, warning := h.statusOf(env, p.DataDir)
		if warning != nil {
			t.Warnings = append(t.Warnings, *warning)
		}
		health := h.Health()
		present := health != hook.NotHere && health != hook.NotInstalled
		last := view.Plain("—")
		switch {
		case !h.heard.Last.IsZero():
			last = view.Ago(h.heard.Last)
		case present:
			last = view.Plain("not yet")
		}
		today := view.Plain("—")
		if present || !h.heard.Last.IsZero() {
			today = view.Count(h.heard.Today)
		}
		used := view.Plain("—")
		if !h.used.IsZero() {
			used = view.Ago(h.used)
		}
		if next == "" {
			next = "—"
		}
		line := statusLineCell(env, h.CLI, health != hook.NotHere, p)
		t.Add(view.Plain(h.CLI.Label), state, used, last, today, line, view.Plain(next))
	}
	// Once for them all, and without what is wrong in the file or a hint: the
	// warning the command goes on under says both (configFault).
	if unruled := unreadRulesOf(conds); len(unruled) > 0 {
		t.Warnings = append(t.Warnings, view.Error{Code: "core.hook.rules_unread", Advisory: true,
			Message: rulesUnreadIn(unruled)})
	}
	t.Total = len(t.Rows)
	return t
}

// unreadRulesOf is the CLIs whose hooks carry rules that could not be read.
func unreadRulesOf(conds []hookCondition) []string {
	var out []string
	for _, h := range conds {
		if h.RulesUnread {
			out = append(out, h.CLI.Label)
		}
	}
	return out
}

// rulesUnreadIn is what a configuration that does not read means for the rules in
// clis, as status and the doctor say it. The hooks before a call say it as well
// where the CLI shows it, which Copilot CLI and Antigravity do not.
func rulesUnreadIn(clis []string) string {
	return "the configuration does not read, so a session that starts now in " + format.Or(clis) +
		" has none of rta's rules on; one that read them before goes on with those"
}

func newHookStatusCommand(opts *globalOpts) *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Say which AI CLIs report to rta, when each was last used and heard, and what to do about one that does not",
		Long: "One row per AI CLI rta puts hooks into: whether its hooks are installed, when the " +
			"CLI was last used, read from the sessions it keeps, when it last reported and how many " +
			"events it reported today, and what fixes a hook that is missing, outdated, edited, " +
			"recording into another data directory, or not reporting a CLI that ran since it was " +
			"installed — which is the CLI's to fix, not rta's: a hook it was never told to trust, or " +
			"a release too old to read it. A hook whose rules are not read carries rules, and the " +
			"configuration that says which are on does not read.",
		Args:        cobra.NoArgs,
		Annotations: readOnly(),
		RunE: func(cmd *cobra.Command, args []string) error {
			env := hook.HostEnv()
			// Titles either way: Inspect reads the files as installed with them or
			// without.
			p, verr := hookParams(true)
			if verr != nil {
				return verr
			}
			rec, verr := loadHookRecord(p.DataDir)
			if verr != nil {
				return verr
			}
			keep := hookRetention(opts.loadedConfig).Keep
			conds, err := hookConditions(env, p, rec, keep, time.Now())
			if err != nil {
				return view.AsError(err, "core.hook.status")
			}
			return renderView(cmd, opts, statusTable(env, conds, p))
		},
	}
}
