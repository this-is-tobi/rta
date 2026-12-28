package plugindist

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"
	"time"

	"github.com/this-is-tobi/rta/internal/proxyenv"
	"github.com/this-is-tobi/rta/internal/redirect"
	"github.com/this-is-tobi/rta/pkg/view"
)

// artifactCap bounds a download. The largest plugin this repo builds is
// ~40 MB; a quarter gigabyte is generous headroom for a statically linked
// binary with room to grow, and a bound at all is the point — an index is
// somebody else's file, and "fill the disk" must not be among the things a
// hostile one can claim rta into doing. A var only so tests can prove the
// bound without writing a quarter gigabyte.
var artifactCap = int64(256 << 20)

// archiveCap bounds what one archive inflates to on the way to the member wanted out of it.
// Whatever stands before that member is unpacked to be passed over, so the member's own cap
// says nothing about it: a few megabytes of zeros in front are hours of work in the archive's
// gift. Twice the largest member, for the licence, the completions and the pages that come
// with one.
var archiveCap = 2 * artifactCap

// fetchTimeout bounds the whole transfer. Long enough for a large artifact
// on a slow line; the context still wins when the caller's is sooner.
const fetchTimeout = 5 * time.Minute

// downloads is the client an artifact and an OCI token are fetched through: a
// release asset is served from another host by design, so any https host is
// followed, and nothing from https down to plain http (internal/redirect),
// which net/http's default client followed as readily.
var downloads = redirect.Client()

// answered is the status a request for asked ended with, after the host that
// gave it when a redirect was followed to another one: an asset and a blob are
// served from one by design, and the status read as the first host's.
func answered(asked string, resp *http.Response) string { return sentTo(asked, resp) + resp.Status }

// sentTo is the clause that names the host resp came from, "" when it is the one
// that was asked.
func sentTo(asked string, resp *http.Response) string {
	if at := redirect.Elsewhere(asked, resp.Request.URL.String()); at != "" {
		return "redirected to " + at + ": "
	}
	return ""
}

// arriving is an answer's body, which tells a read that failed as answered tells
// a status: the host that stopped sending is the one that was asked only when
// from is "".
type arriving struct {
	io.ReadCloser
	from string
}

func (a arriving) Read(p []byte) (int, error) {
	n, err := a.ReadCloser.Read(p)
	if err != nil && a.from != "" && !errors.Is(err, io.EOF) {
		err = fmt.Errorf("%s%w", a.from, err)
	}
	return n, err
}

// Fetch downloads an https URL into dst, hashing as it writes, and returns
// the hex sha256 of what landed. The hash is computed by rta from the bytes —
// never trusted from anywhere — and the caller compares it against the
// index's claim.
//
// Fetch, ExtractMember and DigestFile are exported for the pkg built-in,
// whose release-asset installer runs them as plugin install does: a binary
// somebody's tool installs into ~/.local/bin deserves the same
// evidence-before-placement path as a plugin rta will launch. Their errors
// are coded plugin.install.*, and a caller with its own vocabulary re-wraps
// the message rather than the code.
func Fetch(ctx context.Context, rawURL string, dst *os.File) (string, *view.Error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "", view.Errorf("plugin.install.fetch", "%q does not parse as a URL", rawURL)
	}
	var (
		body           io.ReadCloser
		registryDigest string
	)
	switch u.Scheme {
	case "https":
		ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
		if err != nil {
			return "", view.Errorf("plugin.install.fetch", "%v", err)
		}
		resp, err := downloads.Do(req)
		if err != nil {
			return "", view.Errorf("plugin.install.fetch", "fetching %s: %v", rawURL, redirect.Cause(rawURL, err)).
				WithHint(proxyenv.Hint(err, ""))
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return "", view.Errorf("plugin.install.fetch", "fetching %s: %s", rawURL, answered(rawURL, resp))
		}
		body = arriving{resp.Body, sentTo(rawURL, resp)}
	case "file":
		f, err := os.Open(u.Path)
		if err != nil {
			return "", view.Errorf("plugin.install.fetch", "%v", err)
		}
		body = f
	case "oci":
		ctx, cancel := context.WithTimeout(ctx, fetchTimeout)
		defer cancel()
		var verr *view.Error
		// The registry's own claim about these bytes, kept for the comparison
		// below. It is not the index's claim and not rta's measurement — a
		// third statement about the same artifact, from the party actually
		// serving it.
		body, registryDigest, verr = ociBlob(ctx, rawURL)
		if verr != nil {
			return "", verr
		}
	default:
		return "", view.Errorf("plugin.install.fetch",
			"%q: the schemes are https, file and oci", rawURL)
	}
	defer body.Close()

	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(dst, h), io.LimitReader(body, artifactCap+1))
	if err != nil {
		return "", view.Errorf("plugin.install.fetch", "reading %s: %v", rawURL, err)
	}
	if n > artifactCap {
		return "", view.Errorf("plugin.install.fetch",
			"%s is over the %d MB artifact cap", rawURL, artifactCap>>20)
	}
	if n == 0 {
		return "", view.Errorf("plugin.install.fetch", "%s is empty", rawURL)
	}
	sum := hex.EncodeToString(h.Sum(nil))
	// Checked here rather than left to the caller's comparison against the
	// index. The caller catches an index that lied; this catches a registry
	// serving something its own manifest does not describe, and the two are
	// different failures with different people able to fix them.
	if registryDigest != "" && registryDigest != sum {
		return "", ociMismatch(rawURL, registryDigest, sum)
	}
	return sum, nil
}

