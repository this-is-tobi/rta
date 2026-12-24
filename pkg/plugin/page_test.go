package plugin_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

func titles(s view.Sections) []string {
	out := make([]string, 0, len(s.Items))
	for _, it := range s.Items {
		out = append(out, it.Title)
	}
	return out
}

// readCap is a capability any caller may call, running run.
func readCap(run plugin.Handler) plugin.Capability {
	return plugin.Capability{ID: "demo.part", Safety: plugin.Read, Run: run}
}

func text(body string) plugin.Handler {
	return func(context.Context, plugin.Request) (view.View, error) {
		return view.Text{Body: body}, nil
	}
}

func TestPageDropsSectionsThatCannotAnswer(t *testing.T) {
	broken := func(context.Context, plugin.Request) (view.View, error) {
		return nil, errors.New("no sensor on this platform")
	}
	silent := func(context.Context, plugin.Request) (view.View, error) { return nil, nil }

	p := plugin.NewPage(t.Context(), plugin.NewRequest(nil, false, false))
	p.Add("host", readCap(text("host")), nil)
	p.Add("sensors", readCap(broken), nil)
	p.Add("quiet", readCap(silent), nil)
	p.Add("load", readCap(text("load")), nil)

	got := titles(p.View())
	if len(got) != 2 || got[0] != "host" || got[1] != "load" {
		t.Fatalf("a failing section must not sink the page: %v", got)
	}
}

// A composed section must be able to reach whatever the page itself was
// given — the kv detail page cannot list keys with an unlock key its own
// caller passed but the embedded call never sees.
func TestPageSectionsInheritTheCallersInputs(t *testing.T) {
	var seen string
	echo := func(_ context.Context, req plugin.Request) (view.View, error) {
		seen = req.String("identity")
		return view.Text{Body: seen}, nil
	}
	base := plugin.NewRequest(map[string]any{"identity": "~/.ssh/id_ed25519"}, false, false)
	plugin.NewPage(t.Context(), base).Add("keys", readCap(echo), nil)

	if seen != "~/.ssh/id_ed25519" {
		t.Fatalf("section did not inherit the page's inputs: %q", seen)
	}
}

// Sections are the parts of a report. A part that expanded into its own full
// report would nest a detail page inside a detail page — and, for anything
// paginated, quietly multiply the work every refresh does.
func TestPageClearsDetailForTheSectionsItEmbeds(t *testing.T) {
	var detail bool
	echo := func(_ context.Context, req plugin.Request) (view.View, error) {
		detail = req.Bool("detail")
		return view.Text{Body: "x"}, nil
	}
	base := plugin.NewRequest(map[string]any{"detail": true}, false, false)
	plugin.NewPage(t.Context(), base).Add("part", readCap(echo), nil)

	if detail {
		t.Fatal("detail leaked into an embedded section")
	}
}

func TestPageSectionValuesOverrideInheritedOnes(t *testing.T) {
	var got string
	echo := func(_ context.Context, req plugin.Request) (view.View, error) {
		got = req.String("kind")
		return view.Text{Body: got}, nil
	}
	base := plugin.NewRequest(map[string]any{"kind": "note"}, false, false)
	plugin.NewPage(t.Context(), base).Add("keys", readCap(echo), map[string]any{"kind": "cert"})

	if got != "cert" {
		t.Fatalf("kind = %q, want the section's own value", got)
	}
}

// Deriving a request must not reach back into the one the caller is holding:
// a page assembling six sections would otherwise have each one's inputs
// bleed into the next.
func TestWithDoesNotMutateTheOriginalRequest(t *testing.T) {
	base := plugin.NewRequest(map[string]any{"host": "example.com"}, false, false)
	derived := base.With(map[string]any{"host": "other.test", "extra": 1})

	if base.String("host") != "example.com" || base.Int("extra") != 0 {
		t.Fatalf("base request was mutated: host=%q extra=%d", base.String("host"), base.Int("extra"))
	}
	if derived.String("host") != "other.test" || derived.Int("extra") != 1 {
		t.Fatalf("derived request is wrong: host=%q extra=%d", derived.String("host"), derived.Int("extra"))
	}
}

// The surface is a trust signal, not an input: a section that lost it could
// prompt on a surface with nobody at the other end.
func TestWithKeepsTheSurfaceAndFlags(t *testing.T) {
	base := plugin.NewRequest(nil, true, true).WithSurface(plugin.SurfaceMCP)
	derived := base.With(map[string]any{"a": 1})

	if derived.Surface() != plugin.SurfaceMCP || !derived.DryRun || !derived.Yes {
		t.Fatalf("derived lost invocation context: surface=%q dry=%v yes=%v",
			derived.Surface(), derived.DryRun, derived.Yes)
	}
}

