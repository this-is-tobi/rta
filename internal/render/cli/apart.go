package cli

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"

	"github.com/this-is-tobi/rta/internal/render/measure"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Shorten cuts one value by what it is, and knows nothing of the values beside
// it. It keeps the parts that most often tell one of a kind from another, the
// file a path ends on and the ends of an id, and where a column's values share
// those and differ between them, every row of the column read the same: four
// files of one name in four services were `platform/…/v2/session_handler_test.go`
// four times over, and the service, the one thing they differ by, was what the
// cut had taken.
//
// So a column that a row is read by (names) is cut as a whole, and where values
// that differ come out alike, the place they first differ at is shown too.
//
// Too, and not instead. The place comes from the other rows, and a row may be
// written by somebody who chooses what it says: a cut that gave a value up for it
// would let them choose which part of another value a reader sees. What says what
// a value is stays, in less room but there: the host of a URL, the name a path
// ends on, the words a sentence opens with, both ends of an id. A place is shown in
// what is left beside that, and where nothing is left the values read alike.
//
// The cells of any other column are cut one by one, and what one shows never
// hangs on another. They say something of a row that is told by its name, and a
// sentence that opens as the one above it does is still a sentence to read from
// its start: of two calls waiting to purge a key, both say that they would.

// mostPlaces is how many places of one value are looked for to tell it from
// others. One more is looked for only among the values that are still alike with
// the ones before it, and a cell seldom has the room to show a third.
const mostPlaces = 4

// distinct is the different values of a column that rows are read by. What does not
// depend on the width they are cut to is worked out once, since a layout tries
// several (apartAt).
type distinct struct {
	values []string
	wide   []int
	shapes []Shape
	ascii  bool
	made   map[int]map[string]string // what at has worked out, by the width
}

func distinctOf(values []string, c view.Column, ascii bool) *distinct {
	d := &distinct{values: values, wide: make([]int, len(values)), shapes: make([]Shape, len(values)), ascii: ascii,
		made: map[int]map[string]string{}}
	for i, v := range values {
		d.wide[i], d.shapes[i] = textWidth(v), ShapeOf(c, v)
	}
	return d
}

// at is the values by what each is cut to in n cells, worked out when a width is
// first asked for. A grid asks for one width a column, and a list of records for a
// few, since the room a title has beside an id is what the id leaves it.
func (d *distinct) at(n int) map[string]string {
	made, ok := d.made[n]
	if !ok {
		made = make(map[string]string, len(d.values))
		for i, cut := range d.cut(n) {
			made[d.values[i]] = cut
		}
		d.made[n] = made
	}
	return made
}

// cut is the values each cut to n cells as Shorten cuts it, save where that makes
// two of them the same: those show what tells them apart too, where there is the
// room (keeping).
//
// It never compares a value with every other. The cuts are put in a map, which
// finds the ones that came out alike, and a set of those is read once for the
// longest start they share, which is where they part (placesOf). The place
// depends on what is in the set and not on its order, so a list sorted another
// way is cut the same. Values told apart by one place are done; the others are a
// smaller set, alike for longer, and are looked at again.
func (d *distinct) cut(n int) []string {
	cuts := slices.Clone(d.values)
	for i, v := range d.values {
		if d.wide[i] > n {
			cuts[i] = Shorten(v, n, d.shapes[i], d.ascii)
		}
	}
	places := map[int][]int{}
	for range mostPlaces {
		looked := false
		for _, set := range alike(cuts) {
			where := d.placesOf(set, places[set[0]])
			for k, i := range set {
				if d.wide[i] <= n || !d.apartable(i) || slices.Contains(places[i], where[k]) {
					continue
				}
				places[i], looked = append(places[i], where[k]), true
				if cut := keeping(d.values[i], n, d.shapes[i], d.ascii, places[i]); cut != "" {
					cuts[i] = cut
				}
			}
		}
		if !looked {
			break
		}
	}
	return cuts
}

// apartable reports whether value i is ever cut to show a place. A figure is not,
// since a layout does not cut one, nor a graded cell: its column says how each row
// is, and two that are both refused are not two rows mistaken for each other. Nor
// is a name that is shown quoted (textclean.Name). It has a character in it that
// nobody would see, written out so that they do, and which one it is comes before
// anything else the cell has room to say; so is one that is spelled out in a cell of
// plain text (textclean.SpelledOut).
func (d *distinct) apartable(i int) bool {
	return d.shapes[i] != ShapeVerdict && d.shapes[i] != ShapeWhole &&
		!strings.HasPrefix(d.values[i], `"`) && !textclean.SpelledOut(d.values[i])
}

