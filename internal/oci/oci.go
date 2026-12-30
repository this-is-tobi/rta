// Package oci reads from container registries, by hand and over plain HTTPS.
//
// **Why not oras-go.** It is the reference client and it would work; it also
// costs 509,312 bytes — measured against a baseline linking what this path
// already has, about 1.5% of rta — to perform four requests this file spells
// out in full. Binary size is a stated constraint here, and an install path
// is the code most worth being able to read end to end in one sitting: a
// registry client is where a credential would leak if one ever leaked, so
// "somebody else handles the handshake" is the wrong kind of comfort. The
// distribution spec's pull half is small enough to own.
//
// The four requests, verified against ghcr.io on 2026-09-04:
//
//	GET  /v2/<repo>/manifests/<ref>     → 401 with a Bearer challenge
//	GET  <realm>?service=&scope=        → { "token": … }
//	GET  /v2/<repo>/manifests/<ref>     → the manifest JSON
//	GET  /v2/<repo>/blobs/<digest>      → 307 to storage, then the bytes
//
// **Anonymous, and only anonymous.** rta sends no credential to any registry.
// A public artifact needs none — the token above is handed to anyone who asks
// — and a private one is refused by name rather than reached for. That is not
// a gap to fill in later without thinking: an index is somebody else's
// repository, so a manifest claiming oci://evil.example.com must never cause
// rta to authenticate to evil.example.com, and the rule when private
// registries arrive is that a credential is selected by a host the *operator*
// configured and never by a host a *manifest* names.
//
// **The redirect is why the credential question is not theoretical.** A blob
// GET answers 307 to a different host entirely — ghcr sends you to
// pkg-containers.githubusercontent.com with a presigned URL. A client that
// carried the Authorization header across would hand every blob server a
// registry token, so client strips it on any hop that leaves the registry
// host — see there for why net/http's own rule is not quite the one to rely
// on.
package oci

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/this-is-tobi/rta/internal/proxyenv"
	"github.com/this-is-tobi/rta/internal/redirect"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Ref is a reference split into the three things the API needs.
type Ref struct {
	Host string
	Repo string
	// Name is a tag or a `sha256:…` digest — whatever goes in the manifest URL.
	Name string
}

