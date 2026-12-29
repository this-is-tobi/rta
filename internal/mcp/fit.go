package mcp

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/internal/textclean/glyph"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// maxResultBytes is the most one tool result may weigh, as the JSON a model is
// handed. A result is read in full, in the model's context, whether or not it
// can use it: a git_blame of a 1900-line file was 208 KB, about 50,000
// tokens, with nothing in the call to ask for less, and clients that cap a
// tool result (25,000 tokens is a common ceiling) refuse it outright, which
// tells the model nothing about what to change. At about 3.5 bytes a token for
// this JSON, 80 KiB is a result a model can still hold beside the task, and
// the 500 rows git_log may be asked for fit in it.
const maxResultBytes = 80 << 10

// fitResult cuts a view that encodes to more than maxResultBytes down to what
// fits, and says it did. The reader is told what it has and what it does not:
// a table keeps its true Total and warns it is partial, which is how every
// surface already says a list is, and a text or a value ends on a line
// naming what was left out. A log keeps its end instead, and opens on that
// line. A shape that cannot be cut without changing what it means, a tree or a
// chart, is refused, since half a tree reads as a whole one.
//
// The view is already masked and cleaned (viewResult), so this only removes.
// n is what it weighs encoded, which the caller has measured already and which
// is not measured again. narrow words the way to a smaller answer for the tool
// that was called.
func fitResult(v view.View, n int, narrow narrowing) (view.View, *view.Error) {
	if n <= maxResultBytes {
		return v, nil
	}
	if cut, ok := shrink(v, n, maxResultBytes, narrow); ok {
		return cut, nil
	}
	return nil, view.Errorf("core.mcp.result.toolarge",
		"the answer is %d KiB, over the %d KiB a tool result may hold, and this kind of answer cannot be cut",
		n>>10, maxResultBytes>>10).
		WithHint(narrow(0))
}

// narrowing is the hint that says how to ask for less, given how many rows of
// a table were kept (0 when the answer is not one that was cut to rows).
type narrowing func(rowsKept int) string

// genericNarrowing is what is true of any tool, for one that has no input
// whose job is to make an answer smaller.
const genericNarrowing = "narrow the call: a smaller path, a tighter filter or range, or a lower limit where the tool has one"

// narrowingFor words the hint from the inputs the called tool offers: the ones
// that bound how much comes back (limit, count, depth) and the one that aims
// it (path), and for a table that was cut the number of rows that fit. A
// model told to "lower a limit where the tool has one" has to go and find out
// whether it does, and gen_password has count and no limit.
//
// From the inputs an agent is offered and nothing else: a Local one is not in
// the schema, so naming it would send a model after an argument that is
// refused. The names are the catalogue's own (sdktest holds a plugin to
// `limit`), so a tool that spells its bound another way keeps the generic
// sentence rather than a guess.
func narrowingFor(c plugin.Capability) narrowing {
	offered := map[string]bool{}
	for _, f := range c.Inputs {
		if !f.Local {
			offered[f.Name] = true
		}
	}
	return func(rowsKept int) string {
		var clauses, lower []string
		for _, name := range []string{"limit", "count"} {
			switch {
			case !offered[name]:
			case rowsKept > 0:
				clauses = append(clauses, "set `"+name+"` to "+strconv.Itoa(rowsKept)+" or less")
			default:
				lower = append(lower, "`"+name+"`")
			}
		}
		if offered["depth"] {
			lower = append(lower, "`depth`")
		}
		if len(lower) > 0 {
			clauses = append(clauses, "lower "+joinWith(lower, ", ", " or "))
		}
		if offered["path"] {
			clauses = append(clauses, "give a narrower `path`")
		}
		if len(clauses) == 0 {
			return genericNarrowing
		}
		return "narrow the call: " + joinWith(clauses, ", ", ", or ")
	}
}

// joinWith joins items with sep, and the last with last.
func joinWith(items []string, sep, last string) string {
	if len(items) < 2 {
		return strings.Join(items, "")
	}
	return strings.Join(items[:len(items)-1], sep) + last + items[len(items)-1]
}

