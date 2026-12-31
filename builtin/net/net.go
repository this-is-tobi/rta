// Package net is the built-in network diagnostics plugin: overview, ping,
// DNS lookups, TCP port scans and hosts-file listing. Zero configuration.
package net

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	stdnet "net"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	gnet "github.com/shirou/gopsutil/v4/net"
	"golang.org/x/net/dns/dnsmessage"

	"github.com/this-is-tobi/rta/builtin/internal/compact"
	"github.com/this-is-tobi/rta/builtin/internal/noanswer"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// hostsFile, resolvConf and sysClassNet are vars so tests can point them at
// fixtures.
var (
	hostsFile  = "/etc/hosts"
	resolvConf = "/etc/resolv.conf"
	// sysClassNet is where Linux says what each interface is.
	sysClassNet = "/sys/class/net"
)

// Plugin returns the net plugin declaration.
func Plugin() plugin.Plugin {
	return plugin.Plugin{
		Name:    "net",
		Summary: "Network diagnostics: ping, DNS, domains, ports, traffic, hosts file",
		Renamed: map[string]string{"dns.server": "dns.resolver"},
		Capabilities: []plugin.Capability{
			{
				ID:           "net.overview",
				Title:        "Network",
				Summary:      "Local network overview: default route, traffic, DNS, hosts file, addresses",
				Safety:       plugin.Read,
				HostSpecific: true,
				Idempotent:   true,
				Detailed:     true,
				Description: "Reports local facts only — it never calls external services, so no " +
					"public-IP lookup. A verdict first (`status`: ok, or no default route or no resolver), " +
					"then the default route, the traffic on it, the first resolver and how many fall back, " +
					"how many names the hosts file adds and how many are parked, and the IPv4 addresses, " +
					"the default route's interface first. Traffic is sampled over 500ms and leaves out the " +
					"loopback and, on Linux, the bridges and veth pairs of a container host. A proxy shows " +
					"when one is set, with its credentials masked. A line that cannot be read says so, and " +
					"so does the status. `numbers` carries the figures behind the lines for a program. " +
					"With `detail`: the same verdict with the full resolver list and the proxy environment, " +
					"every socket this machine listens on as net.listen lists them, each interface with MAC, MTU, " +
					"flags, addresses of both families and traffic counters (the ones that are up with neither an " +
					"address nor traffic are one line), and the hosts file.",
				Agent: "Read from this host alone. `status` is ok, or fail for no default route or resolver; then " +
					"`route` (gateway and interface), `traffic` (rx and tx per second over 500ms), `dns` (first " +
					"resolver, how many fall back), `hosts` (names the file adds, how many parked), `ip` (IPv4) " +
					"and `proxy` when set, credentials masked. A line that cannot be read says so; `numbers` has " +
					"the figures. `detail` adds every socket this machine listens on, every resolver, " +
					"the interfaces with IPv6 and the hosts file.",
				Run: runOverview,
			},
			{
				ID:      "net.listen",
				Title:   "Listeners",
				Summary: "What this machine is listening on, and which process owns it",
				// What people type to ask it, and the word they ask it with: "what is on
				// port 8080" found the scan of somebody else's ports.
				Keywords: []string{"port", "lsof", "ss", "netstat"},
				// The other half of net.port, pointed inward: that one asks
				// what a host answers from outside, this one asks what this
				// host is offering — and nothing in rta joined a port to the
				// process holding it. sys.ps knows the processes and net.overview
				// knows the interfaces; the socket in between had no reader.
				Safety:       plugin.Read,
				HostSpecific: true,
				Idempotent:   true,
				Description: "Every TCP and UDP socket this machine has open for business, with the address it is " +
					"bound to, how far that reaches (loopback, one address, or all interfaces) and the " +
					"process behind it. Two limits. UDP has no listening state, so a socket with a port and " +
					"no peer is shown whether it is a server waiting or a resolver with a query in flight; " +
					"the kernel does not tell them apart. And the answer is only as complete as the caller's " +
					"privileges: Linux reads the whole socket table but can only name the process behind " +
					"sockets it may look into, so the Process column empties; macOS reads through lsof, which " +
					"shows only what the caller may see, so the row is absent entirely.",
				Agent: "Every TCP and UDP socket open here, with its bound address, how far that reaches " +
					"(loopback, one address, or all interfaces) and the process behind it. UDP has no " +
					"listening state, so a socket with a port and no peer shows whether it is a server or a " +
					"resolver with a query in flight. A socket the caller's privileges do not reach has an empty " +
					"Process on Linux, and on macOS is not listed at all.",
				Inputs: []plugin.Field{
					{Name: "port", Type: plugin.Int, Min: 1, Max: 65535,
						Help: "only this port — the \"who has 8080\" question"},
					{Name: "proto", Type: plugin.String, Options: []string{"tcp", "udp"},
						Help: "only this protocol (tcp covers tcp6, udp covers udp6)"},
				},
				Run: runListen,
			},
			{
				ID:       "net.traffic",
				Title:    "Traffic",
				Summary:  "Which programs of this machine are talking, to whom, and how much",
				Keywords: []string{"bandwidth", "connections", "netstat", "nettop", "iftop", "nethogs"},
				Safety:   plugin.Read,
				// Whom a machine talks to is what its owner reads and where they work, and it is
				// the first thing to know for whoever has talked an agent into looking around.
				HumanOnly:    true,
				HostSpecific: true,
				Idempotent:   true,
				// It takes its seconds, and on macOS a program that reads every socket twice.
				NoPreview: true,
				Refresh:   trafficRefresh,
				Description: "Reads the counters the system keeps of each connection twice, `seconds` apart, and " +
					"ranks the programs and their connections by what went over them in between, then by all they " +
					"have carried. No packet is looked at, so what was said is not seen, and it takes no root. The " +
					"loopback is left out. A connection to a port this machine listens on was opened there, by the " +
					"other side.\n\n" +
					"With `program`, a part of its name or its pid, only that program and all of its connections. " +
					"`names` asks your resolver for the name of each address, which tells it whom you talk to.\n\n" +
					"macOS tells of every account's programs, UDP and QUIC included. Linux counts TCP alone, so " +
					"a UDP peer is listed as not counted, and names only your own programs: the others are listed " +
					"by their account, and by name as root.",
				Inputs: []plugin.Field{
					{Name: "program", Type: plugin.String, Positional: true, Help: "only programs with this in their name, or this pid"},
					{Name: "seconds", Type: plugin.Int, Config: "traffic.seconds", Default: 2, Min: 1, Max: 60, Help: "how long to measure"},
					{Name: "limit", Type: plugin.Int, Config: "traffic.limit", Default: 15, Min: 0, Max: 1000,
						Help: "connections to list when no program is named, 0 for all"},
					{Name: "names", Type: plugin.Bool, Help: "look up the name of each address"},
				},
				Actions: []plugin.Action{
					{Key: "enter", Label: "connections", Target: "net.traffic", Source: plugin.ActionRow, Section: "programs", Bare: true},
					{Key: "enter", Label: "whose address", Target: "net.dns", Source: plugin.ActionRow, Section: "connections", Bare: true,
						Seed: map[string]string{"name": "peer"}},
				},
				Toggles: []plugin.Toggle{{Key: "N", Label: "names", Input: "names"}},
				Run:     runTraffic,
			},
			{
				ID:         "net.ping",
				Title:      "Latency",
				Summary:    "Ping a host and report latency statistics",
				Safety:     plugin.Read,
				Idempotent: true,
				// The same reasoning net.probe states for itself: the host is
				// the caller's choice, so this is reconnaissance and a
				// connect/timeout oracle for an address the caller may not
				// otherwise be able to name, not a harmless read.
				NeedsGrant: true,
				Scope:      "host",
				Inputs: []plugin.Field{
					{Name: "host", Type: plugin.String, Positional: true, Required: true,
						Suggest: suggestHostnames, Help: "host to ping"},
					{Name: "count", Type: plugin.Int, Config: "ping.count", Default: 4, Min: 1, Max: 100, Help: "number of probes"},
					{Name: "timeout", Type: plugin.Duration, Config: "ping.timeout", Min: "1s", Max: "5m",
						Help: "overall timeout; unset, fits all probes"},
					{Name: "graph", Type: plugin.Bool, Help: "plot per-probe latency, not the summary"},
				},
				Run: runPing,
			},
			{
				ID:         "net.dns",
				Title:      "DNS records",
				Summary:    "Resolve DNS records for a name, or a name for an address",
				Keywords:   []string{"dig", "nslookup"},
				Safety:     plugin.Read,
				Idempotent: true,
				Detailed:   true,
				// The name is the same caller-chosen destination net.probe
				// needs a grant for — the answer, including whatever a TXT
				// record holds, arrives straight into an agent's context. The
				// resolver is a second, sharper edge on top: unscoped it
				// would let a caller send an arbitrary query to a resolver of
				// their own choosing and read back the reply, which is a
				// small oracle over anything that resolver can reach — so
				// --server stays a person's flag (Local) rather than a
				// caller-settable target, the same way `dns.server` already
				// configures it.
				NeedsGrant: true,
				Scope:      "name",
				Description: "A `type` of auto (the default) asks what you usually mean: a name's addresses and what it is " +
					"an alias of, and an address's PTR. The system resolver answers, its hosts file included, " +
					"unless the operator has set another: that server is then asked itself, for exactly the name " +
					"given, and each record comes with its TTL. CNAME, SOA and CAA go to the first nameserver here " +
					"if none is set. With `detail`: the query, the resolver that answered, and how long it took.",
				Agent: "A `type` of auto (the default) asks a name's addresses and alias, an address's PTR. The system " +
					"resolver answers, hosts file included, unless the operator set another: that is asked itself, " +
					"with TTLs. Without one, CNAME, SOA and CAA go to the first nameserver here. `detail` says who " +
					"answered.",
				Inputs: []plugin.Field{
					{Name: "name", Type: plugin.String, Positional: true, Required: true,
						Suggest: suggestHostnames, Help: "name or IP address to resolve"},
					{Name: "type", Type: plugin.String, Default: "auto",
						Options: append([]string{"auto"}, dnsTypes...),
						Help:    "which record type to ask for"},
					// Declared because the fallback would file `resolver` under target, the
					// block for what is selected inside a service: a resolver is where the
					// query goes.
					{Name: "resolver", Type: plugin.String, Config: "dns.resolver", Local: true, Group: "network", Suggest: suggestResolvers,
						Help: "resolver to query, e.g. 1.1.1.1 or 9.9.9.9:53 (default: the system resolver)"},
					{Name: "timeout", Type: plugin.Duration, Config: "dns.timeout", Default: "5s", Min: "1s", Max: "2m", Help: "query timeout"},
				},
				Run: runDNS,
			},
			domainCapability(),
			{
				ID:         "net.trace",
				Summary:    "Trace the route to a host, hop by hop",
				Keywords:   []string{"traceroute"},
				Safety:     plugin.Read,
				Idempotent: true,
				// Same reasoning as net.probe and net.ping: the host is the
				// caller's choice, and the hop-by-hop answer is reconnaissance
				// of whatever this machine can reach, not a harmless read.
				NeedsGrant: true,
				Scope:      "host",
				Description: "ICMP echo probes with a rising TTL: each hop that expires one reports " +
					"itself. Answers the question ping cannot — not just \"is it reachable\" but " +
					"\"where does it stop\". Silent hops show as *; that is a router declining to " +
					"reply, not necessarily a fault.",
				Agent: "ICMP echo probes with a rising TTL, which say where a route stops and not only that it " +
					"does. A silent hop shows as *: a router declining to reply, not necessarily a fault.",
				Inputs: []plugin.Field{
					{Name: "host", Type: plugin.String, Positional: true, Required: true,
						Suggest: suggestHostnames, Help: "host to trace"},
					{Name: "max-hops", Type: plugin.Int, Config: "trace.max-hops", Default: 30, Min: 1, Max: 64, Help: "stop after this many hops"},
					{Name: "probes", Type: plugin.Int, Config: "trace.probes", Default: 3, Min: 1, Max: 10, Help: "probes per hop"},
					{Name: "timeout", Type: plugin.Duration, Config: "trace.timeout", Default: "2s", Min: "1s", Max: "1m", Help: "timeout per probe"},
					{Name: "resolve", Type: plugin.Bool, Config: "trace.resolve", Default: true, Help: "resolve hop addresses back to names"},
				},
				Run: runTrace,
			},
			{
				ID:         "net.probe",
				Summary:    "Open a TCP connection and report what answers",
				Safety:     plugin.Read,
				Idempotent: true,
				// It only ever listens, which is what earned it Read — but the
				// host is the caller's choice and whatever answers arrives
				// straight into an agent's context, the exact shape http.get
				// carries NeedsGrant for despite also mutating nothing. Shipped
				// without it: an ungated MCP caller could dial any address this
				// machine can reach — including loopback and RFC1918/link-local,
				// unlike http.* — and read back whatever greeted it.
				NeedsGrant: true,
				Scope:      "host",
				Description: "Proves the port accepts a connection, times the handshake, and shows the " +
					"banner the service volunteers. " +
					"`tls` completes a TLS handshake first and reports the negotiated version and " +
					"cipher. It sends nothing and only waits for the banner; to speak first — the protocols that expect the " +
					"client to open — use `net.send`, which is a write. Both need a grant: the " +
					"destination is the caller's choice either way, and whatever it says back is " +
					"read as tool output.",
				Inputs: []plugin.Field{
					{Name: "host", Type: plugin.String, Positional: true, Required: true,
						Suggest: suggestHostnames, Help: "host to connect to"},
					{Name: "port", Type: plugin.Int, Positional: true, Required: true, Min: 1, Max: 65535, Help: "port to connect to"},
					{Name: "tls", Type: plugin.Bool,
						Help: "complete a TLS handshake after connecting, in whatever protocol the host speaks, TLS 1.0 on"},
					{Name: "timeout", Type: plugin.Duration, Config: "probe.timeout", Default: "5s", Min: "1s", Max: "2m", Help: "connect timeout"},
					{Name: "wait", Type: plugin.Duration, Default: "2s", Min: "1s", Max: "2m", Help: "how long to wait for the service to say something"},
				},
				Run: runProbe,
			},
			{
				ID:      "net.send",
				Summary: "Send bytes to a TCP port and report what comes back",
				// Writing attacker-chosen bytes to an arbitrary port is a
				// remote write primitive, and a strictly more capable one than
				// any request the http client makes: "FLUSHALL\r\n" to 6379
				// empties a Redis, and a hand-rolled "DELETE /orders/7
				// HTTP/1.0" performs exactly the request http.delete is
				// destructive for. A class is the widest thing a capability can
				// be asked to do, so this one is destructive as well: a write
				// beside a destructive DELETE told every client that the more
				// capable of the two only ever adds. It shipped as Read, which
				// put it on every MCP server with no flag, no grant, and a
				// readOnlyHint the client was entitled to believe.
				Safety: plugin.Destructive,
				Scope:  "host",
				Description: "Opens a TCP connection, writes what you give it, and shows the reply — " +
					"how you poke a protocol that expects the client to speak first (SMTP, Redis, " +
					"HTTP/1.0). \\r\\n and \\n in `data` are interpreted. `tls` speaks it over TLS, to a host " +
					"whose certificate checks out for its name: `ca-file` names the CA to check it against and " +
					"`tls-server-name` the name, and either turns TLS on. " +
					"What arrives is executed by whatever is listening, and FLUSHALL empties a Redis, " +
					"so it is destructive: a person is asked before it sends, and an AI agent needs an " +
					"explicit grant. `net.probe` is the read-only half — connect, handshake, listen — " +
					"and carries the same grant, since the destination is still the caller's to " +
					"choose either way.",
				Agent: "Opens a TCP connection, writes `data` and shows the reply: how you poke a protocol where " +
					"the client speaks first (SMTP, Redis, HTTP/1.0). \\r\\n and \\n in `data` are interpreted; `tls` " +
					"speaks it over TLS, to a host whose certificate this machine trusts for the name you call it by. " +
					"What arrives is executed by whatever is listening (FLUSHALL empties a " +
					"Redis), so it is destructive. `net.probe` is the read-only half (connect, handshake, listen) " +
					"and needs a grant too, since the destination is the caller's choice either way.",
				Inputs: []plugin.Field{
					{Name: "host", Type: plugin.String, Positional: true, Required: true,
						Suggest: suggestHostnames, Help: "host to connect to"},
					{Name: "port", Type: plugin.Int, Positional: true, Required: true, Min: 1, Max: 65535, Help: "port to connect to"},
					{Name: "data", Type: plugin.String, Required: true, Help: `bytes to send, e.g. "GET / HTTP/1.0\r\n\r\n"`},
					{Name: "tls", Type: plugin.Bool,
						Help: "complete a TLS handshake before sending, TLS 1.2 or newer, with a host whose certificate " +
							"checks out for its name"},
					// Local, and no config key. Which CA a send trusts is never
					// the caller's to choose, so an agent's call is checked
					// against the system's roots. And a CA set for every send
					// would replace those roots for every host a send reaches,
					// public ones included, and turn TLS on for plain sends.
					{Name: "ca-file", Type: plugin.String, Local: true, Suggest: plugin.SuggestPath("ca-file"),
						Help: "PEM bundle of the CA the host's certificate is checked against, in place of the " +
							"system's roots — a self-signed host's own certificate is its CA; turns TLS on"},
					{Name: "tls-server-name", Type: plugin.String, Local: true,
						Help: "name the host's certificate is checked for, in place of the host the call reaches; " +
							"turns TLS on"},
					{Name: "timeout", Type: plugin.Duration, Config: "send.timeout", Default: "5s", Min: "1s", Max: "2m", Help: "connect timeout"},
					{Name: "wait", Type: plugin.Duration, Default: "2s", Min: "1s", Max: "2m", Help: "how long to wait for a reply"},
				},
				Run: runSend,
			},
			{
				ID:         "net.port",
				Summary:    "TCP connect-scan ports on a host",
				Safety:     plugin.Read,
				Idempotent: true,
				// Same reasoning as net.probe: the host is the caller's choice,
				// and an open/closed map of an arbitrary address — including
				// one this machine can reach but the caller never should have
				// been able to name — is reconnaissance, not a harmless read.
				NeedsGrant: true,
				Scope:      "host",
				Description: "Which ports answer, not what they say — `net.probe` shows the banner " +
					"for one; this maps many at once. A port is `open`, `closed` when the host refused " +
					"the connection, or `no answer` when nothing came back before `timeout`: a firewall " +
					"that drops it, or a host that is not there. One the connection could not leave for, or " +
					"that a router answered for, is `unreachable`, and the scan fails when all of them are. " +
					"Needs a grant for the same reason as `net.probe`: the host is the caller's choice.",
				Agent: "A port is `open`, `closed` (the host refused), `no answer` (nothing came back in time: a " +
					"firewall, or no such host) or `unreachable`. `net.probe` shows the banner of one.",
				Inputs: []plugin.Field{
					{Name: "host", Type: plugin.String, Positional: true, Required: true,
						Suggest: suggestHostnames, Help: "host to scan"},
					{Name: "ports", Type: plugin.String, Default: "22,80,443",
						Help: "ports and ranges, comma-separated: 22,80,8000-8010 (up to 4096 at a time)"},
					{Name: "timeout", Type: plugin.Duration, Config: "port.timeout", Default: "2s", Min: "1s", Max: "1m", Help: "timeout per port"},
				},
				Run: runPort,
			},
			{
				ID:           "net.hosts.list",
				Title:        "Hosts",
				Summary:      "List hosts-file entries, including disabled ones",
				Safety:       plugin.Read,
				HostSpecific: true,
				Idempotent:   true,
				Description: "One row per hostname, since a hostname is what you look up, disable and " +
					"remove. Entries commented out by `net.hosts.toggle` are shown as disabled rather " +
					"than hidden as comments.",
				Inputs: []plugin.Field{
					{Name: "file", Type: plugin.Path, Help: "operate on this file instead of the system one (a container's, a chroot's)"},
				},
				// The hosts file is a list you manage, not just read: park an override
				// with `t`, drop it with `x`. `t` rather than `d` — d is "done" on the
				// task lists, and a key that means two things across two screens is a key
				// you hesitate over.
				Actions: []plugin.Action{
					{Key: "a", Label: "add", Target: "net.hosts.add"},
					{Key: "t", Label: "toggle", Target: "net.hosts.toggle", Source: plugin.ActionRow},
					{Key: "x", Label: "remove", Target: "net.hosts.rm", Source: plugin.ActionRow},
				},
				Run: runHostsList,
			},
			{
				ID:           "net.hosts.add",
				Flash:        true,
				Summary:      "Point a hostname at an address in the hosts file",
				Safety:       plugin.Destructive,
				HostSpecific: true,
				Scope:        "hostname",
				Description: "A name resolves to one address, so this takes the name away from " +
					"any other active entry rather than leaving two that race. Everything else in the " +
					"file — comments, ordering, spacing — survives untouched, and the previous version " +
					"is saved before the write.\n\n" +
					"Classified destructive rather than write: this rewrites a root-owned file that " +
					"governs name resolution for every process on the machine, and a wrong entry " +
					"silently reroutes traffic instead of failing. Over MCP that means a per-capability " +
					"grant naming this capability, or the net plugin, with a deadline on it.",
				Agent: "A name resolves to one address, so this takes the name away from any other active entry " +
					"rather than leaving two that race. Everything else in the file (comments, ordering, spacing) " +
					"survives untouched, and the previous version is saved before the write. Destructive rather " +
					"than write: it rewrites a root-owned file that governs name resolution for every process on " +
					"the machine, and a wrong entry silently reroutes traffic instead of failing.",
				Inputs: []plugin.Field{
					{Name: "ip", Type: plugin.String, Positional: true, Required: true,
						Suggest: suggestAddresses, Help: "address to point at"},
					{Name: "hostname", Type: plugin.StringSlice, Positional: true, Required: true,
						Suggest: suggestHostnames, Help: "hostnames to map"},
					// Local here and on the three capabilities below it that also
					// write, and deliberately not on net.hosts.list or
					// net.resolver.list. Over MCP, an operator who allowlists
					// net.hosts.add and grants one hostname is consenting to a
					// hosts-file entry; with the path coming from the caller they
					// got an appended line in any file this process can write —
					// ~/.zshrc, an authorized_keys, a crontab — which is a
					// different capability wearing this one's name. Reading a
					// container's or a chroot's hosts file is the ordinary sysadmin
					// job the flag exists for and stays open to everyone.
					{Name: "file", Type: plugin.Path, Local: true, Help: "operate on this file instead of the system one (a container's, a chroot's)"},
				},
				Run: runHostsAdd,
			},
			{
				ID:           "net.hosts.toggle",
				Flash:        true,
				Summary:      "Enable or disable a hosts-file entry without deleting it",
				Safety:       plugin.Destructive,
				HostSpecific: true,
				Scope:        "hostname",
				Description: "A disabled entry stays in the file, commented, and comes back with the " +
					"same command. Same blast radius as add, same classification.",
				Inputs: []plugin.Field{
					{Name: "hostname", Type: plugin.String, Positional: true, Required: true, Help: "hostname to toggle",
						Suggest: suggestHostnames},
					{Name: "file", Type: plugin.Path, Local: true, Help: "operate on this file instead of the system one (a container's, a chroot's)"},
				},
				Run: runHostsToggle,
			},
			{
				ID:           "net.hosts.rm",
				Flash:        true,
				Summary:      "Remove hostnames from the hosts file",
				Safety:       plugin.Destructive,
				HostSpecific: true,
				Scope:        "hostname",
				Description: "Removes the names, and the line only if nothing is left on it. " +
					"`net.hosts.toggle` parks an entry instead, which is usually what you want.",
				Inputs: []plugin.Field{
					{Name: "hostname", Type: plugin.StringSlice, Positional: true, Required: true, Help: "hostnames to remove",
						Suggest: suggestHostnames},
					{Name: "file", Type: plugin.Path, Local: true, Help: "operate on this file instead of the system one (a container's, a chroot's)"},
				},
				Run: runHostsRemove,
			},
			{
				ID:      "net.resolver.list",
				Title:   "Resolvers",
				Summary: "Show the system resolver, and who controls it", Keywords: []string{"dns", "nameserver", "nameservers", "servers", "resolv"},
				Safety:       plugin.Read,
				HostSpecific: true,
				Idempotent:   true,
				Description: "resolv.conf is the file people most often edit to no effect: on most modern " +
					"systems it is generated and replaced. This leads with who owns it, because that " +
					"decides whether anything else in it is worth changing.",
				Inputs: []plugin.Field{
					{Name: "file", Type: plugin.Path, Help: "operate on this file instead of the system one (a container's, a chroot's)"},
				},
				Run: runResolverList,
			},
			{
				ID:           "net.resolver.set",
				Summary:      "Set the system nameservers",
				Safety:       plugin.Destructive,
				HostSpecific: true,
				Scope:        "nameserver",
				Description: "Replaces the nameserver lines, leaving search domains, options and comments " +
					"where they are, after saving the previous version. Refuses when the file is " +
					"generated by something else — silently editing a generated file is worse than " +
					"refusing, since the change works and then vanishes with nothing to point at. " +
					"`force` overrides that, with the warning repeated in the result.",
				Inputs: []plugin.Field{
					{Name: "nameserver", Type: plugin.StringSlice, Positional: true, Required: true, Suggest: suggestResolvers,
						Help: "nameserver addresses, in failover order"},
					{Name: "force", Type: plugin.Bool, Help: "write even when the file is machine-generated"},
					{Name: "file", Type: plugin.Path, Local: true, Help: "operate on this file instead of the system one (a container's, a chroot's)"},
				},
				Run: runResolverSet,
			},
		},
	}
}

