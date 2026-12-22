# The TUI

```bash
rta
```

Bare `rta` on a terminal opens the interactive shell. In a pipe it prints help instead, so a script never hangs on an interface nobody can see, and so does a terminal that says `TERM=dumb`, which cannot redraw a screen in place.

It is the same capabilities as the CLI — the same declarations, the same safety classes, the same results. What changes is that you can browse them, fill inputs in a form, and see a table you can walk through.

## The landing dashboard

A search line across the top, and one tile per plugin that has something to show at a glance, in the order that matters on a first run: the machine (`sys`), what agents asked of it (`agent`) and the grants standing under it (`grant`), then the network, the secret store and the notebook. On a machine that has just been set up, at 80 columns by 24 rows, it looks like this, with your own machine's figures in the tiles:

```
 rta  dashboard  ↓ more
 ⌕ 21 plugins · 138 capabilities — press / to search
╭─ sys.overview ──────────────────────╮ ╭─ agent.overview ─────────────────────╮
│ status  ok                          │ │ status          ok                   │
│ disk    ok — 41% of 926.4 GiB       │ │ waiting on you  0                    │
│ mem     ok — 25.7/36.0 GiB          │ │ needs grant     0                    │
│ load    ok — 22%/core               │ │ connected now   none                 │
│ cpu     10.9% of 14 cores           │ │ last hour       0                    │
│ swap    20.9/22.0 GiB (95%)         │ │ last call       none yet             │
│ host    laptop.home · up 4d 19h     │ │                                      │
│                                     │ │                                      │
╰─────────────────────────────────────╯ ╰──────────────────────────────────────╯
╭─ grant.list ────────────────────────╮ ╭─ net.overview ───────────────────────╮
│ guard  off — any process running as │ │ status  ok                           │
│ you can issue a grant               │ │ route   via 192.168.1.254 on en0     │
│ (grant.guard.on)                    │ │ rx/tx   8.8 · 25.5 KiB/s             │
│                                     │ │ dns     192.168.1.99 (+5)            │
│ No grant is standing — agents reach │ │ hosts   5 custom                     │
│ only what needs none.               │ │ ip      192.168.1.20                 │
│ Allow one with: grant.allow         │ │                                      │
│ target=<capability> ttl=15m         │ │                                      │
╰─────────────────────────────────────╯ ╰──────────────────────────────────────╯
 ↑↓←→ select · enter details · f profiles · p plugins · t theme · [ ] move
 H hide · V/v view · + add tile · q quit · ctrl+k commands · ? help · …
```

The first tile holds the selection when the TUI opens, not the search line, which a selection would draw with the prompt glyph of a box that takes typing. Every key below is a command from there, as it is from any tile and from the line.

