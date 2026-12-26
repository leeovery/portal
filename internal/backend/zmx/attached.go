package zmx

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/proctable"
)

// Attached asks the kernel which session each zmx attach process on a terminal
// is connected to now, whatever session it was started on: zmx's own count of a
// session's clients can't say whose they are, and counts Portal's listener and
// every reader mid-call. It needs nothing of whoever keeps that listener, so it
// holds whoever asks and whether a daemon listens or not. A process that has
// begun an attach and isn't connected yet, one whose session has dropped it and
// that is yet to exit, and one that reads no terminal, as Create's own reads
// none even where Portal runs on one, are attached to nothing. One connected
// that can't be told from those, or from a zmx run or tail, is left out, and is
// the error.
func (b *Backend) Attached() (map[string]int, error) {
	procs, err := b.processes.list()
	if err != nil {
		return nil, fmt.Errorf("find the terminals attached: %w", err)
	}
	attached := map[string]int{}
	var unread error
	home := CanonicalDir(b.dir)
	for _, p := range procs {
		if !p.Terminal || p.Command != program {
			continue
		}
		session, err := b.connectedTo(p.PID, home)
		if session == "" && err == nil {
			continue
		}
		if err == nil {
			var attach bool
			if attach, err = b.attachesTerminal(p.PID); attach {
				attached[session]++
			}
		}
		if err != nil && !errors.Is(err, proctable.ErrGone) {
			unread = errors.Join(unread, fmt.Errorf("find the terminals attached: %w: %w", backend.ErrUnreadableClient, err))
		}
	}
	return attached, unread
}

// connectedTo is the session of the directory whose canonical path is home that
// pid is connected to, "" for none. A zmx client holds one connection at a time.
func (b *Backend) connectedTo(pid int, home string) (string, error) {
	paths, err := b.processes.connections(pid)
	if err != nil {
		return "", err
	}
	for _, path := range paths {
		if dir, session := filepath.Split(path); filepath.IsAbs(dir) && CanonicalDir(dir) == home {
			return session, nil
		}
	}
	return "", nil
}

// attachesTerminal reports whether pid was exec'd as zmx attach and reads a
// terminal.
func (b *Backend) attachesTerminal(pid int) (bool, error) {
	if reads, err := b.processes.readsTerminal(pid); err != nil || !reads {
		return false, err
	}
	args, err := b.processes.args(context.Background(), pid)
	if err != nil {
		return false, err
	}
	_, attach := attachedName(args.Argv)
	return attach, nil
}
