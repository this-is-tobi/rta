package usage

import (
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/inorder"
)

// PricesChecked is the day the table below was last held against the vendors'
// pages. Every dollar figure rta shows is a list price at that date, and an
// estimate: it is not what a person with a discount, a credit or a plan that
// bills by something other than tokens was charged. Moving the table moves
// this date with it, so a figure never says it is newer than the page it came
// from.
const PricesChecked = "2026-12-22"

// Rates is what a model costs per million tokens of each kind.
type Rates struct {
	Input, Write5m, Write1h, Read, Output float64
}

// scaled is r with every price multiplied by f.
func (r Rates) scaled(f float64) Rates {
	return Rates{r.Input * f, r.Write5m * f, r.Write1h * f, r.Read * f, r.Output * f}
}

// Price is one row of the table: what Model cost from Since on, until a later
// row of the same model says otherwise.
//
// LongAbove is the prompt size past which a request is priced at Long instead
// (both zero when the vendor has no such column): the vendor prices the whole
// request at the higher rate, which is why a reader decides the tier from one
// call's prompt rather than from a total. FastInput and FastOutput are the
// prices of a call made in the vendor's fast mode, which replace Input and
// Output; PerSearch is what one web search costs on top of its tokens.
type Price struct {
	Model string
	Since time.Time
	Rates
	LongAbove             int64
	Long                  *Rates
	FastInput, FastOutput float64
	PerSearch             float64
}

// at is the rates a call of tier paid.
//
// Fast mode scales the cache prices by the factor it scales the input price
// by, since the vendor applies its cache multipliers on top of the fast input
// price. Geography multiplies every token price, the long ones too: it is a
// surcharge on the whole request.
func (e Price) at(tier string) Rates {
	var fast, long, us bool
	for _, flag := range strings.Split(tier, "+") {
		switch flag {
		case TierFast:
			fast = true
		case TierLong:
			long = true
		case TierUS:
			us = true
		}
	}
	r := e.Rates
	if long && e.Long != nil {
		r = *e.Long
	}
	if fast && e.FastInput > 0 && r.Input > 0 {
		f := e.FastInput / r.Input
		r = Rates{Input: e.FastInput, Write5m: r.Write5m * f, Write1h: r.Write1h * f, Read: r.Read * f, Output: e.FastOutput}
	}
	if us {
		r = r.scaled(1.1)
	}
	return r
}

const (
	// claudeSearch is what one web search costs on the Claude API, $10 for
	// 1,000. Web fetch has no charge of its own.
	claudeSearch = 0.01

	haikuLongAbove     = 100_000
	openAILongAbove    = 272_000
	geminiProLongAbove = 200_000
)

// geminiFlashFullPrice is the day Gemini 3.6 and 3.8 Flash leave their
// introductory price.
var geminiFlashFullPrice = time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)

// flat is a price list that has no cache-write price: a write costs what any
// input does. OpenAI's and Gemini's caches are filled implicitly, so a write
// is simply input, and only a read is cheaper.
func flat(input, cached, output float64) Rates {
	return Rates{input, input, input, cached, output}
}

func flatLong(input, cached, output float64) *Rates {
	r := flat(input, cached, output)
	return &r
}

