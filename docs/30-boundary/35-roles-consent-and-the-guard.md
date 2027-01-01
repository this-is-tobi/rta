# Roles, consent and the guard

[Grants](./30-grants.md) is the everyday page: issuing one, the four bounds, seeing and taking them back. This page is what a team or a careful person adds on top: a role that issues a day of grants under one word, live consent for when you would rather be asked than refuse, the file the grants live in, and a passphrase in front of issuing them.

## Roles: a day of grants under one word

A grant is one target. A day of work is a dozen, and with the guard on that was a dozen passphrases. A **role** is the list, written once, and `grant issue` is that list issued to one agent under one prompt:

```yaml
# ~/.config/rta/config.yaml — yours
roles:
  dev:
    ttl: 8h
    grants:
      - kv.get db-password
      - pg.query --profile staging --rate 100/1h
      - note
```

```bash
rta grant roles                      # what this machine can issue, every line of each, and the window each will really get
rta grant issue dev --agent claude   # every line, one passphrase
rta grant list --role dev            # what stands under it
rta grant renew --role dev           # move the whole bundle's deadline, one passphrase
rta grant revoke --role dev          # take the whole bundle back
```

Each line is in the grammar `rta grant allow` takes — a target, an optional record, and `--profile`, `--ttl`, `--max-uses`, `--rate` or `--note` — and is built and checked exactly as a typed grant is: the target has to exist and need a grant, the [ceiling](./50-team-policy.md) caps and forbids each line, the guard signs each grant, a [lock](./45-stop-an-agent-now.md) still overrides all of them. The grants last `--ttl`, else the role's `ttl:`, else twelve hours; a line with its own `--ttl` keeps the shorter. `grant list` shows the role on each row. `grant issue` stops at the first line it refuses, on the day the role is needed; `rta config check` names every one in your config file ahead of that day, less what the ceiling forbids, and `rta doctor` those of the policy files as well.

**The bundle has no id of its own.** It is "role dev, issued to claude", and that pair already names it: the grant file keeps one row per target, record, connection and agent, so issuing a role whose lines already stand refreshes them rather than doubling them. A line that replaces a grant you issued by hand — with an hour left, say, under the role's twelve — is a widening you did not type, so the receipt says what each line replaced, before the passphrase asks for anything. `revoke --role` says what still stands afterwards, computed rather than promised.

**A role is not something an agent holds.** The agent still presents its `--as` name and the gate still reads grants; the role name on a grant is your bookkeeping, signed with the rest so a grant cannot be re-filed under a role it was not issued under. Revoking a role is not a lock: the agent may be granted things again a minute later.

**A role from the team's file is somebody else's list.** `.rta-policy.yaml` may carry `roles:` beside the ceiling that bounds them, so a team shares the bundle and the limit in one committed file. That file grants nothing by existing — a person issues the role, at a terminal — but an edit could widen a role a person then issues with one word. So a team's role is issued at the command line only, where its lines are printed before the passphrase asks for them, and with the guard off it wants `--yes` after `rta grant roles <name>` has been read. A line that names a whole plugin, `kv` among them, is every capability of it, so `rta grant roles <name>`, the lines printed before the passphrase, the dry run and the receipt each say how many capabilities it covers, which are destructive and which reveal stored values, in the words `rta grant allow kv` uses; the receipt of a grant issued on a server with `--server` says it too, as that server counts it. Your own roles, in your config or your policy file or a file you named with `RTA_POLICY`, ask nothing extra: you wrote them. The same name in two files is refused rather than resolved by precedence, and `rta doctor` says so ahead of time.

### Everything an environment covers, without writing the role

A role is a list somebody wrote. When the list is "everything this environment covers", `grant issue` reads it for you:

```bash
rta grant issue --profile staging --agent claude                  # its reads, on every connection
rta grant issue --profile staging --agent claude --safety write   # and its writes
rta grant revoke --profile staging --agent claude                 # the whole bundle back
```

Give a role or `--profile`, never both and never neither. The grants are the ordinary ones: one capability on one connection each, built and checked as `grant allow` builds them, listed before the passphrase and signed under one. They last `--ttl`, else twelve hours.

