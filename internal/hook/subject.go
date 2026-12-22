package hook

import (
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
)

// window is how far past what is kept a subject's line is masked.
//
// **Masked in a window of its start, not whole.** Masking reads about 5 MB a
// second, and a command an agent runs can be a megabyte on one line — a file
// written through echo — which Copilot CLI, whose hooks run in the
// foreground, would wait most of a second for on every such call. Only the
// first max characters are kept, so masking more than a window past them
// changes nothing that is kept: every rule of textclean.Secrets reads one line
// at a time, a private key's BEGIN masks to the end, and a quote left open
// runs to the end. The window ends at a word's boundary, so a token the cut
// would split is not kept as a stub that no longer has a token's shape.
const window = 4 << 10

// shapeText is a subject or a title from free text: its first line, masked,
// then cut to max characters. When script is set it is a command's: the line it
// is known by (workLine), and how many others it had. Masking comes before the
// cut, so a credential that straddles it is masked whole and not kept in part.
// Control characters and the like are left in: every page passes its strings
// through textclean.Terminal on the way to a terminal, and the record keeps
// what the CLI sent.
func shapeText(s string, max int, script bool) string {
	if !script {
		line, _ := firstLine(s)
		return maskedStart(line, max, " \t")
	}
	line, before, after := workLine(s)
	return maskedStart(line, max, " \t") + linesCount(before, after)
}

// linesCount says how many lines of a script stood before and after the one kept,
// in the words linesAround reads back, and nothing for a command of one line.
func linesCount(before, after int) string {
	switch {
	case before == 0 && after == 0:
		return ""
	case before == 0:
		return " (+" + format.Count(after, "more line", "more lines") + ")"
	case after == 0:
		return " (+" + format.Count(before, "line", "lines") + " before)"
	}
	return " (+" + format.Count(before, "line", "lines") + " before, " + strconv.Itoa(after) + " after)"
}

// maskedStart is line masked in the window of its start, which ends where one
// of ends does, and cut to max characters.
func maskedStart(line string, max int, ends string) string {
	cut := len(line) > max*utf8.UTFMax+window
	if cut {
		line = line[:max*utf8.UTFMax+window]
		line = line[:strings.LastIndexAny(line, ends)+1]
	}
	return clip(textclean.Secrets(line), max, cut)
}

// firstLine is the first line of s that holds more than blanks, and how many
// lines came after it, those of blanks at the end left out. A carriage return
// before a newline is the newline's.
func firstLine(s string) (string, int) {
	s = strings.TrimRight(s, blanks)
	said := len(s) - len(strings.TrimLeft(s, blanks))
	s = s[strings.LastIndexByte(s[:said], '\n')+1:]
	first, rest, found := strings.Cut(s, "\n")
	first = strings.TrimSuffix(first, "\r")
	if !found {
		return first, 0
	}
	return first, strings.Count(rest, "\n") + 1
}

// workLine is the line of a script that says what it does, and how many lines come
// before it and after it: the first that does more than set the stage for the ones
// that follow, and the first of all where none does.
//
// An agent opens most of its scripts with the directory they run in and the
// options of the shell, and a record that kept that line held a column of `set -e`
// and `cd` over a day of builds and pushes. Which line is kept hides nothing that
// another would have shown: the count says that there were others, and what the
// call touched is judged from them all (sent.go).
//
// **A line is passed over only where the next is sure to be a command.** One that
// ends in a quote left open, or in a here-document, is followed by text, and a
// line of text kept as what ran would say of a call what it never did. So setup
// takes whole lines of plain words and nothing else.
func workLine(s string) (line string, before, after int) {
	first, more := firstLine(s)
	if more == 0 {
		return first, 0, 0
	}
	rest := strings.Trim(s, blanks)
	for at := 0; at <= more && at < setupLines; at++ {
		line, rest, _ = strings.Cut(rest, "\n")
		if line = strings.TrimSuffix(line, "\r"); len(line) <= setupLength && setup().MatchString(line) {
			continue
		}
		if at == 0 {
			break
		}
		return strings.Trim(line, blanks), at, more - at
	}
	return first, 0, more
}

const (
	// setupLines and setupLength are how many lines of a script are looked at for
	// the one that says what it does, and how long each may be: every call waits
	// for its hook where a CLI runs them in the foreground, and a script can be a
	// megabyte of either.
	setupLines  = 64
	setupLength = 1 << 10
)

