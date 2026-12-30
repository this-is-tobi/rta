package app

import (
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/pluginconf"
	"github.com/this-is-tobi/rta/internal/profile"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/internal/render/tui"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// oneLine is a sentence with its line breaks written out, for a cell that must
// stay one line whatever names the sentence quotes.
func oneLine(s string) string {
	return strings.NewReplacer("\r", `\r`, "\n", `\n`).Replace(s)
}

// configProblem is one thing in the config file that does not do what it
// says: a key rta ignores, a value no call would accept, a section that
// reaches no plugin.
type configProblem struct {
	// File is the file the problem is in, when the configuration is read from
	// more than one.
	File string
	// Line is where the key is written, or 0 for a problem found by a reader
	// that does not keep one (the palette, a plugin's declaration).
	Line int
	Key  string
	Text string
	// Fatal marks the two that stop every command rather than one setting: a
	// file that does not parse, and an output format nothing renders.
	Fatal bool
	// Together marks a fault of the files taken together — a unit two of them
	// state — which every one of them is part of and none of them alone has.
	Together bool
	// Refused marks what is met without being looked for, since the calls it is for are
	// refused over it in the same words: a section its plugin cannot use, an entry of
	// `profiles:` that does not resolve, whose row of the profiles pane says so too, and a
	// tile that draws its refusal. And what is for a plugin this machine does not have,
	// which is no line to put right. The rest rta passes over, and nothing but a check of
	// the file says so.
	Refused bool
	// Away is the plugin a tile or a line of a role is for that this machine does not have.
	// That is a note under the table and no problem, since the file may be right on another
	// machine. A misspelled name reads the same, though, and a check that passed it without
	// a word would be taken for one that had looked.
	Away string
}

var parseSpot = regexp.MustCompile(`^\[(\d+):\d+\] `)

// configProblems holds config text to everything rta reads it for.
//
// Over the text rather than over the file on disk, so `rta config edit` asks
// the same questions of what the editor returned before any of it is written,
// and `rta config check` and the editor cannot disagree about one file. The
// questions are the ones `rta doctor` asks of the config, in the same words:
// that is deliberate, so a problem reads the same wherever it is found, and
// this is what doctor is to be shown by the keys rta ignores.
func configProblems(reg *registry.Registry, path string, data []byte) []configProblem {
	cfg, err := config.Validate(path, data)
	if err != nil {
		verr := view.AsError(err, "config.invalid")
		msg, _, _ := strings.Cut(verr.Message, "\n")
		p := configProblem{Text: msg, Fatal: true, Together: verr.Code == "config.duplicate"}
		if at := strings.Index(msg, ": "); at >= 0 {
			if m := parseSpot.FindStringSubmatch(msg[at+2:]); m != nil {
				p.Line, _ = strconv.Atoi(m[1])
				p.Text = strings.TrimPrefix(msg[at+2:], m[0])
			}
		}
		// The key has a column of its own, and the sentence there starts after it.
		if wrong, found := config.WrongValue(data); found {
			p.Key, p.Text = wrong.Key, wrong.Reason
		}
		return []configProblem{p}
	}

	var out []configProblem
	for _, f := range config.CheckText(data) {
		text := f.Reason
		if f.Hint != "" {
			text += " (" + f.Hint + ")"
		}
		out = append(out, configProblem{Line: f.Line, Key: f.Key, Text: text})
	}
	lines := config.KeyLines(data)
	if _, err := cli.ParseFormat(cfg.Output); err != nil {
		out = append(out, configProblem{Key: "output", Line: lines["output"], Fatal: true,
			Text: fmt.Sprintf("%q is not an output format (it takes %s)", cfg.Output, formatNames())})
	}
	if _, verr := cfg.StrictConfinement(); verr != nil {
		out = append(out, configProblem{Key: "confine", Line: lines["confine"], Fatal: true,
			Text: fmt.Sprintf("%q is not a confinement rta knows (it takes %s), and on Linux no plugin starts under it",
				cfg.Confine, config.ConfineStrict)})
	}
	// The palette's own questions, asked of this file's text and without painting
	// anything: a check of one file must not leave its colours on the screen,
	// and the answer is the same one the screen would get. The operator's own
	// block first, then what each profile states, judged over it — a profile's
	// entry that is no colour, or that would make one status read as another,
	// is a line like any other here. Over the colours of this file alone: a
	// profile in a drop-in is judged against the block of the file it is in,
	// and `rta doctor` is the one that sees them all together.
	_, own := theme.Resolve(profile.ThemeLayers(cfg, "")...)
	var painted []theme.Problem
	for _, name := range cfg.ProfileNames() {
		painted = append(painted, profile.ThemeProblems(cfg, name)...)
	}
	for _, p := range append(own, painted...) {
		text := p.Reason
		if p.Hint != "" {
			text += " (" + p.Hint + ")"
		}
		key := p.Key()
		out = append(out, configProblem{Key: key, Line: lines[key], Text: text})
	}

	resolver, sections := pluginconf.Resolve(cfg, withTrust{reg})
	for i, p := range append(sections, resolver.Check(reg)...) {
		// A value that no call takes is refused by each that reads it, and a section
		// that does not apply by every one of its plugin.
		refused := !p.Replaced
		if i < len(sections) {
			refused = refusesCalls(reg, resolver, p.Section)
		}
		text := p.Reason
		if p.Hint != "" {
			text += " (" + p.Hint + ")"
		}
		key := "plugins." + p.Section
		if p.Key != "" {
			key += "." + p.Key
		}
		out = append(out, configProblem{Key: key, Line: lines[key], Text: text, Refused: refused})
	}
	logins, agreed := pluginconf.ResolveLogins(cfg, withTrust{reg})
	for _, p := range agreed {
		text := p.Reason
		if p.Hint != "" {
			text += " (" + p.Hint + ")"
		}
		// Refused is a call to a server of the line, which is made with the login it
		// agrees to or not at all.
		ns := config.PluginNamespace(p.Section)
		refused := slices.ContainsFunc(logins.Unapplied(ns), func(server string) bool {
			why, _ := logins.Withheld(ns, server)
			return why == p
		})
		out = append(out, configProblem{Key: p.Heading(), Line: lines[p.Heading()], Text: text, Refused: refused})
	}
	for _, p := range profileProblems(profile.Check(cfg, withTrust{reg}), lines) {
		p.Refused = true
		out = append(out, p)
	}
	// And what a profile does not do as written while it still resolves, which
	// `rta profile list`, `rta profile show` and `rta doctor` already say: a number
	// outside what its capabilities take, a colour that is not one. A line the file
	// states and rta does not apply is what this command exists to name, and a check
	// that passed a file while those three said otherwise would be the page and the
	// run disagreeing about one file. The entries of a palette are named above by
	// their key and line, and a screen in doubt below, so the notes about those are
	// left out of this loop. So is a line that some calls apply and others pass over
	// (profile.Problem.InPart): those three say how far it reaches, and there is
	// nothing in the file to put right.
	notes := withoutThemeNotes(cfg, withoutShadowedScreens(cfg, profile.Notes(cfg, withTrust{reg})))
	notes = slices.DeleteFunc(notes, func(n profile.Problem) bool { return n.InPart })
	out = append(out, profileProblems(notes, lines)...)
	// Read against every file, since a view is as likely to be in another one as
	// the profile that names it, and the collision of a profile's own screen with
	// a view of its name is between two files as often as it is within one. It is
	// said here with the line of the `dashboard:` key, which is why the note of
	// the same sentence is left out of the loop above.
	whole, werr := config.Together(path, data)
	if werr != nil {
		whole = cfg
	}
	for _, p := range append(danglingViews(cfg, whole), shadowedScreens(cfg, whole)...) {
		key := "profiles." + p.profile + ".dashboard"
		out = append(out, configProblem{Key: key, Line: lines[key], Text: p.text})
	}
	// A view's name is held to the grammar the writers hold it to, so a name that
	// reached the file by hand is said here and not only refused by the command
	// that would have made it. It is still drawn, as the file says, under its name
	// shown as a name.
	names := make([]string, 0, len(cfg.Dashboard.Views))
	for name := range cfg.Dashboard.Views {
		if !config.ValidViewName(name) {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		key := "dashboard.views." + name
		out = append(out, configProblem{Key: key, Line: lines[key],
			Text: fmt.Sprintf("%q is not a name a view can have (lower case, digits and hyphens, starting with a letter, at most 32 long), so --view and `rta dashboard add` refuse it", name)})
	}
	// A file found in the working directory arranges no screen: the profiles in
	// it are named above, and the dashboard it states is named here, once, so a
	// check does not pass a file whose every screen is ignored.
	if !config.TrustedPath() && statesAScreen(cfg) {
		out = append(out, configProblem{Key: "dashboard", Line: lines["dashboard"],
			Text: "the dashboard: block, its views and the screens in profile entries are read from a working-directory " +
				"config file, so they are not honoured and the automatic dashboard is drawn (set $RTA_CONFIG to name this file deliberately)"})
	}
	for _, p := range hooksProblems(cfg) {
		out = append(out, configProblem{Key: p.key, Line: lines[p.key], Text: p.text})
	}
	for _, p := range sectionProblems(reg, cfg, whole) {
		out = append(out, configProblem{Key: p.key, Line: lines[p.key], Text: p.text})
	}
	for _, p := range entryProblems(reg, cfg) {
		out = append(out, configProblem{Key: p.key, Line: lines[p.key], Text: p.text, Away: p.away, Refused: p.away != ""})
	}
	for _, p := range refusedTiles(reg, cfg, whole, path) {
		if !p.profiles {
			out = append(out, configProblem{Key: p.key, Line: lines[p.key], Text: p.text, Refused: p.drawn})
		}
	}
	for _, p := range roleProblems(reg, cfg, whole, path) {
		out = append(out, configProblem{Key: p.key, Line: lines[p.key], Text: p.text, Away: p.away, Refused: p.away != ""})
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].Line, out[j].Line
		return (a != 0 && b == 0) || (a != 0 && b != 0 && a < b)
	})
	return out
}

