// Package cert is the built-in x509/TLS inspection plugin: certificate
// details, chain walk, expiry checks and TLS handshake reports — all stdlib,
// zero configuration — and the person's half of trusting a server on first
// use (trust.go).
package cert

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/pem"
	"errors"
	"fmt"
	"io/fs"
	"math/big"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/this-is-tobi/rta/builtin/internal/certname"
	"github.com/this-is-tobi/rta/builtin/internal/noanswer"
	"github.com/this-is-tobi/rta/builtin/internal/pathin"
	"github.com/this-is-tobi/rta/builtin/internal/x509check"
	"github.com/this-is-tobi/rta/internal/atomicfile"
	"github.com/this-is-tobi/rta/internal/inorder"
	"github.com/this-is-tobi/rta/internal/pathguard"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// defaultTimeout bounds every dial cert makes. Ten seconds is
// generous for a TLS handshake and short enough that a host behind a
// firewall that drops packets rather than refusing them costs ten seconds
// instead of the OS connect timeout, which on Linux is a little over two
// minutes.
const defaultTimeout = 10 * time.Second

// handshakeRefresh is how often a dashboard tile of a capability that handshakes
// with a host somebody named is re-run: a floor an operator's file can lengthen
// and never shorten. Left to the pace a capability gets when it says nothing,
// five seconds, a tile was 720 handshakes an hour at that host, which its
// operator reads in their logs as a probe, for an answer that moves by the day.
// Somebody who just renewed a certificate presses `r`.
const handshakeRefresh = 5 * time.Minute

// expiryRefresh is the pace floor of a cert.expiry tile, twice that of one
// host's handshake report because this one is a handshake with every host
// listed, and the answer it gives — days left — moves once a day. Somebody who
// just renewed a certificate presses `r`.
const expiryRefresh = 10 * time.Minute

// expiryConcurrency bounds runExpiry's fan-out. The limit is not about
// sockets — forty of those is nothing — it is that an unbounded fan-out over
// a host list read from a file looks like a scan from the other end, and rta
// is not a scanner. Sixteen turns a forty-host run into three rounds rather
// than forty.
const expiryConcurrency = 16

// Plugin returns the cert plugin declaration.
func Plugin() plugin.Plugin {
	// Path rather than String, because the input may name a file and the type
	// is what says so. loadCerts stats the target and reads it as PEM when it
	// exists, which made this a file existence oracle over MCP: the type is
	// the hook the host confines path arguments by (internal/pathguard), so a
	// field that can be a path and does not say Path is a field nothing
	// guards. A host:port still works at a terminal, where no root resolves
	// it, and file completion is an improvement for the PEM case rather than
	// a cost.
	//
	// Over MCP the same resolution is what used to stand, alone, between an
	// agent and an ungated live-host dial through this field: a bare
	// "host:port" is not a filesystem path, so nothing here refused it, and
	// pathguard's own resolve() treats it exactly like a relative path — it
	// gets the server's working directory prepended before the bounds check
	// runs (internal/mcp/bridge.go's checkPaths substitutes that judged value
	// back into the request). "<cwd>/host:port" can never split back into a
	// dialable host:port — SplitHostPort takes everything before the last
	// colon as the host, slashes included, which no resolver accepts.
	// TestLiveHostTargetIsUndialableOnceRoutedThroughThePathGate
	// (cert_test.go) pins that. It was a side effect of a check built for
	// filesystem paths landing on a field that is sometimes something else,
	// and is no longer all there is: loadCerts refuses a target that is no
	// file outright over MCP, so the dial is out of reach by decision, and the
	// agent is told so instead of being handed a failed lookup of its own
	// working directory. If pathguard's handling of a non-path value ever
	// changes, that refusal still holds; a live host over MCP is cert.expiry's,
	// with the NeedsGrant + Scope it carries for the reason net.probe and
	// net.port do — see their declarations below and in builtin/net/net.go.
	targetField := plugin.Field{
		Name: "target", Type: plugin.Path, Positional: true, Required: true,
		Help: "a PEM or DER file, or a host[:port] or https:// URL to connect to (over MCP, a file only)",
	}
	timeoutField := plugin.Field{
		Name: "timeout", Type: plugin.Duration, Config: "timeout", Default: plugin.FormatDuration(defaultTimeout),
		Min: "1s", Max: "2m",
		Help: "connect timeout",
	}
	return plugin.Plugin{
		Name:    "cert",
		Summary: "X.509 and TLS inspection: certificates, chains, expiry, and the servers trusted on first use",
		Renamed: map[string]string{"warn-days": "warn-within"},
		Capabilities: append([]plugin.Capability{
			{
				ID:          "cert.inspect",
				Title:       "Certificate",
				Summary:     "Show certificate details for a host or PEM file",
				Keywords:    []string{"openssl"},
				Safety:      plugin.Read,
				Idempotent:  true,
				Description: overMCPReadsAFile,
				Inputs:      []plugin.Field{targetField, timeoutField},
				Refresh:     handshakeRefresh,
				Run:         runInspect,
			},
			{
				ID:          "cert.chain",
				Title:       "Certificate chain",
				Summary:     "Show the certificate chain presented by a host",
				Keywords:    []string{"openssl"},
				Safety:      plugin.Read,
				Idempotent:  true,
				Description: overMCPReadsAFile,
				Inputs:      []plugin.Field{targetField, timeoutField},
				Refresh:     handshakeRefresh,
				Run:         runChain,
			},
			{
				ID:         "cert.pem",
				Summary:    "Print the certificate chain as PEM",
				Safety:     plugin.Read,
				Idempotent: true,
				Description: "The certificates as PEM, for a ConfigMap, a Dockerfile COPY or " +
					"`update-ca-certificates`; `cert.chain` draws them to be read. `include` chooses " +
					"which: chain (the default) is everything the host presented, leaf the end-entity " +
					"certificate alone, and issuers the chain without the leaf, which is what a ca-bundle " +
					"behind a private CA has to hold. A file's leaf is found by who issued whom, whichever " +
					"order the file is in. A presented chain is what the host chose to send and " +
					"may be incomplete: this reports what arrived rather than filling the gap from a trust " +
					"store, so a bundle never silently differs from what the server serves. The PEM comes " +
					"back in the response. " + overMCPReadsAFile,
				Agent: "The certificates as PEM, for a ConfigMap, a Dockerfile COPY or `update-ca-certificates`; " +
					"`cert.chain` draws them to be read. `include` chooses which: chain (the default) is everything " +
					"the host presented, leaf the end-entity certificate alone, issuers the chain without the leaf. " +
					"A presented chain is what the host chose to send and may be incomplete: this reports what " +
					"arrived and never fills the gap from a trust store. " + overMCPReadsAFile,
				Inputs: []plugin.Field{
					targetField,
					{Name: "include", Type: plugin.String, Config: "include", Default: "chain",
						Options: []string{"chain", "issuers", "leaf"},
						Help:    "which certificates to print"},
					// Local, the same rule --out follows everywhere: a
					// destination is a destination. Nothing here is secret — a
					// certificate is what a host hands to anybody who connects —
					// but "which of this machine's files gets overwritten" is not
					// a question a remote caller gets to answer, whatever it is
					// being overwritten with.
					{Name: "out", Type: plugin.Path, Local: true,
						Help: "write the PEM to this file (0644) instead of printing it"},
					timeoutField,
				},
				Run: runPEM,
			},
			{
				ID:         "cert.expiry",
				Title:      "Certificate expiry",
				Summary:    "Check certificate expiry for one or more hosts",
				Safety:     plugin.Read,
				Idempotent: true,
				// `targets` is a StringSlice (see expiryChain's comment for why —
				// no Path type exists for a slice), which means it never passes
				// through the MCP path gate at all: unlike targetField above,
				// nothing rewrites or refuses it, so this dials whatever host an
				// MCP caller lists, straight through, banner-and-all in the
				// certificate fields that come back. Same shape as net.probe and
				// net.port, same fix: a grant, scoped to host — and Scope already
				// handles a []string field natively, checking every listed target
				// individually rather than one for all of them.
				NeedsGrant: true,
				Scope:      "targets",
				Description: "Connects to each host over TLS and reports when its certificate ends: the date, the " +
					"time left, and a status: ok, WARN once it ends within `warn-within`, EXPIRED once it has, INVALID " +
					"before it begins; a host still negotiating TLS 1.0 or 1.1 is flagged beside the date. One row per " +
					"host, and one that cannot be reached is its row's error and does not stop the rest. The chain the " +
					"host sends is graded: the certificate that ends first sets the date and status and is named when it " +
					"is not the leaf; a root sent along is the client's store to judge. It trusts nothing: `cert.inspect` " +
					"judges a chain. Rows are the most urgent first, not in the order the hosts were listed: a host " +
					"that could not be checked and a certificate that is not valid yet, then by the time left, soonest " +
					"first, which puts an expired one ahead of one with a year to run; each row names its host. Over " +
					"MCP a target is never a file, and each host listed needs a grant, since a certificate's own words " +
					"are tool output, as a banner is.",
				Agent: "Connects to each host in `targets` over TLS and reports when its certificate ends: time " +
					"left, date and a status (ok, WARN within `warn-within`, EXPIRED, INVALID before it begins), " +
					"with TLS 1.0 and 1.1 flagged. The chain the host sends is graded and the certificate that " +
					"ends first sets the row, named when it is not the leaf. An unreachable host is its row's " +
					"ERROR and stops nothing. Rows are most urgent first, each naming its host. A target is " +
					"never a file here, and each host needs a grant.",
				Inputs: []plugin.Field{
					{Name: "targets", Type: plugin.StringSlice, Positional: true, Required: true,
						Help: "hosts to check (host[:port], or an https:// URL)"},
					{Name: "warn-within", Type: plugin.Duration, Config: "warn-within",
						Default: plugin.FormatDuration(x509check.DefaultWarnWithin), Min: "1d", Max: "730d",
						Help: "flag a certificate that ends within this long, such as 30d"},
					timeoutField,
				},
				Refresh: expiryRefresh,
				Run:     runExpiry,
			},
			{
				ID:         "cert.tls",
				Title:      "TLS version",
				Summary:    "Report the negotiated TLS version and cipher for a host",
				Safety:     plugin.Read,
				Idempotent: true,
				// A handshake is a conversation with a host, so a file has none
				// to report and a host is not dialled over MCP: said where a
				// model reads it, because the target input otherwise reads as
				// the one the other three accept.
				Description: "Over MCP this always refuses: a file has no handshake to report, and a host is not " +
					"dialled by this tool. `net.probe` with `tls` reports a host's TLS version and cipher, with " +
					"a grant.",
				Inputs:  []plugin.Field{targetField, timeoutField},
				Refresh: handshakeRefresh,
				Run:     runTLS,
			},
		}, trustCapabilities()...),
	}
}

