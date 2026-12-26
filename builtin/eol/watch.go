package eol

import (
	"context"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/builtin/internal/eolapi"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// maxWatch bounds one call. endoflife.date has no batch endpoint, so a
// watchlist is one request per product; twenty sequential requests to a
// CDN-cached API is a few seconds, and a list longer than that is a list
// somebody should split by team rather than wait on.
const maxWatch = 20

// eol.watch is eol.check over a list somebody wrote down once.
//
// What an operator actually checks is not "postgresql 15" on its own but
// the dozen things their platform runs, and they check it weekly. Typing
// twelve `eol check` calls is the reason nobody does. The list is
// configuration — `plugins: eol: watch.products:` in the config file or a
// profile — so it is written once and carried by whatever the profile
// carries; `--products` on the command line is the same input typed by
// hand.
//
// Configuration, never a caller-chosen destination: every entry names a
// product on the one host this plugin ever calls, so the read stays
// ungated the way eol.check is. NoPreview on purpose, the same way
// eol.check is: an unconfigured tile would show a "nothing to watch" error
// for as long as nobody configures it, and a person who names eol.watch in
// their dashboard has already written the list it needs.
//
// An entry is `product@cycle`, with `@` doing what it does in brew, npm and
// go: a name at a version. It replaced `/`, which read as a path, and it won
// over `:` — docker's spelling — because this list is typed into YAML by
// hand, and `- nodejs: 20` with the habitual space after the colon is a
// mapping, refused with a message about types rather than about the entry.
// `@` is legal anywhere but the first character of a plain YAML scalar, so
// a hand-written list survives. The cycle part takes the same selector
// eol.check does, a range included.
func watchCapability() plugin.Capability {
	return plugin.Capability{
		ID:         "eol.watch",
		Title:      "End of life",
		Summary:    "Grade every product and cycle on a configured watchlist at once",
		Safety:     plugin.Read,
		Idempotent: true,
		Description: "Runs `eol.check` over a list of products, each optionally pinned to one " +
			"release cycle or a range of them as product@cycle — postgresql@15, " +
			"postgresql@13..16, nodejs, debian@bookworm. Write the list once as " +
			"`plugins: eol: watch.products:` in your config or a profile and it is what this " +
			"grades from then on. A product the API does not know, or a cycle the " +
			"product does not have, is one row saying so; the rest of the list is still " +
			"graded.",
		NoPreview: true,
		Refresh:   eolapi.TileRefresh,
		Inputs: []plugin.Field{
			{Name: "products", Type: plugin.StringSlice, Config: "watch.products",
				Help: "product or product@cycle, repeatable — usually from `plugins: eol: watch.products:` in your config"},
			warnWithinField(),
		},
		Run: runWatch,
	}
}

func runWatch(ctx context.Context, req plugin.Request) (view.View, error) {
	return runWatchAt(ctx, req, eolapi.APIBase)
}

func runWatchAt(ctx context.Context, req plugin.Request, base string) (view.View, error) {
	entries := req.StringSlice("products")
	if len(entries) == 0 {
		return nil, view.Errorf("eol.watch.empty", "nothing to watch").
			WithHint("write the list once — `plugins: eol: watch.products: [postgresql@15, nodejs]` in your " +
				"config or a profile — or give them in " + req.Surface().InputName("products")).
			WithInput("products")
	}
	if len(entries) > maxWatch {
		return nil, view.Errorf("eol.watch.toomany", "%d entries to watch, and one call grades at most %d",
			len(entries), maxWatch).
			WithHint("one request per product, so split the list — by team or by profile").WithInput("products")
	}

	// The whole list is read before any of it is fetched: a malformed entry
	// is a typo in a file somebody edits, refused with the entry named, and
	// refusing it after four products have already been asked about is
	// four requests spent on a call that was never going to answer.
	type watchEntry struct {
		product, cycle string
		sel            cycleSelector
	}
	parsed := make([]watchEntry, 0, len(entries))
	for _, entry := range entries {
		product, cycle, _ := strings.Cut(strings.TrimSpace(entry), "@")
		// Trimmed on its own too: "postgresql @15" is one space from
		// right, and untrimmed the space travels into the request path and
		// comes back as a product nobody has heard of.
		product = strings.TrimSpace(product)
		if product == "" {
			return nil, view.Errorf("eol.watch.entry", "%q names no product", entry).
				WithHint("an entry is product or product@cycle — postgresql@15, postgresql@13..16, nodejs").
				WithInput("products")
		}
		// The spelling this list had before `@`. No product on endoflife.date
		// carries a slash, so an entry with one is a list written for an
		// earlier release — and left alone it was graded as an unknown
		// product, one "not found" row that reads like a typo in the name
		// rather than a change in the grammar.
		if strings.Contains(product, "/") {
			old, oldCycle, _ := strings.Cut(product, "/")
			return nil, view.Errorf("eol.watch.entry", "%q is the old product/cycle spelling; a cycle follows @ now", entry).
				WithHint("write it as " + old + "@" + oldCycle).WithInput("products")
		}
		sel, verr := parseSelector(cycle)
		if verr != nil {
			return nil, verr.WithInput("products")
		}
		parsed = append(parsed, watchEntry{product: product, cycle: cycle, sel: sel})
	}

	within := req.Duration("warn-within")
	now := time.Now()
	t := view.Table{Columns: []view.Column{
		{Name: "Product"},
		{Name: "Cycle"},
		{Name: "Released", Kind: view.KindTimestamp},
		{Name: "Latest"},
		{Name: "LTS"},
		{Name: "EOL", Kind: view.KindTimestamp},
		{Name: "In", Kind: view.KindDuration},
		{Name: "Status", Kind: view.KindStatus},
	}}
	for _, e := range parsed {
		product, cycle := e.product, e.cycle
		result, verr := eolapi.FetchProduct(ctx, eolapi.Client, base, product)
		if verr != nil {
			// An unknown product is one row, not a failed call: a watchlist
			// with one typo in it is still a watchlist somebody wants graded.
			// Anything else — the host unreachable, a 500 — is about the
			// call, and the whole table would be wrong to show.
			if verr.Code == "eol.product.notfound" {
				t.Add(missingRow(product, cycle, "not found")...)
				continue
			}
			return nil, verr
		}
		releases := result.Releases
		if cycle != "" {
			if releases = e.sel.pick(releases); len(releases) == 0 {
				t.Add(missingRow(result.Name, cycle, "no such cycle")...)
				continue
			}
		}
		// A product that resolved with nothing in it is not a product that
		// was never on the list. The two misses above each get a row; this
		// one dropped the entry from the table entirely, so a watchlist of
		// six came back with five rows and nothing to say which had gone.
		if len(releases) == 0 {
			t.Add(missingRow(result.Name, cycle, "no release data")...)
			continue
		}
		for _, r := range releases {
			t.Add(append([]view.Cell{view.Plain(result.Name)}, gradeRow(r, within, now)...)...)
		}
	}
	t.Total = len(t.Rows)
	return t, nil
}

// missingRow keeps a product on the table when the API cannot grade it, in
// the Status column where the eye already goes. The cycle cell carries what
// was asked for, so "no such cycle" says which one. A warning, whichever it is: the
// entry is there to be told when its support ends, and nobody will be.
func missingRow(product, cycle, status string) []view.Cell {
	if cycle == "" {
		cycle = "-"
	}
	dash := view.Plain("-")
	return []view.Cell{view.Plain(product), view.Plain(cycle), dash, dash, dash, dash, dash, view.Status(status, view.GradeWarn)}
}
