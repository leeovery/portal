package runner

import (
	"errors"
	"fmt"
	"io"
	"os"
	"sync"
)

// maxOwed bounds the answers waiting to be typed to the session: a program asks
// once, and one that asks without end is owed no more than these.
const maxOwed = 8

// errOwed is a wait for the terminal's input ended by an answer to type first.
var errOwed = errors.New("an answer is owed")

// answers are what the runner owes the session in the terminal's place, from the
// output loop, which finds a program's questions, to the input loop, which alone
// types to the session. The one never waits on the other: an answer owed ends
// the input loop's wait by a byte in a pipe that holds one while any is owed.
type answers struct {
	r, w *os.File
	rfd  int

	mu sync.Mutex
	// owed is what is owed, of so many answers.
	owed []byte
	many int
}

func newAnswers() (*answers, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("make an answers pipe: %w", err)
	}
	rfd, err := fdOf(r)
	if err != nil {
		_, _ = r.Close(), w.Close()
		return nil, fmt.Errorf("make an answers pipe: %w", err)
	}
	return &answers{r: r, w: w, rfd: rfd}, nil
}

func (a *answers) close() { _, _ = a.r.Close(), a.w.Close() }

// owe adds what the session is owed, past maxOwed nothing.
func (a *answers) owe(found []string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for _, answer := range found[:min(len(found), maxOwed-a.many)] {
		if a.many == 0 {
			if _, err := a.w.Write([]byte{0}); err != nil {
				return
			}
		}
		a.owed = append(a.owed, answer...)
		a.many++
	}
}

// take is what is owed, owed no longer.
func (a *answers) take() []byte {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.many == 0 {
		return nil
	}
	_, _ = io.ReadFull(a.r, make([]byte, 1))
	owed := a.owed
	a.owed, a.many = nil, 0
	return owed
}
