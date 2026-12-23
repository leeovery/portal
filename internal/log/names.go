package log

import (
	"os"
	"path/filepath"
	"strconv"
)

// "swept" occupies the date slot, so logFileDate's strict parse rejects the
// sentinel — it is never sealed, and only the not-today prune reclaims it.
const sweptPrefix = portalLogName + ".swept."

func sweptSentinelFile(stateDir, date string) string {
	return filepath.Join(stateDir, sweptPrefix+date)
}

func dayFile(stateDir, date string) string {
	return filepath.Join(stateDir, portalLogName+"."+date)
}

func daySegmentFile(stateDir, date string, n int) string {
	return filepath.Join(stateDir, portalLogName+"."+date+"."+strconv.Itoa(n))
}

// liveFileName is the file today's records go to: the one portal.log names when
// it is today's, an overflow segment included, else the day's first, which the
// link must then be swung to.
func liveFileName(stateDir, today string) (name string, linked bool) {
	if target, err := os.Readlink(symlinkPath(stateDir)); err == nil {
		if date, ok := logFileDate(target); ok && date == today {
			return target, true
		}
	}
	return filepath.Base(dayFile(stateDir, today)), false
}

func symlinkPath(stateDir string) string {
	return filepath.Join(stateDir, portalLogName)
}
