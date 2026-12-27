package usage

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

const codexLive = "testdata/codex/sessions/2026/12/20/rollout-2026-12-20T10-00-00-5a6b7c8d-3333-4e5f-a0b1-000000000003.jsonl"

func codexMeta(ts, id, forkedFrom string) string {
	fork := ""
	if forkedFrom != "" {
		fork = fmt.Sprintf(`,"forked_from_id":%q`, forkedFrom)
	}
	return fmt.Sprintf(`{"timestamp":%q,"type":"session_meta","payload":{"id":%q,"timestamp":%q,"cwd":"/work/x"%s}}`+"\n", ts, id, ts, fork)
}

func codexTurn(ts, model string) string {
	return fmt.Sprintf(`{"timestamp":%q,"type":"turn_context","payload":{"cwd":"/work/x","model":%q}}`+"\n", ts, model)
}

// codexCount is a token_count event with totals and the last response's
// usage, each as input, cached, output, reasoning.
func codexCount(ts string, total, last [4]int64) string {
	usage := func(u [4]int64) string {
		return fmt.Sprintf(`{"input_tokens":%d,"cached_input_tokens":%d,"output_tokens":%d,"reasoning_output_tokens":%d,"total_tokens":%d}`, u[0], u[1], u[2], u[3], u[0]+u[2])
	}
	return fmt.Sprintf(`{"timestamp":%q,"type":"event_msg","payload":{"type":"token_count","info":{"total_token_usage":%s,"last_token_usage":%s}}}`+"\n", ts, usage(total), usage(last))
}

func TestCodexCountsTheDifferenceOfItsTotals(t *testing.T) {
	path := writeLines(t,
		codexMeta("2026-12-20T10:00:00.000Z", "s-1", ""),
		codexTurn("2026-12-20T10:00:01.000Z", "gpt-6.1-sol"),
		codexCount("2026-12-20T10:00:05.000Z", [4]int64{100, 0, 10, 0}, [4]int64{100, 0, 10, 0}),
		codexCount("2026-12-20T10:00:09.000Z", [4]int64{150, 0, 15, 0}, [4]int64{50, 0, 5, 0}),
		codexCount("2026-12-20T10:00:09.500Z", [4]int64{150, 0, 15, 0}, [4]int64{50, 0, 5, 0}),
	)
	var r recorder
	readAll(t, codexReader{}, path, &File{}, r.sink(nil))
	if got := r.total(); got.Calls != 2 || got.Input != 150 || got.Output != 15 {
		t.Fatalf("totals = %+v, want 2 calls, 150 input, 15 output (a repeated total adds nothing)", got)
	}
	for _, a := range r.adds {
		if a.k.CLI != "codex" || a.k.Session != "s-1" || a.k.Project != "/work/x" || a.k.Model != "gpt-6.1-sol" {
			t.Fatalf("a row's key = %+v", a.k)
		}
	}
}

func TestCodexInputExcludesWhatWasCached(t *testing.T) {
	var r recorder
	readAll(t, codexReader{}, codexLive, &File{}, r.sink(nil))
	got := r.byModel("gpt-6.1-sol")
	if want := (Counts{Calls: 1, Input: 200, Read: 800, Output: 40, Reasoning: 10,
		Causes: Causes{Carried: 800, FirstSent: 200, First: 1000, Starts: 1}}); got != want {
		t.Fatalf("the first turn = %+v, want %+v", got, want)
	}
}

func TestCodexTakesTheModelOfTheTurn(t *testing.T) {
	var r recorder
	readAll(t, codexReader{}, codexLive, &File{}, r.sink(nil))
	if got, want := r.byModel("gpt-6.2-sol"), (Counts{Calls: 1, Input: 300, Read: 1700, Output: 60, Reasoning: 20,
		Causes: Causes{Carried: 1000}}); got != want {
		t.Fatalf("the second turn = %+v, want %+v", got, want)
	}
	if got := r.total().Calls; got != 2 {
		t.Fatalf("calls = %d, want 2 (a token_count with no counts adds nothing)", got)
	}
}

