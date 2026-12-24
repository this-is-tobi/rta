package app

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/internal/recent"
	"github.com/this-is-tobi/rta/internal/registry"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// withStdin makes text what the command under test finds on its standard input.
func withStdin(t *testing.T, text string) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	saved := os.Stdin
	os.Stdin = r
	t.Cleanup(func() {
		os.Stdin = saved
		_ = r.Close()
	})
	go func() {
		_, _ = io.WriteString(w, text)
		_ = w.Close()
	}()
}

// pipeRegistry has a query that takes its statement from a pipe, on a connection an
// environment may hold several of, and says what it was given.
func pipeRegistry(t *testing.T) *registry.Registry {
	t.Helper()
	return pipeRegistryFrom(t, registry.Origin{})
}

// pipeRegistryFrom is pipeRegistry with its plugin come from origin.
func pipeRegistryFrom(t *testing.T, origin registry.Origin) *registry.Registry {
	t.Helper()
	reg := registry.New()
	err := reg.RegisterFrom(plugin.Plugin{
		Name: "db", Summary: "db plugin",
		Capabilities: []plugin.Capability{{
			ID: "db.query", Summary: "query", Safety: plugin.Read,
			Inputs: []plugin.Field{
				{Name: "sql", Type: plugin.String, Positional: true, Piped: true, Help: "the statement"},
				{Name: "host", Type: plugin.String, Default: "localhost", Config: "host", Local: true, Help: "host"},
			},
			Run: func(_ context.Context, req plugin.Request) (view.View, error) {
				if req.String("sql") == "" {
					return nil, view.Errorf("db.query.empty", "no statement")
				}
				return view.Text{Body: req.String("host") + " ran " + strings.TrimSpace(req.String("sql"))}, nil
			},
		}},
	}, origin)
	if err != nil {
		t.Fatal(err)
	}
	return reg
}

func TestAnInputLeftOutIsReadFromThePipe(t *testing.T) {
	withStdin(t, "select 1\n")
	out, errOut, err := run(t, pipeRegistry(t), "db", "query")
	if err != nil || !strings.Contains(out, "localhost ran select 1") {
		t.Fatalf("out %q, err %v, stderr %q", out, err, errOut)
	}
	if got := recent.Load()[recent.Key("", "db.query", "sql")]; len(got) != 0 {
		t.Errorf("what came down a pipe is offered back as something typed: %q", got)
	}
}

// What was typed is the value, and the pipe is left for whoever it was meant for.
func TestAnInputGivenIsNotReadFromThePipe(t *testing.T) {
	withStdin(t, "select 1")
	out, _, err := run(t, pipeRegistry(t), "db", "query", "select 2")
	if err != nil || !strings.Contains(out, "ran select 2") {
		t.Fatalf("out %q, err %v", out, err)
	}
	if rest, _ := io.ReadAll(os.Stdin); string(rest) != "select 1" {
		t.Errorf("the pipe holds %q afterwards, want all of it", rest)
	}
}

