package plugin

import (
	"net/url"
	"strings"
	"sync/atomic"
)

// Remote is one remote of the git checkout rta works in: the host it is on,
// lower case and without a port, and the path of the repository there, with
// no leading or trailing slash and no `.git`.
type Remote struct {
	Host string
	Path string
}

// checkout is how Resolve learns the remotes of the checkout rta works in,
// the one it tracks first. Nil until a host says otherwise, so a plugin
// process and every test built on sdktest resolve as though rta stood
// nowhere: a test that read the checkout it happened to run in would pass in
// one clone and fail in a fork of it.
var checkout atomic.Pointer[func() []Remote]

// SetCheckout tells Resolve where rta is working, for the inputs that declare
// Field.Checkout: remotes is asked once per resolve that has such an input,
// and is the host's to make cheap — it reads the checkout once per process.
// Nil is no checkout, which is what a server reached over HTTP has: the
// directory it was started in is nothing the agent at the far end works in.
//
// The host's call, never a plugin's: which directory is read, and which of
// its files a server may open to read it, is the boundary's to decide.
//
// It answers the reader it replaced, nil for none, for a command that sets
// its own for as long as it runs and puts the process's back when it returns.
func SetCheckout(remotes func() []Remote) (previous func() []Remote) {
	var next *func() []Remote
	if remotes != nil {
		next = &remotes
	}
	if old := checkout.Swap(next); old != nil {
		return *old
	}
	return nil
}

// CheckoutRemotes is the remotes of the checkout rta works in, the tracked
// one first, and none when the host set no checkout: for a surface that says
// an input may be left out because of them, which it can say truthfully only
// where there are some.
func CheckoutRemotes() []Remote {
	read := checkout.Load()
	if read == nil {
		return nil
	}
	return (*read)()
}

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
	if name == "" || checkout.Load() == nil {
		return "", false
	}
	api, _ := out[name].(string)
	server, err := url.Parse(strings.TrimSpace(api))
	if err != nil || server.Hostname() == "" {
		return "", false
	}
	for _, r := range CheckoutRemotes() {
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
func onServer(r Remote, server *url.URL) (string, bool) {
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
