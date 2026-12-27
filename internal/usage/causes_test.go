package usage

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

var nine = time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)

// call is one reply of a Claude Code transcript: how long after nine it came, and its tokens.
type call struct {
	after          time.Duration
	model          string
	side           bool
	read           int64
	write5, write1 int64
	input          int64
}

// claudeCalls writes the calls as a transcript's lines, one reply each.
func claudeCalls(calls ...call) []string {
	var out []string
	for i, c := range calls {
		if c.model == "" {
			c.model = "claude-opus-5-5"
		}
		out = append(out, fmt.Sprintf(`{"type":"assistant","isSidechain":%t,"sessionId":"s-inv","cwd":"/work/x","timestamp":%q,"requestId":"req_%d","message":{"id":"msg_%d","model":%q,"role":"assistant","usage":{"input_tokens":%d,"cache_creation_input_tokens":%d,"cache_read_input_tokens":%d,"cache_creation":{"ephemeral_5m_input_tokens":%d,"ephemeral_1h_input_tokens":%d},"output_tokens":5}}}`+"\n",
			c.side, nine.Add(c.after).Format(time.RFC3339Nano), i, i, c.model, c.input, c.write5+c.write1, c.read, c.write5, c.write1))
	}
	return out
}

// causesOf is what each call rd reads of lines owes to a cause.
func causesOf(t *testing.T, rd reader, lines ...string) []Causes {
	t.Helper()
	var r recorder
	readAll(t, rd, writeLines(t, lines...), &File{}, r.sink(nil))
	var out []Causes
	for _, a := range r.adds {
		out = append(out, a.c.Causes)
	}
	return out
}

// The first call of a conversation says what it started with, how much of it had to be sent,
// and every call after it what it read of that: never more than the first prompt, however much
// it read, and never more than it read.
func TestAConversationCarriesItsFirstPrompt(t *testing.T) {
	got := causesOf(t, claudeReader{}, claudeCalls(
		call{read: 12_000, write1: 28_000, input: 10},
		call{after: time.Minute, read: 40_000, write1: 5_000, input: 3},
		call{after: 2 * time.Minute, read: 90_000, input: 3},
		call{after: 3 * time.Minute, read: 7_000, write1: 1_000},
	)...)
	want := []Causes{
		{Starts: 1, First: 40_010, FirstSent: 28_010, Carried: 12_000},
		{Carried: 40_000},
		{Carried: 40_010},
		{Carried: 7_000},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("causes = %+v\nwant     %+v", got, want)
	}
}

// A prompt smaller than the first one has lost some of it, as a conversation compacted after a
// long first request has: what was lost is not carried by the calls after, however much they
// read.
func TestWhatAConversationLostOfItsFirstPromptIsNotCarried(t *testing.T) {
	got := causesOf(t, claudeReader{}, claudeCalls(call{write5: 60_000}, call{read: 10_000, write5: 30_000}, call{read: 90_000})...)
	if len(got) != 3 || got[1].Carried != 10_000 || got[2].Carried != 40_000 {
		t.Errorf("causes = %+v, want 10K carried and then the 40K that can be left of it", got)
	}
}

// A reply whose prompt its CLI does not count says nothing of what the conversation started
// with, and the next one's prompt is still its first.
func TestAReplyWithNoPromptIsNotWhereAConversationStarts(t *testing.T) {
	got := causesOf(t, claudeReader{}, claudeCalls(call{}, call{write5: 40_000}, call{}, call{read: 40_000})...)
	want := []Causes{{}, {Starts: 1, First: 40_000, FirstSent: 40_000}, {}, {Carried: 40_000}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("causes = %+v\nwant     %+v", got, want)
	}
}

