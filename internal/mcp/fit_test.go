package mcp

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// sent is what a model is handed for v: the one text content of the result.
func sent(t *testing.T, v view.View) (string, bool) {
	t.Helper()
	res, err := viewResult(v)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Content) != 1 {
		t.Fatalf("a result is one content, got %d", len(res.Content))
	}
	return res.Content[0].(*sdk.TextContent).Text, res.IsError
}

func bigTable(rows int) view.Table {
	t := view.Table{Columns: []view.Column{{Name: "Line"}, {Name: "Content"}}}
	for i := range rows {
		t.Rows = append(t.Rows, []string{strconv.Itoa(i + 1), strings.Repeat("x", 100)})
	}
	t.Total = rows
	return t
}

// An answer a model cannot hold is cut down and says so: it keeps the true
// total, warns that the rows are partial, and fits.
func TestATableTooLargeForAResultIsCutAndSaysSo(t *testing.T) {
	text, isErr := sent(t, bigTable(2000))
	if isErr || len(text) > maxResultBytes {
		t.Fatalf("a %d byte result, error %v, want one within %d", len(text), isErr, maxResultBytes)
	}
	var got struct {
		Rows     [][]string
		Total    int
		Warnings []struct{ Code, Message, Hint string }
	}
	if err := json.Unmarshal([]byte(text), &got); err != nil {
		t.Fatal(err)
	}
	if got.Total != 2000 || len(got.Rows) == 0 || len(got.Rows) >= 2000 {
		t.Errorf("total %d with %d rows, want the true total over a cut list", got.Total, len(got.Rows))
	}
	if len(got.Warnings) != 1 || got.Warnings[0].Code != "core.mcp.result.cut" ||
		!strings.Contains(got.Warnings[0].Message, "of 2000 rows") || got.Warnings[0].Hint == "" {
		t.Errorf("a cut table does not say what it left out: %+v", got.Warnings)
	}
}

// A list that carries the cursor for its next page, cut, must not hand the
// cursor on: it points past the rows the cut dropped, and a call that follows
// it would skip them without a word.
func TestACutTableDoesNotHandOnACursorPastTheRowsItDropped(t *testing.T) {
	tbl := bigTable(2000)
	tbl.Page = &view.Cursor{Next: "after-2000"}
	text, _ := sent(t, tbl)
	if strings.Contains(text, "after-2000") {
		t.Errorf("a cut table still carries the cursor past its dropped rows: %.200s", text)
	}
	if !strings.Contains(text, `"more":true`) || !strings.Contains(text, " of at least 2000 rows") {
		t.Errorf("a cut table whose cursor went reads as 2000 rows and no more: %.200s", text)
	}
	if text, _ := sent(t, bigTable(2000)); strings.Contains(text, `"more"`) {
		t.Errorf("a cut table that was a whole list says there is more than it counts: %.200s", text)
	}
	counted := bigTable(2000)
	counted.Total, counted.Page = 7000, &view.Cursor{Next: "after-2000"}
	if text, _ := sent(t, counted); strings.Contains(text, `"more"`) || !strings.Contains(text, " of 7000 rows") {
		t.Errorf("a cut table whose rows were all counted says there may be more: %.200s", text)
	}
	whole := bigTable(10)
	whole.Page = &view.Cursor{Next: "after-10"}
	if text, _ := sent(t, whole); !strings.Contains(text, "after-10") {
		t.Errorf("a table sent whole lost its cursor: %s", text)
	}
}

// A log is read from its end: what is dropped is the oldest, and what is kept
// is what happened last.
func TestACutLogKeepsItsNewestRows(t *testing.T) {
	tbl := bigTable(2000)
	tbl.Tail = true
	text, _ := sent(t, tbl)
	var got struct{ Rows [][]string }
	if err := json.Unmarshal([]byte(text), &got); err != nil {
		t.Fatal(err)
	}
	if last := got.Rows[len(got.Rows)-1][0]; last != "2000" || len(got.Rows) >= 2000 {
		t.Errorf("%d rows ending at line %s, want a cut log that ends on its newest, 2000", len(got.Rows), last)
	}
}

func TestAnAnswerWithinTheBudgetIsSentWhole(t *testing.T) {
	text, _ := sent(t, bigTable(100))
	var got struct {
		Rows     [][]string
		Warnings []view.Error
	}
	if err := json.Unmarshal([]byte(text), &got); err != nil || len(got.Rows) != 100 || len(got.Warnings) != 0 {
		t.Errorf("%d rows, %d warnings, %v: want the whole table and nothing said", len(got.Rows), len(got.Warnings), err)
	}
}