**It is expanded when you issue it, and never stored as a pattern.** A grant row binds one capability to one connection and one plugin build, with no wildcard for any of them, because a stored "everything staging covers" would follow the name to whatever the environment holds next month — a plugin it gains, a connection it is repointed at. So the environment is read once, when you ask, and what is signed is the rows. A plugin added to it tomorrow is covered by nothing until you issue the bundle again. An environment holding two connections to one plugin, `pg` and `pg/analytics`, is two rows of each capability, each pinned to its own connection, and every connection is in the listing.

**Reads unless you say more.** `--safety read` is the default, `write` takes in the writes and `destructive` what destroys, each class taking in the ones before it; the class is how far the bundle reaches and never a target. A capability that reveals a stored value is classed a write, so the default bundle hands over no secret, and `--safety write` names each one beside what it means with no record named: every record it reaches. The receipt names every destructive capability too, and what the next class up would add.

**What the ceiling forbids is skipped, and named.** A role is somebody's list, so one forbidden line refuses the whole role. Here nobody meant any one row, so a capability the [team's ceiling](./50-team-policy.md) forbids on a connection — `never`, `never-profile`, or `require-scope`, which a row naming no record cannot satisfy — is left out and listed with the rule and the file, and the rest is issued. Only a bundle with nothing left is refused, in the ceiling's own words.

**What it cannot cover, it counts.** A capability for the person at the terminal is never a tool, and one that takes no profile cannot be a grant on a connection; both are counted in the receipt, and the ones among the second that need a grant of their own are named, since those are what somebody may think the bundle gave. A plugin the environment configures and this machine has not installed is said too.

**`--max-uses` and `--rate` bound each grant on its own, not the bundle**, so ten uses on a bundle of twenty is up to two hundred calls, and the receipt says so beside the number.

**The grants carry no role**, so the bundle is named by what it is: the agent's grants on that environment. `rta grant revoke --profile staging --agent claude` takes them back, every connection of the environment included, and `rta grant renew` with the same two moves their deadline — and both take whatever else that agent holds there, however it was issued, which the receipt's last line says with the exact commands. Issuing the bundle again replaces the grants it matches, and the receipt says how many were standing and where they came from.

**It is local.** The [operator channel](./66-operators.md) signs one grant per envelope, and a bundle is read from the config and policy of the machine it is issued on, so `grant issue` takes no `--server`, for a role as for an environment. To issue to a remote server, `grant allow --server` issues one grant at a time.

## Live consent, when you would rather be asked

Off by default, and an option of the server, so it goes into the registration:

```bash
rta mcp install claude --consent --consent-notify
```

(`rta mcp serve --consent --consent-notify` is the same two flags for a server you start yourself.) With `--consent`, a call that needs a grant nobody issued is **parked** instead of refused. You answer it:

```bash
rta agent pending
rta agent show                 # everything about the parked call, including what it would do
rta agent approve              # shows the call, asks `Approve once? [y/N]`, and runs it on a y
rta agent deny
```

With one call parked the id is optional at a terminal: `rta agent approve` shows what the call is and asks, and anything but `y` or `yes` — an empty line, `n`, a closed input — leaves it parked and says how to deny it. With several parked, `show`, `approve` and `deny` list them and answer none: name one, as in `rta agent approve 5473aa62`. Where there is no terminal, under `--yes` or in a script, the id is always required, so a script never answers a call it did not look at.

A call to a capability whose answer is a stored value, such as `kv.get`, says so on the page and on the card above the question, in a `reveals` row under the capability: the stored value itself, not a masked copy, which becomes part of the agent's context. On a terminal the queue and the page give its [safety class](../95-reference/10-glossary.md#terms) as `reveal`, and the queue says `reveals the stored value` under `Would Do`. In a pipe and in every `-o` format but the pretty one the class stays `write`, the one every gate reads and an answer is bound to, and `rta agent pending` says the rest in a `Reveals` column beside it. The row comes from this machine's own catalogue and not from the request, which the agent's server wrote. A call read from another server with `--server` has only the request: `write` there is the class of a call that changes something and of one that hands over a stored value, so the queue says `may reveal a stored value` of one with no preview, and the `reveals` row of its page and its card says that the server does not say. The queue's `Would Do` column holds a call's preview. On a terminal a call with no preview that names no record either says there what it was called with, its first arguments in quotes, as in `with title "second"`, and the list of a command that asks which of several calls you mean says it too: two notes an agent wants to add are otherwise the same row twice. In a pipe and in every `-o` format but the pretty one the column is empty for it, and `rta agent show <id>` has every argument. A terminal too narrow for the whole table gives up the time a call has left first, and names it under the table: the id stays, since it is what `approve` and `deny` are given. Where every waiting call came through one [hosted server](./65-hosting-a-server.md), its name is the same on each row and goes before the time; it stays as soon as two of the calls came from different agents. From a hundred columns up the time stays too, and what the call would do is cut for it.

