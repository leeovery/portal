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
		{
			Name: "portal-cold", Size: harnessSize, world: coldWorld,
			boot: coldBoot(), restoredAt: offset(coldCompletes), histories: demoHistories, resumes: demoResumes,
		},
		{Name: "portal-tour", Size: harnessSize, world: tourWorld, histories: demoHistories, resumes: demoResumes},
		{Name: "themes", Size: harnessSize, world: tourWorld, histories: demoHistories, themes: previewingThemes},
	}
}

// coldCompletes is when portal-cold's bootstrap completes, its restore landed.
const coldCompletes = 1.8

// coldBoot is portal-cold's bootstrap, as the first start after a restart streams
// it: zmx checked at 0.25s; the latch removed, the sweep run and the saver
// started at 0.5, 0.65 and 0.8; the 3 sessions whose resume commands are eager
// brought back at 0.9, 1.2 and 1.5, 2 of 3 from 1.2 as the loading frame draws it;
// the restore done at 1.6 and the latch written at 1.7; and complete at 1.8, the
// picker then on its sessions. demo/portal-cold.tape waits for Checking zmx,
// presses ␣ at 4.5 to preview what was saved of duplicate invoices, and ⏎ at 7.5 to
// open it, and hides at 10.5.
func coldBoot() []bootCue {
	return slices.Concat(
		[]bootCue{checks(0.25), saverStep(0.5, 2), saverStep(0.65, 3), saverStep(0.8, 4)},
		restores(0.9, 0.3, len(eagerSessions())),
		[]bootCue{restoreDone(1.6), latchWritten(1.7), completes(coldCompletes)},
	)
}

// coldWorld is the designed world as a restart leaves it: every session asleep,
// those that were running first, but for the three it brings back by itself.
func coldWorld() *Fixture {
	fx := sessionsRestartedFixture()
	fx.projectStore = designedProjects()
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

// tourWorld is the designed world with every project of the cards', opened by
// state, no group hidden. demo/portal-tour.tape presses s at 2, by group; g at 4.5 for
// the groups card, ⏎ at 6.5 to show harbour alone, and esc at 9 to show every group;
// s at 9.5 and 10.5, most recent and by state again; ␣ at 12 to preview duplicate
// invoices, and ↓ five times from 14.5 to move secrets out of the cluster's, ␣ at 17.5 back; z
// at 18.5 to snooze that one; / at 21 to find it, ⏎ at 22.5 to open it, and Alt+D at
// 25.5 back; n at 27 for a new session's card, a project typed in it, ⏎ at 29.5 to
// start it, and Alt+D at 31 back; and hides at 33. Over the same world,
// demo/themes.tape presses t to open the theme panel, arrows through the six
// built-ins, each previewed as the cursor reaches it, and closes it with esc: Enter
// would commit, through no persister.
func tourWorld() *Fixture {
	fx := overDesignedWorld("tour")
	fx.projectStore.groups = designedProjects().groups
	return fx
}

// demoHistories are the scenarios' sessions' scrollback, by name: a coding agent's
// or a shell's, naming no tool.
var demoHistories = map[string]string{
	"duplicate invoices": `> Some customers are charged twice for one order. Find out why.

● Read jobs/invoice.go
● Read jobs/retry.go

Found it. When the mailer times out, the retry writes the
invoice again, though the first was saved already.

Two ways to fix it:

  1. Give each invoice a key, and skip one already written
  2. Ask the mailer first whether it was sent

Which do you want?
`,
	"new look for settings": `> Try the settings page as one column.

● Edit src/settings/Page.tsx
● Edit src/settings/page.css

It's one column from 600 pixels down. The save button can
stay at the foot, or follow you as you scroll.

Which do you want?
`,
	"checkout on small screens": `> The pay button is off the screen on a small phone.

● Read src/checkout/Total.tsx
● Edit src/checkout/total.css

It fits from 320 pixels up now.

Shall I check the basket page too?
`,
	"move secrets out of the cluster": `> Move the secrets out of the cluster and into the store.

● Edit deploy/api.yaml
● Edit deploy/worker.yaml
● Run make check
  41 passed

Done. Both services read all nine secrets from the store.
Nothing is deployed yet.
`,
}

// demoResumes are what a session's resume command prints as it comes back.
var demoResumes = map[string]string{
	"duplicate invoices": `
$ agent --resume invoices
Back where we were: a key for each invoice, or ask the
mailer first?

> `,
	"move secrets out of the cluster": `
$ agent --resume secrets
Back where we were: ready to deploy when you are.

> `,
}