// builtin is the table of list prices, in dollars per million tokens, as the
// vendors' pages state them on PricesChecked. It is data on purpose: a model
// that is not here is one rta cannot price, and hooks.prices is how a person
// adds it, so that a new model is never a code change.
//
// A model is named the way Canonical spells it. A model that left a vendor's
// API stays in, since a transcript, or a cloud that still serves it, can hold
// calls to it long after the page stops listing it.
var builtin = []Price{
	// Anthropic, platform.claude.com/docs/en/about-claude/pricing. The columns
	// are input, 5-minute write, 1-hour write, read, output. A cache read is
	// 0.025x the input price on Fable and Mythos 5.1 and 5.2, 0.05x on Opus and
	// Sonnet 5.5 and 5.6, and 0.1x on the rest.
	{Model: "claude-fable-5-2", Rates: Rates{8, 10, 16, 0.20, 40}, FastInput: 16, FastOutput: 80, PerSearch: claudeSearch},
	{Model: "claude-mythos-5-2", Rates: Rates{8, 10, 16, 0.20, 40}, FastInput: 16, FastOutput: 80, PerSearch: claudeSearch},
	{Model: "claude-fable-5-1", Rates: Rates{10, 12.50, 20, 0.25, 50}, PerSearch: claudeSearch},
	{Model: "claude-mythos-5-1", Rates: Rates{10, 12.50, 20, 0.25, 50}, PerSearch: claudeSearch},
	{Model: "claude-fable-5", Rates: Rates{10, 12.50, 20, 1, 50}, PerSearch: claudeSearch},
	{Model: "claude-mythos-5", Rates: Rates{10, 12.50, 20, 1, 50}, PerSearch: claudeSearch},
	{Model: "claude-opus-5-6", Rates: Rates{4, 5, 8, 0.20, 20}, FastInput: 8, FastOutput: 40, PerSearch: claudeSearch},
	{Model: "claude-opus-5-5", Rates: Rates{4, 5, 8, 0.20, 20}, FastInput: 8, FastOutput: 40, PerSearch: claudeSearch},
	{Model: "claude-opus-5", Rates: Rates{5, 6.25, 10, 0.50, 25}, FastInput: 10, FastOutput: 50, PerSearch: claudeSearch},
	{Model: "claude-opus-4-8", Rates: Rates{5, 6.25, 10, 0.50, 25}, PerSearch: claudeSearch},
	{Model: "claude-opus-4-7", Rates: Rates{5, 6.25, 10, 0.50, 25}, PerSearch: claudeSearch},
	{Model: "claude-opus-4-6", Rates: Rates{5, 6.25, 10, 0.50, 25}, PerSearch: claudeSearch},
	{Model: "claude-opus-4-5", Rates: Rates{5, 6.25, 10, 0.50, 25}, PerSearch: claudeSearch},
	{Model: "claude-opus-4-1", Rates: Rates{15, 18.75, 30, 1.50, 75}, PerSearch: claudeSearch},
	{Model: "claude-opus-4", Rates: Rates{15, 18.75, 30, 1.50, 75}, PerSearch: claudeSearch},
	{Model: "claude-sonnet-5-6", Rates: Rates{2, 2.50, 4, 0.10, 10}, PerSearch: claudeSearch},
	{Model: "claude-sonnet-5-5", Rates: Rates{2, 2.50, 4, 0.10, 10}, PerSearch: claudeSearch},
	{Model: "claude-sonnet-5", Rates: Rates{2, 2.50, 4, 0.20, 10}, PerSearch: claudeSearch},
	{Model: "claude-sonnet-4-6", Rates: Rates{3, 3.75, 6, 0.30, 15}, PerSearch: claudeSearch},
	{Model: "claude-sonnet-4-5", Rates: Rates{3, 3.75, 6, 0.30, 15}, PerSearch: claudeSearch},
	{Model: "claude-sonnet-4", Rates: Rates{3, 3.75, 6, 0.30, 15}, PerSearch: claudeSearch},
	{Model: "claude-haiku-5-5", Rates: Rates{0.10, 0.125, 0.20, 0.01, 0.50}, LongAbove: haikuLongAbove, Long: &Rates{0.50, 0.625, 1, 0.05, 2.50}, PerSearch: claudeSearch},
	{Model: "claude-haiku-4-5", Rates: Rates{1, 1.25, 2, 0.10, 5}, PerSearch: claudeSearch},

	// OpenAI, developers.openai.com/api/docs/pricing, standard processing. The
	// columns are input, cached input, output (see flat); where the page has a
	// long-context column, it applies to a request whose prompt is over 272,000
	// tokens, cached ones included.
	{Model: "gpt-6.3-astra", Rates: flat(8, 0.40, 40), LongAbove: openAILongAbove, Long: flatLong(16, 0.80, 60)},
	{Model: "gpt-6.2-astra", Rates: flat(8, 0.40, 40), LongAbove: openAILongAbove, Long: flatLong(16, 0.80, 60)},
	{Model: "gpt-6-astra", Rates: flat(10, 1, 50), LongAbove: openAILongAbove, Long: flatLong(20, 2, 75)},
	{Model: "gpt-6.2-sol", Rates: flat(2, 0.10, 10), LongAbove: openAILongAbove, Long: flatLong(4, 0.20, 15)},
	{Model: "gpt-6.1-sol", Rates: flat(2, 0.10, 10), LongAbove: openAILongAbove, Long: flatLong(4, 0.20, 15)},
	{Model: "gpt-6-sol", Rates: flat(2, 0.20, 10), LongAbove: openAILongAbove, Long: flatLong(4, 0.40, 15)},
	{Model: "gpt-6.1-terra", Rates: flat(1, 0.05, 5), LongAbove: openAILongAbove, Long: flatLong(2, 0.10, 7.50)},
	{Model: "gpt-6-luna", Rates: flat(0.10, 0.01, 0.50), LongAbove: openAILongAbove, Long: flatLong(0.20, 0.02, 0.75)},
	{Model: "gpt-5.6-sol", Rates: flat(5, 0.50, 30), LongAbove: openAILongAbove, Long: flatLong(10, 1, 45)},
	{Model: "gpt-5.6-terra", Rates: flat(2, 0.20, 12), LongAbove: openAILongAbove, Long: flatLong(4, 0.40, 18)},
	{Model: "gpt-5.6-luna", Rates: flat(0.20, 0.02, 1.20), LongAbove: openAILongAbove, Long: flatLong(0.40, 0.04, 1.80)},
	{Model: "gpt-5.5", Rates: flat(5, 0.50, 30), LongAbove: openAILongAbove, Long: flatLong(10, 1, 45)},
	{Model: "gpt-5.4", Rates: flat(2.50, 0.25, 15), LongAbove: openAILongAbove, Long: flatLong(5, 0.50, 22.50)},
	{Model: "gpt-5.4-mini", Rates: flat(0.75, 0.075, 4.50)},
	{Model: "gpt-5.4-nano", Rates: flat(0.20, 0.02, 1.25)},
	{Model: "gpt-5.2", Rates: flat(1.75, 0.175, 14)},
	{Model: "gpt-5.1", Rates: flat(1.25, 0.125, 10)},
	{Model: "gpt-5.3-codex", Rates: flat(1.75, 0.175, 14)},

	// Google, aistudio.google.com/docs/pricing (ai.google.dev redirects to it),
	// standard tier. Caching is implicit, so a write is input (see flat); from
	// 2027-01-12 the page adds a 1.25x write price on Gemini 4 that a caller can
	// opt out of, which is not here: it states no 1-hour price, and a figure
	// guessed would be one the page did not give.
	{Model: "gemini-4-carbon", Rates: flat(4, 0.20, 20)},
	{Model: "gemini-4-neon", Rates: flat(3, 0.15, 15)},
	{Model: "gemini-helium", Rates: flat(1.50, 0.075, 7.50)},
	{Model: "gemini-4-hydrogen", Rates: flat(1.50, 0.075, 7.50)},
	{Model: "gemini-3.1-pro-preview", Rates: flat(2, 0.20, 12), LongAbove: geminiProLongAbove, Long: flatLong(4, 0.40, 18)},
	{Model: "gemini-3.8-flash", Rates: flat(0.75, 0.075, 3.75)},
	{Model: "gemini-3.8-flash", Since: geminiFlashFullPrice, Rates: flat(1.50, 0.15, 7.50)},
	{Model: "gemini-3.6-flash", Rates: flat(0.75, 0.075, 3.75)},
	{Model: "gemini-3.6-flash", Since: geminiFlashFullPrice, Rates: flat(1.50, 0.15, 7.50)},
	{Model: "gemini-3-flash-preview", Rates: flat(0.50, 0.05, 3)},
	{Model: "gemini-3.5-flash-lite", Rates: flat(0.30, 0.03, 2.50)},
	{Model: "gemini-3.1-flash-lite", Rates: flat(0.25, 0.025, 1.50)},
	{Model: "gemini-2.5-flash-lite", Rates: flat(0.10, 0.01, 0.40)},
}