// A patch ends on a whole line and on the line that says it was cut.
func TestATextTooLargeIsCutAtALineAndSaysSo(t *testing.T) {
	body := strings.Repeat("+a line of a patch\n", 20000)
	text, isErr := sent(t, view.Text{Body: body})
	if isErr || len(text) > maxResultBytes {
		t.Fatalf("a %d byte result, error %v", len(text), isErr)
	}
	var got view.Text
	if err := json.Unmarshal([]byte(text), &got); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(got.Body, "\n")
	if last := lines[len(lines)-1]; !strings.HasPrefix(last, "[cut: the first ") || !strings.Contains(last, " of "+strconv.Itoa(len(body))+" bytes") {
		t.Errorf("the text ends on %q, want the line that says how much was left out", last)
	}
	if prev := lines[len(lines)-2]; prev != "+a line of a patch" {
		t.Errorf("the cut fell inside a line: %q", prev)
	}
}

// **A log is cut at its beginning.** It says at its end why the program stopped, and the tool
// that read it had taken care to keep that end: cut as any text is, the answer to "why does
// this job fail" was the job's first lines, and the failure was what had been left out.
func TestALogTooLargeKeepsItsEnd(t *testing.T) {
	body := strings.Repeat("a line of the läg\n", 6000) + "panic: no such table"
	page := view.Sections{Items: []view.Section{{ID: "run", View: view.KeyValue{Pairs: []view.Pair{{Key: "status", Value: "failed"}}}},
		{ID: "log", View: view.Text{Body: body, Syntax: "log"}}}}
	for name, v := range map[string]view.View{"alone": view.Text{Body: body, Syntax: "log"}, "on a page": page} {
		text, isErr := sent(t, v)
		if isErr || len(text) > maxResultBytes || len(text) < maxResultBytes*9/10 {
			t.Fatalf("%s: a %d byte result, error %v, want one that fills what there is room for", name, len(text), isErr)
		}
		var got struct {
			Body  string
			Items []struct{ View struct{ Body string } }
		}
		if err := json.Unmarshal([]byte(text), &got); err != nil {
			t.Fatal(err)
		}
		if len(got.Items) > 0 {
			got.Body = got.Items[1].View.Body
		}
		lines := strings.Split(got.Body, "\n")
		if last := lines[len(lines)-1]; last != "panic: no such table" {
			t.Errorf("%s: the log ends on %q, want its own last line", name, last)
		}
		if !strings.HasPrefix(lines[0], "[cut: the last ") || !strings.Contains(lines[0], " of "+strconv.Itoa(len(body))+" bytes") {
			t.Errorf("%s: the log opens on %q, want the line that says how much was left out before it", name, lines[0])
		}
		if lines[1] != "a line of the läg" {
			t.Errorf("%s: the cut fell inside a line: %q", name, lines[1])
		}
	}
	// One line of it is longer than there is room for: its end, from a whole character on.
	text, _ := sent(t, view.Text{Body: strings.Repeat("ä", maxResultBytes) + "!", Syntax: "log"})
	var got view.Text
	if err := json.Unmarshal([]byte(text), &got); err != nil {
		t.Fatal(err)
	}
	if _, kept, _ := strings.Cut(got.Body, "\n"); !strings.HasPrefix(kept, "ää") || !strings.HasSuffix(kept, "ä!") {
		t.Errorf("a log of one line is cut to %.20q…", got.Body)
	}
}

// A response is a status and headers beside a body: it is the body that is cut.
func TestAValueTooLargeIsCutAndTheRestOfThePageSurvives(t *testing.T) {
	kv := view.KeyValue{Pairs: []view.Pair{
		{Key: "status", Value: "200 OK"},
		{Key: "body", Value: strings.Repeat("y", 300<<10)},
	}}
	text, isErr := sent(t, kv)
	if isErr || len(text) > maxResultBytes {
		t.Fatalf("a %d byte result, error %v", len(text), isErr)
	}
	if !strings.Contains(text, `"200 OK"`) || !strings.Contains(text, "[cut: the first ") {
		t.Errorf("the status was lost or the body was not marked cut: %.200s", text)
	}
}

