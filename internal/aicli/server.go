package aicli

import (
	"bytes"
	"cmp"
	"encoding/json"
	"fmt"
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
	// Transport is how a remote one is spoken to where it is not over http, as "sse".
	Transport string
}

// field is one setting of a server in a client's file: a string, a list of strings,
// or the variables of an env block.
type field struct {
	key   string
	value any
}

type variables []string

// fields are the settings s is declared with, in the order somebody reads them in.
func (s Server) fields(helper string, toml bool) []field {
	if s.URL != "" {
		remote := []field{{"url", s.URL}}
		if !toml {
			// Codex takes a url for a remote server by itself, and the clients with a
			// JSON file ask for the transport.
			remote = append([]field{{"type", cmp.Or(s.Transport, "http")}}, remote...)
		}
		if s.Headers != "" {
			remote = append(remote, field{helper, s.Headers})
		}
		return remote
	}
	local := []field{{"command", s.Command}, {"args", s.Args}}
	if len(s.Env) > 0 {
		local = append(local, field{"env", variables(s.Env)})
	}
	return local
}

// Block is what a person adds to the client's file for s under name, in the file's
// own format.
func (m *MCP) Block(name string, s Server) string {
	fields := s.fields(m.HeadersHelper, m.TOML)
	if !m.TOML {
		var out bytes.Buffer
		_ = json.Indent(&out, []byte(object(field{m.Key, raw(object(field{name, raw(object(fields...))}))})), "", "  ")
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