// byModel is the table by model, each model's rows oldest first.
var byModel = sync.OnceValue(func() map[string][]Price {
	m := make(map[string][]Price, len(builtin))
	for _, e := range builtin {
		m[e.Model] = append(m[e.Model], e)
	}
	for _, rows := range m {
		inorder.By(rows, func(a, b Price) int { return a.Since.Compare(b.Since) })
	}
	return m
})

// tableAt is the row of the table that priced model at the given time: the
// newest one that had begun by then.
func tableAt(model string, at time.Time) (Price, bool) {
	var found Price
	var ok bool
	for _, e := range byModel()[model] {
		if e.Since.After(at) {
			break
		}
		found, ok = e, true
	}
	return found, ok
}

// Canonical is the spelling a model is looked up by. Copilot CLI writes
// Claude's models with dots (claude-opus-5.5) where Claude Code writes them
// with dashes (claude-opus-5-5), and a vendor's API id can carry the day it
// was cut (claude-haiku-4-5-20251001): all of them are one price. Other
// vendors' ids are only lowercased and trimmed, since their dots are part of
// the name (gpt-6.1-sol).
func Canonical(model string) string {
	m := strings.ToLower(strings.TrimSpace(model))
	if !strings.HasPrefix(m, "claude-") {
		return m
	}
	m = strings.ReplaceAll(m, ".", "-")
	if n := len(m); n > 9 && m[n-9] == '-' && isDigits(m[n-8:]) {
		m = m[:n-9]
	}
	return m
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}