// ExtractMember streams exactly one named member out of a .tar.gz into dst.
//
// One member and nothing else is most of the security posture: no directory
// is ever created, no other file is ever written, no symlink or hardlink is
// ever followed, so the tar-slip and bomb families have nothing to grab. The
// member must be a regular file, and the size cap applies to the decompressed
// stream because gzip is the amplifier in every archive bomb.
func ExtractMember(archive io.Reader, member string, dst io.Writer) (int64, *view.Error) {
	gz, err := gzip.NewReader(archive)
	if err != nil {
		return 0, view.Errorf("plugin.install.archive", "not a gzip archive: %v", err)
	}
	defer func() { _ = gz.Close() }()
	inflated := &io.LimitedReader{R: gz, N: archiveCap}
	tr := tar.NewReader(inflated)
	want := path.Clean(member)
	past := func() *view.Error {
		return view.Errorf("plugin.install.archive",
			"the archive inflates past %d MB before %q is read from it", archiveCap>>20, member)
	}
	for {
		hdr, err := tr.Next()
		if err != nil && inflated.N <= 0 {
			return 0, past()
		}
		if errors.Is(err, io.EOF) {
			return 0, view.Errorf("plugin.install.archive",
				"the archive holds no %q — the index's bin: claim does not match its own artifact", member)
		}
		if err != nil {
			return 0, view.Errorf("plugin.install.archive", "reading the archive: %v", err)
		}
		if path.Clean(strings.TrimPrefix(hdr.Name, "./")) != want {
			continue
		}
		if hdr.Typeflag != tar.TypeReg {
			return 0, view.Errorf("plugin.install.archive",
				"%q is not a regular file in the archive", member)
		}
		n, err := io.Copy(dst, io.LimitReader(tr, artifactCap+1))
		if err != nil && inflated.N <= 0 {
			return 0, past()
		}
		if err != nil {
			return 0, view.Errorf("plugin.install.archive", "extracting %q: %v", member, err)
		}
		if n > artifactCap {
			return 0, view.Errorf("plugin.install.archive",
				"%q decompresses past the %d MB cap", member, artifactCap>>20)
		}
		if n == 0 {
			return 0, view.Errorf("plugin.install.archive", "%q is empty", member)
		}
		return n, nil
	}
}

// DigestFile is rta's own hash of a file on disk — the value everything pins
// to, in the same spelling pluginhost computes on every Open: 64 lowercase
// hex characters, no prefix.
func DigestFile(path string) (string, *view.Error) {
	f, err := os.Open(path)
	if err != nil {
		return "", view.Errorf("plugin.install.digest", "%v", err)
	}
	defer func() { _ = f.Close() }()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", view.Errorf("plugin.install.digest", "%v", err)
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}
