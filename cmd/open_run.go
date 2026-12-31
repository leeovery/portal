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

// openRunKey carries a run of open's openRun on its command's context, so every
// picker the run opens shares it.
const openRunKey contextKey = "openRun"

// openRun is what one run of open keeps from each of its pickers for the next, or
// for Portal as it goes.
type openRun struct {
	// failed is why each thing asked of a picker that closed without telling of it
	// failed, worded for the user: something done to a session, a change to the
	// projects or a session started. Each is kept until something says it.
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
func (r *openRun) listen() pickerWindow {
	if r.window.closed == nil {
		r.window = watchWindow()
	}
	return r.window
}

// standIns is unseen, over b.
func (r *openRun) standIns(b backend.Backend) *unseenTerminals {
	if r.unseen == nil {
		r.unseen = newUnseenTerminals(b)
	}
	return r.unseen
}

// withOpenRun hands cmd's context the openRun it returns.
func withOpenRun(cmd *cobra.Command) *openRun {
	run := &openRun{}
	cmd.SetContext(context.WithValue(cmd.Context(), openRunKey, run))
	return run
}

// openRunOf is the openRun of cmd: one of its own when the command isn't a run of
// open.
func openRunOf(cmd *cobra.Command) *openRun {
	if ctx := cmd.Context(); ctx != nil {
		if run, ok := ctx.Value(openRunKey).(*openRun); ok {
			return run
		}
	}
	return &openRun{}
}

func (r *openRun) add(failed ...error) { r.failed = tui.AddFailures(r.failed, failed...) }

// take is every failure not yet told, and what is still under way, for whoever is
// about to tell of them.
func (r *openRun) take() (failed []error, rest tui.Unfinished) {
	failed, rest = r.failed, r.rest
	r.failed, r.rest = nil, tui.Unfinished{}
	return failed, rest
}

// write sees what is still under way through, one that takes a while named on w, and
// says each failure there, a line each. What is left of that wait is for the unseen
// terminals, which a wake seen through may have just begun.
func (r *openRun) write(w io.Writer) {
	failed, rest := r.take()
	over := time.Now().Add(rest.Left())
	for _, err := range tui.AddFailures(failed, rest.SeeThrough(w)...) {
		_, _ = fmt.Fprintln(w, err)
	}
	if r.unseen != nil {
		r.unseen.seeThrough(w, time.Until(over))
	}
}

// writeFor is write as the terminal is handed to the session name, which needs no other.
func (r *openRun) writeFor(name string, w io.Writer) {
	if r.unseen != nil {
		r.unseen.leave(name)
	}
	r.write(w)
}