// dnsTypes are the record types net.dns knows how to ask for. "auto" is not
// listed: it expands to a set, chosen from the shape of the query.
var dnsTypes = []string{"A", "AAAA", "CNAME", "MX", "NS", "TXT", "PTR", "SRV", "SOA", "CAA"}

// serverFor is the server to ask for rtype records and a label naming it. The
// server is "" where none is named and the system's resolver answers: the hosts
// file and, on macOS, the resolvers of a VPN are part of what a program here gets
// for the name.
//
// A server that is named is asked itself, which is what makes "the record is wrong"
// distinguishable from "my resolver is stale". So is the first one this machine has
// for SOA and CAA, which the system's resolver has no way to be asked for, and for
// CNAME, which it answers with any name of the chain an alias leads to.
//
// auto stays with the system's resolver, its alias included: that is the one that
// knows a name of the hosts file or of a VPN, and the first nameserver would be
// told of such a name, to say that there is none.
func serverFor(sf plugin.Surface, named, rtype string) (server, label string, verr *view.Error) {
	switch {
	case named != "":
		server = dnsAddress(named)
		return server, server, nil
	case rtype != "SOA" && rtype != "CAA" && rtype != "CNAME":
		return "", "system", nil
	}
	server, err := firstNameserver()
	if err != nil {
		verr = view.Errorf("net.dns.noserver", "%s records are asked of this machine's first nameserver, and %v", rtype, err)
		if sf == plugin.SurfaceMCP {
			return "", "", verr.WithHint("which resolver answers is the operator's to change")
		}
		return "", "", verr.WithHint("name one in " + sf.InputName("resolver")).WithInput("resolver")
	}
	return server, server + ", this machine's first nameserver", nil
}

