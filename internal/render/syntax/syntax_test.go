package syntax

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/pkg/view"
)

// marked is text's runs as "kind:text", the plain ones left out: what a reader would
// see drawn in a colour, in order.
func marked(t *testing.T, word, text string) []string {
	t.Helper()
	var out []string
	at := 0
	for _, r := range Scan(word, text) {
		if r.Kind != Plain {
			out = append(out, r.Kind.String()+":"+text[at:at+r.Len])
		}
		at += r.Len
	}
	return out
}

func TestWhatEachLanguageMarks(t *testing.T) {
	for _, tc := range []struct {
		name, word, text string
		want             []string
	}{
		{"json, a key and each kind of value", "json",
			"{\n  \"name\": \"rta\", \"n\": -1.5e3,\n  \"on\": true, \"off\": null, \"list\": [\"a\"]\n}",
			[]string{`key:"name"`, `string:"rta"`, `key:"n"`, "value:-1.5e3", `key:"on"`, "value:true",
				`key:"off"`, "value:null", `key:"list"`, `string:"a"`}},
		{"json, an escaped quote does not end a string", "json", `{"a": "say \"hi\"", "b": "\\"}`,
			[]string{`key:"a"`, `string:"say \"hi\""`, `key:"b"`, `string:"\\"`}},
		{"json, a string holding a comment's opening", "json", `{"url": "https://example.com"}`,
			[]string{`key:"url"`, `string:"https://example.com"`}},
		{"json with comments", "jsonc", "// why\n{\"a\": 1 /* one */}",
			[]string{"comment:// why", `key:"a"`, "value:1", "comment:/* one */"}},

		{"yaml, keys, values and a comment", "yaml",
			"# top\nname: rta # the tool\nport: 8080\non: true\nurl: https://example.com#frag\nquoted: 'it''s'\n",
			[]string{"comment:# top", "key:name", "comment:# the tool", "key:port", "value:8080", "key:on", "value:true",
				"key:url", "key:quoted", "string:'it''s'"}},
		{"yaml, a list of maps", "yaml", "items:\n  - name: a\n    size: 1\n  - \"b\"\n  - - 2\n",
			[]string{"key:items", "key:name", "key:size", "value:1", `string:"b"`, "value:2"}},
		{"yaml, a block of text is the text it is", "yaml",
			"run: |\n  # not a comment\n  echo \"it's: here\"\n\n  done: 1\nnext: 2\n",
			[]string{"key:run", "mark:|", "key:next", "value:2"}},
		{"yaml, a block under a list item", "yaml", "- run: >-\n    a: 1\n  after: 2\n- |\n  b: 1\n- c: 3\n",
			[]string{"key:run", "mark:>-", "key:after", "value:2", "mark:|", "key:c", "value:3"}},
		{"yaml, a flow map and a flow list", "yaml", "a: {b: 1, \"c\": [true, 'd']}\nnext: x\n",
			[]string{"key:a", "key:b", "value:1", `key:"c"`, "value:true", "string:'d'", "key:next"}},
		{"yaml, a flow list over lines", "yaml", "a: [1,\n  b: 2,\n  c]\nd: 4\n",
			[]string{"key:a", "value:1", "key:b", "value:2", "key:d", "value:4"}},
		{"yaml, documents, anchors, aliases and tags", "yaml", "---\na: &x 1\nb: *x\nc: !!str 2\n<<: *x\n",
			[]string{"mark:---", "key:a", "mark:&x", "value:1", "key:b", "mark:*x", "key:c", "mark:!!str", "value:2",
				"key:<<", "mark:*x"}},
		{"yaml, a quote inside a plain value", "yaml", "a: it's fine\nb: 1\n", []string{"key:a", "key:b", "value:1"}},
		{"yaml, a quoted value over lines", "yaml", "a: \"one\n  two: 2\"\nb: 1\n",
			[]string{"key:a", "string:\"one\n  two: 2\"", "key:b", "value:1"}},
		{"yaml, a # and a : inside a word", "yaml", "a#b: 1#2\nc:d: 1\n- https://example.com:80\n- x: y: 1\n- 5-\n",
			[]string{"key:a#b", "key:c:d", "value:1", "key:x"}},
		{"yaml, a comma after a list has closed", "yaml", "a: [1]\nb: x, 2\n", []string{"key:a", "value:1", "key:b"}},

		{"log, a time, a level and a message", "log",
			"2026-12-23T10:20:01.123Z ERROR db: gone\n2026-12-23 10:20:01,456 [main] WARN slow\n2026/12/23 10:20:01 listening on :80\n[10:20:01] INFO up\n10:20:01+02:00 DEBUG x",
			[]string{"comment:2026-12-23T10:20:01.123Z", "fault:ERROR", "comment:2026-12-23 10:20:01,456", "warning:WARN",
				"comment:2026/12/23 10:20:01", "comment:[10:20:01]", "comment:INFO", "comment:10:20:01+02:00", "comment:DEBUG"}},
		{"log, a level that a key is given", "log",
			"time=2026-12-23T10:20:01Z level=error msg=\"no error\"\n{\"level\":\"warn\",\"msg\":\"ERROR\"}\nseverity: critical\nlevel up error\nlevel error rate\nlevel=information error",
			[]string{"fault:error", "warning:warn", "fault:critical"}},
		{"log, a level between brackets", "log", "2026/12/23 10:20:01 [error] 7#7: refused\n[WARNING] old\n[notice] a\n[error log] b",
			[]string{"comment:2026/12/23 10:20:01", "fault:error", "warning:WARNING", "comment:notice"}},
		{"log, a line that opens with its level", "log", "fatal: not a repository\nWarning: unused\n2026-12-23T10:20:01Z Error: it broke\nNote: ERR_X\ninfo: up\n",
			[]string{"fault:fatal: not a repository", "warning:Warning: unused", "comment:2026-12-23T10:20:01Z", "fault:Error: it broke"}},
		{"log, a runner's own marks", "log", "##[group]Run make\n##[command]make\n##[error]Process completed with exit code 1.\n##[warning]old\n##[endgroup]\n##[other]ERROR",
			[]string{"title:##[group]Run make", "keyword:##[command]make", "fault:##[error]Process completed with exit code 1.",
				"warning:##[warning]old", "comment:##[endgroup]", "fault:ERROR"}},
		{"log, a letter and a day", "log", "E1223 10:20:01.123456   1 a.go:3] lost ERROR\nI1223 10:20:01 ok\nE1223 later\nX1223 10:20:01 ERROR\nElfin 10:20:01 a",
			[]string{"fault:E1223 10:20:01.123456", "comment:I1223 10:20:01", "fault:ERROR"}},
		{"log, a test's own word", "log", "=== RUN   TestX\n--- FAIL: TestX (0.00s)\nFAIL\tpkg\t0.1s\nok  \tpkg", []string{"fault:FAIL", "fault:FAIL"}},
		{"log, a sentence that has a level's word", "log",
			"0 errors, 0 warnings\nno error found\nERROR_COUNT=0\nretry-ERROR-path\nINFO handled ERROR\nif this fails: error\n10:20 noon\n2026-12-23 a day",
			[]string{"comment:INFO"}},
		{"log, a mark of its byte order", "log", "\ufeff2026-12-23T10:20:01Z ##[error]no\n\ufeffERROR a",
			[]string{"comment:2026-12-23T10:20:01Z", "fault:##[error]no", "fault:ERROR"}},
		{"log, a time that is not whole", "log", "[10:20:01 INFO up\n2026-12-23T\n10:20:01.\n10:20:01.x\n2026-12/23 10:20:01\n2026-12-23_10:20:01\n##[error",
			[]string{"comment:INFO", "comment:10:20:01", "comment:10:20:01"}},

		{"toml, a list of lists", "toml", "a = [\n  [1],\n  [2]\n]\n[b]\n", []string{"key:a", "value:1", "value:2", "title:[b]"}},
		{"toml, a word that is not ASCII", "toml", "cl\u00e9 = 1\n", []string{"key:cl\u00e9", "value:1"}},
		{"toml", "toml", "# c\n[server]\nport = 8080 # p\nname = \"a # b\"\nsite.x = 1979-05-27\n[[item]]\nt = { a = 1 }\n",
			[]string{"comment:# c", "title:[server]", "key:port", "value:8080", "comment:# p", "key:name", `string:"a # b"`,
				"key:site.x", "value:1979-05-27", "title:[[item]]", "key:t", "key:a", "value:1"}},
		{"toml, a string over lines", "toml", "a = \"\"\"\n[no]\nb = 1\n\"\"\"\nc = 2\n",
			[]string{"key:a", "string:\"\"\"\n[no]\nb = 1\n\"\"\"", "key:c", "value:2"}},

		{"ini, a value is written bare", "ini", "; c\n[core]\n\teditor = vim -c 'x\ncolor=#fff\nn = 3 ; three\n",
			[]string{"comment:; c", "title:[core]", "key:editor", "key:color", "key:n", "value:3", "comment:; three"}},
		{"a file of variables", "env", "# c\nexport A=1\nB=\"two words\" # said\nC=it's\n",
			[]string{"comment:# c", "keyword:export", "key:A", "value:1", "key:B", `string:"two words"`, "comment:# said", "key:C"}},
		{"properties", "properties", "! c\na.b-c: d\ne=true\n", []string{"comment:! c", "key:a.b-c", "key:e", "value:true"}},

		{"hcl", "hcl", "# c\nresource \"aws_x\" \"y\" {\n  count = 2 // two\n  on    = var.a == true ? 1 : 0\n  tags  = { a = \"b\" }\n}\n",
			[]string{"comment:# c", "keyword:resource", `string:"aws_x"`, `string:"y"`, "key:count", "value:2", "comment:// two",
				"key:on", "value:true", "value:1", "value:0", "key:tags", "key:a", `string:"b"`}},
		{"hcl, a heredoc", "hcl", "a = <<-EOT\n  it's # not\n  EOT\nb = 1\n",
			[]string{"key:a", "mark:<<-EOT", "string:  it's # not\n", "mark:  EOT", "key:b", "value:1"}},

		{"shell", "shell", "#!/bin/sh\nA=1 # one\nif [ \"$A\" = '2' ]; then echo $A ${B#x} $#; fi\n",
			[]string{"comment:#!/bin/sh", "key:A", "value:1", "comment:# one", "keyword:if", `string:"$A"`, "string:'2'",
				"keyword:then", "key:$A", "key:${B#x}", "key:$#", "keyword:fi"}},
		{"shell, a word that only holds a keyword", "sh", "do-release for.txt ./if --in=-1\n", []string{"key:--in", "value:-1"}},
		{"shell, a heredoc", "bash", "cat <<'EOF' > x\nit's $A\nEOF\necho 1\n",
			[]string{"mark:<<'EOF'", "string:it's $A\n", "mark:EOF", "value:1"}},
		{"shell, a # inside a word", "sh", "echo a#b # c\n", []string{"comment:# c"}},
		{"shell, an apostrophe nothing closes", "sh", "echo don't\necho \"x\"\n", []string{`string:"x"`}},

		{"dockerfile", "dockerfile", "# c\nFROM alpine:3.20 AS b\nrun echo \"a\" \\\n  copy # x\nCOPY --from=b /a /b\n",
			[]string{"comment:# c", "keyword:FROM", "value:3.20", "keyword:run", `string:"a"`, "keyword:COPY"}},

		{"sql", "sql", "-- c\nselect \"a\", 'it''s' FROM t WHERE n = 1 AND b IS NULL; /* x\ny */",
			[]string{"comment:-- c", "keyword:select", `string:"a"`, "string:'it''s'", "keyword:FROM",
				"keyword:WHERE", "value:1", "keyword:AND", "keyword:IS", "value:NULL", "comment:/* x\ny */"}},

		{"diff", "diff",
			"diff --git a/x b/x\nindex 1..2 100644\n--- a/x\n+++ b/x\n@@ -1,3 +1,3 @@ func a()\n same\n--- removed\n+++ added\n tail\ndiff --git a/y b/y\n",
			[]string{"title:diff --git a/x b/x", "comment:index 1..2 100644", "title:--- a/x", "title:+++ b/x",
				"mark:@@ -1,3 +1,3 @@", "comment: func a()", "removed:--- removed", "added:+++ added", "title:diff --git a/y b/y"}},
		{"diff, a hunk of one line", "patch", "@@ -1 +1 @@\n-a\n\\ No newline at end of file\n+b\n",
			[]string{"mark:@@ -1 +1 @@", "removed:-a", `comment:\ No newline at end of file`, "added:+b"}},
		{"diff, a list after a hunk", "diff", "@@ -1,2 +1 @@\n-a\n-b\n+c\n- not a line of it\n+ nor this\n",
			[]string{"mark:@@ -1,2 +1 @@", "removed:-a", "removed:-b", "added:+c"}},
		{"diff, prose around it", "diff", "- a list\n+ of prose\nFiles left out: 2\n", nil},

		{"xml", "xml", "<?xml version=\"1.0\"?>\n<!-- c > -->\n<a b=\"1\" c='2'>it's<d/></a>",
			[]string{"mark:<?xml version=\"1.0\"?>", "comment:<!-- c > -->", "keyword:a", "key:b", `string:"1"`, "key:c",
				"string:'2'", "keyword:d", "keyword:a"}},
		{"html, less than in the text", "html", "a < b <5 <p>x</p>", []string{"keyword:p", "keyword:p"}},

		{"go", "go", "// c\nfunc a(b string) { return `x\ny` + \"z\" + 'q', nil, 0x1F }",
			[]string{"comment:// c", "keyword:func", "keyword:return", "string:`x\ny`", `string:"z"`, "string:'q'", "value:nil", "value:0x1F"}},
		{"python", "python", "def a(): # c\n  \"\"\"doc\n  it's\"\"\"\n  return None",
			[]string{"keyword:def", "comment:# c", "string:\"\"\"doc\n  it's\"\"\"", "keyword:return", "value:None"}},
		{"javascript", "ts", "const a = `x\n${b}`; // c", []string{"keyword:const", "string:`x\n${b}`", "comment:// c"}},
		{"rust, a lifetime is no string", "rust", "fn a<'x>(b: &'x str) {}", []string{"keyword:fn"}},
		{"gitignore", "gitignore", "# c\n*.log\n!keep.log\na#b\n", []string{"comment:# c"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := marked(t, tc.word, tc.text)
			if !slices.Equal(got, tc.want) {
				t.Errorf("%s\nmarked %q\nwant   %q", tc.text, got, tc.want)
			}
		})
	}
}

