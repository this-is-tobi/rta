//go:build !race

package git

import (
	"strings"
	"testing"
	"time"
)

// Whoever wrote the repository wrote its config, and a value is looked through once for each
// thing that hides a credential: not once more for each address in it.
func TestTheLongestValueIsMaskedAtOnce(t *testing.T) {
	for _, unit := range []string{"a://b:c@ ", "http://b@h ", "http://b:c@h/", "a:b@c: ", "a:b@c:", "//a:b@", "@", ":", "/", "x", " ", "token=a ", "-u a:b "} {
		s := strings.Repeat(unit, maxShownBytes/len(unit))
		for name, mask := range map[string]func(string) string{"a value": maskCredentials, "an address": maskAddress} {
			least := time.Hour
			for range 3 {
				at := time.Now()
				mask(s)
				least = min(least, time.Since(at))
			}
			if least > 400*time.Millisecond {
				t.Errorf("%s of %d bytes of %q took %v to mask", name, len(s), unit, least)
			}
		}
	}
}