// alike is the sets of values, by index, that are cut to one text.
func alike(cuts []string) [][]int {
	at := make(map[string]int, len(cuts))
	var sets [][]int
	for i, cut := range cuts {
		n, seen := at[cut]
		if !seen {
			n = len(sets)
			at[cut], sets = n, append(sets, nil)
		}
		sets[n] = append(sets[n], i)
	}
	return slices.DeleteFunc(sets, func(set []int) bool { return len(set) == 1 })
}

// placesOf is where each value of set parts from the others: where the longest
// start they share ends. Of paths that each end on a name of their own it is where
// those names part, since the name is what a path is read by and the one part of
// it every cut shows; not where that was tried already, by a set that came out
// alike with it (tried, the places looked at for its first).
func (d *distinct) placesOf(set, tried []int) []int {
	where, rest := make([]int, len(set)), make([]string, len(set))
	seen := make(map[string]bool, len(set))
	for k, i := range set {
		from, to := 0, len(d.values[i])
		if d.shapes[i] == ShapePath || d.shapes[i] == ShapeURL {
			from, to = nameOf(d.values[i], d.shapes[i])
		}
		where[k], rest[k] = from, d.values[i][from:to]
		seen[rest[k]] = true
	}
	shared := commonStart(rest)
	if len(seen) < len(set) || slices.Contains(tried, where[0]+shared) {
		for k, i := range set {
			where[k], rest[k] = 0, d.values[i]
		}
		shared = commonStart(rest)
	}
	for k := range where {
		where[k] += shared
	}
	return where
}

// nameOf is where the name a path or a URL ends on is in it, without the slash
// or the query after it.
func nameOf(s string, shape Shape) (from, to int) {
	to = len(s)
	if shape == ShapeURL {
		to = queryStart(s)
	}
	to = len(strings.TrimRight(s[:to], "/"))
	return strings.LastIndexByte(s[:to], '/') + 1, to
}

// queryStart is where the mark of a URL's query or its fragment is, or where it
// ends when it has neither.
func queryStart(s string) int {
	from := max(schemeEnd(s), 0)
	if i := strings.IndexAny(s[from:], "?#"); i >= 0 {
		return from + i
	}
	return len(s)
}

// commonStart is how much of values starts all of them, in bytes and never inside
// a character: what the first and the last of them in order share.
func commonStart(values []string) int {
	a, b := slices.Min(values), slices.Max(values)
	at := 0
	for at < len(a) && at < len(b) && a[at] == b[at] {
		at++
	}
	for at > 0 && at < len(a) && !utf8.RuneStart(a[at]) {
		at--
	}
	return at
}

// keeping is s, which is wider than n cells, cut to n of them with what stands at
// places, byte offsets into it, shown beside what its shape is read by: the first
// of them before the next, and "" where there is room for none.
func keeping(s string, n int, shape Shape, ascii bool, places []int) string {
	ell := glyphsFor(ascii).ellipsis
	if n <= measure.Width(ell) {
		return ""
	}
	switch shape {
	case ShapePath, ShapeURL:
		return piecesOfPath(s, shape, n, ell, places[0]).keepName(places)
	case ShapeEnd:
		// To the end of the word it opens with last, or to the name in it that half of
		// the room ends in where that leaves no room for a place.
		starts, opens, whole := piecesOfSentence(s, n/2)
		for _, opening := range slices.Compact([]int{whole, opens}) {
			p := newPieces(s, n, ell, starts, 1)
			p.trim = cutSeparators
			if cut := p.keepStart(opening, places); cut != "" {
				return cut
			}
		}
		return ""
	}
	return piecesOfToken(s, n, ell).keepEnds(places, idTail)
}

