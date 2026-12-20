# What your AI CLIs did

The [record](./40-audit-trail.md) holds what came through rta: every [MCP](../95-reference/10-glossary.md#acronyms) call an agent made to an rta server, sealed as it was written. An agent with a shell does most of its work somewhere else — it runs commands, reads and edits files and fetches pages without asking rta — and none of that reaches the record. Claude Code and GitHub Copilot CLI report that work to hooks of their own, and rta can be one of them: `rta hook install` puts rta's hooks into each one found on this machine, and every session, prompt and tool call they report is written down here, by day, with secrets masked.

That is a second record, and a different kind. It is what each CLI chose to report, written by a hook that any program running as you could imitate, so it is a picture of your day and not evidence: nothing in it is sealed, and every view of it says so. What an agent asked rta for stays in the record, which is the one to trust.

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

## Next

[The record](./40-audit-trail.md) — what came through rta itself, sealed as it was written.
