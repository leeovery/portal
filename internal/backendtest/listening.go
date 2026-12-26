package backendtest

import (
	"context"
	"errors"
	"slices"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backend/zmx"
	"github.com/leeovery/portal/internal/programstatus"
)

// errDropped is why Hear ends once a Detach drops the connection.
var errDropped = errors.New("backendtest: the session dropped the connection")

// Print has a session's program print something, which each listener of the
// session hears the reports in.
func (f *Fake) Print(name, printed string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, l := range f.listening[name] {
		l.unheard = append(l.unheard, []byte(printed))
		l.wake()
	}
}

// Listeners is how many listeners a session has.
func (f *Fake) Listeners(name string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.listening[name])
}

// Listen hears what Print gives the session, whether the session answers or
// not, until its context ends, a Detach drops it or the session ends.
func (f *Fake) Listen(ctx context.Context, name string) (backend.Listening, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	err := f.beginHeld(ctx, Call{Op: OpListen, Name: name}, zmx.CheckLookup)
	if silent := errors.Is(err, backend.ErrTimeout) && f.failures[OpListen] == nil && !f.refusing[name]; err != nil && !silent {
		return nil, err
	}
	l := &listening{f: f, ctx: ctx, name: name, woken: make(chan struct{}, 1)}
	f.listening[name] = append(f.listening[name], l)
	return l, nil
}

// listening is one listener. The Fake's mu guards all but ctx and woken.
type listening struct {
	f       *Fake
	ctx     context.Context
	name    string
	unheard [][]byte
	ended   error
	woken   chan struct{}
}

func (l *listening) wake() {
	select {
	case l.woken <- struct{}{}:
	default:
	}
}

// take is what is printed and unheard, and why the connection ended, nil while
// it hasn't.
func (l *listening) take() ([][]byte, error) {
	l.f.mu.Lock()
	defer l.f.mu.Unlock()
	unheard := l.unheard
	l.unheard = nil
	return unheard, l.ended
}

func (l *listening) Hear(report func(programstatus.Report)) error {
	var reports programstatus.Scanner
	for {
		unheard, ended := l.take()
		for _, printed := range unheard {
			reports.Scan(printed, report)
		}
		if ended != nil {
			return ended
		}
		select {
		case <-l.woken:
		case <-l.ctx.Done():
			return context.Cause(l.ctx)
		}
	}
}

func (l *listening) Close() error {
	l.f.mu.Lock()
	defer l.f.mu.Unlock()
	l.f.listening[l.name] = slices.DeleteFunc(l.f.listening[l.name], func(held *listening) bool { return held == l })
	return nil
}

// hangUp ends every listener of the session for why. The caller holds mu.
func (f *Fake) hangUp(name string, why error) {
	for _, l := range f.listening[name] {
		l.ended = why
		l.wake()
	}
	delete(f.listening, name)
}
