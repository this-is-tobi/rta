# Team policy

A grant is one person's decision on one machine. A **policy** is the boundary that decision has to fit inside — a file a team commits, that nobody's `--ttl` can argue with.

```yaml
# .rta-policy.yaml
max-ttl: 15m
never:
  - pg.dump
  - vault.snapshot
never-profile:
  - production
require-scope:
  - kv.get
```

## The one property that makes it work

**A policy can only ever subtract.**

There is no `allow:` key. Every axis in the file removes something an operator could otherwise have done: caps a duration, forbids a target, forbids a connection, or demands that a grant name one record instead of covering everything. The one block that is not an axis, [`roles:`](#roles-what-a-session-issues), is not an allow key either: a role grants nothing by being in the file.

That single property is what makes this shareable. Consider what it takes to trust the two files:

| Trusting it | [Grant file](./35-roles-consent-and-the-guard.md#the-file-and-why-it-is-sealed) | Policy file |
| --- | --- | --- |
| A forged line… | **adds** permission | **removes** permission |
| So it needs… | a tamper seal | nothing |
| Which means… | keys, distribution, verification | `git add .rta-policy.yaml` |

A hostile edit to a policy file makes rta refuse *more* than you wanted. That is loud, immediate, and safe. So the file needs no seal, no key distribution and no trust in how it reached you — which is exactly why it can live in a repository and travel with a clone.

## The thing that property does not cover

Read that table again and notice what it is about: a forged **line**. It says nothing about the file not being there at all, and that is a different attack with the opposite failure mode.

| What happens to `.rta-policy.yaml` | What rta does |
| --- | --- |
| A line is added or tightened | refuses more — safe, and the point |
| It is corrupted so it will not parse | **every grant load fails**, loudly |
| It holds a second YAML document, after a `---` line | **every grant load fails**, and names the line: what stands there would otherwise be dropped |
| It is deleted | *(without the setting below)* runs with no ceiling |
| Its contents are replaced with `{}` | *(without the setting below)* runs with no ceiling |

The clumsy edit fails closed. The clean ones fail open, and quietly — because a machine whose policy vanished is indistinguishable from a machine that never had one. Deletion is not exotic either: a branch that predates the file, a bad merge, a `git clean -xdf`, a sparse checkout, or an [MCP](../95-reference/10-glossary.md#acronyms) client that launched rta from your home directory rather than the repository.

**A file in the repository cannot defend against this**, because a policy demanding a policy is deleted along with its own demand. So the demand lives somewhere else:

```bash
rta policy require
```

```
wrote              /home/you/.config/rta/policy.yaml
require-repo-policy  yes
this directory     has one: /home/you/project/.rta-policy.yaml
next               a directory without one is refused, naming the directory rta searched from
```

That writes `require-repo-policy: true` into **your own** policy file, beside your config and outside every repository, and says whether the directory you ran it in meets it — under `-o json` as well, as the `this directory` pair. From then on, a missing or empty `.rta-policy.yaml` is a refusal that names the directory rta searched:

```
ERROR policy.repo.missing  no .rta-policy.yaml found from /home/you/project, and this machine requires one
HINT  either you are not in the repository you meant to be in — an MCP client launches rta
      from a directory it chooses, not one you do — or the file was removed.
```

It requires the file to **constrain something**, not merely to exist, because `{}` parses perfectly well.

This keeps the subtract-only property: it can only ever cause more refusals.

### The other half, which needs no mechanism at all

Your own policy file is a policy file. Anything you put in it intersects with the repository's and survives the repository's disappearing:

```yaml
# ~/.config/rta/policy.yaml — yours, not the team's
max-ttl: 1h
never-profile:
  - production
```

Now the repository can tighten those and cannot loosen them, and if `.rta-policy.yaml` is deleted you still have a ceiling. `rta policy require` catches the *disappearance*; your own floor limits the *damage*. They are worth having together.

## The four axes

| Key | Effect |
| --- | --- |
| `max-ttl` | Caps how long any grant may stand. A `--ttl` above it is clamped, and the operator is told which rule did it |
| `never` | Targets — capability IDs or plugin names — that may not be granted at all |
| `never-profile` | Connections no grant may name. The blunt instrument for "not production, ever" |
| `require-scope` | Targets that may only be granted against a named record, never wholesale |

`require-scope` is the subtle one and the most useful. `rta grant allow kv.get` covers the entire store; `rta grant allow kv.get db-password` covers one key. Listing `kv.get` under `require-scope` makes the first form an error, so a hurried grant cannot accidentally be the broad one.

## Roles: what a session issues

Beside the ceiling, the file may name the bundles a person issues under it:

```yaml
roles:
  dev:
    ttl: 8h
    grants:
      - kv.get db-password
      - pg.query --profile staging
```

`rta grant issue dev --agent claude` issues every line, under one passphrase, and every line is capped by the ceiling above it — a role cannot exceed the policy it sits in, by construction; `rta grant roles` says what window each role will really get under it, since the starter file's one-hour `max-ttl` caps an eight-hour role to one. See [roles](./35-roles-consent-and-the-guard.md#roles-a-day-of-grants-under-one-word) for the commands.

This is the one block in the file that a hostile edit could use to widen something rather than narrow it: not by granting — nothing here grants — but by changing the list a person issues with one word. So a role from this file is issued at the command line only: `grant issue` prints the lines before the guard's passphrase asks for them, and with the guard off it wants `--yes`, after `rta grant roles <name>`. A role in your own config or policy file, or in a file you named with `RTA_POLICY`, asks nothing extra. The same name in two files is refused, not resolved by precedence. And a key the file does not have — `nevr:` for `never:` — refuses the whole file rather than silently dropping a bound.

## Where the file is found

Three sources, all optional, and **every one that is found intersects** — none overrides:

1. `RTA_POLICY`, an explicit path.
2. The operator's own, beside their config.
3. `.rta-policy.yaml`, walking up from the working directory.

```
repo/.rta-policy.yaml          max-ttl: 15m   never: [pg.dump]
repo/services/api/.rta-policy.yaml   max-ttl: 24h   never: [vault.snapshot]

  → effective:  max-ttl 15m,  never: [pg.dump, vault.snapshot]
```

A subdirectory may tighten and must not loosen. The inner file's `24h` is ignored because it is looser; its extra prohibition is honoured because it is tighter. Strictest wins on every axis, which needs no separate mechanism — it is the subtract-only property again.

`RTA_POLICY` is the one exception to "all optional": naming a file that is not there is a mistake somebody made, not a machine without a policy, so it fails rather than running with no ceiling. A policy file that is a link to one that was moved or removed fails the same way, wherever it stands.

## Why walking up from the working directory is safe

Ordinarily, reading a config file out of whatever directory you happen to be standing in would be a bad idea. Here it is safe **because of** the subtract-only property: the worst a file planted somewhere can achieve is making rta refuse more than you wanted, which you find out immediately.

rta already reads `./.rta.yaml` as a config fallback — and nothing in such a file is honoured, so this walk-up is the larger of the two surfaces rather than the smaller. What keeps it safe is the subtract-only property above, not its size.

What the argument covers is a file being **found** somewhere unexpected. It says nothing about one not being found at all, which is the direction that actually loses you a ceiling — see [above](#the-thing-that-property-does-not-cover).

## Enforced on the way out, not at issue

The ceiling is applied where every authorization path already goes — when a grant is *loaded* — rather than when one is issued.

The difference matters. A ceiling checked only at issue would live in the CLI, and any grant that predated the policy would escape it. Checking on the way out makes the cap **a property of what a grant can do**, rather than of how one was asked for. Add a policy today and yesterday's over-broad grants are bounded by it from the next call onward.

```bash
rta grant allow pg.query --agent claude --ttl 2h
```

```
claude may call pg.query for 15m (until 14:32)
capped at 15m by your team's policy (you asked for 2h) — /home/you/project/.rta-policy.yaml
```

It names which rule did it and where that rule lives, because a bound that silently shortens is indistinguishable from one you mistyped.

## Setting one up

```bash
rta policy init        # a commented .rta-policy.yaml here, every axis named
rta policy require     # and this machine now refuses to run without one
rta policy show        # what is in force, and where rta looked
```

`policy init` writes all four axes with one active, so tightening it later is an edit rather than a trip back to this page. Commit it. It does not write over a file that is there: `--force` replaces one with the starter, but never one the starter would loosen, which is a cap shorter than an hour or anything in `never`, `never-profile` or `require-scope`, and the refusal names the axes. Loosening a ceiling on purpose is an edit of the file. A file the starter keeps every bound of is shown to you and you are asked first; with no terminal to ask at, `--yes` answers for a script.

## Checking what is in force

```bash
rta policy show
```

```
searched from      /home/you/project
repository policy  /home/you/project/.rta-policy.yaml
your own policy    /home/you/.config/rta/policy.yaml
max-ttl             15m
never              pg.dump, vault.snapshot
require-repo-policy  yes
```

`rta doctor` carries the same fact in one line — **including when there is nothing in force**, which is the case that needs saying:

```
team policy   info   none in force — no .rta-policy.yaml found from ~/shop, and no
                     policy beside your config. `rta policy require` makes a missing one
                     an error instead of silence
```

Grants suppressed by a ceiling are reported rather than hidden, so "why can't the agent do this" has an answer that does not require reading the file.

## Where an MCP server looks, and why it may surprise you

The walk up starts at the working directory, and **for an MCP server that directory is chosen by the client, not by you** — the same directory the server's default path root comes from. A team can commit `.rta-policy.yaml`, wire up a client that starts in `$HOME`, and get no ceiling at all.

So `rta mcp serve` says which one it found, next to the path roots and for the same reason:

```
rta mcp server listening on stdio
path arguments confined to: /Users/you/projects
record: /Users/you/.local/share/rta/agent-log.jsonl (session 4a030411)
rta: team policy: /Users/you/projects/.rta-policy.yaml
```

If that line reads `none in force`, the policy you committed is not the one bounding this agent. `rta policy require` turns that from a line somebody has to notice into a server that will not start.

## What it is not

**It is not a substitute for the startup gate.** A policy cannot expose a write capability, and cannot widen a path root. It only ever narrows what a grant may say.

**It is not [RBAC](../95-reference/10-glossary.md#acronyms).** There are no subjects and no allow rules, and that is a deliberate refusal: a role here is a list a person issues, under the ceiling, never a rule that grants. A policy engine that can grant has to be trusted, distributed and verified; one that can only refuse needs none of that. The cost is that it cannot express "these five people may do this" — and the benefit is everything in the table at the top of this page.

**It is not a control over a machine somebody else owns.** An operator owns their binary, their config and their filesystem, so they can always unset `require-repo-policy` and delete the file. Saying so is the point rather than a caveat: a bound that reports itself without being enforced is worse than no bound at all.

What all of this defends against is the failure teams actually have — the 3am "allow everything for twenty-four hours so it stops failing", and the quieter version where a ceiling somebody committed months ago stopped applying and nobody noticed. Neither of those is an attacker. Both of them are Tuesday.

## Related

- [Grants](./30-grants.md) — what the ceiling is bounding
- [The record](./40-audit-trail.md) — what happened inside those bounds

## Next

[Hosting a server](./65-hosting-a-server.md) — `--http`, tokens, probes, and what a remote server leaves out.
