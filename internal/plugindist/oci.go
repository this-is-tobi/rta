package plugindist

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strings"

	"github.com/this-is-tobi/rta/internal/oci"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Fetching a plugin artifact out of an OCI registry, by internal/oci, which says
// how a registry is asked and why nothing of the operator's is ever sent to one.

// registries is a client whose refusals are an install's. A function, so that no two
// installs share a token.
var registries = func() *oci.Client { return &oci.Client{Code: "plugin.install.oci"} }

// parseOCIRef reads oci://<host>/<repo>[:<tag>|@<digest>].
//
// The digest form is the one worth preferring in a manifest: it names the
// bytes rather than a label somebody can move. Both are accepted because a
// tag is what a publisher has at the moment they publish.
func parseOCIRef(raw string) (oci.Ref, *view.Error) {
	bad := func(why string) *view.Error {
		return view.Errorf("plugin.install.oci", "%s: %s", raw, why).
			WithHint("an OCI artifact is `oci://<registry>/<repository>:<tag>` or " +
				"`…@sha256:<hex>`, for example " +
				"oci://ghcr.io/example/rta-plugin-pg:1.2.0-linux-amd64")
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "oci" {
		return oci.Ref{}, bad("not an oci:// URL")
	}
	if u.Host == "" {
		return oci.Ref{}, bad("names no registry")
	}
	// url.Parse puts everything after the host in Path, digest included,
	// because ':' and '@' are legal there. Splitting by hand keeps the two
	// forms apart without a second parse.
	rest := strings.TrimPrefix(u.Path, "/")
	out := oci.Ref{Host: u.Host}
	switch {
	case strings.Contains(rest, "@"):
		out.Repo, out.Name, _ = strings.Cut(rest, "@")
		if !oci.IsDigest(out.Name) {
			return oci.Ref{}, bad("the digest after @ is not sha256:<64 hex>")
		}
	default:
		// A colon in the last segment is the tag; one anywhere else is not a
		// reference this understands.
		slash := strings.LastIndex(rest, "/")
		if colon := strings.LastIndex(rest, ":"); colon > slash {
			out.Repo, out.Name = rest[:colon], rest[colon+1:]
			if !oci.IsTag(out.Name) {
				return oci.Ref{}, bad("the tag after : is not a legal tag")
			}
		} else {
			return oci.Ref{}, bad("names no tag or digest")
		}
	}
	if !oci.IsRepo(out.Repo) {
		return oci.Ref{}, bad("the repository is not lowercase path segments")
	}
	// The host reaches a URL too, and url.Parse is permissive about what it
	// will accept there.
	if strings.ContainsAny(out.Host, "/?#\\") {
		return oci.Ref{}, bad("the registry is not a host")
	}
	return out, nil
}

// ociManifest is the one field of a manifest this needs, plus the ones that say
// the answer was something else.
type ociManifest struct {
	MediaType string `json:"mediaType"`
	Manifests []struct {
		Digest string `json:"digest"`
	} `json:"manifests"`
	Layers []struct {
		MediaType string `json:"mediaType"`
		Digest    string `json:"digest"`
		Size      int64  `json:"size"`
	} `json:"layers"`
}

// ociLayer is what a registry says about an artifact without serving it: the
// digest of its one layer, and the media type that says whether those bytes
// are an archive or a bare binary.
type ociLayer struct {
	Ref       oci.Ref
	Digest    string
	MediaType string
	Size      int64
}

// IsArchive reports whether the layer is a gzipped tar, which decides whether
// a manifest needs a `bin:` naming the member to extract. The ordinary shape
// is the .tar.gz a release would have carried, pushed as one layer, and the
// media type for that is the same string every registry uses.
func (l ociLayer) IsArchive() bool { return strings.Contains(l.MediaType, "tar+gzip") }

// ociResolve reads the manifest and returns its single layer, fetching none
// of the bytes. `rta plugin manifest` uses this to learn a published
// artifact's digest from the registry that will serve it, which is a better
// source than a checksums file sitting beside the build.
func ociResolve(ctx context.Context, raw string) (ociLayer, *view.Error) {
	return resolveWith(ctx, registries(), raw)
}

func resolveWith(ctx context.Context, client *oci.Client, raw string) (ociLayer, *view.Error) {
	ref, verr := parseOCIRef(raw)
	if verr != nil {
		return ociLayer{}, verr
	}
	doc, _, verr := client.Manifest(ctx, ref)
	if verr != nil {
		return ociLayer{}, verr
	}
	var m ociManifest
	if err := json.Unmarshal(doc, &m); err != nil {
		return ociLayer{}, view.Errorf("plugin.install.oci",
			"%s: the registry's manifest is not JSON rta understands: %v", raw, err)
	}
	// A multi-platform index, where a single artifact was expected. Refused
	// rather than descended into: a manifest's platforms: entry already
	// states the os and arch, so an index inside it is two answers to one
	// question, and picking one silently is how a linux/amd64 plugin lands on
	// an arm64 machine.
	if len(m.Manifests) > 0 {
		return ociLayer{}, view.Errorf("plugin.install.oci",
			"%s points at a multi-platform index, and a manifest's platforms: entry "+
				"already says which os and arch it is for", raw).
			WithHint("publish one artifact per platform and name each from its own " +
				"platforms: entry, or point this entry at a single manifest by digest")
	}
	if len(m.Layers) != 1 {
		return ociLayer{}, view.Errorf("plugin.install.oci",
			"%s holds %d layers and a plugin artifact is one", raw, len(m.Layers))
	}
	layer := m.Layers[0]
	if !oci.IsDigest(layer.Digest) {
		return ociLayer{}, view.Errorf("plugin.install.oci",
			"%s: the registry states a layer digest rta cannot read: %q", raw, layer.Digest)
	}
	if layer.Size > artifactCap {
		return ociLayer{}, view.Errorf("plugin.install.oci",
			"%s: the registry states a %d MB layer, over the %d MB artifact cap",
			raw, layer.Size>>20, artifactCap>>20)
	}
	return ociLayer{Ref: ref, Digest: layer.Digest, MediaType: layer.MediaType,
		Size: layer.Size}, nil
}

// ociBlob resolves a reference and returns the artifact's bytes, along with
// the digest the registry itself states for them.
//
// That digest is a second, independent claim about the same bytes: the index
// says one thing in its sha256 field, the registry says another in its
// manifest, and rta computes a third from what actually arrives. All three
// have to agree. An index and a registry disagreeing is the interesting case
// — it means one of them is describing an artifact the other is not serving.
func ociBlob(ctx context.Context, raw string) (io.ReadCloser, string, *view.Error) {
	client := registries()
	layer, verr := resolveWith(ctx, client, raw)
	if verr != nil {
		return nil, "", verr
	}
	blob, verr := client.Get(ctx, layer.Ref, "/blobs/"+layer.Digest, "*/*")
	if verr != nil {
		return nil, "", verr
	}
	return blob.Body, strings.TrimPrefix(layer.Digest, "sha256:"), nil
}

// ociMismatch is the refusal when the registry and the index describe
// different bytes. Both are claims by somebody else and rta believes neither;
// what makes this worth its own sentence is that the two disagreeing means
// one of them is describing an artifact the other is not serving, which is a
// different problem from a corrupted download.
func ociMismatch(rawURL, registry, got string) *view.Error {
	return view.Errorf("plugin.install.oci",
		"%s: the registry states sha256:%s and rta computed %s", rawURL, registry, got).
		WithHint(fmt.Sprintf("the bytes served under %s are not the bytes the registry's "+
			"own manifest describes", rawURL))
}
