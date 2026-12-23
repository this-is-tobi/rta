package syntax

import "strings"

const byteOrder = "\ufeff"

// readLog goes through what a program wrote about itself as it ran: when, how bad it
// is, and what happened. The time is what a reader skips, and how bad it is what they
// are looking for, so those two are marked and the message is left as it is.
//
// There is no one form of a log, so a line is held to three things that are common to
// most: the time is first, the level is a word written to be found, and a line that
// opens with its level, as a compiler's and a build's do, is about nothing else.
func readLog(s *scanner) {
	for i := 0; i < len(s.text); i++ {
		eol := s.line(i)
		// A file written on Windows, and every log GitHub stores, begins with one.
		if s.has(i, byteOrder) {
			i += len(byteOrder)
		}
		at := i + stamp(s.text[i:eol])
		s.mark(Comment, i, at)
		at = s.blanks(at)
		if at < eol {
			s.message(at, eol)
		}
		i = eol
	}
}

// message marks the level in text[from:eol], which follows a line's time.
func (s *scanner) message(from, eol int) {
	line := s.text[from:eol]
	// What a runner of builds puts before a line: ##[error], ##[group].
	if rest, ok := strings.CutPrefix(line, "##["); ok {
		word, _, closed := strings.Cut(rest, "]")
		if kind, known := markers[word]; closed && known {
			s.mark(kind, from, eol)
			return
		}
	}
	if word, _, ok := strings.Cut(line, ":"); ok && len(word) <= longest {
		if kind := levels[strings.ToLower(word)]; kind == Fault || kind == Warning {
			s.mark(kind, from, eol)
			return
		}
	}
	// klog's: the level is a letter and the day follows it, "E1223 10:20:01.123456".
	if len(line) > 6 && line[5] == ' ' && digits(line[1:5]) && clock(line[6:]) > 0 {
		if kind, ok := letters[line[0]]; ok {
			s.mark(kind, from, from+5+1+clock(line[6:]))
			return
		}
	}
	s.level(from, eol)
}

// level marks the first word of text[from:eol] that says how bad the line is: one in
// capitals, one in square brackets, or what a key called level is given. A word of a
// sentence is none of those, so "0 errors" and "no error" are left alone, and only the
// first is one: what follows it is the message, which may quote another.
func (s *scanner) level(from, eol int) {
	named := false // whether the word before is a key whose value is a level
	for i := from; i < eol; {
		if !inWord(s.text[i]) {
			i++
			continue
		}
		end := i
		for end < eol && inWord(s.text[end]) {
			end++
		}
		word := s.text[i:end]
		if len(word) <= longest {
			low := strings.ToLower(word)
			if kind, ok := levels[low]; ok && (named || word == strings.ToUpper(word) || s.bracketed(i, end, eol)) {
				s.mark(kind, i, end)
				break
			}
			named = (low == "level" || low == "lvl" || low == "severity") && end < eol && s.is(end, `=:"`)
		} else {
			named = false
		}
		i = end
	}
	s.looked += eol - from
}

func (s *scanner) bracketed(from, to, eol int) bool {
	return from > 0 && s.text[from-1] == '[' && to < eol && s.text[to] == ']'
}

// inWord reports whether b is part of a word of a log: ERROR_COUNT and no-error are one
// each, and neither is a level.
func inWord(b byte) bool { return letter(b) || digit(b) || b == '_' || b == '-' }

var levels = map[string]Kind{
	"error": Fault, "err": Fault, "fatal": Fault, "panic": Fault, "critical": Fault, "crit": Fault, "severe": Fault,
	"emerg": Fault, "emergency": Fault, "alert": Fault, "fail": Fault, "failed": Fault, "failure": Fault,
	"warn": Warning, "warning": Warning,
	"info": Comment, "notice": Comment, "debug": Comment, "trace": Comment, "verbose": Comment,
}

// longest is the length of the longest of levels: a longer word is none of them, and is
// not worth lowering.
const longest = len("emergency")

var markers = map[string]Kind{
	"error": Fault, "warning": Warning, "group": Title, "section": Title, "endgroup": Comment, "debug": Comment,
	"command": Keyword, "notice": Mark,
}

var letters = map[byte]Kind{'E': Fault, 'F': Fault, 'W': Warning, 'I': Comment, 'D': Comment}

// stamp is how much of the start of line says when it was written, and 0 where nothing
// does: a date and a time, or a time, between brackets or not.
func stamp(line string) int {
	at, bracket := 0, false
	if strings.HasPrefix(line, "[") {
		at, bracket = 1, true
	}
	if d := date(line[at:]); d > 0 {
		at += d
		if at >= len(line) || (line[at] != 'T' && line[at] != ' ') {
			return 0
		}
		at++
	}
	c := clock(line[at:])
	if c == 0 {
		return 0
	}
	at += c + zone(line[at+c:])
	if bracket {
		if at >= len(line) || line[at] != ']' {
			return 0
		}
		at++
	}
	return at
}

// date is the length of the date line begins with: 2026-12-23 or 2026/12/23.
func date(line string) int {
	const n = len("2026-12-23")
	if len(line) < n || (line[4] != '-' && line[4] != '/') || line[7] != line[4] ||
		!digits(line[:4]) || !digits(line[5:7]) || !digits(line[8:n]) {
		return 0
	}
	return n
}

// clock is the length of the time line begins with: 10:20:01, and the part of a second
// after it, which some write after a comma.
func clock(line string) int {
	n := len("10:20:01")
	if len(line) < n || line[2] != ':' || line[5] != ':' || !digits(line[:2]) || !digits(line[3:5]) || !digits(line[6:n]) {
		return 0
	}
	if n+1 < len(line) && (line[n] == '.' || line[n] == ',') && digit(line[n+1]) {
		for n++; n < len(line) && digit(line[n]); n++ {
		}
	}
	return n
}

// zone is the length of the offset line begins with: Z, +02:00 or +0200.
func zone(line string) int {
	switch {
	case strings.HasPrefix(line, "Z"):
		return 1
	case len(line) < 5 || (line[0] != '+' && line[0] != '-') || !digits(line[1:3]):
		return 0
	case digits(line[3:5]):
		return 5
	case len(line) > 5 && line[3] == ':' && digits(line[4:6]):
		return 6
	}
	return 0
}

func digits(s string) bool {
	for i := range len(s) {
		if !digit(s[i]) {
			return false
		}
	}
	return true
}
