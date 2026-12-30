// Package jsonfile is one JSON object in a file that others write too: read whole into
// the members its caller knows, and changed a member at a time, every other byte left
// as it was.
package jsonfile

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"

	"github.com/leeovery/portal/internal/fileutil"
)

// A read of a file that does not decode wraps one of these beside the decoder's own
// error.
var (
	// ErrInvalidJSON is a file that is not JSON at all.
	ErrInvalidJSON = errors.New("not valid JSON")
	// ErrNotObject is a file that is JSON, but not an object.
	ErrNotObject = errors.New("not a JSON object")
)

// errNull is the decoder's part of a file that is null, which it takes for an object
// with nothing in it.
var errNull = errors.New("null")

// undecodable is a file that is, as is says, not one Portal can read. Its text ends in
// the decoder's own, which quotes what it stopped at.
type undecodable struct {
	owner, path string
	is, decoder error
}

func (e undecodable) Error() string { return fmt.Sprintf("%v: %v", e.unquoted(), e.decoder) }

func (e undecodable) Unwrap() []error { return []error{e.is, e.decoder} }

func (e undecodable) unquoted() error { return fmt.Errorf("%s: %s is %w", e.owner, e.path, e.is) }

// Unquoted is err as the log may have it: of a file that does not decode, which way, and
// nothing of what it holds, which may be a secret.
func Unquoted(err error) error {
	if bad, ok := errors.AsType[undecodable](err); ok {
		return bad.unquoted()
	}
	return err
}

// File is the JSON object at Path, as T decodes it.
type File[T any] struct {
	// Owner is the package whose file it is, which its errors begin with.
	Owner string
	Path  string
	// Write replaces the file; nil is fileutil.AtomicWrite, with nothing said of a
	// directory sync that fails once the write has landed.
	Write func(path string, data []byte) error
}

// ReadTolerant is what the file holds, and nothing where it is absent, does not decode,
// or has a member of a type T can't take. Only a read that failed is an error. Never
// write what it gives: a corrupt file reads as an empty one.
func (f File[T]) ReadTolerant() (T, error) {
	var none, held T
	data, present, err := f.bytes()
	if err != nil || !present {
		return none, err
	}
	if json.Unmarshal(data, &held) != nil {
		return none, nil
	}
	return held, nil
}

// ReadStrict is what the file holds, a member of a type T can't take left out, and
// nothing where the file is absent. One that does not decode is an error wrapping
// ErrInvalidJSON or ErrNotObject.
func (f File[T]) ReadStrict() (T, error) {
	data, present, err := f.bytes()
	if err != nil || !present {
		var none T
		return none, err
	}
	return f.decode(data)
}

// changing holds each change in this process to its own turn, from its read to its
// write.
var changing sync.Mutex

// Change makes the changes asked for of what the file holds now, in one write, and
// leaves every byte of its other members as it was. An absent file is made, one that does
// not decode is an error and is left alone, and nothing is written where nothing changes.
func (f File[T]) Change(ask func(held T) []Member) error {
	changing.Lock()
	defer changing.Unlock()

	data, present, err := f.bytes()
	if err != nil {
		return err
	}
	if !present {
		data = []byte("{}\n")
	}
	held, err := f.decode(data)
	if err != nil {
		return err
	}
	changed, err := change(data, ask(held))
	if err != nil {
		return fmt.Errorf("%s: %w", f.Owner, err)
	}
	if bytes.Equal(changed, data) {
		return nil
	}
	return f.write(changed)
}

func (f File[T]) write(data []byte) error {
	if f.Write != nil {
		return f.Write(f.Path, data)
	}
	return fileutil.AtomicWrite(f.Path, data)
}

func (f File[T]) bytes() (data []byte, present bool, err error) {
	data, err = os.ReadFile(f.Path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return data, true, nil
}

// decode keeps what it could read beside a member of the wrong type, whose error names
// its field; one that names none is of the whole file.
func (f File[T]) decode(data []byte) (T, error) {
	var none, held T
	err := json.Unmarshal(data, &held)
	wrongType, isType := errors.AsType[*json.UnmarshalTypeError](err)
	switch {
	case err == nil && bytes.Equal(bytes.TrimSpace(data), []byte("null")):
		return none, undecodable{f.Owner, f.Path, ErrNotObject, errNull}
	case err == nil, isType && wrongType.Field != "":
		return held, nil
	case isType:
		return none, undecodable{f.Owner, f.Path, ErrNotObject, err}
	}
	return none, undecodable{f.Owner, f.Path, ErrInvalidJSON, err}
}
