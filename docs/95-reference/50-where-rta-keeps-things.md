# Where rta keeps things

## Configuration

rta runs with no configuration at all, and a fresh machine needs none. What is worth doing once is connecting the agent clients that are on it, and that is what `rta init` is for:

```bash
rta init
```

It looks at the machine. For each client it finds — Claude Code, VS Code, Codex, Gemini, Antigravity, OpenCode, GitHub Copilot CLI — it offers to register rta with it, as the command it would run, one question each, Enter to skip; it prints the line that turns on tab completion for your shell, and offers to attach the first-party plugin index (the same question `rta plugin install pg` asks, with the address in it, and `--yes` answers it at a terminal), naming the command instead where there is nobody to ask. It writes no config file, and run again it offers only what is not done yet. A client that already has a registration, with whatever options, is left as it is, and one it can run nothing for (Cursor) is named with the command that prints what to add. On a machine with none of the clients it knows it says so, because `rta mcp install <name>` prints the standard block for any other client that speaks [MCP](./10-glossary.md#terms). The questions are asked on your terminal whatever stdout is, so `rta init -o json > answer.json` asks them there and leaves the answer alone in the file. On a terminal that cannot redraw (`TERM=dumb`, a serial console) each is a plain `[y/N]` line under the same text — where it registers and the command it runs — so a yes is never given blind.

`rta init --yes` registers every client it lists without asking, which is what a dotfiles script or a devcontainer wants, and `--dry-run` shows what that would run. With neither a terminal nor `--yes` it stops with exit code `3` and changes nothing.

When you do want a setting, the config file is `~/.config/rta/config.yaml` (`$XDG_CONFIG_HOME/rta/config.yaml` when that is set, on macOS as well as Linux; `rta config path` prints the real one), and `rta config schema` describes every key. `RTA_CONFIG` overrides the location, which is what portable setups and test harnesses use.

Nothing in the config grants anything. It holds connection profiles, dashboard preferences and theme — see [Your config file](../20-using/22-your-config-file.md) for the commands that change it and [Profiles](../20-using/40-profiles.md) for the environments.

## The files

| What | Where | Notes |
| --- | --- | --- |
| Config | `$XDG_CONFIG_HOME/rta/config.yaml`, else `~/.config/rta/config.yaml` — on macOS as well as Linux | `RTA_CONFIG` overrides. Builds before this one kept it in `~/Library/Application Support/rta` on macOS, which nothing reads now: `rta doctor` names what is left there (`old config`) with the command that moves it, and every command at a terminal says so in one line until it is moved. Beside it: `policy.yaml` (your own [team policy](../30-boundary/50-team-policy.md)), `remotes.yaml` (the servers you operate), the `kv.identity` key `kv init --generate` makes and the `kv-exposed.identity` key `kv expose` makes |
| Data directory | `$RTA_DATA_DIR`, else `$XDG_DATA_HOME/rta` when that is an absolute path, else `~/.local/share/rta` — on macOS as well as Linux | Everything rta writes below is in it, owner-only. `rta doctor` prints it |
| Encrypted store | `kv.age` and `kv.recipients` | The key `kv init --generate` makes, `kv.identity`, is in the config directory and not here, so a copy of this directory cannot open it. The entries you exposed are in a file of their own beside it, `kv-exposed.age`, whose key is in the config directory too: [Secrets for programs](../20-using/51-secrets-for-programs.md). [Backing up, and restoring](../20-using/50-secrets.md#backing-up-and-restoring) |
| Grants | `grants.json`, with its seal key `grants.key` | Sealed against tampering |
| Agent record | `agent-log.jsonl`, with its seal key `agent-log.key` | Hash-chained; [The record](../30-boundary/40-audit-trail.md) |
| CLI activity | `activity/`, a file a day and a `state/` directory, and `hook-files.json` | What the AI CLIs reported to rta's hooks, kept as `hooks.keep` and `hooks.max_mb` say; in `state/`, what the rules know of each session and the plan figures each CLI last handed rta (`plan-<cli>-<digest>.json`, one for each configuration directory), removed once unchanged for as long as the record keeps; and the files `rta hook install` wrote, so that an uninstall removes those and nothing else; [What your AI CLIs did](../30-boundary/42-what-your-ai-clis-did.md) |
| Token totals | `tally/usage.json` in `activity/`, with its lock file beside it and, after one could not be read, the last such kept as `usage.json.unreadable`; and, for Antigravity, a `statusline-<year>-<month>.jsonl` file for each month and a `statusline-last` JSON file in the same directory | What the AI CLIs spent, by the hour, read from their own history and kept apart from `state/` so that the record's pruning, which ages a file by its last write, never takes it: `hooks.usage_keep` says how long, 400 days unless you say. The lock keeps two views from counting the same lines twice. The status line files are the only count of a CLI whose history rta cannot read: what its status line reported of a session's totals, with the model, session and directory and never the account or the conversation's title, and the last totals it saw for each session; a month's file goes with the month's totals; [Tokens and cost](../30-boundary/42-what-your-ai-clis-did.md#tokens-and-cost) |
| Locks | `lockdown.json`, with `lockdown.key` | Sealed like the grants; [Locks](../30-boundary/45-stop-an-agent-now.md) |
| Switched-on profile | `profile.json`, with its seal key `profile.key` | Which profile `rta use` switched on, and until when. Sealed like the grants: a file that was edited, truncated or removed holds every profile shut to agents until `rta use` writes it again; [Profiles](../20-using/40-profiles.md#switching-authorizes-nothing) |
| Plugins | `trusted.json` (what you approved), `plugins/store/` and `plugins/bin/` (what an index installed, and the links that find it), `plugins/run/` (the private copy a plugin on your `$PATH` runs from, removed once nobody has started it in a day and no running rta uses it), `plugins/staging/` (a download while an install checks it), `plugin-cache/` with `plugin-cache.key` (what each plugin build declared, sealed, so a run does not start every plugin to ask), `indexes/` (the clones) | [Using plugins](../40-plugins/10-plugins.md) |
| Notebook | `notes.json` | Plain JSON, owner-only. A note you removed is still in it, title and body, until `rta note rm <id> --purge` destroys it or the first change to the notebook after its 30 days drops it; [The CLI](../20-using/10-cli.md#a-note-removed-by-mistake) |
| What you used before | `recent.json` | The values you gave, by input and profile, which [completion](../20-using/10-cli.md#completion) offers back, and the last 30 runs you sent from a form of the TUI, which [the command list](../20-using/20-tui.md#the-command-list) opens again: the capability, the profile, what you answered and when. Never what a call returned, and never written by an agent. A secret, a text written in an editor, an input or a header named for a credential, a URL that carries one, a value that has the shape of a token and one over 128 characters are left out. Nothing expires; delete the file to forget all of it, and a TUI that is open forgets with it |
| Login locks | `login-<program>.lock`, for `gh` and `glab` | Empty. Each keeps two calls from having one login renewed at the same time; the login itself stays where `gh` or `glab` keeps it, and [rta stores none of it](../20-using/55-a-login-you-already-have.md) |
| Team policy | `.rta-policy.yaml`, walking up from the working directory | [Team policy](../30-boundary/50-team-policy.md) |

Exact paths differ per platform. `rta doctor` prints the real ones rather than the documented ones, which is the answer to use when they disagree.

A leading `~` in `RTA_CONFIG`, `RTA_DATA_DIR` or `RTA_SYSTEM_DIR` is your home directory, also where no shell expands it: in the `env` of an MCP client's JSON, or an `Environment=` line of systemd.

A machine whose environment names no home — a service started without `HOME`, or with one that is no path from the root, a container run as a uid with no environment — is asked its account database first. When that has none either, rta keeps its state in `rta-<uid>` under the temporary directory, which does not outlast a reboot or a container, says so on stderr once per run, and refuses to use that directory when it is not a private directory of the account. Set `HOME` or `RTA_DATA_DIR` to keep grants, the record and the store: a state directory that vanishes with the container is an audit trail that does too. A config path that falls back to `./.rta.yaml` for want of a config directory is not honoured for profiles, plugin settings or the dashboard, which is why a container sets `RTA_CONFIG` as [the MCP chapter](../30-boundary/67-containers-and-images.md#in-a-container-for-a-hardened-server) shows.

## Related

- [Installation](../10-getting-started/10-installation.md) — putting rta on your `$PATH`
- [The path gate](./20-the-path-gate.md) — why an agent cannot read most of these
