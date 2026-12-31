package wire

import (
	"math"
	"slices"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/internal/textclean/glyph"
	"github.com/this-is-tobi/rta/pkg/view"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

// columnKinds is the whole ColumnKind mapping, in one place and in both
// directions, so a kind cannot be added to the encoder and forgotten in the
// decoder. A kind the decoder does not know becomes plain text rather than an
// error: an older host reading a newer plugin should render the column, not
// refuse the result, and text is what a column with no hint already means.
var columnKinds = []struct {
	go_ view.ColumnKind
	pb  rtav1.ColumnKind
}{
	{view.KindText, rtav1.ColumnKind_COLUMN_KIND_UNSPECIFIED},
	{view.KindNumber, rtav1.ColumnKind_COLUMN_KIND_NUMBER},
	{view.KindBytes, rtav1.ColumnKind_COLUMN_KIND_BYTES},
	{view.KindPercent, rtav1.ColumnKind_COLUMN_KIND_PERCENT},
	{view.KindDuration, rtav1.ColumnKind_COLUMN_KIND_DURATION},
	{view.KindTimestamp, rtav1.ColumnKind_COLUMN_KIND_TIMESTAMP},
	{view.KindStatus, rtav1.ColumnKind_COLUMN_KIND_STATUS},
	{view.KindUsage, rtav1.ColumnKind_COLUMN_KIND_USAGE},
	{view.KindName, rtav1.ColumnKind_COLUMN_KIND_NAME},
}

// columnRoles is the ColumnRole mapping, in one place and in both directions
// for the reason columnKinds is. A role the decoder does not know becomes none:
// a host reading a newer plugin should draw the column as it draws any other,
// and no role is what the first column naming the row already means.
var columnRoles = []struct {
	go_ view.ColumnRole
	pb  rtav1.ColumnRole
}{
	{view.RoleNone, rtav1.ColumnRole_COLUMN_ROLE_UNSPECIFIED},
	{view.RoleTitle, rtav1.ColumnRole_COLUMN_ROLE_TITLE},
	{view.RoleID, rtav1.ColumnRole_COLUMN_ROLE_ID},
}

// rowsToProto is t's rows, each with its values beside its cells where it has
// any. A value that is not text is left out, as a node's ref is (nodeRef).
func rowsToProto(t view.Table) []*rtav1.Row {
	if len(t.Rows) == 0 {
		return nil
	}
	out := make([]*rtav1.Row, len(t.Rows))
	for i, cells := range t.Rows {
		out[i] = &rtav1.Row{Cells: namesDrawn(t, i)}
		if i < len(t.Values) && len(t.Values[i]) > 0 {
			values := make([]string, len(cells))
			for j, v := range t.Values[i][:min(len(cells), len(t.Values[i]))] {
				if utf8.ValidString(v) {
					values[j] = v
				}
			}
			out[i].Values = values
		}
	}
	return out
}

// valuesFromProto is a plugin's values as the Go contract holds them, row for
// row with the cells: a row's values kept only when there is one for every
// cell, and a value only when it is well formed for its column's kind, the
// rest left empty. Nil when none is left.
//
// Held to the kind here because the encoder writes a number's value into JSON
// unquoted (view.typedValues), so a plugin's value that is not a number would
// be a document a program cannot parse, not a wrong figure in one; the encoder
// checks again, and this keeps a malformed value from being carried that far.
func valuesFromProto(columns []view.Column, rows []*rtav1.Row) [][]string {
	var out [][]string
	for i, r := range rows {
		values := r.GetValues()
		if len(values) == 0 || len(values) != len(r.GetCells()) {
			continue
		}
		kept := make([]string, len(values))
		found := false
		for j, v := range values {
			if j < len(columns) && columns[j].Kind == view.KindStatus {
				v = string(declaredGrade(v))
			}
			if j < len(columns) && view.ValueOK(columns[j].Kind, v) {
				kept[j], found = v, true
			}
		}
		if !found {
			continue
		}
		if out == nil {
			out = make([][]string, len(rows))
		}
		out[i] = kept
	}
	return out
}

// wellFormedNumbers is a page's numbers without the ones JSON cannot write and
// the ones whose names are not names. Nil when none is left, so that an empty map
// and an absent one read alike.
//
// A NaN or an infinity in one plugin's page would otherwise fail the page, whole,
// for every caller that asks for it as JSON, and the host reads this from outside
// its own code.
//
// A name is what a script and an agent address the number by, and view.KeyValue
// says what one is: lower case with underscores. Nothing held a plugin to it, so
// a name could be a sentence, a path, or characters a model reads and a person
// does not see, in the one part of a page a reader takes for a field name rather
// than text. Every name rta's own pages use is inside this grammar.
func wellFormedNumbers(in map[string]float64) map[string]float64 {
	var out map[string]float64
	for name, n := range in {
		if math.IsNaN(n) || math.IsInf(n, 0) || !numberName(name) {
			continue
		}
		if out == nil {
			out = make(map[string]float64, len(in))
		}
		out[name] = n
	}
	return out
}

// scaleTop is the top a chart declares for its scale, and 0, which declares none,
// for one that is no place on a scale. Its points need no such care: one that is
// not a number is a gap (view.Series).
func scaleTop(top float64) float64 {
	if math.IsNaN(top) || math.IsInf(top, 0) {
		return 0
	}
	return top
}

// figureName is a line's figure as it may cross: the name of a number, or ""
// for one outside a number's grammar (view.Pair.Figure).
func figureName(s string) string {
	if !numberName(s) {
		return ""
	}
	return s
}

// declaredGrade is what a line or a cell declares of how it stands, as it may cross: one
// of the grades, or "" where nothing was declared.
//
// A word that is no grade is what a plugin declared before there was a closed set of
// them, "sealed" or "notready", and is read as the host reads that word in a text. One
// the host does not know is GradePlain and not nothing: the producer said that its text
// is not what grades it.
func declaredGrade(word string) view.Grade {
	if g := view.Grade(word); word == "" || g.OK() {
		return g
	}
	return view.GradeOf(word)
}

// syntaxWord is the language a text says it is written in, as the word may cross, or ""
// for one that names none, which leaves the text drawn plain (view.SyntaxOK).
func syntaxWord(s string) string {
	if !view.SyntaxOK(s) {
		return ""
	}
	return s
}

// maxNumberName bounds a number's name: the longest rta's own pages use is a
// third of it.
const maxNumberName = 64

// numberName reports whether s is a name a number may have: a lower-case
// letter, then lower-case letters, digits and underscores (`load15`,
// `value_bytes`).
func numberName(s string) bool {
	if s == "" || len(s) > maxNumberName || s[0] < 'a' || s[0] > 'z' {
		return false
	}
	for i := 1; i < len(s); i++ {
		switch c := s[i]; {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9', c == '_':
		default:
			return false
		}
	}
	return true
}

func columnKindToProto(k view.ColumnKind) rtav1.ColumnKind {
	for _, m := range columnKinds {
		if m.go_ == k {
			return m.pb
		}
	}
	return rtav1.ColumnKind_COLUMN_KIND_UNSPECIFIED
}

func columnKindFromProto(k rtav1.ColumnKind) view.ColumnKind {
	for _, m := range columnKinds {
		if m.pb == k {
			return m.go_
		}
	}
	return view.KindText
}

func columnRoleToProto(r view.ColumnRole) rtav1.ColumnRole {
	for _, m := range columnRoles {
		if m.go_ == r {
			return m.pb
		}
	}
	return rtav1.ColumnRole_COLUMN_ROLE_UNSPECIFIED
}

func columnRoleFromProto(r rtav1.ColumnRole) view.ColumnRole {
	for _, m := range columnRoles {
		if m.pb == r {
			return m.go_
		}
	}
	return view.RoleNone
}

var chartKinds = []struct {
	go_ view.ChartKind
	pb  rtav1.ChartKind
}{
	{view.ChartLine, rtav1.ChartKind_CHART_KIND_LINE},
	{view.ChartBar, rtav1.ChartKind_CHART_KIND_BAR},
	{view.ChartHeat, rtav1.ChartKind_CHART_KIND_HEAT},
}

func chartKindToProto(k view.ChartKind) rtav1.ChartKind {
	for _, m := range chartKinds {
		if m.go_ == k {
			return m.pb
		}
	}
	return rtav1.ChartKind_CHART_KIND_UNSPECIFIED
}

func chartKindFromProto(k rtav1.ChartKind) view.ChartKind {
	for _, m := range chartKinds {
		if m.pb == k {
			return m.go_
		}
	}
	// Not a guess with a default: an unrecognised kind stays unrecognised,
	// and every renderer already refuses to draw a chart whose kind it does
	// not know rather than picking one.
	return ""
}

// namesDrawn is row i's cells, each name that is not text drawn as a list of names draws
// one: quoted, with its odd bytes spelled by their values (glyph.Quote).
//
// Sent as the other strings are (legible), such a name read as an ordinary one, with
// U+FFFD in it, and a key on the row acted on that: a name nobody has, or one somebody made
// to be found there. Quoted and sent with no value, it is seen for what it is, and no key
// takes it for a name.
func namesDrawn(t view.Table, i int) []string {
	cells, own := t.Rows[i], false
	for j, name := range cells {
		if j >= len(t.Columns) || t.Columns[j].Kind != view.KindName {
			continue
		}
		if i < len(t.Values) && j < len(t.Values[i]) && t.Values[i][j] != "" {
			name = t.Values[i][j]
		}
		if utf8.ValidString(name) {
			continue
		}
		if !own {
			cells, own = slices.Clone(cells), true
		}
		cells[j] = glyph.Quote(name)
	}
	return cells
}

// ErrorToProto encodes a *view.Error. nil in, nil out.
func ErrorToProto(e *view.Error) *rtav1.Error {
	if e == nil {
		return nil
	}
	out := &rtav1.Error{
		Code:      e.Code,
		Message:   e.Message,
		Hint:      e.Hint,
		Retryable: e.Retryable,
		Refusal:   e.Refusal,
		Advisory:  e.Advisory,
		Input:     e.Input,
		Presented: e.Presented,
		Absent:    e.Absent,
	}
	legible(out.ProtoReflect())
	return out
}

// ErrorFromProto decodes an Error. nil in, nil out.
func ErrorFromProto(e *rtav1.Error) *view.Error {
	if e == nil {
		return nil
	}
	return &view.Error{
		Code:      e.GetCode(),
		Message:   e.GetMessage(),
		Hint:      e.GetHint(),
		Retryable: e.GetRetryable(),
		Refusal:   e.GetRefusal(),
		Advisory:  e.GetAdvisory(),
		Input:     e.GetInput(),
		Presented: e.GetPresented(),
		Absent:    e.GetAbsent(),
	}
}

// AnswerToProto encodes the view a call came back with.
//
// A call with nothing to show answers with no result at all, rather than with a
// View that says nothing: see ViewToProto.
func AnswerToProto(v view.View) *rtav1.CallResponse {
	pb := ViewToProto(v)
	if pb == nil {
		return &rtav1.CallResponse{}
	}
	return &rtav1.CallResponse{Result: &rtav1.CallResponse_View{View: pb}}
}

// AnswerFromProto decodes the view a call came back with: nil for a call with
// nothing to show, and an *view.Error for one that answered in a form this host
// does not know, whether the form is a kind of view or a kind of result.
func AnswerFromProto(r *rtav1.CallResponse) view.View {
	if r.GetResult() == nil && len(r.ProtoReflect().GetUnknown()) > 0 {
		return unknownForm(true)
	}
	return ViewFromProto(r.GetView())
}

// unknownForm is what stands in for a view this host cannot read.
//
// **An error, and never nothing.** Nothing is what a handler with nothing to
// show returns, so a host that decoded a newer kind to it printed nothing and
// exited 0, and told an agent the call had succeeded with an empty answer. Both
// readers get the one thing that is true: there was an answer, and it is this
// rta that cannot read it. The hint names no command, since an agent reads it
// and has no terminal.
//
// declared says the plugin sent something under a tag this host does not have,
// which is the newer kind. Without it the plugin sent a View with nothing in it,
// which no plugin built on the SDK does (ViewToProto) and one that speaks the
// protocol itself may, for a call with nothing to show, so the hint says that too.
func unknownForm(declared bool) *view.Error {
	hint := "a newer rta reads it, and upgrading rta is the operator's to do"
	if !declared {
		hint += "; a plugin that is not built on the SDK also answers this way when it has nothing to show and sends an empty view, where its author has to send none"
	}
	return view.Errorf("plugin.view.unknown", "the plugin answered in a form this rta does not know").WithHint(hint)
}

// ViewToProto encodes a view. nil in, nil out.
//
// Nothing to show — a handler that returned no view, or a section with a
// heading and nothing under it — crosses as the absence of a View, and a View
// with no kind set is never sent for it. That one is what a kind this host does
// not know decodes to, so the two have to stay apart: while they were one, a
// host could only read an answer it did not understand as an answer with
// nothing in it.
func ViewToProto(v view.View) *rtav1.View {
	pb := viewToProto(v)
	if pb != nil {
		sayLegible(pb)
	}
	return pb
}

func viewToProto(v view.View) *rtav1.View {
	switch t := v.(type) {
	case nil:
		return nil
	case view.Text:
		return &rtav1.View{Kind: &rtav1.View_Text{Text: &rtav1.Text{
			Body: t.Body, Markdown: t.Markdown, Syntax: t.Syntax, Empty: t.Empty, Warnings: warningsToProto(t.Warnings),
		}}}
	case view.KeyValue:
		return &rtav1.View{Kind: &rtav1.View_KeyValue{KeyValue: &rtav1.KeyValue{
			Pairs: mapSlice(t.Pairs, func(p view.Pair) *rtav1.Pair {
				return &rtav1.Pair{Key: p.Key, Value: p.Value, Figure: p.Figure, Status: string(p.Status), Syntax: p.Syntax}
			}),
			Redacted: t.Redacted,
			Numbers:  t.Numbers,
			Warnings: warningsToProto(t.Warnings),
		}}}
	case view.Table:
		tbl := &rtav1.Table{
			Columns: mapSlice(t.Columns, func(c view.Column) *rtav1.Column {
				return &rtav1.Column{Name: c.Name, Kind: columnKindToProto(c.Kind), Priority: uint32Of(c.Priority), Role: columnRoleToProto(c.Role), Whole: c.Whole}
			}),
			Rows:     rowsToProto(t),
			Total:    int32Of(t.Total),
			More:     t.More,
			Redacted: t.Redacted,
			Tail:     t.Tail,
			Warnings: warningsToProto(t.Warnings),
			Empty:    t.Empty,
		}
		var cut []*rtav1.Error
		tbl.Page, cut = cursorToProto(t.Page)
		tbl.Warnings = append(tbl.Warnings, cut...)
		return &rtav1.View{Kind: &rtav1.View_Table{Table: tbl}}
	case view.Tree:
		return &rtav1.View{Kind: &rtav1.View_Tree{Tree: &rtav1.Tree{
			Roots: nodesToProto(t.Roots), Empty: t.Empty, Warnings: warningsToProto(t.Warnings),
		}}}
	case view.Chart:
		return &rtav1.View{Kind: &rtav1.View_Chart{Chart: &rtav1.Chart{
			Kind: chartKindToProto(t.Kind),
			Series: mapSlice(t.Series, func(s view.Series) *rtav1.Series {
				return &rtav1.Series{Name: s.Name, Points: s.Points}
			}),
			Unit: t.Unit, Max: t.Max, Labels: t.Labels, Mark: markToProto(t.Mark),
			Warnings: warningsToProto(t.Warnings),
		}}}
	case view.Sections:
		return &rtav1.View{Kind: &rtav1.View_Sections{Sections: &rtav1.Sections{
			Items: mapSlice(t.Items, func(s view.Section) *rtav1.Section {
				return &rtav1.Section{Id: s.ID, Title: s.Title, View: viewToProto(s.View)}
			}),
			Warnings: warningsToProto(t.Warnings),
			Empty:    t.Empty,
		}}}
	case view.Image:
		return &rtav1.View{Kind: &rtav1.View_Image{Image: &rtav1.Image{
			Data: t.Data, Alt: t.Alt, Page: t.Page, Warnings: warningsToProto(t.Warnings),
		}}}
	case *view.Error:
		if t == nil {
			return nil
		}
		return &rtav1.View{Kind: &rtav1.View_Error{Error: ErrorToProto(t)}}
	}
	// A type outside the union. The Go interface is closed by an unexported
	// method so this is unreachable from outside pkg/view, and a View with no
	// kind is what the host reads as the answer it cannot name, which is what
	// this is.
	return &rtav1.View{}
}

// markToProto and markFromProto carry a chart's mark. One that names no cell is
// the renderer's to leave out, as a label no point has is, so nothing is
// checked here.
func markToProto(m *view.Mark) *rtav1.Mark {
	if m == nil {
		return nil
	}
	return &rtav1.Mark{Series: int32Of(m.Series), Point: int32Of(m.Point), Label: m.Label}
}

func markFromProto(m *rtav1.Mark) *view.Mark {
	if m == nil {
		return nil
	}
	return &view.Mark{Series: int(m.GetSeries()), Point: int(m.GetPoint()), Label: m.GetLabel()}
}

func nodesToProto(in []view.Node) []*rtav1.Node {
	return mapSlice(in, func(n view.Node) *rtav1.Node {
		return &rtav1.Node{Label: n.Label, Detail: n.Detail, Children: nodesToProto(n.Children), Ref: nodeRef(n.Ref)}
	})
}

// nodeRef is what a node is called, or nothing where it is not a name a value may be
// (view.ValueOK), read on both sides. On the way out it is one node that cannot be
// opened in place of a whole answer lost: a file's name need not be UTF-8, and a
// string that is not is refused with the message it is in.
func nodeRef(ref string) string {
	if !view.ValueOK(view.KindName, ref) {
		return ""
	}
	return ref
}

// ViewFromProto decodes a view. nil in, nil out, which every renderer treats as
// "nothing to show"; a View of a kind this host does not know decodes to the
// error saying so (unknownForm), at the top of an answer and in a section's
// place alike.
func ViewFromProto(v *rtav1.View) view.View {
	if v == nil {
		return nil
	}
	switch k := v.Kind.(type) {
	case *rtav1.View_Text:
		return view.Text{Body: k.Text.GetBody(), Markdown: k.Text.GetMarkdown(), Syntax: syntaxWord(k.Text.GetSyntax()), Empty: k.Text.GetEmpty(),
			Warnings: warningsFromProto(k.Text.GetWarnings())}
	case *rtav1.View_KeyValue:
		return view.KeyValue{
			Pairs: mapSlice(k.KeyValue.GetPairs(), func(p *rtav1.Pair) view.Pair {
				return view.Pair{Key: p.GetKey(), Value: p.GetValue(), Figure: figureName(p.GetFigure()), Status: declaredGrade(p.GetStatus()), Syntax: syntaxWord(p.GetSyntax())}
			}),
			Redacted: k.KeyValue.GetRedacted(),
			Numbers:  wellFormedNumbers(k.KeyValue.GetNumbers()),
			Warnings: warningsFromProto(k.KeyValue.GetWarnings()),
		}
	case *rtav1.View_Table:
		t := view.Table{
			Columns: mapSlice(k.Table.GetColumns(), func(c *rtav1.Column) view.Column {
				return view.Column{Name: c.GetName(), Kind: columnKindFromProto(c.GetKind()), Priority: int(c.GetPriority()), Role: columnRoleFromProto(c.GetRole()), Whole: c.GetWhole()}
			}),
			Rows: mapSlice(k.Table.GetRows(), func(r *rtav1.Row) []string {
				return r.GetCells()
			}),
			Total:    int(k.Table.GetTotal()),
			More:     k.Table.GetMore(),
			Redacted: k.Table.GetRedacted(),
			Tail:     k.Table.GetTail(),
			Warnings: warningsFromProto(k.Table.GetWarnings()),
			Empty:    k.Table.GetEmpty(),
		}
		if p := k.Table.GetPage(); p != nil {
			t.Page = &view.Cursor{Next: p.GetNext(), Input: p.GetInput()}
		}
		t.Values = valuesFromProto(t.Columns, k.Table.GetRows())
		return t
	case *rtav1.View_Tree:
		return view.Tree{Roots: nodesFromProto(k.Tree.GetRoots()), Empty: k.Tree.GetEmpty(),
			Warnings: warningsFromProto(k.Tree.GetWarnings())}
	case *rtav1.View_Chart:
		return view.Chart{
			Kind: chartKindFromProto(k.Chart.GetKind()),
			Series: mapSlice(k.Chart.GetSeries(), func(s *rtav1.Series) view.Series {
				return view.Series{Name: s.GetName(), Points: s.GetPoints()}
			}),
			Unit:     k.Chart.GetUnit(),
			Max:      scaleTop(k.Chart.GetMax()),
			Labels:   k.Chart.GetLabels(),
			Mark:     markFromProto(k.Chart.GetMark()),
			Warnings: warningsFromProto(k.Chart.GetWarnings()),
		}
	case *rtav1.View_Sections:
		return view.Sections{
			Items: mapSlice(k.Sections.GetItems(), func(s *rtav1.Section) view.Section {
				return view.Section{ID: s.GetId(), Title: s.GetTitle(), View: ViewFromProto(s.GetView())}
			}),
			Warnings: warningsFromProto(k.Sections.GetWarnings()),
			Empty:    k.Sections.GetEmpty(),
		}
	case *rtav1.View_Image:
		return view.Image{
			Data: k.Image.GetData(), Alt: k.Image.GetAlt(), Page: k.Image.GetPage(), Warnings: warningsFromProto(k.Image.GetWarnings()),
		}
	case *rtav1.View_Error:
		return ErrorFromProto(k.Error)
	}
	return unknownForm(len(v.ProtoReflect().GetUnknown()) > 0)
}

func warningsToProto(in []view.Error) []*rtav1.Error {
	return mapSlice(in, func(w view.Error) *rtav1.Error { return ErrorToProto(&w) })
}

// warningsFromProto decodes the warnings any kind of view carries.
//
// A nil element is not reachable from the wire — proto.Unmarshal turns one
// into an empty message, verified — but this is a public package, and a nil
// deref here would take the host down over a value an embedder can construct
// by hand, so one decodes to an empty warning.
func warningsFromProto(in []*rtav1.Error) []view.Error {
	return mapSlice(in, func(w *rtav1.Error) view.Error {
		if e := ErrorFromProto(w); e != nil {
			return *e
		}
		return view.Error{}
	})
}

func nodesFromProto(in []*rtav1.Node) []view.Node {
	return mapSlice(in, func(n *rtav1.Node) view.Node {
		return view.Node{Label: n.GetLabel(), Detail: n.GetDetail(), Children: nodesFromProto(n.GetChildren()), Ref: nodeRef(n.GetRef())}
	})
}
