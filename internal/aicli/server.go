package aicli

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"unicode/utf16"

	"github.com/this-is-tobi/rta/internal/textclean/glyph"
)

// Server is an MCP server as a client is told of it: a command it starts, or the
// address of one that runs already.
type Server struct {
	Command string
	Args    []string
	// Env are the variables the client starts it with, NAME=value each. They are in
	// the client's file for anybody to read, so none is a secret.
	Env []string
	// URL is the address of a remote one, and Headers the command the client asks for
	// the headers to call it with (MCP.HeadersHelper).
	URL, Headers string
	// Sent are the headers to call it with, "Name: value" each, for a client whose file
	// has them with a reference in place of what is secret in one.
	Sent []string
	// Transport is how a remote one is spoken to where it is not over http, as "sse".
	Transport string
}

// field is one setting of a server in a client's file: a string, a list of strings,
// the variables of an env block or the headers of a remote one.
type field struct {
	key   string
	value any
}

type variables []string

// headers are lines of a Server's Sent.
type headers []string

// Form is how a client's file writes one server, as far as the clients differ in it.
// The zero Form is what most of them share: the program under command, its arguments
// under args, its variables under env, and a type that is said of a remote server alone.
type Form struct {
	// Local and Remote are what type says of a server the client starts and of one it
	// calls; "" for a client that is told nothing of the first, and the transport of the
	// second.
	Local, Remote string
	// OneList says that command is a list: the program, and its arguments after it.
	OneList bool
	// Env is what the variables are under where that is not env (EnvKey).
	Env string
	// Off is the setting that turns a server off, `disabled` or `enabled`, and OlderOff
	// the one that does where an older release kept them (MCP.OlderKey), for a client
	// that goes by that one there and starts a server the other says is off. "" is a
	// client that either is taken of.
	Off, OlderOff string
}

// offSettings are the two ways the clients' files say that a server is off.
var offSettings = []struct {
	key   string
	value bool
}{{"disabled", true}, {"enabled", false}}

// TurnedOff reports whether a server is one the client keeps and does not start, from
// its entry and whether that is where an older release kept them. unread is what the
// entry says so with, as the file has it, when that is not what the client goes by there:
// the server is started all the same.
func (f Form) TurnedOff(entry map[string]any, older bool) (off bool, unread string) {
	by := f.offBy(older)
	for _, s := range offSettings {
		switch {
		case entry[s.key] != any(s.value):
		case by == "" || by == s.key:
			return true, ""
		default:
			unread = fmt.Sprintf("%q: %t", s.key, s.value)
		}
	}
	return false, unread
}

// OffSetting is what turns a server off for a client that goes by one setting, as its
// file has it.
func (f Form) OffSetting(older bool) string {
	return fmt.Sprintf("%q: %t", f.offBy(older), f.offBy(older) == offSettings[0].key)
}

func (f Form) offBy(older bool) string {
	if older {
		return f.OlderOff
	}
	return f.Off
}

// EnvKey is what the variables of a server are under.
func (f Form) EnvKey() string { return cmp.Or(f.Env, "env") }

// Typed says whether a client's file says of every server which of the two it is.
func (f Form) Typed() bool { return f.Local != "" }

// fields are the settings s is declared with, in the order somebody reads them in.
func (f Form) fields(s Server, helper string, toml bool) []field {
	if s.URL != "" {
		remote := []field{{"url", s.URL}}
		if !toml {
			// Codex takes a url for a remote server by itself, and the clients with a
			// JSON file ask for the transport.
			remote = append([]field{{"type", cmp.Or(f.Remote, s.Transport, "http")}}, remote...)
		}
		if s.Headers != "" {
			remote = append(remote, field{helper, s.Headers})
		}
		if len(s.Sent) > 0 {
			remote = append(remote, field{"headers", headers(s.Sent)})
		}
		return remote
	}
	local := []field{{"command", s.Command}, {"args", s.Args}}
	if f.OneList {
		local = []field{{"command", append([]string{s.Command}, s.Args...)}}
	}
	if f.Typed() {
		local = append([]field{{"type", f.Local}}, local...)
	}
	if len(s.Env) > 0 {
		local = append(local, field{f.EnvKey(), variables(s.Env)})
	}
	return local
}

// Block is what a person adds to the client's file for s under name, in the file's
// own format.
func (m *MCP) Block(name string, s Server) string {
	fields := m.Form.fields(s, m.HeadersHelper, m.TOML)
	if !m.TOML {
		block := object(field{name, raw(object(fields...))})
		keys := strings.Split(m.Key, ".")
		for _, key := range slices.Backward(keys) {
			block = object(field{key, raw(block)})
		}
		var out bytes.Buffer
		_ = json.Indent(&out, []byte(block), "", "  ")
		return out.String()
	}
	var b strings.Builder
	fmt.Fprintf(&b, "[%s.%s]\n", m.Key, name)
	for _, f := range fields {
		b.WriteString(f.key + " = " + written(f.value, true) + "\n")
	}
	return b.String()
}

// raw is JSON already written.
type raw string

// object is fields as one JSON object, on one line and in their order, which a map
// does not keep: it would put a server's args before the command they are for.
func object(fields ...field) string {
	members := make([]string, len(fields))
	for i, f := range fields {
		members[i] = Quote(f.key, false) + ":" + written(f.value, false)
	}
	return "{" + strings.Join(members, ",") + "}"
}

func written(value any, toml bool) string {
	switch v := value.(type) {
	case raw:
		return string(v)
	case []string:
		return "[" + quoteAll(v, toml) + "]"
	case headers:
		set := make([]field, len(v))
		for i, line := range v {
			name, value, _ := strings.Cut(line, ": ")
			set[i] = field{name, value}
		}
		return object(set...)
	case variables:
		if !toml {
			set := make([]field, len(v))
			for i, line := range v {
				name, value, _ := strings.Cut(line, "=")
				set[i] = field{name, value}
			}
			return object(set...)
		}
		set := make([]string, len(v))
		for i, line := range v {
			name, value, _ := strings.Cut(line, "=")
			set[i] = Quote(name, true) + " = " + Quote(value, true)
		}
		return "{ " + strings.Join(set, ", ") + " }"
	}
	return Quote(value.(string), toml)
}

func quoteAll(words []string, toml bool) string {
	quoted := make([]string, len(words))
	for i, word := range words {
		quoted[i] = Quote(word, toml)
	}
	if toml {
		return strings.Join(quoted, ", ")
	}
	return strings.Join(quoted, ",")
}

// Quote is word as a string of a client's file, in JSON or in TOML. Not strconv's: Go
// writes what a terminal does not show as \x1b or \U000e0001, which JSON has not, and
// TOML not the first.
func Quote(word string, toml bool) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range word {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case glyph.Seen(r):
			b.WriteRune(r)
		case r <= 0xffff:
			fmt.Fprintf(&b, `\u%04x`, r)
		case toml:
			fmt.Fprintf(&b, `\U%08x`, r)
		default:
			high, low := utf16.EncodeRune(r)
			fmt.Fprintf(&b, `\u%04x\u%04x`, high, low)
		}
	}
	b.WriteByte('"')
	return b.String()
}
