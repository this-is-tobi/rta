package hook

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"math"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/internal/plans"
	"github.com/this-is-tobi/rta/internal/procgroup"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/view"
)

// StatusLine is how a CLI runs a command as its status line: the settings
// file, under the CLI's home, where a person names the command, and what rta
// reads of the payload the CLI writes on the command's standard input. The
// payload is the one place a CLI hands its plan's figures to anything else.
type StatusLine struct {
	Settings string
	Read     func(payload []byte) (plans.Reading, bool)
}

// statusLineEvent is the receiver's word for the status line, in place of a
// hook event: `rta hook <cli> statusline`.
const statusLineEvent = "statusline"

// statusLineDeadline is how long the status line may take, the person's own
// command included. That command is theirs from before rta wrapped it, and
// some are slow by nature — one that adds up their usage from transcripts,
// one that asks git about a large repository, take a second or two — and the
// CLI showed it once it was done: so it is waited for, as the CLI would have.
// But not without end, since a command that hangs would otherwise leave one
// more of itself behind with every message.
const statusLineDeadline = 3 * time.Second

// alsoMargin is what of the deadline is kept back from the person's command:
// the time to print the line once their part of it is in. rta's own part is
// drawn meanwhile.
const alsoMargin = 300 * time.Millisecond

// stopGrace bounds how long a cancelled line waits for the person's command
// to be killed and reaped, so that rta does not exit with it still running.
const stopGrace = 2 * alsoGrace

// alsoGrace bounds how long the person's command may hold rta's end of its
// output once it has exited: a job it left in the background with the pipe
// still open would otherwise keep the line from printing at all.
const alsoGrace = 100 * time.Millisecond

// maxAlso is how much of the person's command's output is read: its first
// line is all a status line shows.
const maxAlso = 4 << 10

// defaultWidth is the line's width when the CLI does not say its own.
const defaultWidth = 80

// sep sets one item of the line off from the next.
const sep = " · "

const (
	sgrGood  = "32"
	sgrWarn  = "33"
	sgrBad   = "31"
	sgrReset = "\x1b[0m"
)

// statusLineWithin prints the status line for r's CLI from the payload on
// stdin: the person's own command's first line when --also names one, then
// the model, the plan's windows, the context used, the rule of two when the
// session has both its legs, and the cost so far. It keeps the plan's
// figures for the views (plans.Save) on the way.
//
// It answers 0 and prints at most one line whatever happens, within
// deadline: a status line that fails is one the CLI shows as an error, or
// stops running. When ctx ends first — the CLI cancelled the run, overtaken
// by the next one — it prints nothing, and the person's command is killed
// before it returns.
func statusLineWithin(ctx context.Context, deadline time.Duration, r request, stdin io.Reader, stdout io.Writer, env func(string) string, now time.Time) int {
	line := make(chan string, 1)
	go func() {
		defer close(line)
		defer func() { _ = recover() }()
		line <- statusLine(ctx, r, stdin, env, now, deadline-alsoMargin)
	}()
	timer := time.NewTimer(deadline)
	defer timer.Stop()
	select {
	case s := <-line:
		if s != "" && ctx.Err() == nil {
			_, _ = io.WriteString(stdout, s+"\n")
		}
	case <-ctx.Done():
		select {
		case <-line:
		case <-time.After(stopGrace):
		}
	case <-timer.C:
	}
	return 0
}

func statusLine(ctx context.Context, r request, stdin io.Reader, env func(string) string, now time.Time, wait time.Duration) string {
	payload, _ := readPayload(stdin)
	c, ok := Find(r.cli)
	if !ok || c.StatusLine == nil {
		return ""
	}
	var theirs chan string
	if r.also != "" {
		theirs = make(chan string, 1)
		go func() { theirs <- runAlso(ctx, r.also, payload, wait) }()
	}
	reading, read := c.StatusLine.Read(payload)
	mark := false
	if dir, ok := dataDir(r.data); read && ok {
		if reading.Session != "" {
			s, found := readState(statePath(dir, c.Name, reading.Session))
			mark = found && s.Untrusted != nil && s.Secret != nil
		}
		// A line with no windows says nothing of the plan: Claude Code sends
		// them only once a session's first answer came back, so the first
		// lines of every session have none, and saving those would drop the
		// figures the last session left.
		if len(reading.Windows) > 0 {
			root := c.HomeIn(Env{Home: env("HOME"), Getenv: env})
			_, _ = plans.Save(dir, plans.Snapshot{CLI: c.Name, Root: root, Source: plans.SourceStatusLine,
				Session: reading.Session, Plan: reading.Plan, At: now, Windows: reading.Windows}, now)
		}
	}
	own := ""
	if theirs != nil {
		own = <-theirs
	}
	if !read {
		return own
	}
	width, color := columns(reading, env), env("NO_COLOR") == ""
	if own == "" {
		return drawStatus(reading, mark, width, color, now)
	}
	rest := drawStatus(reading, mark, width-shownWidth(own)-utf8.RuneCountInString(sep), color, now)
	if rest == "" {
		return own
	}
	return own + sep + rest
}