func TestAWordNoLanguageHasMarksNothing(t *testing.T) {
	for _, word := range []string{"", "klingon", "YAML", "markdown"} {
		if Known(word) {
			t.Errorf("%q is taken for a language", word)
		}
		if runs := Scan(word, "a: 1"); runs != nil {
			t.Errorf("%q marks %v", word, runs)
		}
	}
}

// Every byte of the text is in one run, whatever the text is: the renderer walks the
// runs beside the text it draws, and one byte out would shift every colour after it.
func checkCovers(t *testing.T, word, text string) {
	t.Helper()
	at, last := 0, Kind(255)
	for i, r := range Scan(word, text) {
		if r.Len <= 0 || at+r.Len > len(text) {
			t.Fatalf("%s: run %d is %d bytes at %d of %d in %q", word, i, r.Len, at, len(text), text)
		}
		if r.Kind == last {
			t.Fatalf("%s: runs %d and %d are both %s in %q", word, i-1, i, last, text)
		}
		at, last = at+r.Len, r.Kind
		if utf8.ValidString(text) && at < len(text) && !utf8.RuneStart(text[at]) {
			t.Fatalf("%s: run %d ends inside a character at %d in %q", word, i, at, text)
		}
	}
	if at != len(text) {
		t.Fatalf("%s: the runs cover %d of %d bytes of %q", word, at, len(text), text)
	}
}

