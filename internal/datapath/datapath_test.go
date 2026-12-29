package datapath

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/internal/textclean"
)

// decoded is a document as encoding/json reads one.
type decoded struct{}

func (decoded) Kind(v any) string {
	switch v.(type) {
	case map[string]any:
		return Mapping
	case []any:
		return List
	case string:
		return "string"
	case nil:
		return "null"
	}
	return "number"
}

func (decoded) Items(v any) []any { return v.([]any) }

func (decoded) Get(v any, key string) (any, bool, error) {
	if key == "fails" {
		return nil, false, errAsked
	}
	under, has := v.(map[string]any)[key]
	return under, has, nil
}

func (decoded) Keys(v any) []string { return slices.Sorted(maps.Keys(v.(map[string]any))) }

var errAsked = errors.New("asked")

func find(t *testing.T, doc, path string) (string, error) {
	t.Helper()
	var root any
	if err := json.Unmarshal([]byte(doc), &root); err != nil {
		t.Fatal(err)
	}
	read, err := Parse(path)
	if err != nil {
		t.Fatalf("Parse(%q): %v", path, err)
	}
	part, err := read.Find(decoded{}, root)
	if err != nil {
		return "", err
	}
	raw, err := json.Marshal(part)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw), nil
}

const manifest = `{"$ref": "x", "metadata": {"name": "web", "labels": {"app.kubernetes.io/name": "w", "it's": 1, "a\"b": 2, "": 3, "a b": 4}},
	"spec": {"replicas": 3, "none": null, "empty": [], "0": "zero", "containers": [
		{"name": "web", "image": "nginx", "ports": [{"port": 80}, {"port": 443}]},
		{"name": "side", "image": "envoy", "ports": []},
		{"name": "log"}, 7]}, "grid": [[1, 2], [3], []]}`

func TestAPathNamesOnePart(t *testing.T) {
	for path, want := range map[string]string{
		"metadata.name": `"web"`, ".metadata.name": `"web"`, "$.metadata.name": `"web"`, `["metadata"]["name"]`: `"web"`, `$['metadata'].name`: `"web"`,
		`metadata.labels["app.kubernetes.io/name"]`: `"w"`, `metadata.labels['app.kubernetes.io/name']`: `"w"`,
		`metadata.labels["it's"]`: "1", `metadata.labels['a"b']`: "2", `metadata.labels[""]`: "3", "metadata.labels.a b": "4",
		// A $ is the document by itself, and part of a key otherwise.
		"$ref": `"x"`, ".$ref": `"x"`, "$.$ref": `"x"`,
		"spec.replicas": "3", "spec.none": "null", "spec.empty": "[]", "spec.0": `"zero"`,
		"spec.containers[0].image": `"nginx"`, "spec.containers[-3].image": `"envoy"`, "spec.containers[-1]": "7", "spec.containers[-4].name": `"web"`,
		"spec.containers[0].ports[1].port": "443",
		// What lacks the rest is left out, and all that was found is one list.
		"spec.containers[*].name": `["web","side","log"]`, "spec.containers[*].image": `["nginx","envoy"]`,
		"spec.containers[*].ports": `[[{"port":80},{"port":443}],[]]`, "spec.containers[*].ports[*].port": "[80,443]", "spec.containers[*].ports[0].port": "[80]",
		"grid[*]": "[[1,2],[3],[]]", "grid[*][*]": "[1,2,3]", "grid[*][0]": "[1,3]", "grid[0][*]": "[1,2]",
		// Nothing was looked for in vain here.
		"spec.empty[*]": "[]", "spec.empty[*].name": "[]", "spec.containers[1].ports[*].port": "[]",
	} {
		if got, err := find(t, manifest, path); err != nil || got != want {
			t.Errorf("%s = %s, %v, want %s", path, got, err, want)
		}
	}
	for _, path := range []string{"", ".", "$"} {
		if got, err := find(t, "[1]", path); err != nil || got != "[1]" {
			t.Errorf("%q = %s, %v, want the document", path, got, err)
		}
	}
	for _, path := range []string{"[0]", ".[0]", "$[0]", "[-1]"} {
		if got, err := find(t, "[1]", path); err != nil || got != "1" {
			t.Errorf("%q = %s, %v, want 1", path, got, err)
		}
	}
}