// A link the surface resolved is told to the handler for the field it was
// named in, survives a derived request, and is dropped when a page overlays
// that field: the value is then no longer the path the link was named as.
func TestALinkIsToldForItsFieldUntilTheFieldIsReplaced(t *testing.T) {
	base := plugin.NewRequest(map[string]any{"file": "/r/run/stub-resolv.conf"}, false, false).
		WithLink("file", "/r/resolv.conf", "run/stub-resolv.conf")
	if at, target, ok := base.Link("file"); !ok || at != "/r/resolv.conf" || target != "run/stub-resolv.conf" {
		t.Fatalf("Link(file) = %q, %q, %v", at, target, ok)
	}
	if _, _, ok := base.Link("other"); ok {
		t.Error("a field nobody named a link in reports one")
	}
	if _, _, ok := base.With(map[string]any{"limit": 1}).Link("file"); !ok {
		t.Error("a derived request lost the link of a field it did not replace")
	}
	if _, _, ok := base.With(map[string]any{"file": "/elsewhere"}).Link("file"); ok {
		t.Error("a field replaced by the page still reports the link the caller named")
	}
	if _, _, ok := plugin.NewRequest(map[string]any{"file": "/etc/resolv.conf"}, false, false).Link("file"); ok {
		t.Error("a request no surface stamped reports a link")
	}
}

// A page's embedded calls run direct, with none of the checks the MCP bridge
// applies to a capability a call names, so a page embeds only what any of its
// callers could call with nobody's leave. The check reads what the embedded
// capability declares, never a safety class the caller restates beside a
// handler: that form took plugin.Read for a read that needs a grant, reveals a
// value or answers the person at the terminal alone, and a free page embedding
// one handed its answer to a caller the gate would have refused, with a record
// naming the page. A capability looked up by an ID its plugin does not declare
// has no handler, and is refused rather than dropped as a section that failed.
func TestPageRefusesToEmbedACapabilityItsCallerCouldNotCall(t *testing.T) {
	run := text("x")
	p := plugin.NewPage(t.Context(), plugin.NewRequest(nil, false, false))
	for name, c := range map[string]plugin.Capability{
		"a write":                   {ID: "demo.set", Safety: plugin.Write, Run: run},
		"a destructive one":         {ID: "demo.rm", Safety: plugin.Destructive, Run: run},
		"a read that needs a grant": {ID: "demo.probe", Safety: plugin.Read, NeedsGrant: true, Run: run},
		"a read for a person only":  {ID: "demo.mine", Safety: plugin.Read, HumanOnly: true, Run: run},
		"a reveal":                  {ID: "demo.get", Safety: plugin.Read, Reveals: true, Run: run},
		"no handler":                {ID: "demo.none", Safety: plugin.Read},
	} {
		for form, embed := range map[string]func(){
			"Add":   func() { p.Add("x", c, nil) },
			"AddAs": func() { p.AddAs("x", "x", c, nil) },
			"Run":   func() { _, _ = p.Run(c, nil) },
		} {
			func() {
				defer func() {
					if recover() == nil {
						t.Errorf("%s embedded %s", form, name)
					}
				}()
				embed()
			}()
		}
	}
	if !p.Empty() {
		t.Fatalf("a refused capability left a section: %v", titles(p.View()))
	}
	p.AddAs("free", "free", readCap(run), nil)
	if got := titles(p.View()); len(got) != 1 || got[0] != "free" {
		t.Errorf("a read anybody may call was not embedded: %v", got)
	}
}

func TestPagePutIgnoresNilViews(t *testing.T) {
	p := plugin.NewPage(t.Context(), plugin.NewRequest(nil, false, false))
	p.Put("nothing", nil)
	if !p.Empty() {
		t.Fatalf("nil view produced a section: %v", titles(p.View()))
	}
	p.Put("something", view.Text{Body: "x"})
	if p.Empty() {
		t.Fatal("page still reports empty after a real section")
	}
}