func TestACodexCountThatStartsOverIsNotNegative(t *testing.T) {
	path := writeLines(t,
		codexMeta("2026-12-20T10:00:00.000Z", "s-1", ""),
		codexTurn("2026-12-20T10:00:01.000Z", "gpt-6.1-sol"),
		codexCount("2026-12-20T10:00:05.000Z", [4]int64{500, 0, 50, 0}, [4]int64{500, 0, 50, 0}),
		codexCount("2026-12-20T10:00:09.000Z", [4]int64{100, 0, 7, 0}, [4]int64{100, 0, 7, 0}),
	)
	var r recorder
	readAll(t, codexReader{}, path, &File{}, r.sink(nil))
	if got := r.total(); got.Calls != 2 || got.Input != 600 || got.Output != 57 {
		t.Fatalf("totals = %+v, want 600 input and 57 output (the restarted count adds its last response)", got)
	}
}

func TestALongCodexPromptIsItsOwnTier(t *testing.T) {
	path := writeLines(t,
		codexMeta("2026-12-20T10:00:00.000Z", "s-1", ""),
		codexTurn("2026-12-20T10:00:01.000Z", "gpt-6.1-sol"),
		codexCount("2026-12-20T10:00:05.000Z", [4]int64{300000, 0, 1, 0}, [4]int64{300000, 0, 1, 0}),
		codexCount("2026-12-20T10:00:09.000Z", [4]int64{301000, 0, 2, 0}, [4]int64{1000, 0, 1, 0}),
	)
	var r recorder
	readAll(t, codexReader{}, path, &File{}, r.sink(func(string) int64 { return 272000 }))
	if len(r.adds) != 2 || r.adds[0].k.Tier != TierLong || r.adds[1].k.Tier != "" {
		t.Fatalf("tiers = %+v, want long then standard", r.adds)
	}
}

func TestAForkedRolloutDoesNotCountItsParentsHistory(t *testing.T) {
	path := writeLines(t,
		codexMeta("2026-12-20T10:00:00.000Z", "fork-1", "parent-1"),
		codexMeta("2026-12-20T10:00:00.100Z", "parent-1", ""),
		codexTurn("2026-12-20T10:00:00.200Z", "gpt-6.1-sol"),
		codexCount("2026-12-20T10:00:00.300Z", [4]int64{1000, 0, 100, 0}, [4]int64{1000, 0, 100, 0}),
		codexTurn("2026-12-20T10:00:20.000Z", "gpt-6.1-sol"),
		codexCount("2026-12-20T10:00:30.000Z", [4]int64{1400, 0, 130, 0}, [4]int64{400, 0, 30, 0}),
	)
	var r recorder
	readAll(t, codexReader{}, path, &File{}, r.sink(nil))
	if got := r.total(); got.Calls != 1 || got.Input != 400 || got.Output != 30 {
		t.Fatalf("totals = %+v, want only the fork's own call (400 input, 30 output)", got)
	}
	if r.adds[0].k.Session != "fork-1" {
		t.Fatalf("session = %q, want the fork's own id", r.adds[0].k.Session)
	}
}

// A fork that copies none of its parent's history (Codex's paginated history
// starts a fork's rollout at its own first turn) can still start from the
// parent's running total, as a resumed thread does: its first count is its
// last response, never the whole total.
func TestAForkWithNoCopiedHistoryCountsOnlyItsOwnCalls(t *testing.T) {
	path := writeLines(t,
		codexMeta("2026-12-20T10:00:00.000Z", "fork-1", "parent-1"),
		codexTurn("2026-12-20T10:00:20.000Z", "gpt-6.1-sol"),
		codexCount("2026-12-20T10:00:30.000Z", [4]int64{1400, 0, 130, 0}, [4]int64{400, 0, 30, 0}),
		codexCount("2026-12-20T10:00:40.000Z", [4]int64{1500, 0, 140, 0}, [4]int64{100, 0, 10, 0}),
	)
	var r recorder
	readAll(t, codexReader{}, path, &File{}, r.sink(nil))
	if got := r.total(); got.Calls != 2 || got.Input != 500 || got.Output != 40 {
		t.Fatalf("totals = %+v, want the fork's two calls (500 input, 40 output)", got)
	}
}

