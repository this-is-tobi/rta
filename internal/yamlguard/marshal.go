package yamlguard

import (
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/goccy/go-yaml"
)

// The other half: a YAML document rta writes has to read back as what was
// written.
//
// goccy/go-yaml decides whether a string needs quoting with token.IsNeedQuoted,
// and two kinds of string it writes as plain scalars that every parser reads as
// something else. A tab cannot live in a plain scalar, so `col<TAB>col` came back
// "colcol". And a string beginning `? ` is the indicator of a complex mapping
// key: `note: ? why this exists` is not a value at all, and the whole document
// fails to parse. That second one was not a format detail. `rta profile set
// staging --note "? why this exists"` wrote exactly that line into config.yaml,
// and every rta command after it refused to start until somebody edited the file
// by hand. The renderer had quoted the tab for a long time (internal/render/cli);
// the config, the dashboard and the index manifests were written straight
// through the encoder.

// NeedsQuotes reports a string the encoder would write plain and a parser would
// read back as another, or refuse: one holding a tab, or one beginning `? `.
// Every other indicator — a leading `-` or `:` before a space, `#`, `!`, `&`,
// `*`, a flow bracket, a reserved word, a number — the encoder already quotes.
func NeedsQuotes(s string) bool {
	return strings.ContainsRune(s, '\t') || strings.HasPrefix(s, "? ")
}

// TakenForAnother reports a string that the encoder writes with no quotes and
// some reader of YAML takes for something else: a commit called 83532e6 and an
// image tagged 1234e56 were numbers to whatever read them next.
//
// The encoder asks its own library what is a number. Others go by the core schema
// of YAML 1.2, to which an exponent needs no point before it, or by YAML 1.1, as
// most tools written in Python and Ruby do: to those 12:30:45 is 45045, 1,000 is a
// thousand, 0b1 is one and :new a symbol, and `=` and `<<` alone are no text at all. This is for
// what rta hands to other programs. Its own files it reads itself, and Marshal
// leaves them to the encoder.
func TakenForAnother(s string) bool {
	if s == "=" || s == "<<" || strings.HasPrefix(s, ":") && !strings.Contains(s, "\n") {
		return true
	}
	if s == "" || !strings.ContainsRune("+-.0123456789", rune(s[0])) || !strings.ContainsAny(s, "0123456789iInN") {
		return false
	}
	return numeral().MatchString(s)
}

var numeral = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`^(?:[-+]?(?:` + strings.Join([]string{
		`[0-9][0-9_,]*(?:\.[0-9_]*)?(?:[eE][-+]?[0-9_]+)?`,
		`\.[0-9_]+(?:[eE][-+]?[0-9_]+)?`,
		`0[xob][0-9a-fA-F_,]+`,
		`[0-9][0-9_]*(?::[0-5]?[0-9])+(?:\.[0-9_]*)?`,
		`\.(?:inf|Inf|INF)`,
	}, "|") + `)|\.(?:nan|NaN|NAN)` +
		`|[0-9]{4}-[0-9]{1,2}-[0-9]{1,2}(?:(?:[Tt]|[ \t]+)[0-9]{1,2}:[0-9]{2}:[0-9]{2}(?:\.[0-9]*)?(?:[ \t]*(?:Z|[-+][0-9]{1,2}(?::?[0-9]{2})?))?)?)$`)
})

// Number is a decimal number, as JSON writes one, in the digits it has and in the
// form that every reader of YAML takes for a number: with an exponent it needs a
// point before that, and a sign after it.
func Number(n string) string {
	at := strings.IndexAny(n, "eE")
	if at < 0 {
		return n
	}
	digits, power := n[:at], n[at+1:]
	if !strings.Contains(digits, ".") {
		digits += ".0"
	}
	if !strings.HasPrefix(power, "-") && !strings.HasPrefix(power, "+") {
		power = "+" + power
	}
	return digits + n[at:at+1] + power
}

// Marshal is yaml.MarshalWithOptions writing every string so that it reads back
// as itself, and refusing to hand back a document that does not parse.
//
// A value with no string that NeedsQuotes — every config file anybody has
// written so far — is written exactly as the encoder writes it, byte for byte,
// its block scalars and comments where they were. A value with one is written
// through a hook on strings that quotes it. The hook has a cost that is why it
// is not always on: what it returns, the encoder parses and places without
// re-indenting, so a multi-line string it handed back as a block scalar landed
// at the wrong depth under a nested key and broke the document. In that pass
// every multi-line string is written double-quoted instead, the one form that
// carries its line breaks on one line, so a file that holds such a string trades
// its block scalars' look for being readable at all.
func Marshal(v any, opts ...yaml.EncodeOption) ([]byte, error) {
	if !holdsString(reflect.ValueOf(v), NeedsQuotes) {
		return yaml.MarshalWithOptions(v, opts...)
	}
	out, err := yaml.MarshalWithOptions(v, append(opts, yaml.CustomMarshaler(quotedWhereNeeded))...)
	if err != nil {
		return nil, err
	}
	var back any
	if err := yaml.Unmarshal(out, &back); err != nil {
		return nil, fmt.Errorf("a value that cannot be written as YAML: %w", err)
	}
	return out, nil
}

func quotedWhereNeeded(s string) ([]byte, error) {
	if NeedsQuotes(s) || strings.ContainsAny(s, "\n\r") {
		// Go's escapes for the characters at issue — \t, \n, \\, \" — are
		// YAML's double-quoted ones, and both are JSON's underneath.
		return []byte(strconv.Quote(s)), nil
	}
	return yaml.Marshal(s)
}

// holdsString reports whether any string reachable from v, a map key included,
// satisfies match.
func holdsString(v reflect.Value, match func(string) bool) bool {
	switch v.Kind() {
	case reflect.String:
		return match(v.String())
	case reflect.Pointer, reflect.Interface:
		return !v.IsNil() && holdsString(v.Elem(), match)
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() && holdsString(v.Field(i), match) {
				return true
			}
		}
	case reflect.Slice, reflect.Array:
		for i := range v.Len() {
			if holdsString(v.Index(i), match) {
				return true
			}
		}
	case reflect.Map:
		for iter := v.MapRange(); iter.Next(); {
			if holdsString(iter.Key(), match) || holdsString(iter.Value(), match) {
				return true
			}
		}
	}
	return false
}
