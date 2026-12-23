# Secrets for programs

A cron job, a launchd or systemd service, a git hook, a script an editor starts, an [MCP](../95-reference/10-glossary.md#acronyms) server: none of them can type a passphrase. `RTA_KV_PASSPHRASE` in their environment opens every secret there is, and so does a key that needs none. `kv expose` is the choice in between: the entries you name open with no passphrase on this machine, and every other one stays locked.

```bash
rta kv expose api-token          # asks for the passphrase, or the key's, this once
rta kv set api-token --expose    # or a new secret, exposed from the start
rta kv exposed                   # which ones are, and it asks for nothing
rta kv unexpose api-token        # locked again at once, and it asks for nothing either
rta kv unexpose --all
```

## Handing one over

`rta kv exec` runs a command with the entries you name in its environment, and nothing else of the store:

```bash
rta kv exec api-token -- ./backup.sh                        # as API_TOKEN, the name its key gives
rta kv exec PGPASSWORD=db/password -- pg_dump app           # as the variable the program reads
```

```cron
0 3 * * * /usr/local/bin/rta kv exec api-token -- /usr/local/bin/backup
```

What stands before the `--` is the name of an entry, never its value: `API_TOKEN=api-token` reads like an assignment, and a token written there is refused.

rta becomes the command rather than starting it, so the command's output, exit code and signals are its own, and no process stays behind with the value. It is not given `RTA_KV_PASSPHRASE` or `RTA_KV_IDENTITY`, nor an exposed entry the line does not name, even when the shell had loaded one. A value belongs in a program's environment only as long as you trust that program with it: whatever it starts gets it too.

With nobody at a terminal, `kv exec` reads the exposed entries and no others, **even where the store would open by itself**, with a generated key or a passphrase in the environment. A line like the ones above can be somebody else's, since a repository can declare the servers an editor starts from it, and what such a line can name is what you chose. At a terminal it runs a command with any entry, and asks for the passphrase when the store is locked.

A service starts with a short environment, so give it the whole path of `rta` and of the command, and any of `RTA_DATA_DIR`, `RTA_CONFIG` and the `XDG_` directories that your shell sets, or rta looks for another store. A refusal names the file it looked in. Reading writes nothing, so a directory mounted read-only serves as well.

### A server your editor or AI client starts

An [MCP](../95-reference/10-glossary.md#acronyms) server that takes a token takes it in its environment, and most of them end up with it in the settings file of the client that starts them. `rta mcp add` registers the server with the name of an entry there instead:

```bash
rta mcp add claude argocd --secret ARGOCD_API_TOKEN=argocd-token \
    --env ARGOCD_BASE_URL=https://argocd.example.com -- npx -y argocd-mcp@0.9.0 stdio
```

`--secret KEY` hands an entry over as the variable its key gives, and `--secret VARIABLE=KEY` as the one the server reads. `--env` is for what is no secret, and a token written there, or in the server's own arguments, is refused. It works with [every client rta knows](../30-boundary/60-ai-clients.md#a-token-of-another-server): through the client's own command where there is one, and by printing what to add and where otherwise. `--dry-run` shows what it would do, and `--show` the block to add by hand.

- **An entry that is not exposed yet** is exposed on the way: at a terminal it says what that means and asks first, and `--yes` there is your answer. With nobody at a terminal it refuses, `--yes` or not, since any script could pass that.
- **A server the client has under that name already** is replaced. What would be lost with it is named first and asked about: a variable or an entry the new line does not have, a token of the old one's that may be the only copy, a setting the client's command has no flag for. If the client refuses the new one, the old one is put back, or the answer says what it was.
- **To take it back**, the `undo` line of the answer says how to take the server out of that client, and has the command that locks the entry again.

What the client's file then holds is `rta kv exec` in front of the server, which you can write yourself for an editor or a client rta does not know. The token is in no settings file, and not in the environment of the client either:

```json
{
  "mcpServers": {
    "argocd": {
      "command": "/usr/local/bin/rta",
      "args": ["kv", "exec", "ARGOCD_API_TOKEN=argocd-token", "--", "npx", "-y", "argocd-mcp@0.9.0", "stdio"],
      "env": { "ARGOCD_BASE_URL": "https://argocd.example.com" }
    }
  }
}
```

The whole path of `rta` again, since a client started from a dock or a menu has a `PATH` that is not your shell's. `rta mcp add` writes that one, makes a relative path to the server's command whole, and sets `RTA_DATA_DIR` or `RTA_CONFIG` where yours are not the usual ones. A bare name such as `npx` stays as you typed it, for the client to find: give its whole path to a client that does not. For a token that is in the file now, `rta audit clients --fix` prints these lines for that server, in the syntax of the client whose file it is, and the command that puts the value in the store. It reports a value that stands where the name of an entry goes as well.

A client says no more of a server that is not handed its entry than that it failed. `rta doctor` says which entry is not exposed and the server that waits for it.

### A header

`rta kv headers` prints HTTP headers with entries in them, for a program that asks a command for its headers. The answer is one JSON object, or a header to a line, which is how curl reads them:

```bash
rta kv headers 'Authorization: Bearer {api-token}'
curl -H @<(rta kv headers --format lines 'X-Api-Key: {api-token}') https://api.example.com/v1/jobs
```

The second keeps the token out of `ps`, where one written on curl's own command line is. Claude Code asks for the headers of a remote server this way, with `headersHelper`, and Codex with `http_headers_helper`, which its own command has no flag for, so rta prints the block for it:

```bash
rta mcp add claude billing --url https://mcp.example.com/mcp --header 'Authorization: Bearer {api-token}'
```

```json
{
  "type": "http",
  "url": "https://mcp.example.com/mcp",
  "headersHelper": "/usr/local/bin/rta kv headers 'Authorization: Bearer {api-token}'"
}
```

OpenCode asks no command for a header, and reads a variable of its own environment in one. So `rta mcp add opencode billing` with the same `--url` and `--header` registers the server with the variable's name, `Bearer {env:API_TOKEN}`, and the entry goes to OpenCode itself, by the command the answer ends with:

```bash
rta kv exec api-token -- opencode service restart
```

The entry need not be exposed for that, since you are there to unlock the store. It is still the weaker of the two. The commands OpenCode's agent runs have the variable in their environment as well. And once OpenCode's background server is started again without it, the header is sent with nothing in its place, and OpenCode does not say so.

Where a server has a sign-in of its own, that is simpler still: there is no token to keep.

### Everything else

Whatever reads the value of an exposed entry through rta reads it without asking: `kv get`, `kv copy`, `kv env` given the key, and a [profile](./40-profiles.md) whose credential is `kv:api-token`. `kv env` with no key still means the whole store, and still needs it unlocked. For a program that can only expand a variable of the shell it is started from, load that one:

```bash
eval "$(rta kv env api-token)"             # in a shell's startup file, a script, a direnv .envrc
set -gx API_TOKEN (rta kv get api-token)   # the same in fish
```

Everything that shell starts then has the value, an agent's own shell included, which is why `kv exec` is the better way wherever a command line can be given.

`kv exec` and `kv env` hand an entry over under the name its key gives. `--env` chooses another when you expose it, `rta kv expose github-ci --env GH_TOKEN`, and that one is used exactly as you wrote it: `--prefix` of `kv env` leaves it alone.

## It is still one secret

`kv set`, `kv edit`, `kv rename` and `kv restore` carry over to what those programs read, and say so, and `kv rm` takes the entry from them; one that `kv restore` brings back afterwards is locked until you expose it again. `kv list` has an `Exposed` column once something is, and `kv overview`, `kv status` and `rta doctor` name the entries.

Before you change one or lock it again, `kv exposed`, `kv list` and `kv show` say what it is used by: the profiles whose credential it is, and the servers an AI client has rta hand it to. `kv unexpose` names the servers that no longer start, and those no longer called with their header. A crontab, a service or a script of your own is not in that list, since only the clients' files are read.

## In the TUI

In [the TUI](./20-tui.md), `E` on a row of the secrets list exposes it and `L` locks it again. `E` asks for the passphrase even while the store is unlocked, since afterwards nothing does, and `L` never asks. `o` on the secrets tile of the dashboard opens the page of what is exposed, which works while the store is locked.

## What it is worth

What a file only you can read is worth, and no more. Any program running as you can read an exposed entry, an agent with a shell of its own included. What you gain over a token in a `.env` or in a program's settings is that only the entries you chose are in that state, that each is changed in one place, and that no config file or repository holds a copy.

- **An agent asking through rta is held as before.** `kv.get` still needs its [grant](../30-boundary/30-grants.md), and so does a profile. An agent is not told which entries are exposed.
- **No program can add to the choice.** That takes what opens the store. One running as you can change the exposed copy itself, though: until the store is next opened, it can put in a value of its own for other programs to read, or put back a copy from before you locked an entry again. While the store opens without asking, rta reads the store and not the copy.
- **Locking an entry again does not take back a value that was read.** If one leaked, change it where it was issued and with `rta kv set`, whose answer says when it updated the exposed copy as well, then look at `rta kv exposed`.

## On more than one machine

The choice is one machine's. A store copied, synced or restored somewhere else exposes nothing there.

When the store changes without this machine's rta — it was synced from another one, or restored from a backup — the exposed copy may hold an old password, and reading it is refused as `kv.exposed.stale` until the store is opened here. Any command that opens it brings the copy up to date, and so does `U` in the TUI; `rta kv expose` with no key does only that. An rta from before `kv expose` drops the choice when it writes the store, so expose the entries again after one did.

## The two files

The values are in `kv-exposed.age`, beside the store, and the key that opens them is `kv-exposed.identity`, beside the config file, both owner-only (`0600`). They hold the current value of each exposed entry and nothing before it. Neither is worth a backup, since `kv expose` makes them again, and the key does not belong in a dotfiles repository. To replace the key, remove both files and expose the entries again.

There is one copy to a data directory. With two config directories over the same data (`RTA_CONFIG`), each has a key of its own and only one of them can have entries exposed at a time: a write under the other locks them again, and says so.

## Related

- [Secrets](./50-secrets.md) — the store itself, and how it is locked
- [Profiles](./40-profiles.md) — a connection whose credential is a stored entry

## Next

[Grants](../30-boundary/30-grants.md) — bounding what an agent can read.