| Key | What it does |
| --- | --- |
| `/` | Search, from wherever the selection is. Once the box is open, letters are the query and `+` adds the highlighted match as a tile |
| `tab` `shift+tab` | Select the next tile, or the one before it, which from the first tile is the search bar |
| `home` `end` | Select the first tile or the last, from the search bar or from any tile — the header of a section where one opens or closes the dashboard, since a folded section holds no tile to rest on |
| `enter` | Open — on the search line, start the search — or fold and unfold a [section](./25-dashboard-and-theme.md#sections-group-tiles-and-fold-the-group), on its header (`space` does the same there) |
| `esc` | Back one screen: from a result to the form that sent it, open on what you typed but a credential, from a form to the search it was opened from, with its query, and from the search to the dashboard |
| `q` or `ctrl+c` | Quit |
| `?` | Every key the screen answers, aliases included — what the footer had no room for — in four groups: Act, Navigate, Open and Arrange. A group is never split across columns, so on a terminal with fewer rows than the list has lines it takes two, and where those are still too short it scrolls on `↑` `↓` or `j` `k`, `pgup` `pgdn` and `home` `end`, with how far down it is in the bottom border. While a call waits it lists `w`, which the line above the screen points at |
| `[` `]` | Move a tile — or the whole section, with its header selected |
| `H` | Hide a tile — or remove it, when it is one you added |
| `z` | Fold or unfold the section of the selected tile or header. For this session only — nothing is written |
| `Z` | Fold every section, or unfold them all when none is open |
| `V/v` | Draw the next screen of the dashboard with `V` and the one before with `v`: the screens the environment that is on [links](./25-dashboard-and-theme.md#views-a-screen-per-environment), in the order it lists them, and no others — or the default and then each view by name when it links none or none is on. Both go round at the ends, so `v` from the first screen draws the last, and either undoes the other. For this session only — nothing is written — and switching environment undoes it |
| `U` | Unlock the encrypted store for this sitting, and lock it again after asking: a masked box for the passphrase (the key's own, for a store locked to a passphrase-protected key) and one for how long to keep it open, from a minute to twelve hours; a passphrase the store refuses brings the form back with the box empty and the reason on the bar — the store asks once per sitting, below |
| `+` | Add a tile — on the dashboard it opens the catalogue; on a catalogue row or a search match it adds that one |
| `p` | Plugin inventory — where a hidden automatic tile comes back |
| `t` | Theme — a choice of whose palette (yours, or one profile's; the environment that is on is already chosen), then one box per colour with the palette it produces drawn above, and in yours a last box for `status`, how much of the green, amber and red that grades is drawn |
| `f` | Profiles — your configured environments, which one is on |
| `b` | Browse the whole catalogue |
| `ctrl+k` or `:` | The [command list](#the-command-list): every key the screen answers, the panes and every capability, in one box that typing narrows |
| `w` | The queue of calls parked for you, while one waits |
| `c` | Copy the selected tile's value, on a tile that offers one |
| `r` | Ask a tile that has stopped on a refused credential again, or run one that was left for its first pace (`not run yet`) — offered only on those |

The mouse wheel scrolls the tiles a row at a time. When the window leaves the selected tile the selection moves to the nearest row that is drawn, so `enter`, `H` and `[` `]` never act on a tile that is off the screen.

### Searching

`/` from anywhere, `enter` on the line, or a paste anywhere on the dashboard gives the keyboard to the search, and from then on a word typed into it — `password`, `dns`, `trust` — is a search over every capability in the catalogue, filtering as you type, and not a run of one-letter commands. A paste becomes the query without either key, with line breaks folded to spaces. `esc` gives the lines back to the tiles.

- **The open box suggests what to type**, `try: password · dns · trust · or an ID such as sys.cpu`, and shows the matches as you type: three on a short terminal, a fifth of the terminal's height on a tall one, up to ten. It says `1/57` in its border when there are more matches than it shows, so a match that is not on screen is a known thing and not a missing one.
- **A plugin you do not have is answered with how to get it.** A word that names a first-party plugin you have not installed — `pg`, `postgres`, `vault` — is answered under the line with the command that installs it, the sentence the command line gives for the same word. A plugin that is on this machine and is not running is answered the way the command line answers it: one waiting for approval is told to be approved with `rta plugin trust`, and one that failed to start is told that `rta plugin list` says why; neither is sent to an install that finds it already there. The answer keeps its line when other plugins' capabilities fill the list, so a whole ID such as `qdrant.collection.list` is not answered with the nearest names of other plugins alone.
- **A call is typed the way the hints write one.** `grant.allow target=net.dns scope=example.org agent=claude ttl=15m` finds `grant.allow`, and `enter` opens its form with those boxes filled, for you to read and send. A `<placeholder>` is left for the form to ask, an input the capability does not have is refused with the line kept, and a secret is never taken from the line, which shows what you type; the form asks for it masked.
- **A pane is answered with where it is.** The words for the two panes a first run needs — `plugin`, `install`, `profile`, `environment`, singular or plural — are answered with `esc`, then `p` or `f`, or the command that does the same from a shell, because plugins and profiles are panes and not capabilities.

### What a tile tells you

A tile is a glance, so it is drawn smaller than the page `enter` opens.

- **A table too wide for its box** becomes a line per row under its headings, laid out by the same code as a table on the command line, with a glance's rules. The first column that is not an id stays, or the one the plugin named as the row's title when it named one, and a column that says the same in every one of several rows, or nothing, is left off without a word. The rest are let in one at a time, each cut to the least it can be read in, in the reverse of the order a tile gives them up, so a wider box never shows fewer: the ones the plugin marked as optional go first, the least wanted first; then the ids; the mostly empty ones; the plain ones, from the last back; the figures; the ones that say when; and, last of all, the ones that grade themselves. The first column is held to half the line while they are let in, cut with an ellipsis where a word ends, and what is not prose is cut by what it is: a long path keeps its root, its first directory and its end, where the file's name is (`/Users/…/v2/session_test.go`), a URL loses its scheme and its query and keeps its host and the end of its path (`ci.example.invalid/…/48213?…`), and an id, a hash or any other word with no break in it is cut in the middle, so two that start alike still differ. A column that grades is cut the same way before it goes, to its first word — the verdict — and an ellipsis, still in its colour, so one host that did not answer does not take the grade of the others off the tile; and it is the one column that may take the first column's share of the line down to ten cells, so where the box cannot hold both a name and that grade, the name is the one that is cut. A long list is measured whole and only the rows the box shows are drawn, so a column that matters in the ninth row is kept for the first.
- **On a short terminal** each row of tiles is drawn at half the room under the search line and cut at `… enter for details`, so an 80x24 screen holds the machine, the agents, the grants and the network, and `enter` opens the rest of any of them. Where there is no room for even one clipped row, no tile is drawn and one muted line says `terminal too small, enlarge it to see tiles`, losing whole words from its end on a narrower terminal; the header's pointer to the rows off the screen, `↓ more`, gives up its word and then its arrow before the terminal can cut it through.
- **The page `enter` opens leads with what the tile says.** A tile is the compact answer and its page is the detailed one, and where the detailed page would open on something else — `sys.overview`'s opens on the host's name — the page opens with the compact answer under `SUMMARY`, then the breakdown: the tile says `warn — memory pressure`, and so does the top of its page. It is asked for again with the page, and again at each `r`, so the verdict and what is under it are one moment. A page that already opens with its own verdict, as `agent.overview`, `kv.overview`, `git.overview` and `net.overview` do, is drawn as it is, and so is the page of a capability the dashboard does not run on its own, whose compact answer is not free to ask for twice.
- **Nothing to say is not an error.** A tile with nothing to say from where you started rta is a muted sentence: `git.overview` outside a repository says so, and `enter` opens the error with its hint. An empty list that names one of its own keys — the note tile's `press a to add one` — says to select the tile first until it is selected, because the keys of a tile answer on the selection and nothing answers them before that.
- **The border is the grade of the whole answer**, the way a folded section's header is: amber when something in it is a warning; red when a status or usage cell is in the red, the run failed, or the page says its backend did not answer; the quiet grey otherwise — also when the row that says so is below the tile's cut. The selected tile keeps the primary colour, and on a terminal that shows no colour the words in the cells carry the grade. When calls are parked waiting for you, the `agent.overview` tile says `● N waiting` in its own border, in the warning colour.
- **An answer that is no longer current says so.** The TUI keeps each tile's last good answer for the session. When a run fails, or the answer is older than twice the tile's pace, the tile draws that answer dimmed, with no colour on it, and says when it was current in the right of its top border: `as of 14:02 · refresh failed` after a failure, `as of 14:02` when it is merely old, with the day when it is not today's, and in shorter words on a tile too narrow for them. A failure with no good answer before it is the error, as it always was. A connection that changes (the environment switched, a profile edited) takes the kept answer away, so one environment's numbers are never drawn under another's name. The failure still counts: the border stays red, and a folded section's header still says `● 1 bad`.
- **A slow tile waits for its pace.** A tile whose capability declares a pace of an hour or more (`eol.watch`, `pkg.overview`, `audit.deps`) is not run when the TUI opens, because each launch would run an [OSV](../95-reference/10-glossary.md#acronyms) lookup per dependency, a handshake per host and a kubectl audit at once. It is run when its first pace has elapsed or when you press `r` on it, which the footer offers, and until then it says `not run yet — r runs it` in the muted colour. A tile with a shorter pace runs at launch.
- **A refusal names where the tile's settings are stated.** A tile has no form, so where a run would say "the ca-file box", a tile names the place its value comes from: profile ohmlab's `ca-file` for the profile it runs against, the config's `plugins.pg.port` for the plugin's own section, the tile's `limit` for its entry's `with:`, and `RTA_PG_PASSWORD` for a credential nothing else states. A value a profile or the config states that the tile refuses is not offered a run of one to override it, since a tile has none; the refusal says where it is set.
- **A refused credential pauses the tile.** A tile whose credential is refused twice in a row stops running: `pg.auth.failed` or `pg.denied`, a cluster login that has expired (`tunnel.auth.failed`), any code ending in `.auth.failed` or `.denied` — and never a credential that is not there, a timeout or a refused connection, which a tile has to keep asking to say the service is back. Asked every few seconds, a wrong password is an account locked on a database that locks. The tile says `paused — credentials refused` with the refusal beside it, over a kept answer too, still counts as a bad tile in a folded section's header, and runs again when you press `r` on it or when the environment or profile it reads changes.
- **A tile says one fact per line.** A key/value tile keeps each value on the line of its key, or on the one line under it where the key leaves too little room beside it: a value wider than that is cut where a word ends, with an ellipsis, a long path or URL by its ends as a table's are, and an id or a hash in the middle. A value laid out over several lines, a masked one and a log position are drawn as they are.
- **The built-in tiles say a word where a page says a sentence.** `sys.overview`, `net.overview`, `agent.overview` and `kv.overview` open with a `status` row, `ok`, `warn — …` or `fail — …`, and where the terminal and the page `enter` opens say a sentence, the tile says a word: `disk` is `ok — 42% of 926.4 GiB` without the mount, `mem` is `warn — 28.1/36.0 GiB`, `load` drops its `(5 min)`, `net`'s throughput is keyed `rx/tx`, its resolvers and addresses are the first with `(+N)`, a row that could not be read says `could not be read` and leaves why to the page, `connected now` is `none`, `waiting on you` is `2 — w to answer` and `unlocks here` is `yes`. The `kv.overview` tile counts what the store holds when the environment can open it, and otherwise says `ok — locked` and `locked — U unlocks it here`, without the colour of trouble, and does not ask for what opens it: `U` unlocks the store for this session, and `enter` opens the page, whose sentences name the other ways. While the store is unlocked in this TUI the tile says so, without using the unlock, and `enter` shows the counts; the tile is re-run the moment the unlock starts or ends rather than at its own thirty-second pace, so it never disagrees with the header's `store unlocked` badge.
- **Two tiles are left off on purpose.** `gen.overview` and `fs.tree` qualify as tiles, but a table of freshly generated secrets is not a status and the working directory says nothing about the machine; each is one `rta dashboard add` away. An added `gen.overview` tile rolls its secrets when the TUI starts and when you press `r`, not on a timer, since a value that changes every few seconds cannot be read or copied before it is gone.

### Arranging tiles

Tiles are yours to arrange. `H` hides one you never look at, and `p` opens the inventory where it comes back; one panel of an entry that expanded into several connections is hidden by its own key, which the inventory has no row for, so it comes back with the `rta dashboard unhide <id> --profile <profile/instance>` line its note prints. On a tile you added, `H` removes the entry instead — the footer says `remove` there, and the note prints the `rta dashboard add` line that puts it back, in its section and its view as `rta dashboard rm` prints it; `+` on a catalogue row or a search match adds one the automatic set left out, asking which connection when the capability takes one.

A dashboard that groups its tiles draws each group under a header row, `▾ databases ──── 5 tiles · ok`, and a long one is where that earns its place: the panels of an entry that expanded into several connections are a group of their own, `pg · staging`, and the header says the worst thing its tiles say even when they are folded away. [Sections](./25-dashboard-and-theme.md#sections-group-tiles-and-fold-the-group) say how to state them.

The header is somewhere the selection rests, as a tile is: the arrows go to it, `enter`, `space`, `z` or a click on its line fold it or unfold it, and the arrows pass over the tiles of a folded section, which are not drawn. `z` and `Z` are on the bar only when the dashboard has a section, and on a dashboard that has none they are not keys at all. `[` `]` on a header move the section past whatever is beside it; on a tile of a section that holds others they move the tile among them, and at the end of the section they say so rather than do nothing — a tile does not change section by being moved, since the section is part of its entry. `H` on a header says so too, and writes nothing: it takes one tile down at a time, and a section is several that are taken down in different ways. A fold is not written, so it does not follow you into the next terminal; `collapsed:` in the config is how a section starts.

### Colour

In an answer, the values are what stands out. The label of a line, the label of a field and a table's headings are in the muted grey, the heading a table is sorted by stays in the primary colour, and a section of a page is named in the colour of a pane's name. A status is coloured on its verdict word alone: in `ok — 61% of 1.0 TB` the `ok` is green and the rest is the terminal's own colour, on a page, in a table and in a record alike. The verdict ends at the first line break, ` — `, ` · `, `, `, `: ` or ` (`, and a value with none of them is all verdict; the comma inside `answered, and refused` and `answered, and did not accept` is part of the verdict. Without colour nothing is lost: a label is told by where it is and a grade by its word. The primary colour is for where you are and what you can press (the selection, the keys, `rta` itself), and for what has to stand out in an answer without grading it: a bar, a tree's root, a code span, a link.

The selected tile is the one with the coloured border. On a terminal that shows no colour (`NO_COLOR`, `TERM=dumb`), or when you ask for none with `rta --no-color`, its border is drawn in heavy lines instead, so the selection never rests on colour alone. The idle search line has no border to colour: when it is the selection its `⌕` becomes a `❯`. The chosen answer of a yes/no box in a form is the same: its fill is the colour, so without colour it is drawn between brackets, `[ yes ]     no`.

What a key did is said in the footer, beside the keys: a green `✓` for something done, a red `✗` for something that did not happen, and a `→` for what to do next. A save the file refused is a `✗`, and its line leads with `not saved` and says the change holds for this session only; so are an approval that was turned down and a key with nothing to act on, such as `t` on a built-in plugin or `U` with no store. The mark carries the difference where colour does not show.

**Green, amber and red can be quieted.** `status: alerts` in the `theme:` block draws ok plain and keeps the amber and the red, and `status: off` draws none of the three, on a status word, a usage percentage, a tile's border and a folded header alike; the words, the numbers and the borders stay, and so does the grade a header counts. A tile with calls waiting on you keeps its amber border and its count under both, because that is a request and not a grade, and so do the [safety class](../95-reference/10-glossary.md#terms) of a call and the trust words of a plugin. [Quieting the colours that grade](./25-dashboard-and-theme.md#quieting-the-colours-that-grade) has the whole of it, and `t` ends on a box for it.

**The colours follow the environment that is on.** A profile can have a colour and a `theme:` of its own ([a palette per environment](./25-dashboard-and-theme.md#a-palette-per-environment)), and the TUI draws in them: `u` on the profiles pane repaints everything, a result on screen included, and `rta use` from another terminal, a deadline lapsing and an edit of the profile in force reach it on the next refresh. Switching off puts your own colours back.

The config file the dashboard and the colours are stated in is [Your config file](./22-your-config-file.md), and stating the whole dashboard there, with the colours it draws in, is on [Dashboard and theme](./25-dashboard-and-theme.md).

## The command list

`ctrl+k` opens one box over the screen holding everything you can do from it: what the row or the tile under the cursor can do, what the screen's own keys do, the panes — profiles, plugins, the theme, the catalogue, the store's lock and the dashboard itself — and every capability. `:` opens it too wherever letters are commands, and it is the way in where a terminal keeps `ctrl+k` for itself: a tmux binding on `C-k`, which vim-tmux-navigator installs, or VS Code's integrated terminal, whose own chords start on it. In a box `:` is a letter of what you type, and `ctrl+k` no longer deletes to the end of the line there; `ctrl+u` and `ctrl+w` still delete backwards.

```
╭─ commands ─────────────────── row 3 · notifications-dispatcher · 1 of 6 ─╮
│ › roll▏                                                                  │
│                                                                          │
│ ▸ roll back ⚠             → relay.deploy.rollback, th…      x  row       │
│   relay.deploy.rollback ⚠ Put the previous release of…         catalogue │
│   relay.rollout.pause ✎   Hold a rollout at the step …         catalogue │
│   relay.rollout.status    Where a rollout is, step by…         catalogue │
│   pause ✎                 → relay.rollout.pause, this…      p  row       │
│   status                  → relay.rollout.status, thi…      s  row       │
╰──────────────────────────────────────────────────────────────────────────╯
```

Typing narrows it by words, the rule the search uses, so `roll` finds a capability with a segment that starts with it, and a query of four letters or more that finds nothing is answered with what it most likely misspells, under a line that says so. Each entry shows the key that does the same from the screen, so the list teaches the screen rather than standing in for it, and typing a key's own character puts its entry first: `ctrl+k`, `x`, `enter` is `x`. A pane's key drawn muted is the dashboard's, where it works. A call typed the way the search's hints write one, `note.add title=standup`, finds the capability and opens its form with those boxes filled, and a secret is never taken from the line.

`enter` runs the highlighted entry exactly as its key would, through the same form, confirmation, armed answer and guard. Nothing runs on opening the list, on a click, which only moves the highlight, or on the wheel, and a click outside the box closes it. A capability picked from the list opens fresh, with every input, wherever the page under the list was aimed, and `esc` from it goes to the dashboard, or to the catalogue when the list was opened there. The list is what the screen was when it opened: if the screen changed under it — a refresh took the row away, the selection moved, a plugin's digest changed — `enter` runs nothing and says `the screen changed under the list — nothing ran`.

Over a form, the theme editor, a picker or a confirmation it holds that screen's own keys, the ones the bar has no room for included, so leaving still goes through `esc` and its question. It is not offered over a question, an armed answer or an armed delete, or while a call runs, where any other key cancels or waits and `ctrl+k` is one of them.

| Key | What it does |
| --- | --- |
| typing | Narrows the list; a paste goes onto the query as one line |
| `↑` `↓`, `ctrl+p` `ctrl+n`, `tab` `shift+tab` | Move the highlight |
| `pgup` `pgdn`, `home` `end` | A page, the first entry or the last |
| `enter` | Run the highlighted entry |
| `esc` or `ctrl+k` | Close it and run nothing — `backspace` on an empty query does the same |
| `ctrl+w`, `ctrl+u` | Delete a word, clear the query |
| `ctrl+c` | Quit, asking first over a form with something typed in it |

## Asking first

A key that costs something to undo asks before it acts, in a box over the dimmed screen, above the key bar that names its keys: a title that is the question, a sentence saying what will happen, and two buttons named for what they do. `U` on an unlocked store is the first, `Lock the store?`, and `esc` or `ctrl+c` on a form where something differs from what it opened with is the second, `Discard what you typed?`; the answer is `enter` on the focused button, `y` for the first button, `n` or `esc` to cancel, `tab` or the arrows to move the focus, or a click on a button. While the box is up nothing underneath hears a key, a scroll or a paste, and a stray key does not dismiss it; `ctrl+c` still quits. The focus starts on the answer that loses nothing: the lock itself, since locking is the direction that narrows what is open and a reflex `enter` should land there, and `Keep editing` on the form's question, since discarding is not. No setting turns the question off. The questions are few and each costs something, and a setting that removed a consent step would be writable by anything running as you.

## Answering agents

A call parked for you shows on every screen: one line above it, `● 1 call waiting — w to answer`, naming the call when there is exactly one, for as long as it waits and until it is answered or runs out. The line takes a row from the screen below it while it is there, and none on a terminal too short to spare one. `w` opens the queue from the dashboard, with or without a tile selected and from the search bar too — where it is the one letter that is a command while a call waits — and from any screen whose letters are commands; over a form or a filter box the line says `esc, then w`. The queue is read every two seconds, whichever screen is up.

A call whose answer is a stored value, `kv.get` the first of them, says so wherever it is named: `claude asks kv.get app/db-password — reveals the stored value` on the line above the screen and in the confirmation of `a`, and a `Reveals` column beside `Safety` in the queue, which keeps the class every gate reads, `write`. It is read from this machine's catalogue, not from the call. The queue's `Would Do` is what a call's dry run said it would do, and empty for a call with no preview; `enter` opens every argument. `e` is not offered on the queue, whose only inputs would aim it at another server, nor on any result whose inputs all do; `agent.pending server=lab` typed in the search bar opens the form for a remote server's queue, and `e` on that queue changes the server.

The agent tile says the same, and opens the queue and the record. From it, and from the queue:

| Key | What it does |
| --- | --- |
| `w` | The queue of parked calls |
| `g` | The record of what agents did, at once with its defaults — `e` on it changes the filters |
| `enter` | Everything about the call under the cursor, including what it would do |
| `a` | Approve it once — the footer names the call and what it would do, and `enter` approves exactly that call |
| `A` | Approve it and keep allowing it for a while, or as a role — the `ttl` and `role` form, for the same call |
| `d` | Deny it — one key, no form |
| `L` | Lock the agent that asked, its name already filled in from the row and named in the form's title (`lock agent claude`), and in the footer once it is done (`locked agent claude`); from the agent tile, the agent that is connected when there is only one |

`a` stops for a confirmation because granting access is the direction that cannot be taken back once a secret has been read, and what it stops on is the call itself, in one line, rather than a form that never said which call it was about. Any key but `enter` and `A` cancels it and says the call is still waiting. The line holds the call that was named when `a` was pressed, so the queue refreshing under the cursor cannot change which one `enter` approves. The form asks for the guard's passphrase only when the grant guard is on. Both answers leave a receipt in the footer that names the call, `approved claude's note.rm 3 once` or `denied claude's note.rm 3`, because the row leaves the queue as soon as it is answered.

The grant [roster](../95-reference/10-glossary.md#terms) answers the same way. Open it from its tile — the key on the tile opens the list, with a row to stand on, and says so — and:

| Key | What it does |
| --- | --- |
| `x` | Revoke the grant under the cursor, at once, and only that grant: a row that does not name exactly one grant opens the form instead |
| `X` | Revoke every grant, behind the dry run that says how many — `enter` on it is the consent |
| `n` | Renew the grant under the cursor — a form |

`grant list --detail` answers `x` and `n` on the rows of its `granted` table as the roster does; on a row of what an agent reaches with no grant, they say which list they act on and do nothing.

On the lock list `x` lifts the lock under the cursor. The queue refreshes itself every few seconds while it is on screen, so a call that parks while you are reading appears, and one that expires leaves. A form opened from one of these screens asks only about this machine: the `--server` box that aims the same command at a remote queue, and the operator passphrase that signs it, are offered when you type the command's name, not when you act on a row.

## The catalogue

Every capability as a table grouped by plugin — one row each, with its ID, its [safety class](../95-reference/10-glossary.md#terms) and its summary. The filter stays live, every pane is bounded by the terminal and scrolls inside it, and the mouse wheel works. `enter` runs the row; `+` puts it on the dashboard. `pgup` and `pgdn` move a page and `home` and `end` go to the first row and the last. Once a filter is applied the header says `filter: pass · 9 of 131`, and `esc` clears it before a second `esc` goes back.

The permission column says what an AI agent needs for the row, after its safety class — `reveal` for one that hands back a value another view masks, `kv.get` among them, which every gate treats as a write and which changes nothing: nothing more than the class (`read`) is a capability an agent can call at once, `agents need grant` is one it can call only once you have issued a grant, and `not for agents` is one it can never call — yours alone. The plugins that are all of the last kind (`agent`, `grant`, `lock`, `operator`, `pkg`) come after the others, so the first page is what you or an agent can run.

The list cuts a summary to what the ID and the permission leave it, which is seventeen cells at 80 columns, so the row under the cursor is said in full on the line above the bar: its whole summary, and after it what an agent needs, as a sentence (`read · an agent can call it at once`, `write · an agent needs a grant you issue first`, `write · never for an agent — yours alone`) when the whole of it fits, in the column's own words when only those do, and not at all when neither does — the column beside the row says it. A terminal too short to leave the list twelve rows with the line takes the line away rather than a row of the list.

`/` opens the filter, and while its box has the keyboard `q`, `/` and `+` are letters of the query: `enter` applies it, `esc` clears it and `ctrl+c` quits. It finds what every word of the query names in its ID, its title (the short name a capability gives what it shows, such as `System` for `sys.overview`), its keywords or its summary, best first, and an ID's own words come before a title's or a sentence's: `gen` leads with the `gen` capabilities, `ports` leads with `net.port` and not with the command whose summary says "exports", and `hosts list` finds `net.hosts.list`. A query of four letters or more that finds nothing is offered what it most likely misspells, so `cpuu` shows `sys.cpu`. It is the dashboard search's rule, which is also the rule `rta explain` and an unknown command's hint use.

## Running something

`enter` on a read that needs nothing runs it at once with its defaults — `sys.cpu`, `gen.password`, `time.at` — from a search match, a catalogue row, a tile's action key or an action key on a result, and `e` on the result opens the inputs when you want to change one. That is every read with nothing left to ask once the row or tile it was reached from has said what it knows, except one holding a credential nothing has supplied yet: the `kv` unlock, for one, still asks, because a run without it would only come back refused. It asks only when the store needs it: a store locked to a key that needs no passphrase, or one whose passphrase is in `RTA_KV_PASSPHRASE`, opens without it, so `kv.list` runs at once as `rta kv list` does. A passphrase that only signs a request to another server is not that — `grant.list` runs, and asks for its operator passphrase when you give it a `server`. A write opens its form, because the values are the consent, and a destructive capability goes through its dry run.

A capability with a required input, or a write, opens a form built from its declaration:

- Fields that declare `Options` become a picker. `/` filters it, and `esc` clears the filter before it cancels the form, so what you typed in the boxes above is not lost to a filter you were done with. Every other picker does the same — which connection a tile added with `+` runs against, which value `c` copies, whose palette `t` edits: the first `esc` clears a filter in force and the next one closes the picker, and the key bar says which it is about to do.
- A box that must be answered says so on its title line, `url · required`, in words that show on a terminal with no colour. Under the title is the field's own help, and after it a word for the shape only where the shape narrows what the box takes: `int`, `duration`, `path`, `secret`, `list, comma-separated`, `multi-line`.
- The form's head says on the right what class of call it is when it is above a read, `write` or `destructive`, and where the cursor is among the boxes, `3 of 10`. A form of one box has no length to give, and a read says no class.
- The call's own inputs come first. The connection your config states — a host, a port, a database, how to verify the server, and the credential the environment supplies — comes after them in blocks, so a database's schema and limit are not eleven boxes down from where the form opens. Each block is named on one row, the first row of its first box, so the name is on screen when the cursor enters the block: `network` for where the service is, `tls` for how it is verified, `credentials` for who is asking, `target` for what is picked inside it, or a name the plugin gave its own. A form of nothing but connection is blocked the same way, and a limit or a prefix that your config gives a default is the call's own and stays where it was. The cursor starts on the first box that has to be answered and holds nothing (`path` on `vault.kv.get`, not the optional `mount` declared before it), and on the first box when there is none.
- A box no value fills shows the value a capability's first example gives it, `e.g. Go, macOS`, muted and led by those words so it still reads as an example with no colour. It is a placeholder and never an answer: `enter` on it submits nothing for the box, and a required box is still refused as empty.
- A box that shows a default takes the first character you type as the answer in place of it, so a timeout showing `5` becomes `9` and not `59`, and `now` becomes the zone you typed and not `nowEurope/Paris`. Any other key edits what is there — backspace, an arrow, `home`, `end`, a paste — and a box you have touched is an ordinary box. Only a default is replaced: a value from the run `e` reopened, or from the record being edited, is yours to edit. A box left showing its default still answers nothing, so the call takes the default from where it belongs.
- Fields that declare `Suggest` complete from what exists on your machine — your tags, your keys, your hosts file.
- A list the plugin reads from the service itself — the buckets of an account, the namespaces of a cluster — is not completed as you type. `tab` on a box with nothing left to accept asks the service once, with the values the run would get, and the answer is what completes from there; a name the service lists more than once is offered once. On a comma list it asks about the item after the last comma and leaves out the items the box already lists, so after `backups, ` a `tab` offers the other buckets and takes one in place of the item; an environment that fences the list offers only the names it reaches. The press is held to that fence the way a run is: when another box holds a value the environment does not reach, a fenced box is left blank, or a switch reads past a fenced box — the one being completed included — nothing is asked of the service, the line under the form names the box, and the next `tab` moves on. The box being completed is held by what it holds as well: when the text in it, or the item after the last comma of a list, is not the start of any name the environment reaches, nothing is asked either, since a plugin may list under what you typed and the answer can only be filtered once it was read — `sh` can still become `shop`, `payroll` cannot. An empty box, and a box the environment does not fence, are never held by their text. When the service has no answer for a fenced box — it lists none, or the credential cannot list them cluster-wide — the press offers the environment's own names for it, narrowed to what is typed, and the line says they are the profile's and that the service gave no answer; when it lists names but none the environment reaches, the line says that instead, and does not name them.
- `Path` fields complete directory by directory as you type.
- `ctrl+e` opens `$EDITOR` on a long body.
- A capability that edits a record, `kv.set` or `note.edit`, asks in two pages: which record, then its contents, seeded with what it holds. The second page names the record in its head, `key mykey`, and on the first the fast key says `next`, since it only moves on to the second.
- `enter` moves to the next field, and on the last one does what finishing the form does, which the footer says in its place: `enter run` for a call, `enter preview` for a destructive one, which shows what it would do before anything happens, and `enter save` for an editor. On a box that has to be answered, once it and every other such box holds an answer, `enter` finishes the form from there, and the footer says `enter run` before you press it: a form whose one required box is the first it asks is one box and one key. `enter` on a box the form does not need still moves on, so pressing it down a form to read what it asks never runs anything before the last box.
- A refusal leads the footer and is wrapped across its two rows, the hints giving way to it lowest first and how to leave last. One too long for the width loses its middle, marked `…`, and keeps its end, which is where it says what to do about it; a message short enough to fit in half the room, the words before the first dash, is kept whole, and the cut falls in the hint after it.
- A call the form sent that is refused over one of its boxes — a number outside its range, a record that is not there, a passphrase the store does not take, a value outside what the environment reaches — opens the form again on that box with the reason on the bar, rather than a page: every answer is back in its box but a credential's, which is asked again, so a credential typed for one call is never sent with one edited to go elsewhere. On a form that asks in two, it is the step that holds the box. `esc` asks `Discard what you typed?` when something is back in the boxes. A refusal that is about no one box, a connection that failed or two boxes that conflict, is a page as before.
- `esc` cancels the form and `ctrl+c` quits, and where something differs from what the form opened with, typed or chosen and not put back, each asks `Discard what you typed?` first; from the question `ctrl+c` quits. A form nobody touched closes at once, and so does one whose only change is the environment picker, which is a choice of where the call goes and not something typed. A form `e` opened from a result goes back to the result when discarded. On the second step of a form that asks in two — the record first, then what it holds, as `note.edit` and `kv.set` ask — `esc` goes back to the first step with its answer in its box, asking `Discard what you typed?` first when something was typed on the second; a secret answered on the first step is asked again.
- `ctrl+s` accepts every remaining field at its current value, for a form whose defaults are already right, and is the one the footer names: it is the one every terminal can send. `shift+enter` does the same where the terminal reports it, and `alt+enter` where Option is set to act as Meta.

### Which environment the run goes to

A capability a profile can fill opens with the environment picker first, defaulted to whatever is switched on. Under an environment that reaches its service through a forward, the host and port boxes show the forward's own coordinate — `kube:homelab/databases/svc/postgres` in the host box, `5432` in the port box — and the picker's help line says the same: `runs through the kube forward to homelab/databases/svc/postgres:5432, which fills host, port`. Leave them and the forward answers per call. Type over one and the run connects directly to what you typed, without opening the forward — the way out of a coordinate that is wrong without leaving the form to fix the profile first. It is first because it changes what every other answer means — a host typed under one environment is not the same value under another — and moving it rebuilds the form on the environment it now names, rather than leaving one environment's values on screen under another one's name.

**The list is the environment that is switched on.** With one on (`rta use`), the picker lists the base configuration, that environment's connections, the entry that states one for the session, and last `— other environments (4) —`, the number of connections of other environments that choosing it would add. A screenful of production targets while you are working in the homelab is one keystroke from the wrong one, so they wait behind the entry. `enter` on it builds the same form again with every environment listed, the one that is on first and the rest in their own order, the cursor on the first connection of another environment and what you typed kept; the list then ends with `— only homelab —`, which goes back. The entries ask when you choose them, with `enter` or `tab`, and the cursor passing over them on the way down asks nothing. The choice is held until the TUI quits, like a connection stated for the session, and it is one switch for every form: the next form opens as wide as this one is. Nothing is written. With no environment switched on there is nothing to narrow to, and the picker lists every environment as it always did. A choice made earlier is not hidden: a form opened from a result, by `e` or from one of its rows, opens on the connection that run went through, a tile's pinned connection included, and when that is another environment's it expands the list for itself and leaves the switch where it was.

**This is a display and not a boundary.** It keeps the wrong environment out of reach of a reflex and nothing else. A grant is for the profile it names, what an agent may reach is held to the environment that is switched on by the code that runs the call, and neither reads what a picker lists; the other environments are one entry away on purpose, and the profiles pane (`f`) lists all of them.

Boxes that environment fills open showing its values, and you can still type over them. A credential is the exception: it opens empty, because seeding a masked box paints your passphrase's length in dots. So the box says where the value comes from instead:

```
password
password for the role — staging fills it from kv:staging-db-password (secret)
>
```

**The reference, never the value.** `kv:staging-db-password` is the name of an entry — something you wrote, in a file you can read — and naming it answers the question an empty masked box could not: whether you have to type this at all. An exported `RTA_PROFILE_STAGING_PASSWORD` is named the same way, and named as the winner, because that is the one the run will actually use. A box under an environment that supplies nothing says nothing, and you type it.

**The store asks once per sitting.** When a profile's `kv:` reference points at a store that needs a passphrase, its tiles fail at every tick with a hint to press `U`. `U` opens a masked box for the passphrase — the store's, or for a store locked to an SSH key that has a passphrase of its own, that key's, which `ssh-agent` cannot supply — and one for how long to keep the store open (an hour unless you say otherwise, from a minute to twelve hours; shorter is safer). A wrong passphrase is refused and not kept. Answering returns you to the dashboard with the failing tiles run again at once, and the header reads `◐ store unlocked · 59m` while it holds. `U` again asks `Lock the store?` and, on `Lock store`, forgets the passphrase on the spot (this is not `rta lock`, which freezes an agent, and it does not touch the grant guard or a server an agent started); it locks itself when the time is up. The deadline is fixed: tiles reading a credential every few seconds do not extend it, and only a kv action you run yourself moves it by the length you chose. A passphrase store unlocked from the form of a kv action works the same way, for fifteen minutes past its last use. It lives in this process's memory and nowhere else: no file, no environment variable, nothing a plugin or an agent started from here inherits, and closing the TUI ends it. Nothing in an [MCP](../95-reference/10-glossary.md#acronyms) server or a CLI command can start one, so an agent cannot unlock the store for itself. A wrong passphrase ends it, and so does a rekey. What it never covers is the reveal itself: `v` and `c` still open the unlock form, because the unlock is what makes showing a secret a deliberate act rather than a slip on a list.

### A connection for the session

A capability with an address a forward can fill lists `— ad hoc connection… —` after the environments, and it is there with no environment configured at all, since that is when it is wanted. With nothing else to pick the cursor starts on the first box that has to be answered, as it does in every form, and the picker is one `shift+tab` away, listed, which the footer says as `⇧tab environment` on every box below it; with an environment configured the picker is the question and the cursor starts on it. Choosing the entry means pressing `enter` on it, and the cursor passing over it on the way to another entry asks nothing. Choosing it asks for what `--kube` and `--secret` state on the command line ([Reaching private services](./42-reaching-private-services.md#once-without-writing-a-profile)): the coordinate of a Service or Pod, `context/namespace/kind/name:port`, and for each credential the plugin declares a reference to it — `kube:<secret>/<key>` from a Secret in the coordinate's namespace, or `kv:<entry>` from the local store. `tab` completes the coordinate a segment at a time from the cluster, as it does in a profile, and a `kube:` reference from the Secrets of the namespace the coordinate names; listing a Secret's keys reads the Secret, so it happens on the key press and never while typing. The credential box takes a reference and never the value: a value typed there is refused where it is typed, and the refusal does not repeat it.

The run form then comes back on the connection, named `ad hoc · through staging/databases/svc/postgres:5432` in the picker, with the host and port boxes showing the forward and the credential box saying `ad hoc fills it from kube:postgres-app/password`. The result says where the call went, beside the time — and when a box typed over the coordinate sent the call straight to what was typed, it says `direct, no forward` and not `through`. The connection is held until the TUI quits, **for the plugin it was stated for**, and offered by the picker of every capability of that plugin that can take it: a coordinate names one Service and a Service speaks one plugin's protocol, so a Postgres connection is never offered to a Redis form that happens to have a password too. The replication, the activity and a table are one statement and not three. Choosing the entry again edits it; replacing it keeps the pages that named the old one working on the new. `esc` on the form goes back to the run form, on the environment it was on, and emptying every box and pressing enter drops the connection. Nothing is written: not to the config file, not to a profile, not to the store, and nothing outlives the TUI. `rta profile set` keeps one that turns out to be worth keeping.

**A person's act, and nobody else's.** The connection exists here and as flags on the command line, and on no [MCP](../95-reference/10-glossary.md#acronyms) tool, so an agent cannot name a cluster, a Service or a Secret: over MCP a connection is a profile, named by something a person consented to. It reads no `RTA_PROFILE_*` variable, since a variable exported for a profile called `ad-hoc` would otherwise spell the same name and reach a call aimed somewhere else. What it does not ask about is the rest of the connection — a user, a database — which are the run form's own boxes, as they are the capability's own flags on the command line, and a credential that is not a Secret input, which `--secret` on the command line can still map.

### Tab means one thing on every field

**Take me forward.** What that is depends only on what the box under the cursor can still be completed to, never on which field it is:

| What the box holds | What tab does |
| --- | --- |
| something an offer extends | takes the offer, and stays — so a path, a cluster coordinate or a comma list is walked a segment at a time, exactly as in a shell |
| nothing yet | says what is on offer, because there is no ghost to accept until something is typed |
| everything there was to complete | moves to the next field |

`shift+tab` is the previous field and `enter` is the next one, whatever the box holds; below a run form's environment picker, where `↑` is the box's own, `shift+tab` is the way up to it, and the footer says `⇧tab environment`. A field that completes says so under itself, because the footer speaks for the screen rather than for the box under the cursor.

`↓` and `↑` browse the offer from an empty box: down puts the first candidate in the box, the next down its neighbour, up walks the other way, and both wrap. Type over what was placed and the box is yours again — the arrows then cycle the matches of what you typed, which is what they always did once a letter was in. A comma list is browsed one item at a time, from where an item begins: after `recipe, ` the arrows walk the candidates for the next item, leaving out the ones the box already lists.

**A list box reads what the list flag reads.** Its elements are separated by commas, and the space around each is dropped, so `recipe, italian` is two tags. An element holding a comma, a double quote or space at an end goes in double quotes, a quote inside it written twice — `"a,b", " padded", "say ""hi"""` — and a box that opens holding a list, a note's tags or a declared default, writes it the same way, so leaving it untouched gives back the list it showed. A quote left open is refused in the footer as you type.

**A masked box is what you typed.** A secret or a passphrase keeps a space at either end, as `rta kv set`, the passphrase prompt and an agent's call keep it, so a value set here is the value set there, and a passphrase chosen at the prompt with a space in it unlocks the store from `U`. A line pasted with its own newline, copied from a terminal or a file, is the line without it, as the prompt reads it; a line break inside a paste becomes a space, since a box holds one line. Every other box drops the space around its value, and a box holding nothing but space answers nothing.

A destructive capability never runs from its form. What opens instead is its own dry run — what the call would do with the values you gave, the same preview an operator sees on a [parked agent call](../30-boundary/35-roles-consent-and-the-guard.md#live-consent-when-you-would-rather-be-asked) — and `enter` on that screen is the consent. `e` reopens the inputs, `esc` runs nothing. A plugin from outside the binary gets no dry run before you confirm, because rta does not run a plugin's own claim about itself before anyone has said yes; its screen shows the inputs the call will run with, and says so.

## Working with results

| Key | What it does |
| --- | --- |
| `enter` | Open the row: its own page where the list has one, the inspector otherwise |
| `space` | Open the row in the [inspector](#reading-a-row-whole), every field of it whole, and close it again |
| `tab` or `shift+tab` | With the inspector beside the list: move into its fields, and back to the list |
| `←→` | In the inspector: the previous row and the next one, where `↑↓` go from field to field |
| `e` | Edit inputs and run again, starting on the box an error names when it names one; `esc` on that form comes back to this result, an error included |
| `r` | Re-run: refresh a read, retry a failure. A write that succeeded is run again only when it is idempotent, and a destructive call that succeeded never is: `e` does it again, through its question |
| `y` | Copy as JSON what the result shows: its rows in the order they are drawn, every value whole and a masked one masked. With columns turned off (`C`), only the others go, and the footer says how much: `copied 64 rows, 5 of 8 columns as JSON`. A column hidden only because the pane is narrow is copied. With the keys in the inspector it asks which part of the row: the record as JSON, or one field, with the exact figure or time under each rounded one |
| `c` | With the keys in the inspector: copy the field under the cursor as the list returned it, whole, with its line breaks and none of the wrapping it is drawn with. A masked field is refused. Where the list has a `c` of its own, such as `kv list`'s, which copies the secret, that is what it does in the inspector too, and `y` has the fields |
| `M` | More rows: a table cut at its limit (`15 of 425 rows`) is run again with twice the rows, up to the limit's own maximum. Offered only when the table was cut and the capability takes a limit |
| `S` | Sort the table, from a menu of every column one way and the other, the way you want it first leading: largest, longest, newest or worst first, names from A. A size, a time or a count sorts by what it is rather than by how it is written, a status by how bad it is, and a name the way you read it, so `pod-2` comes before `pod-10`; what nobody measured goes last either way. The column the table is sorted by carries an arrow on its heading, `↑` for ascending and `↓` for descending, and is never the one a narrow screen gives up. The cursor stays on its row, the order stays through a refresh, and `as returned` puts it back. On a page that holds several tables, such as `fs usage --detail`, the columns of the table the cursor is in are offered, under its title, and that table is sorted alone. On a page of a longer list only the rows shown are sorted, and the line above says so. A masked column is not offered |
| `C` | Columns: a menu of the columns of the table the cursor is in, in its order. The columns drawn are ticked, and one the pane had no room for is unticked with `hidden to fit` beside it. Tick a column that is not drawn and it is drawn whatever the width, the table drawn as one record per row if it must be; untick one and it is turned off. What you leave as it was stays as the width draws it, so `enter` on the menu as it opened changes nothing, turning a column off only makes room for the others, and a wider pane still draws what a narrow one hid. The line above says how many are off, `2 columns off`, and a table that leaves columns off for the width says so under it, `2 columns hidden to fit: Image, Config — space shows the row whole`, or `— C picks columns` once the inspector is beside it. What you asked for and turned off is what is kept, so a column the answer adds later, as a toggle that asks for more does, is drawn as any other; the choice stays through a refresh, a re-run and `esc` back to the list, and unticking every column draws the table as returned. A row's keys still read every column, the ones turned off included. It is the TUI's `--columns`. Offered on a table of three columns or more |
| `W` | Wrap: a table is drawn a row to a line, and a value too long for its column is cut by what it is, a path keeping its file name and a URL its host, with `…` where the cut was. `W` lets those values wrap inside their columns instead, every line of a cell kept, and `W` again cuts them back; the footer reads `W ✓ wrap` while it is on. It holds for every result until you quit and is never saved, and it is the TUI's `--no-trunc`. Offered only on a result that holds a table |
| `d` | Delete |
| `pgup/pgdn` | A page up or down an answer taller than the pane: `f` pages down and `b` up, and `space` pages down an answer that has no row to open, such as a text or a tree. In the inspector, a page of the record. On a list the cursor goes with the page, and with the mouse wheel, so the row an action acts on is the one on screen. Past the list's first or last row, the page above or below it turns as any other; an action pressed with its row off screen brings the row back, and the next press acts |
| `ctrl+u` or `ctrl+d` | Half a page up or down, as `u` and `d` do where the view has no key of its own on them |
| `home` or `end` | The top of the answer and the bottom — on a list, the first row and the last, with the cursor, and in the inspector the first field and the last |
| `esc` | Stop a run that is still going; on a result, close the inspector, and then go back |
| `q` or `ctrl+c` | Quit |
| `ctrl+k` or `:` | The [command list](#the-command-list): every key this result answers, the row's actions with the row they act on, the panes and every capability |
| `?` | Every key the screen answers, in its groups and scrolling where the terminal is short — on any screen where a key is a command rather than text |

An answer taller than the pane says how far down it is in the top border, beside the time: `0%` at the top, `100%` at the bottom, and nothing at all when it fits. The footer teaches `pgup/pgdn page` only then, and `?` lists the rest.

Every table has a cursor, whether its plugin declared a key on its rows or not: `sys ps` and `git log` are walked as the notebook is, and a page of several tables, such as `fs usage --detail`, is walked through all of them in the order it draws them. `↑` and `↓` move the cursor a row; on a list's first row `↑`, and on its last `↓`, scroll the pane a line instead, so what is written above or below a short list is one key away and the cursor stays where it is. A new answer opens on its first row, or its last for a log; a re-run, a refresh and `esc` back to a list keep the row the cursor was on. That row is found again by its id where its table has one, else by its name, else by its place, so a refresh that sorts a new row above it leaves the cursor where it was. When a refresh no longer lists the row, the cursor goes to the row now in its place, and the footer, or the inspector where it is open, says so in the warning colour, `dep_03 left the list on refresh; this is the row now in its place`, until the cursor moves: the next key acts on the row under the cursor, and that is no longer the one you chose. After an action that answers in the footer, a row it took away is not said to have left: the footer says what the action did instead.

A list the cursor walks is drawn two cells in from the pane's edge, and the row under the cursor carries a `▸` there and a faint band across the pane, so the selection never rests on colour alone and no row moves when the cursor comes to it. A table keeps its headings at the top of the pane while its rows scroll under them, so a page down never opens on a column of figures with nothing to say which column it is; a page is the rows under the headings, so none is skipped. A list stays one line per row however narrow the pane: the columns that do not fit are left off and named under it, and `space` [shows a row whole](#reading-a-row-whole). Only when you tick more columns in `C` than the pane has room for is it drawn as one record per row; the selected record is then brought into view from its name, and one taller than the pane keeps its name at the top while its fields scroll. A page with one row, and what a destructive call would do, are drawn with every field.

A log — `agent log`, or any table that declares its newest row last — opens on that row, scrolled to the end, so what just happened is under the cursor and the past is a key up.

Views are actionable rather than static, and what a view offers is the plugin's own declaration rather than a list the TUI keeps: each capability says which keys its result answers, what they open and what they read off the row, and `rta explain <capability>` prints the same. In the notebook, `t` turns a note into a to-do or back, `d` checks one off and `x` removes; on the consent queue, `L` opens the lock form beside the call that made you want it, and on the lock list `x` lifts the lock under the cursor — from the list *and* from a record's own page, refreshing as it goes. A third-party plugin's list gets exactly the same treatment for exactly the same declaration. On a page of several lists, up and down cross from the last row of one list to the first of the next, only that list's row is highlighted, and the line under the panel title names the list the cursor is in and counts its rows. Each row answers its own list's keys — `enter` on a pull request opens the pull request, on a run the run — and the footer offers only the keys the row under the cursor answers: pressed in another list, a list's key says which list it acts on, and never pages the view, even when it is a key the pager has. A key whose plugin declared it for a page's only list says so on a page of several, and does not act: which list it would read is a guess. A name drawn in double quotes, because it holds a character you would not see, is acted on as the name the list sent beside it and never by that spelling, which would name another object or none: a key on a row whose list sent no name opens its form with the box empty, or, if it would run at once, says why it does not. A row's key acts on the server its list was read from: a list whose form was given another server than the one your config states, or a tile whose inputs name one, opens its rows there too. A credential typed into that list goes with a read off its rows; a write opens on its form instead, the server already in its box, because a credential typed to read a list is not one a change reuses unasked. Detail pages are composed from other capabilities' views rather than rebuilt, so a record page shows metadata, prose and relations as separate sections.

### Reading a row whole

A list gives a row one line, so a long value is cut and a column with no room is left off. `space` opens the row under the cursor in the inspector, which has every field of it: a value on as many lines as it takes, a size or a time with the exact value beside it, and the fields that hold nothing named together on one line. A field the list left off is marked `+` and one it cut `…`; a masked field is as masked as it is in the list. `enter` opens it too, on a list that gives its rows no page of their own.

From 120 columns up the inspector stands beside the list and follows the cursor, so `↑` and `↓` go on walking the rows. `tab` moves into it: `↑` and `↓` then go from field to field and `←` and `→` from row to row, and `tab` again goes back to the list. On a narrower terminal it covers the list and has the keys from the start. Its border is lit while it has them, the mouse wheel scrolls the side it is over, and its last line names the fields still below.

A click puts the cursor on the row under the pointer, and a click on the row the cursor is on already opens it, as `space` does. In the inspector a click goes to the field under the pointer. The side clicked has the keys. A click never runs anything: what a row's keys do takes the key.

What the row's keys do is written at its top, and they act on the row from there as they do from the list. Nothing else runs anything: the inspector shows what the list returned, and opening it, moving in it and closing it make no call. `space` or `esc` closes it. Left open it is there on the next list too, until you quit, and it is never saved.

With the keys in it, `c` copies the field under the cursor and `y` asks what of the row to copy. Both copy what the list returned and not how it is drawn, and neither copies a masked field: `c` on one says so, with the page's own `reveal` command where it gives one. On an answer that reveals secrets, or makes one as `gen password` does, what they copy goes to the machine's clipboard program and never through the terminal.

## Profiles

`f` opens the profiles pane — your configured environments, which one is on, and what each covers. `n` creates one and `c` edits it, which is the shortest way to define a profile: the form is generated from each plugin's declared inputs, and it knows which of them are secrets, so a credential lands in `secrets:` as a reference instead of in `set:` as a value. Adding a plugin to an environment refuses a name that is not registered, as `rta profile set` does, and says the command that fixes it — `pg is a first-party plugin — rta plugin install pg installs it` — and the form stays open on what you typed.

An environment that runs otherwise than its file states is marked `warn`, and the reason is under its name in the warning colour, whole and wrapped to the pane, so a band is taller by the lines it takes and no taller when it has none. `enter` opens the plugins inside it, where the same reason leads with the value to write instead, above the line that says where each credential comes from.

| Key | What it does |
| --- | --- |
| `f` | Open profiles |
| `u` | Use this one; on the one that is on, switch it off, which the footer says as `u switch off`. On a row that no longer says what is in force, because its window ran out or another terminal switched, it switches nothing: the pane is put right and says so, and the next `u` acts on what it shows |
| `enter` | The plugins inside it |
| `n` | New |
| `d` | Delete |
| `s` | Set a credential |
| `y` | Copy `export` lines for the credentials nothing has set — shown only when there are some |

**Adding a plugin to an environment is one form.** Press `n` in the pane and the editor opens on the plugin under your cursor, already pinned to its artifact, with that plugin's own configuration keys under it — `tab` completes the name, and naming a different one swaps the keys below. The form asks three things and says where each starts:

```
── how to reach it — one of these, or neither to connect directly ────
── what staging changes about it ────
```

If the plugin you added needs a credential and nothing supplies one, the credential editor is the next screen rather than somewhere to navigate back to. `esc` declines; the entry is already saved.

Switching a profile on here does the same thing `rta use` does, including the part worth remembering: while a profile is on, `rta mcp serve` refuses every other one. See [Profiles](./40-profiles.md).

## Charts

Some capabilities render as charts when there is a terminal to draw in:

```bash
rta sys cpu --cores
rta net ping example.com --graph
```

A line chart is drawn to the pane: its points spread across the width, its scale down the height, and each series in a line of its own, light, double, heavy or dashed, which tells them apart without colour, and in a colour of its own with it. Under the plot a legend names each series beside its line, with its lowest, highest and last point. A chart whose points are named, as the usage page's by-day chart names its days, has them written under the plot, each under its point; one whose points are not has no axis along the bottom, since a series is points in order and nothing in it says when each was taken. On the command line the chart keeps its own size, since its output is read in the scrollback.

A heat chart, a grid of shaded cells such as the usage page's model calls by weekday and hour, is drawn to the pane's width and not its height: a row is a row whatever the room, so the grid keeps its size, with the names of its columns over it and a legend under it that says what the shades mean and where the peak is. The legend is the last line of the chart, and a pane too short for the grid scrolls it like any other answer. A cell is two columns wide where the whole grid fits the pane and one where only that does, and a pane too narrow for even that says so.

Markdown bodies — notes, `audit` findings, anything returning prose — are rendered rather than dumped.

## Related

- [Your config file](./22-your-config-file.md) — where it lives and the commands that change it
- [Dashboard and theme](./25-dashboard-and-theme.md) — stating the dashboard in the config file, and the colours
- [The plugin inventory](../40-plugins/15-the-plugin-inventory.md) — what `p` shows, and the plugins rta found and refused to run
- [The CLI](./10-cli.md) — the same capabilities, scriptable

## Next

[Your config file](./22-your-config-file.md) — what the file is, where it lives, and the commands that change it.
