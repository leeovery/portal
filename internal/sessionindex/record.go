package sessionindex

import "reflect"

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

// readRecord decodes data into a T, whose json tags are the members this
// version models, none of it where it can't be read.
func readRecord[T any](data []byte) (T, kept) {
	var fields, none T
	unknown, err := unmarshalWithUnknown(data, &fields, jsonKeys(reflect.TypeFor[T]()))
	if err != nil {
		return none, kept{unread: string(data)}
	}
	return fields, kept{unknown: unknown}
}

type (
	stopFields   Stop
	asleepFields Asleep
)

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
