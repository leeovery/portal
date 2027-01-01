package capture

import (
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/foreground"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/spawn"
	"github.com/leeovery/portal/internal/tui"
)

// The world the list was designed over: forty sessions of five
// groups' work, as the picked frames in testdata/picked have them.

// fixtureNow is when every fixture is drawn, so its rows' ages never move.
var fixtureNow = time.Date(2026, time.December, 24, 12, 0, 0, 0, time.UTC)

// being is what a session's agent is doing, and for how long it has been.
func being(mark agents.Mark, age time.Duration) agents.Doing {
	return agents.Doing{Mark: mark, Since: fixtureNow.Add(-age)}
}

const day = 24 * time.Hour

// designedSession is a session of the designed world: where it lives, what its
// label says it's on, and what it's doing or, with no mark, that it sleeps.
func designedSession(place, label string, state agents.Doing, asleep bool) tui.Session {
	dir := designedDir(place)
	return tui.Session{Name: label, Label: label, Project: dir, Dir: dir, Doing: state, Asleep: asleep}
}

func designedDir(place string) string {
	if place == "sundial" {
		return fixtureHome + "/Sites/sundial"
	}
	return fixtureHome + "/Code/" + place
}

// openElsewhere are the world's sessions another terminal is on.
var openElsewhere = []string{"worker shutdown breaks jobs", "dev server"}

// designedSessions are the world's, those of one age in the order given.
func designedSessions() []tui.Session {
	sessions := unorderedDesignedSessions()
	for i := range sessions {
		sessions[i].Doing.Since = sessions[i].Doing.Since.Add(-time.Duration(i) * time.Second)
		sessions[i].Attached = slices.Contains(openElsewhere, sessions[i].Name)
	}
	return sessions
}

func unorderedDesignedSessions() []tui.Session {
	awake := func(place, label string, mark agents.Mark, age time.Duration) tui.Session {
		return designedSession(place, label, being(mark, age), false)
	}
	asleep := func(place, label string, days int) tui.Session {
		return designedSession(place, label, being(agents.Shell, time.Duration(days)*day), true)
	}
	return []tui.Session{
		awake("harbour/api", "duplicate invoices", agents.Asking, 4*time.Minute),
		awake("harbour/infra", "move secrets out of the cluster", agents.Waiting, 22*time.Minute),
		awake("harbour/api", "worker shutdown breaks jobs", agents.Working, 3*time.Minute),
		awake("harbour/web", "sign-in redirects twice", agents.Working, 11*time.Minute),
		awake("harbour/workflows", "upgrade the engine", agents.Waiting, 2*time.Hour),
		asleep("harbour/infra", "cost alert overnight", 1),
		asleep("harbour/k8s", "resize the node pool", 2),
		asleep("harbour/api", "retry failed webhooks", 3),
		asleep("harbour/web", "new billing page", 3),
		asleep("harbour/docs", "on-call runbook", 4),
		asleep("harbour/api", "rate limits per key", 5),
		asleep("harbour/infra", "restore drill", 6),
		asleep("harbour/workflows", "nightly export", 8),
		asleep("harbour/web", "dark mode", 12),
		awake("orchard/shop", "checkout on small screens", agents.Asking, time.Hour),
		awake("orchard/data", "compare the two models", agents.Waiting, 2*time.Hour),
		asleep("orchard/shop", "photo uploads", 2),
		asleep("orchard/lab", "search ranking", 5),
		asleep("orchard/data", "clean the import", 9),
		awake("lumen/web", "booking calendar", agents.Waiting, 5*time.Hour),
		asleep("lumen/web", "opening hours", 4),
		asleep("lumen/api", "email templates", 7),
		awake("atelier", "new look for settings", agents.Asking, 12*time.Minute),
		awake("quill", "cut the start-up time", agents.Waiting, 35*time.Minute),
		awake("relay", "why messages arrive twice", agents.Waiting, 3*time.Hour),
		awake("tessera", "shape the importer", agents.Working, time.Minute),
		awake("kiln", "tidy the shell setup", agents.Working, 26*time.Minute),
		awake("loom", "pick the icons", agents.Waiting, 4*time.Hour),
		awake("marlow", "reading list", agents.Waiting, 6*time.Hour),
		awake("sundial", "dev server", agents.Shell, 2*time.Minute),
		asleep("pebble", "fix the feed", 1),
		asleep("foxglove", "release notes", 2),
		asleep("tessera", "sync conflicts", 2),
		asleep("relay", "usage page", 3),
		asleep("thicket", "weather widget", 4),
		asleep("quill", "print styles", 5),
		asleep("atelier", "keyboard shortcuts", 6),
		asleep("loom", "old exports", 9),
		asleep("kiln", "new laptop", 11),
		asleep("marlow", "search", 14),
	}
}