// Two values with no room for both are both cut, neither for the other's sake: the
// longer one used to be sent as an empty value, which reads as one that is empty.
func TestValuesThatDoNotFitAreEachCutAndSayTheyWere(t *testing.T) {
	kv := view.KeyValue{Pairs: []view.Pair{
		{Key: "findings", Value: strings.Repeat("root login is open\n", 9000)},
		{Key: "note", Value: strings.Repeat("all of this is in order\n", 6000)},
		{Key: "status", Value: "ok"},
	}}
	cut, verr := fitResult(kv, size(kv), narrowingFor(plugin.Capability{}))
	if verr != nil {
		t.Fatal(verr)
	}
	for i, p := range cut.(view.KeyValue).Pairs[:2] {
		if n := len(p.Value); n < maxResultBytes/3 || !strings.Contains(p.Value, "[cut: the first ") {
			t.Errorf("%s has %d of %d bytes, and ends %q", p.Key, n, len(kv.Pairs[i].Value), p.Value[max(n-60, 0):])
		}
	}
	if got := cut.(view.KeyValue).Pairs[2].Value; got != "ok" {
		t.Errorf("a value there is room for is sent as %q", got)
	}
}

// Where there is no room for the start of one, that it was cut is what is sent. A
// value shorter than that is sent as it is, since nothing would be won.
func TestAValueWithNoRoomForItsStartSaysThatItWasCut(t *testing.T) {
	page := func(n, length int) view.KeyValue {
		kv := view.KeyValue{Pairs: []view.Pair{{Key: "short", Value: "ok"}, {Key: "empty"}}}
		for i := range n {
			kv.Pairs = append(kv.Pairs, view.Pair{Key: strconv.Itoa(i), Value: strings.Repeat("v", length)})
		}
		return kv
	}
	kv := page(1000, 200)
	cut, verr := fitResult(kv, size(kv), narrowingFor(plugin.Capability{}))
	if verr != nil {
		t.Fatal(verr)
	}
	pairs := cut.(view.KeyValue).Pairs
	if got := pairs[len(pairs)-1].Value; got != "[cut: all 200 bytes]" {
		t.Errorf("a value there is no room for is sent as %q", got)
	}
	if pairs[0].Value != "ok" || pairs[1].Value != "" {
		t.Errorf("the short values became %q and %q", pairs[0].Value, pairs[1].Value)
	}
}

// Of a value that is shorter than the line that says how long it was is no more than that
// it was cut, so a page of short ones, each worth little to cut, has most of them whole.
func TestAPageOfShortValuesSaysOnlyThatOneWasCut(t *testing.T) {
	kv := fieldsPage(1700, 25)
	cut, verr := fitResult(kv, size(kv), narrowingFor(plugin.Capability{}))
	if verr != nil {
		t.Fatal(verr)
	}
	pairs, whole := cut.(view.KeyValue).Pairs, 0
	for whole < len(pairs) && len(pairs[whole].Value) == 25 {
		whole++
	}
	if len(pairs) != 1700 || whole < 800 {
		t.Errorf("%d fields, the first %d whole", len(pairs), whole)
	}
	for _, p := range pairs[whole:] {
		if p.Value != "[cut]" {
			t.Fatalf("a short value there is no room for is sent as %q", p.Value)
		}
	}
}

// The keys a page says are masked are ones it shows, or the names of the fields that were
// left out come back with nothing to them, in the room of fields there was some for.
func TestAPageOfTooManyMaskedFieldsNamesTheOnesItShows(t *testing.T) {
	kv := fieldsPage(9000, 12)
	for i, p := range kv.Pairs {
		if i%2 == 0 {
			kv.Redacted = append(kv.Redacted, p.Key)
		}
	}
	masked := view.Redact(kv).(view.KeyValue)
	cut, verr := fitResult(masked, size(masked), narrowingFor(plugin.Capability{}))
	if verr != nil {
		t.Fatal(verr)
	}
	got := cut.(view.KeyValue)
	if want := (len(got.Pairs) + 1) / 2; len(got.Redacted) != want || len(got.Pairs) < 1000 {
		t.Errorf("%d fields, and %d keys said to be masked, want %d", len(got.Pairs), len(got.Redacted), want)
	}
	for i, p := range got.Pairs {
		if got.IsRedacted(p.Key) != (i%2 == 0) {
			t.Fatalf("%s: said to be masked %t", p.Key, got.IsRedacted(p.Key))
		}
	}
	if len(masked.Redacted) != 4500 {
		t.Error("the page that was cut was changed")
	}
}

