package audit

import "testing"

// What OpenCode makes a text of, and what it leaves as it stands: a value that is YAML by
// itself, and one it takes for a list or a mapping that is not over.
func TestAValueThatIsNoYAMLIsReadAsAText(t *testing.T) {
	for front, want := range map[string]string{
		"a: b: c\n":                    "a: |-\n  b: c\n",
		"a: b:\n":                      "a: |-\n  b:\n",
		"a: https://x.example\n":       "a: https://x.example\n",
		"a: b # c: d\n":                "a: b # c: d\n",
		"a: b: c # d\n":                "a: |-\n  b: c # d\n",
		"a: \"b: c\"\nd: 'e: f'\n":     "a: \"b: c\"\nd: 'e: f'\n",
		"a:\n  b: c: d\n":              "a:\n  b: c: d\n",
		"# a: b: c\n":                  "# a: b: c\n",
		"\"a\": b: c\n":                "\"a\": b: c\n",
		"a-b: c: d\n":                  "a-b: c: d\n",
		"a: [b] c\n":                   "a: |-\n  [b] c\n",
		"a: [b] # c\n":                 "a: [b] # c\n",
		"a: [b, [c]] d\n":              "a: |-\n  [b, [c]] d\n",
		"a: [b, {c: ']'}] d\n":         "a: |-\n  [b, {c: ']'}] d\n",
		"a: [b, 'it''s ]'] d\n":        "a: |-\n  [b, 'it''s ]'] d\n",
		"a: [\"b \\\" ]\"] c\n":        "a: |-\n  [\"b \\\" ]\"] c\n",
		"a: [b's] c\n":                 "a: |-\n  [b's] c\n",
		"a: [b} c\n":                   "a: [b} c\n",
		"a: [b, # ] c\nd: e: f]\n":     "a: [b, # ] c\nd: e: f]\n",
		"a: [b,\nc: d: e]\nf: g: h\n":  "a: [b,\nc: d: e]\nf: |-\n  g: h\n",
		"a: {b: 'c\nd: e: f'}\ng: h:i": "a: {b: 'c\nd: e: f'}\ng: h:i",
	} {
		if got := withTexts(front); got != want {
			t.Errorf("%q is read as %q, want %q", front, got, want)
		}
	}
}