// encoded is v as the one JSON text a result is sent as: the envelope -o json
// writes, each table without its values (withoutValues) and with its cursor
// spelled out (quotedCursor).
//
// Its times are the moments they name (view.Dated). The values that hold them
// are not sent, and a model that was told "6m ago" still believes it an hour
// into the conversation.
func encoded(v view.View) ([]byte, error) {
	m, err := view.ToMap(view.Dated(v))
	if err != nil {
		return nil, err
	}
	eachTable(m, func(t map[string]any) {
		withoutValues(t)
		quotedCursor(t)
	})
	return view.Marshal(m)
}

// eachTable calls f on every table in m, an encoded view, at whatever depth a
// page holds one.
func eachTable(m map[string]any, f func(table map[string]any)) {
	if m["type"] == "table" {
		f(m)
	}
	items, _ := m["items"].([]any)
	for _, item := range items {
		if s, ok := item.(map[string]any); ok {
			if inner, ok := s["view"].(map[string]any); ok {
				eachTable(inner, f)
			}
		}
	}
}

// withoutValues takes the values out of t, an encoded table.
//
// They are the rows again for a program, `994662584320` beside `926.4 GiB`
// and `warn` beside `WARN soon · Oct 31`, and a model reads the cell as well
// as the number: to one they are the same table a second time. sys.ps's answer
// was 91% larger with them, and seven built-in tables 36% larger together, on
// every call. The budget above counts what is sent, so a table that carried
// them was also cut at fewer rows. That is the structured copy viewResult
// stopped sending, for the same reason. What it gives up is a program reading
// typed numbers from an MCP answer, and -o json is where those stay.
func withoutValues(t map[string]any) { delete(t, "values") }

// quotedCursor writes the cursor of t, an encoded table, as glyph.Quote spells
// it: a JSON string with each character a reader would not see as its escape.
//
// It is the one string of an answer not cleaned (handedOn), so the one that
// can still hold a control, a zero-width or a tag character, and view.Marshal
// escapes the controls and the characters that reorder text and writes the
// others as they are. Escaped, the model reads that there is something there
// and how many, nothing it cannot see, and the agent's parser decodes the
// cursor the list stopped at. glyph.Quote is how a list draws a name that does
// not read as itself, so a key an agent is shown in a row and the same key as
// a cursor are written alike.
//
// Always a string, never what the cursor's text would read as on its own: the
// agent log's cursor is digits, which bare would arrive as a number. One that
// is not UTF-8 has no JSON spelling, and handedOn withheld it: what reaches
// here has been through encoding/json once already (view.ToMap).
func quotedCursor(t map[string]any) {
	page, _ := t["page"].(map[string]any)
	if next, ok := page["next"].(string); ok {
		page["next"] = json.RawMessage(glyph.Quote(next))
	}
}

// size is what v weighs once encoded the way viewResult sends it.
func size(v view.View) int {
	raw, err := encoded(v)
	if err != nil {
		return 0
	}
	return len(raw)
}

// valueSize is what s weighs as a pair's value, plus what a page holding only
// that pair weighs besides, which cancels out wherever two are compared. The
// encoding of a string is a function of the string alone, so the weight of a
// page with one value changed is the weight of the page with the value's
// weight swapped.
//
// Measured through the same encoding as the page rather than worked out from
// the string, since the encoding is several passes and each could write the
// same string at a different length (an invalid byte is six bytes the first
// time and three the next).
func valueSize(s string) int {
	return size(view.KeyValue{Pairs: []view.Pair{{Value: s}}})
}

// shrink returns v cut to encode within limit bytes, and false when v is of a
// shape that cannot be, or when nothing of it is left to show. n is what v
// weighs, which every caller has measured already.
func shrink(v view.View, n, limit int, narrow narrowing) (view.View, bool) {
	switch t := v.(type) {
	case view.Table:
		return shrinkTable(t, limit, narrow)
	case view.Text:
		return shrinkText(t, limit)
	case view.KeyValue:
		return shrinkPairs(t, limit, narrow)
	case view.Sections:
		return shrinkSections(t, n, limit, narrow)
	}
	return nil, false
}