// fieldsPage is a page of n fields of length bytes each, as a hash of sessions is.
func fieldsPage(n, length int) view.KeyValue {
	kv := view.KeyValue{}
	for i := range n {
		kv.Pairs = append(kv.Pairs, view.Pair{Key: "session:" + strconv.Itoa(i), Value: strings.Repeat("v", length)})
	}
	return kv
}

// Values of one length are too long at one length and whole at the next, so a page a
// little over the budget had room for nearly all of them and arrived with none.
func TestAPageALittleOverTheBudgetKeepsTheValuesThereIsRoomFor(t *testing.T) {
	for _, length := range []int{30, 100, 130} {
		field := (size(fieldsPage(200, length)) - size(fieldsPage(100, length))) / 100
		n := maxResultBytes / (field + 5)
		if size(fieldsPage(n, length)) > maxResultBytes {
			t.Fatalf("%d fields of %d bytes are over the budget already", n, length)
		}
		for size(fieldsPage(n, length)) <= maxResultBytes {
			n += 5
		}
		kv := fieldsPage(n, length)
		cut, verr := fitResult(kv, size(kv), narrowingFor(plugin.Capability{}))
		if verr != nil {
			t.Fatalf("%d fields of %d bytes: %v", n, length, verr)
		}
		pairs, whole := cut.(view.KeyValue).Pairs, 0
		for whole < len(pairs) && len(pairs[whole].Value) == length {
			whole++
		}
		if len(pairs) != n || whole < n*9/10 || whole == n {
			t.Errorf("of %d fields of %d bytes %d are there and the first %d whole", n, length, len(pairs), whole)
		}
		if weighs := size(cut); weighs > maxResultBytes || weighs < maxResultBytes*99/100 {
			t.Errorf("%d fields of %d bytes were cut to %d of the %d bytes there are", n, length, weighs, maxResultBytes)
		}
	}
}

// A page of more fields than there is room to name was refused as one that cannot be
// cut, which is what a list a thousand rows too long is not.
func TestAPageOfTooManyFieldsShowsTheFirstAndSaysHowManyThereAre(t *testing.T) {
	kv := fieldsPage(9000, 12)
	kv.Numbers = map[string]float64{"fields": 9000}
	kv.Warnings = []view.Error{{Code: "test.already", Message: "said before"}}
	cut, verr := fitResult(kv, size(kv), narrowingFor(plugin.Capability{Inputs: []plugin.Field{{Name: "limit"}}}))
	if verr != nil {
		t.Fatal(verr)
	}
	got := cut.(view.KeyValue)
	if weighs := size(got); weighs > maxResultBytes || weighs < maxResultBytes*99/100 {
		t.Errorf("cut to %d of the %d bytes there are", weighs, maxResultBytes)
	}
	for i, p := range got.Pairs {
		if p != kv.Pairs[i] {
			t.Fatalf("field %d is %+v, want %+v", i, p, kv.Pairs[i])
		}
	}
	if got.Numbers["fields"] != 9000 || len(got.Warnings) != 2 || got.Warnings[0].Code != "test.already" {
		t.Fatalf("the page lost what else it said: %v, %+v", got.Numbers, got.Warnings)
	}
	said := got.Warnings[1]
	want := "showing the first " + strconv.Itoa(len(got.Pairs)) + " of 9000 fields: "
	if said.Code != "core.mcp.result.cut" || !strings.HasPrefix(said.Message, want) || !strings.Contains(said.Hint, "lower `limit`") {
		t.Errorf("a page with fields left out says %+v, want %q", said, want)
	}
	if len(kv.Warnings) != 1 || len(kv.Pairs) != 9000 {
		t.Error("the page that was cut was changed")
	}
}

// Two lists that are each over what a result holds are both shown in part: the page
// was refused as one that cannot be cut.
func TestASectionsPageOfTwoLongListsShowsSomeOfEach(t *testing.T) {
	page := view.Sections{Items: []view.Section{
		{ID: "one", Title: "one", View: bigTable(3000)},
		{ID: "two", Title: "two", View: bigTable(2000)},
	}}
	cut, verr := fitResult(page, size(page), narrowingFor(plugin.Capability{}))
	if verr != nil {
		t.Fatal(verr)
	}
	if n := size(cut); n > maxResultBytes {
		t.Errorf("%d bytes, over the %d there is", n, maxResultBytes)
	}
	for _, s := range cut.(view.Sections).Items {
		tbl := s.View.(view.Table)
		if len(tbl.Rows) < 200 || len(tbl.Warnings) != 1 {
			t.Errorf("%s shows %d of %d rows with %d warnings", s.ID, len(tbl.Rows), tbl.Total, len(tbl.Warnings))
		}
	}
	if len(page.Items[0].View.(view.Table).Rows) != 3000 {
		t.Error("the page that was cut lost its own rows")
	}
}