// designedProjects are the world's groups by their folders, but for relay,
// which its own setting puts in orchard, and sundial, under none of them.
func designedProjects(hidden ...string) *fakeProjectStore {
	code := fixtureHome + "/Code"
	groups := []project.Group{
		{Name: "harbour", Folders: []string{code + "/harbour"}},
		{Name: "lumen", Folders: []string{code + "/lumen"}},
		{Name: "orchard", Folders: []string{code + "/orchard"}},
		{Name: "personal", Folders: []string{code}},
	}
	for i := range groups {
		groups[i].Hidden = slices.Contains(hidden, groups[i].Name)
	}
	return &fakeProjectStore{
		projects: []project.Project{
			{Path: code + "/harbour/api", Name: "api"},
			{Path: code + "/relay", Name: "relay", Group: "orchard"},
			{Path: fixtureHome + "/Sites/sundial", Name: "sundial"},
		},
		groups: groups,
	}
}

// The terminals the design was drawn at: a tablet's, held upright, and a
// phone's.
var (
	tabletSize = Size{Width: 108, Height: 44}
	phoneSize  = Size{Width: 73, Height: 36}
)

func sessionsByStateFixture() *Fixture {
	return &Fixture{
		name:          "sessions-by-state",
		Lister:        &fakeLister{sessions: designedSessions()},
		projectStore:  designedProjects(),
		projectEditor: fakeProjectEditor{},
		aliasEditor:   fakeAliasEditor{aliases: map[string]string{"api": fixtureHome + "/Code/harbour/api"}},
		initialMode:   prefs.ModeByState,
		initialCursor: "duplicate invoices",
		frame:         tabletSize,
	}
}

func sessionsByStatePhoneFixture() *Fixture {
	fx := sessionsByStateFixture()
	fx.name, fx.frame = "sessions-by-state-phone", phoneSize
	return fx
}

// A list with room for a word on each state, though no heading needs one, and
// for more of every name.
func sessionsByStateWideFixture() *Fixture {
	fx := sessionsByStateFixture()
	fx.name, fx.frame = "sessions-by-state-wide", Size{Width: 173, Height: 53}
	return fx
}

// The narrowest terminal: no place, and the order in use alone.
func sessionsByStateNarrowFixture() *Fixture {
	fx := sessionsByStateFixture()
	fx.name, fx.frame = "sessions-by-state-narrow", Size{Width: 40, Height: 30}
	return fx
}

// Without colour, each state's mark, the order in use and the chosen row are
// all still told apart.
func sessionsByStateColourlessFixture() *Fixture {
	fx := sessionsByStateFixture()
	fx.name, fx.noColor = "sessions-by-state-colourless", true
	return fx
}

// The cursor far down the list, which has scrolled with it past the headings.
func sessionsScrolledFixture() *Fixture {
	fx := sessionsByStateFixture()
	fx.name, fx.initialCursor = "sessions-scrolled", "usage page"
	return fx
}

// Every session by name, as a first run opens on them.
func sessionsAllFixture() *Fixture {
	fx := sessionsByStateFixture()
	fx.name, fx.initialMode, fx.initialCursor = "sessions-all", prefs.ModeAll, ""
	return fx
}

// The four orders named on a phone, beside how many sessions are hidden.
func sessionsAllPhoneFixture() *Fixture {
	fx := sessionsAllFixture()
	fx.name, fx.frame = "sessions-all-phone", phoneSize
	fx.projectStore = designedProjects("lumen")
	return fx
}

// Two states folded, the cursor on one of them.
func sessionsByStateFoldedFixture() *Fixture {
	fx := sessionsByStateFixture()
	fx.name, fx.folds = "sessions-by-state-folded", prefs.Folds{States: []string{"waiting", "asleep"}}
	fx.initialCursor = "move secrets out of the cluster"
	return fx
}

