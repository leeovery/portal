package tui

import (
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/spawn"
	"github.com/leeovery/portal/internal/theme"
	"github.com/leeovery/portal/internal/themetest"
)

// testNow is the time in every list test that tells an age.
var testNow = time.Date(2026, time.June, 1, 12, 0, 0, 0, time.UTC)

// doing is a session of name whose agent has been at mark for age.
// unheard is a session running program, which reports nothing.
func unheard(name, program string, age time.Duration) Session {
	s := doing(name, agents.Unheard, age)
	s.Doing.Program = program
	return s
}

func doing(name string, mark agents.Mark, age time.Duration) Session {
	return Session{Name: name, Doing: agents.Doing{Mark: mark, Since: testNow.Add(-age)}}
}

// asleepFor is a session of name asleep for age.
func asleepFor(name string, age time.Duration) Session {
	s := doing(name, agents.Shell, age)
	s.Asleep = true
	return s
}

// sessionsAmong is the sessions items holds, in order.
func sessionsAmong(items []list.Item) []SessionItem {
	var rows []SessionItem
	for _, item := range items {
		if row, ok := item.(SessionItem); ok {
			rows = append(rows, row)
		}
	}
	return rows
}

// listView is the list as the picker's body draws it.
func listView(m Model) string {
	return strings.Join(m.sessionRows().draw(m.sessionList), "\n")
}

// listText is listView's text as highlightText has it, blank lines at its end left out.
func listText(m Model) string {
	lines := strings.Split(highlightText(m, listView(m)), "\n")
	for i, line := range lines {
		lines[i] = strings.TrimRight(line, " ")
	}
	return strings.TrimRight(strings.Join(lines, "\n"), "\n")
}

// highlightText is what m drew as text, the row highlighted begun with a bar, which
// stands for its tint in colour.
func highlightText(m Model, drawn string) string {
	return themetest.HighlightText(drawn, m.themeState.active)
}

// listModel is a settled picker w by h on the sessions given, in order.
func listModel(t *testing.T, order prefs.SessionListMode, w, h int, sessions []Session, catalog project.Catalog) Model {
	t.Helper()
	m := Build(Deps{
		Lister: fakeLister{}, Theme: theme.ConstantNomination(testDarkTheme(t)), InitialMode: order,
		AgesAsOf: func() time.Time { return testNow },
	})
	m = resizedTo(t, m, w, h)
	m = asModel(t, dropCmd(m.Update(SessionsMsg{Sessions: sessions})))
	return stood(asModel(t, dropCmd(m.Update(ProjectsLoadedMsg{Projects: catalog.Projects, Groups: catalog.Groups}))))
}

// runInBubble runs test in a bubble of its own.
func runInBubble(t *testing.T, name string, test func(t *testing.T)) {
	t.Helper()
	t.Run(name, func(t *testing.T) { synctest.Test(t, test) })
}

// stood is m once its list, or the prompt or card over it, has stood a moment as it is.
func stood(m Model) Model {
	m.pictures, m.resting, m.unheard = nil, time.Time{}, time.Time{}
	for _, l := range []*cardList{&m.newSession.list, &m.themes.list} {
		l.replaced, l.changed, l.resting = nil, time.Time{}, time.Time{}
	}
	return m
}

// bandText is the text of the band m shows over its list, "" with none, its
// rows run together.
func bandText(m Model) string { return flattenNoticeBand(m.renderActiveNoticeBand()) }

// headerText is the list's header row.
func headerText(m Model) string { return ansi.Strip(m.sessionsHeader()) }

func markedSet(names ...string) map[string]struct{} {
	set := make(map[string]struct{}, len(names))
	for _, name := range names {
		set[name] = struct{}{}
	}
	return set
}

func unsupportedResolvedModel(t *testing.T, identity spawn.Identity) Model {
	t.Helper()
	return warmResolvedModel(t, &fakeDetector{identity: identity}, nativeResolve())
}

func newRebuildTestModel(t *testing.T, mode prefs.SessionListMode, sessions []Session, projects []project.Project) Model {
	t.Helper()
	m := Model{
		themeState:      themeState{active: testDarkTheme(t)},
		sessions:        sessions,
		catalog:         project.Catalog{Projects: projects},
		places:          places{index: project.NewIndex(project.Catalog{Projects: projects})},
		sessionList:     newSessionList(nil),
		activePage:      PageSessions,
		sessionListMode: mode,
		projectsLoaded:  true,
	}
	m.applySessionListSize()
	return m
}

// byGroupWithoutGroups is a picker by group where there are none, 80 by 24.
func byGroupWithoutGroups(t *testing.T) Model {
	t.Helper()
	dir := t.TempDir()
	m := newRebuildTestModel(t, prefs.ModeByGroup,
		[]Session{{Name: "portal-abc", Dir: dir}, {Name: "portal-def", Dir: dir}},
		[]project.Project{{Path: dir, Name: "Portal"}})
	m.termWidth, m.termHeight = 80, 24
	m.rebuildSessionList()
	return m
}

// groupHiderStub records each change made to the groups: the group hidden, or
// "every" for them all shown.
type groupHiderStub struct {
	GroupEditor
	asked []string
	err   error
}

func (g *groupHiderStub) HideGroup(group string, hidden bool, _ string) error {
	g.asked = append(g.asked, group)
	return g.err
}

func (g *groupHiderStub) ShowEveryGroup(string) error {
	g.asked = append(g.asked, "every")
	return g.err
}

type fakeModePersister struct {
	calls   int
	last    prefs.SessionListMode
	saveErr error
}

func (f *fakeModePersister) Save(mode prefs.SessionListMode) error {
	f.calls++
	f.last = mode
	return f.saveErr
}

var (
	keyS    = tea.KeyPressMsg{Code: 's', Text: "s"}
	keyUp   = tea.KeyPressMsg{Code: tea.KeyUp}
	keyDown = tea.KeyPressMsg{Code: tea.KeyDown}
)

func escSeq(s string) string { return strings.ReplaceAll(s, "\x1b", "\\e") }

func selectionBgParams(t *testing.T, th theme.Theme) string {
	t.Helper()
	return sgrParams(t, lipgloss.NewStyle().Background(th.BgSelection.Color()))
}

// sessionsFooterKeys is what the footer names with nothing blocked or hidden.
func sessionsFooterKeys() []keymapEntry {
	return keysNamed(sessionsKeymap(), footerKeys)
}

func (m Model) selectedSessionItem() (SessionItem, bool) {
	si, ok := m.sessionList.SelectedItem().(SessionItem)
	return si, ok
}