// **A list with no row that fits does not take its page with it.** Its first row alone was
// over what the page had for the list, which was then given up as one that cannot be cut, at
// all it weighed: nothing was left for the others, and the agent was refused a page whose
// summary it could have read. It is shown with no rows and says how many there are, and never
// in the words it has for a list that is empty.
func TestAListWithNoRowThatFitsLeavesTheRestOfItsPage(t *testing.T) {
	large := view.Table{Columns: []view.Column{{Name: "Author"}, {Name: "Comment"}}, Empty: "no comments"}
	for i := range 3 {
		large.Rows = append(large.Rows, []string{"someone-" + strconv.Itoa(i), strings.Repeat("x", maxResultBytes)})
	}
	large.Total = 3
	page := view.Sections{Items: []view.Section{
		{ID: "summary", Title: "summary", View: view.KeyValue{Pairs: []view.Pair{{Key: "state", Value: "open"}}}},
		{ID: "comments", Title: "comments", View: large},
		{ID: "files", Title: "files", View: bigTable(2000)},
	}}
	cut, verr := fitResult(page, size(page), narrowingFor(plugin.Capability{Inputs: []plugin.Field{{Name: "limit"}}}))
	if verr != nil {
		t.Fatalf("the page is refused: %v", verr)
	}
	if n := size(cut); n > maxResultBytes {
		t.Errorf("%d bytes, over the %d there is", n, maxResultBytes)
	}
	items := cut.(view.Sections).Items
	if kv := items[0].View.(view.KeyValue); len(kv.Pairs) != 1 || kv.Pairs[0].Value != "open" {
		t.Errorf("the summary reads %+v", kv)
	}
	comments := items[1].View.(view.Table)
	if len(comments.Rows) != 0 || comments.Total != 3 || comments.Empty != "" {
		t.Errorf("the list has %d rows of %d and says %q for none, want none of 3 and nothing said of an empty list",
			len(comments.Rows), comments.Total, comments.Empty)
	}
	if len(comments.Warnings) != 1 || !strings.Contains(comments.Warnings[0].Message, "showing 0 of 3 rows") ||
		!strings.Contains(comments.Warnings[0].Hint, "lower `limit`") {
		t.Errorf("the list says %+v, want how many rows there are and what to lower", comments.Warnings)
	}
	if files := items[2].View.(view.Table); len(files.Rows) < 400 {
		t.Errorf("%d rows of the other list, want it to have the room the first one leaves", len(files.Rows))
	}
	if given := page.Items[1].View.(view.Table); len(given.Rows) != 3 || given.Empty == "" {
		t.Error("the page that was cut lost its own rows")
	}
}

func TestASectionsPageCutsItsLargestSection(t *testing.T) {
	page := view.Sections{Items: []view.Section{
		{ID: "summary", Title: "summary", View: view.KeyValue{Pairs: []view.Pair{{Key: "a", Value: "b"}}}},
		{ID: "rows", Title: "rows", View: bigTable(2000)},
	}}
	text, isErr := sent(t, page)
	if isErr || len(text) > maxResultBytes {
		t.Fatalf("a %d byte result, error %v", len(text), isErr)
	}
	if !strings.Contains(text, `"key":"a"`) || !strings.Contains(text, "core.mcp.result.cut") {
		t.Errorf("the small section was lost or the large one not marked: %.300s", text)
	}
}

// A tree cut in half reads as a whole one, so it is refused, with what to do.
func TestAShapeThatCannotBeCutIsRefusedAndNamesTheRemedy(t *testing.T) {
	tree := view.Tree{}
	for i := range 5000 {
		tree.Roots = append(tree.Roots, view.Node{Label: strings.Repeat("n", 40) + strconv.Itoa(i)})
	}
	text, isErr := sent(t, tree)
	if !isErr {
		t.Fatalf("an oversize tree went through at %d bytes", len(text))
	}
	var got view.Error
	if err := json.Unmarshal([]byte(text), &got); err != nil || got.Code != "core.mcp.result.toolarge" || got.Hint == "" {
		t.Errorf("refusal = %+v (%v), want core.mcp.result.toolarge with a hint", got, err)
	}
}

