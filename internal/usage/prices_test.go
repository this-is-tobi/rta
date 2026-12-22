package usage

import (
	"math"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/config"
)

const million = 1_000_000

func fig(v float64) *float64 { return &v }

func near(t *testing.T, what string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-9 {
		t.Errorf("%s = %v, want %v", what, got, want)
	}
}

// priceOf prices counts for a model on the plan, now, from the table alone.
func priceOf(t *testing.T, model, tier string, c Counts) float64 {
	t.Helper()
	usd, _, ok := NewPrices(nil).Cost(Key{Model: model, Tier: tier}, time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC), c)
	if !ok {
		t.Fatalf("%s has no price", model)
	}
	return usd
}

func TestClaudePricesMatchTheVendorsTable(t *testing.T) {
	for model, want := range map[string]Rates{
		"claude-opus-5-6":   {4, 5, 8, 0.20, 20},
		"claude-opus-5-5":   {4, 5, 8, 0.20, 20},
		"claude-sonnet-5-6": {2, 2.50, 4, 0.10, 10},
		"claude-sonnet-5-5": {2, 2.50, 4, 0.10, 10},
	} {
		near(t, model+" input", priceOf(t, model, "", Counts{Input: million}), want.Input)
		near(t, model+" 5m write", priceOf(t, model, "", Counts{Write5m: million}), want.Write5m)
		near(t, model+" 1h write", priceOf(t, model, "", Counts{Write1h: million}), want.Write1h)
		near(t, model+" read", priceOf(t, model, "", Counts{Read: million}), want.Read)
		near(t, model+" output", priceOf(t, model, "", Counts{Output: million}), want.Output)
	}
}

// The vendor states how a cache is priced against the input price rather
// than listing three more numbers per model, so the table is held to that
// statement: a figure typed wrong on one row would not match its multiplier.
func TestEveryClaudeRowFollowsTheVendorsCacheMultipliers(t *testing.T) {
	read := func(model string) float64 {
		switch model {
		case "claude-fable-5-2", "claude-mythos-5-2", "claude-fable-5-1", "claude-mythos-5-1":
			return 0.025
		case "claude-opus-5-6", "claude-opus-5-5", "claude-sonnet-5-6", "claude-sonnet-5-5":
			return 0.05
		}
		return 0.1
	}
	seen := 0
	for _, e := range builtin {
		if !strings.HasPrefix(e.Model, "claude-") {
			continue
		}
		seen++
		rows := map[string]Rates{e.Model: e.Rates}
		if e.Long != nil {
			rows[e.Model+" long"] = *e.Long
		}
		for name, r := range rows {
			near(t, name+" 5m write", r.Write5m, 1.25*r.Input)
			near(t, name+" 1h write", r.Write1h, 2*r.Input)
			near(t, name+" read", r.Read, read(e.Model)*r.Input)
		}
		near(t, e.Model+" per search", e.PerSearch, 0.01)
	}
	if seen != 23 {
		t.Errorf("%d Claude rows, want the 23 the vendor lists", seen)
	}
}

func TestCopilotsSpellingFindsTheSamePrice(t *testing.T) {
	for in, want := range map[string]string{
		"claude-opus-5.5":           "claude-opus-5-5",
		"claude-haiku-4-5-20251001": "claude-haiku-4-5",
		"gpt-6.1-sol":               "gpt-6.1-sol",
		"  Claude-Sonnet-4.6 ":      "claude-sonnet-4-6",
		"claude-opus-4-20250514":    "claude-opus-4",
		"gemini-3.1-pro-preview":    "gemini-3.1-pro-preview",
		"mirai/code":                "mirai/code",
		"claude-opus-5-5-2025":      "claude-opus-5-5-2025",
	} {
		if got := Canonical(in); got != want {
			t.Errorf("Canonical(%q) = %q, want %q", in, got, want)
		}
	}
	c := Counts{Input: million, Output: million}
	near(t, "dotted spelling", priceOf(t, "claude-opus-5.5", "", c), priceOf(t, "claude-opus-5-5", "", c))
	near(t, "dated id", priceOf(t, "claude-haiku-4-5-20251001", "", c), priceOf(t, "claude-haiku-4-5", "", c))
}