// setup is a line that only sets the stage for the next one: the commands Doing
// leaves out, to the end of the line, or a comment. An operator may end it, and the
// backslash many write after one: what follows is a command either way, which it is
// not after a backslash alone.
//
// Every variable is one here, exported or read by nothing the script holds, where
// Doing shows the ones a program may look at by itself. A PATH set on the line above
// a `git push` says which git ran, and is half of what did; but a record of one line
// has the other half to leave out then, and the push is what the call is known by.
var setup = onFirstUse(`^[ \t]*(?:` + setupStep + `[ \t]*(?:;|&&)[ \t]*)*(?:#.*|\\|` + setupStep + `(?:[ \t]+#.*|[ \t]*))?$`)

const setupStep = `(?:` + goes + `|(?:export[ \t]+)?` + setting + `(?:[ \t]+` + setting + `)*)`

// blanks are what a line can hold and say nothing.
const blanks = " \t\r\n"

// clip keeps at most max characters of s, ending with an ellipsis when it cut
// or when force says s was already cut.
func clip(s string, max int, force bool) string {
	if utf8.RuneCountInString(s) <= max && !force {
		return s
	}
	runes := []rune(s)
	if len(runes) > max-1 {
		runes = runes[:max-1]
	}
	return string(runes) + "…"
}

// shapePath is a path as a page shows it: relative to the session's directory
// when it is inside it, under ~ when it is inside the home directory, and as
// it was given otherwise.
func shapePath(p, cwd, home string, max int) string {
	p, _ = firstLine(p)
	if filepath.IsAbs(p) {
		if rel, ok := under(cwd, p); ok {
			p = rel
		} else if rel, ok := under(home, p); ok {
			p = "~/" + rel
			if rel == "." {
				p = "~"
			}
		}
	}
	return maskedStart(p, max, "/")
}

// patchHeads begin the lines of an apply_patch patch that name a file. Every
// other line is a hunk's @@ or a line of a file, which starts with a space, a +
// or a -, so no line of an edit is taken for a header.
var patchHeads = []string{"*** Add File: ", "*** Update File: ", "*** Delete File: ", "*** Move to: "}

// patchFiles are the files an apply_patch patch names, in order and once each,
// as it names them, and whether it names more than patchFilesRead.
func patchFiles(patch string) (files []string, more bool) {
	seen := map[string]bool{}
	for rest := patch; rest != ""; {
		var line string
		line, rest, _ = strings.Cut(rest, "\n")
		for _, head := range patchHeads {
			f, ok := strings.CutPrefix(line, head)
			if !ok {
				continue
			}
			if f = strings.TrimSpace(f); f != "" && !seen[f] {
				if len(files) == patchFilesRead {
					return files, true
				}
				seen[f] = true
				files = append(files, f)
			}
			break
		}
	}
	return files, false
}

// shapePatch is an apply_patch call's subject: the files its patch names,
// every one as a path is shown and once each, until the subject is full.
func shapePatch(files []string, cwd, home string, max int) string {
	var shown []string
	length := 0
	for _, f := range files {
		if length > max {
			break
		}
		if p := shapePath(f, cwd, home, max); p != "" && !slices.Contains(shown, p) {
			if len(shown) > 0 {
				length += len(", ")
			}
			shown = append(shown, p)
			length += utf8.RuneCountInString(p)
		}
	}
	return clip(strings.Join(shown, ", "), max, false)
}

func under(base, p string) (string, bool) {
	if base == "" || !filepath.IsAbs(base) {
		return "", false
	}
	rel, err := filepath.Rel(base, p)
	if err != nil || rel == ".." || strings.HasPrefix(rel, "../") {
		return "", false
	}
	return rel, true
}

// shapeURL is a fetch's subject: scheme, host and path. The query, the
// fragment and the userinfo are where a URL carries a credential, and the
// host and path are what says what was reached.
func shapeURL(raw string, max int) string {
	line, _ := firstLine(strings.TrimSpace(raw))
	u, err := url.Parse(line)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return shapeText(raw, max, false)
	}
	return maskedStart(u.Scheme+"://"+u.Host+u.EscapedPath(), max, "/")
}