// padRegistry is a plugin whose three capabilities each answer with more than
// a result may hold: a table with an input to bound it, a tree with the three
// that bound and aim one (and a Local one a model is never offered), and a
// table with none.
func padRegistry(t *testing.T) *registry.Registry {
	t.Helper()
	table := func(context.Context, plugin.Request) (view.View, error) { return bigTable(2000), nil }
	tree := func(context.Context, plugin.Request) (view.View, error) {
		out := view.Tree{}
		for i := range 5000 {
			out.Roots = append(out.Roots, view.Node{Label: strings.Repeat("n", 40) + strconv.Itoa(i)})
		}
		return out, nil
	}
	reg := registry.New()
	err := reg.Register(plugin.Plugin{Name: "pad", Summary: "pad", Capabilities: []plugin.Capability{
		{ID: "pad.list", Summary: "a long list", Safety: plugin.Read, Idempotent: true, Run: table,
			Inputs: []plugin.Field{{Name: "count", Type: plugin.Int, Help: "how many"}, {Name: "length", Type: plugin.Int, Help: "how long"}}},
		{ID: "pad.tree", Summary: "a large tree", Safety: plugin.Read, Idempotent: true, Run: tree,
			Inputs: []plugin.Field{{Name: "path", Type: plugin.String, Help: "where"}, {Name: "depth", Type: plugin.Int, Help: "how deep"},
				{Name: "limit", Type: plugin.Int, Help: "how many"}, {Name: "host", Type: plugin.String, Local: true, Help: "not offered"}}},
		{ID: "pad.plain", Summary: "a long list with nothing to turn down", Safety: plugin.Read, Idempotent: true, Run: table},
	}})
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

// A tool that is asked for too much has its own words for less, and the hint
// that sends a model to "a lower limit where the tool has one" leaves it to
// find them: gen_password has count and no limit, and fs_tree has depth, limit
// and path. The hint names the ones the tool being called has, and for a table
// that was cut how many rows fit.
func TestACutTableNamesTheToolsOwnInputAndHowManyRowsFit(t *testing.T) {
	s := connectWithData(t, padRegistry(t), Options{})
	res := callTool(t, s, "pad_list", map[string]any{})
	var got struct {
		Rows     [][]string
		Warnings []view.Error
	}
	if err := json.Unmarshal([]byte(res.Content[0].(*sdk.TextContent).Text), &got); err != nil || len(got.Warnings) != 1 {
		t.Fatalf("%v, %d warnings: want one cut warning", err, len(got.Warnings))
	}
	hint := got.Warnings[0].Hint
	if want := "set `count` to " + strconv.Itoa(len(got.Rows)) + " or less"; !strings.Contains(hint, want) {
		t.Errorf("the hint does not say %q: %s", want, hint)
	}
	if strings.Contains(hint, "limit") || strings.Contains(hint, "where the tool has one") {
		t.Errorf("the hint names a lever the tool does not have: %s", hint)
	}
}

func TestARefusedAnswerNamesTheToolsDepthLimitAndPath(t *testing.T) {
	s := connectWithData(t, padRegistry(t), Options{})
	res := callTool(t, s, "pad_tree", map[string]any{})
	var got view.Error
	if err := json.Unmarshal([]byte(res.Content[0].(*sdk.TextContent).Text), &got); err != nil || got.Code != "core.mcp.result.toolarge" {
		t.Fatalf("%v: %+v, want core.mcp.result.toolarge", err, got)
	}
	for _, want := range []string{"`limit`", "`depth`", "`path`"} {
		if !strings.Contains(got.Hint, want) {
			t.Errorf("the hint does not name %s: %s", want, got.Hint)
		}
	}
	if strings.Contains(got.Hint, "host") || strings.Contains(got.Hint, "where the tool has one") {
		t.Errorf("the hint names an input the tool does not offer, or is the generic one: %s", got.Hint)
	}
}

// A tool with no input that makes an answer smaller keeps the sentence that
// says what usually does.
func TestAToolWithNoLeverKeepsTheGenericHint(t *testing.T) {
	s := connectWithData(t, padRegistry(t), Options{})
	var got struct{ Warnings []view.Error }
	if err := json.Unmarshal([]byte(callTool(t, s, "pad_plain", map[string]any{}).Content[0].(*sdk.TextContent).Text), &got); err != nil ||
		len(got.Warnings) != 1 || !strings.Contains(got.Warnings[0].Hint, "or a lower limit where the tool has one") {
		t.Errorf("%v: %+v, want the generic hint", err, got.Warnings)
	}
}
