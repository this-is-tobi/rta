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

OpenCode reads several files and takes a server whole from the last one that has its name: your `opencode.json`, your `opencode.jsonc`, the file `OPENCODE_CONFIG` names, then `opencode.json` and `opencode.jsonc` of the project and of every directory above it, and those under `.opencode/` last. Its command writes in the first of yours that is there. So when a later one of yours has another server under the name, `rta mcp install` and `rta mcp add` stop and name that file, since OpenCode would never start what they registered. `rta doctor` and `rta audit clients` read all of these files. They do not read what `OPENCODE_CONFIG_CONTENT` holds, or what an administrator has set for the whole machine: `/etc/opencode` on Linux, and on macOS `/Library/Application Support/opencode` or a managed profile. OpenCode goes by both over every one of these files. When one of them is there, `rta audit clients` has a row that says it was not read, and fails nothing for being left out of your own files, since the answer may be in the other. `OPENCODE_CLI_CONFIG_CONTENT`, which goes over `cli.json`, is not read either.

`rta audit clients` fails a secret written in one of these files, and [`--fix`](./10-the-boundary.md#should-agents-just-be-denied-the-cli) prints the edit. It looks where every client has one, in what starts a server and what it is called with. It looks where OpenCode has more: in the settings, headers and models of a provider, in the `client_secret` of an identity or of a server's `oauth`, in a plugin's options, in a formatter's `environment`, in the addresses under `references` and `skills`, and in what an agent sends with its requests, also when that agent is a markdown file. OpenCode expands nothing in a markdown file, so there the edit moves the block into `opencode.json` first. A server with an `env` block, as other clients write it, is told that OpenCode reads `environment` and hands the server nothing of the other. For a server that runs on this machine, the edit can be a command that has rta start it with an entry of the store, as with every client. For everything else it is a reference, `{env:NAME}`, and two things about those are easy to miss:

- **A variable that is not set is an empty value.** OpenCode says nothing of it. The server is called with `Bearer ` and no token, and refuses every call.
- **OpenCode reads it in the environment of its background server**, which keeps the one it was started with. After you set a variable, `opencode service restart` gives it the environment of the shell you run that in, and `rta kv exec NAME=<entry> -- opencode service restart` one with the entry in it. The commands OpenCode's agent runs have that environment as well, so the value is out of the file and not out of the agent's reach.

What turns a server off is `"disabled": true` in an entry under `mcp.servers`, and `"enabled": false` in one under `mcp` itself, where OpenCode 1 kept it. OpenCode does not read the other of the two and does not say so: it uses the server in every session. `rta audit clients` warns of such an entry, and `rta doctor` counts rta as on there.

**OpenCode runs commands without asking until a rule has it ask.** So a configuration that says nothing about the shell leaves it open, which is the opposite of what silence means in Claude Code's. Of the rules that match, the last one decides, whichever file it is in, and `rta audit clients` reads them all together:

- **The shell** fails when any command runs without asking: by a rule, by one of a single agent, or because no rule says otherwise. A rule with a wildcard is about one program where what stands in front of the wildcard says what runs, as `git *`, `npm run *` and `sudo apt *` do. Where it does not, it is a rule for any command and fails as well: an interpreter that may be given anything, `python3 *`, a program that starts another, as in `sudo -u root *`, `npx *` and `docker exec *`, or `docker exec*` with no blank, or the part of one that does, `git bisect run *`, whatever is in a directory, `./scripts/*`, and a quote, a `$` or a `=` in front of the wildcard. So does a pattern that fits an interpreter without naming it, such as `/bin/*sh *`. What is left once later rules have asked about some of it is worked out from the patterns, so a rule for every command followed by one that asks about a few fails too.
- **A command line that OpenCode cannot read** is let by a rule for how it begins, which is a warning once the shell is gated. OpenCode splits a line into its commands and asks about each, but where one has `eval`, an alias or a here-document in it, it asks about the whole as one text: `git status; eval …` fits `git status *`. It refuses such a line once a rule denies some command, so the edit is one more rule, the last, that denies `eval *`. A rule that asks about every folder, `*` under `external_directory`, does as well.
- **OpenCode's own files** are a warning once the shell is gated, when the agent can write them without asking. A file in `.opencode/plugins` is code OpenCode runs, so is what stands in front of a skill or an agent, and `opencode.json` has the rules it goes by, so each is a way round. That is so for the ones in your own directory as well, which a rule for `~/**` lets it write. One file is enough: a rule for `*.test.ts` lets it write a plugin of that name.
- **The `cd` tool** is a warning where the agent can write those files with it. OpenCode has it behind a flag: `machines` or `all_flags` under `experimental`, which a project's file can have on, or the variable `OPENCODE_FLAGS`. The tool takes the agent to any directory of the project without asking, and a rule is about the name that a file has from there, so `.opencode/plugins/lint.ts` is `lint.ts` and the rules above ask about nothing. The edit takes the flag out, or denies `cd`, which has OpenCode leave the tool out.
- **`.env` files** are the one thing OpenCode asks about by itself. A rule that lifts that question for one of them is a warning, whatever its name and its directory: one that allows everything, or `apps/web/.env`. One that allows a whole directory, `src/*`, is taken to be about that directory and has no row.
- **A link in the project** is another name for what it leads to, and OpenCode asks about a file by the name it is written or read by. So a `src` that is a link to `.opencode` lets a rule for `src/*` write a plugin, and so does an `.opencode/plugins` that is a link to `src`. The row names the link and the names it gives, for OpenCode's own files where no rule lets them be written by their own, and for a `.env` that is read by another name. Every link of the project is looked at, and the ones that your own directory of OpenCode's is made of.
- **What reads your rules** can be taken out by a list of plugins: `"-opencode.config.agent"`, or a pattern that fits it. No rule holds then, and the shell fails with the entry named. A file can also be one that OpenCode fails to read any rule at: an agent with a YAML alias in front that stands inside of its own anchor, `metadata: &a [*a]`, or more rules than it can add at once. rta does not follow aliases, so any alias in front of an agent fails, one of your own included. Write the value out instead.
- **`"autoaccept"`** under `session.permissions` in `cli.json` fails. Every question is answered yes with nobody asked, and only what a rule denies is still refused.
- **A project's plugins** are a warning that names them: what is in `.opencode/plugins` or `.opencode/plugin`, there and in every directory above, and what a project's configuration lists under `plugins`. OpenCode's server runs them as you when it is opened there. In its source a policy is what stops one, and nothing asks first.
- **What else a project starts** is a warning that gives each command: a server of its own, a formatter, a sign-in, a shell, the package of a provider, skills from an address, and a program in the text of a command, which runs when you call it. Anything but `false` under `formatter` turns on the formatters OpenCode has, and some of them run what the project has for them. rta's own server is not among them, as long as it is the `rta` on this machine, started as `rta mcp install` writes it and for no directory.
- **What a project sends** is a warning. Its file can put `{env:NAME}` or `{file:path}` into an address, a header or a prompt, name a file of yours under `instructions`, list a variable under `env` of a provider, or have a server called with your sign-in, and OpenCode sends the value there. Each of them is named, except where it plainly tells nobody anything new: a file the project has itself, the name of a model, and a variable as the setting of a provider that is asked where it always is.
- **Where a project has a model asked** is a warning too. It can give a provider you signed in to another address or another account there, such as the resource of someone else at Azure, which then gets your prompts and your key. An address is taken for one of this machine only when it is plainly that: `http://localhost`, `127.0.0.1` or `[::1]`, with a port and a path.
- **A markdown file that begins with `---js`** fails. OpenCode reads agents, modes, commands and skills with a parser that runs what stands there, your own as well as a project's, and those in `.claude/skills` and `.agents/skills`. Other clients read past it.
- **A file that shows a reader something else than OpenCode reads** is named: a reference outside a value or right behind a backslash, which changes what the file says, a `{file:path}` that comes together only once a variable is put in, a line break that ends a comment early, half of a character by its number, bytes that are no text at all, or values inside one another deeper than rta reads. It fails in a project's file and is a warning in yours. The other rows are about the file as OpenCode has it once the references are filled in. rta puts in what the project's own files hold, reads no other file for it, and looks at no variable, so what a project's rule takes back by one of those is not believed.
- **A file OpenCode does not take** is a warning. It reads the whole of a file or none, and refuses one for a comma with no value before it or a comment with no end, so no question that such a file asks is asked.
- **That a project has files for OpenCode** is said whatever the rest finds. A row that names nothing worse is no promise that there is nothing.

Claude Code asks whether you trust a project before it goes by what the project brings. OpenCode has no such question, so run `rta audit clients` in a project you did not write before you open OpenCode there.

A project's files go after yours, so one can take back what you have OpenCode ask about, and the row names the file when it does. [`--fix`](./10-the-boundary.md#should-agents-just-be-denied-the-cli) prints the rules to add at the end of your own. Against a project it prints a policy: that goes before every rule, and no project's file undoes it. A file has one `policies`, so where you have one already the new entries go into it. A policy about servers goes by their names, and a project's server takes the place of yours when both have the same one, so the audit goes on naming it. That goes for rta's own as well: one that a project starts with other flags than you do is named. What OpenCode 1 called these, `permission` and `tools`, is read as OpenCode 2 reads it: one rule for each entry, in the order of the file. The rules of one agent go after the ones for all of them. rta reads them in these files and in front of an agent that is a markdown file, in `agents` or `modes` of your own directory and of a project's `.opencode`, and says so when it could not read one. Two readers of YAML do not agree on everything, so what stands in front of a project's agent takes a permission back here only where it is written plainly: a word and its value to a line, or a list, and each word one that OpenCode has. Only `description` and `prompt` may be a text of more lines, behind a `|` or a `>`. Another front is graded for what it allows, and has a row that says so. What you set for one project alone, in `~/.config/opencode/project`, it does not read, and says that too.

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

## A credential in the settings of a client

A client's settings can hold a credential that belongs to no server. `rta audit clients` looks in these places, and names what it finds by where it stands, never by its value:

- **Claude Code**, in `settings.json` and `settings.local.json`, yours and a project's: the variables under `env`, the commands it runs itself (`apiKeyHelper` and the other helpers, `statusLine`, `fileSuggestion`, the hooks), the headers and the url of a hook that calls one, and the permission rules.
- **Codex**, in `config.toml`: a model provider's `experimental_bearer_token`, `http_headers`, `query_params`, `base_url` and the command that prints its key, the headers under `otel` and the command that prints those, the variables under `shell_environment_policy.set`, `notify`, and the hooks. Codex takes providers, `otel` and `notify` from your own file and not from a project's. One in a project's file is still a finding, since the file goes where the project goes.
- **Gemini CLI**, in `settings.json`: the headers and the address under `telemetry`, the commands under `tools` and `mcp`, and the hooks.

**Permission rules collect them without anybody meaning to.** When you approve `PGPASSWORD=… psql …` with "Yes, and don't ask again", Claude Code writes a rule to `.claude/settings.local.json`, and what you typed in the command can go with it. One row counts the rules of a file that hold a credential and says where the first few stand.

The address of a Slack, Discord, Teams or Telegram webhook counts as a credential, since whoever has it can post there. A value that only names another, such as `$TOKEN` or `$(rta kv get token)`, is no finding. Neither is a word that stands in for one, such as `TOKEN=test` or `PGPASSWORD=postgres`, so a real password as plain as that is not found either.

[`--fix`](./10-the-boundary.md#should-agents-just-be-denied-the-cli) says how the client gets the value without the file, in the way that client documents:

- **A variable** goes in the environment the client is started in, and `rta kv exec GITHUB_TOKEN=github-token -- claude` starts it with an entry of the store there. The commands the agent runs inherit that environment, so the value is out of the file and not out of the agent's reach. Where a `shell_environment_policy` has Codex pass on only a part of that environment, what needs the value asks rta for it.
- **Claude Code's own API key** has a better place: `apiKeyHelper` names a command that prints it, which `rta kv get anthropic-api-key` does for an entry that is [exposed](../20-using/51-secrets-for-programs.md). Codex asks a command for the headers of its telemetry in the same way, with `headers_helper`.
- **In a command**, `$(rta kv get <entry>)` stands where the value stood. A program that is started without a shell gets it in a variable, with `rta kv exec` in front of its own words.
- **A command that only prints headers** becomes [`rta kv headers`](../20-using/51-secrets-for-programs.md) with every header it printed.

## A link that leads out of a project

Git keeps a symbolic link with any target, so a repository you cloned can have an `AGENTS.md` that is a link to `~/.aws/credentials`. A client you start there takes it for its instructions, and what is in it can go to the model. `rta audit clients`, run in that repository, names each link that leads out of it or to a credential, from a place a client reads by itself: its instruction files, and its directories of commands, agents, skills, rules and prompts. The row has the target and every client that reads the place, and says so where one reads it only when a skill is called for.

- **It fails where a credential is kept**: the places `aws`, `ssh`, `git` and other tools keep theirs in your home directory, the file an AI client keeps its own sign-in in, such as `~/.codex/auth.json`, and a file of the repository itself such as `.env` or a private key. That `.env` is yours and out of git, while the link to it came with the clone. A link to `.env.example` says nothing.
- **It is a warning anywhere else outside**, since notes you share between your projects look the same as a link somebody else put there.
- **A link to another file of the repository says nothing.** Another worktree of it is the same repository, and a submodule is one of its own. A file that the worktrees of a bare repository share, kept beside them, is in none of them, so a link to it is a warning.
- **What a skill has for its own programs says nothing**, since that is not for the model: a link in the `node_modules` of a skill, or in a directory of it with a `pyvenv.cfg`. rta tells those by the name alone and anybody can add one, so look into them yourself where you do not know who wrote the skill. Nor does a link into the Nix store say anything. One that leads to a credential is named wherever it is.

Several clients read the directories above a project too, up to your home directory, and so does this check. One that is in a repository is judged by that repository. One that is in none is yours, as your home directory is, and there only a link to a credential is named. The clients take a project to be as large as git has it, so a `.hg` in a directory of a git repository does not end what rta looks at.

rta judges a link by its path, step by step, and never opens what is at the end. What is on another host, under `/net` for one, is not asked for either, since that host would learn that you have the project: such a link is judged by its name, and a settings file that is one is said not to have been read. What is on the host that your home directory, the project or a client's own directory is on is read as anything here is.

A project can have more files, deeper directories or longer chains of links than rta goes through. Then a row says which of them it was, and the command ends as an audit that could not check everything does. What is in a `node_modules` is looked at last, and where nothing else was left the row is there for you to know and the command ends as if it had seen all of it.

[`--fix`](./10-the-boundary.md#should-agents-just-be-denied-the-cli) prints nothing for a link, because only you know whether it was meant: remove one you did not expect before you start a client there.

## Related

- [MCP and the safety gate](./20-mcp.md) — what is exposed before you decide anything
- [The record](./40-audit-trail.md) — what the agent actually asked for

## Next

[Grants](./30-grants.md) — time-boxed permission for one capability.
