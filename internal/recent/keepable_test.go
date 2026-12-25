package recent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// notAKey is a value shaped like a credential, put together here so that no
// file holds one whole.
var notAKey = strings.Join([]string{"sk", "live", "notreal"}, "_")

// aToken is a value of the shape a provider gives its tokens, put together here
// for the same reason.
var aToken = "gh" + "p_" + strings.Repeat("n0", 18)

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
		"a / in that password":   {str("url"), "https://user:p/w@example.com", false, true},
		"a % in that password":   {str("url"), "https://user:p%w@example.com/x", false, true},
		"one of no page's":       {str("url"), "//user:p/w@example.com/x", false, true},
		"digits before the /":    {str("url"), "https://user:2024/pw@example.com/x", false, true},
		"no port before the /":   {str("url"), "https://user:/pw@example.com/x", false, true},
		"a # there":              {str("url"), "https://user:#pw@example.com/x", false, true},
		"a ? there":              {str("url"), "https://user:80?pw@example.com/x", false, true},
		"a blank there":          {str("url"), "https://user:my p/w@example.com/x", false, true},
		"a scheme cut short":     {str("url"), "https:/user:p/w@example.com/x", false, true},
		"no scheme":              {str("host"), "user:pw@example.com", false, true},
		"the @ written %40":      {str("url"), "user:p/w%40example.com/x", false, true},
		"the second of two":      {str("url"), "https://a.example,https://user:p/w@example.com", false, true},
		"one in a longer value":  {str("dsn"), "jdbc:postgresql://user:p/w@example.com/x", false, true},
		"a token no URL holds":   {str("url"), "https://t%k/en@example.com", false, true},
		"an @ in a path":         {str("url"), "https://example.com/@types/node", true, true},
		"a mail in a query":      {str("url"), "https://example.com/x?mail=ana@example.org", true, true},
		"a repository":           {str("repo"), "git@example.com:org/x.git", true, true},
		"who signs in, no more":  {str("ssh"), "me@example.com:22", true, true},
		"an image by its digest": {str("image"), "registry.example:5000/web:1@sha256:0a1b", true, true},
		"a URL with a signature": {str("url"), "https://example.com/?sig=" + notAKey, false, true},
		"a provider's token":     {str("name"), aToken, false, true},
		"a token in a sentence":  {str("name"), "use " + aToken + " here", false, true},
		"an assignment of one":   {str("name"), "DB_PASSWORD=" + "notreal", false, true},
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

// A value written before there was a rule against it is offered to nobody, and is
// gone from the file with the next thing written to it, whichever input that is
// for: the token somebody once pasted into the wrong box, and what another program
// put there to be drawn as something it is not.
func TestAValueKeptBeforeTheRuleIsNeitherOfferedNorLeftInTheFile(t *testing.T) {
	isolated(t)
	c := capWith("demo.run", str("name"), str("other"))
	planted := file{
		Inputs: Values{
			Key("", c.ID, "name"):  {"mine", aToken, "we\u202elcome", "yours"},
			Key("", c.ID, "other"): {aToken},
		},
		Order: []string{Key("", c.ID, "name"), Key("", c.ID, "other")},
	}
	data, err := json.Marshal(planted)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(Path(), data, 0o600); err != nil {
		t.Fatal(err)
	}
	used := Load()
	if got := used.For("", c.ID, "name"); !slices.Equal(got, []string{"mine", "yours"}) {
		t.Errorf("what is offered is %q, want only the two ordinary values", got)
	}
	if got := used.For("", c.ID, "other"); len(got) != 0 {
		t.Errorf("a token is offered back: %q", got)
	}
	Record(plugin.SurfaceCLI, capWith("demo.other", str("id")), "", map[string]any{"id": "7"})
	raw, err := os.ReadFile(Path())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), aToken) || strings.Contains(string(raw), "lcome") {
		t.Errorf("the next write left it in the file: %s", raw)
	}
	if got := Load(); !slices.Equal(got.For("", c.ID, "name"), []string{"mine", "yours"}) || got.Used(c.ID, "other") {
		t.Errorf("after the next write the shortlists are %v", got)
	}
}
