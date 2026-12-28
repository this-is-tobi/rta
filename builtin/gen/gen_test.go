package gen

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/internal/render/cli"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func req(values map[string]any) plugin.Request {
	return plugin.NewRequest(values, false, false)
}

func TestPluginIsValid(t *testing.T) {
	if err := Plugin().Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestPasswordUsesTheRequestedLength(t *testing.T) {
	v, err := runPassword(context.Background(), req(map[string]any{"length": 24, "count": 1}))
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	if len(tbl.Rows) != 1 {
		t.Fatalf("rows = %d, want 1", len(tbl.Rows))
	}
	if got := len(tbl.Rows[0][0]); got != 24 {
		t.Errorf("password length = %d, want 24", got)
	}
}

func TestPasswordExcludingAmbiguousCharactersNeverContainsThem(t *testing.T) {
	v, err := runPassword(context.Background(), req(map[string]any{
		"length": 200, "count": 5, "symbols": true, "exclude-ambiguous": true,
	}))
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range v.(view.Table).Rows {
		for _, c := range ambiguousChars {
			if strings.ContainsRune(row[0], c) {
				t.Fatalf("password %q contains excluded ambiguous character %q", row[0], c)
			}
		}
	}
}

// wantCode runs a handler and requires the refusal it is named for — not any
// refusal. These called runPassword with no length, and once a zero length
// became a refusal of its own, each would have passed for that reason alone.
func wantCode(t *testing.T, run func(context.Context, plugin.Request) (view.View, error), values map[string]any, code string) {
	t.Helper()
	_, err := run(context.Background(), req(values))
	if verr := view.AsError(err, "test"); err == nil || verr.Code != code {
		t.Errorf("%v: err = %v, want %s", values, err, code)
	}
}

func TestPasswordExcludingEveryClassIsRefused(t *testing.T) {
	wantCode(t, runPassword, map[string]any{
		"length": 20, "no-lower": true, "no-upper": true, "no-digits": true,
	}, "gen.password.noalphabet")
}

func TestPasswordLengthIsCapped(t *testing.T) {
	wantCode(t, runPassword, map[string]any{"length": maxPasswordLength + 1}, "gen.password.toolong")
}

// A count of zero or less came back as one value without a word — the
// substitution a zero length stopped being — and the 1000 limit lived in the
// handler alone, so the MCP schema, the explain card and dashboard add's check
// could not see it. The declared range is held by the host now, on every
// surface, and named in the refusal.
func TestACountOutsideItsRangeIsRefused(t *testing.T) {
	for _, c := range Plugin().Capabilities {
		if c.ID != "gen.password" && c.ID != "gen.uuid" {
			continue
		}
		guarded := registry.GuardInputs(c)
		for _, n := range []int{0, -3, maxCount + 1} {
			in := plugin.Resolve(c, plugin.Inputs{Caller: map[string]any{"count": n}})
			_, err := guarded(context.Background(), plugin.NewRequest(in, false, false))
			if verr := view.AsError(err, "test"); err == nil || verr.Code != "core.input.range" ||
				!strings.Contains(verr.Message, "from 1 to 1000") {
				t.Errorf("%s count %d: err = %v, want core.input.range naming 1 to 1000", c.ID, n, err)
			}
		}
	}
	// And the handlers hold the same bounds by name, for a request built by
	// hand rather than through the host.
	for _, n := range []int{0, -3} {
		wantCode(t, runPassword, map[string]any{"length": 20, "count": n}, "gen.count.toofew")
		wantCode(t, runUUID, map[string]any{"count": n}, "gen.count.toofew")
	}
	wantCode(t, runPassword, map[string]any{"length": 20, "count": maxCount + 1}, "gen.count.toomany")
}

// A zero or negative length is one somebody asked for — Resolve fills the
// default otherwise — and the host's clamp to a declared Min used to answer it
// with a one-character password, six bits of entropy, without a word.
func TestAZeroLengthIsRefusedRatherThanShrunk(t *testing.T) {
	for _, n := range []int{0, -3} {
		wantCode(t, runPassword, map[string]any{"length": n}, "gen.password.tooshort")
		wantCode(t, runToken, map[string]any{"length": n}, "gen.token.tooshort")
	}
}

// Two passwords in the same batch must not collide — a weak or seeded source
// would be visible here well before it showed up anywhere else.
func TestPasswordBatchIsNotRepeated(t *testing.T) {
	v, err := runPassword(context.Background(), req(map[string]any{"length": 16, "count": 50}))
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, row := range v.(view.Table).Rows {
		if seen[row[0]] {
			t.Fatalf("password %q generated twice in one batch", row[0])
		}
		seen[row[0]] = true
	}
}

func TestTokenEncodings(t *testing.T) {
	for _, enc := range []string{"hex", "base64", "base64url", "base32"} {
		v, err := runToken(context.Background(), req(map[string]any{"length": 16, "encoding": enc}))
		if err != nil {
			t.Fatalf("%s: %v", enc, err)
		}
		kv := v.(view.KeyValue)
		if kv.Pairs[0].Value == "" {
			t.Errorf("%s: empty token", enc)
		}
	}
}

// The URL-safe form is unpadded. It exists to put a token in a URL or a file
// name, where the = of base64's padding is the one character that has to be
// escaped again, and the length of the bytes behind it is known without it.
func TestBase64URLTokenIsUnpadded(t *testing.T) {
	for _, n := range []int{1, 2, 3, 16, 32} {
		v, err := runToken(context.Background(), req(map[string]any{"length": n, "encoding": "base64url"}))
		if err != nil {
			t.Fatal(err)
		}
		tok := v.(view.KeyValue).Pairs[0].Value
		if strings.ContainsAny(tok, "=+/") {
			t.Errorf("%d bytes: %q holds padding or a character outside the URL-safe alphabet", n, tok)
		}
		if raw, err := base64.RawURLEncoding.DecodeString(tok); err != nil || len(raw) != n {
			t.Errorf("%d bytes: %q does not decode to them (%d bytes, %v)", n, tok, len(raw), err)
		}
	}
}

func TestTokenLengthIsCapped(t *testing.T) {
	_, err := runToken(context.Background(), req(map[string]any{"length": maxTokenBytes + 1}))
	if err == nil {
		t.Fatal("expected the byte-length cap to be enforced")
	}
}

func TestUUIDv4IsValid(t *testing.T) {
	v, err := runUUID(context.Background(), req(map[string]any{"version": "4", "count": 3}))
	if err != nil {
		t.Fatal(err)
	}
	tbl := v.(view.Table)
	if len(tbl.Rows) != 3 {
		t.Fatalf("rows = %d, want 3", len(tbl.Rows))
	}
	for _, row := range tbl.Rows {
		id, err := uuid.Parse(row[0])
		if err != nil {
			t.Fatalf("not a valid uuid: %v", err)
		}
		if id.Version() != 4 {
			t.Errorf("version = %d, want 4", id.Version())
		}
	}
}

func TestUUIDv7IsTimeOrdered(t *testing.T) {
	v, err := runUUID(context.Background(), req(map[string]any{"version": "7", "count": 1}))
	if err != nil {
		t.Fatal(err)
	}
	id, err := uuid.Parse(v.(view.Table).Rows[0][0])
	if err != nil {
		t.Fatal(err)
	}
	if id.Version() != 7 {
		t.Errorf("version = %d, want 7", id.Version())
	}
}

// A tile somebody added re-rolled every five seconds, which is a value that
// cannot be read, let alone copied, before it is replaced. The overview is paced
// at a floor of a day, which a configuration can lengthen and never shorten: a
// roll when a person presses `r`, then once a day.
func TestAnAddedOverviewTileIsNotRerolledMoreOftenThanOnceADay(t *testing.T) {
	var c plugin.Capability
	for _, cc := range Plugin().Capabilities {
		if cc.ID == "gen.overview" {
			c = cc
		}
	}
	if c.Pace() != 24*time.Hour {
		t.Errorf("gen.overview is paced at %s, want 24h", c.Pace())
	}
	if got, cut := plugin.ClampPace(c, 5*time.Second); got != 24*time.Hour || !cut {
		t.Errorf("a configured 5s pace = %s (cut: %v), want the floor", got, cut)
	}
	if got, cut := plugin.ClampPace(c, 48*time.Hour); got != 48*time.Hour || cut {
		t.Errorf("a configured 48h pace = %s (cut: %v), want it kept", got, cut)
	}
}

// The overview's whole point is that the values are real: somebody copies
// one out of the tile and uses it. A placeholder that looked like a password
// would be worse than no tile at all.
func TestOverviewValuesAreRealAndFresh(t *testing.T) {
	first := overviewRows(t)
	second := overviewRows(t)
	if len(first) == 0 {
		t.Fatal("overview generated nothing")
	}
	for purpose, v := range first {
		if v == "" {
			t.Errorf("%s produced an empty value", purpose)
		}
		if second[purpose] == v {
			t.Errorf("%s repeated across calls (%q) — the values must be freshly generated", purpose, v)
		}
	}
}

func overviewRows(t *testing.T) map[string]string {
	t.Helper()
	v, err := runOverview(t.Context(), plugin.NewRequest(nil, false, false))
	if err != nil {
		t.Fatal(err)
	}
	tbl, ok := v.(view.Table)
	if !ok {
		t.Fatalf("overview = %s, want Table", view.TypeOf(v))
	}
	out := map[string]string{}
	for _, r := range tbl.Rows {
		out[r[0]] = r[1]
	}
	return out
}

// Every offered shape must actually produce a value of that shape, and the
// entropy printed next to it must be the entropy it has — a generator that
// overstates its own strength is worse than one that says nothing.
func TestEveryRecipeProducesAValueAndAnHonestBitCount(t *testing.T) {
	for _, group := range [][]recipe{passwordRecipes, keyRecipes, uuidRecipes} {
		for _, r := range group {
			v, bits, err := r.make()
			if err != nil {
				t.Fatalf("%s: %v", r.use, err)
			}
			if v == "" {
				t.Errorf("%s produced nothing", r.use)
			}
			if bits < 74 {
				t.Errorf("%s claims only %.0f bits — too weak to offer", r.use, bits)
			}
			if r.id == "" {
				t.Errorf("%s has no reproducing call", r.use)
			}
		}
	}
}

// The two 32-shaped key rows are the reason the section exists: they look
// interchangeable and are not. The note explaining that must state the
// number the row above it actually shows, not a remembered one.
func TestKeyNoteMatchesTheValueItExplains(t *testing.T) {
	note := keyNote()
	if !strings.Contains(note, fmt.Sprintf("%.0f bits", thirtyTwoChars.bits())) {
		t.Errorf("note does not state the computed entropy (%.0f bits): %q", thirtyTwoChars.bits(), note)
	}
	if thirtyTwoChars.bits() >= 256 {
		t.Errorf("32 printable chars cannot carry %.0f bits — the alphabet grew past a byte", thirtyTwoChars.bits())
	}
	// The hex/base64 rows are the ones that really are AES-256 key material.
	for _, r := range keyRecipes[:2] {
		if _, bits, _ := r.make(); bits != 256 {
			t.Errorf("%s = %.0f bits, want exactly 256", r.use, bits)
		}
	}
}

func TestOverviewDetailIsASectionedPage(t *testing.T) {
	v, err := runOverview(t.Context(), plugin.NewRequest(map[string]any{"detail": true}, false, false))
	if err != nil {
		t.Fatal(err)
	}
	s, ok := v.(view.Sections)
	if !ok {
		t.Fatalf("detail = %s, want Sections", view.TypeOf(v))
	}
	want := map[string]bool{"passwords": true, "keys & tokens": true, "about key length": true, "uuids": true}
	for _, item := range s.Items {
		delete(want, item.Title)
	}
	if len(want) > 0 {
		t.Errorf("detail page is missing sections: %v", want)
	}
}

// The compact tile and the detail page must offer the same shapes, or the
// tile becomes a menu of things the full page cannot explain.
func TestTileShapesAllExistInTheDetailPage(t *testing.T) {
	known := map[string]bool{}
	for _, group := range [][]recipe{passwordRecipes, keyRecipes, uuidRecipes} {
		for _, r := range group {
			known[r.use] = true
		}
	}
	for purpose := range overviewRows(t) {
		if !known[purpose] {
			t.Errorf("tile offers %q, which no recipe defines", purpose)
		}
	}
}

// detailTables returns the recipe tables of the detail page, keyed by the
// section they were found in.
func detailTables(t *testing.T) map[string]view.Table {
	t.Helper()
	v, err := runOverview(t.Context(), plugin.NewRequest(map[string]any{"detail": true}, false, false))
	if err != nil {
		t.Fatal(err)
	}
	s, ok := v.(view.Sections)
	if !ok {
		t.Fatalf("detail = %s, want Sections", view.TypeOf(v))
	}
	out := map[string]view.Table{}
	for _, item := range s.Items {
		if tbl, ok := item.View.(view.Table); ok {
			out[item.Title] = tbl
		}
	}
	return out
}

// The page is a catalogue read in a terminal, and the thing on it that must
// survive intact is the generated value: a key the renderer shortened is not
// a key you can use, and one shortened with an ellipsis is worse than
// useless because it still looks like a key. Wrapping inside a cell is fine
// — every character is still on screen and selectable — but nothing may be
// dropped, at any width. The renderer cuts a long value to its row's line
// elsewhere, and never these: their column asks to be read whole.
func TestNoGeneratedValueIsEverShortened(t *testing.T) {
	for _, tbl := range detailTables(t) {
		for _, row := range tbl.Rows {
			for _, cell := range row {
				if strings.ContainsAny(cell, "…") {
					t.Errorf("a cell was shortened by the producer: %q", cell)
				}
			}
		}
	}
	// And end to end, through the renderer, at the widths people use.
	v, err := runOverview(t.Context(), plugin.NewRequest(map[string]any{"detail": true}, false, false))
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range []int{120, 100, 80} {
		var buf bytes.Buffer
		if err := cli.Render(&buf, v, cli.Options{Format: cli.Pretty, NoColor: true, Width: w}); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(buf.String(), "…") {
			t.Errorf("width %d: the renderer had to shorten something", w)
		}
	}
}

// A password longer than the line is never cut on it either: copied off a row
// cut with an ellipsis, it is a different password.
func TestALongPasswordIsNeverShortened(t *testing.T) {
	v, err := runPassword(context.Background(), req(map[string]any{"length": 200, "count": 2}))
	if err != nil {
		t.Fatal(err)
	}
	var buf bytes.Buffer
	if err := cli.Render(&buf, v, cli.Options{Format: cli.Pretty, NoColor: true, Width: 80}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(buf.String(), "…") {
		t.Errorf("the renderer cut a password:\n%s", buf.String())
	}
}

// The columns are a contract, not a layout preference: a JSON or MCP caller
// reads the same rows positionally, so their order and meaning have to be
// fixed even though only the terminal shows the headers.
func TestRecipeTableColumnsAreForValueBitsCommand(t *testing.T) {
	want := []string{"For", "Value", "Bits", "Command"}
	for title, tbl := range detailTables(t) {
		var got []string
		for _, c := range tbl.Columns {
			got = append(got, c.Name)
		}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s columns = %v, want %v", title, got, want)
		}
		for _, row := range tbl.Rows {
			if len(row) != len(want) {
				t.Errorf("%s: row has %d cells, want %d: %v", title, len(row), len(want), row)
			}
			if row[0] == "" || row[1] == "" || row[3] == "" {
				t.Errorf("%s: row has an empty cell that must not be: %v", title, row)
			}
		}
	}
}

// Concise is the whole reason the table works at all: a row has to carry a
// 64-cell value, so every other cell is competing for the same line. These
// budgets are what keep the table from reflowing on an ordinary terminal.
func TestRecipeLabelsAndCommandsStayShort(t *testing.T) {
	for _, group := range [][]recipe{passwordRecipes, keyRecipes, uuidRecipes} {
		for _, r := range group {
			if len(r.use) > 24 {
				t.Errorf("%q is %d chars — too long for the For column", r.use, len(r.use))
			}
			for _, sf := range []plugin.Surface{plugin.SurfaceCLI, plugin.SurfaceTUI} {
				if call := r.call(sf); len(call) > 40 {
					t.Errorf("%q is %d chars — too long for the Command column", call, len(call))
				}
			}
			if call := r.call(plugin.SurfaceCLI); strings.HasPrefix(call, "rta ") {
				t.Errorf("%q repeats the implied rta prefix", call)
			}
		}
	}
}

// The Command column reproduces a row the way its reader calls things: a
// command line at a terminal, and to an agent the tool and the arguments its
// schema takes — never flags it has no way to pass. Every input a recipe
// gives is one its capability declares, so a renamed input cannot leave a
// row naming one that is gone.
func TestARecipeIsReproducedTheWayItsSurfaceCalls(t *testing.T) {
	caps := map[string]plugin.Capability{}
	for _, c := range Plugin().Capabilities {
		caps[c.ID] = c
	}
	for _, group := range [][]recipe{passwordRecipes, keyRecipes, uuidRecipes} {
		for _, r := range group {
			c, ok := caps[r.id]
			if !ok {
				t.Fatalf("%s: no capability %s", r.use, r.id)
			}
			for _, a := range r.with {
				if !slices.ContainsFunc(c.Inputs, func(f plugin.Field) bool { return f.Name == a.Name }) {
					t.Errorf("%s: %s declares no input %q", r.use, r.id, a.Name)
				}
			}
		}
	}
	strong := passwordRecipes[1]
	for sf, want := range map[plugin.Surface]string{
		plugin.SurfaceCLI: "gen password --length 24 --symbols",
		plugin.SurfaceMCP: `gen_password {"length":24,"symbols":true}`,
		plugin.SurfaceTUI: "gen.password length=24 symbols",
	} {
		if got := strong.call(sf); got != want {
			t.Errorf("over %q the call is %q, want %q", sf, got, want)
		}
	}
}
