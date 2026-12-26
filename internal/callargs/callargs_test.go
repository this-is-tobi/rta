package callargs

import (
	"encoding/json"
	"testing"
)

func TestArgumentsAreWrittenAgainAsTheyWereRead(t *testing.T) {
	for _, written := range []string{
		`{"args":{"id":9007199254740993,"limit":1000000}}`,
		`{"args":{"id":123456789012345678901234567890,"ratio":1.0,"small":1e-7}}`,
		`{"args":{"filter":{"must":[{"id":-9007199254740993},1.50,"a"]},"on":true}}`,
		`{"args":{}}`,
		`{"args":null}`,
	} {
		var read struct {
			Args Args `json:"args"`
		}
		if err := json.Unmarshal([]byte(written), &read); err != nil {
			t.Fatal(err)
		}
		again, err := json.Marshal(read)
		if err != nil {
			t.Fatal(err)
		}
		if string(again) != written {
			t.Errorf("read as %s, want %s", again, written)
		}
	}
}

func TestArgumentsThatAreNoObjectAreRefused(t *testing.T) {
	var a Args
	if err := json.Unmarshal([]byte(`["a"]`), &a); err == nil {
		t.Errorf("read as %v, want a refusal", a)
	}
}
