# A login you already have

`gh` and `glab` are signed in on most machines where somebody works with GitHub or GitLab, and the `github` and `gitlab` plugins, on their own, see only what the public sees. `rta login` lets your own calls act with the login that is there, with no token to make, store or export.

```bash
rta login                 # who is signed in, and what is used
rta login github          # says what gh's login gives, asks, and turns it on
rta logout github         # takes it back; gh stays signed in
```

## What it says before it asks

Whose login it is, on which server, and what that login may do. gh asks its server for the last one, and glab does not say, so for GitLab read it as whatever the login may do.

```text
act with   gh's login, octocat on github.com
which may  gist, read:org, repo, workflow
used for   your own calls of github to github.com, on the command line and in the TUI
the token  asked of gh at each call, and kept nowhere
an agent   gets none of it: that takes a profile with `login:gh` and a grant for it
writes     logins.github@609e31ded3e4: github.com in ~/.config/rta/config.yaml
Let your calls of github to github.com act with gh's login? [y/N]
```

**The login is as wide as the one who signed in made it.** `repo` writes to every repository you can write to, `workflow` changes what your pipelines run, and a login that was given `delete_repo` deletes repositories. A command of rta that writes still asks before it does, and the token behind it is not narrowed by that. Where the calls are few and known, a token of its own with only the rights they need, [in the store](./50-secrets.md) and named by a [profile](./40-profiles.md), is the better credential.

With nobody at a terminal to ask, the command is refused, and `--yes` answers for a script that sets a machine up. `--dry-run` says all of it and writes nothing.

## From the TUI

A tile or a page of the two plugins that was read signed out offers `I sign in`, where the program is on the machine. It asks the same question, with the account and what its login may do in it, and starts on `Cancel`. A yes writes the same line, and what was read signed out is read again. A call that changes something is not sent again by it: `r` on its page does that. There is no yes in the first moments after the question comes up, nor in a window too small to show all of it. An answer with a token of its own, or one that came through a profile, does not offer it.

## What it writes

One line of your config, and no credential. The plugin is named with the build you have, as [a section under `plugins:`](./22-your-config-file.md) is, and the value is the servers you said yes to:

```yaml
logins:
  github@609e31ded3e4: [github.com]
  gitlab@0123456789ab: [gitlab.com, gitlab.example.com]
```

What you agreed to is that this build is handed your login, so another build that answers to the name is not. After an upgrade a call to one of those servers is refused until `rta config repin --plugin github` points the line at the build you have now, and the upgrade says so in its receipt. A build that `rta plugin dev` runs gets no login. The line counts only in your own config, and not in a file rta found in the directory you are in.

## Which calls act with it

Yours, on the command line and in the TUI: a run, its preview, a tile, and what `tab` offers in a form. The completion of your shell asks no program, and offers what it did before. For each call rta looks at the address the call goes to, whether you typed it, configured it or left it to the plugin, and the login is used only where that is an `https://` address of a server in the list. Any other address gets no login, and is read signed out as it was before. A call to a server in the list whose certificate you have checked for another name (`tls-server-name`) is refused, since the one with that name could answer in its place. `--host` adds a server:

```bash
rta login gitlab --host gitlab.example.com
```

Three things win over the login, and then neither program is asked for anything: a token typed for the call, an empty one among them, `RTA_GITHUB_TOKEN` or `RTA_GITLAB_TOKEN` in the environment, and a profile that covers the plugin, which carries its own credential or none.

**A login that was agreed and cannot be had is a refusal.** When the program is gone, signed out or does not answer, the call is not made signed out in its place, since a list of your repositories would come back without the private ones and nothing would say why. Nor is it while your config file does not read, since what you agreed to is in it. The refusal names the command that signs you in again, or the one that checks the file, and `rta doctor` says for each server whether the login can be had.

## Taking it back

`rta logout github` takes the login back from every server you said yes to, `--host` from one of them, and `rta logout --all` from both plugins. It asks nothing, and it needs neither the plugin nor the program, so it works when one of them is gone or is not what it was. Your calls go on signed out, or with the token you give them.

It signs you out of nothing else. The login is `gh`'s or `glab`'s, and other tools act with it: `gh auth logout` and `glab auth logout` end it. A profile that names `login:gh` states it for itself, for you and for an agent that holds a grant on it, so the answer names each one, with the command that ends it:

```text
taken back     github on github.com
now            your calls there no longer act with a login
gh             stays signed in
still used by  the profile work, until `rta profile rm work --plugin github`
```

## An agent gets none of it

The `logins:` block is about your own calls. A call that arrives over [MCP](../95-reference/10-glossary.md#acronyms) never acts with it, whichever tool it is of. What an agent acts with is what it always is, a profile you wrote and a grant that names it, and a profile can name the login in the place of a stored entry:

```bash
rta profile set work --plugin github --secret token=login:gh
rta grant allow github.overview --profile work --agent claude --ttl 1h
```

The login of a profile is for the server that profile states, or the plugin's own when it states none: an address typed over it to another server is refused. It does not go beside `kube:` or `ssh:`, since a forward hides which server is at the other end. `--secret token=login:gh` states the same thing for one call.

Two things to weigh before you write that profile. The grant bounds which tools the agent calls and for how long (`github` in the place of `github.overview` is every tool of the plugin, its writes among them), and the token those calls carry is still as wide as your login, so for an agent that works with nobody watching make a narrow token and give the profile that. And an agent that has a shell can run `gh` itself, with the same login and no grant: nothing on this page keeps it from that, and [What rta actually bounds](../30-boundary/10-the-boundary.md) says what does.

## How the program is asked

rta runs `gh auth token` or `glab config get token` for that one server when a call needs it, hands the plugin what it prints, and keeps it nowhere: not in a file, a log, a refusal or a dry run. The program is started with none of the token variables it would read first (`GH_TOKEN`, `GITHUB_TOKEN`, `GH_ENTERPRISE_TOKEN`, `GITLAB_TOKEN` and the like), because gh answers with one of those for any server at all, and it is started outside the repository you are in, because both read a file of it.

A login made in a browser may end after a while, and the program renews it. Only one call at a time does that, and it is not cut short when you stop the call, since a renewal that is interrupted can lose the login: rta waits for it before it exits, and says so when that takes more than a moment.

## Related

- [Secrets](./50-secrets.md) — a token of its own, in the store
- [Profiles](./40-profiles.md) — connections with their credentials, and what an agent is granted

## Next

[Grants](../30-boundary/30-grants.md) — bounding what an agent can do with a connection.
