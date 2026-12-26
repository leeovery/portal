// Package programstatus is the Program Status Protocol, OSC 7501, by which a
// program tells its terminal what it is doing, as a terminal reads it: the
// reports in what a program prints (Scanner), the records they leave
// (Records), and the question a program asks as it starts (Questions). The
// protocol is https://www.superlogical.com/rex/docs/build/program-status,
// revision 0.4.
//
// Anyone who can print to a terminal can send a report, so nothing here grows
// with what one holds, and none of its words, a message or a title, is handed
// on: they are checked as the protocol asks, and dropped.
package programstatus

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"strings"
	"unicode/utf8"
)

// State is what a report says its program is doing. The zero State is none.
type State uint8

const (
	// Idle is at rest, waiting for the user's next instruction.
	Idle State = iota + 1
	// Working is running.
	Working
	// Done is a piece of work finished, its result not yet seen.
	Done
	// Blocked is unable to go on until the user does something.
	Blocked
	// Error is failed and stopped.
	Error
	// Clear is no state: a report of it removes the record it names and every
	// record beneath it, or, naming none, every record there is.
	Clear
)

// words is each state as a report spells it.
var words = [...]string{Idle: "idle", Working: "working", Done: "done", Blocked: "blocked", Error: "error", Clear: "clear"}

func (s State) String() string {
	if int(s) < len(words) && s != 0 {
		return words[s]
	}
	return fmt.Sprintf("State(%d)", uint8(s))
}

// stateOf is the state word spells, zero for one unknown here.
func stateOf(word []byte) State {
	for s, known := range words {
		if known != "" && string(word) == known {
			return State(s)
		}
	}
	return 0
}

// Ended reports whether s is how a piece of work ended, done or failed: news
// that outlasts the program that reports it, and is new each time it is
// reported. Any other state is what a program is at, and goes with it.
func (s State) Ended() bool { return s == Done || s == Error }

// Report is one report: a state, and the record it is of.
type Report struct {
	State State
	// ID names the record, as segments parted by slashes, each record beneath
	// the ones its earlier segments name. Empty is the root record, above
	// every other, which is a program's own.
	ID string
}

// The protocol's limits. A report that breaks one is dropped whole.
const (
	// maxSequence bounds a report from its ESC to the end of its terminator.
	maxSequence = 4096
	maxKey      = 16
	maxApp      = 32
	maxMessage  = 2048
	maxTitle    = 192
	maxID       = 128
	maxSegment  = 32
	maxDepth    = 8
)

// fields is what a report's pairs hold of the keys whose limits decide
// whether it stands.
type fields struct {
	state, id, app, msg, title []byte
	// named reports that the report carries an id, malformed or not.
	named bool
}

// parseReport reads the body of an OSC 7501, what follows its number. It is
// false for a report the protocol has a terminal ignore: one with no state or
// one unknown here, as the support question is, one that breaks a limit, one
// whose id is malformed, and one whose text is not base64 of text free of
// control characters.
func parseReport(body []byte) (Report, bool) {
	var f fields
	for pair := range bytes.SplitSeq(body, []byte(":")) {
		if !f.read(pair) {
			return Report{}, false
		}
	}
	state := stateOf(f.state)
	switch {
	case state == 0, f.named && !validID(f.id), len(f.app) > maxApp:
		return Report{}, false
	case !validText(f.msg, maxMessage), !validText(f.title, maxTitle):
		return Report{}, false
	}
	return Report{State: state, ID: string(f.id)}, true
}

// read takes one pair, a later one of a key standing for an earlier. It skips
// a malformed pair and an unknown key, as the protocol asks, and is false for
// a key too long, which drops the report. An id malformed is taken as it is,
// for the whole report to be dropped by: skipped, it would leave the report
// standing for the root record.
func (f *fields) read(pair []byte) bool {
	key, value, ok := bytes.Cut(pair, []byte("="))
	key, value = bytes.TrimSpace(key), bytes.TrimSpace(value)
	if len(key) > maxKey {
		return false
	}
	if ok && string(key) == "id" {
		f.id, f.named = value, true
		return true
	}
	if !ok || !all(value, valueByte) {
		return true
	}
	switch string(key) {
	case "state":
		f.state = value
	case "app":
		f.app = value
	case "msg":
		f.msg = value
	case "title":
		f.title = value
	}
	return true
}

func all(b []byte, ok func(byte) bool) bool {
	for _, c := range b {
		if !ok(c) {
			return false
		}
	}
	return true
}

func alphanumeric(c byte) bool {
	return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9'
}

func valueByte(c byte) bool { return alphanumeric(c) || strings.IndexByte("_.,+/=-", c) >= 0 }

func segmentByte(c byte) bool { return alphanumeric(c) || strings.IndexByte("_.+-", c) >= 0 }

func validID(id []byte) bool {
	if len(id) > maxID || bytes.Count(id, []byte("/")) >= maxDepth {
		return false
	}
	for segment := range bytes.SplitSeq(id, []byte("/")) {
		if len(segment) == 0 || len(segment) > maxSegment || !all(segment, segmentByte) {
			return false
		}
	}
	return true
}

// validText reports whether encoded, padded or not, is base64 of at most limit
// bytes of text holding no control character.
func validText(encoded []byte, limit int) bool {
	if len(encoded) == 0 {
		return true
	}
	encoded = bytes.TrimRight(encoded, "=")
	if base64.RawStdEncoding.DecodedLen(len(encoded)) > limit {
		return false
	}
	var decoded [maxMessage]byte
	n, err := base64.RawStdEncoding.Decode(decoded[:], encoded)
	text := decoded[:max(n, 0)]
	return err == nil && utf8.Valid(text) && !bytes.ContainsFunc(text, control)
}

func control(r rune) bool { return r < 0x20 || 0x7f <= r && r <= 0x9f }
