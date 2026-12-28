package textclean

import (
	"net/url"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/internal/textclean/glyph"
)

// What the two cleaners promise, held against arbitrary bytes: nothing a
// terminal acts on survives Terminal, nothing a model reads as invisible
// survives Model, and cleaning twice is cleaning once. Every string an agent
// ever reads back from rta went through one of these, and this is the code
// path where a missed byte is a security event rather than a display bug.
//
// Cleaning twice is cleaning once for Terminal too, and not only because the
// TUI and the renderer can each clean one value: lockdown holds a credential
// lock's name to what Terminal makes of it, and the name is one the bridge
// already cleaned, so a second pass that changed it would leave the identity
// an incident is about impossible to lock.
func FuzzTerminal(f *testing.F) {
	for _, seed := range []string{
		"plain", "tab\tand\nnewline", "esc\x1b[31mred", "osc\x1b]52;c;Y3VybA==\x07",
		"c1 csi\x9b2J", "c1 osc\x9d0;title\x9c", "del\x7f", "bad\xff\xe2\x80\xaeutf8 beside an override",
		"bidi\u202e", "\xff\xfe bad utf8", "",
		"never closed\x1b]0;title\nnext", "apc\x1b_a\x1b\\b", "dcs\x1bPq\ab\x18c", "color\x1b[31\nnext",
		"control inside\x1b\x1e]0;title\nnext",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		out := Terminal(s)
		if strings.Count(out, "\n") != strings.Count(s, "\n") {
			t.Fatalf("Terminal(%q) = %q has lost a line", s, out)
		}
		if strings.ContainsFunc(out, actsOn) || !utf8.ValidString(out) {
			t.Fatalf("Terminal(%q) = %q still carries a character or a byte a terminal acts on", s, out)
		}
		if again := Terminal(out); again != out {
			t.Fatalf("Terminal is not idempotent: %q -> %q -> %q", s, out, again)
		}
		if !dirtyForTerminal(s) && out != s {
			t.Fatalf("Terminal changed a clean string: %q -> %q", s, out)
		}
	})
}

func FuzzModel(f *testing.F) {
	for _, seed := range []string{
		"plain", "zero\u200bwidth", "tag\U000e0041block", "bidi\u202eoverride", "joiner\u2060",
		"esc\x1b[0m and \u200b both", "", "\xff",
		// Invalid UTF-8 that ansi.Strip turns into U+E0001 by dropping the
		// bytes between its pieces — which is why the invisible filter runs
		// after the strip and not before.
		"\xf3\xf3\xa0\x80\xf7\x81\x00",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		out := Model(s)
		if strings.ContainsFunc(out, actsOn) || strings.ContainsFunc(out, isInvisible) || !utf8.ValidString(out) {
			t.Fatalf("Model(%q) = %q still carries something a model reads and a person cannot see", s, out)
		}
		if again := Model(out); again != out {
			t.Fatalf("Model is not idempotent: %q -> %q -> %q", s, out, again)
		}
	})
}

// What Record promises a person approving a record, held against arbitrary
// bytes: shown as it is only when every character reads as itself, quoted
// otherwise in a form that reads back as exactly the record, and never the
// same showing for two records — shown as it is never begins with a
// quotation mark, quoted always does, and Go's quoting is one to one. What
// it shows holds nothing a terminal acts on and nothing a reader cannot see.
func FuzzRecord(f *testing.F) {
	for _, seed := range []string{
		"prod/db", "prod/db ", " prod/db", "two words", `"quoted"`, `dir\sub\me`, "", "\xff",
		"https://g" + string(rune(0x456)) + "thub.com/", "g" + string(rune(0x456)) + "thub.com:8443", "https://g%D1%96thub.com/",
		"prod/db" + string(rune(0xa0)), "prod/db" + string(rune(0x200b)), "a" + string(rune(0xfe0f)),
		"prod/db" + string(rune(0x2800)),
		"invoice" + string(rune(0x202e)) + "fdp.exe", "tag" + string(rune(0xe0041)), "tab\tnew\nline",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		shown := Record(s)
		if strings.ContainsFunc(shown, func(r rune) bool { return !glyph.Seen(r) }) || !utf8.ValidString(shown) {
			t.Fatalf("Record(%q) = %q still holds a character a reader does not see as itself", s, shown)
		}
		if Terminal(shown) != shown {
			t.Fatalf("Record(%q) = %q holds something a terminal acts on", s, shown)
		}
		// The record's own spelling is what is left when the note beside a
		// host is taken off, and a note is there only for a host.
		out := WithoutNote(shown)
		if note := hostNote(s); (out != shown) != (note != "") || (note != "" && shown != out+" ("+note+")") {
			t.Fatalf("Record(%q) = %q, but the note beside it is %q", s, shown, note)
		}
		if out == s {
			if strings.HasPrefix(s, `"`) || strings.ContainsRune(s, ' ') {
				t.Fatalf("Record(%q) showed it as it is, and it reads as a quoted or a listed record", s)
			}
			return
		}
		if back, ok := glyph.Unquote(out); !ok || back != s {
			t.Fatalf("Record(%q) = %q, which reads back as %q (%v)", s, out, back, ok)
		}
	})
}

