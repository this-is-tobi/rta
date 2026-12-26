package eol

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/builtin/internal/eolapi"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// reqFor builds a resolved request for the named capability, the way the
// host would — req above serves eol.check; these serve the other two.
func reqFor(t *testing.T, id string, values map[string]any) plugin.Request {
	t.Helper()
	for _, c := range Plugin().Capabilities {
		if c.ID == id {
			return plugin.NewRequest(plugin.Resolve(c, plugin.Inputs{Caller: values}), false, false)
		}
	}
	t.Fatalf("no capability %q", id)
	return plugin.Request{}
}

// newCatalogueServer answers /products with a small catalogue and
// /products/<name> with the canonical bodies, so one server serves every
// capability the way the real API would.
func newCatalogueServer(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/products":
			fmt.Fprint(w, `{"result":[
				{"name":"postgresql","label":"PostgreSQL","category":"database","aliases":["postgres","pg"],"tags":["database"]},
				{"name":"nodejs","label":"Node.js","category":"lang","aliases":["node"],"tags":["javascript-runtime","lang"]},
				{"name":"debian","label":"Debian","category":"os","aliases":[],"tags":["linux-distribution","os"]}]}`)
		case "/products/postgresql":
			fmt.Fprint(w, canonicalPostgresBody)
		case "/products/nodejs":
			fmt.Fprint(w, canonicalNodejsBody)
		default:
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, "<html>not found</html>")
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func asTable(t *testing.T, v view.View, err error) view.Table {
	t.Helper()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	tbl, ok := v.(view.Table)
	if !ok {
		t.Fatalf("view is %T, want view.Table", v)
	}
	return tbl
}

func watchTable(t *testing.T, base string, values map[string]any) view.Table {
	t.Helper()
	v, err := runWatchAt(context.Background(), reqFor(t, "eol.watch", values), base)
	return asTable(t, v, err)
}

func productsTable(t *testing.T, base string, values map[string]any) view.Table {
	t.Helper()
	v, err := runProductsAt(context.Background(), reqFor(t, "eol.products", values), base)
	return asTable(t, v, err)
}

// --- eol.watch ---

func TestWatchGradesEveryEntryAndPinsACycleWhenNamed(t *testing.T) {
	srv := newCatalogueServer(t)
	tbl := watchTable(t, srv.URL, map[string]any{"products": []any{"postgresql@18", "nodejs"}})

	// postgresql pinned to one cycle is one row; nodejs unpinned is every
	// cycle the fixture carries.
	if len(tbl.Rows) < 3 {
		t.Fatalf("got %d rows, want the pinned postgresql row plus every nodejs cycle:\n%v", len(tbl.Rows), tbl.Rows)
	}
	if tbl.Rows[0][0] != "postgresql" || tbl.Rows[0][1] != "18" {
		t.Errorf("first row = %v, want postgresql cycle 18", tbl.Rows[0])
	}
	for _, r := range tbl.Rows[1:] {
		if r[0] != "nodejs" {
			t.Errorf("row %v is not a nodejs cycle", r)
		}
	}
	if tbl.Total != len(tbl.Rows) {
		t.Errorf("Total = %d, rows = %d", tbl.Total, len(tbl.Rows))
	}
}

func TestWatchKeepsAnUnknownProductAsARowRatherThanFailingTheCall(t *testing.T) {
	srv := newCatalogueServer(t)
	tbl := watchTable(t, srv.URL, map[string]any{"products": []any{"nosuchthing", "postgresql@18"}})

	if len(tbl.Rows) != 2 {
		t.Fatalf("got %d rows, want 2:\n%v", len(tbl.Rows), tbl.Rows)
	}
	if tbl.Rows[0][0] != "nosuchthing" || tbl.Rows[0][7] != "not found" || tbl.Grade(0, 7) != view.GradeWarn {
		t.Errorf("unknown product row = %v graded %q, want Status \"not found\" and a warning", tbl.Rows[0], tbl.Grade(0, 7))
	}
	if tbl.Rows[1][0] != "postgresql" {
		t.Errorf("the entry after the typo was not graded: %v", tbl.Rows[1])
	}
}

func TestWatchReportsACycleTheProductDoesNotHave(t *testing.T) {
	srv := newCatalogueServer(t)
	tbl := watchTable(t, srv.URL, map[string]any{"products": []any{"postgresql@9.6"}})

	if len(tbl.Rows) != 1 || tbl.Rows[0][1] != "9.6" || tbl.Rows[0][7] != "no such cycle" || tbl.Grade(0, 7) != view.GradeWarn {
		t.Errorf("rows = %v graded %q, want one row for cycle 9.6 with Status \"no such cycle\" and a warning", tbl.Rows, tbl.Grade(0, 7))
	}
}

