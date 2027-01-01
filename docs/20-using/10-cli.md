# The CLI

Every capability is a command, and every command follows the same rules. Once you know the rules, you know the whole surface — including the parts added by plugins you install later.

```
rta <plugin> <capability> [arguments] [--flags]
```

```bash
rta sys cpu --cores
rta net dns github.com --type MX
rta fs usage ~/Downloads --depth 2
```

## Output formats

`--output` (or `-o`) is on every command:

| Format | For |
| --- | --- |
| `pretty` | A person at a terminal. Tables, colour, charts. **Default** |
| `json` | Scripts and `jq` — the one exact format |
| `yaml` | A config file, and diffing |
| `csv` | Spreadsheets and appending to a file |
| `md` | Dropping into a report or an issue |
| `sarif` | Code scanning. The report of an audit and nothing else, [below](#sarif-for-code-scanning) |

**`-o json` is the one exact format**: every string reads back exactly as it was. The others are cleaned the way `pretty` is, because they are read on a screen as often as by a program: control characters are removed, and the nine characters that reorder text (U+202A to U+202E, U+2066 to U+2069) are spelled out as a backslash, a `u` and the four hex digits of the code point, so a file named with one reads as what it is rather than as the name it imitates. That spelling is a display, not an encoding, and a parser reading it gets the spelled-out text. Read any value a script acts on — a file name, a key, a host — from `json`.

```bash
rta sys overview -o json | jq '.pairs'
rta audit web example.com -o md >> security-review.md
```

`RTA_OUTPUT` sets the default, so a machine that is always scripting can say it once:

```bash
export RTA_OUTPUT=json
```

The config file's `output:` key sets it too, under `RTA_OUTPUT`, and a typed `-o` wins over both. A default that names no format stops every command that renders, before it runs, as `core.output.invalid`: the error names `RTA_OUTPUT` or the key and its file, lists the formats, and is written in `pretty`, since the format asked for is the broken thing. `rta doctor` still runs and reports it as a failing `output` row, and answers in `pretty`; `rta mcp serve`, which renders nothing, is unaffected.

**A command whose answer is one value prints that value into a pipe.** `rta gen password | pbcopy` copies the password and not the table drawn around it, `rta gen uuid` and `rta gen token` print the identifier and the token, and `rta http get URL | jq .` is handed the response body, as the server sent it and not as a terminal shows it: a text or JSON body is not cut to a screenful or laid out again, up to the 1 MiB rta reads, and a longer one is written as far as it goes before the command exits `1` with `http.body.truncated`. A value a plugin holds as bytes that are not text cannot be handed over whole, so nothing is written and the command exits `1` with `core.output.text`. One value to a line, so `--count 3` is three lines. What else the answer says, such as the entropy of a password or the status and size of a response, goes to standard error, each line marked `#`, so a script keeps the data and a person still sees whether the request was a 404. So do the warnings of an answer that is text, such as a diff or an object's content: a terminal shows them under the text, and a pipe is handed the text alone, so `rta git diff > x.patch` still applies. An answer that is a picture is written as the file it is, so `> page.png` is the page, and its warnings go the same way. A terminal, `-o json` and the other formats are unchanged, and so is a response with no body, such as a `HEAD`.

**Say what you want in a script.** `pretty` is a rendering choice made for humans, and it is the one format whose shape is allowed to change.

### SARIF, for code scanning

```bash
rta audit deps -o sarif > rta.sarif
```

That is the report of an audit as [SARIF](../95-reference/10-glossary.md#acronyms) 2.1.0, which GitHub's code scanning, other hosts and editors read. Every audit that grades something has it, a plugin's too (`rta keycloak audit`). The format has a place for what is wrong and where, and for nothing else, so any other answer is refused as `core.usage`, with the commands that have one; and it is typed and never a default, since as `RTA_OUTPUT` or `output:` it would stop every other command. A recipe has [the job that uploads it](../90-recipes/01-readme.md#dependency-findings-in-code-scanning).

- **What is wrong is a result**: a `fail` is an `error`, a `warn` a `warning`, and `ok` and `info` are none. `--detail` changes nothing here, and `--fail-on` and the exit code are what they are in any other format.
- **A check that could not be made is a notification of the run**, not a result, and `executionSuccessful` is `false` where the command failed for it. A command that answered nothing writes nothing, since a file with no results says that nothing is wrong. Errors are the `ERROR` and `HINT` lines, on standard error.
- **An alert stays the same alert.** The rule is the capability and the check, `audit.deps/lodash`, and the fingerprint is made of those, the file and the page the finding links to. Another version of the package or one more advisory changes what the alert says and not which it is; another advisory as the worst is another alert, so that dismissing one does not dismiss the next.
- **A finding is in a file, or it is about something.** The file is written from the root of its repository. An audit of an address, a domain or a cluster has none and names what it is about as a logical location. GitHub's code scanning shows only findings with a file and refuses a whole upload for one that has none, so `rta audit deps` is the one to send it; other readers take either.

### The shape of a result

Every capability returns one of a closed set of shapes, named by its `type`: a `table` of columns and rows, `keyvalue` pairs, `text`, a `tree`, a `chart`, an `image`, or `sections` composing any of them. That is why one `--output` flag works everywhere, and why a plugin cannot invent a format your tooling has not seen.

```bash
rta net dns github.com -o json
```

```json
{
  "columns": [{ "name": "Type" }, { "name": "Value" }],
  "records": [{ "Type": "A", "Value": "140.82.121.4" }],
  "rows": [["A", "140.82.121.4"]],
  "total": 1,
  "type": "table"
}
```

A table's `total` is how many rows there are, so it is more than `rows` when the list was cut at its limit (`sys ps --limit 2` says `2 of 548 rows`). A list that cannot count what it left out without walking all of it, such as `git log` on a long history, leaves `total` out when it stops at its limit, sets `more` to `true` and carries a `warnings` entry saying the history continues; when it reached the first commit, `total` is the rows it sent and there is no `more`. In a shallow clone, which does not hold the first commit, `total` is left out too and the warning says why, without a `more`, since no limit brings the rest. Pretty output and the notes of `-o csv` say `more rows, not counted` under such a list.

**A time is a distance on your screen and a moment everywhere else.** A list says how long ago each row was, `6m ago`, since that is what you look down it for. "6m ago" is only true while you are reading it, so in a pipe, a file, `-o md`, `-o csv` and an answer to an agent the same cell is the moment itself, `2026-10-31T13:02:00Z`: a listing you saved yesterday still says when. `-o json` and `-o yaml` carry both. The detail of one thing says both, `2026-10-31 14:02 (6m ago)`, in your own time zone, and so does the [inspector](./20-tui.md#reading-a-row-whole) of the TUI. What is still to come is said in what is left of it, `in 1h30m`, and a day that matters as a day, the end of a certificate or a due date, is written as the day.

**A table carries its numbers as numbers.** A cell is written for a person, `926.4 GiB` and `76%`, and a script cannot compare either. Every built-in table whose columns have a kind (sizes, counts, percentages, durations, times, statuses, names) carries `values` beside `rows`, cell for cell, and a plugin's table can: a size as its bytes, a percentage as a number of percent, a duration in seconds, a time as `2026-10-31T13:02:00Z`, in [UTC](../95-reference/10-glossary.md#acronyms), or as `2026-10-31T14:02:05` or `2026-10-31`, the time or the day with no zone ([ISO](../95-reference/10-glossary.md#acronyms) 8601), where its source gives none, as a database's `DATETIME` and `DATE` and a release's end-of-life date do, a status as its [grade](#a-status-is-one-of-five-grades) (`ok`, `warn`, `fail`, `info` or `running`), a name somebody else chose (a key, a file, a folder) as the name itself, which its cell draws in double quotes when it does not read as itself (`"a\nb"` for one holding a line break), and `null` for a cell with none. `values` is read by position, as `rows` is, and the records below are the same cells read by name. `-o yaml` gets the same, and `-o csv` writes a cell's value in its place, `994662584320` for `926.4 GiB`, except a status, whose text says more than its grade, and a name, which csv writes as it is drawn: every format but json is cleaned for a terminal, which would make a name holding an escape character another name, and the drawing is the one spelling that survives it whole. `-o yaml` has no value for such a name, so a script reads names off `-o json`. Its header says the unit a column's values are in, which csv has no other way to: `Size (bytes)`, `Age (seconds)`, and `(%)` after a percentage whose name does not say it already. An agent over [MCP](../95-reference/10-glossary.md#acronyms) is sent the rows alone: a model reads `926.4 GiB` as well as the bytes, and the values would add a third to every table it is sent and cut a long one at fewer rows. A plugin's statuses, counts and times are valued even when it fills nothing: a status as the grade of the word it leads with, where rta knows that word, a count when its text is a number, and a time when its text is written as one of those is, or as a database prints one (`2026-10-31 14:02:05`), valued in UTC when it carries an offset and with no zone when it does not. A name is valued only when the table hands it over, since its text is a drawing and not the name. A table with no such column has no `values`. A value keeps every digit it was given, in a table and in a page alike: `18446744073709551615` from an `UNSIGNED BIGINT` and `12345678901234567.89` from a `DECIMAL` are written as those digits in json, yaml and csv.

**A table is also its records.** `-o json` and `-o yaml` write a `records` array beside `rows` and `values`, one object to a row, keyed by the column's name as `columns[].name` spells it, for a table inside a page as well as one on its own, so a script reads a cell by what it is called and not by counting to the sixth. A cell holds what a script can compare: the number in a column of counts, sizes, percentages, shares and durations, the instant in a column of times, the name itself in a column of names, and `null` where the cell has none, because the text of such a cell (`n/a`, `never`) sorts above every number in `jq`, and in a column of names is a label and no name (the `(no folder)` row of `rta kv overview`) or a name json cannot carry, one that is not UTF-8. Every other column holds the text its cell shows, a status included, so `Status` is `WARN >80%` where `values` holds the grade `warn`. A name that repeats keeps its key on the first column and the later ones are `id_2`, `id_3` and so on (a database query that selects `a.id, b.id` has `id` and `id_2`), and a column with no name is the key `""`. A masked cell is masked in its record, and a masked number is `null`. The keys come out in alphabetical order, as the rest of an answer's do, and nothing promises an order. `-o csv`, `-o md`, `pretty` and an agent over MCP are sent no records: a model is sent the cells alone, with `values` left out as well.

```bash
rta sys disk -o json | jq '.records[] | select(.["Use%"] > 90)'
```

**A line says how it stands.** A line of a page that its source graded, an overview's own verdict among them, carries the [grade](#a-status-is-one-of-five-grades) as `status` beside its `key` and `value` in `-o json` and `-o yaml`. A script asks what is wrong without taking a sentence apart:

```bash
rta sys overview -o json | jq -r '.pairs[] | select(.status == "warn" or .status == "fail") | "\(.key): \(.value)"'
```

A line with no `status` is one nobody graded, and not one that is fine. Every line of `rta sys overview` and `rta net overview` that has a grade carries it, so does the first line of the `kv`, `git` and `agent` overviews, and a plugin's do where it declares them.

A tree that does not list everything — a directory cut at its `--limit`, one with hidden entries, one it could not read — draws a last `…  2 more` line for a person, and `-o json`, `-o yaml`, `-o csv`, `-o md` and an agent get no entry for it: each branch that was cut is a `warnings` entry, after any the tree carries of its own, coded `core.tree.cut` that names the branch and what it left out (`project/docs/: 2 more`), the way a cut table says so. Layout is left off the same way: a key in a key/value result is its name in those formats, without the indent `rta profile show` gives a setting under its plugin in `pretty`. A name that is only `…`, which is how the marker is spelled, is listed in double quotes, so a file called that is never taken for one.

**A cell with nothing in it is a dash on your screen and empty everywhere else.** `pretty`, `-o md` and the TUI draw `—` there (`-` in plain ASCII), on a line of a page too, so a blank is never taken for something the list forgot. `-o json` and `-o yaml` have `""` for it in `rows` and `null` in `values`, `-o csv` has nothing between its commas, and an agent is sent `""`: a script asks one question of every table, `select(.Profile == "")`, and never has to know how a column spells none. Where there is something to say of it the cell says that, `never`, `no limit` or `own key`, in every format.

An empty listing is still its table — the columns, and `rows` an empty array — so `jq '.rows[]'` yields nothing and exits 0, and `-o csv` prints the header. An empty tree is the same, `roots` an empty array rather than `null`, and so is an empty page of sections, `items` an empty array. The sentence saying what would fill it is drawn only for a person: in `pretty` on a terminal, in `-o md`, and in the TUI. `pretty` redirected to a file or a pipe draws the headings instead, so the sentence never lands in a file as though it were a row. A text that is itself the answer is empty in the same way: `rta git diff` on a clean tree says there are no uncommitted changes on a terminal, answers `"body": ""` to `-o json`, and `rta git diff > x.patch` writes an empty file. Under `-o csv` every empty result is its header row alone — a text with no body, a tree with no roots, a chart with no series, a page with no sections — so a script that skips the header never meets a row about nothing.

`-o csv` writes a table as its rows and any other result as rows of its own: key/value pairs under `key,value`, text as one cell under `text`, a picture as one row of what it is under `format,width,height,bytes,alt`, and a tree, a chart or a page of sections as every value it holds under `path,value`, the path being where `-o json` puts it: a page's table writes its rows and its values, each under its own path. A result that is not a table is never a reason for csv to fail — a write has already happened by the time its result is written.

A column's name is Title Case on every built-in table (`Expires In`, `Would Do`), the same word for the same field wherever it appears, so a script that reads `columns[].name` meets one spelling, a record's key is that name, and a `-o csv` header is the same, with its unit after it where the column carries values. `rta agent log` is the one exception: its columns are the record's own fields (`seq`, `outcome`, `authorized`), which a log shipper reads by name and a rename would break. Everywhere but the one-line view at a terminal it has the same columns in the same order whatever its rows hold, and `at` is the record's own instant in [UTC](../95-reference/10-glossary.md#acronyms), written `2026-10-18T14:46:24Z`.

`pretty` draws a table a row to a line, so a list is read down its rows. A cell can hold more than one line, such as a description typed with a line break in it, and its lines are joined on its row's line by ` · ` (` - ` in ASCII). Fitted to a width, a value too long for its column is cut by what it is, with `…` where the cut was: a path keeps its file name, a URL its host before anything after it, an id both its ends and a status its verdict, so a cut value still says which one it is. What a status says after its verdict goes a phrase at a time: `WARN today · Dec 22` is cut to `WARN today…` and never to `WARN toda…`. A cut that would save a cell or two is not made. Where two names or ids of a column would be cut to the same text, the cut shows the place they differ at too, where there is room for it: one file name in two services is `…/orbit-api/…/session_test.go` and `…/orbit-worker/…/session_test.go`. What a value is read by stays beside it, the host of a URL, the name a path ends on, the words a sentence or a command opens with and both ends of an id, since what is written in one row must not decide what another shows; where there is no room for both, the two read alike. A column of names or ids too narrow for that is given room before the others, and a cell of any other column is cut as it would be alone. A column whose cut would change what its row says is read whole instead, its long values wrapped inside the cell and its own lines kept: a generated value in `rta gen overview --detail`, the grants of a role in `rta grant roles`, one to a line, the record a waiting call names in `rta agent pending`, what to run next in `rta hook status`, and what each [hook rule](../95-reference/10-glossary.md#terms) does in each AI CLI in `rta hook rules`. `--no-trunc`, below, wraps every column so. Where any row takes more than one line, the grid draws a faint rule between its rows, so the second line is read inside the row it belongs to and not as a row with a blank key. `-o json` and `-o yaml` keep the line break in the string and every value whole, `-o csv` quotes it, and `-o md` writes it as `<br>`.

A column may carry a `kind` — a semantic hint the renderers style by, never styling itself. Two of them are graded rather than merely aligned: a `status` column colours its own vocabulary (`ok`, `warn`, `expired`, `denied`…) and, by the [grade](#a-status-is-one-of-five-grades) its plugin gives them, a source's own words for a state (`success`, `timed out`), and a `usage` column is a percentage of something with a ceiling, drawn green below 80%, amber from 80 and red from 90. That is what makes a full volume in `rta kube pvc usage`, a throttled container in `kube metrics pod` and a namespace out of quota findable by glance rather than by reading every row. How much of that grading is drawn is a setting, `status:` in the `theme:` block ([quieting the colours that grade](./25-dashboard-and-theme.md#quieting-the-colours-that-grade)): `alerts` keeps only the amber and the red, `off` none, and the words and numbers are the same under all three; the [safety class](../95-reference/10-glossary.md#terms) of a call and the trust words of a plugin are no grades and keep their colour in every mode.

Not every percentage is one. `fs usage`'s Share is a directory's proportion of a tree and 95% is the answer you ran it for; `sys ps`'s CPU% passes 100 on a second core; `kube metrics pressure` reports stall time, where a node is already in trouble far below 80. Those stay `percent` — ungraded, and deliberately so.

A text in a language is drawn in its colours: the patch of `rta git diff`, what `rta codec data` converts to, the body `rta http get` was answered with, a block of `rta config get`, a `.gitignore`. A patch is green and red for the lines it adds and takes away, and in everything else the comments are grey, the keys are in the colour of a label, and strings and numbers each have one of theirs, all of them out of [your palette](./25-dashboard-and-theme.md#colours). Only the colour changes: the lines are broken where they are without it, a pipe and `--no-color` get the text alone, and `-o json` names the language as `syntax`. `-o md` writes it as a code block with that name, which an issue or a report then draws in colours of its own.

A value kept under a name that says nothing is read for what it is: the entry `rta kv get` prints, what `rta codec b64 --decode` makes of a Secret's field, a body a server calls `text/plain`, a file with no ending. JSON is told by parsing it, a script by its first line, [XML](../95-reference/10-glossary.md#acronyms) and [HTML](../95-reference/10-glossary.md#acronyms) by how they open, and YAML, a file of variables and an [INI](../95-reference/10-glossary.md#acronyms) file by the shape of all their lines; anything that could be a sentence is drawn as the text it is. A JSON document that is one long line, as programs write them, is laid out over lines where it is wider than its place on the terminal, and only there: `rta kv get key > file`, `-o json` and `rta kv copy key` give the value byte for byte.

A picture is said in words, what it shows and under it what it is, `PNG · 1240x1754 · 312.4 KiB`, and drawn under them at a terminal of 256 colours or more, as wide as the terminal at most and no taller than its window, or as wide as the terminal and as tall as that makes it for a page of a document. It is drawn in half blocks, two pixels to a character, which is enough to know a photograph or a diagram by and not to read a page of text: [the TUI](./20-tui.md#charts) draws it in pixels, in a terminal that can. A photograph is turned the way its camera says it was held, while the size it is said to have is the file's. The words are all there is with fewer colours, with `--no-color`, in a locale that is not UTF-8, and for a picture that cannot be read, or that has more than 50 million pixels, which a warning then says: that is as many as rta decodes for one answer, however many pictures it holds. `-o json` and `-o yaml` carry the file in base64 as `data`, with its `format`, `width`, `height` and `bytes` beside it, all of them read from the file and none taken from whoever sent it. `-o md` writes the words and never the picture as a `data:` address, which GitHub, GitLab and most trackers take out of what is pasted into them and leave nothing in its place.

Markdown is drawn too, a note's body or an advisory's: headings, lists, links with their address beside them, a block of code in the colours of the language it is labelled with, and a table as rta draws its own, fitted to the terminal. A body that is the whole answer goes into a pipe as it was written, so what `>` makes of it is a markdown file. In a page it is laid out there too, and a table keeps its `|`, since another program may read it as one.

`rta fs show <path>` draws a file of this machine the same way: a manifest, a script or a patch in its colours, markdown laid out, and a PNG, a JPEG or a GIF as a picture. Any other file is described by what it is, its size and its first bytes, and a directory is listed, hidden entries included. No more than the first MiB of a text is read, and how much was left out is said. It answers you and never an agent, whose own client has a way to read files and its own rules about which.

Plugins answer with pictures too. With the `pdf` one, `rta pdf show report.pdf --page 2` is a page of a [PDF](../95-reference/10-glossary.md#acronyms) as it looks, for you and never for an agent, and in a pipe it is a PNG. With the `s3` one, `rta s3 object get <key>` of a picture shows it.

Colour is never the only signal. `sys disk` states the same band as a word in a `Status` column beside its `Use%`, which is the half that survives `--no-color`, a pipe and `-o json`. A filesystem that nothing can be written to, a mounted disc image or a snap, is as full as it will ever be, so its `Use%` is `—` and its `Status` is `read-only`, which has no colour and no part in `--fail-on`.

On a terminal a `usage` cell also draws a bar beside its number, `━━━━━━╾───  65%`: ten cells, filled to the nearest half of one, full only at 100 and past it, empty only at 0 and below, in the colour of the cell's grade. The number stays, padded so the bars of a column start together, and a cell that holds no number (`-` for a pod with no limit) draws none. A bar is drawn only when the table still fits the terminal whole with it: a narrower one gives up the bars before it hides a column or turns the grid into records, since the number already says what the bar does. A pipe, `-o csv|md|json|yaml` and an agent over MCP never get one.

**A machine-readable format means machine consumption, and rta treats it that way.** With `-o json|yaml|csv|md|sarif`, stdout carries the view and nothing else — errors go to stderr, as json, yaml or md when that is what you asked for (under `csv` and `sarif` an error is the plain `ERROR` and `HINT` lines: one coded fact is not rows a spreadsheet can use, nor a finding), and the startup notice about untrusted artifacts is suppressed entirely. One warning stays: that [the config file does not parse](./22-your-config-file.md#check-it), on stderr, since the answer was then worked out without it. So the output on your screen is the output a parser accepts, which is where copy-and-paste gets it from:

```bash
# Approve every artifact rta found and refused to run. With nothing waiting
# `rows` is empty, and xargs -r has nothing to run.
rta plugin trust -o json | jq -r '.rows[][0]' | xargs -rn1 rta plugin trust

# Every profile, and what each one covers.
rta profile list -o json | jq -r '.rows[] | "\(.[0])\t\(.[1])"'

# Ship the record onward from where you left off.
rta agent log --after "$cursor" -o json | jq -c '.records[]'
```

Exit codes make the loop safe to write, and they are the next thing worth knowing.

#### A status is one of five grades

Every service has its own words for a state, and a script cannot know them all: `CrashLoopBackOff`, `timed out` and `sealed` are three ways to be broken. The text of a cell or a line keeps the word its source uses, and the grade beside it, in a table's `values` and in a line's `status`, is one of these:

| Grade | What it says |
| --- | --- |
| `ok` | it is as it should be |
| `warn` | it asks for a look: it works and will not for long, a part of it is missing, or nobody can say how it is |
| `fail` | it is broken, refused or out of room |
| `info` | there is nothing to do about it: closed, done, skipped, switched off on purpose |
| `running` | it is under way, and how it ends is not known yet |

A cell that has none is `null` in `values`, and a line that has none has no `status`. The [safety class](../95-reference/10-glossary.md#terms) of a call has a grade as well, `ok` for `read`, `warn` for `write` and `fail` for `destructive`, so select on the text of a `Safety` column and not on its value.

## While a command runs

A command that has not answered after a second and a half says so on one line, `still running · 12s · ctrl-c quits`, which counts the seconds and is erased before the answer is written. A read that runs on [every target of an environment](./41-profiles-in-depth.md#several-connections-to-one-plugin) says how far it is as well: `still running · 12s · 3 of 6 targets answered · ctrl-c quits`, and so does `rta plugin upgrade --all`: `8 of 20 plugins checked`. A narrow window gets the shorter part of it.

The line is for a person who reads the answer where they typed the command: it goes to standard error, and only when that and standard output are both a terminal. There is none with `-o json` or another format a program reads, none in a pipe, a file or a CI log, and none under `TERM=dumb`. It keeps away while a question, a passphrase prompt or another program has the terminal.

`^C` on a read leaves `cancelled` on the screen. The targets that had already answered are shown, and each of the others is named as `stopped before it answered`. A write says what became of it instead, since part of it may be done.

## Exit codes

| Code | Meaning |
| --- | --- |
| `0` | Success |
| `1` | rta refused, or the operation failed — a structured error with a code and a hint |
| `2` | The command line was wrong — an unknown command or flag, a missing or extra argument, a value a flag cannot take — so nothing ran. The error's code is `core.usage`; or `core.input.range`, `core.input.option`, `core.input.type` or `core.input.missing` when the value parsed and what the capability declares refuses it — a number outside its range, a word that is not one of its options, an empty value where one is required — whether it was typed or came from the config or a profile; or the command's own, `agent.log.since` and `note.add.baddue` among them, for a time or a due date it cannot read; or `core.input.privatekey` when the config or a profile gives a setting that is no credential a PEM private key; or `core.output.invalid` when the format is `RTA_OUTPUT`'s or `output:`'s and names none. A failure rta has no code for exits `2` as well, written as plain text whatever `-o` says |
| `3` | Confirmation required: `--yes` was not given where nobody could be asked, or the answer to the question was no |
| `4` | The answer was given, and something in it is as bad as the grade `--fail-on` names, described below. The error is `core.failon.found` |
| `129`, `130`, `131`, `143` | A signal stopped rta: `SIGHUP` (its terminal window was closed), `SIGINT` (`^C`), `SIGQUIT` (`^\`) or `SIGTERM`. The command has three seconds after the first one to stop on its own, and exits with its own code if it does; past that, rta exits without it, with the error `core.signal`, once a write under way has finished — a store's, or the whole of a plugin install or remove, of one version a prune takes out, or of a key pair — ends the plugins it started, one still starting included, gives back the locks the command held, and puts back the terminal mode a prompt changed. A command that ends with that write, as `rta kv edit` does with what you saved, still exits with its own code. A second `SIGINT` or `SIGTERM` exits at once, with half a second at most for a stopped call to stop what it began through a [forward](./42-reaching-private-services.md), and so does one that arrives while the plugins are still loading: the command has not begun, and does not. `SIGQUIT` exits at once the first time, and writes where every part of rta was before that, which is what to send with a report of an rta that hangs. While an editor that rta opened has the terminal, `^C` and `^\` are the editor's. What `nohup` starts goes on without its terminal. `rta mcp serve` and the TUI stop on their own terms and the three seconds are not theirs: `mcp serve` cancels the calls in flight and waits ten seconds for any that do not end, then exits `0`, and the TUI hands the terminal back |

Code `3` is the one worth handling in scripts. It means the command was destructive, or changes another tool's configuration as `rta init` does, and nobody confirmed, or a person said no to the question `rta grant allow` asks about a whole plugin or [a refused call](../30-boundary/30-grants.md#from-a-call-that-was-refused), or nobody was there to be asked about that call — not that anything failed.

`rta doctor` is a check, and exits like one: `1` when any row of its report is an `error`, and with `--strict` when any is a `warn` too. The report is printed before it exits, in the format asked for, so a CI step or a pre-commit hook can gate on `rta doctor --strict` and the log still says which rows failed. The pretty report folds the checks that passed into one line that names them, and `--detail` lists them; every other format has every row. `rta cert expiry` does the same for the hosts it could not check: the table is printed whole, each host that was down an `ERROR` row, and the exit code is `1` if there was one, while an expired certificate is a finding in its row and exits `0`. So do the audits, `rta audit mail`, `rta audit deps`, `rta audit clients` and `rta audit kube eol`: a DNS lookup that failed, a lockfile or a configuration file that could not be read, or a product endoflife.date did not answer for is a check that could not be made, so the report is printed whole and the exit code is `1`, with `audit.mail.incomplete` and the like. The row of such a check reads `info`, as a fact does, and its status is `unchecked` in `values`. What an audit found wrong exits `0`, and so does what it was asked to leave out, such as the advisories under `--offline`. `--fail-on`, below, is how a finding fails a job.

```bash
rta note rm 4 || case $? in
  4) echo "it found what --fail-on names" ;;
  3) echo "needs --yes" ;;
  2) echo "the command line is wrong" ;;
  1) echo "refused or failed" ;;
esac
```

Errors carry a stable code and an actionable hint, in the format you asked for — `csv` and `sarif` excepted, as above:

```bash
rta kv get missing-key -o json
```

```json
{
  "code": "kv.notfound",
  "hint": "`rta kv list` lists every key",
  "input": "key",
  "message": "no key missing-key",
  "type": "error"
}
```

The code is stable across versions; the message is not. Match on the code.

An error about one input names it in `input`, the way the capability declares it, so a script can tell which flag to change without reading the sentence — `key` above, the key that is not there — and `rta gen password --length 0 -o json` answers `core.input.range` with `"input": "length"`. An error that is not about one input — a connection that failed, two flags that conflict, a flag the command does not have — has none.

## `--dry-run`

Reports what would happen without doing it, on any capability that changes something:

```bash
rta net hosts add 10.0.0.5 db.local --dry-run
rta note rm 4 --dry-run
```

The reads it applies to are the ones that send something or write a file, and their `--help` lists it: `rta http get URL --bearer-file /dev/stdin --dry-run` prints the request as it would leave and sends nothing — the token stays in its file and its header is shown masked, as is what signs in from the URL itself (`https://***@api.example.com/x?access_token=***`), and the host is not even looked up — so a mistyped host is found before the token reaches it; `rta http head` does the same, `rta net probe` shows the address it would dial and the payload after escapes, and `rta cert pem --out` says what it would write where. Every other read runs, since it changes nothing.

This is not only a convenience for you — it is what rta shows an operator on a [parked agent call](../30-boundary/35-roles-consent-and-the-guard.md#live-consent-when-you-would-rather-be-asked), which turns "may this agent call `note.rm`" into "may it remove **this note**", and it is what [the TUI](./20-tui.md#running-something) shows you before a destructive run, for the same reason.

## `--yes`

Skips the question a destructive command asks. At a terminal, `rta note rm 4` finds the note, shows what it would remove — the line `--dry-run` prints — and asks `Go ahead? [y/N]`: `y` or `yes` goes ahead, and anything else, an empty line, `^D` and `^C` included, leaves it alone and exits `3`. A target that is not there is reported without asking. `rta profile rm`, `rta plugin rm`, `rta plugin prune` and `rta plugin untrust --all` ask the same way, with their own `--dry-run` as the preview, and say so rather than ask when there is nothing to remove. Where there is no terminal on both standard input and standard error — a script, a pipe, `cron`, an agent's shell — nothing is asked, and a destructive command exits `3` unless it is given `--yes` (or `-y`), which is how a script says it means it. A plugin from outside rta's own binary is confirmed on what it will run with, a credential masked, and its own preview is not run before you have said yes. `rta grant allow` on a whole plugin whose capabilities destroy or reveal stored values asks too, after printing what the grant covers, and `--yes` skips it; where nobody can be asked it is issued as before rather than exit `3`, since that question is for the person reading the screen and not a gate ([grants](../30-boundary/30-grants.md)). `rta grant allow --from` asks about every call it is given, and where nobody can be asked, `-o json` at a terminal included, it issues nothing and exits `3` unless it is given `--yes`. Lines that do not fit the window are not asked about, and it exits `1`.

A question is laid out on the rows of the terminal by rta, whichever command asks it. A line that takes more than one goes on behind a mark, `  │ `, so a row without one begins a line of its own and never the middle of a value: part of what is asked about, a record's name for one, may be somebody else's words. What `rta agent` and `rta grant` say of a call before and after the question is laid out the same way at a terminal: a dry run, a receipt, a refusal, and the page of one call, where a value goes on in its own column. A list is drawn as any other.

```bash
rta note rm 4 --yes
```

## `--help`

Every command's `--help` says what it does in a line, then how to type it (`USAGE`), its `ARGUMENTS`, `EXAMPLES` and `FLAGS`, and ends with the `DETAILS` that explain the rest, laid out for the width of your terminal — eighty columns in a pipe, `COLUMNS` when you set it. `FLAGS` is what this command takes; `CONNECTION FLAGS`, on a command that reaches a service, is where it is asked and as whom; and `COMMON FLAGS` after them is what every command has: how an answer is drawn, in which format, and what makes it an exit status. `--dry-run` and `--yes` are with the first, and only where the command writes or has something to preview.

```bash
rta cert expiry --help
```

```
  Check certificate expiry for one or more hosts

  USAGE
    rta cert expiry <targets...> [--flags]

  ARGUMENTS
    targets  hosts to check (host[:port], or an https:// URL)

  FLAGS
    --timeout      Connect timeout (10s)
    --warn-within  Flag a certificate that ends within this long, such as 30d
                   (30d)

  COMMON FLAGS
    --columns      Narrow every table to these columns, in this order, in every
                   format (id,status)
    …
```

The arguments are read from the same declaration as the flags below them, so a capability cannot take one without documenting it — `<targets...>` alone would never tell you it accepts a port, and the dots say it takes several.

The commands you type every day — `grant allow`, `lock add`, `agent log`, `kv set`, `mcp install` and the rest of the operator's verbs — carry an `EXAMPLES` block of two to four lines that run as written, so the first usable command is on the screen and not in a paragraph. `--yes` and `--dry-run` are listed on the commands that write, and `--profile` on the ones with a connection to point it at; every command accepts them all the same. `rta --help` opens with the four commands to type first, and bare `rta` opens the dashboard.

## `--wide`

Draws every table at its natural width, whatever the terminal is: every column, the empty ones included, and every value whole on its row's line. Without it a table is fitted to the terminal: a row is one line and a value too long for its column is cut by its shape, the columns a plugin marked as optional go first, the least wanted first (in a terminal of a hundred columns or more a short figure that would go last, such as how long is left, stays and long sentences are cut for it), and a terminal too narrow for the rest draws each row as a block of its own. The line under the table names what was left out:

```
3 columns hidden to fit: Image, Config, Profile (empty) — --wide shows all
```

With `--wide` a line runs past the edge of the screen rather than lose a column, and the terminal wraps it. A pipe with no `COLUMNS` is drawn at natural width already, so `rta sys ps | less -S` scrolls a wide table sideways. Only `pretty` is fitted to a width: `-o json`, `yaml`, `csv` and `md` carry every column with the flag or without it.

```bash
rta sys ps --wide
```

## `--no-trunc`

Fits every table to the terminal as a plain run does, but wraps a value too long for its column inside it instead of cutting it, and keeps a cell's own lines one under the other: every character on the screen, at the width you have. A path or a URL wraps after a slash, so a file name stays whole, and is broken inside a segment only where that segment is longer than the line. A row takes as many lines as its longest cell, and a faint rule parts the rows when any of them does. It is the CLI's twin of `W` in [the TUI](./20-tui.md#working-with-results). With `--wide` as well, `--wide` wins: at natural width a value has nothing to wrap. Like `--wide` it changes `pretty` alone. A pipe with no `COLUMNS` has no width to wrap to, and there `--no-trunc` keeps a cell's lines one under the other, where a plain pipe joins them on its row's line.

```bash
rta git log --no-trunc
```

## `--columns`

Narrows every table of the answer to the columns you name, in the order you name them. A name matches its column without regard to case, and a space, `-` and `_` match each other, so `expires-in` finds the column headed `EXPIRES IN`. Unlike `--wide` and `--no-trunc` it holds for every format: `-o json` and `-o yaml` write those columns alone, their `records` included, and `-o csv` and `-o md` write them in your order. A column you named is never the one a narrow terminal gives up, and one with nothing in it is drawn empty rather than left out; a table too narrow for them side by side is drawn as records. A masked column stays masked whatever you call it. A pipe with no `COLUMNS` keeps its shape, every value whole at natural width, narrowed to your columns, and a command whose answer to a pipe is one value, such as `rta gen password`, writes the narrowed table instead. What a destructive command shows before it asks you is drawn whole.

A name that no table of the answer has is skipped, and a table none of whose columns you named is drawn whole. Standard error says what was not found and which columns there are:

```
# --columns: no column "owner" (columns: PID, Name, CPU%, Mem%, RSS, User, Started)
```

The command has run by then, so its answer and its exit code are what they would have been without the name. In [the TUI](./20-tui.md#working-with-results), `C` chooses the columns of a table.

```bash
rta sys ps --columns name,cpu%,pid
```

## `--fail-on`

Makes what an answer found its exit status, for a job that has to stop on it. The answer is written first, whole and in the format you asked for. Then the exit code is `4` if something in it is at least as bad as the word you give: `fail` is what a terminal draws in red, and `warn` what it draws in amber or in red.

```bash
rta audit deps --fail-on fail
rta cert expiry example.com --fail-on warn
rta sys disk --fail-on fail
```

One line on standard error, in the format of the answer, says how many there are and which is the worst:

```
ERROR core.failon.found found 2 failing and 1 warning, the worst is lodash
HINT the answer says what and why; the exit status is 4, for --fail-on warn
```

It goes by the grade that colours the answer, so every command that a capability is behind has it, a plugin's included: a `status` column, a `usage` column, which is amber from 80% and red from 90, a line of a page that says how it stands, and any of these inside a page of sections. A row counts once, however many of its cells are red, and a column you left out with `--columns` counts, since what is hidden is not what is right. A warning that a part of the answer is missing counts as a `warn`. A masked value has no grade.

**What it cannot judge does not pass.** An answer in which nothing has a grade, such as that of `rta gen uuid`, exits `1` with `core.failon.ungraded`. A list cut to the number of rows it shows by default, with nothing wrong in those, exits `1` with `core.failon.cut`, since the row that is wrong may be one of the others; a `--limit` you type is taken as the rows you mean, so `--limit 1` asks about the last one alone. Either is known only once the command has run, so what it wrote stays written. A check that could not be made is said as it is without the flag and exits `1`, or `4` when something else reached the grade. An empty table with a `status` column passes: there was nothing wrong to list.

It is typed each time, and has no key in the config file and no variable, which would change the exit status of every script on the machine. An agent is not offered it. `rta doctor` has `--strict` in its place.

## `rta explain`

The authoritative reference for anything, and the one that goes deeper than `--help`: types, defaults, which config key fills an input, and whether an [MCP](../95-reference/10-glossary.md#acronyms) caller may supply it at all.

```bash
rta explain              # every capability, one row each
rta explain sys          # what is under a plugin, or under any ID prefix
rta explain sys.cpu      # one, in full
rta explain sys cpu      # the same: the words of the command do as well
```

```
CARD ──────────────────────────────────────────────────────────────────────
id           sys.cpu
summary      Show CPU model, core count and current usage
safety       read
idempotent   true
cli          rta sys cpu [--cores]
mcp-tool     sys_cpu
profiles     --profile <name> runs this against a configured connection; over MCP that always needs `rta grant allow sys --profile <name>`
input:cores  bool, from config plugins.sys.cpu.cores — per-core usage as a bar chart
config file  ~/.config/rta/config.yaml
set a key    rta config set plugins.sys.cpu.cores true
dashboard    a tile when added (`rta dashboard add sys.cpu`, or + on it in the TUI), re-run every 5s; the automatic dashboard shows sys.overview for this plugin

INPUTS ────────────────────────────────────────────────────────────────────
NAME   TYPE  CONFIG                 HELP
cores  bool  plugins.sys.cpu.cores  per-core usage as a bar chart
8 columns hidden to fit: Required (empty), Default (empty), Min (empty),
Max (empty), Options (empty), Positional (empty), Local (empty), Secret
(empty) — --wide shows all
```

The page is the card and, under it, its inputs as a table, so the type, default, range, options and config key of each are cells and not a sentence to take apart: `rta explain git.log -o json | jq '.items[1].view.rows[]'` has a row per input, with `Required`, `Positional`, `Local` and `Secret` as `true` or blank. On a terminal a column blank for every input is left out and named under the table, as every table's is, and a terminal too narrow for the rest draws one record per input, with the blank cells left out. The card keeps the sentence as well, since it also says what no column holds: that an input is read from a pipe, which variable it comes from, and what a profile's tunnel fills.

A capability that needs a grant over MCP says so on its card, with the command that issues it — `rta explain kv.get` has a `grant required (mcp)` row — and an input an agent may not give is marked `local (never offered to MCP callers)`.

This is generated from the same declaration the CLI parser, the TUI form and the MCP schema are built from. It cannot drift, which is more than most documentation can say — including this page.

## Completion

rta's completion goes further than subcommand names. A capability that declares `Options` completes to its allowed values; one that declares `Suggest` completes from **what actually exists on your machine** — your tags, your keys, your hosts file — and only on human surfaces. `Path` inputs complete filesystem paths, and a flag or an argument that takes no path is never answered with file names. Under a profile that [fences](./41-profiles-in-depth.md#what-a-fence-holds-exactly) an input, what completes is narrowed to the values the connection reaches — and an input with nothing of its own to offer offers them. What you used before is offered back **per profile**: a bucket typed under `staging` is on the list under `staging` and under no other profile, nor with none named, since a value is a statement about the connection it was typed for. A connection typed on one command line has the shortlist of its own, called `ad hoc`, and an instance — `staging/analytics` — has one apart from `staging`'s. A credential is never kept, and neither is a value that has the shape of one, a token pasted into the wrong place among them. History goes behind a field's own list only when that list is not a statement of what exists: a note id or a hostname that was removed last week is not offered again behind the notes and hosts there are now, here or in the TUI's form, while a bucket or a vault path, which nothing can list without a connection, completes from what you used. What you used is in `recent.json`, and [deleting it](../95-reference/50-where-rta-keeps-things.md) forgets it. A name that is on several lines of a file is offered once.

A list flag completes after the comma: `rta note add x --tag recipe,it<tab>` completes to `recipe,italian`, and leaves out the elements already in the word and the ones an earlier `--tag` gave. An argument that takes several values is one value per word, and the ones already on the line are not offered again. A list the plugin reads from the service — `--bucket`, `--namespace` — is not asked from a shell: it completes the same way, an element at a time, from what you used before and, under a profile that fences it, from what the connection reaches, and the TUI's `tab` is what asks the service.

See [Installation](../10-getting-started/10-installation.md#shell-completion) to turn it on.

## Guessing a verb

A verb answers to the spellings you would guess for it, in every namespace and in plugins' as well: `ls` for `list`; `rm`, `remove` and `delete` for one another; and `get` for `show` wherever there is no `get` of its own — `kv get` reveals a value and `kv show` does not, so each stays itself, and never the other way round: `show` is the look that leaves a value out, so it is no spelling of a `get`. The verbs of `http` are request methods and have no synonyms. `rta grant rm` takes a grant back, and `rta lock claude` is `rta lock add claude`, with its flags. A word after `rta lock` that is a typo of one of its verbs, or that reads as a verb it does not have (`unlock`, `status`, `show`), is refused as one, never taken for a name to freeze; `rta lock add <name>` freezes any name. None of these is listed in `--help`, which shows each command once, under its own name. A verb that [the deny list `rta audit clients --fix` prints](../30-boundary/20-mcp.md) names by itself keeps the one spelling it is denied by, since a harness matches that list as a string; a namespace denied whole covers its aliases.

[TLS](../95-reference/10-glossary.md#acronyms) is turned on in one of three ways, by what kind of address the plugin takes: etcd and redis have a `--tls` switch, pg, mysql and mariadb a `--tls` that takes one of five words, and a plugin whose address is a URL (vault, keycloak, s3, qdrant, github, gitlab, argocd, openstack) has none, since the scheme decides. So a flag that says TLS on a capability that has no such flag is answered with what does: `rta s3 bucket list --tls` says an `https://` address in `--url` is what turns it on, and `rta pg status --https` says `--tls` does, and what it takes. A switch is on by being named, so `rta etcd overview --tls true` is told that a switch needs no value, and a flag that takes a value and was followed by another flag (`rta mysql status --tls --host db`) is told it needs a value, with the ones it takes when it declares them, before the flag is read as its answer.

A word that is no command at all is answered with the command that most likely means it, before anything else: `rta revoke` with `rta grant revoke`, `rta ps` with `rta sys ps`, `rta uuid` with `rta gen uuid`, `rta settings` or `rta theme` with `rta config`, `rta freeze claude` with `rta lock add claude`. It is the same matcher `rta explain` and the TUI's search use, so a word finds the same thing wherever it is typed. A flag after the wrong word does not hide it, a mistyped flag is answered with the nearest one (`--core` with `--cores`), an argument a command has no place for names the flags that take a value, and inside a namespace the refusal lists its verbs on the line.

The name of a first-party plugin that is not installed is answered with the command that installs it: `rta pg query`, `rta explain pg.query` and `rta grant allow pg.query` all say that `pg` is a first-party plugin and that `rta plugin install pg` installs it. The full name of the service is answered the same way (`postgres`, `kubernetes`, `argo-cd`), and a slip for either is asked about: `rta redsi` is told `did you mean redis?` and what installs it, and so is the same slip in `rta explain` and `rta plugin install`. No other word is taken for a plugin, since installing is a decision about what to run and rta names it only for the plugins it knows.

## Several at once, and a date

A command that takes more than one id says so with dots in its usage — `rta note done <id...>` — and takes them in one call: `rta note done 1 2`, or `rta note rm 1 2 --yes`. Completion offers the ids the command can still act on, and leaves out one already on the line. A due date is written the way it is said: `today`, `tomorrow`, a weekday, `+3d`, `2w`, `next-week`, `10-20` for the next 20 October, or `2026-10-20`, as in `rta note add "renew the certificate" --due +3d`; a due date makes the note a to-do, and `rta explain note.add` has the whole list.

## A note removed by mistake

```bash
rta note rm 4                # out of every list, kept aside for 30 days
rta note removed             # what was removed, and how long each is still kept
rta note restore 4           # and back, under the note it was under
rta note rm 4 --purge --yes  # the removal that is final, of a note removed earlier too
```

`note rm` answers with the command that undoes it and the day it stops working. A note comes back under the id it had, under its parent where that is still there and at the top where it is not, and the sub-notes that moved up when it went come back under it, except one that somebody has moved since. `rta note restore 4 5` puts both back or neither. At most 500 removed notes are kept, the oldest dropped first.

A removed note is still in `notes.json`, in plain text, until `--purge` destroys it or the first change to the notebook after its 30 days drops it. The list and the restore are yours alone: an agent that was granted `note.rm` is told until when its removal can be undone and to ask you for it, and has no tool that shows or restores what was removed.

## Piping in

A few capabilities read a pipe when the argument naming their input is left out: `debug ansi` the text it explains, `keys restore` the seed words, `codec jwt` the token, `codec jwk` the key, and `codec b64`, `codec hex` and `codec url` the value, taken byte for byte as `base64` takes it, so `echo` encodes the line break it adds and `printf %s` does not. `codec data` reads a data file the same way, `rta codec data --to json < values.yaml`, up to 64 MiB. For the seed words, the token and the key that is the point — a pipe keeps a bearer token or a seed phrase out of `ps` and out of your shell history, where an argument is readable by every user on the machine for as long as the call runs:

```bash
kubectl get secret app -o jsonpath='{.data.token}' | base64 -d | rta codec jwt
```

They read the pipe only on the CLI and only when stdin is not a terminal, so the pipe read never waits on a keyboard. At a terminal, the ones that are a credential — the token, the key, the seed words — are asked for instead, at a prompt that shows nothing of what is typed or pasted. It takes one line: a paste that spans lines is read off the terminal and refused, so none of it reaches your shell's history. Each reads up to a bound — a pipe holding more is refused rather than cut short — and a pipe that says nothing for three seconds is named on stderr, `reading <token> from standard input`, so a script that left one open does not look like a command that hangs. A plugin's capability can take one the same way, as text and up to 64 MiB, as `rta pg query < report.sql` runs the statement in a file: its `--help` says `read from standard input when left out` beside the input that does, and `or asked for at a terminal` when it is a credential. Nothing else infers an input from a pipe. What every `Path` input accepts is `/dev/stdin`:

```bash
echo -n hello | rta fs hash /dev/stdin
kubectl get secret db -o jsonpath='{.data.password}' | base64 -d | rta kv set db-password --file /dev/stdin
```

The second line is the one that matters: it is how a credential another command prints reaches the store without ever being an argument in `ps` or in your shell history. A store locked with a passphrase asks for it at the terminal the pipeline was typed at, once the value has been read to its end. To type a value instead, run `rta kv set db-password` at a terminal: it asks for it with echo off. The http client takes its credential the same way: `--bearer-file` and `--basic-file` read a token or `user:password` from a file or from `/dev/stdin`, so `rta http get https://api.example.com/me --bearer-file /dev/stdin` keeps it out of `ps` and your history, and there is no environment variable for it on purpose, since one would follow every URL the client is asked for. The client refuses loopback and private addresses; `--local-network` lets one call at a terminal reach a service of your own there, never the addresses cloud metadata lives at, and an agent cannot ask for it.

`-` is neither. Where a value is read from the pipe when it is left out, a `-` given in its place is refused as `core.input.dash`, and `rta kv set db-password -` as `kv.set.dash`, with something piped or not, so the dash is never taken for the value. The name of a file is not the file either: `rta codec data values.yaml --to json` in a directory that holds a `values.yaml` is refused as `core.input.filename`, with `rta codec data --to json < values.yaml` as the hint, and `codec b64`, `codec hex`, `codec url` and every other input like them take the name as the text and say so on stderr. A path given as `-` is looked for as a file of that name, and when there is none the hint is that a pipe is `/dev/stdin`. `--out -`, on `kv get` and `cert pem`, is refused as well, since what is printed without `--out` is what goes down a pipe.

`--local-network` reaches `localhost`, `::1` and `127.0.0.1` alike, and a name with two addresses is tried on each until one answers. An address is written as its four numbers, with the flag or without: `127.1` or `012.0.0.5`, which programs read as different addresses, is refused. A URL written without a scheme is `https://`, except that with `--local-network` a host that is `localhost` or a loopback or private address is `http://` (port 443 keeps `https://`): `rta http get localhost:8080 --local-network`. A name that merely might be private, like `grafana.internal` or `app.localhost`, keeps `https://`, since the scheme is chosen before the name is looked up and a DNS server decides where such a name goes; write `http://` for it.

The `status` line of a response is graded by its class, in colour and as `status` in `-o json`: `ok` for a 2xx, `warn` for a 4xx, `fail` for a 5xx, and none for a redirect, so a tile on a health check is red when the service answers 503. The command still exits 0, since the request was answered.

`rta http watch` asks a list of addresses at once and says which of them answer:

```bash
rta config set plugins.http.watch.urls example.com https://shop.example.com/health
rta http watch
rta http watch --urls example.com --urls blog.example.com   # another list, for one call
```

Each address is one `GET`, `https://` when it names no scheme, and up to 50 are taken. `ok` is any answer below 500, so a site that answers 401 or redirects is up and the code says which; a 404, a 410 and a certificate that ends within `--warn-within` (30 days) are `WARN`; a 5xx, no answer within `--timeout`, a proxy on the way that asks for a sign-in and a certificate that does not verify are `down`. No redirect is followed and no body is read. The rows keep the order of the list, an address listed twice is asked once and has one row, and the command exits 1 when an address is down, with the whole table printed first, which is what a cron job reads. A `WARN` exits 0 unless `--fail-on warn` asks otherwise.

An address with a password in it is refused, since the list is a plain file: a site that asks for a sign-in answers 401, which is up. One on `localhost` or a private network is `refused` until `--local-network` is given, or `watch.local-network: true` stands beside the list in the configuration, which a tile and a cron job need. That key is read by `http.watch` alone and never for an agent, and it holds for every address `http.watch` is given at the terminal, with `--urls` and by a tile's own `urls` too, not only for the list beside it.

An address is drawn whole in the table and on the tile, but for the values in its query that rta knows to be secret, a `token` or a `sig`: one with a token in its path does not belong on a screen that stays open. `--urls` splits what it is given on commas, so a comma of an address is written `%2C` there.

A body that is a JSON object or array goes out as `Content-Type: application/json`, so `rta http post https://api.example.com/items --data '{"name":"x"}'` needs no header; a plain value, a form or a bare `42` is sent with no type claimed. Every request asks for `Accept: application/json, */*` and names itself `User-Agent: rta/<version>`. A `--header` of your own always wins, and an empty one (`--header 'User-Agent:'`) takes the default away; `--dry-run` shows the request as it would leave. `--data-file` reads the body from a file or from `/dev/stdin`, as the credential files above do, and like them an agent cannot name a path. curl's `--data @payload.json` and `--data @-` are refused at a terminal when they name a file or a pipe, and say to use `--data-file`, rather than sending the text `@payload.json`.

`rta http delete` removes what the URL names, so it is destructive and asks the way `rta note rm` does: at a terminal it shows the request on one line — `would send DELETE https://api.example.com/orders/7 with the bearer token in token.txt` — and asks before sending it, and a script says `--yes`. `rta http post` and `rta http put` change what the URL names and are sent without a question, as every write is.

### One part of a document

`--pick` has `codec data` write one part of what it read, and `--to text` writes a value with nothing around it, so what a manifest says about one thing comes out of it with no other tool:

```bash
kubectl get deploy web -o yaml | rta codec data --pick 'spec.template.spec.containers[*].image' --to text
```

What it takes is a path into the document: the keys on the way, joined by dots. `[0]` is a place in a list and `[-1]` its last item, `["app.kubernetes.io/name"]` a key with a dot in it, and `[*]` every item: what comes after it is asked of each, those that lack it are left out, and the answer is one list, also with a `[*]` inside a `[*]`. It may begin with `.` or `$`, and has no filters, functions or search at any depth. Quote it, since a shell reads brackets and quotes its own way. The documents of a YAML stream, the values of a file that has one JSON value a line and the rows of a CSV are items of a list, so `[0].kind` is the kind of the first of several manifests.

A path that names nothing is an error, `codec.data.nopath`, and never an empty answer: it says how far the path went and what is there instead, with the key that was likely meant. `--to text` takes a text, a number or a truth value, or a list of them, one a line. It refuses what a line cannot hold as it is, a mapping or a text with a control character in it, and `--to json` writes that.

`rta http get` takes the same path into the JSON it is answered with, so one value of a long answer needs no pipe, and an agent that is after one line of a page is not handed the page:

```bash
rta http get https://registry.npmjs.org/react --pick 'dist-tags.latest'
```

A text is written as it is, with no quotes around it, and anything else as JSON. Up to 4 MiB of an answer is read to pick from. Nothing is picked from an answer that is not a 2xx, since an error may have a key of the same name in it: that is `http.pick.status`, with what the server said, and the command exits `1`.

## Scripting notes

- **Be explicit about format.** `-o json` or `RTA_OUTPUT=json`.
- **Match error codes, not messages.**
- **`3` is not a failure.** It is a question you did not answer.
- **Pretty output is plain ASCII under a locale that does not name `UTF-8`.** `LC_ALL=C`, `LANG=C` or a Latin-1 charset, `TERM=linux` and `TERM=dumb` draw rules with `-`, bars with `#`, a cut value's ellipsis as `...` and tree branches with `|--`, whether the result goes to a screen or a log; `LC_ALL=C.UTF-8` brings the line-drawing characters back. Nothing set at all keeps them. The formats a program reads, `-o json`, `yaml`, `csv` and `md`, are the same everywhere.
- **A terminal whose locale is not UTF-8 is written nothing outside ASCII.** Such a terminal takes the bytes of a character one at a time, and some of them are controls to it, the one that opens a cursor movement among them, so an accented letter in a record can clear the screen under a question. Under `LC_ALL=C`, a Latin-1 charset or a name that says no charset, `en_US`, each character outside ASCII is spelled out as JSON spells it, `\u00db`, in an answer, a refusal, a question, a passphrase prompt and the TUI alike, a dash in rta's own words included. A pipe and a file get the bytes, and so does a terminal under `TERM=linux` or `TERM=dumb` whose locale is UTF-8 or not set. `LC_ALL=C.UTF-8` says that the terminal reads UTF-8.
- **Bare `rta` in a pipe, or on a `TERM=dumb` terminal, prints help** rather than opening the TUI, so a script never hangs on an invisible interface and a terminal that cannot move the cursor is never handed one.
- **`--no-color` is honoured**, and colour is already suppressed when stdout is not a terminal.
- **Colour follows the environment a call is about.** The palette is your `theme:` with the colours of the environment in force laid over it ([a palette per environment](./25-dashboard-and-theme.md#a-palette-per-environment)): the one named by `--profile`, else the one `rta use` switched on, and none for a call that leaves it with `--no-profile`. `--no-color`, `NO_COLOR` and a pipe suppress colour exactly as before, and `-o json` and the other machine formats carry none.
- **Pretty output takes `COLUMNS` when it is set**, over the terminal's own width and through a pipe too: `COLUMNS=100 rta doctor | less`. Without it a pipe gets every table at its natural width, which does not depend on whose window ran the command, a row to a line with a cell's own lines joined on it unless `--no-trunc` asked to keep them. With it a pipe is shaped as a terminal that wide would be, so a value too long for its column — a token, a hash — is cut there too, its ellipsis saying so; a script reads values from `-o json`, never from the pretty layout. A table whose plugin marked some columns as optional gives those up, the least wanted first, before it gives up the grid, and a muted line under it names what it left out and what brings it back: `2 columns hidden to fit: IP, QoS — --wide shows all`. A wider terminal only ever shows more of the same ranking, and a pipe without `COLUMNS` and every `-o` format other than the pretty one carry every column, unless `--columns`, above, names the ones you want. On a screen, a column with nothing in any row — every cell empty or `—` — is left out whatever the width, and named on the same line, marked as empty: `3 columns hidden to fit: Profile (empty), Section (empty), With (empty) — --wide shows all`. A pipe keeps it, so a column a script reads by position stays where it was.
- **Setup itself is scriptable.** `rta profile set` and `rta policy` state an environment and a ceiling from flags, `rta config set` writes a preference, and `rta dashboard add` puts a tile on the TUI's landing screen, all idempotent, so provisioning does not have to fall back to writing YAML by hand — see [Profiles](./41-profiles-in-depth.md#writing-one-from-a-script), [Your config file](./22-your-config-file.md) and [Dashboard and theme](./25-dashboard-and-theme.md#stating-the-dashboard-yourself).
- **Never pass a credential on a command line.** Store it (`rta kv set <entry>`, which asks for it at a terminal, `--file <path>`, or `--file /dev/stdin` from a pipe) and reference it: `--secret password=kv:<entry>`. For GitHub and GitLab there may be nothing to store: [`rta login`](./55-a-login-you-already-have.md) has your own calls act with the login `gh` or `glab` holds, asks before it does, and takes `--yes` from a script; `rta logout` takes it back. A value in argv is in `ps`, in your shell history, and in most CI logs. `rta profile set` refuses one rather than writing it. The passphrase of a key `rta keys add` or `rta keys restore` writes is asked for the same way: at a terminal, with no `--passphrase` (`--new-passphrase` for `restore`), they ask for it twice with echo off, an empty answer means none, and the receipt says which the key got. The flags are for a script with no terminal to ask at.

## Related

- [Recipes](../90-recipes/01-readme.md) — worked examples

## Next

[The TUI](./20-tui.md) — the same capabilities, interactively.
