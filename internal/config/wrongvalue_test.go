package config

import (
	"fmt"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

// A value of the wrong kind is told in a person's words: the key, what the file
// holds there and what the key takes.
func TestAWrongValueIsToldByItsKeyWhatIsThereAndWhatItTakes(t *testing.T) {
	path := configAt(t)
	for text, want := range map[string]string{
		"dashboard:\n  width: wide\n":                               "[2:10] dashboard.width is text, and takes a whole number from 0 to 12",
		"dashboard:\n  width: 99999999999999999999\n":               "[2:10] dashboard.width is a number too large, and takes a whole number from 0 to 12",
		"hooks:\n  max_mb: lots\n":                                  fmt.Sprintf("[2:11] hooks.max_mb is text, and takes a whole number from 1 to %d", MaxHooksMB),
		"output: [json]\n":                                          "[1:9] output is a list, and takes one of pretty, json, yaml, csv or md",
		"confine: {strict: true}\n":                                 "[1:10] confine is a block of keys, and takes only strict",
		"theme: blue\n":                                             "[1:8] theme is text, and takes a block of keys: primary, accent, muted, ",
		"theme:\n  primary: ['#112233']\n":                          "[2:12] theme.primary is a list, and takes text",
		"dashboard:\n  hidden: gen.overview\n":                      "[2:11] dashboard.hidden is text, and takes a list, written as [one, two]",
		"dashboard:\n  hidden:\n  - a\n  - {b: c}\n":                "[4:5] dashboard.hidden[1] is a block of keys, and takes text",
		"dashboard:\n  tiles:\n  - sys.ps\n":                        "[3:5] dashboard.tiles[0] is text, and takes a block of keys: id, with, ",
		"dashboard:\n  add: sys.ps\n":                               "[2:8] dashboard.add is text, and takes a list, each entry a block of keys: id, with, ",
		"plugins:\n  http: 3\n":                                     "[2:9] plugins.http is a number, and takes a block of keys, each with its value",
		"plugins:\n  pg:\n    port: !!bool x\n":                     "[3:11] plugins.pg.port is a value with a ! tag, and takes a value with no ! tag in it",
		"hooks:\n  prices:\n    m: {input: dear}\n":                 "[3:16] hooks.prices.m.input is text, and takes a number from 0 up",
		"roles:\n  ops:\n    grants: pg\n":                          "[3:13] roles.ops.grants is text, and takes a list, written as [one, two]",
		"roles: [ops]\n":                                            "[1:8] roles is a list, and takes a block of names, each with a block of keys under it",
		"profiles:\n  a:\n    plugins: {pg: {tunnel-tls: sure}}\n":  "[3:32] profiles.a.plugins.pg.tunnel-tls is text, and takes true or false",
		"profiles:\n  a:\n    dashboard: {width: wide}\n":           "[3:24] profiles.a.dashboard.width is text, and takes a whole number from 0 to 12",
		"profiles:\n  \"two\\nlines\":\n    note: [a]\n":            `[3:11] profiles."two\nlines".note is a list, and takes text`,
		"output:json\n":                                             "[1:1] the file is text, and takes a block of keys: output, confine, ",
		"- a\n":                                                     "[1:1] the file is a list, and takes a block of keys: output, confine, ",
		"dashboard:\n  width: \"3\"\n  height: 2.5\nhooks: maybe\n": "[4:8] hooks is text, and takes a block of keys: keep, max_mb, ",
	} {
		_, err := Parse([]byte(text))
		verr := view.AsError(err, "")
		if verr == nil || verr.Code != "config.invalid" || !strings.HasPrefix(verr.Message, "parsing "+path+": "+want) {
			t.Errorf("%q\n got %v\nwant %s", text, err, want)
			continue
		}
		if !strings.Contains(verr.Hint, "`rta config schema`") {
			t.Errorf("%q: hint = %q, want what lists the keys", text, verr.Hint)
		}
	}
}

// What the key is for is said with it, from the description the schema has, or of
// the nearest key above that has one.
func TestAWrongValueSaysWhatItsKeyIsFor(t *testing.T) {
	configAt(t)
	for text, want := range map[string]string{
		"hooks:\n  max_mb: lots\n":         "The most the record takes on disk, in megabytes; the oldest day goes first — `rta config schema`",
		"theme:\n  primary: ['#112233']\n": "Overrides the built-in palette: ",
		"output:json\n":                    "with a space after its colon",
		"dashboard:\n  width:3\n":          "with a space after its colon",
	} {
		_, err := Parse([]byte(text))
		if verr := view.AsError(err, ""); verr == nil || !strings.Contains(verr.Hint, want) {
			t.Errorf("%q: err = %+v, want a hint with %q", text, verr, want)
		}
	}
}

// What a plugin's section holds is as deep as whoever wrote the file likes, and each
// level looked into is decoded once more, so the search ends at one and names that.
func TestAWrongValueIsLookedForOnlySoDeep(t *testing.T) {
	configAt(t)
	const levels = 900
	f, found := WrongValue([]byte("plugins: {pg: " + strings.Repeat("{a: ", levels) + "!!bool x" + strings.Repeat("}", levels+1) + "\n"))
	if want := "plugins.pg" + strings.Repeat(".a", maxSought-2); !found || f.Key != want {
		t.Errorf("found %v, key = %q, want %q", found, f.Key, want)
	}
}

// Every key the schema has, held to every kind of value: what the loader refuses it
// refuses naming that key, and never in the sentence of the decoder.
func TestNoKeyIsRefusedInTheDecodersWords(t *testing.T) {
	configAt(t)
	schema := Schema()
	defs := keyTypes{schema["$defs"].(map[string]any)}
	var paths [][]string
	var walk func(at []string, s map[string]any)
	walk = func(at []string, s map[string]any) {
		s = defs.resolved(s)
		if len(at) > 0 {
			paths = append(paths, at)
		}
		below := func(name string, s map[string]any) { walk(append(at[:len(at):len(at)], name), s) }
		if properties, ok := s["properties"].(map[string]any); ok {
			for name, one := range properties {
				below(name, one.(map[string]any))
			}
		}
		if each, ok := s["additionalProperties"].(map[string]any); ok {
			below("one", each)
		}
		if items, ok := s["items"].(map[string]any); ok {
			below("[]", items)
		}
		if block := defs.block(s); s["oneOf"] != nil {
			for name, one := range block["properties"].(map[string]any) {
				below(name, one.(map[string]any))
			}
		}
	}
	walk(nil, schema)
	refused := 0
	for _, path := range paths {
		for _, value := range []string{"text", "3", "2.5", "true", "[text]", "[3]", "[[a]]", "{a: text}", "{a: [b]}", "~", ".inf",
			"99999999999999999999", "!x text", "!!int text", "!!bool text", "|\n" + strings.Repeat(" ", 60) + "text"} {
			doc, key := value, ""
			for i := len(path) - 1; i >= 0; i-- {
				if path[i] == "[]" {
					doc = "[" + doc + "]"
				} else if doc = path[i] + ": " + doc; i > 0 {
					doc = "{" + doc + "}"
				}
			}
			for _, part := range path {
				if part == "[]" {
					key += "[0]"
				} else {
					key = joinKey(key, part)
				}
			}
			if strings.HasPrefix(value, "|") && len(path) > 1 {
				continue // no block of text in a flow mapping
			}
			_, err := Parse([]byte(doc + "\n"))
			if err == nil {
				if f, found := WrongValue([]byte(doc + "\n")); found {
					t.Errorf("%s loads, and is said to be wrong: %+v", doc, f)
				}
				continue
			}
			refused++
			msg := err.Error()
			if !strings.Contains(msg, "] "+key) || !strings.Contains(msg, " is ") || !strings.Contains(msg, ", and takes ") {
				t.Errorf("%s: %q does not say what %s takes", doc, msg, key)
			}
			for _, words := range []string{"cannot", "unmarshal", "Go ", "was used where", "decoder", "expected"} {
				if strings.Contains(msg, words) {
					t.Errorf("%s: %q is the decoder's sentence", doc, msg)
				}
			}
			if f, found := WrongValue([]byte(doc + "\n")); !found || !strings.HasPrefix(f.Key, key) || !strings.Contains(msg, f.Reason) {
				t.Errorf("%s: the finding is %+v, and the refusal %q", doc, f, msg)
			}
		}
	}
	if len(paths) < 80 || refused < 5*len(paths) {
		t.Errorf("%d keys and %d refusals: the walk no longer reaches the schema's keys", len(paths), refused)
	}
}
