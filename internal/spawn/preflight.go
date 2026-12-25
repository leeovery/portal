package spawn

import (
	"slices"
	"strings"
	"sync"
)

// Presence is what a session's own answer says of it.
type Presence int

const (
	// Present is a session there to open: one that answers, or one asleep.
	Present Presence = iota
	// Gone is a name no session is held under.
	Gone
	// NotAnswering is a session that gave no answer in time: it may be live,
	// so it is never called gone.
	NotAnswering
)

// PreflightResult is why a burst opens nothing: the sessions gone and those
// not answering, each in the order they were asked for. The zero value refuses
// nothing.
type PreflightResult struct {
	Gone         []string
	NotAnswering []string
}

// Preflight asks presence of each session once, all at the same time, so that
// several not answering cost one wait between them. With no presence to ask, it
// refuses nothing.
func Preflight(sessions []string, presence func(name string) Presence) PreflightResult {
	if presence == nil {
		return PreflightResult{}
	}
	names := distinct(sessions)
	found := make([]Presence, len(names))
	var asking sync.WaitGroup
	for i, name := range names {
		asking.Go(func() { found[i] = presence(name) })
	}
	asking.Wait()

	var r PreflightResult
	for i, name := range names {
		switch found[i] {
		case Gone:
			r.Gone = append(r.Gone, name)
		case NotAnswering:
			r.NotAnswering = append(r.NotAnswering, name)
		}
	}
	return r
}

func distinct(names []string) []string {
	var out []string
	for _, name := range names {
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

// Refused reports whether any session keeps the burst from opening.
func (r PreflightResult) Refused() bool {
	return len(r.Gone) > 0 || len(r.NotAnswering) > 0
}

// Message is a refusal's words. It carries no component prefix and no glyph;
// callers add those.
func (r PreflightResult) Message() string {
	var why []string
	if len(r.Gone) > 0 {
		why = append(why, namesAre(r.Gone, "gone"))
	}
	if len(r.NotAnswering) > 0 {
		why = append(why, namesAre(r.NotAnswering, "not answering"))
	}
	return strings.Join(why, ", ") + " — nothing opened"
}
