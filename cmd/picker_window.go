package cmd

import (
	"os"
	"os/signal"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/tui"
)

// pickerWindow is the window a picker is up in, whose closing sends Portal a SIGHUP.
// Left to it, that could end a kill between the session and its entry, which would
// bring it back. So the picker quits instead, and what it was doing is seen through. No
// Portal outlives its window by more than that may take, though: the signal is then let
// do what it would have at once, whatever Portal is held up by.
type pickerWindow struct {
	// closed closes once the window has.
	closed chan struct{}
	// release has a SIGHUP do what it did before, unless one has come. The attach that
	// follows a pick has its own use for it.
	release func()
}

// catchHangups sends c each SIGHUP until stop is called. It is a function var so that a
// test closes a window with no signal.
var catchHangups = func(c chan<- os.Signal) (stop func()) {
	signal.Notify(c, syscall.SIGHUP)
	return func() { signal.Stop(c) }
}

// watchWindow listens until it is released. One started under nohup, to outlive its
// window, hears nothing.
func watchWindow() pickerWindow {
	w := pickerWindow{closed: make(chan struct{}), release: func() {}}
	if signal.Ignored(syscall.SIGHUP) {
		return w
	}
	hangups, heard := make(chan os.Signal, 1), make(chan struct{})
	stop := catchHangups(hangups)
	go func() {
		defer close(heard)
		if _, hungUp := <-hangups; hungUp {
			w.closes()
		}
	}()
	w.release = func() {
		if w.isClosed() {
			return // The shell and the system may each send one.
		}
		stop()
		close(hangups)
		<-heard
	}
	return w
}

func (w pickerWindow) closes() {
	time.AfterFunc(tui.SeeThroughWait, func() {
		signal.Reset(syscall.SIGHUP)
		_ = signalProcess(os.Getpid(), syscall.SIGHUP)
	})
	close(w.closed)
}

func (w pickerWindow) isClosed() bool {
	select {
	case <-w.closed:
		return true
	default:
		return false
	}
}

// hasClosed releases the window, and reports whether it closed first.
func (w pickerWindow) hasClosed() bool {
	w.release()
	return w.isClosed()
}

// runProgram runs the picker on the terminal until it quits, or closed closes.
func runProgram(m tui.Model, closed <-chan struct{}, opts ...tea.ProgramOption) (tea.Model, error) {
	p := tui.NewProgram(m, opts...)
	over := make(chan struct{})
	defer close(over)
	go func() {
		select {
		case <-closed:
			p.Quit()
		case <-over:
		}
	}()
	return p.Run()
}
