package keys

import (
	"crypto/sha256"
	_ "embed"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// english is the word list of BIP39, byte for byte as the standard publishes it: one word
// for each value of eleven bits, in alphabetical order.
//
// The two functions below are what rta needs of BIP39, and are written here because
// go-bip39 builds nine word lists before main, in every process, whatever it was started
// for. A phrase is a number in base 2048 with a checksum after it, and no cryptography but
// that one SHA-256. The tests hold both functions to go-bip39, on seeds of every length and
// on phrases that are wrong.
//
//go:embed bip39-english.txt
var english string

// toMnemonic renders a 32-byte ed25519 seed as 24 space-separated BIP39
// words: 256 bits of entropy plus an 8-bit checksum, at 11 bits per word.
// BIP39 writes shorter seeds too, with a checksum of one bit for every four
// bytes. A whole byte of it is added here whatever the seed: what is left
// over when the last word is full is the part a shorter one has no use for.
func toMnemonic(seed []byte) (string, error) {
	if n := len(seed); n < 16 || n > 32 || n%4 != 0 {
		return "", fmt.Errorf("encoding the seed as words: it is %d bytes, not 16 to 32 in steps of 4", n)
	}
	list := strings.Fields(english)
	sum := sha256.Sum256(seed)
	words := make([]string, 0, 24)
	held, bits := 0, 0
	for _, b := range slices.Concat(seed, sum[:1]) {
		held, bits = held<<8|int(b), bits+8
		if bits >= 11 {
			bits -= 11
			words = append(words, list[held>>bits])
			held &= 1<<bits - 1
		}
	}
	return strings.Join(words, " "), nil
}

// fromMnemonic recovers the entropy a BIP39 phrase encodes — the seed
// toMnemonic started from, for a phrase this package produced.
//
// The seed a phrase stands for is handed back only if it is written as that
// phrase, checksum and all, which is what catches a single mistyped, dropped
// or reordered word: the call fails outright, rather than silently handing
// back 32 bytes that happen to be wrong.
//
// What an error says is fixed and never carries a word of the phrase. These
// words are private key material — runBackup says not to put them anywhere the
// key file itself would not go — so not even the one word that is in no list
// may reach a renderer.
func fromMnemonic(phrase string) ([]byte, error) {
	words := strings.Fields(phrase)
	if n := len(words); n < 12 || n > 24 || n%3 != 0 {
		return nil, errors.New("invalid phrase: wrong number of words")
	}
	list := strings.Fields(english)
	var seed []byte
	held, bits := 0, 0
	for _, word := range words {
		at, known := slices.BinarySearch(list, word)
		if !known {
			return nil, errors.New("one or more words are not valid BIP39 words")
		}
		held, bits = held<<11|at, bits+11
		for bits >= 8 {
			bits -= 8
			seed = append(seed, byte(held>>bits&0xff))
			held &= 1<<bits - 1
		}
	}
	// Of 24 words the last byte is the checksum, of fewer it is in the bits left over.
	seed = seed[:len(words)/3*4]
	if again, err := toMnemonic(seed); err != nil || again != strings.Join(words, " ") {
		return nil, errors.New("checksum mismatch: a word is wrong, out of order, or missing")
	}
	return seed, nil
}
