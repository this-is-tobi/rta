package hook

// This file reads a regular expression that a search looks for files by, as find's
// -regex and fd have it, for the names it is likely to find.
//
// **It is made a pattern with a shell's wildcards, which is less than it says.** All
// that is asked of it is whether its letters are those of a file a credential is
// kept in, `.*\.pem` and `\.env(\..*)?`. No name is matched with it, so what it
// says of the rest is left out rather than read: which letters a class holds, how
// often something comes.

import (
	"strings"

	"github.com/this-is-tobi/rta/internal/credname"
)

const (
	// longestPattern is the longest expression read, which nobody writes by hand,
	// and patternDepth how many groups deep: each is looked through for its end.
	longestPattern = 1 << 10
	patternDepth   = 4
)

// soughtLike is what a search by the expression re looks for, and whether that was
// read: one that has to match the whole of a path, or else some of a name.
//
// Of the choices it has (pem|key), each is read with the one in the same place of
// every other group, and not with all of them: that is as many readings as the
// longest has, and a name that only two choices far apart spell is a rare one.
func soughtLike(re string, fold, whole bool) (s sought, read bool) {
	s = sought{pattern: "*"}
	if len(re) > longestPattern {
		return s, false
	}
	if fold {
		re = strings.ToLower(re)
	}
	turns := strings.Count(re, "|") + 1
	for turn := range min(turns, foundNames) {
		pattern := wildcards(re, turn, 0)
		if !whole {
			if !strings.HasPrefix(re, "^") {
				pattern = "*" + pattern
			}
			if !strings.HasSuffix(re, "$") {
				pattern += "*"
			}
			if turn == 0 {
				s.pattern = pattern
			}
		}
		s.secret = s.secret || credname.Sought(pattern, whole)
	}
	return s, turns <= foundNames
}

// wildcards is the expression re, depth groups deep, as a pattern with a * for what
// may be anything, with the turn-th choice of those it and each of its groups have.
//
// A \ makes a group and a choice of the ( and the | after it in one kind of
// expression and takes that from them in another, and none of these is in the name
// of a file anybody looks for: they are read as one with it and without. A . alone
// is read as itself: `.*.pem` is written for `.*\.pem` more often than for
// anything else.
func wildcards(re string, turn, depth int) string {
	choices := choicesOf(re)
	re = choices[turn%len(choices)]
	var b strings.Builder
	for i := 0; i < len(re); {
		atom, next := atomOf(re, i, turn, depth)
		if times := timesAt(re, next); times > next {
			atom, next = "*", times
		}
		b.WriteString(atom)
		i = next
	}
	return b.String()
}

// atomOf is what the expression re has at i, as a pattern, and where what follows
// it starts.
func atomOf(re string, i, turn, depth int) (atom string, next int) {
	if re[i] == '\\' {
		if i++; i == len(re) {
			return "", i
		}
		if strings.IndexByte("dDsSwW", re[i]) >= 0 {
			return "?", i + 1
		}
		if re[i] == 'b' {
			return "", i + 1
		}
	}
	switch re[i] {
	case '(':
		end := groupEnd(re, i)
		if depth == patternDepth {
			return "*", end
		}
		inner := strings.TrimSuffix(strings.TrimSuffix(re[i+1:end], ")"), `\`)
		return wildcards(strings.TrimPrefix(inner, "?:"), turn, depth+1), end
	case '[':
		end := classEnd(re, i)
		if end == i+3 {
			return re[i+1 : i+2], end
		}
		return "?", end
	case '^', '$', ')':
		return "", i + 1
	}
	return re[i : i+1], i + 1
}

// timesAt is where what says how often the atom before i comes ends, and i where
// nothing does.
func timesAt(re string, i int) int {
	from := i
	if at(re, i) == '\\' && strings.IndexByte("?+{", at(re, i+1)) >= 0 && i+1 < len(re) {
		i++
	}
	switch at(re, i) {
	case '*', '+', '?':
		return i + 1
	case '{':
		if end := strings.IndexByte(re[i:], '}'); end >= 0 {
			return i + end + 1
		}
	}
	return from
}

// choicesOf are the parts of re between each | that is in none of its groups.
func choicesOf(re string) []string {
	var choices []string
	from := 0
	for i := 0; i < len(re); {
		switch re[i] {
		case '\\':
			if at(re, i+1) != '|' && at(re, i+1) != '(' {
				i++
			}
			i++
		case '(':
			i = groupEnd(re, i)
		case '[':
			i = classEnd(re, i)
		case '|':
			choices = append(choices, strings.TrimSuffix(re[from:i], `\`))
			i++
			from = i
		default:
			i++
		}
	}
	return append(choices, re[from:])
}

// groupEnd is where what follows the group that the ( at i opens starts.
func groupEnd(re string, i int) int {
	for open := 0; i < len(re); {
		switch re[i] {
		case '[':
			i = classEnd(re, i)
			continue
		case '\\':
			if at(re, i+1) != '(' && at(re, i+1) != ')' {
				i++
			}
		case '(':
			open++
		case ')':
			if open--; open == 0 {
				return i + 1
			}
		}
		i++
	}
	return len(re)
}

// classEnd is where what follows the class that the [ at i opens starts: a ] that
// comes first in it is a letter of its own.
func classEnd(re string, i int) int {
	from := i + 1
	if at(re, from) == '^' {
		from++
	}
	if from+1 >= len(re) {
		return len(re)
	}
	if end := strings.IndexByte(re[from+1:], ']'); end >= 0 {
		return from + 1 + end + 1
	}
	return len(re)
}