// firstNameserver is the first server this machine has, or why there is none.
func firstNameserver() (string, error) {
	own := readDNS()
	switch {
	case own.err != nil:
		return "", fmt.Errorf("%s could not be read: %s", resolvConf, errnoOf(own.err))
	case len(own.servers) == 0:
		return "", fmt.Errorf("%s has no nameserver in it", resolvConf)
	}
	return dnsAddress(own.servers[0]), nil
}

// autoTypes picks the records that answer "where does this point": a PTR for
// an address, the address records plus any alias for a name.
func autoTypes(name string) []string {
	if stdnet.ParseIP(name) != nil {
		return []string{"PTR"}
	}
	return []string{"A", "AAAA", "CNAME"}
}

// lookup asks for one record type and appends what it finds. Errors are
// returned rather than aggregated: a multi-type query tolerates misses (most
// names have no CNAME), a single-type query does not.
//
// This is the system's resolver and nothing else; a server asked for by its
// address is askServer's.
//
// CNAME is asked of it for auto only, and what it gives is not that record: the
// end of the chain, or a step on the way there, and for a name of the hosts file
// the first one on its line. So the row says what is known, that the name is an
// alias of that one.
func lookup(ctx context.Context, r *stdnet.Resolver, rtype, name string, add func(string, string)) error {
	switch rtype {
	case "A", "AAAA":
		network := "ip4"
		if rtype == "AAAA" {
			network = "ip6"
		}
		ips, err := r.LookupIP(ctx, network, name)
		for _, ip := range ips {
			add(rtype, ip.String())
		}
		return err
	case "CNAME":
		cname, err := r.LookupCNAME(ctx, name)
		// A name with no alias resolves to itself; that is not a CNAME.
		if err == nil && !strings.EqualFold(strings.TrimSuffix(cname, "."), strings.TrimSuffix(name, ".")) {
			add("alias of", cname)
		}
		return err
	case "PTR":
		names, err := r.LookupAddr(ctx, name)
		for _, n := range names {
			add("PTR", n)
		}
		return err
	case "MX":
		mxs, err := r.LookupMX(ctx, name)
		for _, mx := range mxs {
			add("MX", fmt.Sprintf("%d %s", mx.Pref, mx.Host))
		}
		return err
	case "NS":
		nss, err := r.LookupNS(ctx, name)
		for _, ns := range nss {
			add("NS", ns.Host)
		}
		return err
	case "TXT":
		txts, err := r.LookupTXT(ctx, name)
		for _, txt := range txts {
			add("TXT", txt)
		}
		return err
	case "SRV":
		// The name is expected in _service._proto.domain form, which
		// LookupSRV accepts wholesale when service and proto are empty.
		_, srvs, err := r.LookupSRV(ctx, "", "", name)
		for _, s := range srvs {
			add("SRV", fmt.Sprintf("%d %d %d %s", s.Priority, s.Weight, s.Port, s.Target))
		}
		return err
	}
	return fmt.Errorf("the system's resolver cannot be asked for %s records", rtype)
}

