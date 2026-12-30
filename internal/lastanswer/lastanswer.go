// Package lastanswer keeps the last answer of a slow dashboard tile between two starts of
// the TUI.
//
// A capability that declares an hour or more between runs says that its answer moves by the
// hour and that a run costs something somebody else answers for: a request per product, a
// registry query per package. Such a tile used to be left unrun when the TUI opened, since
// each launch would have spent the budget of all of them at once, and a terminal opened for
// a minute never showed what it said. With the last answer on disk, and when it was given,
// a launch shows it and runs what is due: the pace then bounds the day and not the process.
//
// **Only for a capability that declares it** (plugin.Capability.Keep). An answer goes from
// the screen to the disk, which is not rta's to decide by how slow it is: gen.overview
// paces itself by the day, and what it draws is passwords.
package lastanswer

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"google.golang.org/protobuf/proto"

	"github.com/this-is-tobi/rta/internal/atomicfile"
	"github.com/this-is-tobi/rta/internal/paths"
	"github.com/this-is-tobi/rta/internal/seal"
	"github.com/this-is-tobi/rta/pkg/sdk/wire"
	"github.com/this-is-tobi/rta/pkg/view"
	rtav1 "github.com/this-is-tobi/rta/proto/rta/v1"
)

const (
	folder = "last-answers"
	// keyFile is beside the folder and not in it, where prune would take it for an old
	// answer.
	keyFile = "last-answers.key"

	// keptFor is how long an answer is worth showing. Past it the tile is asked again as
	// one that never ran, and its file goes with the next answer written: a tile taken off
	// the dashboard, or an environment nobody uses any more, leaves nothing behind.
	keptFor = 7 * 24 * time.Hour

	// maxAnswer bounds one answer, on the way in and on the way out: the folder is one that
	// something with less trust than the operator can write (atomicfile.ReadCapped).
	maxAnswer = 1 << 20

	macLen  = 2 * sha256.Size
	timeLen = 8
)

// nameOf is the file of a question. The digest and not the question, which names profiles
// and what the tile was given.
func nameOf(question string) string {
	sum := sha256.Sum256([]byte(question))
	return hex.EncodeToString(sum[:]) + ".pb"
}

func dir() string { return filepath.Join(paths.Data(), folder) }

// macOf is the seal of an answer: over whose file it is in and when it was given as well as
// what it says, so that neither can be changed, nor one answer moved to another's place.
// The first two have one length each, so no two entries read the same.
//
// A row of a kept answer is one that keys act on (an upgrade reads its package from it), and
// what this stops is a change to an answer, and an answer beside a key that stays. It does
// not stop what can write the key as well: that one writes both, having read neither. A
// confined plugin can write neither, being refused the whole data directory.
func macOf(key []byte, name string, body []byte) string {
	return seal.MAC(key, append([]byte(name), body...))
}

// Usable is whether an answer written now would be there at the next start.
func Usable() bool {
	if _, err := paths.EnsureData(); err != nil {
		return false
	}
	return os.MkdirAll(dir(), 0o700) == nil
}

// Write keeps v as the last answer to question, given at the time at.
//
// A failure is nobody's to act on: the next start runs the tile, or says that it did not.
// An answer that is not kept takes the one before it along, which is no longer the last.
func Write(question string, v view.View, at time.Time) {
	path := filepath.Join(dir(), nameOf(question))
	body, err := proto.Marshal(wire.AnswerToProto(view.Redact(v)))
	if err != nil || len(body) > maxAnswer || !Usable() {
		_ = os.Remove(path)
		return
	}
	key, err := seal.Key(keyFile, true)
	if err != nil {
		return
	}
	entry := append(binary.BigEndian.AppendUint64(nil, uint64(at.UnixNano())), body...)
	if atomicfile.Write(path, append([]byte(macOf(key, nameOf(question), entry)), entry...), 0o600) == nil {
		prune(time.Now())
	}
}

// Read is the last answer to question and when it was given, and false when there is none
// worth showing at now. An entry rta did not write as it stands is none: the tile is asked
// again, which gives the same answer.
func Read(question string, now time.Time) (v view.View, at time.Time, ok bool) {
	raw, err := atomicfile.ReadCapped(filepath.Join(dir(), nameOf(question)), maxAnswer+macLen+timeLen)
	if err != nil || len(raw) < macLen+timeLen {
		return nil, time.Time{}, false
	}
	key, err := seal.Key(keyFile, false)
	if err != nil {
		return nil, time.Time{}, false
	}
	mac, entry := string(raw[:macLen]), raw[macLen:]
	if !seal.Equal(mac, macOf(key, nameOf(question), entry)) {
		return nil, time.Time{}, false
	}
	at = time.Unix(0, int64(binary.BigEndian.Uint64(entry))) //nolint:gosec // rta wrote it from an int64, and the seal over it held
	if at.After(now) || now.Sub(at) > keptFor {
		return nil, time.Time{}, false
	}
	var answer rtav1.CallResponse
	if err := proto.Unmarshal(entry[timeLen:], &answer); err != nil {
		return nil, time.Time{}, false
	}
	v = wire.AnswerFromProto(&answer)
	if _, unknown := v.(*view.Error); v == nil || unknown {
		return nil, time.Time{}, false
	}
	return v, at, true
}

// keptName is what nameOf makes, which is all prune removes.
var keptName = regexp.MustCompile(`^[0-9a-f]{64}\.pb$`)

// prune removes the answers no tile has given for as long as one is shown.
func prune(now time.Time) {
	entries, err := os.ReadDir(dir())
	if err != nil {
		return
	}
	for _, e := range entries {
		if !keptName.MatchString(atomicfile.NameFor(e.Name())) {
			continue
		}
		if info, err := e.Info(); err == nil && now.Sub(info.ModTime()) > keptFor {
			_ = os.Remove(filepath.Join(dir(), e.Name()))
		}
	}
}