var awkward = []string{
	"", "\n", " ", "\"", "'", "`", "\\", "\"\\", "'\\\n'", "/*", "/* *", "<!--", "<", "</", "<a", "<a b", "<a b=", "<a b='",
	"<<", "<<-", "<<EOF", "<<EOF\n", "<<EOF\nx", "<<'", "$", "${", "${a", "a:", "a: ", "- ", "-", "---", "--- ", "? a", ": b",
	"a: |", "a: |\n", "a: |\n\n", "a: >-2 # c\n  x", "a: 'b", "{", "[", "{a", "{a:", "[[", "[a", "@@", "@@ ", "@@ -", "@@ -1 +1", "@@ -99999999999999999999,1 +1 @@\n-a",
	"2026-12-23T10:20:01Z ", "[10:20:01] ", "[2026-12-23 10:20:01", "10:20:01.", "2026-12-23T", "##[", "##[error]", "E1223 10:20:01", "level=", "[error", "ERROR",
	"-", "+", "\\", "é: è", "\"é\": 1", "a = é", "\xff\xfe", "\xff: \xff", "a\tb", "\r\n", "#", "a #", "!", "&", "*", "&a", "%", "..", "0x", "1.", "-", "-a", "=", "a=", "a==b",
}

func TestEveryByteIsInOneRun(t *testing.T) {
	for _, word := range Words() {
		for _, a := range awkward {
			checkCovers(t, word, a)
			for _, b := range awkward {
				checkCovers(t, word, a+b)
				checkCovers(t, word, a+"\n"+b)
			}
		}
	}
}