// **What is not there is an error that says how far the path went**, and what a
// person would go and look at the document for.
func TestWhatIsNotThereSaysWhatIs(t *testing.T) {
	for path, want := range map[string]string{
		"spec.replica": "the path stops at spec, a mapping with no key replica" +
			" | did you mean replicas? the keys there are 0, containers, empty, none and replicas",
		"sepc": "the document is a mapping with no key sepc | did you mean spec? the keys there are $ref, grid, metadata and spec",
		"$.metadata.labels.app": "the path stops at metadata.labels, a mapping with no key app" +
			` | did you mean ["app.kubernetes.io/name"]? the keys there are [""], ["a b"], ['a"b'], ["app.kubernetes.io/name"] and ["it's"]`,
		"$ref.x":                 "the path stops at $ref, a string, which has nothing in it to name | leave out what comes after it: the path ends there",
		"spec.none[0]":           "the path stops at spec.none, a null, which has nothing in it to name | leave out what comes after it: the path ends there",
		"spec.containers[4]":     "the path stops at spec.containers, a list of 4 with no item [4] | its items are [0] to [3], and [-1] is the last",
		"spec.containers[-5].x":  "the path stops at spec.containers, a list of 4 with no item [-5] | its items are [0] to [3], and [-1] is the last",
		"spec.empty[0]":          "the path stops at spec.empty, a list of 0 with no item [0] | it has nothing in it",
		"spec.containers.image":  "the path stops at spec.containers, a list of 4, which has items and no keys | say which item: [0] is the first, [-1] the last, and [*] every one",
		"metadata[0]":            "the path stops at metadata, a mapping, which has keys and no items | the keys there are labels and name",
		"spec.containers[0][*]":  "the path stops at spec.containers[0], a mapping, which has keys and no items | the keys there are image, name and ports",
		"spec.containers[*].img": "no item has what the path asks for: the path stops at spec.containers[*], a mapping with no key img | the keys there are image, name and ports",
		// Of the items, the one that went furthest.
		"spec.containers[*].ports[0].prt": "no item has what the path asks for: the path stops at spec.containers[*].ports[0], a mapping with no key prt" +
			" | did you mean port? the key there is port",
	} {
		_, err := find(t, manifest, path)
		var missing *Missing
		if !errors.As(err, &missing) {
			t.Errorf("%s: %v, want a *Missing", path, err)
		} else if got := missing.Says + " | " + missing.Hint; got != want {
			t.Errorf("%s:\n%s\nwant\n%s", path, got, want)
		}
	}
	// One item has all that was asked for, which is nothing.
	if got, err := find(t, `[{}, {"p": []}]`, "[*].p[*].x"); err != nil || got != "[]" {
		t.Errorf("an empty list beside an item without one: %s, %v", got, err)
	}
	if _, err := find(t, `[{}, {"spec": {"nme": 1}}, {"spec": {}}]`, "[*].spec.name"); err == nil || !strings.Contains(err.Error(), "stops at [*].spec, a mapping") || !strings.Contains(err.(*Missing).Hint, "mean nme?") {
		t.Errorf("of items that stop at different places: %v", err)
	}
	if _, err := find(t, "{}", "a"); err == nil || err.(*Missing).Hint != "it has no keys" {
		t.Errorf("a key of an empty mapping: %v", err)
	}
	if _, err := find(t, "7", "a"); err == nil || !strings.HasPrefix(err.Error(), "the document is a number") || err.(*Missing).Hint != "leave the path out for all there is" {
		t.Errorf("a key of a number: %v", err)
	}
	if _, err := find(t, `[{"a":1},{}]`, "[*].fails"); !errors.Is(err, errAsked) {
		t.Errorf("an error of the document's: %v", err)
	}
}

// The keys are whoever wrote the document's, and the path may be copied from it.
func TestARefusalRepeatsLittleAndNothingHidden(t *testing.T) {
	long := strings.Repeat("k", 5000)
	doc, err := json.Marshal(map[string]any{"a\x1b[31m": 1, "b\u202e": 1, "c" + long: 1, "d": 1, "e": 1, "f": 1, "g": 1})
	if err != nil {
		t.Fatal(err)
	}
	way := strings.Repeat("x.", 400)
	nested := strings.Repeat(`{"x":`, 400) + "{}" + strings.Repeat("}", 400)
	for path, in := range map[string]string{"zz": string(doc), "z\x1b": string(doc), `["` + long[:900] + `"]`: string(doc), way + "last": nested, `["\u202e"].x`: `{"\u202e":1}`} {
		_, err := find(t, in, strings.ReplaceAll(path, `\u202e`, "\u202e"))
		var missing *Missing
		if !errors.As(err, &missing) {
			t.Fatalf("%.20q: %v", path, err)
		}
		if said := missing.Says + missing.Hint; utf8.RuneCountInString(said) > 700 || textclean.Deceives(said) {
			t.Errorf("%.20q is answered with %q", path, said)
		}
	}
	if _, err := find(t, string(doc), "zz"); !strings.HasSuffix(err.(*Missing).Hint, " and 2 more") {
		t.Errorf("%q does not count the keys it leaves out", err.(*Missing).Hint)
	}
	if _, err := find(t, nested, way+"last"); !strings.Contains(err.Error(), "stops at …") || !strings.Contains(err.Error(), "x.x, a mapping with no key last") {
		t.Errorf("%q does not say where a long path stopped", err)
	}
}

