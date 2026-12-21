package plugin

import (
	"errors"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

func titled(title string) Plugin {
	p := validPlugin()
	p.Capabilities[0].Title = title
	return p
}

// A title is drawn in a tile's head, on one line beside the ID, so what would
// break that line, reorder it or go unseen in it is refused where the author
// is, and the refusal says which rule by its code.
func TestATitleThatCouldNotHeadATileIsRefused(t *testing.T) {
	for _, tc := range []struct{ name, title, code string }{
		{"too long", strings.Repeat("a", 25), "plugin.title.long"},
		{"two lines", "Pods\nhidden", "plugin.title.lines"},
		{"carriage return", "Pods\rx", "plugin.title.lines"},
		{"line separator", "Pods\u2028x", "plugin.title.lines"},
		{"escape", "\x1b[31mPods", "plugin.title.character"},
		{"tab", "Pods\tx", "plugin.title.character"},
		{"eight-bit CSI", "Pods\u009bx", "plugin.title.character"},
		{"bidi override", "Pods\u202e", "plugin.title.character"},
		{"zero width joiner", "Po\u200dds", "plugin.title.character"},
		{"soft hyphen", "Po\u00adds", "plugin.title.character"},
		{"leading space", " Pods", "plugin.title.space"},
		{"trailing space", "Pods ", "plugin.title.space"},
		{"only space", " ", "plugin.title.space"},
		{"no-break space", "Pods\u00a0", "plugin.title.space"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := titled(tc.title).Validate()
			var verr *view.Error
			if !errors.As(err, &verr) {
				t.Fatalf("title %q: Validate = %v, want a coded refusal", tc.title, err)
			}
			if verr.Code != tc.code {
				t.Errorf("title %q: code %q, want %q (%s)", tc.title, verr.Code, tc.code, verr.Message)
			}
			if !strings.Contains(verr.Message, `"demo.item.list"`) {
				t.Errorf("the refusal does not name the capability: %s", verr.Message)
			}
		})
	}
}

// The length is counted in characters and not bytes, and a title at the limit,
// one with inner spaces and one outside ASCII are all titles.
func TestATitleWithinTheRulesIsTaken(t *testing.T) {
	for _, title := range []string{"", "Pods", "Secret store", strings.Repeat("é", 24), "Données", "網路"} {
		if err := titled(title).Validate(); err != nil {
			t.Errorf("title %q refused: %v", title, err)
		}
	}
}