What a waiting call is about is never cut to fit. A `Record` too long for its column goes on under itself, so the host of a URL, the environment a key is in and a character nobody would see, written out as `\u200b`, are all in the queue, whatever the width of the column and whoever else is waiting: an agent writes its own records, and could write around whatever a cut would keep. One of more than 240 characters is drawn by its two ends, with how many are left out said between them, and `rta agent show <id>` has the whole of it, as a pipe and every `-o` format but the pretty one have in the queue itself.

A destructive call is previewed before it parks: rta runs the capability's own `--dry-run` and shows the result on the request, which changes the question from *"may this agent call `note.rm`"* to *"may it remove **this note**"*. The preview is not optional, and it is bounded to built-in capabilities, whose dry runs are cheap and honest about `DryRun` by test — a plugin's handler is never run to answer a question about it.

Approving runs that one call. It does not create a standing grant — if the agent asks again, you are asked again. That is the difference between consent and permission, and rta keeps them separate.

An input that asks for a password or a token, and what looks like one in any other argument, is masked on the card and on the page as it is in the record, so neither is the whole of such a call. A `masked` row names those arguments, since a yes allows that part too: an agent writes its own arguments, and can make any text look like a credential. Two calls that differ only there are two questions, with nothing on the page to tell them apart but the id.

An answer is to the call as it was shown, and one that would run with anything else by then is refused as `core.consent.moved`. It is not to what the call points at: a file that an argument names is read when the call runs, and a preview says what the call would have done when it was asked about.

