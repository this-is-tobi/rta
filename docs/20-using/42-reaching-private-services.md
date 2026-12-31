# Reaching private services

Most of what a profile points at is not on your machine: a database in a cluster, a Vault behind a bastion. A connection can say how to get there, and rta raises the path for the one call that needs it.

A forward is a raw byte pipe that rta raises for one call and tears down afterwards. The plugin dials an ordinary local address and never learns a tunnel was there:

```mermaid
flowchart LR
    P["plugin<br/>pg, vault, redis…"] -->|"dials 127.0.0.1:port"| F["forward<br/>kubectl port-forward<br/>or ssh -L"]
    F -->|"raw bytes,<br/>nothing terminated"| S["the service<br/>in the cluster or<br/>behind the bastion"]
    R["rta"] -.->|"raises it for one call,<br/>tears it down after"| F
```

## Naming the path

```yaml
profiles:
  staging:
    plugins:
      pg:
        kube: staging/db/svc/postgres:5432
```

A call filled from that connection runs through a `kubectl port-forward` that rta raises and tears down again. The plugin sees an ordinary local address and never learns a tunnel was there — which is why no service plugin needs changing to gain this.

```yaml
profiles:
  staging:
    plugins:
      pg:
        ssh: bastion.example.com/db.internal:5432
```

The same fact, spelled for a service behind a jump host rather than in a cluster. The head is an `~/.ssh/config` alias, and everything your SSH config says about it keeps working — rta shells out to `ssh`.

One forward per call, torn down afterwards. A cached port-forward outlives the pod it points at, and a stale tunnel to a rescheduled pod fails in a way nobody can read. A call you stop keeps its forward until the plugin has stopped what the call began, two seconds at most, or half a second once a second `ctrl-c` ends rta without waiting for the call: a database is told over a connection of its own that nobody waits for the statement any more, and that goes through the same forward. While it is up, a forward is a port on `127.0.0.1` that any account on this machine can connect to, as the same `kubectl port-forward` or `ssh -L` typed by hand is: on a machine you share with other people, a service that trusts where a connection comes from — a redis with no password, an internal HTTP API — is reachable by them for the length of the call. Give such a service a credential of its own, or reach it from a machine you do not share.

A forward is also torn down when the server that opened it is killed outright: on Linux the kernel ends it with its parent, and on macOS, which has no such signal, the next `rta mcp serve` finds what a killed one left in `forwards/` under the data directory and stops it — only when the process that started it is gone and the pid still has the start time that was written down, so a pid the kernel has reused is never signalled. Until then a forward left by a `kill -9` is a loopback listener into the cluster; `rta mcp serve` says on its stderr how many it stopped.

A connection states **at most one** of `kube` and `ssh`; both at once is refused.

## Once, without writing a profile

Most of what you do against a database in a cluster is not worth a profile: look at the replication of the one in `databases`, once, now. The choice used to be a profile written for the purpose, or `kubectl port-forward` and `psql` and a password copied by hand — which is how a credential reaches a shell history. The same connection can be stated on the command line of the one call:

```bash
rta pg replication status --kube staging/databases/svc/postgres:5432 --secret password=kube:postgres-app/password --user app
rta redis overview --secrets-from staging/cache --secret password=kube:redis/password --address redis.internal:6379
```

`--kube` is the coordinate a profile's `kube:` is, and the forward is raised for this call and torn down after it. `--secret <input>=<reference>` is a profile's `secrets:`: `kube:<secret>/<key>` reads the credential from the Secret in the namespace the coordinate names, `kv:<entry>` from the local store, `login:gh` or `login:glab` takes [the login that program holds](./55-a-login-you-already-have.md), and what is on the line is the reference and never the credential — a value in its place is refused, saying that it is in your shell's history now. A service reached directly, with only its credential in the cluster, says which cluster holds the Secret with `--secrets-from <context>/<namespace>` instead, as a profile's `secrets-from:` does. Everything else about the connection is the capability's own flags, as it is for a profile.

