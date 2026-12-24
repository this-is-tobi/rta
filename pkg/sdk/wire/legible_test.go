package wire

import (
	"reflect"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	"github.com/this-is-tobi/rta/pkg/view"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

// arrived is v as the host reads it, having gone over the wire.
func arrived(t *testing.T, v view.View) view.View {
	t.Helper()
	sent, err := proto.Marshal(AnswerToProto(v))
	if err != nil {
		t.Fatalf("%T is refused by the wire: %v", v, err)
	}
	var got rtav1.CallResponse
	if err := proto.Unmarshal(sent, &got); err != nil {
		t.Fatal(err)
	}
	return AnswerFromProto(&got)
}

// holds is whether any string of v is one is says it is.
func holds(v view.View, is func(string) bool) (found bool) {
	view.MapStrings(v, func(s string) string { found = found || is(s); return s })
	return found
}

const (
	odd   = "caf\xe9"
	shown = "caf\ufffd"
)

// One value somebody stored in another encoding failed the whole answer, as an error about
// talking to the plugin. It arrives, wherever it is in whichever kind of view, and says that
// it is not whole.
func TestAnAnswerWithBytesThatAreNotTextArrives(t *testing.T) {
	warned := []view.Error{{Code: "site.slow", Message: odd}}
	for name, v := range map[string]view.View{
		"text":  view.Text{Body: odd, Warnings: warned},
		"pairs": view.KeyValue{Pairs: []view.Pair{{Key: odd, Value: odd}}, Redacted: []string{odd}, Numbers: map[string]float64{odd: 1, "free": 2}},
		"table": view.Table{Columns: []view.Column{{Name: odd}}, Rows: [][]string{{"plain"}, {odd}}, Empty: odd},
		"tree":  view.Tree{Roots: []view.Node{{Label: "all", Children: []view.Node{{Label: odd}}}}},
		"chart": view.Chart{Kind: view.ChartBar, Series: []view.Series{{Name: odd, Points: []float64{1}}}, Labels: []string{odd}},
		"image": view.Image{Data: []byte{0xff, 0xd8}, Alt: odd},
		"page":  view.Sections{Items: []view.Section{{ID: "a", Title: odd, View: view.Text{Body: odd}}}},
	} {
		got := arrived(t, v)
		if holds(got, func(s string) bool { return strings.Contains(s, "\xe9") }) {
			t.Errorf("%s: a byte that is not text arrived in %+v", name, got)
		}
		if !holds(got, func(s string) bool { return s == shown }) {
			t.Errorf("%s: %q is not in %+v", name, shown, got)
		}
		warnings := view.WarningsOf(got)
		if len(warnings) == 0 || warnings[len(warnings)-1].Code != "plugin.view.text" || warnings[len(warnings)-1].Advisory {
			t.Errorf("%s: nothing says a part of it did not come: %+v", name, warnings)
		}
	}
	failed := ErrorFromProto(ErrorToProto(view.Errorf("site.failed", "no unit %s", odd)))
	if want := "no unit " + shown; failed.Message != want {
		t.Errorf("a failure says %q, want %q", failed.Message, want)
	}
}

// A line the page masks is masked by its name, and both are changed alike: named as it was
// sent and masked as it was, the value was drawn in the clear.
func TestAMaskedLineWhoseNameIsNotTextStaysMasked(t *testing.T) {
	got := arrived(t, view.KeyValue{Pairs: []view.Pair{{Key: odd, Value: "x"}}, Redacted: []string{odd}}).(view.KeyValue)
	if !got.IsRedacted(got.Pairs[0].Key) {
		t.Errorf("the line %q is no longer among the masked %q", got.Pairs[0].Key, got.Redacted)
	}
}

// What is handed back is another thing once it was changed: the name a key acts on, and the
// place a list goes on from. Neither is sent, and nothing else of the answer is touched.
func TestWhatIsHandedBackIsNeverSentChanged(t *testing.T) {
	named := []view.Column{{Name: "Name", Kind: view.KindName}}
	names := view.Table{Columns: named}
	names.Add(view.Name("web-1"))
	names.Add(view.Name(odd))
	for how, sent := range map[string]view.Table{
		"built with view.Name": names,
		"cells alone":          {Columns: named, Rows: [][]string{{"web-1"}, {odd}}},
		"cells and values":     {Columns: named, Rows: [][]string{{"web-1"}, {odd}}, Values: [][]string{{"web-1"}, {odd}}},
		"values alone odd":     {Columns: named, Rows: [][]string{{"web-1"}, {"cafe"}}, Values: [][]string{nil, {odd}}},
	} {
		got := arrived(t, sent).(view.Table)
		if v := got.Value(0, 0); v != "" && v != "web-1" || got.Rows[0][0] != "web-1" {
			t.Errorf("%s: the name beside it is %q of value %q", how, got.Rows[0][0], got.Value(0, 0))
		}
		if len(got.Values) > 1 && len(got.Values[1]) > 0 && got.Values[1][0] != "" {
			t.Errorf("%s: a name that is not text was sent as %q", how, got.Values[1][0])
		}
		if want := view.Name(odd).Text; got.Rows[1][0] != want || len(got.Warnings) != 0 {
			t.Errorf("%s: a name that is not text is drawn as %q, want %q, saying %+v", how, got.Rows[1][0], want, got.Warnings)
		}
	}
	read := arrived(t, view.Table{Columns: named, Rows: [][]string{{odd}}, Values: [][]string{{"cafe"}}}).(view.Table)
	if read.Value(0, 0) != "cafe" || read.Rows[0][0] != shown {
		t.Errorf("a name beside a drawing that is not text arrived as %q of value %q", read.Rows[0][0], read.Value(0, 0))
	}

	note := arrived(t, view.Table{Columns: []view.Column{{Name: "Note"}}, Rows: [][]string{{odd}}}).(view.Table)
	if note.Rows[0][0] != shown || len(note.Warnings) != 1 {
		t.Errorf("a sentence that is not text arrived as %q, saying %+v", note.Rows[0][0], note.Warnings)
	}

	list := arrived(t, view.Table{Columns: []view.Column{{Name: "Key"}}, Rows: [][]string{{"a"}}, Page: &view.Cursor{Next: odd, Input: "after"}}).(view.Table)
	if list.Page != nil || len(list.Warnings) != 1 || list.Warnings[0].Code != "plugin.view.cursor" {
		t.Errorf("a list that goes on from a name that is not text arrived with %+v and %+v", list.Page, list.Warnings)
	}
}

// The handler may keep what it answered with, and answer another call with it.
func TestTheAnswerAHandlerKeepsIsLeftAsItIs(t *testing.T) {
	kept := func() []view.View {
		return []view.View{
			view.Table{Columns: []view.Column{{Name: "Key", Kind: view.KindName}, {Name: "Note"}}, Rows: [][]string{{odd, odd}}, Values: [][]string{{odd, "b"}}, Redacted: []string{odd}},
			view.KeyValue{Pairs: []view.Pair{{Key: "a", Value: odd}}, Numbers: map[string]float64{odd: 1}},
			view.Chart{Kind: view.ChartBar, Series: []view.Series{{Name: "s", Points: []float64{1}}}, Labels: []string{odd}},
		}
	}
	for i, v := range kept() {
		arrived(t, v)
		if want := kept()[i]; !reflect.DeepEqual(v, want) {
			t.Errorf("%T was sent, and is %+v now, want %+v", v, v, want)
		}
	}
}

// Any string of a view may be the odd one, whatever field it is in and at whatever depth.
func TestNoStringOfAnAnswerFailsItOnTheWire(t *testing.T) {
	var fill func(v reflect.Value, at string, try func(at string))
	fill = func(v reflect.Value, at string, try func(at string)) {
		switch v.Kind() {
		case reflect.String:
			v.SetString(odd)
			try(at)
			v.SetString("a")
		case reflect.Struct:
			for i := range v.NumField() {
				if v.Type().Field(i).IsExported() {
					fill(v.Field(i), at+"."+v.Type().Field(i).Name, try)
				}
			}
		case reflect.Slice:
			if v.Type().Elem().Kind() == reflect.Uint8 || strings.Count(at, "[]") > 4 {
				return
			}
			v.Set(reflect.MakeSlice(v.Type(), 1, 1))
			fill(v.Index(0), at+"[]", try)
		case reflect.Pointer:
			v.Set(reflect.New(v.Type().Elem()))
			fill(v.Elem(), at, try)
		}
	}
	tried := 0
	for _, v := range []view.View{&view.Text{}, &view.KeyValue{}, &view.Table{}, &view.Tree{}, &view.Chart{}, &view.Image{}} {
		at := reflect.ValueOf(v).Elem()
		fill(at, at.Type().Name(), func(where string) {
			tried++
			if _, err := proto.Marshal(AnswerToProto(at.Interface().(view.View))); err != nil {
				t.Errorf("%s: %v", where, err)
			}
		})
	}
	if tried < 30 {
		t.Errorf("%d strings were tried, want every one of a view", tried)
	}
}

// An answer that is text from end to end is sent as it is, with nothing said about it.
func TestAnAnswerThatIsTextIsSentAsItIs(t *testing.T) {
	v := view.Text{Body: "caf\u00e9 \ufffd"}
	if got := arrived(t, v); !reflect.DeepEqual(got, v) {
		t.Errorf("%+v arrived as %+v", v, got)
	}
}
