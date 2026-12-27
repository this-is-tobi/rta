package usage

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

const claudeFixture = "testdata/claude/projects/-work-app/0b7c9d2e-1111-4a2b-8c3d-000000000001.jsonl"
const claudeSession = "0b7c9d2e-1111-4a2b-8c3d-000000000001"

type added struct {
	at time.Time
	k  Key
	c  Counts
}

// recorder is a sink that keeps what a reader gives it.
type recorder struct {
	adds     []added
	refusals []Refusal
}

func (r *recorder) sink(longAbove func(string) int64) sink {
	if longAbove == nil {
		longAbove = func(string) int64 { return 0 }
	}
	return sink{
		add:       func(at time.Time, k Key, c Counts) { r.adds = append(r.adds, added{at, k, c}) },
		refuse:    func(x Refusal) { r.refusals = append(r.refusals, x) },
		root:      "/r",
		project:   func(cwd string) string { return cwd },
		longAbove: longAbove,
	}
}

func (r *recorder) total() Counts {
	var c Counts
	for _, a := range r.adds {
		c.Add(a.c)
	}
	return c
}

// readAll reads path with rd from where st stands, and moves st on as the
// catch-up does.
func readAll(t *testing.T, rd reader, path string, st *File, s sink) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	next, long, state, err := rd.read(f, st, s, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	st.Offset, st.Long, st.State = next, st.Long+long, state
}

func claudeReply(id, model string, usage string) string {
	return fmt.Sprintf(`{"type":"assistant","sessionId":"s-inv","cwd":"/work/x","timestamp":"2026-12-20T09:00:00.000Z","requestId":"req_%s","message":{"id":"msg_%s","model":%q,"content":[{"type":"text","text":"invented"}],"usage":%s}}`+"\n", id, id, model, usage)
}

// **Only a reply too long to read is a call not counted.** A line past
// lineBound is skipped, and counted as such when it could have held a reply's
// usage. A tool's output, in the user's line that hands it back, can be as
// long and can carry a "usage" of its own (a subagent's): it holds no call of
// this session's, and saying it was not counted would be a false alarm. A
// reply's usage comes after its content, past where the skip looks, so what
// marks it is its role, written before the content.
func TestOnlyAReplyTooLongToReadIsCountedAsSkipped(t *testing.T) {
	filler := strings.Repeat("x", lineBound)
	for _, tc := range []struct {
		name, line string
		want       int
	}{
		{"a tool's output", `{"type":"user","message":{"role":"user","content":"handed back"},"toolUseResult":{"usage":{"output_tokens":5},"text":"` + filler + `"}}` + "\n", 0},
		{"a reply", `{"message":{"id":"msg_a","type":"message","role":"assistant","model":"claude-opus-5-5","content":[{"type":"text","text":"` + filler + `"}],"usage":{"output_tokens":5}},"type":"assistant"}` + "\n", 1},
	} {
		st := &File{}
		var r recorder
		readAll(t, claudeReader{}, writeLines(t, tc.line), st, r.sink(nil))
		if st.Long != tc.want {
			t.Errorf("%s past the bound: %d skipped, want %d", tc.name, st.Long, tc.want)
		}
	}
}

func writeLines(t *testing.T, lines ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "s.jsonl")
	data := ""
	for _, l := range lines {
		data += l
	}
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestClaudeCountsEachReplyOnce(t *testing.T) {
	var r recorder
	readAll(t, claudeReader{}, claudeFixture, &File{}, r.sink(nil))
	got := r.total()
	want := Counts{Calls: 2, Input: 15, Write5m: 100, Write1h: 200, Read: 10300, Output: 47, Reasoning: 10, Searches: 1,
		Causes: Causes{Carried: 10300, FirstSent: 312, First: 5312, Starts: 1}}
	if got != want {
		t.Fatalf("totals = %+v, want %+v", got, want)
	}
	for _, a := range r.adds {
		if a.k.CLI != "claude" || a.k.Model != "claude-opus-5-5" || a.k.Session != claudeSession || a.k.Project != "/work/app" || a.k.Provider != "" {
			t.Fatalf("a row's key = %+v", a.k)
		}
	}
	if !r.adds[0].at.Equal(time.Date(2026, 12, 20, 10, 0, 5, 0, time.UTC)) || !r.adds[1].at.Equal(time.Date(2026, 12, 20, 11, 30, 0, 0, time.UTC)) {
		t.Fatalf("rows at %s and %s, want the first copy of each reply", r.adds[0].at, r.adds[1].at)
	}
}

