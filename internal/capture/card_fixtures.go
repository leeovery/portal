package capture

import (
	"cmp"
	"fmt"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/config"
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
	return projects
}

// everyCardProject is cardProjects and as many small ones again as the new-session
// card was drawn over.
func everyCardProject() []cardProject {
	projects := cardProjects()
	for week := 1; len(projects) < 87; week++ {
		projects = append(projects, cardProject{place: fmt.Sprintf("studies/week-%02d", week), ago: time.Duration(week+1) * 7 * day})
	}
	return projects
}

// overDesignedWorld is a fixture of the designed sessions with every one of the
// cards' projects, run from tessera.
func overDesignedWorld(name string, keys ...tea.KeyPressMsg) *Fixture {
	return overProjects(name, everyCardProject(), keys...)
}

func overProjects(name string, projects []cardProject, keys ...tea.KeyPressMsg) *Fixture {
	fx := sessionsByStateFixture()
	fx.name, fx.cwd = name, fixtureHome+"/Code/tessera"
	fx.projectStore = designedProjects("lumen")
	// The order the groups were made in, which the design's row of them has.
	groups := []string{"harbour", "orchard", "personal", "lumen"}
	slices.SortFunc(fx.projectStore.groups, func(a, b project.Group) int {
		return cmp.Compare(slices.Index(groups, a.Name), slices.Index(groups, b.Name))
	})
	fx.projectStore.projects = projectsOf(projects)
	fx.aliasEditor = fakeAliasEditor{aliases: map[string]string{"rl": designedDir("relay"), "hw": designedDir("harbour/web")}}
	fx.captureKeys, fx.landsEveryRead = keys, true
	return fx
}

