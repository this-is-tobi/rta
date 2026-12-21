package hook

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/this-is-tobi/rta/internal/atomicfile"
	"github.com/this-is-tobi/rta/internal/jsonc"
)

// LineState is what a CLI's settings say of its status line, in the words
// `rta hook status` shows.
type LineState string

const (
	LineRTA        LineState = "set"
	LineOutdated   LineState = "outdated"
	LineTheirs     LineState = "your own"
	LineUnset      LineState = "not set"
	LineUnreadable LineState = "unreadable"
)

// maxSettings is how much of a CLI's settings file is read for its status
// line.
const maxSettings = 1 << 20

// StatusLineSetting is a CLI's status line as its settings file has it, and
// the setting that makes the line rta's.
//
// **Read, never written.** The settings file is the person's and the CLI's:
// it holds their permissions, and the CLI rewrites it. So rta says what to
// put there (Want), and a person who wants the line pastes it — the same
// reason rta's hooks go into files of rta's own (Install).
type StatusLineSetting struct {
	// Path is the settings file.
	Path  string
	State LineState
	// Theirs is the command set there that is not rta's, which Want runs
	// first (--also), so that setting rta's loses nothing of theirs.
	Theirs string
	// Want is the member to put in the file's outermost object, whole:
	// `"statusLine": {"type": "command", "command": "…"}`.
	Want string
	// Command is the member of the statusLine object that makes it rta's,
	// `"command": "…"`: what to change in a status line already set, whose
	// other members (padding, stack_with_default) are the person's.
	Command string
}

// StatusLineIn is c's status line setting on env's machine, with what makes it
// rta's for p; false for a CLI with no status line rta can be.
//
// A command is rta's when it runs `hook <cli> statusline`; rta's for p when
// it is the command StatusLineCommand spells for p, followed or not by the
// --also the person set. Another rta's (another path, another data
// directory) is outdated, and its --also is carried into Want as it was
// written.
func (c CLI) StatusLineIn(env Env, p Params) (StatusLineSetting, bool) {
	home := c.HomeIn(env)
	if c.StatusLine == nil || home == "" {
		return StatusLineSetting{}, false
	}
	s := StatusLineSetting{Path: filepath.Join(home, c.StatusLine.Settings)}
	mine := c.StatusLineCommand(p, "")
	command := mine
	data, err := atomicfile.ReadCapped(s.Path, maxSettings)
	var doc struct {
		StatusLine *struct {
			Command string `json:"command"`
		} `json:"statusLine"`
	}
	switch {
	case errors.Is(err, fs.ErrNotExist):
		s.State = LineUnset
	case err != nil || json.Unmarshal(jsonc.Strip(data), &doc) != nil:
		s.State = LineUnreadable
	case doc.StatusLine == nil || strings.TrimSpace(doc.StatusLine.Command) == "":
		s.State = LineUnset
	default:
		set := doc.StatusLine.Command
		_, also, carries := strings.Cut(set, " --also ")
		switch {
		case set == mine || strings.HasPrefix(set, mine+" --also "):
			s.State, command = LineRTA, set
		case strings.Contains(set, " hook "+c.Name+" "+statusLineEvent):
			s.State = LineOutdated
			if carries {
				command = mine + " --also " + also
			}
		default:
			s.State, s.Theirs = LineTheirs, set
			command = c.StatusLineCommand(p, set)
		}
	}
	s.Command = `"command": ` + jsonString(command)
	s.Want = `"statusLine": {"type": "command", ` + s.Command + `}`
	return s, true
}

// jsonString is s as a JSON string, written as a person reads it: a command's
// && and its redirections stay as they are, where json.Marshal would spell
// them as \u0026 and \u003e.
func jsonString(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimSuffix(b.String(), "\n")
}