// isNotFound reports that the resolver answered and the answer was "no such
// name" — as opposed to every other error, which means it did not answer.
func isNotFound(err error) bool {
	var d *stdnet.DNSError
	return errors.As(err, &d) && d.IsNotFound
}

// anotherQuestion is what a name with no records is asked next, named the way
// sf, the surface asking, gives it: another record type, or another resolver.
// The resolver is Local, so no agent's schema has it, and over MCP it is the
// operator's to change — a hint naming a server argument sent the agent after
// one its tool does not take.
func anotherQuestion(sf plugin.Surface) string {
	hint := "try another record type in " + sf.InputName("type") + " (" + strings.Join(dnsTypes, ", ") + ")"
	if sf == plugin.SurfaceMCP {
		return hint + " — which resolver answers is the operator's to change"
	}
	return hint + ", or another resolver in " + sf.InputName("resolver")
}

// anotherResolver is what a lookup that failed leaves to try. asked is the resolver the
// call named, "" for this machine's own.
func anotherResolver(sf plugin.Surface, asked string) string {
	const unknown = "the lookup failed, so whether the name has records is not known — "
	switch {
	case sf == plugin.SurfaceMCP:
		return unknown + "which resolver answers is the operator's to change"
	case asked == "":
		return unknown + sf.CapabilityName("net.resolver.list") + " shows what this machine asks, and " +
			sf.InputName("resolver") + " asks another"
	}
	return unknown + "name another resolver in " + sf.InputName("resolver") + ", or leave it out for this machine's own"
}

// noRecords is what is said of a name nothing was found for, where a server was
// asked and what it said is in missed, an answer for each of types.
//
// **That there is no such name and that it has no such record are two answers**: the
// first is a name mistyped, not published yet or gone, the second is one that is
// there and lacks a record. They have a code each, so that a script waiting for a
// record to be published can stop at a name nobody has. The system's resolver tells
// nobody which it was, and what is said for it claims neither.
func noRecords(sf plugin.Surface, name, server string, types []string, missed []dnsAnswer) *view.Error {
	shown, records := textclean.Address(name), strings.Join(types, "/")+" records"
	if len(missed) == 0 {
		return view.Errorf("net.dns.norecords", "no %s for %s", records, shown).WithHint(anotherQuestion(sf))
	}
	another := "name another resolver in " + sf.InputName("resolver")
	if sf == plugin.SurfaceMCP {
		another = "ask the operator for another resolver, which is theirs to choose"
	}
	if stdnet.ParseIP(name) != nil {
		// What does not exist is the name its record would be under.
		return view.Errorf("net.dns.norecords", "%s has no PTR record, says %s", shown, server).WithHint(another)
	}
	// Any one of the answers that knows the name says that it exists.
	said := missed[0]
	if i := slices.IndexFunc(missed, func(a dnsAnswer) bool { return !a.gone || a.alias != "" }); i >= 0 {
		said = missed[i]
	}
	var what string
	switch {
	case said.gone && said.alias == "":
		return view.Errorf("net.dns.nxdomain", "%s does not exist, says %s", shown, server).
			WithHint("check the spelling, or " + another).WithInput("name")
	case said.gone:
		what = "is an alias of " + said.alias + ", which does not exist"
	case said.alias != "":
		// Not that the other name has none: a server that follows no alias out of
		// its own zones stops at one.
		what = "is an alias of " + said.alias + ", and " + server + " gives no " + records + " for that"
	default:
		// Said by it, because it can be wrong: a zone signed as it is asked may
		// answer for a name it does not have as for one it does (RFC 9824).
		what = "exists and has no " + records + ", says " + server
	}
	return view.Errorf("net.dns.norecords", "%s %s", shown, what).WithHint(anotherQuestion(sf))
}

