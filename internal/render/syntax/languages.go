package syntax

var (
	double = quote{open: `"`, close: `"`, escapes: true}
	single = quote{open: "'", close: "'", escapes: true}
)

// languages is each language by every word it goes by, which are the words a fenced
// code block is labelled with: what a plugin declares and what somebody writes in a
// note are one list.
var languages = byWord(map[string]func(*scanner){
	"diff patch":   readDiff,
	"log":          readLog,
	"yaml yml":     readYAML,
	"xml html svg": readMarkup,

	// With the comments some tools read in one, since a text without any is no worse
	// for it.
	"json jsonc json5 ndjson jsonl": (&language{
		comments: []string{"//"},
		block:    [2]string{"/*", "*/"},
		quotes:   []quote{double},
		values:   set("true false null"),
		pair:     ":",
	}).read,

	"toml": (&language{
		comments: []string{"#"},
		quotes: []quote{
			{open: `"""`, close: `"""`, escapes: true, lines: true}, {open: "'''", close: "'''", lines: true},
			double, {open: "'", close: "'"},
		},
		word:     "-.",
		values:   set("true false inf nan"),
		pair:     "=",
		sections: true,
	}).read,

	"ini conf gitconfig editorconfig": (&language{
		leading:  []string{"#", ";"},
		spaced:   []string{"#", ";"},
		quotes:   []quote{double},
		word:     "-.",
		values:   settings,
		pair:     "=:",
		leads:    true,
		bare:     true,
		sections: true,
	}).read,
	"env dotenv": (&language{
		spaced:   []string{"#"},
		quotes:   []quote{double, {open: "'", close: "'"}},
		keywords: set("export"),
		values:   settings,
		pair:     "=",
		leads:    true,
		bare:     true,
	}).read,
	"properties": (&language{
		leading: []string{"#", "!"},
		word:    "-.",
		values:  settings,
		pair:    "=:",
		leads:   true,
		bare:    true,
	}).read,
	"gitignore dockerignore": (&language{leading: []string{"#"}}).read,

	"hcl terraform tf": (&language{
		comments: []string{"#", "//"},
		block:    [2]string{"/*", "*/"},
		quotes:   []quote{double},
		word:     "-",
		values:   set("true false null"),
		pair:     "=",
		opens:    true,
		here:     true,
	}).read,
	"dockerfile containerfile": (&language{
		leading: []string{"#"},
		quotes:  []quote{double, {open: "'", close: "'"}},
		word:    "-./",
		keywords: set("from run cmd label maintainer expose env add copy entrypoint volume user workdir arg " +
			"onbuild stopsignal healthcheck shell"),
		fold:      true,
		first:     true,
		variables: true,
		here:      true,
	}).read,
	"shell sh bash zsh": (&language{
		spaced:    []string{"#"},
		quotes:    []quote{{open: `"`, close: `"`, escapes: true, lines: true}, {open: "'", close: "'", lines: true}},
		word:      "-./",
		keywords:  set("if then elif else fi for while until do done case esac in function return export local"),
		pair:      "=",
		tight:     true,
		variables: true,
		here:      true,
	}).read,

	"sql": (&language{
		comments: []string{"--"},
		block:    [2]string{"/*", "*/"},
		quotes:   []quote{{open: "'", close: "'", lines: true}, {open: `"`, close: `"`}, {open: "`", close: "`"}},
		keywords: set("select from where and or not in is as on by into values insert update delete set create " +
			"alter drop table view index unique primary foreign key references constraint default check join left " +
			"right inner outer full cross group order having limit offset union all distinct with case when then " +
			"else end exists between like ilike begin commit rollback grant revoke to returning cascade if"),
		values: set("true false null"),
		fold:   true,
	}).read,

	"go golang": (&language{
		comments: []string{"//"},
		block:    [2]string{"/*", "*/"},
		quotes:   []quote{double, single, {open: "`", close: "`", lines: true}},
		keywords: set("break case chan const continue default defer else fallthrough for func go goto if import " +
			"interface map package range return select struct switch type var"),
		values: set("true false nil iota"),
	}).read,
	"python py": (&language{
		comments: []string{"#"},
		quotes: []quote{
			{open: `"""`, close: `"""`, escapes: true, lines: true}, {open: "'''", close: "'''", escapes: true, lines: true},
			double, single,
		},
		keywords: set("and as assert async await break case class continue def del elif else except finally for " +
			"from global if import in is lambda match nonlocal not or pass raise return try while with yield"),
		values: set("True False None"),
	}).read,
	"javascript js jsx mjs typescript ts tsx": (&language{
		comments: []string{"//"},
		block:    [2]string{"/*", "*/"},
		quotes:   []quote{double, single, {open: "`", close: "`", escapes: true, lines: true}},
		word:     "$",
		keywords: set("abstract as async await break case catch class const continue debugger declare default " +
			"delete do else enum export extends finally for from function if implements import in instanceof " +
			"interface let namespace new of private protected public readonly return static super switch this " +
			"throw try type typeof var void while with yield"),
		values: set("true false null undefined NaN Infinity"),
	}).read,
	// No single quote: 'a is a lifetime far more often than 'a' is a character, and one
	// taken for the other marks the line up to the next.
	"rust rs": (&language{
		comments: []string{"//"},
		block:    [2]string{"/*", "*/"},
		quotes:   []quote{{open: `"`, close: `"`, escapes: true, lines: true}},
		keywords: set("as async await break const continue crate dyn else enum extern fn for if impl in let loop " +
			"match mod move mut pub ref return self Self static struct super trait type unsafe use where while"),
		values: set("true false"),
	}).read,
	"c h cpp c++ java kotlin kt csharp cs": (&language{
		comments: []string{"//"},
		block:    [2]string{"/*", "*/"},
		quotes:   []quote{double, single},
		keywords: set("abstract auto bool boolean break byte case catch char class const constexpr continue " +
			"default do double else enum extends extern final finally float for fun if implements import " +
			"instanceof int interface internal is long namespace new object override package private protected " +
			"public return short signed sizeof static struct super switch template this throw throws try " +
			"typedef typename union unsigned using val var virtual void volatile when while"),
		values: set("true false null nullptr NULL"),
	}).read,
})

// settings is what a file of settings writes yes and no with.
var settings = set("true false yes no on off null none")

func byWord(named map[string]func(*scanner)) map[string]func(*scanner) {
	out := map[string]func(*scanner){}
	for names, read := range named {
		for name := range set(names) {
			out[name] = read
		}
	}
	return out
}