// The list the help text and the docs point at — `watch.products` under
// `plugins: eol:` — reaches the capability through the same Config path as
// every other config-backed input. It did not, once: the input never declared
// a key, so a configured list was silently ignored and the call refused as
// empty.
func TestWatchReadsTheListFromTheConfigWhenNobodyPassedOne(t *testing.T) {
	srv := newCatalogueServer(t)
	var c plugin.Capability
	for _, cap := range Plugin().Capabilities {
		if cap.ID == "eol.watch" {
			c = cap
		}
	}
	req := plugin.NewRequest(plugin.Resolve(c, plugin.Inputs{
		Config: map[string]any{"watch.products": []any{"postgresql@18"}},
	}), false, false)
	v, err := runWatchAt(context.Background(), req, srv.URL)
	tbl := asTable(t, v, err)
	if len(tbl.Rows) != 1 || tbl.Rows[0][0] != "postgresql" {
		t.Errorf("rows = %v, want the configured product graded", tbl.Rows)
	}
}

func TestWatchRefusesAnEmptyListWithTheConfigHint(t *testing.T) {
	srv := newCatalogueServer(t)
	_, err := runWatchAt(context.Background(), reqFor(t, "eol.watch", nil), srv.URL)
	var verr *view.Error
	ok := errors.As(err, &verr)
	if !ok || verr.Code != "eol.watch.empty" {
		t.Fatalf("err = %v, want eol.watch.empty", err)
	}
	if !strings.Contains(verr.Hint, "plugins: eol: watch.products:") {
		t.Errorf("hint = %q, want it to show the config key", verr.Hint)
	}
}

func TestWatchCapsTheListAndSaysSo(t *testing.T) {
	srv := newCatalogueServer(t)
	var many []any
	for i := 0; i <= maxWatch; i++ {
		many = append(many, "postgresql")
	}
	_, err := runWatchAt(context.Background(), reqFor(t, "eol.watch", map[string]any{"products": many}), srv.URL)
	var verr *view.Error
	ok := errors.As(err, &verr)
	if !ok || verr.Code != "eol.watch.toomany" {
		t.Fatalf("err = %v, want eol.watch.toomany", err)
	}
}

func TestWatchFailsTheWholeCallWhenTheAPIIsDown(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	_, err := runWatchAt(context.Background(),
		reqFor(t, "eol.watch", map[string]any{"products": []any{"postgresql"}}), srv.URL)
	var verr *view.Error
	ok := errors.As(err, &verr)
	if !ok || verr.Code != "eol.request.status" {
		t.Fatalf("err = %v, want eol.request.status — a 500 is about the call, not one product", err)
	}
}

// --- eol.products ---

func TestProductsMatchesAnAliasCaseInsensitively(t *testing.T) {
	srv := newCatalogueServer(t)
	tbl := productsTable(t, srv.URL, map[string]any{"term": "PG"})
	if len(tbl.Rows) != 1 || tbl.Rows[0][0] != "postgresql" {
		t.Errorf("rows = %v, want postgresql alone, found through its alias", tbl.Rows)
	}
	if !strings.Contains(tbl.Rows[0][2], "pg") {
		t.Errorf("aliases cell = %q, want it to carry the alias that matched", tbl.Rows[0][2])
	}
}

func TestProductsListsEverythingWithoutATerm(t *testing.T) {
	srv := newCatalogueServer(t)
	tbl := productsTable(t, srv.URL, nil)
	if len(tbl.Rows) != 3 || tbl.Total != 3 {
		t.Errorf("rows = %v, want the whole three-entry catalogue", tbl.Rows)
	}
}

func TestProductsListsOnlyTheFirstFewAndSaysHowManyThereAre(t *testing.T) {
	srv := newCatalogueServer(t)
	tbl := productsTable(t, srv.URL, map[string]any{"limit": 2})
	if len(tbl.Rows) != 2 || tbl.Total != 3 {
		t.Errorf("rows = %v, total = %d, want the first two of three", tbl.Rows, tbl.Total)
	}
}