// What a pause cost is what the last call left in the cache and this one had to write again:
// not what is new in the prompt, not what the cache still held, and not the first prompt, which
// a new conversation sends as well.
func TestWhatIsSentAgainAfterAPause(t *testing.T) {
	const min5, hour = 5 * time.Minute, time.Hour
	first := call{write5: 40_000}
	grown := call{after: time.Minute, read: 40_000, write5: 60_000}
	for _, tt := range []struct {
		name  string
		calls []call
		want  int64
	}{
		{"all of it, less the first prompt and what is new",
			[]call{first, grown, {after: time.Minute + min5 + time.Second, write5: 130_000}}, 60_000},
		{"what the cache still held was read and not sent",
			[]call{first, grown, {after: 2 * hour, read: 70_000, write5: 60_000}}, 30_000},
		{"as long as the cache lives is no pause",
			[]call{first, grown, {after: time.Minute + min5, write5: 130_000}}, 0},
		{"a pause the cache outlived sent nothing again",
			[]call{first, grown, {after: hour, read: 100_000, write5: 2_000}}, 0},
		{"a cache of an hour outlives a pause of ten minutes",
			[]call{{write1: 40_000}, {after: time.Minute, read: 40_000, write1: 60_000}, {after: 11 * time.Minute, write1: 130_000}}, 0},
		{"and is dropped after its hour",
			[]call{{write1: 40_000}, {after: time.Minute, read: 40_000, write1: 60_000}, {after: 62 * time.Minute, write1: 130_000}}, 60_000},
		{"what was read lives as long as it was written for",
			[]call{{write1: 40_000}, {after: time.Minute, read: 40_000, write1: 60_000}, {after: 2 * time.Minute, read: 100_000, write5: 10}, {after: 20 * time.Minute, write5: 130_000}}, 0},
		{"a cache written afresh lives as long as that write says",
			[]call{{write1: 40_000}, {after: 2 * hour, write5: 100_000}, {after: 2*hour + 10*time.Minute, write5: 130_000}}, 60_000},
		{"a conversation compacted meanwhile is another one",
			[]call{first, grown, {after: 2 * hour, write5: 99_999}}, 0},
		{"another model has a cache of its own",
			[]call{first, grown, {after: 2 * hour, model: "claude-haiku-5-5", write5: 130_000}}, 0},
		{"which the first model's next call is not compared with",
			[]call{first, grown, {after: 2 * time.Minute, model: "claude-haiku-5-5", write5: 130_000}, {after: 2 * hour, write5: 140_000}}, 0},
		{"what is sent without a cache was not in one",
			[]call{{input: 40_000}, {after: time.Minute, input: 100_000}, {after: 2 * hour, input: 130_000}}, 0},
		{"what no write of its own put in the cache lives for nobody knows how long",
			[]call{{input: 40_000}, {after: time.Minute, read: 100_000}, {after: 2 * hour, write5: 130_000}}, 0},
		{"an agent's calls in the session's transcript are not the session's",
			[]call{first, grown, {after: hour, side: true, write5: 130_000}, {after: hour + time.Minute, read: 100_000, write5: 10}}, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := causesOf(t, claudeReader{}, claudeCalls(tt.calls...)...)
			var again int64
			for _, c := range got {
				again += c.Resent
			}
			if again != tt.want {
				t.Errorf("sent again %d tokens, want %d (%+v)", again, tt.want, got)
			}
		})
	}
}

// An older Claude Code wrote its agents' calls among the session's own. They are conversations
// of their own that nothing in the line tells apart, so nothing is said of them.
func TestAnAgentsCallsInTheSessionsTranscriptHaveNoCause(t *testing.T) {
	got := causesOf(t, claudeReader{}, claudeCalls(call{write5: 40_000}, call{side: true, read: 9_000, write5: 9_000}, call{read: 40_000})...)
	want := []Causes{{Starts: 1, First: 40_000, FirstSent: 40_000}, {}, {Carried: 40_000}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("causes = %+v\nwant     %+v", got, want)
	}
	if got := causesOf(t, claudeReader{}, claudeCalls(call{side: true, write5: 18_000}, call{side: true, read: 18_000})...); got[0].First != 18_000 || got[1].Carried != 18_000 {
		t.Errorf("an agent's own transcript has the causes %+v, want its first prompt carried", got)
	}
}

