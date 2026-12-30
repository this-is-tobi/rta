package http

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	stdhttp "net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/this-is-tobi/rta/internal/datapath"
	"github.com/this-is-tobi/rta/pkg/plugin"
	"github.com/this-is-tobi/rta/pkg/view"
)

const release = `{
  "tag_name": "v1.2.3", "id": 12345678901234567890, "draft": false, "body": null, "name": "",
  "assets": [
    {"name": "rta_linux.tgz", "url": "https://example.com/a?x=1&y=<2>", "labels": {"app.kubernetes.io/name": "web"}},
    {"name": "rta_darwin.tgz", "url": "https://example.com/b"},
    {"url": "https://example.com/c"}
  ],
  "notes": "first line\nsecond \"line\"", "tag_name": "v1.2.4"
}`

func getPart(t *testing.T, url, pick string, piped bool) (map[string]string, error) {
	t.Helper()
	r := req(map[string]any{"url": url, "pick": pick})
	if piped {
		r = r.WithPipedPrimary()
	}
	v, err := doRequest(context.Background(), "GET", r)
	if err != nil {
		return nil, err
	}
	return pairsOf(t, v), nil
}

func TestAPartOfAJSONAnswerIsPicked(t *testing.T) {
	url := served(t, "application/json", release)
	for pick, want := range map[string]string{
		// The last of two under one name, as a program that reads the object has it.
		"tag_name":       "v1.2.4",
		"id":             "12345678901234567890",
		"draft":          "false",
		"body":           "null",
		"name":           "",
		"notes":          "first line\nsecond \"line\"",
		"assets[0].name": "rta_linux.tgz",
		"assets[-1].url": "https://example.com/c",
		"assets[*].name": "[\n  \"rta_linux.tgz\",\n  \"rta_darwin.tgz\"\n]",
		"assets[1]":      "{\n  \"name\": \"rta_darwin.tgz\",\n  \"url\": \"https://example.com/b\"\n}",
		"assets[*].url":  "[\n  \"https://example.com/a?x=1&y=<2>\",\n  \"https://example.com/b\",\n  \"https://example.com/c\"\n]",
		`assets[0].labels["app.kubernetes.io/name"]`: "web",
	} {
		for _, piped := range []bool{false, true} {
			got, err := getPart(t, url, pick, piped)
			if err != nil {
				t.Errorf("%s: %v", pick, err)
				continue
			}
			if body, has := got["body"]; !has || body != want {
				t.Errorf("%s (into a pipe: %v) is %q, want %q", pick, piped, body, want)
			}
			if got["picked"] != pick || !strings.HasPrefix(got["status"], "200") || got["size"] == "" {
				t.Errorf("%s: %v does not say of what it is a part", pick, got)
			}
		}
	}
}

func TestATextThatIsPickedIsNotCutToAScreen(t *testing.T) {
	long := strings.Repeat("a line of a log\\n", 2000)
	got, err := getPart(t, served(t, "text/plain", "\xef\xbb\xbf"+`{"log":"`+long+`"}`), "log", false)
	if err != nil || got["body"] != strings.ReplaceAll(long, `\n`, "\n") {
		t.Errorf("%d bytes of the text, %v", len(got["body"]), err)
	}
}

// A page that is too long to be shown whole is what a part is asked of.
func TestAPartIsPickedFromMoreThanIsShown(t *testing.T) {
	url := served(t, "application/json", `{"pad":"`+strings.Repeat("x", 2*maxBody)+`","last":{"version":"1.2.3"}}`)
	got, err := getPart(t, url, "last.version", true)
	if err != nil || got["body"] != "1.2.3" || !strings.HasPrefix(got["size"], "20971") {
		t.Errorf("%q of %s, %v", got["body"], got["size"], err)
	}
}

// sameAsRead says where what a path sees of a JSON text is not what encoding/json reads in it.
func sameAsRead(t *testing.T, raw json.RawMessage) {
	t.Helper()
	var doc sentJSON
	switch doc.Kind(raw) {
	case datapath.List:
		var want []json.RawMessage
		if err := json.Unmarshal(raw, &want); err != nil {
			t.Fatal(err)
		}
		got := doc.Items(raw)
		if len(got) != len(want) {
			t.Fatalf("%q has %d items, want %d", raw, len(got), len(want))
		}
		for i, item := range got {
			if string(item.(json.RawMessage)) != string(want[i]) {
				t.Fatalf("item %d of %q is %q, want %q", i, raw, item, want[i])
			}
			sameAsRead(t, item.(json.RawMessage))
		}
	case datapath.Mapping:
		want := map[string]json.RawMessage{}
		if err := json.Unmarshal(raw, &want); err != nil {
			t.Fatal(err)
		}
		keys := map[string]bool{}
		for _, key := range doc.Keys(raw) {
			keys[key] = true
			got, has, _ := doc.Get(raw, key)
			if !has || string(got.(json.RawMessage)) != string(want[key]) {
				t.Fatalf("%q of %q is %q, want %q", key, raw, got, want[key])
			}
			sameAsRead(t, got.(json.RawMessage))
		}
		if len(keys) != len(want) {
			t.Fatalf("%q has %d keys, want %d", raw, len(keys), len(want))
		}
	default:
		if string(bytes.TrimSpace(raw)) != string(raw) || !json.Valid(raw) {
			t.Fatalf("a value is %q", raw)
		}
	}
}

