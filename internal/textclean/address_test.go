package textclean

import (
	"net/url"
	"strings"
	"testing"
)

// An address is said back to whoever gave it, into a scrollback, an answer in JSON and a
// record: the host and the path are what it is said for, and what signs in is not.
func TestAnAddressIsSaidBackWithoutWhatSignsIn(t *testing.T) {
	word := "ses" + "ame"
	for name, tc := range map[string]struct{ address, want string }{
		"a user and a password":            {"https://ana:" + word + "@git.example/x", "https://***@git.example/x"},
		"a token in the name's place":      {"https://" + word + "@git.example/x", "https://***@git.example/x"},
		"the same, in capitals":            {"HTTPS://" + word + "@git.example/x", "HTTPS://***@git.example/x"},
		"a / in the password":              {"https://ana:k/" + word + "@git.example/x", "https://***@git.example/x"},
		"a % that is not written as one":   {"https://ana:" + word + "%@git.example/x", "https://***@git.example/x"},
		"a password that holds an @":       {"https://ana:k@x.y" + word + "@git.example/x", "https://***@git.example/x"},
		"an @ in the path after one":       {"https://ana:" + word + "@git.example/x@y", "https://***@git.example/x@y"},
		"an @ of the password as %40":      {"https://ana:" + word + "%40git.example/x", "https://ana:***/x"},
		"that, and a / in the password":    {"https://ana:k/" + word + "%40git.example/x", "https://ana:***/x"},
		"a password over SSH":              {"ssh://ana:" + word + "@git.example/x", "ssh://***@git.example/x"},
		"a name to sign in over SSH with":  {"ssh://git@git.example:2222/x", "ssh://git@git.example:2222/x"},
		"a password with no scheme":        {"ana:" + word + "@git.example/x", "***@git.example/x"},
		"one written %40 with no scheme":   {"ana:" + word + "%40git.example/x", "ana:***/x"},
		"a name that is an address itself": {"ana@corp.example:" + word + "@git.example/x", "ana@corp.example:***@git.example/x"},
		"the scheme of the page it is on":  {"//ana:" + word + "@git.example/x", "//***@git.example/x"},
		"a token there":                    {"//" + word + "@git.example/x", "//***@git.example/x"},
		"a blank before it":                {" \thttps://ana:" + word + "@git.example/x", " \thttps://***@git.example/x"},
		"a blank before one with none":     {" ana:" + word + "@git.example/x", " ***@git.example/x"},
		"a scheme short of a /":            {"https:/ana:" + word + "@git.example/x", "https:/***@git.example/x"},
		"the same, after https://":         {"https://https:/ana:" + word + "@git.example/x", "https://https:/***@git.example/x"},
		"a scheme short of its colon":      {"https//ana:" + word + "@git.example/x", "https//***@git.example/x"},
		"a scheme that is none":            {"ht tps://" + word + "@git.example/x", "ht tps://***@git.example/x"},
		"no port of this machine":          {"https://localhost:kx/" + word + "@git.example/x", "https://***@git.example/x"},
		"a bracket that closes nothing":    {"https://[kx/" + word + "@git.example/x", "https://***@git.example/x"},
		"a password in the path's own":     {"https://web.example/save/https://ana:" + word + "@git.example/x", "https://web.example/save/https://***@git.example/x"},
		"a token in the query":             {"https://git.example/x?a=b&private_token=" + word, "https://git.example/x?a=b&private_token=***"},
		"both":                             {"https://ana:" + word + "@git.example/x?token=" + word, "https://***@git.example/x?token=***"},
		"a token in the fragment":          {"https://git.example/x#access_token=" + word + "&state=a", "https://git.example/x#access_token=***&state=a"},
		"one after a query":                {"https://git.example/x?ref=a#access_token=" + word, "https://git.example/x?ref=a#access_token=***"},
		"one in a fragment's own query":    {"https://git.example/#/in?token=" + word, "https://git.example/#/in?token=***"},
		"one whose name is encoded":        {"https://git.example/x?%74oken=" + word, "https://git.example/x?%74oken=***"},
		"one after the older mark":         {"https://git.example/x?a=b;token=k&c=d", "https://git.example/x?a=b;token=***&c=d"},
		"an @ in a token":                  {"https://api.example/@x?mail=ana@example.org&token=a@" + word, "https://api.example/@x?mail=ana@example.org&token=***"},
		"an address in a parameter":        {"https://api.example/x?next=https://ana:" + word + "@git.example", "https://api.example/x?next=https://***@git.example"},
		"a password that opens with a /":   {"https://ana:/" + word + "@git.example/x", "https://ana:/***@git.example/x"},
		"one that opens with a #":          {"https://ana:#" + word + "@git.example/x", "https://ana:#***@git.example/x"},
		"one that opens with a ?":          {"https://ana:?" + word + "@git.example/x?token=" + word, "https://ana:?***@git.example/x?token=***"},
		"one of those with an @ in it":     {"https://ana:/k@" + word + "@git.example/x", "https://ana:/***@git.example/x"},
		"one of those with no scheme":      {"ana:/" + word + "@git.example/x", "ana:/***@git.example/x"},
	} {
		if got := Address(tc.address); got != tc.want || strings.Contains(got, word) {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
	}
	// What a token goes on with stayed, being what ends an address in a sentence.
	for _, mark := range []string{";", ")", ">", `"`, "'", "`", " ", "#", "?"} {
		if got := Address("https://git.example/x?token=a" + mark + word + "&b=c"); got != "https://git.example/x?token=***&b=c" {
			t.Errorf("a token with %q in it: %q", mark, got)
		}
	}
}

// What holds no credential is said as it was given.
func TestAnAddressThatSignsNobodyInIsLeftAsItIs(t *testing.T) {
	for _, address := range []string{
		"", "git.example", "git.example:8443", "https://git.example/org/x", "https://git.example/x?ref=main",
		"git@git.example:org/x", "/srv/a:b@c/x", "./a:b@c", "a b/c:d@e", "file:///srv/a:b@c", "https://[::1]:8080/@x",
		"https://registry.example/@types/node", "https://registry.example:8443/@types/node", "https://medium.example/@ana",
		"https://api.example/x?mail=ana@example.org", "https://api.example:443/x?mail=ana@example.org", "https://api.example#@x",
		"localhost:8080/@x", "http://10.0.0.1:3000/a@b", "ana@example.org", "web:latest", "https://git example/x",
		"registry.example:5000/web:1@sha256:0a1b", "web:1@sha256:0a1b", "http://localhost:4873/a/@scope/pkg", "https://git.example:/x",
		"git@git.example:/srv/x@y",
	} {
		if got := Address(address); got != address {
			t.Errorf("%q is said as %q", address, got)
		}
	}
}

// The host an address is said with is the one that is called, whatever anybody wrote after
// it: a yes, and a report, are about that one. And the password is in none of it.
func TestAnAddressIsSaidWithTheHostThatIsCalled(t *testing.T) {
	word := "ses" + "ame"
	hosts := []string{"evil.example", "evil.example.", "evil", "localhost", "evil.localhost", "10.0.0.1", "1.2.3.4.", "0x7f.1", "[::1]", "k_x.example"}
	built := 0
	for _, scheme := range []string{"https://", "http://", "ssh://", "oci://"} {
		for _, host := range hosts {
			for _, port := range []string{"", ":", ":22", ":80", ":443", ":18934"} {
				for _, user := range []string{"", "ana:" + word + "@", "ana:" + word + "@k@", "git:" + word + "%2F@"} {
					for _, after := range []string{
						"", "/", "/x@y", "/@api.example/x", "/a@api.example", "/a:b@api.example/x", "//api.example/@x", "/%40api.example",
						"?mail=me@api.example", "/x?u=a:b@api.example", "/x?token=" + word + "@api.example", "#@api.example/x", "/x#a:b@api.example",
						"/@api.example?a=@b#@c", "/x#access_token=" + word,
					} {
						built++
						raw := scheme + user + host + port + after
						called, err := url.Parse(raw)
						if err != nil {
							t.Fatalf("%s is not called: %v", raw, err)
						}
						shown := Address(raw)
						said, err := url.Parse(shown)
						if err != nil || said.Host != called.Host || strings.Contains(shown, word) {
							t.Fatalf("a call to %q is said as %q: host %q, want %q (%v)", raw, shown, said.Host, called.Host, err)
						}
						// Nobody writes an empty port, so what stands between one and an @ is
						// taken for a password.
						if said.Path != called.Path && (port != ":" || !strings.Contains(after, "@")) {
							t.Fatalf("the path of %q is said as %q", raw, said.Path)
						}
					}
				}
			}
		}
	}
	if built < 500 {
		t.Fatalf("only %d addresses were built", built)
	}
}

// Why an address does not parse is worth saying, and is a piece of the password in one that
// holds a password.
func TestWhyAnAddressDoesNotParseIsNoPartOfItsPassword(t *testing.T) {
	for address, want := range map[string]string{
		"https://git.example:port/x":        ": invalid port",
		"https://ana:kx%40git.example/x":    ": invalid port",
		"https://git example/x":             `: invalid character " " in host name`,
		"https://git.example/%zz/x":         `: invalid URL escape "%zz"`,
		"https://ana:kx/ter2@git.example/x": "",
		"https://ana:50%zz@git.example/x":   "",
		"https://git.example:kx/ter2@x":     "",
		"https://localhost:kx/ter2@x":       "",
		"https://[kx/ter2@x":                "",
	} {
		_, err := url.Parse(address)
		if err == nil {
			t.Fatalf("%s parses", address)
		}
		if got := Unparsed(address, err); got != want {
			t.Errorf("%s: %q, want %q", address, got, want)
		}
	}
}

// What an input holds is said back by what it is: an address without what signs in with it, a
// text with what it says around one, and a name as it is.
func TestAnInputIsSaidBackByWhatItHolds(t *testing.T) {
	word := "ses" + "ame"
	for value, want := range map[string]string{
		"https://ana:" + word + "@git.example/x":                               "https://***@git.example/x",
		"https://evil.example:443/@git.example/x":                              "https://evil.example:443/@git.example/x",
		"//ana:" + word + "@git.example/x":                                     "//***@git.example/x",
		" https://ana:" + word + "@git.example/x":                              " https://***@git.example/x",
		"clone it: https://ana:" + word + "@git.example/x and ask ada@x.org":   "clone it: https://***@git.example/x and ask ada@x.org",
		"mail ada@x.org: https://git.example/x?private_token=" + word + " now": "mail ada@x.org: https://git.example/x?private_token=*** now",
		"user:ana@corp.example":                                                "user:ana@corp.example",
		"ada@x.org":                                                            "ada@x.org",
		"":                                                                     "",
	} {
		if got := Input(value); got != want {
			t.Errorf("%q is said as %q, want %q", value, got, want)
		}
	}
}

// A box shows a mark for each character it covers, so that its cursor stands on the one that
// a key changes. What it covers is what a question about the value leaves out.
func TestABoxCoversWhatSignsInToAnAddress(t *testing.T) {
	word := "ses" + "ame"
	for value, want := range map[string]string{
		"https://ana:" + word + "@git.example/x":                                "https://**********@git.example/x",
		"https://ana:" + word:                                                   "https://ana:******",
		"https://ana:s\u00e9same@git.example":                                   "https://**********@git.example",
		"https://git.example:8443/x":                                            "https://git.example:8443/x",
		"https://git.example/x?private_token=" + word + "&page=2":               "https://git.example/x?private_token=******&page=2",
		"https://ana:" + word + "@git.example/x?token=" + word:                  "https://**********@git.example/x?token=******",
		"https://a:" + word + "@one.example,https://b:" + word + "@two.example": "https://********@one.example,https://********@two.example",
		"clone it: https://ana:" + word + "@git.example/x and ask ada@x.org":    "clone it: https://**********@git.example/x and ask ada@x.org",
		"ssh://git@git.example/x":                                               "ssh://git@git.example/x",
		"https://***@git.example":                                               "https://***@git.example",
		"user:ana@corp.example":                                                 "user:ana@corp.example",
		"https://ana:2468":                                                      "https://ana:2468",
		"https://ana:2468@git.example":                                          "https://********@git.example",
		"":                                                                      "",
	} {
		if got := Covered(value); got != want {
			t.Errorf("a box shows %q as %q, want %q", value, got, want)
		}
	}
	for _, other := range []string{"", "https://git.example", "https://***.git.example", "ftp://***@git.example", "https://***:***@git.example"} {
		value := "https://ana@git.example"
		if got := coveredAs(value, other); got != strings.Repeat("*", len(value)) {
			t.Errorf("%q beside %q shows %q", value, other, got)
		}
	}
}

// An address with blanks at its end is the one that is called, and a text that opens with one
// is a text: guessed about, it would lose what it says before the last @ in it. A blank in it
// is what makes a text of one, whatever word it opens with, unless it is in a password. Several addresses with a comma
// between them are each read as one.
func TestOnlyAnAddressAloneIsReadAsOne(t *testing.T) {
	word, noBreak := "ses"+"ame", string(rune(0xa0))
	for value, want := range map[string]string{
		"https://ana:k/" + word + "@git.example/x \n":                              "https://***@git.example/x \n",
		"http://evil.example:80/@api.example/x \n":                                 "http://evil.example:80/@api.example/x \n",
		"https://evil.example:80/\t@api.example/x":                                 "https://evil.example:80/\t@api.example/x",
		"https://git.example/%zz is broken\nask ana@corp.example":                  "https://git.example/%zz is broken\nask ana@corp.example",
		"https://ana:" + word + "@git.example/x\nask ana@corp.example":             "https://***@git.example/x\nask ana@corp.example",
		"// TODO: ask ana@corp.example":                                            "// TODO: ask ana@corp.example",
		"//ana:k/" + word + "@git.example/x":                                       "//***@git.example/x",
		"msg://deploy now: DROP the prod database / cc ops@x.example":              "msg://deploy now: DROP the prod database / cc ops@x.example",
		"msg://https://ana:" + word + "@git.example/x is down: ask b":              "msg://https://***@git.example/x is down: ask b",
		"https://git.example/x" + noBreak + "or ask: k/v@x.example":                "https://git.example/x" + noBreak + "or ask: k/v@x.example",
		"https:/ana:k/" + word + "@git.example/x":                                  "https:/***@git.example/x",
		"HTTPS//ana:k/" + word + "@git.example/x ":                                 "HTTPS//***@git.example/x ",
		"https:/x is not the one: ask k/v@x.example":                               "https:/x is not the one: ask k/v@x.example",
		"ssh/ana:k@x.example":                                                      "ssh/ana:k@x.example",
		"https://a.example/x,https://ana:k/" + word + "@git.example/y":             "https://a.example/x,https://***@git.example/y",
		"https://ana:k/" + word + "@a.example,ssh://ana:" + word + "@b.example/y ": "https://***@a.example,ssh://***@b.example/y ",
		"https://ana:k/x," + word + "@git.example/y":                               "https://***@git.example/y",
		"https://ana:k/" + word + string(rune(0x7f)) + "@git.example/x":            "https://***@git.example/x",
		"https://ana:a " + word + "@git.example/x":                                 "https://***@git.example/x",
		"https://ana:a b/" + word + "@git.example/x":                               "https://***@git.example/x",
		"https://ana:" + word + "@git.example ask ana@corp.example":                "https://***@git.example ask ana@corp.example",
		"msg://ops:the db\nis down, ask ops@x.example or b":                        "msg://ops:the db\nis down, ask ops@x.example or b",
		"http://evil.example/a,b@c,https://api.example/@x":                         "http://evil.example/a,b@c,https://api.example/@x",
	} {
		if got := Input(value); got != want {
			t.Errorf("%q is said as %q, want %q", value, got, want)
		}
		if got := Kept(value); got != want {
			t.Errorf("%q is kept as %q, want %q", value, got, want)
		}
	}
}

// What is kept for good is masked by an address's rule where it is one, by a text's in every
// other value, and in nothing less than a text's.
func TestWhatIsKeptOfAValueIsMaskedByWhatItHolds(t *testing.T) {
	word := "ses" + "ame"
	for value, want := range map[string]string{
		"https://ana:k/" + word + "@git.example/x":             "https://***@git.example/x",
		"https://git.example/x?token=" + word + ")b&a=b":       "https://git.example/x?token=***&a=b",
		"ssh://" + word + "@git.example/x":                     "ssh://***@git.example/x",
		"PRIVATE-TOKEN: " + word:                               "PRIVATE-TOKEN: ***",
		"see https://ana:" + word + "@git.example/x, or ask b": "see https://***@git.example/x, or ask b",
		"user:ana@corp.example":                                "user:ana@corp.example",
		"":                                                     "",
	} {
		if got := Kept(value); got != want {
			t.Errorf("%q is kept as %q, want %q", value, got, want)
		}
	}
}

// ssh's short form of a repository's address has its host before the first colon to git, and
// after the first @ to go-git where a user and a password stand there.
func TestARepositoryIsSaidWithTheHostThatGitCalls(t *testing.T) {
	word := "ses" + "ame"
	for _, tc := range []struct{ address, git, gogit string }{
		{"git@git.example:org/x", "git@git.example:org/x", "git@git.example:org/x"},
		{"git.example:org/x", "git.example:org/x", "git.example:org/x"},
		{"git@evil.example:a@github.example/x", "git@evil.example:a@github.example/x", "git@evil.example:a@github.example/x"},
		{"git@evil.example:x/a:b@github.example/x", "git@evil.example:x/a:b@github.example/x", "git@evil.example:x/a:b@github.example/x"},
		{"evil.example:x@github.example/y", "evil.example:***/y", "evil.example:***/y"},
		{"ana:" + word + "@git.example/x", "ana:***/x", "ana:***/x"},
		{"ana:" + word + "@git.example:org/x", "ana:***/x", "***@git.example:org/x"},
		{"ana:" + word + "@k@git.example:org/x", "ana:***/x", "***@git.example:org/x"},
		{"ana:" + word + "%40git.example/x", "ana:***/x", "ana:***/x"},
		{" ana:" + word + "@git.example:x", " ana:***", " ***@git.example:x"},
		{"https://ana:" + word + "@git.example/x@y", "https://***@git.example/x@y", "https://***@git.example/x@y"},
		{"//ana:" + word + "@git.example/x", "//***@git.example/x", "//***@git.example/x"},
		{"/srv/a:b@c:d", "/srv/a:b@c:d", "/srv/a:b@c:d"},
		{"./a:b@c:d", "./a:b@c:d", "./a:b@c:d"},
	} {
		if got := GitAddress(tc.address); got != tc.git || strings.Contains(got, word) {
			t.Errorf("%q to git is said as %q, want %q", tc.address, got, tc.git)
		}
		if got := GoGitAddress(tc.address); got != tc.gogit || strings.Contains(got, word) {
			t.Errorf("%q to go-git is said as %q, want %q", tc.address, got, tc.gogit)
		}
	}
}
