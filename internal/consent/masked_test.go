package consent

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"
)

// maskedCall is a call whose token is shown as three stars and is value.
func maskedCall(value any) Call {
	c := aCall()
	c.Args = map[string]any{"key": "db-password", "token": "***"}
	c.Masked = []string{"token"}
	c.Runs = map[string]any{"key": "db-password", "token": value}
	return c
}

// askTo asks c, which is let go of when the test ends.
func askTo(t *testing.T, c Call) *Parked {
	t.Helper()
	p, err := Ask(c, time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

// Every pair of these reads the same where it is shown, or did in one encoding or another: a
// list of two and the text it prints as, a number and its digits, two bytes that are not
// text and are drawn as one character.
func TestCallsThatRunDifferentlyAreTwoQuestions(t *testing.T) {
	for name, c := range map[string]struct{ one, other any }{
		"a password":             {"one", "two"},
		"a list and a text":      {[]string{"a", "b"}, "[a b]"},
		"two words and one":      {[]any{"a", "b"}, []any{"a b"}},
		"a number and its digit": {1, "1"},
		"nothing and no text":    {nil, ""},
		"bytes that are no text": {"/r/\xff", "/r/\xfe"},
		"one in a block":         {map[string]any{"a": []any{"b"}}, map[string]any{"a": "[b]"}},
	} {
		t.Run(name, func(t *testing.T) {
			isolate(t)
			first, retry, other := askTo(t, maskedCall(c.one)), askTo(t, maskedCall(c.one)), askTo(t, maskedCall(c.other))
			if first.Request.ID != retry.Request.ID {
				t.Error("the same call sent again is another question")
			}
			if first.Request.ID == other.Request.ID {
				t.Error("a call that runs with something else joined the question about the first")
			}
			if first.Request.Digest != other.Request.Digest {
				t.Error("the request tells whoever reads it that the two are not alike in what it does not show")
			}
		})
	}
}

// A call is asked about with what it was going to do. One that is sent again, and would do
// something else by now, is not what the person is reading.
func TestACallThatWouldDoSomethingElseIsAnotherQuestion(t *testing.T) {
	isolate(t)
	c := maskedCall("one")
	c.Preview = "would remove a draft"
	first := askTo(t, c)
	c.Preview = "would remove the contract"
	if other := askTo(t, c); other.Request.ID == first.Request.ID {
		t.Error("a call with another outcome joined the question about the first")
	}
}

// The request is a file, and what an operator on another machine is sent: what the call runs
// with is in neither, nor anything to try a password against.
func TestWhatACallRunsWithIsNotWritten(t *testing.T) {
	isolate(t)
	written := func(password string) string {
		p := askTo(t, maskedCall(password))
		raw, err := os.ReadFile(requestPath(p.Request.ID))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(raw), password) {
			t.Errorf("the request holds the password:\n%s", raw)
		}
		return strings.ReplaceAll(string(raw), p.Request.ID, "<id>")
	}
	stripTimes := func(s string) string {
		return strings.Join(slices.DeleteFunc(strings.Split(s, "\n"), func(line string) bool {
			return strings.Contains(line, `"asked_at"`) || strings.Contains(line, `"deadline"`)
		}), "\n")
	}
	one, two := stripTimes(written("hunter2")), stripTimes(written("correct-horse"))
	if one != two {
		t.Errorf("two calls that differ in a password are two files:\n%s\n%s", one, two)
	}
}

// What a card says of an argument is true of the call: nothing where all of it is shown, and
// each argument that holds something else than what is read.
func TestARequestSaysWhatAPersonIsNotShown(t *testing.T) {
	if r := (Request{Args: map[string]any{"key": "***"}}); r.Unread() != "" || r.Less() != "" {
		t.Errorf("a call that is shown whole says %q%q", r.Unread(), r.Less())
	}
	r := Request{Masked: []string{"data", "url"}}
	if got, want := r.Unread(), "a credential, or what reads as one, in data and url: the call carries it as it was sent"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if r.Less() == "" {
		t.Error("a sentence that says the arguments are the whole of the call takes nothing back")
	}
}

// A call too long to describe is answered by its arguments alone, and the words that say so
// claim no more than is there.
func TestALongCallThatMasksSomethingSaysSo(t *testing.T) {
	isolate(t)
	c := maskedCall("one")
	c.Preview = strings.Repeat("x", maxRequest)
	if got := askTo(t, c).Request.Why; !strings.Contains(got, "the whole of what you are approving, less what is masked") {
		t.Errorf("it says %q", got)
	}
}