func sessionsMostRecentFixture() *Fixture {
	fx := sessionsByStateFixture()
	fx.name, fx.initialMode = "sessions-most-recent", prefs.ModeMostRecent
	return fx
}

func sessionsByGroupFixture() *Fixture {
	fx := sessionsByStateFixture()
	fx.name, fx.initialMode = "sessions-by-group", prefs.ModeByGroup
	fx.projectStore = designedProjects("lumen")
	return fx
}

// One session of a group's that isn't answering, in its place there as ever.
func sessionsNotAnsweringByGroupFixture() *Fixture {
	fx := sessionsByGroupFixture()
	fx.name = "sessions-not-answering-by-group"
	for i, s := range fx.Lister.sessions {
		if s.Name == "worker shutdown breaks jobs" {
			fx.Lister.sessions[i].NotAnswering, fx.Lister.sessions[i].Doing = true, agents.Doing{}
		}
	}
	return fx
}

// One group folded, the cursor on an asleep session of another's.
func sessionsByGroupFoldedFixture() *Fixture {
	fx := sessionsByGroupFixture()
	fx.name = "sessions-by-group-folded"
	fx.folds = prefs.Folds{Folded: []string{"harbour"}}
	fx.initialCursor = "photo uploads"
	return fx
}

// One group hidden, the cursor on its heading, and another only folded.
func sessionsByGroupHiddenFixture() *Fixture {
	fx := sessionsByGroupFixture()
	fx.name, fx.projectStore = "sessions-by-group-hidden", designedProjects("harbour")
	fx.folds = prefs.Folds{Folded: []string{"personal"}}
	return fx
}

// The hidden group opened to look in, the cursor on a session of it.
func sessionsByGroupHiddenOpenFixture() *Fixture {
	fx := sessionsByGroupHiddenFixture()
	fx.name, fx.captureKeys = "sessions-by-group-hidden-open", []tea.KeyPressMsg{{Code: tea.KeyEnter}, arrowDown()}
	return fx
}

// The cursor on a line that is no session's, a group's heading. The footer names what
// works there, folding it first.
func sessionsOnAHeadingFixture() *Fixture {
	fx := sessionsByGroupFixture()
	fx.name, fx.initialCursor = "sessions-on-a-heading", "cost alert overnight"
	fx.captureKeys = []tea.KeyPressMsg{{Code: tea.KeyUp}}
	return fx
}

// The cursor on an asleep session, among those of its group that run.
func sessionsOnTheAsleepFixture() *Fixture {
	fx := sessionsByGroupFixture()
	fx.name, fx.initialCursor = "sessions-on-the-asleep", "cost alert overnight"
	fx.frame = harnessSize
	return fx
}

// After a restart every session under every group sleeps.
func sessionsRestartedByGroupPhoneFixture() *Fixture {
	fx := sessionsRestartedFixture()
	fx.name, fx.initialMode, fx.frame = "sessions-restarted-by-group-phone", prefs.ModeByGroup, phoneSize
	return fx
}

// One group shown alone, from the groups card, whose cursor opens on it.
func sessionsOneGroupFixture() *Fixture {
	fx := sessionsByStateFixture()
	fx.name, fx.projectStore = "sessions-one-group", designedProjects("lumen")
	fx.captureKeys = []tea.KeyPressMsg{keyRune('g'), keyEnter()}
	return fx
}

// A group shown alone that no session is in.
func sessionsOneGroupEmptyFixture() *Fixture {
	fx := sessionsOneGroupFixture()
	fx.name = "sessions-one-group-empty"
	fx.projectStore.groups = slices.Insert(fx.projectStore.groups, 1, project.Group{Name: "quarry"})
	fx.captureKeys = slices.Insert(fx.captureKeys, 1, arrowDown())
	return fx
}

// Two marked, one of them in another group than the one then shown alone.
func sessionsPickNotShownFixture() *Fixture {
	fx := sessionsOneGroupFixture()
	fx.name = "sessions-pick-not-shown"
	fx.captureKeys = slices.Concat(keysTyping("m"), []tea.KeyPressMsg{arrowDown()}, keysTyping("m"), []tea.KeyPressMsg{{Code: tea.KeyUp}}, fx.captureKeys)
	return fx
}