// profileProblems is found as rows, each under the entry it is about. What several entries
// have in common is one row still, for groupedProblems' reason: it is at the first of them
// and names them all.
func profileProblems(found []profile.Problem, lines map[string]int) []configProblem {
	groups := byWords(found)
	out := make([]configProblem, 0, len(groups))
	for _, g := range groups {
		first := g.profiles[0]
		p := configProblem{Key: "profiles." + first, Text: g.words()}
		if within := g.within[first]; len(within) > 0 && !g.whole[first] {
			p.Key += ".plugins." + within[0]
		}
		if _, one := g.onePlace(); !one {
			p.Text = g.places() + ": " + p.Text
		}
		p.Line = lines[p.Key]
		out = append(out, p)
	}
	return out
}

// refusesCalls is whether a section that does not apply is one that every call of its
// plugin refuses over, or is for a plugin that is not here to be called. The others do
// nothing and are met nowhere: a second section beside the one that applies, and every
// section of a file that is not honoured.
func refusesCalls(reg *registry.Registry, resolver *pluginconf.Resolver, section string) bool {
	ns, _, _ := strings.Cut(section, "@")
	if _, here := reg.Origin(ns); !here {
		return true
	}
	_, withheld := resolver.Withheld(ns)
	return withheld
}

// statesAScreen is whether a configuration arranges any dashboard: the block's
// own fields, a view, or a profile that selects or writes one.
func statesAScreen(cfg config.Config) bool {
	d := cfg.Dashboard
	if len(d.Tiles)+len(d.Add)+len(d.Hidden)+len(d.Order)+len(d.Views)+len(d.Sections) > 0 || d.Width != 0 || d.Height != 0 || d.Refresh != "" {
		return true
	}
	for _, p := range cfg.Profiles {
		if len(p.Dashboard.Names) > 0 || p.Dashboard.Inline != nil {
			return true
		}
	}
	return false
}

