package toolcall

import (
	"encoding/json"
	"math"
	"slices"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
)

// Direct tests for the MCP argument-validation boundary itself, rather than
// only indirectly through internal/mcp's black-box bridge tests — the gap
// that once let Options on a number go unenforced here: internal/mcp's own
// tests never happened to exercise that shape, so nothing failed either.

func field(name string, typ plugin.FieldType, opts ...string) plugin.Field {
	return plugin.Field{Name: name, Type: typ, Options: opts}
}

func TestValidateAcceptsDeclaredFieldsAndRejectsUnknownOnes(t *testing.T) {
	c := plugin.Capability{ID: "x.y", Inputs: []plugin.Field{
		{Name: "host", Type: plugin.String},
		{Name: "count", Type: plugin.Int},
	}}
	if verr := Validate(c, false, map[string]any{"host": "h", "count": float64(3)}); verr != nil {
		t.Fatalf("a well-formed call was refused: %v", verr)
	}
	verr := Validate(c, false, map[string]any{"host": "h", "extra": "surprise"})
	if verr == nil || !strings.Contains(verr.Message, "extra") {
		t.Fatalf("an unknown argument was not refused by name: %v", verr)
	}
}

// The list of what a tool takes is the answer to "unknown argument", and it is
// the list the schema publishes: `profile` is in it where the operator has a
// connection for the tool's area, and nowhere else. A tool that can run
// against a connection but has none configured has no such argument, and a
// call that names one is refused like any other name the tool has not got —
// it was let through to the grant gate, which named a command the operator's
// CLI rejects.
func TestTheAcceptedArgumentsNameProfileOnlyWhereTheToolTakesOne(t *testing.T) {
	c := plugin.Capability{ID: "db.status", Inputs: []plugin.Field{
		{Name: "schema", Type: plugin.String},
		{Name: "host", Type: plugin.String, Default: "localhost", Config: "host", Local: true},
	}}
	verr := Validate(c, TakesProfile(c, []string{"staging"}), map[string]any{"bogus": 1})
	if verr == nil || !strings.Contains(verr.Hint, "accepted arguments: schema, profile") {
		t.Errorf("hint = %v, want schema and profile named", verr)
	}
	if verr := Validate(c, TakesProfile(c, nil), map[string]any{"bogus": 1}); verr == nil ||
		verr.Hint != "accepted arguments: schema" {
		t.Errorf("a tool with no connection configured was told it takes a profile: %v", verr)
	}
	verr = Validate(c, TakesProfile(c, nil), map[string]any{"profile": "staging"})
	if verr == nil || verr.Code != "core.mcp.badargs" || verr.Message != `unknown argument: "profile"` ||
		verr.Hint != "accepted arguments: schema" {
		t.Errorf("a profile named where none is configured: %v, want an unknown argument", verr)
	}
	plain := plugin.Capability{ID: "x.y", Inputs: []plugin.Field{{Name: "host", Type: plugin.String}}}
	if verr := Validate(plain, TakesProfile(plain, []string{"staging"}), map[string]any{"bogus": 1}); verr == nil ||
		strings.Contains(verr.Hint, "profile") {
		t.Errorf("a tool nothing can connect was told it takes a profile: %v", verr)
	}
}

// Tool names are snake_case and argument names kebab-case, and the other
// spelling is the one a model reaches for: it is refused still, and told which
// declared argument it is a spelling of rather than only the whole list. A
// Local input is not declared to a caller, so its kebab-case name is never
// offered back as the spelling of anything.
func TestAnArgumentInTheOtherSpellingIsToldItsName(t *testing.T) {
	c := plugin.Capability{ID: "kv.rename", Inputs: []plugin.Field{
		{Name: "key", Type: plugin.String},
		{Name: "new-name", Type: plugin.String},
		{Name: "secret-file", Type: plugin.Path, Local: true},
	}}
	verr := Validate(c, false, map[string]any{"key": "a", "new_name": "b"})
	want := `"new_name" is spelled "new-name"; accepted arguments: key, new-name`
	if verr == nil || verr.Code != "core.mcp.badargs" || verr.Hint != want {
		t.Errorf("new_name: %v, want the hint %q", verr, want)
	}
	verr = Validate(c, false, map[string]any{"key": "a", "secret_file": "x"})
	if verr == nil || strings.Contains(verr.Hint, "secret-file") {
		t.Errorf("secret_file: %v, want no hint naming the Local input", verr)
	}
}

