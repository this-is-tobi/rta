# Hosting a server

Over stdio, `rta mcp serve` is a child process of one client on your own machine: no daemon, no port, nothing to start. `--http` is the other transport, for running rta somewhere that is not your own machine — a dev platform, a Codespace, a per-user pod. This page is that transport: how a caller proves who it is, how an orchestrator probes it, what it leaves out, and what stops being true. **The instance is one person's, not a server a team shares.** A shared one is a single process holding the union of every member's credentials and authenticating to your clusters and databases as itself, so their own per-person access control sees one service account and one compromised agent reaches everything the process was configured with. A team shares the image and the configuration and runs one instance each: [A team: share the configuration, not the process](./67-containers-and-images.md#a-team-share-the-configuration-not-the-process) is how, and [Why not one server for everyone](./67-containers-and-images.md#why-not-one-server-for-everyone) is what a shared one costs. The deployment is [Kubernetes](./80-kubernetes.md), a chart whose unit is the instance rather than the release.

```bash
rta mcp serve --http 127.0.0.1:8443 --token-file tokens.txt --as work
```

It is opt-in: the server listens on TCP instead of speaking stdio to a parent process.

A caller now has to prove who it is over the wire, since there is no parent process left to trust instead. Two mechanisms, usable together:

| Flag | Proves |
| --- | --- |
| `--token-file <path>` | A static, operator-issued token — one `label token` pair per line in a file only the operator can read; world-readable files are refused, and so is a token shorter than 16 characters (`rta gen token` makes one) and a label of 32 hex digits or more, which is a token written first |
| `--oidc-issuer`, `--oidc-audience`, `--oidc-subject`, `--oidc-resource` | A real identity provider's token, for one of the named subjects. An issuer and audience alone identify an application, not a person, so at least one `--oidc-subject` is required, and `--oidc-resource` is the URL clients are configured with, published beside the issuer so an OAuth client finds where to log in — [OIDC](./70-oidc.md) is the full setup, including the Keycloak audience mapper without which every token is rejected |

The file is the label and the token, so `rta gen token`, which prints the token among a few facts about it, is taken from its JSON answer:

```bash
printf 'work %s\n' "$(rta gen token -o json | jq -r '.pairs[] | select(.key == "token") | .value')" > tokens.txt
chmod 600 tokens.txt
```

The label is what [the record](./40-audit-trail.md) shows for the credential that authenticated a call, so give each caller its own line.

A rejected token is answered slower from the same address after five failures in a minute, doubling up to two seconds, and an operator who mistyped once never notices. Each answer waits by itself, so guesses sent in parallel are still judged in parallel: what stands against guessing is the length of the token, which is why one under 16 characters is refused. Behind a reverse proxy every client shares the address, so a guessing attacker slows the operators beside it for as long as the guessing lasts — that trade is taken rather than trusting a `Forwarded` header the attacker writes.

`--http` refuses to start with neither configured. `--consent` over `--http` additionally requires `--operators` — a parked call waits for a person, enrolled operators answering over [the operator channel](./66-operators.md) are the only people positioned to be that person, and a control nobody can exercise must not be allowed to pretend it works.

[TLS](../95-reference/10-glossary.md#acronyms) is not this process's job. Bind to a private address and put a reverse proxy, ingress or service mesh in front of it for termination. A bind that other machines can reach — `0.0.0.0`, `:8443`, an interface address — is announced at startup, because on that transport the token is the whole credential and it crosses the wire as it is.

With the proxy on the same machine and rta on `127.0.0.1`, a request has to name this server: `localhost` or a loopback address, or the host of `--oidc-resource` or `--operators-url`, whatever the port. Any other `Host` is answered 403, the operator channel included, and the log names it. A page open in a browser on that machine can have its own name resolve to `127.0.0.1`, and the name is what tells it from your proxy. So a proxy can hand on the name clients asked for where one of those two flags says it, and has to send the address it connects to where neither does, which is what nginx does unless told otherwise.

Every request's verified identity is recorded a third way, beside `--as` and the client's own self-report: `rta agent log` shows which credential actually authenticated each call — a token's label, an [OIDC](../95-reference/10-glossary.md#acronyms) subject — so more than one credential valid for an instance stays distinguishable instead of collapsing into one indistinguishable principal. A call that waits for an answer names its credential too, in `rta agent pending` and on the page and the question you answer.

## What a client may take up

**What somebody with no credential can take up is bounded.** Anybody who reaches the address can open a connection, and what it sends is held until the request is whole:

| Limit | `--http` | `--observe` |
| ----- | -------- | ----------- |
| connections open at once | 256 | 64 |
| headers of a request | 32 KiB, which a token that lists hundreds of groups still fits | 32 KiB |
| a call to [the operator channel](./66-operators.md), read before its signature is checked | 64 KiB | — |
| headers to arrive | 10 seconds | 10 seconds |
| a whole request to arrive | 30 seconds | 30 seconds |
| an answer to be read | 30 seconds until the token is accepted, and then for as long as the stream lasts | 30 seconds |
| a connection with nothing on it | 120 seconds | 120 seconds |

Past the last connection there is room for, one is closed and the new one is let in, so neither strangers nor a client that keeps the listener full keep you out. The one closed is the oldest that nobody ever signed in on, from the address that holds the most of them (an IPv6 address counts as its /64 network). Where those are 64 or fewer, 16 on `--observe`, it is an idle one that somebody signed in on, of the credential that has the most of those, and the one that has been idle the longest. A connection that is answering somebody who signed in is never the one. What these limits do not stop is a flood that comes from the address you come from, behind one proxy say, or from hundreds of them: as many new connections as there are places for strangers, in the time yours takes to sign in, close it too, and that is for the proxy or the firewall in front.

**What one credential can take up is bounded too**, and a request past a limit is refused with the reason and what to do:

| Limit | One credential | All together | Past it |
| ----- | -------------- | ------------ | ------- |
| sessions open at once | 16 | — | the oldest that is not at work is closed, and 429 where there is none |
| requests under way, each open stream being one and each message of a batch | 64 | 192 | 429, or 503 where all are taken, and 413 for a batch of more than 64 |
| memory of the requests under way | 32 MiB | 64 MiB | 429, or 503 where others have taken it |
| one request | 4 MiB, and 100,000 JSON values | — | 413 |
| a request that names no session, which is there to open one | 64 KiB, and 2,000 JSON values | — | 413 |

Of the requests and of the memory, one credential has as much as it leaves for the others, so an operator can always connect to lock one: two that take all the requests they can have 64 each, a third 32 and a fourth 16. After a 429 or a 503, wait for an answer, or end a session, and send the request again.

Memory is reckoned from what a request holds, since an empty list is two bytes to send and some two hundred to read: each byte counts as 3 and each JSON value as 200 more, the names in an object being values too. So two requests of 4 MiB fit at once, and all 64 of the size that calls mostly are. After a 413, send less in one call, or hand the data over as one text: a file is one value, however many lines and commas are in it. A request counts from its first byte until it is answered, and one that is still on its way holds none of the 64 and none of the 16. A call goes on when its client hangs up, and then counts [as one of the calls of that credential](./20-mcp.md#how-many-calls-may-be-under-way) alone.

Answers come on top of that. One that its client does not read is held until it is read, and its request stays under way for as long, so one credential has 64 of them at most. The answer to a call is no larger than 80 KiB whatever `--max-result` is, and the list of 600 tools is some 400 KiB, so 64 of either hold up to 30 MiB. What a call takes while its answer is made is for `--max-result` to bound, [for each call and not for all of them](./20-mcp.md#how-large-a-result-may-be): 64 calls at once that each came to the 8 MiB of the default took over 2 GiB. Where a credential may call something that answers with that much, set a lower `--max-result`, and give the server memory for as many as may come at once.

A credential holds at most 16 sessions open at once, and opening one more closes the oldest that is not at work. A session costs memory until its client ends it, and opening one is a single request, so 5000 of them on one valid token held memory that nothing gave back. A session with a call under way is not one it closes, since that call may be half way through a change: it counts until it is answered, and a credential with a call under way in all 16 is answered 429 until one of them is. One credential's sessions are never closed for another's. A client whose session was closed is answered 404, and opens a new one as the protocol asks.

## Probes and counters, on a second listener

A hosted server needs to tell an orchestrator whether it is alive and whether it is ready, and a monitoring stack in the same cluster has no node_exporter to read [the counters](../90-recipes/01-readme.md#put-it-on-a-dashboard) out of a file with. `--observe` binds a second address for both:

```bash
rta mcp serve --as work --http :8443 --token-file tokens.txt --observe :9090
```

It is deliberately not more paths on the `--http` listener. Anything there that runs a capability or reads state sits behind the bearer wall, and beside the wall there is only what cannot be anywhere else: [the operator channel](./66-operators.md), which authenticates by its own signatures, and, on a server with an OIDC issuer, one constant document that [RFC](../95-reference/10-glossary.md#acronyms) 9728 places at a well-known path on the very URL clients were given — [how a client finds the issuer](./70-oidc.md#how-an-mcp-client-finds-the-issuer). A probe can answer from anywhere, and `/readyz` reads the data directory's state, so each open path added to the agent-facing listener would make its safety more a matter of route matching than of the wrapper, where every handler added later is a chance to match wrongly. As it is, a routing mistake there reaches a public document, a signed channel or the wall, and never what is behind the wall. Kept apart, an operator can also bind this where the agent-facing port is not: loopback, or a pod port the Service never publishes.

| Path | Credential | Says |
| --- | --- | --- |
| `/livez` | none | the process is serving. It consults nothing on purpose — a liveness probe wired to the store asks for a restart that meets the same broken volume |
| `/readyz` | none | the config reads (one that does not parse leaves a server that refuses every capability a profile could change, so it is not sent traffic until it does, with no restart), and the record can actually be written: the data directory takes a file and, once there is a record, it takes an append — the question a call that needs a grant is asked, since one is refused when it cannot. A detached volume or a full disk leaves a server that still accepts connections and authenticates callers while failing at the one thing it is for. The verdict is kept for a second, so asking as often as the open address allows costs the server one check |
| `/healthz` | none | the same as `/readyz`, for tooling that asks by that name |
| `/metrics` | **the same bearer token as MCP** | the exposition format `rta agent metrics` prints |

`/metrics` is authenticated because the counters name which agent called what, and how often it was refused — a map of the machine's activity, not a health signal. Binding it somewhere private is the outer control and the token is the inner one; a Prometheus scrape config carries a bearer token without complaint, so keeping both costs nothing.

## What a remote server leaves out

`sys`, `fs.*`, `git`, `keys.list`, `kv.status`, `kv.overview`, the two `audit` checks that grade a project on this disk (`audit.deps`, `audit.why`), and the parts of `net` that read or change this host's own network configuration (`net.overview`, `net.listen`, `net.traffic`, `net.hosts.*`, `net.resolver.*`) answer for the machine rta happens to run on. Over HTTP those are never registered as tools at all — absent from `tools/list`, not refused when called — because a remote caller is never this machine. `rta mcp serve --http` says so at startup:

```
rta mcp server listening on http://127.0.0.1:8443
rta: every request needs a bearer token; TLS is not this process's job — put a reverse proxy, ingress or service mesh in front of it
path arguments confined to: /Users/you/projects
record: /Users/you/.local/share/rta/agent-log.jsonl (session 4e289252)
rta: remote transport hides 33 capabilities that describe this machine: audit.deps, audit.why, fs.hash, fs.tree, fs.usage, git.blame, …
```

Everything else in `net` — `ping`, `dns`, `trace`, `probe`, `send`, `port` — stays reachable, since those describe a caller-named target rather than this host. A result still reflects the vantage point of wherever rta is actually running, which is worth knowing rather than assuming.

`--area` leaves tools out of `tools/list` the same way, by the operator's choice rather than the transport's: a hosted server for one team can offer `--area kube` and nothing else, and every area it names that this transport hides is said at startup as offering nothing. It only narrows, so naming `sys` over HTTP lists no `sys` tool. [Offering fewer tools](./20-mcp.md#offering-fewer-tools) has the rest.

## What is still true, and what stops being true

The credentials-move trade [the container recipe](./67-containers-and-images.md#in-a-container-for-a-hardened-server) rests on — "the caller's own kubeconfig, the caller's own [RBAC](../95-reference/10-glossary.md#acronyms)" — needs restating here rather than assumed. A container on your own machine still has *your* kubeconfig mounted into it; a real network call has no caller-side credential at all, only whatever the server's own ambient identity is. Provision that identity as deliberately as any other production credential.

The `kv` store is exactly as strong remotely as locally, no stronger — "unlocks from this environment" (`rta doctor`) is equally true of a laptop and a gateway, with no hardware-backed second factor either way. Prefer a passphrase over a plaintext identity file sitting on a host other people can reach.

Plugin confinement (`rta doctor`'s "plugin confinement" row) is `sandbox-exec` on macOS, and on Linux nothing unless the configuration says `confine: strict` ([plugins](../40-plugins/10-plugins.md)). Linux is the realistic OS for a remote gateway, so set it there: each plugin is then held with Landlock to what it needs, and a kernel that cannot is a plugin that does not start. Two things move with it. A TLS file a profile names goes under `/etc`, or in a directory named for the plugin with `rta plugin access add <name> --path`, where it can read it. A dump, a backup or a restore runs from a machine without the setting, since under strict a call cannot hand a plugin a file ([confinement](../40-plugins/10-plugins.md#confinement)). It confines files and not the network, so a hardened deployment still supplies the rest of its process sandboxing — a container, seccomp, a read-only root filesystem, an egress allowlist.

Consent now has exactly one place to go. `--consent` combines with `--http` only when `--operators` names a [roster](../95-reference/10-glossary.md#terms), because answering a parked call needs a channel to reach a person, and [the operator channel](./66-operators.md) is the one built for it — a signed answer from an enrolled operator's own machine, never a bearer credential an agent could ride. What has *not* changed is the multi-user arithmetic: one queue, several operators, first answer wins, and the accountability question the [cost table](./10-the-boundary.md#what-this-means-for-a-team) raises for a shared server is answered only as far as the decision file naming which operator signed — the rest of what a shared server would take still stands.

`--network none` in [the container recipe](./67-containers-and-images.md#in-a-container-for-a-hardened-server) was only ever safe because stdio needs no network at all. A listener needs an inbound path: publish the container's port to wherever the reverse proxy in front of it reaches, and keep outbound scoped to what the enabled plugins actually call — not open, and not none.

## Next

[The operator channel](./66-operators.md) — how the people who run a hosted server issue grants and answer consent without a shell on it.
