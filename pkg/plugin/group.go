package plugin

import (
	"fmt"
	"strings"
)

// maxGroup bounds a group name. A group is drawn as one row, a rule with the name
// in it, in a form that may be eighty columns wide: the conventional names are
// under ten characters, and a name that needs more than this is a description
// trying to be a heading.
const maxGroup = 24

// checkGroup holds a group name to being a heading: short, lowercase, printable.
//
// Printable ASCII and not "any text" because a group is drawn in a rule beside
// the box it heads and printed on `rta explain`, where a character that is not one
// the terminal draws in one cell, or not at all, breaks the row. Lowercase because
// the headings of a form are a vocabulary and `network` and `Network` would be two
// blocks that read as one. No space at either end because the rule puts its own.
func checkGroup(capability, input, group string) error {
	if group == "" {
		return nil
	}
	for _, r := range group {
		if r < 0x20 || r > 0x7e {
			return fmt.Errorf("capability %q: input %q has group %q, which holds %q; a group is "+
				"printable ASCII, drawn as a heading on every surface", capability, input, group, r)
		}
		if r >= 'A' && r <= 'Z' {
			return fmt.Errorf("capability %q: input %q has group %q; a group is lowercase, so "+
				"that two spellings of one name are not two blocks", capability, input, group)
		}
	}
	if n := len(group); n > maxGroup {
		return fmt.Errorf("capability %q: input %q has group %q, %d characters, want at most %d; "+
			"a group is a heading drawn as one row", capability, input, group, n, maxGroup)
	}
	if strings.TrimSpace(group) != group {
		return fmt.Errorf("capability %q: input %q has group %q with a space at its start or end; "+
			"the heading puts its own", capability, input, group)
	}
	return nil
}
