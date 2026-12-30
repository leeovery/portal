package cmd

import (
	"context"
	"fmt"
	"io"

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
// says each failure there, a line each.
func (u *untoldFailures) write(w io.Writer) {
	failed, rest := u.take()
	for _, err := range tui.AddFailures(failed, rest.SeeThrough(w)...) {
		_, _ = fmt.Fprintln(w, err)
	}
}
