package agentlog

import "github.com/this-is-tobi/rta/internal/seal"

// pinLabel keeps what the record's key makes of a stamp apart from what it seals. All that
// it seals begins with a seal, which is hex, or with the brace of a line, and this begins
// with neither, so no stamp is the seal of a row that somebody would like to write.
const pinLabel = "row's stamp\x00"

// pinOf is stamp as the record of key holds it.
//
// **Not the stamp itself, which is a digest of a connection and can be tried for.** Whoever
// has a copy of the record and knows the rest of a connection would find a short value in it
// by hashing one after the other, a password that was mistyped into a key nobody declares
// among them. With the key, which stays where the record is written, there is nothing to
// compare a try with.
func pinOf(key []byte, stamp string) string {
	if stamp == "" {
		return ""
	}
	return seal.MAC(key, []byte(pinLabel+stamp))
}

// Pinned reports whether e holds stamp: whether what stamp is of was the same when the row
// was written. A row with no pin holds none but the empty one.
//
// A key that cannot be read says so and not that they differ. The caller has a record that
// verified, which takes the same key, so this is a file that went away in between.
func (e Entry) Pinned(stamp string) (bool, error) {
	if e.Pin == "" || stamp == "" {
		return e.Pin == stamp, nil
	}
	key, err := seal.Key(keyFile, false)
	if err != nil {
		return false, err
	}
	return seal.Equal(e.Pin, pinOf(key, stamp)), nil
}
