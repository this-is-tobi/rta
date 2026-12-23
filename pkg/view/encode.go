package view

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/big"
	"strconv"
	"unicode/utf8"
)

// Envelope is the discriminated wire form of a View: {"type": ..., ...body}.
// It is the one encoding shared by --output json|yaml and the MCP bridge, so
// scripts and agents can switch on "type". What one of them is given and
// another is not is an opt-in on the Envelope (Records) or a cut made after it
// (the bridge leaves a table's values out), never a second encoder.
type Envelope struct {
	Type string `json:"type"`
	View View   `json:"-"`
	// Records adds a "records" array to every table in the view, at any depth:
	// the rows again, one object per row, keyed by column (addRecords).
	//
	// **Opt-in, and only `-o json` and `-o yaml` opt in.** Written always, and
	// then cut where it is unwanted, it would have made every future consumer of
	// the encoding inherit a third copy of every row and a strip site to forget:
	// an MCP answer is sent the cells alone (a model reads `926.4 GiB` as well as
	// the bytes, and values and records would each be that table again), the csv
	// of a page is flattened from this encoding and would grow a rows' worth of
	// paths, and the TUI's copy-as-JSON travels over OSC 52, where a larger
	// payload is the cost and nothing reads the difference. So the field is
	// false everywhere that was not asked for it, and those outputs are the
	// bytes they were by construction, not by a delete that has to be kept in
	// step.
	//
	// Never encoded under its own name; the encoder writes the array.
	Records bool `json:"-"`
}

// TypeOf returns the discriminator string for a View.
func TypeOf(v View) string {
	switch v.(type) {
	case Text:
		return "text"
	case KeyValue:
		return "keyvalue"
	case Table:
		return "table"
	case Tree:
		return "tree"
	case Chart:
		return "chart"
	case Sections:
		return "sections"
	case Image:
		return "image"
	case *Error:
		return "error"
	default:
		return "unknown"
	}
}

// Marshal is the JSON every surface hands a view out in — -o json, the TUI's
// copy, the text an MCP client passes a model: encoding/json's, without the
// HTML escaping it applies by default.
//
// That escaping exists for JSON embedded in an HTML page, which nothing rta
// writes is. What it did here was print a git author as
// "Name \u003cme@example.com\u003e" and every URL's query as "a=1\u0026b=2":
// valid JSON a parser reads back correctly, and text a person reading it, or
// a grep looking for it, does not. A model reads the escapes as they are, and
// pays for them in tokens.
//
// Every level has to say it. encoding/json re-escapes whatever a MarshalJSON
// method returns unless the encoder calling it was told not to, so a view's
// own methods use this, and so does every caller that encodes one.
//
// And it escapes what encoding/json writes raw that a terminal acts on: DEL
// and the C1 controls, which json leaves alone while it escapes the C0 ones,
// and the nine characters that reorder text (U+202A to U+202E, U+2066 to
// U+2069). `-o json` is the format left uncleaned so it stays exact, and it is
// read on a terminal as often as in a pipe — where 8-bit CSI reached a
// terminal that honours C1, and one that implements bidi drew a file named
// invoice, an override, fdp.exe reversed inside the JSON, the very thing every
// other format spells out. Escaped, the line reads as stored, and a parser
// decodes the same string: nothing about the value changes, only how its bytes
// are written.
func Marshal(v any) ([]byte, error) { return MarshalIndent(v, "", "") }

// MarshalIndent is Marshal, indented.
func MarshalIndent(v any, prefix, indent string) ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent(prefix, indent)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return EscapeActedOn(bytes.TrimSuffix(b.Bytes(), []byte("\n"))), nil
}

// EscapeActedOn writes each character in encoded JSON that a terminal acts on
// as its escape. Rewriting the bytes after encoding is safe because such a
// character can only occur inside a string — everything outside one is
// printable ASCII and whitespace — and UTF-8 never holds one character's
// encoding inside another's. Only the three bytes that can begin one are
// decoded, so text without them costs a byte comparison each.
//
// Exported for JSON that another encoder wrote on its way to a terminal,
// which has the same gap: encoding/json escapes the C0 controls and writes
// DEL, the C1 controls and the characters that reorder text as they come.
// data must hold whole characters — a character split across two calls is
// passed through in halves, unescaped.
func EscapeActedOn(data []byte) []byte {
	var out []byte
	last := 0
	for i := 0; i < len(data); {
		if c := data[i]; c != 0x7f && c != 0xc2 && c != 0xe2 {
			i++
			continue
		}
		r, size := utf8.DecodeRune(data[i:])
		if !actedOn(r) {
			i += size
			continue
		}
		out = append(out, data[last:i]...)
		out = fmt.Appendf(out, `\u%04x`, r)
		i += size
		last = i
	}
	if out == nil {
		return data
	}
	return append(out, data[last:]...)
}

