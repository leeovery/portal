package sessionindex

import (
	"errors"
	"log/slog"
	"slices"
	"strings"

	"github.com/leeovery/portal/internal/printable"
)

// ErrLabelUnprintable refuses a label that is not valid UTF-8 or holds a
// control, format or line/paragraph-separator character: a newline, tab,
// escape or bidi override would break or disguise the picker row and the
// footers that print it. Its text is the refusal every surface shows.
var ErrLabelUnprintable = errors.New("label refused: it holds a control or formatting character, such as a newline, tab or escape")

// ErrRemoved refuses a label for a session whose entry the same Update
// removed: an entry made again there would be a replace no claim judged.
var ErrRemoved = errors.New("the session's entry was removed in this update")

type change struct {
	op      string
	session string
	value   string
	// detail says what the change dropped or displaced, empty when nothing.
	detail string
	// level is the change's log level once written: INFO, its zero value,
	// unless the change is one the saver makes on most polls.
	level slog.Level
}

// Lookup returns a copy of the entry named name as stored, whatever creation
// it records; surfaces that show a live session read through LookupLive.
// Changes go through Index's own methods, which record them for Update to log.
func (idx *Index) Lookup(name string) (Entry, bool) {
	i := idx.indexOf(name)
	if i < 0 {
		return Entry{}, false
	}
	return idx.sessions[i], true
}

// labelFor is the label an entry of the session named name records for label:
// label trimmed of surrounding whitespace, and empty, the default, when that
// leaves it empty or the name itself. A label still holding an unprintable
// character once trimmed is refused with ErrLabelUnprintable.
func labelFor(name, label string) (string, error) {
	label = strings.TrimSpace(label)
	if !printable.Text(label) {
		return "", ErrLabelUnprintable
	}
	if label == name {
		return "", nil
	}
	return label, nil
}

// CheckLabel refuses a label SetLabel would refuse of any session, for a caller
// that must know before it makes one.
func CheckLabel(label string) error {
	_, err := labelFor("", label)
	return err
}

// SetLabel sets the session's label as labelFor gives it, an empty one
// clearing it back to the default. A session with no entry gets a bare one
// only when it is given a label; clearing one with no entry changes nothing. A
// label labelFor refuses changes nothing.
func (idx *Index) SetLabel(name, label string) error {
	label, err := labelFor(name, label)
	if err != nil {
		return err
	}
	i := idx.indexOf(name)
	if i < 0 {
		if label == "" {
			return nil
		}
		var made bool
		if i, made = idx.add(Entry{Name: name}); !made {
			return ErrRemoved
		}
	}
	if idx.sessions[i].Label == label {
		return nil
	}
	idx.sessions[i].Label = label
	if label == "" {
		idx.changes = append(idx.changes, change{op: "clear-label", session: name})
	} else {
		idx.changes = append(idx.changes, change{op: "set-label", session: name, value: label})
	}
	return nil
}

// ShownLabel is the entry's label as a surface may print it, and empty for one
// that only a hand-edited file can hold, unprintable or blank, which SetLabel
// would refuse or clear.
func (e Entry) ShownLabel() string {
	if !printable.Text(e.Label) || strings.TrimSpace(e.Label) == "" {
		return ""
	}
	return e.Label
}

// SetScrollback names the file, relative to the state directory, holding the
// session's saved scrollback. It changes only an entry the session has.
func (idx *Index) SetScrollback(name, file string) {
	idx.setField(name, "set-scrollback", file, slog.LevelInfo, func(e *Entry) *string { return &e.ScrollbackFile })
}

// SetScreen names the file, relative to the state directory, holding the last
// screen of the full-screen program the session is running. It changes only an
// entry the session has.
func (idx *Index) SetScreen(name, file string) {
	idx.setField(name, "set-screen", file, slog.LevelInfo, screenFile)
}

// ClearScreen names no screen for the session, which is back on its main one.
func (idx *Index) ClearScreen(name string) {
	idx.setField(name, "clear-screen", "", slog.LevelInfo, screenFile)
}

