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
		// A name that says nothing leaves it to the text, and one that says something does not.
		"config": {Body: "a: 1\nb: 2\n", Syntax: "yaml"}, "pre-commit": {Body: "#!/bin/sh\nexit 0\n", Syntax: "shell"},
		"values.toml": {Body: "{}", Syntax: "toml"},
	} {
		if got := TextOf(name, want.Body); got.Markdown != want.Markdown || got.Syntax != want.Syntax || got.Body != want.Body {
			t.Errorf("TextOf(%q) = %+v, want %+v", name, got, want)
		}
	}
}

func TestATextSaysWhatItIsWrittenIn(t *testing.T) {
	for text, want := range map[string]string{
		`{"a": 1}`: "json", " \n[1, 2]\n": "json", "\xef\xbb\xbf{}": "json",
		"apiVersion: v1\nkind: Pod\nspec:\n  containers:\n  - name: api\n":  "yaml",
		"# hosts\n---\n- name: api\n  port: 80\n- name: web\n":              "yaml",
		"\" quoted key\": 1\nplain: 2":                                      "yaml",
		"DB_HOST=db.internal\nexport DB_USER=orbit\n\n# the pool\nPOOL=5\n": "env",
		"[default]\nregion = eu-west-3\n; a remark\n[other]\nregion=x\n":    "ini",
		"#!/usr/bin/env bash\nset -e\n":                                     "shell",
		"#!/bin/sh":                                                         "shell", "#!/usr/bin/env -S python3.12 -u\nprint(1)": "python", "#! /usr/local/bin/node\n1": "javascript",
		"<?xml version=\"1.0\"?>\n<a/>": "xml", "<!DOCTYPE html>\n<html></html>": "html", "<HTML lang=en>": "html",
	} {
		if got := SyntaxIn(text); got != want {
			t.Errorf("SyntaxIn(%q) = %q, want %q", text, got, want)
		}
	}
}

// What a store holds is most often a word, a token or a sentence, and a colour on one
// says it is something it is not.
func TestATextThatCouldBeProseIsInNoLanguage(t *testing.T) {
	for _, text := range []string{
		"", " ", "hunter2", "failed", "42", "true", `"a string"`, "a: 1", "Note: the pool is small", "https://example.com:8080/a",
		"dGhpcyBpcyBhIHRva2Vu==", "KEY=value", "{not json}", "[::1]:6379", `{"cut": "in the mid`, "{} {}",
		"Dear all: hello\nBest wishes: me\n", "- milk\n- eggs\n", "one=1\nand two", "[a heading]\nand what it says\n",
		"used_memory:1024\nmaxmemory:0\n", "all: build\n\tgo build ./...\n", "-----BEGIN CERTIFICATE-----\nMIIB=\n-----END CERTIFICATE-----\n",
		"goroutine 1 [running]:\nmain.main()\n", "#!/usr/bin/env ruby\nputs 1", "#!", "#!/usr/bin/env", "<b>bold</b>", "# a title\n\nand a text\n",
		"12:30 lunch\n14:00 review\n", "https://a.example/?q=1\nhttps://b.example/?q=2\n", "1=one\n2=two\n", "a: 1\n\x00: 2\n",
	} {
		if got := SyntaxIn(text); got != "" {
			t.Errorf("SyntaxIn(%q) = %q, want none", text, got)
		}
	}
}

// A value past what is drawn in colours is not read for them, however it begins.
func TestAVeryLongTextIsNotReadForItsLanguage(t *testing.T) {
	line := "a: 1\n"
	if got := SyntaxIn(strings.Repeat(line, maxTold/len(line))); got != "yaml" {
		t.Errorf("a text of %d bytes is in %q, want yaml", maxTold, got)
	}
	if got := SyntaxIn(strings.Repeat(line, maxTold/len(line)+1)); got != "" {
		t.Errorf("a text past %d bytes is in %q, want none", maxTold, got)
	}
}

// Somebody else wrote it: "failed" in a store is a value and not a failure of the store's.
func TestAStoredValueIsGradedByNothing(t *testing.T) {
	kv := KeyValue{Pairs: []Pair{Stored("value", "failed: the last run"), Stored("config", "a: 1\nb: 2")}}
	for i, want := range []string{"", "yaml"} {
		if got := kv.GradeWord(i); got != StatusPlain {
			t.Errorf("%q is graded as %q", kv.Pairs[i].Value, got)
		}
		if kv.Pairs[i].Syntax != want {
			t.Errorf("%q is in %q, want %q", kv.Pairs[i].Value, kv.Pairs[i].Syntax, want)
		}
	}
	if kv.Pairs[0].Key != "value" || kv.Pairs[0].Value != "failed: the last run" {
		t.Errorf("the line is %+v", kv.Pairs[0])
	}
}