// dialTimeout reads the declared timeout as a duration. plugin.Resolve fills
// the default and the host refuses a value outside the declared bounds before
// any handler runs, so the only way this sees a zero is a Request assembled
// by hand — and a zero
// would become an already-expired deadline that fails every dial instantly,
// which is a worse answer than the one the declaration promises.
func dialTimeout(req plugin.Request) time.Duration {
	if d := req.Duration("timeout"); d > 0 {
		return d
	}
	return defaultTimeout
}

// loadCerts fetches the peer chain from a live host or parses a PEM file.
//
// The file branch is for the capabilities that declare a Path input and are
// therefore confined at the MCP boundary. Anything whose target is
// a host must call dialCerts instead — see expiryRow.
//
// req is the call asking, whose surface decides whether the file may be a
// stream and whose bounds where it may be opened from (pathin.Open) — the
// stat that picks the branch included, which by name answered whether a file
// a link out of the root led to existed.
//
// A target the bounds refuse is refused as they refuse it, and not dialled:
// taken for "not a file" like any other failed stat, rta's own state under a
// root was dialled as a host, and the answer was a DNS lookup of the path.
// The handshake is nil exactly when the certificates came from a file.
func loadCerts(ctx context.Context, req plugin.Request, target string, timeout time.Duration) ([]*x509.Certificate, *handshake, error) {
	_, err := pathin.Stat(req, target)
	var refused *view.Error
	switch {
	case err == nil:
		certs, err := readPEM(req, target)
		return certs, nil, err
	case errors.As(err, &refused):
		return nil, nil, refused
	}
	// Over MCP the target is a path, judged and made absolute by the path gate
	// before this ran (targetField), so a name that is not a file is not a host
	// either: it was dialled as "<root>/host:443" and the answer was a failed
	// DNS lookup of that path, in the middle of an agent's error. A live host
	// is cert.expiry's, which needs a grant.
	if req.Surface() == plugin.SurfaceMCP {
		// A file that is there and cannot be read is said to be, as it is at a
		// terminal: "no certificate file" of one the server may not open sent
		// the caller looking for a path that was right.
		if !errors.Is(err, fs.ErrNotExist) {
			return nil, nil, view.Errorf("cert.file.unreadable", "reading %s: %v", target, err)
		}
		return nil, nil, view.Errorf("cert.file.notfound", "no certificate file at %s", textclean.Address(target)).
			WithHint("over MCP this reads a PEM or DER file under the server's roots and dials no host; " +
				req.Surface().CapabilityName("cert.expiry") + " checks a live host, with a grant").WithInput("target")
	}
	if host, isURL, verr := urlTarget(target); isURL {
		if verr != nil {
			return nil, nil, verr
		}
		return dialCerts(ctx, req.Surface(), host, timeout)
	}
	// A target that can only be a path, and is not a file: said so, as what
	// the reader typed it as. The dial would refuse it as a path, which is
	// right for cert.expiry, that reads no file, and no help to somebody who
	// mistyped one: "is a file path, not a host" to a person who knows it is.
	if looksLikeFile(target) {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil, view.Errorf("cert.file.notfound", "no certificate file at %s", textclean.Address(target)).
				WithHint("name a PEM or DER file that exists, or a host[:port] to connect to").WithInput("target")
		}
		return nil, nil, view.Errorf("cert.file.unreadable", "reading %s: %v", target, err)
	}
	return dialCerts(ctx, req.Surface(), target, timeout)
}

