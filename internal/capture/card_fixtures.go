package capture

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/project"
)

// The cards were designed over the designed world's projects, more of them than
// have a session, with one group hidden.

// cardProject is a project of that world: the group its folder is in, unless it
// is set on it, and how long ago a session was started in it.
type cardProject struct {
	place, group string
	ago          time.Duration
}

func cardProjects() []cardProject {
	projects := []cardProject{
		{place: "tessera", ago: time.Minute},
		{place: "sundial", ago: 2 * time.Minute},
		{place: "harbour/api", ago: 3 * time.Minute},
		{place: "harbour/web", ago: 11 * time.Minute},
		{place: "atelier", ago: 12 * time.Minute},
		{place: "harbour/infra", ago: 22 * time.Minute},
		{place: "kiln", ago: 26 * time.Minute},
		{place: "quill", ago: 35 * time.Minute},
		{place: "orchard/shop", ago: time.Hour},
		{place: "orchard/data", ago: 2 * time.Hour},
		{place: "harbour/workflows", ago: 2*time.Hour + time.Second},
		{place: "relay", group: "orchard", ago: 3 * time.Hour},
		{place: "loom", ago: 4 * time.Hour},
		{place: "lumen/web", ago: 5 * time.Hour},
		{place: "marlow", ago: 6 * time.Hour},
		{place: "pebble", ago: day},
		{place: "harbour/k8s", ago: 2 * day},
		{place: "foxglove", ago: 2*day + time.Second},
		{place: "harbour/docs", ago: 4 * day},
		{place: "thicket", ago: 4*day + time.Second},
		{place: "orchard/lab", ago: 5 * day},
		{place: "lumen/api", ago: 7 * day},
	}
	for week := 1; len(projects) < 87; week++ {
		projects = append(projects, cardProject{place: fmt.Sprintf("studies/week-%02d", week), ago: time.Duration(week+1) * 7 * day})
	}
	return projects
}

// overDesignedWorld is a fixture of the designed sessions with every one of the
// cards' projects, run from tessera.
func overDesignedWorld(name string, keys ...tea.KeyPressMsg) *Fixture {
	fx := sessionsByStateFixture()
	fx.name, fx.cwd = name, fixtureHome+"/Code/tessera"
	fx.projectStore = designedProjects("lumen")
	// The order the groups were made in, which the design's row of them has.
	groups := []string{"harbour", "orchard", "personal", "lumen"}
	slices.SortFunc(fx.projectStore.groups, func(a, b project.Group) int {
		return cmp.Compare(slices.Index(groups, a.Name), slices.Index(groups, b.Name))
	})
	fx.projectStore.projects = nil
	for _, p := range cardProjects() {
		dir := designedDir(p.place)
		fx.projectStore.projects = append(fx.projectStore.projects, project.Project{
			Path: dir, Name: project.DefaultName(dir), Group: p.group, LastUsed: fixtureNow.Add(-p.ago),
		})
	}
	fx.aliasEditor = fakeAliasEditor{aliases: map[string]string{"rl": designedDir("relay"), "hw": designedDir("harbour/web")}}
	fx.captureKeys, fx.landsEveryRead = keys, true
	return fx
}

func newSessionFixture() *Fixture { return overDesignedWorld("new-session", keyRune('n')) }

func newSessionPhoneFixture() *Fixture {
	fx := newSessionFixture()
	fx.name, fx.frame = "new-session-phone", phoneSize
	return fx
}

// The folders are cut from their start, then go, where the card has no room for
// them.
func newSessionNarrowFixture() *Fixture {
	fx := newSessionFixture()
	fx.name, fx.frame = "new-session-narrow", Size{Width: 50, Height: 30}
	return fx
}

func newSessionTypingFixture() *Fixture {
	return overDesignedWorld("new-session-typing", keysTyping("nharb")...)
}

// A path typed: its own folder first, then the projects in it, then the folders
// in it that are no project. One of the projects' folders has gone.
func newSessionPathFixture() *Fixture {
	fx := overDesignedWorld("new-session-path", keysTyping("n~/Code/harbour/")...)
	fx.folders = fakeFolders{
		gone:   []string{designedDir("harbour/docs")},
		inside: map[string][]string{designedDir("harbour"): {"api", "charts", "infra", "mobile", "web"}},
	}
	return fx
}

func newSessionNoMatchFixture() *Fixture {
	return overDesignedWorld("new-session-no-match", keysTyping("nzebra")...)
}

func newSessionNoProjectsFixture() *Fixture {
	fx := overDesignedWorld("new-session-no-projects", keyRune('n'))
	fx.Lister, fx.projectStore = &fakeLister{}, &fakeProjectStore{}
	return fx
}

func newSessionUnreadableFixture() *Fixture {
	fx := newSessionNoProjectsFixture()
	fx.name, fx.projectStore = "new-session-unreadable", &fakeProjectStore{err: project.ErrMalformed}
	return fx
}

// The card as portal open -e opens it: over the list, naming the command the
// session runs. The command stays generic: no fixture may name a specific tool.
func newSessionCommandFixture() *Fixture {
	fx := overDesignedWorld("new-session-command")
	fx.command = []string{"npm", "run", "dev"}
	return fx
}

func newSessionColourlessFixture() *Fixture {
	fx := newSessionTypingFixture()
	fx.name, fx.noColor = "new-session-colourless", true
	return fx
}

// relay's card, whose group is set on it, the keys for its group.
func projectCardFixture() *Fixture {
	fx := overDesignedWorld("project-card", keyRune('e'), keyTab(), keyTab())
	fx.initialCursor = "why messages arrive twice"
	return fx
}

// Its name being typed.
func projectCardNameFixture() *Fixture {
	fx := projectCardFixture()
	fx.name = "project-card-name"
	fx.captureKeys = append([]tea.KeyPressMsg{keyRune('e'), keyEnter()}, keysTyping(" two")...)
	return fx
}

// An alias that already names another project's folder, refused, saying why.
func projectCardRefusedFixture() *Fixture {
	fx := projectCardFixture()
	fx.name = "project-card-refused"
	fx.captureKeys = slices.Concat([]tea.KeyPressMsg{keyRune('e'), keyTab(), keyRune('+')}, keysTyping("hw"), []tea.KeyPressMsg{keyEnter()})
	return fx
}

func projectCardColourlessFixture() *Fixture {
	fx := projectCardFixture()
	fx.name, fx.noColor = "project-card-colourless", true
	return fx
}

func projectRemoveFixture() *Fixture {
	fx := projectCardFixture()
	fx.name, fx.captureKeys = "project-remove", keysTyping("ed")
	return fx
}