// canBeCut reports whether shrink cuts views of v's shape, where there is room for
// any of one.
func canBeCut(v view.View) bool {
	switch v.(type) {
	case view.Table, view.Text, view.KeyValue, view.Sections:
		return true
	}
	return false
}

// largest is the greatest k in [0, n] for which fits(k) holds, given that
// fits only goes from true to false as k grows.
func largest(n int, fits func(k int) bool) int {
	return sort.Search(n, func(i int) bool { return !fits(i + 1) })
}

func shrinkTable(t view.Table, limit int, narrow narrowing) (view.View, bool) {
	k := largest(len(t.Rows), func(k int) bool { return size(cutRows(t, k, narrow)) <= limit })
	if k == 0 {
		return nil, false
	}
	return cutRows(t, k, narrow), true
}

// cutRows is t with k of its rows, the first or the newest, and the warning that says so.
func cutRows(t view.Table, k int, narrow narrowing) view.Table {
	rows, total := t.Rows, max(t.Total, len(t.Rows))
	out := t
	lo, hi := 0, k
	if t.Tail {
		lo, hi = len(rows)-k, len(rows)
	}
	out.Rows = rows[lo:hi]
	// The values are cut with the rows they stand beside. None is sent
	// (withoutValues), and the table stays what Table promises whoever
	// reads it next: one where every value is on its own row.
	if t.Values != nil {
		out.Values = t.Values[min(lo, len(t.Values)):min(hi, len(t.Values))]
	}
	out.Total = total
	// What a list says when it is empty is not true of one whose rows were cut.
	out.Empty = ""
	// A cursor names where the call the rows came from left off, which is
	// past the rows this cut dropped: handed on, it would send the next
	// call over them and nothing would say they were skipped. Without it
	// the way on is the lower limit the warning names, which brings the
	// whole page and its cursor within the budget. That the list went on past
	// those rows as well is still said, unless the total is one of all of them.
	out.More = t.More || t.Page != nil && t.Page.Next != "" && t.Total <= len(rows)
	atLeast := ""
	if out.More {
		atLeast = "at least "
	}
	out.Page = nil
	out.Warnings = append(append([]view.Error(nil), t.Warnings...), view.Error{
		Code: "core.mcp.result.cut",
		Message: fmt.Sprintf("showing %d of %s%d rows: the answer is too large for one tool result",
			k, atLeast, total),
		Hint: narrow(k),
	})
	return out
}

func shrinkText(t view.Text, limit int) (view.View, bool) {
	body, cut := t.Body, cutText
	if t.Syntax == "log" {
		cut = cutToEnd
	}
	with := func(n int) view.Text {
		out := t
		out.Body = cut(body, n)
		return out
	}
	// The escaped form is never shorter than the text, so nothing past limit
	// bytes can fit, and searching only that much keeps a megabyte of body from
	// being encoded again for each probe.
	n := largest(min(len(body), limit), func(n int) bool { return size(with(n)) <= limit })
	if n == 0 {
		return nil, false
	}
	return with(n), true
}

// cutText keeps the first n bytes of s up to a whole line where there is one
// in them, and ends on the line that says how much was left out.
func cutText(s string, n int) string {
	kept := s[:n]
	if i := strings.LastIndexByte(kept, '\n'); i > 0 {
		kept = kept[:i]
	}
	for kept != "" && !utf8.ValidString(kept) {
		kept = kept[:len(kept)-1]
	}
	return fmt.Sprintf("%s\n[cut: the first %d of %d bytes; narrow the call to see the rest]", kept, len(kept), len(s))
}

// cutToEnd is cutText for a log, which is read from its end as a table that is one is
// (view.Table.Tail): it keeps the last n bytes of s, from a whole line on where there is one in
// them, and opens on the line that says how much was left out.
func cutToEnd(s string, n int) string {
	kept := s[len(s)-n:]
	if i := strings.IndexByte(kept, '\n'); i >= 0 && i < len(kept)-1 {
		kept = kept[i+1:]
	}
	for kept != "" && !utf8.RuneStart(kept[0]) {
		kept = kept[1:]
	}
	return fmt.Sprintf("[cut: the last %d of %d bytes; narrow the call to see the rest]\n%s", len(kept), len(s), kept)
}

