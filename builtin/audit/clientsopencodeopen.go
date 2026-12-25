package audit

import (
	"cmp"
	"encoding/binary"
	"math"
	"slices"
	"strings"
	"unicode"
	"unicode/utf16"

	"github.com/this-is-tobi/rta/internal/inorder"
)

// What a list of OpenCode's rules leaves open, worked out from the rules themselves.
//
// A name that is tried against them tells nothing once whoever writes the list knows which
// names are: `*` allowed and then `*zqxj*` asked about is open to every command but the one
// that was tried. So the question is put to the patterns. A rule that allows stands for some
// texts of a kind, a command that starts an interpreter or a file of OpenCode's own, every
// later rule that does not allow takes some of them back, and what is looked for is a text
// that is left. A pattern has nothing in it but characters, any one of them and any run of
// them, so all of the texts that begin alike can be followed at once, and one is found
// wherever there is one. Where the lists are longer than is worth following to the end, they
// are taken to leave something (mostTried).

// glob is a pattern in the units OpenCode's matcher goes by, which are those of UTF-16, with
// one * for several in a row.
type glob struct {
	units []uint16
	// bare is a blank and a * at the end, which stand for nothing at all as well.
	bare bool
	// start is where a text with nothing in it has come to.
	start spots
}

// globOf is pattern as OpenCode reads it, with no difference between capitals and small
// letters where fold says so.
func globOf(pattern string, fold bool) glob {
	pattern = strings.ReplaceAll(pattern, `\`, "/")
	g := glob{bare: strings.HasSuffix(pattern, " *")}
	for _, u := range unitsOf(pattern, fold) {
		if last := len(g.units) - 1; u != '*' || last < 0 || g.units[last] != '*' {
			g.units = append(g.units, u)
		}
	}
	g.start = g.reach(nil, 0)
	return g
}

func unitsOf(text string, fold bool) []uint16 {
	if fold {
		text = strings.Map(capital, text)
	}
	return utf16.Encode([]rune(text))
}

// capital is the character that r is compared as where capitals make no difference, as
// JavaScript has it: its capital, but none outside of the first plane, and for nothing beyond
// ASCII one in it. By the small letters of Go the sign for kelvin would be a k.
//
// It has none either for the Greek letters with an iota below, whose capital is two characters
// in a text: what Go has for one of those is the letter a title begins with.
func capital(r rune) rune {
	upper := unicode.ToUpper(r)
	if r > math.MaxUint16 || upper > math.MaxUint16 || r > unicode.MaxASCII && upper <= unicode.MaxASCII || unicode.IsTitle(upper) {
		return r
	}
	return upper
}

// spots are how far into a pattern a text can have come, in their order.
type spots []int

// reach adds at, and what is behind a * there, which can stand for nothing.
func (g glob) reach(to spots, at int) spots {
	for ; ; at++ {
		if len(to) == 0 || to[len(to)-1] < at {
			to = append(to, at)
		}
		if at == len(g.units) || g.units[at] != '*' {
			return to
		}
	}
}

// read is where a text that has come to from has come once unit is read as well.
func (g glob) read(from spots, unit rune) spots {
	var to spots
	for _, at := range from {
		if at == len(g.units) {
			continue
		}
		switch g.units[at] {
		case '*':
			to = g.reach(to, at)
		case '?':
			to = g.reach(to, at+1)
		default:
			if rune(g.units[at]) == unit {
				to = g.reach(to, at+1)
			}
		}
	}
	return to
}

// endsAt reports whether a text that ends at that spot is one g stands for.
func (g glob) endsAt(at int) bool {
	return at == len(g.units) || g.bare && at == len(g.units)-2
}

// fits reports whether g stands for a text that has come to at, and holds whether it does
// whatever else is in it.
func (g glob) fits(at spots) bool { return slices.ContainsFunc(at, g.endsAt) }

func (g glob) holds(at spots) bool {
	return slices.ContainsFunc(at, func(at int) bool {
		return at < len(g.units) && g.units[at] == '*' && g.endsAt(at+1)
	})
}

// anyOther is a character that nothing names, for all of those: what stands for one of them
// stands for each. There is always one, since there are more of them than a list has room for.
const anyOther rune = -1

// textKind is a kind of text, by what stands in one place of it after another.
type textKind []textPart

// textPart is one place: the unit that stands there, or one of those is holds for. fork is a
// place where nothing stands, and has where it goes on from there instead.
type textPart struct {
	unit rune
	// twin is another letter that the disk takes for this one, and OpenCode's matcher does not,
	// 0 for none. It counts where a rule names it, which nobody does who does not mean this file:
	// a rule with a wildcard there is about any letter.
	twin rune
	is   func(unit rune) bool
	// many is any number of them, and none as well.
	many bool
	by   standIn
	fork []int
}

// standIn is what in the pattern of a rule may stand for a part of the text. A rule that names
// a directory is about that one, and one with a * there about all of them.
type standIn byte

const (
	byAny standIn = iota
	byWildcard
	byItself
	byWildcardOrSlash
)

func (p textPart) takes(unit rune, wild bool) bool {
	if p.is == nil && p.twin != 0 && unit == p.twin {
		return !wild
	}
	if p.is == nil && unit != p.unit || p.is != nil && !p.is(unit) {
		return false
	}
	switch p.by {
	case byWildcard:
		return wild
	case byItself:
		return !wild
	case byWildcardOrSlash:
		return wild || unit == '/'
	}
	return true
}

func anything(rune) bool        { return true }
func notBlank(unit rune) bool   { return unit != ' ' }
func notSlash(unit rune) bool   { return unit != '/' }
func ofAVersion(unit rune) bool { return unit < 0 || unit == '.' || unit >= '0' && unit <= '9' }

func text(s string) textKind {
	k := make(textKind, 0, len(s))
	for _, unit := range utf16.Encode([]rune(s)) {
		k = append(k, textPart{unit: rune(unit)})
	}
	return k
}

// some is one or more of what is holds for, and maybe is that or nothing.
func some(is func(rune) bool, by standIn) textKind {
	return textKind{{is: is, by: by}, {is: is, by: by, many: true}}
}

func maybe(is func(rune) bool, by standIn) textKind { return textKind{{is: is, by: by, many: true}} }

func inTurn(kinds ...textKind) textKind { return slices.Concat(kinds...) }

// oneOf is any of kinds.
//
// Never inlined: the tables below are made of it, one inside another, and it was
// written out for each.
//
//go:noinline
func oneOf(kinds ...textKind) textKind {
	all := 1
	for _, k := range kinds {
		all += len(k) + 1
	}
	out := textKind{{fork: make([]int, 0, len(kinds))}}
	for _, k := range kinds {
		out[0].fork = append(out[0].fork, len(out))
		out = append(append(out, k...), textPart{})
		out[len(out)-1].fork = []int{all - len(out) + 1}
	}
	return out
}

func oneOfTexts(texts ...string) textKind {
	kinds := make([]textKind, len(texts))
	for i, s := range texts {
		kinds[i] = text(s)
	}
	return oneOf(kinds...)
}

// again is k any number of times, and not at all as well. There is something in k.
func again(k textKind) textKind {
	return inTurn(textKind{{fork: []int{1, len(k) + 2}}}, k, textKind{{fork: []int{-len(k) - 1}}})
}

// folded is k where capitals make no difference.
func (k textKind) folded(fold bool) textKind {
	if !fold {
		return k
	}
	k = slices.Clone(k)
	for i := range k {
		k[i].unit = capital(k[i].unit)
		switch k[i].unit {
		case 'S':
			k[i].twin = '\u017f'
		case 'K':
			k[i].twin = '\u212a'
		}
	}
	return k
}

// heldBy is the pattern of a policy, and whether it refuses.
type heldBy struct {
	glob
	refuses bool
}

// ruling is a list of rules about one action, made ready to be asked what it leaves open.
type ruling struct {
	c    openCodeConfig
	fold bool
	// allows are the rules that allow, the last one first, and later is how many of asks go
	// after each: those are the patterns that take back, the last one first as well.
	allows []openCodeRule
	globs  []glob
	later  []int
	asks   []glob
	// before is the ruling of the rules for every agent, for one of an agent's own, and nil
	// where nothing of those is left.
	before *ruling
	// held are the policies that refuse the action or have it asked about, for each of the
	// two apart, in the order that they go in.
	held [2][]heldBy
	// denies says that one of the rules denies something and that none behind it is for every
	// text, others that one of those does not, and clears that there is one for every text,
	// before which nothing counts.
	denies, others, clears bool
}

// readyOnce is what is the same for every agent that a list of rules is asked about for. A
// repository can describe as many agents as rules, and each of them goes by all of the rules.
type readyOnce struct {
	before []openCodeRule
	ruled  map[string]*ruling
	held   map[string][2][]heldBy
	// own are the files that OpenCode goes by, and anywhere the same by every name they have for
	// an agent that can go to another directory, and linked some by the names that links give them.
	own, anywhere, linked *ownFiles
}

func newReadyOnce() *readyOnce {
	return &readyOnce{ruled: map[string]*ruling{}, held: map[string][2][]heldBy{}}
}

// once is what had has for key, made where it is asked for first.
func once[T any](had map[string]T, key string, made func() T) T {
	one, ok := had[key]
	if !ok {
		one = made()
		had[key] = one
	}
	return one
}

// aRule is what it takes to hold a rule against a name and to make its pattern ready, in
// characters that are held against another (mostTried).
const aRule = 32

func (c openCodeConfig) ruling(rules []openCodeRule, action string) ruling {
	if c.ready == nil {
		c.ready = newReadyOnce()
	}
	r := ruling{c: c, fold: c.foldsCase(action)}
	settled := false
	for _, rule := range slices.Backward(rules) {
		*c.tried += aRule + len(rule.action)
		if !openCodeMatch(rule.action, action) {
			continue
		}
		*c.tried += len(rule.resource)
		g := globOf(rule.resource, r.fold)
		if !r.clears {
			r.denies, r.others = r.denies || rule.effect == "deny", r.others || rule.effect != "deny"
		}
		r.clears = r.clears || g.holds(g.start)
		if rule.effect == "allow" {
			r.allows, r.globs, r.later = append(r.allows, rule), append(r.globs, g), append(r.later, len(r.asks))
			continue
		}
		r.asks = append(r.asks, g)
		if settled = g.holds(g.start); settled {
			break // and nothing before it is left
		}
	}
	r.held = once(c.ready.held, action, func() [2][]heldBy { return c.heldOf(action, r.fold) })
	if len(c.ready.before) > 0 && !settled {
		r.before = once(c.ready.ruled, action, func() *ruling {
			everyones := c
			everyones.ready = &readyOnce{held: c.ready.held}
			before := everyones.ruling(c.ready.before, action)
			return &before
		})
	}
	return r
}

// heldOf are the policies about action. One is about a text with the action before it, and what
// is there can be read once for all of them.
func (c openCodeConfig) heldOf(action string, fold bool) (held [2][]heldBy) {
	before := unitsOf(action+":", fold)
	for i, name := range []string{"tool.use", "experimental.tool.auto"} {
		for p := range c.policiesOf(name) {
			*c.tried += aRule + len(p.resource)
			g := globOf(p.resource, fold)
			for _, unit := range before {
				g.start = g.read(g.start, rune(unit))
			}
			if len(g.start) > 0 {
				held[i] = append(held[i], heldBy{g, p.effect == "deny"})
			}
		}
	}
	return held
}

// leaves is the last of the rules is holds for that allows a text of kind which none after it
// takes back. A text that one of but stands for is not looked for.
func (r ruling) leaves(kind textKind, is func(openCodeRule) bool, but ...glob) (openCodeRule, bool) {
	if len(r.allows) == 0 {
		return openCodeRule{}, false
	}
	kind = kind.folded(r.fold)
	for i, rule := range r.allows {
		if is(rule) && r.isAbout(i, kind) && r.leavesOf(i, kind, but) {
			return rule, true
		}
	}
	return openCodeRule{}, false
}

func anyRule(openCodeRule) bool { return true }

// isAbout reports whether the rule at i stands for a text of kind at all, one of those that
// capitals make no difference to where they make none here.
func (r ruling) isAbout(i int, kind textKind) bool {
	s := search{pattern: r.globs[i], kind: kind, spent: r.c.tried}
	return s.finds()
}

// about are the rules that do.
func (r ruling) about(kind textKind) []int {
	out := []int{}
	for i := range r.allows {
		if r.isAbout(i, kind) {
			out = append(out, i)
		}
	}
	return out
}

// leavesOf is leaves of the rule at i, with what else takes back behind it.
func (r ruling) leavesOf(i int, kind textKind, behind ...[]glob) bool {
	s := search{pattern: r.globs[i], kind: kind, spent: r.c.tried, asks: append(behind, r.asks[:r.later[i]])}
	if !s.finds() {
		return false // and there is no need to go through every policy
	}
	if s.held = r.held; len(s.held[0])+len(s.held[1]) == 0 {
		return true
	}
	return s.finds()
}

// search looks for a text of a kind that pattern stands for, none of asks does and no policy
// holds.
type search struct {
	pattern glob
	kind    textKind
	asks    [][]glob
	held    [2][]heldBy
	spent   *int
}

// ask is the one at that place of all of them.
func (s *search) ask(at int) glob {
	for _, asks := range s.asks {
		if at < len(asks) {
			return asks[at]
		}
		at -= len(asks)
	}
	return glob{}
}

// state is how far a text has come in all of them. What it can no longer fit is left out.
type state struct {
	mine []point
	asks []track
	held [2][]track
}

// point is a spot in the pattern and one in the kind, and track one of a list and the spots in it.
type point struct{ pattern, kind int }

type track struct {
	of int
	at spots
}

const (
	// aStep is what it takes to read one more character whatever it is held against, and aTrack
	// for each that it is, in characters that are held against another (mostTried).
	aStep  = 64
	aTrack = 8
	// mostKept is how many bytes a search remembers of where it has been, which it has until
	// it is over, and keptEach what each takes beside its own.
	mostKept = 32 << 20
	keptEach = 48
)

// finds reports whether there is one.
func (s *search) finds() bool {
	first := state{mine: s.at(nil, 0, 0)}
	for _, asks := range s.asks {
		for _, g := range asks {
			first.asks = append(first.asks, track{len(first.asks), g.start})
		}
	}
	for i, held := range s.held {
		for j, p := range held {
			first.held[i] = append(first.held[i], track{j, p.start})
		}
	}
	*s.spent += aStep + aTrack*(len(first.asks)+len(first.held[0])+len(first.held[1]))
	seen, kept := map[string]bool{}, 0
	next := []state{first}
	for len(next) > 0 {
		if *s.spent > mostTried || kept > mostKept {
			return true
		}
		now := next[len(next)-1]
		next = next[:len(next)-1]
		taken, forGood := s.takenBack(now)
		if forGood {
			continue
		}
		if !taken && s.isOne(now) {
			return true
		}
		for _, unit := range s.worthReading(now) {
			then := s.read(now, unit)
			if len(then.mine) == 0 {
				continue
			}
			if key := then.key(); !seen[key] {
				seen[key] = true
				kept += len(key) + keptEach
				next = append(next, then)
			}
		}
	}
	return false
}

// at adds the point that is reached, and those behind it that nothing has to be read for.
func (s *search) at(to []point, pattern, kind int) []point {
	if kind < len(s.kind) {
		p := s.kind[kind]
		if p.fork != nil {
			for _, on := range p.fork {
				to = s.at(to, pattern, kind+on)
			}
			return to
		}
		if p.many {
			to = s.at(to, pattern, kind+1)
		}
	}
	for ; ; pattern++ {
		to = append(to, point{pattern, kind})
		if pattern == len(s.pattern.units) || s.pattern.units[pattern] != '*' {
			return to
		}
	}
}

// isOne reports whether what was read so far is a whole text of the kind, that the rule is for.
func (s *search) isOne(now state) bool {
	return slices.ContainsFunc(now.mine, func(at point) bool {
		return at.kind == len(s.kind) && s.pattern.endsAt(at.pattern)
	})
}

// takenBack reports whether something takes back what was read so far, and whether that is so
// of all that begins like it.
func (s *search) takenBack(now state) (taken, forGood bool) {
	for _, t := range now.asks {
		ask := s.ask(t.of)
		taken = taken || ask.fits(t.at)
		forGood = forGood || ask.holds(t.at)
	}
	for i, tracks := range now.held {
		for _, t := range tracks {
			if p := s.held[i][t.of]; p.fits(t.at) {
				taken = taken || p.refuses
				break
			}
		}
		for _, t := range tracks {
			p := s.held[i][t.of]
			if p.refuses && p.holds(t.at) {
				forGood = true
			}
			if !p.refuses {
				break
			}
		}
	}
	return taken, forGood
}

// worthReading are the units that can lead to a text: those that the rule, the kind or a
// policy that lets something has a place for, and one that nothing has. Any other brings no
// more of those further, and more of what takes back.
func (s *search) worthReading(now state) []rune {
	units := []rune{anyOther}
	for _, at := range now.mine {
		if at.pattern == len(s.pattern.units) || at.kind == len(s.kind) {
			continue
		}
		if unit := s.pattern.units[at.pattern]; unit != '*' && unit != '?' {
			units = append(units, rune(unit))
		} else if p := s.kind[at.kind]; p.is == nil {
			units = append(units, p.unit)
		}
	}
	for i, tracks := range now.held {
		for _, t := range tracks {
			p := s.held[i][t.of]
			for _, at := range t.at {
				if !p.refuses && at < len(p.units) && p.units[at] != '*' && p.units[at] != '?' {
					units = append(units, rune(p.units[at]))
				}
			}
		}
	}
	slices.Sort(units)
	return slices.Compact(units)
}

// read is where unit brings all of them.
func (s *search) read(now state, unit rune) state {
	var then state
	for _, at := range now.mine {
		if at.pattern == len(s.pattern.units) || at.kind == len(s.kind) {
			continue
		}
		named := s.pattern.units[at.pattern]
		wild := named == '*' || named == '?'
		p := s.kind[at.kind]
		if !wild && rune(named) != unit || !p.takes(unit, wild) {
			continue
		}
		if named != '*' {
			at.pattern++
		}
		if !p.many {
			at.kind++
		}
		then.mine = s.at(then.mine, at.pattern, at.kind)
	}
	*s.spent += aStep + len(now.mine) + aTrack*len(then.mine)
	inorder.By(then.mine, func(a, b point) int {
		return cmp.Or(cmp.Compare(a.pattern, b.pattern), cmp.Compare(a.kind, b.kind))
	})
	then.mine = slices.Compact(then.mine)
	for _, t := range now.asks {
		*s.spent += len(t.at) + aTrack
		if at := s.ask(t.of).read(t.at, unit); len(at) > 0 {
			then.asks = append(then.asks, track{t.of, at})
		}
	}
	for i, tracks := range now.held {
		for _, t := range tracks {
			*s.spent += len(t.at) + aTrack
			if at := s.held[i][t.of].read(t.at, unit); len(at) > 0 {
				then.held[i] = append(then.held[i], track{t.of, at})
			}
		}
	}
	return then
}

// key is now as a text, for what was there already.
func (now state) key() string {
	var out []byte
	add := func(n int) { out = binary.AppendVarint(out, int64(n)) }
	for _, at := range now.mine {
		add(at.pattern)
		add(at.kind)
	}
	for _, tracks := range [][]track{now.asks, now.held[0], now.held[1]} {
		add(len(tracks))
		for _, t := range tracks {
			add(t.of)
			add(len(t.at))
			for _, at := range t.at {
				add(at)
			}
		}
	}
	return string(out)
}
