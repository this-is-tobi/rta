package login

import (
	"strconv"
	"strings"

	"github.com/this-is-tobi/rta/pkg/plugin"
)

// Server is the server a call of namespace's plugin to address reaches, in the
// spelling its program knows it by, and false for an address no login is ever
// given for.
//
// **Read by a grammar of its own and not by net/url.** The answer decides which
// server a credential is sent to, and the plugin that sends it parses the
// address again with whatever it uses: an address the two could read
// differently — a user before an @, a backslash, a percent sign, a letter that
// only looks like one — is where a token for one server reaches another. So
// what is taken is the plain form every reader agrees on, https, a host of
// letters, digits, dots and dashes, a port, a path, and anything else has no
// login rather than the most likely one.
//
// A port stays in the name: what listens on another port of a server is not
// known to be that server, and gh and glab keep their logins by that name too.
func Server(namespace, address string) (string, bool) {
	name, _ := plugin.LoginProgram(namespace)
	p, known := programs[name]
	if !known {
		return "", false
	}
	rest, secure := strings.CutPrefix(address, "https://")
	if !secure {
		return "", false
	}
	authority, path, _ := strings.Cut(rest, "/")
	if !plainPath(path) {
		return "", false
	}
	host, port, ported := strings.Cut(authority, ":")
	if !plainHost(host) || ported && !plainPort(port) {
		return "", false
	}
	// Lowered once it is known to be ASCII: lowered first, a letter of another
	// alphabet that lowers to one of ours passed for it.
	host = strings.ToLower(host)
	if p.server != nil {
		signedIn := p.server(host)
		if signedIn == "" || ported && signedIn != host {
			return "", false
		}
		host = signedIn
	}
	if ported {
		host += ":" + port
	}
	return host, true
}

// ServerOf is Server for the address a call of c goes to with values, which are the
// ones every layer has had its say in: none for a capability that names no address, or
// names more than one place to go, where which of them a login is for would be a guess.
func ServerOf(c plugin.Capability, values map[string]any) (string, bool) {
	return Server(plugin.Namespace(c.ID), addressOf(c, values))
}

func addressOf(c plugin.Capability, values map[string]any) string {
	address := ""
	for _, f := range c.Inputs {
		if f.Endpoint == plugin.EndpointNone || f.Endpoint == plugin.EndpointTLS {
			continue
		}
		if f.Endpoint != plugin.EndpointURL || address != "" {
			return ""
		}
		address = f.Name
	}
	stated, _ := values[address].(string)
	return stated
}

// CheckedFor is the name that the certificate of a call of c is checked for with values,
// where it is another than the host its address has, and "" where it is that host.
//
// **The certificate is what says which server answers.** Checked for another name, it lets
// whoever has that name answer at the agreed address, and be sent the login agreed for it.
func CheckedFor(c plugin.Capability, values map[string]any) string {
	name, _ := values["tls-server-name"].(string)
	name = strings.TrimSpace(name)
	authority, _, _ := strings.Cut(strings.TrimPrefix(addressOf(c, values), "https://"), "/")
	host, _, _ := strings.Cut(authority, ":")
	if name == "" || plainHost(name) && strings.EqualFold(name, host) {
		return ""
	}
	return name
}

// githubServer is the server gh signs in to for the host GitHub's API is on: the
// two are one name at a GitHub Enterprise Server and two at github.com and at an
// enterprise's own ghe.com name. "" is a host gh keeps no login for by that name.
//
// **Any other name under those two domains is refused rather than passed on.** gh
// answers for uploads.github.com, and for any name there, with github.com's login,
// so the name handed to it would not be the server the token was asked for.
func githubServer(host string) string {
	const cloud, tenants = "github.com", ".ghe.com"
	if host == cloud || host == "api."+cloud {
		return cloud
	}
	if strings.HasSuffix(host, "."+cloud) || host == strings.TrimPrefix(tenants, ".") {
		return ""
	}
	if tenant, on := strings.CutSuffix(host, tenants); on {
		if tenant = strings.TrimPrefix(tenant, "api."); tenant == "api" || strings.Contains(tenant, ".") {
			return ""
		}
		return tenant + tenants
	}
	return host
}

// plainHost is whether host is a name and nothing else: labels of ASCII letters,
// digits and dashes. Not an address in numbers, in any of the forms a
// resolver takes for one, since no certificate says whose that is by its name, and
// not one ending in a dot, which is the same server under a name no list holds.
func plainHost(host string) bool {
	const longest, longestLabel = 253, 63
	if len(host) > longest {
		return false
	}
	labels := strings.Split(host, ".")
	for _, label := range labels {
		if label == "" || len(label) > longestLabel || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, c := range []byte(label) {
			if !letterOrDigit(c) && c != '-' {
				return false
			}
		}
	}
	last := labels[len(labels)-1]
	return strings.Trim(last, "0123456789") != "" && !strings.HasPrefix(strings.ToLower(last), "0x")
}

func letterOrDigit(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

func plainPort(port string) bool {
	n, err := strconv.ParseUint(port, 10, 16)
	return err == nil && n > 0 && strconv.FormatUint(n, 10) == port
}

func plainPath(path string) bool {
	for _, c := range []byte(path) {
		if !letterOrDigit(c) && strings.IndexByte("/-._~", c) < 0 {
			return false
		}
	}
	return true
}