// urlTarget reads a target written as a URL. An https:// URL is the host and
// port it names, 443 where it names none; a URL of any other scheme is not
// somewhere a certificate is read from, and is refused as what it is.
//
// **The address of a site is what people paste.** `rta cert inspect
// https://example.com` was refused as "no certificate file", its slashes read
// as a path, and `rta cert expiry` called it "too many colons in address":
// wrong reasons, for a target that names a host. isURL says whether the
// target is written as one at all, so that a caller keeps its other readings
// for what is not.
func urlTarget(target string) (host string, isURL bool, verr *view.Error) {
	scheme, _, found := strings.Cut(target, "://")
	if !found || scheme == "" || strings.ContainsAny(scheme, "/\\: ") {
		return "", false, nil
	}
	u, err := url.Parse(target)
	if err != nil || u.Hostname() == "" {
		return "", true, view.Errorf("cert.target.invalid", "invalid target %q: a URL with no host in it", textclean.Address(target)).
			WithHint("use host, host:port, or an https:// URL for its host").WithInput("target")
	}
	if !strings.EqualFold(u.Scheme, "https") {
		return "", true, view.Errorf("cert.target.invalid", "%q is a %s URL, and a certificate is read from a TLS host",
			textclean.Address(target), strings.ToLower(u.Scheme)).
			WithHint("use host, host:port, or an https:// URL for its host").WithInput("target")
	}
	port := u.Port()
	if port == "" {
		port = "443"
	}
	return net.JoinHostPort(u.Hostname(), port), true, nil
}

// looksLikeFile reports whether a target can only be a path: no host name
// holds a slash, and none ends in the extensions a certificate or a key is
// kept under, which are no top-level domain either. Nor is one a dash, which
// is how `openssl s_client … | rta cert inspect -` was written by somebody who
// meant the pipe. A guess, used for the one thing a wrong guess costs, the
// wording of a refusal that was a failed lookup anyway.
func looksLikeFile(target string) bool {
	if target == "-" || strings.ContainsAny(target, "/\\") {
		return true
	}
	switch strings.ToLower(filepath.Ext(target)) {
	case ".pem", ".crt", ".cer", ".der", ".key", ".p12", ".pfx":
		return true
	}
	return false
}

// overMCPReadsAFile is what the tools that take a host or a file say of the
// one an agent has: their summaries name a host, and an agent that sends one
// is refused, having chosen the tool by its first line.
const overMCPReadsAFile = "Over MCP it reads a PEM or DER file under the server's roots and dials no host; " +
	"`cert.expiry` checks a live host, with a grant."

// handshake is what a dial to a host answered, and the host it was made to.
//
// **The name a chain is verified for is the one the dial used.** It was read
// a second time off the target as typed, and net.SplitHostPort reads
// "https://example.com" as the host "https" and gives up on
// "https://example.com:8443", leaving the whole URL: a sound certificate,
// dialled at the right host, was INVALID as "valid for example.com, not
// https". Carried from the dial, the name cannot be spelled two ways again.
// The state's own ServerName will not do: it is the SNI sent, which is empty
// for an IP address, and an IP address is a name a certificate answers to.
type handshake struct {
	tls.ConnectionState
	host string
}

// dialCerts fetches the peer chain from a live host, and never touches the
// filesystem.
func dialCerts(ctx context.Context, sf plugin.Surface, target string, timeout time.Duration) ([]*x509.Certificate, *handshake, error) {
	// A colon is the sign of a port only in what is not an IPv6 address, which
	// holds colons with a port or without: `2001:db8::1` was "too many colons"
	// and `[2001:db8::1]` "missing port", where an IPv4 address or a name was
	// dialled at 443. netip and not net.ParseIP, so that a link-local address
	// with its zone is an address too.
	addr := target
	switch _, ipErr := netip.ParseAddr(target); {
	case ipErr == nil:
		addr = net.JoinHostPort(target, "443")
	case strings.HasPrefix(target, "[") && strings.HasSuffix(target, "]"):
		addr = target + ":443"
	case !strings.Contains(target, ":"):
		addr = target + ":443"
	}
	shown := textclean.Address(target)
	invalid := func(why string) *view.Error {
		// Over MCP this is cert.expiry's dial, which takes no file there
		// (expiryChain).
		hint := "use host, host:port, [ipv6]:port, an https:// URL or a PEM file path"
		if sf == plugin.SurfaceMCP {
			hint = "use host, host:port, [ipv6]:port or an https:// URL"
		}
		return view.Errorf("cert.target.invalid", "invalid target %q: %s", shown, why).WithHint(hint).WithInput("target")
	}
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		// Go's own words name the address again.
		return nil, nil, invalid(strings.ReplaceAll(err.Error(), target, shown))
	}
	if looksLikeFile(target) || looksLikeFile(host) {
		return nil, nil, view.Errorf("cert.target.notahost", "%q is a file path, not a host[:port]", shown).
			WithHint(sf.CapabilityName("cert.expiry") + " checks hosts; " + sf.CapabilityName("cert.inspect") +
				" reads a certificate file that exists").WithInput("target")
	}
	// Asked before the dial, whose own refusal says the port: in ana:password@host, a host
	// and a port to it, that is the password.
	if _, err := net.DefaultResolver.LookupPort(ctx, "tcp", port); err != nil {
		return nil, nil, invalid("what follows its colon is no port")
	}
	// We are inspecting, not trusting: report what the host presents even if
	// the chain is invalid, since verification status is part of the output,
	// and whatever protocol it speaks, down to TLS 1.0, since a host that
	// speaks only a retired one has a certificate to read all the same.
	dialer := &tls.Dialer{Config: x509check.InspectionTLS(host)}
	// The caller's context carries no deadline of its own — the CLI runs
	// handlers on a bare context and an MCP client sets none either — so
	// without this the dial waits out the OS connect timeout, minutes per
	// target, against a host that drops packets instead of refusing them.
	// Cancelling after a successful handshake does not affect the returned
	// connection, so the deferred cancel is safe to hold to the whole call.
	ctx, cancel := noanswer.WithTimeout(ctx, timeout)
	defer cancel()
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return nil, nil, view.Errorf("cert.dial.failed", "connecting to %s: %v", addr, noanswer.Cause(ctx, addr, err)).
			WithHint("check the host is reachable and speaks TLS on this port")
	}
	defer func() { _ = conn.Close() }()
	state := conn.(*tls.Conn).ConnectionState()
	if len(state.PeerCertificates) == 0 {
		return nil, nil, view.Errorf("cert.none", "no certificates presented by %s", addr)
	}
	return state.PeerCertificates, &handshake{ConnectionState: state, host: host}, nil
}

// maxPEMBytes is more than any certificate file anybody keeps: the system
// trust stores are a few hundred kilobytes, and a bundle of a thousand
// certificates is under two megabytes. A file past it is not a certificate
// file, and reading it whole was the server's memory spent on the caller's
// say-so (pathin).
const maxPEMBytes = 16 << 20

