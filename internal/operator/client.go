package operator

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/this-is-tobi/rta/internal/atomicfile"
	"github.com/this-is-tobi/rta/internal/config"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/proxyenv"
	"github.com/this-is-tobi/rta/internal/redirect"
	"github.com/this-is-tobi/rta/internal/yamlguard"
	"github.com/this-is-tobi/rta/pkg/view"
)

// The client half: how `--server <name>` becomes a signed call. A server is
// named in remotes.yaml — a file the operator writes by hand, like the
// server's own roster — and every call is two round trips: fetch a
// challenge, send the envelope. Deliberately plain request/response over
// stdlib HTTP: no streams, no second protocol, nothing an enterprise proxy
// in the CONNECT path can break, and the default transport already honours
// HTTPS_PROXY et al.

// RemotesPath is where the server list lives: beside config.yaml, because it
// is configuration a person writes, not state rta manages. "" where there is no
// config directory (config.Beside), and then there is no list.
func RemotesPath() string { return config.Beside("remotes.yaml") }

// remotesFile is the on-disk shape:
//
//	servers:
//	  prod:
//	    url: https://rta.example.com
type remotesFile struct {
	Servers map[string]struct {
		URL string `yaml:"url"`
	} `yaml:"servers"`
}

// ServerURL resolves a server name to its canonical base URL. Every refusal
// names what would fix it, because this is the first thing a new setup gets
// wrong.
//
// The file gets the roster's permission discipline, because it is the same
// kind of trust anchor pointed the other way: the roster decides who may
// speak to a server, this file decides where an operator's signatures are
// aimed. Someone who can rewrite it repoints "prod" at a server they run —
// the signature binding then refuses the relay, but the misdirection alone
// is worth refusing at the source.
func ServerURL(name string) (string, *view.Error) {
	rf, verr := remotes()
	if verr != nil {
		return "", verr
	}
	s, ok := rf.Servers[name]
	if !ok || s.URL == "" {
		hint := "add it to " + RemotesPath()
		if known := rf.names(); len(known) > 0 {
			hint = "configured servers: " + strings.Join(known, ", ")
		}
		return "", view.Errorf("core.operator.server", "%s names no server in %s", name, RemotesPath()).
			WithHint(hint).WithInput("server")
	}
	return CanonicalServerURL(name, s.URL)
}

// ServerNames is the servers of remotes.yaml, for completing one: none where the file cannot
// be read, which the command itself says.
func ServerNames() []string {
	rf, _ := remotes()
	return rf.names()
}

func remotes() (remotesFile, *view.Error) {
	var rf remotesFile
	if RemotesPath() == "" {
		return rf, view.Errorf("core.operator.remotes",
			"no server list: neither HOME nor XDG_CONFIG_HOME names a config directory, and one in the working directory is not read").
			WithHint("set RTA_CONFIG to your config file; remotes.yaml is read from beside it")
	}
	f, err := atomicfile.Open(RemotesPath())
	if err != nil {
		return rf, view.Errorf("core.operator.remotes",
			"no server list at %s", RemotesPath()).
			WithHint("create it with your servers:\n  servers:\n    prod:\n      url: https://rta.example.com")
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return rf, view.Errorf("core.operator.remotes", "reading %s: %v", RemotesPath(), err)
	}
	if _, err := paths.CheckTrustAnchor(RemotesPath(), info, "it decides where your signed operator calls go"); err != nil {
		return rf, view.Errorf("core.operator.remotes", "%v", err)
	}
	data, err := io.ReadAll(f)
	if err != nil {
		return rf, view.Errorf("core.operator.remotes", "reading %s: %v", RemotesPath(), err)
	}
	if err := yamlguard.Unmarshal(data, &rf); err != nil {
		return remotesFile{}, view.Errorf("core.operator.remotes", "parsing %s: %v", RemotesPath(), err)
	}
	return rf, nil
}

// names are the servers that have an address, in order.
func (rf remotesFile) names() []string {
	known := make([]string, 0, len(rf.Servers))
	for name, server := range rf.Servers {
		if server.URL != "" {
			known = append(known, name)
		}
	}
	sort.Strings(known)
	return known
}

