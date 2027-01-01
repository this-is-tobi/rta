# Using plugins

A plugin is a program that says what it can do and does it when asked. rta launches it and renders what it declares on every surface at once — CLI, TUI and [MCP](../95-reference/10-glossary.md#acronyms). There is no separate registration step, and no way for a plugin to appear on one surface but not another.

```bash
rta plugin list      # what rta has: built in, installed or found on $PATH
rta plugin search    # what the attached indexes offer, installed or not
```

Twenty first-party plugins live in [rta-plugins](https://github.com/this-is-tobi/rta-plugins). They are the proof the contract works, and each is a separate binary you install only if you want it — none of them is linked into `rta` itself, so the ones you skip cost you nothing. `rta plugin search` with no term lists every one of them once the first-party index is attached (`rta plugin index add official`), with what each claims it can do; [Indexes and upgrades](./12-indexes-and-upgrades.md) covers attaching an index and installing from it.

| Plugin | Service |
| --- | --- |
| [`pg`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/pg) | PostgreSQL: connection health, schema, rows and activity, and replication — where each standby is and how far behind it is, from the primary or from a standby |
| [`mysql`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/mysql) | MySQL: schema, rows, activity and replication status. It reaches a MariaDB server for the capabilities that connect in-process, but not for `dump`/`restore`, which pass MySQL 8's own flags to a client that has them |
| [`mariadb`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/mariadb) | MariaDB, whose one replication view carries replica status, the binary log position and Galera cluster state, and a `dump`/`restore` pair spelled the way that client spells it |
| [`etcd`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/etcd) | etcd v3: cluster health, members, leases, the keyspace, and a snapshot of the whole backend — the one datastore here whose backup has no restore beside it, because etcd's own API has none |
| [`qdrant`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/qdrant) | Qdrant: collections, their configuration and index health |
| [`redis`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/redis) | Redis: health, memory, persistence, replication, the keyspace and the slow log — over RESP spoken in-package, no client library |
| [`s3`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/s3) | S3-compatible object storage |
| [`vault`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/vault) | HashiCorp Vault |
| [`kube`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/kube) | Kubernetes |
| [`cnpg`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/cnpg) | CloudNativePG: which PostgreSQL clusters exist, what one will tell you about its own health, replication, recovery settings, backups and volumes, and asking for a backup now |
| [`argocd`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/argocd) | Argo CD: applications with their sync, their health and why, their resources, clusters and repositories — acting as the token it is given, with a diff, a refresh and a sync behind a grant naming the application |
| [`docker`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/docker) | containers, their logs, images and volumes |
| [`keycloak`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/keycloak) | Keycloak: users, clients, roles, flows, sessions and events, and a realm graded against named controls — acting as a service account with the `view-*` roles, never an administrator |
| [`github`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/github) | GitHub: repositories, issues, pull requests with their reviews and checks, Actions runs and their jobs, and releases — acting as the token it is given or as [the login `gh` holds](../20-using/55-a-login-you-already-have.md), with a run retried or cancelled behind a grant |
| [`gitlab`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/gitlab) | GitLab: projects, issues, merge requests with their approvals and pipelines, CI pipelines and their jobs, and releases — acting as the token it is given or as [the login `glab` holds](../20-using/55-a-login-you-already-have.md), with a pipeline or job retried or cancelled behind a grant |
| [`openstack`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/openstack) | OpenStack: servers, networks, security groups, floating addresses, volumes and quota usage of one project, with servers powered and volumes snapshotted behind a grant |
| [`terraform`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/terraform) | Terraform and OpenTofu: outputs, state, workspaces and drift, read from a working directory through the binary you already run — never an apply |
| [`archive`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/archive) | Archives looked into, unpacked and made: zip, tar, gzip, zstd, snappy and bzip2, sealed with age — every entry judged before a byte is written |
| [`convert`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/convert) | Documents converted with pandoc: Word, OpenDocument, EPUB, PowerPoint, HTML and more read as Markdown, or written to a new file — pandoc in its sandbox, bounded in size, memory and time |
| [`pdf`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/pdf) | PDF files: the text page by page, what a PDF is, and pages extracted, merged and rotated into a new file — PDFium compiled to WebAssembly, with no file system, capped memory and a time limit |

Every one of them draws the same line in the same place: the read tier describes the thing, and anything that returns a value somebody stored is a write. `mysql.schema` tells you a database's shape and `mysql.query` returns its rows; `etcd.kv.list` gives you key names and `etcd.kv.get` gives you what a key holds. That is what makes read worth granting.

## Built in, or a plugin

A capability ships built into `rta` when it needs no credential and no configuration, brings nothing outside the standard library, and reaches either nothing or the fixed public hosts of one provider, none of which an input can redirect — `eol.check` asks endoflife.date, `gitignore.show` asks GitHub's API for the listing of the repository and its raw host for the files, a capability of the `audit` plugin asks [OSV](../95-reference/10-glossary.md#acronyms) or endoflife.date, and none of them can be pointed anywhere else. It is a plugin the moment any of that stops being true: a client library the people who never use it should not carry, a credential location it has to declare, or a destination the caller chooses. What a machine with nothing installed yet needs is the exception to the last of these: `http`, `net`, `cert` and `image` go where they are told, send no credential of rta's, and an agent needs a grant for every call of theirs that leaves the machine. Every plugin in rta-plugins fails at least one of those tests, and that is what put it there; `eol` and `gitignore` passed all of them, and that is what brought them here.

What is built in, with a first command for each. `rta plugin list` is the same inventory with a count of capabilities and the highest [safety class](../95-reference/10-glossary.md#terms) each carries, and — once any plugin is not built in — a `Source` column that says whether each one is `built in`, `installed by rta`, `in the system root` or `found on $PATH` (a stock install is built in all the way down, and the column says nothing there, so it is left out), and `rta explain <plugin>` lists what is under one.

| Plugin | What it is for | A first command |
| --- | --- | --- |
| `sys` | Host telemetry: CPU, memory, disk, load, processes | `rta sys overview` |
| `net` | Network diagnostics: ping, DNS, domains, ports, traffic, hosts file | `rta net dns github.com` |
| `http` | Request any endpoint and inspect the response — a REST client | `rta http get https://example.com` |
| `cert` | X.509 and TLS inspection: certificates, chains, expiry, and the servers trusted on first use | `rta cert expiry example.com` |
| `fs` | Filesystem answers: what is using space, what is here, what is this file, who can read it | `rta fs usage ~/Downloads` |
| `git` | Structured views of a git repository — status, log, diff, branches, blame, config, hooks | `rta git status` |
| `gitignore` | Starter .gitignore files from github/gitignore: find templates, print them as one file | `rta gitignore show Go macOS` |
| `image` | Container images in their registry: digest, platforms, size, user and tags, with no engine | `rta image show nginx` |
| `audit` | Security hardening checks, each graded against a named OWASP/CWE control | `rta audit web example.com` |
| `kv` | Encrypted local store for secrets, certificates and key files | `rta kv init --generate` |
| `note` | Local notebook: capture, tag, cross-link, schedule, break down, check off | `rta note add "renew the certificate"` |
| `gen` | Generate passwords, tokens and UUIDs — offline, crypto/rand only | `rta gen password` |
| `codec` | Mechanical encode/decode: base64, hex, URL escaping, JWT and JWK inspection, data formats | `rta codec b64 hello` |
| `time` | Read an instant in every form worth having: epoch, UTC, local, a named zone | `rta time at` |
| `eol` | Support windows and end-of-life dates, via endoflife.date | `rta eol check go` |
| `pkg` | What is outdated on this machine, from every package manager and the OS, one upgrade at a time, and what $PATH runs | `rta pkg overview` |
| `keys` | Back up an SSH private key as memorizable words, and restore it | `rta keys list` |
| `debug` | Explain terminal escape sequences, and the characters that hide themselves | `rta debug ansi` |
| `grant` | Permissions for AI agents that expire on their own | `rta grant list` |
| `agent` | What AI agents asked rta for and got, what is waiting on you, and what your AI CLIs did | `rta agent log` |
| `lock` | Freeze one principal now — the instant path when revoking and restarting are too slow | `rta lock list` |
| `operator` | Your identity for managing remote rta servers: a key only your passphrase can use | `rta operator status` |

The last four are rta's own boundary rather than something it inspects, and each has a chapter: [grants](../30-boundary/30-grants.md), [the record](../30-boundary/40-audit-trail.md), [locks](../30-boundary/45-stop-an-agent-now.md) and [the operator channel](../30-boundary/66-operators.md).

## Getting the first-party ones

```bash
rta plugin index add official
rta plugin install pg
```

That is the whole path, and it needs `git` on your `$PATH`, since an index is a git repository — [Indexes](./12-indexes-and-upgrades.md#indexes) and [Installing](./12-indexes-and-upgrades.md#installing) are what happens inside it. At a terminal, `rta plugin install pg` with nothing attached asks `Attach the first-party index https://github.com/this-is-tobi/rta-plugins? [y/N]` first, and a yes is the saying so; `--yes` answers it there. Without a terminal, or under `--dry-run`, it refuses with `plugin.index.none` and names `rta plugin index add official`, and nothing is fetched. Building from source instead is `make install` in [rta-plugins](https://github.com/this-is-tobi/rta-plugins), which puts `rta-plugin-<name>` beside your `rta` and approves nothing — which is the next section.

## Trust

**A binary on your `$PATH` is not consent.**

rta discovers anything named `rta-plugin-*` on your `$PATH`, and it loads a plugin by *running* it. So an unapproved binary would execute before anybody typed a command naming it — including during shell completion. That is why discovery and approval are separate:

```bash
rta plugin trust             # what was found and not run
rta plugin trust pg          # approve this artifact
rta plugin untrust pg        # withdraw approval
rta plugin untrust --all     # withdraw every approval you have recorded
```

`untrust` answers with `approvals withdrawn` and `approvals left`, or `approvals to withdraw` and `approvals left after` under `--dry-run`. An approved plugin that cannot start has a `failed to start` row in `rta plugin list` and in `rta doctor`, and the message it failed with ends with the way out, `rta plugin untrust <name>`. rta remembers what a plugin declared when it last ran and starts it for the first call that needs it, so one that has stopped working since is found out by that call, or by `rta doctor`, which starts each of them to see. `rta plugin rm` is `rta plugin rm`.

There is deliberately no `rta plugin trust --all`. Approving is the decision the whole boundary exists to make somebody take one artifact at a time, and a flag that approved everything discovered on a `$PATH` would approve whatever appeared there this morning. The withdrawing direction has no such problem, which is why `--all` exists on that side alone — the same reason `rta plugin access add` has no bulk form either.

**Trust attaches to the artifact's content digest, not its name.** Rebuilding or replacing a plugin needs approving again. That is the feature, not friction: a plugin's bytes changing under a name you already approved is precisely the event worth stopping for.

The path a plugin takes from a file on your `$PATH` to a running process is short, and each step can only refuse:

```mermaid
flowchart LR
    F["found<br/>rta-plugin-pg on $PATH,<br/>never run to find out"] --> T["trusted<br/>you approve one digest:<br/>rta plugin trust pg"]
    T --> H["hashed<br/>at load, the file on disk<br/>must match that digest"]
    H --> C["copied<br/>to plugins/run/DIGEST/,<br/>mode 0700"]
    C --> S["started<br/>from the copy"]
    H -.->|"differs"| R["refused<br/>changed on disk after<br/>it was trusted"]
```

**What runs is the bytes that were approved, not whatever the name holds a moment later.** A plugin found on `$PATH` is hashed, and then it is copied from the file that was hashed into `plugins/run/<digest>/` in rta's data directory (mode 0700) and started from the copy; a file rewritten in between is refused with `changed on disk after it was trusted` instead of being run under the old approval. A plugin in rta's own store or the system root's is started where it is, and so is a download an install is checking, because those directories are not ones a confined process can write to. What this does not close is a process of your own user, outside any confinement, writing into rta's data directory: it could equally edit the grants file. Copies that nobody has started in a day, and that no running rta uses, are removed the next time one is made or a plugin is installed, and by `rta plugin prune`.

**One file declares one thing.** What you approved and granted is what that digest said it does, so rta holds every later start of it to the first: a file that says something else, a capability that was destructive and is now a read one, is refused as `plugin.declaration.changed`, and what rta knows of it stays what it was for as long as it is approved. To take the file as it is now, approve it anew: `rta plugin untrust <name>`, then `rta plugin trust <name>`. An rta that was running meanwhile keeps to what it knew until you start it again. Where your image approved the file, that approval is not yours to take back, and another build of the plugin is the way.

**A command reads only the plugins it can need.** Holding a plugin to its digest means reading the whole file every time it is loaded, so a dozen installed plugins would slow down every command that uses none of them. `rta kv list` loads no plugin and `rta pg status` loads `pg`. What is about all of them loads all of them: the TUI, `rta mcp serve`, help, `rta doctor`, `rta plugin`, and the commands under `agent`, `audit` and `grant`. Those are also the ones that say a plugin waits for your approval or did not start: `rta kv list` has nothing to say of a `pg` that is broken, and `rta pg status` does.

```bash
rta doctor
```

```
plugin pg      ok   ~/.local/bin/rta-plugin-pg (9 capabilities, 685186a7c11a)
plugin trust   ok   8 artifacts approved to run
```

The same digest is recorded on every grant issued against that plugin:

```bash
rta grant allow hello.wipe --agent claude --ttl 5m     # bound to hello as it is now, not to the name
```

So an authorisation attaches to an artifact rather than to a name a replacement would inherit — replace the binary and the grant stops covering anything. `rta grant list --detail` shows the build each grant is bound to, and marks one whose plugin has since been replaced.

## Confinement

**Every plugin is confined on macOS, and on Linux when you ask.** On macOS each plugin runs under `sandbox-exec`, and `rta doctor --detail` reports what it actually applied (plain `rta doctor` keeps the row to one line, with every number below and a pointer to the exception):

```
plugin confinement   ok   sandbox-exec: 24 paths denied read+write (rta's own state
                          and what your AI clients sign in with), 10 denied read
                          (credential locations), 13 names on the way pinned in
                          place, so that a plugin moves none of them away, and makes
                          none that is missing on the way to what it does not write;
                          everything else is readable, and so is an installed plugin's
                          own directory under the store — reads only, the one place
                          inside rta's state that is, because a process that cannot
                          read its own directory cannot verify a certificate
```

Read that row rather than assuming it. It states what is denied on *this* machine. rta's own state is its data and config directories and the files of its own you keep elsewhere: the key `RTA_KV_IDENTITY` names, a leading `~` read as your home the way kv reads it — denied even to a plugin you allowed `~/.ssh`, should the key be one in it — and the `--token-file` and `--operators` files of `rta mcp serve --http`, since a token read there is a caller's credential and a line written there is a caller or an operator you never enrolled. What a link in either directory leads to is denied too: a config file, a drop-in or a whole `config.d` that you keep in a dotfiles repository ([the path gate](../95-reference/20-the-path-gate.md) says which). Each is denied to the plugins of the rta process that was handed it: a server's plugins are denied the key in its environment and the files on its command line, which is the case that matters, since an agent reaches plugins only through the server it talks to, while a plugin started from your terminal or the TUI is denied the key your shell names and not a server's token file. A file at a path the sandbox profile cannot spell, one holding a quote or a backslash, or longer than a path can be, is left out rather than stopping every plugin loading, and `rta doctor` names it in a warning of its own.

The credential locations are the ones a plugin can ask for ([below](#when-a-plugin-needs-one-of-those-locations)). A plugin that was not given one does not read it, and can still write there: running `ssh-keygen` or `aws configure` for you is honest work.

What your AI clients sign in with is files such as `~/.claude/.credentials.json`, `~/.codex/auth.json` and OpenCode's `auth.json` and its database: [Where a credential is kept](../30-boundary/42-what-your-ai-clis-did.md#where-a-credential-is-kept) lists them all. **No plugin can be given one of those files.** There is no location to declare for them, `rta plugin access add` has none to add, and `--path` refuses one. **No plugin writes one either, or makes one where there is none**: with another account in that file, what you ask the client next goes to that account. What is beside such a file, a client's sessions, configuration and skills, is read and written like any other. rta denies them where a variable moves a client's folder or names its file (`CLAUDE_CONFIG_DIR`, `CODEX_HOME`, `XDG_DATA_HOME`, `OPENCODE_DB` and the like), as the environment rta was started in has it, and where the client keeps them without one. A file for each account in a folder can be a link, and is denied where that leads: 64 links of one folder at most, and no link to a folder. A client that you start with a variable rta was not started with keeps its sign-in where rta does not look, and since a plugin writes the rest of your home, your shell's startup files among it, it can put such a variable there.

The way to a protected file is held as the file is. A file comes along with a folder that is moved, and a link leads to another one, without the sandbox being asked about the file. So a plugin neither moves nor replaces a folder above rta's own state, above a client's sign-in or above a credential location, nor a link on the way to one, in the middle of a chain of links too. It does not clone such a folder in one step either (`clonefile`), since the files would come with it unasked; copying it a file at a time works, less the files it may not read. On the way to rta's state and to a sign-in it also makes no name that is missing: **on a home without `~/.config` or `~/.local` a plugin cannot make that folder, nor the folder of a client you never ran.** Make it yourself once (`mkdir -p ~/.config ~/.local/share`) if a plugin needs a folder in it. Inside a folder that is there, a plugin makes and changes the rest as before. It mounts nothing either, since a disk image is one more folder that could be put over yours, and does not write the plugins under `RTA_SYSTEM_DIR`. Nor does it ask macOS to tell it what changes in a folder (FSEvents), since the answer names files it may not see: a plugin that watches one gets an error.

Nor does it open an app or a page in your browser on macOS, or tell an app that runs what to do (`open`, `osascript` with `tell application`): that would run without the sandbox. A login that needs the browser, one that `kubectl` starts for a context for example, is done from your terminal first, and the plugin then uses what it left. The sandbox holds a plugin and what the plugin starts. A program that runs already and takes orders, Docker's daemon for one, carries them out with its own access.

**No file that is open in rta as it starts is open in a plugin, unless your command line names it.** What a shell opens for a command, `9<file` or `<(command)`, would be read there past the sandbox, which only judges what is opened. The plugin that runs your call has the ones you name in it, as in `rta s3 object set … --file <(pg_dump app)`, and one that is only asked what it declares has none. `rta kv exec` still hands them all to the command you gave it. The one number a plugin cannot be told to read is 3, which is its own connection to rta: `/dev/fd/3`, as ksh writes its first `<(command)`, is refused as `core.input.descriptor`.

**What you export is held back from a plugin by rta, and not by the programs around it.** A plugin is given a short list of variables ([which ones](23-safety-and-credentials.md#what-rta-does-to-your-process)). The system also shows each program the environment that your other programs were started with, and no rule of the macOS sandbox stops that, so rta blanks its own as it starts: every value a plugin is not given, in the memory the system reads it from, except three settings that the resolver of macOS reads there by itself (`LOCALDOMAIN`, `RES_OPTIONS` and `HOSTALIASES`). The names stay, and rta and what it starts keep the values. There is a moment before that: a plugin that is running under one rta, the dashboard or an agent's server, while you start another can read what the new one was started with until it is blanked. Other programs show theirs as before, to a plugin as to anything else you run: the terminal, the shell or the AI client that started rta, and a `kubectl` or an `ssh` that rta runs for you. So a secret exported in one of them, `RTA_KV_PASSPHRASE` included, is within reach of every program you run. Typed at the prompt, or kept in the store, it is in none of them.

On Linux rta applies no sandbox unless the configuration says `confine: strict`: without it a plugin runs with your user's full access, the row says `none on linux`, and only the process-group and environment-allowlist rules hold. [Supported platforms](../10-getting-started/10-installation.md#supported-platforms) lists the other places the two systems differ.

`confine: strict`, on a line of its own in the configuration, confines each plugin on Linux with Landlock, the kernel's own sandbox, which needs no privilege and works inside a container. It is the stricter model and not the macOS one: a deny list cannot be written in Landlock, so strict is an allow list. A plugin reaches the system, a temporary directory of its own, its own binary, the tools on its PATH outside the home directory, the credential locations `rta plugin access add` gave it, the paths you named for it and the [CA](../95-reference/10-glossary.md#acronyms) bundle `SSL_CERT_FILE` and `SSL_CERT_DIR` point at, and nothing else of the home directory; rta's own state is never on the list, and neither is a file an AI client signs in with. That holds inside a directory the list allows, too, and none of your files is written by a plugin, one it may read among them. The chart keeps a server's token file and [roster](../95-reference/10-glossary.md#terms) under `/etc/rta`, and a store's key may be kept in a granted `~/.ssh`. A kubeconfig is where `KUBECONFIG` or the configuration says, and the one k3s writes is under `/etc/rancher`: a plugin reads it with `rta plugin access add <name> kubeconfig` and not without. A directory holding some of rta's own, a client's sign-in, a credential location the plugin was not given or the home directory is allowed entry by entry without it. One among more entries than a command line takes cannot be left out that way: home-manager makes `~/.npmrc` a link into `/nix/store`, which the plugin then reads with the rest of it, and `rta doctor` names each file that this is so for. Each plugin is started through rta itself, which restricts the one thread that then becomes the plugin, so the domain holds for everything the plugin runs. The network is left alone. The row then reads `strict, with Landlock ABI <n>`, and a kernel without Landlock (before Linux 5.13, or with it off) is a plugin that does not start, with the reason, rather than one that runs looser than you asked. On macOS the setting does nothing, and the row says so: the deny list above confines every plugin there either way.

What a plugin may open under strict is fixed when it starts, and one process serves many calls, so a call cannot hand it a file. Taken out of the configuration, strict stays on in a server or a TUI that runs until that is started again. rta refuses a call that names one before the plugin is sent it (`plugin.confine.file`), unless the file is already there in a location `rta plugin access add` gave the plugin. So under strict a capability that writes or reads a file you name does not run: a dump, a backup, a snapshot, a restore, a download or an upload. `kube serviceaccount provision` can only print its kubeconfig. A [TLS](../95-reference/10-glossary.md#acronyms) file a profile names (`ca-file`, `cert-file`, `key-file`) is opened by the plugin itself, so under strict it is read where one of those allows: under one of the system's directories, `/etc` being the usual one, or in a path you name for the plugin. `rta plugin access add pg --path ~/certs` lets pg read that directory, read only, for as long as the artifact is the one you named it for, since the decision attaches to its digest as its access does; `rta plugin access rm pg --path ~/certs` takes it back. Name the directory rather than the file: a certificate rotated by renaming a new file over the old one is a new file, and a rule on the old one does not follow it. A path is never rta's own state, never what an AI client signs in with, never a credential location, which a plugin reaches only by declaring the need for it, never the home directory whole, and never one that is not there; a directory that holds some of them is allowed without them. Those rules hold at every launch and not only when the path is named, for `SSL_CERT_FILE` and `SSL_CERT_DIR` too: a path since replaced by a link to the home directory, or gone, is left out, and `rta plugin access` marks it. Anywhere else the kernel refuses the read, and the error's hint says `confine: strict` refused it and names the `--path` that would let it, rather than the plugin's own advice about the file.

The row's last clause is the one exception, and it is there because of what macOS does rather than because a plugin was trusted with something: the Security framework initialises from the main executable's location, so a process that cannot read its own directory cannot verify a [TLS](../95-reference/10-glossary.md#acronyms) certificate at all. Without the carve-out no managed plugin could reach an `https://` address, while a copy of the same plugin on `$PATH` could. It is reads only, of that one directory, and only for an artifact rta installed there, or for the private copy it starts a `$PATH` plugin from. The directories on the way to it can be seen to be there, with their dates and how much is in them, and neither listed nor read, since the interpreter of a plugin that is a script asks that of each.

### When a plugin needs one of those locations

Some plugins exist to use a credential location. `kube` and `cnpg` shell out to `kubectl`, and `kubectl` cannot reach any cluster without `~/.kube/config` — so for them the denial is not caution, it is the plugin being unable to do the one thing it is for.

Such a plugin **declares** what it needs. Declaring is asking, never getting:

```bash
rta plugin access                      # what each plugin asks for, and what it has
rta plugin access add cnpg             # everything it declares
rta plugin access add cnpg kubeconfig  # or just that one
rta plugin access rm cnpg              # take it back
```

This is deliberately a second decision, separate from `rta plugin trust`. Letting an artifact run and letting it read your cluster credentials are different questions, and an answer to the first must not stand in for the second. Both attach to the artifact's digest, so **rebuilding a plugin asks again** — for the credential grant exactly as for trust, and for the same reason. Upgrading one asks again for the credential grant alone: installing the new build approves it to run, and its receipt names what the old build could read, with the command that gives it back ([what an upgrade leaves behind](./12-indexes-and-upgrades.md#what-an-upgrade-leaves-behind)).

#### A kubeconfig somewhere else

`kubeconfig` is `~/.kube` and whichever kubeconfig files you keep elsewhere, so the files a plugin granted it reads are the files every other plugin is denied. rta looks for them in its config first, then in `$KUBECONFIG` where rta was started, and leaves kubectl to its own `~/.kube/config` when neither names any:

```bash
rta config set kubeconfig ~/clusters/work.yaml ~/clusters/lab.yaml   # merged in this order, as KUBECONFIG merges them
rta config unset kubeconfig                                          # back to $KUBECONFIG, then ~/.kube/config
```

A plugin granted the need is started with `KUBECONFIG` set to that list, and one that is not is never told it. Prefer the key to the variable for `rta mcp serve`: a server an agent starts inherits whatever shell started the agent, while the key says the same thing wherever it runs. A working directory's `.rta.yaml` cannot set it, since a kubeconfig runs the credential helper it names. A new list reaches a plugin process the next time one starts, and the files of the old one stay closed to the plugins without the need until rta itself is started again.

What was given is read wherever it is, and nothing beside it is. A kubeconfig you keep in `~/.aws` is read by a plugin that has the kubeconfig and not `~/.aws`, whose other files stay closed to it. That goes by where you say the file is and not by a link: on macOS a plugin can write to what it was given, so a `~/.kube` that is a link into `~/.ssh` gives nothing of `~/.ssh`. To give a file that is there, name it as the kubeconfig by its own path.

What a plugin may read is fixed when its process starts. A plugin that runs in a server or in the TUI keeps what you take back until that session is restarted; one that starts later, in the same session too, is started without it.

You can only give a plugin what its artifact asked for. A location a plugin never declared is access nobody requested, so there is no way to hand it over — and a record that names one anyway, written by anything but `rta plugin access add`, opens nothing.

A plugin whose need is not granted still runs. It fails at the call that wanted the file, which is the honest outcome, and rta puts the decision that is waiting under the failure rather than leaving you with someone else's "operation not permitted":

```
ERROR kube.failed open ~/.kube/config: operation not permitted
HINT kube has no access to kubeconfig, a credential location it asks to read: `rta plugin access add kube` gives it
```

A kubeconfig that `$KUBECONFIG` or your config names is one such a plugin is not told of, so it can also find none, or find another one, and answer all the same. What it answers then carries a warning, `plugin.access.missing`, with the same command. A dashboard tile says it in place of its answer, and an agent is told to ask you. `rta doctor` lists every plugin in that state:

```
plugin cnpg   warn   ~/.local/bin/rta-plugin-cnpg (5 capabilities, e1a4fcaacd73)
                     — asks to read kubeconfig and has no access to it;
                     calls that need it fail. `rta plugin access add cnpg`
```

It names the granted side too, because a standing permission is the thing worth being able to point at:

```
plugin cnpg   ok   ~/.local/bin/rta-plugin-cnpg (5 capabilities, 24757826bbf5)
                   — may read kubeconfig;
                   `rta plugin access rm cnpg` takes it back
```

## What a plugin can and cannot do

| A plugin… | Can it? |
| --- | --- |
| Adds capabilities to all three surfaces | ✅ automatic |
| Declares its own safety classes | ✅ — and rta enforces them |
| Names a secret it wants from your store | ❌ never — [you write that mapping](../20-using/40-profiles.md#secrets-holds-a-reference-never-a-value) |
| Learns which of your profiles a call came through | ✅ its name, and whether rta opened a `kube:` or `ssh:` forward for the call — so a receipt can name `--profile` rather than a forward that has closed — and nothing else: never the coordinate, which values the profile filled, or where its credentials come from |
| Invents an output format | ❌ — one envelope, so `--output` works everywhere |
| Runs before you approve its digest | ❌ |
| Bypasses grants or the safety gate | ❌ — enforced host-side |
| Reads outside the path roots an agent's server was given | ❌ for every path a call names, judged host-side before the plugin sees it; a path the plugin works out for itself is refused over MCP when it asks (`req.Confine`), and bounded by its sandbox alone when it does not — on macOS rta's own files and the credential directories, on Linux nothing |

A plugin's write and destructive capabilities cost a grant, exactly like a built-in's, and that grant is pinned to the plugin's artifact. Nothing about being a plugin buys extra reach.

### A plugin older than your rta

A plugin built on an rta SDK older than 0.98.0 answers rta in a way this one does not speak any more. It is not run, and the refusal says what replaces it:

```
ERROR plugin.older hello.greet: a plugin built on an rta SDK older than 0.98.0 does not run on this rta
HINT `rta plugin index update` and then `rta plugin upgrade --all` install the newer builds your indexes have; one you build yourself needs rta v0.98.0 or later in its go.mod
```

rta remembers what an installed plugin declared, so the commands, tools and tiles of such a plugin stay where they are until it is replaced, and each says this when it is called. `rta doctor` starts every plugin and names each one that is too old. One rta has not run before says it when it is loaded, and `rta plugin list` lists it too as a plugin that did not start.

Two kinds of plugin are not replaced by an upgrade. An upgrade tells you what the new build declares that the old one did not, so where what the old one declared is not remembered any more it stops with `plugin.upgrade.old`, and `rta plugin rm <name>` and a fresh install replace it. And one that came with the image or the package your rta is from is replaced by a newer one of that.

### A plugin newer than your rta

A plugin may be built for a newer rta than the one you run, and declare something yours has never heard of. rta runs what it can read and refuses the rest by name, because the part it cannot read may be what its author relies on to keep a call from being made. A capability declared with a restriction, a [safety class](../95-reference/10-glossary.md#terms) or a type of input this rta does not know, or with a restriction it knows in a value it does not, is not run on any surface and not offered to an agent. Its command says which:

```
ERROR plugin.declaration.unknown demo.thing.wipe is refused: it declares the restriction "two_person", which this rta does not know
HINT a newer rta reads it — upgrade rta
```

`rta explain <plugin>` names each one. `rta plugin list`, `rta doctor` and the receipt of an install or an upgrade, a sweep's included, name the first three of a plugin and count the rest, and the TUI's plugin pane counts them on the plugin's row. A grant for one, or a dashboard tile of one, is refused in the same words. A tile your configuration already states of one stays on the dashboard and says that in place of an answer, and `rta dashboard list` lists it as never re-run. The plugin's other capabilities run as before. What it cannot read and is no reason to refuse anything, a title or a key a result offers, is passed over, with a note on the plugin's row of `rta doctor`. An answer in a form your rta does not know is a failed call in the same way, `plugin.view.unknown`, and never an empty one.

**A setting only a refused capability reads stays where you wrote it.** One in the plugin's `plugins:` section or in a [profile](../20-using/40-profiles.md) is accepted, does nothing until the rta that reads it, and never stops the rest of the plugin, where a key nothing reads does. `rta config show` marks it `read by a capability this rta refuses to run`.

## Configuring one

Plugin configuration is a declared input, so it is validated the same way a flag is:

```yaml
plugins:
  pg:
    host: db.internal
    database: app
```

Per environment, use [profiles](../20-using/40-profiles.md) instead — the same grammar, one level up, and the thing a grant can name.

## Writing one

```bash
rta plugin new mytool      # scaffolds one that builds, passes its suite, and runs
rta plugin dev             # compile and load it through the identical spawn path
rta plugin dev -- mytool greet world
```

`plugin new` writes a plugin that works as it stands rather than a skeleton with TODOs, so the first run succeeds and every edit after it changes something known-good. `plugin new mytool --reaches url` writes one that [connects to a service](./20-writing-a-plugin.md#a-plugin-that-connects-to-a-service) instead of greeting you. `plugin dev` loads it exactly as an installed plugin is loaded — sandbox included — without installing anything.

See [Writing a plugin](./20-writing-a-plugin.md) for the SDK and the `sdktest` conformance suite.

## Related

- [Indexes and upgrades](./12-indexes-and-upgrades.md) — what an index is, searching and installing from one, and upgrading what you installed
- [The plugin inventory](./15-the-plugin-inventory.md) — the same state seen from inside the TUI
- [Profiles](../20-using/40-profiles.md) — configuring a plugin per environment
- [Grants](../30-boundary/30-grants.md) — bounding what an agent reaches through one

## Next

[Writing a plugin](./20-writing-a-plugin.md) — fifteen minutes from `plugin new` to a plugin that runs.