func TestHaikuAboveItsThresholdIsPricedLong(t *testing.T) {
	near(t, "standard", priceOf(t, "claude-haiku-5-5", "", Counts{Input: million}), 0.10)
	near(t, "long input", priceOf(t, "claude-haiku-5-5", TierLong, Counts{Input: million}), 0.50)
	near(t, "long output", priceOf(t, "claude-haiku-5-5", TierLong, Counts{Output: million}), 2.50)
	near(t, "long read", priceOf(t, "claude-haiku-5-5", TierLong, Counts{Read: million}), 0.05)
	if got := LongAbove("claude-haiku-5-5"); got != 100000 {
		t.Errorf("LongAbove(claude-haiku-5-5) = %d, want 100000", got)
	}
}

func TestLongAboveIsTheVendorsThresholdByModel(t *testing.T) {
	for model, want := range map[string]int64{
		"claude-haiku-5.5":       100000,
		"gpt-6.3-astra":          272000,
		"gpt-5.4":                272000,
		"gpt-5.4-mini":           0,
		"gemini-3.1-pro-preview": 200000,
		"claude-opus-5-5":        0,
		"made-up-1":              0,
		"":                       0,
	} {
		if got := LongAbove(model); got != want {
			t.Errorf("LongAbove(%q) = %d, want %d", model, got, want)
		}
	}
}

func TestFastAndUSMultiply(t *testing.T) {
	near(t, "fast output", priceOf(t, "claude-opus-5-5", TierFast, Counts{Output: million}), 40)
	near(t, "fast output on 5.6", priceOf(t, "claude-opus-5-6", TierFast, Counts{Output: million}), 40)
	near(t, "fast input on 5.6", priceOf(t, "claude-opus-5-6", TierFast, Counts{Input: million}), 8)
	near(t, "fast input", priceOf(t, "claude-opus-5-5", TierFast, Counts{Input: million}), 8)
	near(t, "fast 5m write follows the input price", priceOf(t, "claude-opus-5-5", TierFast, Counts{Write5m: million}), 10)
	near(t, "fast 1h write", priceOf(t, "claude-opus-5-5", TierFast, Counts{Write1h: million}), 16)
	near(t, "fast read", priceOf(t, "claude-opus-5-5", TierFast, Counts{Read: million}), 0.40)
	near(t, "us input", priceOf(t, "claude-opus-5-5", TierUS, Counts{Input: million}), 4.40)
	near(t, "us output", priceOf(t, "claude-opus-5-5", TierUS, Counts{Output: million}), 22)
	near(t, "fast and us", priceOf(t, "claude-opus-5-5", JoinTier(TierFast, TierUS), Counts{Input: million}), 8.80)
	near(t, "fast on a model with no fast price", priceOf(t, "claude-opus-4-8", TierFast, Counts{Input: million}), 5)
	near(t, "us on the long rate", priceOf(t, "claude-haiku-5-5", JoinTier(TierLong, TierUS), Counts{Input: million}), 0.55)
}

func TestAPriceThatChangesOnADateAppliesByHour(t *testing.T) {
	p := NewPrices(nil)
	k := Key{Model: "gemini-3.8-flash"}
	c := Counts{Input: million}
	for _, tc := range []struct {
		at   time.Time
		want float64
	}{
		{time.Date(2026, 12, 31, 23, 0, 0, 0, time.UTC), 0.75},
		{time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC), 1.50},
		{time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), 0.75},
	} {
		usd, _, ok := p.Cost(k, tc.at, c)
		if !ok {
			t.Fatalf("no price at %s", tc.at)
		}
		near(t, tc.at.Format(time.RFC3339), usd, tc.want)
	}
}

func TestAnOwnKeyCallIsNotPricedFromTheTable(t *testing.T) {
	at := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	k := Key{Model: "claude-opus-5-5", Provider: ProviderOwnKey}
	c := Counts{Input: million}
	if _, _, ok := NewPrices(nil).Cost(k, at, c); ok {
		t.Fatal("an own-key call was priced from the table")
	}
	usd, applied, ok := NewPrices(map[string]config.Price{"claude-opus-5-5": {Input: fig(1)}}).Cost(k, at, c)
	if !ok {
		t.Fatal("an own-key call with its own price has no price")
	}
	near(t, "own-key cost", usd, 1)
	if applied.Source != "your hooks.prices" {
		t.Errorf("source = %q", applied.Source)
	}
}

