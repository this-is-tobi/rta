# Recipes

Worked examples. Each one is a real shape rather than a demonstration of a flag. The levels are *everyday* (one person, one machine), *team* (something a repository or a team shares) and *operator* (something you run for others); the minutes are rough, and "needs" is what to have before you start. With nothing set up yet, [Morning triage](#morning-triage) and [Check a machine is set up, without unlocking anything](#check-a-machine-is-set-up-without-unlocking-anything) need nothing beyond rta.

| Recipe | Level | Needs | Minutes |
| --- | --- | --- | --- |
| [Pair with an agent on a staging database, for an hour](#pair-with-an-agent-on-a-staging-database-for-an-hour) | everyday | an MCP client, the `pg` plugin and a `staging` profile | 5 |
| [Hand over one secret, once](#hand-over-one-secret-once) | everyday | an MCP client and a `kv` store with the key in it | 2 |
| [A ceiling a repository carries](#a-ceiling-a-repository-carries) | team | a repository | 5 |
| [Morning triage](#morning-triage) | everyday | nothing | 3 |
| [Certificate expiry as a cron job](#certificate-expiry-as-a-cron-job) | everyday | `jq` and a scheduler | 5 |
| [Dependency review before a release](#dependency-review-before-a-release) | everyday | a project with a lockfile | 3 |
| [Dependency findings in code scanning](#dependency-findings-in-code-scanning) | team | a repository on GitHub with Actions | 10 |
| [Audit every repository a team owns](#audit-every-repository-a-team-owns) | team | the `gh` CLI and `jq` | 10 |
| [What in the cluster is out of support](#what-in-the-cluster-is-out-of-support) | everyday | `kubectl` with a context | 3 |
| [Pin an image by its digest](#pin-an-image-by-its-digest) | everyday | nothing | 2 |
| [What is using the network](#what-is-using-the-network) | everyday | nothing | 1 |
| [Whether a record is wrong or your resolver is stale](#whether-a-record-is-wrong-or-your-resolver-is-stale) | everyday | nothing | 2 |
| [Why a file cannot be read](#why-a-file-cannot-be-read) | everyday | nothing | 1 |
| [When a domain ends, and who it is registered with](#when-a-domain-ends-and-who-it-is-registered-with) | everyday | nothing | 1 |
| [A security review you can paste into an issue](#a-security-review-you-can-paste-into-an-issue) | everyday | a host name | 3 |
| [Fill a shell with credentials, without them touching disk](#fill-a-shell-with-credentials-without-them-touching-disk) | everyday | a `kv` store | 2 |
| [Answer "what changed here" without parsing porcelain](#answer-what-changed-here-without-parsing-porcelain) | everyday | a git repository | 2 |
| [Run an agent against a scratch directory only](#run-an-agent-against-a-scratch-directory-only) | everyday | an MCP client | 3 |
| [Give an agent a short list of tools](#give-an-agent-a-short-list-of-tools) | everyday | an MCP client | 2 |
| [Be asked instead of refused, while you are at the machine](#be-asked-instead-of-refused-while-you-are-at-the-machine) | everyday | an MCP client | 5 |
| [Ship the record somewhere durable](#ship-the-record-somewhere-durable) | operator | `jq` and a scheduler | 10 |
| [Put it on a dashboard](#put-it-on-a-dashboard) | operator | Prometheus, and Loki or Grafana | 20 |
| [Set up a machine with no terminal](#set-up-a-machine-with-no-terminal) | operator | a provisioning script | 10 |
| [One config for the whole team, in git](#one-config-for-the-whole-team-in-git) | team | a shared repository | 15 |
| [Check a machine is set up, without unlocking anything](#check-a-machine-is-set-up-without-unlocking-anything) | everyday | nothing | 1 |
| [Back up a datastore, and put the backup somewhere else](#back-up-a-datastore-and-put-the-backup-somewhere-else) | operator | a datastore plugin and an S3 profile | 15 |

Three have pages of their own. [For a security team](./10-for-security-teams.md) and [For a developer](./20-for-developers.md) walk one role's tasks through the chapters that explain them, and [An agent in a cluster](./30-an-agent-in-a-cluster.md) goes end to end: a profile, a ServiceAccount token the `kube` plugin mints, an instance holding it, and an agent connected over [MCP](../95-reference/10-glossary.md#acronyms).

## Pair with an agent on a staging database, for an hour

The common case, and the one worth learning first. You want your editor's agent to help debug a slow query against staging — not production, not forever, and with a record afterwards.

**Before you start**, this recipe needs the `pg` plugin and a profile named `staging`: [Getting the first-party ones](../40-plugins/10-plugins.md#getting-the-first-party-ones) installs the first, and [Profiles](../20-using/40-profiles.md#defining-one) defines the second. On a machine with neither, `rta use staging` stops with `no profile named "staging"`, and the grant is refused because `pg.query` is not a capability there yet. A profile whose credential is `kv:` an entry of the store needs a store the agent's server can open: a passphrase store opens only with `RTA_KV_PASSPHRASE` in that server's environment, so run `rta kv init --generate` first, as [For a developer](./20-for-developers.md#set-the-machine-up-once) does, or `rta kv rekey --generate` on a store that exists. `rta doctor` notes when a server started from your shell could not open it, and an agent refused on the credential is told to ask you to run `rta agent log --detail`, where the row for that call says why.

```bash
# 1. Take production off the table entirely, for as long as you are working.
rta use staging --for 2h

# 2. Let one named agent read that one environment.
rta grant allow pg.query --profile staging --agent claude --ttl 1h \
  --rate 30/1h --note "slow query on orders"

# 3. Work. Then see what actually happened.
rta agent log --limit 50
```

Three bounds, each doing a different job:

- **`rta use staging`** means `rta mcp serve` refuses every other profile, whatever grants exist. It cannot grant anything — only take away — so it is safe to reach for first.
- **`--agent claude`** keeps the grant off your other MCP clients.
- **`--rate 30/1h`** is the one people skip. A time bound and a use bound both fail the same way: an agent in a loop exhausts them correctly and instantly. A rate limit turns a runaway into something you can notice while it is happening.

When the hour is up, all of it lapses on its own.

## Hand over one secret, once

```bash
rta grant allow kv.get deploy-token --agent claude --ttl 5m --max-uses 1
```

One key, five minutes, one read. The clearest case in the whole model — and the record shows that `kv.get deploy-token` happened without showing what came back.

To make the broad form impossible for everyone on the team, put `require-scope: [kv.get]` in the repository's `.rta-policy.yaml`, as [A ceiling a repository carries](#a-ceiling-a-repository-carries) does: `rta grant allow kv.get`, which would cover the entire store, is then an error, and only a grant naming one key is accepted.

## A ceiling a repository carries

Commit this next to your code and every clone inherits it:

```yaml
# .rta-policy.yaml
max-ttl: 15m
never:
  - pg.dump
  - vault.kv.get
never-profile:
  - production
require-scope:
  - kv.get
  - s3.object.get
```

No seal, no key distribution, no trust in how it reached the machine — because **it can only subtract**. The worst a hostile edit achieves is making rta refuse more than you wanted.

A subdirectory may tighten it and cannot loosen it, so a service inside a monorepo can be stricter than the repository root without any mechanism for that.

## Morning triage

```bash
rta sys overview
rta agent overview
rta doctor
```

`sys overview` is the host's health in one answer rather than seven commands: its first line is `ok` or the worst thing it found, and the fullest filesystem, by its bytes or by its inodes, memory pressure and load follow in that order. `agent overview` is the last hour of agent calls, how many were refused, and anything parked waiting on you. `doctor` is what rta can reach — read the `info` rows, not just the failures.

Once a week, the machine itself:

```bash
rta pkg managers          # which managers this machine has, version and path — and which it does not
rta pkg path              # which commands are installed twice, and what is wrong with the folders of $PATH
rta pkg path go           # every copy of one command: which runs, which are hidden, how to remove one
rta pkg overview          # every package manager's outdated count, the OS's updates, the kernel, a reboot owed
rta pkg outdated          # the packages, with the exact upgrade command on every row
rta pkg upgrade brew      # one manager at a time, never everything; apt and friends print the sudo command instead
```

`pkg overview` opens with a `status` row, `ok` or `warn — …` naming the worst thing it found: a manager, a tool or the OS that could not be read (said in its own row, as `could not be read — <why>`, and never as "nothing behind"), a reboot owed, or what is behind, the updates the OS offers included. Then the total behind and whether a reboot is owed, which Linux keeps a record of and macOS does not (there, the updates line says how many of them restart the machine once installed), the OS's updates or the kernel when there is something to say, the managers that have something behind or could not be read, one row each, and the ones that are current as one row, `12 current`; `--detail` lists every manager, the current ones too. Every manager is asked from your home directory, so the answer is the machine's wherever you run it, and macOS's own Ruby at `/usr/bin/gem` is skipped: its gems are Apple's, and `pkg managers` says so. The managers are asked at the same time, and on a dashboard tile all of the asking is held to one deadline a little shorter than the tile's own, so a manager that is slow is a row that could not be read and not a tile that timed out; by hand there is only the minute each command is given.

`pkg path` is for the day an upgrade changes nothing, because another copy runs. It lists the commands two managers have both installed, and those of yours that never run because the system's come first; a manager's copy in front of the system's own is what most people install one for, so those are counted and `--all` lists them. Under them is every folder of `$PATH`, in order: `fail` is one where any account can put a program, or one that is no absolute path and so is whatever folder you are in; `warn` is one another account owns or a group with other people in it writes; not there, there twice, and which of macOS's own files put it there are only said. Who installed a program is read off where it lies and nothing is started to find out. This is the `$PATH` rta was started with, and your shell's aliases and functions, which come before it, cannot be seen from here. Nothing is changed either: in zsh the answer ends with the two lines that clean the list, for you to put in `~/.zshrc`.

Binaries you installed from GitHub releases have no manager; list them once under `plugins: pkg: tools:` as `- gh=github:cli/cli` and `rta pkg tools` compares each against its latest release, and `rta pkg upgrade gh` installs it in place — fetched, hashed, checked against the digest the release publishes, swapped in atomically. A tool that is not installed yet goes to `~/.local/bin`, and the install says so when that directory is not on your `$PATH`, as it is not on a stock macOS. It takes the release's .tar.gz or bare binary for your OS and architecture and nothing else: a release that ships only a .tar.xz or a .zip is refused, and so is a download whose bytes are not a program this machine runs. The installed version is what `gh --version` prints; a binary that does not know the flag, as most kubectl plugins do not, is read from the directory krew or Homebrew keeps it in, and never by running `version`, which for kubectl and its plugins asks the cluster. A binary that is a link on `$PATH` belongs to what made the link: `rta pkg upgrade` refuses a krew plugin, which `kubectl krew upgrade` upgrades. Binaries from `go install` need no entry: they carry their module path, and appear under the go manager.

Then the detail on whatever looked wrong:

```bash
rta sys overview --detail
rta net overview --detail
rta agent log --refused
```

`--detail` opens with the same lines, then with what is behind them. `sys overview` lists the five heaviest processes, by memory when memory is what is short and by CPU otherwise, then every core, filesystem and sensor. `net overview` lists what this machine is listening on and how far each address reaches, as `rta net listen` does, then its interfaces and its hosts file.

## Certificate expiry as a cron job

```bash
rta cert expiry example.com api.example.com -o json \
  | jq -r '.rows[] | select(.[3] != "ok") | .[0] + ": " + .[1]'
```

The fourth column is the verdict — `ok`, `WARN <30d` (the window is `--warn-within`) or `EXPIRED` — and the second is the time left as text, `83d` or `expired 4191d ago`, not a number to compare; the third is the date. Rows are the most urgent first, not in the order the hosts were listed: a host that could not be checked, then by the time left, soonest first, each row naming its host in the first column. A `cert.expiry` tile re-runs every ten minutes at the soonest, since the answer moves by the day and each run is a handshake with every host listed.

The exit code says whether the check could be made, not what it found: an expired certificate exits 0, and a host that cannot be reached does not — the table is printed whole, an `ERROR` row for each host that was down, and the exit code is then `1`. To make a finding fail a job, say how bad it has to be:

```bash
rta cert expiry example.com --fail-on warn
```

That exits `4` when a certificate is expired or inside the window, and `--fail-on fail` only when one is expired or a host could not be checked. The table is printed either way, and one line on standard error says how many and names the worst ([exit codes](../20-using/10-cli.md#exit-codes)).

## Dependency review before a release

```bash
rta audit deps -o md >> release-notes.md
rta audit why some-package
```

`audit deps` checks what you already declare against [OSV](../95-reference/10-glossary.md#acronyms), and each hit says whether **you** asked for that package or something else pulled it in — which is the difference between a fix you make and a fix you wait for. `audit why` draws the whole route from the lockfile, one tree for each copy of a package the project holds twice. In a `go.mod`, Go's own standard library is checked like a dependency, at the release its `toolchain` line names, or its `go` line where that names one: `go 1.26.3` does, and `go 1.26` is a range, which is reported and not checked.

## Dependency findings in code scanning

One job says no to a vulnerable dependency, and leaves the reason in GitHub's code scanning, as an alert beside the lockfile it is in:

```yaml
# .github/workflows/dependencies.yml
name: dependencies
on: [push, pull_request]
permissions:
  contents: read
  security-events: write # the upload
jobs:
  audit:
    runs-on: ubuntu-latest
    steps:
      - uses: actions/checkout@v7
      - name: Install rta
        run: gh release download --repo this-is-tobi/rta --pattern 'rta_*_linux_amd64.tar.gz' --output - | sudo tar -xzC /usr/local/bin rta
        env:
          GH_TOKEN: ${{ github.token }}
      - name: Audit the dependencies
        run: rta audit deps --fail-on fail -o sarif > rta.sarif
      - name: Upload the report
        if: always() # the step before has failed when there is something to upload
        uses: github/codeql-action/upload-sarif@v4
        with:
          sarif_file: rta.sarif
```

The audit exits `4` when an advisory is graded `fail`, and `1` when it could not make a check ([exit codes](../20-using/10-cli.md#exit-codes)), so either fails the job, and the log names the worst. The [SARIF](../95-reference/10-glossary.md#acronyms) file has the warnings in it too, which are alerts and fail nothing. `--recursive` audits every project of a repository that holds several.

Two things to know before believing the list of alerts. Code scanning takes an alert that is not in the last report for one that was fixed, so a lockfile the audit could not read has its alerts closed until a run reads it: the job exits `1` and a line of the report says which one. A run that could not reach osv.dev writes no report, the upload of the empty file fails as well, and the alerts stay as they were. And the upload warns that the fingerprints in the file are not the ones it would have made. That is on purpose: its own come from the first line of the lockfile, and every alert would be a new one each time that line changes ([what keeps an alert the same](../20-using/10-cli.md#sarif-for-code-scanning)).

## Audit every repository a team owns

`audit deps` reads what a project already committed, and from a terminal `--path` also takes a repository URL — cloned shallowly in memory, never written to disk. So auditing a repository is one command, and auditing all of them is that command in a loop:

```bash
gh repo list my-org --limit 200 --json url --jq '.[].url' |
  while read -r repo; do
    rta audit deps "$repo" -o json | jq -c --arg r "$repo" '{repo: $r, grade: .rows[0][1], detail: .rows[0][2]}'
  done
```

Nothing is installed, resolved or built — a lockfile is a list a package manager already committed, and reading a list is not scanning. The whole tree does arrive in memory, so a very large monorepo is a very large process; `--recursive` is what finds the manifests in one.

**It is refused over MCP, and that is not an oversight.** `audit deps` is read-only and needs no grant, which is what puts it on an agent's tool list with nothing asked. A URL an agent composes is a request rta makes on its behalf, to a host the agent chose, with the reply landing in its context — the thing `http.get` carries a grant for. Point an agent at a checkout you made.

The rows grade each advisory and name the versions that fix it, from osv.dev's own records. `--detail` ends with the tools that answer what this cannot, with the target already substituted in — a full scan of what a lockfile reader never sees, the ecosystem's own auditor, the dependencies nothing imports, and an [SBOM](../95-reference/10-glossary.md#acronyms) worth committing:

```
a full scan         `trivy fs .` or `grype dir:.` — OS packages, vendored code, images, and every advisory graded
reachability        `govulncheck ./...` — whether your code can reach the vulnerable function
unused              `go mod tidy` — declared dependencies nothing imports
an sbom to keep     `syft . -o cyclonedx-json` — read once here, kept there
```

They are pointers, never wrappers: rta does not run them, parse them, or track their flags. What it owes is the invocation with the target already in it, so the next step is a paste and not a search. The rows fit what was actually read — a Go project is never told about `knip`, and a pnpm project is never told to run `npm audit`.

## What in the cluster is out of support

```bash
rta audit kube eol                        # the control plane, every kubelet, every image
rta audit kube eol --namespace payments   # one team's images, and the control plane
rta audit kube eol -o json | jq -r '.rows[] | select(.[0] != "overall" and .[1] == "fail") | .[0]'
```

`audit kube eol` reads the versions a cluster already reports — `kubectl version`, the nodes' kubelets, every pod's image tags — and grades each against endoflife.date the way `rta eol check` grades one product: past its end of life fails, inside `--warn-within` of it warns, and a supported release passes with the date it stops being one. An image is recognised by the catalogue's own names and aliases, so `postgres:15.4` is PostgreSQL 15 and `debian:bookworm-slim` is Debian 12, and a hundred replicas of one image are one row. The piece of a product that is named for the piece is told to the audit in two places: a short table built in covers the images whose tag is their product's release (`cert-manager-controller`, `longhorn-manager`, the `kube-*` images), and the `images` setting is yours, `<repository suffix>=<product>` to grade an image as a product and `<repository suffix>=-` to say an image is yours and not to be graded, which lists it as excluded and does not count it as a check that could not run. A name that merely starts like a tracked product is only suggested, never graded as it. What it cannot grade is not guessed at and not left out: an image the catalogue does not track (your own, most operators'), a floating `latest` tag, a bare digest and a tag that names no release are counted in the overall line as checks that could not run (`images not graded`, 57 of 71), and `--detail` lists each of them in a table of its own, with where it runs, a reason code (`no-product`, `suggested`, `floating`, `digest-only`, `no-cycle`, and `unanswered` when endoflife.date did not serve that product's page, which is asked again once when it says to wait and otherwise costs only that product's images) and what would change it.

What is out of support comes first, then what soon will be. An image's row names the namespaces it runs in and the workloads that run it, `shop (Deployment/web, CronJob/report)`, since that is where somebody goes to change it. An image that more than six workloads run counts them instead, a namespace at a time. In the TUI, `space` shows a row with nothing cut.

`--detail` has the same the other way round, in its `workloads` table: a line for each image of each workload, sorted by namespace, with the image as it is written there. To hand each team what it has to move:

```bash
rta audit kube eol --detail -o json |
  jq -r '.items[] | select(.id == "workloads").view.rows[] | select(.[3] == "fail") | .[:3] | @tsv'
```

The same question about the machine you are sitting at is `rta pkg outdated`; about one product, `rta eol check`; about a list you wrote down once, `rta eol watch`.

## Pin an image by its digest

```sh
rta image tags nginx --match alpine --limit 5      # the newest version first
rta image show nginx:1.31.11-alpine                # what that tag means now
```

A tag is a label somebody can move, and `digest` is the image it means at this moment: `nginx:1.31.11-alpine@sha256:…` in a Dockerfile, a chart's values or a manifest keeps meaning that one. The same page says what a review asks of an image before it runs: who it runs as, its entrypoint and ports, when it was built and from which commit, how large it is, and the platforms it is published for, and `rta image show nginx linux/arm64` describes it as the nodes of that kind run it.

Nothing is pulled and no container engine has to run: the registry is asked for three short documents. It reads what `docker pull` reads with nobody signed in, on Docker Hub, GitHub, Quay or any other registry, and a Helm chart kept in one as well. A private image is refused, because rta sends no credential to a registry, and so is one served over plain http. A registry of your own on a private address is reached with `--local-network`.

An agent needs a grant for both, since the registry is of its choosing and the answer is a stranger's text. `rta grant allow image.show ghcr.io/your-org/` lets it read what is published there, and nothing else.

## What is using the network

```bash
rta net traffic                    # who is talking, over two seconds
rta net traffic firefox            # one program and all of its connections, by a part of its name or its pid
rta net traffic --seconds 10 --names
```

The programs of this machine come first, by what went in and out while it was measured and then by all they have carried, and under them each connection with its peer, its port, and who opened it. In the TUI `enter` on a program lists its connections, `enter` on a connection asks whose address that is, and `N` shows the names of all of them: your resolver is asked for those, so it learns whom you talk to.

The system keeps these counters whether or not anybody reads them, and rta reads them twice. No packet is looked at, so it takes no root and says nothing of what was sent: for that there is `tcpdump`. What goes from this machine to itself is left out.

macOS counts every program of every account, over [UDP](../95-reference/10-glossary.md#acronyms) and [QUIC](../95-reference/10-glossary.md#acronyms) as well, and a program that asks, hangs up and asks again is listed with no connection. Linux counts TCP, so a UDP peer is listed as `not counted`, and a connection that ended while it was measured is not seen. It says whose each connection is, and names the program for your own account's: with `sudo` all of them have a name. In a container it is that container's network, and no other.

## Whether a record is wrong or your resolver is stale

```bash
rta net dns shop.example.com                              # what this machine gets
rta net dns shop.example.com --resolver 1.1.1.1           # what that server says
rta net dns example.com --type SOA --resolver 9.9.9.9     # the zone's serial, on another one
```

The first is this machine's own answer, its hosts file and the resolvers of a VPN included. A server given in `--resolver` is asked itself, for the name as it is typed: no hosts file, no search domain, and a wildcard such as `'*.example.com'` as it stands in the zone. Each of its records comes with a [TTL](../95-reference/10-glossary.md#acronyms), which is how long an old answer may still be around after a change. [SOA](../95-reference/10-glossary.md#acronyms) and [CAA](../95-reference/10-glossary.md#acronyms) have no answer from the system, and for a [CNAME](../95-reference/10-glossary.md#acronyms) it gives any name of the chain an alias leads to, which the first command shows as `alias of`. So without `--resolver` a `--type` of one of these is asked of this machine's first nameserver, and `--detail` says which server answered.

In a script, the code of the error tells the answers apart. `net.dns.failed` is a server that did not answer or could not find out, and says nothing about the name. `net.dns.nxdomain` is a server saying that there is no such name, `net.dns.norecords` that the name has no record of that type. Where the system answers it is `net.dns.norecords` for both, since it does not say which of the two it was.

## Why a file cannot be read

```bash
rta fs access /srv/app/conf/app.yml --user www-data
rta fs access /data/dump.rdb --user 999:1000     # as a container is given its account
rta fs access ~/Documents/report.pdf             # for the account you are
```

"Permission denied" names the file, and what denied it is as often a folder five levels above. The answer says whether the account may read, write and run the file, and under it is the way there, each folder and each link with its owner, its group and its mode: the one that stops the account says so, with the rule that counted. One rule does. An owner is held to the owner's part of the mode and one of the group to the group's, also where others are given more, and an access list, Linux's or macOS's, goes before that where there is one: `ls` shows it as a `+` and nothing else.

It is worked out from what is written on the way, so nothing is opened and you need not become the account. For your own account the system is asked as well, and its answer wins where it knows better. Where you may not look inside a folder that the other account may enter, the answer says that rather than guess: ask again with `sudo`. What is not seen for another account is a Linux capability, a refusal of SELinux or AppArmor, and what macOS keeps from a program rather than from an account.

## When a domain ends, and who it is registered with

```bash
rta net domain shop.example.com                                       # answered for example.com
rta net domain example.com --warn-within 60d
rta net domain example.com -o json | jq .numbers.days_left
```

The registry is asked, over [RDAP](../95-reference/10-glossary.md#acronyms), which took the place of whois: when the domain ends, when it was registered and last moved to another registrar, who that is, its name servers, and whether it is held, about to be deleted or locked against a transfer. The name may be any host in the domain, and only the registered part is sent.

Not every registry says everything. The one of .de does not say when a domain ends, and a few, .it and .eu among them, do not answer at all: that is `net.domain.nordap`, which names the page of the registry. `net.domain.unregistered` is a registry saying that nobody has the name.

## A security review you can paste into an issue

```bash
{
  rta audit web example.com -o md
  rta audit mail example.com -o md
  rta cert chain example.com -o md
} > review.md
```

Every finding cites the [OWASP](../95-reference/10-glossary.md#acronyms) Top 10 category and the [CWE](../95-reference/10-glossary.md#acronyms) it comes from, so the output is reviewable by somebody who was not in the room. A DNS lookup that `audit mail` could not make is counted in the overall line as a check that could not run, and is never reported as a record the domain is missing.

## Fill a shell with credentials, without them touching disk

```bash
eval "$(rta kv env --prefix APP_)"
```

Or for a tool that wants a file:

```bash
rta kv get tls-cert --out /tmp/server.pem   # written at 0600
```

## Answer "what changed here" without parsing porcelain

```bash
rta git overview
rta git overview -o json | jq '.numbers.behind'
rta git status -o json | jq '.rows'
rta git blame internal/grant/grant.go
rta git diff internal/grant                   # what is uncommitted in one file or directory
rta git diff go.mod --commit HEAD~3           # what one commit did to one file
rta git log --range main..feature             # the commits feature adds to main
rta git diff --range main...feature           # what they change, as a pull request shows it
```

`git overview` opens with a `status` row, `ok` or `warn — …` when the next command depends on something: a rebase, a merge or a sequence of picks left half-finished, paths left unmerged, an upstream that is gone. Under it:

- `repo` is where the repository is, or its name alone on a dashboard tile and to an agent over MCP.
- `branch` says what git is in the middle of doing to it, `topic, rebasing 1 of 2`, and `state` the command that goes on with that and the one that gives it up.
- `tracking` is what the branch tracks and how far it has drifted: `none — never pushed` for one with no upstream, and `fetched 9d ago` inside the brackets once the last fetch is more than a day old, since `up to date` is only the picture that fetch left. In a shallow clone, whose history can end before the two meet, it says that they differ and gives no count. The fetch age is the modification time of the repository's `FETCH_HEAD`, so a clone nobody has fetched since shows none, and nothing here reaches the network.
- `working tree` tells staged, modified and untracked apart. One that takes more than two seconds to read is `could not be read`, with no count and a verdict that warns, and the other rows are answered all the same.
- `stash` says how many there are and how old the newest is, and `last commit` ends with its age.

For a script, `-o json` carries the counts under `numbers`: `ahead`, `behind`, `unmerged`, `staged`, `modified`, `untracked` and `stash`. One that is not known is not there, so `null` is a branch with nothing to compare it with or a tree that could not be read, and `0` is that there are none. `ahead` and `behind` are counted to 500, so 500 is that many or more.

`git diff` finds the repository from the file it is given, so a checkout elsewhere needs no second argument: `rta git diff ~/src/shop` is everything uncommitted in that one, and `rta git diff ~/src/shop/go.mod` one file of it. A name that neither the working tree nor the commit holds is refused, where an empty answer means a file with no change in it. In the TUI, `enter` on a row of `git status` opens the diff of that file, and on a commit of `git log` or a line of `git blame` the patch of that commit, in the repository the list was read from.

`--range` is read as git reads one. In `git log`, a branch, a tag or a commit by itself is listed in place of `HEAD`, and `main..feature` is what `feature` has and `main` has not, with a `total` whatever the limit. In `git diff`, `main..feature` compares the two as they are, and `main...feature` compares `feature` with the commit it left `main` at. A side left out is `HEAD`, so `main..` is what the branch you are on adds. A shallow clone may end before the two meet: the log then says that commits may be on both sides, and the diff with three dots is refused rather than made from another commit. One log reads 100,000 commits at most, for ten seconds, and says so when it stopped there.

A partial clone, as `git clone --filter=blob:none` makes one, is read for what it holds: the status, the log, the branches and what is uncommitted are the answers a whole clone gives. A blame, or what an older commit did, may need a version that git left with the remote. rta fetches nothing, so it names what is missing and says that asking git the same brings it here, after which rta answers too.

A dashboard tile says the same in fewer words, what decides the next command first: `1 ahead, 1 behind origin`, and `3h ago · fix: the subject` for the last commit, whose hash and author are on the page the tile opens. It works against a local checkout or a remote URL cloned in memory, and it is read-only. A password or a token in that URL is used for the clone and said nowhere: `audit deps` heads its report with `https://***@git.example.com/org/repo`, and a clone that fails is refused under the same name.

**A remote URL is a person's affordance, and rta refuses one over MCP.** Every `git` capability is read-only and needs no grant, which is what puts it on an agent's tool list with nothing asked — and a URL an agent composes is an outbound request on the way there and a stranger's commit messages arriving in the model's context on the way back. That is `http.get`, which is gated. Point an agent at a checkout you made.

## Run an agent against a scratch directory only

```bash
cd /tmp/scratch
rta mcp install claude --as sandbox --root /tmp/scratch
```

Every path argument must sit under a root, and the default root is the directory the server started in. The client launches the server, so the root goes into the registration; rta prints the roots at startup rather than leaving them to be discovered from a refusal.

Widen deliberately, never by default:

```bash
rta mcp install claude --as sandbox --root ~/projects --root /tmp/scratch
```

## Give an agent a short list of tools

```bash
rta mcp install claude --as reviewer --area git --area fs --area note
```

An agent reading code has no use for the cluster or the databases, and a client that loads every tool up front pays for theirs before the first call. `--area` takes the first word of a tool's name, so this registration lists the `git`, `fs` and `note` tools and nothing else, and the handshake names only those three. A call to any other tool is an unknown tool, in [the record](../30-boundary/40-audit-trail.md) like any other probe. It only narrows: what an agent may do in those three areas is still decided by grants, exactly as before. `rta mcp install` refuses an area rta has no tool in, with the nearest to what was typed, and [Offering fewer tools](../30-boundary/20-mcp.md#offering-fewer-tools) has the rest.

## Be asked instead of refused, while you are at the machine

```bash
rta mcp install claude --consent --consent-notify
```

A call needing a grant nobody issued parks rather than failing:

```bash
rta agent pending
rta agent show                 # including what it would do, from its own --dry-run
rta agent approve              # shows the call and asks `Approve once? [y/N]`
```

[Grants](../30-boundary/35-roles-consent-and-the-guard.md#live-consent-when-you-would-rather-be-asked) says what answering does, that it creates no standing grant, and why this is off by default: only turn it on when you are actually present.

## Ship the record somewhere durable

Every row carries the sequence number the record assigned it, and `--after` takes one, so an append picks up exactly where the last one stopped:

```bash
ARCHIVE=~/audit/rta.jsonl
cursor=$(jq -rs 'map(.seq | tonumber) | max // 0' "$ARCHIVE" 2>/dev/null)
cursor=${cursor:-0}
rta agent log --after "$cursor" --limit 500 -o json \
  | jq -c '.records[]' >> "$ARCHIVE"
```

Each line of the archive is one call keyed by column name (`seq`, `at`, `capability`, `outcome`, `authorized`, `why`...), so it is read the same by `jq`, by Promtail and by whoever opens it in a month. The keys of a line come out in alphabetical order, which no reader depends on. A run on a machine with no archive yet starts from `0`: `jq` finds no file, prints nothing, and the second line gives the cursor its start.

Run it on a timer and the archive grows by what happened and nothing else. The cursor lives in the archive itself, so there is no second file to lose, and a run that finds nothing new writes nothing.

`--since` asks the same question the way a person does — `--since 2h` while something is going wrong, `--since 2026-08-30` when writing it up. It is the right flag for reading and the wrong one for shipping: a duration has a boundary, and a sequence number does not.

Anything that is not a terminal gets the same columns in the same order whatever the batch holds, and `at` is the record's own instant in [UTC](../95-reference/10-glossary.md#acronyms) (`2026-10-18T14:46:24Z`), so an archive is still readable a month later; only the one-line view at a terminal shows the time of day, local, and the columns a row has something to say in.

## Put it on a dashboard

The Grafana stack takes this in two halves. On a machine, rta meets both without a listener or a port; in a pod, where there is no node_exporter to write into, `rta mcp serve --observe` is the answer instead — see below.

**Loki takes the lines.** The cursor above is already what a log shipper wants — an append-only record with a sequence number — so point Promtail or Alloy at the JSONL file the recipe above writes, or run the same loop into `logger`/`vector`.

**Prometheus takes the counters.** One command writes the standard text exposition format into node_exporter's textfile collector:

```bash
rta agent metrics > /var/lib/node_exporter/textfile_collector/rta.prom.$$ \
  && mv /var/lib/node_exporter/textfile_collector/rta.prom.$$ \
        /var/lib/node_exporter/textfile_collector/rta.prom
```

Write-then-rename because the collector reads the file whenever it likes, and half a file is a parse error that drops every series in it. A timer every minute is plenty; nothing here changes faster than that.

**In a pod there is no textfile collector**, so a hosted server exposes the same numbers itself:

```bash
rta mcp serve --as work --http :8443 --token-file tokens.txt --observe :9090
```

`--observe` is a *second* listener and never the `--http` one. `/livez` and `/readyz` answer without a credential — a liveness probe that needs a token is one more thing to get wrong at three in the morning — and `/healthz` answers as readiness for tooling that asks by that name. `/metrics` sits behind the same bearer check MCP does, because these counters name which agent called what and how often it was refused, and "the port is only bound internally" is the assumption that goes wrong. Point a `ServiceMonitor` at it with a `bearerTokenSecret` holding one of the tokens from `--token-file`.

The two probes mean different things, which is the only reason there are two. `/livez` consults nothing and says the process is still serving: restart me if this stops answering. `/readyz` writes to the data directory and reports whether the record can actually be written — a detached volume or a full disk leaves a server that still accepts connections and still authenticates callers while silently failing at the one thing it is for, and that is the state that should take a pod out of rotation rather than restart it.

| Series | What it counts |
| --- | --- |
| `rta_agent_calls_total` | every call ever, including any retention has dropped — a counter that survives rotation |
| `rta_agent_calls_recorded_total{capability,agent,outcome,authorized}` | the retained record, split the four ways worth splitting |
| `rta_agent_calls_retired_total` | what retention dropped, so the gap between the two above is visible rather than merely handled |
| `rta_grants_active{capability,agent}` | reach in force right now — a grant bound to a plugin build that neither answers here nor runs in an open server covers nothing, and is not counted |
| `rta_agent_pending` | calls parked, waiting for a person |
| `rta_record_intact` | 1 while the hash chain verifies end to end |
| `rta_record_bytes`, `rta_record_segments` | the record's own size |
| `rta_cli_tokens_total{cli,model,provider,kind}` | the tokens the AI CLIs spent, by kind of token: `input`, `cache_write_5m`, `cache_write_1h`, `cache_read` and `output` (reasoning is a part of output, and has no series of its own), summed over every project and session and over every day ever counted: what is older than `hooks.usage_keep` stays in it as a total a day, so the counter does not fall as the totals let an hour go |
| `rta_cli_cost_dollars_total{cli,model}` | those tokens at API list price, from rta's dated table or `hooks.prices`, for the calls that have a price: a call on your own key is in the tokens and not here. An estimate, not a bill |
| `rta_cli_plan_used_ratio{cli,window}` | how much of an AI CLI's plan window is used, from 0 to 1, with Copilot's credits against the allowance you stated; left out of a window that has reset since its figure was seen |
| `rta_cli_plan_resets_timestamp_seconds{cli,window}`, `rta_cli_plan_observed_timestamp_seconds{cli,window}` | when that window resets, and when its figure was last seen, in Unix seconds |

**The `rta_cli_` series are not the record's kind of number.** They are the AI CLIs' own figures, as the files they keep on this machine recorded them, and nothing seals those: a person can delete a transcript, and a CLI prunes its own. They are derived and could be recomputed from those files, which is what they keep of the rule that every number here can be recomputed, and they are worth a panel and not an alert on tampering. A scrape counts the history for at most three seconds and carries on at the next, so a first reading of a long history rises over a few scrapes. `rta mcp serve --observe` exposes them only where those files exist: in a pod, with no CLI on it, the families are declared and empty. See [Tokens and cost](../30-boundary/42-what-your-ai-clis-did.md#tokens-and-cost) for what each figure is.

**`rta_record_intact == 0` is the alert worth having.** A record that stops verifying is either a bug or somebody editing it, and both are things to hear about in minutes rather than at the next review:

```yaml
- alert: RtaRecordBroken
  expr: rta_record_intact == 0
  for: 1m
  annotations:
    summary: "rta's agent record no longer verifies — run `rta agent log --detail`"
```

Nothing is kept to produce the record's series: rta stores no counters, so every number in them is one you could recompute from the record itself.

The record is hash-chained, so an edited or missing entry is visible:

```bash
rta agent log --detail
```

That makes tampering *visible*, not impossible — which is the realistic goal for a local file, and enough to catch the quiet single-line edit.

Nobody has to ask for it to be told: `rta agent overview` and its dashboard tile open on `fail` while the record does not verify, and name the entry it breaks at. The tile looks again every five minutes, and the page `enter` opens looks every time.

## Set up a machine with no terminal

Everything here is idempotent, so it belongs in a provisioning script, a Dockerfile, or a dotfiles bootstrap that runs on every login:

```bash
# The credential goes in the store, never on a command line.
rta kv set staging-db-password --file /run/secrets/db-password

# The environment, one line per plugin.
rta profile set staging --note "shared staging" --ttl 8h \
    --plugin pg --set host=db.staging.internal --set tls=require \
    --secret password=kv:staging-db-password

rta profile set staging --plugin s3 --set url=https://s3.staging.internal

# The ceiling, in your own policy file rather than in any repository.
rta policy require
```

Three rules worth knowing before you write that script:

- **A value on a command line is in `ps`, in your history, and in most CI logs.** `rta kv set` asks for a value at a terminal when given none, takes `--file`, and `--file /dev/stdin` works from a pipe. `rta profile set --set` refuses a declared credential outright, so this is enforced rather than advised.
- **`--set` states the whole block.** A second run that mentions only `host` removes `tls` — and says which keys it dropped. `--only` does the same with its fences, and names the ones it takes off as `unfenced`. Restate the block you mean.
- **`$RTA_CONFIG` matters in a container.** With no config directory the config path falls back to `./.rta.yaml`, and a working-directory file is not honoured: its `profiles:`, `plugins:` and `dashboard:` blocks are all ignored, because that file could have come from a repository you cloned. `rta profile set` refuses to write there rather than succeeding silently.

Then check it, without unlocking anything:

```bash
rta profile list && rta policy show && rta doctor
```

## One config for the whole team, in git

A team that names its deployments consistently can write the whole map once — every app, every environment, every cluster — and every member points rta at the same checked-in file. What makes this safe to share is that the file carries *references and coordinates, only*: where things are and which stored entry fills each credential, never a value.

`infra/rta.yaml`, in the repository the team already owns:

```yaml
# yaml-language-server: $schema=config.schema.json    # `rta config schema > config.schema.json`, committed beside it
profiles:
  shop-staging:
    note: "shop, staging — safe to hand to an agent"
    ttl: 8h
    plugins:
      pg@685186a7f1c2:
        kube: staging/shop/svc/postgres:5432
        secrets: {password: kube:postgres-creds/password}
      pg/analytics@685186a7f1c2:    # a second database, picked as --profile shop-staging/analytics
        kube: staging/shop/svc/postgres-analytics:5432
        secrets: {password: kube:analytics-creds/password}
      s3@a586c1f19b04:
        set: {url: https://s3.staging.internal, bucket: shop-assets}
        secrets: {secret-key: kv:shop-staging-s3}
  shop-prod:
    note: "shop, production — grants only, short ones"
    ttl: 1h
    plugins:
      pg@685186a7f1c2:
        set: {host: db.prod.shop.internal, tls: require}
        secrets-from: prod/shop
        secrets: {password: kube:postgres-creds/password}
```

Each member's shell setup names it:

```bash
export RTA_CONFIG="$HOME/dev/infra/rta.yaml"
```

Two facts carry the whole arrangement:

- **`RTA_CONFIG` is the trust decision.** A config path somebody named is honoured in full; a `.rta.yaml` merely sitting in a cloned repository is not — its profiles are ignored, so a repository cannot ship a `prod` profile pointing at your cluster and wait for you to `cd` into it. Exporting the variable *is* the moment a person chooses to trust the team's file.
- **Credentials stay personal even though the map is shared.** `kv:shop-staging-s3` names an entry in each member's own encrypted store — the file says *which* entry, each person runs `rta kv set shop-staging-s3` once with their own value. `kube:` references go further: the Secret is read from the cluster at call time with each member's own kubectl credentials, so [RBAC](../95-reference/10-glossary.md#acronyms) keeps deciding who can actually resolve the profile, and offboarding is the cluster access removal the team already does.

rta keeps the keys it makes beside the config file, which is now in that repository. Put `kv.identity` and `kv-exposed.identity` in its `.gitignore` before anyone runs `rta kv init --generate` or `rta kv expose` there: whoever has a member's key can open a copy of that member's store.

New machine, whole setup:

```bash
export RTA_CONFIG=... && rta kv set shop-staging-s3 && rta doctor
```

`rta doctor` then names anything missing per profile — the pin that does not match the installed plugin, the store entry not yet created — which is the onboarding checklist, generated instead of maintained.

## Check a machine is set up, without unlocking anything

```bash
rta kv status      # where the store is and what can open it
rta profile list   # configured environments, and whether each is usable
rta doctor
```

`kv status` answers without unlocking the store, which makes it safe in a provisioning script.

## Back up a datastore, and put the backup somewhere else

Six plugins write a backup, and the shape is deliberately the same in each — `--out <file>` on the way out and, where rta has the other half, the file as the first argument on the way in. `vault` and `etcd` spell the first half `snapshot`, because that is the word each of them uses for it:

```bash
rta pg dump      --profile shop-prod --out shop-$(date +%F).dump
rta mysql dump   --profile shop-prod --out shop-$(date +%F).sql
rta mariadb dump --profile shop-prod --out shop-$(date +%F).sql
rta vault snapshot   --profile vault-prod --out vault-$(date +%F).snap
rta qdrant dump  --profile search-prod --collection docs --out docs-$(date +%F).snapshot
rta etcd snapshot    --profile coord-prod --out etcd-$(date +%F).snap
```

Every one of them writes `0600`, refuses to overwrite a file that already exists, removes what it made if the run fails, and prints how to restore the file it just wrote. That last line is the point: a backup nobody knows how to restore is a belief about a backup.

**Five of the six have an `rta` restore. `etcd` does not, and that is etcd rather than rta.** Its v3 protocol streams a snapshot out and takes nothing back in — no service in it carries a restore RPC — so restoring is `etcdutl snapshot restore`, which builds a data directory with etcd stopped, on every member, from the same file. `etcd.snapshot`'s own receipt prints that sequence at the moment you take the backup. rta ships no `etcd restore` rather than a command that would take the name of the thing you need and then not do it.

**All of them refuse over MCP**, and that is not a gap to be granted around. A whole datastore has no blast radius a grant could name, so the refusal is the answer rather than a missing feature — an agent that needs rows still has `pg.query` or `mysql.query`, bounded per call. Restores are `Destructive`, so a person types through `--yes` before a file replaces a database.

Getting the file off the machine is the second command, not a flag:

```bash
mkdir backups && mv shop-$(date +%F).dump backups/
rta s3 bucket upload backups --profile backups-s3 --bucket nightly --prefix shop/$(date +%F)/
```

And back, the same two steps in reverse:

```bash
rta s3 bucket download --profile backups-s3 --bucket nightly --prefix shop/2026-08-01/ --out restored
rta pg restore restored/shop-2026-08-01.dump --profile shop-staging --yes
```

Two gated commands rather than one capability reaching into two services, which is on purpose: each half is separately consented, separately scoped, and separately in the record.

**`cnpg` is the exception, and it is a different shape on purpose.** A CloudNativePG cluster already knows where its backups go — an object store, the barman-cloud plugin's `ObjectStore` that the cluster names, or a volume snapshot class, configured on the cluster itself — so there is no file for rta to write and no destination for it to choose:

```bash
rta cnpg backup show --cluster shop-prod-db      # how it is set up, where backups land, and the schedules
rta cnpg backup request --cluster shop-prod-db   # ask the operator to take one now, by the method the cluster is set up for
rta cnpg backup list --cluster shop-prod-db      # what it did, and where it went
```

`show` follows the cluster to the object store it names and reads what the resource states: the destination, the retention, the recovery window and the names of the Secrets it references, never a Secret. `request` says which method it used when the cluster has only one, and refuses with the list when it has several.

The request carries a cluster reference and nothing else. Destination, credentials, retention and encryption all come from the cluster, which is what makes this the one mutating capability in an otherwise read-only plugin: there is no place for a caller to point it at. It is `Write`, so an agent needs a grant for it — one that names the cluster, so consent is about *this* database rather than about the plugin.

It is refused outright for a cluster that configures no backup. CloudNativePG accepts such a request and fails it minutes later, in a place nobody is watching — so rta reads the cluster first and tells you now.

**Know what your dump does not carry.** Each of these backs up one thing, and the material it needs beside itself lives somewhere the dump cannot reach. Every one of them says this on its own receipt as well, at the moment you take the backup — this table is the same facts where a backup strategy gets planned rather than where one gets run:

| Dump | What it leaves behind | Where that lives |
| --- | --- | --- |
| `pg.dump` | roles, tablespaces — a restore onto a fresh server fails on every ownership line | `pg_dumpall --globals-only` |
| `mysql.dump`, `mariadb.dump` | users and grants — a single-database dump carries no `mysql.user` rows | `mariadb-dump --system=users`; MySQL has no such flag, so `mysqldump mysql` |
| `qdrant.dump` | aliases — the snapshot restores the collection, not the name pointing at it | the alias API |
| `vault.snapshot` | the unseal keys, and the snapshot is **sealed with the source cluster's** — a restore without them is a file you cannot open | wherever `operator init` output was stashed, never Vault itself |
| `etcd.snapshot` | the cluster's own identity — membership, peer URLs and TLS material. The restore mints a new cluster ID and takes the topology from its own flags | your etcd configuration, wherever that is kept |

## Related

- [Grants](../30-boundary/30-grants.md) · [Team policy](../30-boundary/50-team-policy.md) · [The record](../30-boundary/40-audit-trail.md)
- [Writing a plugin](../40-plugins/20-writing-a-plugin.md) — if the capability you want does not exist yet

## Next

[For a security team](./10-for-security-teams.md) — deploying rta, committing a ceiling, handing out roles, reviewing grants and the record, stopping an agent.