// **A rollout on a provider of the person's own is on their own key.**
// Codex can be pointed at a corporate gateway or a local server that serves
// a model under a public name; what such a call costs is the person's, and
// pricing it at OpenAI's list price would invent a bill.
func TestACodexRolloutOnAnotherProviderIsTheOwnKeys(t *testing.T) {
	meta := func(provider string) string {
		return fmt.Sprintf(`{"timestamp":"2026-12-20T10:00:00.000Z","type":"session_meta","payload":{"id":"s-1","cwd":"/work/x"%s}}`+"\n", provider)
	}
	for _, tc := range []struct{ name, meta, provider string }{
		{"another provider", meta(`,"model_provider":"corp"`), ProviderOwnKey},
		{"openai", meta(`,"model_provider":"openai"`), ""},
		{"none written", meta(""), ""},
	} {
		path := writeLines(t,
			tc.meta,
			codexTurn("2026-12-20T10:00:01.000Z", "gpt-6.1-sol"),
			codexCount("2026-12-20T10:00:05.000Z", [4]int64{100, 0, 10, 0}, [4]int64{100, 0, 10, 0}),
		)
		var r recorder
		readAll(t, codexReader{}, path, &File{}, r.sink(nil))
		if len(r.adds) != 1 || r.adds[0].k.Provider != tc.provider {
			t.Fatalf("%s: rows %+v, want one with provider %q", tc.name, r.adds, tc.provider)
		}
	}
}

// A Codex session is named by the id its hooks are given (session_id), so
// that the usage page and the hooks' report name one session alike; a
// rollout that has none, written by an older Codex, is named by its thread.
func TestCodexNamesTheSessionAsItsHooksDo(t *testing.T) {
	path := writeLines(t,
		`{"timestamp":"2026-12-20T10:00:00.000Z","type":"session_meta","payload":{"id":"thread-1","session_id":"session-1","cwd":"/work/x"}}`+"\n",
		codexTurn("2026-12-20T10:00:01.000Z", "gpt-6.1-sol"),
		codexCount("2026-12-20T10:00:05.000Z", [4]int64{100, 0, 10, 0}, [4]int64{100, 0, 10, 0}),
	)
	var r recorder
	readAll(t, codexReader{}, path, &File{}, r.sink(nil))
	if len(r.adds) != 1 || r.adds[0].k.Session != "session-1" {
		t.Fatalf("rows %+v, want one of session-1", r.adds)
	}
}

