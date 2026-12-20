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
		Short: "Hear what your AI CLIs do: put rta's hooks into them, and see they report",
		Long: "rta keeps a record, on this machine, of what the AI CLIs you already use " +
			"report through their hooks: each session, prompt and tool call, and how it ended, " +
			"secrets masked. `rta hook install` puts rta's hooks into the CLIs found here, " +
			"writing only files of its own; `rta hook status` says which report and when each " +
			"was last heard; `rta hook uninstall` takes them out again.\n\n" +
			"A hook runs inside the CLI and is the CLI's to run: it never blocks, changes or " +
			"delays a call, and what it records is what the CLI said.",
		RunE: groupRunE,
	}
	cmd.AddCommand(newHookInstallCommand(opts), newHookUninstallCommand(opts), newHookStatusCommand(opts))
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
	binary, err := registeredBinary()
	if err != nil {
		return hook.Params{}, view.Errorf("core.hook.binary", "rta cannot say where its own binary is: %v", err).
			WithHint("run rta by its full path")
	}
	dir, err := filepath.Abs(paths.Data())
	if err != nil {
		return hook.Params{}, view.Errorf("core.hook.data", "the data directory %s: %v", paths.Data(), err)
	}
	return hook.Params{Binary: binary, DataDir: dir, PromptTitles: titles}, nil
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
// records, what it never does, and how to undo it.
func planView(env hook.Env, plans []hookPlan, installed, notHere []hook.CLI, p hook.Params) view.Sections {
	var page view.Sections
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
		if !h.pending() {
			// Every file is there and edited: the install writes nothing, so
			// there is no record, no promise and no undo to speak of.
			page.Items = append(page.Items, view.Section{ID: h.cli.Name, Title: h.cli.Label, View: kv})
			continue
		}
		if needs := h.cli.Install.Needs; needs != "" {
			kv.Pairs = append(kv.Pairs, view.Pair{Key: "needs", Value: needs + "; an older one reads none of it"})
		}
		kv.Pairs = append(kv.Pairs,
			view.Pair{Key: "records", Value: recordsLine(env, p)},
			view.Pair{Key: "never", Value: h.cli.Install.Never},
			view.Pair{Key: "undo", Value: "rta hook uninstall " + h.cli.Name})
		page.Items = append(page.Items, view.Section{ID: h.cli.Name, Title: h.cli.Label, View: kv})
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

// filesView is --show: every file an install writes, whole, by where it goes —
// a pair each, so that a script lifts one file out of -o json by its path, as
// it lifts `rta mcp install --show`'s block.
func filesView(env hook.Env, targets []hook.CLI, p hook.Params) (view.KeyValue, *view.Error) {
	var files view.KeyValue
	for _, c := range targets {
		rendered, _, err := hook.Check(c, env, p, hook.Record{})
		if err != nil {
			return files, view.Errorf("core.hook.params", "%v", err)
		}
		for _, f := range rendered {
			files.Pairs = append(files.Pairs, view.Pair{Key: filepath.Join(c.HomeIn(env), f.Path), Value: string(f.Content)})
		}
	}
	return files, nil
}

// renderFiles draws --show. At a terminal each file is its path and then its
// lines as they are, unwrapped, which is how a file is read before it is
// trusted; anywhere else it is the key/value answer, for a program.
func renderFiles(cmd *cobra.Command, opts *globalOpts, env hook.Env, files view.KeyValue) error {
	f, err := opts.format()
	if err != nil {
		return err
	}
	if f != cli.Pretty {
		return renderView(cmd, opts, files)
	}
	out := cmd.OutOrStdout()
	o := renderOptions(cmd, f, opts.noColor)
	for i, p := range files.Pairs {
		if i > 0 {
			if _, err := fmt.Fprintln(out); err != nil {
				return err
			}
		}
		if err := cli.Render(out, view.KeyValue{Pairs: []view.Pair{{Key: "file", Value: env.Shown(p.Key)}}}, o); err != nil {
			return err
		}
		block := o
		block.Width = 0
		if err := cli.Render(out, view.Text{Body: p.Value}, block); err != nil {
			return err
		}
	}
	return nil
}

func newHookInstallCommand(opts *globalOpts) *cobra.Command {
	var show, noTitles bool
	names := cliNames(installableCLIs())
	cmd := &cobra.Command{
		Use:   "install [cli...]",
		Short: "Put rta's hooks into the AI CLIs found here, or the ones named (" + strings.Join(names, ", ") + ")",
		Long: "Puts rta's hooks into each AI CLI found on this machine, or into the ones named, " +
			"so that each reports its sessions, prompts and tool calls into rta's record.\n\n" +
			"Only files of rta's own are written: a Claude Code plugin under ~/.claude/skills/rta-hooks, " +
			"a hooks file in ~/.copilot/hooks. Neither CLI's settings file is touched, and a file " +
			"somebody edited since rta wrote it is left as it is. Each hook names this rta's path " +
			"and its data directory, so a CLI started from another environment still records here.\n\n" +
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
			if show {
				files, verr := filesView(env, targets, p)
				if verr != nil {
					return verr
				}
				return renderFiles(cmd, opts, env, files)
			}
			rec, verr := loadHookRecord(p.DataDir)
			if verr != nil {
				return verr
			}
			// plans are the CLIs the plan has something to say about: pending
			// the ones with files to write, and beside them the ones whose files
			// are all there but edited, which an install keeps. installed are
			// the ones holding exactly what this rta would write.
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
				case slices.Contains(states, hook.StateChanged):
					plans = append(plans, h)
				default:
					installed = append(installed, c)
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
				_ = cli.Render(w, planView(env, plans, installed, notHere, p), renderOptions(cmd, cli.Pretty, opts.noColor))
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
func leftRows(env hook.Env, c hook.CLI, dataDir string, kept, left []string) []view.Pair {
	rows := make([]view.Pair, 0, len(kept)+len(left))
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
	for _, c := range targets {
		written, kept, err := hook.Apply(c, env, p, &rec)
		if err != nil {
			failed = view.Errorf("core.hook.write", "writing %s's hooks: %v", c.Label, err)
			break
		}
		// A file kept is the CLI's hooks as `rta hook status` will name them,
		// whatever else was written beside it, and the kept row says why.
		state := "already installed"
		switch {
		case len(kept) > 0 && elsewhere(env, c, p.DataDir) != "":
			state = "records elsewhere"
		case len(kept) > 0:
			state = "edited"
		case len(written) > 0:
			state = "installed: " + c.Install.Takes
		}
		if c.Install.Needs != "" {
			state += "; needs " + c.Install.Needs
		}
		answer.Pairs = append(answer.Pairs, view.Pair{Key: c.Label, Value: state})
		for _, k := range kept {
			answer.Pairs = append(answer.Pairs, view.Pair{Key: "kept", Value: env.Shown(k) + keptNote(env, c, p.DataDir)})
		}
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
			"record of writing. Nothing else in the CLI's directory is touched, so " +
			"nothing is asked.\n\n" +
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

// hookCondition is one CLI's hooks as status and the doctor read them.
type hookCondition struct {
	hookPlan
	found bool
	// recordsTo is the data directory the hooks on disk record to, "" for none.
	recordsTo string
	heard     activity.Heard
}

func (h hookCondition) installed() bool { return every(h.states, hook.StateInstalled) }
func (h hookCondition) absent() bool    { return every(h.states, hook.StateAbsent) }

// elsewhere says the hooks on disk are rta's, written for a data directory
// this rta does not read: installed from a shell with another RTA_DATA_DIR.
func (h hookCondition) elsewhere(dataDir string) bool {
	return !h.installed() && h.recordsTo != "" && h.recordsTo != dataDir
}

// hookConditions reads every CLI rta puts hooks into, and when each was last
// heard within what the record keeps.
func hookConditions(env hook.Env, p hook.Params, rec hook.Record, keep time.Duration, now time.Time) ([]hookCondition, error) {
	var out []hookCondition
	for _, c := range installableCLIs() {
		files, states, err := hook.Inspect(c, env, p, rec)
		if err != nil {
			return nil, err
		}
		out = append(out, hookCondition{
			hookPlan:  hookPlan{cli: c, home: c.HomeIn(env), files: files, states: states},
			found:     c.Found(env),
			recordsTo: hook.RecordsTo(c, env),
		})
	}
	heard, err := activity.LastHeard(p.DataDir, cliNames(installableCLIs()), now.Add(-keep), now)
	for i := range out {
		out[i].heard = heard[out[i].cli.Name]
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
func (h hookCondition) statusOf(env hook.Env, dataDir string) (state, next string, warning *view.Error) {
	name := h.cli.Name
	switch {
	case !h.found && h.absent():
		return "not on this machine", "", nil
	case h.absent():
		return "not installed", "rta hook install " + name, nil
	case h.elsewhere(dataDir):
		return "records elsewhere", "RTA_DATA_DIR=" + h.recordsTo + " rta hook uninstall " + name,
			&view.Error{Code: "core.hook.elsewhere", Advisory: true,
				Message: fmt.Sprintf("%s's hooks record to %s, which this rta does not read (it reads %s)",
					h.cli.Label, env.Shown(h.recordsTo), env.Shown(dataDir)),
				Hint: "`RTA_DATA_DIR=" + h.recordsTo + " rta hook uninstall " + name + "`, then `rta hook install " + name +
					"`, moves them here"}
	}
	if edited := h.pathsIn(env, hook.StateChanged); len(edited) > 0 {
		return "edited", "delete it, then rta hook install " + name,
			&view.Error{Code: "core.hook.edited", Advisory: true,
				Message: fmt.Sprintf("%s was edited since rta wrote it, so rta leaves it as it is", format.And(edited)),
				Hint:    "delete it, then `rta hook install " + name + "` writes rta's again"}
	}
	if !h.installed() {
		return "outdated", "rta hook install " + name, nil
	}
	return "installed (" + h.cli.Install.Kind + ")", "", nil
}

func statusTable(env hook.Env, conds []hookCondition, dataDir string) view.Table {
	t := view.Table{Columns: []view.Column{
		{Name: "CLI"},
		{Name: "Hook", Kind: view.KindStatus},
		{Name: "Last Heard", Kind: view.KindTimestamp},
		{Name: "Today", Kind: view.KindNumber},
		{Name: "Next"},
	}}
	for _, h := range conds {
		state, next, warning := h.statusOf(env, dataDir)
		if warning != nil {
			t.Warnings = append(t.Warnings, *warning)
		}
		present := !h.absent()
		last := view.Plain("—")
		switch {
		case !h.heard.Last.IsZero():
			last = view.Time(format.Ago(h.heard.Last), h.heard.Last)
		case present:
			last = view.Plain("not yet")
		}
		today := view.Plain("—")
		if present || !h.heard.Last.IsZero() {
			today = view.Count(h.heard.Today)
		}
		if next == "" {
			next = "—"
		}
		t.Add(view.Plain(h.cli.Label), view.Plain(state), last, today, view.Plain(next))
	}
	t.Total = len(t.Rows)
	return t
}

func newHookStatusCommand(opts *globalOpts) *cobra.Command {
	return &cobra.Command{
		Use:   "status",
		Short: "Say which AI CLIs report to rta, when each was last heard, and what to do about one that does not",
		Long: "One row per AI CLI rta puts hooks into: whether its hooks are installed, when it " +
			"last reported and how many events it reported today, and the command that fixes a " +
			"hook that is missing, outdated, edited or recording into another data directory.",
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
			return renderView(cmd, opts, statusTable(env, conds, p.DataDir))
		},
	}
}
