package http

import (
	"bytes"
	"encoding/json"
	"errors"
	stdhttp "net/http"
	"strings"

	"github.com/this-is-tobi/rta/internal/datapath"
	"github.com/this-is-tobi/rta/internal/jsonlayout"
	"github.com/this-is-tobi/rta/internal/redirect"
	"github.com/this-is-tobi/rta/internal/textclean"
	"github.com/this-is-tobi/rta/pkg/format"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

// pickField is on a GET alone. A path that names nothing is a failure, and one of a call
// that has changed something already is an invitation to make it a second time.
func pickField() plugin.Field {
	return plugin.Field{Name: "pick", Type: plugin.String,
		Help: `only this part of a JSON answer: items[0].name, [*] for every item, ["a.b/c"] for a key with dots`}
}

// maxPicked is how much of an answer is read to pick from, where maxBody is read to be
// shown. The answers one is after a value of are the long ones: the page of a package with
// many versions is some megabytes, and one line of it is what goes on from here.
const maxPicked = 4 << 20

// maxSaid is how much of an answer that nothing was picked from is quoted, which is where a
// server says what was wrong with the request. maxLed is how much of the address it leads to
// is, which is there to be asked for. In cells, as maxKind is.
const (
	maxSaid = 200
	maxLed  = 500
	maxKind = 80
)

// part is what the path names in the JSON that asked was answered with: a text as it is,
// with syntax "", and anything else laid out as JSON.
//
// **Only an answer that is one, whole.** An error's body is JSON as often as the answer's
// is, and a value of that name in it would be taken for the one that was asked for: a script
// reads what is printed, and not the status beside it.
//
// What the server says of it is quoted in the refusal, since the rest of the sentence is
// rta's: an answer in words of its own read as the hint of the refusal. An object or a list
// says itself where it ends, and is how most APIs say what was wrong, so it is shown as it came:
// in quotation marks each of its own had a backslash before it.
func part(sf plugin.Surface, asked string, path datapath.Path, resp *stdhttp.Response, body []byte, size string) (value, syntax string, verr *view.Error) {
	asked = textclean.Address(asked)
	whole := "leave " + sf.InputName("pick") + " out to see the whole answer"
	body = bytes.TrimPrefix(body, utf8BOM)
	switch {
	case resp.StatusCode < 200 || resp.StatusCode > 299:
		verr = view.Errorf("http.pick.status", "%s answered %s, so nothing was picked from it", asked, redirect.StatusLine(resp))
		if to := resp.Header.Get("Location"); to != "" {
			return "", "", verr.WithHint("it leads to " + textclean.Quoted(textclean.Address(to), maxLed) + ", which is not followed: ask for that")
		}
		if said := strings.Join(strings.Fields(string(body)), " "); said != "" && format.PlainText(body) {
			if json.Valid(body) && strings.ContainsRune("{[", rune(said[0])) {
				return "", "", verr.WithHint("it says: " + format.Clip(said, maxSaid))
			}
			return "", "", verr.WithHint("it says: " + textclean.Quoted(said, maxSaid))
		}
		return "", "", verr.WithHint(whole)
	case len(body) > maxPicked:
		return "", "", view.Errorf("http.pick.size", "the answer is %s, and rta reads at most %s of one to pick from", size, format.Bytes(maxPicked)).
			WithHint("ask for less of it: most APIs take a page or a limit in the address")
	case !json.Valid(body):
		kind := "of no type it says"
		if said := resp.Header.Get("Content-Type"); said != "" {
			kind = textclean.Quoted(said, maxKind)
		}
		return "", "", view.Errorf("http.pick.format", "the answer is %s and no JSON, so nothing was picked from it", kind).WithHint(whole)
	}
	found, err := path.Find(sentJSON{}, json.RawMessage(body))
	var missing *datapath.Missing
	if errors.As(err, &missing) {
		return "", "", view.Errorf("http.pick.nopath", "%s", missing.Says).WithHint(missing.Hint).WithInput("pick")
	}
	one, single := found.(json.RawMessage)
	var text string
	if single && (sentJSON{}).Kind(one) == "text" && json.Unmarshal(one, &text) == nil {
		return text, "", nil
	}
	if !single {
		one = listOf(found)
	}
	laid, ok := jsonlayout.Indent(one)
	if !ok {
		laid = string(one)
	}
	return laid, "json", nil
}

// listOf is the list of what a `[*]` found, each of its items as it was sent, which
// json.Marshal would write anew with every & and < in it escaped.
func listOf(found any) json.RawMessage {
	items, _ := found.([]any)
	list := []byte{'['}
	for i, item := range items {
		if i > 0 {
			list = append(list, ',')
		}
		raw, _ := item.(json.RawMessage)
		list = append(list, raw...)
	}
	return append(list, ']')
}

// sentJSON is how a path looks into JSON that is valid and left as it was sent. A value is a
// part of the text it is in, and is gone through when the path comes to it, one level of it:
// a number keeps its digits, an object the order of its keys, and what no path names is
// passed over and never built.
type sentJSON struct{}

func (sentJSON) Kind(v any) string {
	raw, _ := v.(json.RawMessage)
	at := blank(raw, 0)
	if at == len(raw) {
		return "nothing"
	}
	switch raw[at] {
	case '{':
		return datapath.Mapping
	case '[':
		return datapath.List
	case '"':
		return "text"
	case 'n':
		return "null"
	case 't', 'f':
		return "boolean"
	}
	return "number"
}

func (sentJSON) Items(v any) []any {
	raw, _ := v.(json.RawMessage)
	items := []any{}
	for at := blank(raw, blank(raw, 0)+1); at < len(raw) && raw[at] != ']'; {
		end := after(raw, at)
		items = append(items, raw[at:end:end])
		at = comma(raw, end)
	}
	return items
}

// Get gives the last of two values under one key, as everything that reads the answer into an
// object does.
func (sentJSON) Get(v any, key string) (value any, has bool, err error) {
	entries(v, func(k string, under json.RawMessage) {
		if k == key {
			value, has = under, true
		}
	})
	return value, has, nil
}

func (sentJSON) Keys(v any) (keys []string) {
	entries(v, func(k string, _ json.RawMessage) { keys = append(keys, k) })
	return keys
}

func entries(v any, each func(key string, under json.RawMessage)) {
	raw, _ := v.(json.RawMessage)
	for at := blank(raw, blank(raw, 0)+1); at < len(raw) && raw[at] != '}'; {
		end := after(raw, at)
		name := string(raw[at+1 : end-1])
		if strings.Contains(name, `\`) {
			_ = json.Unmarshal(raw[at:end], &name)
		}
		at = blank(raw, blank(raw, end)+1)
		end = after(raw, at)
		each(name, raw[at:end:end])
		at = comma(raw, end)
	}
}

// blank is where the white space at at ends.
func blank(raw json.RawMessage, at int) int {
	for at < len(raw) && (raw[at] == ' ' || raw[at] == '\t' || raw[at] == '\r' || raw[at] == '\n') {
		at++
	}
	return at
}

// comma is where what follows the one that ends at at begins: past a comma, or at the bracket
// that closes them all.
func comma(raw json.RawMessage, at int) int {
	if at = blank(raw, at); at < len(raw) && raw[at] == ',' {
		at = blank(raw, at+1)
	}
	return at
}

// after is where the value that begins at at ends. It counts on the text being JSON, which
// was seen to before anything was looked for in it.
func after(raw json.RawMessage, at int) int {
	for depth := 0; at < len(raw); {
		switch raw[at] {
		case '"':
			for at++; at < len(raw) && raw[at] != '"'; at++ {
				if raw[at] == '\\' {
					at++
				}
			}
			at = min(at+1, len(raw))
		case '{', '[':
			depth++
			at++
			continue
		case '}', ']':
			depth--
			at++
		default:
			if depth == 0 {
				for at < len(raw) && !strings.ContainsRune(",]} \t\r\n", rune(raw[at])) {
					at++
				}
				return at
			}
			at++
			continue
		}
		if depth == 0 {
			return at
		}
	}
	return at
}