// A Codex call through a provider of the person's own has a public model's
// name and still no price from the table: the provider, not the name, says
// whose bill it is.
func TestACodexCallOnAnotherProviderHasNoTablePrice(t *testing.T) {
	path := writeLines(t,
		`{"timestamp":"2026-12-20T10:00:00.000Z","type":"session_meta","payload":{"id":"s-1","cwd":"/work/x","model_provider":"corp"}}`+"\n",
		codexTurn("2026-12-20T10:00:01.000Z", "gpt-6.1-sol"),
		codexCount("2026-12-20T10:00:05.000Z", [4]int64{100, 0, 10, 0}, [4]int64{100, 0, 10, 0}),
	)
	var r recorder
	readAll(t, codexReader{}, path, &File{}, r.sink(nil))
	if len(r.adds) != 1 {
		t.Fatalf("rows %+v, want one", r.adds)
	}
	a := r.adds[0]
	if _, _, ok := NewPrices(nil).Cost(a.k, a.at, a.c); ok {
		t.Fatalf("a call through the person's own provider was priced from the table: %+v", a.k)
	}
	a.k.Provider = ""
	if _, _, ok := NewPrices(nil).Cost(a.k, a.at, a.c); !ok {
		t.Fatalf("the same call through OpenAI has no price either, so this tests nothing: %+v", a.k)
	}
}

func TestAnOverrideFillsCacheFromInput(t *testing.T) {
	p := NewPrices(map[string]config.Price{"mirai/code": {Input: fig(0.2), Output: fig(0.8)}})
	k := Key{Model: "mirai/code", Provider: ProviderOwnKey}
	at := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name   string
		counts Counts
		want   float64
	}{
		{"read", Counts{Read: million}, 0.20},
		{"5m write", Counts{Write5m: million}, 0.20},
		{"1h write", Counts{Write1h: million}, 0.20},
		{"output", Counts{Output: million}, 0.80},
	} {
		usd, _, ok := p.Cost(k, at, tc.counts)
		if !ok {
			t.Fatalf("%s: no price", tc.name)
		}
		near(t, tc.name, usd, tc.want)
	}
}

func TestAnOverridesCacheWriteFillsTheHourOneToo(t *testing.T) {
	p := NewPrices(map[string]config.Price{"mirai/code": {Input: fig(1), Output: fig(2), CacheWrite: fig(1.5), CacheRead: fig(0)}})
	at := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	for name, tc := range map[string]struct {
		counts Counts
		want   float64
	}{
		"5m write": {Counts{Write5m: million}, 1.5},
		"1h write": {Counts{Write1h: million}, 1.5},
		"read":     {Counts{Read: million}, 0},
	} {
		usd, _, ok := p.Cost(Key{Model: "mirai/code"}, at, tc.counts)
		if !ok {
			t.Fatalf("%s: no price", name)
		}
		near(t, name, usd, tc.want)
	}
}

func TestAnOverrideIsTakenAsStatedWhateverTheTier(t *testing.T) {
	p := NewPrices(map[string]config.Price{"claude-opus-5-5": {Input: fig(3), Output: fig(9)}})
	usd, _, ok := p.Cost(Key{Model: "claude-opus-5-5", Tier: JoinTier(TierFast, TierUS)}, time.Now(), Counts{Input: million})
	if !ok {
		t.Fatal("no price")
	}
	near(t, "tiered override", usd, 3)
}

func TestAnOverrideNamedByTheRawModelWinsOverTheCanonicalOne(t *testing.T) {
	at := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	p := NewPrices(map[string]config.Price{
		"claude-opus-5.5": {Input: fig(7)},
		"claude-opus-5-5": {Input: fig(6)},
	})
	for model, want := range map[string]float64{
		"claude-opus-5.5": 7,
		"claude-opus-5-5": 6,
	} {
		usd, applied, ok := p.Cost(Key{Model: model}, at, Counts{Input: million})
		if !ok {
			t.Fatalf("%s: no price", model)
		}
		near(t, model, usd, want)
		if applied.Source != "your hooks.prices" {
			t.Errorf("%s: source = %q", model, applied.Source)
		}
	}
}