// actedOn is the part of internal/textclean's rule for what a terminal acts on
// that encoding/json does not already escape — a copy, since pkg cannot
// import internal, and a test there holds the two to one answer.
func actedOn(r rune) bool {
	return r == 0x7f || (r >= 0x80 && r <= 0x9f) ||
		(r >= 0x202a && r <= 0x202e) || (r >= 0x2066 && r <= 0x2069)
}

// MarshalJSON wraps a section's child view in its own envelope, so nested
// views stay discriminated all the way down and agents can switch on "type"
// at any depth.
func (s Section) MarshalJSON() ([]byte, error) {
	// The id is emitted, and it is the field that matters to a machine: Title
	// is prose meant for a person and free to change, while ID is the stable
	// handle a script or an agent addresses a section by — which is why
	// plugin.Page assigns one and cli.go's renderer comments say the id
	// exists so a script can name a section. Dropping it here meant no
	// machine consumer could, on any surface that encodes.
	//
	// Omitted when empty rather than emitted blank, since a section built by
	// hand need not have one and `"id":""` is not an identifier.
	return Marshal(struct {
		ID    string   `json:"id,omitempty"`
		Title string   `json:"title"`
		View  Envelope `json:"view"`
	}{ID: s.ID, Title: s.Title, View: Envelope{View: s.View}})
}

// MarshalJSON flattens the view body next to the type discriminator.
//
// A nil View is legal and encodes as {"type":"unknown"}. That is the rule the
// rest of the contract already assumes — Redact skips a nil section view,
// prettySections skips it, Page.Put ignores it, and a handler may return
// (nil, nil) — and this encoder was the one place that disagreed, by
// panicking. It marshals the view, unmarshals into a map and writes the
// discriminator into it; a nil view round-trips through `null`, which leaves
// the map nil, and assigning into a nil map takes the process down.
//
// The path is not exotic. It is every `-o json`, every `-o yaml`, and every
// MCP tools/call, and on the MCP path the panic happens inside the server's
// per-call goroutine, which no caller-side recover can contain: one plugin
// returning a titled section it could not fill kills the server for every
// other tool the agent had open.
func (e Envelope) MarshalJSON() ([]byte, error) {
	v := forPrograms(e.View)
	body, err := Marshal(withArrays(v))
	if err != nil {
		return nil, err
	}
	// Decoded with its numbers as written: a page's body holds its sections'
	// envelopes, values and all, and through float64 a page wrote
	// 18446744073709551615 as 18446744073709552000.
	var m map[string]any
	if err := decodeNumbers(body, &m); err != nil {
		return nil, err
	}
	if m == nil {
		m = map[string]any{}
	}
	m["type"] = TypeOf(e.View)
	// A table's values in their JSON types, which the field's own encoding
	// cannot give: Values holds every value as its canonical text, and none
	// for a cell whose text is its value.
	if t, ok := v.(Table); ok {
		if values := typedValues(t); values != nil {
			m["values"] = values
		}
	}
	if i, ok := v.(Image); ok {
		addImageInfo(m, i)
	}
	if e.Records {
		addRecords(m)
	}
	return Marshal(m)
}

// forPrograms is v as a program reads it: without the layout of a key, and
// without the markers of a cut tree (machine.go), which become warnings. Those
// are the part of a view written for the screen that is drawn as data, and
// this is the one encoding every json, yaml and MCP answer goes through.
func forPrograms(v View) View {
	switch t := v.(type) {
	case KeyValue:
		return t.WithoutLayout()
	case Tree:
		return t.WithoutCuts()
	}
	return v
}

