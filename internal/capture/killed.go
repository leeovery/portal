package capture

import (
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/tui"
)

// Killed sessions, under their heading at the foot of the list.

// killedSessions are a few of the world's, and three killed: the last of them moments
// ago, the first with hours left.
func killedSessions() []tui.Session {
	killed := func(place, label string, ago time.Duration) tui.Session {
		s := designedSession(place, label, agents.Doing{}, false)
		s.Killed = fixtureNow.Add(-ago)
		return s
	}
	return append(livingSessions(),
		killed("marlow", "reading list", 3*day+5*time.Hour),
		killed("harbour/api", "duplicate invoices", 2*time.Hour),
		killed("loom", "old exports", tui.KilledFor-3*time.Hour),
	)
}

func livingSessions() []tui.Session {
	return []tui.Session{
		designedSession("orchard/shop", "checkout on small screens", being(agents.Asking, time.Hour), false),
		designedSession("quill", "cut the start-up time", being(agents.Waiting, 35*time.Minute), false),
		designedSession("tessera", "shape the importer", being(agents.Working, time.Minute), false),
		designedSession("loom", "pick the icons", being(agents.Waiting, 4*time.Hour), false),
		designedSession("harbour/web", "dark mode", being(agents.Shell, 12*day), true),
		designedSession("lumen/api", "email templates", being(agents.Shell, 7*day), true),
	}
}

// The heading as the list opens on it, folded shut.
func sessionsKilledFixture() *Fixture {
	fx := sessionsByStateFixture()
	fx.name, fx.initialCursor = "sessions-killed", ""
	fx.Lister = &fakeLister{sessions: killedSessions()}
	return fx
}

// openKilled goes up from the first session of the list by state, past the heading over
// it, to the foot, and opens the heading there.
func openKilled() []tea.KeyPressMsg {
	up := tea.KeyPressMsg{Code: tea.KeyUp}
	return []tea.KeyPressMsg{up, up, keyEnter()}
}

// It opened, the highlight on the last killed, whose footer says what k does there.
func sessionsKilledOpenFixture() *Fixture {
	fx := sessionsKilledFixture()
	fx.name, fx.captureKeys = "sessions-killed-open", append(openKilled(), arrowDown())
	return fx
}

// The same heading after a list with no other, and a group left off.
func sessionsKilledAllFixture() *Fixture {
	fx := sessionsKilledFixture()
	fx.name, fx.initialMode, fx.projectStore = "sessions-killed-all", prefs.ModeAll, designedProjects("lumen")
	fx.captureKeys = openKilled()[1:]
	return fx
}

func sessionsKilledNarrowFixture() *Fixture {
	fx := sessionsKilledOpenFixture()
	fx.name, fx.frame = "sessions-killed-narrow", Size{Width: 50, Height: 30}
	return fx
}

// Nothing running or asleep, and so nothing but the heading.
func sessionsKilledAloneFixture() *Fixture {
	fx := sessionsKilledFixture()
	fx.name = "sessions-killed-alone"
	fx.Lister.sessions = slices.DeleteFunc(fx.Lister.sessions, func(s tui.Session) bool { return s.Killed.IsZero() })
	return fx
}

// The question k asks before it deletes one of them.
func sessionsKilledDeleteFixture() *Fixture {
	fx := sessionsKilledOpenFixture()
	fx.name = "sessions-killed-delete"
	fx.captureKeys = append(fx.captureKeys, keyRune('k'))
	return fx
}

// A session just killed: it counts among the killed, their heading folded still, and the
// highlight is on the one that was below it.
func sessionsKilledJustNowFixture() *Fixture {
	fx := sessionsKilledFixture()
	fx.name, fx.initialCursor, fx.landsLastKeyRead = "sessions-killed-just-now", "cut the start-up time", true
	fx.captureKeys = keysTyping("k")
	return fx
}
