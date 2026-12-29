package yamlguard

import (
	"reflect"
	"strings"
	"testing"

	"github.com/goccy/go-yaml"
)

type written struct {
	Note   string            `yaml:"note"`
	Notes  []string          `yaml:"notes"`
	ByName map[string]string `yaml:"by_name"`
	Inner  struct {
		Title string `yaml:"title"`
	} `yaml:"inner"`
}

// **A string rta writes reads back as itself.** `rta profile set staging --note
// "? why this exists"` wrote `note: ? why this exists`, which opens a complex
// key, and config.yaml stopped parsing; a tab in a plain scalar came back gone.
// Every string here goes through a struct field, a list and a map, where the
// config, the dashboard and the manifests keep theirs.
func TestAWrittenStringReadsBackAsItself(t *testing.T) {
	for _, s := range []string{
		"? why this exists", "?", "? ", "col\tcol", "line one\nline two", "trailing\n",
		"- not a list", ": not a key", "# not a comment", "yes", "null", "~", "0755", "1.0", "",
		"it's", `"quoted"`, "{flow}", "[flow]", "*alias", "&anchor", "!tag", "|", ">", "%", "@at", "`tick",
		"café · 日本語", "key: value", "<<",
	} {
		// A multi-line string beside it, at depth: in a document that needs
		// the quoting pass, that is the one the pass has to place right.
		in := written{Note: s, Notes: []string{s, "plain", "multi\nline"}, ByName: map[string]string{"k": s, "m": "multi\nline"}}
		in.Inner.Title = s
		out, err := Marshal(in)
		if err != nil {
			t.Fatalf("%q: %v", s, err)
		}
		var back written
		if err := yaml.Unmarshal(out, &back); err != nil {
			t.Errorf("%q does not read back: %v\n%s", s, err, out)
			continue
		}
		if !reflect.DeepEqual(back, in) {
			t.Errorf("%q came back as\n%#v\nfrom\n%s", s, back, out)
		}
	}
}

// What needs no quoting is written exactly as the encoder writes it, so a file
// rta rewrites does not change on every line for the sake of two strings.
func TestAPlainStringIsWrittenAsTheEncoderWritesIt(t *testing.T) {
	in := written{Note: "shared staging", Notes: []string{"a", "multi\nline"}, ByName: map[string]string{"k": "v"}}
	in.Inner.Title = "title"
	ours, err := Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	theirs, err := yaml.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	if string(ours) != string(theirs) {
		t.Errorf("a document with nothing to quote changed:\n%s\nwant\n%s", ours, theirs)
	}
	if !strings.Contains(string(ours), "note: shared staging") {
		t.Errorf("a plain value was quoted:\n%s", ours)
	}
}

// **What rta prints is read by programs that take more for a number than its own
// library does.** A commit called 83532e6 reached the next tool as a float, and
// 12:30:45 as 45045.
func TestAStringAnotherReaderTakesForSomethingElse(t *testing.T) {
	for _, s := range []string{
		"83532e6", "1234e56", "1e3", "1E5", "-1e-4", "+1e+4", "1e400", "1.5e3", ".5", "+.5", "5.", "1_000", "1,000", "1,2", "0b11", "-0x1F", "0o17", "0644", "08",
		"12:30:45", "12:30", "22:22", "-1:30.5", "190:20:30", ".inf", "+.inf", "-.INF", ".NaN", "=", "<<", ":new", "::1", "0e_1",
		"2001-12-14", "2001-1-4", "2001-12-14t21:59:43.10-05:00", "2001-12-14 21:59:43.10 -5", "2001-12-15 2:59:43.10", "2001-12-14T21:59:43Z", "2001-12-14 21:59:43 +0100",
	} {
		if !TakenForAnother(s) {
			t.Errorf("%q is written with no quotes", s)
		}
	}
	for _, s := range []string{
		"", "a", "e3", "1e", "1e+", "83532f6", "1234e5a", "1.2.3", "10.0.0.1", "v1.10", "8080:80", "12:60", "12:30:45 h", "a:1", "-", "+", ".", "..", "--", "-a", "+a", "._", ".a",
		"0x", "0xg", "2001-12", "2001-12-14 a meeting", "2001-12-14T", "1 000", "10%", "1-2", "3rd", ".info", ".Infra", "-.information", ".name", "nan", "inf", "1/2", "1,000 lines", "==", ":a\nb\n", "12\n",
	} {
		if TakenForAnother(s) {
			t.Errorf("%q is quoted", s)
		}
	}
}

// A number with an exponent has the form that YAML 1.1 asks for as well as the one
// of 1.2, and every digit it had.
func TestANumberIsOneToEveryReader(t *testing.T) {
	for n, want := range map[string]string{
		"0": "0", "-7": "-7", "1.10": "1.10", "123456789012345678901.55": "123456789012345678901.55",
		"1e-08": "1.0e-08", "1E5": "1.0E+5", "1.50e3": "1.50e+3", "0.1e-7": "0.1e-7", "-1e+21": "-1.0e+21", "12e0": "12.0e+0",
	} {
		if got := Number(n); got != want {
			t.Errorf("%s is written %s, want %s", n, got, want)
		}
	}
}
