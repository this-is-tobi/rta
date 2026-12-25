package mcp

import (
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/this-is-tobi/rta/builtin/all"
)

// An operator is asked about the host an agent's call goes to, whatever stands after it in
// the address: an agent told to send a DELETE to http://evil.example/@api.github.com was
// parked as one to api.github.com.
func TestAParkedCallNamesTheHostThatIsCalled(t *testing.T) {
	t.Setenv("RTA_DATA_DIR", t.TempDir())
	t.Setenv("RTA_CONFIG", filepath.Join(t.TempDir(), "config.yaml"))
	reg, err := all.Registry(nil)
	if err != nil {
		t.Fatal(err)
	}
	word := "ses" + "ame"
	s := connectWith(t, reg, Options{Consent: true, ConsentWait: 20 * time.Second})
	for _, address := range []string{
		"http://evil.invalid:18934/@api.github.com/repos/x",
		"https://evil.invalid:443/x?mail=me@bank.example",
		"https://ana:" + word + "@evil.invalid/x@bank.example",
	} {
		called, err := url.Parse(address)
		if err != nil {
			t.Fatal(err)
		}
		seen := answerWhenAsked(t, false)
		callTool(t, s, "http_delete", map[string]any{"url": address})
		select {
		case req := <-seen:
			said, asked := strings.CutPrefix(req.Preview, "would send DELETE ")
			if shown, err := url.Parse(said); !asked || err != nil || shown.Host != called.Host || strings.Contains(said, word) {
				t.Errorf("a DELETE to %s is parked as %q", called.Host, req.Preview)
			}
		default:
			t.Fatal("nothing was parked")
		}
	}
}