// The catch-ups that read a transcript a line at a time count what one that reads it whole
// does, and a reply written again counts for no cause twice. That holds for the one that saw
// the transcript before its first reply was in it.
func TestCausesAreTheSameHoweverTheTranscriptIsRead(t *testing.T) {
	lines := claudeCalls(call{write5: 40_000}, call{after: time.Minute, read: 40_000, write5: 60_000}, call{after: time.Hour, write5: 130_000})
	lines = append([]string{`{"type":"user","timestamp":"2026-12-20T08:59:00.000Z","message":{"role":"user","content":"invented"}}` + "\n"}, lines...)
	lines = append(lines, lines[len(lines)-1])
	whole := Counts{}
	for _, c := range causesOf(t, claudeReader{}, lines...) {
		whole.Add(Counts{Causes: c})
	}
	if whole.Causes.Resent != 60_000 || whole.Causes.Starts != 1 {
		t.Fatalf("read whole: %+v", whole.Causes)
	}
	var r recorder
	st, path := &File{}, writeLines(t)
	for _, l := range lines {
		appendTo(t, path, l)
		readAll(t, claudeReader{}, path, st, r.sink(nil))
	}
	if got := r.total().Causes; got != whole.Causes {
		t.Fatalf("read a line at a time: %+v, want %+v", got, whole.Causes)
	}
}

// A transcript an rta from before began to read has no first prompt anybody saw: the next call
// is not taken for its first, which would make a whole conversation what it started with.
func TestATranscriptBegunBeforeCausesWereKeptHasNone(t *testing.T) {
	for _, tt := range []struct {
		name  string
		rd    reader
		lines []string
	}{
		{"claude", claudeReader{}, claudeCalls(call{write5: 40_000}, call{after: time.Minute, read: 40_000, write5: 60_000}, call{after: time.Hour, write5: 130_000})},
		{"codex", codexReader{}, []string{
			codexMeta("2026-12-20T10:00:00.000Z", "s-1", ""),
			codexCount("2026-12-20T10:00:05.000Z", [4]int64{30_000, 0, 1, 0}, [4]int64{30_000, 0, 1, 0}),
			codexCount("2026-12-20T10:00:09.000Z", [4]int64{70_000, 30_000, 2, 0}, [4]int64{40_000, 30_000, 1, 0}),
		}},
		{"copilot", copilotReader{}, []string{copilotCall("a", "user", 30_000, 0), copilotCall("b", "agent", 40_000, 30_000)}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			path := writeLines(t, tt.lines...)
			var r recorder
			readAll(t, tt.rd, path, &File{Offset: int64(len(tt.lines[0])), State: json.RawMessage(`{}`)}, r.sink(nil))
			if got := r.total(); got.Calls == 0 || got.Causes != (Causes{}) {
				t.Fatalf("counted %+v, want its calls and no cause", got)
			}
		})
	}
}

