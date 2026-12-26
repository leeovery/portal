package tui

import (
	"fmt"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
)

type dispatchProbe struct {
	press  tea.KeyPressMsg
	honour func(t *testing.T) bool
}

func assertDescriptorDispatchParity(t *testing.T, page string, entries []keymapEntry, probes map[string]dispatchProbe) {
	t.Helper()

	for _, drift := range descriptorDispatchDrift(t, entries, probes) {
		t.Errorf("%s: %s", page, drift)
	}
}

func descriptorDispatchDrift(t *testing.T, entries []keymapEntry, probes map[string]dispatchProbe) []string {
	t.Helper()

	var drift []string

	descriptorKeys := map[string]bool{}
	for _, e := range entries {
		if e.RightAligned {
			continue
		}
		descriptorKeys[e.Key] = true
		probe, ok := probes[e.Key]
		if !ok {
			drift = append(drift, fmt.Sprintf("descriptor advertises key %q with no dispatch probe — either dispatch does not honour it or the guard is stale", e.Key))
			continue
		}
		if !probe.honour(t) {
			drift = append(drift, fmt.Sprintf("descriptor key %q is NOT honoured by the live dispatch (no bound effect) — descriptor↔dispatch drift", e.Key))
		}
	}

	for key := range probes {
		if !descriptorKeys[key] {
			drift = append(drift, fmt.Sprintf("dispatch binds key %q but the descriptor omits it — descriptor↔dispatch drift", key))
		}
	}
	return drift
}