func runDNS(ctx context.Context, req plugin.Request) (view.View, error) {
	// Refused, not trimmed. The name is this capability's record, and the
	// gate judged it as the call spelled it: " example.com" is not the record
	// a grant on example.com covers, nor the one a person approving it read,
	// and trimming it here asked the resolver about a name nobody allowed. No
	// name or address has white space around it, so there is nothing a
	// caller could have meant that this refuses.
	name := req.String("name")
	if name != strings.TrimSpace(name) {
		return nil, view.Errorf("net.dns.badname", "%q has white space around it, which no name or address has", textclean.Address(name)).
			WithHint("give the name as it is written, with nothing around it").WithInput("name")
	}
	rtype := strings.ToUpper(strings.TrimSpace(req.String("type")))
	if rtype == "" {
		rtype = "AUTO"
	}
	if timeout := req.Duration("timeout"); timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = noanswer.WithTimeout(ctx, timeout)
		defer cancel()
	}
	auto := rtype == "AUTO"
	if !auto && !slices.Contains(dnsTypes, rtype) {
		return nil, view.Errorf("net.dns.badtype", "unsupported record type %q", rtype).
			WithHint("use auto, " + strings.Join(dnsTypes, ", ")).WithInput("type")
	}
	types := []string{rtype}
	if auto {
		types = autoTypes(name)
	}
	sf, named := req.Surface(), req.String("resolver")
	server, label, verr := serverFor(sf, named, rtype)
	if verr != nil {
		return nil, verr
	}
	var question dnsmessage.Name
	if server != "" {
		if question, verr = questionFor(sf, name, types[0]); verr != nil {
			return nil, verr
		}
	}

	t := view.Table{Columns: []view.Column{{Name: "Type"}, {Name: "Value"}}}
	if server != "" {
		// Only a server that is asked itself gives one: the system's resolver
		// keeps it to itself.
		t.Columns = append(t.Columns, view.Column{Name: "TTL", Kind: view.KindDuration, Priority: 1})
	}

	start := time.Now()
	failures := map[string]error{}
	var missed []dnsAnswer
	for _, rt := range types {
		var err error
		if server == "" {
			err = lookup(ctx, &stdnet.Resolver{}, rt, name, func(rtype, value string) { t.Add(view.PlainRow(rtype, value)...) })
		} else {
			var got dnsAnswer
			if got, err = askServer(ctx, server, question, rt); err != nil {
				err = failedAt(server, name, err)
			} else if len(got.records) == 0 {
				missed = append(missed, got)
			}
			for _, r := range got.records {
				t.Add(view.Plain(rt), view.Plain(r.value), view.Duration(format.FormatDuration(r.ttl), r.ttl))
			}
		}
		if err != nil {
			failures[rt] = noanswer.Cause(ctx, name, err)
		}
	}
	elapsed := time.Since(start)

	// Nothing came back, and whether that is an answer or a failure to get one
	// is the whole difference between "this name has no AAAA record" and "this
	// machine could not ask". Reported as the first, the second is a
	// diagnostic tool saying a name does not resolve when it never found out
	// — measured in a `--network none` container, where `net dns example.com`
	// answered "no A/AAAA/CNAME records for example.com".
	//
	// `auto` used to suppress the error entirely, on reasoning that holds for
	// a partial miss and not for this one: with no rows at all, a type that
	// failed is one whose records nobody knows of, and it is enough for one of
	// them to have failed, whichever came last. A name that genuinely does not
	// exist is not a failure: it really has no records — that is an answer, and
	// the resolver gave it.
	if len(t.Rows) == 0 {
		for _, rt := range types {
			if err := failures[rt]; err != nil && !isNotFound(err) {
				return nil, view.Errorf("net.dns.failed", "resolving %s %s: %s",
					strings.Join(types, "/"), textclean.Address(name), lookedUp(name, err)).
					WithHint(anotherResolver(sf, named))
			}
		}
		return nil, noRecords(sf, name, server, types, missed)
	}
	// **One type answering does not make another type's failure stop
	// mattering.** Reaching the line above means something resolved, and
	// until now that was the end of it: a real failure on one of the other
	// types — a timeout, a SERVFAIL, the shared deadline expiring mid-query
	// — lived in lastErr, which is read only when nothing came back at all.
	// So a name whose A record resolved while its AAAA lookup failed
	// produced a clean table of A records, on the one tool somebody reaches
	// for *because* resolution is behaving oddly.
	//
	// Appended after the empty check, so the "every type failed" path above
	// still reports an error rather than a table of apologies.
	answers := len(t.Rows)
	for _, row := range dnsFailureRows(failures, types) {
		// Padded to the columns there are: what failed has no TTL.
		t.Add(view.PlainRow(append(row, make([]string, len(t.Columns)-len(row))...)...)...)
	}
	t.Total = len(t.Rows)
	if !req.Bool("detail") {
		return t, nil
	}
	pairs := []view.Pair{{Key: "name", Value: name}}
	if sent := question.String(); server != "" && strings.TrimSuffix(sent, ".") != strings.TrimSuffix(name, ".") {
		// An address and a name beyond ASCII are asked for under another name.
		pairs = append(pairs, view.Pair{Key: "asked as", Value: sent})
	}
	pairs = append(pairs,
		view.Pair{Key: "type", Value: strings.Join(types, ", ")},
		view.Pair{Key: "resolver", Value: label},
		view.Pair{Key: "elapsed", Value: elapsed.Round(time.Millisecond).String()},
		view.Pair{Key: "records", Value: strconv.Itoa(answers)})
	return view.Sections{Items: []view.Section{
		{ID: "query", Title: "query", View: view.KeyValue{Pairs: pairs}},
		{ID: "answers", Title: "answers", View: t},
	}}, nil
}

// dnsFailureRows is what the types that could not be asked contribute to the
// answer table.
//
// A miss is not a failure and gets no row: asking broadly means asking for
// records that are not there, and a name with no AAAA record really has no
// AAAA record — the resolver answered. isNotFound is what tells that apart
// from never having found out.
//
// Its own function, in the order the query asked, so the decision is
// testable without a resolver that fails on demand — the same reason
// activitySQL is split out in plugins/pg.
func dnsFailureRows(failures map[string]error, types []string) [][]string {
	var out [][]string
	for _, rt := range types {
		if err := failures[rt]; err != nil && !isNotFound(err) {
			out = append(out, []string{rt, "lookup failed — " + err.Error()})
		}
	}
	return out
}

// maxScanPorts bounds what one call may ask for.
//
// `--ports 1-65535` is seven bytes. It bought 65,535 goroutines and ~180 MiB
// before the first dial — and a grant authorizes a host, not a ports value,
// so even a caller already holding one for this host can still pass an
// unbounded --ports spec (and the CLI/TUI are never gated at all), so that
// was an agent allocating a sixth of a gigabyte per call inside the process
// that enforces every grant for every other tool the agent has open.
//
// The cap is not redundant with the worker pool below, and it is the half that
// bounds the *unbounded* cost. The goroutine spike has a ceiling and drains on
// its own; parsePorts' expansion has neither. It runs on the calling goroutine
// and takes no context, so there is nothing for a client cancellation, a
// closed stdio pipe or a killed session to interrupt — measured at ~55µs per
// argument byte, which makes a 1 MB `ports` value roughly a minute of
// uninterruptible single-threaded work, and 10 MB about nine. The dedup map
// keeps resident memory flat at 65,535 entries throughout, so every
// memory-shaped guard is blind to it.
//
// A sweep wider than this is nmap's job, not a diagnostics tile's.
const maxScanPorts = 4096

// portScanWorkers is how many dials are in flight at once — the number the
// old semaphore claimed to enforce and now actually does.
const portScanWorkers = 64

