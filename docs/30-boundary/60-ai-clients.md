# Connecting your AI tool

rta is an [MCP](../95-reference/10-glossary.md#acronyms) server over stdio, so anything that speaks MCP can use it. This chapter is the per-client detail: where each one keeps its configuration, what `rta mcp install` will and will not do for it, and how to check afterwards that it actually worked.

Every client below is registered under a name: grants are issued to it and a lock freezes it, so consent you give while talking to one client does not follow the others. `rta mcp install` always passes it, and the default is the client's own name. [Connect an agent](../10-getting-started/30-connect-an-agent.md#name-it) says why that name is the whole point, and how to check afterwards that the connection works.

## The short version

```bash
rta mcp install claude
```

That is it for a client that ships its own configuration command. For one that does not, the same command prints exactly what to add and where, and writes nothing. Any other client that speaks MCP over stdio gets the standard block too — `rta mcp install windsurf` — with a line saying rta does not know where that client keeps its configuration.

The answer says where the client's command registered rta (`scope`), what to do next and what the agent can reach. [Server options](../10-getting-started/30-connect-an-agent.md#server-options-belong-in-the-registration) — `--consent`, `--root`, `--area`, `--max-result` — go into the same command, and [running it again](../10-getting-started/30-connect-an-agent.md#running-it-again) replaces a registration that differs rather than keeping it.

On a new machine, `rta init` does this for every client it finds: one question each, showing the command it would run, Enter to skip, and `--yes` to say yes to all of them without asking. It registers Claude Code for every project, leaves a client that already has a registration as it is, and writes no config file of its own — see [Configuration](../95-reference/50-where-rta-keeps-things.md#configuration).

## What rta does for each client

| Client | `rta mcp install` | Configuration file | Verified |
| --- | --- | --- | --- |
| Claude Code | runs `claude mcp add` | `.mcp.json`, or `~/.claude.json` (in `CLAUDE_CONFIG_DIR` when it is set) | ✅ against the real CLI |
| VS Code | runs `code --add-mcp` | VS Code's user `mcp.json` | ✅ against the real CLI |
| Cursor | prints the block | `~/.cursor/mcp.json`, or `.cursor/mcp.json` per project | block only — Cursor has no CLI for this |
| GitHub Copilot CLI | runs `copilot mcp add` | `~/.copilot/mcp-config.json` (in `COPILOT_HOME` when it is set) | ⚠ command declared, not verified |
| Codex | runs `codex mcp add` | `~/.codex/config.toml` (in `CODEX_HOME` when it is set), or `.codex/config.toml` per trusted project | ⚠ command declared, not verified |
| Gemini CLI | runs `gemini mcp add` | `~/.gemini/settings.json`, or `.gemini/settings.json` per project | ⚠ command declared, not verified |
| Antigravity | runs `agy mcp add` | `~/.gemini/config/mcp_config.json`, or `.agents/mcp_config.json` per workspace | ⚠ command declared, not verified |
| OpenCode | runs `opencode mcp add` | `~/.config/opencode/opencode.json` (in `OPENCODE_CONFIG_DIR` when it is set), or `opencode.json` per project | ⚠ command declared, not verified |

The "verified" column is honest rather than reassuring. Five of these commands were written from their documentation or their source and have not been run against the tool itself, so if one has moved, rta falls back to printing the block instead of failing — which is the whole reason the fallback exists.

`--show` prints the block without running anything, for any client:

```bash
rta mcp install codex --show
```

`--global` installs for every project instead of just the one rta happens to run in, which is a choice Claude Code has: rta passes its own `--scope user` through. With every other client the install already goes to your own file, for every project, so `--global` changes nothing.

What a client's file has under the name `rta` is read first. A registration rta made is replaced when it differs, through the client's own commands. One that has something of yours in it, a variable or an entry of the store, or that rta did not make, such as a server that runs rta in a container or on another host, is left alone, and the answer says what is in the way and how to take it out. A file rta cannot read stops the install: most of these commands would put the new registration over what is there without a word.

## Why rta does not write client config files

Where a client ships its own command, rta runs that. Where it does not, rta prints and stops. Three reasons, in the order that decides it:

- **That file is what grants an agent access to your secrets.** A tool whose entire argument is that consent should be visible and deliberate has no business writing itself into five agents' permission files unattended.
- **Those files hold things rta must not touch.** VS Code's `mcp.json` is [JSONC](../95-reference/10-glossary.md#acronyms) — comments and all — and often carries API keys in headers. A parse-and-rewrite would destroy comments at best and mishandle a credential at worst.
- **A config format changes when its client changes, not when rta does.** The tool that owns the format is the one that stays correct.

## Claude Code

```bash
rta mcp install claude
```

This runs `claude mcp add rta -- /path/to/rta mcp serve --as claude`. The `--` matters and rta always passes it: without the separator, `claude` reads `--as` as one of its own flags.

Scope is Claude Code's decision, not rta's. `claude mcp add` registers a server for the current directory alone by default, under that directory's entry in `~/.claude.json`; `--scope user` puts it there for every project, and `--scope project` writes the project's `.mcp.json` instead. With `CLAUDE_CONFIG_DIR` set, Claude Code keeps `.claude.json` in that directory, and `rta doctor` and `rta mcp install` read it there. `rta mcp install claude --global` passes `--scope user` through, and takes out a directory-only registration of rta for the directory you ran it in, which would otherwise override the new one there (unless that entry has variables of yours, or starts rta in a way of your own, in which case it stays and the answer says so):

```bash
rta mcp install claude --global
# runs: claude mcp add rta --scope user -- /usr/local/bin/rta mcp serve --as claude
```

The answer's `scope` line says which it was, so a session in another project that has no rta is not how you find out. `rta doctor` reads the same files and reports, for every client on the machine, whether rta is registered with it.

Confirm it connected:

```bash
claude mcp list
```

### Your plan in the status line

On a Claude subscription, Claude Code hands its status line command how much of the plan is used and when each part resets: the five-hour and weekly windows, and a spend limit where there is one. It hands those figures to nothing else. Set rta as that command, and the line shows them beside the model, the context used and the session's cost so far, graded like every usage bar in rta. rta also keeps the figures for the dashboard and `rta agent usage` ([plan headroom](42-what-your-ai-clis-did.md#plan-headroom)).

`rta hook install claude` shows the setting to add to `~/.claude/settings.json` (or to the file in `CLAUDE_CONFIG_DIR` when that is set), and `--dry-run` shows it without installing anything. rta does not write that file, for the reasons above. A status line of your own stays: the setting runs it first, with `--also`, and rta's line follows it. For a line already set, the plan shows only its `command` to change, so that the rest of your setting stays as it is. Your command gets up to three seconds, which a slow one adding up usage or asking git needs; a run that takes longer shows rta's part alone, and a run Claude Code cancels for the next one takes your command with it.

```json
"statusLine": {"type": "command", "command": "/usr/local/bin/rta hook claude statusline --data '/Users/me/Library/Application Support/rta'"}
```

`rta hook status` says whether it is set, and `rta doctor` names the command when it is not. Both read that settings file alone: a `statusLine` in a project's `.claude/settings.json` or `.claude/settings.local.json` takes its place in that project, and they do not see it.

## VS Code

```bash
rta mcp install vscode
```

This runs `code --add-mcp` with a JSON spec. VS Code uses its own key — `servers`, not the `mcpServers` everything else uses — which is why the printed block differs from the others.

If you would rather edit the file, open the command palette and run **MCP: Open User Configuration**, then add:

```json
{
  "servers": {
    "rta": {
      "command": "/usr/local/bin/rta",
      "args": ["mcp", "serve", "--as", "vscode"]
    }
  }
}
```

## Cursor

Cursor has no command for this, so rta prints the block:

```bash
rta mcp install cursor
```

```json
{
  "mcpServers": {
    "rta": {
      "command": "/usr/local/bin/rta",
      "args": ["mcp", "serve", "--as", "cursor"]
    }
  }
}
```

Put it in `~/.cursor/mcp.json` for every project, or `.cursor/mcp.json` for one. The per-project file is worth preferring — it means the grants an agent holds are scoped to the repository you were working in when you issued them. `rta mcp install cursor --global` names only the user-level file, for the times every-project really is what you want.

## GitHub Copilot CLI

```bash
rta mcp install copilot
```

Tries `copilot mcp add`, which writes `~/.copilot/mcp-config.json`, or `mcp-config.json` in `COPILOT_HOME` when you set it, where rta reads it too. A release without that command leaves you the block to add to the file, or to its own prompt: run `copilot` and then `/mcp`.

## Codex

```bash
rta mcp install codex
```

Codex is the one client here whose configuration is TOML rather than JSON:

```toml
[mcp_servers.rta]
command = "/usr/local/bin/rta"
args = ["mcp", "serve", "--as", "codex"]
```

That goes in `~/.codex/config.toml`, or in `config.toml` in `CODEX_HOME` when you set it, where rta reads it too. rta will try `codex mcp add` first and print this if the command is missing or fails. A project can scope servers to itself in its own `.codex/config.toml`, which Codex reads once you trust the project; `rta audit clients` grades that file too, since it is made to be committed; `rta doctor` and `rta init` count it as a registration only once the project is trusted, as Codex loads it; and `rta mcp install` counts only the user-level file as the registration `codex mcp add` makes.

## Gemini CLI

```bash
rta mcp install gemini
```

Tries `gemini mcp add --scope user`, falling back to a block for `~/.gemini/settings.json`, which uses the same `mcpServers` shape Claude Desktop established. Left to itself that command writes the `.gemini/settings.json` of the project it is run in, which is made to be committed; `rta audit clients` grades the servers in it as well.

## Antigravity

```bash
rta mcp install antigravity
```

Tries `agy mcp add`, which writes `~/.gemini/config/mcp_config.json`, the one file Antigravity's CLI, app and [IDE](../95-reference/10-glossary.md#acronyms) all read, so the registration holds in every workspace. It falls back to a block for that file in the same `mcpServers` shape. A workspace can carry its own `.agents/mcp_config.json`, which Antigravity reads once you trust the workspace; `rta audit clients` grades both, and `rta mcp install` counts only the user-level one as the registration its command makes. `~/.gemini` is Gemini CLI's too, so rta finds Antigravity by `agy` on `PATH` or by a directory only its CLI, app or IDE keeps there.

### Your plan in the status line

Antigravity's CLI hands its status line command what is left of each quota bucket and when it resets. Set rta as that command in `~/.gemini/antigravity-cli/settings.json`, and the line shows the buckets beside the model, the context used and the cost so far. rta also keeps them for the dashboard and `rta agent usage`. `rta hook install antigravity` shows the setting, which has the same shape as Claude Code's; rta does not write that file. A command of your own stays, and runs first with `--also`, within the same three seconds as for Claude Code.

A status line of your own replaces Antigravity's built-in one, including its quota indicators. To keep both, add `"stack_with_default": true` beside `command`: the built-in line stays, with rta's below it.

## OpenCode

```bash
rta mcp install opencode
```

Tries `opencode mcp add rta --global`, which writes your own `opencode.json` in `~/.config/opencode`, or the `opencode.jsonc` there when that is the only one you keep. OpenCode follows `OPENCODE_CONFIG_DIR` and `XDG_CONFIG_HOME`, on macOS as well, and rta looks where they say. The block it falls back to is in OpenCode's own shape, where the program and its arguments are one list:

```json
{
  "mcp": {
    "servers": {
      "rta": {
        "type": "local",
        "command": ["/usr/local/bin/rta", "mcp", "serve", "--as", "opencode"]
      }
    }
  }
}
```

**That is OpenCode 2.** OpenCode 1 has a command of the same name, and `opencode --version` says which one is here. It refuses the `--global` rta gives it and changes nothing, so you get the block, which is not one it reads: it keeps its servers under `mcp` itself. OpenCode 2 still reads those, and so does rta. When you register rta over such an entry the old one stays in the file, and the answer says where.

OpenCode reads several files and takes a server whole from the last one that has its name: your `opencode.json`, your `opencode.jsonc`, the file `OPENCODE_CONFIG` names, then `opencode.json` and `opencode.jsonc` of the project and of every directory above it, and those under `.opencode/` last. Its command writes in the first of yours that is there. So when a later one of yours has another server under the name, `rta mcp install` and `rta mcp add` stop and name that file, since OpenCode would never start what they registered. `rta doctor` and `rta audit clients` read all of these files. They do not read what `OPENCODE_CONFIG_CONTENT` holds, or what an organisation has set for the machine.

`rta audit clients` fails a secret written in one of these files, in an `environment` or a `headers` block, in a command or in an address, and [`--fix`](./10-the-boundary.md#should-agents-just-be-denied-the-cli) prints the edit. For a server that runs on this machine, that can be a command that has rta start it with an entry of the store, as with every client. For one at an address it is a reference, `{env:NAME}`, and two things about those are easy to miss:

- **A variable that is not set is an empty value.** OpenCode says nothing of it. The server is called with `Bearer ` and no token, and refuses every call.
- **OpenCode reads it in the environment of its background server**, which keeps the one it was started with. After you set a variable, `opencode service restart` gives it the environment of the shell you run that in, and `rta kv exec NAME=<entry> -- opencode service restart` one with the entry in it. The commands OpenCode's agent runs have that environment as well, so the value is out of the file and not out of the agent's reach.

What turns a server off is `"disabled": true` in an entry under `mcp.servers`, and `"enabled": false` in one under `mcp` itself, where OpenCode 1 kept it. OpenCode does not read the other of the two and does not say so: it uses the server in every session. `rta audit clients` warns of such an entry, and `rta doctor` counts rta as on there.

rta hears nothing of what OpenCode does [outside rta](#what-the-clis-do-outside-rta): there is no `rta hook install` for it, and it is in none of the pages about sessions, tokens or plans.

## Any other MCP client

Anything that can launch a stdio MCP server works, including ones rta has never heard of — Windsurf, Zed, Cline, Continue, JetBrains AI, Claude Desktop, or something you wrote. There is nothing to install on rta's side; the server is just:

```bash
rta mcp serve --as <a-name-you-choose>
```

Most clients use the shape Claude Desktop established, so this is usually what goes in the file:

```json
{
  "mcpServers": {
    "rta": {
      "command": "/usr/local/bin/rta",
      "args": ["mcp", "serve", "--as", "my-client"]
    }
  }
}
```

Use an absolute path. A client launches this months from now, from a working directory you did not choose, with a `PATH` that may not be your shell's.

**Claude Desktop is not the same thing as Claude Code.** `rta mcp install claude` configures the CLI. The desktop app is a separate application with its own configuration file, and rta has no entry for it — use the block above, and find the file through the app's own settings rather than a path written here, which would go stale the first time it moved.

## What the agent can do once it is connected

**Reads that aim nowhere the agent chooses, and nothing else.** That holds with no flags, no config and no decisions. `rta plugin list` is where you check what that covers — the `CAN` column is the highest [safety class](../95-reference/10-glossary.md#terms) each plugin declares, and only the `read` half of it is reachable over MCP until you issue a grant — some of it not even then:

```bash
rta plugin list
```

```
PLUGIN   CAPABILITIES   CAN           SUMMARY
agent              11   write         What AI agents asked rta for and got, what is waiting on you, and what your AI CLIs did
audit              11   read          Security hardening checks, each graded against a named OWASP/CWE control
grant              10   write         Permissions for AI agents that expire on their own
kv                 20   destructive   Encrypted local store for secrets, certificates and key files
```

So of those four, an agent reaches two `audit` checks with no grant, `audit deps` and `audit why`. The two about this machine's own setup, `audit clients` and `audit doctor`, are never a tool, and the rest need a grant: `audit web` and `audit mail`, which name a host, and the five `audit kube` checks, which read the cluster you have current and can be allowed for one namespace. It reaches the read half of `kv`, which is names and metadata and never a value; and nothing of `agent` or `grant` at all. Those two answer to the person at the terminal whatever their safety class, and are [never a tool](./20-mcp.md#never-a-tool).

Everything else is a grant a person issues — for a plugin, one capability, or one record of it — and that is [MCP and the safety gate](./20-mcp.md) and [Grants](./30-grants.md).

## What the CLIs do outside rta

An agent with a shell does most of its work without asking rta: the commands it runs, the files it reads and edits and the pages it fetches never reach the record. Claude Code, GitHub Copilot CLI, Codex and Antigravity tell hooks about that work, and `rta hook install` puts rta's hooks into each one found here, writing only files of its own and never their settings. [What your AI CLIs did](./42-what-your-ai-clis-did.md) is the page for that second record: what it holds, what it never does, and how to read it.

## A token of another server

The other servers of a client often need a token, and its settings file is where most of them end up holding it. `rta audit clients` finds those, and `rta mcp add` registers a server so that rta hands it the one it needs, from its encrypted store:

```bash
rta mcp add claude github --secret GITHUB_PERSONAL_ACCESS_TOKEN=github-token -- npx -y my-github-mcp@1.2.3
```

It goes through the same command of each client as `rta mcp install`, and prints the block in the same cases: with Cursor, with `--show`, and where that command has no place for all of it, such as a variable with Antigravity's. A server that is called at an address takes `--url` and `--header` instead, with Claude Code, with Codex and, [in a way of its own](../20-using/51-secrets-for-programs.md#a-header), with OpenCode; the other clients ask no command for a header, and the refusal says what to do with each.

It is a command for the person at the terminal. An agent that could run it would hand itself an entry, so it is among the commands [the deny list](./10-the-boundary.md) of `rta audit clients --fix` stops, and it exposes an entry only with somebody at a terminal, whatever flags it is given. [Secrets for programs](../20-using/51-secrets-for-programs.md#a-server-your-editor-or-ai-client-starts) has the rest: what it replaces, how to undo it, and what an exposed entry is worth.

## Related

- [MCP and the safety gate](./20-mcp.md) — what is exposed before you decide anything
- [The record](./40-audit-trail.md) — what the agent actually asked for

## Next

[Grants](./30-grants.md) — time-boxed permission for one capability.