// pieces is a value being cut to n cells, as what a cut shows or leaves out whole:
// the names of a path, the words of a sentence, the characters of a token.
type pieces struct {
	// text is each of them, the slash or the space in front of it included, and
	// starts is where each begins in the value, after that.
	text   []string
	starts []int
	// name is the last of them, or the one before it of a URL with a query, and
	// host says the first is a URL's.
	name int
	host bool
	sep  int // the bytes that part a piece from the one before it (parted)
	// trim is dropped in front of the ellipsis of what is left out (cutSeparators).
	ell, trim string
	mark      int // the cells of ell

	n     int
	shown []bool
	used  int // the cells String takes, or a few more
}

// newPieces is s as the pieces that begin at starts, each but the first after sep
// bytes that part it from the one before.
func newPieces(s string, n int, ell string, starts []int, sep int) *pieces {
	p := &pieces{text: make([]string, len(starts)), starts: starts, name: len(starts) - 1, sep: sep,
		ell: ell, mark: measure.Width(ell), used: measure.Width(ell), n: n, shown: make([]bool, len(starts))}
	from := starts[0]
	for i := range starts {
		to := len(s)
		if i < p.name {
			to = starts[i+1] - sep
		}
		p.text[i], from = s[from:to], to
	}
	return p
}

// startsAfter is where the pieces of s that any of seps parts begin, the first at
// from and the others from root on. What s ends in of them is the last piece's,
// however much of it there is: `backups/daily//` ends on a name, and not on nothing
// after one.
func startsAfter(s, seps string, from, root int) []int {
	starts := []int{from}
	for i, end := root, len(strings.TrimRight(s, seps)); i < end; i++ {
		if strings.IndexByte(seps, s[i]) >= 0 {
			starts = append(starts, i+1)
		}
	}
	return starts
}

// piecesOfSentence is where the pieces of a sentence begin, which are its words, and
// how many of them it opens with: those that begin in its first half cells. The word
// it opens with last is in pieces of its own where it is a path or a URL, its host
// with its scheme, each of its names and what is in its query, so that it can be cut
// after one of them; whole is how many pieces there are to the end of that word.
func piecesOfSentence(s string, half int) (starts []int, opens, whole int) {
	words := startsAfter(s, " ", 0, 0)
	begun := func(starts []int, from int) int { // how many begin in half, from of them known to
		for from < len(starts) && textWidth(s[:starts[from]-1]) < half {
			from++
		}
		return from
	}
	opens = begun(words, 1)
	last, end := words[opens-1], len(s)
	if opens < len(words) {
		end = words[opens] - 1
	}
	root, _ := pathRoot(s[last:end])
	names := last + len(root)
	if at := strings.Index(s[last:end], "://"); at >= 0 {
		names = last + at + len("://")
	}
	starts = append(words[:opens-1:opens-1], startsAfter(s[:end], "/?#", last, names)...)
	whole = len(starts)
	return append(starts, words[opens:]...), begun(starts, opens), whole
}

// piecesOfPath is a path as its names, the first with its root before it, or a
// URL as its host, the names on its path, and its query, which is one piece. The
// scheme is left out, as it is wherever a URL is cut (cutURL), unless place, the
// first that has to be shown, is in it.
func piecesOfPath(s string, shape Shape, n int, ell string, place int) *pieces {
	from, end := 0, len(s)
	root, _ := pathRoot(s)
	names := len(root)
	if shape == ShapeURL {
		names, end = max(schemeEnd(s), 0), queryStart(s)
		if place >= names {
			from = names
		}
	}
	p := newPieces(s[:end], n, ell, startsAfter(s[:end], "/", from, names), 1)
	p.host = shape == ShapeURL
	if end < len(s) {
		p.text[p.name] += s[end : end+1]
	}
	if end+1 < len(s) {
		p.text, p.starts, p.shown = append(p.text, s[end+1:]), append(p.starts, end+1), append(p.shown, false)
	}
	return p
}

// piecesOfToken is a token as its characters, as a terminal draws them: an accent
// is part of the letter it is on.
func piecesOfToken(s string, n int, ell string) *pieces {
	starts := make([]int, 0, len(s))
	for at := 0; at < len(s); {
		starts = append(starts, at)
		if s[at] < utf8.RuneSelf && (at+1 == len(s) || s[at+1] < utf8.RuneSelf) {
			at++
			continue
		}
		c, _ := ansi.FirstGraphemeCluster(s[at:], ansi.GraphemeWidth)
		at += max(len(c), 1)
	}
	return newPieces(s, n, ell, starts, 0)
}