// columns is how wide the line may be: what the payload says (Antigravity's
// terminal_width), else COLUMNS, which Claude Code sets for its command.
func columns(r plans.Reading, env func(string) string) int {
	if r.Width > 0 {
		return r.Width
	}
	if n, err := strconv.Atoi(strings.TrimSpace(env("COLUMNS"))); err == nil && n > 0 {
		return n
	}
	return defaultWidth
}

// runAlso is the first line the person's own status line command prints, with
// the CLI's payload on its standard input as the CLI would have given it.
//
// Past wait, or once ctx ends, its whole process group is killed, so that a
// command that hangs leaves nothing behind every time the CLI runs the line
// again. A command that finished in time keeps what it started in the
// background: a cache refreshed behind the line is a pattern of status line
// scripts, and the CLI itself would not have killed it.
func runAlso(ctx context.Context, also string, payload []byte, wait time.Duration) string {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", also)
	procgroup.Harden(cmd)
	cmd.Cancel = func() error {
		procgroup.Signal(cmd, syscall.SIGKILL)
		return nil
	}
	cmd.WaitDelay = alsoGrace
	cmd.Stdin = bytes.NewReader(payload)
	out := &capped{max: maxAlso}
	cmd.Stdout = out
	_ = cmd.Run()
	first, _, _ := strings.Cut(out.String(), "\n")
	return ownLine(first)
}

// capped keeps the first max bytes written to it.
type capped struct {
	mu  sync.Mutex
	buf bytes.Buffer
	max int
}

func (c *capped) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if room := c.max - c.buf.Len(); room > 0 {
		c.buf.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}

func (c *capped) String() string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buf.String()
}

// ownLine is the person's own line as it may stand in the CLI's: its colours
// kept, since they are what the person chose to see, and every other escape
// sequence and control character taken out, as from any text rta prints. A
// colour sequence moves nothing and erases nothing; the others can. Their
// colours are reset at the end, so that they do not run on into rta's. A tab
// is a space: the width of the rest of the line is counted from this one's.
func ownLine(s string) string {
	plain := func(s string) string { return strings.ReplaceAll(textclean.Terminal(s), "\t", " ") }
	var b strings.Builder
	colored, text := false, 0
	for i := 0; i < len(s); i++ {
		n := sgrLen(s[i:])
		if n == 0 {
			continue
		}
		b.WriteString(plain(s[text:i]))
		b.WriteString(s[i : i+n])
		colored = true
		i += n - 1
		text = i + 1
	}
	b.WriteString(plain(s[text:]))
	out := strings.TrimSpace(b.String())
	if shownWidth(out) == 0 {
		return ""
	}
	if colored && !strings.HasSuffix(out, sgrReset) {
		out += sgrReset
	}
	return out
}

// sgrLen is the length of the colour sequence s starts with (ESC [ params m),
// or 0 when it starts with none.
func sgrLen(s string) int {
	if len(s) < 3 || s[0] != 0x1b || s[1] != '[' {
		return 0
	}
	for j := 2; j < len(s); j++ {
		switch c := s[j]; {
		case c == 'm':
			return j + 1
		case c >= '0' && c <= '9', c == ';', c == ':':
		default:
			return 0
		}
	}
	return 0
}

// shownWidth is how many columns s takes, its escape sequences aside.
func shownWidth(s string) int {
	return utf8.RuneCountInString(textclean.Terminal(s))
}

// piece is text drawn in one colour: sgr is its SGR parameters, "" for the
// terminal's own.
type piece struct{ text, sgr string }

// segment is one item of the line.
type segment []piece

// markSegment marks a session that has both legs of the rule of two.
var markSegment = segment{{text: "rule of two", sgr: sgrWarn}}

// shape is what a line keeps.
type shape struct {
	model, bars, resets, ctx, cost bool
	// rest keeps every window, not only the first.
	rest bool
}

// drawStatus is r as a line at most width columns wide. Where the whole of
// it does not fit, it gives up first what the person can do without: the
// cost, the bars (the percentages stay), the context, the model, the reset
// times, the windows after the first. What is left is the first window's
// percentage, or the model when there is no window, and anything still too
// wide is cut. The rule of two, when marked, is kept to the end: it is the
// one thing on the line that changes what the next call does.
func drawStatus(r plans.Reading, mark bool, width int, color bool, now time.Time) string {
	if width <= 0 {
		return ""
	}
	shapes := []shape{
		{model: true, bars: true, resets: true, ctx: true, cost: true, rest: true},
		{model: true, bars: true, resets: true, ctx: true, rest: true},
		{model: true, resets: true, ctx: true, rest: true},
		{model: true, resets: true, rest: true},
		{resets: true, rest: true},
		{rest: true},
		{},
	}
	var segs []segment
	for _, s := range shapes {
		segs = compose(r, mark, s, now)
		if segsWidth(segs) <= width {
			return draw(segs, color)
		}
	}
	if mark {
		segs = []segment{markSegment}
		if segsWidth(segs) <= width {
			return draw(segs, color)
		}
	}
	return cut(draw(segs, false), width)
}