// errTooManyPorts is a sentinel rather than a plain message because the two
// refusals need different hints. `net.port.badspec` says "example: --ports
// 22,80,8000-8010", which is exactly the advice somebody who asked for 1-65535
// does not need — it tells them to do the thing that was just refused.
var errTooManyPorts = fmt.Errorf("more than %d ports requested", maxScanPorts)

// lookupPortHost is how net.port resolves the host it scans, a var so a test
// can answer for a name without a resolver.
var lookupPortHost = stdnet.DefaultResolver.LookupIPAddr

// portLookupTimeout is the floor of the one lookup a scan makes, the default
// net.dns gives a query. A port's timeout is for the port; a resolver on the
// far side of a VPN can take longer than two seconds for a first answer, and
// the scan it held up is as good once it has one.
const portLookupTimeout = 5 * time.Second

// parsePorts expands "22,80,8000-8010" into a sorted port list.
func parsePorts(spec string) ([]int, error) {
	seen := map[int]bool{}
	// Counted before expanding rather than checked afterwards, which is what
	// makes it a bound on the CPU and not only on the result: `len(seen)` is
	// deduplicated, so "1-65535,1-65535,…" costs 65,535 map writes per
	// repeated part while the count never moves.
	expanded := 0
	for _, part := range strings.Split(spec, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		lo, hi, found := strings.Cut(part, "-")
		start, err := strconv.Atoi(strings.TrimSpace(lo))
		if err != nil {
			return nil, fmt.Errorf("invalid port %q", part)
		}
		end := start
		if found {
			if end, err = strconv.Atoi(strings.TrimSpace(hi)); err != nil {
				return nil, fmt.Errorf("invalid range %q", part)
			}
		}
		// Two different mistakes, two sentences. "Out of bounds" for a range
		// typed high to low (`8010-8000`) sent the reader to check numbers
		// that are all valid ports.
		switch {
		case end < start:
			return nil, fmt.Errorf("port range %q runs backwards — write it low-high", part)
		case start < 1 || end > 65535:
			return nil, fmt.Errorf("%q is not within the ports 1 to 65535", part)
		}
		expanded += end - start + 1
		if expanded > maxScanPorts {
			return nil, errTooManyPorts
		}
		for p := start; p <= end; p++ {
			seen[p] = true
		}
	}
	ports := make([]int, 0, len(seen))
	for p := range seen {
		ports = append(ports, p)
	}
	sort.Ints(ports)
	return ports, nil
}

func runPort(ctx context.Context, req plugin.Request) (view.View, error) {
	host, verr := hostIn(req, "ports")
	if verr != nil {
		return nil, verr
	}
	ports, err := parsePorts(req.String("ports"))
	if errors.Is(err, errTooManyPorts) {
		return nil, view.Errorf("net.port.toomany", "%v", err).
			WithHint(fmt.Sprintf("scan up to %d ports at a time — this is a diagnostic, and a "+
				"full sweep is nmap's job", maxScanPorts)).WithInput("ports")
	}
	if err != nil {
		return nil, view.Errorf("net.port.badspec", "%v", err).
			WithHint(req.Surface().InputName("ports") + " takes a list such as 22,80,8000-8010").WithInput("ports")
	}
	if len(ports) == 0 {
		return nil, view.Errorf("net.port.empty", "no ports to scan").WithInput("ports")
	}
	timeout := req.Duration("timeout")

	// **One lookup for the scan, before any port is tried.** Each port's dial
	// looked the name up again, inside that port's timeout: up to 4096 queries
	// for one call, the ports of a round-robin name tried at whichever address
	// each lookup gave, and a resolver slow to answer the first query failed
	// the first wave of ports in the lookup while later ones were answered from
	// its cache. Those ports read "closed", next to rows that showed the name
	// resolved, and a lookup that failed is no answer from a port. Resolved
	// once, a name that does not resolve is refused as one, and every row is
	// the answer of the addresses it gave.
	lctx, cancel := noanswer.WithTimeout(ctx, max(timeout, portLookupTimeout))
	ips, err := lookupPortHost(lctx, host)
	err = noanswer.Cause(lctx, host, err)
	cancel()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil || len(ips) == 0 {
		return nil, namingHost(resolveFailed("net.port.resolve", req.Surface(), host, err), err)
	}

	results := make([]portAnswer, len(ports))
	// A worker pool, not a goroutine per port that then queues on a semaphore.
	// The old shape spawned every goroutine first and made them wait, so the
	// bound applied to the concurrent *dials* and the fan-out was the port
	// count — and the comment beside it said "bounded concurrency", which is
	// the bound it did not provide. Against a filtered host the parked
	// goroutines do not retire until they get through, so the memory was held
	// for the whole scan rather than spiked and released.
	//
	// Feeding the channel under a ctx select also means a cancelled scan stops
	// at the current batch instead of walking the rest of the list to hand
	// each remaining port an already-dead context.
	jobs := make(chan int)
	var wg sync.WaitGroup
	for range min(portScanWorkers, len(ports)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range jobs {
				// Written by index, so the rows keep the caller's port order
				// without a sort and without a lock.
				results[i] = scanDialer.answers(ctx, ips, ports[i], timeout)
			}
		}()
	}
feed:
	for i := range ports {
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

	t := view.Table{Columns: []view.Column{
		{Name: "Port", Kind: view.KindNumber},
		{Name: "State", Kind: view.KindStatus},
	}}
	untried := 0
	var why error
	for i, r := range results {
		if r.state == portUntried {
			untried++
			if why == nil {
				why = r.why
			}
		}
		t.Add(view.Count(ports[i]), view.Plain(portWords[r.state]))
	}
	switch {
	case untried == len(ports):
		return nil, view.Errorf("net.port.unreachable", "no port of %s could be tried: %s", textclean.Address(host), errnoOf(why)).
			WithHint("the connections failed before any port could answer — " +
				req.Surface().CapabilityName("net.overview") + " shows the route this machine has")
	case untried > 0:
		t.Warnings = append(t.Warnings, view.Error{Code: "net.port.unreachable", Advisory: true,
			Message: fmt.Sprintf("%s could not be tried: %s", format.CountOf(untried, "port"), errnoOf(why)),
			Hint:    "a firewall that answers in the host's place reads this way, and so does a host of this network that is down"})
	}
	t.Total = len(t.Rows)
	return t, nil
}

// portState is what a scan knows of one port, in the order that decides between
// the addresses of a host: the most any of them said is the port's.
//
// **A refusal and a silence are two answers.** A host that is there and has
// nothing on the port refuses at once; a firewall that drops the packet, or a
// host that is not there, says nothing. One word stood for both, `closed`, and
// they are what a scan is run to tell apart: the service is down, or something
// is between.
type portState int

const (
	// portUntried is a dial that failed before the port could answer: no route,
	// a router or a firewall answering that the host cannot be reached, no
	// local port left to dial from.
	portUntried portState = iota
	portSilent
	portClosed
	portOpen
)

var portWords = map[portState]string{
	portUntried: "unreachable",
	portSilent:  "no answer",
	portClosed:  "closed",
	portOpen:    "open",
}

// portAnswer is a port's state, and why it was not tried where it was not.
type portAnswer struct {
	state portState
	why   error
}

// or is the answer that says more, a's where they say as much: the first
// address's reason is the one a dial by name would have given. The zero answer,
// of no address yet, gives way to any.
func (a portAnswer) or(b portAnswer) portAnswer {
	if b.state > a.state || a.state == portUntried && a.why == nil {
		return b
	}
	return a
}

// answerOf is what a dial that failed with err, or did not, says of the port.
func answerOf(err error) portAnswer {
	switch {
	case err == nil:
		return portAnswer{state: portOpen}
	case errors.Is(err, syscall.ECONNREFUSED):
		return portAnswer{state: portClosed}
	case noanswer.Is(err):
		return portAnswer{state: portSilent}
	}
	return portAnswer{state: portUntried, why: err}
}

// errnoOf is a failed dial in the system's own words, without the address and
// the call around them, which the sentence it goes in has said already.
func errnoOf(err error) string {
	var errno syscall.Errno
	if errors.As(err, &errno) {
		return errno.Error()
	}
	return err.Error()
}

