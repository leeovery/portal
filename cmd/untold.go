package cmd

import (
	"context"
	"fmt"
	"io"

	"github.com/spf13/cobra"
)

// untoldFailuresKey carries a run of open's untoldFailures on its command's
// context, so every picker the run opens shares it.
const untoldFailuresKey contextKey = "untoldFailures"

// untoldFailures is why each thing asked of a picker that closed without telling
// of it failed, worded for the user: something done to a session, a change to the
// projects or a session started. Each is kept until something says it: the next
// picker the run opens, or Portal as it exits.
type untoldFailures struct{ failed []error }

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

func (u *untoldFailures) add(failed []error) { u.failed = append(u.failed, failed...) }

// take is every failure not yet told, for whoever is about to tell them.
func (u *untoldFailures) take() []error {
	failed := u.failed
	u.failed = nil
	return failed
}

// write says each failure on w, a line each.
func (u *untoldFailures) write(w io.Writer) {
	for _, err := range u.take() {
		_, _ = fmt.Fprintln(w, err)
	}
}