func FuzzEveryByteIsInOneRun(f *testing.F) {
	for _, a := range awkward {
		f.Add(a)
	}
	f.Fuzz(func(t *testing.T, text string) {
		for _, word := range Words() {
			checkCovers(t, word, text)
			checkWork(t, word, text)
		}
	})
}

// checkWork holds what a scanner looks at to a figure for each byte of its text.
func checkWork(t *testing.T, word, text string) {
	t.Helper()
	if _, looked := scan(word, text); looked > 40*(len(text)+1) {
		t.Errorf("%s: %d bytes that begin %.40q are looked at %d times", word, len(text), text, looked)
	}
}

// Text comes from anybody: a response's body, a repository's file. What would make a
// scanner look at the rest of it once for each of its characters is an opening nothing
// closes, so each is repeated here.
func TestTheWorkIsInTheLengthOfTheText(t *testing.T) {
	openings := []string{"\"", "'", "`", "\"\\", "/*", "/* ", "<!--", "<", "<a ", "<a b='", "<![CDATA[", "<?", "<<A\n", "<<A ", "${", "$", "'''", "\"\"\"",
		"a: |\n", "- ", "{", "[", "a", "a:", "a ", "a=", "@@ -1 +1 @@\n", "@@ ", "##[", "level=", "10:20:01 ", "[10:20:01", "A ", "[a", "-", "&", " ", "\n", "\\\n", "[[", "a {", "a \"", "'a' "}
	const size = 1 << 16
	for _, word := range Words() {
		for _, open := range openings {
			checkWork(t, word, strings.Repeat(open, size/len(open)))
			checkWork(t, word, "a: '"+strings.Repeat(open, size/len(open)))
		}
	}
}

