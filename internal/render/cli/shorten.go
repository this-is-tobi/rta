package cli

import (
	"strings"
	"unicode"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Shape is how a value is cut when it is wider than the room it has, and it is
// decided by what the value is. One cut for every value is wrong for most of
// them: a path cut at its end loses the file's name, which is what names it; two
// ids minted in the same millisecond cut at their end are one id; and a verdict
// cut into its first word is not a verdict. Where the end of a value is what
// tells one of its kind from another, the middle goes, and where the start is
// the part that matters, the end does.
//
// The zero value is prose, which is what a value is when nothing says it is
// more: a cut that keeps the start of it, at a word, is wrong less often than a
// cut that takes a guess at what the middle of it is.
type Shape int

const (
	// ShapeEnd is prose, cut where a word ends (cutAtWord).
	ShapeEnd Shape = iota
	// ShapeMiddle is an id or a token, which is told from its neighbours by its
	// last cells as much as its first: both ends are kept.
	ShapeMiddle
	// ShapePath keeps its root, its first directory and the end it is named by.
	ShapePath
	// ShapeURL keeps its host and the end of its path, and loses its scheme and
	// its query first.
	ShapeURL
	// ShapeVerdict is a graded cell: its first word is the grade and the rest is
	// its reason, so the reason is cut, a phrase at a time, and the grade never is.
	ShapeVerdict
	// ShapeWhole is not cut where a layout can help it: a figure, a size or a
	// time cut short reads as a different one, so a column of them is given its
	// natural width before any text is given less.
	ShapeWhole
)

// ShapeOf is how a cell of column c is cut, from what the column says it holds
// where it says, and from the cell where it does not.
//
// There is no kind for a path or a URL, so they are told by what they look like,
// and a value is one only where it is certainly one: a word, with no whitespace
// in it, that has a slash in it, or a scheme before its "://". A phrase with a
// slash in it, "reads and/or writes", is prose, and a cut that kept its root and
// its last directory would be a guess about a sentence. The one place a column
// vouches for a path is a column of names, whose cells may hold spaces, which
// no word does.
//
// A log position (LogPosition) has the look of a path and is not one, so it is a
// token, as any word with no slash in it is: the cut of a hash or an id. So is
// base64 (base64Like), whose alphabet has the slash in it: a generated key cut
// as a path kept a stub of its start and what followed its last slash, and
// `…/6XFgDVglY=` read as a file in a directory nobody had.
func ShapeOf(c view.Column, cell string) Shape {
	switch c.Kind {
	case view.KindNumber, view.KindBytes, view.KindPercent, view.KindDuration, view.KindTimestamp:
		return ShapeWhole
	case view.KindStatus, view.KindUsage:
		// A usage is graded by its first word as a status is, and a tile cuts one
		// as it cuts a status; what keeps a usage whole where a table has the room
		// is the width the table gives the column, not the shape of a cell.
		return ShapeVerdict
	}
	if c.Role == view.RoleID {
		return ShapeMiddle
	}
	if cell == "" {
		return ShapeEnd
	}
	word := strings.IndexFunc(cell, unicode.IsSpace) < 0
	switch {
	case word && schemeEnd(cell) >= 0:
		return ShapeURL
	case word && base64Like(cell):
		return ShapeMiddle
	case (word || c.Kind == view.KindName) && strings.Contains(cell, "/") && !LogPosition(cell):
		return ShapePath
	case word:
		return ShapeMiddle
	}
	return ShapeEnd
}

// Shorten cuts s to at most n cells the way its shape says, with an ellipsis
// where something was cut, and hands back a value that fits as it came. The
// ellipsis is charged to the n: it is "…", or "..." where the terminal is
// ASCII (Options.ASCII), which costs three cells, and a cut that forgot it would
// push the next column along.
//
// Whatever the shape, the result is never wider than n: a caller that lays a
// line out from the widths it gave has no other way to stay inside the line. A
// ShapeWhole value is what a layout does not ask to have cut, and one it asks
// for anyway, because the box has no more room to give it, is cut as prose is.
//
// s is text, and a terminal's escape sequences are not: they are zero cells
// wide to the measure and are not otherwise looked after, so what is cut has
// been cleaned first, as every cell a renderer draws is.
func Shorten(s string, n int, shape Shape, ascii bool) string {
	if textWidth(s) <= n {
		return s
	}
	ell := glyphsFor(ascii).ellipsis
	if n <= lipgloss.Width(ell) {
		return ansi.Truncate(ell, max(n, 0), "")
	}
	switch shape {
	case ShapeMiddle:
		return cutMiddle(s, n, ell, idTail)
	case ShapePath:
		return cutPath(s, n, ell)
	case ShapeURL:
		return cutURL(s, n, ell)
	case ShapeVerdict:
		return cutVerdict(s, n, ell)
	}
	return cutAtWord(s, n, ell)
}

// idTail is the cells of an id's end that are kept, where there is room for
// them: a ULID's last six tell it from the ones minted beside it, and a digest's
// from the others of its algorithm.
const idTail = 6

// extensionRoom is how many cells before a file's extension are kept with it,
// and maxExtension the longest suffix that is read as one: "_test.go" says what
// a file is for, and "-rc1-linux-amd64" is not an extension but a name that has
// a dot in it.
const (
	extensionRoom = 5
	maxExtension  = 8
)

// cutSeparators are what a cut does not leave in front of its ellipsis: a word
// ends there, and what follows a dash or a comma has been cut away.
const cutSeparators = " ·,;:—–-("

// cutMiddle keeps the start of s and keep cells of its end, less where n leaves
// less, and the start takes the rest: dep_01JF…1000XA.
//
// The end is asked for in cells and a wide character that straddles where it
// starts is kept whole, one cell over, so a cell too many asks for one fewer.
func cutMiddle(s string, n int, ell string, keep int) string {
	room := n - lipgloss.Width(ell)
	if printable(s) {
		tail := min(keep, room/2)
		return s[:room-tail] + ell + s[len(s)-tail:]
	}
	for tail := min(keep, room/2); ; tail-- {
		head, end := ansi.Truncate(s, room-tail, ""), ansi.TruncateLeft(s, lipgloss.Width(s)-tail, "")
		if lipgloss.Width(head)+lipgloss.Width(end) <= room {
			return head + ell + end
		}
	}
}

// cutAtWord cuts prose to n cells, ellipsis included, after the last whole word
// that keeps at least half of them, and with no separator left before the
// ellipsis. A cut inside a word leaves a fragment that reads as something: the
// "3" of "36.0 GiB" is a figure. So does a whole figure cut from its unit, "1…"
// of "1 hour ago", which is the word before it that the cut goes back to. A
// value of one long word is cut where it has to be.
func cutAtWord(s string, n int, ell string) string {
	room := n - lipgloss.Width(ell)
	head := ansi.Truncate(s, room, "")
	kept := func(at int) bool { return at > 0 && lipgloss.Width(head[:at]) >= room/2 }
	if !strings.HasPrefix(s[len(head):], " ") && !strings.HasSuffix(head, " ") {
		if at := strings.LastIndexByte(head, ' '); kept(at) {
			head = head[:at]
		}
	}
	for {
		head = strings.TrimRight(head, cutSeparators)
		at := strings.LastIndexByte(head, ' ')
		if !kept(at) || strings.Trim(head[at+1:], "0123456789.,") != "" {
			break
		}
		head = head[:at]
	}
	if head == "" {
		return ansi.Truncate(s, n, ell)
	}
	return head + ell
}

// maxPhrase is the most cells of a graded cell's phrase that is kept whole or
// dropped whole: "WARN today", "could not be read", "bad argument". A longer one
// is a sentence, which loses its last words to a cut and still says what it said.
const maxPhrase = 20

// cutVerdict cuts a graded cell where a phrase of it ends, and never into its
// first word. The grade is that word, and the colour the cell is drawn in is the
// colour it gives: "refus…" is a word nobody can read, and the verdict it
// stands for was thrown away with the part that was cut.
//
// A phrase goes whole, because what is left of a short one reads as another:
// "WARN toda…" as a word misspelled, "refused · no…" as a refusal of nothing. One
// that is a sentence (maxPhrase) is cut where a word ends, once enough of it is
// left to say something.
//
// Where the first word does not leave room for an ellipsis it is all that is
// left, whole; and where it does not fit at all it is cut as any word is, since
// a cell is never wider than its column.
func cutVerdict(s string, n int, ell string) string {
	first := firstWord(s)
	word, mark := lipgloss.Width(s[:first]), lipgloss.Width(ell)
	switch {
	case word > n:
		return ansi.Truncate(s, n, ell)
	case word+mark > n:
		return s[:first]
	}
	// room is what is left of the line, and each phrase is measured once: a cell of
	// a thousand of them is cut at every width a layout tries (apartAt).
	end, room := first, n-mark
	for from := 0; from < len(s); {
		phrase, rest := theme.SplitVerdict(s[from:])
		wide := textWidth(phrase)
		if wide > room {
			if kept := wordsWithin(phrase, room); wide > maxPhrase && kept > 0 {
				end = max(end, from+kept)
			}
			break
		}
		to := from + len(phrase)
		end = max(end, to)
		from = to + len(rest) - len(strings.TrimLeft(rest, phraseMarks))
		room -= wide + textWidth(s[to:from])
	}
	return s[:end] + ell
}

// phraseMarks are what a graded cell writes between two of its phrases, the
// characters theme.SplitVerdict ends one at.
const phraseMarks = " ·,:—(\n"

// firstWord is where the word a graded cell opens with ends.
func firstWord(s string) int {
	if at := strings.IndexByte(s, ' '); at >= 0 {
		return at
	}
	return len(s)
}

// wordsWithin is how much of phrase, a sentence, is kept in room cells: its whole
// words, without a figure at their end, whose unit is what the cut took. None
// where that is under minCut, a word or two that say nothing of the sentence.
func wordsWithin(phrase string, room int) int {
	under := len(ansi.Truncate(phrase, minCut-1, ""))
	for at := strings.LastIndexByte(ansi.Truncate(phrase, room+1, ""), ' '); at > under; at = strings.LastIndexByte(phrase[:at], ' ') {
		kept := strings.TrimRight(phrase[:at], cutSeparators)
		if len(kept) <= under {
			return 0
		}
		if last := kept[strings.LastIndexByte(kept, ' ')+1:]; strings.Trim(last, "0123456789.,") != "" {
			return len(kept)
		}
	}
	return 0
}

// cutPath keeps what a path is read by. Its root and its first directory say
// where it is, as many whole directories from its end as fit say what it is, and
// the middle, which is the part nobody reads, goes: /Users/…/v2/handler_test.go.
// Where the head and even the last name do not fit together the head goes, and
// where the name alone is too long it is cut in the middle, keeping its
// extension, since that is how a reader knows what kind of file it is.
func cutPath(s string, n int, ell string) string {
	root, rest := pathRoot(s)
	return cutSegments(root, splitSegments(rest), n, ell)
}

// pathRoot splits what a path starts from, which is kept with its first
// directory, from the directories.
func pathRoot(s string) (root, rest string) {
	for _, prefix := range []string{"../", "./", "~/", "/"} {
		if after, ok := strings.CutPrefix(s, prefix); ok {
			return prefix, after
		}
	}
	return "", s
}

// splitSegments is the names a path is made of, the slashes it ends in staying with
// the last one, however many a key was written with: they say the path is a
// directory, and a name left as "" would be a segment of nothing for the cut to
// count.
func splitSegments(rest string) []string {
	named := strings.TrimRight(rest, "/")
	segs := strings.Split(named, "/")
	segs[len(segs)-1] += rest[len(named):]
	return segs
}

// cutSegments is root and segs joined, cut to n cells, which is more than n
// cells' room for the whole of them.
func cutSegments(root string, segs []string, n int, ell string) string {
	whole := root + strings.Join(segs, "/")
	if textWidth(whole) <= n {
		return whole
	}
	// ends is how many directories from the end fit in room cells, each with the
	// slash before it but the first, and no more than most of them. Counted and not
	// tried: a page cuts a path a row, each time it is drawn.
	ends := func(room, most int) int {
		k := 0
		for ; k < most; k++ {
			if room -= textWidth(segs[len(segs)-1-k]); room < 0 {
				break
			}
			room--
		}
		return k
	}
	// The head, then as many directories from the end as fit beside it. At least
	// one is left out, or this would be the whole.
	lead := ell + "/"
	if len(segs) >= 3 {
		head := root + segs[0] + "/" + lead
		if k := ends(n-textWidth(head), len(segs)-2); k > 0 {
			return head + strings.Join(segs[len(segs)-k:], "/")
		}
	}
	if k := ends(n-lipgloss.Width(lead), len(segs)-1); k > 0 {
		return lead + strings.Join(segs[len(segs)-k:], "/")
	}
	last := segs[len(segs)-1]
	if len(segs) == 1 {
		lead = root
	}
	room := n - lipgloss.Width(lead)
	if room < lipgloss.Width(ell)+2 {
		return ansi.Truncate(whole, n, ell)
	}
	return lead + cutMiddle(last, room, ell, nameTail(last, room))
}

// nameTail is how much of a file's name is kept at its end: its extension and the
// few cells before it, which are often what the file is for (_test.go). A name
// with none is a directory, a key or a log segment, whose two ends are worth
// the same (db-password…-replica, and the db-password of another replica is not
// the same key), so it keeps half of what there is.
func nameTail(name string, room int) int {
	if dot := strings.LastIndexByte(name, '.'); dot > 0 {
		if ext := textWidth(name[dot:]); ext <= maxExtension {
			return ext + extensionRoom
		}
	}
	return room
}

// cutURL is a path with a host for its head, after two things are given up that
// a reader needs less than the host and the end. The scheme goes first, since
// whoever is reading a table of links knows it is one. Then the query, which is
// long and names nothing a page is told from another by, is left for a mark that
// there was one: ci.example.invalid/…/48213?…
//
// Unlike a path's head, the host never goes to make room for the name. It says who
// is talked to, and what follows it is written by whoever wrote the link:
// `…/api.github.com-repos` is the end of a page of anybody's, and reads as one of
// GitHub's. So the name is cut beside it, and goes where it would have less than
// leastName cells, and the host itself is cut only where it does not fit alone.
//
// A URL shown quoted (schemeEnd) keeps the mark in front of its host, so that what
// is left of it still reads as quoted.
func cutURL(s string, n int, ell string) string {
	rest := s
	if at := schemeEnd(s); at >= 0 {
		rest = s[:len(s)-len(unquoted(s))] + s[at:]
	}
	if lipgloss.Width(rest) <= n {
		return rest
	}
	var mark string
	if i := strings.IndexAny(rest, "?#"); i >= 0 {
		mark = rest[i:i+1] + ell
		rest = rest[:i]
	}
	segs := splitSegments(rest)
	last := len(segs) - 1
	segs[last] += mark
	host, name, joint := segs[0], segs[last], "/"
	if last > 1 {
		joint += ell + "/"
	}
	room := n - lipgloss.Width(host+joint)
	if last == 0 || room >= lipgloss.Width(name) {
		return cutSegments("", segs, n, ell)
	}
	if room >= leastName {
		return host + joint + cutMiddle(name, room, ell, nameTail(name, room))
	}
	end := "/" + ell
	if room = n - lipgloss.Width(end); lipgloss.Width(host) > room {
		if room <= lipgloss.Width(ell)+1 {
			return cutMiddle(host, n, ell, n)
		}
		host = cutMiddle(host, room, ell, room)
	}
	return host + end
}

// schemeEnd is where the part of s after its scheme starts, or -1 where it has
// none. Only a scheme at the very start counts, spelled as RFC 3986 spells one:
// "next=https://example.invalid" is a word with a URL in it and not a URL, and
// cutting off what comes before the "://" would throw away its start. The quotation
// mark of one shown quoted, for a character in it nobody would see (textclean.Record),
// is not part of it: cut as a path, such a URL lost the host it goes to.
func schemeEnd(s string) int {
	quoted, s := len(s)-len(unquoted(s)), unquoted(s)
	at := strings.Index(s, "://")
	if at < 1 {
		return -1
	}
	for i, r := range s[:at] {
		letter := r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z'
		later := r >= '0' && r <= '9' || r == '+' || r == '-' || r == '.'
		if letter || i > 0 && later {
			continue
		}
		return -1
	}
	return quoted + at + len("://")
}

// unquoted is s without the quotation mark it opens with, if it has one.
func unquoted(s string) string { return strings.TrimPrefix(s, `"`) }

// LogPosition is a PostgreSQL write-ahead-log position as it prints, up to
// eight uppercase hex digits, a slash and up to eight more: 0/3000148,
// 16/B374D848. It has the look of a path, and is not one: the slash joins two
// numbers, and the middle of a position cut out reads as a position that never
// was.
func LogPosition(s string) bool {
	high, low, ok := strings.Cut(s, "/")
	hex := func(part string) bool {
		return part != "" && len(part) <= 8 && !strings.ContainsFunc(part, func(r rune) bool {
			return (r < '0' || r > '9') && (r < 'A' || r > 'F')
		})
	}
	return ok && hex(high) && hex(low)
}

// base64Like reports whether word, which has no whitespace in it, reads as
// base64 rather than as a path: it has a plus, which the standard alphabet has
// and a path seldom does, or it ends on the padding a base64 value ends on.
// Neither is certain, since a directory may be named c++, and a wrong guess
// costs a cut in the middle where a path's would have kept its root: both
// ends of the value are still kept.
func base64Like(word string) bool {
	return strings.Contains(word, "+") || strings.HasSuffix(word, "=")
}