func TestSessionsDescriptorDispatchParity(t *testing.T) {
	probes := map[string]dispatchProbe{
		"↑↓": {press: tea.KeyPressMsg{Code: tea.KeyDown}, honour: func(t *testing.T) bool {
			m := sessionsGuardModel(t)
			start := m.sessionList.Index()
			m = pressSession(t, m, tea.KeyPressMsg{Code: tea.KeyDown})
			return m.sessionList.Index() == start+1
		}},
		"⇧↑/↓":     previewScrollProbe(shiftDown, shiftUp, previewBeside),
		"Home/End": previewScrollProbe(keyEnd, keyHome, previewBeside),
		"^↑/↓": {press: ctrlDown, honour: func(t *testing.T) bool {
			if !previewScrollProbe(ctrlDown, ctrlUp, previewBeside).honour(t) {
				return false
			}
			m := sessionsGuardModel(t)
			return len(m.sessionList.keys.NextPage.Keys()) > 0 &&
				len(m.sessionList.keys.PrevPage.Keys()) > 0
		}},
		"⏎": {press: tea.KeyPressMsg{Code: tea.KeyEnter}, honour: func(t *testing.T) bool {
			m := sessionsGuardModel(t)
			updated, cmd := m.updateSessionList(tea.KeyPressMsg{Code: tea.KeyEnter})
			return isQuitCmd(cmd) && updated.(Model).selected == "alpha"
		}},
		"/": {press: tea.KeyPressMsg{Code: '/', Text: "/"}, honour: func(t *testing.T) bool {
			m := sessionsGuardModel(t)
			m = pressSession(t, m, tea.KeyPressMsg{Code: '/', Text: "/"})
			return m.sessionList.SettingFilter()
		}},
		"␣": {press: tea.KeyPressMsg{Code: tea.KeySpace}, honour: func(t *testing.T) bool {
			m := sessionsGuardModel(t)
			m.history = newPreviewHistory(keymapParityHistory{})
			m = pressSession(t, m, tea.KeyPressMsg{Code: tea.KeySpace})
			return previewing(m)
		}},
		"s": {press: tea.KeyPressMsg{Code: 's', Text: "s"}, honour: func(t *testing.T) bool {
			m := sessionsGuardModel(t)
			before := m.sessionListMode
			m = pressSession(t, m, tea.KeyPressMsg{Code: 's', Text: "s"})
			return m.activePage == PageSessions && m.sessionListMode != before
		}},
		"→": {press: tea.KeyPressMsg{Code: tea.KeyRight}, honour: func(t *testing.T) bool {
			m := groupedGuardModel(t)
			m = pressSession(t, m, tea.KeyPressMsg{Code: tea.KeyRight})
			return m.folds.folded["work"]
		}},
		"h": {press: tea.KeyPressMsg{Code: 'h', Text: "h"}, honour: func(t *testing.T) bool {
			_, cmd := groupedGuardModel(t).updateSessionList(tea.KeyPressMsg{Code: 'h', Text: "h"})
			return cmd != nil
		}},
		"g": {press: tea.KeyPressMsg{Code: 'g', Text: "g"}, honour: func(t *testing.T) bool {
			m := groupedGuardModel(t)
			m.catalog.Groups = []project.Group{{Name: "work", Hidden: true}}
			_, cmd := m.updateSessionList(tea.KeyPressMsg{Code: 'g', Text: "g"})
			return cmd != nil
		}},
		"e": {press: tea.KeyPressMsg{Code: 'e', Text: "e"}, honour: func(t *testing.T) bool {
			m := groupedGuardModel(t)
			m.sessionList.moveTo(lineID{lineSession, "alpha"})
			m = pressSession(t, m, tea.KeyPressMsg{Code: 'e', Text: "e"})
			return m.modal == modalEditProject
		}},
		"esc": {press: tea.KeyPressMsg{Code: tea.KeyEscape}, honour: func(t *testing.T) bool {
			_, cmd := sessionsGuardModel(t).updateSessionList(tea.KeyPressMsg{Code: tea.KeyEscape})
			return isQuitCmd(cmd)
		}},
		"m": {press: tea.KeyPressMsg{Code: 'm', Text: "m"}, honour: func(t *testing.T) bool {
			m := sessionsGuardModel(t)
			m = pressSession(t, m, tea.KeyPressMsg{Code: 'm', Text: "m"})
			return m.MultiSelectActive()
		}},
		"n": {press: tea.KeyPressMsg{Code: 'n', Text: "n"}, honour: func(t *testing.T) bool {
			m := sessionsGuardModel(t)
			m.sessionCreator = sessionsGuardCreator{}
			_, cmd := m.updateSessionList(tea.KeyPressMsg{Code: 'n', Text: "n"})
			return cmd != nil
		}},
		"r": {press: tea.KeyPressMsg{Code: 'r', Text: "r"}, honour: func(t *testing.T) bool {
			m := sessionsGuardModel(t)
			m.sessionLabeller = keymapParityLabeller{}
			m = pressSession(t, m, tea.KeyPressMsg{Code: 'r', Text: "r"})
			return m.modal == modalRename
		}},
		"z": {press: tea.KeyPressMsg{Code: 'z', Text: "z"}, honour: func(t *testing.T) bool {
			m := sessionsGuardModel(t)
			snoozer := &snoozerStub{}
			m.sessionSnoozer = snoozer
			m = pressSession(t, m, tea.KeyPressMsg{Code: 'z', Text: "z"})
			return m.activePage == PageSessions && len(snoozer.asked) == 1
		}},
		"k": {press: tea.KeyPressMsg{Code: 'k', Text: "k"}, honour: func(t *testing.T) bool {
			m := sessionsGuardModel(t)
			m.sessionKiller = keymapParityKiller{}
			m = pressSession(t, m, tea.KeyPressMsg{Code: 'k', Text: "k"})
			return m.modal == modalKillConfirm
		}},
		"q": {press: tea.KeyPressMsg{Code: 'q', Text: "q"}, honour: func(t *testing.T) bool {
			m := sessionsGuardModel(t)
			_, cmd := m.updateSessionList(tea.KeyPressMsg{Code: 'q', Text: "q"})
			return isQuitCmd(cmd)
		}},
		"x": {press: tea.KeyPressMsg{Code: 'x', Text: "x"}, honour: func(t *testing.T) bool {
			m := sessionsGuardModel(t)
			m = pressSession(t, m, tea.KeyPressMsg{Code: 'x', Text: "x"})
			return m.activePage == PageProjects
		}},
		"t": {press: tea.KeyPressMsg{Code: 't', Text: "t"}, honour: func(t *testing.T) bool {
			m := themeGuardModel(t, sessionsGuardModel(t))
			m = pressSession(t, m, tea.KeyPressMsg{Code: 't', Text: "t"})
			return m.themePanel.open
		}},
	}

	assertDescriptorDispatchParity(t, "sessions", sessionsKeymap(), probes)
}

