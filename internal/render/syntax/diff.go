package syntax

import (
	"strconv"
	"strings"
)

// readDiff goes through a unified diff, a hunk's lines by the figures its own heading
// gives: a line of SQL that a patch takes away is "--- a comment" in it, which by its
// first characters is the name of a file.
func readDiff(s *scanner) {
	var old, now int // the lines left in the hunk, on each side
	named := false   // whether a file has been named whose hunks have not begun
	for i := 0; i < len(s.text); i++ {
		eol := s.line(i)
		line := s.text[i:eol]
		first := byte(' ')
		if line != "" {
			first = line[0]
		}
		switch {
		case first == '\\':
			s.mark(Comment, i, eol)
		case (old > 0 || now > 0) && strings.IndexByte("+- \r", first) >= 0:
			switch first {
			case '+':
				s.mark(Added, i, eol)
				now--
			case '-':
				s.mark(Removed, i, eol)
				old--
			default:
				old, now = old-1, now-1
			}
		default:
			old, now = 0, 0
			if head := 0; first == '@' {
				if head, old, now = hunk(line); head > 0 {
					s.mark(Mark, i, i+head)
					s.mark(Comment, i+head, eol)
					named = false
				}
				break
			}
			switch {
			case strings.HasPrefix(line, "diff "):
				s.mark(Title, i, eol)
				named = true
			case strings.HasPrefix(line, "--- "), strings.HasPrefix(line, "+++ "):
				s.mark(Title, i, eol)
			case named:
				// The bookkeeping between a file's name and its hunks: its mode, its
				// objects, what it was renamed from.
				s.mark(Comment, i, eol)
			}
		}
		i = eol
	}
}

// hunk reads "@@ -1,3 +1,4 @@": how long it is, and how many lines of each side follow.
// None for a line that is no hunk's heading.
func hunk(line string) (head, old, now int) {
	rest, ok := strings.CutPrefix(line, "@@ -")
	if !ok {
		return 0, 0, 0
	}
	before, rest, ok := strings.Cut(rest, " +")
	if !ok {
		return 0, 0, 0
	}
	after, rest, ok := strings.Cut(rest, " @@")
	if !ok {
		return 0, 0, 0
	}
	old, now = lines(before), lines(after)
	if old < 0 || now < 0 {
		return 0, 0, 0
	}
	return len(line) - len(rest), old, now
}

// lines is the count in one side of a hunk's heading, "12,3" or, for a single line,
// "12"; -1 for what is neither.
func lines(side string) int {
	from, count, several := strings.Cut(side, ",")
	if _, err := strconv.ParseUint(from, 10, 31); err != nil {
		return -1
	}
	if !several {
		return 1
	}
	n, err := strconv.ParseUint(count, 10, 31)
	if err != nil {
		return -1
	}
	return int(n)
}