// Every target is asked the one question, though a pipe is read to its end once.
func TestEveryTargetOfAFanOutIsGivenWhatWasPiped(t *testing.T) {
	withStdin(t, "select 1")
	out, errOut, err := runWith(t, pipeRegistry(t), fanOutConfig, "db", "query", "--profile", "shards")
	if err != nil {
		t.Fatalf("%v\n%s", err, errOut)
	}
	for _, want := range []string{"a.internal ran select 1", "b.internal ran select 1"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
}

// Reading a terminal would wait for an end of input nobody types.
func TestATerminalIsNotReadAsAPipe(t *testing.T) {
	saved := stdinIsTerminal
	stdinIsTerminal = func() bool { return true }
	t.Cleanup(func() { stdinIsTerminal = saved })
	withStdin(t, "select 1")
	_, _, err := run(t, pipeRegistry(t), "db", "query")
	var verr *view.Error
	if !errors.As(err, &verr) || verr.Code != "db.query.empty" {
		t.Errorf("err = %v, want the handler's own refusal of a call with no statement", err)
	}
}

// A plugin's handler never runs without the input. A built-in's does, and says itself
// what is missing, which an author of a plugin would have to be told to do.
func TestAPluginIsHandedAPipeAndNeverAnEmptyOne(t *testing.T) {
	outside := func() *registry.Registry {
		return pipeRegistryFrom(t, registry.Origin{Path: "/usr/local/bin/rta-plugin-db", Digest: strings.Repeat("a", 64)})
	}
	withStdin(t, "select 1\n")
	if out, errOut, err := run(t, outside(), "db", "query"); err != nil || !strings.Contains(out, "ran select 1") {
		t.Fatalf("out %q, err %v, stderr %q", out, err, errOut)
	}

	saved := stdinIsTerminal
	t.Cleanup(func() { stdinIsTerminal = saved })
	for name, terminal := range map[string]bool{"an empty pipe": false, "a terminal": true} {
		withStdin(t, "")
		stdinIsTerminal = func() bool { return terminal }
		_, errOut, err := run(t, outside(), "db", "query")
		var verr *view.Error
		if !errors.As(err, &verr) || verr.Code != "core.input.missing" || verr.Input != "sql" ||
			!strings.Contains(verr.Hint, "`… | rta db query`") {
			t.Errorf("%s: err = %v, stderr %q, want core.input.missing naming sql", name, err, errOut)
		}
	}
}

// Exactly the limit is whole and one byte more is not: the two must not look alike,
// or a pipe cut at the limit is a truncated token taken for a complete one.
func TestAPipeIsReadWholeOrRefused(t *testing.T) {
	read := func(text string) (string, error) {
		return readPiped(context.Background(), strings.NewReader(text), 4, func() { t.Error("said to be quiet") })
	}
	if got, err := read("abcd"); err != nil || got != "abcd" {
		t.Errorf("at the limit: %q, %v", got, err)
	}
	if _, err := read("abcde"); !errors.Is(err, errPipeTooLarge) {
		t.Errorf("past the limit: %v, want errPipeTooLarge", err)
	}
}

func TestAPipeThatCannotBeReadIsRefusedNamingTheInput(t *testing.T) {
	saved := os.Stdin
	t.Cleanup(func() { os.Stdin = saved })
	dir, err := os.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = dir.Close() })
	os.Stdin = dir
	_, errOut, err := run(t, pipeRegistry(t), "db", "query")
	var verr *view.Error
	if !errors.As(err, &verr) || verr.Code != codePiped || !strings.Contains(errOut, "reading <sql> from standard input") {
		t.Errorf("err = %v, stderr %q, want %s naming <sql>", err, errOut, codePiped)
	}
}

// A pipe nobody writes to looks like a command that hangs, so it says what it waits
// for, once, and only while nothing at all has come.
func TestAPipeThatStaysQuietIsSaidToBeWaitedOn(t *testing.T) {
	saved := quietPipe
	quietPipe = 5 * time.Millisecond
	t.Cleanup(func() { quietPipe = saved })

	r, w := io.Pipe()
	said := make(chan struct{}, 8)
	go func() {
		<-said
		_, _ = io.WriteString(w, "late")
		time.Sleep(10 * quietPipe)
		_ = w.Close()
	}()
	times := 0
	got, err := readPiped(context.Background(), r, 64, func() { times++; said <- struct{}{} })
	if err != nil || got != "late" || times != 1 {
		t.Errorf("got %q, %v, said %d times, want the text and one line", got, err, times)
	}

	// Long enough for a busy machine to have begun to write, and the pause a little longer.
	quietPipe = 500 * time.Millisecond
	r, w = io.Pipe()
	go func() {
		_, _ = io.WriteString(w, "a")
		time.Sleep(quietPipe + 100*time.Millisecond)
		_ = w.Close()
	}()
	if _, err := readPiped(context.Background(), r, 64, func() { t.Error("a pipe that had begun was called quiet") }); err != nil {
		t.Error(err)
	}
}

// ^C ends the wait: a read on a pipe does not return for a signal.
func TestAStoppedCommandStopsWaitingForThePipe(t *testing.T) {
	r, _ := io.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := readPiped(ctx, r, 64, func() {}); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want the context's", err)
	}
}