It is held to what a stored connection is held to — a coordinate that does not parse, a credential mapped onto an input the plugin does not have, a `kube:` reference that does not say which cluster, a plugin that declares no input a forward could fill — because the checks are the profile's own, called from one place, so a stored connection and a typed one cannot disagree about what is valid. The line above the result says where it went (`● ad hoc — through staging/databases/svc/postgres:5432`), over whatever `rta use` has switched on, and the connection is named `ad hoc` wherever a result names the environment it came from: a hint that would paste the call back names it, and a profile cannot be called that, so the paste fails where it is pasted and does not reach somewhere else. In the [TUI](./20-tui.md#a-connection-for-the-session) it is the entry after the environments in the environment picker, `ad hoc connection…`, which asks for the same things and holds the answer until the TUI quits. Combined with `--profile` the flags are refused, since the two are different answers to where the call goes. `--no-profile` is the flag that says only the second half — leave the environment that is switched on, state the rest yourself — and it is accepted beside them, since it says nothing different. Nothing is written, and no `RTA_PROFILE_*` variable is read: those belong to a profile, and a variable exported for a profile called `ad-hoc` would otherwise spell the same name and reach a call aimed somewhere else. `rta profile set staging --plugin pg --kube ...` keeps one that turns out to be worth keeping.

**It is a person's act, on a person's machine, and nobody else's.** The flags are on the command line and on no tool an agent is offered: an agent cannot name a cluster, a Service or a Secret, and a call that sends one of these names is refused as it would refuse any name the tool does not have. Over [MCP](../95-reference/10-glossary.md#acronyms) a connection is a profile, named by something a person consented to; typing `--kube` in your own shell is that person, who already holds the kubeconfig the forward uses. Nothing here is a grant, and none of it is recorded as an agent's call.

## When the far side speaks TLS on its own

```yaml
profiles:
  homelab:
    plugins:
      vault:
        kube: homelab/vault-operator-system/svc/vault:8200
        tunnel-tls: true
        set:
          ca-file: ~/.config/homelab/vault-ca.crt
          tls-server-name: vault.vault-operator-system.svc
```

