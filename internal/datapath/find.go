package datapath

import (
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/internal/near"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
)

// Document is how a path looks into values, whose types are whatever read them.
type Document interface {
	// Kind is what a value is, in a word a sentence can use: Mapping and List for
	// what a path goes into, and any other for what it ends at.
	Kind(v any) string
	// Items are what a List holds.
	Items(v any) []any
	// Get is what a Mapping has under a key, if it has it. An error ends the
	// evaluation, and is its answer.
	Get(v any, key string) (value any, has bool, err error)
	// Keys are a Mapping's, in the order a reader of it knows them by. They are
	// asked for once, to say what is there in place of a key that is not.
	Keys(v any) []string
}

const (
	Mapping = "mapping"
	List    = "list"
)

// Missing is the answer to a path that names nothing: how far it went, and what
// is there instead.
type Missing struct{ Says, Hint string }

func (m *Missing) Error() string { return m.Says }

// Find is the part of a document that a path names: a value, or with a `[*]` in
// the path the list of what each item has. An item that lacks the rest of the path
// is left out, and when all of them do nothing is there, which is a *Missing as it
// is without a `[*]`.
//
// It costs no more than the document does to read. Each step goes one level down,
// so a value is come to once, however many `[*]` there are; and one that a document
// gives in several places counts, there as here, wherever it stands.
func (p Path) Find(doc Document, root any) (any, error) {
	f := finder{steps: p.steps, doc: doc, found: []any{}}
	if err := f.from(root, 0); err != nil {
		return nil, err
	}
	switch {
	case f.missed && !f.reached:
		return nil, p.missing(doc, f.stop, f.there)
	case p.many(len(p.steps)):
		return f.found, nil
	}
	return f.found[0], nil
}

// many reports whether the first steps have a `[*]` among them.
func (p Path) many(first int) bool {
	return slices.ContainsFunc(p.steps[:first], func(s step) bool { return s.kind == everyItem })
}

type finder struct {
	steps []step
	doc   Document
	found []any
	// reached is set once the path has been gone to its end, which it is at a list
	// with nothing in it too.
	reached bool
	// stop is the step that was not there and there the value it was asked of, for
	// the item that went furthest, and the first of those.
	missed bool
	stop   int
	there  any
}

func (f *finder) from(v any, at int) error {
	for ; at < len(f.steps); at++ {
		s, kind := f.steps[at], f.doc.Kind(v)
		has := false
		switch {
		case s.kind == aKey && kind == Mapping:
			var err error
			if v, has, err = f.get(v, s.key, at); err != nil {
				return err
			}
		case s.kind != aKey && kind == List:
			items := f.doc.Items(v)
			if s.kind == everyItem {
				f.reached = f.reached || len(items) == 0
				for _, item := range items {
					if err := f.from(item, at+1); err != nil {
						return err
					}
				}
				return nil
			}
			i := s.index
			if i < 0 {
				i += len(items)
			}
			if has = i >= 0 && i < len(items); has {
				v = items[i]
			}
		}
		if !has {
			f.miss(v, at)
			return nil
		}
	}
	f.reached = true
	f.found = append(f.found, v)
	return nil
}

// get is a key's value, or the mapping it was asked of when that has no such key.
func (f *finder) get(v any, key string, at int) (any, bool, error) {
	under, has, err := f.doc.Get(v, key)
	if !has {
		under = v
	}
	return under, has, err
}

func (f *finder) miss(v any, at int) {
	if !f.missed || at > f.stop {
		f.missed, f.stop, f.there = true, at, v
	}
}

// missing says that the step at stop names nothing in the value it was asked of.
func (p Path) missing(doc Document, stop int, there any) *Missing {
	s, kind := p.steps[stop], doc.Kind(there)
	says := "the document is "
	if before := strings.TrimPrefix(p.text[p.root:s.at], "."); before != "" {
		says = "the path stops at " + ending(before) + ", "
	}
	if p.many(stop) {
		says = "no item has what the path asks for: " + says
	}
	says += "a " + kind
	hint := "leave out what comes after it: the path ends there"
	if stop == 0 {
		hint = "leave the path out for all there is"
	}
	switch kind {
	case Mapping:
		keys := doc.Keys(there)
		hint = keysOf(keys)
		if s.kind != aKey {
			says += ", which has keys and no items"
			break
		}
		says += " with no key " + asStep(s.key)
		if nearest := nearestTo(s.key, keys); nearest != "" {
			hint = near.Asked(asStep(nearest)) + " " + hint
		}
	case List:
		items := len(doc.Items(there))
		says += fmt.Sprintf(" of %d", items)
		if s.kind == aKey {
			says += ", which has items and no keys"
			hint = "say which item: [0] is the first, [-1] the last, and [*] every one"
			break
		}
		says += fmt.Sprintf(" with no item [%d]", s.index)
		hint = "it has nothing in it"
		if items > 0 {
			hint = fmt.Sprintf("its items are [0] to [%d], and [-1] is the last", items-1)
		}
	default:
		says += ", which has nothing in it to name"
	}
	return &Missing{Says: says, Hint: hint}
}

const (
	// maxShown is how much of a key, or of the path, a sentence repeats: a key is
	// as long as whoever wrote the document liked.
	maxShown = 64
	// maxKeys is how many of the keys that are there a sentence names.
	maxKeys = 5
	// maxNear is how many keys are compared with the one asked for, which costs
	// the length of the one times that of the other for each.
	maxNear = 1000
)

func keysOf(keys []string) string {
	if len(keys) == 0 {
		return "it has no keys"
	}
	var names []string
	for _, key := range keys[:min(len(keys), maxKeys)] {
		names = append(names, asStep(key))
	}
	if more := len(keys) - maxKeys; more > 0 {
		names = append(names, strconv.Itoa(more)+" more")
	}
	return format.Plural(len(keys), "the key there is ", "the keys there are ") + format.And(names)
}

// nearestTo is the key that was likely meant.
func nearestTo(asked string, keys []string) string {
	if len(asked) > maxShown {
		return ""
	}
	var short []string
	for _, key := range keys[:min(len(keys), maxNear)] {
		if len(key) <= maxShown {
			short = append(short, key)
		}
	}
	return near.Word(asked, short)
}

// asStep is a key as a path has it, so that what a sentence names can be put in
// one, unless it is too long, has quotes of both kinds or holds what would not show
// as itself.
func asStep(key string) string {
	clipped := format.Clip(key, maxShown)
	switch {
	case textclean.Deceives(clipped):
		return "[" + strconv.QuoteToGraphic(clipped) + "]"
	case strings.Contains(clipped, `"`):
		return "['" + clipped + "']"
	case clipped == "" || clipped == "$" || strings.ContainsAny(clipped, apart+" "):
		return `["` + clipped + `"]`
	}
	return clipped
}

// ending is the way a path has come as a sentence repeats it: the end of a long one,
// which is where it stopped, and quoted when it holds what would show as something
// else.
func ending(way string) string {
	if runes := []rune(way); len(runes) > maxShown {
		way = "…" + string(runes[len(runes)-maxShown:])
	}
	if textclean.Deceives(way) {
		return strconv.QuoteToGraphic(way)
	}
	return way
}