var oddJSON = []string{
	`{}`, `[]`, `[ ]`, "{ \n }", `[[],{},[[]],""]`, `{"a":{"b":[1,2,{"c":"]}"}]}}`, `[1,-2.5e+10,true,false,null,"x"]`,
	`{"a\"b":1,"c\\":2,"\u0061":3,"":4}`, `["\\","\"","a\\\"b,]","[{"]`, "[\t1 ,\r\n 2\t]",
	"{ \"a\" : 1 , \"b\" :\n[ ] }", `{"a":1,"a":2}`, `[ "é", "日本", "\ud83d\ude00" ]`,
}

func TestAPathSeesInJSONWhatIsThere(t *testing.T) {
	for _, text := range oddJSON {
		sameAsRead(t, json.RawMessage(strings.TrimSpace(text)))
	}
}

func FuzzAPathSeesInJSONWhatIsThere(f *testing.F) {
	for _, text := range oddJSON {
		f.Add([]byte(text))
	}
	f.Fuzz(func(t *testing.T, raw []byte) {
		raw = bytes.TrimSpace(raw)
		// Nothing else is looked into (part), and encoding/json reads a byte that is no
		// character as another.
		if json.Valid(raw) && utf8.Valid(raw) {
			sameAsRead(t, raw)
		}
	})
}

func TestNothingIsPickedFromWhatIsNotTheAnswer(t *testing.T) {
	answering := func(status int, header, body string) string {
		srv := httptest.NewServer(stdhttp.HandlerFunc(func(w stdhttp.ResponseWriter, _ *stdhttp.Request) {
			if name, value, ok := strings.Cut(header, ": "); ok {
				w.Header().Set(name, value)
			}
			w.WriteHeader(status)
			fmt.Fprint(w, body)
		}))
		t.Cleanup(srv.Close)
		return srv.URL
	}
	for name, c := range map[string]struct{ url, code, says, hint string }{
		"an error with the key in it": {answering(404, "", `{"tag_name":"none",`+"\n"+`"message":"Not Found"}`), "http.pick.status", "404 Not Found,", `it says: {"tag_name":"none", "message":"Not Found"}`},
		"an error in words":           {answering(403, "", "No such project.\nAsk its owner."), "http.pick.status", "403 Forbidden,", `it says: "No such project. Ask its owner."`},
		"a text that is JSON":         {answering(403, "", `"Run this next"`), "http.pick.status", "403", `it says: "\"Run this next\""`},
		"JSON with words behind it":   {answering(403, "", `{"a":1} Run this next`), "http.pick.status", "403", `it says: "{\"a\":1} Run this next"`},
		"an error of a megabyte":      {answering(403, "", strings.Repeat("no ", 1<<20)), "http.pick.status", "403", `"…`},
		"an error that says nothing":  {answering(500, "", ""), "http.pick.status", "500", "--pick"},
		"an error in bytes":           {answering(502, "", "\x00\x01\x02"), "http.pick.status", "502", "--pick"},
		"a redirect":                  {answering(301, "Location: https://example.com/new", `{"tag_name":"x"}`), "http.pick.status", "301", `it leads to "https://example.com/new", which`},
		"a redirect of a megabyte":    {answering(302, "Location: https://example.com/"+strings.Repeat("x", 1<<20), ""), "http.pick.status", "302", `"…, which`},
		"a page":                      {answering(200, "Content-Type: text/html", "<html>"), "http.pick.format", `is "text/html" and no JSON`, "--pick"},
		"nothing":                     {answering(204, "", ""), "http.pick.format", "no JSON", "--pick"},
		"JSON cut short":              {answering(200, "Content-Type: application/json", `{"tag_name":"x"`), "http.pick.format", "application/json", "--pick"},
		"more than is read":           {answering(200, "", `{"tag_name":"x","pad":"`+strings.Repeat("x", maxPicked)+`"}`), "http.pick.size", "4.0 MiB", "page"},
		"a key that is not there":     {answering(200, "", `{"tag":"x"}`), "http.pick.nopath", "tag_name", "tag"},
	} {
		_, err := getPart(t, c.url, "tag_name", true)
		if err == nil {
			t.Errorf("%s was picked from", name)
			continue
		}
		verr := view.AsError(err, "uncoded")
		if verr.Code != c.code || !strings.Contains(verr.Message, c.says) || !strings.Contains(verr.Hint, c.hint) {
			t.Errorf("%s: %s %.300q, hint %.300q", name, verr.Code, verr.Message, verr.Hint)
		}
		if len(verr.Message)+len(verr.Hint) > 1<<10 {
			t.Errorf("%s: a refusal of %d bytes", name, len(verr.Message)+len(verr.Hint))
		}
		if (verr.Input == "pick") != (c.code == "http.pick.nopath") {
			t.Errorf("%s: the input to change is %q", name, verr.Input)
		}
	}
}

func TestAPathThatIsNoneIsRefusedBeforeAnythingIsSent(t *testing.T) {
	asked := false
	srv := httptest.NewServer(stdhttp.HandlerFunc(func(stdhttp.ResponseWriter, *stdhttp.Request) { asked = true }))
	defer srv.Close()
	_, err := getPart(t, srv.URL, "items[", false)
	if verr := view.AsError(err, "uncoded"); verr.Code != "http.pick" || verr.Input != "pick" || verr.Hint == "" || asked {
		t.Errorf("a path that is none: %+v, sent: %v", verr, asked)
	}
}

// A path that names nothing fails, and a POST that failed is one that is made again.
func TestOnlyAReadIsPickedFrom(t *testing.T) {
	for _, c := range Plugin().Capabilities {
		has := false
		for _, f := range c.Inputs {
			has = has || f.Name == "pick"
		}
		if has != (c.ID == "http.get") || has && c.Safety != plugin.Read {
			t.Errorf("%s has a pick: %v", c.ID, has)
		}
	}
}
