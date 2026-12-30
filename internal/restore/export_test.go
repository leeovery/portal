package restore

import (
	"context"
	"time"

	"github.com/leeovery/portal/internal/sessionindex"
)

// JudgeByBoot has r judge each entry by a boot at booted, in place of the one
// state's claim rule reads from the kernel, so a unit test holds on any host.
func JudgeByBoot(r *Restorer, booted time.Time) {
	r.claimRule = func(string) sessionindex.Rule { return sessionindex.NewRule(booted, nil) }
	r.bootTime = func() time.Time { return booted }
}

// OnJudging runs judging as r takes up its rule, which it does once over a listing and
// once more over each entry it is about to make, read again just before.
func OnJudging(r *Restorer, judging func()) {
	rule := r.claimRule
	r.claimRule = func(dir string) sessionindex.Rule {
		judging()
		return rule(dir)
	}
}

// InBoot has r take id for the current boot's, empty for a kernel that keeps
// none.
func InBoot(r *Restorer, id string) { r.bootID = func() string { return id } }

// SleepWith has r wait through sleep in place of a timer, a wait whose
// context has ended returning its cause once sleep returns.
func SleepWith(r *Restorer, sleep func(time.Duration)) {
	r.wait = func(ctx context.Context, d time.Duration) error {
		sleep(d)
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		return nil
	}
}

// ReadFoldersWith has r read each folder through read, in place of the disk,
// and give a look at them wait.
func ReadFoldersWith(r *Restorer, wait time.Duration, read func(dir string) error) {
	r.readFolder, r.lookWait = read, wait
}

// ReadFolder is the look's own reading of the disk.
var ReadFolder = readFolder

// ClockWith has r read the time from now, which its retries' budget is
// measured on.
func ClockWith(r *Restorer, now func() time.Time) { r.now = now }