// Two marked over a remote connection, where no window opens: the footer names no open.
func sessionsPickingRemoteFixture() *Fixture {
	fx := sessionsByStateFixture()
	fx.name, fx.frame, fx.initialDetection = "sessions-picking-remote", phoneSize, &spawn.Identity{}
	fx.captureKeys = slices.Concat(keysTyping("m"), []tea.KeyPressMsg{arrowDown()}, keysTyping("m"))
	return fx
}

// Enter there: why nothing opened, over both still marked.
func sessionsPickingRemoteRefusedFixture() *Fixture {
	fx := sessionsPickingRemoteFixture()
	fx.name, fx.landsLastKeyRead = "sessions-picking-remote-refused", true
	fx.captureKeys = append(fx.captureKeys, tea.KeyPressMsg{Code: tea.KeyEnter})
	return fx
}

// The question z asks of several: an agent at work, a program running, one suspended
// under a long name, one nothing can tell of, and two agents at rest.
func sessionsSnoozeSeveralFixture() *Fixture {
	fx := pickedAsking("sessions-snooze-several", 'z', "worker shutdown breaks jobs", "move secrets out of the cluster", "upgrade the engine", "dev server", "tidy the shell setup", "pick the icons")
	fx.frame = Size{}
	fx.ends = map[string]agents.Work{
		"worker shutdown breaks jobs": agents.AtWork,
		"dev server":                  agents.Runs(foreground.Job{Name: "npm"}),
		"tidy the shell setup":        agents.Runs(foreground.Job{Name: "terraform-provider-docs", Suspended: true}),
		"upgrade the engine":          agents.RunsUntold,
	}
	return fx
}

// The question k asks of several where one of them is at work.
func sessionsKillSeveralFixture() *Fixture {
	fx := pickedAsking("sessions-kill-several", 'k', "new look for settings", "reading list", "cost alert overnight")
	fx.ends = map[string]agents.Work{"new look for settings": agents.AtWork}
	return fx
}

// Every session picked, more than a phone has the rows for: the names scrolled part of
// the way, over what it costs and the keys.
func sessionsKillSeveralLongFixture() *Fixture {
	var names []string
	for _, s := range designedSessions() {
		names = append(names, s.Name)
	}
	fx := pickedAsking("sessions-kill-several-long", 'k', names...)
	fx.frame = phoneSize
	fx.ends = map[string]agents.Work{"tidy the shell setup": agents.AtWork}
	fx.captureKeys = append(fx.captureKeys, arrowDown(), arrowDown(), arrowDown())
	return fx
}

// A pick of sleeping sessions alone, which z would wake.
func sessionsPickedAsleepFixture() *Fixture {
	fx := sessionsByStateFixture()
	fx.name, fx.initialMultiSelect = "sessions-picked-asleep", []string{"cost alert overnight", "new laptop"}
	fx.initialCursor = "cost alert overnight"
	return fx
}

// pickedAsking is the fixture name, key pressed over a pick of the sessions named.
func pickedAsking(name string, key rune, picked ...string) *Fixture {
	fx := sessionsByStateFixture()
	fx.name, fx.initialMultiSelect = name, picked
	fx.captureKeys = []tea.KeyPressMsg{keyRune(key)}
	return fx
}

// A session just snoozed: it stands among the asleep ones by name, the highlight on it
// still, and the footer says that z wakes it.
func sessionsSnoozedFixture() *Fixture {
	fx := sessionsByStateFixture()
	fx.name, fx.initialCursor = "sessions-snoozed", "pick the icons"
	fx.captureKeys, fx.landsLastKeyRead = keysTyping("z"), true
	return fx
}

// The box open over the list and what is typed in it finding a hidden group's
// sessions, asleep ones among them, none of them highlighted.
func sessionsFindingFixture() *Fixture {
	fx := sessionsByStateFixture()
	fx.name, fx.projectStore = "sessions-finding", designedProjects("harbour")
	fx.captureKeys = finding("harb")
	return fx
}

func sessionsFindingPhoneFixture() *Fixture {
	fx := sessionsFindingFixture()
	fx.name, fx.frame = "sessions-finding-phone", phoneSize
	return fx
}

func sessionsFindingNothingFixture() *Fixture {
	fx := sessionsFindingFixture()
	fx.name, fx.captureKeys = "sessions-finding-nothing", finding("jupiter")
	return fx
}