A grant is an answer as well. While a call waits, the server asks its gate about it again as soon as the grants change, and a grant that covers the call lets it go on within a moment, however it was issued: `rta grant allow`, `rta grant issue`, or the answer to another call. Which calls that is stands in the question before you answer it, a card or a passphrase, and in every `--dry-run` (with `--server` [in the dry run alone](./66-operators.md#issue-grants-from-your-machine)):

```
would let claude call note.add for 15m
1 waiting call would go on:
  claude's note.add (request d0e17006) with title "second"
```

The receipt says which of them no longer wait, and so does the refusal where only some of the grants could be written, or where the answer they came with could not. It looks at the queue for two seconds at most, and a call that should have gone on and is still there then is a warning: its server goes by the plugins and the guard it started with, so reconnect the client that asked. Where the answer could not be written it is a line of the refusal, and that tells you to reconnect only where a server open for that agent is known to run another build or to have started under another guard: what kept the answer from being written can keep the call waiting as well, and then it goes on by itself.

The decision is the one the gate makes of any call, whole: a grant for another record, agent, profile or plugin build lets nothing through, nor does one that expired before the server looked, one the guard's passphrase never signed, or any grant at all while the agent is [locked](./45-stop-an-agent-now.md). It spends one use, so a grant with one use lets one of the waiting calls go on and the others wait. With a `--rate` they go on one after the other, as fast as it allows and for as long as they wait. What runs is the call that was parked, with the arguments and on the connection you were shown. Where you answer at the same moment, one of the two lets the call through and never both: your answer counts first, a denial included, and the grant keeps its use. `rta agent log` says `grant` of such a call and names the grant and the request, and `approved` only of one that you answered.

An agent that sends the same call again while the first one waits adds no second question: identical calls share one, so its retries do not fill the queue. The queue holds eight questions, so that it stays a list somebody reads: one agent can have six of them, which leaves room for the others, and two that were sent alike but for a token or a password, which you are shown masked. Alike is what the agent sent, and not what you read: two calls through a connection can show you the same where one spells out what the connection fills in for the other, and are two questions, since the agent would otherwise learn from a refusal what your connection sets. For the same reason a call is too large to be asked about by what was sent, past 128 KiB, and not by what is filled in. A call past that is refused like any other without a grant, and its row in `rta agent log` says that nobody was asked, and why. When more than one waits, `rta agent pending`, the page of `rta agent show` and the last line above the question say how many, as a number that reads `99+` past 99, and that approving runs one of them. It is the newest whose client is still waiting, since a client that gave up on a call and sent it again reads the last one. The others are refused as `core.consent.spent`, which tells the agent that the approval went to an identical call, whose result it is to use. That call can still be stopped before it runs, by its client or by a lock, and the agent is told that there is no result then, and that calling again asks you unless a grant covers the call by then. A call whose request something else took off the queue before it could go on is refused as `core.consent.gone`. A denial refuses them all. With `--ttl` or `--role`, the others go on as well where the grant issued with the answer covers them, each spending a use of it, as a call sent a moment later would. So do they by a grant that you issue on its own. It lets on as many of them as it has uses for, and as its `--rate` has room for at that moment, and the rest are refused: the request they waited on is settled. The list of what would go on counts each of them, as in `(request 1765bd21, 5 identical calls)`, and where not all of them could run the receipt says for how many there was room.

When several identical calls waited on an approval, the row of each in `rta agent log` names the request they waited on, and says whether the approval ran it. If a call's client goes away between your answer and the start of the call, nothing runs and the row says so, whether it was the approval or a grant issued with it that let the call go on. Two servers sharing one machine keep a question each, as do two credentials of [one hosted server](./65-hosting-a-server.md) that send the same call, and an answer to one is no answer to the other.

A hosted server can answer several credentials under one name, so the queue, the page and the question name the credential that asked as well: `note.rm 3 — gateway (ci-bot) asked 12s ago`. Both are whole in the queue: an `Agent` or a `Credential` too long for its column goes on under itself, as a `Record` does. The answer is bound to it, as it is to the agent. If that credential, its agent or both are [locked](./45-stop-an-agent-now.md), the answer names each lock and the command that lifts it, since the call is refused as long as one of them stands. A grant is not about one credential: it names the agent, which is every credential of that server, so with `--ttl` or `--role` the question says that it goes beyond the one that asked.

`rta agent approve <id> --ttl 1h` also issues the grant the call was missing, for the record it named and no wider — a grant for each record when it names several, as a `kv.rename` names the key and where it goes. A call naming a record ending in `/` — a folder to a grant, `https://` included, and the agent chose it — is released on its own and no grant is issued; the answer names the `rta grant allow` calls that issue them on purpose, if every record under the folder is what you mean. A call naming a record that is only white space is released on its own too, since no grant can name that record: `grant allow` refuses it, and `grant revoke` and `grant renew` could never take one back by it. The team's ceiling holds the answer record by record, as it would hold each grant. Each grant is built and checked as `rta grant allow` builds and checks one, on the connection the call was made through, so what that refuses, a `--ttl` it cannot read or an agent's name it would not take among them, issues nothing here either, and the call is released on its own with the reason beside it. The grant is on the capability the call named, by its ID: a call parks naming one, so a request naming a whole plugin, which something other than rta wrote, is answered with no grant. Its window starts when it is written, after the guard's passphrase if one is asked for, so the time the answer promises is the time the grant has. It is written before the call is released: where another process keeps the grants in use for two seconds, the command fails with `core.grant.lock`, nothing is issued and the call still waits; a call that stopped waiting while you read or typed is refused with no grant issued, and one that stops in the moment between the two fails the command with `agent.approve.unreleased`, which says the grant was issued and stands and names the `rta grant revoke` call that takes it back. On a plugin's capability the grant is bound to the plugin's build as it is now, exactly as `grant allow` binds it, so the next call within the window runs; the answer refuses to issue one, and says so, when rta cannot say which binary answers for the plugin.

`rta agent approve <id> --role dev` issues the whole of the role the call's line belongs to, as `rta grant issue --role dev` would, and then releases the call; `rta agent show` names the role when one covers the call. The team's ceiling is asked about the call before anything else, a dry run included, so a call it forbids issues no part of the role. Issuing the role can take the guard's passphrase and as long as typing it takes, and should the call stop waiting meanwhile, the command fails with `agent.approve.unreleased`: it says the call was not released, and why, that the role was issued and stands, and the `rta grant revoke` call that takes it back.

`--consent-wait` bounds how long a call waits before it is refused anyway (default 90s). For a server on another machine, [`rta agent watch`](./66-operators.md#stay-open-and-answer) stays open and puts each call to you as it comes. The agent is then refused as `core.consent.expired`, told that the operator did not answer within the wait and to retry if they are at the machine, and the record says `nobody answered within 90s`. `--consent-notify` rings the desktop once for a question, with the capability and `rta agent approve`, never an id: it tells you what is waiting, and the command to run does the rest. `rta mcp ring` rings it once now, so that you see whether it shows. On macOS it comes with a sound and under the name of Script Editor (in your language), the app behind `osascript`, so that is the one to allow in System Settings > Notifications, and a Focus holds it back. A click on it opens that app, where there is nothing to do. With [terminal-notifier](https://github.com/julienXX/terminal-notifier) installed (`brew install terminal-notifier`), rta rings through it instead, and a click brings back the terminal or the editor that the server was started from. Its notifications can also stay on the screen: with the alert style Persistent, in System Settings > Notifications > terminal-notifier, one stays until you close it or the call waits no longer, when rta takes it away. Run `rta mcp ring` once after installing it: macOS asks whether terminal-notifier may send notifications, and no server ever does, so until you have allowed it the notification comes from Script Editor as before.

A call that names a [profile](../20-using/40-profiles.md) is asked about the connection that profile names when the call parks, and approving runs it on that connection or not at all. The page shows what the connection fills in where the agent gave nothing, and for a value it takes from a store the name of the entry, which nothing reads before you answer. If the profile is edited while the question waits, so that it names another connection by the time you answer, the call is not run: the agent is refused as `core.profile.moved`, told that the connection changed while it waited, and its next call asks you about the connection as it is now. The row in `rta agent log` says the profile was edited while the call waited. A grant `--ttl` issued with that answer is pinned to the connection you were asked about, so it does not cover the edited one either.

**On for what `rta mcp install` registers, off for `rta mcp serve` started by hand.** A registration is a server on the machine of the person who just made it, and without consent the loop this is for — the agent is refused, you allow it, it retries — had no answer anywhere but a shell, typing back a grant read out of the agent's chat; `rta mcp install --no-consent` registers one that refuses instead. A server started by hand, or over `--http` for a team, may have nobody watching, and a call parked there is worse than a refusal: the agent hangs, nobody sees it, and the timeout is the only thing that resolves it. Turn consent on for it when someone is — or, for a remote server, when [the operator channel](./66-operators.md) gives its enrolled operators a way to answer with `--server`.

The same three commands take `--server <name>` to answer a call parked on a remote server, as a signed call over [the operator channel](./66-operators.md) — where, unlike here, even the one-shot answer costs your operator key's passphrase, because "an agent with a shell could have done this anyway" is true at your terminal and false across a network.

## The file, and why it is sealed

Grants live in `~/.local/share/rta/grants.json`, and the file carries a tamper seal.

The seal stops a forged line from a process that cannot read the key. It does not stop an agent that can run `rta grant allow` itself — which is why every grant also records [whether anybody was at the terminal when it was issued](./10-the-boundary.md#what-a-grant-says-about-where-it-came-from).

The reason is asymmetry: **a forged line in a grant file *adds* permission.** Anything that can write that file can write itself an allowance, and rta would honour it. So the file is sealed, and a grant file that does not verify is not honoured — `rta doctor` says so plainly rather than failing quietly.

This is exactly why a [team policy ceiling](./50-team-policy.md) needs no seal: it can only ever subtract, so the worst a hostile edit achieves is making rta refuse more.

## The guard: a passphrase in front of issuance

The seal's limit above has an answer, and it is opt-in:

```bash
rta grant guard on
```

From then on, issuing or renewing a grant asks for a passphrase — including `rta agent approve --ttl`, which also mints one. A grant on a whole plugin that [asks first](./30-grants.md) asks before the passphrase, so a no costs none. A passphrase being set, here and for [the operator key](./66-operators.md), needs at least eight characters, counted as characters and not bytes, because the key it wraps sits in a file that can be copied and a short passphrase then falls to guessing offline; there is no flag to waive it, and a key wrapped under a shorter one before the rule keeps opening. Every grant is signed with a key that exists only encrypted under that passphrase, and a grant without a valid signature is not honoured. The difference from the seal is one of kind, not degree: the seal's key sits on disk where anything running as you can read it, while the guard's passphrase lives in your head. An agent that runs `rta grant allow` from its shell is *refused*, however it invokes the binary — the ordinary self-granting path moves from detection (the Origin column, after the fact) to prevention.

Honest edges, stated rather than implied:

- **Enabling and disabling both clear the grant file.** Grants issued without a passphrase would be laundered by blessing them wholesale, and signatures with no guard beside them read as tampering. Grants last a day at most; re-issuing costs minutes.
- **Revoking never asks.** Taking authority away is the fail-safe direction, and an incident is the wrong moment to demand a secret.
- **A forgotten passphrase costs at most a day.** `rm` the guard state, `rta grant revoke --all`, `rta grant guard on` with a new passphrase — loud, bounded, and no secret is ever recoverable from disk.
- **File tampering stays in the detection regime.** Something running as you can still delete the guard's state or swap its key; every such rewrite rta can notice is refused loudly and fails closed. A verification key swapped for one the passphrase does not unlock is refused at the next unlock as `core.guard.tampered`, before you sign anything into a file that trusts someone else. The cheapest rollback is worth naming: deleting the guard state *and* the grant file together leaves a machine indistinguishable from one where the guard was never enabled. A running [MCP](../95-reference/10-glossary.md#acronyms) server pins the guard state at startup and refuses every grant-gated call if it weakens mid-session — which covers exactly the session the attacker is talking through. `rta doctor` names each server open that refuses for this, with its agent and pid: reconnect the client if you changed the guard, and look at `rta agent log` first if you did not. The receipt of a grant and `rta grant list` name them too, for the agents the grants are for. The doctor also notes one started before you turned the guard on, which checks signatures as any server does and has nothing pinned until its client is reconnected. Across restarts nothing on disk can testify, and [the boundary chapter](./10-the-boundary.md) owns what remains.
- **One-shot consent answers stay passphrase-free.** `rta agent approve <id>` without `--ttl` releases exactly one already-parked call — something an agent with a shell could have run directly — and every such call is in the record. The guard prices authority that *outlives* the conversation; the harness deny list from `rta audit clients --fix` is the layer that stops an agent answering its own questions at all.
- **The passphrase never travels on the command line.** `--passphrase` is refused from the CLI — argv is readable by every process you run and lands in shell history — so the channels are the prompt and the TUI's masked field, both of which land nowhere. Because no run takes it, `--help`, shell completion and `rta explain` do not list the flag; typing it anyway is refused with the way to answer instead, by every command that declares it, the operator key's included, and whether or not that run would have asked for it: with the guard off, `rta grant renew --passphrase …` is refused as `rta grant allow --passphrase …` is, before anything runs.
- **There is no environment variable for the passphrase, and there will not be one.** The kv store accepts `RTA_KV_PASSPHRASE` because some setups need unattended unlocks, and `rta doctor` warns about the inheritance. The guard exists for the opposite trade: issuance is rare, attended, and nothing an agent inherits may satisfy it.

`rta grant guard status` says whether it is on, since when, and under which key; `rta doctor` carries the same fact.

### Remote mode: a guard whose keys are elsewhere

For a machine whose humans are not at its terminal — an `rta mcp serve --http` gateway — the guard has a second shape: `rta grant guard remote operators.txt --url https://rta.example.com` enrolls the public keys from an operator [roster](../95-reference/10-glossary.md#terms) (minus any `role=read` rows — a watching key is not a signing key), bound to this server's canonical URL, and from then on a grant is honoured only when one of those keys signed it for this server — the URL sits inside the signed authority, so a fleet sharing one roster stays many trust domains: a row signed for staging is refused on prod however its bytes travel. No key material lives on the machine at all: nothing to steal, no passphrase to phish out of a server process, and `rta grant allow` at its own shell finds nothing to unlock — refused by construction, which on a remote server is the boundary completing itself rather than a gap. Issuance happens from an enrolled operator's own machine over [the operator channel](./66-operators.md), each grant signed there under that operator's passphrase and attributed to their roster label in the listing's Origin column. Turning remote mode off asks for no passphrase — there is none here to ask for — so it costs presence at the machine's terminal, and clears the grants the operators signed, the same clean-slate rule as every other guard transition.

## Related

- [Grants](./30-grants.md) — the everyday page
- [Connect an agent](../10-getting-started/30-connect-an-agent.md) — consent needs a server you started with `--consent`

## Next

[The record](./40-audit-trail.md) — what agents actually did with what you granted.