// Every word that goes by here is one the contract carries, and every file the contract
// knows by its name is drawn: a word on one side alone is a text that stays plain with
// nothing to say why.
func TestTheContractAndTheScannersKnowTheSameWords(t *testing.T) {
	for _, word := range Words() {
		if !view.SyntaxOK(word) {
			t.Errorf("%q cannot be declared", word)
		}
	}
	for _, name := range strings.Fields("a.json a.jsonc a.json5 a.ndjson a.jsonl a.webmanifest a.yaml a.yml a.toml a.properties a.env a.ini a.cfg " +
		"a.conf a.service a.timer a.socket a.desktop a.tf a.tfvars a.hcl a.dockerfile a.sh a.bash a.zsh a.sql a.diff a.patch a.log a.xml a.xsd a.xsl " +
		"a.plist a.html a.htm a.xhtml a.go a.py a.pyi a.rs a.java a.kt a.cs a.js a.mjs a.cjs a.jsx a.ts a.mts a.tsx a.c a.h a.cc a.cpp a.hpp " +
		"Dockerfile Containerfile .env .gitignore .dockerignore .gitconfig .editorconfig .npmrc .bashrc .zshrc .envrc") {
		if word := view.SyntaxOf(name); !Known(word) {
			t.Errorf("%s is in %q, which nothing here reads", name, word)
		}
	}
}
