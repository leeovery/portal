package state

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"
)

// snoozingFor is how long a snoozing flag counts as raised: far past a kill's
// own ceiling, so one sent and never confirmed has landed by then or isn't
// going to, and short, since until then nothing saves the session.
const snoozingFor = time.Minute

// Snoozing is raised while a snooze ends its session: while it's up the saver
// leaves the session and its entry alone. It lapses, so a snooze cut short, or
// one whose kill nothing confirmed, leaves nothing stuck.
var Snoozing = LapsingFlag{flag: "snoozing", life: snoozingFor}

// LapsingFlag is a per-session flag that counts as raised only for its life
// after it was last raised, by its file's time.
type LapsingFlag struct {
	flag SessionFlag
	life time.Duration
}

// String is the flag's name, its directory in the state directory.
func (f LapsingFlag) String() string { return f.flag.String() }

// Path is the session's flag file in dir, as SessionFlag's is.
func (f LapsingFlag) Path(dir, name string) (string, error) { return f.flag.Path(dir, name) }

// Set raises the session's flag, its life beginning afresh, whether or not it
// was up.
func (f LapsingFlag) Set(dir, name string) error {
	path, err := f.Path(dir, name)
	if err != nil {
		return err
	}
	if err := f.flag.Set(dir, name); err != nil {
		return err
	}
	now := time.Now()
	if err := os.Chtimes(path, now, now); err != nil {
		return fmt.Errorf("set flag: %w", err)
	}
	return nil
}

// Clear lowers the session's flag, reporting whether its file was there.
func (f LapsingFlag) Clear(dir, name string) (bool, error) { return f.flag.Clear(dir, name) }

// Raised reports whether the session's flag is up and hasn't lapsed. As
// SessionFlag's does, a flag that can't be looked for counts as raised.
func (f LapsingFlag) Raised(dir, name string) bool {
	path, err := f.Path(dir, name)
	if err != nil {
		return true
	}
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return false
	case err != nil:
		return true
	}
	return info.Mode().IsRegular() && !f.lapsed(info.ModTime())
}

// Lapsed names the sessions whose flags were raised and have lapsed, their
// files left behind, in name order.
func (f LapsingFlag) Lapsed(dir string) ([]string, error) {
	names, err := f.flag.List(dir)
	if err != nil {
		return nil, err
	}
	var lapsed []string
	for _, name := range names {
		if !f.Raised(dir, name) {
			lapsed = append(lapsed, name)
		}
	}
	return lapsed, nil
}

// lapsed judges a flag raised at at. One raised further ahead than its life,
// as a clock set back since leaves it, has lapsed too, rather than count until
// the clock comes round.
func (f LapsingFlag) lapsed(at time.Time) bool { return time.Since(at).Abs() >= f.life }
