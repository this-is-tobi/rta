package agent

import (
	"cmp"
	"slices"
	"strconv"

	"github.com/this-is-tobi/rta/internal/inorder"
	"github.com/this-is-tobi/rta/internal/usage"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// splitSection is what the cost of rows went on, cut five ways: which project the calls were
// made in, who made them, how large their prompts were, what kind of token they were for, and
// what had them sent (causeCut). Spend says what each model cost; this says why, in the terms
// a person can do something about: fewer agents or a cheaper model for them, a conversation
// started again before it has grown long, or before a break. The projects stand first, by the
// names --project takes, which narrows the page to one.
//
// **Each cut adds up to the whole, and the cuts are never added to each other.** An agent's
// call with a long prompt is in a part of each. They stand in one table under a column that
// says which cut a row is of, and the shares of one cut come to 100.
//
// The whole is Spend's total: a model that table shows "—" for is out of both (pricedRows). A
// cut with nothing known of any call is left out, as is the one by project where there is only
// one, and with none left, or nothing spent, there is no section.
func splitSection(fig spendFigures, rows []usage.Row, detail bool) (view.Section, bool) {
	rows, without := pricedRows(fig, rows, detail)
	var total float64
	var callers, prompts, kinds splitCut
	causes := newCauseCut()
	projects := map[string]splitPart{}
	callers.parts = []splitPart{{word: usage.CallerSession, name: "the session itself"}, {word: usage.CallerSubagent, name: "subagents"}}
	for _, size := range []string{usage.PromptTo100K, usage.PromptTo200K, usage.PromptTo500K, usage.PromptOver500K} {
		prompts.parts = append(prompts.parts, splitPart{word: size, name: size + " tokens"})
	}
	for _, kind := range []string{"input", "cache write", "cache read", "output", "web searches"} {
		kinds.parts = append(kinds.parts, splitPart{word: kind, name: kind})
	}
	for _, r := range rows {
		usd, applied, priced := fig.prices.Cost(r.Key, r.Hour, r.Counts)
		if !priced {
			continue
		}
		total += usd
		in := projects[projectName(r.Project)]
		in.calls, in.tokens, in.usd = in.calls+r.Calls, in.tokens+r.Tokens(), in.usd+usd
		projects[projectName(r.Project)] = in
		callers.add(r.Caller, r.Calls, r.Tokens(), usd)
		prompts.add(r.Prompt, r.Calls, r.Tokens(), usd)
		// A figure of the CLI's own is of the calls and not of their tokens.
		if applied.Rates == (usage.Rates{}) {
			kinds.add("", 0, r.Tokens(), usd)
			causes.add("", 0, r.Tokens(), usd)
			continue
		}
		causes.addRow(r, usd, applied.Rates)
		left := usd
		for _, k := range []struct {
			name   string
			tokens int64
			atRate float64
		}{
			{"input", r.Input, float64(r.Input) * applied.Rates.Input},
			{"cache write", r.Write5m + r.Write1h, float64(r.Write5m)*applied.Rates.Write5m + float64(r.Write1h)*applied.Rates.Write1h},
			{"cache read", r.Read, float64(r.Read) * applied.Rates.Read},
			{"output", r.Output, float64(r.Output) * applied.Rates.Output},
		} {
			kinds.add(k.name, 0, k.tokens, k.atRate/1e6)
			left -= k.atRate / 1e6
		}
		// What a cost holds beside its tokens is its searches.
		if r.Searches > 0 {
			kinds.add("web searches", 0, 0, max(0, left))
		}
	}
	if total <= 0 {
		return view.Section{}, false
	}
	tbl := view.Table{Columns: []view.Column{
		{Name: "By"},
		{Name: "Part"},
		{Name: "Calls", Kind: view.KindNumber, Priority: 1},
		{Name: "Tokens", Kind: view.KindNumber, Priority: 2},
		{Name: "Cost", Kind: view.KindNumber},
		// A percentage and not a usage: nothing is filling up, and agents taking
		// four fifths of a cost is no fault for a page to paint red.
		{Name: "Share", Kind: view.KindPercent},
	}}
	title := "What it went on — by "
	byProject := projectCut(projects).known()
	if len(byProject) > 1 {
		title += "project, "
	} else {
		byProject = nil
	}
	title += "caller, size of prompt"
	byCause := causes.known()
	if len(byCause) > 0 {
		title += ", kind of token and cause"
	} else {
		title += " and kind of token"
	}
	for _, cut := range []struct {
		by    string
		parts []splitPart
	}{{"project", byProject}, {"caller", callers.known()}, {"prompt", prompts.known()}, {"tokens", kinds.known()}, {"cause", byCause}} {
		for _, p := range cut.parts {
			// A kind of token is in every call and has none of its own, and a
			// search has no tokens.
			calls, spent := view.Plain("—"), view.Plain("—")
			if p.calls > 0 {
				calls = view.Number(thousands(p.calls), float64(p.calls))
			}
			if p.tokens > 0 {
				spent = tokenCell(p.tokens)
			}
			tbl.Add(view.Plain(cut.by), view.Plain(p.name), calls, spent, view.Number(dollars(p.usd), p.usd), shareCell(p.usd, total))
		}
	}
	tbl.Total = len(tbl.Rows)
	if len(tbl.Rows) == 0 {
		return view.Section{}, false
	}
	return view.Section{ID: "split", Title: title + withoutPrice(without), View: tbl}, true
}

// splitPart is one part of a cut of the cost: the tally's word for it, the page's, and what
// its calls came to.
type splitPart struct {
	word, name    string
	calls, tokens int64
	usd           float64
}

// splitCut is one way of cutting the cost: its parts in the order they are shown, which is not
// by cost but for the projects, so that a part keeps its place from one look at the page to the
// next; and what is left of it, whose calls say nothing of it. A CLI does not write it or hands its cost over
// whole, or the calls were counted before rta kept it.
type splitCut struct {
	parts []splitPart
	rest  splitPart
}

// projectsShown is how many projects are named before the rest of them are one row.
const projectsShown = 5

// projectCut is the cost by project, the dearest first: the names are not known beforehand, so
// there is no order for them to keep, and which one it went to is what the cut is read for. What
// the first few leave is one row, in detail too, where Spend names each of them, unless that is a
// single project, whose name takes no more room.
func projectCut(by map[string]splitPart) *splitCut {
	c := &splitCut{rest: by[""]}
	for name, p := range by {
		if name != "" {
			p.name = name
			c.parts = append(c.parts, p)
		}
	}
	inorder.By(c.parts, func(a, b splitPart) int {
		return cmp.Or(cmp.Compare(b.usd, a.usd), cmp.Compare(a.name, b.name))
	})
	if len(c.parts) <= projectsShown+1 {
		return c
	}
	others := splitPart{name: strconv.Itoa(len(c.parts)-projectsShown) + " others"}
	for _, p := range c.parts[projectsShown:] {
		others.calls, others.tokens, others.usd = others.calls+p.calls, others.tokens+p.tokens, others.usd+p.usd
	}
	c.parts = append(c.parts[:projectsShown], others)
	return c
}

// add counts calls to the part the tally's word names. A word there is no part for, written by
// another version of rta, says nothing to this one.
func (c *splitCut) add(word string, calls, tokens int64, usd float64) {
	p := &c.rest
	if i := slices.IndexFunc(c.parts, func(p splitPart) bool { return p.word == word }); i >= 0 {
		p = &c.parts[i]
	}
	p.calls += calls
	p.tokens += tokens
	p.usd += usd
}

// known are the parts that hold something, none when all of it is not recorded.
func (c *splitCut) known() []splitPart {
	empty := func(p splitPart) bool { return p.calls == 0 && p.tokens == 0 && p.usd == 0 }
	parts := slices.DeleteFunc(slices.Clone(c.parts), empty)
	if len(parts) > 0 && !empty(c.rest) {
		rest := c.rest
		rest.name = "not recorded"
		parts = append(parts, rest)
	}
	return parts
}

// shareCell is how much of total usd is, in percent.
func shareCell(usd, total float64) view.Cell {
	share := usd / total * 100
	text := percent(share)
	if text == "0%" && usd > 0 {
		text = "<1%"
	}
	return view.Number(text, share)
}

// pricedRows are the rows the Spend total adds up, and the models it leaves out, sorted: a
// group the table shows "—" for is out of its total, and out of what is drawn beside it too,
// or a chart that summed above "at least $X" would say two things.
func pricedRows(fig spendFigures, rows []usage.Row, detail bool) (priced []usage.Row, without []string) {
	group := spendGroup(detail)
	unpriced := map[usage.Key]bool{}
	for _, s := range spendRows(rows, fig.prices, group) {
		if !s.Priced {
			unpriced[s.Key] = true
			without = append(without, s.Model)
		}
	}
	for _, r := range rows {
		if holdsSpend(r.Counts) && !unpriced[group(r.Key)] {
			priced = append(priced, r)
		}
	}
	slices.Sort(without)
	return priced, slices.Compact(without)
}

// withoutPrice ends the title of what is drawn from pricedRows with the models it left out,
// since a day spent on a model with no price is drawn as a day nothing was spent on.
func withoutPrice(models []string) string {
	switch len(models) {
	case 0:
		return ""
	case 1:
		return ", without " + cmp.Or(models[0], "a model") + ", which has no price"
	}
	return ", without " + format.CountOf(len(models), "model") + " that have no price"
}