// portDialer tries a port at the addresses its host resolved to the way
// net.Dialer tries the addresses of a name it resolves itself, which is how
// every port was dialled before a scan looked its host up once. A Dialer
// cannot be handed addresses, only a name it would resolve again, so the two
// of its rules that decide whether a port reads open are kept here, unchanged.
//
// **Each address gets at least two seconds while the timeout lasts.** The
// timeout is shared among the addresses not yet tried, and a share under two
// seconds is raised to two, or to all that is left, so the first addresses
// take time from the last. An even split with no floor would give each of a
// name's four addresses 250ms of net.port's 1s minimum, and an
// intercontinental round trip, or a first SYN lost and resent after a second,
// would read "no answer" on a port that a dial by name reads open with the
// whole second.
//
// **The other address family is raced, 300ms after the first began or as soon
// as it has failed.** Tried in turn, a name whose IPv6 route drops packets
// would spend the whole timeout on its AAAA address and never try its IPv4
// one: the port would read "no answer" where a dial by name reads it open.
//
// dial, now and fallbackDelay are fields so a test can stand in for the
// network and the clock, and see the deadline each address is given.
type portDialer struct {
	dial          func(ctx context.Context, network, address string) (stdnet.Conn, error)
	now           func() time.Time
	fallbackDelay time.Duration
}

// scanDialer is the portDialer net.port dials with, on net.Dialer's values.
var scanDialer = portDialer{
	dial:          new(stdnet.Dialer).DialContext,
	now:           time.Now,
	fallbackDelay: 300 * time.Millisecond,
}

// minAddressShare is the least of a port's timeout one address is given while
// that much is left: net.Dialer's own floor.
const minAddressShare = 2 * time.Second

// answers is what port says at ips within timeout: open where any of them
// accepts a connection, and otherwise the most that any of them said. ips are in
// the order the resolver gave them, which puts the family it prefers first.
func (d portDialer) answers(ctx context.Context, ips []stdnet.IPAddr, port int, timeout time.Duration) portAnswer {
	ctx, cancel := context.WithDeadline(ctx, d.now().Add(timeout))
	// Cancelled on return, which also stops a racer still dialling: its
	// result goes to a channel with room for it that nobody reads.
	defer cancel()
	// The sooner of the port's deadline and the caller's, since what is
	// shared out is the time the call has left, as the dialler shares it.
	deadline, _ := ctx.Deadline()
	var primaries, fallbacks []stdnet.IPAddr
	for _, ip := range ips {
		if (ip.IP.To4() != nil) == (ips[0].IP.To4() != nil) {
			primaries = append(primaries, ip)
		} else {
			fallbacks = append(fallbacks, ip)
		}
	}
	if len(fallbacks) == 0 {
		return d.inTurn(ctx, deadline, primaries, port)
	}
	type outcome struct {
		primary bool
		said    portAnswer
	}
	results := make(chan outcome, 2)
	race := func(family []stdnet.IPAddr, primary bool) {
		results <- outcome{primary: primary, said: d.inTurn(ctx, deadline, family, port)}
	}
	go race(primaries, true)
	fallback := time.NewTimer(d.fallbackDelay)
	defer fallback.Stop()
	failed := 0
	var most portAnswer
	for {
		select {
		case <-fallback.C:
			go race(fallbacks, false)
		case r := <-results:
			most = most.or(r.said)
			if most.state == portOpen {
				return most
			}
			if failed++; failed == 2 {
				return most
			}
			// Stop reports that the other family had not begun: the first
			// failed inside its 300ms, and the other need not wait out the
			// rest of them.
			if r.primary && fallback.Stop() {
				fallback.Reset(0)
			}
		}
	}
}

// inTurn tries port at each of ips in order until one accepts, each given its
// share of what is left until deadline. An address there was no time left for
// said nothing.
func (d portDialer) inTurn(ctx context.Context, deadline time.Time, ips []stdnet.IPAddr, port int) portAnswer {
	var most portAnswer
	for i, ip := range ips {
		if ctx.Err() != nil {
			return most.or(portAnswer{state: portSilent})
		}
		until, ok := addressDeadline(d.now(), deadline, len(ips)-i)
		if !ok {
			return most.or(portAnswer{state: portSilent})
		}
		actx, cancel := context.WithDeadline(ctx, until)
		conn, err := d.dial(actx, "tcp", stdnet.JoinHostPort(ip.String(), strconv.Itoa(port)))
		cancel()
		if err == nil {
			_ = conn.Close()
		}
		if most = most.or(answerOf(err)); most.state == portOpen {
			return most
		}
	}
	return most
}

// addressDeadline is when the next of remaining addresses must have answered
// by, at now with deadline for them all: an even share of what is left, raised
// to minAddressShare or to all of it, as net.Dialer's partialDeadline gives
// it. ok is false when nothing is left.
func addressDeadline(now, deadline time.Time, remaining int) (until time.Time, ok bool) {
	left := deadline.Sub(now)
	if left <= 0 {
		return time.Time{}, false
	}
	share := left / time.Duration(remaining)
	if share < minAddressShare {
		share = min(left, minAddressShare)
	}
	return now.Add(share), true
}

// runOverview assembles the local network overview. Everything is read from the
// host itself; nothing leaves the machine (this backs an auto-refreshing
// dashboard tile, which must never phone home).
func runOverview(ctx context.Context, req plugin.Request) (view.View, error) {
	if req.Bool("detail") {
		return detailedOverview(ctx, req), nil
	}
	return readNetFacts(ctx, req).page(compact.Tile(req)), nil
}

// ifacesFact is the interfaces of this machine as the report says them, read
// once and kept apart from the words, as netFacts is.
type ifacesFact struct {
	list []ifaceFact
	err  error
}

// ifaceFact is one interface, its addresses, and what it has carried since it
// came up: nil where the system gave no counters for it, which is not the same
// as nothing carried.
type ifaceFact struct {
	in       stdnet.Interface
	addrs    []stdnet.Addr
	addrErr  error
	counters *gnet.IOCountersStat
}

func (f ifaceFact) up() bool { return f.in.Flags&stdnet.FlagUp != 0 }

func (f ifaceFact) carried() bool {
	return f.counters != nil && (f.counters.BytesRecv > 0 || f.counters.BytesSent > 0)
}

// idle reports an interface that is up and that the system says has no address
// and has carried nothing. One whose addresses or counters could not be read is
// not known to have none.
func (f ifaceFact) idle() bool {
	return f.up() && f.addrErr == nil && len(f.addrs) == 0 && f.counters != nil && !f.carried()
}

func readIfaces(ctx context.Context) ifacesFact {
	ifs, err := stdnet.Interfaces()
	if err != nil {
		return ifacesFact{err: err}
	}
	counters := map[string]*gnet.IOCountersStat{}
	if stats, err := gnet.IOCountersWithContext(ctx, true); err == nil {
		for _, s := range stats {
			counters[s.Name] = &s
		}
	}
	f := ifacesFact{list: make([]ifaceFact, 0, len(ifs))}
	for _, in := range ifs {
		addrs, err := in.Addrs()
		f.list = append(f.list, ifaceFact{in: in, addrs: addrs, addrErr: err, counters: counters[in.Name]})
	}
	return f
}

// lines are the active non-loopback interfaces with their addresses, IPv4 first,
// capped so VPN/tunnel clutter cannot flood the view.
func (f ifacesFact) lines() []view.Pair {
	if f.err != nil {
		return []view.Pair{couldNotRead("interfaces", f.err, false).line()}
	}
	var pairs []view.Pair
	for _, i := range f.list {
		if !i.up() || i.in.Flags&stdnet.FlagLoopback != 0 {
			continue
		}
		var v4, v6 []string
		for _, a := range i.addrs {
			ipn, ok := a.(*stdnet.IPNet)
			if !ok || ipn.IP.IsLinkLocalUnicast() {
				continue
			}
			if ip4 := ipn.IP.To4(); ip4 != nil {
				v4 = append(v4, ip4.String())
			} else {
				v6 = append(v6, ipn.IP.String())
			}
		}
		vals := append(v4, v6...)
		if len(vals) == 0 {
			continue
		}
		if len(vals) > 2 {
			vals = vals[:2]
		}
		pairs = append(pairs, row{key: i.in.Name, value: strings.Join(vals, " · ")}.line())
		if len(pairs) == 4 {
			break
		}
	}
	if len(pairs) == 0 {
		return []view.Pair{row{key: "interfaces", value: "none active"}.line()}
	}
	return pairs
}

// proxyEnvVars in the order net/http consults them; both cases are honored, and the
// capitals go before the other where the two hold something else.
var proxyEnvVars = []string{"https_proxy", "http_proxy", "all_proxy", "no_proxy"}