// at is the piece a place of the value is in. The end of a piece is in it: of
// `orbit/x` and `orbit-api/x`, the first ends where the second goes on, and
// `orbit` is what it is told by.
func (p *pieces) at(place int) int {
	i, found := slices.BinarySearch(p.starts, place)
	if !found {
		i--
	}
	return max(i, 0)
}

// parted is the bytes in front of piece i that part it from the one before, which
// the first has none of, nor a query, whose mark stays with the name.
func (p *pieces) parted(i int) int {
	if i == 0 || i > p.name {
		return 0
	}
	return p.sep
}

// gap is what stands between a piece and the ellipsis of what is left out from
// piece i on: the slash in front of a name or the mark of a query, so that a host or
// a directory cut short after is not read as cut itself, and nothing where what is
// left out begins at a word.
func (p *pieces) gap(i int) string {
	if p.parted(i) == 0 || p.text[i][0] == ' ' {
		return ""
	}
	return p.text[i][:1]
}

// cost is the cells that showing piece i would add: its own, and those of the
// ellipsis that starts after it in place of the one that started at it.
func (p *pieces) cost(i int) int {
	cost := textWidth(p.text[i])
	if i == 0 || p.shown[i-1] {
		cost -= p.mark + len(p.gap(i))
	}
	if i+1 < len(p.shown) && !p.shown[i+1] {
		cost += p.mark + len(p.gap(i+1))
	}
	return cost
}

// show adds piece i to what is shown if it fits.
func (p *pieces) show(i int) bool {
	if p.shown[i] {
		return true
	}
	cost := p.cost(i)
	if p.used+cost > p.n {
		return false
	}
	p.shown[i], p.used = true, p.used+cost
	return true
}

// fill shows the pieces from i on, step by step, until room cells of them are
// shown or one does not fit.
func (p *pieces) fill(i, step, room int) {
	for ; i >= 0 && i < len(p.shown); i += step {
		if p.shown[i] {
			continue
		}
		if room -= textWidth(p.text[i]); room < 0 || !p.show(i) {
			return
		}
	}
}

// cut writes piece i, which is wider, in room cells with the places in it shown
// beside tail cells of its end, and reports whether any of them is.
func (p *pieces) cut(i, room, tail int, places []int) bool {
	var in []int
	for _, place := range places {
		if p.at(place) == i {
			in = append(in, max(place-p.starts[i], 0))
		}
	}
	if len(in) == 0 {
		return false
	}
	sep := p.parted(i)
	short := piecesOfToken(p.text[i][sep:], room, p.ell).keepEnds(in, tail)
	if short != "" {
		p.text[i] = p.text[i][:sep] + short
	}
	return short != ""
}

// leastPart is the fewest cells a directory or a word is cut to beside the marks
// of what was left out around it, under which more of the room says that than says
// the part.
const leastPart = 8

// tell shows the piece each of places is in, cut around them where it is too long
// for the room, and reports whether any is shown.
func (p *pieces) tell(places []int) bool {
	told := false
	for _, place := range places {
		i := p.at(place)
		room := p.n - p.used - p.cost(i) + textWidth(p.text[i]) - p.parted(i)
		if p.show(i) || room >= leastPart && p.cut(i, room, idTail, places) && p.show(i) {
			told = true
		}
	}
	return told
}

// leastName is the fewest cells the name a path ends on is cut to beside anything
// else: enough for its extension and a start.
const leastName = 10

// keepName is a path or a URL with its places shown beside the name it ends on
// and, of a URL, its host, whole. The name is cut last, to what the places leave of
// the room, which is leastName cells or more: until then it has the room it is over
// that lent to it. What is left goes to where the path starts, then to the
// directories from its end.
func (p *pieces) keepName(places []int) string {
	if p.host && !p.show(0) {
		return ""
	}
	sep, lent := p.parted(p.name), 0
	name := p.text[p.name][sep:]
	if !p.shown[p.name] {
		lent = max(textWidth(name)-leastName, 0)
	}
	p.n += lent
	if !p.show(p.name) || !p.tell(places) {
		return ""
	}
	p.n -= lent
	if over := p.used - p.n; over > 0 {
		room := textWidth(name) - over
		if tail := nameTail(name, room); !p.cut(p.name, room, tail, places) {
			p.text[p.name] = p.text[p.name][:sep] + cutMiddle(name, room, p.ell, tail)
		}
		p.used = p.n
	}
	p.show(0)
	p.fill(p.name-1, -1, p.n)
	return p.String()
}