// Each built-in that takes a pipe is handed it by the host, as it came: a value it
// cannot read is refused for what it holds, and never as one that is missing.
func TestTheBuiltInsAreHandedWhatWasPiped(t *testing.T) {
	reg, err := NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		args       []string
		says, code string
	}{
		{args: []string{"codec", "b64"}, says: "aGkK"},
		{args: []string{"codec", "hex"}, says: "68690a"},
		{args: []string{"codec", "url"}, says: "hi%0A"},
		{args: []string{"codec", "data", "--to", "json"}, says: `"hi"`},
		{args: []string{"debug", "ansi"}, says: "hi"},
		{args: []string{"codec", "jwt"}, code: "codec.jwt.invalid"},
		{args: []string{"codec", "jwk"}, code: "codec.jwk.invalid"},
		{args: []string{"keys", "restore", filepath.Join(t.TempDir(), "id")}, code: "keys.restore.words"},
	} {
		withStdin(t, "hi\n")
		out, errOut, err := run(t, reg, tc.args...)
		var verr *view.Error
		if tc.code != "" {
			if !errors.As(err, &verr) || verr.Code != tc.code {
				t.Errorf("%v: %v (%s), want %s", tc.args, err, errOut, tc.code)
			}
			continue
		}
		if err != nil || !strings.Contains(out, tc.says) {
			t.Errorf("%v: %q, %v (%s), want %q", tc.args, out, err, errOut, tc.says)
		}
	}
}

func TestTheWaitIsSaidOnStandardError(t *testing.T) {
	saved := quietPipe
	quietPipe = 5 * time.Millisecond
	t.Cleanup(func() { quietPipe = saved })
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdin := os.Stdin
	os.Stdin = r
	t.Cleanup(func() { os.Stdin = stdin; _ = r.Close() })
	c, _ := pipeRegistry(t).Capability("db.query")
	said := &bytes.Buffer{}
	go func() {
		time.Sleep(20 * quietPipe)
		_, _ = io.WriteString(w, "select 1")
		_ = w.Close()
	}()
	got, verr := pipedValue(context.Background(), said, c, map[string]any{}, false)
	if verr != nil || got["sql"] != "select 1" || said.String() != "reading <sql> from standard input\n" {
		t.Errorf("got %v, %v, said %q", got, verr, said)
	}
}

// sealRegistry has a plugin's capability that takes a credential from a pipe, and says
// what it was given.
func sealRegistry(t *testing.T) *registry.Registry {
	t.Helper()
	reg := registry.New()
	if err := reg.RegisterFrom(plugin.Plugin{Name: "vlt", Summary: "vlt plugin", Capabilities: []plugin.Capability{{
		ID: "vlt.wrap.set", Summary: "wrap", Safety: plugin.Read,
		Inputs: []plugin.Field{{Name: "value", Type: plugin.Secret, Positional: true, Piped: true, Help: "the value"}},
		Run: func(_ context.Context, req plugin.Request) (view.View, error) {
			return view.Text{Body: "wrapped " + strconv.Itoa(len(req.String("value")))}, nil
		},
	}}}, registry.Origin{Path: "/usr/local/bin/rta-plugin-vlt", Digest: strings.Repeat("a", 64)}); err != nil {
		t.Fatal(err)
	}
	return reg
}

// atTerminal answers a prompt for a credential with typed, as somebody at a terminal
// would, and hands back what they were asked.
func atTerminal(t *testing.T, typed string, more bool, err error) *[]string {
	t.Helper()
	asked := &[]string{}
	stdin, person, ask := stdinIsTerminal, confirmTerminal, askSecretLine
	stdinIsTerminal, confirmTerminal = func() bool { return true }, func() bool { return true }
	askSecretLine = func(prompt string) ([]byte, bool, error) {
		*asked = append(*asked, prompt)
		return []byte(typed), more, err
	}
	t.Cleanup(func() { stdinIsTerminal, confirmTerminal, askSecretLine = stdin, person, ask })
	return asked
}

