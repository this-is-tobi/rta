// Package audit is the built-in hardening toolbox: checks that grade
// something you run against a named security control, rather than just
// describing it.
//
// It is deliberately its own plugin and not a corner of net. The web check
// began there because it happens to speak HTTP, but "which TLS version did
// we negotiate" is not what it is for — the question is whether an
// application is safe to expose, and the answer belongs next to the other
// answers to that question, not next to traceroute and the hosts file. The
// namespace is the promise: `rta audit <thing>` is where hardening lives.
//
// Two rules keep the toolbox honest as it grows:
//
//   - It does not reimplement scanners. Nothing here crawls, fuzzes,
//     brute-forces or exploits. Each check is one interaction, read-only,
//     safe to point at production, and fast enough to run in a loop. When a
//     finding warrants a real scanner, this is what tells you to reach for
//     one — ZAP, Nikto and testssl.sh exist and are better at their jobs.
//   - Every finding cites its source. A grade with no reference is an
//     opinion; a grade carrying an OWASP Top 10 category and a MITRE CWE is
//     something the reader can look up and disagree with (see refs.go).
package audit

import (
	"context"

	"github.com/this-is-tobi/rta/builtin/internal/eolapi"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// Plugin returns the audit plugin declaration.
// Plugin takes the catalogue because one of its fixes is derived from it:
// the harness deny list names every plugin whose capabilities are all for
// the person at the terminal, and a list kept by hand went stale each
// time such a plugin was added.
//
// It takes the environment report for a different reason: the report reads
// state the command tree sets up at startup — which plugins loaded, which
// were withheld, what the config resolver could not honour — and lives
// beside that state in internal/app, which this package cannot import.
// Injected, it is one capability on every surface; wired here as a plain
// command it was on the CLI alone, and "why can't I run doctor from the
// TUI" had no answer better than "nobody had". nil is the surface that did
// not wire it, and the capability says so rather than reporting nothing.
func Plugin(catalog func() []plugin.Capability, report func(context.Context) view.View) plugin.Plugin {
	return plugin.Plugin{
		Name:    "audit",
		Summary: "Security hardening checks, each graded against a named OWASP/CWE control",
		Renamed: map[string]string{"warn-days": "warn-within"},
		Capabilities: []plugin.Capability{
			{
				ID:         "audit.web",
				Title:      "Web host",
				Summary:    "Audit a web host: TLS, certificate, headers, cookies, exposure",
				Safety:     plugin.Read,
				Idempotent: true,
				Detailed:   true,
				// **The same primitive http.get is gated for, under a
				// different name.** The lesson is that `Read` is the
				// class that costs nothing to reach — read capabilities go
				// onto every `rta mcp serve` with no grant
				// and read_only_hint: true — so a capability that fetches a
				// caller-chosen URL and returns what came back cannot be one.
				//
				// http.get carries NeedsGrant + Scope:"url" because the
				// response arrives in a model's context and because the
				// request itself is an outbound channel: everything after the
				// `?` is bytes an agent chose, delivered to a host an agent
				// chose. This performed exactly that request while http.get
				// was refused beside it — two blast radii wearing one name,
				// which is the shape that split net.probe and net.send
				// over.
				//
				// Scoped to the host rather than the URL: an audit is about a
				// host, and "this agent may audit staging.internal for the
				// next fifteen minutes" is the sentence an operator can
				// actually reason about.
				NeedsGrant: true,
				Scope:      "host",
				Refresh:    outwardAuditRefresh,
				Keep:       true,
				Description: "One HTTPS request, graded: TLS version and cipher, certificate validity, expiry and " +
					"signature algorithm, the security headers a host should send (HSTS, CSP checked for weak " +
					"directives like unsafe-inline, X-Frame-Options/frame-ancestors, cross-origin isolation), " +
					"CORS behavior (probed with an Origin no real browser would send, to catch blind " +
					"reflection), cookie flags, and the version/stack details a host should not leak. Every " +
					"finding cites an OWASP Top 10:2025 category and a MITRE CWE. With `detail`: one section " +
					"per area plus the cited references with lookup URLs. It only inspects the response the " +
					"host volunteers, plus the one Origin header the CORS probe adds.",
				Agent: "One HTTPS request to `host`, graded: TLS version and cipher, certificate validity and expiry, " +
					"the security headers it should send (HSTS, CSP, framing, cross-origin isolation), CORS " +
					"reflection, cookie flags and leaked version details. Every finding cites an OWASP Top 10:2025 " +
					"category and a MITRE CWE. `detail` adds a section per area and the references. Only the " +
					"response the host volunteers is inspected.",
				Inputs: []plugin.Field{
					{Name: "host", Type: plugin.String, Positional: true, Required: true, Help: "host or URL to audit"},
					{Name: "timeout", Type: plugin.Duration, Config: "web.timeout", Default: "15s", Min: "1s", Max: "5m", Help: "request timeout"},
				},
				Run: runWeb,
			},
			{
				ID:         "audit.mail",
				Title:      "Email authentication",
				Summary:    "Audit a domain's email authentication: SPF, DKIM, DMARC, MTA-STS",
				Safety:     plugin.Read,
				Idempotent: true,
				Detailed:   true,
				// Same reasoning as audit.web, three lines above: a caller-
				// chosen domain drives a handful of DNS lookups whose
				// answers — a DKIM TXT record at a caller-chosen selector
				// included — return straight into an agent's context, on
				// the default MCP surface, with no consent. That is what
				// the grant and the scope are for. The selector does not
				// widen the query past <selector>._domainkey.<domain>: both
				// halves of the name are held to the same DNS label
				// grammar (mail.go's labelSeqRe), so no dot-play reaches a
				// name outside the domain. This comment used to say the
				// selector was "only trimmed", which was true once and
				// overstated the risk for as long as it survived the fix —
				// the answer landing in a model is the reason the grant
				// stays, and it needs no second one.
				NeedsGrant: true,
				Scope:      "domain",
				Refresh:    outwardAuditRefresh,
				Keep:       true,
				Description: "Answers \"can somebody send mail as this domain\" from the records the domain publishes: " +
					"SPF (present, singular, how it ends, how close to RFC 7208's ten-lookup limit), DMARC " +
					"(policy, rollout percentage, whether anything reports back), DKIM for a given selector, " +
					"MTA-STS and TLS-RPT (only the TXT record that advertises the policy is read, not the " +
					"policy file), and MX, including RFC 7505's null MX, a hardening measure rather than an " +
					"omission. A lookup that fails is a check that could not run, never a record that is " +
					"missing. Every finding cites an OWASP Top 10:2025 category and a MITRE CWE. With " +
					"`detail`: one section per area plus the cited references with lookup URLs. A handful of " +
					"lookups of names derived from the domain by rule, and nothing is enumerated, which is " +
					"why DKIM needs its selector.",
				Agent: "Answers \"can somebody send mail as this domain\" from the records it publishes: SPF (and how " +
					"close it is to the ten-lookup limit), DMARC policy and reporting, DKIM for the `selector` " +
					"you give (selectors are not enumerated), MTA-STS and TLS-RPT (the TXT record only) and MX, " +
					"a null MX included. Every finding cites an OWASP Top 10:2025 category and a MITRE CWE. " +
					"`detail` adds a section per area and the references.",
				Inputs: []plugin.Field{
					{Name: "domain", Type: plugin.String, Positional: true, Required: true, Help: "domain to audit"},
					{Name: "selector", Type: plugin.String, Help: "DKIM selector to check (the s= tag of a DKIM-Signature)"},
					{Name: "timeout", Type: plugin.Duration, Config: "mail.timeout", Default: "15s", Min: "1s", Max: "5m", Help: "lookup timeout"},
				},
				Run: runMail,
			},
			{
				ID:           "audit.deps",
				Title:        "Vulnerable packages",
				Summary:      "Check declared dependencies against the OSV vulnerability database",
				Safety:       plugin.Read,
				HostSpecific: true,
				Idempotent:   true,
				Detailed:     true,
				// It reads a path with a usable default and mutates nothing,
				// which is exactly the shape the dashboard fills itself with —
				// and it would send this project's dependency list to osv.dev
				// every time somebody opened the TUI.
				NoPreview: true,
				Refresh:   outwardAuditRefresh,
				Description: "Reads what a project already declares (go.mod, the JavaScript, Python, Rust, PHP and " +
					"Ruby lockfiles, or a CycloneDX/SPDX SBOM beside them) and asks osv.dev once about every " +
					"pinned dependency, reporting which are named in an advisory with its severity and the " +
					"versions that fix it, the records for one vulnerability collapsed onto it. Nothing is " +
					"resolved, built or crawled: reading a lockfile is not scanning, so whether your code " +
					"reaches the vulnerable function is for osv-scanner, trivy or grype. Components whose " +
					"ecosystem OSV does not recognise are counted and named rather than dropped. `offline` " +
					"inventories without asking anything; `recursive` walks a monorepo, skipping " +
					"node_modules, vendor and build output.",
				Agent: "Reads the lockfiles or SBOM under `path` (go.mod, JavaScript, Python, Rust, PHP and Ruby " +
					"lockfiles, CycloneDX, SPDX) and asks osv.dev about every pinned dependency: which are named " +
					"in an advisory, with its severity and the versions that fix it. It reads, it does not scan: " +
					"whether your code reaches the vulnerable function is for osv-scanner, trivy or grype. " +
					"Ecosystems OSV does not know are counted and named. `offline` inventories without asking " +
					"osv.dev; `recursive` walks a monorepo.",
				Inputs: []plugin.Field{
					{Name: "path", Type: plugin.Path, Positional: true, Default: ".",
						Help: pathHelp("directory holding the lockfile or SBOM, or the file itself")},
					{Name: "recursive", Type: plugin.Bool, Config: "recursive",
						Help: "walk subdirectories too, for a monorepo with a manifest per package"},
					{Name: "offline", Type: plugin.Bool, Config: "offline", Help: "inventory the dependencies without querying osv.dev"},
					{Name: "timeout", Type: plugin.Duration, Config: "deps.timeout", Default: "30s", Min: "1s", Max: "5m", Help: "query timeout"},
				},
				// A finding names a package, and the question it raises second is what
				// pulled that package in — which decides whether the fix is a version bump
				// in a file you own or somebody else's release. `w` rather than a letter
				// already spoken for, and the same word every package manager uses for it.
				// It asks about the project on screen and not the folder rta runs in:
				// `path` and `recursive` are inputs of both, so they go along with the key.
				//
				// Bound on the packages of the page and plain. The page is what the TUI
				// opens the audit on, and holds the inventory and the references beside
				// them, whose rows name no package; the plain one is for the single table
				// that is the whole answer anywhere else.
				Actions: []plugin.Action{
					{Key: "w", Label: "why", Target: "audit.why", Source: plugin.ActionRow},
					{Key: "w", Label: "why", Target: "audit.why", Source: plugin.ActionRow, Section: grpVulnerable.ID},
				},
				Run: runDeps,
			},
			{
				ID:           "audit.why",
				Summary:      "Trace one dependency back to what pulled it in",
				Safety:       plugin.Read,
				HostSpecific: true,
				Idempotent:   true,
				// Same argument as audit.deps: it reads a path with a usable
				// default and mutates nothing, which is the shape the dashboard
				// fills itself with — and a tile asking "why is lodash here"
				// about a project nobody named is a question with no subject.
				NoPreview: true,
				Description: "Answers the question an advisory raises second: did we ask for this, or did something " +
					"else pull it in, and if so what. Reads the same manifests as `audit.deps` and draws the " +
					"package at the root with everything that requires it beneath, up to the dependencies the " +
					"project asks for by name. Nothing is resolved, installed or fetched. go.mod marks a " +
					"require direct or indirect and stores no edges; the JavaScript lockfiles, Cargo, uv, " +
					"Poetry, composer, Gemfile.lock, pip-compile's `# via` annotations and a CycloneDX SBOM " +
					"carry the graph. Where the file does not say, this says so and hands over the package " +
					"manager's own command (`go mod why`, `pnpm why`, `cargo tree --invert`) with the package " +
					"already in it.",
				Agent: "Draws `package` at the root with everything that requires it beneath, up to the dependencies " +
					"the project names itself, so you can tell whether it was asked for or pulled in, and by what. " +
					"Reads the manifests `audit.deps` reads and resolves or fetches nothing. Where the file carries " +
					"no graph (go.mod only marks a require direct or indirect) it says so and hands over the " +
					"package manager's own command with the package filled in.",
				Inputs: []plugin.Field{
					{Name: "package", Type: plugin.String, Positional: true, Required: true,
						Help: "the package to trace, as the lockfile spells it"},
					{Name: "path", Type: plugin.Path, Default: ".",
						Help: pathHelp("directory holding the lockfile or SBOM, or the file itself")},
					{Name: "recursive", Type: plugin.Bool, Config: "recursive",
						Help: "walk subdirectories too, for a monorepo with a manifest per package"},
				},
				Run: runWhy,
			},
			{
				ID:         "audit.doctor",
				Title:      "Setup check",
				Summary:    "Check rta's environment and report actionable findings",
				Safety:     plugin.Read,
				Idempotent: true,
				Detailed:   true,
				// Not a tile: a report about paths, seals and trust redrawn
				// every few seconds is noise, and half its rows cost a probe.
				NoPreview: true,
				// It names where credentials and keys live, what can open the
				// store and which agent is attached — an inventory of the
				// machine's exposure, for the person whose machine it is.
				HumanOnly: true,
				Description: "The same report as `rta doctor`, as a capability so it is on every " +
					"surface at once: the TUI, `rta explain`, the dashboard's command list. Every " +
					"row is a check with a status and the sentence that says what to do about it — " +
					"where state and config live, whether the data directory is listable by other " +
					"accounts, which profile is switched on and what it still needs, the team " +
					"policy in force, the roles defined and the grants standing, locks, the guard, " +
					"how the store unlocks, what confinement actually applies on this machine, and " +
					"every plugin with its path, its digest and its trust, once it has been started to see " +
					"that it still runs. It reads and never writes.",
				Run: func(ctx context.Context, _ plugin.Request) (view.View, error) {
					if report == nil {
						return nil, view.Errorf("audit.doctor.unwired",
							"this surface did not wire the environment check").
							WithHint("`rta doctor` at a terminal reports the same thing")
					}
					return report(ctx), nil
				},
			},
			{
				ID:         "audit.clients",
				Title:      "AI clients",
				Summary:    "Audit the AI clients configured on this machine — tools, servers, credentials",
				Safety:     plugin.Read,
				Idempotent: true,
				Detailed:   true,
				// A dashboard tile that read every agent config on a timer
				// would be a tile listing where each of them keeps its
				// credential, redrawn every few seconds.
				NoPreview: true,
				HumanOnly: true,
				Description: "An agent's configuration decides more about a machine's exposure than " +
					"most of what this plugin grades, and nothing reads it. This does: which tools " +
					"the model may run, which MCP servers launch with it, whether any of them is " +
					"handed a credential in plain text — in its environment or its arguments or, for " +
					"one declared as a url to call rather than a binary to launch, in its headers or " +
					"that url — or the client's own settings hold one, in the variables it hands its " +
					"agent, a command, a header or a permission rule, whether a remote " +
					"one is reached over plain http, whether one is fetched from a registry at " +
					"launch rather than pinned, whether the files are readable by anybody else, whether " +
					"the instructions, commands and skills that the project you are in gives a client " +
					"are links that lead out of it or to a credential, and " +
					"whether the endpoint every prompt is sent to is the one you expect. " +
					"**It reads and never writes** — that file is what grants an agent access to " +
					"your secrets, and the change is yours to make. Credential *names* are reported " +
					"and values never are. It also states the boundary out loud: an agent that can " +
					"run commands can run rta directly, so rta bounds an agent without a shell and " +
					"is hygiene rather than containment for one with. Never an MCP tool, because the " +
					"subject of this audit is the agent asking. Cites A01:2025 Broken Access " +
					"Control and A02:2025 Security Misconfiguration. `fix` prints the exact edit " +
					"for each finding that has one — a chmod, a credential moved out of the file " +
					"carrying it, a pinned version, an https endpoint for one being called in " +
					"clear, a scoped shell allowlist, a deny list for rta's own authority-expanding " +
					"commands — and still writes nothing: the change stays yours to make.",
				Inputs: []plugin.Field{
					{Name: "fix", Type: plugin.Bool,
						Help: "print the exact edit for each finding that has one, instead of the grades"},
				},
				Run: func(ctx context.Context, req plugin.Request) (view.View, error) {
					return runClients(ctx, req, catalog)
				},
			},
			{
				ID:         "audit.kube.rbac",
				Title:      "Broad roles",
				Summary:    "Broad RBAC: cluster-admin bindings and wildcard rules",
				Safety:     plugin.Read,
				Idempotent: true,
				Detailed:   true,
				// **The five audit.kube.* checks cost a grant, for the reason
				// audit.web does.** They were free reads on the argument that
				// no input an agent sends can aim them: the context is Local,
				// so a remote caller is never offered it. True, and not the
				// question. They run kubectl against whichever context the
				// operator has current, which is a destination somebody chose
				// once and an agent never did, and what comes back — every
				// ClusterRoleBinding, every pod's security context and image,
				// every namespace's policy state — lands in a model's context.
				// A tool with a connection refuses a call that names no
				// profile, so that production is never reachable with no
				// grant at all; these reached the same cluster through the
				// kubeconfig instead of a profile, and nothing asked.
				//
				// Scoped to the namespace they already take, and not to a new
				// input: "audit payments for the next fifteen minutes" is a
				// sentence an operator can reason about, and a call naming no
				// namespace is the whole-cluster question, covered only by a
				// grant that names none. A person at the CLI or in the TUI is
				// unaffected, since grants gate agents.
				NeedsGrant: true,
				// Reaches a configured cluster the same way kube.pod.list
				// does, so it gets the same treatment: not on a dashboard
				// that redraws on a timer with no one having asked for it.
				NoPreview: true,
				Description: "Every ClusterRoleBinding to cluster-admin, and every Role/ClusterRole " +
					"rule using a wildcard verb, resource or apiGroup. cluster-admin bound to " +
					"system:authenticated or system:unauthenticated grades fail, the default " +
					"system:masters binding is info, anything else warns — sometimes a real operator's " +
					"binding, always worth reading. Cites CIS Kubernetes Benchmark 2.0.1 5.1.1 and " +
					"5.1.3.\n\nNarrowed to a " +
					"namespace it checks that namespace's Roles only. ClusterRoleBindings and ClusterRoles " +
					"belong to no namespace, so they are not examined at all — reported in the result " +
					"rather than left implied, since a scoped run that silently skipped the cluster-admin " +
					"check would read as a clean RBAC posture. RoleBindings are never read; the result says so.",
				Agent: "Every ClusterRoleBinding to cluster-admin and every Role or ClusterRole rule with a wildcard " +
					"verb, resource or apiGroup. cluster-admin bound to system:authenticated or " +
					"system:unauthenticated fails, the default system:masters binding is info, anything else warns. " +
					"Cites CIS Kubernetes Benchmark 2.0.1 5.1.1 and 5.1.3. A `namespace` checks that namespace's " +
					"Roles only: ClusterRoleBindings and ClusterRoles are not examined, and the result says so. " +
					"RoleBindings are never read.",
				Scope:   "namespace",
				Refresh: kubeAuditRefresh,
				Inputs:  []plugin.Field{namespaceField(), contextField()},
				Run:     runKubeRBAC,
			},
			{
				ID:         "audit.kube.podsecurity",
				Title:      "Pod security",
				Summary:    "Pods running privileged, in a host namespace, or with root not excluded",
				Safety:     plugin.Read,
				Idempotent: true,
				Detailed:   true,
				// Costs a grant for the reason audit.kube.rbac does, above.
				NeedsGrant: true,
				NoPreview:  true,
				Description: "Every pod cluster-wide, checked against three Pod Security Standards controls: a " +
					"privileged container (fail), hostNetwork/hostPID/hostIPC (fail), and whether anything in " +
					"the pod asserts non-root (warn), meaning that neither the pod nor any container sets " +
					"runAsNonRoot or a non-zero runAsUser. Init and ephemeral containers count as main ones. " +
					"The non-root check approximates Kubernetes' securityContext merge rather than simulating " +
					"it: a pod that asserts non-root at the pod level and never overrides it per container is " +
					"not flagged, while one relying only on an image's own non-root USER is. A namespace " +
					"narrows which pods are read, and a clean result says so, never that no pod in the " +
					"cluster is affected.",
				Agent: "Every pod cluster-wide against three Pod Security Standards controls: a privileged container " +
					"(fail), hostNetwork, hostPID or hostIPC (fail), and no assertion of non-root (warn), meaning " +
					"neither the pod nor any container sets runAsNonRoot or a non-zero runAsUser. Init and " +
					"ephemeral containers count. The non-root check approximates the securityContext merge: a pod " +
					"asserting it at pod level is not flagged, one relying on the image's own USER is. A " +
					"`namespace` narrows which pods are read.",
				Scope:   "namespace",
				Refresh: kubeAuditRefresh,
				Inputs:  []plugin.Field{namespaceField(), contextField()},
				Run:     runKubePodSecurity,
			},
			{
				ID:         "audit.kube.quotas",
				Title:      "Missing quotas",
				Summary:    "Namespaces with no ResourceQuota — unbounded resource consumption",
				Safety:     plugin.Read,
				Idempotent: true,
				Detailed:   true,
				// Costs a grant for the reason audit.kube.rbac does, above.
				NeedsGrant: true,
				NoPreview:  true,
				Description: "Every non-system namespace checked for at least one ResourceQuota. CIS " +
					"Kubernetes Benchmark has no numbered control for this — confirmed absent rather " +
					"than assumed — so this cites NSA/CISA Kubernetes Hardening Guidance's " +
					"\"Resource policies\" section instead.\n\nNarrowed to a namespace it checks that one, " +
					"including a system namespace if you name it explicitly — the system-namespace filter " +
					"exists so a cluster-wide sweep stays quiet, not to refuse a direct question.",
				Agent: "Every non-system namespace checked for at least one ResourceQuota. CIS Kubernetes " +
					"Benchmark has no numbered control for this, so it cites the NSA/CISA Kubernetes Hardening " +
					"Guidance's \"Resource policies\". A `namespace` checks that one, a system namespace included " +
					"when named.",
				Scope:   "namespace",
				Refresh: kubeAuditRefresh,
				Inputs:  []plugin.Field{namespaceField(), contextField()},
				Run:     runKubeQuotas,
			},
			{
				ID:         "audit.kube.netpol",
				Title:      "Open namespaces",
				Summary:    "Namespaces with no NetworkPolicy — unrestricted pod-to-pod traffic",
				Safety:     plugin.Read,
				Idempotent: true,
				Detailed:   true,
				// Costs a grant for the reason audit.kube.rbac does, above.
				NeedsGrant: true,
				NoPreview:  true,
				Description: "Every non-system namespace checked for at least one NetworkPolicy. With " +
					"none, the cluster's default applies: every pod in the namespace can reach every " +
					"other pod, in either direction. Cites CIS Kubernetes Benchmark 2.0.1 5.3.2.\n\nNarrowed " +
					"to a namespace it checks that one, including a system namespace if you name it " +
					"explicitly.",
				Scope:   "namespace",
				Refresh: kubeAuditRefresh,
				Inputs:  []plugin.Field{namespaceField(), contextField()},
				Run:     runKubeNetworkPolicy,
			},
			{
				ID:      "audit.kube.eol",
				Title:   "Unsupported software",
				Summary: "Software past or near its end of life: the control plane, the kubelets, and every image's release", Keywords: []string{"kubernetes", "outdated", "unsupported", "upgrade", "stale", "components"},
				Safety:     plugin.Read,
				Idempotent: true,
				Detailed:   true,
				// Costs a grant for the reason audit.kube.rbac does, above.
				NeedsGrant: true,
				NoPreview:  true,
				Description: "The control plane's version, every node's kubelet and the release each running image's " +
					"tag names, graded against endoflife.date as `eol.check` grades one product: past its end " +
					"of life fails, within warn-within of it warns, supported passes with the date. An image is " +
					"recognised by its name through the catalogue's aliases and its tag read as a release " +
					"(15.4 is postgresql 15, bookworm is debian 12). Its row names the namespaces and the workloads " +
					"that run it, and the detail page has a table of what each workload runs, a namespace at a time. " +
					"An image endoflife.date does not track, " +
					"a floating tag and a digest with no tag count in the overall line as checks that " +
					"could not run, and the detail page lists each with its reason. Narrowed to a " +
					"namespace it grades that namespace's images and the control plane, and says the " +
					"nodes were not examined.",
				Agent: "Grades the control plane, every node's kubelet and each running image's release against " +
					"endoflife.date as `eol.check` does: past end of life fails, within `warn-within` warns, else " +
					"passes with the date. Images are matched by name through the catalogue's aliases, the tag read " +
					"as a release; a row says which workloads run one. An untracked image, floating tag or tagless " +
					"digest is a check that could not run, and `detail` lists each. A `namespace` grades only its images and the control plane.",
				Scope:   "namespace",
				Refresh: eolapi.TileRefresh,
				Inputs:  []plugin.Field{namespaceField(), contextField(), warnWithinField(), imagesField()},
				Run:     runKubeEOL,
			},
		},
	}
}