// A Codex thread that starts where another one stood has that one's conversation as its first
// prompt, which is nobody's instructions: a fork, and a thread that goes on from a total.
func TestCodexSaysWhatAThreadStartedWith(t *testing.T) {
	first := [4]int64{30_000, 9_000, 1, 0}
	second := codexCount("2026-12-20T12:00:09.000Z", [4]int64{70_000, 44_000, 2, 0}, [4]int64{40_000, 35_000, 1, 0})
	got := causesOf(t, codexReader{}, codexMeta("2026-12-20T10:00:00.000Z", "s-1", ""), codexCount("2026-12-20T10:00:05.000Z", first, first), second)
	if want := []Causes{{Starts: 1, First: 30_000, FirstSent: 21_000, Carried: 9_000}, {Carried: 30_000}}; !reflect.DeepEqual(got, want) {
		t.Errorf("causes = %+v\nwant     %+v", got, want)
	}
	for name, lines := range map[string][]string{
		"a fork":                   {codexMeta("2026-12-20T10:00:00.000Z", "s-1", "parent-1"), codexCount("2026-12-20T10:00:05.000Z", first, first), second},
		"a thread that went on":    {codexMeta("2026-12-20T10:00:00.000Z", "s-1", ""), codexCount("2026-12-20T10:00:05.000Z", [4]int64{900_000, 9_000, 1, 0}, first), second},
		"a fork that went further": {codexMeta("2026-12-20T10:00:00.000Z", "s-1", "parent-1"), codexCount("2026-12-20T10:00:05.000Z", [4]int64{900_000, 9_000, 1, 0}, first), second},
	} {
		for _, c := range causesOf(t, codexReader{}, lines...) {
			if c != (Causes{}) {
				t.Errorf("%s has the causes %+v, want none", name, c)
			}
		}
	}
}

func copilotCall(id, initiator string, input, read int64) string {
	return fmt.Sprintf(`{"type":"session.usage_record","timestamp":"2026-12-20T09:00:00.000Z","data":{"usage":{"model":"gpt-6.1-sol","initiator":%q,"inputTokens":%d,"cacheReadTokens":%d,"outputTokens":1,"accounting":{"usageId":%q}}}}`+"\n",
		initiator, input, read, id)
}

// Copilot writes its agents' calls among the session's and does not say which agent made one.
func TestCopilotSaysWhatTheSessionStartedWith(t *testing.T) {
	got := causesOf(t, copilotReader{}, copilotCall("a", "sub-agent", 9_000, 0), copilotCall("b", "user", 30_000, 10_000), copilotCall("c", "sub-agent", 50_000, 20_000), copilotCall("d", "agent", 40_000, 35_000))
	want := []Causes{{}, {Starts: 1, First: 30_000, FirstSent: 20_000, Carried: 10_000}, {}, {Carried: 30_000}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("causes = %+v\nwant     %+v", got, want)
	}
}

// A cause costs what its tokens were charged at, and where a row's calls sent theirs at more
// than one rate, the least they can have cost.
func TestACauseIsNeverPricedAboveWhatItsTokensCost(t *testing.T) {
	r := Rates{Input: 10, Write5m: 12.5, Write1h: 20, Read: 1, Output: 50}
	for _, tt := range []struct {
		name           string
		c              Counts
		start, waiting float64
	}{
		{"read at the cached rate, and written once", Counts{Write1h: 300_000, Read: 5_000_000, Causes: Causes{Carried: 2_000_000, FirstSent: 100_000, Resent: 200_000}}, 2 + 2, 4},
		{"the cheaper write first", Counts{Write5m: 100_000, Write1h: 300_000, Causes: Causes{FirstSent: 200_000, Resent: 200_000}}, 1.25 + 2, 1.25 + 2},
		{"what was sent uncached is the first prompt's and never what was written again", Counts{Input: 100_000, Write1h: 100_000, Causes: Causes{FirstSent: 100_000, Resent: 100_000}}, 1, 2},
		{"no cause", Counts{Input: 5, Write5m: 5, Read: 5}, 0, 0},
	} {
		if got := r.FirstPrompts(tt.c); math.Abs(got-tt.start) > 1e-9 {
			t.Errorf("%s: the first prompt cost %v, want %v", tt.name, got, tt.start)
		}
		if got := r.Resent(tt.c); math.Abs(got-tt.waiting) > 1e-9 {
			t.Errorf("%s: what was sent again cost %v, want %v", tt.name, got, tt.waiting)
		}
	}
	dear := Rates{Input: 30, Write5m: 12.5, Write1h: 20}
	if got := dear.FirstPrompts(Counts{Input: 100_000, Write5m: 100_000, Causes: Causes{FirstSent: 100_000}}); math.Abs(got-1.25) > 1e-9 {
		t.Errorf("with a price stated for input above a write's, the first prompt cost %v, want 1.25", got)
	}
}

