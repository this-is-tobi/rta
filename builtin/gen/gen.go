// Package gen is the built-in generator plugin: cryptographically random
// passwords, tokens and UUIDs. Pure computation, no network, no state — the
// only entropy source anywhere in it is crypto/rand.
//
// Nothing here reveals a secret the caller did not already have, or uses one
// on their behalf — the kv.get precedent is about crossing
// the line between "protected at rest" and "revealed", and there is no "at
// rest" here: every value is synthesized fresh, with no prior owner, and
// handed straight back to the caller who asked for it. So everything below
// stays Read, needs no grant, and has nothing for --dry-run to preview.
package gen

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"math"
	"math/big"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

const (
	lowerChars  = "abcdefghijklmnopqrstuvwxyz"
	upperChars  = "ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	digitChars  = "0123456789"
	symbolChars = "!@#$%^&*()-_=+[]{}<>?"
	// ambiguousChars are dropped by --exclude-ambiguous: characters that are
	// easy to mistype or misread from a printed or handwritten copy.
	ambiguousChars = "0O1lI"

	// Caps on numeric inputs. Table's contract already forbids streaming
	// unbounded rows into a slice; gen is the first plugin
	// whose own numeric fields can drive an unbounded loop, so it needs its
	// own bound rather than inheriting one.
	maxCount          = 1000
	maxPasswordLength = 1024
	maxTokenBytes     = 4096

	// hold is how long a tile keeps what it drew.
	//
	// **A value that changes every few seconds cannot be read, let alone copied, before it
	// is gone**, and that is the pace of a tile whose capability declares none: the
	// password on it was a different one each time a person looked up from copying the
	// last. It is a floor, which a configuration can lengthen and never shorten.
	//
	// And a minute short of the pace from which a host leaves a tile unrun when it starts.
	// That is for a run which costs somebody something, and this one costs nobody: the
	// overview held its values for a day, so the tile a person had added in order to have
	// them there said at every start that it had not been run, until they pressed `r`.
	hold = plugin.SlowPace - time.Minute
)

