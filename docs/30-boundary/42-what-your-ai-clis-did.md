# What your AI CLIs did

The [record](./40-audit-trail.md) holds what came through rta: every [MCP](../95-reference/10-glossary.md#acronyms) call an agent made to an rta server, sealed as it was written. An agent with a shell does most of its work somewhere else — it runs commands, reads and edits files and fetches pages without asking rta — and none of that reaches the record. Claude Code and GitHub Copilot CLI report that work to hooks of their own, and rta can be one of them: `rta hook install` puts rta's hooks into each one found here, and every session, prompt and tool call they report is written down on this machine, by day, with secrets masked.

That is a second record, and a different kind. It is what each CLI chose to report, written by a hook that any program running as you could imitate, so it is a picture of your day and not evidence: nothing in it is sealed, and every view of it says so. What an agent asked rta for stays in the record, which is the one to trust.

## Putting the hooks in

```bash
rta hook install --dry-run    # what it would write into each CLI found here, and how to undo it
rta hook install              # the same, then one question; --yes answers it for a script
rta hook install claude       # only the CLIs named
rta hook status               # which CLIs report, when each was last heard, and what to run if one does not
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
```

`rta hook install` puts rta's hooks into Claude Code and GitHub Copilot CLI, each one that is on this machine — on `PATH`, or by its own directory — and the plan names the ones that are not. It writes only files of its own, beside each CLI's settings and never into them: a plugin in `~/.claude/skills/rta-hooks/` for Claude Code, and one hooks file, `~/.copilot/hooks/rta.json`, for Copilot CLI, under `CLAUDE_CONFIG_DIR` or `COPILOT_HOME` when you set those. Each hook names this rta by its path and the data directory it writes to, so a CLI started from an editor or another shell records into the same place. `--show` prints every file whole and writes nothing, and `--no-prompt-titles` records that a prompt was sent without its first line. Run again, the install rewrites only the files of its own that an older rta wrote; a file you edited since rta wrote it is left as it is, and named, and so is one rta wrote from a shell with another `RTA_DATA_DIR`, with the uninstall that moves it here.

`rta hook status` is a row per CLI: whether its hooks are installed, when it last reported and how many events it reported today, and the command that puts right a hook that is missing, outdated, edited or writing into another data directory. `rta doctor` says the same in its `hooks` row, and `rta agent overview` warns when a hook needs it.

## What is written down

One line per event, in `activity/` in the [data directory](../95-reference/50-where-rta-keeps-things.md#the-files), a file a day:

- a session — when it started and ended and why, as the code its CLI sent (`startup`, `resume`, `prompt_input_exit`), its directory, and the model and permission mode where the CLI reports them;
- a prompt — that one was sent, with its first line as a title, cut at 80 characters;
- a tool call — its kind (shell, read, edit, search, web, mcp, agent) and its subject: the command as it was run, the file relative to the session's directory, the page by its scheme, host and path, the pattern or the query; then how it ended and how long it took;
- a turn that was interrupted or failed, and a subagent that started or ended.

Never: what a tool printed, a file's contents, a diff, the environment, a prompt past its title, or a tool's error text. A subject is masked before anything else is done to it — a token whose shape gives it away, a `PGPASSWORD=…` or a `--token …`, a credential header, a password in a URL, after `-p` or in `-u user:…` — then made one line, the first with how many more there were, then cut: a command at 300 characters, a pattern or a query at 100, an agent's description at 80. The masking leans to masking, since a value it hides by mistake costs the record nothing and a token it misses would cost you the token.

## Reading what they did

```bash
rta agent session list                 # the last week's sessions, newest first
rta agent session list --cli claude    # one CLI's
rta agent session list --project rta   # one project's, by its repository's name
rta agent session show 7f3a            # one session: where it ran, what it did, and its timeline
rta agent session show                 # the latest one
```

```
╭──────────┬────────────────────┬─────────┬───────────────────────────┬───────────────╮
│ SESSION  │ CLI                │ PROJECT │ DID                       │ LAST          │
├──────────┼────────────────────┼─────────┼───────────────────────────┼───────────────┤
│ c0p1-8e2 │ GitHub Copilot CLI │ homelab │ 1 read · 1 shell          │ live          │
│ e19b04d7 │ Claude Code        │ scratch │ 1 shell                   │ live          │
│ 7f3a9c21 │ Claude Code        │ rta     │ 4 shell · 1 edit · 1 read │ 3 minutes ago │
╰──────────┴────────────────────┴─────────┴───────────────────────────┴───────────────╯
5 columns hidden to fit: Started, Turns, Calls, Failed, Mode
```

A session is named by the first eight characters of the id its CLI gave it, and `show` takes any start of an id that is one session's alone; when two sessions start alike, both are named, so you can give more. A project is the name of the repository a session ran in, or of its directory outside one. `--since` takes a span like `2d` or a date, as `rta agent log` does, and nothing older than the record keeps is there to list. `--detail` shows each id whole, every kind of call, and the directory and model of each session. A terminal too narrow for the table gives up first what another column says too — the calls, which `Did` counts by kind — keeps the failures longer than the other counts and the mode longest, and says which columns it hid; past `--limit`, a line says how many older sessions are not shown.

```
THE SESSION ────────────────────────────────────────────────────────────────────────────────────────
Claude Code in rta (~/src/rta) · claude-opus-5-5 · 14:02 to 14:31 (28m51s) · mode default
as Claude Code's hooks reported it — not a sealed record

WHAT IT DID ────────────────────────────────────────────────────────────────────────────────────────
turns    2
calls    7 — 4 shell · 1 edit · 1 read · 1 web · 1 failed
edited   internal/hook/receive.go (1)
ran      go test (2) · git commit (1) · git status (1)
reached  pkg.go.dev

TIMELINE ───────────────────────────────────────────────────────────────────────────────────────────
╭──────────┬────────┬─────────────────────────────────────────────────┬─────────┬───────╮
│ TIME     │ WHAT   │ SUBJECT                                         │ OUTCOME │  TOOK │
├──────────┼────────┼─────────────────────────────────────────────────┼─────────┼───────┤
│ 14:02:11 │ start  │ new                                             │         │       │
│ 14:02:15 │ prompt │ "fix the failing hook test"                     │         │       │
│ 14:02:31 │ shell  │ go test ./internal/hook/                        │ failed  │  4.2s │
│ 14:02:40 │ read   │ internal/hook/receive.go                        │ ok      │  12ms │
│ 14:03:05 │ edit   │ internal/hook/receive.go                        │ ok      │  30ms │
│ 14:03:20 │ shell  │ go test ./internal/hook/                        │ ok      │  3.9s │
│ 14:03:41 │ web    │ https://pkg.go.dev/os                           │ ok      │ 820ms │
│ 14:09:12 │ prompt │ "commit it"                                     │         │       │
│ 14:09:15 │ shell  │ git status                                      │ ok      │  40ms │
│ 14:09:18 │ shell  │ git commit -am 'fix(hook): read the session id' │ ok      │ 210ms │
│ 14:31:02 │ end    │ exited                                          │         │       │
╰──────────┴────────┴─────────────────────────────────────────────────┴─────────┴───────╯
```

`What it did` is the session in five lines: its turns, its calls by kind and how many failed, the files it edited, the commands it ran most, and the hosts it reached. The timeline is every prompt and call in order, with what each one touched and how long it took — a command as it was run, a file relative to the session's directory, a page by its scheme, host and path — and a turn is in it only when it was interrupted or failed. Its first and last rows say why the session started and ended, in words where the CLI sent a code — `new`, `resumed`, `compacted`, `exited` — and as the CLI sent it where rta has no word for it yet. Past `--limit`, the earliest are left out, and a line says how many.

## On the overview

`rta agent overview`, and its tile on the dashboard, carry three rows from this record, each only when it has something to say:

- `in your CLIs` — today's sessions, per CLI, the calls they made and how many in the last hour, and when one was last heard from. On the dashboard the calls of the last hour are drawn as a trend, and `s` opens the list of sessions.
- `permission checks off` — a session today that ran with its CLI's own permission checks turned off, such as Claude Code's `bypassPermissions`, named by its CLI, its project and the time it started. It turns the overview's status to `warn`.
- `hooks` — a hook file edited since rta wrote it, one an older install left, or hooks that write into another data directory, with what to run to put it right.

`rta agent overview --detail` shows `in your CLIs` even on a quiet day, and until anything is recorded it says to run `rta hook install`. The rows are left out when the overview is narrowed to one agent with `--agent`: an agent there is a client of rta's own server, and a CLI's session is not one.

## How long it is kept

The record keeps 30 days, in at most 64 MB, whichever runs out first: the oldest day goes first, and today's is never cut. It is pruned when a session starts, so a machine whose CLIs are quiet keeps what it has until the next one. Both are settings in your config file:

```bash
rta config set hooks.keep 90d      # from 1d to 3650d
rta config set hooks.max_mb 256    # from 1 to 10240
```

The files are yours alone — readable by your account only, in a directory only it can open — and a line is at most 4 KiB. `rta doctor` says how far back the record goes and how much of its cap it takes.

## Each CLI

**Claude Code** reports the most: each call before it runs and after, with its id, and the model, the permission mode, subagents and interruptions. rta's hooks are a plugin of its own in Claude Code's skills directory, which Claude Code loads as `rta-hooks@skills-dir` (`claude plugin list` shows it), and every one but the session's end runs in the background, so a slow disk never slows a call; that one, which Claude Code waits for as it exits, answers within a second. A session that starts after the install reports, and one already running does after `/reload-plugins`.

**GitHub Copilot CLI** tells a hook of a call only once it has run, and with no call id, model or permission mode: its sessions have no mode, and a call is in the record once it finished. rta puts no hook in front of a call there, because in Copilot CLI such a hook can deny the call, and a hook that is never installed is one whose failure can never cost an agent anything. A session that starts after the install reports, in Copilot CLI 1.0.115 or later: 0.0.414 reads hooks only from a repository's `.github/hooks` and from its own plugins, so there the install succeeds, nothing reports and `rta hook status` says `not yet` until `copilot update`. `copilot --version` says which you have.

**Grok Build** runs Claude Code's hooks, with payloads of its own. rta tells them apart, and records those sessions as Grok Build's, reported through Claude Code's hooks.

## Taking them out

```bash
rta hook uninstall --dry-run    # what it would remove, file by file
rta hook uninstall              # every CLI's hooks
rta hook uninstall copilot      # one CLI's
```

An uninstall removes each file rta wrote while it is still byte for byte what rta wrote, then the directories rta made, once they are empty. A file you edited since is left, and named, and nothing else in the CLI's directory is touched. Hooks rta wrote from a shell with another `RTA_DATA_DIR` are named too, with the uninstall that takes them out, and so is a hook file rta has no record of writing — after its data directory was deleted, say — which it leaves for you to remove. The record stays: it goes as `hooks.keep` and `hooks.max_mb` say, or with the data directory.

## Next

[The record](./40-audit-trail.md) — what came through rta itself, sealed as it was written.
