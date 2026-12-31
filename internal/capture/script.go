package capture

import (
	"slices"
	"sync"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/tui"
)

// A session whose agent goes on by itself as a scenario plays: what the agent is
// doing, which the list and its preview follow as they follow a real one's, and the
// screen the session shows, opened or previewed.

// beat is a stretch of such a session, till the beat after it comes.
type beat struct {
	// on is the key pressed in the session that brings it, as Bubble Tea names it, or
	// wakes. With none it comes by itself, after the beat before it has had that long.
	on    string
	after time.Duration
	// mark is what the agent is doing. In the first beat it is what the scenario's
	// world has it doing.
	mark agents.Mark
	// screen is what the session shows, at into the beat, with what has been typed
	// since a key last brought one.
	screen func(at time.Duration, typed string) string
	// prose is whether what is typed is a sentence, which its screen shows, so no
	// keycap does.
	prose bool
}

// wakes brings a beat as its session is opened or woken from its sleep. It is the name of no key.
const wakes = "wakes"

// script is a session's beats as they are played. Where it has got to is worked out
// from the scenario's clock and the last beat a key brought, so a key that lands late
// puts off all that follows it.
type script struct {
	beats   []beat
	elapsed func() time.Duration

	// mu guards what the keys change, which the picker's reads go by.
	mu    sync.Mutex
	last  int
	since time.Duration
	typed string
}

// current is the beat the script has got to, and how far into it. mu is held.
func (s *script) current() (i int, at time.Duration) {
	i, at = s.last, s.elapsed()-s.since
	for i+1 < len(s.beats) && s.beats[i+1].on == "" && at >= s.beats[i+1].after {
		i++
		at -= s.beats[i].after
	}
	return i, at
}

// hears brings the next beat where on brings it, and otherwise types text at the
// session's screen.
func (s *script) hears(on, text string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i, _ := s.current()
	if i+1 < len(s.beats) && s.beats[i+1].on == on {
		s.last, s.since, s.typed = i+1, s.elapsed(), ""
		return
	}
	s.typed += text
}

func (s *script) screen() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	i, at := s.current()
	return s.beats[i].screen(at, s.typed)
}

// mark is what the agent has come to do, false while that is what its world has.
func (s *script) mark() (mark agents.Mark, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i, _ := s.current()
	return s.beats[i].mark, i > 0
}

// takesProse reports whether key only adds to a sentence being typed.
func (s *script) takesProse(key tea.KeyPressMsg) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	i, _ := s.current()
	return s.beats[i].prose && key.Text != ""
}

// scripts are a scenario's scripted sessions, by name. They are what tells an open
// list what its agents are doing, as Portal's own watcher does.
type scripts map[string]*script

// scriptsOf are the scripts of beats, by session, each at its first beat.
func scriptsOf(beats map[string][]beat, elapsed func() time.Duration) scripts {
	started := make(scripts, len(beats))
	for name, b := range beats {
		started[name] = &script{beats: b, elapsed: elapsed}
	}
	return started
}

// Stamp never moves: which sessions there are changes by the picker's own doing.
func (scripts) Stamp() tui.Stamp { return tui.Stamp{} }

func (s scripts) Doing(sessions []tui.Session) []tui.Session {
	doing := slices.Clone(sessions)
	for i := range doing {
		script, ok := s[doing[i].Name]
		if !ok || doing[i].Asleep {
			continue
		}
		if mark, ok := script.mark(); ok {
			doing[i].Doing = being(mark, 0)
		}
	}
	return doing
}

// lookEvery is how often a scripted scenario's list and preview look for what has
// changed: sooner than Portal's own do, so both show a beat as it comes.
const lookEvery = 200 * time.Millisecond

// keptPreview keeps whether the preview was left open for the pickers after the one it
// was opened in, as prefs.json does.
type keptPreview struct{ open atomic.Bool }

func (k *keptPreview) SavePreviewOpen(open bool) error {
	k.open.Store(open)
	return nil
}
