package state

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/leeovery/portal/internal/fileutil"
)

// saverSeenName is a file whose time is when the saver last saw the sessions
// running, and which holds the id of the boot that was in. Once the saver has
// ended with them, nothing else says when they stopped, nor whether the machine
// has started again since.
const saverSeenName = "saver-seen"

func saverSeen(dir string) string { return filepath.Join(dir, saverSeenName) }

// Sighting is a saver, running, seeing the sessions: when, and the id of the
// boot it was in, empty when nothing says.
type Sighting struct {
	At   time.Time
	Boot string
}

// SaverSaw records that the saver, running, saw the sessions. It writes the
// file whole only for another boot, and otherwise moves its time on.
func SaverSaw(dir string, saw Sighting) error {
	path := saverSeen(dir)
	boot, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) || err == nil && string(boot) != saw.Boot {
		err = fileutil.AtomicWrite0600(path, []byte(saw.Boot))
	}
	if err == nil {
		err = os.Chtimes(path, saw.At, saw.At)
	}
	if err != nil {
		return fmt.Errorf("record when the saver last saw the sessions: %w", err)
	}
	return nil
}

// SaverLastSaw is when a saver last saw the sessions running, the zero
// Sighting when nothing says. It is no later than now, whatever the clock said
// as it was written.
func SaverLastSaw(dir string, now time.Time) Sighting {
	path := saverSeen(dir)
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return Sighting{}
	}
	saw := Sighting{At: info.ModTime()}
	if boot, err := os.ReadFile(path); err == nil {
		saw.Boot = strings.TrimSpace(string(boot))
	}
	if saw.At.After(now) {
		saw.At = now
	}
	return saw
}