func TestValidateRejectsAWrongTypeByName(t *testing.T) {
	c := plugin.Capability{ID: "x.y", Inputs: []plugin.Field{{Name: "count", Type: plugin.Int}}}
	verr := Validate(c, false, map[string]any{"count": "not a number"})
	if verr == nil || !strings.Contains(verr.Message, "count") {
		t.Fatalf("a wrong-typed argument was not refused by name: %v", verr)
	}
}

func TestValidateAcceptsTheHostInjectedDetailAndProfileFields(t *testing.T) {
	// Scope: the field a grant is checked against — never itself
	// profile-fillable (see plugin.ProfileFillable), so a second,
	// Config-keyed field is what actually makes Profilable(c) true here.
	c := plugin.Capability{ID: "x.y", Detailed: true, Scope: "key",
		Inputs: []plugin.Field{
			{Name: "key", Type: plugin.String},
			{Name: "endpoint", Type: plugin.String, Config: "endpoint"},
		}}
	if verr := Validate(c, true, map[string]any{"detail": true, "profile": "staging"}); verr != nil {
		t.Fatalf("the host's own injected fields were refused: %v", verr)
	}
	if verr := Validate(c, false, map[string]any{"detail": "not a bool"}); verr == nil {
		t.Fatal("a wrong-typed detail flag was accepted")
	}
}

// A Local field is not in the schema, so a value under its name is a guess at
// an input the tool hides. It was accepted and dropped, which is what told a
// model the input was there: a name the tool has not got is refused. Refused
// as one now, in the same words and with the same list of what it does take,
// so the two cannot be told apart, and its value is not type-checked either.
func TestValidateRefusesALocalFieldAsAnyNameTheToolDoesNotHave(t *testing.T) {
	c := plugin.Capability{ID: "x.y", Inputs: []plugin.Field{
		{Name: "identity", Type: plugin.Path, Local: true},
		{Name: "limit", Type: plugin.Int},
	}}
	local := Validate(c, false, map[string]any{"identity": 12345})
	typo := Validate(c, false, map[string]any{"idenity": 12345})
	if local == nil || typo == nil {
		t.Fatalf("a name the tool does not take was accepted: local=%v typo=%v", local, typo)
	}
	if local.Code != "core.mcp.badargs" || local.Hint != typo.Hint {
		t.Errorf("a Local name is told from a typo: %q %q against %q %q", local.Code, local.Hint, typo.Code, typo.Hint)
	}
	if strings.Contains(local.Hint, "identity") {
		t.Errorf("the list of what the tool takes names its hidden input: %q", local.Hint)
	}
	if strings.ReplaceAll(local.Message, "identity", "idenity") != typo.Message {
		t.Errorf("the refusals differ beyond the name: %q against %q", local.Message, typo.Message)
	}
}

func TestRequireEnforcesRequiredFieldsAndExemptsLocalOnes(t *testing.T) {
	c := plugin.Capability{ID: "x.y", Inputs: []plugin.Field{
		{Name: "key", Type: plugin.String, Required: true},
		{Name: "identity", Type: plugin.Path, Local: true, Required: true},
	}}
	verr := Require(c, map[string]any{}, false)
	if verr == nil || verr.Code != "core.input.missing" || verr.Message != "the `x_y` tool needs the \"key\" argument" {
		t.Fatalf("a missing required field: %v", verr)
	}
	// A Local field declared Required must not make the capability
	// permanently uncallable — it can never arrive from the caller.
	if verr := Require(c, map[string]any{"key": "k"}, false); verr != nil {
		t.Fatalf("a required Local field blocked an otherwise complete call: %v", verr)
	}
	// Sent with nothing in it is not given: the handler would read it
	// exactly as it reads an argument left out.
	if verr := Require(c, map[string]any{"key": ""}, false); verr == nil || verr.Code != "core.input.missing" {
		t.Errorf("an empty required argument: %v", verr)
	}
}

// With a profile named, an input the profile may fill is left to the check in
// front of the handler, which runs once the profile is laid on: the profile is
// resolved after consent, so here it has filled nothing yet. An input no
// profile can fill is still the caller's to send.
func TestRequireLeavesToTheGuardWhatANamedProfileMayFill(t *testing.T) {
	c := plugin.Capability{ID: "db.query", Inputs: []plugin.Field{
		{Name: "database", Type: plugin.String, Required: true, Config: "database"},
		{Name: "sql", Type: plugin.String, Required: true},
	}}
	if verr := Require(c, map[string]any{"sql": "select 1"}, false); verr == nil {
		t.Error("with no profile named, a missing database was accepted")
	}
	if verr := Require(c, map[string]any{"sql": "select 1"}, true); verr != nil {
		t.Errorf("with a profile named, the database it may fill was refused: %v", verr)
	}
	if verr := Require(c, map[string]any{}, true); verr == nil || !strings.Contains(verr.Message, `"sql"`) {
		t.Errorf("with a profile named, the sql no profile fills: %v", verr)
	}
}