// keepStart is a sentence with its places shown beside the pieces it opens with,
// whole; then the words after the last place, which say what it is said of, then
// more of the start, then the words just before the place. It is "" where a piece it
// opens with and no place is in cannot be shown whole: a command that says less of
// what it runs on because of the one beside it is worse than two that read alike.
func (p *pieces) keepStart(opens int, places []int) string {
	for i := range opens {
		p.show(i)
	}
	if !p.tell(places) || slices.Contains(p.shown[:opens], false) {
		return ""
	}
	last := len(p.shown) - 1
	for !p.shown[last] {
		last--
	}
	p.fill(last+1, 1, p.n)
	p.fill(0, 1, p.n)
	p.fill(last-1, -1, p.n)
	return p.String()
}

// partEnds are the characters a name's own parts end at: the region in
// deploy-orbit-api-eu-west-1-canary, the tag of an image.
const partEnds = "-_.:/@=+~,&?# "

// keepEnds is a token with its places shown beside both its ends: tail cells of
// its end, as cutMiddle keeps them, and half of what they leave for its start. A
// place is shown from the start of the part of the name it is in (partEnds), and in
// a name with no parts, a digest or a ULID, or where the part is too long for the
// room, from the place on. It is "" where there is no room for either end.
func (p *pieces) keepEnds(places []int, tail int) string {
	room := p.n - p.used
	tail = min(tail, room/2)
	p.fill(len(p.shown)-1, -1, tail)
	p.fill(0, 1, (room-tail)/2)
	told := false
	for k, place := range places {
		at := p.at(place)
		room := (p.n - p.used - p.mark) / (len(places) - k)
		if !p.show(at) {
			continue
		}
		told = true
		from := at
		for from > 0 && !strings.Contains(partEnds, p.text[from-1]) {
			from--
		}
		if p.starts[at]-p.starts[from] > room/2 {
			from = at
		}
		p.fill(from, 1, room-textWidth(p.text[at]))
	}
	if !told || !p.shown[0] || !p.shown[len(p.shown)-1] {
		return ""
	}
	p.fill(0, 1, p.n)
	return p.String()
}

func (p *pieces) String() string {
	out := ""
	for i, text := range p.text {
		switch {
		case p.shown[i]:
			out += text
		case i == 0 || p.shown[i-1]:
			// A sentence does not leave a comma in front of its ellipsis (cutAtWord).
			out = strings.TrimRight(out+p.gap(i), p.trim) + p.ell
		}
	}
	return out
}

// cuts is how the cells of a table are cut to the widths they are drawn in: one by
// one, but for the columns rows are told apart by (tellsRows), which are cut as a whole
// (distinct.at).
type cuts struct {
	columns []view.Column
	title   int
	rows    [][]string
	ascii   bool
	read    map[int]*distinct
}

func newCuts(t view.Table, rows [][]string, ascii bool) *cuts {
	return &cuts{columns: t.Columns, title: t.TitleColumn(), rows: rows, ascii: ascii, read: map[int]*distinct{}}
}

// cell is the text of one cell of a column cut to width.
func (c *cuts) cell(col int, text string, width int) string {
	if textWidth(text) <= width {
		return text
	}
	if tellsRows(c.columns, col, c.title) {
		if c.read[col] == nil {
			c.read[col] = distinctOf(valuesOf(c.rows, col), c.columns[col], c.ascii)
		}
		if cut, ok := c.read[col].at(width)[text]; ok {
			return cut
		}
	}
	return Shorten(text, width, ShapeOf(c.columns[col], text), c.ascii)
}

// valuesOf is the different values of a column, in the order they come in, those
// that say nothing left out.
func valuesOf(rows [][]string, column int) []string {
	seen := make(map[string]bool, len(rows))
	values := make([]string, 0, len(rows))
	for _, row := range rows {
		if column >= len(row) {
			continue
		}
		if v := row[column]; !seen[v] && !NoValue(v) {
			seen[v] = true
			values = append(values, v)
		}
	}
	return values
}
