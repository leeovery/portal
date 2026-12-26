package cmd

import (
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
	"github.com/leeovery/portal/internal/tui"
)

// pickerStops serves the picker the sessions' last stop, as the index records
// it.
type pickerStops struct{}

// LastStop is none where the index can't be read, as no session in it shows.
func (pickerStops) LastStop() tui.Stop {
	shown, _ := readShownIndex()
	stop := shown.idx.Stop()
	if stop == (sessionindex.Stop{}) {
		return tui.Stop{}
	}
	return tui.Stop{At: stop.At, Restarted: stop.Restarted, Untold: !stop.Told}
}

func (pickerStops) TellStop() error {
	dir, err := state.Dir()
	if err != nil {
		return err
	}
	return tellStop(dir, "tui")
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

// sleptIn is when e's session went to sleep, by the sessions' last stop. One
// nothing recorded, as an older build's, was asleep before any that is.
func sleptIn(stop sessionindex.Stop, e sessionindex.Entry) tui.Slept {
	switch {
	case stop.Took(e):
		return tui.SleptAtStop
	case stop != (sessionindex.Stop{}) && !e.Asleep.At.After(stop.To):
		return tui.SleptBefore
	}
	return tui.SleptSince
}