func TestProjectsDescriptorDispatchParity(t *testing.T) {
	probes := map[string]dispatchProbe{
		"↑↓": {press: tea.KeyPressMsg{Code: tea.KeyDown}, honour: func(t *testing.T) bool {
			m := projectsNavModel(t)
			start := m.projectList.Index()
			m, _ = pressProject(t, m, tea.KeyPressMsg{Code: tea.KeyDown})
			return m.projectList.Index() == start+1
		}},
		"^↑/↓": {press: tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModCtrl}, honour: func(t *testing.T) bool {
			m := projectsNavModel(t)
			return len(m.projectList.KeyMap.NextPage.Keys()) > 0 &&
				len(m.projectList.KeyMap.PrevPage.Keys()) > 0
		}},
		"⏎": {press: tea.KeyPressMsg{Code: tea.KeyEnter}, honour: func(t *testing.T) bool {
			m := projectsDispatchModel(t)
			_, cmd := m.updateProjectsPage(tea.KeyPressMsg{Code: tea.KeyEnter})
			return cmd != nil
		}},
		"x": {press: tea.KeyPressMsg{Code: 'x', Text: "x"}, honour: func(t *testing.T) bool {
			m := projectsDispatchModel(t)
			m, _ = pressProject(t, m, tea.KeyPressMsg{Code: 'x', Text: "x"})
			return m.activePage == PageSessions
		}},
		"e": {press: tea.KeyPressMsg{Code: 'e', Text: "e"}, honour: func(t *testing.T) bool {
			m := projectsDispatchModel(t)
			m, _ = pressProject(t, m, tea.KeyPressMsg{Code: 'e', Text: "e"})
			return m.modal == modalEditProject
		}},
		"/": {press: tea.KeyPressMsg{Code: '/', Text: "/"}, honour: func(t *testing.T) bool {
			m := projectsDispatchModel(t)
			m, _ = pressProject(t, m, tea.KeyPressMsg{Code: '/', Text: "/"})
			return m.projectList.SettingFilter()
		}},
		"d": {press: tea.KeyPressMsg{Code: 'd', Text: "d"}, honour: func(t *testing.T) bool {
			m := projectsDispatchModel(t)
			m, _ = pressProject(t, m, tea.KeyPressMsg{Code: 'd', Text: "d"})
			return m.modal == modalDeleteProject
		}},
		"n": {press: tea.KeyPressMsg{Code: 'n', Text: "n"}, honour: func(t *testing.T) bool {
			m := projectsDispatchModel(t)
			_, cmd := m.updateProjectsPage(tea.KeyPressMsg{Code: 'n', Text: "n"})
			return cmd != nil
		}},
		"q": {press: tea.KeyPressMsg{Code: 'q', Text: "q"}, honour: func(t *testing.T) bool {
			m := projectsDispatchModel(t)
			_, cmd := m.updateProjectsPage(tea.KeyPressMsg{Code: 'q', Text: "q"})
			return isQuitCmd(cmd)
		}},
		"esc": {press: tea.KeyPressMsg{Code: tea.KeyEscape}, honour: func(t *testing.T) bool {
			m := projectsDispatchModel(t)
			_, cmd := m.updateProjectsPage(tea.KeyPressMsg{Code: tea.KeyEscape})
			return isQuitCmd(cmd)
		}},
		"t": {press: tea.KeyPressMsg{Code: 't', Text: "t"}, honour: func(t *testing.T) bool {
			m := themeGuardModel(t, projectsDispatchModel(t))
			m, _ = pressProject(t, m, tea.KeyPressMsg{Code: 't', Text: "t"})
			return m.themePanel.open
		}},
	}

	assertDescriptorDispatchParity(t, "projects", projectsKeymap(), probes)
}

func TestHelpModalDescriptorDispatchParity(t *testing.T) {
	probes := map[string]dispatchProbe{
		helpScrollKey: {press: tea.KeyPressMsg{Code: tea.KeyDown}, honour: func(t *testing.T) bool {
			top := helpOpenAt(t, shortModalWidth, shortModalHeight)
			scrolled := pressed(t, top, tea.KeyPressMsg{Code: tea.KeyDown})
			return drawn(scrolled) != drawn(top) && drawn(pressed(t, scrolled, tea.KeyPressMsg{Code: tea.KeyUp})) == drawn(top)
		}},
		"esc": {press: tea.KeyPressMsg{Code: tea.KeyEscape}, honour: func(t *testing.T) bool {
			m := pressed(t, helpOpenAt(t, shortModalWidth, shortModalHeight), tea.KeyPressMsg{Code: tea.KeyEscape})
			return m.modal == modalNone
		}},
	}

	assertDescriptorDispatchParity(t, "help modal", helpModalKeymap(), probes)
}

func TestPreviewDescriptorDispatchParity(t *testing.T) {
	probes := map[string]dispatchProbe{
		"⇧↑/↓":     previewScrollProbe(shiftDown, shiftUp, previewWhole),
		"^↑/↓":     previewScrollProbe(ctrlDown, ctrlUp, previewWhole),
		"Home/End": previewScrollProbe(keyEnd, keyHome, previewWhole),
		"↑↓": {press: keyDown, honour: func(t *testing.T) bool {
			m, _ := pressKeys(scrolledUpGuardModel(t, previewWhole), keyDown)
			stepped := m.preview.session
			m, _ = pressKeys(m, keyUp)
			return stepped == "bravo" && m.preview.session == "alpha"
		}},
		"⏎": {press: keyEnter, honour: func(t *testing.T) bool {
			m, cmd := pressKeys(scrolledUpGuardModel(t, previewWhole), keyEnter)
			return quits(cmd) && m.selected == "alpha"
		}},
		"z": {press: keyRune('z'), honour: func(t *testing.T) bool {
			m := scrolledUpGuardModel(t, previewWhole)
			snoozer := &snoozerStub{}
			m.sessionSnoozer = snoozer
			pressKeys(m, keyRune('z'))
			return len(snoozer.asked) == 1
		}},
		"␣": {press: keySpaceMsg(), honour: func(t *testing.T) bool {
			m, cmd := pressKeys(scrolledUpGuardModel(t, previewWhole), keySpaceMsg())
			return !previewing(m) && cmd == nil
		}},
		"esc": {press: keyEsc, honour: func(t *testing.T) bool {
			m, cmd := pressKeys(scrolledUpGuardModel(t, previewWhole), keyEsc)
			return !previewing(m) && cmd == nil
		}},
	}

	assertDescriptorDispatchParity(t, "preview", Model{}.previewKeymap(), probes)
}