// Plugin returns the gen plugin declaration.
func Plugin() plugin.Plugin {
	return plugin.Plugin{
		Name:    "gen",
		Summary: "Generate passwords, tokens and UUIDs — offline, crypto/rand only",
		Capabilities: []plugin.Capability{
			{
				ID:      "gen.overview",
				Title:   "Generators",
				Summary: "A sampler of the shapes worth generating, ready to use",
				// Being called `overview` would make this gen's dashboard tile, and
				// the host leaves it off the automatic dashboard on purpose
				// (tui.leftOff): a table of fresh secrets is not a status. It is one
				// `rta dashboard add` away for somebody who wants it, and what is
				// on it is real, usable secrets, whose shoulder-surf and
				// screen-share risk was raised explicitly and accepted — on the
				// same "H hides it" basis every other tile's visibility rests on,
				// and the same basis kv.overview and grant.list already show state
				// some viewers would rather not have on a projector. It is the
				// overview and not gen.password because the question at a glance is
				// "which shape do I need" — a password, an actual 32-byte key, a
				// UUID — and a column of passwords cannot answer it.
				//
				// NoPreview is not the declaration for that: it governs the automatic
				// dashboard, which leftOff already keeps this off, and a plugin whose
				// overview is NoPreview falls through to gen.password, which is the
				// same secret as one line.
				Refresh: hold,
				// Wide enough for a 44-character base64 key between the longest
				// label and its bits, and for the frame around them. Everything
				// here is a real value somebody is meant to read and copy, and a
				// value that wrapped or got an ellipsis is not one — this is the
				// one tile whose content has a natural minimum width rather than
				// a natural amount.
				MinWidth: 73,
				Description: "Generates one of each common shape side by side — passwords, encryption " +
					"key material, URL-safe and TOTP tokens, UUIDs — labelled with what it is for, the " +
					"entropy it actually carries and the call that reproduces it, so picking the " +
					"right shape does not require remembering the inputs first. With `detail`: every " +
					"preset, plus why a \"32-character key\" is not a 32-byte one. Every value is real " +
					"and freshly generated; nothing is an example.",
				Safety:     plugin.Read,
				Idempotent: false, // fresh randomness every call, by design
				Detailed:   true,
				// The compact table (sample.go) always names its generated cell "Value",
				// whether that is a password, a key or a UUID — one column shared by every
				// recipe, which is what lets one Copy cover a table mixing all three. It
				// never has exactly one row (five recipes, always), so every `c` against
				// it reaches the picker, never the direct single-value copy.
				Copy: "Value",
				Run:  runOverview,
			},
			{
				ID:      "gen.password",
				Title:   "Password",
				Summary: "Generate a cryptographically random password", Keywords: []string{"pwgen"},
				Description: "Characters are drawn uniformly, with no modulo bias. Reports entropy in " +
					"bits: length x log2(alphabet size).",
				Safety: plugin.Read,
				Inputs: []plugin.Field{
					// Bounded at the limits specFrom holds. The host once clamped
					// to a declared Min and Max, which turned --length 0 into a
					// one-character password, and the declared maximum then was
					// 4096, four times the real one; it refuses outside them now,
					// and the schema tells a model the range.
					{Name: "length", Type: plugin.Int, Default: 20, Min: 1, Max: maxPasswordLength, Help: "characters"},
					{Name: "no-lower", Type: plugin.Bool, Help: "exclude lowercase letters"},
					{Name: "no-upper", Type: plugin.Bool, Help: "exclude uppercase letters"},
					{Name: "no-digits", Type: plugin.Bool, Help: "exclude digits"},
					{Name: "symbols", Type: plugin.Bool, Config: "password.symbols", Help: "include symbols: " + symbolChars},
					{Name: "exclude-ambiguous", Type: plugin.Bool, Config: "password.exclude-ambiguous", Help: "drop look-alike characters: " + ambiguousChars},
					// Bounded at the limits boundedCount holds, as length is and
					// for its reason: a count of 0 or less became one password
					// without a word, and the 1000 cap was the handler's alone,
					// out of sight of the schema, the card and dashboard add.
					{Name: "count", Type: plugin.Int, Default: 1, Min: 1, Max: maxCount, Help: "how many to generate"},
				},
				// A generated value exists only in the result on screen — there is no
				// store to re-read it from — so `c` copies it from there.
				Copy: "Password",
				// The value alone when the answer goes to a pipe: `gen password | pbcopy`.
				Primary: "Password",
				Refresh: hold,
				Run:     runPassword,
			},
			{
				ID:      "gen.token",
				Title:   "Token",
				Summary: "Generate random bytes, formatted as hex/base64/base32", Keywords: []string{"api", "secret", "bearer", "key", "create"},
				Description: "crypto/rand bytes, formatted by `encoding`. base32 at the right length " +
					"is already a TOTP secret (RFC 4648/6238) — there is no separate gen.totp.",
				Safety: plugin.Read,
				Inputs: []plugin.Field{
					// Bounded at the limits runToken holds, for the reason
					// gen.password gives.
					{Name: "length", Type: plugin.Int, Default: 32, Min: 1, Max: maxTokenBytes, Help: "bytes of entropy"},
					{Name: "encoding", Type: plugin.String, Config: "encoding", Default: "hex",
						Options: []string{"hex", "base64", "base64url", "base32"}, Help: "output encoding"},
				},
				Copy:    "token",
				Primary: "token",
				Refresh: hold,
				Run:     runToken,
			},
			{
				ID:      "gen.uuid",
				Title:   "UUID",
				Summary: "Generate a UUID: v4 random (default) or v7 time-ordered",
				Description: "v1/v3/v5/v6 are deliberately not offered: v1 leaks the generating machine's " +
					"MAC address and a timestamp, v3/v5 hash a namespace+name instead of generating " +
					"anything (a different operation), and v6 is superseded by v7 for the same " +
					"time-ordering goal, per RFC 9562's own recommendation.",
				Safety: plugin.Read,
				Inputs: []plugin.Field{
					{Name: "version", Type: plugin.String, Default: "4", Options: []string{"4", "7"}, Help: "UUID version"},
					// Bounded for the reason gen.password's count is.
					{Name: "count", Type: plugin.Int, Default: 1, Min: 1, Max: maxCount, Help: "how many to generate"},
				},
				Copy:    "UUID",
				Primary: "UUID",
				Refresh: hold,
				Run:     runUUID,
			},
		},
	}
}