// The grammar of what may be spliced into a request path. Everything here
// reaches a URL rta builds from a string somebody else supplied, an index or an
// agent, so the grammar is the check: a repository is lowercase path segments, a
// digest is an algorithm and hex, and a tag is the registry spec's own character
// set. A value that does not match is refused rather than escaped, because
// "escaped correctly" is a claim about every downstream parser and this is a
// claim about the value.
//
// tagRe is compiled on first use; pinRef in internal/plugindist says why.
var (
	repoRe   = regexp.MustCompile(`^[a-z0-9]+(?:(?:[._]|__|-+)[a-z0-9]+)*(?:/[a-z0-9]+(?:(?:[._]|__|-+)[a-z0-9]+)*)*$`)
	tagRe    = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]{0,127}$`) })
	digestRe = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)
)

// IsRepo, IsTag and IsDigest are whether s is one, by the grammar above.
func IsRepo(s string) bool   { return repoRe.MatchString(s) }
func IsTag(s string) bool    { return tagRe().MatchString(s) }
func IsDigest(s string) bool { return digestRe.MatchString(s) }

// Client reads from a registry, and remembers the token it was last issued: a page of an
// image is three reads of one repository.
type Client struct {
	// Code is the code of its refusals, the caller's own.
	Code string
	// Scheme is https when it is empty, and is not a setting. It is a field so
	// the tests can run a fake registry over plain http instead of minting a
	// certificate chain for one: a plugin binary fetched in cleartext is not
	// fetched — it is accepted from whoever is nearest.
	Scheme string
	// Transport is net/http's own when nil. The registry, its realm and where a
	// blob is stored are reached through it alike.
	Transport http.RoundTripper
	// Input is the caller's input that names what is read, for a refusal that is
	// about it. "" where none does.
	Input string
	// Unanswered is the refusal of a request for asked that got no answer. The
	// client's own when nil, which knows of a proxy's address and nothing else.
	Unanswered func(asked string, err error) *view.Error

	mu   sync.Mutex
	held pass
}

// pass is a token, and the one repository of one registry it was issued for. The two are
// kept and read together: a client that knew only which repository was asked for last sent
// the token of one registry to another, where two reads crossed.
type pass struct{ token, of string }

func (c *Client) tokenFor(of string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.held.of != of {
		return ""
	}
	return c.held.token
}

func (c *Client) keep(p pass) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.held = p
}

func (c *Client) scheme() string { return cmp.Or(c.Scheme, "https") }

func (c *Client) unanswered(asked string, err error) *view.Error {
	if c.Unanswered != nil {
		return c.Unanswered(asked, err)
	}
	return view.Errorf(c.Code, "reaching %s: %v", asked, redirect.Cause(asked, err)).WithHint(proxyenv.Hint(err, ""))
}

// manifestCap bounds the JSON. A manifest is a few hundred bytes and this
// is four orders of magnitude of headroom; the point is that a hostile
// registry cannot answer a small request with an unbounded body.
const manifestCap = 4 << 20

// These are the media types a pull names. Each pair is OCI's and Docker's
// spelling of the same thing — registries serve whichever they stored, so a
// client that asks for one gets 404s from half the world.
//
// The index types are here even for a caller that refuses an index: a registry
// that is not offered them answers a multi-arch tag with a 404, and the operator
// reads "has no such artifact" about a tag that plainly exists. Asking for it
// and then saying what it is turns a wrong answer into the right sentence.
const manifestTypes = "application/vnd.oci.image.manifest.v1+json," +
	"application/vnd.docker.distribution.manifest.v2+json," +
	"application/vnd.oci.image.index.v1+json," +
	"application/vnd.docker.distribution.manifest.list.v2+json"

// Manifest is the document a reference names, and the digest of it, computed here.
//
// A reference by digest names one manifest, and what the registry says is under it is that
// manifest or it is not. Taken at its word, a registry could have `rta plugin manifest`
// write the checksum of other bytes into an index, for every later install.
func (c *Client) Manifest(ctx context.Context, ref Ref) (doc []byte, digest string, verr *view.Error) {
	return c.document(ctx, ref, "/manifests/"+ref.Name, manifestTypes, "manifest", ref.Name)
}

// Config is the document an image's manifest names by its digest: what it runs, as whom,
// and when it was built.
//
// The manifest is a stranger's, so a digest in it that is not one is refused here: nothing
// would hold the answer to it, and it is a part of the address.
func (c *Client) Config(ctx context.Context, ref Ref, digest string) ([]byte, *view.Error) {
	if !IsDigest(digest) {
		return nil, view.Errorf(c.Code, "%s/%s: the manifest names its configuration by a digest rta cannot read: %q", ref.Host, ref.Repo, digest)
	}
	doc, _, verr := c.document(ctx, ref, "/blobs/"+digest, "*/*", "configuration", digest)
	return doc, verr
}

func (c *Client) document(ctx context.Context, ref Ref, path, accept, what, named string) ([]byte, string, *view.Error) {
	resp, verr := c.Get(ctx, ref, path, accept)
	if verr != nil {
		return nil, "", verr
	}
	at := ref.Host + "/" + ref.Repo
	doc, err := io.ReadAll(io.LimitReader(resp.Body, manifestCap+1))
	_ = resp.Body.Close()
	if err != nil {
		return nil, "", view.Errorf(c.Code, "reading the %s of %s: %v", what, at, err)
	}
	if len(doc) > manifestCap {
		return nil, "", view.Errorf(c.Code, "%s: the %s is over the %d MB cap", at, what, manifestCap>>20)
	}
	got := fmt.Sprintf("sha256:%x", sha256.Sum256(doc))
	if IsDigest(named) && got != named {
		return nil, "", view.Errorf(c.Code, "%s@%s: the registry answered with another %s, %s", at, named, what, got).
			WithHint("nothing was taken from it; a proxy that rewrites manifests does this as well as a registry that is not to be trusted")
	}
	return doc, got, nil
}

// Get performs one registry GET below the repository of ref, answering a Bearer
// challenge once. The body is the caller's to close.
//
// Once, not in a loop: a registry that answers the tokened request with
// another challenge is a registry rta cannot satisfy anonymously, and
// retrying would turn that into a spin instead of a sentence.
func (c *Client) Get(ctx context.Context, ref Ref, path, accept string) (*http.Response, *view.Error) {
	target, of := c.scheme()+"://"+ref.Host+"/v2/"+ref.Repo+path, ref.Host+"/"+ref.Repo
	resp, verr := c.request(ctx, target, accept, c.tokenFor(of))
	if verr != nil {
		return nil, verr
	}
	if resp.StatusCode != http.StatusUnauthorized {
		return c.answer(resp, target, ref)
	}
	challenge := resp.Header.Get("Www-Authenticate")
	_ = resp.Body.Close()
	token, verr := c.issued(ctx, challenge, ref)
	if verr != nil {
		return nil, verr
	}
	c.keep(pass{token, of})
	if resp, verr = c.request(ctx, target, accept, token); verr != nil {
		return nil, verr
	}
	return c.answer(resp, target, ref)
}

func (c *Client) request(ctx context.Context, target, accept, token string) (*http.Response, *view.Error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, view.Errorf(c.Code, "%v", err)
	}
	req.Header.Set("Accept", accept)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := c.client(req.URL.Host).Do(req)
	if err != nil {
		return nil, c.unanswered(target, err)
	}
	return resp, nil
}

// client will not carry the registry's token anywhere but the registry.
//
// net/http drops Authorization on a redirect that leaves the domain, and that
// alone makes following ghcr's 307 to pkg-containers.githubusercontent.com
// safe. But its rule is *domain* comparison — isDomainOrSubdomain, which
// keeps the header for any sub-domain — so a registry redirecting a blob to
// blobs.itself.example is still handed the token, and the port is not part of
// the comparison at all.
//
// Today that token is one any anonymous caller can mint, so nothing leaks
// either way. Being explicit is for the day it is not: this is the exact line
// a private registry's credential would sit behind, and "net/http probably
// handles it" is the wrong thing to be finding out then. Host equality,
// port included. And never down to plain http, wherever it goes
// (internal/redirect): a blob is digest-checked, but a manifest or a token
// read in the clear is not.
func (c *Client) client(registry string) *http.Client {
	return &http.Client{
		Transport: c.Transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if err := redirect.Follow(req, via); err != nil {
				return err
			}
			if req.URL.Host != registry {
				req.Header.Del("Authorization")
			}
			return nil
		},
	}
}

// answer turns a response into bytes or into the right sentence.
//
// The 401/403 case is the one worth getting right. A registry answers an
// unauthorized read with 401 or 404 more or less as it pleases, depending on
// whether it will admit the repository exists — so the naive reading reports
// "no such plugin" when the truth is "you may not see this one", and sends
// somebody to debug an index that is correct. Each reading is the registry's own
// answer's: a blob is served from another host, whose 403 says nothing of what
// the registry admits to.
func (c *Client) answer(resp *http.Response, target string, ref Ref) (*http.Response, *view.Error) {
	if resp.StatusCode == http.StatusOK {
		resp.Body = redirect.Body(target, resp)
		return resp, nil
	}
	_ = resp.Body.Close()
	code := resp.StatusCode
	switch {
	case redirect.Elsewhere(target, resp.Request.URL.String()) != "":
		return nil, view.Errorf(c.Code, "fetching %s: %s", target, redirect.Status(target, resp))
	case code == http.StatusUnauthorized, code == http.StatusForbidden:
		return nil, view.Errorf(c.Code,
			"%s will not serve %s anonymously", ref.Host, ref.Repo).
			WithHint("rta sends no credential to a registry, so it reads public " +
				"artifacts only — a private one has to be mirrored somewhere this " +
				"machine may read, or published publicly; a registry may answer the " +
				"same for a name that nothing is published under").WithInput(c.Input)
	case code == http.StatusNotFound:
		what := ref.Repo
		if ref.Name != "" {
			what += " at " + ref.Name
		}
		return nil, view.Errorf(c.Code, "%s has no %s", ref.Host, what).
			WithHint("registries answer an unauthorized read with 404 as readily as " +
				"401, so this is either a wrong reference or one you may not see").WithInput(c.Input)
	case code == http.StatusTooManyRequests:
		hint := "a registry counts the reads of everyone who sends no credential by their address, and answers again later"
		if secs, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && secs > 0 && secs < 7*24*3600 {
			hint += ": it says in " + format.FormatDuration(time.Duration(secs)*time.Second)
		}
		return nil, view.Errorf(c.Code, "%s answers no more anonymous reads of %s for now", ref.Host, ref.Repo).WithHint(hint)
	default:
		return nil, view.Errorf(c.Code, "fetching %s: %s", target, redirect.Status(target, resp))
	}
}

// maxChallenge is how much is shown of a challenge that has no realm to go to, in cells: a
// realm, a service and a scope are some two hundred.
const maxChallenge = 300

// issued is the token that answers a `Bearer realm=…,service=…,scope=…` challenge.
//
// No credential is sent, so the realm is followed wherever it points: ghcr's
// is ghcr.io and Docker Hub's is auth.docker.io, a different host entirely,
// which is why this cannot be pinned to the registry's own name. That
// permissiveness is only safe while there is nothing to leak — the moment rta
// carries a registry credential, which host a challenge may send it to
// becomes the whole security question. See this package's comment.
func (c *Client) issued(ctx context.Context, challenge string, ref Ref) (string, *view.Error) {
	fields := challengeOf(challenge)
	realm := fields["realm"]
	if !strings.HasPrefix(realm, c.scheme()+"://") {
		was := "(none)"
		if challenge != "" {
			was = textclean.Quoted(challenge, maxChallenge)
		}
		return "", view.Errorf(c.Code,
			"%s asked rta to authenticate somewhere that is not an https realm", ref.Host).
			WithHint("the challenge was: " + was)
	}
	q := url.Values{}
	if s := fields["service"]; s != "" {
		q.Set("service", s)
	}
	// The registry's own scope when it named one, and the pull scope this
	// request needs when it did not.
	scope := fields["scope"]
	if scope == "" {
		scope = "repository:" + ref.Repo + ":pull"
	}
	q.Set("scope", scope)

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, realm+"?"+q.Encode(), nil)
	if err != nil {
		return "", view.Errorf(c.Code, "%v", err)
	}
	resp, err := (&http.Client{Transport: c.Transport, CheckRedirect: redirect.Follow}).Do(req)
	if err != nil {
		return "", c.unanswered(realm, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", view.Errorf(c.Code,
			"%s will not issue an anonymous pull token for %s: %s",
			ref.Host, ref.Repo, redirect.Status(realm, resp)).
			WithHint("rta sends no credential to a registry, so it reads public " +
				"artifacts only").WithInput(c.Input)
	}
	var body struct {
		Token       string `json:"token"`
		AccessToken string `json:"access_token"`
	}
	if err := json.NewDecoder(io.LimitReader(redirect.Body(realm, resp), manifestCap)).Decode(&body); err != nil {
		return "", view.Errorf(c.Code, "%s: %v", realm, err)
	}
	// Two spellings of the same field: the distribution spec says `token`,
	// OAuth2 says `access_token`, and registries in the wild send either.
	if body.Token != "" {
		return body.Token, nil
	}
	if body.AccessToken != "" {
		return body.AccessToken, nil
	}
	return "", view.Errorf(c.Code, "%s issued no token", realm)
}

// challengeOf reads the comma-separated key="value" pairs out of a
// WWW-Authenticate header. Only the Bearer scheme is understood; anything
// else leaves the map empty and the caller refuses on the missing realm.
func challengeOf(header string) map[string]string {
	out := map[string]string{}
	rest, ok := strings.CutPrefix(header, "Bearer ")
	if !ok {
		return out
	}
	for _, part := range splitChallenge(rest) {
		k, v, found := strings.Cut(strings.TrimSpace(part), "=")
		if !found {
			continue
		}
		out[strings.ToLower(k)] = strings.Trim(v, `"`)
	}
	return out
}

// splitChallenge splits on commas that are not inside a quoted value — a
// scope legitimately holds them ("repository:a:pull,push").
func splitChallenge(s string) []string {
	var out []string
	quoted, start := false, 0
	for i, r := range s {
		switch {
		case r == '"':
			quoted = !quoted
		case r == ',' && !quoted:
			out = append(out, s[start:i])
			start = i + 1
		}
	}
	return append(out, s[start:])
}
