package codec

import (
	"errors"
	"strings"
	"testing"

	"github.com/this-is-tobi/rta/pkg/view"
)

const deployment = `kind: Deployment
metadata: {name: web, labels: {app.kubernetes.io/name: web}}
spec:
  replicas: 3
  paused: false
  version: 1.10
  containers:
  - {name: web, image: "nginx:1.27", ports: [80, 443]}
  - {name: side, image: "envoy:1"}
  - {name: log}
`

func TestAPathTakesOnePartOfAValue(t *testing.T) {
	merged := "base: &b {x: 1, y: {z: 2}}\nother: &o {x: 3, w: 4}\nc: {<<: [*b, *o], y: 5}\nd: {<<: {<<: *o, v: 6}}\n"
	for _, c := range []struct{ value, from, path, to, want string }{
		{deployment, "yaml", "spec.containers[0].image", "text", "nginx:1.27"},
		{deployment, "yaml", "spec.containers[*].image", "text", "nginx:1.27\nenvoy:1\n"},
		{deployment, "yaml", "spec.containers[*].ports[*]", "text", "80\n443\n"},
		{deployment, "yaml", `metadata.labels["app.kubernetes.io/name"]`, "text", "web"},
		{deployment, "yaml", "metadata", "json", `{"name":"web","labels":{"app.kubernetes.io/name":"web"}}`},
		{deployment, "yaml", "spec.containers[-1]", "yaml", "name: log\n"},
		{deployment, "yaml", "spec.containers[*]", "csv", "name,image,ports\nweb,nginx:1.27,\"[80,443]\"\nside,envoy:1,\nlog,,\n"},
		{deployment, "yaml", "", "json", ""},
		// A number is as it was written, and a truth value a word.
		{deployment, "yaml", "spec.version", "text", "1.10"}, {deployment, "yaml", "spec.paused", "text", "false"}, {"[.inf, -1]", "yaml", "[0]", "text", ".inf"},
		// Of a stream each document is an item, and of a table each row.
		{"a: 1\n---\na: 2\n", "yaml", "[*].a", "text", "1\n2\n"}, {"{\"a\":1}\n{\"a\":2}\n", "auto", "[-1].a", "text", "2"},
		{"id,name\n1,x\n2,y\n", "csv", "[*].name", "text", "x\ny\n"}, {`{"a":[{"b":9007199254740993}]}`, "json", "a[0].b", "json", "9007199254740993"},
		// A key that a merge gives, by the rule it is written by.
		{merged, "yaml", "c.x", "text", "1"}, {merged, "yaml", "c.y", "text", "5"}, {merged, "yaml", "c.w", "text", "4"}, {merged, "yaml", "d.w", "text", "4"}, {merged, "yaml", "d.v", "text", "6"},
	} {
		got, err := convert(t, c.value, map[string]any{"from": c.from, "pick": c.path, "to": c.to, "compact": true})
		if c.path == "" {
			c.want, _ = convert(t, c.value, map[string]any{"from": c.from, "compact": true})
		}
		if err != nil || strings.TrimSuffix(got, "\n") != strings.TrimSuffix(c.want, "\n") {
			t.Errorf("%s to %s = %q, %v, want %q", c.path, c.to, got, err, c.want)
		}
	}
}

// **What is not there is refused and not answered with nothing**, and a refusal of
// the path is one of the input that holds it.
func TestAPathThatNamesNothingIsRefused(t *testing.T) {
	for path, want := range map[string]struct{ code, says, hint string }{
		"spec.replica":          {"codec.data.nopath", "the path stops at spec, a mapping with no key replica", "did you mean replicas? the keys there are replicas, paused, version and containers"},
		"spec.containers[3]":    {"codec.data.nopath", "a list of 3 with no item [3]", "[0] to [2]"},
		"kind.x":                {"codec.data.nopath", "the path stops at kind, a string,", "leave out what comes after"},
		"spec.replicas[0]":      {"codec.data.nopath", "the path stops at spec.replicas, a number,", "leave out what comes after"},
		"spec.containers[*].nm": {"codec.data.nopath", "no item has what the path asks for", "name, image and ports"},
		"spec..image":           {"codec.data.pick", "not a path: a key is missing between two dots, at character 6", "write every key"},
	} {
		_, err := convert(t, deployment, map[string]any{"pick": path, "to": "text"})
		var verr *view.Error
		if !errors.As(err, &verr) || verr.Code != want.code || verr.Input != "pick" || !strings.Contains(verr.Message, want.says) || !strings.Contains(verr.Hint, want.hint) {
			t.Errorf("%s: %+v, want %v", path, verr, want)
		}
	}
	_, err := convert(t, "a: {<<: {xyz: 1, y: 2}, z: 3}\n", map[string]any{"pick": "a.xy"})
	if verr, ok := err.(*view.Error); !ok || verr.Hint != "did you mean xyz? the keys there are xyz, y and z" {
		t.Errorf("a key that is not among those merged: %+v", verr)
	}
}

// **Text is the value itself or a refusal**, since a script takes what is printed
// for the value.
func TestTextIsTheValueOrRefused(t *testing.T) {
	for value, want := range map[string]string{
		`"a\nb\n"`: "a\nb\n", `"a\r\nb"`: "a\r\nb", `"\ta"`: "\ta", `"=1+1"`: "=1+1", `""`: "", "[]": "", `["a","",1,true]`: "a\n\n1\ntrue\n",
		"\"\u2764\ufe0f \u00e9\"": "\u2764\ufe0f \u00e9", "1e400": "1e400",
	} {
		if got, err := convert(t, value, map[string]any{"from": "json", "to": "text"}); err != nil || got != want {
			t.Errorf("%s = %q, %v, want %q", value, got, err, want)
		}
	}
	for value, want := range map[string]string{
		`{"a":1}`: "a mapping is no single text", "null": "a null is no single text", "[1,[2]]": "item [1] of the list: a list is", `[{"a":1}]`: "item [0] of the list: a mapping is",
		`["a","b\nc"]`: "item [1] of the list: it is a text of several lines", `["a\rb"]`: "item [0]",
		`"a\u001b[31mb"`: "a control character", `"a\u0007"`: "a control character", `"a\rb"`: "a control character", `"a\u009b"`: "a control character",
		`"a\u202eb"`: "a control character", `["a","\u001b"]`: "item [1] of the list: it holds a control character",
	} {
		got, err := convert(t, value, map[string]any{"from": "json", "to": "text"})
		var verr *view.Error
		if !errors.As(err, &verr) || verr.Code != "codec.data.shape" || verr.Input != "to" || !strings.Contains(verr.Message, want) || !strings.Contains(verr.Hint, "as json") {
			t.Errorf("%s = %q, %+v, want a refusal that says %q", value, got, verr, want)
		}
	}
}
