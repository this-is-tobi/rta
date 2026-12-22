package hook

// This file reads a call's input out of the start of a payload too large to
// read whole. What makes one that large is a tool's output or a file's text,
// and what the call does is most often whole in front of it.

import (
	"bytes"
	"encoding/json"
	"strings"
)

// inputStart is what came of a tool's input at key (Fields) in the start of a
// payload: the fields that came whole, and the start of the one the cut fell
// in, which cut names. ok is false when the payload was cut before the input.
func inputStart(head []byte, key string) (in map[string]json.RawMessage, cut string, ok bool) {
	for rest := key; rest != ""; {
		var alt string
		alt, rest, _ = strings.Cut(rest, "|")
		value := head
		for path := alt; path != ""; {
			var step string
			step, path, _ = strings.Cut(path, ".")
			fields, last, at := objectStart(value)
			whole, came := fields[step]
			switch {
			case came:
				value = whole
			case last == step:
				value = value[at:]
			default:
				value = nil
			}
		}
		if len(value) == 0 {
			continue
		}
		// Copilot CLI may send the input as the text it arrived in (input).
		var text string
		if value[0] == '"' && json.Unmarshal(closed(value), &text) == nil {
			value = []byte(text)
		}
		in, cut, at := objectStart(value)
		if cut != "" && value[at] == '"' {
			in[cut] = closed(value[at:])
		}
		return in, cut, true
	}
	return nil, "", false
}

// objectStart is the fields that came whole of an object b starts with, and,
// when b ends inside the value of one, that field's name and where its value
// begins.
func objectStart(b []byte) (whole map[string]json.RawMessage, cut string, at int) {
	whole = map[string]json.RawMessage{}
	d := json.NewDecoder(bytes.NewReader(b))
	if t, err := d.Token(); err != nil || t != json.Delim('{') {
		return whole, "", 0
	}
	for d.More() {
		t, err := d.Token()
		name, ok := t.(string)
		if err != nil || !ok {
			break
		}
		at := int(d.InputOffset())
		var v json.RawMessage
		if d.Decode(&v) != nil {
			at += len(b[at:]) - len(bytes.TrimLeft(b[at:], ": \t\r\n"))
			if at == len(b) {
				break
			}
			return whole, name, at
		}
		whole[name] = v
	}
	return whole, "", 0
}

// closed is the JSON string b is, or is the start of: closed where it was
// cut, without the escape the cut fell inside.
func closed(b []byte) json.RawMessage {
	if json.Valid(b) {
		return b
	}
	end := len(b)
	if i := bytes.LastIndexByte(b, '\\'); i > 0 {
		escape := len(b) - i
		before := i - len(bytes.TrimRight(b[:i], `\`))
		if before%2 == 0 && (escape == 1 || (b[i+1] == 'u' && escape < len(`\u0000`))) {
			end = i
		}
	}
	return append(bytes.Clone(b[:end]), '"')
}