// Letters found with others between them.
func sessionsFindingScatteredFixture() *Fixture {
	fx := sessionsFindingFixture()
	fx.name, fx.captureKeys = "sessions-finding-scattered", finding("srt")
	return fx
}

// Sessions found by a folder no row of theirs says, which each then does.
func sessionsFindingFolderFixture() *Fixture {
	fx := sessionsFindingFixture()
	fx.name, fx.captureKeys = "sessions-finding-folder", finding("sites")
	return fx
}

// Without colour what was found is bold, or underlined where all of a name is.
func sessionsFoundColourlessFixture() *Fixture {
	fx := sessionsFoundFixture()
	fx.name, fx.noColor = "sessions-found-colourless", true
	return fx
}

// The box closed on what it found, whose footer names the keys that act on a match.
func sessionsFoundFixture() *Fixture {
	fx := sessionsFindingFixture()
	fx.name, fx.captureKeys = "sessions-found", append(finding("harb"), tea.KeyPressMsg{Code: tea.KeyTab})
	return fx
}

func sessionsFoundPhoneFixture() *Fixture {
	fx := sessionsFoundFixture()
	fx.name, fx.frame = "sessions-found-phone", phoneSize
	return fx
}

// The one session found killed, the box open again to be typed in.
func sessionsFoundLastKilledFixture() *Fixture {
	fx := sessionsFindingFixture()
	fx.name, fx.landsEveryRead = "sessions-found-last-killed", true
	fx.captureKeys = slices.Concat(finding("duplicate"), []tea.KeyPressMsg{{Code: tea.KeyTab}}, keysTyping("k"))
	return fx
}

// The first look at the list after a restart: every session asleep.
func sessionsRestartedFixture() *Fixture {
	fx := sessionsByStateFixture()
	fx.name = "sessions-restarted"
	for i := range fx.Lister.sessions {
		s := &fx.Lister.sessions[i]
		s.Asleep, s.Attached = true, false
	}
	fx.stop = tui.Stop{At: time.Date(2026, time.December, 24, 8, 12, 0, 0, time.UTC), Restarted: true, Untold: true}
	return fx
}

// Programs that report nothing, each by its name, beside a shell at its prompt.
func sessionsRunningFixture() *Fixture {
	fx := sessionsByStateFixture()
	fx.name, fx.initialCursor = "sessions-running", "dev server"
	fx.Lister = &fakeLister{sessions: programSessions()}
	return fx
}

func sessionsRunningMostRecentFixture() *Fixture {
	fx := sessionsRunningFixture()
	fx.name, fx.initialMode = "sessions-running-most-recent", prefs.ModeMostRecent
	return fx
}

// programSessions are a few of the world's, most running a program Portal hears
// nothing from.
func programSessions() []tui.Session {
	running := func(place, label, program string, age time.Duration) tui.Session {
		doing := being(agents.Unheard, age)
		doing.Program = program
		return designedSession(place, label, doing, false)
	}
	return []tui.Session{
		designedSession("harbour/api", "duplicate invoices", being(agents.Working, 4*time.Minute), false),
		designedSession("lumen/web", "booking calendar", being(agents.Waiting, 5*time.Hour), false),
		running("sundial", "dev server", "npm", 2*time.Minute),
		running("harbour/docs", "on-call runbook", "vim", 3*time.Hour),
		running("orchard/data", "clean the import", "a-very-long-name-of-a-program", day),
		designedSession("kiln", "tidy the shell setup", being(agents.Shell, 26*time.Minute), false),
		designedSession("quill", "print styles", being(agents.Shell, 5*day), true),
	}
}

// finding is the keys that open the box and type text in it.
func finding(text string) []tea.KeyPressMsg { return append(keysTyping("/"), keysTyping(text)...) }

// atWork is sessions doing what a few sessions are doing at any moment, each
// for longer than the last: all but those that say otherwise themselves.
func atWork(sessions []tui.Session) []tui.Session {
	marks := []agents.Mark{agents.Working, agents.Asking, agents.Waiting, agents.Waiting, agents.Shell}
	out := slices.Clone(sessions)
	for i := range out {
		if s := &out[i]; !s.NotAnswering && s.Doing.Since.IsZero() {
			s.Doing = being(marks[i%len(marks)], time.Duration(3+i*i*7)*time.Minute)
		}
	}
	return out
}