`kubectl port-forward` and `ssh -L` are both a raw byte pipe from `127.0.0.1` straight into whatever the destination socket speaks — neither terminates a request the way a proxy would. So the plain `http://` a forward fills in by default is correct for the ordinary case (a plaintext service behind a TLS-secured cluster or bastion hop) and silently wrong for a service whose own listener speaks [TLS](../95-reference/10-glossary.md#acronyms), Vault's being the common example: the forward carries the TLS bytes through unchanged, and a plain HTTP client sending a request into them gets a connection that closes with nothing readable back.

Keep the `ca-file` outside rta's own directories (`~/.config/rta` and `~/.local/share/rta`): a plugin runs in a sandbox that cannot read them, and the call fails with the file unreadable.

A copy keeps the dates it was copied with, and a [CA](../95-reference/10-glossary.md#acronyms) that renews in place — CloudNativePG's own lasts ninety days — leaves the copy behind. A plugin that declares its connection with the SDK's `plugin.Service` says so rather than calling the server untrusted: a `ca-file` whose every certificate has expired is refused before anything is dialled, and a server signed by a CA whose copy there has expired is refused by that copy's date, both as `<plugin>.tls.ca.expired`. Export the CA again from where it is kept, or have the profile read it from there for each call, as [A CA the cluster keeps](#a-ca-the-cluster-keeps) says.

`tunnel-tls: true` says the far end terminates TLS itself, so the forward should be addressed as `https://` — refused if the connection states neither `kube:` nor `ssh:`, since there is then no forward for it to describe, and for a plugin that takes no URL, since a URL is all it changes: etcd, redis and the databases turn TLS on through a forward with their own `tls-server-name` or `ca-file`. It changes *scheme only*. Certificate verification still runs as normal, against whatever this machine already trusts or the `ca-file` the connection names, and `tunnel-tls: true` does not become `--insecure` under any configuration: a self-signed or cluster-internal [CA](../95-reference/10-glossary.md#acronyms) (an operator-generated root, a private issuer) is a certificate nothing here vouches for, which a plugin that declares its connection with the SDK's `plugin.Service` trusts on first use through a `kube:` forward, as [below](#a-certificate-nothing-here-vouches-for) says, and any other refuses.

The name is checked too, and through a forward the address the plugin dials is `127.0.0.1`, which a server's certificate names only when it was issued to answer probes on loopback as well. A certificate made for the service — `vault.vault-operator-system.svc` above — is refused for its name, and the refusal says the forward is why. `tls-server-name` is the name to check it for instead, the one the service's certificate was issued under: every first-party plugin a forward can reach takes it, as a setting only an operator states, and an agent cannot change it. The chain is still checked in full, against the CA the profile names.

### A certificate nothing here vouches for

A plugin that declares its connection with the SDK's `plugin.Service` checks a server's certificate as it always did first: against this machine's roots, or against the `ca-file` the connection names. When nothing vouches for it and no CA is named — a self-signed appliance, a cluster's own CA, a certificate that expired — rta remembers what the server presented, the way ssh learns a host key, rather than offering a switch that turns the check off:

- **Through a `kube:` forward**, the first certificate is trusted as it arrives, and the call is made again with it. The path there is kubectl's own tunnel into the pod, which a network between you and the cluster cannot sit on, and the coordinate is yours, which no agent can name. The profile above reaches its Vault with `tunnel-tls: true` alone, the `ca-file` and `tls-server-name` left out.
- **Anywhere else** — a server reached directly, or through `ssh:` — the first call is refused, and the certificate kept. `rta cert trust <server>` shows it, with the `sha256` digest `rta cert inspect` prints, and trusts it on your yes; the refusal names that command, and tells an agent to ask the operator. Silent there, a network that answers your DNS and your gateway — a café's Wi-Fi — would have its own certificate kept for a server that normally has a valid one, and the credential handed over with the first call.

After that, the server presenting the very certificate trusted is reached whatever its dates say, and one renewed by the CA that signed it passes too, held to its dates and to the name the call checks. Anything else is refused as `<plugin>.tls.changed`, its certificate kept beside the one it would replace, and waits for `rta cert trust` — forward or not. `rta cert trusted` lists what is trusted, when and how, and what waits, each certificate on a row of its own; `rta cert forget <server>` takes one back. In the TUI, `t` on the row of the one that waits trusts that certificate and no other: one the server presented after the list was read is refused, and has a row of its own once you press `r`. On the command line `--sha256` does the same, with the digest whoever runs the server gave you: its 64 hexadecimal digits, with or without a colon between each pair, as `rta cert inspect` prints them, alone or after what `openssl x509 -noout -fingerprint -sha256` (`sha256 Fingerprint=`) or `openssl dgst -sha256` (`SHA2-256(file)= `) prints before them. `rta cert trust <server> --sha256 <digest>` trusts what waits if that is its digest and is refused if it is not, and a digest given empty or in any other spelling is refused as well. None of the three is a tool an agent is offered, and what is trusted is sealed like a grant, since it decides where a plugin sends its credential.

A CA a certificate came with counts only when it signed that certificate. The digest you compare is the server's own certificate's, which anybody can fetch and send beside a CA of theirs, so nothing else that came with it is trusted: a server whose next certificate is from another issuer, under the same root or not, is shown to you again.

A CA named is the only issuer that vouches on its connection: nothing trusted stands in beside a `ca-file`, and a server it does not vouch for is refused as ever. What is trusted for a server is never what its proxy is checked against: a call to it through an `https://` proxy is refused as `<plugin>.proxy.tls` before anything is sent, and an `http://` proxy, which carries the call with its TLS end to end, or `NO_PROXY` naming the server is the way there. What this does not cover is several replicas behind one address with a self-signed certificate each (the first is trusted and every other refused as a change), a certificate regenerated on every start (each start waits again), and a hosted server, where nobody answers at a terminal: there, `ca-file` is the way.

**Named apart from any plugin's own `tls`.** etcd and redis read `set: {tls: true}`, and pg, mysql and mariadb a `tls` that is one of five words: that is the plugin's *own* setting, and the host forces it off over a tunnel (see [Types are part of the declaration](./41-profiles-in-depth.md#types-are-part-of-the-declaration) for how its value is read). `tunnel-tls` is a different fact at a different layer: not a plugin's setting, but what the host must know about the coordinate itself to address it correctly, before any plugin config is even read. Under one word, a reader could not tell which of the two an entry states.

Where that CA lives is a plugin's own concern rather than the tunnel's, because reading it is a file-read primitive and the plugin declares — or does not — that it trusts a path for it: a PEM bundle on this machine, or read for each call from where the CA is kept, and never fillable by an [MCP](../95-reference/10-glossary.md#acronyms) caller. `rta explain <capability>` lists whether a given plugin offers one. Not a secret either — a CA certificate is the public half of a key pair, the half a CA hands out for wide distribution so anyone can verify what it signed, the same reason an OS trust store ships thousands of them in the clear. It needs no more protection than `address` does. A profile reading it through `kube:` or `kv:` does so to keep it current, not to keep it hidden, as [A CA the cluster keeps](#a-ca-the-cluster-keeps) says.

### The settings that say TLS

They have one name each, in every first-party plugin that has them:

| Setting | Which plugins | What it says |
| --- | --- | --- |
| `url` | `vault`, `keycloak`, `s3`, `qdrant`, `github`, `gitlab`, `argocd`, `openstack` | where the service is, and `https://` is what turns TLS on |
| `tls` | `etcd`, `redis` | a switch, also on when any setting below is stated |
| `tls` | `pg`, `mysql`, `mariadb` | one of `disable`, `prefer`, `require`, `verify-ca` and `verify-full` |
| `ca-file` | all twelve | the CA the server's certificate is checked against, in place of this machine's own store |
| `tls-server-name` | all twelve | the name the certificate is checked for, in place of the host the call reaches |
| `cert-file`, `key-file` | `etcd`, `redis`, `pg`, `mysql`, `mariadb` | a client certificate and its key, for a server that asks for one |

**Over `kube:` or `ssh:`, a CA, a client certificate or a name to check is a request for TLS.** A forward turns `tls` off, since the hop off this machine is encrypted already and since PostgreSQL's TLS ends a `kubectl port-forward` on the clean disconnect. A profile that states `tls` beside `kube:` or `ssh:` is refused as overridden by the forward, and so is a `--tls` that asks for TLS on a call that goes through one (`core.profile.tls.forward`). `ca-file`, `cert-file` and `tls-server-name` are not refused there, because each is a request for TLS that nothing else on the line answers, and the plugin turns it back on. `pg`, `mysql` and `mariadb` do so at `verify-full`: the one mode that checks the name, which the forward's end, `127.0.0.1`, is not, so `tls-server-name` is the name to check it for. Through a `kube:` forward a query or a schema of `pg` works over that TLS, and a dump or a restore is refused (`pg.tls.client.forward`), because each connects twice and the forward ends when the first TLS connection closes; an `ssh:` forward is a long-lived tunnel and ends no such way.

For a database reached directly — a managed Postgres, an on-prem instance with no forward in front of it — `tls` is exactly what `set:` states:

```yaml
profiles:
  managed:
    plugins:
      pg:
        set:
          host: pg.example.internal
          tls: verify-ca
          ca-file: ~/.config/homelab/pg-ca.crt
```

`ssl-home: true` is `pg`'s opt-in for the habit libpq has of looking under `~/.postgresql` for the CA, the client certificate and its key when they are not named: with it on, `pg` uses what is there, resolved once and handed both the driver and `pg_dump`, `psql` and `pg_restore`, so they cannot disagree; it is off by default so that no file is read that a setting did not name, and it is never fillable by an MCP caller.

**A database's `tls` does not follow its `ca-file`, and a CA beside a mode that would not check against it is refused.** The default, `prefer`, checks no certificate, and neither does `require`. So a CA beside either, or beside `disable`, is refused before anything dials, as `<plugin>.tls.ca.unused`, naming the mode to set instead: `verify-ca` checks the server's chain against the CA, and `verify-full` its name as well. `verify-ca` with no `ca-file` is refused too, as `<plugin>.tls.ca.missing`, since the chain would then be checked against this machine's own store and no name read, and `pg`'s `ca-file: system`, this machine's own store, is taken beside `verify-full` alone. This is deliberate rather than a gap: which axis to move — the CA, how strict to be about it — is two separate decisions, and silently elevating one because the other was set would be a second, undocumented way the mode changes, so the refusal says which one to set rather than setting it. Set both, as above.

### A CA the cluster keeps

A CA a cluster keeps renews itself in place, and a copy exported to a file keeps the dates it was copied with: CloudNativePG renews the CA it makes for a cluster a week before its ninety days are up, and every call that checks against the copy fails from the day the old one expires. A profile can read the CA from where the cluster keeps it instead, for each call, the way it reads a credential:

```yaml
profiles:
  homelab:
    plugins:
      pg:
        set:
          host: pg.homelab.internal
          tls: verify-full
        secrets:
          password: kube:pg-app/password
          ca-file: kube:pg-ca/ca.crt
        secrets-from: homelab/databases
```

The certificates are checked before anything is dialled — certificates and nothing else, at least one, not every one expired — and the plugin is handed the path of a file holding them, written in its own temporary directory for the call and removed when the call returns. A refusal names the reference and what was wrong with it (`core.profile.secret.certificate`, `core.profile.secret.expired`), and a private key is refused wherever a reference delivers one to a setting that is no credential (`core.profile.secret.key`): rta writes no key to a file. Over [MCP](../95-reference/10-glossary.md#acronyms) the agent is told that the connection's credentials could not be read, and the reason goes to [the record](../30-boundary/40-audit-trail.md), as for any reference.

**Only a setting the plugin declares as a file of certificates takes a reference.** Mapped onto any other, the PEM is refused (`core.profile.secret.pem`), since that setting would read it as a path: the plugin has to say the setting names a file it can be handed. `plugin.Service` declares its `ca-file` so. For a plugin that does not, write the CA to a file and name the file in `set:`.

**The right to read `<cluster>-ca` is the right to read its key too.** Kubernetes grants a Secret, not one key of it, and CloudNativePG keeps the CA's private key beside its certificate in that Secret. rta has `kubectl` print the one key the profile named, so the private key never enters rta, and whoever may read `ca.crt` may still read `ca.key`, which signs the client certificate CloudNativePG's `streaming_replica` role logs in with, and that role reads every database to replicate it. On an administrator's kubeconfig that changes nothing. On a least-privileged one it is a grant to weigh before it is given: a Secret holding the certificate alone is the narrower thing to read: the one CloudNativePG is told to use with `serverCASecret` when cert-manager issues its server certificate, or a copy trust-manager keeps in a Secret.

## Behind an outgoing proxy

`HTTPS_PROXY` and `HTTP_PROXY` name the proxy that `https://` and `http://` calls leave this machine through, and `NO_PROXY` the hosts reached without it, in upper case or lower. rta's own calls read them and so do a plugin's, from the environment rta was started in: for an agent, that is its client's. A database's own protocol goes direct, as `pg` and `redis` speak it. `ALL_PROXY` is read by neither, only by git: a repository named by its SSH address is cloned through the `socks5://` proxy that variable names.

A password is what breaks such a value: `%`, `#`, `/` and `?` are written in it as `%25`, `%23`, `%2F` and `%3F`. Written as it is, a `#`, a `/` or a `?` ends the address where it stands, and a `%` leaves one that does not parse, which Go's own reader takes for a variable that is not set. Either way the call is refused before anything is sent, a plugin's by the SDK it was built with and a clone over SSH for the `socks5://` address in `ALL_PROXY`; one to a host that `NO_PROXY` names goes directly, as ever. Where a library inside a plugin makes the call, or a program that the plugin starts, what it says is that there is no host `https-proxy-does-not-read.invalid`: the SDK puts that name in the variable's place. `kubectl`, which a `kube:` coordinate, a `secret:` and the `audit.kube` reports go to their cluster with, reads the variables by itself and says nothing of one it cannot read, so rta does not start it for a cluster that is behind such a proxy; one whose kubeconfig has a `proxy-url` of its own is reached through that, whatever the variables hold. The `git` program, which fetches a plugin index, takes a `%` as it is and goes through the proxy. `rta doctor` names a variable that does not read, and never what it holds; `rta doctor --detail` says which proxy each kind of call goes through.

## Related

- [Profiles](./40-profiles.md) — the everyday page
- [Profiles in depth](./41-profiles-in-depth.md) — instances, types, and the other half of the TLS rules
- [Kubernetes](../30-boundary/80-kubernetes.md) — the same idea one level up, for the server an agent reaches

## Next

[Secrets](./50-secrets.md) — what `kv:` references point at.
