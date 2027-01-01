# Grants

A grant is permission for **one capability**, optionally **one record**, that **expires on its own**.

It is the whole of the model. A read that aims nowhere the agent chooses is free; **everything that changes anything costs a grant**, and so does a read aimed at a destination the agent names — a host, a URL, a port, a connection. There is no flag that stands in for one. A grant is decided when you need it, for as little as you need, and then stops being true without anybody remembering to revoke it.

## Issuing one

```bash
rta grant allow kv.get db-password --agent claude --ttl 30m
```

That reads as: allow the agent `claude` to call `kv.get`, but only on the key `db-password`, for thirty minutes.

| Part | What it means |
| --- | --- |
| `<target>` | A capability ID (`kv.get`) or a plugin name (`kv`, covering all of it, destructive capabilities included) |
| `[scope]` | One record — a key, a table, a bucket — or, ending in `/`, a folder of them. Omit to cover the whole capability |
| `--ttl` | How long: `30s`, `15m`, `2h`. **Default 15m, maximum 24h** |
| `--agent` | Narrow to one named agent — the name `rta mcp serve --as` uses |
| `--profile` | Narrow to one configured connection (staging, not production) |
| `--max-uses` | Expire after this many calls that run, failures included |
| `--rate` | Bound how *fast*, as calls/window — `10/1h` |
| `--note` | Why, shown by `grant list` |
| `--from` | Instead of the target, the scope, the agent and the profile: the number of [a call that was refused](#from-a-call-that-was-refused) |

Leaving the scope out of a grant on a capability that reveals a stored value, such as `kv.get`, covers every record it reaches, so the receipt says so while the clock is running: `note: kv.get reveals the stored value itself, and with no record named it does so for every record it reaches — name one to allow only that record`. A plugin name counts the capabilities of that kind it carries. The [roster](../95-reference/10-glossary.md#terms) says it again for as long as the grant stands: `rta grant list` carries an advisory for every grant that names a whole plugin, counting what it covers, the destructive capabilities among them and the ones that reveal a stored value, so a row that reads `kv` beside one that reads `kv.get deploy-key` is not mistaken for its sibling.

**A plugin name that reaches what destroys or reveals is asked about first.** At a terminal, `rta grant allow kv` prints what it would issue (`would let claude call kv for 15m`) and the same notes, how many capabilities it covers with the destructive ones named and the ones that reveal a stored value, then asks `Go ahead? [y/N]`. Anything but `y` or `yes` issues nothing and exits 3, as a destructive command's question does, so a `&&` chain stops there, and the window starts at the yes. The team policy and the profile are read again after a yes, and a grant that would be another one by then is not issued (`grant.changed`). With the [guard](./35-roles-consent-and-the-guard.md#the-guard-a-passphrase-in-front-of-issuance) on, the question comes before its passphrase, so a no costs none. A grant issued on a server with `--server` is asked about the same way, before the operator's passphrase; the server builds that grant, so the count comes from this machine's catalogue and the question says so, and `--dry-run` shows the server's own draft. `--yes`, `-o json` and a run with no terminal go straight on, as before: the question is for the person reading the screen, not a gate.

A grant that lets an agent read the store can hand it a credential a [profile](../20-using/40-profiles.md) keeps from it: a profile's `secrets:` line maps an input to an entry, `kv:staging-db-password`, so that a call through the profile uses the password and the agent never holds it, and `rta grant allow kv.get staging-db-password` gives the agent the password itself. Nothing refuses it, since each grant is right on its own, and the receipt says what it does: `note: kv entry staging-db-password is kept from the agent by profile staging, and this grant lets it read it`, naming the connection the way `--profile` does, `staging/analytics` for one of several instances of a plugin. A folder, a capability with no record and a whole plugin say how many such entries they reach, and name the first three: `note: this grant lets the agent read 3 kv entries that profiles keep from it (…)`. An entry no profile maps, and a grant on another plugin's store, say nothing. A grant on the profile alone lets the agent use the connection without reading the credential.

A whole environment at once is `rta grant issue --profile staging --agent claude`: one grant per capability per connection, reads unless you say more, under one passphrase. [Roles](./35-roles-consent-and-the-guard.md#everything-an-environment-covers-without-writing-the-role) says what it covers and what it leaves out.

**Only a person at a terminal can issue one.** An agent that could grant itself access would be no gate at all, so there is no [MCP](../95-reference/10-glossary.md#acronyms) tool for this and no flag that makes one.

### From a call that was refused

A call that waits for you is approved with its grant in one step, [`rta agent approve <id> --ttl 1h`](./35-roles-consent-and-the-guard.md#live-consent-when-you-would-rather-be-asked), and a grant you issue yourself lets the calls that wait for it go on. `--dry-run` names them first, as does any question it asks, and the receipt says which of them no longer wait (the footer of the TUI counts them). One that was refused is on [the record](./40-audit-trail.md), and its number issues the grant it lacked:

```bash
rta grant allow --from 323 --ttl 1h
```

```
would let claude call kv.get on db-password for 1h
asked by call 323, 3m ago, and refused: no grant

Issue this grant to claude?
Go ahead? [y/N] y
claude may call kv.get on db-password for 1h (until 15:05)
call 323 was refused and stays so: claude has to ask again
```

The grant is for the agent, the connection and the records that call named, and no wider: one for each record, less those a grant with uses left covers by now. Each holds wherever a call names the record, so what `kv.rename old new` gets lets `kv.rename new old` through too. `--ttl`, `--max-uses`, `--rate` and `--note` are yours to say, `--dry-run` issues nothing, and the guard, the [team policy](./50-team-policy.md) and the longest time allowed hold as for a grant you type. Completing `--from` in your shell offers the refused calls a grant would let through, the newest first. In the TUI [`a` on the call](../20-using/20-tui.md#answering-agents) opens the same thing as a form.

**What the number stands for was written by an agent, so it is shown before it is issued.** At a terminal the question is always asked. Where nobody can be asked, in a script, in a pipe or with `-o json`, nothing is issued and the command exits `3`: `--dry-run` prints what the question would have shown, and `--yes` says that you have read it. The agent chose how long that is, so where it does not fit the window with the question under it, nothing is asked and nothing is issued.

The lines say what a grant holds a call to and what may be anything, whatever this call gave (`note: a grant holds the url alone: data, header, bearer and 2 more may be anything`), where the profile leads, with what the plugin's own section fills in beside it, and what the receipt of a typed grant says. A `warning:` says that this is not where the call would have gone when it was made, because the profile or that section was edited since. A line that takes more than one row of the window goes on behind a mark, `  │ `, so a row that begins with `note:` is rta's own and never part of a name the agent chose. All of it is read again once you have answered: if a profile or the team policy was edited, the plugin was replaced, or a grant ran out, while the question stood, nothing is issued, and the refusal says to look again.

Two of the lines are warnings:

- **The call named no record.** The grant is on every record the capability reaches.
- **The call would go somewhere else now.** The record keeps a profile's name and a [stamp](./40-audit-trail.md) of where it led, which says that it changed and not from what, so the warning says where it leads now, naming the reference each credential is read from and never its value. A call that named no profile is warned of in the same way where the plugin's own section (`s3:`) gives it something else than it did, an address for one; what the agent gave itself is no part of that. A call recorded before rta kept a stamp is warned of for want of one. A variable in the environment of the server is written in no file, and is not known here.

**A number that would not issue the grant the call lacked is refused**, with what to do instead:

- **The call wanted no grant.** It ran, failed on its own, or was refused by a [lock](./45-stop-an-agent-now.md), a rate, a path outside the roots, a bad argument or a tool rta does not offer. Nor is a call you declined allowed by its number: a no is taken back by typing the grant.
- **The row is of several calls.** A caller that is refused [many times at once](./40-audit-trail.md) has one row for the calls that got none of their own, and it does not hold what each of them named.
- **The record does not hold the whole name.** A credential in it is masked, or it was too long to keep. The refusal gives the command, with the record left for you to write.
- **It names a folder.** `prod/` covers every key under it, and the agent chose the slash. The refusal gives the command that grants the folder, if that is what you mean.
- **The record does not verify.** Whatever could write to the file could have written the call, so nothing is issued until [the chain](./40-audit-trail.md#the-chain) is whole.
- **The number names nothing.** The record drops its oldest calls as it grows and never gives a number twice. A server with a data directory of its own numbers its own calls, so the refusal names the file that was read.
- **It cannot be granted now.** The plugin is gone, the profile no longer reaches it, or the team policy forbids it.

A scope given beside the number narrows the grant to one of the records the call named; a target, an agent or a profile has to be the call's own. `--server` is refused with it: the calls a remote server refused are in [its own record](./66-operators.md).

## The four bounds, and what each is for

They compose. A grant stops at whichever is reached first.

```bash
rta grant allow kv.get deploy-key --agent claude --ttl 5m --max-uses 1
```

- **`--ttl` bounds time.** The one you always get, because it is the only bound that keeps working when you forget.
- **`scope` bounds reach.** `rta grant allow kv.get` allows the whole store. `rta grant allow kv.get db-password` allows one key. Reach for the second unless you mean the first. A record ending in `/` is a folder: `rta grant allow kv.get prod/` allows every key under `prod/`, those written later included. [How a record is compared and shown](#how-a-record-is-compared-and-shown) has the rest.
- **`--max-uses` bounds quantity.** `--max-uses 1` is the shape for a value that should be read exactly once — a deploy key, a one-time token.
  - **A call spends its use when it runs**, whether or not the capability then succeeds: a mistyped key or a backend that is down spends it too.
  - **A call refused before the gate spends nothing**, by a lock or an argument the tool does not take, and one that clears the gate and is then refused on the way to the capability gives its use back: a profile that did not resolve or fenced the call out, a credential it could not fill, a connection that did not open, or an input the host refuses once the profile and your config have filled the rest, one still missing or a value that capability does not take.
  - **An ended grant says so.** When a grant a server was running an agent's calls on has used up its uses or run out its time, the agent's next call is refused as `the grant for kv.get ended (1 of 1 use)`, or `ended` after the clock, so it learns it was allowed and is not any longer, and the record carries the same words; the code is still `core.grant.required`. A call that never had a grant, or one a restarted server has no memory of, says `no active grant`.
- **`--rate` bounds speed.** `--rate 10/1h` allows ten calls in any hour and tells the agent when to come back. A session that has gone wrong slows to something you can notice, rather than draining at machine speed. Each call is kept in the grant file while it is inside its window, and the first write of the file after it leaves drops it, whichever grant that write is for; the file holds about ten thousand of them across every rate-limited grant; a rate in the thousands a day on many grants at once can fill it, and the call that finds no room is refused with a message that says so and which window is the longest.

A grant typed over one that stands, for the same target, record, connection and agent, takes its place on its own terms: nothing of the old one's time, uses, rate or note carries over. The receipt and `--dry-run` say what it takes the place of, `replaces the grant on deploy-key issued 2m ago: 8h left, 1 of 1 use, note "deploy"`, for one on a server with `--server` too. `rta grant renew` moves the deadline of a grant and keeps the rest ([Seeing and taking back](#seeing-and-taking-back)).

The last one is worth dwelling on. Time and quantity both fail the same way: an agent in a loop exhausts them immediately and correctly. A rate limit is the only one of the four that turns a runaway into something a human can catch while it is happening.

### How a record is compared and shown

A record is the key, path or name a grant's scope names. Each rule below exists because a record that looks like another one is the easiest way to be granted something you did not mean.

- **A folder never climbs out.** `prod/` never covers a key that climbs back out — `prod/../staging/db-password`, or any spelling a server decodes into that, `%2e%2e` and `..%2f` among them. Name such a record whole if you mean it; a folder never sweeps one in.
- **White space counts.** A record is compared as the call spells it, white space included: a grant on `db-password` does not cover ` db-password` or `db-password` followed by a no-break space, which a store reads as another key and a web server as another path, so a call naming one asks for its own consent. A record that is only white space names nothing and is refused, by every way a grant is issued, and a refusal an agent gets for a call naming one offers no command for it.
- **An audit refuses a host it would not audit as given.** An audit whose record is a host, a domain or a namespace refuses one with white space around it, since no such name has any, rather than audit the name without it: `audit web`, `audit mail` and the `audit kube` checks alike. `audit web` refuses two more kinds of host, rather than audit a different name from the one given. One holds a character that draws as nothing, wherever it stands: the request would drop it before the name resolves. The other is in anything but ASCII, typed or percent-encoded: the request folds it into another name, a fullwidth digit into its digit and an ideographic full stop into a dot. An internationalised name goes in its `xn--` form, the name the request resolves.
- **The grant commands take a record exactly as you give it.** `grant allow`, `grant renew` and `grant revoke` do, so the command a refusal offers for such a call, quoted for your shell, grants that call's record and not the one it looks like.
- **A record is shown the way it is compared.** A record with white space in it, or with a character that draws as nothing, is shown quoted as a JSON string, each such character written as the escape of its code point, wherever you answer for one: `agent pending`, `agent show`, the answer and `grant list` alike. So is one that holds the text of such an escape, `\u00db`, whose backslash is then doubled. A record shown as it is never begins with a quotation mark, so no two are ever shown alike.
- **A host in anything but ASCII is shown with its ASCII form.** In those places too, the record is followed by the host's `xn--` name in parentheses: `github.com` written with a Cyrillic letter for its i draws as the real one in nearly every font, and `https://github.com/` written so is shown as the record followed by `(xn--gthub-n2e.com)`. The host of a URL, a bare host and a host with a port are all read, and a name the request would map first is mapped, so a fullwidth letter is shown as the ASCII letter it becomes. A record in ASCII is shown as it is, and a key or a path is never read as a host.
- **The record is the one to answer for.** `agent log` shows the records each call named the same way, in a record column, and the agent record keeps them exactly as the call spelled them. The arguments shown beside a record, in `agent log`, in the would-do column of `agent pending` and on `agent show`, are kept as a model may read them, without the zero-width, direction and tag characters, so an argument can read as the bare record where the record beside it is shown padded.

## Naming the agent

```bash
rta grant allow pg.query --agent claude --profile staging --ttl 1h
```

A grant is for one agent, and there is no grant for every client: consent given while pairing with one editor should not silently follow the agent running in a CI container. Leave `--agent` out and rta fills the name in when this machine knows exactly one agent — one that has connected, or that already holds a grant — asks which when it knows several (`grant.whichagent`), and refuses when it knows none (`grant.noagent`), since a grant for nobody would be a row `grant list` shows and the gate ignores.

The name comes from `rta mcp serve --as <name>`, which `rta mcp install` sets for you. Both halves name the same thing on purpose.

An empty agent on a grant is not a wildcard — it matches a server started without `--as`, and nothing else. Matching is exact in both directions, which is the same rule `--profile` already used.

## Seeing and taking back

```bash
rta grant list                       # what is allowed right now
rta grant renew kv.get db-password   # push out the deadline
rta grant revoke kv.get db-password  # take it back now
rta grant revoke kv                  # or all of it
rta grant revoke kv.get --agent claude --exact   # the one grant naming no record, on the base connection
```

Each selector narrows, and one left out matches every grant: `grant revoke kv.get` takes back the grant on every record, every connection and every agent, and a plugin name everything inside it. An environment's name is every connection in it: `--profile staging` takes `staging/analytics` with it, and `--profile staging/analytics` names that connection alone. `--exact` makes the selectors name one grant — a record, `--profile` or `--agent` left out means the grant naming none, and a plugin name its grant on the whole plugin alone — which is the only way to name the grant on no record, or on the base connection, without taking its neighbours with it. `grant renew` takes it too. In the TUI, `x` and `n` on a row of `grant list`, or of the `granted` table of its `--detail` page, act on that row's grant alone, as `--exact`, and `x` on a [roster](../95-reference/10-glossary.md#terms) read with `--server` does so on that server: one older than the switch would read it as absent, so it is asked first and refused rather than trusted. `n` is not offered on such a roster, since `grant renew` takes no `--server`: a renewal of that server's grants is made there.

A name that no capability or plugin answers to, and that matches no grant, is refused as `grant allow` refuses it, with the nearest grant that does stand, because a mistyped name that read as "no active grant" would leave the grant in force and the operator believing it gone. With `--server` the server answers from its own plugins, which this machine cannot see. A grant for a plugin that has since been removed is still taken back.

**A revoke or a renewal that names a grant nobody holds is an error too**, `grant.notfound`, and exits `1`, in a preview as well: a script that takes back a grant under a misspelled agent must not go on as if it had. It says what it was narrowed to, the record or the agent it was a slip of the keyboard from, `did you mean tok?`, with the call that names it, and what still stands for that name (`still standing: kv.get tok for claude (14m left)`). A wider grant that covers the one you named is said the same way, with the revoke that takes it. `grant revoke --all`, and `grant renew` with nothing named, ask for whatever there is: with no grant active they say so and exit `0`, so a script that wants no grant left ends on `--all`.

`grant revoke` lists each grant it took back with the `grant allow` line that would issue the same one again, for the time and the uses it had left, note included, and when the grants taken back are exactly what one `grant issue --profile` call issues it names that call once, with the class, window, bound and note it was given; a set that is less than that, or was issued by hand, gets the lines alone. `grant renew` moves a deadline out and never in: a renew that would shorten a grant says `nothing renewed` and leaves it. Allowing a whole plugin, as `rta grant allow kv`, says how many of its capabilities need a grant and which of them destroy something, because that short command is the one place a grant is broad without looking it. `rta grant list --agent claude` is one agent's grants.

`grant list` is one line per grant at a terminal: the target, the record, the agent, and what remains of the time and of the uses. A connection, a role, an origin of `command` and a plugin that was replaced each get a column the day one grant has it, and not before. A [tile of the dashboard](../20-using/20-tui.md#the-landing-dashboard) is the same line in fewer cells, the agent beside the target, so that the record is what a short line cuts and never who holds the grant. A pipe, `-o json` or `--detail` shows every field, the deadline as an exact time and your `--note` among them, and `--detail` adds the plugin build each grant is bound to: the short digest of the plugin's artifact, or `built in`. A grant whose plugin has been replaced since it was issued is marked `(replaced)` on every listing of this machine's grants, and one whose plugin rta no longer loads `(not loaded)`, each with a warning beside the rows saying what fixes it. A roster read with `--server` is judged by that server, against the plugins that answer there, which this machine cannot see, and carries the same marks and warnings; a server on an older rta sends no verdict, and each of its grants is marked `(unknown)`. It is the answer to "what can an agent do right now", and it is the one screen worth checking before you walk away from a machine with a server running.

A grant taken back while a call it let through is still getting its connection ready, its credential read or its forward opened, stops that call too, as `core.grant.withdrawn`. So does a grant that comes to its end in that time, and switching to another environment. A profile that is removed or aimed elsewhere meanwhile stops the call as `core.profile.moved`, and there an approval stops with it: it was for the connection the person was shown. An approval does not outlast a switch to another environment either, which stops the call as `core.consent.moved`. A call that is already running is not cut off.

Revoking takes back what grants gave — it does not touch the ungated read tools an agent's token still opens. When the need is "this agent makes no call of any kind until I say so", that is a [lock](./45-stop-an-agent-now.md): `rta lock add <name>`, effective on its next call, no restart.

## Bound to a task, not to a process

The server is per-session by construction, so the question of how long an agent's reach lasts is answered by the permissions, and those have their own clocks rather than the process's:

| Bound to a task by | What it does |
| --- | --- |
| `rta grant allow … --ttl 30m` | Consent that expires on its own, whatever the server does |
| `rta grant allow … --max-uses 5` | Consent that runs out by use rather than by clock |
| `rta use staging` | While it is on, every *other* environment is refused whatever grants exist, as [Profiles](../20-using/40-profiles.md#switching-authorizes-nothing) explains |
| `rta grant revoke --all` | The end of the task, without touching the client |

Restarting the server changes none of it. That is deliberate: a deadline that ended when a process did would be a deadline your editor could reset by crashing.

## What a grant does not do

- **It does not survive the plugin it names being replaced.** A grant on a plugin's capability records that plugin's artifact digest, so swapping the binary under the same name stops it covering anything. Built-ins have no separate artifact and carry no digest. Upgrading or rebuilding a plugin is such a replacement: `grant list` marks every grant standing on the old build `(replaced)` and `rta doctor` warns of them, because an agent refused under one is told only what an ungranted call is told. Issue it again after the upgrade with `rta grant allow`; `grant renew` moves the deadline and never rebinds a grant. A server that was open through the upgrade goes on with the old build. What you issue since covers nothing there, and what you issued before still counts there: what issues a grant, `grant list` and `rta doctor` name its agent, its pid and the plugin, and reconnecting the client puts both right. An rta screen that was open through the upgrade is behind in the same way. It has not read the new build, so what you issue on it is for the old one: it says so where you issue it, and you start rta again before you issue the grant there. Its `grant list` goes by the build installed now all the same.
- **It does not widen a path root.** Path confinement is checked separately, on every path argument.
- **It does not survive a ceiling.** If a `.rta-policy.yaml` says `max-ttl: 15m`, a `--ttl 2h` grant is clamped to 15m and told so.
- **It does not widen what a profile reaches.** A profile entry that states [`only:`](../20-using/41-profiles-in-depth.md#what-a-fence-holds-exactly) holds every call made through it to that list, whatever the grant says, and the grant is on the connection as fenced: editing the list re-aims it, and the grant is asked for again.
- **It does not authorize a profile you have not configured.** `--profile staging` matches the connection named `staging`, exactly.
- **It does not make an unusable profile usable.** A profile that `rta profile list` marks `invalid` — a stale pin after a plugin rebuild, a key nothing reads — is refused on every call, whatever grants exist. The agent is told only that the profile cannot be used as it is configured, as `core.profile.unusable`, with nothing of why, so your configuration cannot be read off the refusal; its hint sends you to `rta agent log --detail`, where the row for that call says what is wrong. The grant is issued all the same, and its receipt carries a note with the reason and the fix, because you are the one who can act on it.
- **It does not blur instances.** When an environment holds several connections to one plugin — `pg` and `pg/analytics` — a grant names exactly one (`--profile staging/analytics`), and asking for the bare name is refused with the list rather than resolved into a consent you did not give. Each grant pins the instance it was issued against, so re-aiming that one connection revokes exactly that grant.

## Related

- [Roles, consent and the guard](./35-roles-consent-and-the-guard.md) — a day of grants under one word, answering a parked call, the file's seal, and a passphrase in front of issuance
- [Team policy](./50-team-policy.md) — a ceiling nobody on the team can raise
- [Profiles](../20-using/40-profiles.md) — what `--profile` is naming

## Next

[The record](./40-audit-trail.md) — what agents actually did with what you granted.