func TestAReplyRepeatedAcrossTwoCatchUpsCountsOnce(t *testing.T) {
	copyOf := claudeReply("a", "claude-opus-5-5", `{"input_tokens":5,"output_tokens":9}`)
	path := writeLines(t, copyOf)
	var r recorder
	st := &File{}
	readAll(t, claudeReader{}, path, st, r.sink(nil))

	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(copyOf + copyOf); err != nil {
		t.Fatal(err)
	}
	f.Close()
	readAll(t, claudeReader{}, path, st, r.sink(nil))

	if got := r.total(); got.Calls != 1 || got.Output != 9 {
		t.Fatalf("after two catch-ups: %+v, want the reply once", got)
	}
}

// The tally keeps a cursor for every transcript on disk, and Claude Code
// keeps thousands a month when told to keep them for a year: the cursors are
// what the tally's size grows with, so each must stay small for the file to
// stay far below what Load reads. Ids as long as Claude Code's, all invented.
func TestThirtyThousandTranscriptsKeepTheTallyWellUnderItsCap(t *testing.T) {
	var lines []string
	for i := range 100 {
		id := fmt.Sprintf("01Inv%019d", i)
		lines = append(lines, fmt.Sprintf(`{"type":"assistant","sessionId":"s-inv","timestamp":"2026-12-20T09:00:00.000Z","requestId":"req_011C%s","message":{"id":"msg_%s","model":"claude-opus-5-5","usage":{"input_tokens":1,"output_tokens":1}}}`+"\n", id, id))
	}
	var r recorder
	st := &File{}
	readAll(t, claudeReader{}, writeLines(t, lines...), st, r.sink(nil))
	if r.total().Calls != 100 {
		t.Fatalf("calls = %d, want 100", r.total().Calls)
	}

	ty := New()
	at := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	const transcripts = 30_000
	for i := range transcripts {
		path := fmt.Sprintf("/Users/someone-invented/.claude/projects/-Users-someone-invented-dev-a-project/%08d-1111-4a2b-8c3d-000000000001/subagents/agent-a%015d.jsonl", i, i)
		f, _, err := ty.Resolve("claude", path, info(1<<20, uint64(i+1)), fixed(uint32(i)))
		if err != nil {
			t.Fatal(err)
		}
		ty.Advance(f, 1<<20, 0, st.State)
		ty.Add(f.ID, at, Key{CLI: "claude", Model: "claude-opus-5-5", Project: "/Users/someone-invented/dev/a-project", Session: fmt.Sprintf("%08d-1111-4a2b-8c3d-000000000001", i)},
			Counts{Calls: 40, Input: 4000, Write5m: 30000, Read: 900000, Output: 20000})
	}
	dir := t.TempDir()
	if err := Save(dir, ty); err != nil {
		t.Fatal(err)
	}
	saved, err := os.Stat(Path(dir))
	if err != nil {
		t.Fatal(err)
	}
	if saved.Size() > int64(largestTally)/3 {
		t.Fatalf("%d transcripts make a tally of %d bytes, past a third of the %d Load reads", transcripts, saved.Size(), largestTally)
	}
	loaded, err := loadFresh(dir)
	if err != nil || len(loaded.Files) != transcripts {
		t.Fatalf("Load = %d cursors, %v; want %d", len(loaded.Files), err, transcripts)
	}
}

func TestClaudeSplitsCacheWritesByTheirTime(t *testing.T) {
	path := writeLines(t,
		claudeReply("a", "claude-opus-5-5", `{"input_tokens":1,"cache_creation_input_tokens":300,"cache_creation":{"ephemeral_5m_input_tokens":100,"ephemeral_1h_input_tokens":200},"output_tokens":1}`),
		claudeReply("b", "claude-opus-5-5", `{"input_tokens":1,"cache_creation_input_tokens":50,"output_tokens":1}`),
	)
	var r recorder
	readAll(t, claudeReader{}, path, &File{}, r.sink(nil))
	if got := r.total(); got.Write5m != 150 || got.Write1h != 200 {
		t.Fatalf("cache writes: 5m %d, 1h %d; want 150 (100 told, 50 untold) and 200", got.Write5m, got.Write1h)
	}
}

func TestASubagentsRepliesCountToTheParentSession(t *testing.T) {
	var r recorder
	readAll(t, claudeReader{}, "testdata/claude/projects/-work-app/"+claudeSession+"/subagents/agent-a1.jsonl", &File{}, r.sink(nil))
	if len(r.adds) != 1 || r.adds[0].k.Session != claudeSession || r.adds[0].k.Model != "claude-haiku-5-5" {
		t.Fatalf("the subagent's rows = %+v, want one under the parent session", r.adds)
	}
}

