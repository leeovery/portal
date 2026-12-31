package runner

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/creack/pty"
	"github.com/leeovery/portal/internal/attachkeys"
	"github.com/leeovery/portal/internal/backend"
)

// Unseen is an attach by a terminal of Portal's own that nobody sees.
type Unseen struct {
	// Session is the session attached to, and Command attaches a terminal to
	// it: the backend's UnseenAttach.
	Session string
	Command backend.Command
	// Within is how long the terminal stays for a program to ask.
	Within time.Duration
	// Began, when set, is called once the attach has begun.
	Began func()
}

// unseenSize is the size zmx falls back to for a session made with no terminal
// to size it by. One made from a command typed at a terminal had that terminal's
// size until now, since zmx tries /dev/tty first; whoever opens it sizes it
// again.
var unseenSize = pty.Winsize{Cols: 120, Rows: 24}

// askedLinger is how long the terminal stays once a program's question is
// answered, for the ones that come with it: a program follows it with one every
// terminal answers, and one asked of a terminal that has just gone is answered
// by nobody.
const askedLinger = 250 * time.Millisecond

// left is why an unseen terminal left its session, by itself.
type left string

func (l left) Error() string { return string(l) }

const (
	leftAnswered left = "the program was told its reports are read"
	leftUnasked  left = "no program asked whether its reports are read"
	leftSwitched left = "the terminal was switched to another session"
)

// AttachUnseen attaches a terminal of its own to u.Session, so that a program
// starting there with nobody watching is told that its reports are read, as it
// is with a user's terminal there: a program asks once, as it starts, and with
// no terminal attached the backend answers in a way that tells it they aren't.
// It reports whether one asked. It leaves once one has been answered, once
// u.Within has passed, or once zmx moves it to another session, detaching
// nothing but itself. A terminal that takes the session drops it at once, which
// ends it as the session's own end does. It never touches the caller's
// terminal, and types nothing but answers. A SIGHUP, which is the caller's window
// closing, is the caller's to act on.
func AttachUnseen(ctx context.Context, u Unseen) (asked bool, err error) {
	terminal, err := openUnseen()
	if err != nil {
		return false, fmt.Errorf("attach session %q unseen: %w", u.Session, err)
	}
	defer terminal.close()
	ctx, leave := context.WithCancelCause(ctx)
	defer leave(nil)
	unasked := time.AfterFunc(u.Within, func() { leave(leftUnasked) })
	defer unasked.Stop()

	var answered atomic.Bool
	_, err = Run(ctx, Config{
		Session: u.Session,
		Command: u.Command,
		In:      terminal.tty,
		Out:     terminal.tty,
		Scanner: noKeys{},
		Began:   u.Began,
		unseen:  true,
		Answered: func() {
			if answered.CompareAndSwap(false, true) {
				time.AfterFunc(askedLinger, func() { leave(leftAnswered) })
			}
		},
		Switched: func() { leave(leftSwitched) },
	})
	if _, byItself := errors.AsType[left](err); byItself {
		err = nil
	}
	return answered.Load(), err
}

// noKeys binds no key: nobody types at an unseen terminal.
type noKeys struct{}

func (noKeys) Scan(read []byte) ([]byte, attachkeys.Action, bool) { return read, 0, false }

// unseenTerminal is a pseudo-terminal whose own side Portal keeps: what is
// written to it is thrown away, but for the questions zmx answers itself while
// no terminal is attached, which it answers alike.
type unseenTerminal struct {
	ptmx, tty *os.File
	drained   chan struct{}
}

func openUnseen() (*unseenTerminal, error) {
	ptmx, tty, err := pty.Open()
	if err != nil {
		return nil, fmt.Errorf("open a pseudo-terminal: %w", err)
	}
	if err := pty.Setsize(ptmx, &unseenSize); err != nil {
		_, _ = ptmx.Close(), tty.Close()
		return nil, fmt.Errorf("size the pseudo-terminal: %w", err)
	}
	t := &unseenTerminal{ptmx: ptmx, tty: tty, drained: make(chan struct{})}
	go t.drain()
	return t, nil
}

// drain reads what is written to the terminal until its last writer has gone,
// so nothing written to it ever waits.
func (t *unseenTerminal) drain() {
	defer close(t.drained)
	var questions attributeQuestions
	buf := make([]byte, bufSize)
	for {
		n, err := t.ptmx.Read(buf)
		if answers := questions.take(buf[:n]); answers != "" {
			_, _ = t.ptmx.WriteString(answers)
		}
		if err != nil {
			return
		}
	}
}

func (t *unseenTerminal) close() {
	_ = t.tty.Close()
	<-t.drained
	_ = t.ptmx.Close()
}

// attributeAnswers is what zmx answers each spelling of the two questions of
// what a terminal is (DA1 and DA2) with, while no terminal is attached to ask.
var attributeAnswers = map[string]string{
	"\x1b[c":   "\x1b[?62;22c",
	"\x1b[0c":  "\x1b[?62;22c",
	"\x1b[>c":  "\x1b[>1;10;0c",
	"\x1b[>0c": "\x1b[>1;10;0c",
}

// maxAttributeAnswers bounds the answers one terminal gives, so that together
// they fit in a terminal's unread input and writing one never waits.
const maxAttributeAnswers = 32

// attributeQuestions finds those questions in a terminal's output, however its
// reads split them.
type attributeQuestions struct {
	// begun is what of a question the output ends with.
	begun string
	given int
}

// take reads the next of the output, and returns the answers to the questions
// that end in it.
func (q *attributeQuestions) take(printed []byte) (answers string) {
	for _, c := range printed {
		if c == '\x1b' {
			q.begun = ""
		} else if q.begun == "" {
			continue
		}
		q.begun += string(rune(c))
		answer, ends := attributeAnswers[q.begun]
		if ends && q.given < maxAttributeAnswers {
			answers += answer
			q.given++
		}
		if ends || !beginsQuestion(q.begun) {
			q.begun = ""
		}
	}
	return answers
}

var attributeSpellings = func() []string {
	var spellings []string
	for question := range attributeAnswers {
		spellings = append(spellings, question)
	}
	return spellings
}()

func beginsQuestion(begun string) bool {
	return slices.ContainsFunc(attributeSpellings, func(question string) bool { return strings.HasPrefix(question, begun) })
}
