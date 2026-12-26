package sessionindex

import "time"

// Stop is the last time the sessions stopped with no one asking them to: a
// restart, a logout or a crash, as the bootstrap that found no saver running
// recorded it. The zero Stop is none.
type Stop struct {
	// At is when they stopped: as the machine started, after a restart, and
	// otherwise as they were last seen running. Zero is a time nothing tells.
	At        time.Time `json:"at,omitzero"`
	Restarted bool      `json:"restarted,omitempty"`
	// Boot is the id of the boot it was recorded in, empty when nothing told.
	Boot string `json:"boot,omitempty"`
	// After and To bound when the entries of the sessions it stopped were
	// marked so: after the one, and no later than the other.
	After time.Time `json:"after,omitzero"`
	To    time.Time `json:"to"`
	// Told is whether the user needs telling of it no more.
	Told bool `json:"told,omitempty"`

	kept kept
}

// None reports whether s is no stop, as one that can't be read is.
func (s Stop) None() bool {
	s.kept = kept{}
	return s == Stop{}
}

// Took reports whether e's session was running until s stopped it, and hasn't
// been made again since. One already asleep keeps when it was left so.
func (s Stop) Took(e Entry) bool {
	return e.Asleep.By == AsleepByStop && e.Asleep.At.After(s.After) && !e.Asleep.At.After(s.To)
}

// Stop is the last stop recorded, zero for none.
func (idx *Index) Stop() Stop { return idx.stop }

// RecordStop records s as the last stop.
func (idx *Index) RecordStop(s Stop) {
	for _, at := range []*time.Time{&s.At, &s.After, &s.To} {
		*at = at.UTC().Round(0)
	}
	if s == idx.stop {
		return
	}
	idx.stop = s
	made := change{op: "set-stop", detail: "the sessions stopped"}
	if s.Restarted {
		made.detail = "the machine restarted"
	}
	if !s.At.IsZero() {
		made.value = s.At.Format(time.RFC3339)
	}
	idx.changes = append(idx.changes, made)
}

// TellStop records that the user needs telling of the last stop no more,
// reporting whether they did.
func (idx *Index) TellStop() bool {
	if idx.stop.None() || idx.stop.Told {
		return false
	}
	idx.stop.Told = true
	idx.changes = append(idx.changes, change{op: "tell-stop"})
	return true
}
