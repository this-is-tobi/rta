// Package image reads container images where they are published, without a container
// engine and without the image: a registry answers what an image is in three short
// documents, and this asks for those.
//
// What it answers is what somebody about to run or pin an image asks: which digest a tag
// means today, for which platforms, how large it is, who it runs as, and which tags there
// are. `docker` in rta-plugins is about the engine on a machine and the images it holds.
package image

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/this-is-tobi/rta/builtin/internal/noanswer"
	"github.com/this-is-tobi/rta/builtin/internal/unanswered"
	"github.com/this-is-tobi/rta/internal/oci"
	"github.com/this-is-tobi/rta/internal/publicnet"
	"github.com/this-is-tobi/rta/internal/redirect"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

const (
	codeRef      = "image.ref.invalid"
	codeRegistry = "image.registry"
	codeBlocked  = "image.registry.blocked"
	codeManifest = "image.manifest.invalid"
	codePlatform = "image.platform.missing"
)

// Plugin returns the image plugin declaration.
func Plugin() plugin.Plugin {
	return plugin.Plugin{
		Name:         "image",
		Summary:      "Container images in their registry: digest, platforms, size, user and tags, with no engine",
		Capabilities: []plugin.Capability{showCapability(), tagsCapability()},
	}
}

// Both reach a host that the caller names, with a path of the caller's in the request,
// which is what http.get is gated for: egress to a place of an agent's choosing, and an
// answer that a stranger wrote read into its context. So they need a grant, scoped to the
// reference, and one on `ghcr.io/org/` covers what is below it.

func showCapability() plugin.Capability {
	return plugin.Capability{
		ID:         "image.show",
		Summary:    "What an image is, from its registry: digest, platforms, size, user, command, source",
		Safety:     plugin.Read,
		Idempotent: true,
		NeedsGrant: true, Scope: "ref",
		NoPreview: true,
		Keywords:  []string{"docker", "container", "manifest", "inspect", "pin", "sha256", "oci", "helm"},
		Description: "Asks the registry what an image is and downloads none of its layers, so nothing has to be " +
			"pulled and no container engine has to run. The reference is written as for `docker pull`: `nginx` " +
			"is docker.io/library/nginx:latest, and a digest decides over a tag beside it. The digest shown is " +
			"the one the reference means now, and the one to pin: `nginx:1.29@sha256:…` in a Dockerfile or a " +
			"manifest keeps meaning this image when the tag is moved.\n\n" +
			"An image published for several platforms is described for one of them, linux/amd64 when it is there, " +
			"and `platform` names another. A Helm chart or another artifact that a registry keeps is described by " +
			"what it says of itself. Nothing checks a signature, and values of environment variables are not shown.\n\n" +
			"Only public images are read, since no credential is sent to a registry, and only over https.",
		Agent: "Nothing is pulled. `digest` is what the reference means now, to pin it by: name:tag@sha256:…. Also " +
			"when it was built, its ports, and the labels that say its version and commit. Public images over " +
			"https only; no signature is checked.",
		Examples: []plugin.Example{
			{Title: "the digest to pin a tag by", Inputs: map[string]any{"ref": "nginx:1.29"}},
			{Title: "the image an arm64 machine gets", Inputs: map[string]any{"ref": "ghcr.io/this-is-tobi/rta:latest", "platform": "linux/arm64"}},
		},
		Inputs: []plugin.Field{
			{Name: "ref", Type: plugin.String, Positional: true, Required: true,
				Help: "image reference, as docker pull takes it: nginx, ghcr.io/org/app:1.2, app@sha256:…"},
			{Name: "platform", Type: plugin.String, Positional: true,
				Help: "describe the image for this platform, as os/arch: linux/arm64 (default linux/amd64 where there is one)"},
			unanswered.LocalNetwork(),
			timeoutField(),
		},
		// A row is a platform of the image on screen, so the image is the page's.
		Actions: []plugin.Action{
			{Key: "enter", Label: "show", Target: "image.show", Source: plugin.ActionRow, Section: "platforms", Bare: true,
				Seed: map[string]string{"ref": plugin.FromPage}},
		},
		Run: func(ctx context.Context, req plugin.Request) (view.View, error) { return runShow(ctx, req, public) },
	}
}

