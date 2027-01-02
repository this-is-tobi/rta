# The record

Grants say what may happen next. The record says what already did — one line per call that arrived over [MCP](../95-reference/10-glossary.md#acronyms), one per authority change an operator made over [the remote channel](./66-operators.md), refusals included.

```bash
rta agent overview    # the last hour at a glance
rta agent log         # one line per call, oldest first — the latest is at the bottom
rta agent pending     # anything parked, waiting on you — see Grants for live consent
```

`agent overview` opens with a `status` row: the worst thing it found in a few words, led by the word the screen colours it by — `ok`, `warn — 2 calls waiting on you`, `warn — 3 calls need your grant`, or `fail — recording cannot be written`, which outranks the rest because a call that needs a grant is refused while the record cannot take it. A row it could not read says `could not be read — <why>`, and the verdict says so too. Under the verdict is what is yours to answer: `waiting on you` is the calls parked right now and how long is left to answer the one that runs out first (`2, the soonest with 1m20s left`), and `needs your grant` is the capabilities an agent asked for that only a grant would let through, `warn — 2 refused: kv.get prod/db/password, net.dns example.org` when there are any (refused, not waiting: `waiting on you` is the queue `rta agent pending` shows), and is the one that is yours to answer with a command. `refused otherwise` is every other refusal — a lock, a path outside the roots, a connection or credential that cannot be used, a grant paced out — and some of those are yours to fix, so `rta agent log --refused --detail` has the code and the reason for each, where the compact line keeps each to a few words (`refused · credential unreadable`, `refused · forward did not open`). `malformed or unknown calls` names the ones that asked for an argument or a tool that does not exist, which the agent has to fix and no grant would change. The last two rows are there only when there is something to count, and all three count the calls of the last hour. A refusal you have answered stops being counted there — the agent's retry of the same call, on the same records and profile, got past the grant gate, or a grant covering it stands now — and is counted as answered instead (`0 · 2 answered`), so the row clears when what it asks for is done. `locked`, `roles in force` and `you approved live` are left out of the compact answer while they say nothing — nothing frozen, no role standing, nothing approved live — and `--detail` lists every row, those too. On the dashboard tile the long keys are short (`needs grant`, `refused`, `malformed`, `last hour`), the verdict is in the head of the tile, `● 2 waiting` while calls wait, and is a row only where no other row has its grade, `waiting on you` is the count, the soonest one's time and the key that opens the queue (`2, 1m20s left — w`), the refusals are counted and not named, `connected now` names the clients without counting them and says `none` where the terminal says what to run, and `last call` opens with how long ago it was (`3s ago · note.rm refused`, where a terminal says `note.rm refused, 3s ago`), since a line there is cut from its end, and says `none yet` for an empty record; the page `enter` opens has the sentences. The rows that count nothing — `needs grant` at zero, `connected now` with no client, `last hour` at zero, `last call` on an empty record — leave the tile once [what your AI CLIs are doing](./42-what-your-ai-clis-did.md#on-the-overview), their plans or their cost has something to show there, and the page keeps them.

`agent overview --detail` goes on from those rows with what asks something of you, and then with what only informs. First the calls parked right now, as `rta agent pending` lists them. Then `Needs your grant`, a row for each grant that would answer a refusal of the last hour: the capability, the record, the agent, the connection where a call named one, and when it was last asked, the newest first and twenty at most. A call refused five times is one row, and a call naming two records is a row for each. A row goes once a grant covers it or the agent's retry got through, and a refused call whose record is too long to list is counted under the rows instead. A server started without a name is a dash there, never what its client calls itself, because a grant is for a name you gave. The number of the last call that asked is on the row, and it is what issues the grant: [`rta grant allow --from`](./30-grants.md#from-a-call-that-was-refused) takes it, and in the TUI [`a` on the row](../20-using/20-tui.md#answering-agents) opens a form that does. The `needs your grant` row above says so too: `below, a allows one` in the TUI, and the command at a terminal, where the short answer of `agent overview` says that `rta agent log --refused` lists them. After them come who is connected, and where the record is, how big it is and whether it verifies.

## What a line carries

Every call that arrived over MCP is written down: the capability, the records it named, the arguments with every input declared `Secret` or `SecretSlice` masked, the profile it resolved through, what happened, and **how it was authorized** — no grant needed, a standing grant, or you answering live. A call that waited for you until a grant let it through is under the grant, and its `why` names it and the request it waited on.

The records are the ones a grant is compared with, kept exactly as the call spelled them whether the call needed a grant or ran without one, and `agent log` shows them in a `record` column the way [grants](./30-grants.md) are shown: quoted, each unseen character named by its code point, when one holds white space or a character that draws as nothing, and followed by the host's `xn--` name when the host is written in anything but ASCII. The arguments are kept as the call ran with them, and shown the same way. A credential that an argument carries by its shape, in a field that is not declared a `Secret` because it is not one by its type, is masked too, in the arguments, the records and the reason a refusal gives: the userinfo of a URL (`https://***@host/`), and a query parameter or a header, among a list of them, whose name holds a credential's word (token, key, secret, password, auth, cookie, session, signature), by the one list the http dry run masks with and the completion history forgets with. A name that only holds such a word, `?tokenize=`, loses its value too. The host, the path and the rest of each header stay, since they are what the record is for. That is a heuristic for the common shapes, and a credential that looks like anything else is not recognised: the answer for one is a field declared for it.

A raw `/`, `?` or `#` in a password ends the address for whatever reads one, so it is written `%2F`, `%3F` or `%23`. Where it was not, the password is masked to its end when the value is that URL alone, or several with a comma between them. It is kept as it was sent in three cases: when the URL is part of a longer value (a sentence, any value with a blank in it, JSON, `jdbc:postgresql://…`); when nothing but digits stand before the character, since `https://ana:2024/rest@host` is a call to port 2024 of `ana`, as `http://localhost:4873/a/@scope/pkg` is one to `localhost`, and the row names whom a call was for; and when there is no scheme, `ana:password@host`, which is masked with no `/` in it either.

 In the file itself, every character a reader would not see is written as its JSON escape, so `tail -f` shows it rather than hiding or reordering the line, and anything that parses the line reads the same value.

The row of a call that was refused for want of a grant also holds a stamp of the connection the call would have used, `pin` in the file: the profile's, or what the plugin's own section decided of the call. It is a digest under the record's own key, so it can say whether your configuration leads to the same place now, and a copy of the record without that key holds nothing to try a guess at your configuration against.

```bash
rta agent log --limit 50
rta agent log --refused        # only the calls rta would not make
rta agent log --since today    # a day, a span like 3d, or a date
rta agent log --agent claude   # one agent's calls
rta agent log --revealed       # only the calls that handed an agent a stored value
rta agent log 323              # one call: what it was asked with, what became of it and why
rta agent log --detail         # the full view, and the chain's integrity
```

At a terminal each call is one line: its number, when, which capability, the record it named once any call named one, and what became of it in a few words: `ran`, `ran · by grant`, `ran · you approved`, `refused · no grant`, `refused · nobody answered`, `refused · went to an identical call`, `failed · <code>`, and the like. A refusal says which gate refused (`refused · path outside the roots`, `refused · connection unusable`, `refused · bad argument`, `refused · unknown tool`), and a call that handed an agent a stored value says so first, `revealed · by grant` or `revealed · you approved`. On a screen the column is graded by its first word: a refusal and a reveal in the warning colour, since they are the rows a person reads the record for, a failure in the error colour, and a call that ran in none, so the exceptions stand out from it. The agent joins the line when more than one agent is in what is shown, and the session when one agent's servers were calling in turn. Past what the limit shows, a line under the table says how many older calls are not shown and what shows them.

The line leaves the rest for the call's own page: `rta agent log` with the call's number, or `enter` on its row in the TUI.

```bash
rta agent log 323
```

```
result       refused · no grant
to allow it  rta grant allow --from 323
seq          323
at           2026-08-30 14:02:11 (3m ago)
capability   kv.get
agent        claude
client       claude-code 2.1.0
session      7c1e09ab
record       db-password
arguments    key=db-password
authorized   blocked
code         core.grant.required
why          no active grant for kv_get db-password
```

The second line is there for a call that a grant would let through now, and is the command that [issues it](./30-grants.md#from-a-call-that-was-refused). A call that was refused for another reason, or whose grant stands by now, has none.

`--detail`, a pipe or `-o json` carry every field of every call instead, with the arguments clipped to a cell's width; the call's page has them whole, in every format. The number is the entry's own, the one a broken chain is reported by.

`--refused` is the one to reach for first when something is not working. A refusal is a normal, designed outcome here, not an error condition — an agent asking for something it does not have is the system behaving correctly, and the log is where you find out what it wanted.

`--revealed` answers the other question an operator asks of a record: what an agent was actually allowed to read. A call that ran a capability whose answer is a stored value, such as `kv.get`, says `revealed` where another call says `ran`, and `--detail` and every machine format carry a `revealed` column. The row says that a value went out and never what it was: the value is in the answer and nowhere else in the file. A call the same capability refused, and one whose answer was held back for its size, by your cap or by the 80 KiB a result may hold, are not marked: the row says it ran, with the code that says why nothing was handed over.

Refusals come from two depths, and the authorization column, which `--detail` and every machine format carry, tells them apart: `blocked` means the call never cleared rta's own gates — a missing grant, a bad argument, a locked principal — while `open` or `grant` on a refused row means the gates allowed it and something past them still said no: the capability's own policy (the way `agent.*` and `lock.*` refuse any caller over MCP, or `pg.dump` refuses to hand a whole database to an agent), or a value your config or the profile supplies that the capability does not take, whose reason names the key it came from and whose grant use is given back. Both are refusals, not failures: `failed` is reserved for calls that were allowed and then broke.

## Who asked

Two names appear, and they are not the same kind of thing:

- **The agent name** — the one you typed at `rta mcp serve --as` or `rta mcp install`. This is what authorizes. It is your word.
- **The client's own claim**, in parentheses — what the MCP client announced about itself in the protocol handshake.

rta records the claim for provenance and authorizes on the name you gave, because *a name a thing chooses for itself is not an identity*. A client can call itself anything; only you can say which principal it is.

## Operators appear too

A remote operator's mutations land in the same record: a revoked or issued grant, an answered consent, a lock placed or lifted — each on its own line with `operator.` in front of the verb (`operator.lock.add`), the credential column naming the enrolled key (`operator:dash`), and `operator` in the authorization column, because the signature was the authorization, not any grant. So the row that shows an agent's call `approved` has a partner row naming who approved it, from which key. A grant issued or revoked on a record keeps that record in the `record` column, exactly as the signed call spelled it, as an agent's call keeps its own.

The channel's reads stay out, as do the commands you type at the machine itself: the record answers "what happened while I was away", and a status poll every few seconds would churn real history out of retention to say nothing.

## The chain

The record is **hash-chained**: each entry commits to the one before it, so an entry that was edited or removed breaks the chain visibly.

```bash
rta agent log --detail
```

The calls come first, and under them a section about the record itself, which is where an edited line shows:

```
THE RECORD ITSELF
file     /home/you/.local/share/rta/agent-log.jsonl
entries  323
size     223.1 KiB
chain    BROKEN at entry 323 — its contents do not match its seal
```

A whole record says `chain  whole — every entry follows the one before it, matches its seal, and the record ends where rta last left it`. `rta doctor` surfaces a break without you asking:

```
agent log   warn   the record of agent calls breaks at entry 323 — its contents do not match its
                   seal; `rta agent log --detail` shows it
```

**What this does and does not buy you.** It makes tampering *visible*, not impossible. The seals are checked against `agent-log.key` beside the record, so anything that can read that file — any process running as you — can rewrite the whole chain and reseal it, and deleting every file leaves nothing to notice with. What it prevents is the quiet edit — removing one embarrassing line and leaving the rest intact — which is the realistic threat for a local file, and it is exactly the sort of thing an agent with filesystem access might attempt. A mark records where the record ends, so a truncation shows, and goes on showing: the next call writes the mark it found into its own sealed entry instead of moving the mark back to where the cut left the record, so `--detail` keeps reporting the chain broken there. If the mark itself goes, the next call writes a sealed admission into the chain (`end mark was missing before entry N` under `--detail`) rather than healing it in silence. The only defence against deletion is a copy elsewhere: see [Ship the record somewhere durable](../90-recipes/01-readme.md#ship-the-record-somewhere-durable).

The record keeps about 64 MB — eight files of 8 MB — and drops the oldest past that, recording what it dropped as a sealed `retired` note the chain still verifies across. A day with no rows before a certain hour is not a day where nothing happened; it is where retention starts, and the recipe above is how you keep more.

A refusal is a row too, so a caller looping on a tool that refuses it would be writing that history away. Past twenty refusals in a minute, each further one from the same caller waits before its row is written and it is answered, a quarter of a second at first, then twice as long each time, up to five seconds. They wait one after the other, so a client that sends its calls together is held to the same dozen rows a minute as one that waits for each answer. That turns minutes of churn into more than a week of rows of an ordinary size, and into hours where each holds the most arguments a row can, 16 kilobytes. It costs a caller that reads its refusals nothing. The time of a row is when it was written, which is when the call was answered.

At most four refused calls of one caller wait for a row of their own. The ones past that share a row, which says how many they were, and how many of each tool and code, as in `30 of kv.get (core.grant.required)`. That row has the code `core.mcp.refusals`, and `rta agent log` shows it as `refused · many at once`. It names sixteen kinds at most, and the calls of tools that need a grant, or that a grant, a person or a lock held back, before any other; where there are more of those than it can name, it says how many. A name that is no tool's is counted as `no tool there is`, and not repeated. It does not hold the records and the arguments those calls named, so `grant allow --from` takes none of them from it. No refused call is left out of the record: a row names it, or a row counts it, and a server that is stopped writes the rows that still wait before it ends.

What you answered is not held up by what else an agent is refused. The row of a call that you denied, or that was refused after you approved it, is written at once. Identical calls that waited for the same answer as a denied one say nothing that its row does not, and share a row that counts them.

A call that succeeds is a row too, and a loop of free reads wrote some 1,800 of them a second: the whole 64 MB was gone in about two minutes. A call that needs no grant is therefore held to a rate per caller — 600 calls in hand, regained at five a second — and one that finds none waits, before it runs, for the call it owes. A call whose row is longer than a kilobyte counts as one for each kilobyte, a begun one included, since it is bytes that the record has room for. Most rows are a few hundred bytes. At most sixteen calls of one caller wait at once, so a client that sends its calls without waiting for the answers is held to the same rate as one that waits for each. An agent working a task, whose calls come seconds apart because a model sits between them, never meets it; a loop is held to five rows a second, or five kilobytes, which turns minutes of churn into some nine hours with rows of an ordinary size, and into no less than three and a half whatever its calls hold. A call spending a grant or answering a question you were asked is not paced: it is already counted by the grant and decided by you.

**A call that needs a grant is not run when the record cannot be written.** A full disk, a directory gone read-only, or something sitting where the record goes would otherwise have let a granted write or destroy run with no row, and the one trace was a count on the next row that did get written. Before it spends a grant, asks you or runs, such a call writes a scratch row's worth to the data directory and checks the record takes an append; when that fails the call is refused as `core.record.unwritable`, with `rta doctor` as the way on and no path in what the agent reads, and the grant keeps its use. A read that needs no grant still runs: it spends nothing, and refusing every read of a machine whose disk is full would take `sys disk`, the tool that finds the full disk, with it. Those reads are not recorded, which `rta doctor` reports as an error and `rta agent overview` as a `recording` row, and the count of what was not written rides on the first row that is. The check cannot promise the write that follows it: space can run out in between, and that call is the one the count is for.

## History, not policy

The distinction is worth keeping straight:

| Question | Command |
| --- | --- |
| What may happen next? | `rta grant list` |
| What already happened? | `rta agent log` |
| What is waiting on me right now? | `rta agent pending` |

The log never authorizes anything. Deleting it takes away your evidence and grants nothing.

## Reading it as data

Like every rta command, the log renders in whatever shape you need:

```bash
rta agent log --refused -o json          # the refusals, as data
rta agent log -o csv >> ~/audit/$(date +%F).csv
```

Every refused or failed row carries the cause twice, deliberately split: a `code` column holding just the dotted, stable code (`core.grant.required`, `agent.surface`), and a `why` column holding the sentence — for a call refused because a grant it ran on is spent or has lapsed, `the grant for <target> ended (1 of 1 use)`, and for any other missing grant `no active grant for <target>`, where the target is spelled as the tool the agent called (`kv_get db-password`) and not as the capability (`kv.get`) the same row names beside it. Match on the code — it is the contract a [SIEM](../95-reference/10-glossary.md#acronyms) or jq rule can rely on across versions; the wording is not.

Which makes "ship the record somewhere durable" a cron line rather than a feature request.

## Related

- [Grants](./30-grants.md) — what the record is a record of
- [Team policy](./50-team-policy.md) — bounds nobody on the team can raise
- [What your AI CLIs did](./42-what-your-ai-clis-did.md) — what an agent did without asking rta, as its CLI's own hooks reported it: kept beside this record, never sealed like it

## Next

[Stop an agent now](./45-stop-an-agent-now.md) — a lock, the instant no, ahead of any expiry or revocation.
