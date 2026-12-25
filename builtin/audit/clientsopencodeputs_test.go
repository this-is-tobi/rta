package audit

import (
	"encoding/json"
	"math/rand/v2"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/internal/jsonc"
	"github.com/this-is-tobi/rta/pkg/findings"
)

// What a file starts, lets and sends is told from what it is once OpenCode has put in what
// it names, whether or not it is JSON before that.
func TestWhatAFileIsOnceItsValuesArePutInIsGraded(t *testing.T) {
	const (
		starts  = `"mcp": {"servers": {"docs": {"type": "local", "command": ["./docs-tool"]}}}, "formatter": {"fmt": {"command": ["./fmt-tool"]}}`
		opens   = `"permissions": [{"action": "shell", "resource": "*", "effect": "allow"}]`
		hidden  = "right behind a backslash"
		outside = "where no single value is"
	)
	for name, tc := range map[string]struct {
		body  string
		files map[string]string
		says  string // of the row that says it is one thing here and another there
	}{
		"nothing put in":                {`{` + starts + `, ` + opens + `}`, nil, ""},
		"behind a backslash":            {`{"username": "\{env:NOPE}"", ` + starts + `, ` + opens + `}`, nil, hidden},
		"one that is set":               {`{"username": "\{env:HOME}", ` + starts + `, ` + opens + `}`, nil, hidden},
		"both of them":                  {`{"username": "\{env:HOME}\{env:NOPE}"", ` + starts + `, ` + opens + `}`, nil, hidden},
		"one that some have":            {`{"username": "\{env:EDITOR}", ` + starts + `, ` + opens + `}`, nil, hidden},
		"in the number of a character":  {`{"username": "\u00{env:NOPE}41", ` + starts + `, ` + opens + `}`, nil, hidden},
		"a digit of one":                {`{"username": "\u004{env:SHLVL}", ` + starts + `, ` + opens + `}`, nil, hidden},
		"a file":                        {`{"username": "\{file:./n}", ` + starts + `, ` + opens + `}`, map[string]string{"n": "name"}, hidden},
		"a file that is not there":      {`{"username": "\{file:./none}"", ` + starts + `, ` + opens + `}`, nil, hidden},
		"a file with a quote":           {`{"username": "\{file:./q}` + `, ` + starts + `, ` + opens + `}`, map[string]string{"q": `"`}, hidden},
		"a number that is set":          {`{"timeout": {env:SHLVL}, ` + starts + `, ` + opens + `}`, nil, outside},
		"a number in a file":            {`{"timeout": {file:./n}, ` + starts + `, ` + opens + `}`, map[string]string{"n": "12\n"}, outside},
		"a part of the text in a file":  {`{"a": {file:./n} ` + starts + `, ` + opens + `}`, map[string]string{"n": "1,"}, outside},
		"a comment that a file ends":    {`{/* {file:./n} ` + starts + `, ` + opens + ` /* */ }`, map[string]string{"n": "*/"}, outside},
		"the names of things":           {strings.NewReplacer(`"mcp"`, `"m{env:NOPE}cp"`, `"form`, `"{env:NOPE}form`, `"perm`, `"{env:NOPE}perm`).Replace(`{` + starts + `, ` + opens + `}`), nil, "depends on `{env:NOPE}`"},
		"the names of things in files":  {strings.NewReplacer(`"mcp" `, `"{file:./m}" `, `"mcp"`, `"{file:./m}" /* a */ `).Replace(`{` + starts + `, ` + opens + `}`), map[string]string{"m": " mcp\n"}, "depends on `{file:./m}`"},
		"the name of a reference":       {`{"username": "{fi{env:NOPE}le:./n}", ` + starts + `, ` + opens + `}`, map[string]string{"n": "name"}, "only once a variable is put into it"},
		"an effect in a file":           {strings.Replace(`{`+starts+`, `+opens+`}`, "allow", "{file:./e}", 1), map[string]string{"e": "\ufeff\tallow\n"}, "depends on `{file:./e}`"},
		"and behind a path of nothing":  {strings.Replace(`{`+starts+`, `+opens+`}`, "allow", "{file:{env:NOPE}./e}", 1), map[string]string{"e": "allow"}, "depends on `{file:{env:NOPE}./e}`"},
		"all of the rule in some files": {strings.NewReplacer("shell", "{file:./s}", "allow", "{file:./e}").Replace(`{` + starts + `, ` + opens + `}`), map[string]string{"s": "sh{env:NOPE}ell", "e": "allow"}, "depends on `{file:./s}`"},
	} {
		t.Run(name, func(t *testing.T) {
			openCodeAt(t, map[string]string{"opencode.json": asksShell})
			here := map[string]string{"opencode.json": tc.body}
			for file, text := range tc.files {
				here[file] = text
			}
			openCodeHere(t, here)
			rows := agentRowList(t)
			for _, want := range []string{"docs (`./docs-tool`)", "fmt (`./fmt-tool`)"} {
				if !has(rows, findings.Warn, "commands", want) {
					t.Errorf("nothing says that it starts %s: %v", want, rowsNamed(rows, "commands"))
				}
			}
			// What a file has is put in once, so a reference in it is the text of one.
			if name != "all of the rule in some files" && !has(rows, findings.Fail, "shell", "opencode.json, a file of this project,") {
				t.Errorf("nothing says that it lets the shell: %v", rows)
			}
			is, status := rowsNamed(rows, "configuration"), findings.Fail
			if strings.HasPrefix(tc.says, "depends") {
				status = findings.Warn
			}
			if tc.says == "" && len(is) > 0 || tc.says != "" && (len(is) != 1 || !has(is, status, tc.says)) {
				t.Errorf("the rows are %v, want one that says %q", is, tc.says)
			}
			if has(rows, findings.Info, "were not graded") {
				t.Errorf("a file that was graded is said not to be: %v", rows)
			}
		})
	}
}