// A section whose handler returned a nil *view.Error as its error answered,
// and the page shows it: read as a failure, it was left out, and the warning
// a failed section leaves was dropped too, since the error it would carry is
// nil — a section gone with no word about why.
func TestAPageSectionsNilViewErrorIsNoFailure(t *testing.T) {
	var none *view.Error
	answered := func(context.Context, plugin.Request) (view.View, error) { return view.Text{Body: "ok"}, none }

	p := plugin.NewPage(t.Context(), plugin.NewRequest(nil, false, false))
	p.Add("host", readCap(answered), nil)
	if got := titles(p.View()); len(got) != 1 || got[0] != "host" {
		t.Errorf("a section that answered was left out: %v", got)
	}
	if _, err := p.Run(readCap(answered), nil); err != nil {
		t.Errorf("Page.Run handed on a failure for a call that worked: %#v", err)
	}
	// And an error that is not the nil pointer itself is the failure it says.
	if plugin.Failure(view.Errorf("x.y", "broken")) == nil || plugin.Failure(errors.New("broken")) == nil {
		t.Error("Failure dropped an error that was not a nil *view.Error")
	}
	if plugin.Failure(nil) != nil {
		t.Error("Failure made an error out of none")
	}
}

// An Error is one of the views, so a handler can hand its failure back as one,
// beside no error. Outcome reads it as the failure it says it is, and what a
// handler that answered returned is left as it came.
func TestAnErrorHandedBackAsTheViewIsTheCallsFailure(t *testing.T) {
	gone := view.Errorf("x.gone", "the server went away").WithHint("start it")
	broken := errors.New("broken")
	var none *view.Error
	answer := view.Text{Body: "ok"}
	for name, tc := range map[string]struct {
		view    view.View
		err     error
		want    view.View
		wantErr error
	}{
		"an answer":                       {answer, nil, answer, nil},
		"an answer beside a nil Error":    {answer, none, answer, nil},
		"nothing to show":                 {nil, nil, nil, nil},
		"a failure":                       {nil, broken, nil, broken},
		"an Error as the view":            {gone, nil, nil, gone},
		"an Error beside another failure": {gone, broken, nil, broken},
		"a nil Error as the view":         {none, nil, nil, nil},
	} {
		for _, exits := range []bool{false, true} {
			//nolint:errorlint // the very error the handler returned, not one it wraps
			if v, err := plugin.Outcome(exits, tc.view, tc.err); !reflect.DeepEqual(v, tc.want) || err != tc.wantErr {
				t.Errorf("%s: read as (%#v, %#v), want (%#v, %#v)", name, v, err, tc.want, tc.wantErr)
			}
		}
	}

	// And a page leaves such a section out with the warning any failed one
	// leaves, rather than drawing an error under its heading.
	failed := func(context.Context, plugin.Request) (view.View, error) { return gone, nil }
	p := plugin.NewPage(t.Context(), plugin.NewRequest(nil, false, false))
	p.Add("sensors", readCap(failed), nil)
	if w := p.View().Warnings; !p.Empty() || len(w) != 1 || w[0].Code != "x.gone" {
		t.Errorf("the page holds %v and warns %#v, want no section and x.gone", titles(p.View()), w)
	}
	if _, err := p.Run(readCap(failed), nil); err == nil {
		t.Error("Page.Run handed on a failure as an answer")
	}
}

// A section whose handler failed with nothing in its error warns coded and
// worded: an empty &view.Error{} was a warning with no code and no message,
// which said a section was missing and nothing of why.
func TestAPageSectionsEmptyFailureWarnsCodedAndWorded(t *testing.T) {
	empty := func(context.Context, plugin.Request) (view.View, error) { return nil, &view.Error{} }
	p := plugin.NewPage(t.Context(), plugin.NewRequest(nil, false, false))
	p.Add("sensors", readCap(empty), nil)
	w := p.View().Warnings
	if len(w) != 1 || w[0].Code != "page.section.failed" || w[0].Message == "" {
		t.Errorf("the empty failure warned as %#v", w)
	}
}

// HandlerFailure keeps what a handler said and fills in only what it left out.
func TestHandlerFailureFillsInOnlyWhatTheHandlerLeftOut(t *testing.T) {
	for _, tc := range []struct {
		err                 error
		code, message, hint string
	}{
		{&view.Error{}, "x.list.failed", "x.list failed, and its handler gave no message saying why", "a bug in the plugin"},
		{&view.Error{Hint: "check the host"}, "x.list.failed", "x.list failed, and its handler gave no message saying why",
			"check the host"},
		{&view.Error{Code: "x.gone", Message: "gone"}, "x.gone", "gone", ""},
		{errors.New("plain"), "x.list.failed", "plain", ""},
	} {
		got := plugin.HandlerFailure(tc.err, "x.list", "x.list.failed")
		if got.Code != tc.code || got.Message != tc.message || tc.hint != "" && !strings.Contains(got.Hint, tc.hint) {
			t.Errorf("%#v became %#v", tc.err, got)
		}
	}
	var none *view.Error
	if plugin.HandlerFailure(none, "x.list", "x.list.failed") != nil {
		t.Error("a nil *view.Error became a failure")
	}
}

