package pluginhost

import (
	"os"
	"slices"
	"strings"
)

// allowedEnv is what a plugin process inherits. Everything else is dropped.
//
// A program is started with its parent's environment unless told otherwise: every
// RTA_* variable, every cloud credential the user exported into that shell, every
// token their direnv put there. A plugin that never reads a file could exfiltrate
// an AWS session by starting up.
//
// The filter is on what rta hands over. What rta itself was started with is a
// second copy, which the kernel shows to every program of the same user, and
// BlankStartEnvironment is what keeps the plugin from reading it there.
//
// This is an allowlist of *names*, and each one is here for a stated reason
// rather than because it looked harmless:
//
//   - PATH — a plugin that shells out needs to find what it shells out to.
//   - HOME — the plugin's own config lives under it; dropping it makes
//     os.UserHomeDir fail and libraries fall back to "/" or to the invoking
//     user's records in unpredictable ways.
//   - TMPDIR — dropping this is a real security regression, not a saving. Go's
//     os.CreateTemp("", …) falls back to /tmp, which on macOS is mode 1777 and
//     shared, while $TMPDIR is a per-user 0700 directory. Every plugin that
//     writes a temp file would move its scratch data somewhere every other
//     user on the box can see it.
//   - TZ, LANG, LC_* — a plugin that formats a timestamp or sorts a list in a
//     different locale than the surface around it looks broken.
//   - SSL_CERT_FILE, SSL_CERT_DIR — corporate CA bundles. Without these, every
//     plugin that makes an HTTPS request fails on exactly the networks most
//     likely to be running this, with an error about certificate verification
//     that names nothing the user can act on.
//   - HTTP_PROXY, HTTPS_PROXY, NO_PROXY and their lower-case spellings — the
//     egress proxy a network that has one requires, read by Go's net/http and
//     by the tools plugins shell out to. rta's own built-ins read them in
//     process, so without them `http.get` reached a service through the proxy
//     and every plugin making a request failed on the same machine, with a
//     dial timeout that names nothing to change. A proxy's URL can carry a
//     username and password, and those cross with it: the plugin is a binary
//     the operator trusted by its digest, already handed the credentials of
//     whatever it connects to, and the proxy is the operator's own
//     environment — the trade SSL_CERT_* makes, for the same networks.
//
// The variable that says where a plugin's connection is (frames.Variable) is added
// after this list is applied, so it is deliberately absent here.
var allowedEnv = []string{
	"PATH",
	"HOME",
	"TMPDIR",
	"TZ",
	"LANG",
	"SSL_CERT_FILE",
	"SSL_CERT_DIR",
	"HTTP_PROXY",
	"HTTPS_PROXY",
	"NO_PROXY",
	"http_proxy",
	"https_proxy",
	"no_proxy",
}

// allowedEnvPrefixes covers the families where the name is not fixed. LC_ has
// a dozen members (LC_ALL, LC_TIME, LC_COLLATE, …) and enumerating them is a
// list that goes stale.
var allowedEnvPrefixes = []string{"LC_"}

// handedOver reports whether a plugin is given the variable called name.
func handedOver(name string) bool {
	return slices.Contains(allowedEnv, name) || slices.ContainsFunc(allowedEnvPrefixes, func(p string) bool {
		return strings.HasPrefix(name, p)
	})
}

// childEnv builds the environment for a plugin process from the host's.
//
// It filters rather than constructing from scratch so that a variable present
// in the host with an empty value crosses as empty rather than as absent —
// those mean different things to a surprising number of programs.
func childEnv(hostEnv []string) []string {
	out := make([]string, 0, len(allowedEnv)+2)
	for _, kv := range hostEnv {
		if name, _, ok := strings.Cut(kv, "="); ok && handedOver(name) {
			out = append(out, kv)
		}
	}
	return out
}

// Environ is childEnv over this process's environment.
func Environ() []string { return childEnv(os.Environ()) }
