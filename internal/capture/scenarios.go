package capture

import (
	"slices"
	"time"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/tui"
)

// scenarios are every scenario, at the frames' size: the README's demos. Each
// one's comment names the keys its tape, in demo/, presses as its cues come.
func scenarios() []Scenario {
	return []Scenario{
		{Name: "loading", Size: harnessSize, act: act{world: loadingWorld, boot: loadingBoot(), restoredAt: offset(loadingCompletes)}},
		agentsScenario(),
		tourScenario(),
		themesScenario(),
	}
}

// loadingCompletes is when loading's bootstrap completes, its restore landed.
const loadingCompletes = 1.8

// loadingBoot is loading's bootstrap, as the first start after a restart streams
// it: zmx checked at 0.25s; the latch removed, the sweep run and the saver
// started at 0.5, 0.65 and 0.8; the 3 sessions whose resume commands are eager
// brought back at 0.9, 1.2 and 1.5, 2 of 3 from 1.2 as the loading frame draws it;
// the restore done at 1.6 and the latch written at 1.7; and complete at 1.8, the
// picker then on its sessions. demo/loading.tape waits for Checking zmx, presses
// nothing, and hides at 1.35.
func loadingBoot() []bootCue {
	return slices.Concat(
		[]bootCue{checks(0.25), saverStep(0.5, 2), saverStep(0.65, 3), saverStep(0.8, 4)},
		restores(0.9, 0.3, len(eagerSessions())),
		[]bootCue{restoreDone(1.6), latchWritten(1.7), completes(loadingCompletes)},
	)
}

// loadingWorld is the designed world as a restart leaves it: every session asleep,
// but for the three it brings back by itself.
func loadingWorld() *Fixture {
	fx := sessionsRestartedFixture()
	fx.Lister.sessions = append(fx.Lister.sessions, eagerSessions()...)
	return fx
}

// eagerSessions are those whose resume command runs with nobody opening them:
// servers, which no agent speaks for.
func eagerSessions() []tui.Session {
	var sessions []tui.Session
	for i, s := range []struct{ place, label string }{
		{"harbour/web", "web server"}, {"harbour/api", "queue worker"}, {"orchard/shop", "shop server"},
	} {
		sessions = append(sessions, designedSession(s.place, s.label, being(agents.Shell, time.Duration(i)*time.Second), false))
	}
	return sessions
}