// A handler that has its answer and failed anyway hands both on: the failure is
// the *view.Error it carries, to everything that reads a handler's error, and
// the answer is there for the one surface that can draw it before exiting.
func TestAnAnsweredErrorIsItsFailureAndKeepsItsAnswer(t *testing.T) {
	answer := view.Table{Columns: []view.Column{{Name: "Target"}}, Rows: [][]string{{"a"}}}
	failure := view.Errorf("x.check.failed", "1 of 2 could not be checked").WithHint("see the rows")
	var err error = &plugin.AnsweredError{View: answer, Err: failure}

	if got := view.AsError(err, "fallback"); got != failure {
		t.Errorf("AsError = %#v, want the carried failure", got)
	}
	var answered *plugin.AnsweredError
	if !errors.As(fmt.Errorf("wrapped: %w", err), &answered) || answered.View == nil {
		t.Errorf("the answer did not survive wrapping: %v", answered)
	}
	if err.Error() != failure.Message {
		t.Errorf("Error() = %q, want %q", err.Error(), failure.Message)
	}
}

// A failure that carries its answer is for the reader that ends with a status. Every
// other is handed the answer: the rows that did answer are worth more than the one
// failure that would stand in their place.
func TestAnAnsweredErrorIsItsAnswerWhereNothingExits(t *testing.T) {
	answer := view.Table{Columns: []view.Column{{Name: "Target"}}, Rows: [][]string{{"a"}, {"b: ERROR"}}}
	partly := &plugin.AnsweredError{View: answer, Err: view.Errorf("x.check.failed", "1 of 2 could not be checked")}
	gone := view.Errorf("x.gone", "the server went away")

	for name, tc := range map[string]struct {
		exits   bool
		err     error
		want    view.View
		wantErr bool
	}{
		"at a terminal":                     {true, partly, nil, true},
		"anywhere else":                     {false, partly, answer, false},
		"wrapped, at a terminal":            {true, fmt.Errorf("checking: %w", partly), nil, true},
		"wrapped, anywhere else":            {false, fmt.Errorf("checking: %w", partly), answer, false},
		"no failure in it":                  {true, &plugin.AnsweredError{View: answer}, answer, false},
		"no answer in it":                   {false, &plugin.AnsweredError{Err: gone}, nil, true},
		"an Error for its answer":           {false, &plugin.AnsweredError{View: gone, Err: gone}, nil, true},
		"a nil one, wrapped in other words": {false, fmt.Errorf("checking: %w", (*plugin.AnsweredError)(nil)), nil, true},
	} {
		v, err := plugin.Outcome(tc.exits, nil, tc.err)
		if !reflect.DeepEqual(v, tc.want) || (err != nil) != tc.wantErr {
			t.Errorf("%s: read as (%#v, %v), want %#v and a failure %v", name, v, err, tc.want, tc.wantErr)
		}
		var held *plugin.AnsweredError
		if tc.exits && tc.wantErr && !errors.As(err, &held) {
			t.Errorf("%s: the failure lost its answer: %#v", name, err)
		}
	}

	for sf, want := range map[plugin.Surface]bool{
		plugin.SurfaceCLI: true, plugin.SurfaceTUI: false, plugin.SurfaceMCP: false,
		plugin.SurfaceCompletion: false, plugin.SurfaceUnknown: false,
	} {
		if got := sf.Exits(); got != want {
			t.Errorf("surface %q: Exits() = %v, want %v", sf, got, want)
		}
	}
}

// A page ends with no status of its own, so a part of it that has its answer and failed
// is drawn: left out, its page would have lost every row for the one that failed.
func TestAPageKeepsAPartThatAnsweredAndFailed(t *testing.T) {
	answer := view.Table{Columns: []view.Column{{Name: "Target"}}, Rows: [][]string{{"a"}}}
	partly := readCap(func(context.Context, plugin.Request) (view.View, error) {
		return nil, &plugin.AnsweredError{View: answer, Err: view.Errorf("x.check.failed", "1 of 2 could not be checked")}
	})
	p := plugin.NewPage(t.Context(), plugin.NewRequest(nil, false, false).WithSurface(plugin.SurfaceCLI))
	p.Add("hosts", partly, nil)
	if got := titles(p.View()); len(got) != 1 || got[0] != "hosts" {
		t.Errorf("the page holds %v and warns %v, want the hosts", got, p.View().Warnings)
	}
	if v, err := p.Run(partly, nil); err != nil || !reflect.DeepEqual(v, view.View(answer)) {
		t.Errorf("Page.Run answered (%#v, %v), want the table", v, err)
	}
}
