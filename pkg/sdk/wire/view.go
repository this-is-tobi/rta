package wire

import (
	"math"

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
// any.
func rowsToProto(t view.Table) []*rtav1.Row {
	if len(t.Rows) == 0 {
		return nil
	}
	out := make([]*rtav1.Row, len(t.Rows))
	for i, cells := range t.Rows {
		out[i] = &rtav1.Row{Cells: cells}
		if i < len(t.Values) && len(t.Values[i]) > 0 {
			values := make([]string, len(cells))
			copy(values, t.Values[i])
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

// ErrorToProto encodes a *view.Error. nil in, nil out.
func ErrorToProto(e *view.Error) *rtav1.Error {
	if e == nil {
		return nil
	}
	return &rtav1.Error{
		Code:      e.Code,
		Message:   e.Message,
		Hint:      e.Hint,
		Retryable: e.Retryable,
		Refusal:   e.Refusal,
		Advisory:  e.Advisory,
		Input:     e.Input,
		Presented: e.Presented,
	}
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
	}
}

// ViewToProto encodes a view.
//
// A nil view encodes as a View with no kind set, which is legal and means
// "nothing to show" — a handler that returned no view, or a section with a
// heading and nothing under it. It is not an error and no renderer treats it
// as one.
func ViewToProto(v view.View) *rtav1.View {
	switch t := v.(type) {
	case nil:
		return &rtav1.View{}
	case view.Text:
		return &rtav1.View{Kind: &rtav1.View_Text{Text: &rtav1.Text{
			Body: t.Body, Markdown: t.Markdown, Empty: t.Empty, Warnings: warningsToProto(t.Warnings),
		}}}
	case view.KeyValue:
		return &rtav1.View{Kind: &rtav1.View_KeyValue{KeyValue: &rtav1.KeyValue{
			Pairs: mapSlice(t.Pairs, func(p view.Pair) *rtav1.Pair {
				return &rtav1.Pair{Key: p.Key, Value: p.Value, Figure: p.Figure}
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
			Redacted: t.Redacted,
			Tail:     t.Tail,
			Warnings: warningsToProto(t.Warnings),
			Empty:    t.Empty,
		}
		if t.Page != nil {
			tbl.Page = &rtav1.Cursor{Next: t.Page.Next, Input: t.Page.Input}
		}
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
			Unit: t.Unit, Max: t.Max, Labels: t.Labels,
			Warnings: warningsToProto(t.Warnings),
		}}}
	case view.Sections:
		return &rtav1.View{Kind: &rtav1.View_Sections{Sections: &rtav1.Sections{
			Items: mapSlice(t.Items, func(s view.Section) *rtav1.Section {
				return &rtav1.Section{Id: s.ID, Title: s.Title, View: ViewToProto(s.View)}
			}),
			Warnings: warningsToProto(t.Warnings),
			Empty:    t.Empty,
		}}}
	case *view.Error:
		return &rtav1.View{Kind: &rtav1.View_Error{Error: ErrorToProto(t)}}
	}
	// A type outside the union. The Go interface is closed by an unexported
	// method so this is unreachable from outside pkg/view, and encoding it as
	// "nothing to show" is the same thing every renderer already does with a
	// view it cannot name.
	return &rtav1.View{}
}

func nodesToProto(in []view.Node) []*rtav1.Node {
	return mapSlice(in, func(n view.Node) *rtav1.Node {
		return &rtav1.Node{Label: n.Label, Detail: n.Detail, Children: nodesToProto(n.Children)}
	})
}

// ViewFromProto decodes a view. An unset kind decodes to nil, which every
// renderer treats as "nothing to show".
func ViewFromProto(v *rtav1.View) view.View {
	if v == nil {
		return nil
	}
	switch k := v.Kind.(type) {
	case *rtav1.View_Text:
		return view.Text{Body: k.Text.GetBody(), Markdown: k.Text.GetMarkdown(), Empty: k.Text.GetEmpty(),
			Warnings: warningsFromProto(k.Text.GetWarnings())}
	case *rtav1.View_KeyValue:
		return view.KeyValue{
			Pairs: mapSlice(k.KeyValue.GetPairs(), func(p *rtav1.Pair) view.Pair {
				return view.Pair{Key: p.GetKey(), Value: p.GetValue(), Figure: figureName(p.GetFigure())}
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
	case *rtav1.View_Error:
		return ErrorFromProto(k.Error)
	}
	return nil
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
		return view.Node{Label: n.GetLabel(), Detail: n.GetDetail(), Children: nodesFromProto(n.GetChildren())}
	})
}
