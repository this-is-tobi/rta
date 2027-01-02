package hook

import "strings"

// givenAt is where a text gives variables a value, by the place of the last that each of
// them has, and where something does that says not which. That is found without reading
// what runs: one too many has a variable read by its name as well, as all once were.
//
// kept is where a function gives one that it keeps for itself, by a local.
type givenAt struct {
	last, kept map[string]int
	other      int
}

// after is whether the variable called name may be given a value behind at, theirs being that
// it is a function's own, which what another keeps for itself is not.
func (s *givenAt) after(name string, at int, theirs bool) bool {
	return s.other > at || s.last[name] > at || !theirs && s.kept[name] > at
}

// valuesGiven is where t does, found the first time that it is asked for.
func (t *text) valuesGiven() *givenAt {
	if t.gives == nil {
		t.gives = givenIn(t.s)
	}
	return t.gives
}

func givenIn(s string) *givenAt {
	out := &givenAt{last: map[string]int{}, kept: map[string]int{}, other: -1}
	// Whether the words are names that a command before them gives values, and the one being
	// read has its own, and which of the two that is noted in.
	names, valued, given := false, false, out.last
	for i := 0; i < len(s); {
		name := variableName(s[i:])
		if name == "" {
			switch c := s[i]; {
			case strings.IndexByte("\n;&|()", c) >= 0:
				if names && !valued && c == '(' && i > 0 && s[i-1] == '$' {
					out.other = i // export $(cat x)
				}
				names, valued, given = false, false, out.last
			case c == ' ' || c == '\t':
				valued = false
			case c == '=':
				valued = true
			case names && (c == '"' || c == '\''):
				// A name, or the text of a prompt or a value.
				end := i + 1 + max(strings.IndexByte(s[i+1:], c), 0)
				switch quoted := s[i+1 : end]; {
				case valued:
				case strings.HasPrefix(quoted, "$"):
					out.other = i
				default:
					given[variableName(quoted)] = i
				}
				i = max(end, i)
			case c == '.' && (i == 0 || strings.IndexByte(" \t\n;&|(", s[i-1]) >= 0) && (at(s, i+1) == ' ' || at(s, i+1) == '\t'):
				out.other = i
			}
			i++
			continue
		}
		next := i + len(name)
		filled := i > 0 && (s[i-1] == '$' || s[i-1] == '{')
		switch {
		case names && !valued && filled:
			out.other = i
		case names && !valued, strings.HasPrefix(s[next:], "=") && at(s, next+1) != '=', strings.HasPrefix(s[next:], "+="), strings.HasPrefix(s[next:], ":="):
			given[name] = i
		case filled:
		case name == "source":
			out.other = i
		case name == "for" || name == "select":
			rest := strings.TrimLeft(s[next:], " \t")
			out.last[variableName(rest)] = i
			out.last["REPLY"] = i
		case name == "shift" || name == "set" && strings.HasPrefix(strings.TrimLeft(s[next:], " \t"), "--"):
			out.kept["@"] = i
		case name == "printf":
			names = strings.HasPrefix(strings.TrimLeft(s[next:], " \t"), "-v")
		case oneOf(name, "read mapfile readarray getopts unset vared export declare typeset local readonly"):
			names = true
			if name == "local" {
				given = out.kept
				break
			}
			out.last["REPLY"], out.last["OPTARG"] = i, i
		}
		i = next
	}
	return out
}
