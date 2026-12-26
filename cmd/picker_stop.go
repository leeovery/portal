package cmd

import (
	"time"

	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
	"github.com/leeovery/portal/internal/tui"
)

// pickerStops serves one picker the sessions' last stop, as the index records
// it, keeping that the user dismissed it beside the picker, which may close
// meanwhile.
type pickerStops struct {
	// telling is each dismissal begun, closed as it ends.
	telling []chan struct{}
}

// LastStop is none where the index can't be read, as no session in it shows.
func (*pickerStops) LastStop() tui.Stop {
	shown, _ := readShownIndex()
	stop := shown.idx.Stop()
	if stop.None() {
		return tui.Stop{}
	}
	return tui.Stop{At: stop.At, Restarted: stop.Restarted, Untold: !stop.Told}
}

func (p *pickerStops) TellStop() {
	told := make(chan struct{})
	p.telling = append(p.telling, told)
	go func() {
		defer close(told)
		if dir, err := state.Dir(); err == nil {
			_ = tellStop(dir, "tui")
		}
	}()
}

// tellEndWait is how long a picker that has closed waits for its dismissals to
// be kept: a fraction of a second, unless the index's lock is held or its disk
// has gone away. One not kept is only told again.
const tellEndWait = time.Second

// finish waits for every dismissal begun to be kept, up to tellEndWait from when the
// picker closed.
func (p *pickerStops) finish(closed time.Time) {
	late := time.After(time.Until(closed.Add(tellEndWait)))
	for _, told := range p.telling {
		select {
		case <-told:
		case <-late:
			return
		}
	}
}

// tellStop records that the user needs telling of the sessions' last stop no
// more. The index is read first, so nothing waits on its lock but the once.
func tellStop(dir, via string) error {
	idx, err := readSessionIndexIn(dir)
	if err != nil || !idx.TellStop() {
		return err
	}
	return updateSessionIndexLanding(dir, via, func(idx *sessionindex.Index) error {
		idx.TellStop()
		return nil
	}, nil)
}

// sleptIn is when e's session went to sleep, by the sessions' last stop.
func sleptIn(stop sessionindex.Stop, e sessionindex.Entry) tui.Slept {
	switch {
	case stop.Took(e):
		return tui.SleptAtStop
	case stop.None(), sleptAfter(e, stop.To):
		return tui.SleptSince
	}
	return tui.SleptBefore
}

// sleptAfter reports whether e's session went to sleep after at. One that
// nothing recorded, as an older build's or one whose restore came to nothing,
// did if it was made since. A creation is kept to the second.
func sleptAfter(e sessionindex.Entry, at time.Time) bool {
	if e.LeftAsleep() {
		return e.Asleep.At.After(at)
	}
	return !e.CreatedAt.Before(at.Truncate(time.Second))
}
