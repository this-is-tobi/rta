package plugin

import (
	"net/url"
	"strings"

	"github.com/this-is-tobi/rta/internal/checkout/remotes"
)

// CheckoutFills reports whether the checkout may fill f on c: f declares a
// part, and is not the record a grant on c is checked against, which a call
// names (Field.Checkout).
func CheckoutFills(c Capability, f Field) bool {
	return f.Checkout != CheckoutNone && !IsScope(c, f)
}

// CheckoutServerInput is the name of c's EndpointURL input, the server a
// remote has to be on to fill an input of c; "" when c declares none, which
// registration refuses beside a Field.Checkout.
func CheckoutServerInput(c Capability) string {
	for _, in := range c.Inputs {
		if in.Endpoint == EndpointURL {
			return in.Name
		}
	}
	return ""
}

// checkoutValue is what the checkout fills f with on c, given the values
// resolved so far, and whether it fills anything: the path of the first
// remote whose host is the server c's EndpointURL input names. Nothing when
// no checkout is known, when c declares no such input, or when no remote is
// on that server.
func checkoutValue(c Capability, f Field, out map[string]any) (string, bool) {
	if f.Checkout != CheckoutRepo {
		return "", false
	}
	name := CheckoutServerInput(c)
	if name == "" {
		return "", false
	}
	api, _ := out[name].(string)
	server, err := url.Parse(strings.TrimSpace(api))
	if err != nil || server.Hostname() == "" {
		return "", false
	}
	for _, r := range remotes.Known() {
		if path, ok := onServer(r, server); ok {
			return path, true
		}
	}
	return "", false
}

// onServer is r's repository path on server, and whether r is on it at all.
//
// The same host, or the host whose API is served from its `api.` subdomain:
// api.github.com is github.com's, and a GitHub Enterprise Server or a GitLab
// serves its API from its own host. Ports are not compared, since a remote
// reached over SSH on 2222 is the same server as an API on 443.
//
// A GitLab installed under a path, https://host/gitlab/api/v4, keeps its
// repositories under that path too, and an HTTPS remote names it:
// https://host/gitlab/group/project. The path is the repository's without it,
// as the API names the project. An SSH remote never carries it.
func onServer(r remotes.Remote, server *url.URL) (string, bool) {
	host := strings.ToLower(server.Hostname())
	if r.Host != host && "api."+r.Host != host {
		return "", false
	}
	path := r.Path
	if root, _, found := strings.Cut(server.Path, "/api/"); found {
		if root = strings.Trim(root, "/"); root != "" {
			path = strings.TrimPrefix(path, root+"/")
		}
	}
	return path, path != ""
}