func proxySummary() string {
	var parts []string
	for _, name := range proxyEnvVars {
		v := cmp.Or(os.Getenv(strings.ToUpper(name)), os.Getenv(name))
		if v == "" {
			continue
		}
		if name != "no_proxy" {
			v = textclean.Userinfo(v)
		}
		parts = append(parts, name+"="+v)
	}
	if len(parts) == 0 {
		return "none"
	}
	return strings.Join(parts, " · ")
}

// throughputKey names the row for what it counts, which is not every interface
// (see countedInterfaces).
const throughputKey = "throughput (excluding loopback)"

// ratesOf is the per-second growth of the counters of the interfaces keep
// accepts, summed. An interface that is not in the first reading has nothing to
// be compared with, and a counter that went backwards was reset and reads as
// nothing.
func ratesOf(before, after []gnet.IOCountersStat, window time.Duration, keep func(string) bool) (rx, tx uint64) {
	then := make(map[string]gnet.IOCountersStat, len(before))
	for _, s := range before {
		then[s.Name] = s
	}
	grown := func(now, was uint64) uint64 {
		if now < was {
			return 0
		}
		return now - was
	}
	var recv, sent uint64
	for _, s := range after {
		was, ok := then[s.Name]
		if !ok || !keep(s.Name) {
			continue
		}
		recv += grown(s.BytesRecv, was.BytesRecv)
		sent += grown(s.BytesSent, was.BytesSent)
	}
	return uint64(float64(recv) / window.Seconds()), uint64(float64(sent) / window.Seconds())
}

// countedIn is which interfaces' counters are traffic on the network. The
// loopback is not: a copy to 127.0.0.1 is the machine talking to itself, and
// summed with the rest it read as 20 MiB/s of network. Nor, on Linux, is the
// plumbing of a container host (containerPlumbing).
func countedIn(ifs []stdnet.Interface) func(name string) bool {
	left := map[string]bool{}
	for _, in := range ifs {
		if in.Flags&stdnet.FlagLoopback != 0 || containerPlumbing(in.Name) {
			left[in.Name] = true
		}
	}
	return func(name string) bool { return !left[name] }
}

// containerPlumbing reports whether an interface is a bridge or one end of a
// veth pair, which is what Linux says in /sys/class/net/<name>: a directory
// named bridge for the first, DEVTYPE=veth in the uevent file for the second.
// A container host is full of them, and what crosses them is counted again on
// the interface that leaves the machine. Where there is no such directory, as
// on macOS, nothing is.
func containerPlumbing(name string) bool {
	if strings.ContainsRune(name, '/') {
		return false
	}
	dir := filepath.Join(sysClassNet, name)
	if info, err := os.Stat(filepath.Join(dir, "bridge")); err == nil && info.IsDir() {
		return true
	}
	uevent, err := os.ReadFile(filepath.Join(dir, "uevent"))
	return err == nil && strings.Contains("\n"+string(uevent), "\nDEVTYPE=veth\n")
}

// detailedOverview is the full-page network report of this machine.
func detailedOverview(ctx context.Context, req plugin.Request) view.View {
	return overviewPage(ctx, req, Plugin(), readNetFacts(ctx, req), readIfaces(ctx))
}

// overviewPage is the report of a machine with these facts, composed from parts:
// the same summary the tile shows, what net.listen lists, the interface detail
// tree, and the hosts-file table that net.hosts.list already produces. Reusing
// capabilities keeps one implementation per fact (pkg/view Sections).
//
// What this machine exposes comes before the interfaces, because it is what
// somebody can act on: a service bound to every address is a thing to know, and an
// interface's MTU is a thing to look up. It is on this page and not on the tile.
// Reading the sockets runs lsof on macOS, which a tile refreshed every few seconds
// cannot, and no line of a tile could say which of them is wrong (reachAll).
//
// Interfaces that cannot be listed are one section missing, and said to be: they
// used to be the whole page, the verdict that names a missing route with it.
func overviewPage(ctx context.Context, req plugin.Request, declared plugin.Plugin, f netFacts, ifs ifacesFact) view.View {
	p := plugin.NewPage(ctx, req)
	p.PutAs("summary", "summary", f.summary(ifs))
	p.AddAs("listen", "listening", declared.Capability("net.listen"), nil)
	if ifs.err != nil {
		p.Warn(view.Errorf("net.overview.interfaces", "listing interfaces: %v", ifs.err))
	} else {
		p.PutAs("interfaces", "interfaces", ifs.tree())
	}
	// The hosts file is local network truth: worth a section when non-empty.
	// Page.Run rather than AddAs precisely so a failure can be decided on
	// instead of dropping the section — and the failure was dropped anyway.
	// A hosts file that could not be read left the page one heading shorter,
	// which reads exactly like a machine whose hosts file has nothing in it,
	// on the page somebody opens to find out why a name resolves oddly.
	if v, err := p.Run(declared.Capability("net.hosts.list"), nil); err != nil {
		p.Warn(view.AsError(err, "net.hosts.unreadable"))
	} else if t, ok := v.(view.Table); ok && len(t.Rows) > 0 {
		p.PutAs("hosts", "hosts file", t)
	}
	return p.View()
}

// namedIdle is how many idle interfaces the line that stands for them names.
const namedIdle = 3

// idleLine is the interfaces that are up with neither an address nor traffic, in
// one line of the tree: ports with nothing plugged in and the ends of features
// nobody uses. A laptop has a dozen, and four lines of hardware for each hid the
// interface that is the network. A few names are enough to say what kind they are.
//
// An ordinary node, and not one a cut leaves (view.CutLabel): nothing went
// unread, and a program would be told the listing is partial.
func idleLine(names []string) view.Node {
	label := format.CountOf(len(names), "other")
	if rest := len(names) - namedIdle; rest > 0 {
		names = append(slices.Clone(names[:namedIdle]), fmt.Sprintf("%d more", rest))
	}
	return view.Node{Label: label, Detail: "up, no address or traffic: " + format.And(names)}
}

// tree details the interfaces: hardware, flags, addresses, counters. Those that
// are up and idle are one line, after the others.
func (f ifacesFact) tree() view.Tree {
	var roots, up, down []view.Node
	var idle []string
	addressed := map[string]bool{}
	for _, i := range f.list {
		in := i.in
		if i.idle() {
			idle = append(idle, in.Name)
			continue
		}
		node := view.Node{Label: in.Name}
		var kids []view.Node
		if in.HardwareAddr != nil {
			kids = append(kids, view.Node{Label: "mac", Detail: in.HardwareAddr.String()})
		}
		kids = append(kids, view.Node{Label: "mtu", Detail: strconv.Itoa(in.MTU)})
		kids = append(kids, view.Node{Label: "flags", Detail: in.Flags.String()})
		for _, a := range i.addrs {
			kids = append(kids, view.Node{Label: "addr", Detail: a.String()})
			addressed[in.Name] = true
		}
		if i.addrErr != nil {
			kids = append(kids, view.Node{Label: "addr", Detail: view.CouldNotRead(i.addrErr.Error())})
		}
		if c := i.counters; i.carried() {
			kids = append(kids, view.Node{Label: "traffic", Detail: fmt.Sprintf(
				"rx %s (%d pkts) · tx %s (%d pkts)",
				format.Bytes(c.BytesRecv), c.PacketsRecv, format.Bytes(c.BytesSent), c.PacketsSent)})
			if c.Errin+c.Errout+c.Dropin+c.Dropout > 0 {
				kids = append(kids, view.Node{Label: "errors", Detail: fmt.Sprintf(
					"in %d · out %d · dropped %d", c.Errin, c.Errout, c.Dropin+c.Dropout)})
			}
		}
		node.Children = kids
		if i.up() {
			node.Detail = "up"
			up = append(up, node)
		} else {
			node.Detail = "down"
			down = append(down, node)
		}
	}
	if count := len(up) + len(idle); count > 0 {
		// Interfaces that actually carry an address first — the rest are
		// hardware that happens to be up.
		sort.SliceStable(up, func(i, j int) bool {
			return addressed[up[i].Label] && !addressed[up[j].Label]
		})
		if len(idle) > 0 {
			up = append(up, idleLine(idle))
		}
		roots = append(roots, view.Node{Label: "interfaces", Detail: fmt.Sprintf("%d up", count), Children: up})
	}
	if len(down) > 0 {
		roots = append(roots, view.Node{Label: "inactive", Detail: fmt.Sprintf("%d down", len(down)), Children: down})
	}

	return view.Tree{Roots: roots}
}