// previewScrollProbe is of a pair of keys that move the preview: down moves its
// lines up out of view, and up brings them back.
func previewScrollProbe(down, up tea.KeyPressMsg, form previewForm) dispatchProbe {
	return dispatchProbe{press: down, honour: func(t *testing.T) bool {
		m := scrolledUpGuardModel(t, form)
		from := previewTop(m)
		m = pressSession(t, m, down)
		moved := previewTop(m)
		return moved > from && previewTop(pressSession(t, m, up)) < moved
	}}
}

// scrolledUpGuardModel previews alpha, of a long history, in form, scrolled up
// off its foot.
func scrolledUpGuardModel(t *testing.T, form previewForm) Model {
	t.Helper()
	width := besideWidth - 1
	if form == previewBeside {
		width = besideWidth
	}
	sessions := stepSessions("alpha", "bravo", "charlie")
	m := modelWithSeams(t, sessions, historyFor(t, numbered(1, 200), sessions))
	m = asModel(t, dropCmd(m.Update(tea.WindowSizeMsg{Width: width, Height: 30})))
	m = openPreviewOn(t, m)
	if m.previewForm() != form {
		t.Fatalf("fixture: the preview is in form %d, want %d", m.previewForm(), form)
	}
	m, _ = pressKeys(stepPreview(t, m, ctrlUp), ctrlUp, ctrlUp)
	return m
}

func sessionsGuardModel(t *testing.T) Model {
	t.Helper()
	return NewModelWithSessions([]Session{
		{Name: "alpha"},
		{Name: "bravo"},
		{Name: "charlie"},
	})
}

// groupedGuardModel shows two sessions by group, the cursor on the heading of
// alpha's.
func groupedGuardModel(t *testing.T) Model {
	t.Helper()
	const folder = "/code/acme"
	m := listModel(t, prefs.ModeByGroup, 100, 30, []Session{{Name: "alpha", Project: folder}, {Name: "bravo"}}, project.Catalog{
		Projects: []project.Project{{Path: folder, Name: "acme", Group: "work"}},
		Groups:   []project.Group{{Name: "work"}},
	})
	m.groupHider, m.projectStore = &groupHiderStub{}, stubProjectStore{}
	m.projectEditor, m.aliasEditor = &stubProjectEditor{}, &stubAliasEditor{}
	m.sessionList.moveTo(lineID{lineGroup, "work"})
	return m
}

func themeGuardModel(t *testing.T, m Model) Model {
	t.Helper()
	if m.colourless {
		t.Fatal("the guard seed must not be colourless — that would block t and the probe would assert a refusal")
	}
	m.themeState.source = newEntryThemeSource(t, false)
	return m
}

func TestKeymapDispatchGuard_ThemeKeyProbe(t *testing.T) {
	press := tea.KeyPressMsg{Code: 't', Text: "t"}

	t.Run("sessions", func(t *testing.T) {
		unwired := pressSession(t, sessionsGuardModel(t), press)
		if unwired.themePanel.open {
			t.Fatal("precondition: an unwired seam must leave t a silent no-op")
		}
		if wired := pressSession(t, themeGuardModel(t, sessionsGuardModel(t)), press); !wired.themePanel.open {
			t.Error("t did not open the panel against a faked theme source — the guard's probe would be vacuous")
		}
	})

	t.Run("projects", func(t *testing.T) {
		unwired, _ := pressProject(t, projectsDispatchModel(t), press)
		if unwired.themePanel.open {
			t.Fatal("precondition: an unwired seam must leave t a silent no-op")
		}
		wired, _ := pressProject(t, themeGuardModel(t, projectsDispatchModel(t)), press)
		if !wired.themePanel.open {
			t.Error("t did not open the panel against a faked theme source — the guard's probe would be vacuous")
		}
	})
}

type sessionsGuardCreator struct{}

func (sessionsGuardCreator) CreateFromDir(string, []string) (string, error) { return "new", nil }

func isQuitCmd(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}