// readPEM reads a PEM file as one chain. req is the call asking, for
// pathin.Read's line on what a path may name and where it opens from.
func readPEM(req plugin.Request, path string) ([]*x509.Certificate, error) {
	data, err := pathin.Read(req, path, maxPEMBytes)
	var notAFile *pathin.NotAFileError
	var tooLarge *pathin.TooLargeError
	switch {
	case errors.As(err, &notAFile):
		return nil, view.Errorf("cert.file.notafile", "%v", err).
			WithHint("name a PEM file, or a host to fetch the chain from").WithInput("target")
	case errors.As(err, &tooLarge):
		return nil, view.Errorf("cert.file.toolarge", "%v, more than any certificate file holds", err).
			WithHint("name the PEM file itself — a certificate bundle is kilobytes").WithInput("target")
	case err != nil:
		return nil, view.Errorf("cert.file.unreadable", "reading %s: %v", path, err)
	}
	var certs []*x509.Certificate
	var failed error
	failedAt, blocks := 0, 0
	// unreadable counts the certificate blocks pem.Decode went past without
	// returning, each one a certificate this could not read.
	unreadable := func(types []string) {
		for _, typ := range types {
			if typ != "CERTIFICATE" {
				continue
			}
			blocks++
			if failed == nil {
				failed, failedAt = errNotPEM, blocks
			}
		}
	}
	rest := unmarked(data)
	for {
		before := rest
		var block *pem.Block
		block, rest = pem.Decode(rest)
		if block == nil {
			break
		}
		// pem.Decode skips a block it cannot read — a body that is not
		// base64, a block with no END line of its own — and returns the next
		// one, so a damaged certificate in the middle of a bundle was never
		// counted: the chain was drawn without it, and `cert pem --out` wrote
		// the shortened bundle. Every BEGIN line in what this call consumed
		// but the last, which is the block it returned, is one it skipped.
		if skipped := beginTypes(before[:len(before)-len(rest)]); len(skipped) > 0 {
			unreadable(skipped[:len(skipped)-1])
		}
		if block.Type != "CERTIFICATE" {
			continue
		}
		blocks++
		if failed != nil {
			continue // counted, so the refusal can say where in the file it is
		}
		c, err := x509.ParseCertificate(block.Bytes)
		if err != nil {
			failed, failedAt = err, blocks
			continue
		}
		certs = append(certs, c)
	}
	// **pem.Decode returns nil both when the input is exhausted and when a
	// BEGIN line has no matching END**, so a bundle cut off mid-block — an
	// interrupted download, a disk-full write, a half-finished paste — ended
	// that loop exactly like a file with no more certificates in it. The
	// certificates before the cut were returned with no error: `cert chain`
	// drew a short chain that looked complete, and `cert pem --out` wrote a
	// trust bundle missing its root into whatever consumed it next.
	//
	// So what the loop left is read line by line. A last BEGIN line with no
	// END after it is the cut, and the file is refused rather than silently
	// shortened. Any other block left there has its END line and is damaged
	// rather than cut — the last block of a file whose base64 was mangled
	// was refused as a file ending inside a PEM block, which it does not.
	//
	// The cut is refused ahead of a certificate that did not read, not after
	// it. A cut-off file with a bad block earlier in it was refused as
	// "certificate 2 of 2", a count that left out the block the file ends
	// inside, and nothing said the file was incomplete. Fetching it again is
	// the remedy for the cut, and a download damaged enough to lose its end
	// may have damaged the block that failed as well.
	if endsInsideBlock(rest) {
		return nil, view.Errorf("cert.file.truncated",
			"%s ends inside a PEM block, so it holds at least one certificate this could not read", path).
			WithHint("the file is truncated or corrupt — fetch it again, and check whatever wrote it finished").
			WithInput("target")
	}
	unreadable(beginTypes(rest))
	// Refused, not skipped: a file is read as one chain, and a chain with a
	// link left out is the silently shortened bundle the truncation check
	// above refuses for the same reason. Where the bad one sits is what
	// tells a leaf certificate from one entry in a bundle of a hundred.
	if failed != nil {
		where := "the certificate in " + path
		if blocks > 1 {
			where = fmt.Sprintf("certificate %d of %d in %s", failedAt, blocks, path)
		}
		verr := view.Errorf("cert.parse.failed", "parsing %s: %v", where, failed).WithInput("target")
		switch {
		case errors.Is(failed, errNotPEM):
			verr = verr.WithHint("a character in it was changed or lost — fetch the file again, or export the certificate again")
		case strings.Contains(failed.Error(), "negative serial number"):
			verr = verr.WithHint(negativeSerialHint(blocks))
		}
		return nil, verr
	}
	if len(certs) == 0 && blocks == 0 {
		// **A DER file is a certificate file too.** It is what a certificate
		// export names .cer, what an AIA caIssuers URL serves when the issuing
		// certificate is fetched to see why a chain does not build, and what
		// Java and most appliances write by default. It holds no PEM block, so
		// it was "no CERTIFICATE blocks found" — the same words as for a file
		// that is not a certificate at all. Concatenated DER is read as a chain.
		if der, err := x509.ParseCertificates(data); err == nil && len(der) > 0 {
			return der, nil
		}
	}
	if len(certs) == 0 {
		return nil, view.Errorf("cert.file.empty", "no CERTIFICATE blocks found in %s", path).
			WithHint("a PEM file with BEGIN CERTIFICATE blocks and a DER certificate are read; " +
				"a private key, a PKCS#12 bundle or a keystore is not a certificate file").WithInput("target")
	}
	return certs, nil
}

// errNotPEM is a certificate block pem.Decode could not read at all.
var errNotPEM = errors.New("not valid PEM — its body is not base64, or its END line is missing or does not match its BEGIN line")

// pemBegin opens a PEM block and pemEnd closes one, each at the start of a
// line — where pem.Decode looks for them.
const (
	pemBegin = "-----BEGIN "
	pemEnd   = "-----END "
)

// utf8BOM is the byte order mark an editor or a shell on Windows puts before the
// text it saves as UTF-8.
const utf8BOM = "\xef\xbb\xbf"

// unmarked is data without the byte order mark a BEGIN line stands behind, which
// keeps it from the start of the line where pem.Decode looks for it. The mark is
// inside the file as well as at its start once two files that each had one are
// joined, and there the certificate behind it was left out with nothing said.
func unmarked(data []byte) []byte {
	return bytes.ReplaceAll(bytes.TrimPrefix(data, []byte(utf8BOM)), []byte("\n"+utf8BOM+pemBegin), []byte("\n"+pemBegin))
}

// endsInsideBlock reports whether data's last PEM block has no END line after
// its BEGIN line: the file stops inside it.
func endsInsideBlock(data []byte) bool {
	open := false
	for line := range bytes.Lines(data) {
		switch {
		case bytes.HasPrefix(line, []byte(pemBegin)):
			open = true
		case bytes.HasPrefix(line, []byte(pemEnd)):
			open = false
		}
	}
	return open
}

// beginTypes lists the type of every PEM block that opens at the start of a
// line in data, in order: "CERTIFICATE" for "-----BEGIN CERTIFICATE-----",
// and the same for a BEGIN line whose trailing dashes were damaged, since
// that block was still meant as a certificate. data starts at a line start:
// the file's first byte, or the byte after the line pem.Decode last consumed.
func beginTypes(data []byte) []string {
	var types []string
	for line := range bytes.Lines(data) {
		if typ, ok := bytes.CutPrefix(line, []byte(pemBegin)); ok {
			types = append(types, strings.TrimRight(strings.TrimSpace(string(typ)), "-"))
		}
	}
	return types
}

// negativeSerialHint is what to do about a certificate Go refuses for its
// serial, which depends on whether it was alone in the file.
//
// In a bundle the likely culprit is one old root among many, and the way
// forward is to read the certificate that matters without it. Said of a file
// holding one certificate, that advice sent the reader to do what they had
// just done: they were already inspecting it on its own, and it is the one
// refused. What is left then is the runtime's own override, named for one
// command so it is not mistaken for a setting to leave exported.
func negativeSerialHint(blocks int) string {
	const why = "RFC 5280 requires a positive serial, and Go's parser refuses a certificate carrying a negative one"
	if blocks > 1 {
		return why + " — old roots in some system bundles still carry one; " +
			"inspect the certificate you care about on its own"
	}
	return why + " — `GODEBUG=x509negativeserial=1` in front of this one command reads it anyway"
}