// A credential left out at a terminal is asked for, since what is left to somebody told
// to give it on the command line is the shell's history.
func TestACredentialLeftOutAtATerminalIsAskedFor(t *testing.T) {
	asked := atTerminal(t, "s3cret", false, nil)
	out, errOut, err := run(t, sealRegistry(t), "vlt", "wrap", "set")
	if err != nil || !strings.Contains(out, "wrapped 6") {
		t.Fatalf("out %q, err %v, stderr %q", out, err, errOut)
	}
	if len(*asked) != 1 || (*asked)[0] != "<value> for rta vlt wrap set: " {
		t.Errorf("asked %q", *asked)
	}
	if got := recent.Load()[recent.Key("", "vlt.wrap.set", "value")]; len(got) != 0 {
		t.Errorf("what was typed at the prompt is offered back: %q", got)
	}

	// Given on the line, nothing is asked. What is no credential is not asked for either:
	// a statement is worth seeing as it is typed.
	*asked = nil
	if out, _, err := run(t, sealRegistry(t), "vlt", "wrap", "set", "abc"); err != nil || !strings.Contains(out, "wrapped 3") {
		t.Errorf("out %q, err %v", out, err)
	}
	outside := pipeRegistryFrom(t, registry.Origin{Path: "/usr/local/bin/rta-plugin-db", Digest: strings.Repeat("a", 64)})
	if _, _, err := run(t, outside, "db", "query"); err == nil {
		t.Error("a query with no statement ran")
	}
	if len(*asked) != 0 {
		t.Errorf("asked %q", *asked)
	}
}

// fieldsRegistry has a call that takes the fields of a secret as a list, from a plugin,
// and says each one it was given.
func fieldsRegistry(t *testing.T) *registry.Registry {
	t.Helper()
	reg := registry.New()
	if err := reg.RegisterFrom(plugin.Plugin{Name: "vlt", Summary: "vlt plugin", Capabilities: []plugin.Capability{{
		ID: "vlt.kv.set", Summary: "set", Safety: plugin.Read,
		Inputs: []plugin.Field{{Name: "data", Type: plugin.SecretSlice, Piped: true, Help: "key=value"}},
		Run: func(_ context.Context, req plugin.Request) (view.View, error) {
			return view.Text{Body: fmt.Sprintf("set %q", req.StringSlice("data"))}, nil
		},
	}}}, registry.Origin{Path: "/usr/local/bin/rta-plugin-vlt", Digest: strings.Repeat("a", 64)}); err != nil {
		t.Fatal(err)
	}
	return reg
}

// A list of credentials is given the pipe as its one element, whole: only the handler
// knows what separates two of them, and a comma or a line break may be in either.
func TestAListOfCredentialsIsGivenThePipeAsOneElement(t *testing.T) {
	const piped = "user=app,db\npassword=a b\n"
	withStdin(t, piped)
	out, errOut, err := run(t, fieldsRegistry(t), "vlt", "kv", "set")
	if err != nil || !strings.Contains(out, fmt.Sprintf("set %q", []string{piped})) {
		t.Fatalf("out %q, err %v, stderr %q", out, err, errOut)
	}
	withStdin(t, piped)
	if out, _, err := run(t, fieldsRegistry(t), "vlt", "kv", "set", "--data", "a=1", "--data", "b=2"); err != nil ||
		!strings.Contains(out, `set ["a=1" "b=2"]`) {
		t.Errorf("given on the line: out %q, err %v", out, err)
	}
	withStdin(t, "")
	_, _, err = run(t, fieldsRegistry(t), "vlt", "kv", "set")
	var verr *view.Error
	if !errors.As(err, &verr) || verr.Code != "core.input.missing" || verr.Input != "data" {
		t.Errorf("an empty pipe: err = %v, want core.input.missing naming data", err)
	}

	asked := atTerminal(t, "password=s3cret", false, nil)
	if out, _, err := run(t, fieldsRegistry(t), "vlt", "kv", "set"); err != nil || !strings.Contains(out, `set ["password=s3cret"]`) {
		t.Errorf("at a terminal: out %q, err %v", out, err)
	}
	if len(*asked) != 1 || (*asked)[0] != "--data for rta vlt kv set: " {
		t.Errorf("asked %q", *asked)
	}
}

