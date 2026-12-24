package app

import (
	"slices"
	"strings"

	"github.com/this-is-tobi/rta/internal/registry"
)

// ForLine tells NewRoot the one line the tree is to answer, the words after `rta`.
//
// A line that names a capability is answered by that capability's command, and a
// process answers one line. So the tree of such a line is that capability's plugin
// and nothing else: the commands of every other plugin, and rta's own, would be
// built, described and given their aliases to be thrown away.
//
// **Every other line has the whole tree.** A word that is no command is looked for
// everywhere, a group's refusal names commands of other groups, completion and help
// are about the tree itself. NewRoot without this option builds all of it too, which
// is what whoever reads the tree wants: the tests, the docs that are held to it, a
// root that runs more than one line.
func ForLine(line []string) RootOption {
	return func(s *rootSettings) { s.line = line }
}

// pluginOf is the plugin whose commands are all that line can ask for, or "".
//
// Only the exact words of a capability, first on the line, name one. An alias, or a
// flag before the words, is understood by the tree and not here, so it costs what it
// did and is answered as it was.
func pluginOf(line []string, reg *registry.Registry) string {
	if slices.ContainsFunc(line, asksAboutTheTree) {
		return ""
	}
	for n := 2; n <= 3 && n <= len(line); n++ {
		// Compared as words: `rta audit.kube rbac` spells the ID of a capability and
		// no command.
		if c, ok := reg.Capability(strings.Join(line[:n], ".")); ok && slices.Equal(c.Words(), line[:n]) {
			return line[0]
		}
	}
	return ""
}

// asksAboutTheTree is whether a word can make the command of a capability answer
// with other commands: its help spells the capabilities its text names as the
// commands that run them (asCommands), and the refusal of `-o sarif` lists the audits
// there are (noReport).
//
// It says yes to more than it has to, a value with "sarif" in it or an h among short
// flags that is another flag's value. That line has the whole tree, as every line did.
func asksAboutTheTree(word string) bool {
	shortFlags := strings.HasPrefix(word, "-") && !strings.HasPrefix(word, "--")
	return strings.HasPrefix(word, "--help") || shortFlags && strings.Contains(word, "h") ||
		strings.Contains(word, string(sarifFormat))
}