// verdict judges the chain loadCerts read. An agent reads a file with no grant, so
// one is judged for it with nothing asked of the network (x509check.File). Whoever
// named a host has reached it already, and a person who names a file chose it: for
// them the system judges, with all it trusts.
func verdict(ctx context.Context, req plugin.Request, certs []*x509.Certificate, state *handshake) string {
	if state == nil && req.Surface() == plugin.SurfaceMCP {
		return chainVerdict(x509check.File(certs))
	}
	return chainVerdict(inTime(ctx, dialTimeout(req), func() string { return x509check.Chain(certs, hostOf(state)) }))
}

// inTime is what judge answers within limit and before the call ends. macOS's
// verifier may ask the network for what a chain lacks and takes no deadline, so a
// host that does not answer held the call for as long as the system waits; what is
// left behind here ends when the system gives up.
func inTime(ctx context.Context, limit time.Duration, judge func() string) string {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	told := make(chan string, 1)
	go func() { told <- judge() }()
	select {
	case reason := <-told:
		return reason
	case <-ctx.Done():
		return "UNKNOWN: this system's verifier gave no answer in " + plugin.FormatDuration(limit)
	}
}

// chainVerdict names the passing case. x509check.Chain answers with a reason
// or with nothing at all, which is the right shape for a grader deciding
// pass/fail; a key/value row is read by a person, and a blank value next to
// "chain" reads as a check that did not run rather than one that passed.
func chainVerdict(reason string) string {
	if reason == "" {
		return "valid"
	}
	return reason
}

// hostOf is the name a chain is verified for: the host loadCerts dialled, and
// none for a file. Told by the handshake and not by a second look at the path,
// which a file swapped or withheld since the first would have answered as a
// host.
func hostOf(state *handshake) string {
	if state == nil {
		return ""
	}
	return state.host
}

func runInspect(ctx context.Context, req plugin.Request) (view.View, error) {
	target := req.String("target")
	certs, state, err := loadCerts(ctx, req, target, dialTimeout(req))
	if err != nil {
		return nil, err
	}
	o := orderOf(certs, state != nil)
	leaf := o.leaf()
	sum := sha256.Sum256(leaf.Raw)
	pairs := []view.Pair{
		{Key: "subject", Value: certname.OrEmpty(certname.Subject(leaf))},
		{Key: "issuer", Value: certname.OrEmpty(certname.Issuer(leaf))},
		{Key: "serial", Value: serialHex(leaf.SerialNumber)},
		{Key: "not-before", Value: leaf.NotBefore.Format(time.RFC3339)},
		{Key: "not-after", Value: leaf.NotAfter.Format(time.RFC3339)},
		{Key: "expires-in", Value: humanUntil(leaf.NotAfter)},
		{Key: "sha256", Value: hex.EncodeToString(sum[:])},
		{Key: "sig-alg", Value: certname.Signature(leaf)},
		{Key: "public-key", Value: publicKeyOf(leaf)},
	}
	pairs = append(pairs, usagePairs(leaf)...)
	pairs = append(pairs, view.Pair{Key: "chain", Value: verdict(ctx, req, o.fromLeaf(), state)})
	// Beside the date it is about. expires-in counts down to an end that a
	// certificate not yet valid is a long way from, which read as a sound one.
	if now := time.Now(); now.Before(leaf.NotBefore) {
		pairs = slices.Insert(pairs, 4, view.Pair{Key: "validity",
			Value: "not yet valid — begins in " + format.LeftUntil(leaf.NotBefore, now)})
	}
	if state != nil {
		pairs = append(pairs, view.Pair{Key: "tls", Value: protocolOf(state.Version)})
	}
	return view.KeyValue{Pairs: append(pairs, namePairs(leaf)...), Warnings: o.untold()}, nil
}

// keyUsageNames and extKeyUsageNames spell the bits a certificate's key usage
// and extended key usage extensions set, in the order openssl lists them.
var keyUsageNames = []struct {
	bit  x509.KeyUsage
	name string
}{
	{x509.KeyUsageDigitalSignature, "digital signature"},
	{x509.KeyUsageContentCommitment, "non-repudiation"},
	{x509.KeyUsageKeyEncipherment, "key encipherment"},
	{x509.KeyUsageDataEncipherment, "data encipherment"},
	{x509.KeyUsageKeyAgreement, "key agreement"},
	{x509.KeyUsageCertSign, "certificate signing"},
	{x509.KeyUsageCRLSign, "CRL signing"},
	{x509.KeyUsageEncipherOnly, "encipher only"},
	{x509.KeyUsageDecipherOnly, "decipher only"},
}

var extKeyUsageNames = map[x509.ExtKeyUsage]string{
	x509.ExtKeyUsageAny:                            "any",
	x509.ExtKeyUsageServerAuth:                     "server auth",
	x509.ExtKeyUsageClientAuth:                     "client auth",
	x509.ExtKeyUsageCodeSigning:                    "code signing",
	x509.ExtKeyUsageEmailProtection:                "email protection",
	x509.ExtKeyUsageIPSECEndSystem:                 "IPsec end system",
	x509.ExtKeyUsageIPSECTunnel:                    "IPsec tunnel",
	x509.ExtKeyUsageIPSECUser:                      "IPsec user",
	x509.ExtKeyUsageTimeStamping:                   "time stamping",
	x509.ExtKeyUsageOCSPSigning:                    "OCSP signing",
	x509.ExtKeyUsageMicrosoftServerGatedCrypto:     "Microsoft server gated crypto",
	x509.ExtKeyUsageNetscapeServerGatedCrypto:      "Netscape server gated crypto",
	x509.ExtKeyUsageMicrosoftCommercialCodeSigning: "Microsoft commercial code signing",
	x509.ExtKeyUsageMicrosoftKernelCodeSigning:     "Microsoft kernel code signing",
}

// usagePairs says what a certificate is for: whether it may issue others, and
// the uses its key usage and extended key usage extensions allow.
//
// **The certificate's purpose was nowhere in the output.** A client that
// answers "unsupported certificate purpose" or "certificate unknown" is
// refusing a leaf that lacks server auth (or client auth, for a peer
// presenting it to an mTLS server), or a CA certificate with no
// certificate-signing bit, or a path length that forbids the intermediate
// under it. The key a certificate certifies and the names it answers to were
// listed; the one row that settles those was not, and `openssl x509 -text`
// was the way to find it. A certificate that sets none of them gets no row.
func usagePairs(c *x509.Certificate) []view.Pair {
	var pairs []view.Pair
	if c.BasicConstraintsValid && c.IsCA {
		ca := "yes"
		switch {
		case c.MaxPathLen > 0:
			ca += fmt.Sprintf(", path length %d", c.MaxPathLen)
		case c.MaxPathLen == 0 && c.MaxPathLenZero:
			ca += ", path length 0: no intermediate below it"
		}
		pairs = append(pairs, view.Pair{Key: "ca", Value: ca})
	}
	var uses []string
	for _, u := range keyUsageNames {
		if c.KeyUsage&u.bit != 0 {
			uses = append(uses, u.name)
		}
	}
	if len(uses) > 0 {
		pairs = append(pairs, view.Pair{Key: "key-usage", Value: strings.Join(uses, ", ")})
	}
	uses = uses[:0]
	for _, e := range c.ExtKeyUsage {
		if name, ok := extKeyUsageNames[e]; ok {
			uses = append(uses, name)
		}
	}
	for _, oid := range c.UnknownExtKeyUsage {
		uses = append(uses, oid.String())
	}
	if len(uses) > 0 {
		pairs = append(pairs, view.Pair{Key: "ext-key-usage", Value: strings.Join(uses, ", ")})
	}
	return pairs
}