// shortestCut is the least of a value worth showing beside the line that says it
// was cut, which is about as long. A value given less room is sent as that it was
// cut and nothing of it.
const shortestCut = 64

// capped is s in at most about most bytes: whole where it is no longer, and otherwise
// its start with what was left out said, or that it was left out where that is all there
// is room for. It never weighs more than s, nor less for a greater most.
//
// A short value says that it was cut and not how long it was. That line is most of what
// the value weighs, so on a page of short ones cutting saved next to nothing, and few of
// the others stayed whole.
//
// **A value cut to nothing was sent as an empty one**, which is an answer: a page
// whose note was left out read as one whose note is blank, and beside a value that
// said it was cut nothing told the two apart.
func capped(s string, most int) string {
	if len(s) <= most {
		return s
	}
	var cut string
	switch {
	case most >= shortestCut:
		cut = cutText(s, most)
	case len(s) >= shortestCut:
		cut = fmt.Sprintf("[cut: all %d bytes]", len(s))
	default:
		cut = "[cut]"
	}
	if len(cut) < len(s) {
		return cut
	}
	return s
}

// lightestPair is the least a pair weighs, so a page of a budget holds no more than
// the budget over it.
const lightestPair = len(`{"key":"","value":""}`)

// shrinkPairs cuts the values longer than the page has room for, all to the same
// length: a response body is a pair beside a status and some headers, and the
// status is the part that must survive, and of two long ones neither is worth all
// of the room. The longest used to be cut to nothing before the next was touched,
// so a page of a hundred large fields arrived as one of them. The room that is left
// over goes to the first values it is enough for, one step of length each: values
// of one length are otherwise all whole or all cut, and a page a few bytes over
// would arrive with none of them.
//
// A page of so many values that it is over the budget with nothing of any long one is
// cut as a table is, to the first of its fields, and says how many there are.
//
// Each length it tries is measured by the values alone, against what the page
// weighs without them (valueSize), and given up at the first value over the budget.
// It used to encode the whole page for every cut it tried: a redis hash of a hundred
// large fields was minutes of CPU on the call. The cut is the one that would find,
// byte for byte, and TestACutIsTheSameCutHoweverCheaplyItIsFound holds it to that.
func shrinkPairs(kv view.KeyValue, limit int, narrow narrowing) (view.View, bool) {
	weights := valueWeights{pairs: kv.Pairs, nothing: valueSize(""), whole: map[int]int{}}
	out, room := kv, limit-size(unfilled(kv))
	if !weights.fit(len(kv.Pairs), 0, room) {
		first := func(k int) (view.KeyValue, int) {
			page := firstPairs(kv, k, narrow)
			return page, limit - size(unfilled(page))
		}
		k := largest(min(len(kv.Pairs), limit/lightestPair), func(k int) bool {
			_, room := first(k)
			return weights.fit(k, shortestCut, room)
		})
		if k == 0 {
			return nil, false
		}
		out, room = first(k)
	}
	// The escaped form is never shorter than the text, so no value longer than
	// limit is sent whole and no cut of one is longer.
	most := largest(limit, func(most int) bool { return weights.fit(len(out.Pairs), most, room) })
	for i := range out.Pairs {
		room -= weights.of(i, most)
	}
	out.Pairs = append([]view.Pair(nil), out.Pairs...)
	for i, p := range out.Pairs {
		length := most
		if more := weights.of(i, most+1) - weights.of(i, most); more <= room {
			length, room = most+1, room-more
		}
		out.Pairs[i].Value = capped(p.Value, length)
	}
	return out, true
}