// Codex writes where a thread came from in its rollout's session_meta: a name for one a
// person opened, and an object for one Codex started itself, for an agent or for a task of
// its own. The rollout's calls are all that thread's, in this read and in the next.
func TestCodexSaysWhoMadeACall(t *testing.T) {
	for _, tc := range []struct{ name, source, want string }{
		{"the terminal", `,"source":"cli"`, CallerSession},
		{"codex exec", `,"source":"exec"`, CallerSession},
		{"a client with a name of its own", `,"source":{"custom":"corp"}`, CallerSession},
		{"an agent of the session", `,"source":{"subagent":{"thread_spawn":{"parent_thread_id":"s-0","depth":1}}}`, CallerSubagent},
		{"a review", `,"source":{"subagent":"review"}`, CallerSubagent},
		{"a task of Codex's", `,"source":{"internal":"guardian"}`, CallerSubagent},
		{"a word this rta does not know", `,"source":"unknown"`, ""},
		{"an object it does not know", `,"source":{"later":1}`, ""},
		{"none written", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := writeLines(t,
				`{"timestamp":"2026-12-20T10:00:00.000Z","type":"session_meta","payload":{"id":"s-1","cwd":"/work/x"`+tc.source+`}}`+"\n",
				codexTurn("2026-12-20T10:00:01.000Z", "gpt-6.1-sol"),
				codexCount("2026-12-20T10:00:05.000Z", [4]int64{100, 0, 10, 0}, [4]int64{100, 0, 10, 0}),
			)
			var r recorder
			st := &File{}
			readAll(t, codexReader{}, path, st, r.sink(nil))
			f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
			if err != nil {
				t.Fatal(err)
			}
			_, err = f.WriteString(codexCount("2026-12-20T10:00:09.000Z", [4]int64{300, 0, 20, 0}, [4]int64{200, 0, 10, 0}))
			if cerr := f.Close(); err != nil || cerr != nil {
				t.Fatal(err, cerr)
			}
			readAll(t, codexReader{}, path, st, r.sink(nil))
			if len(r.adds) != 2 || r.adds[0].k.Caller != tc.want || r.adds[1].k.Caller != tc.want {
				t.Fatalf("rows = %+v, want two made by %q", r.adds, tc.want)
			}
		})
	}
}

// The prompt is the last response's own: the totals beside it are the session's.
func TestCodexSaysHowLargeAPromptWas(t *testing.T) {
	path := writeLines(t,
		codexMeta("2026-12-20T10:00:00.000Z", "s-1", ""),
		codexTurn("2026-12-20T10:00:01.000Z", "gpt-6.1-sol"),
		codexCount("2026-12-20T10:00:05.000Z", [4]int64{250_000, 200_000, 1, 0}, [4]int64{250_000, 200_000, 1, 0}),
		codexCount("2026-12-20T10:00:09.000Z", [4]int64{340_000, 200_000, 2, 0}, [4]int64{90_000, 0, 1, 0}),
	)
	var r recorder
	readAll(t, codexReader{}, path, &File{}, r.sink(nil))
	if len(r.adds) != 2 || r.adds[0].k.Prompt != PromptTo500K || r.adds[1].k.Prompt != PromptTo100K {
		t.Fatalf("rows = %+v, want a prompt over 200K and then one under 100K", r.adds)
	}
}

func TestAnArchivedRolloutIsTheSameFile(t *testing.T) {
	root := t.TempDir()
	live := filepath.Join(root, "sessions", "2026", "12", "20", "rollout-x.jsonl")
	archived := filepath.Join(root, "archived_sessions", "rollout-x.jsonl")
	for _, d := range []string{filepath.Dir(live), filepath.Dir(archived)} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(codexLive)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(live, data, 0o600); err != nil {
		t.Fatal(err)
	}
	ty := New()
	var r recorder
	readThrough := func(path string) *File {
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		info, err := os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}
		st, _, err := ty.Resolve("codex", path, info, HeadOf(f))
		if err != nil {
			t.Fatal(err)
		}
		next, long, state, err := codexReader{}.read(f, st, r.sink(nil), time.Time{})
		if err != nil {
			t.Fatal(err)
		}
		ty.Advance(st, next, long, state)
		return st
	}
	first := readThrough(live)
	if err := os.Rename(live, archived); err != nil {
		t.Fatal(err)
	}
	second := readThrough(archived)
	if second != first || r.total().Calls != 2 {
		t.Fatalf("after archiving: same cursor %v, %d calls; want the same cursor and the 2 calls once", second == first, r.total().Calls)
	}
}

func TestCodexFindsLiveAndArchivedRollouts(t *testing.T) {
	got, err := codexReader{}.files("testdata/codex", &listing{})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	want := []string{
		"testdata/codex/archived_sessions/rollout-2026-12-19T09-00-00-5a6b7c8d-3333-4e5f-a0b1-000000000004.jsonl",
		codexLive,
	}
	if !slices.Equal(got, want) {
		t.Fatalf("files = %q, want %q", got, want)
	}
}
