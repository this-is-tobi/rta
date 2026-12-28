package plugin

import (
	"strings"
	"testing"
)

// A group is a heading over a block of boxes and nothing else. A name that
// cannot be drawn as one row, or that is not the lowercase word the others are,
// is refused where the author is.
func TestAGroupIsAShortLowercasePrintableName(t *testing.T) {
	for _, tc := range []struct {
		group   string
		wantSub string
	}{
		{"", ""},
		{"network", ""},
		{"tls", ""},
		{"read replica", ""},
		{"a", ""},
		{strings.Repeat("a", 24), ""},
		{strings.Repeat("a", 25), "24"},
		{"Network", "lowercase"},
		{" network", "space"},
		{"network ", "space"},
		{"net\twork", "printable"},
		{"net\nwork", "printable"},
		{"réseau", "printable"},
		{"net\x1b[31mwork", "printable"},
		{"net\x7fwork", "printable"},
	} {
		p := validPlugin()
		p.Capabilities[0].Inputs = append(p.Capabilities[0].Inputs,
			Field{Name: "host", Type: String, Group: tc.group})
		err := p.Validate()
		switch {
		case tc.wantSub == "" && err != nil:
			t.Errorf("group %q refused: %v", tc.group, err)
		case tc.wantSub != "" && (err == nil || !strings.Contains(err.Error(), tc.wantSub)):
			t.Errorf("group %q: err = %v, want %q", tc.group, err, tc.wantSub)
		}
	}
}

// A heading changes nothing about who may supply the input, so a credential can
// be headed like any other box.
func TestAGroupOnASecretInputIsAccepted(t *testing.T) {
	p := validPlugin()
	p.Capabilities[0].Inputs = append(p.Capabilities[0].Inputs,
		Field{Name: "password", Type: Secret, Local: true, EnvFallback: true, Group: "credentials"})
	if err := p.Validate(); err != nil {
		t.Errorf("a grouped secret is refused: %v", err)
	}
}