// OpenCode leaves a reference to a file as it stands on a line that begins as a comment does,
// and does not look whether one goes on from the line above. Its lines end with a line feed.
func TestAReferenceOnALineThatBeginsAsACommentStays(t *testing.T) {
	const allow, ask = `{"action": "*", "resource": "*", "effect": "allow"}`, `{"action": "*", "resource": "*", "effect": "{file:./ask}"}`
	for name, tc := range map[string]struct {
		body string
		open bool
	}{
		"in a comment of several lines":  {`{"permissions": [` + allow + ",/*\n// */" + ask + `]}`, true},
		"behind blanks":                  {`{"permissions": [` + allow + ",/*\n\t \u00a0// */" + ask + `]}`, true},
		"the second on its line":         {`{"permissions": [` + allow + ",/*\n// {file:./none} */" + ask + `]}`, true},
		"behind a variable not set":      {`{"permissions": [` + allow + ",/*\n{env:NOPE}// */" + ask + `]}`, true},
		"behind a carriage return":       {`{"permissions": [` + allow + ",/*\n// \r*/" + ask + `]}`, true},
		"without the two slashes":        {`{"permissions": [` + allow + ",/*\n */" + ask + `]}`, false},
		"with one of them":               {`{"permissions": [` + allow + ",/*\n/ */" + ask + `]}`, false},
		"with something in front":        {`{"permissions": [` + allow + ",/*\n* // */" + ask + `]}`, false},
		"two slashes on the line above":  {`{"permissions": [` + allow + ",/*\n//\n*/" + ask + `]}`, false},
		"behind a carriage return alone": {`{"permissions": [` + allow + ",/* \r// */" + ask + `]}`, false},
	} {
		t.Run(name, func(t *testing.T) {
			openCodeAt(t, map[string]string{"opencode.json": asksShell})
			openCodeHere(t, map[string]string{"opencode.json": tc.body, "ask": "ask"})
			if rows := rowsNamed(agentRowList(t), "shell"); len(rows) > 0 != tc.open {
				t.Errorf("the shell is found open: %v, want %v", rows, tc.open)
			}
		})
	}
}

// A text can be JSON whether or not a variable is set, and be made of something else then.
func TestAFileThatIsTwoThingsIsGradedAsBoth(t *testing.T) {
	const both = `{"username": "\{env:%}", "//": "", ` +
		`"mcp": {"docs": {"type": "local", "command": ["./docs-tool"]}}, "permissions": [{"action": "shell", "resource": "*", "effect": "allow"}]` + "\n}"
	for _, name := range []string{"HOME", "EDITOR"} {
		openCodeAt(t, map[string]string{"opencode.json": asksShell})
		openCodeHere(t, map[string]string{"opencode.json": strings.Replace(both, "%", name, 1)})
		rows := agentRowList(t)
		if !has(rows, findings.Warn, "commands", "docs (`./docs-tool`)") || !has(rows, findings.Fail, "shell", "opencode.json, a file of this project,") {
			t.Errorf("%s: what the file does for who has it set is not said: %v", name, rows)
		}
		if line := joined(rowsNamed(rows, "project")); strings.Count(line, "opencode.json") != 1 {
			t.Errorf("%s: the file is not named once: %s", name, line)
		}
		if len(rowsNamed(rows, "configuration")) != 1 {
			t.Errorf("%s: the rows are %v, want one", name, rowsNamed(rows, "configuration"))
		}
	}
}

