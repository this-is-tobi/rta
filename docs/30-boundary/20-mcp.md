# MCP and the safety gate

rta speaks the Model Context Protocol over stdio by default, and over HTTP with `--http` — see [Hosting a server](./65-hosting-a-server.md). An [MCP](../95-reference/10-glossary.md#acronyms) client launches `rta mcp serve` and gets every capability as a tool, with typed schemas, safety annotations and structured results. [Connect an agent](../10-getting-started/30-connect-an-agent.md) is how to wire one up; this chapter is what it can reach once it is, and what every call is checked against.

The interesting part is not that it works. It is what an agent can reach before you have decided anything.

Everything in this chapter assumes the agent goes through the server. An agent that can also run shell commands can run `rta` itself, and [what that does to the guarantees](./10-the-boundary.md) is worth reading first.

## What is exposed, before you decide anything

**Only reads, and only the ones that aim nowhere the agent chooses.** That is the default, and it holds with no flags, no config and no decisions.

| Safety class | What an agent needs |
| --- | --- |
| `read` | nothing, unless it names a destination (below) |
| `write` | a grant a person issued |
| `destructive` | a grant a person issued |

Ten reads name a destination the agent chooses, and a destination is a request rta makes on its behalf: `net.dns`, `net.ping`, `net.port`, `net.probe`, `net.trace`, `http.get`, `http.head`, `cert.expiry`, `audit.web` and `audit.mail`. Five more run `kubectl` against whichever context you have current, which is a destination you chose once and the agent never did: `audit.kube.eol`, `audit.kube.netpol`, `audit.kube.podsecurity`, `audit.kube.quotas` and `audit.kube.rbac`. They cost a grant like a write, and the grant can name the one host, or the one namespace for the five that read a cluster; a call that names no namespace audits the whole cluster, and only a grant that names none covers it. `rta explain` shows `grant required (mcp)` on each card, and so on any capability run against a configured connection. You at the terminal are unaffected: a grant gates an agent.

A free read is one no argument an agent sends can aim, which is not the same as one that never leaves the machine. `eol.check`, `eol.products` and `eol.watch` ask endoflife.date, `gitignore.list` and `gitignore.show` ask GitHub for the templates in github/gitignore, and `audit.deps` sends the names and versions of the dependencies it finds to osv.dev. The template names an agent gives are looked up in the listing GitHub returns and reach a request only if they are in it. A team ceiling's `never:` list does not reach these, since it caps what a grant can do and a free read has none; [a lock](./45-stop-an-agent-now.md) is what stops an agent from calling them.

```bash
rta grant allow note --agent claude --ttl 30m   # every write in the note plugin, for half an hour
rta grant allow note.rm --agent claude --ttl 5m # one destructive capability, for five minutes
```

**One gate, and a grant is it.** `rta mcp serve` has no switch that allows writes or destructive calls for the life of the server. A call that changes anything is decided when it is made, by a grant, so one vocabulary answers one question and the grant you issued is the thing that decides.

That is stronger than a standing allowlist, and it is worth being plain about why. A flag typed into a client's config file months earlier would reach a write for a whole server's lifetime, with nothing per call and no expiry, and a standing allowlist is precisely what consent should not be. A write costs a grant a person issued, which [the guard](./35-roles-consent-and-the-guard.md#the-guard-a-passphrase-in-front-of-issuance) can price, a [team ceiling](./50-team-policy.md) can cap, [the record](./40-audit-trail.md) shows being spent, and the clock takes back.

An agent can *see* every capability that is not [reserved for you](#never-a-tool) or [left out by area](#offering-fewer-tools), and call none that changes anything. That is deliberate: a tool it can see and is refused produces a refusal naming the exact command you would run, and a tool that is simply absent produces a model guessing at a different spelling.

A grant on a plugin's capability binds to that plugin's **artifact**, not to its name: it records the digest of the binary it was issued against. Replace the binary behind a plugin and the grants standing on it stop covering anything. Built-ins have no separate artifact to pin — the rta binary you chose to run is the artifact — so their grants carry no digest. `rta grant list --detail` shows the build each grant is bound to, and marks a grant whose plugin has been replaced since it was issued, with the fix.

### Never a tool

A few capabilities are not on offer at any price. `grant`, `agent`, `lock`, `operator` and `pkg` — every verb in each — plus `audit clients`, `audit doctor`, `kv copy`, `kv edit` and the `keys` verbs that move key material answer to the person at the terminal and to nobody else. They are absent from `tools/list` on every transport, whatever the flags: an agent that could issue itself a grant, lift its own lock, or read the [roster](../95-reference/10-glossary.md#terms) of what your other agents may do would make the rest of this chapter theatre. A call naming one anyway is answered as an unknown tool and written to [the record](./40-audit-trail.md) like any other probe. A name one slip from a tool on offer in the same area, a letter added, dropped, changed or swapped, the capability's own spelling with dots or hyphens (`kv.get`), or the start of the only tool it could be, is answered with that tool's name (`unknown tool "kv_gett" — did you mean kv_get?`); a name two edits from a tool is two tools and is not guessed at. The nearest is drawn from the names on offer and nothing else, so a name that is never a tool is answered exactly as one that does not exist at all is. `rta explain` lists them under *never a tool*.

### Offering fewer tools

Every session that lists the tools reads all of them, whether or not it ever calls one: the built-in catalogue is some 80 kilobytes of it, and each plugin adds its own. To have an agent work in one corner of it, git and notes, or only the cluster, name the areas, which are the first word of a tool's name (`kv` for `kv_get`, `kube` for `kube_pod_list`). The client is then shown those and no others:

```bash
rta mcp install claude --area git --area note --area fs
rta mcp serve --as ci --area kube --area vault
```

`--area` is repeatable and takes a comma-separated list too. It is on `rta mcp install`, where it is written into the registration beside `--root` because the client is what launches the server, and on `rta mcp serve`. With none, nothing changes and every area is offered. The same areas typed in another order, or twice, are one registration.

It is an allowlist and it only narrows. A plugin installed tomorrow is not offered until its area is named, which a list of what to leave out would have done without anybody deciding it, and an area never brings back a tool that [only you](#never-a-tool) may use or that the transport hides. Nothing about the gate changes. A tool outside the areas is not on the server, so a call naming it is an unknown tool, written to [the record](./40-audit-trail.md) like any other probe and answered with a suggestion drawn from the tools that are listed and from none that are not. The [handshake](#what-an-agent-is-told) names only the areas that are offered, so an agent is not left guessing at the spelling of a tool it was never sent. A grant on an area that is left out is inert, not revoked: it covers nothing while the area is out, expires on its own clock and covers the area again if the flag is lifted. Locks, roles and consent are what they were, and so is the [operator channel](./66-operators.md). It is not a role or a ceiling either, since it does not look at who is calling.

`rta mcp install` refuses an area that has no tool to list, with the areas there are and the nearest to what was typed, and registers nothing: a registration is typed once and read months later by a server nobody is watching. `rta mcp serve` says it on standard error and serves the rest, as it does for a plugin that is installed and not trusted, since a registration shared between machines may name a plugin one of them lacks. Either refuses an empty `--area ""`, which is what an unset variable leaves behind and would otherwise read as no limit. A server given areas says what that came to as it starts:

```
areas offered: fs, git, note (22 tools); every other area is absent from tools/list
```

## Paths and roots

Every path argument a call would use must sit under a **root** — one the agent sent, a capability's declared default, or one your config names. The default root is the directory the server was started in; widen it with `--root`, which is repeatable, in the registration — the client launches the server, so a flag that is not in that line is not set:

```bash
rta mcp install claude --root ~/projects --root /tmp/scratch
```

`rta mcp serve --root` is the same flag for a server you start yourself.

**The checkout under the root names the repository a forge tool reads.** An input a plugin declares [`Checkout`](../40-plugins/21-declaring-inputs.md) on — the repository a forge plugin reads — is filled, when the agent leaves it out, from a remote of the git checkout the server was started in, and only from one on the server that plugin's `url` points at: a clone of a GitLab project names nothing to a GitHub tool. A value the agent sends, or a profile states, wins; the plugin's own config section does not. The checkout is read through the gate below, so one above the roots is none, and a server reached over HTTP has none at all, since the directory it runs in is nothing the agent works in. A write still names its repository: a grant is checked against the record the call names, and the checkout never fills it.

The gate has a great deal to say about links, `git`, hard links and what rta withholds as its own; all of it is on [The path gate](../95-reference/20-the-path-gate.md). What you need day to day is that rta says its roots out loud at startup rather than leaving them to be discovered from a refusal:

```
rta mcp server listening on stdio
path arguments confined to: /Users/you/projects, /tmp/scratch
record: /Users/you/.local/share/rta/agent-log.jsonl (session 4a030411)
```

The `record:` line names the file this server's calls are written to and the id of its session, which is what `rta agent log --session` takes; when the record looks empty, it is the path to compare with the one `rta agent overview --detail` reads. A root the server cannot open for reading is named there too, once, with the fix — one whose mode lets it be searched and not listed (`--x`), or a folder macOS keeps from the app that started the server. The built-ins open a path from its root, so they refuse every path they would open through it, on every call, until it can be read; the server serves the other roots meanwhile.

## What a call is held to

### What an argument is held to

Before any gate, every argument is checked against the tool's published schema and the capability's declaration. A value of the wrong shape, or an argument the tool does not have, is `core.mcp.badargs` — and an input that only the operator sets, such as the server a call is aimed at or a credential, is an argument the tool does not have to a caller: it is refused in the same words as a typo, with the same list of what the tool does take, so nothing in the refusal says whether the input exists. A value of the right shape the declaration does not take is refused with the code a person at the CLI gets for the same mistake — `core.input.option` for a value none of its options name, `core.input.range` for a number outside its range, `core.input.missing` for a required argument left out or sent empty — and, being refused first, it spends no grant and asks you nothing. An input the CLI reads from a pipe when it is left out, such as the token `codec jwt` decodes, is required here, because an agent has no pipe to give.

Each of those refusals names the argument it is about in its `input` field, so an agent knows which one to send again without reading the message, and so does a tool's own refusal of one argument: a record that is not there, a token that does not decode, a host that does not exist. An argument the tool does not have is the exception and names none, since there is nothing under that name to send again. `input` never names an input only you set, in an error or in a warning, nor a name the tool does not declare.

A tool whose area has a connection you configured offers a `profile` argument and lists it as required: a call that names none is refused as `core.profile.required` rather than run against the base connection, which would leave production reachable with no grant at all, and a name needs a grant issued for that exact profile. The refusal of an ungranted call hands on the grant for the capability that was called, `rta grant allow pg.query --profile staging`, and after it the one on the whole plugin over that profile, with how many capabilities that covers and which of them destroy something, so what an agent relays for a read does not also let it delete. A tool whose area has none does not take the argument: a call that names one is refused as any other name the tool does not have is, `core.mcp.badargs` with the list of what the tool does take, since no `rta grant allow` could name a connection that is not there. The file is read for every call, so a profile written under a running server is required and can be named at once. The tool list follows it: the next `tools/list`, or the first call to a tool of that area, registers the tool again with the argument (or without it, once the last profile is gone) and the server sends `notifications/tools/list_changed`. A client that does not fetch the list again when it is told keeps the one it holds, and a call that names no profile is refused as `core.profile.required` whose hint says to fetch the tool list again or have the operator restart the server. The handshake text is not rewritten: a client that connects after the first profile was written gets the tool with the argument and not the sentence that explains it.

An agent's call runs with your config and a profile's `set:` exactly as yours does: what it sends beats them, and what it leaves out comes from them before a declared default. The grant gate, the consent prompt, the path gate and [the record](./40-audit-trail.md) all see the values the call runs with, so a value your config sets that the CLI would refuse is refused here too, in words that say it is yours to change. Two required inputs are looked for after the gate instead, because nothing can have filled them before it: one the named profile may set, since the profile is read only once a grant allows it, and one only you can give, which the tool's schema does not show. Missing then, the call is refused as `core.input.missing` and the use it took is given back. A required input your config gives a value is not listed as required in the tool's schema, so a client that checks a call against the schema before sending it lets through one that leaves it out; an input only a profile sets stays listed, since a call chooses its profile and the schema is the same for every call.

A profile's `only:` is not a default: the value a call resolves to has to be one of the entries, and a call outside it — a namespace the profile does not reach, an empty string sent over a pinned value, a switch the plugin declares widens a fenced input — is refused as `core.profile.fenced` before anything is fetched or opened, after the grant gate, with a sentence that names the input and neither the list nor the profile. A blank is said as one — the input is blank and the connection has to be told which one — and not as a value outside the list, since leaving a fenced input out is the natural call and the two want different things of the agent: a name for the first, another connection for the second. [Profiles in depth](../20-using/41-profiles-in-depth.md#what-a-fence-holds-exactly) has the rules.

A connection a grant names can still be unusable when the call arrives, and the agent is told only that: a credential the server cannot resolve — an entry that is not in the store, a passphrase store whose passphrase the server was never given — is `core.profile.secret.unavailable`, and a forward that will not open is `core.profile.tunnel.unavailable`. Neither message names the entry or the cluster, because an agent that read them could map your store or your network one refusal at a time. The hint asks you to run `rta agent log --detail`, and the row for that call holds the real reason and, when the refusal knows it, what to do: `rta doctor` answers for the profile file and for the shell it runs in, and cannot see the environment the server was started in, which is where a missing passphrase is.

A config that does not read when the server starts does not stop it, and does not leave the base connection open either. With no record of which plugins have profiles, a call that names none cannot be told from one that must, so every capability a profile could change is refused as `core.profile.unreadable` — with `rta doctor` as the hint and no path in the message — while the rest keep working, and the server says why on its stderr. The first read of the file that succeeds lifts it, without a restart. A file that stops reading later is answered from the last read of it that succeeded: once you have written a profile, a half-saved edit does not put the base connection back within an agent's reach, and a grant you issued against the file as it last read keeps working.

### How large a result may be

A result is held whole while it is handled, and measured at about sixteen times its size: a plugin that answered with 100 MB took the server to 1.68 gigabytes. So a result is bounded, by default at 8 MiB, which is more than anything the catalogue answers honestly (an HTTP body is cut at 1 MiB, a listing runs to hundreds of kilobytes, a table dump of a few thousand rows to a few megabytes) and more than a model can use. A plugin's answer is refused while it is received, from the length its message declares, before any of it is held; a built-in's is measured as it is sent. Either way the call ran, what it changed is changed, and the agent is told it as `core.result.toolarge` with the size, the limit and how to ask for less — a smaller limit, a tighter filter, a narrower path. The record keeps the call as one that ran, with that code beside it.

`--max-result <MiB>` sets the ceiling, between 1 and 256, on `rta mcp serve` and on `rta mcp install`, which writes it into the registration. It is the operator's: an agent has no argument that raises it. The CLI and the TUI are not bounded by it, since the person at them chose to ask. Size the server's memory for what it allows: the default is about 128 MiB at its peak for one answer that large, several at once add up, and a pod's limit is the place the ceiling is really set — [the chart](./80-kubernetes.md) passes `--max-result` through `serverDefaults.extraArgs`.

### How large a request may be

A request is held whole while it is read, and a single argument of 100 MB took the server to 2 gigabytes before any tool, gate or schema had seen it. Over HTTP a request body past 4 MiB has always been refused; over stdio the stream is held to the same size now, followed as JSON is structured so that a message cannot be made small by spreading it across lines. A message past it ends the session, with the limit named on the server's standard error, because its id cannot be known without holding it and a request that is dropped would be a call its client waits on for good. No model writes four mebibytes of arguments to one call, and a script that means to sends them as the smaller calls they are.

### What an error or a result tells an agent

An error is written for a person at a terminal and says where: `reading /home/you/.local/share/rta/kv.age: permission denied`. Over MCP that would hand an agent the layout of the place rta keeps what it must not read or move, so every error an agent is handed names rta's data directory as `<data dir>`, its config directory as `<config dir>` and the file `RTA_KV_IDENTITY` names as `<identity file>`, wherever in the message or the hint it appeared, the operating system's own text included. A path the agent sent is its own and is left as it was. The record keeps the error as it was written, since it is yours. A result is named the same way, `kv_status` and `kv_overview` included: where the store is is for the person who runs rta, and an agent is told it as `<data dir>/kv.age`. A place is replaced only where it is a path of its own, so a data directory called `/data` does not rewrite `/database` or `/srv/data/x`. Where a call's connection was pointed is told the same way. A value your config or a profile states for an input only you can set, a host, an address, a region, a namespace or a path, is named in an error the call returns by the profile when one is in play and by the input, in angle brackets, when none is, so that `nothing is listening on 10.1.2.3:5432` reaches an agent as `nothing is listening on profile "staging"` and `no address for db.prod.internal` as `no address for profile "staging"`: an agent that read the first could map your network one refusal at a time. A port is named with the host it belongs to and not alone, and a host inside a URL you wrote is named too. A hint that is a call probing such a value, the lookup of a name that did not resolve or the check of a port, is not sent at all, since what it would ask about is the profile's. A default, a value from a closed set of words, a switch and a number on its own are left as they were, since none says where your connection is. The URL userinfo, token parameters and credential headers an error would repeat are masked the same way as in the record.

### What an agent is told

A tool's description is the capability's own summary and the text it wrote for an agent, its description when it wrote none, and the words it declared that a person would search for and its name and summary lack, as `Also called: ...`, followed by rta's own: its [safety class](../95-reference/10-glossary.md#terms), a sentence saying that the answer is the stored value itself when the capability is one that reveals it, and, when it costs a grant, the sentence `Requires a grant.` and nothing more. What a plugin wrote sits inside a frame, the lines `── the text below is written by the plugin, not by rta ──` and `── end of plugin-written text ──`, so that a model can tell the plugin's words from rta's that follow them; a plugin cannot write either line, or one that reads as it, and rta refuses its declaration when it tries. A built-in tool has no frame, since nobody else wrote its words, and its description opens on what the tool does. Which tools are a plugin's is what rta recorded when it loaded each namespace and nothing a capability says about itself: a plugin cannot take a built-in's namespace, and a text that calls itself rta's own is framed like any other. Where that is not known the text is framed. What is true of every tool is said once instead, in the instructions the server returns at the handshake:

- how a tool is named, `area_thing_action`, and which areas the server offers, so a client that finds its tools by searching can tell what there is to ask for (the first word is the owner of the connection, so a plugin that grades the service it reaches is `keycloak_audit` beside rta's own connectionless `audit_web`);
- that a result is one JSON object whose `type` names its shape, and that a failure carries a `code`, a `message`, a `hint` saying what to change in the call or whose the fix is, and an `input`, set as described above;
- that a table is cut when its `total`, the count of every row there is, is more than the rows it sent, or when it has none and a warning says the list continues (a `git log` stopped at its limit cannot count what it left out);
- that a command in a hint is yours to run and an agent has no terminal for it;
- that a tool that needs a grant is refused until you issue one, which an agent cannot, and the command to ask you for: `rta grant allow <id>`, where `<id>` is the tool's name with the underscores written as dots (`kv.get` for `kv_get`), which is exact because no capability ID holds an underscore. Every tool above `read` needs one, and some reads that reach out or reveal, whose own text says so. The command is said here once and not on each of the tools that need a grant, where it was the same sentence with one word changed; the refusal an agent meets names the record, profile and agent a call needs;
- that a path is read on the machine running rta under the roots you started it with;
- that a cell of a column of names (`"kind":"name"`) opening with a double quote is the name written as a JSON string, which an agent decodes to pass the name on. A name that does not read as itself — one holding a line break, an escape or a character nobody sees — is listed that way, and a table's rows are all an agent is sent of it, so the drawing is how it names the thing again. Copied as it reads, quotes and escapes included, it would be another name: refused by an exact grant on the real one, not found, or, where a store holds a name spelled that way, acted on in its place. A refusal for a record spelled like a drawing says so before it asks you for a grant, and `kv` answers a call on a key's drawing with the call on the key.

Once a profile is configured it also says that naming one with `profile` needs a grant issued for that exact profile (`rta grant allow <id> --profile <name>`), and when a tool that reveals a stored value is offered it says that such a value enters the agent's context and is not to be repeated in a reply, another tool's arguments or a file unless the person asked for it. A result is sent once, as that JSON text, with no second copy as structured content, so a client that forwards every field to its model does not pay for each row twice. For the same reason a table's `rows` are sent without the `values` and `records` that [`-o json`](../20-using/10-cli.md) writes beside them: a model reads `926.4 GiB` as well as the bytes, and they would add a third to a table and count against the bound that follows. A result is also held to 80 KiB, which is about what fits beside a task in a model's context and under the ceiling some clients put on a tool result: a table past it is cut to its first rows (its last, for a log) with its true `total` and a `core.mcp.result.cut` warning, a text or a response body ends on a line saying how much was left out, and a tree or a chart that cannot be cut is refused as `core.mcp.result.toolarge`, so a model is told to narrow the call rather than handed half an answer or a refusal from its client that names nothing to change. The record keeps that call as one that ran, with the code beside it, as it does for the 8 MiB bound. The hint of the warning and of the refusal says how to narrow the call, in the called tool's own words: the `limit`, `count`, `depth` and `path` inputs the tool offers, and for a table that was cut the number of rows that fit, as in "set `count` to 78 or less"; a tool with none of them is told what usually helps.

The list a client receives is kept small, because every session pays for all of it before the first call. A tool carries no title, which no model receives; its grant is the one sentence above; a path, a duration and the `detail` switch are described by their own words and a few generic ones, with a duration's pattern kept so that a client can check it; and the longest built-in descriptions have a shorter text written for the model, the long form staying in `--help`. The built-in catalogue's `tools/list` is about 82 kilobytes over its 97 tools, down from 97 kilobytes before the descriptions were cut, and a test holds it there.

### One gate

[Grants](./30-grants.md) are the whole of it: consent for one capability or one plugin, optionally one record, narrowed to one agent and one connection, expiring on its own. `rta grant allow note --ttl 8h` is the shape for "this agent works on notes today"; `rta grant allow kv.get deploy-key --ttl 5m --max-uses 1` is the shape for "this once".

## The rest of MCP

This chapter is what a connected agent can reach and what every call is held to. The rest of the subject is on its own pages:

| If you came for… | Read |
| --- | --- |
| Registering a client, naming the agent | [Connect an agent](../10-getting-started/30-connect-an-agent.md) |
| Live consent, and how a grant is bound to a task | [Grants](./35-roles-consent-and-the-guard.md#live-consent-when-you-would-rather-be-asked) |
| The kv store opening from the environment a server inherits | [Secrets](../20-using/50-secrets.md#what-this-means-for-agents) |
| The working directory a client chooses, and the team policy | [Team policy](./50-team-policy.md#where-an-mcp-server-looks-and-why-it-may-surprise-you) |
| Locks: the instant no | [Stop an agent now](./45-stop-an-agent-now.md) |
| `--http`, tokens, probes, what a remote server hides | [Hosting a server](./65-hosting-a-server.md) |
| Logging in through an identity provider, and how an OAuth client finds it | [OIDC](./70-oidc.md) |
| The operator channel | [The operator channel](./66-operators.md) |
| The container recipe, sharing an image, why not one server | [Containers and images](./67-containers-and-images.md) |
| Symbolic links, `git`, hard links: the whole path gate | [The path gate](../95-reference/20-the-path-gate.md) |

## Next

[Grants](./30-grants.md) — per-capability, time-boxed consent.
