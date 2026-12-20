package hook

import (
	"encoding/json"
	"slices"

	"github.com/this-is-tobi/rta/internal/atomicfile"
)

// Shared is how rta's hooks go into a CLI that reads them from one file a
// person keeps their own in, with no place beside it for a file of rta's:
// Codex's hooks.json, Antigravity's config/hooks.json. Neither reads a
// drop-in, and neither's plugins are installed by writing files alone: each
// wants the CLI's own command or an entry in its settings, and Codex a trust
// bound to a hash besides.
//
// **Written only where there is none.** The file rta writes there is rta's as
// any other — recorded, rewritten while unedited, removed by an uninstall —
// and it stays rta's only while it is byte for byte what rta wrote. One that
// is there otherwise is the person's, whatever it holds, and rta never
// writes it: not to add its entries, and not to take them out, which is the
// same edit of a file it did not write. The plan, the answer and --show say
// what to add, and Merge where.
//
// **Read for rta's entries.** A person who added them by hand has rta's hooks
// installed, and one whose entries an older rta printed has them outdated,
// so status reads the person's file for the commands the CLI would run on
// each event (Commands): Installed, Outdated or Elsewhere as rta's own files
// are, and never Edited, since "delete it" would delete their hooks too.
type Shared struct {
	// Merge says how the file rta would write goes into one of the person's,
	// following "`rta hook install <cli> --show` prints rta's entries;".
	Merge string
	// Commands is the commands a hooks file, read as JSON, runs on event:
	// what the CLI would run, so that a hook turned off or filed under another
	// event is not counted.
	Commands func(doc any, event string) []string
}

// state reads a hooks file that is not rta's for rta's entries: merged when
// it runs every command this rta's would, partial when it holds some of
// rta's, or rta's for another binary, data directory or prompt-title choice,
// and theirs when it holds none, or does not read as a JSON object.
func (s *Shared) state(c CLI, p Params, path string) FileState {
	doc, ok := readShared(path)
	switch {
	case !ok:
		return StateTheirs
	case s.runsAll(c, p, doc):
		return StateMerged
	case dataDirIn(doc, c.Name) != "":
		return StatePartial
	}
	return StateTheirs
}

func (s *Shared) runsAll(c CLI, p Params, doc any) bool {
	for event := range c.Events {
		if !slices.Contains(s.Commands(doc, event), command(p, c.Name, event)) {
			return false
		}
	}
	return len(c.Events) > 0
}

// readShared is the hooks file at path as JSON: through a link, since a
// person may keep the file in a dotfiles repository and link it into place,
// and without waiting on a pipe (atomicfile.ReadCapped). ok only for an
// object, the shape every CLI's hooks file has.
func readShared(path string) (map[string]any, bool) {
	data, err := atomicfile.ReadCapped(path, maxHookFile)
	if err != nil {
		return nil, false
	}
	var doc map[string]any
	if json.Unmarshal(data, &doc) != nil || doc == nil {
		return nil, false
	}
	return doc, true
}

// holdsRta says whether the shared hooks file at path holds an entry rta
// printed or wrote for the CLI, for any binary or data directory: the file an
// uninstall names when it is the person's, and says nothing of otherwise.
func holdsRta(c CLI, path string) bool {
	doc, ok := readShared(path)
	return ok && dataDirIn(doc, c.Name) != ""
}

// codexCommands is what Codex runs on event: the command of each handler in
// each matcher group under "hooks".
func codexCommands(doc any, event string) []string {
	top, _ := doc.(map[string]any)
	hooks, _ := top["hooks"].(map[string]any)
	return handlerCommands(hooks[event])
}

// antigravityCommands is what Antigravity runs on event: under each hook the
// file names, unless it is turned off, the command of each handler, listed
// under the event or, for a tool's, in matcher groups.
func antigravityCommands(doc any, event string) []string {
	top, _ := doc.(map[string]any)
	var out []string
	for _, v := range top {
		h, _ := v.(map[string]any)
		if on, ok := h["enabled"].(bool); ok && !on {
			continue
		}
		out = append(out, handlerCommands(h[event])...)
	}
	return out
}

// handlerCommands is the commands in a list of handlers, or of groups holding
// theirs under "hooks". A handler of another type than "command" is one the
// CLIs skip, whatever command it names.
func handlerCommands(list any) []string {
	items, _ := list.([]any)
	var out []string
	add := func(v any) {
		h, _ := v.(map[string]any)
		if kind, ok := h["type"].(string); ok && kind != "command" {
			return
		}
		if cmd, ok := h["command"].(string); ok {
			out = append(out, cmd)
		}
	}
	for _, item := range items {
		add(item)
		group, _ := item.(map[string]any)
		inner, _ := group["hooks"].([]any)
		for _, h := range inner {
			add(h)
		}
	}
	return out
}