func TestAnOverrideAppliesWhicheverWayTheModelIsSpelled(t *testing.T) {
	at := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	p := NewPrices(map[string]config.Price{"Claude-Opus-5.5": {Input: fig(6)}})
	for _, model := range []string{"claude-opus-5-5", "claude-opus-5.5", "claude-opus-5-5-20260101"} {
		usd, _, ok := p.Cost(Key{Model: model}, at, Counts{Input: million})
		if !ok {
			t.Fatalf("%s: no price", model)
		}
		near(t, model, usd, 6)
	}
}

func TestAnOverrideThatLeavesOutAFigureTheCallsNeedHasNoPrice(t *testing.T) {
	at := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	p := NewPrices(map[string]config.Price{"mirai/code": {Output: fig(5)}})
	k := Key{Model: "mirai/code"}
	usd, _, ok := p.Cost(k, at, Counts{Output: million})
	if !ok {
		t.Fatal("an output-only call has no price from an output price")
	}
	near(t, "output", usd, 5)
	for name, c := range map[string]Counts{
		"input": {Input: 10},
		"read":  {Read: 10},
		"mixed": {Input: 10, Output: million},
	} {
		if _, _, ok := p.Cost(k, at, c); ok {
			t.Errorf("%s was priced as though the missing figure were 0", name)
		}
	}
}

func TestReasoningIsNeverAddedToOutput(t *testing.T) {
	near(t, "output once", priceOf(t, "claude-opus-5-5", "", Counts{Output: million, Reasoning: million}), 20)
}

func TestASearchIsPricedPerSearch(t *testing.T) {
	near(t, "100 searches", priceOf(t, "claude-sonnet-5-5", "", Counts{Searches: 100}), 1)
	near(t, "tokens and searches", priceOf(t, "claude-sonnet-5-5", "", Counts{Input: million, Searches: 50}), 2.5)
}

func TestAnUnknownModelHasNoPrice(t *testing.T) {
	at := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	for _, model := range []string{"made-up-1", "claude-opus-9", ""} {
		if _, _, ok := NewPrices(nil).Cost(Key{Model: model}, at, Counts{Input: million}); ok {
			t.Errorf("%q has a price", model)
		}
	}
}

// Copilot's credit rows carry a model of "" and only credits: they hold no
// tokens to price, and saying they have "no price" would flag every one.
func TestACountsOfNothingCostsNothing(t *testing.T) {
	at := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	for name, k := range map[string]Key{
		"credit row":    {CLI: "copilot"},
		"unknown model": {Model: "made-up-1"},
		"own key":       {Model: "mirai/code", Provider: ProviderOwnKey},
	} {
		usd, applied, ok := NewPrices(nil).Cost(k, at, Counts{Calls: 1, NanoAIU: 5e9, Premium: 0.33, Reasoning: 10})
		if !ok || usd != 0 {
			t.Errorf("%s: cost = %v, ok = %v, want 0 and ok", name, usd, ok)
		}
		if applied != (Applied{}) {
			t.Errorf("%s: applied = %+v, want nothing", name, applied)
		}
	}
}

func TestAnOwnFigureIsTheCostOfAModelWithNoPrice(t *testing.T) {
	at := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	p := NewPrices(nil)
	usd, applied, ok := p.Cost(Key{CLI: "antigravity", Model: "made-up-1"}, at, Counts{Calls: 3, Input: 5000, OwnUSD: 0.37})
	if !ok {
		t.Fatal("the CLI's own figure was not used")
	}
	near(t, "own figure", usd, 0.37)
	if applied.Source == "" || strings.Contains(applied.Source, "table") || strings.Contains(applied.Source, "hooks.prices") {
		t.Errorf("source = %q, want the CLI's own figure named", applied.Source)
	}
	usd, _, ok = p.Cost(Key{CLI: "antigravity", Model: "gemini-4-carbon"}, at, Counts{Calls: 1, OwnUSD: 0.12})
	if !ok {
		t.Fatal("a row of only the CLI's own figure was not used")
	}
	near(t, "own figure on a priced model with no tokens", usd, 0.12)
}

