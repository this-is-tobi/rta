package activity

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"time"
)

// Heard is what one CLI's hook has delivered: when it last did, and how many
// events it delivered today.
type Heard struct {
	Last  time.Time
	Today int
}

// LastHeard says, for each CLI named, when its hook last delivered an event and
// how many it delivered today, reading the record back from now as far as from.
// An event that came through another CLI's hook (Via) counts for the hook that
// received it: the question is whether that hook runs.
//
// **Read for a hook that is never heard from.** A person who installs into two
// CLIs and uses one asks this of the other on every `rta hook status` and
// every doctor run, and the answer is the whole record read for nothing: 64
// MiB at the default cap. So a line is parsed only when it names one of the
// CLIs asked about, as rta writes the name (`"cli":"copilot"`); a line that
// does not is skipped at the speed of a byte search. A line somebody else
// wrote, spelled another way, is not one rta wrote, and this is not the place
// to read it.
func LastHeard(dataDir string, clis []string, from, now time.Time) (map[string]Heard, error) {
	out := make(map[string]Heard, len(clis))
	names := make([][]byte, 0, 2*len(clis))
	for _, c := range clis {
		out[c] = Heard{}
		names = append(names, []byte(`"cli":"`+c+`"`), []byte(`"via":"`+c+`"`))
	}
	all, err := days(dataDir)
	if err != nil {
		return out, err
	}
	today, first := startOfDay(now), startOfDay(from)
	for i := len(all) - 1; i >= 0; i-- {
		d := all[i]
		if d.day.Before(first) {
			break
		}
		if d.day.Before(today) && !anyUnheard(out) {
			break
		}
		if err := hearDay(d.path, names, from, d.day.Equal(today), out); err != nil {
			return out, err
		}
	}
	return out, nil
}

func anyUnheard(heard map[string]Heard) bool {
	for _, h := range heard {
		if h.Last.IsZero() {
			return true
		}
	}
	return false
}

// hearDay reads one day's file into heard, counting today's events when the
// day is today.
func hearDay(path string, names [][]byte, from time.Time, isToday bool, heard map[string]Heard) error {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	r := bufio.NewReaderSize(f, longestRead)
	for {
		line, err := r.ReadSlice('\n')
		if errors.Is(err, bufio.ErrBufferFull) {
			if err := skipLine(r); err != nil {
				return nil
			}
			continue
		}
		if namesAny(line, names) {
			var e struct {
				V   int       `json:"v"`
				At  time.Time `json:"at"`
				CLI string    `json:"cli"`
				Via string    `json:"via"`
			}
			if json.Unmarshal(line, &e) == nil && e.V >= 1 && !e.At.IsZero() && !e.At.Before(from) {
				hook := e.CLI
				if e.Via != "" {
					hook = e.Via
				}
				if h, ok := heard[hook]; ok {
					if e.At.After(h.Last) {
						h.Last = e.At
					}
					if isToday {
						h.Today++
					}
					heard[hook] = h
				}
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func namesAny(line []byte, names [][]byte) bool {
	for _, n := range names {
		if bytes.Contains(line, n) {
			return true
		}
	}
	return false
}