// problemsTable is the problems as rows, and under them each plugin that is not here once
// (configProblem.Away), at the first line that names it.
func problemsTable(reg *registry.Registry, problems []configProblem, empty string) view.Table {
	// Whole, as doctor's detail is: a problem is a sentence that ends on what to do
	// about it, or on the name the key was meant to be.
	t := view.Table{Columns: []view.Column{{Name: "Line", Kind: view.KindNumber}, {Name: "Key", Kind: view.KindName},
		{Name: "Problem", Whole: true}}}
	// A file column only when the configuration is more than one file: a
	// problem is no use without the file to open, and the one-file case reads
	// as it always did.
	named := false
	for _, p := range problems {
		named = named || p.File != ""
	}
	if named {
		t.Columns = append([]view.Column{{Name: "File"}}, t.Columns...)
	}
	said := map[string]bool{}
	for _, p := range problems {
		if p.Away != "" {
			if !said[p.Away] {
				note, at := unknownPlugin(reg, p.Away), fmt.Sprintf("line %d, %s", p.Line, oneLine(p.Key))
				if p.File != "" {
					at = configFileName(p.File) + " " + at
				}
				note.Message += ", so what names it is not checked (" + at + ")"
				t.Warnings = append(t.Warnings, *note)
			}
			said[p.Away] = true
			continue
		}
		line := view.Plain("")
		if p.Line > 0 {
			line = view.Count(p.Line)
		}
		// A problem is one line: its key and the names inside its sentence come
		// from the file, and a newline in one is a second row of this table. A
		// file that is not YAML has no key to name.
		row := []view.Cell{line, nameCell(p.Key), view.Plain(oneLine(p.Text))}
		if named {
			row = append([]view.Cell{view.Plain(configFileName(p.File))}, row...)
		}
		t.Add(row...)
	}
	t.Total = len(t.Rows)
	t.Empty = empty
	return t
}

