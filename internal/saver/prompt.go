package saver

import (
	"time"

	"github.com/leeovery/portal/internal/foreground"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
)

// prompts judges when a prompt found where a session's entry records a program
// is what the session ran last: once every poll has found one there for as long
// as a drop waits. A shutdown ends a session's program first, and its shell is at
// a prompt until it goes too. A live session's row waits for none of it, since
// its reader asks after the program itself.
type prompts struct {
	// after is dropAfter but in a test.
	after time.Duration
	// since is when the first of the polls to find each session at one did, as of
	// the last poll, and found as of the one under way.
	since, found map[string]time.Time
}

func newPrompts() *prompts {
	return &prompts{after: state.SandboxDuration(DropAfterEnv, dropAfter), found: map[string]time.Time{}}
}

// tells reports whether has, found at now with the terminal of the session name,
// is to be recorded.
func (p *prompts) tells(idx *sessionindex.Index, name string, has foreground.State, now time.Time) bool {
	e, _ := idx.Lookup(name)
	if !has.Prompt || e.Foreground.Program == "" {
		return true
	}
	since, waited := p.since[name]
	if !waited {
		since = now
	}
	p.found[name] = since
	return now.Sub(since) >= p.after
}

// next ends the poll under way. A session it didn't find at a prompt waits from
// the start.
func (p *prompts) next() { p.since, p.found = p.found, map[string]time.Time{} }
