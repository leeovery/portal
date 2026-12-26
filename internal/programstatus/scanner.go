package programstatus

import "bytes"

const (
	esc = 0x1b
	bel = 0x07
	// can and sub end a sequence begun, as a terminal reads them.
	can = 0x18
	sub = 0x1a
)

// opener is what every report begins with.
const opener = "\x1b]7501;"

// maxBody bounds a report's body, so that with its opener and the shorter of
// the two terminators it is no longer than a report may be.
const maxBody = maxSequence - len(opener) - 1

// Scanner finds the reports in what a program prints, however its reads split
// it. It holds at most the one report under way, and every ESC begins afresh,
// so a report malformed, too long or never finished costs none after it.
type Scanner struct {
	// matched is how much of opener the output ends with: all of it, within a
	// report's body.
	matched int
	// ending is set once a body is followed by an ESC, which ends it when a
	// backslash comes next.
	ending bool
	body   [maxBody]byte
	n      int
}

// Scan reads the next of what is printed, and hands report each report that
// ends in it, in order. A full reset of the terminal (RIS), which leaves it no
// record, is handed on as a clear of them all.
func (s *Scanner) Scan(printed []byte, report func(Report)) {
	for len(printed) > 0 {
		if s.matched == 0 {
			begins := bytes.IndexByte(printed, esc)
			if begins < 0 {
				return
			}
			printed = printed[begins:]
		}
		if c := printed[0]; s.matched < len(opener) {
			s.open(c, report)
		} else {
			s.read(c, report)
		}
		printed = printed[1:]
	}
}

// open reads c as the next of an opener.
func (s *Scanner) open(c byte, report func(Report)) {
	switch c {
	case opener[s.matched]:
		s.matched++
		s.n, s.ending = 0, false
	case esc:
		s.matched = 1
	default:
		if s.matched == 1 && c == 'c' {
			report(Report{State: Clear})
		}
		s.matched = 0
	}
}

// read reads c as the next of a report's body.
func (s *Scanner) read(c byte, report func(Report)) {
	switch {
	case s.ending && c == '\\':
		s.end(len("\x1b\\"), report)
	case s.ending:
		s.matched = 1
		s.open(c, report)
	case c == esc:
		s.ending = true
	case c == bel:
		s.end(len("\a"), report)
	case c == can, c == sub, s.n == len(s.body):
		s.matched = 0
	default:
		s.body[s.n] = c
		s.n++
	}
}

// end hands on the report whose body a terminator of the given length ends.
func (s *Scanner) end(terminator int, report func(Report)) {
	s.matched = 0
	if len(opener)+s.n+terminator > maxSequence {
		return
	}
	if r, ok := parseReport(s.body[:s.n]); ok {
		report(r)
	}
}