// withArrays is v with every collection its JSON names — the ones without
// omitempty — set to an empty slice where it is nil, so an empty one encodes
// as [] and not as null.
//
// Nil is what an empty collection usually is in Go, and always is once it has
// crossed the plugin wire, where proto3 cannot tell empty from absent. A
// plugin's empty tree encoded as "roots": null, and `jq '.roots[]'` failed on
// it with "Cannot iterate over null" where [] yields nothing and exits 0 —
// the answer an empty listing owes a script. A table's rows were spared only
// because Redact happens to copy them into a new slice.
//
// Here rather than at each producer, because this is the one encoding every
// json, yaml and MCP answer goes through; nested sections come back through
// it too, each wrapped in its own envelope.
func withArrays(v View) View {
	switch t := v.(type) {
	case KeyValue:
		if t.Pairs == nil {
			t.Pairs = []Pair{}
		}
		return t
	case Table:
		if t.Columns == nil {
			t.Columns = []Column{}
		}
		if t.Rows == nil {
			t.Rows = [][]string{}
		}
		return t
	case Tree:
		if t.Roots == nil {
			t.Roots = []Node{}
		}
		return t
	case Chart:
		// A series' points too, one level down: a plugin's series with no
		// points yet arrives with nil ones. Copied rather than set in place,
		// since the slice is the caller's and a host re-renders the same view.
		series := make([]Series, len(t.Series))
		for i, s := range t.Series {
			if s.Points == nil {
				s.Points = []float64{}
			}
			series[i] = s
		}
		t.Series = series
		return t
	case Sections:
		if t.Items == nil {
			t.Items = []Section{}
		}
		return t
	case Image:
		if t.Data == nil {
			t.Data = []byte{}
		}
		return t
	}
	return v
}

// ToMap returns v's envelope as a generic map with no records, which is what
// the MCP bridge, the csv of a page and sdktest read: the encoding Envelope
// writes by default. A caller that wants records, as `-o yaml` does, builds the
// Envelope and asks it (Envelope.ToMap).
func ToMap(v View) (map[string]any, error) { return Envelope{View: v}.ToMap() }

// ToMap returns the envelope as a generic map, for non-JSON encoders (YAML).
//
// **UseNumber, and it is not a detail.** encoding/json decodes every number
// into a float64, so a round trip through a generic map turned every integer
// a view carries into a floating-point one — invisible on the way back out
// through json, where Go writes a whole float64 as `5`, and plainly visible
// through YAML, where the same table's row count came out as `total: 5.0`.
// Two machine-readable formats disagreeing about the type of the same field
// is the thing a consumer cannot work around, because both look right on
// their own.
//
// The conversion below puts the type back, and keeps the digits with it: a
// number written without a fraction reads back as an integer, one with a
// fraction as a float, and one that no Go number holds exactly as the
// json.Number it is, its own text (asWritten says which).
func (e Envelope) ToMap() (map[string]any, error) {
	raw, err := Marshal(e)
	if err != nil {
		return nil, fmt.Errorf("encoding view: %w", err)
	}
	var m map[string]any
	if err := decodeNumbers(raw, &m); err != nil {
		return nil, fmt.Errorf("decoding view envelope: %w", err)
	}
	out, _ := asWritten(m).(map[string]any)
	return out, nil
}

// decodeNumbers decodes raw into m with every number left the json.Number it
// was written as, so that nothing on the way through rounds it.
func decodeNumbers(raw []byte, m *map[string]any) error {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	return dec.Decode(m)
}

// asWritten replaces every json.Number with the Go type its text describes,
// where that type holds it exactly: an int64, past that a uint64, and a
// float64 where it writes back as the number the text is.
//
// **Any other number stays a json.Number**, for each writer to print as it was
// given. A table's values are decimal text all the way to here, and a query's
// numbers are valued as the text the database sent: an UNSIGNED BIGINT up to
// 2^64-1, a DECIMAL to sixty-five digits. Taken as the float64 nearest them,
// 18446744073709551615 came out of yaml as 1.8446744073709552e+19, which reads
// back as 2^64, and 12345678901234567.89 as 12345678901234568, where json
// wrote every digit: the same cell, two numbers, and nothing reporting it.
func asWritten(v any) any {
	switch t := v.(type) {
	case json.Number:
		if i, err := t.Int64(); err == nil {
			return i
		}
		if u, err := strconv.ParseUint(t.String(), 10, 64); err == nil {
			return u
		}
		if f, err := t.Float64(); err == nil && writesBackAs(f, t.String()) {
			return f
		}
		return t
	case map[string]any:
		for k, val := range t {
			t[k] = asWritten(val)
		}
		return t
	case []any:
		for i, val := range t {
			t[i] = asWritten(val)
		}
		return t
	}
	return v
}

// writesBackAs reports whether f, written in the fewest digits that read back
// as it (as json, yaml and csv all write a float64), is the number text is.
// Compared as exact fractions rather than as text, since 0.10, 1e-1 and 0.1
// are one number: 0.1 is not a float64 exactly, and it writes back as 0.1.
func writesBackAs(f float64, text string) bool {
	written, ok := new(big.Rat).SetString(strconv.FormatFloat(f, 'g', -1, 64))
	given, ok2 := new(big.Rat).SetString(text)
	return ok && ok2 && written.Cmp(given) == 0
}