// passwordSpec is a password's whole definition: how long, and drawn from
// what. Keeping it a value rather than a set of request lookups is what lets
// the overview offer named presets (sample.go) through the very code path
// `gen password` runs — one implementation of "what is a strong password
// here", not one per caller.
type passwordSpec struct {
	length   int
	alphabet string
}

// bits is the entropy a password of this shape carries: length x log2 of the
// alphabet size. It is the number that makes two presets comparable.
func (s passwordSpec) bits() float64 {
	if s.alphabet == "" {
		return 0
	}
	return float64(s.length) * math.Log2(float64(len(s.alphabet)))
}

func (s passwordSpec) generate() (string, error) { return randomString(s.alphabet, s.length) }

// alphabet assembles the character set from the classes asked for.
func alphabet(lower, upper, digits, symbols, excludeAmbiguous bool) string {
	out := ""
	if lower {
		out += lowerChars
	}
	if upper {
		out += upperChars
	}
	if digits {
		out += digitChars
	}
	if symbols {
		out += symbolChars
	}
	if excludeAmbiguous {
		out = dropChars(out, ambiguousChars)
	}
	return out
}

// specFrom reads a password shape out of a request.
func specFrom(req plugin.Request) (passwordSpec, *view.Error) {
	// Resolve fills the default when --length is not given, so a zero or a
	// negative here is one somebody asked for.
	length := req.Int("length")
	if length <= 0 {
		return passwordSpec{}, view.Errorf("gen.password.tooshort", "length %d: a password needs at least one character", length).
			WithHint("leave " + req.Surface().InputName("length") + " out for the default of 20").WithInput("length")
	}
	if length > maxPasswordLength {
		return passwordSpec{}, view.Errorf("gen.password.toolong", "length %d exceeds the %d-character limit", length, maxPasswordLength).WithInput("length")
	}
	a := alphabet(!req.Bool("no-lower"), !req.Bool("no-upper"), !req.Bool("no-digits"),
		req.Bool("symbols"), req.Bool("exclude-ambiguous"))
	if a == "" {
		return passwordSpec{}, view.Errorf("gen.password.noalphabet", "every character class was excluded — nothing left to generate from").
			WithHint("leave " + req.Surface().InputName("no-upper") + " or " + req.Surface().InputName("no-digits") +
				" out, or give " + req.Surface().InputName("symbols"))
	}
	return passwordSpec{length: length, alphabet: a}, nil
}

func runPassword(_ context.Context, req plugin.Request) (view.View, error) {
	spec, verr := specFrom(req)
	if verr != nil {
		return nil, verr
	}
	count, verr := boundedCount(req)
	if verr != nil {
		return nil, verr
	}

	// Read whole: a password up to the longest one allowed, cut to its row's
	// line, still looks like a password, and copied off the screen it is a
	// different one.
	t := view.Table{Columns: []view.Column{
		{Name: "Password", Whole: true},
		{Name: "Entropy (bits)", Kind: view.KindNumber},
	}}
	for range count {
		pw, err := spec.generate()
		if err != nil {
			return nil, view.Errorf("gen.rand.failed", "reading randomness: %v", err)
		}
		t.Add(view.Plain(pw), view.Number(fmt.Sprintf("%.1f", spec.bits()), spec.bits()))
	}
	t.Total = len(t.Rows)
	return t, nil
}