// A reply says whether an agent the session started made it. It is read from the
// reply and not from the transcript's place: an older Claude Code wrote a subagent's
// replies among the session's own.
func TestClaudeSaysWhoMadeACall(t *testing.T) {
	reply := func(id, sidechain string) string {
		return strings.Replace(claudeReply(id, "claude-opus-5-5", `{"input_tokens":5}`), `{"type"`, `{`+sidechain+`"type"`, 1)
	}
	var r recorder
	readAll(t, claudeReader{}, writeLines(t, reply("a", `"isSidechain":false,`), reply("b", `"isSidechain":true,`), reply("c", "")), &File{}, r.sink(nil))
	var got []string
	for _, a := range r.adds {
		got = append(got, a.k.Caller)
	}
	if want := []string{CallerSession, CallerSubagent, ""}; !slices.Equal(got, want) {
		t.Fatalf("callers = %q, want %q (a reply that does not say is not taken for the session's)", got, want)
	}
}

// The size of a prompt is all the model was sent, cached or not.
func TestClaudeSaysHowLargeAPromptWas(t *testing.T) {
	var r recorder
	readAll(t, claudeReader{}, writeLines(t,
		claudeReply("a", "claude-opus-5-5", `{"input_tokens":1000,"cache_read_input_tokens":98000,"cache_creation_input_tokens":1000,"output_tokens":900000}`),
		claudeReply("b", "claude-opus-5-5", `{"input_tokens":1001,"cache_read_input_tokens":98000,"cache_creation_input_tokens":1000}`),
	), &File{}, r.sink(nil))
	if len(r.adds) != 2 || r.adds[0].k.Prompt != PromptTo100K || r.adds[1].k.Prompt != PromptTo200K {
		t.Fatalf("rows = %+v, want a prompt of 100,000 tokens and one of a token more on each side of the line", r.adds)
	}
}

func TestASyntheticReplyIsNotACall(t *testing.T) {
	path := writeLines(t, claudeReply("a", "<synthetic>", `{"input_tokens":0,"output_tokens":0}`))
	var r recorder
	readAll(t, claudeReader{}, path, &File{}, r.sink(nil))
	if len(r.adds) != 0 {
		t.Fatalf("a synthetic reply added %+v", r.adds)
	}
}

func TestALimitRefusalIsKept(t *testing.T) {
	var r recorder
	readAll(t, claudeReader{}, claudeFixture, &File{}, r.sink(nil))
	want := []Refusal{{CLI: "claude", Root: "/r", Window: "five_hour", At: time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC), Resets: time.Unix(1797800000, 0).UTC()}}
	if len(r.refusals) != 1 || r.refusals[0].Window != want[0].Window || !r.refusals[0].At.Equal(want[0].At) || !r.refusals[0].Resets.Equal(want[0].Resets) || r.refusals[0].Root != "/r" || r.refusals[0].CLI != "claude" {
		t.Fatalf("refusals = %+v, want %+v", r.refusals, want)
	}
}

func TestFastModeAndAboveTheThresholdAreTheirOwnTier(t *testing.T) {
	path := writeLines(t,
		claudeReply("a", "claude-opus-5-5", `{"input_tokens":10,"output_tokens":1,"speed":"fast","inference_geo":"us"}`),
		claudeReply("b", "claude-haiku-5-5", `{"input_tokens":1000,"cache_read_input_tokens":149000,"output_tokens":1}`),
		claudeReply("c", "claude-haiku-5-5", `{"input_tokens":1000,"cache_read_input_tokens":90000,"output_tokens":1}`),
	)
	var r recorder
	readAll(t, claudeReader{}, path, &File{}, r.sink(func(model string) int64 {
		if model == "claude-haiku-5-5" {
			return 100000
		}
		return 0
	}))
	var tiers []string
	for _, a := range r.adds {
		tiers = append(tiers, a.k.Tier)
	}
	if !slices.Equal(tiers, []string{"fast+us", "long", ""}) {
		t.Fatalf("tiers = %q, want [fast+us long \"\"]", tiers)
	}
}

func TestClaudeFindsSessionsAndSubagents(t *testing.T) {
	got, err := claudeReader{}.files("testdata/claude", &listing{})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		filepath.Join("testdata/claude/projects/-work-app", claudeSession+".jsonl"),
		filepath.Join("testdata/claude/projects/-work-app", claudeSession, "subagents", "agent-a1.jsonl"),
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("files = %q, want %q", got, want)
	}
	if none, err := (claudeReader{}).files(t.TempDir(), &listing{}); err != nil || len(none) != 0 {
		t.Fatalf("files of a root with no projects = %q, %v; want none", none, err)
	}
}