// nameOf is what a certificate is called in a tree or a sentence: its common
// name, or without one the rest of its subject, or without a subject its first
// name in the SAN, or its serial.
//
// **The common name is optional.** The CA/Browser Forum has deprecated it for
// server certificates, many private CAs and every certificate with an empty
// subject have none, and an intermediate named by its organisation alone is
// ordinary. `cert chain` drew each of them as a branch with no name, "
// expires 2026-11-02 (29d)", and nothing said which link of the chain it was.
func nameOf(c *x509.Certificate) string {
	switch {
	case c.Subject.CommonName != "":
		return plugin.ListedName(c.Subject.CommonName)
	case certname.Subject(c) != "":
		return certname.Subject(c)
	case len(c.DNSNames) > 0:
		return plugin.ListedName(c.DNSNames[0])
	case len(c.IPAddresses) > 0:
		return c.IPAddresses[0].String()
	case len(c.EmailAddresses) > 0:
		return plugin.ListedName(c.EmailAddresses[0])
	}
	return "serial " + serialHex(c.SerialNumber)
}

// publicKeyOf is the key a certificate certifies, by type and size: "RSA
// 2048", "ECDSA P-256", "Ed25519". The signature algorithm beside it is the
// issuer's, so a 1024-bit RSA key under a SHA-256 signature read as sound; the
// size is what a policy that bars short keys, or a client that refuses one, is
// about, and it was not on the page.
func publicKeyOf(c *x509.Certificate) string {
	switch k := c.PublicKey.(type) {
	case *rsa.PublicKey:
		return fmt.Sprintf("RSA %d", k.N.BitLen())
	case *ecdsa.PublicKey:
		return "ECDSA " + k.Curve.Params().Name
	case ed25519.PublicKey:
		return "Ed25519"
	}
	if c.PublicKeyAlgorithm == x509.UnknownPublicKeyAlgorithm {
		return unparsedKeyOf(c)
	}
	return c.PublicKeyAlgorithm.String()
}

// serialHex is a certificate serial as every tool that names one spells it:
// hexadecimal, a whole number of bytes. A revocation list, a CT log, `openssl
// x509 -serial` and a browser's certificate viewer all write it that way, and
// a serial printed in decimal, 48 digits for a 160-bit one, matches none of
// them, so it could not be looked up or compared by eye.
func serialHex(n *big.Int) string {
	b := n.Bytes()
	if len(b) == 0 {
		return "00"
	}
	return hex.EncodeToString(b)
}

// namePairs is every name a certificate answers to, one row per kind that has
// any: the DNS names a browser matches a host against, the IP addresses a
// client dialling one matches, and the email addresses and URIs that identify
// a person or a workload.
//
// **Only the DNS names were listed.** A certificate for an address, which is
// what a service reached by IP, a node's kubelet or an etcd member carries,
// printed no names row at all, and read as one valid for nothing. An
// internal service that answers on 10.0.0.5 is checked against exactly that
// SAN, and the row that holds it is the first thing anybody opens this for
// when a client says the name does not match.
func namePairs(c *x509.Certificate) []view.Pair {
	var pairs []view.Pair
	add := func(key string, names []string) {
		if len(names) > 0 {
			pairs = append(pairs, view.Pair{Key: key, Value: listed(names)})
		}
	}
	add("dns-names", c.DNSNames)
	ips := make([]string, len(c.IPAddresses))
	for i, ip := range c.IPAddresses {
		ips[i] = ip.String()
	}
	add("ip-addresses", ips)
	add("emails", c.EmailAddresses)
	uris := make([]string, len(c.URIs))
	for i, u := range c.URIs {
		uris[i] = u.String()
	}
	add("uris", uris)
	return pairs
}

// listed is the names of a certificate on one line, each as a list of names writes it.
func listed(names []string) string {
	shown := make([]string, len(names))
	for i, name := range names {
		shown[i] = plugin.ListedName(name)
	}
	return strings.Join(shown, ", ")
}

func runChain(ctx context.Context, req plugin.Request) (view.View, error) {
	certs, state, err := loadCerts(ctx, req, req.String("target"), dialTimeout(req))
	if err != nil {
		return nil, err
	}
	// Leaf first, each certificate over the one that issued it. What issued none
	// of them stands beside the chain and says so: drawn inside it, a stray
	// certificate read as the issuer of the one before it.
	var draw func(l *link) view.Node
	draw = func(l *link) view.Node {
		n := view.Node{
			Label:  nameOf(l.cert),
			Detail: fmt.Sprintf("expires %s (%s)", l.cert.NotAfter.Format("2006-01-02"), humanUntil(l.cert.NotAfter)),
		}
		for _, issuer := range l.issuers {
			n.Children = append(n.Children, draw(issuer))
		}
		return n
	}
	o := orderOf(certs, state != nil)
	tree := view.Tree{Warnings: o.untold()}
	for i, l := range o.roots {
		n := draw(l)
		switch {
		case l.again:
			n.Detail += ", a second copy of one above"
		case i > 0 && o.told:
			n.Detail += ", unrelated: it issued none of the certificates above"
		}
		tree.Roots = append(tree.Roots, n)
	}
	return tree, nil
}

// runPEM hands back the certificates themselves, in the encoding every other
// tool on the machine accepts one in.
func runPEM(ctx context.Context, req plugin.Request) (view.View, error) {
	target, out := req.String("target"), strings.TrimSpace(req.String("out"))
	// Said before anything is dialled, as kv.get says it: a file of that name was made, and
	// the receipt went down the pipe the certificates were meant for.
	if out == "-" {
		return nil, view.Errorf("cert.out.dash", "%q is not written to standard output, and nothing was written", out).
			WithHint("leave " + req.Surface().InputName("out") + " out to print it").WithInput("out")
	}
	certs, state, err := loadCerts(ctx, req, target, dialTimeout(req))
	if err != nil {
		return nil, err
	}
	chosen, warnings, verr := include(req.Surface(), certs, state != nil, req.String("include"))
	if verr != nil {
		return nil, verr
	}
	body, verr := encodePEM(chosen)
	if verr != nil {
		return nil, verr
	}

	if out == "" {
		return view.Text{Body: body, Warnings: warnings}, nil
	}
	if req.DryRun {
		return view.Text{Warnings: warnings, Body: fmt.Sprintf("would write %s from %s to %s",
			format.Count(len(chosen), "certificate", "certificates"), textclean.Address(target), out)}, nil
	}
	path := pathguard.ExpandTilde(out)
	// A directory named as the file is said to be one: the write replaces by
	// renaming over the name, and the answer was "rename ./.outd-3503688715.tmp
	// outd: file exists", the temporary file's name in the middle of it.
	if info, err := os.Stat(path); err == nil && info.IsDir() {
		return nil, view.Errorf("cert.out.isdir", "%s is a directory", out).
			WithHint("name the file to write the PEM to, " + req.Surface().InputName("out") + " " + filepath.Join(out, "chain.pem")).
			WithInput("out")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, view.Errorf("cert.out.unwritable", "creating %s: %v", filepath.Dir(path), err).WithInput("out")
	}
	// 0644 and not 0600: this is a certificate, which is public by
	// construction, and the file's whole purpose is to be read by something
	// else — a container build, a system trust store, another user's tool.
	// Atomic, so a half-written bundle never exists for anything to pick up.
	if err := atomicfile.Write(path, []byte(body), 0o644); err != nil {
		return nil, view.Errorf("cert.out.unwritable", "writing %s: %v", path, err).WithInput("out")
	}
	return view.Text{Warnings: warnings, Body: fmt.Sprintf("wrote %s from %s to %s (%d bytes, mode 0644)",
		format.Count(len(chosen), "certificate", "certificates"), textclean.Address(target), out, len(body))}, nil
}