// checkFiles is configProblems of every file of the configuration, and which files
// those are.
func checkFiles(reg *registry.Registry) (problems []configProblem, files []string, err error) {
	files, err = config.FilePaths()
	if err != nil {
		return nil, nil, err
	}
	for _, f := range files {
		data, err := config.ReadFile(f)
		if err != nil {
			return nil, files, err
		}
		for _, p := range configProblems(reg, f, data) {
			switch {
			case p.Together:
				// Every file in the clash reports it, and it is the
				// files', not any one's: once, with no file named.
				if slices.ContainsFunc(problems, func(q configProblem) bool { return q.Together && q.Text == p.Text }) {
					continue
				}
			case len(files) > 1:
				p.File = f
			}
			problems = append(problems, p)
		}
	}
	return problems, files, nil
}

// dashboardConfigProblems is what the dashboard says of the configuration on the line of
// what needs attention: how much of it does nothing, less what is refused where it is
// used (configProblem.Refused), which a tile says for itself.
func dashboardConfigProblems(reg *registry.Registry) tui.ConfigProblems {
	if _, err := config.LoadFile(); err != nil {
		return tui.ConfigProblems{Unreadable: true}
	}
	problems, _, err := checkFiles(reg)
	if err != nil {
		return tui.ConfigProblems{Unreadable: true}
	}
	idle := 0
	for _, p := range problems {
		if !p.Refused {
			idle++
		}
	}
	return tui.ConfigProblems{Idle: idle}
}

