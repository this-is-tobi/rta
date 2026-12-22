package usage

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"time"
)

// reader reads one CLI's history.
//
// files lists every history file under the CLI's configuration root, until
// l says to stop; read reads one from where st stands, gives each call and
// refusal to s, and says where it stopped, how many more lines it skipped for
// their length, and its cursor for the next read. A reader never moves st
// itself: the catch-up does, so that a read that failed half-way leaves the
// cursor where it was and nothing it gave is kept twice.
type reader interface {
	cli() string
	files(root string, l *listing) ([]string, error)
	read(f *os.File, st *File, s sink, deadline time.Time) (next int64, long int, state json.RawMessage, err error)
}

// listing is a catch-up's listing of the history files: when it has to stop,
// and whether it did.
//
// Listing is a look at every directory of a home and at every file in it,
// and on a home on a network volume with thousands of transcripts that alone
// can take longer than a view redrawn every second has. So it stops at the
// catch-up's deadline as the reading does, between two directories, and a
// root it did not list whole has none of its files read or retired: the next
// catch-up lists it again.
type listing struct {
	deadline time.Time
	cut      bool
	// unseen is the directories and files the listing could not look at for
	// a reason other than their not being there.
	unseen []string
}

// over says the deadline passed, and from then on that the listing was cut.
func (l *listing) over() bool {
	if !l.cut && !l.deadline.IsZero() && !time.Now().Before(l.deadline) {
		l.cut = true
	}
	return l.cut
}

// failed takes path for one the listing could not look at for err, unless that
// says it is not there: a session deleted as rta lists is no failure.
func (l *listing) failed(path string, err error) {
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		l.unseen = append(l.unseen, path)
	}
}

// sink is where a reader puts what it read from one file.
type sink struct {
	add    func(at time.Time, k Key, c Counts)
	refuse func(Refusal)
	// root is the CLI's configuration root the file is under: a refusal is
	// the plan's of the account that root signs in to.
	root string
	// project is the project a working directory belongs to, named as rta's
	// record names a session's.
	project func(cwd string) string
	// longAbove is the prompt size past which model is priced at its long
	// rate (0 for none): the tier is decided as a call is read, since what
	// decides it is that one call's prompt.
	longAbove func(model string) int64
}
