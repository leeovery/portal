package cmd

import (
	"context"
	"os"
	"os/signal"
	"syscall"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/tui"
)

// pickerWindow is the window a run of open is in, whose closing sends Portal a SIGHUP.
// Left to it, that could end a kill between the session and its entry, which would
// bring it back. So a picker up in it quits instead, nothing more is attached, and what
// was being done is seen through. No Portal outlives its window by more than that may
// take, though: the signal is then let do what it would have at once, whatever Portal
// is held up by. The zero value is one nothing listens for.
//
// It is heard from the run's first picker until Portal goes, since what a picker leaves
// under way outlasts it, and the shell and the system may each send a signal. An attach
// meanwhile hears each one too, and ends by it as it always has.
type pickerWindow struct {
	// closed closes once the window has.
	closed chan struct{}
	stop   func()
}

// catchHangups sends c each SIGHUP until stop is called. It is a function var so that a
// test closes a window with no signal.
var catchHangups = func(c chan<- os.Signal) (stop func()) {
	signal.Notify(c, syscall.SIGHUP)
	return func() { signal.Stop(c) }
}

// watchWindow listens until it is released, or until Portal ends once it has closed.
// One started under nohup, to outlive its window, hears nothing.
func watchWindow() pickerWindow {
	w := pickerWindow{closed: make(chan struct{})}
	if signal.Ignored(syscall.SIGHUP) {
		return w
	}
	hangups := make(chan os.Signal, 1)
	stop := catchHangups(hangups)
	w.stop = func() {
		stop()
		close(hangups)
	}
	go func() {
		if _, hungUp := <-hangups; hungUp {
			w.closes()
		}
	}()
	return w
}

func (w pickerWindow) closes() {
	time.AfterFunc(tui.SeeThroughWait, func() {
		signal.Reset(syscall.SIGHUP)
		_ = signalProcess(os.Getpid(), syscall.SIGHUP)
	})
	close(w.closed)
}

func (w pickerWindow) hasClosed() bool {
	select {
	case <-w.closed:
		return true
	default:
		return false
	}
}

// release has a SIGHUP do what it did before, unless one has come: another would then
// cut short what Portal has still to write as it goes.
func (w pickerWindow) release() {
	if w.stop != nil && !w.hasClosed() {
		w.stop()
	}
}

// inWindow makes each session as Backend does for as long as the window is open, and away
// from its terminal once it has closed: zmx would open that, which never returns then, and
// Portal couldn't end while it waits.
type inWindow struct {
	backend.Backend
	window pickerWindow
}

func (b inWindow) Create(ctx context.Context, name, dir string, command []string, env ...string) (backend.Session, error) {
	if b.window.hasClosed() {
		return b.AwayFromTerminal().Create(ctx, name, dir, command, env...)
	}
	return b.Backend.Create(ctx, name, dir, command, env...)
}

// runProgram runs the picker on the terminal until it quits, or closed closes.
func runProgram(m tui.Model, closed <-chan struct{}, opts ...tea.ProgramOption) (tea.Model, error) {
	p := tui.NewProgram(m, opts...)
	over := make(chan struct{})
	defer close(over)
	go func() {
		select {
		case <-closed:
			p.Send(tea.QuitMsg{}) // Unlike Quit, it waits for one still starting.
		case <-over:
		}
	}()
	return p.Run()
}
