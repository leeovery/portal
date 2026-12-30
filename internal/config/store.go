// Package config is config.json: what the user sets. Portal writes one thing there, the
// theme saved in the theme panel. Deliberately a leaf, as prefs is, so internal/tui can
// import it without a cycle: the standard library plus internal/fileutil,
// internal/jsonfile, internal/printable and internal/resumemode only.
package config

import (
	"encoding/json"
	"fmt"

	"github.com/leeovery/portal/internal/jsonfile"
	"github.com/leeovery/portal/internal/resumemode"
)

// resumeModeValue decodes any JSON value without error: a field-level error would zero
// the tolerant load's whole record.
type resumeModeValue string

func (v *resumeModeValue) UnmarshalJSON(data []byte) error {
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		*v = ""
		return nil
	}
	*v = resumeModeValue(s)
	return nil
}

type settings struct {
	Theme      string          `json:"theme"`
	ThemeLight string          `json:"theme_light"`
	ThemeDark  string          `json:"theme_dark"`
	ResumeMode resumeModeValue `json:"resume_mode"`
	// Keys and Agents are raw, so that no value of either costs another setting.
	Keys   json.RawMessage `json:"keys"`
	Agents json.RawMessage `json:"agents"`
}

func (s settings) themeKeys() ThemeKeys {
	return ThemeKeys{Theme: s.Theme, Light: s.ThemeLight, Dark: s.ThemeDark}
}

// ThemeKeys carries the raw theme slugs from config.json verbatim — validation,
// defaulting and the theme-wins tiebreak belong to the resolver.
type ThemeKeys struct {
	Theme string
	Light string
	Dark  string
}

// ThemeSlot names one half of the adaptive pair; the zero value is deliberately
// invalid so a forgotten argument cannot silently write the light slot.
type ThemeSlot int

const (
	SlotLight ThemeSlot = iota + 1
	SlotDark
)

// Store is config.json at one path.
type Store struct {
	file jsonfile.File[settings]
}

// NewStore is the store of the config.json at path. It reads nothing.
func NewStore(path string) *Store {
	return &Store{file: jsonfile.File[settings]{Owner: "config", Path: path}}
}

// readUnquoted is the strict read, for one whose error is logged.
func (s *Store) readUnquoted() (settings, error) {
	held, err := s.file.ReadStrict()
	return held, jsonfile.Unquoted(err)
}

// LoadResumeMode reads the install-wide resume mode: every value it cannot recognise,
// and every degenerate file, yields resumemode.Default. A read error other than an
// absent file's propagates alongside that default rather than leaving the mode undecided.
func (s *Store) LoadResumeMode() (resumemode.Mode, error) {
	held, err := s.file.ReadTolerant()
	if err != nil {
		return resumemode.Default, err
	}
	if mode, ok := resumemode.Parse(string(held.ResumeMode)); ok {
		return mode, nil
	}
	return resumemode.Default, nil
}

// LoadKeys reads the attach runner's keys object verbatim; nil when config.json
// sets none. Unlike the tolerant loads it reads strictly, so its caller can say
// why the keys keep their defaults: a config.json that does not decode is an
// error wrapping jsonfile's ErrInvalidJSON or ErrNotObject, and saying no more. It
// writes nothing, so it is safe on doctor's read-only path.
func (s *Store) LoadKeys() (json.RawMessage, error) {
	held, err := s.readUnquoted()
	if err != nil {
		return nil, err
	}
	return held.Keys, nil
}

// LoadAgents reads the agents the new-session card starts, in the order listed, and
// why each entry left out was. It reads strictly and writes nothing, as LoadKeys
// does, and its errors are the same.
func (s *Store) LoadAgents() (agents []Agent, leftOut []string, err error) {
	held, err := s.readUnquoted()
	if err != nil {
		return nil, nil, err
	}
	agents, leftOut = parseAgents(held.Agents)
	return agents, leftOut, nil
}

// LoadThemeKeys reads the raw theme slugs verbatim; every degenerate file yields none
// with no error.
func (s *Store) LoadThemeKeys() (ThemeKeys, error) {
	held, err := s.file.ReadTolerant()
	return held.themeKeys(), err
}

// SaveTheme persists slug verbatim as the constant theme, clearing the adaptive
// slots in the same atomic write. A malformed config.json aborts the write rather
// than being overwritten.
func (s *Store) SaveTheme(slug string) error {
	return s.changeTheme(func(ThemeKeys) ThemeKeys { return ThemeKeys{Theme: slug} })
}

// SaveThemeSlot writes slug into one adaptive slot and clears the constant in
// the same write, leaving the other slot untouched; an invalid slot writes
// nothing.
func (s *Store) SaveThemeSlot(slug string, slot ThemeSlot) error {
	if slot != SlotLight && slot != SlotDark {
		return fmt.Errorf("config: invalid theme slot %d", slot)
	}
	return s.changeTheme(func(keys ThemeKeys) ThemeKeys {
		keys.Theme = ""
		if slot == SlotLight {
			keys.Light = slug
		} else {
			keys.Dark = slug
		}
		return keys
	})
}

// changeTheme gives all three members, so one of a type no load can take, which would
// keep the theme saved from being read, goes with the save.
func (s *Store) changeTheme(to func(ThemeKeys) ThemeKeys) error {
	return s.file.Change(func(held settings) []jsonfile.Member {
		keys := to(held.themeKeys())
		return []jsonfile.Member{
			slugMember("theme", keys.Theme),
			slugMember("theme_light", keys.Light),
			slugMember("theme_dark", keys.Dark),
		}
	})
}

func slugMember(name, slug string) jsonfile.Member {
	if slug == "" {
		return jsonfile.Member{Name: name}
	}
	return jsonfile.Member{Name: name, Value: slug}
}
