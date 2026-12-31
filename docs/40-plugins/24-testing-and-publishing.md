# Testing, conventions and publishing

## Testing

`rta plugin new` ships a `main_test.go` wired to `pkg/sdk/sdktest`, so `go test` passes from the first minute, and prints only `ok` when it does. Run `go test -v` to read what the suite advises without failing — a verb rta spells another way, a search keyword that adds nothing, each rule you waived and why — because those notes are test log lines and a passing run does not show them:

```go
func TestPlugin(t *testing.T) {
	sdktest.Check(t, Plugin(), sdktest.WithInputs(conformanceInputs), sdktest.WithSource("."))
}
```

It runs the catalogue-wide invariants rta holds its own built-ins to — the shared verb vocabulary, every declared view rendering in every format it claims, dry-run honesty on anything that writes, declared text, and the hints your source words at run time, that spell no flag for an agent to look for ([Declared text is checked](./23-safety-and-credentials.md#declared-text-is-checked)). It found a built-in sending real bytes on `--dry-run` the first time it was pointed at rta's own catalogue.

What it runs is worth knowing before you point it at a connection. Each `Read` capability is run once, for real, with its declared defaults — whatever it reads, it reads — and one that is `Detailed` and declares keys on its rows is run once more for the detail page, the one the TUI opens it on. One that declares `NoPreview` it skips and says so. Skipped, it is held to none of the rules a run checks, and an overview page is where most of a run's sections, actions and warnings are, so a test that points its connection inputs at a fake server with `WithInputs` runs it with `sdktest.Preview("acme.overview", "its inputs point at a fake")`, and the reason is printed on every run. A `Preview` naming a capability the suite would run anyway, or none of yours, fails the test. A `Write` or `Destructive` capability is never run for real: it is run once with `DryRun` set, against a temporary `RTA_DATA_DIR`, and the suite fails if the directory changed. It watches one address too: `sdktest.Nowhere(dir)` is a listener it opens for the run, and a dry run that connects to it fails `RuleDryRunOffline`, so a connection input pointed there catches a dry run that sends its request. A dry run that reads the service to say what the call would reach — which container a stop finds, how many objects a download copies — or the read of a capability classified `Write` for what it discloses, waives that rule with `sdktest.Skip` and the reason, and the directory is still checked. What leaves the machine for anywhere else is still yours to get right. The test sets `RTA_DATA_DIR` for its duration, so it must not be parallel.

`sdktest.Skip(rule, capabilityID, why)` opts one capability out of one rule, and the reason is printed on every run so a rule never quietly stops applying: `sdktest.RuleDryRun` (the dry run leaves the data directory as it was), `RuleDryRunOffline` (the dry run opens no connection to `sdktest.Nowhere(dir)`), `RuleViews` (every view survives the JSON encoding), `RuleVerbs` (the last ID segment is a verb the catalogue uses, a warning only), `RuleGrades` (a status an answer holds has a [grade](./20-writing-a-plugin.md#how-something-stands), declared or in a word rta knows), `RuleRedaction` (a secret in an answer is marked), `RuleActions` (what the TUI may do with a result holds against the result), `RuleSpelling` (the declared text spells nothing only a terminal can act on, by capability ID, or by the plugin's name for its own summary), `RuleWording` (what an agent is shown stays in budget and speaks to an agent, and a time says its unit), and `RuleService` (a connection comes from a `plugin.Service`, by capability ID, or by the plugin's name for every capability it has). The declaration check, the one registration makes, has no waiver, and neither has the source check `WithSource` adds. That check also notes, under `RuleCodes`, a code the source spells ending `.forbidden`, `.unauthorized` or `.unauthenticated` and the ending to use instead, because the host reads a refused credential from `.auth.failed` or `.denied` alone ([A credential the service refused](./22-answers-errors-and-hints.md#a-credential-the-service-refused)); it is a note a `go test -v` run shows, never a failure. A `Skip` that waives nothing fails, as a `WithInputs` key that reaches nothing does: one naming an ID under your plugin's name that none of its capabilities has, which a rename leaves behind, or a rule no `Skip` waives, `RuleCodes` among them. So does a `Skip` that gives no reason, and a `Preview` that gives none.

### A connection comes from a Service

A capability that declares a connection takes it from a [`plugin.Service`](./21-declaring-inputs.md#a-connection-declared-once), and one that does not fails `RuleService`. The rule reads the endpoint role of each input, `Endpoint: plugin.EndpointURL` and the others, whatever you call the input: every one has to come out of the `Fields()` of a `Service`. A connection written by hand works against the server you tried it on, and says less than a `Service` does on the day an operator's fails: a route that is down reads as a port nobody listens on, and a proxy's certificate as the server's. What `rta plugin new --reaches` writes passes the rule as it stands.

Do what you like with the inputs `Fields()` returns, in any order and beside any others, and reword their `Help`. Only `Name`, `Type`, `Config`, `Local` and `Endpoint` have to stay: the `Service` reads its settings by them, and one you rename is a setting nothing reads. A copy of the declaration does not pass, however exact, since the methods that go with it are what the rule is about.

An input with no endpoint role is not asked, because no `Service` could declare it and no forward can fill it: the socket of a daemon, the context of a cluster, an address that is the caller's to give. When a `Service` cannot say your connection, a driver that takes no `*tls.Config` for one, say so once for the plugin, by its name, since its capabilities share the connection:

```go
sdktest.Skip(sdktest.RuleService, "acme", "its driver takes a connection string and no tls.Config")
```

A capability's ID in place of the name exempts that one alone. An exemption that exempts nothing fails, so the line goes when the connection it was written for does.

### What an agent is offered

Two declarations are valid and leave the agent surface poor, so the suite notes each under its rule and the report of `rta plugin dev` warns of each, without failing either. A `Secret` input that is not `Local` asks the model to carry the credential in its tool call and to hold it in its context, so declare it `Local: true, EnvFallback: true` unless the agent is the one that has the value, as for a value to store (`RuleDeclaration`). An input an agent is offered with an empty `Help` has an empty description in the tool's schema, which is the one sentence the agent reads about it (`RuleWording`).

A `go test -v` run also notes, under `RuleDeclaration`, a tile that would be headed by less than it could be: an `overview` with no `Title`, and a `Title` that is only the ID or the namespace again ([what a title is for](./20-writing-a-plugin.md#the-one-thing-to-understand)). Neither fails.

### Give the suite values to run with

**Fill in `conformanceInputs` as you add capabilities.** The suite cannot invent a bucket name or a record id, so a capability with a required input and no value here is one it cannot drive — and almost every capability that *changes* something has one. A `Write` or `Destructive` capability the suite could not drive is a failure, not a skip, and the message names both ways out: supply a value, or state why not with `sdktest.Skip`. This is not defensiveness. rta's own external plugins each called `Check`, each went green, and behind that six handlers wrote to real systems under `--dry-run` because not one of them was ever run.

Two rules make the difference between a real check and a green nothing:

```go
func conformanceInputs(dir string) map[string]map[string]any {
	return map[string]map[string]any{
		// Point anything that connects at the address the suite watches: a
		// dry run that connects to it fails the suite. Aimed at a port where
		// nothing listens, it failed with a refused connection, an error the
		// suite took for the dry run's answer.
		"acme.thing.set": {"address": sdktest.Nowhere(dir), "name": "conformance"},
		// Point every path inside dir, which is the directory the suite
		// watches — a write that should not have happened is then a test
		// failure rather than a file in a temp directory nobody looks at.
		"acme.thing.get": {"address": sdktest.Nowhere(dir), "out": filepath.Join(dir, "got")},
	}
}
```

Reads that cannot be driven stay a log line: that is missing coverage, not a broken promise, and demanding a live target for every diagnostic is exactly what rta's own fixture deliberately refuses to do.

The values you supply go through the same input check the host puts in front of your handler, so one outside a field's `Options` or its `Min` and `Max` is not run: the host would refuse it before your handler saw it, and a result for a call that cannot happen checks nothing. The suite says so, and for a `Write` or `Destructive` capability that is a failure, like a missing value. So is a key that names nothing: an ID under your plugin's name that none of your capabilities has, the scaffold's `greet` after you renamed it, or an input its capability does not declare, whose value would reach no handler while the suite went green over the capability it was meant for. A key under another plugin's name is left to that plugin's check, so one map can supply several. `detail` is the one name you may give that no capability declares, on one that sets `Detailed`.

**To test one handler, call it as rta does.** `sdktest.Run(ctx, Plugin(), id, values, dryRun)` hands that capability's handler the values with the declared defaults laid under them, the CLI as the surface, refuses what rta refuses before any handler runs, a required input left out or a value outside what its field declares, and returns what the handler answered as the host reads it. `plugin.NewRequest(values, …)` alone gives the handler the zero value of every input you declared a default for, a call no surface makes:

```go
func TestThingGetReadsTheDefaultPort(t *testing.T) {
	v, err := sdktest.Run(context.Background(), Plugin(), "acme.thing.get", map[string]any{"name": "a"}, false)
	if err != nil {
		t.Fatal(err)
	}
	// …assert on v
}
```

## Conventions worth following

Use the shared verb vocabulary. `sdktest` warns on a novel verb, and when your word has a standard spelling it names it — it will tell you rta writes `remove` as `rm`, in four places already. A word that names a different act in your domain is not rewritten for you: `delete` stays where an HTTP method or a store's own verb means it, and `dump`, `query` and `destroy` are not taken for `show`, `search` and `rm`. The whole list:

```
add  done  edit  get  init  inspect  list  overview
reopen  rm  search  set  show  status  tags  toggle
```

`sdktest.Vocabulary()` returns the same list at runtime, so you never have to trust this page over the tool. The point is that learning one plugin teaches you all of them.

One of those words carries extra weight. **`<your-plugin>.overview` becomes your dashboard tile** — the panel the TUI draws for your plugin on its landing screen. Without one, the tile is whichever of your capabilities happens to come first and can run unattended, which means your declaration order picks it by accident. Declaring an overview is how you pick it on purpose, and the `dashboard tile` line of `rta plugin dev` says which one the dashboard took and whether it was your choice.

A tile runs on load and then at its pace with nobody watching — every thirty seconds when it reaches a configured connection, every five when it reads the machine, or the `Refresh` it declares — so it has to be `Read`, answerable from its defaults alone, and cheap enough to repeat. If your overview is none of those, set `NoPreview: true` on it — rta will tile something else rather than put it on a timer, and `overview` still means to a reader what it means everywhere else.

A capability that is worth a tile but not at that pace — an answer that moves by the day and costs a network round trip to compute — declares `Refresh: 2 * time.Hour` and the dashboard waits that long between runs. It is how a person who adds your `NoPreview` capability to their dashboard (`rta dashboard add`) gets it at a pace you chose rather than one the host guessed; the automatic dashboard still leaves it out. With a pace of an hour or more the tile is not run each time the TUI opens, and says `not run yet` instead. `Keep: true` beside it lets rta keep the last answer on the machine's disk, sealed and readable by its owner only, so the tile opens on it. Declare it for an answer about what the inputs and the configuration name and nothing else — not the current folder, nor kubectl's current context, which another start may not share — and that holds nothing you would not write to a file. Registration refuses it on a capability that is not `Read`, with a shorter pace, and beside an input the checkout fills (`Checkout`). An answer of another build of the plugin is not shown.

A tile is small, and the same capability can have a bigger page: declare `Detailed: true` and the host sets the boolean `detail` input when it has the whole screen — a tile opened, a selection in browse — and leaves it false for the compact view, which is what the dashboard draws. At a terminal it is `--detail`. A tile is about thirty-five cells wide and draws each value of a key/value answer on one line, cut with an ellipsis where it does not fit, so the built-in overviews say each row in a few words when the compact view is asked for on the TUI (`req.Surface() == plugin.SurfaceTUI` and no `detail`) and keep the sentence for the terminal and the page: `ok — 42% of 926.4 GiB` on the tile, `ok — 42% of / (388.9 of 926.4 GiB)` at a terminal. Open the page with what the compact view leads with, as a `status` row in a first `summary` section, and a terminal's `--detail` says it too; the TUI pins the compact view above a detailed page whose first line is not a verdict, for a capability the dashboard can run on its own, so a page that opens on something else still answers what its tile said. The tile itself leaves the `status` row out where it says only `ok` or where another row has its grade, because the head of the tile says it: lead the row that is the cause with a word of the same grade. `detail` is the host's own name, so you never declare an input for it; your handler branches on `req.Bool("detail")`. A detail page is assembled from views your plugin already returns, with `plugin.NewPage(ctx, req)`: `Add`/`AddAs` run a sibling handler and append its view as a section, `Put`/`PutAs` append a view you hold, `Run` runs one without appending so a failure is yours to decide, and `p.View()` is what you return. Every section runs with the page's own inputs, so one that connects reaches what the caller reached, and a section that fails is dropped and recorded as a warning rather than costing the reader the rest — say so with `Put` and an explanation when the absence is itself the finding. Only a `Read` capability can be embedded, and the call names it — `p.AddAs("stations", "nearby stations", Plugin().Capability("weather.stations"), nil)`, the last argument being values that overlay the page's inputs — because a page composes calls directly and nothing in it could gate a `Write`: any other class panics the first time the page is built, so a test that runs the capability finds it. A tile that needs more than a few columns to stay readable — a long key, an identifier that must not be cut — declares `MinWidth` in terminal cells, so the dashboard gives it that much and no more.

**Say what the TUI may do with a result.** A list is more than a table when its rows answer keys, and those keys are yours to declare — the same way rta's own `note.list` does, with no table inside the TUI to get into:

```go
{
	ID: "acme.station.list", Summary: "List stations", Safety: plugin.Read,
	Inputs: []plugin.Field{{Name: "all", Type: plugin.Bool, Help: "closed stations too"}},
	Actions: []plugin.Action{
		{Key: "enter", Label: "show", Target: "acme.station.show", Source: plugin.ActionRow},
		{Key: "a", Label: "add", Target: "acme.station.add"},
		{Key: "x", Label: "close", Target: "acme.station.close", Source: plugin.ActionRow},
	},
	Toggles: []plugin.Toggle{{Key: "A", Label: "show closed", Input: "all"}},
	Live:    true,
	Run:     listStations,
}
```

An `Action` opens a sibling capability with the row (or, on a record's own page, the page's pairs, as the page wrote them) read into its inputs by name — `Seed` maps an input to a differently named column — and the form opens for whatever is still unfilled. A column of names is read by its value, the name itself: a row whose name is drawn quoted and has no value seeds nothing from it, nor does a line of a page drawn that way, so its form opens with that box empty, and an action that would run at once is refused with the reason. A column or a line of the page your view marks `Redacted` is never read into an input: its box is left to the person, and a key that needs it to say which record it acts on is refused, saying so. `Bare` skips that form for a target that needs nothing more; it never skips a destructive target's confirmation, which it opens at once. A required flag counts as given when `Seed` names the column (or the page's line) it is read from and it is a `String` or an `Int` that is not `Local`: a collection lives on one cluster, so a row of collections can open the one it shows, with its cluster, in one key. That flag is then part of what the row names, so a row without the column, or with it empty, refuses the key and says which cell it lacks. So is an optional one, where the target requires nothing and takes nothing else off the row by its place: `enter` on a branch opens `git log` with `range` read from `Name`, and `path`, the place, from the page. A `Seed` entry reads only the column it names, never one of the input's own name. The input your target takes by its place is filled from the row's first column where nothing is said of it, so where the row does not hold it at all say `plugin.NoColumn`: `enter` on a commit opens `git diff` with `commit` read from `Hash` and `file`, the place, left empty. Say it as well of an input your list and your target both take where only the list is about it, since what a page was read with goes along with its keys: `git log` of a branch leaves `range` behind when it opens a commit. A `Toggle` flips one of your own `Bool` inputs and runs the view again. The TUI's `?` lists an `Action` under Act and a `Toggle` under Arrange, so neither declares a group. Declare first what a person comes to the view to do: the first two actions, `enter` aside, lead the footer of its page and the first leads its tile's, the actions on the list the cursor is in coming before the page's own whatever the order, and the others are in the list `ctrl+k` opens and in `?`. `Copy` names the column or key that `c` copies — a generated password, a token. `Primary` names the column or key that is the whole answer when the answer is one value — the password a generator made, a response body — and is its own declaration because a list can copy a column and still be a list to show whole. `Live` re-runs a `Read` view on the dashboard's interval while it is on screen. A row needs no action to be read: `space` shows every field the list returned for it, whole, on any list, and `enter` does too where no action has it. So declare `enter` when a row has a page of its own, one that holds more than its list does, and give a column a list seldom has room for a `Priority`, by which a narrow screen leaves it off first, rather than a page that repeats the row to show it. `Flash` marks a mutation whose result is a confirmation sentence, so a view that launched it shows the sentence on its footer and reloads instead of opening a page, and a receipt of several pairs is said by its first one, `restarted web-1`, so open it with what was done and to what; a result that carries a warning opens as a page all the same, since the footer has room for the sentence alone.

**A key that changes something can ask in one line.** `Confirm: true` puts what the key is about to do in the footer, and `enter` does it: `restart web-1 on staging (namespace shop)`, the label you declared, the record, the environment and every other input the call goes out with. It suits what a slipped finger ought not start and nobody loses anything by: restart, stop, retry, cancel. `Bare` runs such a target on the one press, and a form whose boxes have nothing to do with the row is walked through unread. It asks no more of the target than `Bare` does, `e` opens the form for the optional inputs, and a call with something in it that only a form may show, a `Local` input or another server than the one configured, opens that form instead of the line. Declare one or the other: `Bare` for a target that reads, `Confirm` for most that write, and `Bare` again for a destructive one, which has a page for the question: the key opens it at once and runs nothing, `enter` there does it, and `e` opens the form with every box, so leave none whose default is not the safe answer. The form still comes first where that page would not be enough to say yes to: for a secret nothing supplies, what signs a call to another machine among them, for a `Local` input the page was given that is no part of the connection, and, on one of rta's own capabilities, whose page is its dry run, for anything the call takes along beside the record. The page of a plugin's own lists every input. An rta built before this refuses a plugin that declares it. `Confirm` is refused on `enter`, which is the yes to the line: a press that slips into two would ask and run. An rta built before `Confirm` leaves the key out, since it would read the rest of the declaration as a key that runs at once.

**A key onto another plugin's capability never runs on the press**, so it is declared with neither. It opens that capability's form, or its confirmation where it is destructive, and where the row answered every input there is it asks in the same one line, answered with `y` where your key is `enter`, which then names the capability, `cert.forget vault.internal:8200 (plugin vault)`, and not your label, as the title of its form does. That is so for a read as well: whoever presses the key sees what runs in the words of the plugin that declared it.

**A row can name half of its record, and the page the other half.** What `archive list` shows is entries of the one file it was asked for, and `enter` on an entry needs both. `Seed` with `plugin.FromPage` says which input the page gives: it is handed on with the value the answer on screen was read with, whoever said it, and what the row or the node is called goes to the next input the target takes by its place.

```go
{Key: "enter", Label: "show", Target: "acme.box.show", Source: plugin.ActionRow, Bare: true,
	Seed: map[string]string{"box": plugin.FromPage, "entry": "Name"}},
```

So a list needs no column that repeats what it was asked for. Both capabilities are your own and declare the input under one name and one type, a `String`, an `Int` or a `Path`, neither secret nor `Local`, and the list has it required or with a default. A form says it in its title and a key that asks says it in its line. An rta built before `FromPage` leaves the key out.

**What the page was read with goes along with the key.** A key that opens a form shows there every input the page and the target share. One that runs at once, or on the yes to its line, also hands its target each input somebody gave the page that the target declares under the same name and type, unless the row has a column for that input. So a list read with `--namespace prod` opens its rows in `prod`: name an input alike on a list and on what its rows open, and give the row a column for it where one page holds several. What does not go along is a secret, an input that says which part of a list the page shows (`limit`, `count`, `lines`, `depth`, `page`, `offset`, `cursor`, `after`, `before`, `since`, `until`, `all`, and the one your table's `Page.Input` names), a switch where the target changes something, and a switch that `Widens` another input. Nor does what the configuration, a profile or a default gave the page, which the target reads for itself. Nor, for an action with no `Source`, what is given by its place: that is the record the page is about, and the key for it is `Source: plugin.ActionSelf`. A `Local` input is a person's to give: one that is part of the connection follows the row to its server, and any other opens the target's form with the value in its box, `Bare` or not.

A page of several lists — what waits on your review, the runs that went red, the open incidents — answers keys on the rows of each list its actions name: `Section` is the `ID` of the page section whose table a row action reads, so `enter` opens a pull request from one list and a run from the next, each key bound at most once on each section. Set the IDs on a page whose rows are acted on, since a title is wording that is free to change and an action never names one. Without `Section`, a row action reads the table that is the whole result, or a page's only table, and answers on none of a page of several lists, where which one it reads would be a guess: the columns do not say, since a page of findings has the same ones under each of its headings. `sdktest` fails such a key and names the lists. A key may be bound both ways, plain and on a section, because a list is often shown twice: bare, as a tile refreshes it and a script reads it, and inside a detailed page beside other lists. The section's binding answers that section's rows; the plain one answers the table that is the whole result, or a page's only table unless that table sits in a section binding the same key, where the section's answers instead. The most specific binding answers, so no row answers one key twice. A key bound on a section cannot also be bound plain to the whole view, by an action that reads no row or by a toggle, since that answers on the section's rows too. A tile has no row, so a row's key opens the page that has one there: the page of the tile's own shape where the tile is a list or drew one of the lists the key is bound on, and the `detail` page where it drew none, as an overview's facts do. The TUI walks every table a result holds at its top level, whatever its actions name, since a cursor is how a person reaches a row as well as how they act on one; only the keys an action declares on a list act there.

**A tree is walked as a list is, and `Source: plugin.ActionNode` is a key on its nodes.** It hands the target's first positional input the node's `Ref` ([views](20-writing-a-plugin.md)) and nothing else, since a node has a name and no columns, so the target needs a positional input to hold it and a `Seed` from anything but `plugin.FromPage` is refused. A node with no `Ref` does not offer the key. Everything else is as on a row: `enter` opens the node's own page, `Bare` skips the optional boxes, and `Section` names the section holding the tree on a page that has more than one.

```go
{
	ID: "acme.file.tree", Summary: "Files under a folder", Safety: plugin.Read,
	Inputs: []plugin.Field{{Name: "path", Type: plugin.Path, Positional: true, Default: ".", Help: "the folder"}},
	Actions: []plugin.Action{
		{Key: "enter", Label: "open", Target: "acme.file.show", Source: plugin.ActionNode, Under: "path"},
	},
	Run: fileTree,
}
```

`Under` says what the value a key takes is beneath. A listing of `~/src` draws `docs`, and the key on it has to open `~/src/docs`, not the `docs` of the folder rta runs in: `Under: "path"` joins the value to what the call on screen was given for its `path`, or to the default when it was given none. It works on a row and on a node. The input it names is a `Path` of the capability that declares the action, required or with a default so that every call has one, and the target's first positional input is a `Path` too, on a capability of your own plugin. A value that climbs out of the folder, `../other`, opens nothing and the key says so. An absolute value is another place, which a listing may well name: it is left as it is, and the target opens on its form with the path in its box, `Bare` or not, so nobody is sent somewhere a listing chose without reading where. Nothing else is read into it, so a `~` at its start is an entry of that name: name an entry by its path beneath the folder, or by its absolute one. It is a convenience and no fence: what the target may read is the target's own to check.

A capability that edits a record can declare `Prefill func(ctx, req) (map[string]any, error)`: given the record's identity — the required positional inputs — it returns the current values of the other inputs by name, and the TUI opens the edit form with them filled in, the way `note.edit` opens on today's title and body. It runs on the TUI alone, within five seconds, so it reads and never writes; the CLI and an agent pass every value explicitly and never reach it. The form is then two pages, the identity first and the rest second, and the second names the record it edits in its head.

Validate admits all of it at registration: the keys every screen owns (`q`, `r`, `e`, `y`, `hjkl`, `b`, `/`, `?`, `S`, `C`, `W`, `M`, `+`, `[`, `]`, `<`, `>`, `{`, `}`, `z`, `Z`, `|`, `tab`, `space`, `esc`) are refused, where `c`, `n` and `N` are yours to bind and are then no longer the copy of a field or the steps of a search on that page, a target in your own namespace has to exist, `Bare` and `Confirm` are refused onto a target with a required input nothing seeds, and side by side, and `Confirm` onto a target that only reads or a destructive one, a target in another plugin is allowed but with neither (its key always asks), a key on a node is refused with a `Seed` from a column or onto a target with no positional input, a key on a row is refused onto a target of yours that takes nothing a row can fill (a positional input, or one `Seed` names a column for), an `Under` is refused where either side is not a `Path` or a call may leave the folder out, and a `Section` is refused on anything but a row action or a node action or when it is not a section ID, as is a key bound on a section and to the whole view, by an action off any row or by a toggle. `rta explain <capability>` prints what you declared, and `sdktest` checks that `Copy` and `Primary` name a column or key the view really has, that `Primary` is not one the view masks, and that a section an action names, where the page has it, is one list, held once, a table with every column the action seeds from or, for a key on a node, a tree, and that a key on a row or a node that names no section is not on a page of several lists.

Name a capability for the **question it answers**, not the mechanism. `audit mail` is DNS lookups underneath, but nobody reaches for `net dns` while hardening a domain.

Give a detail page's sections an id. `view.Section` carries both an `ID` and a `Title` because they are different jobs: the title is what a person reads and should improve over time, while the id is what a script pulling one section out of your page — or an agent citing where a fact came from — addresses it by. `plugin.Page` spells them `PutAs` and `AddAs`:

```go
p.PutAs("summary", "at a glance", summary)
p.AddAs("stations", "nearby stations", Plugin().Capability("weather.stations"), nil)
```

`AddAs` and `Run` take the sibling's declaration, not its handler: a section runs directly, with none of the checks a call by name meets, so a page embeds only a capability any of its callers could call with nobody's leave — a read that needs no grant, reveals nothing and is not `HumanOnly` — and panics on anything else, or on an ID your plugin does not declare.

It is optional — `Put` and `Add` work, and `Key()` falls back to the title — but then rewording a heading silently renames the handle. `sdktest` says so.

**Say sizes, ages and counts the way every capability does, with `pkg/format`** rather than a copy of it, so your column reads like the one beside it: `format.Bytes(n)` for a size (`1.5 MiB`), `format.Duration(d)` for a length of time somebody chose (`1h30m`, never `1h30m0s`), `format.Left(d)` for what is left of one (`6d4h`, `1h54m`, `45s`), `format.Ago(t)` for how long ago a record's own time was (`6m ago`, and `never` when it is the zero time) and `format.Relative(t)` for an instant that is a value in its own right, either side of now (`6m ago`, `in 1h30m`), `format.When(t)` for both in one line of a detail (`2026-10-31 14:02 (6m ago)`), `format.Clock(t)` for the moment in a sentence that says "until" (`15:40` today, `Fri 09:00` this week, else the date with it), `format.Uptime(d)` for how long something has been up (`14d 2h`, `5h 12m`, `12m`, `45s`; a plugin can call it once its `go.mod` pins the rta release that carries it), and `format.CountOf(n, "entry")` for `1 entry` and `2 entries`, with `format.Count(n, "child", "children")` for a noun that does not take the rule. Zero is plural, `0 stations`, in all of them. A column of times is filled with `view.Ago(t)`, which [keeps the moment](./20-writing-a-plugin.md#the-one-thing-to-understand) beside the words. `format.Clip(s, n)` cuts a one-line label to `n` characters, the last of them an ellipsis, without splitting one, and `format.ParseQuantity(s)` reads a Kubernetes quantity (`8Gi`, `10G`, `500m`) as the number it is, so two spellings of one size compare as one.

If your plugin **returns bytes somebody else wrote** — an object's content, a response body, a value from a store — check them with `format.PlainText` before handing them back as `view.Text`, and show the ones that are not text with `format.Dump`. Every renderer strips control characters on the way to a terminal, which is what keeps an escape sequence in the data from acting there, and also why a binary value printed as it came shows up as a blank line or a few stray letters. `format.Dump` lays the bytes out the way `hexdump -C` does, bounded to a limit you pick, and `format.Head` cuts long text without splitting a character and says how many bytes it left out. Say that count in a field of its own, beside the text, rather than appending it to the text: an unterminated escape sequence in the data swallows whatever follows it on the way to a terminal, your note included. `format.Truncate` appends the note for you and is fine for text you wrote yourself. [`pkg/format`](../../pkg/format/) is also where byte counts, durations and plurals come from, so every plugin says them the same way. A name a stranger chooses — an object key, a file, a store entry — goes in a table as `view.Name`, in a `view.KindName` column, and in a tree label or a sentence through `plugin.ListedName`: shown as it is when it reads as itself, and in double quotes with each character a reader would not see written out when it does not, since a renderer that stripped the escape character from `\x1b[31mred` would show another, ordinary name. In a table the cell carries the name itself beside its drawing, and that is what a row's action is handed and a program reads: read back off the drawing, the key named another object or none, and anyone who can write a name can spell one like another's. A quoted drawing is the name as a JSON string, which is how an agent, sent a table's rows and never its values, passes the name back; one that copies the cell as it reads instead names something you do not hold, and `plugin.ReadListedName` reads the drawing back so your not-found answer can hand over the call on the name it meant (`Surface.Call`).

If your plugin **grades** something — a realm's authentication settings, a repository's release hygiene — build the result with [`pkg/findings`](../../pkg/findings/) rather than a table of your own, and name the capability `<plugin>.audit` ([why it is not `audit.<plugin>`](./20-writing-a-plugin.md#fifteen-minutes-start-to-finish)). A `findings.Report` collects one finding per check, each carrying a status, a group and the control it cites (an [OWASP](../95-reference/10-glossary.md#acronyms) Top 10:2025 category with its [CWE](../95-reference/10-glossary.md#acronyms), or a named framework and control with a link to where it is read), and renders the same two ways `rta audit` does: `Table(true)` for the compact view and the tile, one row a finding, `Page` for the sectioned detail page with the references at the end, opened by a `view.KeyValue` of the grade (`r.Grade()` behind whatever the page is about: the realm, the cluster) — never the findings table, which the group sections below it already hold. Write a detail in full and put what matters first: rta cuts it to the line it has room for on a screen, and `-o json`, `--no-trunc` and an agent get all of it. A text somebody else chose, such as a record or an error message, goes through `findings.Clip`, since nothing after your check bounds it. A finding about a file says which with `r.InFile(path)` after it is added, the path written from the root of the repository: the report then has a `File` column, the first to go on a narrow screen. One about something that is in several places, the workloads that run an image or the nodes at a version, says where with `r.FoundIn(places)` and not at the end of its detail, which is the part a list cuts: the report then has a `Where` column beside the detail, and gives up the link before it. `-o sarif` is [written from the report](../20-using/10-cli.md#sarif-for-code-scanning) with nothing for you to add; name a check for what it checks and not for what it found, since the name is the rule a host keeps an alert by. A reader who has run one audit can read yours, and the citation discipline comes with the type: verify every reference against its primary source before shipping it, because a wrong control reads as authoritative. A check left out — by what the audit was asked, or because the subject does not say — goes in with `AddUnchecked` rather than as a plain `Info` row: it grades nothing about the subject, and the overall then says how many checks did not run instead of "no issues found". One that was tried and could not be made, a lookup that timed out or a file that could not be read, goes in with `AddFailed`, and the handler returns through `Answer`, which hands back the whole report beside a failure with a code of yours: the report is printed and the command exits `1`, so a pipeline can tell an audit that found nothing from one that could not look. When many things could not be graded for a reason of their own — fifty-seven images, say — one row stands for them all: `AddUncheckedN` counts it that many times in the overall line, and `Page` takes extra sections after the groups, so the list of what and why can be a table with a row per thing and not a joined cell the compact view clips.

## Publishing it

An **index** is a git repository holding one `index/<name>.yaml` manifest per plugin. That is the entire format. rta clones it with your own `git`, so your remotes, proxies and credentials keep working — over `https`, `ssh`, or a path on this machine; a `<transport>::<argument>` remote helper and cleartext `http://`/`git://` are refused — and it answers `rta plugin search` from the manifests alone without fetching or running anything.

```
my-index/
└── index/
    ├── mytool.yaml
    └── othertool.yaml
```

**Do not write the manifest by hand.** Every claim in one is already in your declaration: the name, the version, the summary, each capability's ID, [safety class](../95-reference/10-glossary.md#terms) and grant flag, and each credential location the plugin asks for. `rta plugin install` derives all of it again from the bytes it downloads and refuses the install when the two disagree — so a transcription slip does not surface for you, it surfaces on somebody else's machine as a message about an index they cannot fix.

Generate it instead:

```bash
rta plugin manifest bin/rta-plugin-mytool \
  --version v1.2.0 \
  --homepage https://github.com/you/rta-plugin-mytool \
  --checksums dist/checksums.txt \
  --platform linux/amd64=https://github.com/you/rta-plugin-mytool/releases/download/v1.2.0/mytool_linux_amd64.tar.gz \
  --platform darwin/arm64=https://github.com/you/rta-plugin-mytool/releases/download/v1.2.0/mytool_darwin_arm64.tar.gz \
  --index ../my-index
```

rta runs your binary the way a load does — sandboxed — and writes down what it declares. The file states no `apiVersion` and no `annotations`: [what a manifest may say](./12-indexes-and-upgrades.md#what-a-manifest-may-say) explains both, and a key rta does not read, added by hand, goes under `annotations:` because anywhere else it refuses the manifest. Regenerating writes the file whole, so an annotation typed into it is gone at the next release. You supply the one thing the binary cannot know: where its bytes will live. `--checksums` reads the `<sha256>  <filename>` lines your release already publishes and matches them by filename; a `--platform` pointing at a file on your machine is hashed on the spot instead, and its archive is opened to prove the `bin:` claim while it is still in reach. `--bin` says where the binary sits inside a `.tar.gz` when it is not at the top under its usual name, `rta-plugin-<name>`.

The reference page is generated the same way, for the same reason — a page written by hand goes stale on the first commit that touches a capability, and nobody notices, because the commit is about something else:

```bash
rta plugin doc bin/rta-plugin-mytool > README.md
```

One markdown page from the declaration: the capability table, every config key the plugin reads and which capabilities read it, and one section per capability holding the same card `rta explain` prints. Regenerate it in CI and fail when the committed copy differs, and the page cannot lie about the binary beside it.

Two things to know before you publish:

- **`.tar.gz`, or a bare binary.** rta extracts a single member from a gzipped tar and has no zip reader at all, so a `.zip` artifact cannot be installed. `rta plugin manifest` refuses one rather than letting it become a failed install somewhere else.

- **A registry works too, and needs no checksums file.** `--platform linux/amd64=oci://ghcr.io/you/rta-plugin-mytool:1.2.0-linux-amd64` names an [OCI](../95-reference/10-glossary.md#acronyms) artifact — one layer, pushed with `oras push` or anything that speaks the distribution spec. rta reads the digest and the media type from the registry that will serve the bytes, which is a better source than a file sitting beside your build, so `--checksums` is for `https://` artifacts only.

  Pulls are **anonymous**: rta sends no credential to any registry, so the artifact has to be publicly readable. A package on ghcr is private until you make it public, and until you do, install refuses with *"ghcr.io will not serve … anonymously"*. That refusal is deliberate rather than a gap — an index is somebody else's repository, and authenticating to whatever host a manifest names would turn a search result into a way to spend your credentials.
- **Stamp the version at build time, don't type it.** A version is a fact about a release, and a literal in your source is a fact about nothing — it stays at `0.1.0` through every release you cut, because bumping it is a step nobody's build performs. `rta plugin new` scaffolds the pattern instead: a `var version = "dev"` the declaration reads, set by the linker.

  ```bash
  go build -ldflags "-X main.version=$(git describe --tags)" .
  ```

  That is GoReleaser's own default ldflag, so a release stamps it for free, and an unstamped build says `dev` rather than claiming a version that was never cut. `--version` still overrides, for the case where the tag and the artifact genuinely disagree.

  rta reads a version by its first three numbers, `1.2.0` or `v1.2.0`, to notice an index that moves a plugin back, which `rta plugin upgrade` asks about before taking. Anything after them — a pre-release, `git describe`'s `-3-gabc1234` — is shown and never ordered.

Then attach your own index and take the round trip yourself, before anybody else does. `rta plugin manifest --index` writes into a plain directory, and attaching clones the repository, which holds only what was committed, so a directory that is not a repository yet needs these first:

```bash
git -C /path/to/my-index init
git -C /path/to/my-index add index
git -C /path/to/my-index commit -m "add mytool"
rta plugin index add mine /path/to/my-index
rta plugin search mytool
rta plugin install mine/mytool
```

`rta plugin index add` says so when the directory is not a repository (`plugin.index.norepo`) or has no commit (`plugin.index.empty`), with the same commands. A manifest you write later is committed the same way, and `rta plugin index update mine` pulls it.

Install is where claims meet evidence: rta fetches the artifact, hashes it, launches it in the same sandbox any load uses, and refuses if what it declares is not what your index said — naming your index. Earning that refusal on your own machine is the point of running it.

## An rta older than your SDK

Your plugin is built against one version of the SDK and run by whatever rta its operator has, which may be older. What was added to the SDK in between crosses to it as something it was never taught, and none of it is passed over in silence.

**A kind of view it does not know is a failed call.** The command exits 1, an agent is told the call failed, and both read `plugin.view.unknown`: the plugin answered in a form this rta does not know, and a newer rta reads it. In a page of sections, that error takes the place of its own section and the rest of the page is drawn. A handler with nothing to show still returns `nil`, and that is not this: it prints nothing and exits 0. A plugin that speaks the protocol itself says "nothing to show" by sending no view: an empty one is how a newer kind arrives, so rta reads it as the error.

**A restriction it does not know refuses the capability.** What narrows who may call a capability or with what (`NeedsGrant`, `HumanOnly`, `ScopeAlso`, `Reveals`, an input's `Local` or `Options`, and the ones added after them) cannot be left out by an rta that has never heard of it, because the call you forbid would be made. So the SDK sends the names of the restrictions a declaration makes with it, and you write nothing: set the field and it is named. An rta that finds a name it does not know, a safety class it does not know or the type of an input it does not know does not run that capability anywhere, and nor does one that finds a value it does not know under a restriction it does. The command answers `plugin.declaration.unknown` with the name and the advice to upgrade rta, the TUI puts no tile up for it and draws one the operator stated as that refusal, and no agent is offered it. `rta plugin list`, `rta doctor`, `rta explain` and the receipt of an install or an upgrade name it as refused. The other capabilities of your plugin run as they did, and a plugin with nothing left to run is refused whole. An operator's setting that only the refused capability reads is kept and does nothing, so a key you add with it stops nobody's plugin.

**A restriction you drop is one the operator is asked about, and so is one you change.** An rta that refused the capability for it runs the capability in the build without it, so the diff of `rta plugin upgrade` says so and a sweep holds the build back until its operator names your plugin. One that keeps its name and asks for something else, one person where it asked for three, is held the same way: that rta sees that it changed and cannot see which way, so say which in your release notes.

**Anything else it does not know is passed over.** A title, a key a result offers, a pace: the capability runs without it, a key is passed over whole and never opened on the part of it that rta could read, and `rta doctor` notes on your plugin's row that it declares something this rta does not read. It is never a failure and never stands in the way of a call.

An rta released before this rule reads neither the names nor what they stand for, and drops both. If a restriction must hold everywhere your plugin may run, say in its README which rta it needs.

## Related

- [Using plugins](./10-plugins.md) — how an operator finds, trusts and installs what you publish
- [The plugin protocol](./26-the-plugin-protocol.md) — what crosses between rta and a plugin, for one written in another language

## Next

[Introduction](../01-readme.md) — pick another track.