// include narrows a presented chain to what was asked for.
//
// "issuers" is the interesting one and the reason this is not a boolean: what
// a private CA needs installed is everything *except* the leaf, which is the
// bundle a trust store takes. A chain of one certificate has no issuers in it,
// and saying so beats handing back an empty file that fails later somewhere
// with no explanation.
//
// A certificate that issued nothing in the leaf's chain is not one of its
// issuers, wherever it stood, and is left out and named: in a trust store it
// would vouch for whatever its own key signs. The chain itself is what arrived,
// in the order it did.
func include(sf plugin.Surface, certs []*x509.Certificate, live bool, which string) ([]*x509.Certificate, []view.Error, *view.Error) {
	switch which {
	case "", "chain":
		return certs, nil, nil
	case "leaf":
		o := orderOf(certs, live)
		return []*x509.Certificate{o.leaf()}, o.untold(), nil
	case "issuers":
		o := orderOf(certs, live)
		if !o.told {
			return certs[1:], o.untold(), nil
		}
		issuers, others := o.issuers(), o.unrelated()
		hint := "many servers omit their intermediates; " + sf.InputName("include") + " set to chain prints what did arrive"
		switch {
		case len(issuers) == 0 && len(others) == 0:
			return nil, nil, view.Errorf("cert.chain.leafonly",
				"only the leaf certificate was presented, so there are no issuers to print").
				WithHint(hint).WithInput("include")
		case len(issuers) == 0:
			return nil, nil, view.Errorf("cert.chain.unrelated",
				"nothing here issued the leaf %s, so there are no issuers to print, and these are unrelated to it: %s",
				nameOf(o.leaf()), someNames(others)).WithHint(hint).WithInput("include")
		case len(others) == 0:
			return issuers, nil, nil
		}
		return issuers, []view.Error{{Code: "cert.chain.unrelated", Advisory: true,
			Message: "left out as unrelated, having issued nothing in the leaf's chain: " + someNames(others)}}, nil
	}
	return nil, nil, view.Errorf("cert.include.invalid", "unknown include %q", which).
		WithHint("one of: chain, issuers, leaf").WithInput("include")
}

func encodePEM(certs []*x509.Certificate) (string, *view.Error) {
	var b strings.Builder
	for _, c := range certs {
		if err := pem.Encode(&b, &pem.Block{Type: "CERTIFICATE", Bytes: c.Raw}); err != nil {
			return "", view.Errorf("cert.encode.failed", "encoding %s: %v", nameOf(c), err)
		}
	}
	return b.String(), nil
}

func runExpiry(ctx context.Context, req plugin.Request) (view.View, error) {
	// Each target once, as the grant reads the list: one record of it is one host an agent
	// may have dialled, and not one for each time the list repeats it.
	var targets []string
	listed := map[string]bool{}
	for _, target := range req.StringSlice("targets") {
		if !listed[target] {
			listed[target], targets = true, append(targets, target)
		}
	}
	within := req.Duration("warn-within")
	timeout := dialTimeout(req)

	// One filtered host used to stall every host listed after it: the walk
	// was sequential, so checking forty hosts when one of them drops packets
	// cost a full timeout before the thirty-ninth was even dialed. Results are
	// written into a slot rather than appended, so which host replied first
	// decides nothing about the order they are sorted from.
	results := make([]expiryResult, len(targets))
	// A worker pool rather than a goroutine per target queueing on a
	// semaphore. Same correction net.port needed, and for the same reason:
	// taking the semaphore *inside* the goroutine bounds the dials and leaves
	// the fan-out equal to the input length. It matters far less here — a
	// target is bytes the caller had to send, where net.port's "1-65535" is
	// seven bytes for 65,535 of them — but a bound that is not a bound is
	// worth having in one shape rather than two.
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range min(expiryConcurrency, len(targets)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				results[i] = expiryRow(ctx, req, targets[i], within, timeout)
			}
		}()
	}
feed:
	for i := range targets {
		select {
		case jobs <- i:
		case <-ctx.Done():
			break feed
		}
	}
	close(jobs)
	wg.Wait()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	soonestFirst(results)
	rows := make([][]string, len(results))
	for i, r := range results {
		rows[i] = r.cells
	}

	t := view.Table{Columns: []view.Column{
		{Name: "Target"},
		{Name: "In", Kind: view.KindDuration},
		{Name: "Expires", Kind: view.KindTimestamp},
		{Name: "Status", Kind: view.KindStatus},
	}}
	for _, r := range results {
		t.Add(r.valued()...)
	}
	t.Total = len(t.Rows)
	// **The exit status says whether every host could be checked**, not what
	// the certificates say: an expired one is a finding in its row, and a host
	// that could not be reached has no finding at all, which a cron job built on
	// the exit status would otherwise pass without a certificate read. The table
	// is drawn first, whole (plugin.AnsweredError), because the thirty-nine
	// hosts that did answer are why one row failing must not become one error.
	if failed := unreachableRows(rows); failed > 0 {
		return nil, &plugin.AnsweredError{View: t, Err: view.Errorf("cert.expiry.failed",
			"%d of %s could not be checked", failed, format.Count(len(rows), "host", "hosts")).
			WithHint("the rows marked ERROR above say which, and why")}
	}
	return t, nil
}

// valued is the row's cells with their values (view.Table.Values): the time
// left and the end of the certificate that decides the row, and the word its
// status grades by. A host that could not be checked has no end to value. The
// time left is counted in seconds and not as a Duration, which an end in 9999 is
// too far off for (format.LeftUntil).
func (r expiryResult) valued() []view.Cell {
	if r.notAfter.IsZero() {
		return []view.Cell{view.Plain(r.cells[0]), view.Plain(r.cells[1]), view.Plain(r.cells[2]), view.Plain(r.cells[3])}
	}
	return []view.Cell{view.Plain(r.cells[0]), view.Number(r.cells[1], float64(r.notAfter.Unix()-time.Now().Unix())),
		view.Time(r.cells[2], r.notAfter), view.Plain(r.cells[3])}
}

// expiryResult is one target's row and what orders it among the others.
type expiryResult struct {
	cells []string
	// notAfter is when the certificate that decides the row ends; zero for a
	// host that could not be checked.
	notAfter time.Time
	// failing is a row that is wrong before it is a date: a host that could not
	// be checked, or a certificate that is not valid yet.
	failing bool
}

// soonestFirst orders the rows by how urgent they are, because a tile shows the
// first few of them and a person reads down from the top: the rows that are
// wrong outright, then by the end of the certificate, earliest first, which puts
// an expired one ahead of one that is merely close. Not by the date alone: a
// host that could not be checked has none, and a certificate that is not valid
// yet ends in a year, and a sort by date put both at the bottom of a table that
// is cut. Stable, so hosts that tie keep the order they were listed in.
func soonestFirst(results []expiryResult) {
	inorder.By(results, func(a, b expiryResult) int {
		switch {
		case a.failing && !b.failing:
			return -1
		case b.failing && !a.failing:
			return 1
		case a.failing:
			return 0
		}
		return a.notAfter.Compare(b.notAfter)
	})
}