// A default is published for the value a call leaving the input out gets.
// An empty one gets it nothing — the handler reads "" or no list exactly as
// it reads an input nobody gave — so "default": "" told an agent there was a
// value where there is none, and beside "required" contradicted the list it
// sat under. A false or a zero is a value, and is published.
func TestAnEmptyDefaultIsNotPublished(t *testing.T) {
	c := plugin.Capability{ID: "x.y", Inputs: []plugin.Field{
		{Name: "text", Type: plugin.String, Default: ""},
		{Name: "list", Type: plugin.StringSlice, Default: []string{}},
		{Name: "none", Type: plugin.StringSlice, Default: []string(nil)},
		{Name: "host", Type: plugin.String, Default: "localhost"},
		{Name: "tags", Type: plugin.StringSlice, Default: []string{"a"}},
		{Name: "tls", Type: plugin.Bool, Default: false},
		{Name: "count", Type: plugin.Int, Default: 0},
	}}
	props := InputSchema(c, nil, nil)["properties"].(map[string]any)
	for name, want := range map[string]bool{
		"text": false, "list": false, "none": false,
		"host": true, "tags": true, "tls": true, "count": true,
	} {
		if _, published := props[name].(map[string]any)["default"]; published != want {
			t.Errorf("%s: default published = %v, want %v", name, published, want)
		}
	}
}

// An input the CLI reads from a pipe when it is left out is required here,
// where there is no pipe. codec_jwt {} reached the handler, which could only
// answer that there was no token, while the tool description told the agent
// a missing token was read from standard input; the schema now lists it and
// the call is refused before anything runs.
func TestAPipedInputIsRequiredOverMCP(t *testing.T) {
	c := plugin.Capability{ID: "codec.jwt", Inputs: []plugin.Field{
		{Name: "token", Type: plugin.Secret, Positional: true, Piped: true},
		{Name: "key", Type: plugin.Secret},
	}}
	if got, _ := InputSchema(c, nil, nil)["required"].([]string); !slices.Equal(got, []string{"token"}) {
		t.Errorf("required = %v, want [token]", got)
	}
	verr := Require(c, map[string]any{}, false)
	if verr == nil || verr.Code != "core.input.missing" || !strings.Contains(verr.Message, `needs the "token" argument`) {
		t.Errorf("a call leaving the token out: %v", verr)
	}
	if verr := Require(c, map[string]any{"token": "eyJ"}, false); verr != nil {
		t.Errorf("a call giving it was refused: %v", verr)
	}
}

