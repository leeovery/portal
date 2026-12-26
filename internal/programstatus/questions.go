package programstatus

import (
	"bytes"
	"time"
)

// asked is the question a program asks its terminal, up to its terminator:
// whether it reads reports. A program asks it once, as it starts, and most
// follow it with one every terminal answers, so that whichever answer comes
// first tells them.
const asked = opener + "?"

// answer is a terminal's yes, up to its terminator, naming each state and kind
// of block it reads.
const answer = asked + ":states=idle,working,done,blocked,error:kinds=permission,question,auth"

// partial is the question with the longer of its terminators begun: the most
// of one ever held back. Only its first byte and its last can begin another.
const partial = asked + "\x1b"

// Questions takes the question out of what a program prints to its terminal,
// for the one who passes that on to answer in the terminal's place. What could
// still become the question is held back from one read to the next.
type Questions struct {
	// held is how much of partial the output ends with, held back.
	held int
	// since is when the first of what is held was read.
	since time.Time
	// passed is what Take returns, kept to be filled again.
	passed []byte
}

// Take reads the next of what a program prints, read at now, and returns what
// to pass on, all of it but questions and what is held back, and the answer to
// each question taken out, ended as its question was. passed is good until the
// next Take.
func (q *Questions) Take(printed []byte, now time.Time) (passed []byte, answers []string) {
	q.passed = q.passed[:0]
	for len(printed) > 0 {
		if q.held == 0 {
			begins := bytes.IndexByte(printed, esc)
			if begins < 0 {
				q.passed = append(q.passed, printed...)
				break
			}
			q.passed = append(q.passed, printed[:begins]...)
			q.held, q.since = 1, now
			printed = printed[begins+1:]
			continue
		}
		if terminator := q.step(printed[0], now); terminator != "" {
			answers = append(answers, answer+terminator)
		}
		printed = printed[1:]
	}
	return q.passed, answers
}

// step reads c with something held, and returns the terminator of the question
// it ends, empty when it ends none. What c settles is no question is passed on.
func (q *Questions) step(c byte, now time.Time) (terminator string) {
	switch {
	case q.held < len(partial) && c == partial[q.held]:
		q.held++
		return ""
	case q.held == len(asked) && c == bel:
		q.held = 0
		return "\a"
	case q.held == len(partial) && c == '\\':
		q.held = 0
		return "\x1b\\"
	}
	settled := q.held
	if settled == len(partial) {
		// Its last ESC may begin another.
		settled--
		q.passed = append(q.passed, partial[:settled]...)
		q.held, q.since = 1, now
		return q.step(c, now)
	}
	q.passed = append(q.passed, partial[:settled]...)
	q.held = 0
	if c == esc {
		q.held, q.since = 1, now
	} else {
		q.passed = append(q.passed, c)
	}
	return ""
}

// Held is when the first of what is held back was read, zero with nothing
// held.
func (q *Questions) Held() time.Time {
	if q.held == 0 {
		return time.Time{}
	}
	return q.since
}

// Release gives up what is held back, to be passed on as it is. What follows it
// is passed on too, so a question it was the beginning of reaches the terminal,
// whose own answer stands.
func (q *Questions) Release() string {
	held := partial[:q.held]
	q.held = 0
	return held
}