// unreachableRows counts the rows expiryRow could not grade.
func unreachableRows(rows [][]string) int {
	n := 0
	for _, r := range rows {
		if strings.HasPrefix(r[3], "ERROR") {
			n++
		}
	}
	return n
}

// expiryRow grades one target. An unreachable host is a row saying so rather
// than an error that throws away the thirty-nine hosts that did answer.
func expiryRow(ctx context.Context, req plugin.Request, target string, within, timeout time.Duration) expiryResult {
	chain, state, verr := expiryChain(ctx, req, target, timeout)
	if verr != nil {
		return expiryResult{cells: []string{textclean.Address(target), "", "", "ERROR: " + verr.Message}, failing: true}
	}
	decider, status := gradeChain(chain, time.Now(), within)
	// A retired protocol is the host's weakness, graded beside its
	// certificate's dates: the handshake takes one so the certificate can be
	// read at all (x509check.InspectionTLS), and the row says what it took
	// rather than reading ok about a host that speaks TLS 1.0.
	if state != nil && x509check.DeprecatedTLS(state.Version) {
		weak := tls.VersionName(state.Version) + " (deprecated)"
		if strings.HasPrefix(status, "ok") {
			status = "WARN " + weak
		} else {
			status += ", " + weak
		}
	}
	return expiryResult{
		cells: []string{
			textclean.Address(target),
			humanUntil(decider.NotAfter),
			decider.NotAfter.Format("2006-01-02"),
			status,
		},
		notAfter: decider.NotAfter,
		failing:  strings.HasPrefix(status, "INVALID"),
	}
}

// expiryChain is where a target's certificates come from. A host is dialled on
// every surface. A path is read only at a terminal, where the person typing it
// owns the machine and `rta cert expiry /etc/ssl/*.pem` is the first thing an
// operator asks of a certificate checker: which of my files end soon.
//
// **Never over MCP, where it was removed on purpose.** `targets` is a
// StringSlice, which the MCP path gate cannot hook because it only looks at
// Field.Path, so a file branch here answered "does this path exist, is it PEM,
// is it readable, is it a directory" for anywhere on the machine while its
// sibling cert.inspect was refused for the same string. A path over MCP is
// still dialled, and refused as the file path it is; cert.inspect and cert.chain
// are what read a certificate file there, under the server's roots.
func expiryChain(ctx context.Context, req plugin.Request, target string, timeout time.Duration) ([]*x509.Certificate, *handshake, *view.Error) {
	var chain []*x509.Certificate
	var state *handshake
	var err error
	if req.Surface() == plugin.SurfaceMCP {
		dial := target
		if host, isURL, verr := urlTarget(target); isURL {
			if verr != nil {
				return nil, nil, verr
			}
			dial = host
		}
		chain, state, err = dialCerts(ctx, req.Surface(), dial, timeout)
	} else {
		chain, state, err = loadCerts(ctx, req, target, timeout)
	}
	if err != nil {
		return nil, nil, view.AsError(err, "cert.load")
	}
	if len(chain) == 0 {
		return nil, nil, view.Errorf("cert.none", "no certificate in %s", textclean.Address(target))
	}
	// A row names the certificate that decides it when it is not the leaf, so the
	// leaf of a file written root first is found here as cert.inspect finds it.
	if state == nil {
		chain = orderOf(chain, false).fromLeaf()
	}
	return chain, state, nil
}

// gradeChain reads a presented chain the way a client does: the first
// certificate that fails decides, and when none has, the one that ends soonest
// does. It returns that certificate, because the row's date and time left are
// its, and a status that names it when it is not the leaf.
//
// **The leaf alone is not the answer.** An intermediate two days from its end
// under a leaf with eighty read ok, and the outage it caused arrived with no
// warning from the one command that exists to give it. Which certificates grade
// a host is x509check.Graded's to say, for http.watch as well.
func gradeChain(chain []*x509.Certificate, now time.Time, within time.Duration) (*x509.Certificate, string) {
	// Not valid yet comes first, and is not ok: such a certificate fails every
	// client's check as surely as an expired one, and read ok here for as long
	// as its end date was far off. INVALID is a word the table colours as the
	// failure it is.
	for _, c := range x509check.Graded(chain) {
		if now.Before(c.NotBefore) {
			return c, namedIn(chain, c, "INVALID — not valid until "+c.NotBefore.Format("2006-01-02"))
		}
	}
	decider := x509check.EndsFirst(chain)
	status := "ok"
	switch {
	case now.After(decider.NotAfter):
		status = "EXPIRED"
	case x509check.Expiring(decider.NotAfter, within):
		status = "WARN <" + plugin.FormatDuration(within)
	}
	return decider, namedIn(chain, decider, status)
}

// namedIn says which certificate a status is about when it is not the
// target's own, so a date that is not the leaf's is never left to be read as
// the leaf's. "ok" stays bare for the leaf and names the intermediate for the
// others, since the date beside it is theirs.
func namedIn(chain []*x509.Certificate, c *x509.Certificate, status string) string {
	if c == chain[0] {
		return status
	}
	return fmt.Sprintf("%s (intermediate %s)", status, nameOf(c))
}

func runTLS(ctx context.Context, req plugin.Request) (view.View, error) {
	target := req.String("target")
	_, state, err := loadCerts(ctx, req, target, dialTimeout(req))
	if err != nil {
		return nil, err
	}
	if state == nil {
		hint := "pass host[:port] instead"
		if sf := req.Surface(); sf == plugin.SurfaceMCP {
			// A host is never dialled over MCP, so the advice a person at a
			// terminal is given would send an agent to the next refusal.
			hint = sf.CapabilityName("net.probe") + " with `tls` reports a host's TLS version and cipher, with a grant"
		}
		return nil, view.Errorf("cert.tls.filetarget", "%q is a file; cert.tls needs a live host", textclean.Address(target)).
			WithHint(hint).WithInput("target")
	}
	return view.KeyValue{Pairs: []view.Pair{
		{Key: "version", Value: protocolOf(state.Version)},
		{Key: "cipher", Value: tls.CipherSuiteName(state.CipherSuite)},
		{Key: "alpn", Value: state.NegotiatedProtocol},
		{Key: "server-name", Value: state.ServerName},
	}}, nil
}

// protocolOf names the protocol a handshake negotiated, and says so when it
// is one RFC 8996 retired (x509check.DeprecatedTLS).
func protocolOf(version uint16) string {
	if x509check.DeprecatedTLS(version) {
		return tls.VersionName(version) + " — deprecated, upgrade to TLS 1.2+"
	}
	return tls.VersionName(version)
}

func humanUntil(t time.Time) string { return untilAt(t, time.Now()) }

// untilAt is how long t is from now, as every countdown says it (format.LeftUntil),
// and "expired 3h ago" past it.
//
// Counted down to the second, where it stopped at the hour. A certificate
// with 30 minutes left read "0h", the table's alarm for the one that is about
// to take a service down, and one that had expired this morning read "expired
// 0d ago".
func untilAt(t, now time.Time) string {
	if t.Before(now) {
		return "expired " + format.RelativeAt(t, now)
	}
	return format.LeftUntil(t, now)
}