// projectsOf are the projects as the store has them.
func projectsOf(projects []cardProject) []project.Project {
	stored := make([]project.Project, len(projects))
	for i, p := range projects {
		dir := designedDir(p.place)
		stored[i] = project.Project{Path: dir, Name: project.DefaultName(dir), Group: p.group, LastUsed: fixtureNow.Add(-p.ago)}
	}
	return stored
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

// The card with one agent listed, named for nothing there is, as every tool here is.
func newSessionAgentFixture() *Fixture {
	fx := newSessionFixture()
	fx.name, fx.agents = "new-session-agent", []config.Agent{{Name: "scribe", Run: "scribe"}}
	return fx
}

func newSessionAgentPhoneFixture() *Fixture {
	fx := newSessionAgentFixture()
	fx.name, fx.frame = "new-session-agent-phone", phoneSize
	return fx
}

func newSessionAgentColourlessFixture() *Fixture {
	fx := newSessionAgentFixture()
	fx.name, fx.noColor = "new-session-agent-colourless", true
	return fx
}

func newSessionAgentsFixture() *Fixture {
	fx := newSessionAgentFixture()
	fx.name = "new-session-agents"
	fx.agents = append(fx.agents, config.Agent{Name: "scribe, planning first", Run: "scribe --plan"}, config.Agent{Name: "mason", Run: "mason"})
	return fx
}

func newSessionAgentsPhoneFixture() *Fixture {
	fx := newSessionAgentsFixture()
	fx.name, fx.frame = "new-session-agents-phone", phoneSize
	return fx
}

// The list of them, over that card, for its second folder.
func agentPickFixture() *Fixture {
	fx := newSessionAgentsFixture()
	fx.name, fx.captureKeys = "agent-pick", []tea.KeyPressMsg{keyRune('n'), arrowDown(), ctrlEnter()}
	return fx
}

func agentPickPhoneFixture() *Fixture {
	fx := agentPickFixture()
	fx.name, fx.frame = "agent-pick-phone", phoneSize
	return fx
}

func agentPickNarrowFixture() *Fixture {
	fx := agentPickFixture()
	fx.name, fx.frame = "agent-pick-narrow", Size{Width: 50, Height: 30}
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

// The groups card on harbour, whose session the cursor is on.
func groupsFixture() *Fixture { return overProjects("groups", cardProjects(), keyRune('g')) }

func groupsPhoneFixture() *Fixture {
	fx := groupsFixture()
	fx.name, fx.frame = "groups-phone", phoneSize
	return fx
}

// With no room for the folders, nor for how many projects there are.
func groupsNarrowFixture() *Fixture {
	fx := groupsFixture()
	fx.name, fx.frame = "groups-narrow", Size{Width: 50, Height: 30}
	return fx
}

func groupsColourlessFixture() *Fixture {
	fx := groupsFixture()
	fx.name, fx.noColor = "groups-colourless", true
	return fx
}

// The one hidden, which h shows again.
func groupsHiddenFixture() *Fixture {
	fx := groupsFixture()
	fx.name, fx.captureKeys = "groups-hidden", []tea.KeyPressMsg{keyRune('g'), arrowDown(), arrowDown(), arrowDown()}
	return fx
}

func groupsNoneFixture() *Fixture {
	fx := groupsFixture()
	fx.name, fx.projectStore.groups = "groups-none", nil
	for i := range fx.projectStore.projects {
		fx.projectStore.projects[i].Group = ""
	}
	return fx
}

// More groups than the screen has room for, the last of them in view.
func groupsManyFixture() *Fixture {
	fx := groupsFixture()
	fx.name, fx.captureKeys, fx.frame = "groups-many", []tea.KeyPressMsg{keyRune('g'), keyPageDown()}, Size{Width: 108, Height: 24}
	for n := 1; n <= 26; n++ {
		name := fmt.Sprintf("client %02d", n)
		fx.projectStore.groups = append(fx.projectStore.groups, project.Group{
			Name: name, Folders: []string{designedDir("clients/" + name), fixtureHome + "/Sites/" + name}, Hidden: n%7 == 0,
		})
	}
	return fx
}

func groupDeleteFixture() *Fixture {
	fx := groupsFixture()
	fx.name, fx.captureKeys = "group-delete", keysTyping("gd")
	return fx
}

// The prompt to delete a group whose name takes more than a row of it.
func groupDeleteLongFixture() *Fixture {
	fx := overProjects("group-delete-long", cardProjects(), keysTyping("gd")...)
	fx.frame = Size{Width: 50, Height: 30}
	fx.projectStore.groups[0].Name = longGroupName
	for i := range fx.projectStore.projects {
		if p := &fx.projectStore.projects[i]; p.Group == "harbour" {
			p.Group = longGroupName
		}
	}
	return fx
}

const longGroupName = "harbour and every yard along the north shore, the old town side"

// harbour's card, the keys for the one folder linked to it.
func groupCardFixture() *Fixture {
	fx := groupsFixture()
	fx.name, fx.captureKeys = "group-card", []tea.KeyPressMsg{keyRune('g'), keyRune('e'), keyTab(), arrowLeft()}
	return fx
}

func groupCardColourlessFixture() *Fixture {
	fx := groupCardFixture()
	fx.name, fx.noColor = "group-card-colourless", true
	return fx
}

// A card with more folders than it has room for, scrolled to the slot past the last.
func groupCardFoldersFixture() *Fixture {
	fx := groupCardFixture()
	fx.name, fx.captureKeys, fx.frame = "group-card-folders", []tea.KeyPressMsg{keyRune('g'), keyRune('e'), keyTab()}, Size{Width: 108, Height: 24}
	for n := 1; n <= 12; n++ {
		fx.projectStore.groups[0].Folders = append(fx.projectStore.groups[0].Folders, fixtureHome+fmt.Sprintf("/Sites/harbour/wharf-%02d", n))
	}
	return fx
}

// A group being named that another is called already, refused, saying why.
func groupNewFixture() *Fixture {
	fx := groupsFixture()
	fx.name = "group-new"
	fx.captureKeys = slices.Concat(keysTyping("gnOrchard"), []tea.KeyPressMsg{keyEnter()})
	return fx
}

// harbour being renamed, which hasn't been stored, and a key refused meanwhile.
func groupNamingFixture() *Fixture {
	fx := groupsFixture()
	fx.name, fx.landsEveryRead = "group-naming", false
	fx.captureKeys = slices.Concat(keysTyping("ge"), []tea.KeyPressMsg{keyEnter()}, keysTyping(" yard"), []tea.KeyPressMsg{keyEnter(), keyEnter()})
	return fx
}

// A folder being typed, one of those it may be linked to another group.
func linkFolderFixture() *Fixture {
	fx := groupCardFixture()
	fx.name = "link-folder"
	fx.folders = fakeFolders{inside: map[string][]string{fixtureHome + "/Code": {"atelier", "harbour", "kiln", "loom", "lumen", "marlow", "orchard", "pebble", "quill", "relay", "tessera"}}}
	fx.captureKeys = slices.Concat([]tea.KeyPressMsg{keyRune('g'), keyRune('e'), keyTab(), keyEnter()}, keysTyping("~/Code/"))
	return fx
}

func linkFolderNarrowFixture() *Fixture {
	fx := linkFolderFixture()
	fx.name, fx.frame = "link-folder-narrow", Size{Width: 50, Height: 30}
	return fx
}

// One linked to another group, which a second press moves.
func linkFolderElsewhereFixture() *Fixture {
	fx := linkFolderFixture()
	fx.name = "link-folder-elsewhere"
	fx.captureKeys = slices.Concat(fx.captureKeys, keysTyping("orchard"), []tea.KeyPressMsg{keyEnter()})
	return fx
}