func compose(r plans.Reading, mark bool, s shape, now time.Time) []segment {
	var segs []segment
	if r.Model != "" && (s.model || len(r.Windows) == 0) {
		segs = append(segs, segment{{text: r.Model}})
	}
	windows := r.Windows
	if !s.rest && len(windows) > 1 {
		windows = windows[:1]
	}
	for _, w := range windows {
		if seg, ok := windowSegment(w, s, now); ok {
			segs = append(segs, seg)
		}
	}
	if s.ctx && r.Context != nil {
		segs = append(segs, segment{{text: "ctx "}, {text: percent(*r.Context), sgr: band(*r.Context)}})
	}
	if mark {
		segs = append(segs, markSegment)
	}
	if s.cost && r.Cost != nil && *r.Cost > 0 {
		segs = append(segs, segment{{text: fmt.Sprintf("$%.2f est.", *r.Cost)}})
	}
	return segs
}

// windowSegment is one of the plan's windows: its share used, as a bar and a
// percentage graded by the bands every usage bar in rta uses, and when it
// resets. A window past its reset says so and nothing else: its last figure
// is the one before the reset.
func windowSegment(w plans.Window, s shape, now time.Time) (segment, bool) {
	label := w.Label
	if label == "" {
		label = w.Name
	}
	if w.StateAt(now) == plans.StateResetSince {
		return segment{{text: label + " reset"}}, true
	}
	seg := segment{{text: label + " "}}
	switch {
	case w.Used != nil:
		if s.bars {
			seg = append(seg, bar(*w.Used)...)
			seg = append(seg, piece{text: " "})
		}
		seg = append(seg, piece{text: percent(*w.Used), sgr: band(*w.Used)})
	case w.Left != nil:
		seg = append(seg, piece{text: strconv.FormatFloat(*w.Left, 'f', -1, 64) + " left"})
	default:
		return nil, false
	}
	if s.resets && !w.Resets.IsZero() {
		seg = append(seg, piece{text: " ↻" + resetAt(w.Resets, now)})
	}
	return seg, true
}

// bar is used out of 100 in ten cells, drawn with the glyphs of rta's usage
// bars.
func bar(used float64) []piece {
	cells := int(math.Round(math.Max(0, math.Min(100, used)) / 10))
	var out []piece
	if cells > 0 {
		out = append(out, piece{text: strings.Repeat("█", cells), sgr: band(used)})
	}
	if cells < 10 {
		out = append(out, piece{text: strings.Repeat("░", 10-cells)})
	}
	return out
}

func percent(v float64) string {
	return strconv.Itoa(int(math.Round(v))) + "%"
}

// band is the colour of used, graded as it is printed: 79.6 reads 80%, and a
// percentage at the warning line drawn as fine would contradict itself.
func band(used float64) string {
	used = math.Round(used)
	switch {
	case used >= view.UsageBad:
		return sgrBad
	case used >= view.UsageWarn:
		return sgrWarn
	}
	return sgrGood
}

// resetAt is when a window resets, as a person reads it at now: the time
// alone today, the weekday and time within the week, and the date beyond.
// A bare time for another day would read as today's, and a weekday a week
// out as today's weekday.
func resetAt(at, now time.Time) string {
	at = at.In(now.Location())
	y, m, d := at.Date()
	ny, nm, nd := now.Date()
	switch {
	case y == ny && m == nm && d == nd:
		return at.Format("15:04")
	case at.Sub(now) < 7*24*time.Hour && at.Weekday() != now.Weekday():
		return at.Format("Mon 15:04")
	}
	return at.Format("Jan 2")
}

func segsWidth(segs []segment) int {
	n := 0
	for i, seg := range segs {
		if i > 0 {
			n += utf8.RuneCountInString(sep)
		}
		for _, p := range seg {
			n += utf8.RuneCountInString(p.text)
		}
	}
	return n
}

func draw(segs []segment, color bool) string {
	var b strings.Builder
	for i, seg := range segs {
		if i > 0 {
			b.WriteString(sep)
		}
		for _, p := range seg {
			if color && p.sgr != "" {
				b.WriteString("\x1b[" + p.sgr + "m" + p.text + sgrReset)
				continue
			}
			b.WriteString(p.text)
		}
	}
	return b.String()
}

// cut is s in at most width columns, an ellipsis standing for the rest.
func cut(s string, width int) string {
	runes := []rune(s)
	if len(runes) <= width {
		return s
	}
	return string(runes[:width-1]) + "…"
}
