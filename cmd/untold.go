package cmd

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/tui"
	"github.com/spf13/cobra"
)

// untoldFailuresKey carries a run of open's untoldFailures on its command's
// context, so every picker the run opens shares it.
const untoldFailuresKey contextKey = "untoldFailures"

// untoldFailures is why each thing asked of a picker that closed without telling
// of it failed, worded for the user: something done to a session, a change to the
// projects or a session started. Each is kept until something says it: the next
// picker the run opens, or Portal as it exits.
type untoldFailures struct {
	failed []error
	// rest is what the run's last picker left under way as it closed: the next one's
	// to go on with, or Portal's to see through as it goes.
	rest tui.Unfinished
	// themesRefused is that a theme couldn't be saved from a picker of the run, so none of
	// its next asks for one.
	themesRefused bool
	// unseen are the terminals standing in for a user's in the sessions the run's pickers
	// woke, which outlive those pickers.
	unseen *unseenTerminals
	// window is the one the run is in, listened to once a picker has been up in it.
	window pickerWindow
}

// listen has the window's closing heard from here on.
func (u *untoldFailures) listen() pickerWindow {
	if u.window.closed == nil {
		u.window = watchWindow()
	}
	return u.window
}

// standIns is unseen, over b.
func (u *untoldFailures) standIns(b backend.Backend) *unseenTerminals {
	if u.unseen == nil {
		u.unseen = newUnseenTerminals(b)
	}
	return u.unseen
}

// withUntoldFailures hands cmd's context, for this run, the untoldFailures it
// returns.
func withUntoldFailures(cmd *cobra.Command) *untoldFailures {
	untold := &untoldFailures{}
	cmd.SetContext(context.WithValue(cmd.Context(), untoldFailuresKey, untold))
	return untold
}

// untoldFailuresOf is the untoldFailures cmd's run shares: one of its own when the
// command isn't a run of open.
func untoldFailuresOf(cmd *cobra.Command) *untoldFailures {
	if ctx := cmd.Context(); ctx != nil {
		if untold, ok := ctx.Value(untoldFailuresKey).(*untoldFailures); ok {
			return untold
		}
	}
	return &untoldFailures{}
}

func (u *untoldFailures) add(failed ...error) { u.failed = tui.AddFailures(u.failed, failed...) }

// take is every failure not yet told, and what is still under way, for whoever is
// about to tell of them.
func (u *untoldFailures) take() (failed []error, rest tui.Unfinished) {
	failed, rest = u.failed, u.rest
	u.failed, u.rest = nil, tui.Unfinished{}
	return failed, rest
}

// write sees what is still under way through, one that takes a while named on w, and
// says each failure there, a line each. What is left of that wait is for the unseen
// terminals, which a wake seen through may have just begun.
func (u *untoldFailures) write(w io.Writer) {
	failed, rest := u.take()
	over := time.Now().Add(rest.Left())
	for _, err := range tui.AddFailures(failed, rest.SeeThrough(w)...) {
		_, _ = fmt.Fprintln(w, err)
	}
	if u.unseen != nil {
		u.unseen.seeThrough(w, time.Until(over))
	}
}

// writeFor is write as the terminal is handed to the session name, which needs no other.
func (u *untoldFailures) writeFor(name string, w io.Writer) {
	if u.unseen != nil {
		u.unseen.leave(name)
	}
	u.write(w)
}
