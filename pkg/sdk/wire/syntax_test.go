package wire

import (
	"strings"
	"testing"

	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"

	"github.com/this-is-tobi/rta/pkg/view"
)

// A plugin's word reaches a report as the label of a code block and a screen as a word
// over the result, so one that is not a word is dropped, and the text kept.
func TestASyntaxThatIsNoWordIsDroppedOnTheWayIn(t *testing.T) {
	for word, want := range map[string]string{
		"yaml": "yaml", "c++": "c++", "": "", "YAML": "", "yaml\n# heading": "", "a b": "", strings.Repeat("a", 33): "",
	} {
		text, ok := ViewFromProto(&rtav1.View{Kind: &rtav1.View_Text{Text: &rtav1.Text{Body: "a: 1", Syntax: word}}}).(view.Text)
		if !ok || text.Body != "a: 1" || text.Syntax != want {
			t.Errorf("a text in %q came back as %+v, want the syntax %q", word, text, want)
		}
		page, ok := ViewFromProto(&rtav1.View{Kind: &rtav1.View_KeyValue{KeyValue: &rtav1.KeyValue{
			Pairs: []*rtav1.Pair{{Key: "body", Value: "a: 1", Syntax: word}},
		}}}).(view.KeyValue)
		if !ok || page.Pairs[0].Value != "a: 1" || page.Pairs[0].Syntax != want {
			t.Errorf("a line in %q came back as %+v, want the syntax %q", word, page, want)
		}
	}
}
