// Package printable is the one rule of the text Portal shows and prints: what a
// person may name a thing with, as a session's label or a group, and what a
// session's folder may read as. Stdlib-only.
package printable

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// Text reports whether s is valid UTF-8 holding no control, formatting or line
// or paragraph separator character: a newline, tab, escape or bidi override
// would break or disguise the line that shows it.
func Text(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsFunc(s, unprintable)
}

// Blanked is s with a space in place of each character Text refuses.
func Blanked(s string) string {
	return strings.Map(func(r rune) rune {
		if unprintable(r) {
			return ' '
		}
		return r
	}, strings.ToValidUTF8(s, " "))
}

// The zero-width joiner is format-class but builds joined emoji, so it passes.
func unprintable(r rune) bool {
	return r != '\u200d' && (unicode.IsControl(r) || unicode.In(r, unicode.Cf, unicode.Zl, unicode.Zp))
}
