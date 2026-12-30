package jsonfile

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
)

// Member is one member of the object and the value it is to have, nil for none.
type Member struct {
	Name  string
	Value any
}

// change is object, a valid JSON object, with each of members as asked. One present is
// given its value where it stands, and one added takes the place of one that goes, where
// one does, so that swapping two changes one line. A member present more than once is
// left once.
func change(object []byte, members []Member) ([]byte, error) {
	var gone []string
	for _, m := range members {
		if m.Value == nil {
			gone = append(gone, m.Name)
		}
	}
	for _, m := range members {
		if m.Value == nil {
			continue
		}
		value, err := encoded(m.Value)
		if err != nil {
			return nil, fmt.Errorf("encode %s: %w", m.Name, err)
		}
		object = set(object, m.Name, value, gone)
	}
	for _, name := range gone {
		object = leaving(object, name, 0)
	}
	return object, nil
}

// encoded leaves "<", ">" and "&" as they are, as a person would write them.
func encoded(value any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(value); err != nil {
		return nil, err
	}
	return bytes.TrimSpace(buf.Bytes()), nil
}

func set(object []byte, name string, value []byte, gone []string) []byte {
	found := scan(object)
	if last := found.last(name); last >= 0 {
		// The last of several is the one the decoder reads.
		if at := found.members[last]; !same(object[at.value:at.end], value) {
			object = splice(object, at.value, at.end, found.laidOut(at, value))
		}
		return leaving(object, name, 1)
	}
	key, _ := json.Marshal(name)
	for _, m := range found.members {
		if slices.ContainsFunc(gone, func(g string) bool { return strings.EqualFold(g, m.name) }) {
			colon := object[m.keyEnd:m.value]
			return splice(object, m.key, m.end, key, colon, found.laidOut(m, value))
		}
	}
	return found.appended(key, value)
}

// same is whether two JSON values decode alike, however each is written.
func same(a, b []byte) bool {
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && reflect.DeepEqual(x, y)
}

// leaving is object with the last keep members called name, and none before them.
func leaving(object []byte, name string, keep int) []byte {
	for {
		found := scan(object)
		var named []int
		for i, m := range found.members {
			if strings.EqualFold(m.name, name) {
				named = append(named, i)
			}
		}
		if len(named) <= keep {
			return object
		}
		object = found.without(named[0])
	}
}

func splice(object []byte, from, to int, with ...[]byte) []byte {
	return bytes.Join([][]byte{object[:from], bytes.Join(with, nil), object[to:]}, nil)
}

// member is where one member stands in its object: its key from key to keyEnd, its value
// from value to end, and lead the end of what comes before the space ahead of it.
type member struct {
	name                          string
	lead, key, keyEnd, value, end int
}

// scanned is an object and where everything in it stands.
type scanned struct {
	object  []byte
	open    int
	close   int
	members []member
}

// scan finds object's members. It relies on object being valid, as a decode has found it.
func scan(object []byte) scanned {
	s := scanned{object: object}
	s.open = skipSpace(object, 0) + 1
	at := s.open
	for {
		m := member{lead: at, key: skipSpace(object, at)}
		if object[m.key] == '}' {
			s.close = m.key
			return s
		}
		m.keyEnd = stringEnd(object, m.key)
		_ = json.Unmarshal(object[m.key:m.keyEnd], &m.name)
		m.value = skipSpace(object, skipSpace(object, m.keyEnd)+1)
		m.end = valueEnd(object, m.value)
		s.members = append(s.members, m)
		if at = skipSpace(object, m.end); object[at] == ',' {
			at++
		}
	}
}

// last is the last member the decoder would take for name, which it matches in any case,
// or -1.
func (s scanned) last(name string) int {
	for i, m := range slices.Backward(s.members) {
		if strings.EqualFold(m.name, name) {
			return i
		}
	}
	return -1
}

// without is the object with member i gone, the space ahead of the one after it kept.
func (s scanned) without(i int) []byte {
	m := s.members[i]
	switch {
	case i > 0:
		return splice(s.object, s.members[i-1].end, m.end)
	case len(s.members) == 1:
		return splice(s.object, s.open, s.close)
	}
	next := s.members[1]
	if beginsLine(s.leadOf(next)) && !beginsLine(s.leadOf(m)) {
		return splice(s.object, m.lead, next.lead)
	}
	return splice(s.object, m.key, next.key)
}

func beginsLine(lead string) bool { return strings.Contains(lead, "\n") }

// firstIndent is the indent of a file Portal starts.
const firstIndent = "  "

// appended is the object with a member after its last, set out as the last is.
func (s scanned) appended(key, value []byte) []byte {
	if len(s.members) == 0 {
		line := s.newline()
		lead := line + firstIndent
		return splice(s.object, s.open, s.close, []byte(lead), key, []byte(": "), indented(value, lead), []byte(line))
	}
	last := s.members[len(s.members)-1]
	colon := s.object[last.keyEnd:last.value]
	lead := s.leadOf(last)
	if len(s.members) == 1 && lead == "" && bytes.HasSuffix(colon, []byte(" ")) {
		lead = " "
	}
	return splice(s.object, last.end, last.end, []byte(","+lead), key, colon, s.laidOut(last, value))
}

func (s scanned) newline() string {
	if bytes.Contains(s.object, []byte("\r\n")) {
		return "\r\n"
	}
	return "\n"
}

// leadOf is the space ahead of m, from its own line's break where it begins one.
func (s scanned) leadOf(m member) string {
	lead := string(s.object[m.lead:m.key])
	at := strings.LastIndexByte(lead, '\n')
	switch {
	case at > 0 && lead[at-1] == '\r':
		return lead[at-1:]
	case at >= 0:
		return lead[at:]
	}
	return lead
}

// laidOut is value as m's own is to be written: over lines where m begins one.
func (s scanned) laidOut(m member, value []byte) []byte { return indented(value, s.leadOf(m)) }

// indented is value under lead, a line break and an indent, or as it is where lead breaks
// no line. A member of the object is one indent in, so its indent is also the step.
func indented(value []byte, lead string) []byte {
	newline, indent, breaks := strings.Cut(lead, "\n")
	if !breaks {
		return value
	}
	var buf bytes.Buffer
	if json.Indent(&buf, value, indent, indent) != nil {
		return value
	}
	return bytes.ReplaceAll(buf.Bytes(), []byte("\n"), []byte(newline+"\n"))
}

func skipSpace(text []byte, at int) int {
	for bytes.IndexByte([]byte(" \t\r\n"), text[at]) >= 0 {
		at++
	}
	return at
}

func stringEnd(text []byte, at int) int {
	for at++; text[at] != '"'; at++ {
		if text[at] == '\\' {
			at++
		}
	}
	return at + 1
}

func valueEnd(text []byte, at int) int {
	switch text[at] {
	case '"':
		return stringEnd(text, at)
	case '{', '[':
		return bracketEnd(text, at)
	}
	return at + bytes.IndexAny(text[at:], ",]} \t\r\n")
}

func bracketEnd(text []byte, at int) int {
	for depth := 0; ; {
		switch text[at] {
		case '"':
			at = stringEnd(text, at)
			continue
		case '{', '[':
			depth++
		case '}', ']':
			depth--
		}
		at++
		if depth == 0 {
			return at
		}
	}
}