// The schema's "required" list is the one Require holds a call to, input by
// input: an input is listed when a call leaving it out is refused for it, and
// only then. Built from the declaration alone, it listed an input the
// operator's config gives and one a declared default fills, so a client
// validating arguments against the schema refused to send a call rta runs.
// Held to Require over what Resolve lays, which is what the bridge does with
// a call, rather than to a second account of the list written here.
func TestTheSchemaRequiresWhatACallIsRefusedFor(t *testing.T) {
	c := plugin.Capability{ID: "db.query", Inputs: []plugin.Field{
		{Name: "database", Type: plugin.String, Required: true, Config: "conn.database"},
		{Name: "schema", Type: plugin.String, Required: true, Config: "schema", Default: "public"},
		{Name: "limit", Type: plugin.Int, Required: true, Config: "limit"},
		{Name: "tags", Type: plugin.StringSlice, Required: true, Config: "tags"},
		{Name: "sql", Type: plugin.String, Required: true, Default: "select 1"},
		{Name: "token", Type: plugin.Secret, Positional: true, Piped: true},
		{Name: "host", Type: plugin.String, Required: true, Local: true, Config: "host"},
		{Name: "note", Type: plugin.String},
	}}
	sample := func(f plugin.Field) any {
		switch f.Type {
		case plugin.Int:
			return 1
		case plugin.StringSlice:
			return []any{"a"}
		}
		return "x"
	}
	for name, tc := range map[string]struct {
		config map[string]any
		want   []string
	}{
		"no config": {nil, []string{"database", "limit", "tags", "token"}},
		// A zero is a value; so is a list with something in it.
		"the config gives each": {map[string]any{
			"conn": map[string]any{"database": "app"}, "limit": uint64(0), "tags": []any{"a"}, "host": "db",
		}, []string{"token"}},
		// Empty text and an empty list are nothing given, a key with no value
		// and a block where a value goes are no value at all — and the empty
		// text is laid over schema's default, so the call is refused for it.
		"the config gives nothing": {map[string]any{
			"conn": map[string]any{"database": map[string]any{"x": "y"}}, "schema": "", "limit": nil, "tags": []any{},
		}, []string{"database", "schema", "limit", "tags", "token"}},
		// A call leaving it out is refused for the value, in words for the
		// operator who wrote it, and not as missing.
		"the wrong type": {map[string]any{"conn": map[string]any{"database": uint64(5)}},
			[]string{"limit", "tags", "token"}},
	} {
		got, _ := InputSchema(c, nil, tc.config)["required"].([]string)
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: required = %v, want %v", name, got, tc.want)
		}
		for _, f := range c.Inputs {
			if f.Local {
				continue
			}
			others := map[string]any{}
			for _, g := range c.Inputs {
				if g.Name != f.Name && !g.Local {
					others[g.Name] = sample(g)
				}
			}
			refused := Require(c, plugin.Resolve(c, plugin.Inputs{Caller: others, Config: tc.config}), false) != nil
			if listed := slices.Contains(got, f.Name); listed != refused {
				t.Errorf("%s: %s is listed as required = %v, and a call leaving it out is refused = %v",
					name, f.Name, listed, refused)
			}
		}
	}
}

// 9223372036854775807 in a JSON body decodes to 2^63, one past int64. The
// integer check converted before it compared, and on arm64 int64(2^63)
// saturates to MaxInt64, whose float64 is 2^63 again — so the value passed
// as an integer that nothing downstream could read, and `net_ping` with it
// reached a handler as a timeout of 0. The edges of int64 itself still pass.
// A channel that hands Validate a float64 rather than Decode's exact number
// is still held to that.
func TestValidateRefusesAnIntegerPastWhatInt64Holds(t *testing.T) {
	c := plugin.Capability{ID: "x.y", Inputs: []plugin.Field{{Name: "timeout", Type: plugin.Int}}}
	for _, n := range []float64{1 << 63, -(1 << 64), 1e300, math.Inf(1), math.NaN(), 1.5} {
		if verr := Validate(c, false, map[string]any{"timeout": n}); verr == nil {
			t.Errorf("%v was accepted as an integer", n)
		}
	}
	for _, n := range []float64{-(1 << 63), 1<<63 - 1024, 0} {
		if verr := Validate(c, false, map[string]any{"timeout": n}); verr != nil {
			t.Errorf("%v was refused: %v", n, verr)
		}
	}
}

// {"encoding": "HEX"} was a string, missed the enum, and was hinted "encoding
// expects a string" — true, and nothing a model could correct. An enum miss
// names the enum; a wrong type still names the type.
func TestAnEnumMissIsHintedWithTheEnum(t *testing.T) {
	c := plugin.Capability{ID: "gen.token", Inputs: []plugin.Field{
		field("encoding", plugin.String, "hex", "base64"),
		field("tags", plugin.StringSlice, "red", "blue"),
	}}
	for _, args := range []map[string]any{{"encoding": "HEX"}, {"tags": []any{"red", "Blue"}}} {
		verr := Validate(c, false, args)
		if verr == nil || !strings.Contains(verr.Hint, "one of") || strings.Contains(verr.Hint, "expects") {
			t.Errorf("%v: %v", args, verr)
		}
	}
	// Named as the refusal above it names the input, an argument.
	verr := Validate(c, false, map[string]any{"encoding": "HEX"})
	if want := `the "encoding" argument takes one of hex, base64, spelled exactly as listed`; verr == nil || verr.Hint != want {
		t.Errorf("an option miss is hinted %v, want %q", verr, want)
	}
	verr = Validate(c, false, map[string]any{"encoding": 3.0})
	if verr == nil || verr.Hint != `the "encoding" argument expects a string` {
		t.Errorf("a wrong type: %v", verr)
	}
}

