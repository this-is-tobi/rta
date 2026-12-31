# What rta actually bounds

Read this before [Connect an agent](../10-getting-started/30-connect-an-agent.md), [MCP and the safety gate](./20-mcp.md), [Grants](./30-grants.md) and [the record](./40-audit-trail.md), because it decides what they are worth.

## The short answer

**An agent that can run shell commands is not bounded by rta.** It can run the `rta` binary itself, issue itself a grant, and then use it — and nothing in the record will say so.

That is not a bug and rta cannot fix it. rta is software running as you; so is the agent. Any tool that claimed otherwise would be claiming to contain a process with the same privileges as itself.

One clause of that sentence has an opt-in answer: with [the grant guard](./35-roles-consent-and-the-guard.md#the-guard-a-passphrase-in-front-of-issuance) on, issuing a grant requires a passphrase that lives in your head rather than on disk, so "issue itself a grant" stops working — refused, not recorded. The rest of the sentence stands exactly as written: an agent with your shell can walk past rta to the credentials themselves, and no signature changes that.

What rta can do is be exact about where the line falls, so nobody trusts it further than it goes.

## What was measured

Not argued — run, on a scratch data directory, with the guard off, which is the default:

```bash
rta grant allow kv.get --ttl 1h --agent claude
# claude may call kv.get for 1h

rta agent log
# (empty)
```

The grant is issued. The record says nothing — neither that the grant was issued, nor by what. A `kv_get` call over MCP then passes the grant gate and reaches the handler.

Two more facts from the same run, both by design and both worth knowing:

- **Capability calls made through the CLI are not recorded at all.** The record is what arrived *over MCP*. `rta kv get db-password` in a terminal writes nothing, which is right for a person and is also the path an agent with a shell would take.
- **`rta grant allow` is refused over MCP and allowed from a shell.** The refusal is real and it is the right rule; a shell is a human surface, and rta cannot tell an operator's shell from an agent's.

## So what does MCP buy?

Three things, all of them real, and all of them conditional on the agent going through it.

| What MCP buys | Why |
| --- | --- |
| **A narrower interface** | With no grant, an MCP client can run reads that aim nowhere it chooses, and nothing else. The same agent at a shell has everything you have. The tool list *is* the smaller surface |
| **A record** | Every call over MCP is written to a chained, sealed record — arguments, outcome, and how it was authorized. Nothing else in rta writes to it |
| **Consent** | Grants, scopes, deadlines, budgets, rates, `rta use`, live consent and dry-run previews are all enforced in the MCP bridge. They exist nowhere else |

Read that list again as a sentence about *cooperative* agents and it is exactly right: rta makes the safe path the easy path. The typed tool with a schema is easier for a model to call correctly than a shell command, it needs no credential handling, and it leaves a record.

Read it as a sentence about a *hostile or prompt-injected* agent with a shell and it is worth nothing. Both readings are true at once, and which one applies to you is a property of your agent's configuration, not of rta.

## Three worlds, and you are in one of them

```mermaid
flowchart TD
    Q{"can the agent<br/>run shell commands?"}
    Q -->|yes| A["A — hygiene<br/>rta is the easy path,<br/>and a record of the<br/>calls that took it"]
    Q -->|no| Q2{"can it reach<br/>credentials directly?"}
    Q2 -->|yes| B["B — enforced<br/>rta's gates are<br/>the agent's reach"]
    Q2 -->|no| C["C — contained<br/>rta is the only<br/>route that exists"]
```

**World A — an unrestricted shell.** rta is hygiene and visibility. It reduces mistakes, gives you a record of what came through the front door, and takes credentials out of the agent's context. It does not contain anything. Most people setting up an agent for the first time are here and do not know it.

**World B — restricted tools.** The agent's tool list is the MCP server plus whatever else you allowed, and `Bash` is not on it. Now every gate in [MCP and the safety gate](./20-mcp.md), [Grants](./30-grants.md) and [the record](./40-audit-trail.md) is load-bearing: a grant is the reach, a deadline is the deadline, and the record is complete. **This is achievable today** — it is a setting in your agent, not a feature request in rta.

**World C — somewhere else entirely.** The agent runs in a container or on another machine, with no credentials of its own, and reaches your environments only through rta. Containment by construction, because there is no other route to take.

`rta audit clients` tells you which one you are in:

```
shell       fail   `Bash` is allowed unrestricted in ~/.claude/settings.json — the agent can
                   run any command, which includes every tool that reaches the things rta gates
rta itself  info   an agent that can run commands can run rta itself: issue a grant, then call
                   capabilities the MCP record never sees
```

## "Should agents just be denied the CLI?"

You cannot deny it, and chasing that is the wrong shape. rta is a binary on a machine the agent has a shell on; refusing to run when it thinks an agent launched it would be a check the agent can defeat by copying the file, and a check that can be defeated is worse than none because it reads as protection.

What actually moves you from World A to World B is upstream of rta:

- **Take `Bash` off the allowlist**, or scope it (`Bash(git status:*)` is a decision; `Bash` is the absence of one). OpenCode is the other way round: it runs every command until a rule [has it ask](./60-ai-clients.md#opencode).
- **Never `bypassPermissions`.** It is every gate below it turned off at once, and `audit clients` grades it as a failure for that reason. OpenCode's is `autoaccept`, which fails too.
- **Give the agent no credentials of its own.** rta's strongest posture is a secret store the MCP server cannot open — then `kv get` fails whatever grants exist.

`rta audit clients --fix` prints those edits rather than describing them:

- the scoped allowlist shape, or the rules that have OpenCode ask;
- a policy that has OpenCode load your own plugins and use the servers you name, and no project's;
- a `chmod` for a config other accounts can read;
- a pinned version for a server fetched at launch;
- a credential moved out of the file that was carrying it, in an `env` block or, for a server declared as a URL to call rather than a binary to launch, in its `headers`, and [in the client's own settings](./60-ai-clients.md#a-credential-in-the-settings-of-a-client), for OpenCode [those of a provider, an identity or a plugin](./60-ai-clients.md#opencode);
- an https endpoint for one being called in clear;
- the parts of [the container recipe](./67-containers-and-images.md#in-a-container-for-a-hardened-server) a containerised rta is missing;
- a deny list for rta's own authority-expanding commands.

The deny list names every plugin whose verbs are all for the person at the terminal (`rta grant`, `rta agent`, `rta lock`, `rta operator`, `rta pkg`), derived from the catalogue so a plugin added tomorrow is on it the day it lands. It names every verb of a mixed plugin that is for the person alone (`rta audit clients`, `rta audit doctor`, `rta cert forget`, `rta cert trust`, `rta cert trusted`, `rta fs access`, `rta fs show`, `rta keys add`, `rta keys backup`, `rta keys restore`, `rta net traffic`, `rta note removed`, `rta note restore`), derived the same way. And it names by hand `rta kv` whole, `rta login`, which lets every call of a plugin act with a login of yours, `rta mcp add`, which hands an entry of the store to a server, and what decides which plugins run and what they reach: `rta plugin trust`, `rta plugin access`, `rta plugin install`, `rta plugin upgrade` and `rta plugin index`. So the ordinary reach for self-granting is refused by the agent's own harness before rta ever sees it. It comes in the words of the client: a `deny` under `permissions` for Claude Code, and `policies` for OpenCode, where a project's file could undo a rule. It prints and never writes, for the reason the audit itself states: the file that grants an agent access to your secrets changes by your hand. And a string match is a seatbelt, not a wall — none of rta's own gates relax because it exists.

A credential moved out of the file is usually named from it instead, and a value that only names a variable of the environment launching the client holds nothing to find — when that client expands the form it is written in: `${VAR}` or `${VAR:-default}` for Claude Code, in a project's `.mcp.json` and in `~/.claude.json`; `${env:VAR}` for Cursor; `${env:VAR}` or `${input:id}` for VS Code; `$VAR`, `${VAR}` or `${VAR:-default}` for Gemini CLI; `${VAR}` for GitHub Copilot CLI; `{env:VAR}` or `{file:path}` for OpenCode. Written in a form its client does not expand, the reference reaches the server as the text it is, so it still fails, and `--fix` names the form that client reads — for VS Code an `${input:id}` first, which it asks for once and keeps in its own secret storage rather than in the file or the environment. Codex expands none: it names the variable in `env_vars`, `env_http_headers` or `bearer_token_env_var`. Antigravity documents no form either, and no key that names a variable; for a header, `--fix` says to let it sign in to the server itself (`/mcp`, then Authenticate), where the server supports OAuth, which keeps the token out of the file. OpenCode reads a variable in the environment of a background server that outlives its sessions, and has an empty value for one that is not set there, with nothing said; `--fix` says so, and [how to start it again with an entry of the store](./60-ai-clients.md#opencode). A default is written in the file, so a default holding a value is graded as that value. Claude Code reads some credential variables as empty in a remote server's `url` and `headers`, set or not and whatever default follows, so that a file cannot send its credentials to a server it names: a reference there to one its documentation names — `ANTHROPIC_API_KEY`, `ANTHROPIC_AUTH_TOKEN`, `AWS_BEARER_TOKEN_BEDROCK`, `HTTPS_PROXY`, `NPM_TOKEN` — is a warning that the server receives an empty value, and `--fix` says to name a variable of your own instead. That documentation gives those names as examples of a set it does not publish, so no other name is graded.

That is the honest hierarchy: your agent's permission settings are the outer boundary, and rta is what shapes reach *inside* it.

## What this means for a team

The question people arrive with is "can we run one MCP server for everyone" — [answered with the containers](./67-containers-and-images.md#why-not-one-server-for-everyone), and the answer is no, because a shared process holds the union of every environment's credentials and its record can no longer say who.

But the *instinct* behind it is right, and it is World C. If team members' agents run somewhere that has no credentials and no rta binary of its own, then rta really is the only route, and everything those pages describe becomes enforceable rather than advisory.

The way to get there today is [one instance per person from a shared image](./67-containers-and-images.md#a-team-share-the-configuration-not-the-process): the profiles are baked in, the credentials are `kube:` references resolved with each person's own [RBAC](../95-reference/10-glossary.md#acronyms), and the agent's container holds nothing.

**A remote server, one per person, is stronger still, and [`rta mcp serve --http`](./65-hosting-a-server.md) is that shape.** Grants live on the server's disk; an agent with a shell on its own machine can run `rta grant allow` all it likes and be writing to a file the server never reads. There is no shell on the server, so the only way in is the protocol, and `grant allow` refuses over MCP. That closes the seam this whole chapter is about — and it closes the other one too, because with no local CLI there is no unrecorded path: every call is an MCP call, and every MCP call is in the record.

It is not free, and the costs are worth naming rather than glossing over:

| Cost | Where it stands |
| --- | --- |
| **Paths change meaning** | `fs tree`, `git status` and `--root` would describe the *server's* filesystem, not the one an agent thinks it is working in — so instead of answering wrong, the whole `fs`/`git`/`sys` families (and the parts of `net` that read or change this host's own configuration) are simply absent from a remote instance's tool list. The functionality is still gone; what changed is that gone is honest instead of silently misleading |
| **Consent needs somewhere to go** | Answered, narrowly: the [operator channel](./66-operators.md) carries consent now — `rta agent approve <id> --server`, signed under the operator's passphrase, one-shot included — so `--consent` starts beside `--http` when `--operators` names who answers. Without a roster the refusal stands: a control nobody can exercise must not pretend it works |
| **The credentials move** | Off the laptops, which is better, and onto one process with reach, which is a target. The trade is real in both directions, and authenticating callers over `--http` does not change it — see the next row |
| **It only bounds anything if it is the only route** | If the agent's own machine can reach production directly, routing rta through a server changes nothing. The containment is the network and credential boundary; rta is what makes a *useful* hole in it |

The transport itself turned out to be the easy part, as expected: MCP specifies OAuth 2.1 for HTTP, and rta is the resource server's half of it, built on the bearer-token verification the SDK rta links already ships. [Hosting a server](./65-hosting-a-server.md) verifies a bearer on every request, and with an identity provider behind it publishes the [RFC](../95-reference/10-glossary.md#acronyms) 9728 metadata naming that provider, which is how an OAuth client finds where to log in ([OIDC](./70-oidc.md)). The login itself, and the authorization server, are the identity provider's.

## What rta does not do yet, and would be right to

Stated here rather than left implied, because the gap is the interesting part of the picture:

- **The CLI writes nothing to the record.** That is right for an operator and it is also the seam an agent with a shell walks through. Recording every CLI call would drown the agent record in your own work, so what is recorded instead is the one event that matters — see below.

Detection rather than prevention, which is what the record's hash chain already is, and for the same reason: against something running as you, visible is the most that is honest — with one measured exception. A secret that is not on disk is different in kind from a check, which is what the kv store's passphrase already proved, and [the grant guard](./35-roles-consent-and-the-guard.md#the-guard-a-passphrase-in-front-of-issuance) applies the same fact to issuance: the ordinary self-grant is prevented outright, and only file tampering remains in the detection regime, where it fails closed and loudly.

## What a grant says about where it came from

A grant records whether anybody was there when it was issued, and `rta grant list` shows it:

```
CAPABILITY  RECORD  AGENT   ORIGIN   EXPIRES IN  BUDGET LEFT
kv.get      any     claude  command      59m43s  unlimited
```

| Origin | What it means |
| --- | --- |
| `form` | issued from a TUI form |
| `terminal` | issued at a command line with somebody on the other end of it |
| `command` | issued by something with nobody there: a provisioning script, a CI job — or an agent's shell tool |
| `—` | issued before rta recorded this, which is not the same fact and does not read as one; empty in `-o json`, `yaml` and `csv` |

**The column appears only when something says `command`.** On a machine where every grant was typed by hand it never shows up, and the day one was not, a column arrives saying which — the same rule the Agent column follows, for a sharper version of its reason. `rta doctor` says the same thing in a sentence, and names revoking everything as the answer if none of those was you.

All three unattended cases are legitimate and only you know which one ran, so this is reported and never refused; a provisioning script that could not issue a grant would be a worse tool.

**It can be defeated.** A shell can allocate a pseudo-terminal and be recorded as `terminal` — the tests for this feature do exactly that, with `script`, to check the other branch. It is worth having anyway: the case it catches is the ordinary one, and the ordinary one is what actually happens.

## Related

- [MCP and the safety gate](./20-mcp.md) — what an agent reaches before you decide anything
- [Grants](./30-grants.md) — per-capability, time-boxed consent
- [The record](./40-audit-trail.md) — what actually happened, and shipping it somewhere
- [Harden in five minutes](./46-harden-in-five-minutes.md) — a checklist to run once on the machine an agent will use

## Next

[Connect an agent](../10-getting-started/30-connect-an-agent.md) — register a client, name it, and check that it reached rta.
