# Stop an agent now

Three things take reach away from an agent, and they differ in how much they stop and how fast:

| You want to… | Run | What it does | What it leaves alone |
| --- | --- | --- | --- |
| End what you allowed | `rta grant revoke --all` | Takes every grant back, now | Reads that need no grant still run, and the agent's token still opens them |
| Make one agent do nothing at all | `rta lock add claude` | Refuses every call it makes from its next one, reads included, with no restart | The grants stay on file; `rta lock rm claude` lifts it |
| Keep other environments out of reach while you work | `rta use staging` | Refuses every profile but that one, whatever grants exist | Everything that names no profile |

The lock is the one for an incident, and it is the rest of this page. Revoking and switching are in [Grants](./30-grants.md#seeing-and-taking-back) and [Profiles](../20-using/40-profiles.md).

## Locks: the instant no

Expiry and revocation both leave a gap that only shows during an incident: revoking every grant still leaves a misbehaving agent's bearer token opening the ungated read tools, and a compromised operator key stays enrolled until someone edits the [roster](../95-reference/10-glossary.md#terms) and restarts — the roster is deliberately read once. A **lock** is the instant path:

```bash
rta lock add claude --note "runaway loop, ping me"       # on the machine
rta lock add dash --kind operator --server work          # or from your machine, signed
rta lock list
rta lock rm claude
rta lock claude                                          # the same as lock add: a name after lock is enough
rta lock add --all                                       # every agent, when you do not know which one
rta lock rm --all
```

`--all` is the handle for the night you cannot tell which agent it is: it refuses every agent on its next call, the ones running and any that connects later, and `rta lock rm --all` lifts only that lock and names the locks on single agents that stand. A name no agent has used here is locked all the same, because a lock may be placed before the agent exists, and the answer says so and offers the name it knows nearest, so a misspelling in a hurry is seen when it is made and not when the real agent is still running.

`rta lock rm` of a name that is under no lock is an error, `core.lock.notfound`, and offers the lock it was a slip of the keyboard from: the one you meant still stands. While every agent is locked, lifting the lock on one of them says that it is still held, and by what. `rta lock rm --all` with nothing to lift says so and exits `0`.

A locked *agent* or *credential* is refused on every tool call before any other gate (the protocol's own handshake and catalogue listing still answer — nothing executes through them) — never parked as a consent question, because a lock is the "stop asking me" control — and a locked *operator* gets no verb on the channel at all. Running servers pick a lock up on their next request, no restart. It stops the calls the agent had already sent as well, for as long as they have not begun to run: the ones that wait for your answer, [for their turn](./40-audit-trail.md#the-chain), or for a connection to be ready. A call that is running is not cut off. The note travels to the locked party on every refusal. Locks only subtract, so placing one asks for no passphrase: revoking never asks, and an incident is the wrong moment to demand a secret. `--ttl 2h` makes one lift itself; without it a lock stands until `rta lock rm`.

Two edges worth knowing before you need them. First lock wins: a locked operator cannot unlock anyone, themselves included, so a fully locked-out roster is recovered at the machine's own terminal — where `rta lock` always works, because the person standing there is the authority locks answer to. And the lock file is sealed like the grant file, with the guard's failure direction: a running server that saw locks keeps enforcing them even if the file is deleted out from under it, so the `rm` that would quietly restore access restores nothing for the process the attacker is talking through. A server that has no verified set to keep, started after the file was written over, refuses every call as `core.lock.unverified` until the file verifies: a file that is there and is not rta's is not the absence a machine with no locks has. Lifting a lock is `rta lock rm`, on the machine or as a signed operator call — never a file deletion.

Over the operator channel (`--server`), a server answers for what it owns. The lock file is every server's of your account on that machine, and a roster is one server's, so a server's operators lock its own agent (the name its `--as` was given) and its own roster's operators, and no others: an operator enrolled on staging cannot lift the lock you placed on prod's agent, nor read it in `lock list`. A lock on its own agent is a server's to lift, whoever placed it. A lock on every agent and a lock on a credential hold on every server, so any server's operators can place one, it is listed everywhere, and it is lifted through the server that placed it or at the terminal. Placing a lock replaces the one already on that name, so the same holds for placing one over it: through any other server it is refused, and the lock that stands is kept as it is. Refused otherwise as `core.operator.lock.scope`.

A lock on an operator that is placed over the channel holds a key, not a name. The server reads the key from its own roster, so the lock follows it to every server on that machine that enrolls it, whatever label each one gives it, and leaves alone somebody else who is called `dash` on another server. At the terminal there is no roster to read, so a lock placed there holds whoever has the label, on every server. The terminal's lock and each server's stand beside each other: `lock list` says who placed each one, through which server, and the fingerprint of the key it holds. The whole key is what is compared, since a second key with the same fingerprint can be made. Placing a lock again replaces only the one from the same place on the same key, so it lets nobody go: not a key that a server locked, when the terminal locks the label, and not the old key, when the roster has given the label a new one. Each is lifted through the server that placed it, and `rta lock rm dash --kind operator` at the terminal lifts every one on that label. When another lock still holds the operator after that, the answer names it.

Locking an operator freezes the key, not what it already signed — pair it with `rta grant revoke` for anything that key issued. A new key enrolled under the same label is free of the lock a server placed on the old one, and not of the terminal's. It silences the key's verbs, not its ink: a locked key's mutation attempts keep landing in [the record](./40-audit-trail.md) as refusals, which is the evidence trail working — and also why a key you believe compromised is one to remove from the roster (edit the `--operators` file, restart), not merely to lock forever: enrollment is what lets it make the server write anything at all. And `rta lock` is on the harness deny list `rta audit clients --fix` prints, for the expanding half: an agent that could run `lock rm` would be unfreezing itself.

## Next

[Harden in five minutes](./46-harden-in-five-minutes.md) — the checklist that puts doctor, init, a lock, a ceiling, small grants and the record in one pass.
