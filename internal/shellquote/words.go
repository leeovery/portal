package shellquote

import "strings"

const (
	// blanks and operators each end a word where they aren't quoted. An operator is
	// no word itself.
	blanks    = " \t\n"
	operators = ";&|<>()"
	// escapable is what a backslash escapes in double quotes, where it stands for
	// itself before anything else.
	escapable = "$`\"\\\n"
)

// Words splits line into the words a POSIX shell reads it as, quotes and escapes
// taken off and comments left out. It expands nothing, so a variable or a
// substitution stays as it is written. It is false for a line cut short: a quote
// left open, which a shell refuses, or a backslash with nothing after it.
func Words(line string) ([]string, bool) {
	s := splitter{rest: line}
	for s.rest != "" {
		if !s.step() {
			return nil, false
		}
	}
	s.end()
	return s.words, true
}

// splitter reads a line a piece at a time.
type splitter struct {
	rest  string
	words []string
	word  strings.Builder
	// within is whether a word has begun, which one of empty quotes has with
	// nothing in it.
	within bool
}

// step reads the next character, or quoted run, off rest. It is false where rest
// ends too soon.
func (s *splitter) step() bool {
	c := s.rest[0]
	s.rest = s.rest[1:]
	switch {
	case strings.IndexByte(blanks+operators, c) >= 0:
		s.end()
	case c == '#' && !s.within:
		_, s.rest, _ = strings.Cut(s.rest, "\n")
	case c == '\'':
		return s.single()
	case c == '"':
		return s.double()
	case c == '\\':
		return s.escaped()
	default:
		s.add(c)
	}
	return true
}

func (s *splitter) add(c byte) {
	s.within = true
	s.word.WriteByte(c)
}

func (s *splitter) end() {
	if s.within {
		s.words = append(s.words, s.word.String())
	}
	s.word.Reset()
	s.within = false
}

// escaped reads the character after a backslash as itself, but for the end of a
// line, which is joined to the next.
func (s *splitter) escaped() bool {
	if s.rest == "" {
		return false
	}
	c := s.rest[0]
	s.rest = s.rest[1:]
	if c != '\n' {
		s.add(c)
	}
	return true
}

func (s *splitter) single() bool {
	quoted, rest, closed := strings.Cut(s.rest, "'")
	s.word.WriteString(quoted)
	s.rest, s.within = rest, true
	return closed
}

func (s *splitter) double() bool {
	s.within = true
	for s.rest != "" {
		c := s.rest[0]
		s.rest = s.rest[1:]
		switch {
		case c == '"':
			return true
		case c == '\\' && s.rest != "" && strings.IndexByte(escapable, s.rest[0]) >= 0:
			s.escaped()
		default:
			s.word.WriteByte(c)
		}
	}
	return false
}
