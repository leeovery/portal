package cmd

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"
)

// untoldSnoozesKey carries a run of open's untoldSnoozes on its command's
// context, so every picker the run opens shares it.
const untoldSnoozesKey contextKey = "untoldSnoozes"

// untoldSnoozes is why each snooze that failed once its picker had closed did,
// worded for the user, until something says so: the next picker the run opens,
// or Portal as it exits.
type untoldSnoozes struct{ failed []error }

// withUntoldSnoozes hands cmd's context, for this run, the untoldSnoozes it
// returns.
func withUntoldSnoozes(cmd *cobra.Command) *untoldSnoozes {
	untold := &untoldSnoozes{}
	cmd.SetContext(context.WithValue(cmd.Context(), untoldSnoozesKey, untold))
	return untold
}

// untoldSnoozesOf is the untoldSnoozes cmd's run shares: one of its own when the
// command isn't a run of open.
func untoldSnoozesOf(cmd *cobra.Command) *untoldSnoozes {
	if ctx := cmd.Context(); ctx != nil {
		if untold, ok := ctx.Value(untoldSnoozesKey).(*untoldSnoozes); ok {
			return untold
		}
	}
	return &untoldSnoozes{}
}

func (u *untoldSnoozes) add(failed []error) { u.failed = append(u.failed, failed...) }

// take is every failure not yet told, for whoever is about to tell them.
func (u *untoldSnoozes) take() []error {
	failed := u.failed
	u.failed = nil
	return failed
}

// flashAfter is what a picker opens saying: flash, then each failure.
func (u *untoldSnoozes) flashAfter(flash string) string {
	var said []string
	if flash != "" {
		said = append(said, flash)
	}
	for _, err := range u.take() {
		said = append(said, err.Error())
	}
	return strings.Join(said, " ")
}

// write says each failure on w, a line each.
func (u *untoldSnoozes) write(w io.Writer) {
	for _, err := range u.take() {
		_, _ = fmt.Fprintln(w, err)
	}
}
