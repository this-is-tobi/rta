package view

import (
	"strings"
	"testing"
)

func TestWhatNamesALanguage(t *testing.T) {
	for word, want := range map[string]bool{
		"yaml": true, "json5": true, "c++": true, "objective-c": true, "a": true, "vb.net": true, "f#": true,
		strings.Repeat("a", 32): true,
		// Written after the opening of a fenced code block, where a blank, a backtick or a
		// line's end would say something else.
		"": false, "YAML": false, "two words": false, "a`b": false, "a\nb": false, "5json": false, "-a": false,
		strings.Repeat("a", 33): false,
	} {
		if got := SyntaxOK(word); got != want {
			t.Errorf("SyntaxOK(%q) = %v, want %v", word, got, want)
		}
	}
}

// What a masked value is written in says something about it, and the mask is no text of
// that language.
func TestARedactedLineTakesItsSyntaxWithIt(t *testing.T) {
	kv := KeyValue{
		Pairs:    []Pair{{Key: "token", Value: "{}", Syntax: "json"}, {Key: "body", Value: "{}", Syntax: "json"}},
		Redacted: []string{"token"},
	}
	got, ok := Redact(kv).(KeyValue)
	if !ok {
		t.Fatalf("Redact returned %T", Redact(kv))
	}
	if got.Pairs[0].Syntax != "" || got.Pairs[1].Syntax != "json" {
		t.Errorf("the lines say %q and %q, want none and json", got.Pairs[0].Syntax, got.Pairs[1].Syntax)
	}
	if kv.Pairs[0].Syntax != "json" {
		t.Error("Redact wrote into the page it was given")
	}
}

// A walk keeps the word beside the text it cleans, and drops one it would change: that
// is another word.
func TestMapStringsKeepsASyntaxItLeavesAlone(t *testing.T) {
	louder := func(s string) string { return s + "!" }
	quiet := func(s string) string { return strings.ReplaceAll(s, "secret", "") }
	text := Text{Body: "a secret: 1", Syntax: "yaml"}
	page := KeyValue{Pairs: []Pair{{Key: "body", Value: "a secret: 1", Syntax: "yaml"}}}
	if got := MapStrings(text, quiet).(Text); got.Syntax != "yaml" || got.Body != "a : 1" {
		t.Errorf("a cleaned text is %+v", got)
	}
	if got := MapStrings(page, quiet).(KeyValue).Pairs[0]; got.Syntax != "yaml" || got.Value != "a : 1" {
		t.Errorf("a cleaned line is %+v", got)
	}
	if got := MapStrings(text, louder).(Text); got.Syntax != "" {
		t.Errorf("a text whose word was changed says %q", got.Syntax)
	}
	if got := MapStrings(page, louder).(KeyValue).Pairs[0]; got.Syntax != "" {
		t.Errorf("a line whose word was changed says %q", got.Syntax)
	}
}

func TestAFilesNameSaysWhatItIsWrittenIn(t *testing.T) {
	for name, want := range map[string]string{
		"values.yaml": "yaml", "a/b/VALUES.YML": "yaml", "Dockerfile": "dockerfile", "build/Dockerfile.dev": "dockerfile",
		".env": "env", ".env.local": "env", "prod.env": "env", "main.tf": "hcl", "main.tf.json": "json", ".gitignore": "gitignore",
		"LICENSE": "", "": "", ".": "", "archive.tar.gz": "", "yaml": "", "Dockerfile.md": "", ".env.json": "json", "env.txt": "",
	} {
		if got := SyntaxOf(name); got != want {
			t.Errorf("SyntaxOf(%q) = %q, want %q", name, got, want)
		}
	}
	for name, want := range map[string]Text{
		"README.md": {Body: "x", Markdown: true}, "a.json": {Body: "x", Syntax: "json"}, "notes.txt": {Body: "x"},
	} {
		if got := TextOf(name, "x"); got.Markdown != want.Markdown || got.Syntax != want.Syntax || got.Body != want.Body {
			t.Errorf("TextOf(%q) = %+v, want %+v", name, got, want)
		}
	}
}
