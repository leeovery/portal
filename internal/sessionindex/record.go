package sessionindex

import (
	"reflect"
	"slices"
	"time"
)

// kept is what a record inside the index holds beyond what this version reads
// of it, for a rewrite to write again: the members it does not model, as a JSON
// object, or the whole of a record it can't read, which reads as none. Neither
// is worth refusing the index over, the sessions being in it. Both are strings
// so a record stays comparable.
type kept struct {
	unknown, unread string
}

func (k kept) marshal(fields any) ([]byte, error) {
	if k.unread != "" {
		return []byte(k.unread), nil
	}
	return marshalWithUnknown(fields, k.unknown)
}

// fields is a record's members as this version models them. times are those that
// are written back in UTC.
type fields interface{ times() []time.Time }

type (
	stopFields       Stop
	asleepFields     Asleep
	foregroundFields Foreground
)

func (s stopFields) times() []time.Time   { return []time.Time{s.At, s.After, s.To} }
func (a asleepFields) times() []time.Time { return []time.Time{a.At} }
func (f foregroundFields) times() []time.Time {
	return []time.Time{f.Started, f.Reporter.Started, f.Settled.Started, f.Settled.Reporter.Started, f.CreatedAt}
}

// readRecord decodes data into a T, whose json tags are the members this
// version models, none of it where it can't be read, or holds a time that UTC
// takes out of the years a record can hold: written back, that would fail the
// whole index.
func readRecord[T fields](data []byte) (T, kept) {
	var read, none T
	unknown, err := unmarshalWithUnknown(data, &read, jsonKeys(reflect.TypeFor[T]()))
	if err != nil || slices.ContainsFunc(read.times(), unwritable) {
		return none, kept{unread: string(data)}
	}
	return read, kept{unknown: unknown}
}

func unwritable(at time.Time) bool {
	_, err := at.UTC().MarshalJSON()
	return err != nil
}

func (s Stop) MarshalJSON() ([]byte, error) { return s.kept.marshal(stopFields(s)) }

// UnmarshalJSON never fails: a stop that can't be read is none, its bytes kept.
func (s *Stop) UnmarshalJSON(data []byte) error {
	fields, kept := readRecord[stopFields](data)
	*s = Stop(fields)
	s.kept = kept
	return nil
}

func (a Asleep) MarshalJSON() ([]byte, error) { return a.kept.marshal(asleepFields(a)) }

// UnmarshalJSON never fails: a record that can't be read is none, its bytes
// kept.
func (a *Asleep) UnmarshalJSON(data []byte) error {
	fields, kept := readRecord[asleepFields](data)
	*a = Asleep(fields)
	a.kept = kept
	return nil
}

func (f Foreground) MarshalJSON() ([]byte, error) { return f.kept.marshal(foregroundFields(f)) }

// UnmarshalJSON never fails: a record that can't be read is none, its bytes
// kept.
func (f *Foreground) UnmarshalJSON(data []byte) error {
	fields, kept := readRecord[foregroundFields](data)
	*f = Foreground(fields)
	f.kept = kept
	return nil
}