// **The causes are kept beside the rows and not in them.** An rta from before them takes a row
// of any other length for damage and counts again over it, so one still running next to this
// one (a dashboard left open over an upgrade) must find the rows it knows.
func TestCausesAreKeptWhereAnOlderRtaDoesNotLook(t *testing.T) {
	dir := t.TempDir()
	ty := New()
	k := Key{CLI: "claude", Model: "m", Session: "s1"}
	ty.Add(settled, hour0, k, Counts{Calls: 1, Input: 7})
	ty.Add(settled, hour0.Add(time.Hour), k, Counts{Calls: 1, Causes: Causes{Carried: 5}})
	ty.Add(settled, hour0.Add(2*time.Hour), k, Counts{Calls: 1, Causes: Causes{Carried: 1, Resent: 2, FirstSent: 3, First: 4, Starts: 5}})
	if err := Save(dir, ty); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(Path(dir))
	if err != nil {
		t.Fatal(err)
	}
	var kept struct {
		V      int
		Rows   [][]json.Number
		Causes json.RawMessage
	}
	if err := json.Unmarshal(body, &kept); err != nil {
		t.Fatal(err)
	}
	for _, row := range kept.Rows {
		if len(row) != 14 {
			t.Errorf("a row of %d numbers, where an older rta reads 14 and nothing else", len(row))
		}
	}
	if kept.V != 1 || string(kept.Causes) != `[[1,5],[2,1,2,3,4,5]]` {
		t.Errorf("version %d with the causes %s, want version 1 and only the rows that have some, each cut at its last", kept.V, kept.Causes)
	}
	back, err := loadFresh(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back.Rows(time.Time{}), ty.Rows(time.Time{})) {
		t.Errorf("read back as %+v, want %+v", back.Rows(time.Time{}), ty.Rows(time.Time{}))
	}
}

// What a later rta keeps of a cause is left out, as a key's names are, and a cause of no row is
// a damaged file.
func TestTheCausesOfATallyAreReadOrRefused(t *testing.T) {
	const row = `[3600,0,0,1,0,0,0,0,0,0,0,0,0,0]`
	with := func(causes string) []byte {
		return []byte(`{"v":1,"keys":[["claude","m"]],"rows":[` + row + `],"causes":` + causes + `,"files":[],"next":1}`)
	}
	ty, err := decode(with(`[[0,1,2,3,4,5,6]]`))
	if err != nil {
		t.Fatal(err)
	}
	if got, want := total(ty.Rows(time.Time{})).Causes, (Causes{Carried: 1, Resent: 2, FirstSent: 3, First: 4, Starts: 5}); got != want {
		t.Errorf("a longer cause is read as %+v, want %+v", got, want)
	}
	for _, bad := range []string{`[[1,5]]`, `[[-1,5]]`, `[[]]`} {
		if _, err := decode(with(bad)); err == nil || !strings.Contains(err.Error(), "row") {
			t.Errorf("causes %s: %v, want them refused", bad, err)
		}
	}
}

// A day let go of is kept for the counters alone, and none counts a cause.
func TestADayGoneKeepsNoCause(t *testing.T) {
	ty := New()
	ty.Add(settled, hour0.Add(-500*24*time.Hour), Key{CLI: "claude", Model: "m"}, Counts{Calls: 1, Read: 9, Causes: Causes{Carried: 9}})
	ty.Compact(hour0, 30*24*time.Hour, 400*24*time.Hour)
	if gone := ty.Gone(); len(gone) != 1 || gone[0].Counts != (Counts{Calls: 1, Read: 9}) {
		t.Errorf("Gone() = %+v, want the day with its tokens and no cause", gone)
	}
}
