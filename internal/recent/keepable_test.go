package recent

import (
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// notAKey is a value shaped like a credential, put together here so that no
// file holds one whole.
var notAKey = strings.Join([]string{"sk", "live", "notreal"}, "_")

// Whether a value may be written to the file at all is one question, whichever
// list it is for, and it is asked apart from whether the value is worth
// offering: a toggle and a closed set are no use on a completion list and give
// nothing away, and a credential is refused whatever it would be good for.
func TestWhatMayBeKeptIsAskedApartFromWhatIsWorthOffering(t *testing.T) {
	for name, tc := range map[string]struct {
		field          plugin.Field
		value          string
		keep, offering bool
	}{
		"an ordinary value":      {str("bucket"), "mine", true, true},
		"a path":                 {path("file"), "./hosts", true, true},
		"a number":               {plugin.Field{Name: "limit", Type: plugin.Int}, "5", true, true},
		"a duration":             {plugin.Field{Name: "timeout", Type: plugin.Duration}, "30s", true, true},
		"one of a list":          {plugin.Field{Name: "tag", Type: plugin.StringSlice}, "team", true, true},
		"a toggle":               {plugin.Field{Name: "all", Type: plugin.Bool}, "true", true, false},
		"one of a closed set":    {plugin.Field{Name: "type", Type: plugin.String, Options: []string{"a", "mx"}}, "mx", true, false},
		"a secret":               {plugin.Field{Name: "value", Type: plugin.Secret}, "x", false, false},
		"a list of secrets":      {plugin.Field{Name: "data", Type: plugin.SecretSlice}, "x", false, false},
		"free text":              {plugin.Field{Name: "body", Type: plugin.Text}, "x", false, false},
		"a field named for one":  {str("api-token"), "x", false, false},
		"a key named for one":    {plugin.Field{Name: "id", Type: plugin.String, Config: "secret-key"}, "x", false, false},
		"a header that is one":   {str("header"), "X-Api-Key: " + notAKey, false, true},
		"a URL with a password":  {str("url"), "https://user:pw@example.com", false, true},
		"a URL with a signature": {str("url"), "https://example.com/?sig=" + notAKey, false, true},
		"text drawn as another":  {str("name"), "we\u202elcome", false, true},
		"two lines":              {str("name"), "one\ntwo", false, true},
		"nothing":                {str("name"), "", false, true},
		"the longest kept":       {str("name"), strings.Repeat("a", maxValue), true, true},
		"one past it":            {str("name"), strings.Repeat("a", maxValue+1), false, true},
	} {
		if got := keepable(tc.field, tc.value); got != tc.keep {
			t.Errorf("%s: keepable = %v, want %v", name, got, tc.keep)
		}
		if got := worthOffering(tc.field); tc.keep && got != tc.offering {
			t.Errorf("%s: worthOffering = %v, want %v", name, got, tc.offering)
		}
	}
}