// LongAbove is the prompt size past which the table prices model at its long
// rate, 0 for a model with none. The readers ask it as they read a call, since
// what makes a call long is that one call's prompt, which a total cannot say
// afterwards.
func LongAbove(model string) int64 {
	rows := byModel()[Canonical(model)]
	if len(rows) == 0 {
		return 0
	}
	return rows[len(rows)-1].LongAbove
}

// The figures an override can state, so that one it does not state is told
// from one it states as 0.
type figure uint8

const (
	figInput figure = 1 << iota
	figWrite5m
	figWrite1h
	figRead
	figOutput
)

// stated is the price a person gave a model, and which of its figures they
// gave or that were filled in from another.
type stated struct {
	Rates
	known figure
}

// statedFrom reads a hooks.prices entry. A cache price left out is filled the
// way a vendor with no separate cache price bills it, from the input price: a
// write costs input, and so does a read. A 1-hour write left out costs what
// the 5-minute one does. What cannot be filled from anything stays unknown,
// and is not a price of 0.
func statedFrom(p config.Price) stated {
	var s stated
	take := func(dst *float64, bit figure, v *float64) bool {
		if v == nil {
			return false
		}
		*dst = *v
		s.known |= bit
		return true
	}
	fill := func(dst *float64, bit figure, from float64, fromBit figure) {
		if s.known&fromBit != 0 {
			*dst = from
			s.known |= bit
		}
	}
	take(&s.Input, figInput, p.Input)
	take(&s.Output, figOutput, p.Output)
	if !take(&s.Read, figRead, p.CacheRead) {
		fill(&s.Read, figRead, s.Input, figInput)
	}
	if !take(&s.Write5m, figWrite5m, p.CacheWrite) {
		fill(&s.Write5m, figWrite5m, s.Input, figInput)
	}
	if !take(&s.Write1h, figWrite1h, p.CacheWrite1h) {
		fill(&s.Write1h, figWrite1h, s.Write5m, figWrite5m)
	}
	return s
}

// lacks says c holds tokens of a kind s states no price for.
func (s stated) lacks(c Counts) bool {
	var need figure
	for _, n := range [...]struct {
		tokens int64
		bit    figure
	}{
		{c.Input, figInput}, {c.Write5m, figWrite5m}, {c.Write1h, figWrite1h},
		{c.Read, figRead}, {c.Output, figOutput},
	} {
		if n.tokens > 0 {
			need |= n.bit
		}
	}
	return need&^s.known != 0
}

// Prices turns what a model spent into dollars: rta's table, and what a
// person's hooks.prices says in its place. The zero value prices from the
// table alone.
type Prices struct {
	exact map[string]stated
	// canon holds the same entries by Canonical, so that an entry written
	// claude-opus-5.5 finds a call that says claude-opus-5-5 and the other way
	// round: a person writes the model the way the vendor's page does, and the
	// CLI writes it the way it likes. Where two entries spell one model, the
	// first in sorted order is the one found, so the answer does not move
	// between runs.
	canon map[string]stated
}

