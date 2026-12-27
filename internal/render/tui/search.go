package tui

import (
	"slices"
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/internal/match"
	"github.com/this-is-tobi/rta/internal/render/measure"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// The one question the dashboard's search bar and the catalogue's filter box
// both ask: which of these did the person mean by those words.
//
// They used to carry a copy of the answer each, and now ask rankItems, which
// hands the items to the shared matcher (internal/match) that `rta explain`
// and the unknown-command hint ask as well, so a word finds the same thing
// wherever it is typed and the rule is a function with a single body. What it
// answers says how each item was found too, which is what the rows are marked by
// (matched.go).

// searchItem is what a query can find a capability by: its ID, the sentence
// that says what it is for, the words that name it without being in either,
// and what a person calls it. Field for field the matcher's item, so the one
// is a conversion of the other.
type searchItem struct {
	ID       string
	Summary  string
	Keywords []string
	Title    string
}

func itemOf(c plugin.Capability) searchItem {
	return searchItem{ID: c.ID, Summary: c.Summary, Keywords: c.Keywords, Title: c.Title}
}

// searchCall splits a query typed the way this screen writes a call —
// `grant.allow target=sys.ps ttl=15m`, the spelling every hint on it uses
// (plugin.SurfaceTUI's Call) — into the words that find the capability and the
// inputs the call states. The hints read as something to type, and typing one
// found the capability and dropped every argument: the form opened empty.
func searchCall(query string) (find string, given [][2]string) {
	var words []string
	for _, w := range strings.Fields(query) {
		if name, value, ok := strings.Cut(w, "="); ok && name != "" {
			given = append(given, [2]string{name, value})
			continue
		}
		words = append(words, w)
	}
	return strings.Join(words, " "), given
}

// givenValues is what a call typed into the search bar states for c, typed as
// the form reads its boxes back (typedValue), or why it cannot be taken: an
// input c does not have, a toggle that is not a yes or a no. A secret is never
// taken from the bar, which shows what is typed into it; the form asks for it
// in a masked box. A hint's placeholder, `<capability>`, is left for the form
// to ask.
func givenValues(c plugin.Capability, given [][2]string) (map[string]any, string) {
	out := map[string]any{}
	for _, kv := range given {
		name, text := kv[0], kv[1]
		i := slices.IndexFunc(c.Inputs, func(f plugin.Field) bool { return f.Name == name })
		if i < 0 {
			return nil, c.ID + " has no input " + name
		}
		f := c.Inputs[i]
		switch {
		case f.Type.Sensitive():
			return nil, name + " is a secret, and the search bar shows what is typed — the form asks for it"
		case strings.HasPrefix(text, "<") && strings.HasSuffix(text, ">"):
			continue
		case f.Type == plugin.Bool:
			b, err := strconv.ParseBool(text)
			if err != nil {
				return nil, name + " is a yes or a no: true or false"
			}
			out[name] = b
		default:
			out[name] = typedValue(f, text)
		}
	}
	return out, ""
}

// rankItems is the items query finds, best first; equal ones keep the order they
// were given in, which is the registry's. A blank query finds nothing.
//
// What finds an item is internal/match's rule, the one `rta explain` and an
// unknown command's hint ask: words, not letters, with an ID's own segments
// above prose and a keyword above a word of the summary. A query that finds
// nothing as a whole is answered with what it most likely misspells, once it
// is long enough for that not to be chance (`cpuu` is sys.cpu, `pg` is no typo
// of anything), as the hint does.
func rankItems(query string, items []searchItem) []match.Result {
	found, _ := rankedItems(query, items)
	return found
}

// rankedItems is rankItems, saying as well whether what it found is what the
// query most likely misspells rather than anything it matched: the command list
// says so above them.
func rankedItems(query string, items []searchItem) (found []match.Result, nearest bool) {
	all := make([]match.Item, len(items))
	for i, it := range items {
		all[i] = match.Item(it)
	}
	found = match.Find(query, all)
	if len(found) == 0 && len([]rune(strings.TrimSpace(query))) >= minTypoQuery {
		for _, r := range match.Nearest(query, all) {
			if r.Score >= match.Likely {
				found = append(found, r)
			}
		}
		nearest = len(found) > 0
	}
	return found, nearest
}

// minTypoQuery is the shortest query that is offered what it might misspell.
const minTypoQuery = 4

// minTitledSummary is the least of a summary a row keeps when its title goes
// ahead of it. A title names what an entry is, and the summary says what it
// does, which is what an entry is chosen by.
const minTitledSummary = 16

// titled is a row's summary with the capability's title ahead of it, so that a
// row found by its name says the name, after the ID and never in its place. room
// is what the row has left for the two: the summary alone where it cannot hold
// the title and enough of the summary beside it. The title is a plugin's own
// text, cleaned here though registration already refuses what would matter, so
// that no drawing of it rests on the reader knowing that.
func titled(c plugin.Capability, summary string, room int) string {
	title := oneLine(textclean.Terminal(c.Title))
	const between = " · "
	need := measure.Width(title) + measure.Width(between) + min(measure.Width(summary), minTitledSummary)
	if title == "" || need > room {
		return summary
	}
	return title + between + summary
}

// filterTarget is what the catalogue's list filters a capability by: the ID, a
// space and the summary, and after a unit separator each the keywords and the
// title, which the list hands back to catalogueFilter whole.
func filterTarget(c plugin.Capability) string {
	return c.ID + " " + c.Summary +
		targetSeparator + strings.Join(c.Keywords, " ") +
		targetSeparator + c.Title
}

// targetSeparator cannot be in a summary, a keyword or a title, which are one
// line with no control character.
const targetSeparator = "\x1f"

// itemOfTarget is the search item filterTarget wrote.
func itemOfTarget(target string) searchItem {
	var it searchItem
	text, rest, _ := strings.Cut(target, targetSeparator)
	keywords, title, _ := strings.Cut(rest, targetSeparator)
	it.ID, it.Summary, _ = strings.Cut(text, " ")
	it.Keywords, it.Title = strings.Fields(keywords), title
	return it
}
