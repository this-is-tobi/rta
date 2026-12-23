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

From then on, whatever reads the value of that entry through rta reads it without asking: `kv get`, `kv copy`, `kv env` given the key, and a [profile](./40-profiles.md) whose credential is `kv:api-token`. `kv env` with no key still means the whole store, and still needs it unlocked.

```bash
API_TOKEN="$(rta kv get api-token)" ./backup.sh     # for one command
eval "$(rta kv env api-token db-password)"          # in a script, a shell's startup file, a direnv .envrc
set -gx API_TOKEN (rta kv get api-token)            # the same in fish
```

```cron
0 3 * * * API_TOKEN="$(/usr/local/bin/rta kv get api-token)" /usr/local/bin/backup
```

A service starts with a short environment, so give it the whole path of `rta`, and any of `RTA_DATA_DIR`, `RTA_CONFIG` and the `XDG_` directories that your shell sets, or it looks for another store. Reading writes nothing, so a directory mounted read-only serves as well.

`kv env` hands an entry over under the name its key gives. `--env` chooses another when you expose it, `rta kv expose github-ci --env GH_TOKEN`, and that one is used exactly as you wrote it: `--prefix` leaves it alone.

## It is still one secret

`kv set`, `kv edit`, `kv rename` and `kv restore` carry over to what those programs read, and say so, and `kv rm` takes the entry from them; one that `kv restore` brings back afterwards is locked until you expose it again. `kv list` has an `Exposed` column once something is, and `kv overview`, `kv status` and `rta doctor` name the entries.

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