func configCheckCommand(reg *registry.Registry, render renderFn) *cobra.Command {
	return &cobra.Command{
		Use:         "check",
		Annotations: readOnly(outputExempt()),
		Short:       "Name what in the config file rta ignores or cannot use",
		Long: "Holds the file, and each file of its config.d beside it, to everything rta reads it for\n" +
			"and lists what does not apply: a key\n" +
			"rta has no use for, with the line it is on and the one it was probably meant to be,\n" +
			"a value no call would take, a colour that is not one, a section that reaches no plugin,\n" +
			"a profile line that no call reads, a tile that would draw an error, a role that\n" +
			"`rta grant issue` would refuse.\n" +
			"Exits 1 when it finds anything, so it can gate a dotfiles repository or a CI step.\n" +
			"A plugin that a tile or a role names and this machine does not have is a note under the\n" +
			"list and no failure, since the file may be right on another machine.\n" +
			"`rta doctor` says the same of the config among everything else about this machine.",
		Args:              cobra.NoArgs,
		ValidArgsFunction: cobra.NoFileCompletions,
		RunE: func(cmd *cobra.Command, _ []string) error {
			problems, files, err := checkFiles(reg)
			if err != nil {
				return render(cmd, nil, view.AsError(err, "core.config.read"))
			}
			where := config.Path()
			if len(files) > 1 {
				where = format.Count(len(files), "configuration file", "configuration files") + " (" + config.Path() +
					" and " + config.DropInDir() + ")"
			}
			if len(files) == 0 {
				return render(cmd, problemsTable(reg, nil, "No config file at "+config.Path()+
					", so there is nothing to check: every key is at its default."), nil)
			}
			table := problemsTable(reg, problems, "There is nothing to fix in "+where+".")
			if len(table.Rows) == 0 {
				return render(cmd, table, nil)
			}
			// The table names what the config did not load with, on its line.
			fault := faultOf(cmd)
			if fault != nil && slices.ContainsFunc(problems, func(p configProblem) bool {
				return p.Fatal && strings.Contains(fault.err.Message, p.Text)
			}) {
				fault.told()
			}
			if err := render(cmd, table, nil); err != nil {
				return err
			}
			return render(cmd, nil, view.Errorf("core.config.check", "%s in %s",
				format.Count(len(table.Rows), "problem", "problems"), where).
				WithHint("`rta config edit` opens the file and checks it again on save"))
		},
	}
}

// WarnConfigProblems says once, at startup on a terminal, that the config rta
// reads has something wrong with it: keys it ignores, or a file left where
// earlier builds kept it.
//
// The second is the notice the doctor row is not enough for. The directory moved
// and nothing reads the old one, so a person who never runs `rta doctor` has a
// config that silently stopped applying, and the one line is what makes that
// not silent. It says where to look rather than how to move, which is the
// row's to do.
//
// The decoder drops a key it has no field for without a word, so a typo in the
// file is a setting that quietly does nothing, and nothing in a command that
// succeeds would say so. One line, and only for a person: the same two
// conditions as the other startup notices, a terminal on the stream and prose
// asked for. Not for the commands that report the file in full, where it would
// say the same thing twice.
func WarnConfigProblems(w io.Writer, cmd *cobra.Command, machineReadable bool) {
	warnConfigProblems(w, cmd, machineReadable, func() []config.Finding {
		found, _ := config.Check()
		return found
	})
}

// warnConfigProblems is WarnConfigProblems with the keys asked of check, which
// the root passes as the Check of the reading the tree was built from: the
// files are not read again for a line at startup.
func warnConfigProblems(w io.Writer, cmd *cobra.Command, machineReadable bool, check func() []config.Finding) {
	if machineReadable || reportsConfigItself(cmd) {
		return
	}
	if left := findLegacyConfig(); left != nil {
		fmt.Fprintf(w, "rta: %s is left in %s, which rta no longer reads (it reads %s now) — `rta doctor` says how to move %s\n",
			strings.Join(left.held, ", "), left.old, left.own, format.Plural(len(left.held), "it", "them"))
	}
	found := check()
	if len(found) == 0 {
		return
	}
	where := config.Path()
	for _, f := range found {
		if f.File != config.Path() {
			where = "the configuration"
			break
		}
	}
	fmt.Fprintf(w, "rta: %s in %s — `rta config check` names %s\n",
		format.Count(len(found), "key rta does not read is", "keys rta does not read are"), where,
		format.Plural(len(found), "it", "them"))
}

// reportsConfigItself is the commands that already say what is in the file, or
// are how it is fixed.
func reportsConfigItself(cmd *cobra.Command) bool {
	for c := cmd; c != nil && c.HasParent(); c = c.Parent() {
		if c.Parent() == c.Root() {
			switch c.Name() {
			case "config", "doctor", "init", "completion", cobra.ShellCompRequestCmd, cobra.ShellCompNoDescRequestCmd:
				return true
			}
		}
	}
	return false
}

// configFileName is a file of the configuration as a column shows it: the
// config file by its name, a drop-in with the directory it is in, which is what
// tells two files called alike apart.
func configFileName(path string) string {
	if path == config.Path() {
		return filepath.Base(path)
	}
	return filepath.Join(filepath.Base(filepath.Dir(path)), filepath.Base(path))
}