func tagsCapability() plugin.Capability {
	return plugin.Capability{
		ID:         "image.tags",
		Title:      "Image tags",
		Summary:    "The tags of an image in its registry, newest version first",
		Safety:     plugin.Read,
		Idempotent: true,
		NeedsGrant: true, Scope: "ref",
		NoPreview: true,
		Keywords:  []string{"docker", "container", "latest", "release", "oci"},
		Description: "Lists the tags an image is published under, versions first and the newest of them at the top, " +
			"then every other tag by name. `match` keeps the tags that contain a text, such as 1.29 or alpine. The " +
			"registry does not say when a tag was last moved; `image.show` says what one means now.",
		Agent: "Tags that are no version come last. `image.show` gives a tag's digest and date.",
		Examples: []plugin.Example{
			{Title: "the newest alpine builds of nginx", Inputs: map[string]any{"ref": "nginx", "match": "alpine", "limit": 10}},
		},
		Inputs: []plugin.Field{
			{Name: "ref", Type: plugin.String, Positional: true, Required: true,
				Help: "the image, as docker pull takes it: nginx, ghcr.io/org/app; a tag on it is not looked at"},
			{Name: "match", Type: plugin.String, Help: "only tags that contain this: 1.29, alpine"},
			{Name: "limit", Type: plugin.Int, Config: "tags.limit", Default: 30, Min: 1, Max: 10000, Help: "how many tags to list"},
			unanswered.LocalNetwork(),
			timeoutField(),
		},
		Run: func(ctx context.Context, req plugin.Request) (view.View, error) { return runTags(ctx, req, public) },
	}
}

func timeoutField() plugin.Field {
	return plugin.Field{Name: "timeout", Type: plugin.Duration, Config: "timeout", Default: "30s", Min: "1s", Max: "10m",
		Help: "how long the registry has to answer"}
}

// source is how a registry is reached. The zero scheme is https and is not a setting;
// it and the guard are here for the tests, whose registry is on loopback.
type source struct {
	guard  *publicnet.Guard
	scheme string
}

var public = source{guard: &publicnet.Guard{}}

// client is the one a call reads with, and the context it reads in: a call has the time
// its timeout gives, and reaches a service of the person's own only when they ask.
//
// Every connection goes through the guard, the token's and a redirect's too. The name in
// a grant says which registry; the registry says where the rest is, and an address inside
// the network this runs in is no answer to that from a stranger.
//
// The connections are the call's, as the guard is, and end with it.
func (s source) client(ctx context.Context, req plugin.Request) (context.Context, context.CancelFunc, *oci.Client) {
	ctx, cancel := noanswer.WithTimeout(ctx, req.Duration("timeout"))
	// Never over MCP, whatever arrived: the input is Local and the bridge refuses it
	// there, so this is the second lock on the same door.
	if req.Bool(unanswered.LocalNetwork().Name) && req.Surface() != plugin.SurfaceMCP {
		ctx = publicnet.WithOwnNetwork(ctx)
	}
	sf, through := req.Surface(), s.guard.RoundTripper()
	end := func() {
		cancel()
		(&http.Client{Transport: through}).CloseIdleConnections()
	}
	return ctx, end, &oci.Client{
		Code: codeRegistry, Input: "ref", Scheme: s.scheme, Transport: through,
		Unanswered: func(asked string, err error) *view.Error {
			err = noanswer.Cause(ctx, "", err)
			said := redirect.Cause(asked, err)
			if hint, input, blocked := unanswered.Blocked(sf, "ref", err); blocked {
				return view.Errorf(codeBlocked, "reaching %s: %v", asked, said).WithHint(hint).WithInput(input)
			}
			verr := view.Errorf(codeRegistry, "reaching %s: %v", asked, said)
			if strings.Contains(err.Error(), "server gave HTTP response to HTTPS client") && !plugin.AtProxy(err) {
				return verr.WithHint("this registry answers in plain http, which is not read: anyone on the way could answer in its place")
			}
			hint, mistyped := unanswered.Hint(sf, asked, err)
			if mistyped {
				verr = verr.WithInput("ref")
			}
			return verr.WithHint(hint)
		},
	}
}

// dockerHub is where the images of docker.io are asked for. The name people write is
// a website.
const dockerHub = "registry-1.docker.io"

