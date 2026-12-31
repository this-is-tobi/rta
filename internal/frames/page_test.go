package frames

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

// The page is all that somebody who writes a plugin in another language has to go by:
// a number that is wrong there is an afternoon of reading bytes.
func TestTheProtocolPageGivesTheNumbersTheConnectionUses(t *testing.T) {
	raw, err := os.ReadFile("../../docs/40-plugins/26-the-plugin-protocol.md")
	if err != nil {
		t.Fatal(err)
	}
	page := string(raw)
	for _, want := range []string{
		fmt.Sprintf("`%s` is `%s` in the environment: descriptor %d", Variable, Value, Descriptor),
		fmt.Sprintf("| `%d` | What you declare | `DescribeRequest` | `%#x` | `DescribeResponse` |", Describe, Describe|Answer),
		fmt.Sprintf("| `%d` | Run a capability | `CallRequest` | `%#x` | `CallResponse` |", Call, Call|Answer),
		fmt.Sprintf("| `%d` | The current values of a record, to edit | `PrefillRequest` | `%#x` | `PrefillResponse` |", Prefill, Prefill|Answer),
		fmt.Sprintf("| `%d` | What an input could be | `SuggestRequest` | `%#x` | `SuggestResponse` |", Suggest, Suggest|Answer),
		fmt.Sprintf("| `%d` | Stop working on the call of this number |", Cancel),
		fmt.Sprintf("the kind of the request plus `%#x`", Answer),
		fmt.Sprintf("`%#x` answers any request that makes no sense", Fault),
		fmt.Sprintf("The numbers `%#x` and `%#x` are kept for later", Ask, Part),
		fmt.Sprintf("| The sentence of a `%#x` | %d KiB |", Fault, mostFault>>10),
		fmt.Sprintf("| `CallResponse` to a person | %d GiB |", (mostEver+1)>>30),
		fmt.Sprintf("| Calls you were told to stop and have not answered | %d |", mostLeft),
		fmt.Sprintf("is the version of this page, `%d`.", Protocol),
		"each behind a header of nine bytes",
	} {
		if !strings.Contains(page, want) {
			t.Errorf("the page does not say: %s", want)
		}
	}
	if headSize != 9 {
		t.Errorf("a header is %d bytes, and the page says nine", headSize)
	}
}