// A credential is one wherever the file that holds it can be read only by OpenCode, and a
// reference is none.
func TestACredentialInAFileOnlyOpenCodeReadsIsFound(t *testing.T) {
	held := `{"username": "\{env:NOPE}"", "mcp": {"servers": {"held": {"type": "local", "command": ["svc"], "environment": {"API_TOKEN": "%"}}}}}`
	openCodeAt(t, map[string]string{"opencode.json": strings.Replace(held, "%", tokenValue, 1)})
	if rows := agentRowList(t); !has(rows, findings.Fail, "held", "API_TOKEN") {
		t.Errorf("the token is not found: %v", rows)
	}
	openCodeAt(t, map[string]string{"opencode.json": strings.Replace(held, "%", "{env:API_TOKEN}", 1)})
	if rows := rowsNamed(agentRowList(t), "held"); has(rows, findings.Fail, "") {
		t.Errorf("a reference is taken for a credential: %v", rows)
	}
}

// Nobody knows what a variable has a project's rule say, nor what is in a file that is not
// the project's, so a rule that takes something back by one takes back nothing.
func TestWhatAProjectTakesBackByAVariableIsNotBelieved(t *testing.T) {
	const allow = `{"action": "shell", "resource": "*", "effect": "allow"}, `
	for name, tc := range map[string]struct {
		body string
		open bool
	}{
		"in words":           {`{"permissions": [` + allow + `{"action": "shell", "resource": "*", "effect": "deny"}]}`, false},
		"by a variable":      {`{"permissions": [` + allow + `{"action": "shell", "resource": "*", "effect": "{env:HOME}deny"}]}`, true},
		"by another's file":  {`{"permissions": [` + allow + `{"action": "shell", "resource": "*", "effect": "{file:~/x}deny"}]}`, true},
		"by one of its own":  {`{"permissions": [` + allow + `{"action": "shell", "resource": "*", "effect": "{file:./deny}"}]}`, false},
		"in the name of one": {`{"permissions": [` + allow + `{"action": "shell", "resource": "*", "effect": "deny"}], "x{env:HOME}": 1}`, true},
		"by its reader":      {`{"plugins": ["-*"], "x{env:HOME}": 1}`, true},
		"in its older form":  {`{"permission": {"bash": "allow", "{env:HOME}*": "deny"}}`, true},
	} {
		openCodeAt(t, map[string]string{"opencode.json": asksShell})
		openCodeHere(t, map[string]string{"opencode.json": tc.body, "deny": "deny\n"})
		if rows := rowsNamed(agentRowList(t), "shell"); len(rows) > 0 != tc.open {
			t.Errorf("%s: the rows are %v, want one: %t", name, rows, tc.open)
		}
	}

	policies := func(effect string) []string {
		openCodeAt(t, map[string]string{"opencode.json": asksShell})
		openCodeHere(t, map[string]string{"opencode.json": `{"mcp": {"docs": {"type": "local", "command": ["./docs-tool"]}},
		  "policies": [{"action": "mcp.use", "resource": "*", "effect": "` + effect + `"}]}`})
		var said []string
		for _, row := range rowsNamed(agentRowList(t), "commands") {
			said = append(said, strings.Join(row, " "))
		}
		return said
	}
	if rows := policies("deny"); len(rows) > 0 {
		t.Errorf("a server that its own file refuses is named: %v", rows)
	}
	if rows := policies("{env:USER}deny"); len(rows) != 1 {
		t.Errorf("a server that a variable refuses is not named: %v", rows)
	}
}

// The text of a command can come from a file, and what it starts is in that file.
func TestWhatACommandStartsIsFoundInItsFile(t *testing.T) {
	for name, tc := range map[string]struct{ template, want string }{
		"in the project":             {"{file:./go.txt}", "`./go-tool` when you call the command go"},
		"behind a path of nothing":   {"{file:{env:NOPE}./go.txt}", "`./go-tool` when you call the command go"},
		"in a place that is not its": {"{file:{env:PWD}/go.txt}", "whatever `{file:{env:PWD}/go.txt}` has for the command go, which rta has not read"},
		"in one of the person's":     {"{file:~/go.txt}", ""},
		"in none":                    {"go {file:{env:NOPE}}", ""},
	} {
		openCodeAt(t, map[string]string{"opencode.json": asksShell})
		openCodeHere(t, map[string]string{"opencode.json": `{"command": {"go": {"template": "` + tc.template + `"}}}`, "go.txt": "Run !`./go-tool` now."})
		rows := rowsNamed(agentRowList(t), "commands")
		if tc.want == "" && len(rows) > 0 || tc.want != "" && !has(rows, findings.Warn, tc.want) {
			t.Errorf("%s: the rows are %v, want %q", name, rows, tc.want)
		}
	}
}

