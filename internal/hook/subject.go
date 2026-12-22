package hook

import (
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/internal/textclean"
)

// window is how far past what is kept a subject's first line is masked.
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
// then cut to max characters, saying how many lines followed when lines is
// set. Masking comes before the cut, so a credential that straddles it is
// masked whole and not kept in part. Control characters and the like are left
// in: every page passes its strings through textclean.Terminal on the way to a
// terminal, and the record keeps what the CLI sent.
func shapeText(s string, max int, lines bool) string {
	line, more := firstLine(s)
	line = maskedStart(line, max, " \t")
	if lines && more > 0 {
		noun := "lines"
		if more == 1 {
			noun = "line"
		}
		line += fmt.Sprintf(" (+%d more %s)", more, noun)
	}
	return line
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