// CanonicalServerURL validates a server URL and returns the one spelling of
// it both ends sign and verify: lowercased host, no trailing slash. The
// signature binds the operator's call to this exact string (see message()),
// so the client canonicalising remotes.yaml's value and the server
// canonicalising --operators-url must land on the same bytes — this
// function is that agreement, shared rather than approximated twice.
//
// Plaintext is refused for anywhere but loopback — the same rule, with the
// same loopback exception for local testing, that OIDC discovery applies to
// its issuer. The signature needs no private channel, but the *response*
// does: without TLS an on-path attacker cannot forge a grant, yet can hand
// the operator a grant listing that lies, and decisions get made on that
// screen.
func CanonicalServerURL(name, raw string) (string, *view.Error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil {
		return "", view.Errorf("core.operator.server", "server %s has an unparseable url: %v", name, err)
	}
	secure := u.Scheme == "https" || (u.Scheme == "http" && isLoopback(u.Hostname()))
	if !secure {
		return "", view.Errorf("core.operator.insecure",
			"server %s uses %q — what it answers could be rewritten in transit", name, raw).
			WithHint("put TLS in front (a reverse proxy or tunnel); plain http is only accepted for loopback")
	}
	u.Host = strings.ToLower(u.Host)
	u.Path = strings.TrimRight(u.Path, "/")
	u.Fragment = ""
	u.RawQuery = ""
	return u.String(), nil
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// Client calls one server as one unlocked operator.
type Client struct {
	// URL is the server's base, scheme included, no trailing slash.
	URL    string
	Signer Signer
	// HTTP overrides the default client (30s overall timeout); tests use it.
	HTTP *http.Client
	// Still is asked once the server's challenge is here and before anything is signed, and
	// what it returns ends the call there. For a caller that may sign for a while only: the
	// challenge is as long in coming as the server likes.
	Still func() *view.Error
}

// post is one JSON POST under ctx, through the client's own transport rules.
func (c Client) post(ctx context.Context, url string, body io.Reader) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	return c.http().Do(req)
}

func (c Client) http() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{
		Timeout: 30 * time.Second,
		// There are exactly two fixed endpoints and no legitimate redirect.
		// Following one would re-POST a signed envelope wherever a hostile
		// server points — the do-it-yourself version of the relay message()'s
		// binding refuses — or move the response the TLS rule protects onto
		// plaintext. Refused, not silently dropped, so a misconfigured proxy
		// reads as its own error instead of a signature mystery.
		CheckRedirect: func(req *http.Request, _ []*http.Request) error {
			return redirect.Refuse("the operator channel does not follow redirects (got one to %s://%s)",
				req.URL.Scheme, req.URL.Host)
		},
	}
}