// NewPrices is the table with over laid on it. An entry replaces the table's
// whole row for its model, for any provider, and is the only price an own-key
// call has: it is taken as stated, with no tier applied to it, since a person
// who wrote what they pay did not write what a vendor's fast mode or region
// would add.
func NewPrices(over map[string]config.Price) Prices {
	var p Prices
	if len(over) == 0 {
		return p
	}
	p.exact = make(map[string]stated, len(over))
	p.canon = make(map[string]stated, len(over))
	for _, model := range slices.Sorted(maps.Keys(over)) {
		s := statedFrom(over[model])
		p.exact[model] = s
		if _, taken := p.canon[Canonical(model)]; !taken {
			p.canon[Canonical(model)] = s
		}
	}
	return p
}

// override is the entry for model: the one that names it as the CLI wrote it,
// else the one that names it by Canonical.
func (p Prices) override(model string) (stated, bool) {
	if s, ok := p.exact[model]; ok {
		return s, true
	}
	s, ok := p.canon[Canonical(model)]
	return s, ok
}

// Overrides says whether hooks.prices names model, as the CLI wrote it or by
// Canonical: a call it cannot price then lacks a figure there, not a row in
// rta's table.
func (p Prices) Overrides(model string) bool {
	_, ok := p.override(model)
	return ok
}

// Where a cost's figures came from. Applied.Source is shown beside a dollar
// figure, so it says what the figure is an estimate from.
const (
	sourceOverride = "your hooks.prices"
	sourceOwn      = "the CLI's own figure"
)

// Applied says which prices a cost was worked out from.
type Applied struct {
	Source string
	// Rates are the prices the call paid, after its tier.
	Rates Rates
}

// Cost is what c spent, in dollars, for the calls of k at the time at, and
// which prices it was worked out from. It is not ok when c holds something to
// price and no price is known: the model is not in the table, the call went
// on the person's own key (the table says what a vendor charges for its own
// API, never what somebody else's does), or an override leaves out a figure
// the tokens need.
//
// **A figure of the CLI's own (OwnUSD) comes before the table.** It is what
// the CLI says the calls cost, which the table only estimates from their
// tokens, and Antigravity reports one for models the table has a price for
// too. A price the person states in hooks.prices comes before both: it is
// theirs to say what a model costs them. An hour with tokens and no figure
// of its own is priced from the table as any other.
//
// Reasoning is never added: it is a part of Output already. A c that holds
// no tokens, no searches and no figure of the CLI's own costs 0 and is ok,
// since there is nothing to price: Copilot's credit rows are such, with no
// model and only credits.
func (p Prices) Cost(k Key, at time.Time, c Counts) (usd float64, applied Applied, ok bool) {
	priceable := c.Tokens() > 0 || c.Searches > 0
	if !priceable && c.OwnUSD <= 0 {
		return 0, Applied{}, true
	}
	if _, stated := p.override(k.Model); c.OwnUSD > 0 && (!stated || !priceable) {
		return c.OwnUSD, Applied{Source: sourceOwn}, true
	}
	if cost, from, found := p.price(k, at, c); found {
		return cost, from, true
	}
	if c.OwnUSD > 0 {
		return c.OwnUSD, Applied{Source: sourceOwn}, true
	}
	return 0, Applied{}, false
}

// price is c worked out from an override, else from the table.
func (p Prices) price(k Key, at time.Time, c Counts) (float64, Applied, bool) {
	if s, ok := p.override(k.Model); ok {
		if s.lacks(c) {
			return 0, Applied{}, false
		}
		return spend(s.Rates, 0, c), Applied{Source: sourceOverride, Rates: s.Rates}, true
	}
	if k.Provider == ProviderOwnKey {
		return 0, Applied{}, false
	}
	e, ok := tableAt(Canonical(k.Model), at)
	if !ok {
		return 0, Applied{}, false
	}
	r := e.at(k.Tier)
	return spend(r, e.PerSearch, c), Applied{Source: "rta's table, checked " + PricesChecked, Rates: r}, true
}

// spend is the dollars of c at r per million tokens, and perSearch each.
func spend(r Rates, perSearch float64, c Counts) float64 {
	tokens := float64(c.Input)*r.Input + float64(c.Write5m)*r.Write5m + float64(c.Write1h)*r.Write1h +
		float64(c.Read)*r.Read + float64(c.Output)*r.Output
	return tokens/1e6 + perSearch*float64(c.Searches)
}