// A list sent to an input that is one comma-separated string, or a number sent
// to one that is text, was told "expects a string" and nothing of what string:
// the input's own help is the half of the answer the type does not carry.
func TestAShapeRefusalHandsOnTheInputsOwnHelp(t *testing.T) {
	c := plugin.Capability{ID: "net.port", Inputs: []plugin.Field{
		{Name: "ports", Type: plugin.String, Help: "ports and ranges, comma-separated: 22,80,8000-8010"},
	}}
	verr := Validate(c, false, map[string]any{"ports": []any{"22", "80"}})
	want := `the "ports" argument expects a string: ports and ranges, comma-separated: 22,80,8000-8010`
	if verr == nil || verr.Hint != want {
		t.Errorf("a list for a string: %v, want the hint %q", verr, want)
	}
}

// A shape refusal names the input as an agent's schema does, an argument, the
// way the host's own refusals of the same call name it: "encoding: must be a
// string" read as a field of something else, and beside the tool's other
// refusals as the one input spelled another way.
func TestAShapeRefusalNamesTheArgument(t *testing.T) {
	c := plugin.Capability{ID: "gen.token", Inputs: []plugin.Field{{Name: "encoding", Type: plugin.String}}}
	verr := Validate(c, false, map[string]any{"encoding": 3.0})
	if verr == nil || verr.Code != "core.mcp.badargs" {
		t.Fatalf("a number for a string: %v", verr)
	}
	if want := `the "encoding" argument must be a string, got a number`; verr.Message != want {
		t.Errorf("message = %q, want %q", verr.Message, want)
	}
}

// The same mistake answers with the same code on every surface. An option
// miss was core.mcp.badargs over MCP and core.input.option on the CLI, and a
// number outside its range was refused only after the grant gate had spent a
// use on it and the operator had been asked to approve it; both are the
// host's refusal now, in the host's words, before either.
func TestAnOptionOrRangeMissIsTheHostsRefusal(t *testing.T) {
	one := 1
	most := 1024
	c := plugin.Capability{ID: "gen.password", Inputs: []plugin.Field{
		field("encoding", plugin.String, "hex", "base64"),
		{Name: "length", Type: plugin.Int, Min: one, Max: most},
		{Name: "count", Type: plugin.Int},
	}}
	cases := []struct {
		raw, code, says string
	}{
		{`{"encoding": "nope"}`, "core.input.option",
			"the `gen_password` tool takes one of hex, base64 for the \"encoding\" argument, not \"nope\""},
		{`{"length": 0}`, "core.input.range",
			"the `gen_password` tool takes a whole number from 1 to 1024 for the \"length\" argument, not 0"},
		// Exactly the number sent. A float64 held neither end: int64's
		// largest was refused as "past what an integer holds", one below its
		// smallest was quoted back as a number nobody sent, and a large one
		// in range of int64 came back rounded.
		{`{"length": 9223372036854775807}`, "core.input.range", "not 9223372036854775807"},
		{`{"length": -9223372036854775809}`, "core.input.range", "not -9223372036854775809"},
		{`{"length": 9223372036854775000}`, "core.input.range", "not 9223372036854775000"},
		{`{"length": 1e400}`, "core.input.range", "not 1e400"},
		// Unbounded, an integer past what the host reads is the host's
		// type refusal, quoting it the same way.
		{`{"count": 18446744073709551616}`, "core.input.type", "not 18446744073709551616"},
	}
	for _, tc := range cases {
		values, err := Decode([]byte(tc.raw))
		if err != nil {
			t.Fatalf("%s: %v", tc.raw, err)
		}
		verr := Validate(c, false, values)
		if verr == nil || verr.Code != tc.code || !strings.Contains(verr.Message, tc.says) {
			t.Errorf("%s: %v, want %s saying %q", tc.raw, verr, tc.code, tc.says)
		}
	}
}

// A whole number is an integer however it is written, as JSON Schema's
// "integer" says: a client that serialises every number as a double sends
// 3.0, and one that shortens sends 1e2. Both reach the handler as what they
// are, and a fraction is still refused as not one.
func TestAWholeNumberIsAnIntegerHoweverItIsWritten(t *testing.T) {
	c := plugin.Capability{ID: "x.y", Inputs: []plugin.Field{{Name: "limit", Type: plugin.Int}}}
	for raw, want := range map[string]int{`{"limit": 3.0}`: 3, `{"limit": 1e2}`: 100, `{"limit": -0}`: 0} {
		values, err := Decode([]byte(raw))
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		if verr := Validate(c, false, values); verr != nil {
			t.Errorf("%s was refused: %v", raw, verr)
			continue
		}
		req := plugin.ResolveRequest(c, plugin.Inputs{Caller: values}, false, false)
		if got := req.Int("limit"); got != want {
			t.Errorf("%s reached the handler as %d, want %d", raw, got, want)
		}
	}
	values, _ := Decode([]byte(`{"limit": 2.5}`))
	if verr := Validate(c, false, values); verr == nil || verr.Code != "core.mcp.badargs" {
		t.Errorf("a fraction for an integer: %v", verr)
	}
}