// firstPairs is kv with the first k of its pairs, which says how many it had. A page
// of fields read as a whole one has no field that is not on it. The keys it says are
// masked are the ones it shows: a name it does not show is one too many, and takes the
// room of a field.
func firstPairs(kv view.KeyValue, k int, narrow narrowing) view.KeyValue {
	out := kv
	out.Pairs = kv.Pairs[:k]
	if len(kv.Redacted) > 0 {
		shown := make(map[string]bool, k)
		for _, p := range out.Pairs {
			shown[p.Key] = true
		}
		out.Redacted = nil
		for _, key := range kv.Redacted {
			if shown[key] {
				out.Redacted = append(out.Redacted, key)
			}
		}
	}
	out.Warnings = append(append([]view.Error(nil), kv.Warnings...), view.Error{
		Code: "core.mcp.result.cut",
		Message: fmt.Sprintf("showing the first %d of %d fields: the answer is too large for one tool result",
			k, len(kv.Pairs)),
		Hint: narrow(0),
	})
	return out
}

// unfilled is kv with none of its values.
func unfilled(kv view.KeyValue) view.KeyValue {
	kv.Pairs = append([]view.Pair(nil), kv.Pairs...)
	for i := range kv.Pairs {
		kv.Pairs[i].Value = ""
	}
	return kv
}

// valueWeights is what the values of pairs add to a page of them at the lengths they
// are cut to. A value sent whole is measured once.
type valueWeights struct {
	pairs   []view.Pair
	nothing int
	whole   map[int]int
}

// of is what the value of pair i adds in at most about most bytes.
func (w valueWeights) of(i, most int) int {
	value := w.pairs[i].Value
	short := capped(value, most)
	if len(short) < len(value) {
		return valueSize(short) - w.nothing
	}
	if _, measured := w.whole[i]; !measured {
		w.whole[i] = valueSize(value) - w.nothing
	}
	return w.whole[i]
}

// fit reports whether room holds the values of the first n pairs, each in at most
// about most bytes.
func (w valueWeights) fit(n, most, room int) bool {
	for i := 0; i < n && room >= 0; i++ {
		room -= w.of(i, most)
	}
	return room >= 0
}

// shrinkSections cuts the sections larger than the page has room for, all to the
// same weight, so that a page of two long lists shows some of each; a section that
// cannot be cut is left whole, and the room is what it leaves the others. A page
// with no room for the ones that can be cut is refused.
//
// A list whose first row alone is over its share is shown with no rows, saying how many
// there are: left whole it would take the room of every other section, and an agent
// would be refused a page for one long comment in it.
//
// The largest used to be cut by all the page was over, and given up as one that
// cannot be cut where that was more than it weighed: a page of two lists that were
// each over the budget was refused whole.
//
// total is what the page weighs. What each section weighs is measured once, and a
// section is cut again only when others turned out to have no room for any of them.
func shrinkSections(s view.Sections, total, limit int, narrow narrowing) (view.View, bool) {
	s.Items = append([]view.Section(nil), s.Items...)
	weights, stuck := make([]int, len(s.Items)), make([]bool, len(s.Items))
	around := total
	for i, it := range s.Items {
		weights[i], stuck[i] = size(it.View), !canBeCut(it.View)
		around -= weights[i]
	}
	for {
		items := append([]view.Section(nil), s.Items...)
		share := evenShare(weights, stuck, limit-around)
		if share <= 0 {
			return nil, false
		}
		again := false
		for i, it := range s.Items {
			if stuck[i] || weights[i] <= share {
				continue
			}
			cut, ok := shrink(it.View, weights[i], share, narrow)
			if !ok {
				again = true
				if t, list := it.View.(view.Table); list && len(t.Rows) > 0 {
					s.Items[i].View = cutRows(t, 0, narrow)
					weights[i] = size(s.Items[i].View)
				}
				stuck[i] = true
				continue
			}
			items[i].View = cut
		}
		if !again {
			s.Items = items
			return s, true
		}
	}
}

// evenShare is the most each of weights can weigh for all of them to weigh no more
// than room together, the ones that are stuck at what they weigh. Together they are
// over it as they are, so it is less than one of them, and 0 where the stuck ones
// alone leave no room.
func evenShare(weights []int, stuck []bool, room int) int {
	var free []int
	for i, w := range weights {
		if stuck[i] {
			room -= w
		} else {
			free = append(free, w)
		}
	}
	sort.Ints(free)
	for i, w := range free {
		if share := room / (len(free) - i); w > share {
			return max(share, 0)
		}
		room -= w
	}
	return 0
}