// **The CLI's own figure comes before the table's.** It is what the CLI
// says its calls cost, which the table can only estimate from the tokens:
// Antigravity reports one for a model rta's table has a price for too, and
// the two would disagree for every request it priced its own way. A price
// the person states for the model is theirs to say, and comes before both.
func TestAnOwnFigureComesBeforeTheTable(t *testing.T) {
	at := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	k := Key{CLI: "antigravity", Model: "claude-opus-5-5"}
	usd, applied, ok := NewPrices(nil).Cost(k, at, Counts{Input: million, OwnUSD: 0.99})
	if !ok || applied.Source != sourceOwn {
		t.Fatalf("cost %v from %q, ok %v: want the CLI's own figure", usd, applied.Source, ok)
	}
	near(t, "own figure on a model the table prices", usd, 0.99)

	usd, applied, ok = NewPrices(nil).Cost(k, at, Counts{Input: million})
	if !ok || !strings.Contains(applied.Source, PricesChecked) {
		t.Fatalf("source %q, ok %v: want an hour with no figure of its own priced from the table", applied.Source, ok)
	}
	near(t, "tokens a table can price", usd, 4)

	usd, applied, ok = NewPrices(map[string]config.Price{"claude-opus-5-5": {Input: fig(2)}}).Cost(k, at, Counts{Input: million, OwnUSD: 0.99})
	if !ok || applied.Source != sourceOverride {
		t.Fatalf("source %q, ok %v: want the price the person stated", applied.Source, ok)
	}
	near(t, "a stated price over an own figure", usd, 2)
}

func TestTheSourceNamesTheTableAndTheDateItWasChecked(t *testing.T) {
	_, applied, ok := NewPrices(nil).Cost(Key{Model: "claude-opus-5-5"}, time.Now(), Counts{Input: 1})
	if !ok {
		t.Fatal("no price")
	}
	if want := "rta's table, checked " + PricesChecked; applied.Source != want {
		t.Errorf("source = %q, want %q", applied.Source, want)
	}
	near(t, "applied input rate", applied.Rates.Input, 4)
	near(t, "applied read rate", applied.Rates.Read, 0.20)
}

func TestTheAppliedRatesAreTheOnesTheTierPaid(t *testing.T) {
	_, applied, ok := NewPrices(nil).Cost(Key{Model: "claude-opus-5-5", Tier: TierFast}, time.Now(), Counts{Input: 1})
	if !ok {
		t.Fatal("no price")
	}
	near(t, "fast input rate", applied.Rates.Input, 8)
	near(t, "fast output rate", applied.Rates.Output, 40)
}

// A table that disagrees with itself prices one hour two ways.
func TestTheTableHoldsEachModelOnceForADate(t *testing.T) {
	seen := map[string]bool{}
	for _, e := range builtin {
		id := e.Model + "@" + e.Since.String()
		if seen[id] {
			t.Errorf("%s is in the table twice", id)
		}
		seen[id] = true
		if e.Model != Canonical(e.Model) {
			t.Errorf("%s is not spelled canonically, so no call could find it", e.Model)
		}
		for name, v := range map[string]float64{
			"input": e.Input, "5m write": e.Write5m, "1h write": e.Write1h, "read": e.Read, "output": e.Output,
			"fast input": e.FastInput, "fast output": e.FastOutput, "per search": e.PerSearch,
		} {
			if v < 0 || math.IsNaN(v) {
				t.Errorf("%s %s = %v", e.Model, name, v)
			}
		}
		if (e.Long == nil) != (e.LongAbove == 0) {
			t.Errorf("%s: a long price and its threshold go together", e.Model)
		}
		if (e.FastInput == 0) != (e.FastOutput == 0) {
			t.Errorf("%s: a fast price has an input and an output", e.Model)
		}
	}
}
