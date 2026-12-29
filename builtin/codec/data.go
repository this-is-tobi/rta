package codec

import (
	"context"
	"errors"
	"slices"

	"github.com/this-is-tobi/rta/builtin/internal/turn"
	"github.com/this-is-tobi/rta/internal/datapath"
	"github.com/this-is-tobi/rta/internal/yamlguard"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// codec.data converts structured data between the text formats it is passed
// around in. It holds to codec's own line: it reads what the caller hands it,
// an argument or a pipe, and nothing else — no file, no URL — so it stays the
// free read the rest of codec is. A file reaches it through a pipe, which is
// the caller reading it.
//
// What a converter does that a person does not expect is the bug class here,
// so each of these is a refusal or a rule rather than a guess:
//
//   - Key order is kept. Turning a config into JSON and back should not sort
//     it, and a diff of the two should show only the conversion.
//   - Numbers keep their literal: 9007199254740993 stays that, not the float
//     next to it, which is the mistake codec.jwt's reader exists to avoid.
//   - A key given twice is refused, not resolved: two parsers that keep
//     different copies read one document as two, the parser differential
//     codec.jwt names in tokens.
//   - YAML aliases are shared by the parser, so a few hundred bytes can name
//     billions of values ("billion laughs"). Every value is counted as it is
//     read, against maxValues, an alias as all it names.
//   - What is written can be a thousand times what was read, with no value too
//     many: a long string named ten thousand times, rows that share no column,
//     lines indented a thousand levels. The writers stop at the bound (sink),
//     and what a document nests is judged before its parser runs (yamlguard).
//   - A CSV cell a spreadsheet would run as a formula — one starting with =,
//     +, -, @, a tab or a carriage return — is written with a leading ' unless
//     the caller keeps formulas, which is the usual defence against CSV
//     injection: data that passed through a converter should not execute
//     when someone opens it.
//   - What a path names and is not there is refused, and so is a value that does
//     not print as it is where it was asked for bare. To a script that takes what
//     is printed for the value, nothing and a cleaned text are both one.

const (
	// maxData is the most codec.data writes: as much as a pipe may hand it
	// (plugin.MaxPiped), a data file, where maxValue is sized for a token.
	maxData = plugin.MaxPiped
	// maxValues bounds the values a conversion visits, aliases expanded, and the
	// cells of a CSV, most of which can be empty.
	maxValues = 2_000_000
	// maxYAMLTokens bounds the words and marks of a YAML value, each of which is
	// hundreds of bytes while it is read, for a person at their own machine;
	// maxAgentYAMLTokens is for a call from an agent, whose server is not its
	// own, and is more than an agent writes in an argument.
	maxYAMLTokens      = 4_000_000
	maxAgentYAMLTokens = 500_000
	// maxDataDepth bounds nesting, where a recursive reader would otherwise be
	// as deep as the document asks: the same for every format as for YAML.
	maxDataDepth = yamlguard.MaxNesting
	// ownTurn is the longest text that is converted beside others. A longer one
	// waits for dataTurn.
	ownTurn = 64 << 10
)

// dataTurn is had by one large conversion at a time.
//
// The bounds above are one call's. A megabyte of YAML is read in 320 MB, and as
// many values as a JSON text may hold in 190, for a second or two; and an MCP
// server answers calls side by side, so eight of them from one agent, which needs
// no grant for any, held 2.2 GB. A text short enough to take little is converted
// at once, whatever else is going on.
var dataTurn = turn.New()

var dataFormats = []string{"json", "yaml", "ndjson", "csv", "tsv"}

// toText is a value written bare, which a path to one makes worth having. It is
// written and not read: what is read as text is text.
const toText = "text"

func dataCapability(valueField plugin.Field) plugin.Capability {
	return plugin.Capability{
		ID:       "codec.data",
		Summary:  "Convert data between JSON, YAML, NDJSON, CSV and TSV, keeping key order",
		Keywords: []string{"convert", "jsonl"},
		Examples: []plugin.Example{
			{Title: "YAML to JSON", Inputs: map[string]any{"value": "replicas: 3", "to": "json"}},
			{Title: "a JSON array to CSV", Inputs: map[string]any{"value": `[{"id":1,"name":"a"},{"id":2,"name":"b"}]`, "to": "csv"}},
			{Title: "one value of it", Inputs: map[string]any{"value": "spec: {replicas: 3}", "pick": "spec.replicas", "to": "text"}},
		},
		Description: "Reads JSON, YAML (every document of a stream, as a list when there are several), NDJSON " +
			"(one JSON value a line), CSV or TSV (the first row names the columns, and every cell is text), and " +
			"writes any of them. `from` is told apart between JSON, NDJSON and YAML when left at auto; CSV and " +
			"TSV are named, since almost any text is a CSV.\n\n" +
			"Key order and number literals are kept as written. A key given twice is refused rather than " +
			"resolved, since two readers that keep different copies disagree about what the document says. " +
			"YAML aliases are counted as they expand, so a few lines that name billions of values are refused. " +
			"CSV and TSV take a list of objects (the columns are every key, in the order first seen) or a list " +
			"of lists; a nested value is written as JSON in its cell, and a cell a spreadsheet would run as a " +
			"formula is written with a leading ' unless `keep-formulas` is set.",
		Agent: "`from` auto reads json, ndjson or yaml; name csv or tsv. Refuses duplicate keys and alias bombs; " +
			"formula-like CSV cells get a leading '.",
		Safety: plugin.Read, Idempotent: true,
		NoPreview: true, // a pipe can supply the value, as codec.jwt says
		Inputs: []plugin.Field{valueField,
			{Name: "from", Type: plugin.String, Default: "auto", Options: append([]string{"auto"}, dataFormats...),
				Help: "what the value is"},
			{Name: "to", Type: plugin.String, Default: "json", Options: append(slices.Clone(dataFormats), toText), Help: "the format to write"},
			// Not "path", which is what an agent is told names a file.
			{Name: "pick", Type: plugin.String,
				Help: `only this part: spec.containers[0].image, [*] for every item, ["a.b/c"] for a key with dots`},
			{Name: "compact", Type: plugin.Bool, Help: "JSON on one line"},
			{Name: "keep-formulas", Type: plugin.Bool,
				Help: "leave CSV cells starting with = + - @ as they are"},
		},
		Run: runData,
	}
}

func runData(ctx context.Context, req plugin.Request) (view.View, error) {
	text, verr := dataValue(req)
	if verr != nil {
		return nil, verr
	}
	from, to := req.String("from"), req.String("to")
	path, verr := datapath.Read("codec.data.pick", "pick", req.String("pick"))
	if verr != nil {
		return nil, verr
	}
	if len(text) > ownTurn {
		release, err := dataTurn.Take(ctx)
		if err != nil {
			return nil, view.Errorf("codec.data.cancelled", "nothing was converted: the call ended while it waited its turn")
		}
		defer release()
	}
	tokens := maxYAMLTokens
	if req.ResultLimit() > 0 {
		tokens = maxAgentYAMLTokens
	}
	v, used, err := readData(ctx, text, from, tokens)
	if err != nil {
		var verr *view.Error
		if errors.As(err, &verr) {
			return nil, verr
		}
		return nil, view.Errorf("codec.data.invalid", "not valid %s: %v", used, err).WithInput("value")
	}
	looked := newLookups()
	if v, err = partOf(ctx, path, v, looked); err != nil {
		return nil, err
	}
	most, tooLong := mostWritten(req, to)
	out, err := render(ctx, most, tooLong, looked, func(s *sink) error {
		return writeData(s, v, to, req.Bool("compact"), req.Bool("keep-formulas"))
	})
	if err != nil {
		var verr *view.Error
		if errors.As(err, &verr) {
			return nil, verr
		}
		return nil, view.Errorf("codec.data.unwritable", "%v", err).WithInput("to")
	}
	answer := view.Text{Body: out, Syntax: syntaxOf[to]}
	if to == toText {
		answer.Empty = "the value is empty"
	}
	return answer, nil
}

// syntaxOf is the word for each format that is a language. A CSV is its values.
var syntaxOf = map[string]string{"json": "json", "ndjson": "json", "yaml": "yaml"}

// dataValue is the value to convert, or the refusal of a call that gave none.
func dataValue(req plugin.Request) (string, *view.Error) {
	value := req.String("value")
	if value == "" {
		hint := "pass it as an argument, or pipe it: `rta codec data --to json < file.yaml`"
		if s := req.Surface(); s == plugin.SurfaceTUI || s == plugin.SurfaceMCP {
			hint = "give it in " + s.InputName("value")
		}
		return "", view.Errorf("codec.data.empty", "no value to convert").WithHint(hint).WithInput("value")
	}
	return value, nil
}
