package agent

import (
	"errors"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/builtin/internal/compact"
	"github.com/this-is-tobi/rta/builtin/internal/timefmt"
	"github.com/this-is-tobi/rta/internal/agentlog"
	"github.com/this-is-tobi/rta/internal/grant"
	"github.com/this-is-tobi/rta/internal/render/theme"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// logEntry is `agent log <seq>`: the page of one call, and its keys in order.
func logEntry(t *testing.T, values map[string]any) (page map[string]string, keys []string) {
	t.Helper()
	v, err := run(t, "agent.log", values)
	if err != nil {
		t.Fatal(err)
	}
	kv, ok := v.(view.KeyValue)
	if !ok {
		t.Fatalf("one call is a %s, want a page of its own", view.TypeOf(v))
	}
	page = map[string]string{}
	for _, p := range kv.Pairs {
		page[p.Key] = p.Value
		keys = append(keys, p.Key)
	}
	return page, keys
}

// A line of the record leaves out the arguments, the code and the sentence, and
// the only way to them was every field of every call.
func TestOneCallOfTheRecordIsAPageOfItsOwn(t *testing.T) {
	defer compact.Pretend(true)()
	seed(t)
	appendRow(t, agentlog.Entry{Cap: "kv.get", Agent: "claude", Client: "claude-code", Session: "aaaa1111",
		Records: []string{"db-password"}, Args: map[string]any{"key": "db-password"},
		Outcome: agentlog.Refused, Auth: agentlog.Blocked, Code: "core.grant.required",
		Reason: "no active grant for kv.get db-password"})

	page, keys := logEntry(t, map[string]any{"seq": 7})
	for key, want := range map[string]string{
		"result": "refused · no grant", "seq": "7", "capability": "kv.get", "agent": "claude", "client": "claude-code",
		"session": "aaaa1111", "record": "db-password", "arguments": "key=db-password", "authorized": "blocked",
		"code": "core.grant.required", "why": "no active grant for kv.get db-password",
	} {
		if page[key] != want {
			t.Errorf("%s = %q, want %q", key, page[key], want)
		}
	}
	if keys[0] != "result" {
		t.Errorf("the page opens on %q, want what became of the call", keys[0])
	}
	// What the call did not have, and what the result has already said, are lines
	// to read past.
	for _, absent := range []string{"role", "credential", "profile", "outcome", "revealed"} {
		if v, ok := page[absent]; ok {
			t.Errorf("the page has a %s line, %q, that says nothing", absent, v)
		}
	}
	if at := page["at"]; !strings.HasPrefix(at, time.Now().Local().Format("2006-01-02 ")) || !strings.HasSuffix(at, "ago)") && !strings.HasSuffix(at, "(just now)") {
		t.Errorf("at = %q, want the day and the time here, and how long ago", at)
	}
}

// The list clips a call's arguments to a cell in every format, so the page of one
// call is where they are whole: an argument to a line for a person, and the list's
// own spelling for a program. A call that ran has no code and no sentence, and the
// page has no blank line for them.
func TestOneCallsArgumentsAreWhole(t *testing.T) {
	isolate(t)
	path := "/srv/" + strings.Repeat("deploy/", 12) + "values.yaml"
	appendRow(t, agentlog.Entry{Cap: "fs.hash", Args: map[string]any{"path": path, "algorithm": "sha256"},
		Outcome: agentlog.Ran, Auth: agentlog.Open})
	for terse, want := range map[bool]string{
		true:  "algorithm=sha256\npath=" + path,
		false: "algorithm=sha256 path=" + path,
	} {
		func() {
			defer compact.Pretend(terse)()
			page, keys := logEntry(t, map[string]any{"seq": 1})
			if page["arguments"] != want {
				t.Errorf("terse %v: arguments = %q, want %q", terse, page["arguments"], want)
			}
			if blank := slices.ContainsFunc(keys, func(k string) bool { return page[k] == "" }); terse && blank {
				t.Errorf("the page of a call that ran has a blank line: %v", page)
			}
		}()
	}
}

// A script reads the same fields under the same names whichever call it asks for,
// and they are the ones it reads in the list.
func TestAProgramIsGivenEveryFieldOfOneCall(t *testing.T) {
	seed(t)
	defer compact.Pretend(false)()
	_, keys := logEntry(t, map[string]any{"seq": 1})
	want := columnNames(logTable(t, map[string]any{"detail": true}))
	if !slices.Equal(keys, want) {
		t.Errorf("fields = %v\nwant     %v", keys, want)
	}
	page, _ := logEntry(t, map[string]any{"seq": 1})
	if _, err := time.Parse(time.RFC3339, page["at"]); err != nil {
		t.Errorf("at = %q, want the record's own instant: %v", page["at"], err)
	}
}

// The number is what names a call, so the list a person reads has to show it.
func TestTheCompactLogNumbersItsCalls(t *testing.T) {
	defer compact.Pretend(true)()
	seed(t)
	tbl := logTable(t, nil)
	if tbl.Columns[0].Name != "seq" || tbl.Columns[0].Role != view.RoleID {
		t.Fatalf("the first column is %+v, want the call's number, as its id", tbl.Columns[0])
	}
	if got := cell(t, tbl, 1, "seq"); got != "2" {
		t.Errorf("the second call is numbered %q", got)
	}
}

// In the TUI the row under the cursor is opened with enter, as in every list. The
// row fills each input that has a column's name, so the call arrives with its own
// agent and session beside its number, as the list shows them.
func TestTheLogsRowsOpenTheirOwnCall(t *testing.T) {
	defer compact.Pretend(true)()
	seed(t)
	appendRow(t, agentlog.Entry{Cap: "sys.cpu", Client: "claude-code", Session: "bbbb2222", Outcome: agentlog.Ran, Auth: agentlog.Open})
	appendRow(t, agentlog.Entry{Cap: "sys.mem", Outcome: agentlog.Ran, Auth: agentlog.Open})
	appendRow(t, agentlog.Entry{Cap: "sys.cpu", Client: "claude-code", Session: "cccc3333", Outcome: agentlog.Ran, Auth: agentlog.Open})
	appendRow(t, agentlog.Entry{Cap: "sys.cpu", Client: "claude-code", Session: "bbbb2222", Outcome: agentlog.Ran, Auth: agentlog.Open})

	c := capability(t, "agent.log")
	at := slices.IndexFunc(c.Actions, func(a plugin.Action) bool { return a.Key == "enter" })
	if at < 0 {
		t.Fatal("enter does nothing on a call of the record")
	}
	a := c.Actions[at]
	if a.Target != "agent.log" || a.Source != plugin.ActionRow || !a.Bare {
		t.Errorf("enter is %+v, want it to open the row's own call without a form", a)
	}

	tbl := logTable(t, nil)
	filled := 0
	for _, row := range tbl.Rows {
		values := map[string]any{}
		for i, col := range tbl.Columns {
			if slices.ContainsFunc(c.Inputs, func(f plugin.Field) bool { return f.Name == col.Name }) {
				values[col.Name] = row[i]
			}
		}
		filled = max(filled, len(values))
		seq, err := strconv.Atoi(row[0])
		if err != nil {
			t.Fatal(err)
		}
		values["seq"] = seq
		if page, _ := logEntry(t, values); page["seq"] != row[0] {
			t.Errorf("the row %q opens call %q", row, page["seq"])
		}
	}
	if filled != 3 {
		t.Fatalf("a row filled %d inputs, want its number, its agent and its session", filled)
	}
}

func TestACallTheRecordDoesNotHoldSaysWhatItHolds(t *testing.T) {
	seed(t)
	for _, tc := range []struct {
		name   string
		values map[string]any
		code   string
		says   []string
	}{
		{"past the newest", map[string]any{"seq": 99}, "agent.log.unknown", []string{"no call 99", "newest is 6"}},
		{"beside a filter it does not pass", map[string]any{"seq": 1, "refused": true}, "agent.log.filtered", []string{"call 1 is in the record", "`rta agent log 1` alone"}},
		{"beside a cursor past it", map[string]any{"seq": 2, "after": 4}, "agent.log.filtered", []string{"call 2 is in the record"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := run(t, "agent.log", tc.values)
			var ve *view.Error
			if !errors.As(err, &ve) || ve.Code != tc.code || ve.Input != "seq" {
				t.Fatalf("err = %#v, want %s about seq", err, tc.code)
			}
			for _, want := range tc.says {
				if !strings.Contains(ve.Message+" "+ve.Hint, want) {
					t.Errorf("%q, %q: want it to say %q", ve.Message, ve.Hint, want)
				}
			}
		})
	}
}

func TestACallOfAnEmptyRecordSaysThatItIsEmpty(t *testing.T) {
	isolate(t)
	_, err := run(t, "agent.log", map[string]any{"seq": 1})
	var ve *view.Error
	if !errors.As(err, &ve) || ve.Code != "agent.log.unknown" || !strings.Contains(ve.Message, "no call has arrived") {
		t.Errorf("err = %#v, want to be told that no call has arrived", err)
	}
}

// A number between two the record holds is a line somebody took out, and is not
// the same news as one that was never written.
func TestACallMissingFromTheMiddleIsSaidToBeMissing(t *testing.T) {
	seed(t)
	raw, err := os.ReadFile(agentlog.Path())
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.SplitAfter(string(raw), "\n")
	if err := os.WriteFile(agentlog.Path(), []byte(strings.Join(slices.Delete(lines, 2, 3), "")), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = run(t, "agent.log", map[string]any{"seq": 3})
	var ve *view.Error
	if !errors.As(err, &ve) || ve.Code != "agent.log.missing" {
		t.Fatalf("err = %#v, want agent.log.missing", err)
	}
	if !strings.Contains(ve.Message, "call 3 is missing") || !strings.Contains(ve.Hint, "detail") {
		t.Errorf("%q, %q: want it said that call 3 is missing, and what checks the record", ve.Message, ve.Hint)
	}
}

// What the record starts at is where retention, or a cut, left it: a call from
// before it is gone with everything around it, and not from between two others.
func TestACallFromBeforeTheRecordStartsIsSaidToBeGone(t *testing.T) {
	seed(t)
	raw, err := os.ReadFile(agentlog.Path())
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.SplitAfter(string(raw), "\n")
	if err := os.WriteFile(agentlog.Path(), []byte(strings.Join(lines[2:], "")), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err = run(t, "agent.log", map[string]any{"seq": 1})
	var ve *view.Error
	if !errors.As(err, &ve) || ve.Code != "agent.log.unknown" || !strings.Contains(ve.Message, "starts at 3") {
		t.Errorf("err = %#v, want to be told where the record starts", err)
	}
}

func TestOneCallsTimeIsTheReadersOwn(t *testing.T) {
	defer compact.Pretend(true)()
	far := time.FixedZone("far", 11*3600)
	was := timefmt.Zone
	timefmt.Zone = func() *time.Location { return far }
	defer func() { timefmt.Zone = was }()
	seed(t)
	page, _ := logEntry(t, map[string]any{"seq": 1})
	at, _, _ := strings.Cut(page["at"], " (")
	when, err := time.ParseInLocation("2006-01-02 15:04:05", at, far)
	if err != nil || time.Since(when).Abs() > time.Hour {
		t.Errorf("at = %q, want the time where the reader is (%v)", page["at"], err)
	}
}

// A number says nothing to choose by, so each is offered with what it was, the
// newest first.
func TestTheNumberCompletesWithWhatEachCallWas(t *testing.T) {
	seed(t)
	appendRow(t, agentlog.Entry{Cap: "kv.get", Records: []string{"db-password"}, Outcome: agentlog.Refused,
		Auth: agentlog.Blocked, Code: "core.grant.required"})
	inputs := capability(t, "agent.log").Inputs
	at := slices.IndexFunc(inputs, func(f plugin.Field) bool { return f.Name == "seq" })
	if inputs[at].Suggest == nil {
		t.Fatal("the number completes with nothing")
	}
	offered := inputs[at].Suggest(t.Context(), plugin.NewRequest(nil, false, false))
	if len(offered) != 7 || !strings.HasPrefix(offered[0], "7\tkv.get db-password · refused · no grant, ") || !strings.HasPrefix(offered[6], "1\t") {
		t.Errorf("offered %q, want the seven calls, the newest first and each with what it was", offered)
	}
}

// One call's page grades the fields its list grades and no other: the arguments an
// agent gave and the sentence it was refused with are quoted, whatever they begin
// with.
func TestACallsPageGradesWhatItsColumnsDo(t *testing.T) {
	defer compact.Pretend(true)()
	seed(t)
	appendRow(t, agentlog.Entry{Cap: "kv.get", Agent: "failover", Client: "claude-code", Session: "aaaa1111",
		Records: []string{"ready"}, Args: map[string]any{"ok": true},
		Outcome: agentlog.Refused, Auth: agentlog.Blocked, Code: "core.grant.required", Reason: "ok, no active grant"})
	v, err := run(t, "agent.log", map[string]any{"seq": 7})
	if err != nil {
		t.Fatal(err)
	}
	kv := v.(view.KeyValue)
	for i, p := range kv.Pairs {
		want := theme.StatusNeutral
		if p.Key == "result" {
			want = theme.StatusWarn
		}
		if got := theme.ClassifyStatus(kv.GradeWord(i)); got != want && p.Key != "authorized" {
			t.Errorf("%s %q is drawn as %v, want %v", p.Key, p.Value, got, want)
		}
	}
}

// The page of a refusal a grant answers hands over the command that issues it, by the
// call's number: the capability, the record, the profile and the agent are four things
// to type again, and one to get wrong. Only where it issues one, and only for a person
// at a command line: a program has the fields, and a screen has the key.
func TestThePageOfARefusalNamesTheGrantItLacked(t *testing.T) {
	defer compact.Pretend(true)()
	isolate(t)
	call := func(records ...string) agentlog.Entry { return refusedForAGrant("kv.get", records...) }
	of := func(e agentlog.Entry, change func(*agentlog.Entry)) agentlog.Entry {
		change(&e)
		return e
	}
	const line = "to allow it"
	for name, tc := range map[string]struct {
		call agentlog.Entry
		says bool
	}{
		"a record":      {call("db"), true},
		"a folder":      {call("prod/"), false},
		"a masked one":  {call("https://***@h/x"), false},
		"no name":       {of(call("db"), func(e *agentlog.Entry) { e.Agent = "" }), false},
		"one declined":  {of(call("db"), func(e *agentlog.Entry) { e.Auth, e.Code = agentlog.Denied, "core.consent.declined" }), false},
		"one that ran":  {of(call("db"), func(e *agentlog.Entry) { e.Outcome, e.Auth, e.Code = agentlog.Ran, agentlog.Live, "" }), false},
		"one malformed": {of(call("db"), func(e *agentlog.Entry) { e.Code = "core.mcp.badargs" }), false},
	} {
		appendRow(t, tc.call)
		last, err := agentlog.Read(1)
		if err != nil {
			t.Fatal(err)
		}
		page, keys := logEntry(t, map[string]any{"seq": int(last[0].Seq)})
		want := ""
		if tc.says {
			want = "rta grant allow --from " + strconv.FormatInt(last[0].Seq, 10)
			if keys[1] != line {
				t.Errorf("%s: the page opens on %q, want the command under the result", name, keys[:2])
			}
		}
		if page[line] != want {
			t.Errorf("%s: %s = %q, want %q", name, line, page[line], want)
		}
	}
	appendRow(t, call("other"))
	last, _ := agentlog.Read(1)
	seq := map[string]any{"seq": int(last[0].Seq)}
	v, err := capability(t, "agent.log").Run(t.Context(), plugin.NewRequest(seq, false, false).WithSurface(plugin.SurfaceTUI))
	if err != nil {
		t.Fatal(err)
	}
	if slices.ContainsFunc(v.(view.KeyValue).Pairs, func(p view.Pair) bool { return p.Key == line }) {
		t.Error("the screen's page spells a command, where it has a key")
	}
	func() {
		defer compact.Pretend(false)()
		if page, _ := logEntry(t, seq); page[line] != "" {
			t.Errorf("a program is handed %q among the call's fields", page[line])
		}
	}()
	// Granted by now, the command would answer that there is nothing to issue.
	now := time.Now()
	if verr := grant.Issue(grant.Grant{Target: "kv.get", Agent: "claude", Scope: "other", Issued: now, Expires: now.Add(time.Hour)}, true); verr != nil {
		t.Fatal(verr)
	}
	if page, _ := logEntry(t, seq); page[line] != "" {
		t.Errorf("a call that is granted by now is offered %q", page[line])
	}
}

// The letter that approves a parked call with its grant and answers a row of the
// overview issues the grant of a refused call from the log, read before it is issued,
// and by the call's number: a row's cells are masked and cut to be read.
func TestARefusedCallAnswersTheLetterThatAllows(t *testing.T) {
	actions := capability(t, "agent.log").Actions
	at := slices.IndexFunc(actions, func(a plugin.Action) bool { return a.Key == "a" })
	if at < 0 {
		t.Fatal("no a on the log")
	}
	if a := actions[at]; a.Target != "grant.allow" || a.Label != "allow" || a.Bare || a.Source != plugin.ActionRow || len(a.Seed) != 1 || a.Seed["from"] != "seq" {
		t.Errorf("a on the log is %+v, want grant.allow's form for the call's number", a)
	}
}