// What is read is handed over as the input's own type, and only where nothing was given: a
// variable that is not set leaves an empty word behind it, which is nothing.
func TestWhatIsReadFromThePipeIsOfTheInputsType(t *testing.T) {
	c := plugin.Capability{ID: "vlt.kv.set", Inputs: []plugin.Field{{Name: "data", Type: plugin.SecretSlice, Piped: true}}}
	for name, tc := range map[string]struct {
		given map[string]any
		want  map[string]any
	}{
		"nothing":            {nil, map[string]any{"data": []string{"a=b"}}},
		"no entry":           {map[string]any{"data": []string{}}, map[string]any{"data": []string{"a=b"}}},
		"an empty entry":     {map[string]any{"data": []string{""}}, map[string]any{"data": []string{"a=b"}}},
		"an entry among two": {map[string]any{"data": []string{"", "c=d"}}, nil},
	} {
		withStdin(t, "a=b")
		got, verr := pipedValue(context.Background(), io.Discard, c, tc.given, true)
		if verr != nil || !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: the pipe gave %#v (%v), want %#v", name, got, verr, tc.want)
		}
	}
}

// A question written where nobody reads it is a command that hangs.
func TestACredentialIsNotAskedForWithNobodyThere(t *testing.T) {
	asked := atTerminal(t, "s3cret", false, nil)
	confirmTerminal = func() bool { return false }
	_, _, err := run(t, sealRegistry(t), "vlt", "wrap", "set")
	var verr *view.Error
	if !errors.As(err, &verr) || verr.Code != "core.input.missing" || len(*asked) != 0 {
		t.Errorf("err = %v, asked %q", err, *asked)
	}
}

func TestAnAnswerThatIsNoCredentialIsRefused(t *testing.T) {
	for name, tc := range map[string]struct {
		typed string
		more  bool
		err   error
		code  string
		says  string
	}{
		"an empty line":                  {code: "core.input.missing", says: "or run it at a terminal"},
		"a terminal that cannot be read": {typed: "s3", err: io.ErrUnexpectedEOF, code: "core.input.missing", says: "pipe it in"},
		"lines":                          {typed: "s3cret", more: true, code: codePasted, says: "spans lines"},
		"the first line of a key":        {typed: "-----BEGIN PUBLIC " + "KEY-----", code: codePasted, says: "opens a value"},
	} {
		atTerminal(t, tc.typed, tc.more, tc.err)
		out, _, err := run(t, sealRegistry(t), "vlt", "wrap", "set")
		var verr *view.Error
		if out != "" || !errors.As(err, &verr) || verr.Code != tc.code || verr.Input != "value" ||
			!strings.Contains(verr.Message+" "+verr.Hint, tc.says) {
			t.Errorf("%s: out %q, err %#v, want %s saying %q", name, out, err, tc.code, tc.says)
			continue
		}
		if tc.typed != "" && strings.Contains(verr.Message+verr.Hint, tc.typed) {
			t.Errorf("%s: the refusal repeats what was typed: %+v", name, verr)
		}
	}
}

// Every built-in credential that can be piped is asked for one way or another: by rta,
// or by the capability itself, which is then named among those that do.
func TestABuiltInsPipedCredentialIsAskedFor(t *testing.T) {
	reg, err := NewRegistry()
	if err != nil {
		t.Fatal(err)
	}
	itself := maps.Clone(asksItself)
	for _, c := range reg.Capabilities() {
		f, left := leftToPipe(c, nil)
		if !left || !f.Type.Sensitive() {
			continue
		}
		asked := atTerminal(t, "x", false, nil)
		if _, verr := pipedValue(context.Background(), io.Discard, c, map[string]any{}, false); verr != nil {
			t.Errorf("%s: %v", c.ID, verr)
		}
		if got := len(*asked) == 0; got != itself[c.ID] {
			t.Errorf("%s: asked %q, said to ask for itself: %v", c.ID, *asked, itself[c.ID])
		}
		delete(itself, c.ID)
	}
	if len(itself) != 0 {
		t.Errorf("said to ask for a credential of its own, and takes none from a pipe: %v", itself)
	}
}
