package keys

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"

	"github.com/tyler-smith/go-bip39"
)

// What the standard publishes for the two ends of a seed, which hold whatever go-bip39
// comes to do.
func TestASeedIsWrittenAsTheStandardWritesIt(t *testing.T) {
	for _, c := range []struct {
		seed  []byte
		words string
	}{
		{make([]byte, 16), strings.Repeat("abandon ", 11) + "about"},
		{make([]byte, 32), strings.Repeat("abandon ", 23) + "art"},
		{bytes.Repeat([]byte{0xff}, 16), strings.Repeat("zoo ", 11) + "wrong"},
		{bytes.Repeat([]byte{0xff}, 32), strings.Repeat("zoo ", 23) + "vote"},
		{bytes.Repeat([]byte{0x7f}, 16), "legal winner thank year wave sausage worth useful legal winner thank yellow"},
	} {
		if got, err := toMnemonic(c.seed); err != nil || got != c.words {
			t.Errorf("%x is written %q (%v), want %q", c.seed, got, err, c.words)
		}
		if got, err := fromMnemonic(c.words); err != nil || !bytes.Equal(got, c.seed) {
			t.Errorf("%q is read as %x (%v), want %x", c.words, got, err, c.seed)
		}
	}
}

// A list with a word changed or two of them swapped writes phrases that this build reads back and
// that no other program does, so what is here is held to the file of the standard by its digest.
func TestTheWordsAreTheListOfTheStandard(t *testing.T) {
	const published = "2f5eed53a4727b4bf8880d8f3f199efc90e58503646d9ff8eff3a2ed3b24dbda"
	if got := fmt.Sprintf("%x", sha256.Sum256([]byte(english))); got != published {
		t.Errorf("the word list is %s, want %s", got, published)
	}
}

// go-bip39 is what these phrases were first written with, and what somebody else reads one
// with: the two have to say the same of every seed and of every phrase, a wrong one too.
func TestAPhraseIsTheOneTheModuleWrites(t *testing.T) {
	if !slices.Equal(strings.Fields(english), bip39.GetWordList()) {
		t.Fatal("the words are not the ones of the standard, or not in its order")
	}
	if !slices.IsSorted(strings.Fields(english)) {
		t.Fatal("the words are not in order, and are looked up as if they were")
	}
	// Seeded, so what fails here fails again.
	random := rand.New(rand.NewPCG(39, 2048))
	of := func(n int) []byte {
		b := make([]byte, n)
		for i := range b {
			b[i] = byte(random.Uint32())
		}
		return b
	}
	for n := range 41 {
		for range 200 {
			// Every other one starts with zeros, which a number drops and a seed keeps.
			seed := of(n)
			if random.IntN(2) == 0 {
				clear(seed[:n/3])
			}
			want, wantErr := bip39.NewMnemonic(seed)
			got, err := toMnemonic(seed)
			if got != want || (err == nil) != (wantErr == nil) {
				t.Fatalf("%x is written %q (%v), want %q (%v)", seed, got, err, want, wantErr)
			}
			if err != nil {
				continue
			}
			sameRead(t, want)
			// One word of it another, a word too many, a word short, and a word of nobody.
			words := strings.Fields(want)
			at := random.IntN(len(words))
			words[at] = bip39.GetWordList()[random.IntN(2048)]
			sameRead(t, strings.Join(words, "  "))
			sameRead(t, want+" zoo")
			sameRead(t, strings.Join(words[1:], " "))
			words[at] = strings.ToUpper(words[at])
			sameRead(t, strings.Join(words, "\n"))
		}
	}
	sameRead(t, "")
	sameRead(t, strings.Repeat("abandon ", 27))
}

// sameRead reads a phrase with both, and holds what a refusal says to a fixed text: the
// words of a phrase are a private key, and the module names the one it does not know.
func sameRead(t *testing.T, words string) {
	t.Helper()
	want, wantErr := bip39.EntropyFromMnemonic(words)
	says := ""
	switch {
	case errors.Is(wantErr, bip39.ErrInvalidMnemonic):
		says = "invalid phrase: wrong number of words"
	case errors.Is(wantErr, bip39.ErrChecksumIncorrect):
		says = "checksum mismatch: a word is wrong, out of order, or missing"
	case wantErr != nil:
		says = "one or more words are not valid BIP39 words"
	}
	got, err := fromMnemonic(words)
	said := ""
	if err != nil {
		said = err.Error()
	}
	if said != says || !bytes.Equal(got, want) {
		t.Fatalf("%q is read as %x (%q), want %x (%q)", words, got, said, want, says)
	}
}