// Address, held against arbitrary text: one that a client calls is said with the host the
// client calls, whoever wrote the rest of it, and saying it twice is saying it once. A box
// that holds it shows as many characters as it has, each its own or a mark.
func FuzzAddress(f *testing.F) {
	for _, seed := range []string{
		"https://ana:s3cret@git.example/x", "http://evil.example:80/@api.example/x", "ssh://git@evil.example:22/a@api.example/x",
		"https://evil.example:443/x?mail=me@api.example#@c", "git@evil.example:a@api.example/x", "ana:s3cret@git.example:x", "//a:b@c/x",
		" https://a:b%40c/x", "https:/a:b@c", "https//a:b@c", "https://[::1]:x/@y", "https://h/x?a=b;token=c)d&e=f", "/srv/a:b@c", "http://h:/a#@b\x17", "",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		if box := Covered(s); utf8.RuneCountInString(box) != utf8.RuneCountInString(s) {
			t.Fatalf("a box shows %q as %q, which is not as long", s, box)
		} else if at := unlike(s, box); at != "" {
			t.Fatalf("a box shows %q as %q, whose %q is neither its own nor a mark", s, box, at)
		}
		out := Address(s)
		called, err := url.Parse(s)
		if err != nil || called.Host == "" || called.Scheme == "" {
			return
		}
		// A fragment may hold a control character and nothing before it may, and the # can be
		// in what was left out. What is said then parses for nobody, and is guessed about.
		plain := string(slices.DeleteFunc([]byte(out), func(b byte) bool { return b < ' ' || b == 0x7f }))
		if shown, err := url.Parse(plain); err != nil || shown.Host != called.Host {
			t.Fatalf("a call to %q is said as %q, whose host is not %q (%v)", s, out, called.Host, err)
		}
		if _, err := url.Parse(out); err != nil {
			return
		}
		if again := Address(out); again != out {
			t.Fatalf("Address is not idempotent: %q -> %q -> %q", s, out, again)
		}
	})
}

// unlike is the first character of box that is not the one s has there and no mark.
func unlike(s, box string) string {
	held, i := []rune(s), 0
	for _, shown := range box {
		if shown != held[i] && shown != '*' {
			return string(shown)
		}
		i++
	}
	return ""
}

// Secrets, held against arbitrary text: masking twice is masking once, so a
// subject masked when it was recorded and again when it is shown reads the
// same; and no token of a shape it knows survives it.
func FuzzSecrets(f *testing.F) {
	for _, seed := range []string{
		"PGPASSWORD=s3cret psql", "curl -u a:b -H 'Authorization: Bearer x' https://u:p@h/?token=t",
		"mysql -pX app", "sshpass -p x ssh h", "--token=a --password b", `{"api_key":"k"}`,
		`curl -su "ada":"a b" -H 'X-Api-Key: '"$K" h`, `sh -c "curl -u \"a:b c\" h"`, "echo 'x: it'\"'\"'s' | sudo -S ls", "docker run -u $(id -u):$(id -g) x",
		"redis-cli -a x; docker login -p x h", "set -gx API_KEY x", "htpasswd -nb a b | tee x", "sudo -S <<< x", `jq '{key: .key, password: "x"}'`,
		"ghp_" + strings.Repeat("a", 36), "-----BEGIN RSA PRIVATE KEY-----\nMII", "", "\xff",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, s string) {
		out := Secrets(s)
		if again := Secrets(out); again != out {
			t.Fatalf("Secrets is not idempotent: %q -> %q -> %q", s, out, again)
		}
		if left := secretShapes().tokens.FindString(out); left != "" {
			t.Fatalf("Secrets(%q) = %q still holds %q", s, out, left)
		}
	})
}
