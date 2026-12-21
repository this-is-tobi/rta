# Writing an rta plugin

A plugin is a program that returns a declaration. rta launches it, asks what it can do, and renders that on three surfaces — CLI, TUI and [MCP](../95-reference/10-glossary.md#acronyms), with JSON, CSV and markdown as formats the CLI answers in — none of which your code mentions.

## Fifteen minutes, start to finish

```
rta plugin new weather        # a plugin that already builds and runs
cd rta-plugin-weather
rta plugin dev                # build it, and see what rta sees
rta plugin dev -- weather greet world
go test -v                    # the conformance suite, with the notes a plain run leaves out
go build -o ~/.local/bin/rta-plugin-weather .
rta plugin trust weather
rta weather greet world
```

That is the whole loop. `go test` passes from the start and prints only `ok`; the suite's advice that does not fail it, such as a verb rta spells another way, is printed under `-v`, which is why the loop reads it there. The mechanical part takes about two seconds; the rest is deciding what your capability should do. `rta plugin dev` builds into a temporary directory and removes it when it exits; `--keep` leaves the binary in place and prints where, for running it by hand or putting a debugger on it. The build line puts the binary in `~/.local/bin`, which has to be on your `$PATH` for the `trust` and the run after it to find the file: `rta plugin trust weather` says so when `rta-plugin-weather` is in `~/.local/bin` and the directory is not.

**The `trust` step is not paperwork.** rta loads a plugin by *running* it — that is how it learns what you declared — so a file called `rta-plugin-*` on `$PATH` would execute before anybody typed a command naming it, including the `rta __complete` a tab press runs. Being on `$PATH` is not consent, so an artifact runs once somebody has approved that exact digest. Rebuild and it needs approving again, which during development is a keystroke and in production is the event worth stopping for. `rta plugin trust` on its own lists what is waiting.

Your inner loop does not need it at all: `rta plugin dev` compiles from a directory you named in the command you just typed, which is a stronger act of approval than a digest in a file, so it is exempt.

That holds once the plugin is installed too. When the plugin you are running is also installed and trusted under the same name, `rta plugin dev` runs the directory in its place for that command and says which installed copy it did not use, on standard error — edit, run, edit, run, with or without the copy you built onto `$PATH`. Nothing that names the installed bytes comes along to the new build: the operator's `plugins:` section pinned to that digest, a profile's pin and a grant bound to it all name a build this is not, so a dev run reaches a service with what you pass it, and the notice on standard error says so whenever a `plugins:` section is dropped. A heading with no digest names no build, so a dev run reads none either, whether or not the plugin is installed, and a call that fails says so. The credentials in your environment for the installed copy go only with a call whose destination you typed on the command line: they were exported for the one the section named, and without it a call goes to your plugin's own default. A profile entry for the installed copy is refused in that run as a stale pin, and the refusal names the build the run uses as that and not as the installed one, and does not offer `rta profile repin`, which refuses to pin anything to a build made for one run. A name that belongs to a built-in is refused, since nothing takes a built-in's place.

**Your binary's name is your namespace, and the namespace is the unit of trust.** The first word of a capability ID decides which plugin owns the connection, the pinned digest a grant is bound to, the `plugins:` section and the profile entry that configure it, the `RTA_<NAME>_*` variables and the command it hangs under, so a plugin cannot declare an ID that starts with another namespace. That is why a plugin that grades the service it connects to is `keycloak.audit` and not `audit.keycloak`: `audit.` is rta's own toolbox for what needs no stored connection (a host, a domain, a directory, the kubeconfig `kubectl` already holds), and a role or grant written as `audit` or `audit.*` covers every ID under it, which would otherwise start to cover a plugin binary nobody reviewed, and replace the digest a grant is bound to with the built-in's. Name the grading capability `<plugin>.audit`, one capability with its groups as detail sections. `rta-plugin-weather` declares `Name: "weather"`, and rta refuses it otherwise — the name an operator gave the file by installing it wins over the name the file gives itself, because anything on `$PATH` can claim to be anything — the same reason the artifact needs trusting before it runs at all. `rta plugin trust` never runs the file, so it cannot check the namespace: a file that declares another is refused at load, with a notice that names both fixes on every `rta` command until the file or the declaration is renamed. `rta plugin new` gets this right for you, and refuses a name a plugin on this machine already answers to — a built-in's or an installed one's — since a namespace is one plugin's alone; `rta plugin dev` is exempt from trust and from the filename, so your inner loop does not care what the temporary binary is called.

> A scaffolded plugin requires the released rta module at the version of the rta that scaffolded it, so `go mod tidy` resolves `pkg/sdk` from the module proxy like any other dependency and the SDK it builds against is the one whose host will load it. Inside an rta checkout — or anywhere, with `--rta-source <path>` — `rta plugin new` points a `replace` at the tree instead, for building against unreleased changes. Its answer says which happened, on its `builds against` line — under `-o json` too, beside the directory it wrote and the files in it.

## What `plugin new` wrote

The Go module is named for the binary, `rta-plugin-weather`, which builds anywhere; `--module github.com/you/rta-plugin-weather` names it for the repository you will publish from, and `--dir` says where the files go. A plugin is an ordinary Go `main` package, and the whole of its contract with rta is the value it serves:

```go
func main() { sdk.Serve(Plugin()) }

func Plugin() plugin.Plugin {
	return plugin.Plugin{
		Name:         "weather",
		Summary:      "what the plugin is for, in one line",
		Version:      version,
		Capabilities: []plugin.Capability{ /* one per thing it can do */ },
	}
}
```

`sdk.Serve` is imported from `pkg/sdk`, the declaration types from `pkg/plugin`, and the answers from `pkg/view`. `Name` is the namespace and the first word of every capability ID (`weather.greet`), `Summary` is the line `rta plugin list` shows, and `Version` is what the build claims to be — shown by `rta plugin dev` and recorded by an index entry. Stamp it from your release, `go build -ldflags "-X main.version=$(git describe --tags)" .`, rather than editing a constant: an unstamped build says `dev` instead of a version nobody cut. `Needs` and `Renamed` are the two other `plugin.Plugin` fields: [If your plugin needs a credential location](./23-safety-and-credentials.md#if-your-plugin-needs-a-credential-location) says when to set the first, and [Declaring inputs](./21-declaring-inputs.md) the second, for a config key you renamed.

## The one thing to understand

You return **data**, not output.

```go
func greet(_ context.Context, req plugin.Request) (view.View, error) {
	return view.Text{Body: "Hello, " + req.String("name") + "!"}, nil
}
```

`view.Text`, `view.Table`, `view.KeyValue`, `view.Tree`, `view.Chart` and `view.Sections` are the whole union. A `view.Table` becomes a grid in a terminal, fitted to its width, a navigable list in the TUI, CSV under `-o csv`, a markdown table under `-o md`, and structured JSON to an AI agent. You write it once. A table whose rows are in time order says so with `Tail: true`: the newest row is last, the terminal ends on it, and the TUI opens on it — a log is read from where things are now, back. A listing with nothing in it is still its table, with no rows, and says so with `Empty`: the sentence a person reads in place of headings over nothing, like what would fill it. A terminal, `-o md` and the TUI draw it; `-o json`, csv, a pipe and an agent get the empty table, so a script never meets a sentence where it expects rows. `view.Text`, `view.Tree` and `view.Sections` carry the same field for an answer that is empty text, a tree with no roots or a page with no sections.

A table is the shape most listings take, and it is a value like any other:

```go
return view.Table{
	Columns: []view.Column{{Name: "Station"}, {Name: "Region"}},
	Rows:    [][]string{{"alpha", "north"}, {"beta", "south"}},
	Total:   2,
	Empty:   "no stations yet — " + req.Surface().CapabilityName("stations.add") + " adds one",
}, nil
```

Cells are strings and a column's `Kind` (`view.KindStatus`, `view.KindDuration`, …) is a hint the renderers style by, never styling itself. A column's `Priority` says how willingly a screen gives it up when the table does not fit: zero, the default, is never given up, and a higher number goes sooner, the meaning a Kubernetes table column's priority has. Give the columns that are nice to have a priority and leave the ones a row cannot be read without at zero, and a narrow terminal draws the grid without the first and says which it left out, where it would otherwise fall back to a block per row. The title column names the row and is never given up: the one you declare, else the first. A column's `Role` says what it is to its row, where `Kind` says what it holds: `view.RoleTitle` marks the column a person reads the row by (a note's text, a commit's subject, a process's name), which a narrow terminal keeps whatever the columns before it are, and which heads a row drawn as a block; `view.RoleID` marks what a program keys the row on (a number, a hash, a generated key), which is drawn muted, shortened in the middle where it has to be cut, and follows the title on a block's heading instead of heading it. Zero, the default, is no role, and the first column names the row as it always did, so declare one only where the first column is not the name, or is a key a person reads after the words; a table has at most one title, and an id with no `Priority` is still never given up. Both are hints for fitting a screen and never a filter: `-o json`, `yaml`, `csv`, `md`, a pipe and MCP carry every column, and none of them carries the priority or the role, which are no use to a reader with no width to fit; a host built before either field draws the table as it always did. `Total` is how many rows the answer holds when the page shows fewer. A cell is one line: a name a stranger chose — an object key, a file, a store entry — goes in as `view.Name(name)`, in a column whose kind is `view.KindName` ([conventions](./24-testing-and-publishing.md#conventions-worth-following)), because a newline inside a cell is drawn as a line of its own and reads as another row. Its text is what `plugin.ListedName` draws and its value is the name itself, which is what a row's action is handed: the drawing of a name that does not read as itself, `"a\nb"`, names another object or none. A status cell, and a line of an overview that leads with a word of the same kind, is graded by the word it begins with: `ok`, `ready`, `active` and `up` are green; `warn`, `pending`, `unknown`, `terminating`, `restarting`, `expiring` and `degraded` are amber; `fail`, `error`, `expired`, `down`, `denied`, `unhealthy`, `dead`, `NotReady`, `CrashLoopBackOff`, `ImagePullBackOff`, `OOMKilled` and `Evicted` are red. A word the host does not know is drawn plain, whatever it means, so a state you want read as trouble leads with one that it does — `fail — dead`, the way qdrant says it — and the same grade is what a tile's border and a folded section's header take from the answer. A line for a fact your page could not read, beside the ones it could, is `view.CouldNotRead(why)`: `could not be read — why`, which is amber, where another spelling of it is drawn plain.

A table that stops short hands back where it left off: `Page: &view.Cursor{Next: next, Input: "after"}`. `Next` is the value, and `Input` names the input of the same capability that takes it, so whoever reads the table is told what to pass instead of left to guess. It has to be one an agent can give: a declared `String` that is not `Local`, which `sdktest` checks; a cursor that names no input still works for whoever knows the plugin, and `sdktest` notes it. Any key can be a cursor: over MCP `Next` is the one string of an answer sent as it is rather than cleaned, each character a reader would not see written as its JSON escape, so an agent hands back the key the list stopped at ([what a result holds](../30-boundary/20-mcp.md)).

The other views are built the same way:

```go
view.Text{Body: "# Tides\n…", Markdown: true}
view.KeyValue{Pairs: []view.Pair{{Key: "host", Value: "tides.example"}, {Key: "token", Value: token}}, Redacted: []string{"token"}}
view.Tree{Roots: []view.Node{{Label: "north", Detail: "2 stations", Children: []view.Node{{Label: "alpha"}, {Label: "gamma"}}}}}
view.Chart{Kind: view.ChartBar, Series: []view.Series{{Name: "alpha", Points: []float64{3.2}}}, Unit: "m", Max: 5}
view.Sections{Items: []view.Section{{ID: "summary", Title: "At a glance", View: summary}}}
```

A `KeyValue` is one thing's facts, a `Tree` is labelled structure whose labels are names a person reads (paths, hosts, subjects), and a `Sections` page holds any of the others under titles. A `ChartBar` series is one labelled value, its first point, and a `ChartLine` series is a sequence of points with no position of their own, so a line chart has no axis along the bottom until it names them: `Labels: []string{"Dec 20", "Dec 21"}` names point 0 and point 1 of every series, and each name is drawn under the column its point is in, the first starting at the left edge of the plot and the last ending at its right edge, with as many between as fit, evenly spaced, and a name that does not fit left out whole. A chart too narrow for every name gives up the ones between first, then the first, and keeps the last, which is the most recent. Fewer labels than points leaves the rest unnamed, a label no point has is not drawn and a bar chart ignores them all (`sdktest` notes both), and `-o md` gives each series a `From` and a `To` with the names of its first and last point. The legend says each series' lowest, highest and last point; `Max` fixes the top of the scale (`100` for a percentage) so an idle series is not drawn at full height, and `Unit` annotates the values: a currency is written before each figure (`$7.20`), a symbol after it (`42%`), and a word (`ms`, `req/min`) once, over a line chart's legend. An error you built with `view.Errorf` has a `Retryable` field to set when the same call may succeed if it is repeated — a lost connection rather than a bad argument — and an agent reads it in the JSON.

**A page of facts can hand a program its numbers.** A pair's value is a sentence for a person, `16 keys, 11 folders, 2.8 KiB of values`, and a script reading `-o json` would have to take it apart; `view.KeyValue{Numbers: map[string]float64{"keys": 16, "folders": 11, "value_bytes": 2891}}` is what the sentence was made from, so `jq .numbers.keys` is the whole of the work, in `-o json`, in `-o yaml` and for an agent over MCP. Name a number in lower case with underscores and its unit when it has one (`value_bytes`): a lower-case letter, then lower-case letters, digits and underscores, at most 64 bytes. And say in the pairs what you say in the numbers: they are a second way to read the page and never a second page, and every other format leaves them out. A number whose key is in `Redacted` is dropped with the value, and the host drops a number that is not finite and one whose name is outside that grammar.

**A line can name the number it says.** `view.Pair{Key: "mem", Value: "79% of 16 GiB", Figure: "mem_percent"}` ties the line to `Numbers["mem_percent"]`. A dashboard tile keeps the figures of the answers it gets, in memory and for as long as it is on the screen, and draws the latest of them beside the line as a trend, `mem  79% of 16 GiB  ▃▄▄▅▆▆▇`; a program reading `-o json` finds the number for the line it is looking at. Name the figure that is worth watching, and the one the line prints: a share against its full end is named `*_percent` and drawn against 0–100, so two tiles of it compare (`load5_per_core_percent` beside `27%/core (5 min)`, rather than a raw load that only moves with the host's size); anything else is drawn from zero to its largest reading. A line that is masked takes the number its figure names with it, the host drops a figure outside the number grammar, and `sdktest` fails a figure that names no number of the page. `rta sys overview` names one on each line that moves.

**A table can hand a program its values.** A cell is written for a person, `926.4 GiB`, `76%`, `WARN soon · Oct 31`, and a column's kind says what it holds. Fill the table with `t.Add(cells ...view.Cell)` and the view package's cell helpers, and each cell carries its value beside its text, in `Table.Values`: `view.Bytes(n)` writes the size the way `format.Bytes` does and values it as the count, `view.Size(text, n)` keeps somebody else's spelling of one (docker's `1.6GB`) beside its count, `view.Count(n)` is a whole number, `view.Number(text, f)` a count, a percentage (in percent, `72.5` for 72.5%) or a usage, `view.Duration(text, d)` a length of time valued in seconds, `view.Time(text, t)` a moment valued as `2026-10-31T13:02:00Z`, in [UTC](../95-reference/10-glossary.md#acronyms), `view.Zoneless(text, t)` a time whose source gives no zone (a `DATETIME`, a `timestamp without time zone`) valued as the clock it reads with none, `2026-10-31T14:02:05` in [ISO](../95-reference/10-glossary.md#acronyms) 8601, `view.Date(text, t)` a calendar date valued as the day, `2026-10-31`, `view.Status(text, word)` a status valued as the word it grades by where its text does not lead with that word (`did not answer`), and `view.Name(name)` a name somebody else chose, drawn as `plugin.ListedName` draws it and valued as the name itself, which it is not when it is empty, is not UTF-8 or is longer than 4096 bytes; `view.Plain(text)` is a cell with no value of its own, and `view.PlainRow(texts...)` a row of them. A status, a count and a time written in full need no helper: a cell with no value in a `KindStatus` column is valued as the word its text leads with, in lower case (`warn` for `WARN soon · Oct 31`), one in a `KindNumber` column as its text when that is a number (`42`, and nothing for `1,024`), and one in a `KindTimestamp` column as its text when that is [RFC](../95-reference/10-glossary.md#acronyms) 3339 (`2026-10-31T14:02:00+01:00`, valued in UTC) or a time or a date with no zone, as a database prints one (`2026-10-31 14:02:05`, `2026-10-31`, valued with none), so a table filled through `Rows` alone carries those three. A status that leads with anything but a word, such as `n/a` or `1/1`, has no value. A name does need its helper: its text is a drawing, so a cell in a `KindName` column has the value `view.Name` gave it or none, which is right of a label in the same column, such as a row standing for the keys in no folder. `-o json` and `-o yaml` then carry `values` beside `rows`, a number as a number and `null` for a cell with none, and `-o csv` writes a value in place of its cell, except a status's and a name's, which it writes as drawn. An agent over MCP is sent the rows alone, since a model reads a cell's text as well as its value. The same two formats also carry `records`, each row as an object keyed by its column's name, which the host derives from the rows, the values and the columns' kinds, so an author does nothing for it but name each column once. Fill rows through `Add` and never `Rows` beside it: the values are row for row with the rows, and a table sorted or cut after it was filled has to be sorted or cut before. A masked column's values are dropped with its cells. The host keeps a row's values only when there is one for every cell and each is one `view.ValueOK` takes for its column's kind, and sdktest fails a value the host would drop, since the host drops it without a word.

**A secret in an answer is a field, and you name it.** A `view.KeyValue` lists the keys, and a `view.Table` the columns, whose values must not be shown in `Redacted` — `Redacted: []string{"token"}` — and the host masks them on every surface: the terminal, the TUI, every `-o` format and an agent's result alike, and still once the view is embedded in a page. Spell the name as the view has it: a name the view does not contain protects nothing, and `sdktest` fails it. `view.Text`, `view.Tree` and `view.Chart` cannot carry the declaration, so a secret never goes in one — it is a field of a `KeyValue` or a `Table`, or it is not returned. `sdktest` also asks, once, of a capability that takes a `Secret` or needs a grant and returns a `KeyValue` or `Table` with nothing marked, and the answer is one of three: mark the field, declare that this capability is the reveal (`Reveals: true`, below), or say it shows no secret with `sdktest.Skip(sdktest.RuleRedaction, "acme.thing.list", "names only")`.

**A mask points at where the value can be read.** A view that masks a value and says nowhere to read it is a dead end: nobody can tell whether the value is out of reach by design or only out of this page. Put a pair keyed `view.RevealKey` in the view, whose value is the call that returns the value, spelled for the reader with `req.Surface().Call("acme.thing.get", plugin.Arg{Name: "id", Value: id, Positional: true})`; a `Table` has no pair of its own, so it sits in a `Sections` page beside a `KeyValue` that holds it. `sdktest` fails a masked view with no such pair. A mask that is permanent by design — the credentials rta itself connects with, which the operator already holds — is waived with `sdktest.Skip(sdktest.RuleRedaction, "acme.config.get", "the credential acme connects with")`, and the reason is printed on every run.

The same applies to failure. Return a `view.Error` rather than a bare error where you can:

```go
return nil, view.Errorf("weather.nosuchcity", "no station for %q", city).
	WithHint(req.Surface().CapabilityName("weather.stations") + " lists the ones that exist").
	WithInput("city")
```

The code is stable enough for a script to branch on, the hint is what the person does next, and the input it names is the box a form opens again on and the argument an agent sends again. All three are lost by `fmt.Errorf`. An error with a hint and no code — `view.Errorf("", …)`, or a `view.Error` literal with only a message and a hint — keeps its hint and is answered as `weather.station.show.failed`, the one code every uncoded error of that capability shares, so a script cannot tell your cases apart: give each its own.

This is the shape of every answer a plugin gives. [Declaring inputs](./21-declaring-inputs.md) is what it takes, [Answers, errors and hints](./22-answers-errors-and-hints.md) is everything else an answer can carry, and [Safety, credentials and what rta does to your process](./23-safety-and-credentials.md) is the part that decides what an agent may do with it.

## Worked examples, in the order worth reading them

Nineteen first-party plugins live in [rta-plugins](https://github.com/this-is-tobi/rta-plugins), and they are not a showcase — they are the proof the contract works, written against the same public SDK you have, from the same released rta. Every one is a separate module that cannot reach into rta's internals, so anything they do, you can do.

Read them in this order and each one adds exactly one idea:

| Plugin | Read it for |
| --- | --- |
| [`examples/plugin-hello`](../../examples/plugin-hello/main.go) | The whole shape in one file — and the fixture rta's own host tests run against |
| [`builtin/eol`](../../builtin/eol/eol.go) | The smallest real one: a single capability over a public API, nothing to configure — built in, and the same declaration a plugin would make |
| [`kube`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/kube) | Shelling out to a tool the operator already has (`kubectl`) instead of linking its client library, and why |
| [`cnpg`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/cnpg) | The opposite choice from `kube`: one plain API read against a Custom Resource instead of a shell-out, and declaring a credential [`Need`](./23-safety-and-credentials.md#if-your-plugin-needs-a-credential-location) rather than assuming one. Also a single `Write` among reads, and what it costs to add one |
| [`mysql`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/mysql) | A connection: declared inputs, a `Secret` a profile fills, an endpoint role a tunnel can fill |
| [`mariadb`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/mariadb) | Two plugins over one service family without either becoming a fork of the other |
| [`pg`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/pg) | Safety classes doing real work — a schema read, a table's rows and a backup graded by what a grant can name, the backup and the restore refusing MCP outright |
| [`s3`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/s3) | `Live` completion from the service itself, and a download that refuses any object key landing outside the directory you named |
| [`vault`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/vault) | A plugin where almost everything is a secret, and what that does to every declaration |
| [`etcd`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/etcd) · [`qdrant`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/qdrant) | Tree views, and a plugin whose whole subject is a keyspace |
| [`docker`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/docker) | A local daemon socket rather than a network endpoint |
| [`redis`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/redis) | Speaking a wire protocol in-package when the client library would triple the binary |
| [`keycloak`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/keycloak) | A plugin whose whole reason to exist is an audit: `pkg/findings` from a plugin, a representation decoded into a shape that has no field for the secret it carries, and a credential exchanged for a five-minute token on every call |
| [`github`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/github) | A hosted API with an hourly budget: every capability kept off the automatic dashboard, a redirect followed only where the token already goes |
| [`gitlab`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/gitlab) | A self-managed instance as the default case: nested group paths as one encoded segment, and a redirect followed only where the token already goes |
| [`openstack`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/openstack) | A service catalog as the source of every address, and credentials taken as settings rather than read out of a file holding every cloud's |
| [`terraform`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/terraform) | A reveal built for piping: one output's raw value behind a grant naming it, and a plan gated for what it runs rather than what it changes |
| [`archive`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/archive) | A plugin that writes where an agent asks: paths rta judges against the MCP roots, a destination opened as an `os.Root`, and bounds only the operator can raise |
| [`convert`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/convert) | Shelling out to a tool that parses untrusted input: every argument the plugin's own, the document on standard input, an empty environment, and bounds the tool cannot outgrow |
| [`pdf`](https://github.com/this-is-tobi/rta-plugins/tree/main/plugins/pdf) | The other answer to the same risk: a native parser of untrusted input compiled to WebAssembly and run inside the plugin, with no file system, a memory cap, a stop that reaches inside the parser and an instance per call |

`rta plugin new <name>` scaffolds one that builds, passes its conformance suite and runs, so none of these is where you start — they are where you look when your plugin needs the thing they already do.

## Reference

- [`rta explain <capability>`](../20-using/10-cli.md#rta-explain) — the authoritative card for any capability, generated from the declaration itself. The fastest way to check what rta made of yours.
- [`pkg/plugin`](../../pkg/plugin/) and [`pkg/view`](../../pkg/view/) — the contract in code, with the reasoning in the doc comments.
- [`pkg/format`](../../pkg/format/) — byte counts, durations, plurals, and bytes that may not be text, said the way every other capability says them.
- [`pkg/findings`](../../pkg/findings/) — the graded-check report an audit returns, rendered the way `rta audit` renders its own.
- [`pkg/sdk/sdktest`](../../pkg/sdk/sdktest/) — the conformance suite your plugin should pass.
- [`pkg/sdk/spelling`](../../pkg/sdk/spelling/) — the speller the suite holds your declared text to, for any other text your tests read.

## Next

[Declaring inputs](./21-declaring-inputs.md) — what a capability takes, and how a connection is declared once for every capability of a plugin.
