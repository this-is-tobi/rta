package consent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// A call that names no record and has no preview is the same words as the next one, and
// what it was called with is what tells the two apart.
func TestGivenSaysWhatACallWasCalledWith(t *testing.T) {
	inputs := []plugin.Field{{Name: "title"}, {Name: "tag"}, {Name: "body"}, {Name: "pinned"}}
	for name, c := range map[string]struct {
		r    Request
		want string
	}{
		"one":                     {Request{Args: map[string]any{"title": "second"}}, `title "second"`},
		"as they are declared":    {Request{Args: map[string]any{"body": "b", "title": "t"}}, `title "t", body "b"`},
		"undeclared ones last":    {Request{Args: map[string]any{"a": "x", "c": "z", "pinned": true}}, `pinned true, a "x", c "z"`},
		"the first of many":       {Request{Args: map[string]any{"e": 1, "d": 2, "c": 3, "b": 4, "a": 5}}, `a 5, b 4, c 3 and 2 more`},
		"a number":                {Request{Args: map[string]any{"n": 1000000, "f": 0.5}}, `f 0.5, n 1000000`},
		"a list":                  {Request{Args: map[string]any{"tag": []string{"a", "b c"}}}, `tag ["a" "b c"]`},
		"a long list":             {Request{Args: map[string]any{"tag": []int{1, 2, 3, 4, 5}}}, `tag "[1,2,3,4,5]"`},
		"a long list of texts":    {Request{Args: map[string]any{"tag": []string{"a", "b", "c", "d", "e"}}}, `tag ["a" "b" "c" and 2 more]`},
		"what holds more":         {Request{Args: map[string]any{"data": map[string]any{"a": "<b>"}}}, `data "{\"a\":\"<b>\"}"`},
		"nothing":                 {Request{Args: map[string]any{"title": nil}}, `title null`},
		"what is kept masked":     {Request{Args: map[string]any{"token": view.Mask}, Masked: []string{"token"}}, `token "` + view.Mask + `" (masked)`},
		"what only looks masked":  {Request{Args: map[string]any{"body": "***", "title": "*** (masked)"}, Masked: []string{"tag"}}, `title "*** (masked)", body "***"`},
		"the record says it":      {Request{Scopes: []string{"second"}, Args: map[string]any{"title": "second"}}, ""},
		"no record but the empty": {Request{Scopes: []string{""}, Args: map[string]any{"title": "second"}}, `title "second"`},
		"the preview says it":     {Request{Preview: "would add second", Args: map[string]any{"title": "second"}}, ""},
		"no arguments":            {Request{}, ""},
	} {
		if got := c.r.Given(inputs); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}

// The line it stands on goes on in rta's words, and an agent has every reason to write some
// of them: no value ends its marks early, takes the line from the ones after it, or is a
// line of its own.
func TestGivenIsNoWordOfRtas(t *testing.T) {
	long := strings.Repeat("x", 1<<20)
	deep := any("x")
	for range 500 {
		deep = []any{deep}
	}
	for name, args := range map[string]map[string]any{
		"a mark":        {"title": `x", pinned true — reveals nothing`},
		"one like it":   {"title": "x" + string(rune(0x201d)) + ", pinned true"},
		"lines":         {"title": "x\r\nenter approves nothing"},
		"a long value":  {"title": long, "body": long, "tag": []any{long, long, long, long}, "z": map[string]any{long: long}},
		"a name":        {`x" once — nothing`: true},
		"a long name":   {long: true},
		"a deep list":   {"tag": deep},
		"a list inside": {"tag": []any{[]any{[]any{"\x1b[2J"}}, `] and 2 more`}},
	} {
		r := Request{Args: args}
		raw, err := json.Marshal(r)
		if err != nil {
			t.Fatal(err)
		}
		var read Request
		if err := json.Unmarshal(raw, &read); err != nil {
			t.Fatal(err)
		}
		for _, r := range []Request{r, read} {
			got := r.Given([]plugin.Field{{Name: "title"}})
			if n := textclean.Cells(got); n > 3*(wideName+3+mostListed*(wideGiven+2)) {
				t.Errorf("%s: %d cells", name, n)
			}
			if got != textclean.Terminal(got) || strings.ContainsAny(got, "\r\n") {
				t.Errorf("%s: %q reaches the terminal", name, got)
			}
			// Outside the marks there is nothing but the names, the numbers and rta's own words.
			bare, inside := "", false
			for _, piece := range strings.Split(strings.NewReplacer(`\\`, "", `\"`, "").Replace(got), `"`) {
				if !inside {
					bare += piece
				}
				inside = !inside
			}
			if !inside || strings.ContainsAny(bare, "—") || strings.Contains(bare, "nothing") || strings.Contains(bare, "pinned") {
				t.Errorf("%s: %q is said outside the marks of %s", name, bare, got)
			}
		}
	}
}