// hostRe is what may stand in the place of a registry: a name or an IPv4 address, or an
// IPv6 one in brackets, and a port. Compiled on first use, as releaseRe is: every start
// of rta would pay for it.
var hostRe = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`^(?:[a-z0-9](?:[a-z0-9.-]*[a-z0-9])?|\[[0-9a-f:.]+\])(?::[0-9]{1,5})?$`)
})

// parse reads a reference as `docker pull` does, and gives it back as it is written out
// in full: the registry, library/ for an image of Docker's own, latest for a tag that is
// not named, and the digest alone where one is, since that is what a pull goes by.
func parse(raw string) (ref oci.Ref, full string, verr *view.Error) {
	bad := func(format string, args ...any) (oci.Ref, string, *view.Error) {
		return oci.Ref{}, "", view.Errorf(codeRef, format, args...).WithInput("ref").
			WithHint("an image is written as for docker pull: nginx, nginx:1.29, ghcr.io/org/app:1.2 or ghcr.io/org/app@sha256:<64 hex>")
	}
	rest := strings.TrimSpace(raw)
	// How Helm and skopeo write the same thing.
	for _, scheme := range []string{"oci://", "docker://"} {
		rest = strings.TrimPrefix(rest, scheme)
	}
	if strings.Contains(rest, "://") {
		return bad("%q is an address, not an image", raw)
	}
	rest, digest, pinned := strings.Cut(rest, "@")
	if pinned && !oci.IsDigest(digest) {
		return bad("%q: what is after @ is not sha256:<64 hex>", raw)
	}
	ref.Name = "latest"
	if colon := strings.LastIndex(rest, ":"); colon > strings.LastIndex(rest, "/") {
		rest, ref.Name = rest[:colon], rest[colon+1:]
		if !oci.IsTag(ref.Name) {
			return bad("%q: %q is not a tag", raw, ref.Name)
		}
	}
	if pinned {
		ref.Name = digest
	}
	host := "docker.io"
	if first, below, ok := strings.Cut(rest, "/"); ok && (strings.ContainsAny(first, ".:") || first == "localhost") {
		host, rest = strings.ToLower(first), below
	}
	if !hostRe().MatchString(host) {
		return bad("%q: %q is not a registry", raw, host)
	}
	ref.Host = host
	if host == "docker.io" || host == "index.docker.io" || host == dockerHub {
		host, ref.Host = "docker.io", dockerHub
		if !strings.Contains(rest, "/") {
			rest = "library/" + rest
		}
	}
	if !oci.IsRepo(rest) {
		return bad("%q names no image: %q is not lower-case names between slashes", raw, strings.TrimPrefix(rest, "library/"))
	}
	ref.Repo = rest
	full = host + "/" + rest
	if pinned {
		return ref, full + "@" + digest, nil
	}
	return ref, full + ":" + ref.Name, nil
}

// linkRe is one link of a Link header: its address, and the parameters up to the comma
// before the next one. A comma inside quotes ends none.
var linkRe = sync.OnceValue(func() *regexp.Regexp { return regexp.MustCompile(`<([^>]*)>((?:[^,"]|"[^"]*")*)`) })

// paramRe is one parameter of a link, its value in quotes or not.
var paramRe = sync.OnceValue(func() *regexp.Regexp {
	return regexp.MustCompile(`;\s*([^\s=;"]+)\s*=\s*("[^"]*"|[^\s;"]*)`)
})

// next is whether a page names one after it, and the query to ask for that by, which is ""
// where it cannot be read. Its address is not followed: a registry says where a list goes
// on, and that is further down the same list or nowhere.
func next(links []string) (query string, more bool) {
	for _, link := range linkRe().FindAllStringSubmatch(strings.Join(links, ", "), -1) {
		if !slices.ContainsFunc(paramRe().FindAllStringSubmatch(link[2], -1), func(p []string) bool {
			return strings.EqualFold(p[1], "rel") && slices.Contains(strings.Fields(strings.ToLower(strings.Trim(p[2], `"`))), "next")
		}) {
			continue
		}
		u, err := url.Parse(link[1])
		if err != nil {
			return "", true
		}
		return u.RawQuery, true
	}
	return "", false
}
