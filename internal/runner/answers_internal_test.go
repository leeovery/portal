package runner

import (
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/attachkeys"
	"golang.org/x/sys/unix"
)

// A program that asks without end is owed a few answers at most, and an answer
// owed wakes the input loop until it is taken.
func TestAnswersOwed(t *testing.T) {
	a, err := newAnswers()
	if err != nil {
		t.Fatal(err)
	}
	defer a.close()
	waiting := func() bool {
		n, err := unix.Poll([]unix.PollFd{{Fd: int32(a.rfd), Events: unix.POLLIN}}, 0)
		return err == nil && n > 0
	}

	for range 2 {
		if waiting() {
			t.Fatal("the input loop is woken with nothing owed")
		}
		a.owe(nil)
		a.owe([]string{"yes;"})
		a.owe(slices.Repeat([]string{"yes;"}, 1000))
		if !waiting() {
			t.Error("the input loop isn't woken by an answer owed")
		}
		if got, want := string(a.take()), strings.Repeat("yes;", maxOwed); got != want {
			t.Errorf("took %q, want %q", got, want)
		}
		if got := a.take(); len(got) != 0 {
			t.Errorf("took %q again, want nothing owed any longer", got)
		}
	}
}

// owingScanner is a scanner in whose Scan an answer comes to be owed, as one can
// just as the terminal's input is read, and which then ends the input.
type owingScanner struct{ answers *answers }

func (s owingScanner) Scan(read []byte) ([]byte, attachkeys.Action, bool) {
	s.answers.owe([]string{"yes;"})
	return read, attachkeys.Detach, true
}

func TestCopyInputTypesWhatIsOwedAheadOfTheInputItHasRead(t *testing.T) {
	stopIn, err := newStopper()
	if err != nil {
		t.Fatal(err)
	}
	defer stopIn.close()
	owed, err := newAnswers()
	if err != nil {
		t.Fatal(err)
	}
	defer owed.close()
	in, typed := pipe(t)
	reads, session := pipe(t)
	answered := 0
	a := newAttach(Config{Scanner: owingScanner{owed}, Answered: func() { answered++ }})
	a.stopIn, a.answers, a.inFd, a.ptmxFd = stopIn, owed, fd(t, in), fd(t, session)
	if _, err := typed.WriteString("the terminal's answer"); err != nil {
		t.Fatal(err)
	}

	a.copyInput()

	buf := make([]byte, 64)
	n, err := reads.Read(buf)
	if got, want := string(buf[:n]), "yes;the terminal's answer"; got != want || err != nil {
		t.Errorf("the session was typed %q, %v; want %q", got, err, want)
	}
	if answered != 1 {
		t.Errorf("Answered was called %d times, want once for the answer typed", answered)
	}
}

func pipe(t *testing.T) (r, w *os.File) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = r.Close(), w.Close() })
	return r, w
}

func fd(t *testing.T, f *os.File) int {
	t.Helper()
	fd, err := fdOf(f)
	if err != nil {
		t.Fatal(err)
	}
	return fd
}

func TestStopperPollEndsInTime(t *testing.T) {
	s, err := newStopper()
	if err != nil {
		t.Fatal(err)
	}
	defer s.close()
	idle, err := newAnswers()
	if err != nil {
		t.Fatal(err)
	}
	defer idle.close()

	began := time.Now()
	if err := s.waitUntil(began.Add(30*time.Millisecond))(idle.rfd, unix.POLLIN); err != errTimedOut { //nolint:errorlint // the bare error is what a loop reads
		t.Errorf("wait = %v, want errTimedOut", err)
	}
	if took := time.Since(began); took < 30*time.Millisecond {
		t.Errorf("it ended after %s, want no sooner than its time", took)
	}
	s.stop()
	if err := s.waitUntil(time.Now().Add(time.Hour))(idle.rfd, unix.POLLIN); err != errStopped { //nolint:errorlint // as above
		t.Errorf("wait once stopped = %v, want errStopped", err)
	}
}