// token returns n bytes of randomness in the named encoding. The byte count
// is the security parameter and the encoding is only how it is written down,
// which is why callers ask for bytes and never for an output length.
func token(n int, encoding string) (string, error) {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	switch encoding {
	case "base64":
		return base64.StdEncoding.EncodeToString(buf), nil
	case "base64url":
		// Unpadded, as JWTs, WebAuthn and Python's token_urlsafe write it. The
		// URL-safe alphabet is chosen to put a token in a URL or a file name,
		// where the = of the padded form is the one character that has to be
		// escaped again, and nothing needs it: the length is known.
		return base64.RawURLEncoding.EncodeToString(buf), nil
	case "base32":
		return base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(buf), nil
	default:
		return hex.EncodeToString(buf), nil
	}
}

func runToken(_ context.Context, req plugin.Request) (view.View, error) {
	length := req.Int("length")
	if length <= 0 {
		return nil, view.Errorf("gen.token.tooshort", "length %d: a token needs at least one byte", length).
			WithHint("leave " + req.Surface().InputName("length") + " out for the default of 32").WithInput("length")
	}
	if length > maxTokenBytes {
		return nil, view.Errorf("gen.token.toolong", "length %d exceeds the %d-byte limit", length, maxTokenBytes).WithInput("length")
	}
	encoded, err := token(length, req.String("encoding"))
	if err != nil {
		return nil, view.Errorf("gen.rand.failed", "reading randomness: %v", err)
	}
	return view.KeyValue{Pairs: []view.Pair{
		{Key: "token", Value: encoded},
		{Key: "bytes", Value: fmt.Sprintf("%d", length)},
		{Key: "entropy", Value: fmt.Sprintf("%d bits", length*8)},
	}}, nil
}

func runUUID(_ context.Context, req plugin.Request) (view.View, error) {
	count, verr := boundedCount(req)
	if verr != nil {
		return nil, verr
	}
	version := req.String("version")
	t := view.Table{Columns: []view.Column{{Name: "UUID"}}}
	for range count {
		id, err := newUUID(version)
		if err != nil {
			return nil, view.Errorf("gen.rand.failed", "reading randomness: %v", err)
		}
		t.Rows = append(t.Rows, []string{id})
	}
	t.Total = len(t.Rows)
	return t, nil
}

// boundedCount holds count to the range both count fields declare, which the
// host refuses outside of before a handler runs; this is the same bound for a
// Request built by hand. Resolve fills the default when --count is not given,
// so a zero or a negative here is one somebody asked for — and it used to be
// answered with one value, the silent substitution a zero length stopped
// being.
func boundedCount(req plugin.Request) (int, *view.Error) {
	count := req.Int("count")
	if count <= 0 {
		return 0, view.Errorf("gen.count.toofew", "count %d: generating needs a count of at least one", count).
			WithHint("leave " + req.Surface().InputName("count") + " out for one").WithInput("count")
	}
	if count > maxCount {
		return 0, view.Errorf("gen.count.toomany", "count %d exceeds the %d limit", count, maxCount).WithInput("count")
	}
	return count, nil
}

// dropChars removes every rune of drop from s.
func dropChars(s, drop string) string {
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune(drop, r) {
			return -1
		}
		return r
	}, s)
}

// randomString draws length characters from alphabet using an unbiased
// selection: rand.Int against the exact alphabet size, never rand.Intn or a
// modulo reduction, both of which favor low indices unless the alphabet size
// happens to divide the RNG's range evenly.
func randomString(alphabet string, length int) (string, error) {
	buf := make([]byte, length)
	max := big.NewInt(int64(len(alphabet)))
	for i := range buf {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		buf[i] = alphabet[n.Int64()]
	}
	return string(buf), nil
}

// newUUID generates one UUID of the named version. Anything but "7" is v4,
// matching the field's default rather than erroring on a value the schema
// already constrains.
func newUUID(version string) (string, error) {
	gen := uuid.NewRandom
	if version == "7" {
		gen = uuid.NewV7
	}
	id, err := gen()
	if err != nil {
		return "", err
	}
	return id.String(), nil
}