// Call signs one verb and decodes the answer into out. payload may be nil.
// ctx is the calling command's: a signal mid-call cancels the round trip
// instead of leaving it to the client's own timeout.
func (c Client) Call(ctx context.Context, verb string, payload, out any) *view.Error {
	var raw []byte
	if payload != nil {
		var err error
		if raw, err = json.Marshal(payload); err != nil {
			return view.Errorf("core.operator.encode", "encoding the %s payload: %v", verb, err)
		}
	}
	res, err := c.post(ctx, c.URL+"/operator/v1/challenge", nil)
	if err != nil {
		return unreachable(c.URL, err)
	}
	var challenge struct {
		Nonce string `json:"nonce"`
	}
	decodeErr := json.NewDecoder(bounded(res.Body)).Decode(&challenge)
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK || decodeErr != nil || challenge.Nonce == "" {
		return view.Errorf("core.operator.protocol",
			"%s did not answer a challenge (HTTP %d) — is it an rta mcp server started with --operators?",
			c.URL, res.StatusCode)
	}
	// It goes into what is signed, in front of the verb and the payload, and the server
	// chose it, or whoever stands between: one that carried the separator and a verb of its
	// own would have the signature hold for a call nobody here made (message).
	if !wellFormed(challenge.Nonce) {
		return view.Errorf("core.operator.protocol",
			"%s answered a challenge that no rta server makes, so nothing was signed for it", c.URL).
			WithHint("check the url in " + RemotesPath() + ": an rta mcp server started with --operators has to answer there")
	}
	if c.Still != nil {
		if verr := c.Still(); verr != nil {
			return verr
		}
	}
	body, err := json.Marshal(c.Signer.Sign(c.URL, challenge.Nonce, verb, raw))
	if err != nil {
		return view.Errorf("core.operator.encode", "encoding the envelope: %v", err)
	}
	// Said here, where it can be: the server reads no further than this, and has
	// only its one refusal for a call it could not check.
	if len(body) > MaxEnvelope {
		return view.Errorf("core.operator.size", "this %s is %d KiB, and a server reads %d KiB of a call at most",
			verb, len(body)>>10, MaxEnvelope>>10).WithHint("shorten what it carries: the note, or the record it names")
	}
	// Whether a connection to the server was had for it, which nothing that is sent goes
	// ahead of: after that nobody here can say that the call was not carried out.
	var sent atomic.Bool
	res, err = c.post(httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		GotConn: func(httptrace.GotConnInfo) { sent.Store(true) },
	}), c.URL+"/operator/v1/call", bytes.NewReader(body))
	if err != nil {
		// With an answer beside the error it is a redirect, which was refused here.
		if sent.Load() && res == nil && changes(verb, payload) {
			return unanswered(c.URL, verb, redirect.Cause(c.URL, err).Error())
		}
		return unreachable(c.URL, err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		// The server's own refusal travels as a view.Error and is shown as
		// one; anything else gets the honest generic.
		var remote struct {
			Error *view.Error `json:"error"`
		}
		if err := json.NewDecoder(bounded(res.Body)).Decode(&remote); err == nil && remote.Error != nil {
			if remote.Error.Code == "core.operator.refused" {
				// The generic refusal is deliberate server-side reticence; the
				// hint belongs client-side, where the likely causes live.
				return remote.Error.WithHint("this key may not be enrolled on that server — " +
					"`rta operator status` prints the line its roster needs; the full reason is in the server's log")
			}
			return remote.Error
		}
		// Not the server's word, which is an error of rta's: a proxy in front of it, which
		// says that it had no answer in time or none that it could read.
		if res.StatusCode >= http.StatusInternalServerError && changes(verb, payload) {
			return unanswered(c.URL, verb, "HTTP "+strconv.Itoa(res.StatusCode))
		}
		return view.Errorf("core.operator.protocol", "%s refused %s with HTTP %d", c.URL, verb, res.StatusCode)
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(bounded(res.Body)).Decode(out); err != nil {
		if changes(verb, payload) {
			return unanswered(c.URL, verb, "its answer could not be read: "+err.Error())
		}
		return view.Errorf("core.operator.protocol", "decoding %s's %s answer: %v", c.URL, verb, err)
	}
	return nil
}

// bounded caps what a server's answer may cost this process: a roster read
// is a table, not a stream, and a hostile server must not be a memory bill.
func bounded(r io.Reader) io.Reader { return io.LimitReader(r, 8<<20) }

// lookAt is the verbs that change something on a server, and the command that lists what.
var lookAt = map[string]string{
	VerbGrantIssue:    "rta grant list",
	VerbGrantRevoke:   "rta grant list",
	VerbConsentAnswer: "rta agent pending",
	VerbLockAdd:       "rta lock list",
	VerbLockRm:        "rta lock list",
}

// changes is whether a call of verb leaves something changed on the server.
func changes(verb string, payload any) bool {
	if revoke, ok := payload.(RevokeSpec); ok && revoke.DryRun {
		return false
	}
	return lookAt[verb] != ""
}

// unanswered is a change that was sent and whose answer did not come, why being what is known
// of that. **It may stand.** "cannot reach" said that it does not, and its hint sent whoever
// had interrupted a grant to a file of urls while the grant was in force.
func unanswered(base, verb, why string) *view.Error {
	return view.Errorf("core.operator.unanswered", "%s was sent %s and did not answer, so it may have been carried out: %s", base, verb, why).
		WithHint("look before you send it again: `" + lookAt[verb] + " --server <name>` shows how it stands there")
}

func unreachable(base string, err error) *view.Error {
	return view.Errorf("core.operator.unreachable", "cannot reach %s: %v", base, redirect.Cause(base, err)).
		WithHint(proxyenv.Hint(err, "check the url in "+RemotesPath()+", and whatever tunnel or VPN the server sits behind"))
}

// CheckLabel validates a roster label client-side, before it is printed for
// pasting — the server-side roster loader applies the same grammar, and
// failing here beats failing there.
func CheckLabel(label string) *view.Error {
	if label == "" {
		return view.Errorf("core.operator.label", "a roster label cannot be empty")
	}
	return grant.CheckAgent(label)
}