// Decode reads what json.Unmarshal read, numbers aside: an object, null, and
// nothing after it.
func TestDecodeReadsAnObjectAndNothingElse(t *testing.T) {
	if values, err := Decode([]byte(`null`)); err != nil || values != nil {
		t.Errorf("null: %v, %v", values, err)
	}
	for _, raw := range []string{`[1]`, `"x"`, `{"a": 1} {"b": 2}`, `{"a": 1`} {
		if _, err := Decode([]byte(raw)); err == nil {
			t.Errorf("%s was decoded", raw)
		}
	}
}

func TestCheckStringSliceAcceptsAScalarAndAnArrayRejectsOthers(t *testing.T) {
	if err := checkStringSlice("bare"); err != nil {
		t.Errorf("a bare string was refused: %v", err)
	}
	if err := checkStringSlice([]any{"a", "b"}); err != nil {
		t.Errorf("an array of strings was refused: %v", err)
	}
	if err := checkStringSlice([]any{"a", float64(1)}); err == nil {
		t.Error("an array with a non-string element was accepted")
	}
	if err := checkStringSlice(float64(1)); err == nil {
		t.Error("a bare number was accepted as a string slice")
	}
}

func TestJSONKindNamesValuesTheWayAReaderThinksOfThem(t *testing.T) {
	cases := []struct {
		v    any
		want string
	}{
		{nil, "null"},
		{"x", "a string"},
		{float64(1), "a number"},
		{int64(1), "a number"},
		{json.Number("1e400"), "a number"},
		{true, "a boolean"},
		{[]any{1}, "an array"},
		{map[string]any{}, "an object"},
	}
	for _, tc := range cases {
		if got := JSONKind(tc.v); got != tc.want {
			t.Errorf("JSONKind(%#v) = %q, want %q", tc.v, got, tc.want)
		}
	}
}

// A duration is a string with a grammar and a range, and a schema has a
// keyword for the first and only the description for the second.
func TestADurationIsPublishedAsAStringWithItsGrammarAndRange(t *testing.T) {
	c := plugin.Capability{ID: "x.y", Inputs: []plugin.Field{
		{Name: "wait", Type: plugin.Duration, Help: "how long to wait", Min: "1s", Max: "5m", Default: "30s"},
		{Name: "age", Type: plugin.Duration, Help: "oldest to show"},
	}}
	props := InputSchema(c, nil, nil)["properties"].(map[string]any)
	wait := props["wait"].(map[string]any)
	if wait["type"] != "string" || wait["pattern"] != format.DurationPattern {
		t.Errorf("wait is %v, want a string with the duration pattern", wait)
	}
	for _, want := range []string{"how long to wait", "with its unit", "from 1s to 5m"} {
		if !strings.Contains(wait["description"].(string), want) {
			t.Errorf("the description of wait never says %q: %q", want, wait["description"])
		}
	}
	age := props["age"].(map[string]any)
	if strings.Contains(age["description"].(string), "from ") || age["pattern"] != format.DurationPattern {
		t.Errorf("age is %v, want the pattern and no range", age)
	}
}

// A number reaching a duration is told what it lacks, a unit, and not that a
// string was wanted: 30 is the spelling every reader has a different default
// for, and an agent that sends it cannot tell which one it was refused for.
func TestANumberForADurationIsToldItNeedsAUnit(t *testing.T) {
	c := plugin.Capability{ID: "x.y", Inputs: []plugin.Field{
		{Name: "wait", Type: plugin.Duration, Help: "how long to wait"},
	}}
	verr := Validate(c, false, map[string]any{"wait": int64(30)})
	if verr == nil || verr.Code != "core.mcp.badargs" {
		t.Fatalf("a number for a duration: %v", verr)
	}
	if !strings.Contains(verr.Message, "with its unit") || !strings.Contains(verr.Hint, "30s") {
		t.Errorf("message %q, hint %q: neither says a unit is missing", verr.Message, verr.Hint)
	}
	if verr := Validate(c, false, map[string]any{"wait": "30s"}); verr != nil {
		t.Errorf("a duration with its unit was refused: %v", verr)
	}
}