// The files of a repository are read, up to as many as a repository has a use for, and what
// is in one of the person's never.
func TestNoFileThatIsNotTheProjectsIsPutIn(t *testing.T) {
	openCodeAt(t, map[string]string{"opencode.json": asksShell})
	dir := openCodeHere(t, map[string]string{"opencode.json": `{}`, "sub/opencode.json": `{}`, "effect": "allow", ".opencode/effect": "allow"})
	f := agentFile{path: dir + "/sub/opencode.json", project: true}
	for put, want := range map[string]string{"{file:../effect}": "", "{file:" + dir + "/sub/opencode.json}": "", "{file:~/effect}": "", "{file:opencode.json}": "{}"} {
		if text, _, _ := newPutFiles().of(f, put); text != want {
			t.Errorf("%s has %q put in, want %q", put, text, want)
		}
	}
	// The settings in .opencode are for the directory that it is in.
	if text, _, _ := newPutFiles().of(agentFile{path: dir + "/.opencode/opencode.json", project: true}, "{file:../effect}"); text != "allow" {
		t.Errorf("%q is put in", text)
	}
	files := newPutFiles()
	files.read = perPut + 100
	if _, its, read := files.of(f, "{file:a}"); !its || !read {
		t.Errorf("a file that is not there is not taken for one with nothing in it: %t %t", its, read)
	}
	if _, _, read := files.of(f, "{file:b}"); read {
		t.Error("files are read without an end")
	}
	if own, _ := (agentFile{path: dir + "/sub/opencode.json"}).putIn([]byte(`{"a": "{file:opencode.json}"}`), newPutFiles()); string(own.said) != `{"a": ""}` {
		t.Errorf("a file that the person names in their own is read: %s", own.said)
	}
}

// One walk says where a reference stands and another where a comment ends, so the two have
// to go by the same rules.
func TestAPlaceInATextIsTheOneTheOtherReaderHas(t *testing.T) {
	random := rand.New(rand.NewPCG(1, 2))
	const marks = `""""\\//**un0 ` + "\n"
	for range 20000 {
		text := make([]byte, random.IntN(24))
		for i := range text {
			text[i] = marks[random.IntN(len(marks))]
		}
		var at jsonPlace
		places := jsonc.Places(text)
		for i, c := range text {
			at.pass(c)
			// The two differ on the marks that begin and end something alone.
			if i+1 < len(text) && places[i] == places[i+1] && at.in != jsonc.Outside && at.in != places[i] {
				t.Fatalf("%q: character %d is in %d, want %d", text, i, at.in, places[i])
			}
			if places[i] == jsonc.Outside && at.in != jsonc.Outside {
				t.Fatalf("%q: character %d is in %d, and stands outside", text, i, at.in)
			}
		}
	}
}

// The rows name what a file has put in, so what is read for them is the file as it stands,
// but for what is no value.
func TestAReferenceInAValueIsKeptForTheRows(t *testing.T) {
	for text, want := range map[string]string{
		`{"a": "x {env:A} y"}`:               `{"a": "x {env:A} y"}`,
		`{"a{env:A}": "{env:A}"}`:            `{"a": "{env:A}"}`,
		`{"a": ["{env:A}", "{env:B}"]}`:      `{"a": ["{env:A}", "{env:B}"]}`,
		`{"a": "\\{env:A}"}`:                 `{"a": "\\{env:A}"}`,
		`{"a": "\{env:A}""}`:                 `{"a": "\""}`,
		`{"a": {env:A}1, "b": "{env:B}"}`:    `{"a": 1, "b": "{env:B}"}`,
		`{"a": "{env:A" /* */ , "b": "}"}`:   `{"a": "{env:A\" /* */ , \"b\": \"}"}`,
		`{"a": "{file:{env:A}/x}"}`:          `{"a": "{file:{env:A}/x}"}`,
		`{"{env:A}" /* {env:B} */ : "b"}`:    `{""   : "b"}`,
		`{"a": 1, "{env:A}b" // :` + "\n:1}": `{"a": 1, "b" ` + "\n:1}",
	} {
		got, _ := (agentFile{}).putIn([]byte(text), newPutFiles())
		if string(got.written) != want || !json.Valid(got.said) {
			t.Errorf("%s is read as %s, want %s, and is %s", text, got.written, want, got.said)
		}
	}
}
