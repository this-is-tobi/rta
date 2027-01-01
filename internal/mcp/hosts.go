package mcp

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// onlyItsHosts refuses a request that came to a loopback address under a name that is
// neither loopback's nor the host of one of public, the URLs this server is configured to
// be reached at.
//
// A page in a browser on this machine can have its own name resolve to 127.0.0.1 after it
// has loaded, and its requests to this server are then of the same origin to the browser:
// cross-origin protection lets them by, and the Host they carry is what still gives them
// away. The SDK has this check for the MCP handler alone and knows no name but loopback's,
// so a reverse proxy on the same machine, which hands on the name clients asked for, was
// refused with the rest. Made here, it covers all that Serve mounts, the operator channel
// too, and a name the operator wrote is one no page can make its own.
//
// An address other machines reach has no such check: its names are the network's to give,
// and a page that reaches it needs a credential like anybody.
func onlyItsHosts(next http.Handler, stderr io.Writer, public ...string) http.Handler {
	ours := map[string]bool{}
	for _, raw := range public {
		if u, err := url.Parse(raw); err == nil && u.Hostname() != "" {
			ours[strings.ToLower(u.Hostname())] = true
		}
	}
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		local, _ := req.Context().Value(http.LocalAddrContextKey).(net.Addr)
		// Without the port: a proxy may hand it on or not, and a page is known by its name.
		name := strings.ToLower((&url.URL{Host: req.Host}).Hostname())
		if local != nil && isLoopbackHost((&url.URL{Host: local.String()}).Hostname()) && !isLoopbackHost(name) && !ours[name] {
			sent := quoted(req.Host, maxSubject)
			if stderr != nil {
				fmt.Fprintf(stderr, "rta: mcp http: a request for host %s was refused: on a loopback address this server answers "+
					"for localhost and for the hosts of --oidc-resource and --operators-url\n", sent)
			}
			http.Error(w, "this server does not answer for host "+sent, http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, req)
	})
}