func TestProductsListsFiftyByDefault(t *testing.T) {
	var body strings.Builder
	for i := range 60 {
		if i > 0 {
			body.WriteString(",")
		}
		fmt.Fprintf(&body, `{"name":"product-%02d","label":"Product %02d","category":"lang","aliases":[],"tags":[]}`, i, i)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"result":[%s]}`, body.String())
	}))
	t.Cleanup(srv.Close)

	tbl := productsTable(t, srv.URL, nil)
	if len(tbl.Rows) != 50 || tbl.Total != 60 {
		t.Errorf("%d rows of %d, want the first 50 of 60: a call with no term costs the whole catalogue",
			len(tbl.Rows), tbl.Total)
	}
}

func TestProductsNarrowsByCategory(t *testing.T) {
	srv := newCatalogueServer(t)
	tbl := productsTable(t, srv.URL, map[string]any{"category": "os"})
	if len(tbl.Rows) != 1 || tbl.Rows[0][0] != "debian" {
		t.Errorf("rows = %v, want debian alone", tbl.Rows)
	}
}

func TestProductsSaysWhenNothingMatches(t *testing.T) {
	srv := newCatalogueServer(t)
	_, err := runProductsAt(context.Background(), reqFor(t, "eol.products", map[string]any{"term": "zzz"}), srv.URL)
	var verr *view.Error
	ok := errors.As(err, &verr)
	if !ok || verr.Code != "eol.products.none" {
		t.Fatalf("err = %v, want eol.products.none", err)
	}
}

// An empty listing says which filter found nothing: it quoted the term whatever
// was given, so a category nothing is in read as a term nobody gave matching
// nothing.
func TestAnEmptyListingSaysWhichFilterFoundNothing(t *testing.T) {
	srv := newCatalogueServer(t)
	for _, tc := range []struct {
		values map[string]any
		says   string
	}{
		{map[string]any{"category": "zzz"}, `nothing in the catalogue is in the category "zzz"`},
		{map[string]any{"term": "postgres", "category": "os"}, `nothing in the category "os" matches "postgres"`},
	} {
		_, err := runProductsAt(context.Background(), reqFor(t, "eol.products", tc.values), srv.URL)
		var verr *view.Error
		if !errors.As(err, &verr) || verr.Message != tc.says {
			t.Errorf("%v answered %v, want %q", tc.values, err, tc.says)
		}
	}
}

// --- eol.check completion ---

func TestSuggestProductsOffersNamesAndAliasesTogether(t *testing.T) {
	srv := newCatalogueServer(t)
	got := suggestProductsAt(context.Background(), plugin.Request{}, srv.URL)
	want := map[string]bool{
		"postgresql": true, "postgres": true, "pg": true,
		"nodejs": true, "node": true,
		"debian": true,
	}
	if len(got) != len(want) {
		t.Fatalf("got %v, want exactly %v", got, want)
	}
	for _, name := range got {
		if !want[name] {
			t.Errorf("unexpected suggestion %q", name)
		}
	}
}

func TestSuggestProductsIsSilentWhenTheCatalogueCannotBeFetched(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()
	if got := suggestProductsAt(context.Background(), plugin.Request{}, srv.URL); got != nil {
		t.Errorf("got %v, want nil — a completion that cannot answer must not error", got)
	}
}

func TestSuggestCyclesOffersTheNamedProductsOwnReleases(t *testing.T) {
	srv := newCatalogueServer(t)
	got := suggestCyclesAt(context.Background(), reqFor(t, "eol.check", map[string]any{"product": "postgresql"}), srv.URL)
	if len(got) != 2 || got[0] != "18" || got[1] != "13" {
		t.Errorf("got %v, want [18 13] — postgresql's own releases, in the API's order", got)
	}
}

func TestSuggestCyclesIsSilentWithoutAProductChosenYet(t *testing.T) {
	srv := newCatalogueServer(t)
	if got := suggestCyclesAt(context.Background(), reqFor(t, "eol.check", nil), srv.URL); got != nil {
		t.Errorf("got %v, want nil — nothing to look up before a product is named", got)
	}
}

func TestFetchCatalogueReportsAnUnexpectedStatus(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()
	_, verr := eolapi.FetchCatalogue(context.Background(), srv.Client(), srv.URL)
	if verr == nil || verr.Code != "eol.request.status" {
		t.Fatalf("verr = %v, want eol.request.status", verr)
	}
}

// A catalogue with nothing in it, asked with no filter, is endoflife.date's
// answer and no box's: it says so, and names no input.
func TestAnEmptyCatalogueNamesNoFilter(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"result":[]}`)
	}))
	t.Cleanup(srv.Close)
	_, err := runProductsAt(context.Background(), reqFor(t, "eol.products", nil), srv.URL)
	var verr *view.Error
	if !errors.As(err, &verr) || verr.Code != "eol.products.none" || verr.Input != "" ||
		verr.Message != "endoflife.date sent an empty catalogue" {
		t.Errorf("an empty catalogue answered %+v, want eol.products.none naming no input", err)
	}
}