func screenFile(e *Entry) *string { return &e.ScreenFile }

// RecordCwd records the session's working directory, but for one restore only
// sent it to for want of its own (RecordStandIn). It changes only an entry the
// session has, and logs at DEBUG: the saver records it on most polls.
func (idx *Index) RecordCwd(name, cwd string) {
	e, _ := idx.Lookup(name)
	if e.StandIn != "" && e.StandIn == cwd {
		return
	}
	idx.setStandIn(name, "")
	idx.setField(name, "record-cwd", cwd, slog.LevelDebug, func(e *Entry) *string { return &e.Cwd })
}

// RecordStandIn records dir, as the kernel spells it, as the folder restore is
// about to start the session of the entry it read as read in, the one its work
// last ran in having gone. The entry keeps that one while the session's work
// stays in dir, so that a restore finds it again should it come back: work that
// moves on from dir has a folder of its own, and RecordCwd records it. Empty is
// a session starting in its own. It changes only an entry that still records
// the creation read did.
func (idx *Index) RecordStandIn(read Entry, dir string) {
	if e, ok := idx.Lookup(read.Name); ok && e.RecordsCreationOf(read) {
		idx.setStandIn(read.Name, dir)
	}
}

func (idx *Index) setStandIn(name, dir string) {
	idx.setField(name, "record-stand-in", dir, slog.LevelDebug, func(e *Entry) *string { return &e.StandIn })
}

// setField sets the field of name's entry to value, recording op when that
// changes it.
func (idx *Index) setField(name, op, value string, level slog.Level, field func(*Entry) *string) {
	i := idx.indexOf(name)
	if i < 0 {
		return
	}
	if f := field(&idx.sessions[i]); *f != value {
		*f = value
		idx.changes = append(idx.changes, change{op: op, session: name, value: value, level: level})
	}
}

// owe marks the entry at i owed a restore, recording why when given, and
// reports whether that changed it.
func (idx *Index) owe(i int, why string) bool {
	if idx.sessions[i].Owed {
		return false
	}
	idx.sessions[i].Owed = true
	idx.changes = append(idx.changes, change{op: "set-owed", session: idx.sessions[i].Name, detail: why})
	return true
}

// repay clears the owed mark of the entry at i, and when it was left asleep,
// recording why, and reports whether it had one.
func (idx *Index) repay(i int, why string) bool {
	if !idx.sessions[i].Owed {
		return false
	}
	idx.sessions[i].Owed = false
	idx.changes = append(idx.changes, change{op: "clear-owed", session: idx.sessions[i].Name, detail: why})
	idx.clearAsleep(i, why)
	return true
}

// Remove drops the session's entry, reporting whether there was one. No
// method makes an entry under the name again in the same Update. Its callers
// are kill and the saver's drop of a session that ended, which a guard holds
// to.
func (idx *Index) Remove(name string) bool {
	i := idx.indexOf(name)
	if i < 0 {
		return false
	}
	idx.sessions = slices.Delete(idx.sessions, i, i+1)
	if idx.removed == nil {
		idx.removed = map[string]bool{}
	}
	idx.removed[name] = true
	idx.changes = append(idx.changes, change{op: "rm", session: name})
	return true
}

// add appends e, an entry made afresh rather than read, and returns its
// position, or reports it made none for a name removed in this Update.
func (idx *Index) add(e Entry) (int, bool) {
	if idx.removed[e.Name] {
		return -1, false
	}
	idx.markFresh(e.Name)
	idx.sessions = append(idx.sessions, e)
	return len(idx.sessions) - 1, true
}

// markFresh records that name's entry was made afresh rather than read, so
// Update reports an entry it read under that name as dropped.
func (idx *Index) markFresh(name string) {
	if idx.fresh == nil {
		idx.fresh = map[string]bool{}
	}
	idx.fresh[name] = true
}

func (idx *Index) indexOf(name string) int {
	return slices.IndexFunc(idx.sessions, func(e Entry) bool { return e.Name == name })
}
