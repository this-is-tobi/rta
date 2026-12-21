package usage

import (
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

const copilotSession = "7d1e5b20-2222-4c3d-9e4f-000000000002"

var copilotFixture = filepath.Join("testdata/copilot/session-state", copilotSession, "events.jsonl")

func readCopilot(t *testing.T) *recorder {
	t.Helper()
	var r recorder
	readAll(t, copilotReader{}, copilotFixture, &File{}, r.sink(nil))
	return &r
}

func (r *recorder) byModel(model string) Counts {
	var c Counts
	for _, a := range r.adds {
		if a.k.Model == model {
			c.Add(a.c)
		}
	}
	return c
}

func TestCopilotInputExcludesItsCacheTokens(t *testing.T) {
	r := readCopilot(t)
	got := r.byModel("claude-opus-5.5")
	want := Counts{Calls: 1, Input: 300, Read: 600, Write5m: 100, Output: 50, Reasoning: 20}
	if got != want {
		t.Fatalf("the plan call = %+v, want %+v", got, want)
	}
}

func TestCopilotOwnKeyCallsAreOwnKey(t *testing.T) {
	r := readCopilot(t)
	for _, a := range r.adds {
		want := ProviderPlan
		if a.k.Model == "mirai/code" {
			want = ProviderOwnKey
		}
		if a.k.Provider != want {
			t.Fatalf("model %q is on %q, want %q", a.k.Model, a.k.Provider, want)
		}
		if a.k.CLI != "copilot" || a.k.Session != copilotSession || a.k.Project != "/work/app" {
			t.Fatalf("a row's key = %+v", a.k)
		}
	}
}

// A Copilot call whose prompt is past its model's long-context threshold is
// priced at the long tier. The prompt is Copilot's inputTokens, which counts
// the cache: a call of 300 new tokens on 700 cached ones sent the model 1000.
func TestALongCopilotPromptIsItsOwnTier(t *testing.T) {
	var r recorder
	readAll(t, copilotReader{}, copilotFixture, &File{}, r.sink(func(model string) int64 {
		if model == "mirai/code" {
			return 0
		}
		return 900
	}))
	want := map[string]string{"claude-opus-5.5": TierLong, "gpt-6.1-sol": TierLong, "mirai/code": ""}
	for _, a := range r.adds {
		if a.k.Model == "" {
			continue
		}
		if a.k.Tier != want[a.k.Model] {
			t.Errorf("%s is on tier %q, want %q", a.k.Model, a.k.Tier, want[a.k.Model])
		}
	}
}

func TestCopilotCreditsComeFromItsCheckpoints(t *testing.T) {
	r := readCopilot(t)
	if got := r.total().NanoAIU; got != 3_500_000_000 {
		t.Fatalf("credits = %d nano, want 3.5e9 (the last total, not the calls' own figures)", got)
	}
	var hours []string
	for _, a := range r.adds {
		if a.c.NanoAIU != 0 {
			if a.k.Model != "" || a.k.Provider != ProviderPlan {
				t.Fatalf("credits counted under %+v, want the plan with no model", a.k)
			}
			hours = append(hours, fmt.Sprintf("%s=%d", a.at.Format("15:04"), a.c.NanoAIU))
		}
	}
	if fmt.Sprint(hours) != "[10:10=1000000000 10:40=2000000000 11:05=500000000]" {
		t.Fatalf("credits by event = %v", hours)
	}
}

func TestCopilotPremiumRequestsComeFromItsCheckpoints(t *testing.T) {
	r := readCopilot(t)
	if got := r.total().Premium; got != 5 {
		t.Fatalf("premium requests = %v, want 5", got)
	}
}

func TestARecordWithoutAnApiCallIdStillCountsOnce(t *testing.T) {
	r := readCopilot(t)
	if got := r.total().Calls; got != 3 {
		t.Fatalf("calls = %d, want 3 (the repeated usageId once)", got)
	}
	if got := r.byModel("mirai/code").Calls; got != 1 {
		t.Fatalf("own-key calls = %d, want 1", got)
	}
}

func TestACopilotTotalThatStartsOverIsNotNegative(t *testing.T) {
	path := writeLines(t,
		`{"type":"session.usage_checkpoint","data":{"totalNanoAiu":4000000000,"totalPremiumRequests":4},"timestamp":"2026-12-20T10:00:00.000Z"}`+"\n",
		`{"type":"session.usage_checkpoint","data":{"totalNanoAiu":1000000000,"totalPremiumRequests":1},"timestamp":"2026-12-20T11:00:00.000Z"}`+"\n",
	)
	var r recorder
	st := &File{}
	readAll(t, copilotReader{}, path, st, r.sink(nil))
	if got := r.total(); got.NanoAIU != 5_000_000_000 || got.Premium != 5 {
		t.Fatalf("totals = %+v, want 5e9 nano and 5 premium (a total that went down started over)", got)
	}
}

func TestACopilotQuotaRefusalIsKept(t *testing.T) {
	r := readCopilot(t)
	if len(r.refusals) != 1 {
		t.Fatalf("refusals = %+v, want the quota one only", r.refusals)
	}
	got := r.refusals[0]
	if got.CLI != "copilot" || got.Window != "quota" || got.Root != "/r" ||
		!got.At.Equal(time.Date(2026, 12, 20, 11, 0, 0, 0, time.UTC)) ||
		!got.Resets.Equal(time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("refusal = %+v, want copilot quota at 11:00, resetting on the 1st at 00:00 UTC", got)
	}
}

func TestCopilotFindsItsSessions(t *testing.T) {
	got, err := copilotReader{}.files("testdata/copilot", &listing{})
	if err != nil || len(got) != 1 || got[0] != copilotFixture {
		t.Fatalf("files = %q, %v; want the one session", got, err)
	}
}
