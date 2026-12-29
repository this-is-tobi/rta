package app

import (
	"errors"
	"io/fs"
	"os"
	"strings"

	"github.com/this-is-tobi/rta/internal/hook"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The status line is the one place Claude Code and Antigravity hand a command
// their plan's figures, and a CLI runs one command there, named in its own
// settings file. That file is the person's and the CLI's, which rewrites it,
// so rta never writes it, as it never writes a hooks file of the person's: the
// install plan prints the setting to paste, and status and doctor read the
// file to say whether it is there.

// statusLineSection is what the plan says of the status lines of clis: for each
// whose line is not this rta's, the setting that makes it so.
//
// A fenced block in a text and not a pair: a pair's value is wrapped to the
// screen, and a JSON string split across two lines is a setting no CLI reads
// (renderClientBlock records the same lesson). A fenced block is drawn
// verbatim, and a line wider than the screen is the terminal's to fold on the
// screen and keep whole in a copy.
func statusLineSection(env hook.Env, clis []hook.CLI, p hook.Params) (view.Section, bool) {
	var paras []string
	for _, c := range clis {
		s, ok := c.StatusLineIn(env, p)
		if !ok || s.State == hook.LineRTA {
			continue
		}
		setting := s.Want
		if s.State == hook.LineTheirs || s.State == hook.LineOutdated {
			setting = s.Command
		}
		paras = append(paras, statusLineSays(env, c, s)+"\n\n```json\n"+setting+"\n```")
	}
	if len(paras) == 0 {
		return view.Section{}, false
	}
	closing := "rta does not write that file: it is yours and the CLI's, which rewrites it."
	if len(paras) > 1 {
		closing = "rta does not write these files: each is yours and its CLI's, which rewrites it."
	}
	return view.Section{ID: "status-line", Title: "Status line",
		View: view.Text{Markdown: true, Body: strings.Join(paras, "\n\n") + "\n\n" + closing}}, true
}

// statusLineSays is what the plan says before the setting for c.
func statusLineSays(env hook.Env, c hook.CLI, s hook.StatusLineSetting) string {
	file := env.Shown(s.Path)
	const see = " to see how much of your plan is used and when it resets"
	switch s.State {
	case hook.LineTheirs:
		return c.Label + " runs a status line of your own. Make its command in " + file + " this" + see +
			", after your own line, which still runs first:"
	case hook.LineOutdated:
		return c.Label + "'s status line in " + file + " is an older rta's, for another path or data directory. Make its command this:"
	case hook.LineUnreadable:
		return file + " does not read as JSON, so whether " + c.Label + " has a status line is unknown. If it has none, add this " +
			"inside the file's outermost { }" + see + ":"
	}
	if _, err := os.Stat(s.Path); errors.Is(err, fs.ErrNotExist) {
		return c.Label + " shows nothing of your plan, and there is no " + file + " yet. Make it this, between { and }," +
			see + ":"
	}
	return c.Label + " shows nothing of your plan: " + file + " sets no status line. Add this inside the file's outermost { }" + see + ":"
}

// statusLineState is c's status line as one phrase, its file named: what the
// answer to an install and the doctor say, each beside the command that shows
// the setting.
func statusLineState(env hook.Env, c hook.CLI, s hook.StatusLineSetting) string {
	file := env.Shown(s.Path)
	switch s.State {
	case hook.LineTheirs:
		return c.Label + "'s is your own, in " + file
	case hook.LineOutdated:
		return c.Label + "'s is an older rta's, in " + file
	case hook.LineUnreadable:
		return file + " does not read, so " + c.Label + "'s is unknown"
	}
	return c.Label + "'s is not set in " + file
}

// showLine is the command that prints the status line setting of the CLIs
// named: the install plan, which writes nothing.
func showLine(names []string) string {
	return "`rta hook install " + strings.Join(names, " ") + " --dry-run` shows the line that puts your plan's use there"
}

// statusLineCell is c's cell in the Status Line column: empty for a CLI with no
// status line rta can be, or one not on this machine. One that is not rta's is a choice
// and nothing to fix, as the doctor says of it (doctorStatusLine).
func statusLineCell(env hook.Env, c hook.CLI, here bool, p hook.Params) view.Cell {
	s, ok := c.StatusLineIn(env, p)
	if !ok || !here {
		return view.Plain("")
	}
	grade := view.GradeInfo
	switch s.State {
	case hook.LineRTA:
		grade = view.GradeOK
	case hook.LineOutdated, hook.LineUnreadable:
		grade = view.GradeWarn
	}
	return view.Status(string(s.State), grade)
}

// doctorStatusLine is the report's row about the status lines of the CLIs found
// here that have one: none when there is no such CLI, info naming the command
// when one shows nothing of the plan, ok when each shows rta's.
//
// Info and not warn: a status line is a choice, and a person who never wants
// to see their plan there has nothing to fix.
func doctorStatusLine(add func(check, status, detail string)) {
	env := hook.HostEnv()
	p, verr := hookParams(true)
	if verr != nil {
		return
	}
	var set, notSet, names []string
	for _, c := range installableCLIs() {
		if c.StatusLine == "" || !c.Found(env) {
			continue
		}
		s, _ := c.StatusLineIn(env, p)
		if s.State == hook.LineRTA {
			set = append(set, c.Label)
			continue
		}
		notSet = append(notSet, statusLineState(env, c, s))
		names = append(names, c.Name)
	}
	switch {
	case len(notSet) > 0:
		add("status line", "info", strings.Join(notSet, "; ")+" — "+showLine(names))
	case len(set) > 0:
		add("status line", "ok", format.And(set)+" "+format.Plural(len(set), "shows", "show")+" your plan's use and resets")
	}
}
