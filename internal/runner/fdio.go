package runner

import (
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

var (
	errStopped  = errors.New("copy loop stopped")
	errHungUp   = errors.New("terminal hung up")
	errTimedOut = errors.New("nothing came in time")
)

// waiter waits for fd to be ready for events.
type waiter func(fd int, events int16) error

// stopper stops a copy loop. Every wait in a loop polls the stopper's pipe
// beside its own fd, and stopping closes the pipe's write end, so a stopped
// loop returns at once wherever it is waiting.
type stopper struct {
	r, w *os.File
	rfd  int
	once sync.Once
}

func newStopper() (*stopper, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, fmt.Errorf("make a stop pipe: %w", err)
	}
	rfd, err := fdOf(r)
	if err != nil {
		_, _ = r.Close(), w.Close()
		return nil, fmt.Errorf("make a stop pipe: %w", err)
	}
	return &stopper{r: r, w: w, rfd: rfd}, nil
}

func (s *stopper) stop() { s.once.Do(func() { _ = s.w.Close() }) }

func (s *stopper) close() {
	s.stop()
	_ = s.r.Close()
}

// wait is a waiter that returns errStopped once s is stopped, even with fd
// ready.
func (s *stopper) wait(fd int, events int16) error {
	_, err := s.poll(time.Time{}, unix.PollFd{Fd: int32(fd), Events: events})
	return err
}

// waitUntil is wait that returns errTimedOut once until has passed, a zero until
// never.
func (s *stopper) waitUntil(until time.Time) waiter {
	return func(fd int, events int16) error {
		_, err := s.poll(until, unix.PollFd{Fd: int32(fd), Events: events})
		return err
	}
}

// waitOwed is wait that returns errOwed while owed holds an answer.
func (s *stopper) waitOwed(owed *answers) waiter {
	return func(fd int, events int16) error {
		ready, err := s.poll(time.Time{}, unix.PollFd{Fd: int32(fd), Events: events}, unix.PollFd{Fd: int32(owed.rfd), Events: unix.POLLIN})
		if err == nil && ready[1] {
			return errOwed
		}
		return err
	}
}

// poll waits for any of fds to be ready, and returns which are. It returns
// errStopped once s is stopped, whatever is ready, and errTimedOut once until,
// unless zero, has passed.
func (s *stopper) poll(until time.Time, fds ...unix.PollFd) (ready []bool, err error) {
	fds = append(fds, unix.PollFd{Fd: int32(s.rfd), Events: unix.POLLIN})
	for {
		n, err := unix.Poll(fds, untilMillis(until))
		switch {
		case errors.Is(err, unix.EINTR):
			continue
		case err != nil:
			return nil, err
		case n == 0:
			return nil, errTimedOut
		case fds[len(fds)-1].Revents != 0:
			return nil, errStopped
		}
		for _, fd := range fds[:len(fds)-1] {
			ready = append(ready, fd.Revents != 0)
		}
		return ready, nil
	}
}

// untilMillis is the time to until as poll takes it, never less than there is,
// and without end for a zero until.
func untilMillis(until time.Time) int {
	if until.IsZero() {
		return -1
	}
	left := time.Until(until)
	return int(max((left+time.Millisecond-1)/time.Millisecond, 0))
}

// untilHangUp is a waiter with no deadline that gives up only once fd hangs
// up or fails.
func untilHangUp(fd int, events int16) error {
	fds := []unix.PollFd{{Fd: int32(fd), Events: events}}
	for {
		_, err := unix.Poll(fds, -1)
		switch {
		case errors.Is(err, unix.EINTR):
		case err != nil:
			return err
		case fds[0].Revents&(unix.POLLHUP|unix.POLLERR|unix.POLLNVAL) != 0:
			return errHungUp
		case fds[0].Revents != 0:
			return nil
		}
	}
}

// readReady reads what the non-blocking fd has once wait finds it ready. It
// reads 0 bytes at fd's end.
func readReady(fd int, buf []byte, wait waiter) (int, error) {
	for {
		if err := wait(fd, unix.POLLIN); err != nil {
			return 0, err
		}
		n, err := unix.Read(fd, buf)
		if !again(err) {
			return max(n, 0), err
		}
	}
}

// writeAll writes all of p to the non-blocking fd, waiting with wait each
// time fd takes no more.
func writeAll(fd int, p []byte, wait waiter) error {
	for len(p) > 0 {
		n, err := unix.Write(fd, p)
		p = p[max(n, 0):]
		if again(err) {
			err = wait(fd, unix.POLLOUT)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func again(err error) bool { return errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EINTR) }

// unread reports whether input waits on the terminal fd for a reader still
// there to read it.
func unread(fd int) bool {
	fds := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
	if _, err := unix.Poll(fds, 0); err != nil {
		return false
	}
	return fds[0].Revents&unix.POLLIN != 0 && fds[0].Revents&(unix.POLLHUP|unix.POLLERR|unix.POLLNVAL) == 0
}

// fdOf is f's descriptor, taken without the blocking mode os.File.Fd sets on
// each call: the descriptions the runner shares with the shell and the child
// keep the flags their owners gave them.
func fdOf(f *os.File) (int, error) {
	raw, err := f.SyscallConn()
	if err != nil {
		return -1, err
	}
	fd := -1
	if err := raw.Control(func(u uintptr) { fd = int(u) }); err != nil {
		return -1, err
	}
	return fd, nil
}