func TestWhatIsNoPathSaysWhere(t *testing.T) {
	for path, want := range map[string]struct {
		at   int
		says string
		hint string
	}{
		"a..b":                        {3, "between two dots", "does not search"},
		"..a":                         {2, "between two dots", "does not search"},
		"$..a":                        {3, "between two dots", "does not search"},
		"a.":                          {3, "after the dot", "end the path"},
		"a.[0]":                       {3, "after the dot", "no dot before"},
		"é.":                          {3, "after the dot", "end the path"},
		"a[0]b":                       {5, "a dot is missing", "comes a dot"},
		"a[":                          {2, "is not closed", "[-1]"},
		"a[0":                         {2, "is not closed", "[-1]"},
		"a[]":                         {3, "no place in a list", "[-1]"},
		"a[-]":                        {3, "no place in a list", "[-1]"},
		"a[--1]":                      {3, "no place in a list", "[-1]"},
		"a[+1]":                       {3, "no place in a list", "[-1]"},
		"a[ 1]":                       {3, "no place in a list", "[-1]"},
		"a[1:2]":                      {3, "no place in a list", "[-1]"},
		"a[0,1]":                      {3, "no place in a list", "[-1]"},
		"a[b]":                        {3, "no place in a list", "a key in quotes"},
		"a[**]":                       {3, "no place in a list", "[*]"},
		"a[?(@.b=='')]":               {3, "no place in a list", "[*]"},
		"a[99999999999999999999]":     {3, "larger than any list", "[-1]"},
		`a["b`:                        {3, "quote that opens here", "in brackets and quotes"},
		`a["b']`:                      {3, "quote that opens here", "in brackets and quotes"},
		`a["b"`:                       {6, "a ] is missing", "in brackets and quotes"},
		`a["b"c"]`:                    {6, "a ] is missing", "with '"},
		"a]":                          {2, "a ] is not read here", "in brackets and quotes"},
		"a*":                          {2, "a * is not read here", "[*] is every item"},
		"a.*":                         {3, "a * is not read here", "[*] is every item"},
		`"a.b"`:                       {1, `a " is not read here`, "in brackets and quotes"},
		"$[0]a":                       {5, "a dot is missing", "comes a dot"},
		strings.Repeat("a", MaxLen+1): {MaxLen, "longer than 1.0 KiB", "the rest from that"},
	} {
		_, err := Parse(path)
		var wrong *Error
		if !errors.As(err, &wrong) {
			t.Errorf("Parse(%.20q) = %v, want an *Error", path, err)
		} else if wrong.At != want.at || !strings.Contains(wrong.Says, want.says) || !strings.Contains(wrong.Hint, want.hint) {
			t.Errorf("Parse(%.20q) = %d %q %q, want %v", path, wrong.At, wrong.Says, wrong.Hint, want)
		}
	}
	if _, err := Parse(strings.Repeat("a", MaxLen)); err != nil {
		t.Errorf("a path of the longest length: %v", err)
	}
	if _, err := Parse("a["); err.Error() != "the [ that opens here is not closed, at character 2" {
		t.Errorf("%q does not say where", err)
	}
}

// Finding the nearest key costs what the keys are long, times what was asked for is,
// so it is for a word among as many as a person would look through.
func TestTheNearestKeyIsLookedForAmongFew(t *testing.T) {
	long, many := strings.Repeat("k", 100), map[string]any{"zebra": 1}
	for i := range 1000 {
		many[fmt.Sprintf("a%d", i)] = 1
	}
	for path, in := range map[string]any{long[:70]: map[string]any{long[:60]: 1}, "kkkk": map[string]any{long: 1}, "zebr": many} {
		doc, err := json.Marshal(in)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := find(t, string(doc), path); err == nil || strings.Contains(err.(*Missing).Hint, "did you mean") {
			t.Errorf("%.20s: %+v", path, err)
		}
	}
	if _, err := find(t, `{"zebra":1}`, "zebr"); !strings.HasPrefix(err.(*Missing).Hint, "did you mean zebra?") {
		t.Errorf("%+v", err)
	}
}

// What a refusal names a key by is what a path has for it.
func TestAKeyThatIsNamedCanBePutInAPath(t *testing.T) {
	for _, key := range []string{"a", "a.b/c", "a[0]", "it's", `a"b`, "", "a b", "*", "$", "$ref", "é", ".", "]"} {
		path, err := Parse(asStep(key))
		if err != nil {
			t.Errorf("%q is named %s: %v", key, asStep(key), err)
			continue
		}
		if len(path.steps) != 1 || path.steps[0].key != key {
			t.Errorf("%q is named %s, which is a path to %v", key, asStep(key), path.steps)
		}
	}
}
