package cert

import (
	"context"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/builtin/internal/certname"
	"github.com/this-is-tobi/rta/internal/tlstrust"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// This file is the person's half of trusting a server on first use
// (internal/tlstrust): looking at what a server presented, trusting it, and
// taking it back. None of it is a tool: which certificate stands in for a CA
// on a connection decides where a plugin sends its credential, and that is the
// one question an agent — or a prompt it read — must never answer.

// trustCapabilities are the three capabilities over what is trusted.
func trustCapabilities() []plugin.Capability {
	serverHelp := "the server as a refusal names it: host:port, or a forward's coordinate"
	pluginField := plugin.Field{Name: "plugin", Type: plugin.String, Suggest: suggestPlugins,
		Help: "only what this plugin met, when two reach the same server"}
	return []plugin.Capability{
		{
			ID:      "cert.trust",
			Flash:   true,
			Summary: "Trust the certificate a server presented, after looking at it",
			Description: "A server whose certificate nothing on this machine vouches for — a self-signed " +
				"appliance, a cluster's own CA, a certificate that expired — is refused on its first call, " +
				"and what it presented is kept here. This shows it, the SHA-256 `cert.inspect` prints with " +
				"it, and on your yes trusts it for that plugin's calls to that server: a later call reaches " +
				"it, and a renewal signed by the CA that signed it too, while a server presenting anything else " +
				"is refused again and its certificate kept for you to look at. Through a `kube:` forward the " +
				"first certificate is trusted as it arrives, and only a change waits here. With no server, " +
				"every certificate waiting is shown, one at a time. With `sha256`, the digest its administrator " +
				"gave you, a certificate that is another one is refused. Never reachable over MCP.",
			Safety:     plugin.Write,
			Idempotent: true,
			Inputs: []plugin.Field{
				{Name: "server", Type: plugin.String, Positional: true, Suggest: suggestWaiting, Help: serverHelp},
				pluginField,
				{Name: digestInput, Type: plugin.String, Help: "trust it only if this is its SHA-256: " + digestSpellings("cert.inspect")},
			},
			HumanOnly: true,
			Run:       runTrust,
		},
		{
			ID:      "cert.trusted",
			Title:   "Trusted servers",
			Summary: "The servers whose certificates this machine trusts, and those waiting",
			Description: "Every server a plugin's calls met with a certificate nothing here vouches for: the one " +
				"trusted for it, when, and how — as it arrived through a `kube:` forward, or on your word — and " +
				"the one waiting for you to look at, the first a server presented or one other than the one " +
				"trusted. Never reachable over MCP: which forwards and servers the operator reaches is theirs.",
			Safety:     plugin.Read,
			Idempotent: true,
			NoPreview:  true,
			HumanOnly:  true,
			// Trusting and forgetting are row actions on the list itself, where both
			// halves of what they act on are on the row, matched to their inputs by
			// column name. That leaves a form nothing to ask, so each asks in a line.
			// Trusting takes the row's digest along: the list may be an hour old, and
			// the certificate that waits by then is one nobody looked at.
			Actions: []plugin.Action{
				{Key: "t", Label: "trust", Target: "cert.trust", Source: plugin.ActionRow, Confirm: true,
					Seed: map[string]string{digestInput: digestColumn}},
				{Key: "x", Label: "forget", Target: "cert.forget", Source: plugin.ActionRow, Confirm: true},
			},
			Run: runTrusted,
		},
		{
			ID:      "cert.forget",
			Flash:   true,
			Summary: "Forget what was trusted for a server",
			Description: "Takes back the certificate trusted for a server and any waiting: the next call there " +
				"meets its certificate as a first one, so a server behind a forward is trusted again as it " +
				"arrives, and any other waits for you. For a connection that now names a CA, a server gone, or " +
				"a certificate trusted by mistake. Never reachable over MCP.",
			Safety:     plugin.Write,
			Idempotent: true,
			Inputs: []plugin.Field{
				{Name: "server", Type: plugin.String, Positional: true, Required: true, Suggest: suggestRemembered,
					Help: serverHelp},
				pluginField,
			},
			HumanOnly: true,
			Run:       runForget,
		},
	}
}

// chosen is the records a call names: every one, or those of server, narrowed
// to one plugin when it names one.
func chosen(req plugin.Request, keep func(tlstrust.Server) bool) ([]tlstrust.Server, *view.Error) {
	servers, verr := tlstrust.List()
	if verr != nil {
		return nil, verr
	}
	server, ns := strings.TrimSpace(req.String("server")), strings.TrimSpace(req.String("plugin"))
	var out []tlstrust.Server
	for _, s := range servers {
		if (server == "" || s.Server == server) && (ns == "" || s.Plugin == ns) && keep(s) {
			out = append(out, s)
		}
	}
	return out, nil
}

const (
	digestInput  = "sha256"
	digestColumn = "SHA-256"
)

// digestGiven is the digest a call names, in the spelling Fingerprint gives one, and ""
// for a call that names none. Whole: the start of one is what a list shows, and
// the shorter it is, the less it takes to make another certificate that starts the same.
//
// **Given empty is no digest left out.** Read as one, `--sha256 ""` trusted whatever
// waited, with no card shown and no terminal to show it on: the very call the input is
// there to stop.
func digestGiven(req plugin.Request) (string, *view.Error) {
	if _, given := req.Values()[digestInput]; !given {
		return "", nil
	}
	raw := strings.TrimSpace(req.String(digestInput))
	if raw == "" {
		return "", view.Errorf("core.trust.digest", "%s is empty, and names no certificate", req.Surface().InputName(digestInput)).
			WithHint("give the SHA-256 its administrator gave you, " + digestSpellings(req.Surface().CapabilityName("cert.inspect")) +
				", or leave it out to look at " +
				"the certificate before trusting it").WithInput(digestInput)
	}
	digest, ok := spelledDigest(raw)
	if !ok {
		return "", view.Errorf("core.trust.digest", "that is no SHA-256 of a certificate").
			WithHint("the whole of it: " + digestSpellings(req.Surface().CapabilityName("cert.inspect"))).WithInput(digestInput)
	}
	return digest, nil
}

// digestSpellings are the spellings of a digest digestGiven reads, as the help and a
// refusal say them, with inspect the name of cert.inspect.
func digestSpellings(inspect string) string {
	return "64 hexadecimal digits, with or without a colon between each pair, as " + inspect + " prints them, alone or " +
		"after what openssl x509 -noout -fingerprint -sha256 or openssl dgst -sha256 prints before them"
}

// spelledDigest is raw in the spelling Fingerprint gives a digest, and whether raw is one
// in a spelling a tool prints: the 64 hexadecimal digits as `rta cert inspect` prints them,
// a colon between each pair after "sha256 Fingerprint=" as `openssl x509 -noout -fingerprint
// -sha256` prints them ("SHA256 Fingerprint=" before OpenSSL 3), and after
// "SHA2-256(file)= " as `openssl dgst -sha256` does ("SHA256(file)= " before OpenSSL 3).
//
// **Those and no other.** A digest is read off one screen and typed or pasted into
// another, and a spelling none of them prints is one that changed on the way. Read
// loosely, colons were dropped wherever they stood, and "SHA256:" was taken off the
// front, which is how ssh-keygen begins the digest of a key, in base64.
func spelledDigest(raw string) (string, bool) {
	digest := raw
	switch fingerprint := "sha256 Fingerprint="; {
	case len(raw) > len(fingerprint) && strings.EqualFold(raw[:len(fingerprint)], fingerprint):
		digest = raw[len(fingerprint):]
	case strings.HasPrefix(raw, "SHA2-256("), strings.HasPrefix(raw, "SHA256("):
		end := strings.LastIndex(raw, ")= ")
		if end < 0 {
			return "", false
		}
		digest = raw[end+len(")= "):]
	}
	if strings.Contains(digest, ":") {
		pairs := strings.Split(digest, ":")
		if len(pairs) != sha256.Size || slices.ContainsFunc(pairs, func(p string) bool { return len(p) != 2 }) {
			return "", false
		}
		digest = strings.Join(pairs, "")
	}
	digest = strings.ToLower(digest)
	if b, err := hex.DecodeString(digest); err != nil || len(b) != sha256.Size {
		return "", false
	}
	return digest, true
}

// otherThan refuses to trust what waits, none of which is the certificate digest is of.
func otherThan(req plugin.Request, digest string, waiting []tlstrust.Server) *view.Error {
	s := waiting[0]
	what := "what " + s.Server + " presented to " + s.Plugin + " is another certificate than that"
	if s.Trusted != nil && s.Trusted.Fingerprint() == digest {
		what = "that certificate is already trusted for " + s.Server + ", which presents another one now"
	}
	return view.Errorf("core.trust.other", "%s", what).
		WithHint("the SHA-256 of the one that waits is " + s.Pending.Fingerprint() + ": compare it with what the " +
			"server's administrator says it is").WithInput(digestInput)
}

func waitingOnly(s tlstrust.Server) bool { return s.Pending != nil }

func runTrust(_ context.Context, req plugin.Request) (view.View, error) {
	sf := req.Surface()
	named := strings.TrimSpace(req.String("server")) != ""
	digest, verr := digestGiven(req)
	if verr != nil {
		return nil, verr
	}
	waiting, verr := chosen(req, waitingOnly)
	if verr != nil {
		return nil, verr
	}
	if len(waiting) == 0 {
		what := "no certificate waits to be trusted"
		if named {
			what = "no certificate " + req.String("server") + " presented waits to be trusted"
		}
		return nil, view.Errorf("core.trust.none", "%s", what).
			WithHint("a call that meets a certificate nothing here vouches for keeps it here; " +
				sf.CapabilityName("cert.trusted") + " lists what is kept").WithInput("server")
	}
	// Every one waiting, unseen, is not a thing a script may trust: at a
	// terminal each is asked about, and anywhere else the server is named.
	if !named && !req.CanConfirm() && !req.DryRun {
		return nil, view.Errorf("core.trust.unnamed", "%d certificates wait, and none is named", len(waiting)).
			WithHint("name the server to trust what it presented — " + sf.CapabilityName("cert.trusted") +
				" lists them — or run this at a terminal, which shows each and asks").WithInput("server")
	}
	if digest != "" {
		named := slices.DeleteFunc(slices.Clone(waiting), func(s tlstrust.Server) bool { return s.Pending.Fingerprint() != digest })
		if len(named) == 0 {
			return nil, otherThan(req, digest, waiting)
		}
		waiting = named
	}
	if req.DryRun {
		cards := make([]string, len(waiting))
		for i, s := range waiting {
			cards[i] = "would trust " + card(s)
		}
		return view.Text{Body: strings.Join(cards, "\n\n")}, nil
	}
	table := view.Table{Columns: []view.Column{{Name: "Plugin"}, {Name: "Server"}, {Name: "Trusted"}, {Name: "SHA-256"}}}
	declined := 0
	for _, s := range waiting {
		if !req.Yes && req.CanConfirm() && !req.Confirm(card(s)+"\n\nTrust it for "+s.Plugin+"'s calls to "+s.Server+"?") {
			declined++
			table.Add(view.Plain(s.Plugin), view.Plain(s.Server), view.Plain("no"), view.Plain(short(s.Pending.Fingerprint())))
			continue
		}
		rec, verr := tlstrust.Trust(s.Plugin, s.Server, s.Pending.Fingerprint())
		if verr != nil {
			return nil, verr
		}
		table.Add(view.Plain(rec.Plugin), view.Plain(rec.Server), view.Plain("yes"), view.Plain(short(rec.Trusted.Fingerprint())))
	}
	if declined == len(waiting) {
		// The code the destructive prompt ends with, so a "no" exits 3 and stops
		// a `&&` chain as that one does (see builtin/grant's notConfirmed).
		return nil, &view.Error{Code: "core.confirm.required", Message: "not confirmed — nothing was trusted",
			Hint: "the certificate stays kept, and the server refused, until it is trusted or forgotten"}
	}
	return table, nil
}

func runTrusted(_ context.Context, req plugin.Request) (view.View, error) {
	servers, verr := chosen(req, func(tlstrust.Server) bool { return true })
	if verr != nil {
		return nil, verr
	}
	table := view.Table{
		// Plugin and Server are spelled as cert.trust's and cert.forget's inputs
		// are, so a row action acts on the record under the cursor, and a certificate
		// has a row to itself: with the one that waits said only to be another one,
		// nobody could look at it here before trusting it. The digest is a name, which
		// is the kind a row action reads whole where the list shows the start of it.
		Columns: []view.Column{{Name: "Plugin"}, {Name: "Server"}, {Name: "State", Kind: view.KindStatus},
			{Name: "Since", Kind: view.KindTimestamp}, {Name: "How", Priority: 2}, {Name: digestColumn, Kind: view.KindName, Role: view.RoleID, Priority: 1},
			{Name: "Certificate", Priority: 3}, {Name: "Ends", Kind: view.KindTimestamp, Priority: 2}},
		Empty: "no server's certificate is trusted or waiting",
	}
	at := time.Now()
	for _, s := range servers {
		if s.Trusted != nil {
			state := "OK trusted"
			if s.Pending != nil {
				state = "WARN changed"
			}
			table.Add(rowOf(s.Plugin, s.Server, state, *s.Trusted, at)...)
		}
		if s.Pending != nil {
			table.Add(rowOf(s.Plugin, s.Server, "WARN waiting", *s.Pending, at)...)
		}
	}
	for _, s := range servers {
		if s.Trusted != nil && s.Pending != nil {
			table.Warnings = append(table.Warnings, view.Error{Code: "core.trust.changed", Advisory: true,
				Message: s.Server + " presented " + s.Plugin + " a certificate other than the one trusted, on " +
					s.Pending.At.Local().Format("2006-01-02") + ", and its calls are refused",
				Hint: "`" + req.Surface().Call("cert.trust", plugin.Arg{Name: "server", Value: s.Server, Positional: true}) +
					"` shows it beside the one it replaces"})
		}
	}
	return table, nil
}

// rowOf is one record's row, as of at.
func rowOf(ns, server, state string, seen tlstrust.Seen, at time.Time) []view.Cell {
	how := "seen, not trusted"
	switch seen.How {
	case tlstrust.ByForward:
		how = "as it arrived through a forward"
	case tlstrust.ByOperator:
		how = "on your word"
	}
	if seen.Profile != "" {
		how += ", profile " + seen.Profile
	}
	subject, ends := "", view.Plain("")
	if leaf := seen.Leaf(); leaf != nil {
		subject = certname.Subject(leaf)
		text := leaf.NotAfter.Local().Format("2006-01-02")
		if leaf.NotAfter.Before(at) {
			text += " (ended)"
		}
		ends = view.Date(text, leaf.NotAfter.Local())
	}
	return []view.Cell{view.Plain(ns), view.Plain(server), view.Plain(state),
		view.Ago(seen.At), view.Plain(how),
		view.Cell{Text: short(seen.Fingerprint()), Value: seen.Fingerprint()}, view.Plain(subject), ends}
}

func runForget(_ context.Context, req plugin.Request) (view.View, error) {
	server, ns := strings.TrimSpace(req.String("server")), strings.TrimSpace(req.String("plugin"))
	whose := "every plugin"
	if ns != "" {
		whose = ns
	}
	if req.DryRun {
		return view.Text{Body: "would forget what " + whose + " trusted or kept for " + server +
			": its next call there meets the certificate as a first one"}, nil
	}
	gone, verr := tlstrust.Forget(ns, server)
	if verr != nil {
		return nil, verr
	}
	if gone == 0 {
		return nil, view.Errorf("core.trust.none", "nothing is trusted or kept for %s", server).
			WithHint(req.Surface().CapabilityName("cert.trusted") + " lists what is").WithInput("server")
	}
	return view.KeyValue{Pairs: []view.Pair{
		{Key: "forgot", Value: server + " for " + whose},
		{Key: "effect", Value: "its next call there meets the certificate as a first one: through a kube: " +
			"forward trusted as it arrives, anywhere else kept for you to look at"},
	}}, nil
}

// card is what a person reads before trusting what s presented: the
// certificate as `cert.inspect` would describe it, its SHA-256 whole, and the
// one it replaces.
func card(s tlstrust.Server) string {
	p := *s.Pending
	lines := []string{fmt.Sprintf("%s presented to %s%s, on %s:", s.Server, s.Plugin, through(p.Profile),
		format.When(p.At))}
	lines = append(lines, described(p)...)
	if s.Trusted != nil {
		lines = append(lines, "", fmt.Sprintf("in place of the one trusted %s %s:", s.Trusted.At.Local().Format("2006-01-02"),
			howWord(s.Trusted.How)))
		lines = append(lines, described(*s.Trusted)...)
	}
	return strings.Join(lines, "\n")
}

func through(profile string) string {
	if profile == "" {
		return ""
	}
	return " through profile " + profile
}

func howWord(h tlstrust.How) string {
	if h == tlstrust.ByForward {
		return "as it arrived through a forward"
	}
	return "on your word"
}

// described is a chain's leaf as a card lists it.
func described(seen tlstrust.Seen) []string {
	leaf := seen.Leaf()
	if leaf == nil {
		return []string{"  sha256   " + seen.Fingerprint()}
	}
	issuer := certname.Issuer(leaf)
	if issuer == certname.Subject(leaf) {
		issuer += " (self-signed)"
	}
	valid := leaf.NotBefore.Local().Format("2006-01-02") + " to " + leaf.NotAfter.Local().Format("2006-01-02")
	if leaf.NotAfter.Before(time.Now()) {
		valid += " — ended"
	}
	out := []string{"  subject  " + certname.Subject(leaf), "  issuer   " + issuer, "  valid    " + valid}
	if names := namesOf(leaf); names != "" {
		out = append(out, "  names    "+names)
	}
	if len(seen.Chain) > 1 {
		out = append(out, "  renewal  one the same CA signs passes too, as its key signed this one")
	}
	return append(out, "  sha256   "+seen.Fingerprint())
}

func namesOf(c *x509.Certificate) string {
	names := slices.Clone(c.DNSNames)
	for _, ip := range c.IPAddresses {
		names = append(names, ip.String())
	}
	return strings.Join(names, ", ")
}

// short is a fingerprint as a table lists it: enough to tell two apart at a
// glance, the whole of it being on the card.
func short(fingerprint string) string {
	if len(fingerprint) <= 16 {
		return fingerprint
	}
	return fingerprint[:16] + "…"
}

// suggestWaiting completes the servers whose certificates wait.
func suggestWaiting(_ context.Context, req plugin.Request) []string {
	return serversWhere(req, waitingOnly)
}

// suggestRemembered completes every server something is remembered for.
func suggestRemembered(_ context.Context, req plugin.Request) []string {
	return serversWhere(req, func(tlstrust.Server) bool { return true })
}

func serversWhere(req plugin.Request, keep func(tlstrust.Server) bool) []string {
	servers, verr := tlstrust.List()
	if verr != nil {
		return nil
	}
	ns := strings.TrimSpace(req.String("plugin"))
	var out []string
	for _, s := range servers {
		if keep(s) && (ns == "" || s.Plugin == ns) && !slices.Contains(out, s.Server) {
			out = append(out, s.Server)
		}
	}
	return out
}

// suggestPlugins completes the plugins something is remembered for, for the
// server already typed when there is one.
func suggestPlugins(_ context.Context, req plugin.Request) []string {
	servers, verr := tlstrust.List()
	if verr != nil {
		return nil
	}
	server := strings.TrimSpace(req.String("server"))
	var out []string
	for _, s := range servers {
		if (server == "" || s.Server == server) && !slices.Contains(out, s.Plugin) {
			out = append(out, s.Plugin)
		}
	}
	return out
}
