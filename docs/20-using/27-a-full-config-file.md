# A full config file

One whole file to copy and cut down, then dashboards for one job each and palettes to paste. [Config examples](./26-config-examples.md) takes the same subjects one need at a time and has more kinds of plugin. The keys are explained in [Your config file](./22-your-config-file.md), [Dashboard and theme](./25-dashboard-and-theme.md) and [Profiles](./40-profiles.md).

No key here is needed. Keep the blocks you have a use for and delete the rest: a key you leave out is at its default. Then run `rta config check`, which names every line that is wrong and what to write instead.

- **The names are made up.** `shop` is the project, `example.com` its domain, `staging-cluster` and `production-cluster` are kubeconfig contexts.
- **A plugin that is installed needs its digest**, `kube@609e31ded3e4:` and not `kube:`, under `profiles:` and under `plugins:`. `rta config check` gives the line to write, and [Config examples](./26-config-examples.md) says how to keep it current.
- **A plugin you do not have is named by the check too.** Install it (`rta plugin install kube`), or delete its entries and the tiles about it.
- **No credential is in it.** `secrets:` holds the name of an entry of [rta's store](./50-secrets.md) (`rta kv set staging-redis-password` makes one) or of a Kubernetes Secret.

## The file

```yaml
# ~/.config/rta/config.yaml

# What a command prints when it is given no -o: pretty, json, yaml, csv or md.
output: pretty

# The kubeconfig files the plugins that run kubectl read, in place of $KUBECONFIG and ~/.kube/config.
# kubeconfig: [~/.kube/config, ~/.kube/shop.yaml]

# On Linux, hold each plugin to what it needs, and start none where the kernel cannot.
# confine: strict

theme:
  primary: "#B990D4"     # keys, the selection, bars: a softer violet than the built-in one
  status: alerts         # warnings and failures in colour, ok in plain text; `all` draws ok in green too

hooks:                   # for the AI CLIs `rta hook install` put rta's hooks into
  keep: 90d              # how long the record of what they did is kept; 30d when left out
  usage_keep: 730d       # how long the totals of tokens are kept; 400d when left out
  rules:                 # each is off when left out; run `rta hook install` after turning the first one on here
    rule_of_two: ask     # asks before a send, in a session that read what others wrote and touched a secret
    secret: tell         # says that a call touches a secret
    destructive: tell    # says that a command destroys what it cannot give back, a forced push or a `rm -rf` of the project
    rta_commands: tell   # says that the agent ran an rta command that is yours to run, such as `rta grant allow`
    # nudge: tell        # tells the agent that rta has tools for the program it is running

# The screen bare `rta` opens on, with no environment switched on.
dashboard:
  width: 6                                       # half the screen for each tile, unless a section or a tile says otherwise
  hidden: [time.at]                              # an automatic tile to leave out
  order: [sys.overview, agent.overview, git.overview]   # these first; the others follow
  sections:
    dates: {collapsed: true}                     # starts folded; its header still says the worst of what is in it
  add:                                           # beside the automatic tiles, so a plugin you install later gets its own
    - {id: agent.usage, refresh: 5m}             # how much of each AI CLI's plan is used
    - {id: github.overview}                      # the repository under `plugins:` below, or the checkout you are in
    - {id: eol.watch, section: dates}
    - {id: pkg.overview, section: dates}
    - {id: cert.expiry, with: {targets: [example.com, shop.example.com]}, section: dates}
    - {id: http.get, ask: true}                  # never runs by itself: enter opens its form and asks for the url
  views:                                         # whole screens, each drawn in place of the one above
    production:
      sections:
        databases: {width: 6, height: 12}        # two to a row, tall enough for a cluster's whole status
      tiles:                                     # stated exactly: nothing else is drawn
        - {id: kube.overview, profile: shop-prod, width: 12}
        - {id: kube.event.list, profile: shop-prod, with: {namespace: [shop-web, shop-billing]}, width: 12}
        - {id: cnpg.status, profile: shop-prod, section: databases}   # one panel for each cnpg connection
        - {id: grant.list, width: 6}             # what an agent may do while you are here
        - {id: agent.overview, width: 6}
    production-data:
      width: 6
      tiles:
        - {id: pg.overview, profile: shop-prod}
        - {id: vault.overview, profile: shop-prod}
        - {id: s3.overview, profile: shop-prod, with: {stale-after: 36h}}   # amber when nothing was written for 36 hours

# The environments. `rta use shop-staging` switches one on, `--profile shop-staging` names one for a single call.
profiles:
  shop-staging:
    note: shop, staging
    color: "#4CD0F1"           # the badge, the keys and the selection while it is on
    dashboard:                 # its own screen, written here since no other environment shows it
      width: 6
      tiles:
        - {id: kube.overview, profile: shop-staging}
        - {id: pg.overview, profile: shop-staging}
        - {id: redis.overview, profile: shop-staging}
        - {id: git.overview}
        - {id: note.list}
    plugins:
      kube:
        set: {context: staging-cluster}
        only: {namespace: [shop]}                       # a call that names another namespace is refused
      pg:
        kube: staging-cluster/shop/svc/shop-pg-rw:5432  # a `kubectl port-forward` rta opens for the one call
        set: {database: shop, user: shop}
        secrets: {password: "kube:shop-pg-app/password"}
      redis:
        set:
          address: cache.staging.example.com:6379
          tls: true
          username: rta
        secrets: {password: "kv:staging-redis-password"}

  shop-prod:
    note: shop, PRODUCTION
    ttl: 2h                    # `rta use shop-prod` switches itself off after two hours
    color: "#F04BE8"           # nothing else here is magenta, so the screen says where you are
    theme:
      faint: "#7A3A74"         # the borders too; a profile states primary, accent, label, muted and faint, never a status colour
    dashboard: [production, production-data]   # drawn in this order: the first on arrival, `V` for the next
    plugins:
      kube:
        set: {context: production-cluster}
        only: {namespace: [shop-web, shop-billing]}
      cnpg/web:                # `name/label` when an environment has several of a plugin; --profile shop-prod/web picks one
        set: {context: production-cluster}
        only: {cluster: [web-pg], namespace: [shop-web]}
      cnpg/billing:
        set: {context: production-cluster}
        only: {cluster: [billing-pg], namespace: [shop-billing]}
      pg/web:
        kube: production-cluster/shop-web/svc/web-pg-ro:5432           # the replicas, so reads stay off the primary
        set: {database: web, user: web}
        only: {database: [web]}
        secrets: {password: "kube:web-pg-app/password"}
      pg/billing:
        kube: production-cluster/shop-billing/svc/billing-pg-ro:5432
        set: {database: billing, user: billing}
        only: {database: [billing]}
        secrets: {password: "kube:billing-pg-app/password"}
      vault:
        set: {url: "https://vault.example.com", kv-mount: secret}
        secrets: {token: "kv:prod-vault-token"}
      s3:
        set:
          url: https://s3.example.com
          region: eu-west-1
          access-key: SHOPBACKUPREADER         # an identifier, not a secret
        only: {bucket: [shop-backups]}
        secrets: {secret-key: "kv:prod-s3-secret-key"}

# Each plugin's own settings, in force whichever environment is on. A profile's `set:` goes over them.
plugins:
  http:
    timeout: 10s               # 30s when left out
  cert:
    warn-within: 21d           # a certificate that ends within this long is a warning; 30d when left out
  eol:
    warn-within: 180d          # a version whose support ends within this long is a warning; 90d when left out
    watch.products:            # a product, `product@cycle` or a range: name the versions you run
      - kubernetes@1.35
      - postgresql@17
      - redis@8.2
      - ubuntu@24.04
  pkg:
    tools:                     # programs no package manager knows, held to their latest release
      - k9s=github:derailed/k9s
      - stern=github:stern/stern
  sys:
    ps.sort: mem               # `rta sys ps` by memory; by CPU when left out
  github:
    repo: shop/storefront      # for a call from outside a checkout; the token is $RTA_GITHUB_TOKEN, or a profile's `secrets:`
  docker:
    context: desktop-linux     # a context `docker context ls` shows, named even when it is the current one

# The servers your own calls act with gh's or glab's login on. `rta login github` asks you, then writes the line.
# logins:
#   github@609e31ded3e4: [github.com]

# Bundles of grants, each issued under one word: `rta grant issue staging-dev`. A role grants nothing by being here.
roles:
  staging-dev:                 # a day of work on staging, rows included
    agent: claude
    ttl: 8h
    grants:
      - kube.overview --profile shop-staging --rate 60/1h
      - kube.pod.list shop --profile shop-staging
      - kube.event.list shop --profile shop-staging
      - pg.schema --profile shop-staging
      - pg.query --profile shop-staging --rate 60/1h
      - redis.key.list --profile shop-staging
  prod-look:                   # how production is, and no row and no secret of it
    agent: claude
    ttl: 1h
    grants:
      - kube.overview --profile shop-prod --rate 30/1h
      - kube.pod.list shop-web --profile shop-prod
      - cnpg.status --profile shop-prod/web
      - pg.status --profile shop-prod/web
  site-check:                  # the public face of the shop: each line names the one host it may reach
    agent: claude
    ttl: 4h
    grants:
      - net.dns example.com
      - cert.expiry shop.example.com
      - audit.web shop.example.com --max-uses 5
      - audit.mail example.com --max-uses 5
```

It is long because it has one of everything. When yours grows, [split it](./22-your-config-file.md#split-it-across-files): the environments, the roles and the screens each make a good file of their own in `config.d`.

## Dashboard ideas

Each block is a view, a whole screen of its own that is drawn in place of the everyday one and leaves it as it is. Save one as a file in `config.d`, `~/.config/rta/config.d/30-oncall.yaml` say, and press `V` in the TUI until it is drawn. An environment that lists its screens has `V` walk those and no others while it is on, so add the view's name to its `dashboard:` line to have it there. Where a tile names `shop-prod`, that is the profile of the file above.

A tile runs only while its screen is drawn, and `rta dashboard list --view oncall` prints how often each one does. One that runs every hour or less often opens on what it said last, or says `not run yet` until its first turn: `r` on it runs it now.

### A developer's laptop

For the day's work, with rta started in the repository you work on. The repository, the notes and the machine are read from this disk every few seconds and cost next to nothing. The GitHub tile spends a few requests of your token's hourly budget every five minutes, and the docker one asks the daemon to add up its disk use every two. With GitLab, write `gitlab.overview` and `project: shop/storefront`.

```yaml
dashboard:
  views:
    laptop:
      width: 6
      tiles:
        - {id: git.overview}
        - {id: github.overview, with: {repo: shop/storefront}}
        - {id: note.list, height: 12}
        - {id: docker.overview}
        - {id: sys.overview}
        - {id: net.listen}          # what listens on this machine, and which program it is
```

### On call for a cluster

For the hours you carry the pager: what is down first, then why, then the room left. It costs the most of the screens here: each tile is one or more `kubectl` calls every thirty seconds, a minute for the overview and five for the volumes, and a cluster that audits its requests records every one. Draw it while you look at it, and go back to another screen after.

```yaml
dashboard:
  views:
    oncall:
      width: 6
      sections:
        room: {width: 4}
      tiles:
        - {id: kube.overview, profile: shop-prod, width: 12}
        - {id: kube.pod.list, profile: shop-prod, with: {namespace: [shop-web, shop-billing], unhealthy: true}, height: 14}
        - {id: kube.event.list, profile: shop-prod, with: {namespace: [shop-web, shop-billing]}, height: 14}
        - {id: cnpg.status, profile: shop-prod, section: databases}
        - {id: kube.metrics.node, profile: shop-prod, section: room}
        - {id: kube.pvc.usage, profile: shop-prod, section: room}    # needs the nodes/proxy permission
        - {id: kube.quota.list, profile: shop-prod, with: {namespace: [shop-web, shop-billing]}, section: room}
```

### What the agents do

For a second terminal while agents work: what waits on you, what was refused, what they may do and what they spent. All of it is read from files on this machine, every five seconds, and nothing leaves it. `agent.usage` adds up the CLIs' own histories, so it is given a slower pace.

```yaml
dashboard:
  views:
    agents:
      width: 6
      tiles:
        - {id: agent.overview, height: 12}
        - {id: grant.list, height: 12}
        - {id: agent.log, with: {refused: true, since: today}}      # the calls rta would not make
        - {id: agent.session.list, with: {since: 1d, limit: 10}}    # needs `rta hook install`
        - {id: agent.usage, width: 12, refresh: 5m}
```

### The public face of a domain

For the days around a release, or a change of DNS or of a certificate. Every run is a request to your own site or a lookup of its names, from where you sit: the two audits every hour, and the others at the ten minutes the screen states, since all but `cert.tls` would run every thirty seconds without it.

```yaml
dashboard:
  views:
    public-face:
      width: 6
      refresh: 10m
      tiles:
        - {id: audit.web, with: {host: shop.example.com}, height: 14}
        - {id: audit.mail, with: {domain: example.com}, height: 14}
        - {id: cert.tls, with: {target: shop.example.com}}
        - {id: http.head, with: {url: "https://shop.example.com/health"}}
        - {id: net.dns, with: {name: shop.example.com}}
        - {id: net.dns, with: {name: example.com, type: MX}}
```

### Dates that run out

For a look once a week, at what goes wrong because nobody did anything: certificates, domains, versions and backups. It is a cheap screen, since nothing on it moves fast and every tile runs once an hour, the versions every two and the domain every six.

```yaml
dashboard:
  views:
    dates:
      width: 6
      refresh: 1h
      tiles:
        - {id: cert.expiry, with: {targets: [example.com, shop.example.com, "mail.example.com:993"], warn-within: 45d}}
        - {id: kube.cert.list, profile: shop-prod, with: {namespace: [shop-web, shop-billing]}}
        - {id: net.domain, with: {name: example.com, warn-within: 60d}}
        - {id: eol.watch}                        # the products under `plugins: eol:`
        - {id: pkg.overview}                     # what is outdated on this machine
        - {id: s3.overview, profile: shop-prod, with: {bucket: [shop-backups], stale-after: 36h}}   # amber when nothing was written for 36 hours
        - {id: cnpg.backup.list, profile: shop-prod/web, with: {namespace: [shop-web], limit: 5}}
```

## Themes

A `theme:` block states the slots it changes and leaves the others built in. [Dashboard and theme](./25-dashboard-and-theme.md#colours) says what each one paints, and `t` in the TUI opens the same block as a form with a preview. A colour is quoted, since a `#` starts a comment. These go in the top-level `theme:` block; an environment's own takes `primary`, `accent`, `label`, `muted` and `faint` only.

**For a light terminal.** The built-in colours are made for a dark one and are pale on white. Every text colour here is dark enough to read on it, 4.5:1 or better, and `ink`, the text on the amber badge, turns white because that badge is dark now.

```yaml
theme:
  primary: "#583077"
  accent: "#1B5FB9"
  label: "#41707B"
  muted: "#585961"
  faint: "#9AA4AE"
  good: "#107736"
  warn: "#6E470C"
  bad: "#DA183B"
  ink: "#FFFFFF"
```

**Quiet.** For a screen that is open all day: nothing is green, a warning is amber, a failure is red, and the violet is a softer one.

```yaml
theme:
  primary: "#B990D4"
  status: alerts
```

**Blue.** The built-in palette with a sky blue for the keys and the selection, and the violet moved to the prompts and the matches of a filter.

```yaml
theme:
  primary: "#68CAFC"
  accent: "#C97BEB"
```

**Bright.** For a projector, a screen in the sun or tired eyes, on a dark terminal: every text colour is at 7:1 or better on a near-black background. `inverse`, the text on the red badge, turns dark because that badge is light now.

```yaml
theme:
  primary: "#F6B1F7"
  accent: "#78AEFE"
  label: "#75BBC1"
  muted: "#C7C7CA"
  faint: "#7A7A8C"
  good: "#66E49D"
  warn: "#ECC04B"
  bad: "#FA8278"
  inverse: "#1A1A22"
```

## Related

- [Config examples](./26-config-examples.md) — one need at a time, with more kinds of plugin
- [Dashboard and theme](./25-dashboard-and-theme.md) — every key of a tile, a section, a view and a palette
- [Your config file](./22-your-config-file.md) — where the file is, `rta config set`, and splitting it across files
- [Roles, consent and the guard](../30-boundary/35-roles-consent-and-the-guard.md) — what issuing a role does

## Next

[Seeing the shape of things](./30-trees.md) — mapping a directory, a bucket, a Vault mount or an etcd keyspace in one call.
