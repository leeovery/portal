package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
)

// runningPicker drives a picker as the program does: a key's command runs once
// settle is called, so keys can come before the answer to the one before, and
// what a command answers is delivered whatever is then on screen.
type runningPicker struct {
	Model

	sessions []Session
	projects []project.Project
	owed     []tea.Cmd
}

func (p *runningPicker) ListSessions() ([]Session, error) { return slices.Clone(p.sessions), nil }

func (p *runningPicker) KillSession(name string) error {
	p.sessions = slices.DeleteFunc(p.sessions, func(s Session) bool { return s.Name == name })
	return nil
}

func (p *runningPicker) SetLabel(name, label string) error {
	for i := range p.sessions {
		if p.sessions[i].Name == name {
			p.sessions[i].Label = label
		}
	}
	return nil
}

func (p *runningPicker) List() ([]project.Project, error)       { return slices.Clone(p.projects), nil }
func (p *runningPicker) CleanStale() ([]project.Project, error) { return nil, nil }
func (p *runningPicker) Remove(path, _ string) error {
	p.projects = slices.DeleteFunc(p.projects, func(q project.Project) bool { return q.Path == path })
	return nil
}

func (p *runningPicker) send(msg tea.Msg) {
	updated, cmd := p.Update(msg)
	p.Model = updated.(Model)
	p.owed = append(p.owed, cmd)
}

func (p *runningPicker) press(keys ...tea.KeyPressMsg) {
	for _, key := range keys {
		p.send(key)
	}
}

func (p *runningPicker) settle() {
	for len(p.owed) > 0 {
		cmd := p.owed[0]
		p.owed = p.owed[1:]
		if cmd == nil {
			continue
		}
		switch msg := cmd().(type) {
		case nil:
		case tea.BatchMsg:
			p.owed = append(slices.Clone([]tea.Cmd(msg)), p.owed...)
		default:
			p.send(msg)
		}
	}
}

func (p *runningPicker) cursorOn() string {
	si, _ := p.selectedSessionItem()
	return si.Session.Name
}

func (p *runningPicker) moveTo(t *testing.T, name string) {
	t.Helper()
	for range p.sessionList.VisibleItems() {
		if p.cursorOn() == name {
			return
		}
		p.press(tea.KeyPressMsg{Code: tea.KeyDown})
	}
	if p.cursorOn() != name {
		t.Fatalf("no row to move to for %q", name)
	}
}

func (p *runningPicker) filter(text string) {
	p.press(keyRune('/'))
	for _, r := range text {
		p.press(keyRune(r))
	}
	p.settle()
	p.press(keyEnter)
	p.settle()
}

// running opens a picker on sessions in mode, at 60x30, whose lists page, and
// runs test on it once it has settled.
func running(t *testing.T, mode prefs.SessionListMode, sessions []Session, projects []project.Project, test func(t *testing.T, p *runningPicker)) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		p := &runningPicker{sessions: sessions, projects: projects}
		p.Model = Build(Deps{
			Lister: p, Killer: p, Labeller: p, ProjectStore: p, History: backendtest.New(), Home: "/home/user",
			InitialMode: mode, DirKey: func(dir string) string { return dir },
		})
		p.send(tea.BackgroundColorMsg{})
		p.send(tea.WindowSizeMsg{Width: 60, Height: 30})
		p.owed = append(p.owed, p.fetchSessionsCmd(), p.loadProjects())
		p.settle()
		test(t, p)
	})
}

func logins(n int) []Session {
	sessions := make([]Session, n)
	for i := range sessions {
		sessions[i] = Session{Name: fmt.Sprintf("login-%02d", i), Dir: "/code/app"}
	}
	return sessions
}

var (
	killKeys = []tea.KeyPressMsg{keyRune('k'), keyRune('y')}
	spaceKey = tea.KeyPressMsg{Code: tea.KeySpace}
)

func TestRelist_KillingTheLastRowHighlightsTheOneBefore(t *testing.T) {
	for name, mode := range map[string]prefs.SessionListMode{"flat": prefs.ModeFlat, "grouped": prefs.ModeByProject} {
		t.Run(name, func(t *testing.T) {
			running(t, mode, logins(5), nil, func(t *testing.T, p *runningPicker) {
				p.moveTo(t, "login-04")
				p.press(killKeys...)
				p.settle()
				if got := p.cursorOn(); got != "login-03" {
					t.Errorf("the cursor is on %q, want login-03, the last row left", got)
				}
			})
		})
	}
}

func TestRelist_DeletingTheLastProjectHighlightsTheOneBefore(t *testing.T) {
	projects := []project.Project{{Path: "/code/api", Name: "api"}, {Path: "/code/web", Name: "web"}}
	running(t, prefs.ModeFlat, nil, projects, func(t *testing.T, p *runningPicker) {
		p.press(tea.KeyPressMsg{Code: tea.KeyDown}, keyRune('d'), keyRune('y'))
		p.settle()
		if got := p.heldProject(); got != "/code/api" {
			t.Errorf("the cursor is on %q, want the project left", got)
		}
	})
}

func TestRelist_UnderAFilterPastTheFirstPage(t *testing.T) {
	t.Run("a preview comes back to the session it showed", func(t *testing.T) {
		running(t, prefs.ModeFlat, logins(40), nil, func(t *testing.T, p *runningPicker) {
			p.filter("login")
			p.moveTo(t, "login-35")
			p.press(spaceKey)
			p.settle()
			p.press(tea.KeyPressMsg{Code: tea.KeyEscape})
			p.settle()
			if got := p.cursorOn(); got != "login-35" {
				t.Errorf("the cursor is on %q, want login-35", got)
			}
		})
	})

	t.Run("a kill leaves the cursor on the row that took the killed one's place", func(t *testing.T) {
		running(t, prefs.ModeFlat, logins(40), nil, func(t *testing.T, p *runningPicker) {
			p.filter("login")
			p.moveTo(t, "login-35")
			p.press(killKeys...)
			p.settle()
			if got := p.cursorOn(); got != "login-36" {
				t.Errorf("the cursor is on %q, want login-36", got)
			}
		})
	})
}

func TestRelist_AFilterKeepsItsMatchesWhateverIsOnScreen(t *testing.T) {
	for name, next := range map[string]tea.KeyPressMsg{"a second kill prompt": keyRune('k'), "the preview": spaceKey, "the Projects page": keyRune('x')} {
		t.Run(name, func(t *testing.T) {
			running(t, prefs.ModeFlat, append(logins(12), Session{Name: "other"}), nil, func(t *testing.T, p *runningPicker) {
				p.filter("login")
				p.press(killKeys...)
				p.press(next)
				p.settle()
				if got := visibleSessionNames(p.Model); len(got) != 11 || slices.Contains(got, "other") {
					t.Errorf("rows %q, want the 11 login sessions left", got)
				}
			})
		})
	}

	t.Run("matches of a key typed before the re-list bring back no row it dropped", func(t *testing.T) {
		running(t, prefs.ModeFlat, logins(3), nil, func(t *testing.T, p *runningPicker) {
			p.press(keyRune('/'), keyRune('l'))
			p.sessions = p.sessions[1:]
			p.send(p.fetchSessionsCmd()())
			p.settle()
			if got := visibleSessionNames(p.Model); !slices.Equal(got, []string{"login-01", "login-02"}) {
				t.Errorf("rows %q, want the two still listed", got)
			}
		})
	})
}

func TestRelist_ARenameKeepsTheCursorOnTheSession(t *testing.T) {
	running(t, prefs.ModeFlat, []Session{{Name: "alpha"}, {Name: "bravo"}, {Name: "carol"}, {Name: "delta"}}, nil, func(t *testing.T, p *runningPicker) {
		p.moveTo(t, "bravo")
		was := p.sessionList.Index()
		p.press(keyRune('r'), tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}, keyRune('z'), keyEnter)
		p.settle()
		if got := p.cursorOn(); got != "bravo" || p.sessionList.Index() == was {
			t.Errorf("the cursor is on %q at row %d, want bravo where its new label puts it", got, p.sessionList.Index())
		}
	})
}

func TestRelist_ASessionWithSeveralTagsKeepsTheRowTheCursorWasOn(t *testing.T) {
	sessions := []Session{{Name: "login", Dir: "/code/app"}, {Name: "other", Dir: "/code/web"}}
	projects := []project.Project{
		{Path: "/code/app", Name: "app", Tags: []string{"api", "work"}},
		{Path: "/code/web", Name: "web", Tags: []string{"api", "work"}},
	}
	running(t, prefs.ModeByTag, sessions, projects, func(t *testing.T, p *runningPicker) {
		down := tea.KeyPressMsg{Code: tea.KeyDown}
		p.press(down, down)
		si, _ := p.selectedSessionItem()
		if si.Session.Name != "login" || si.GroupKey != "work" {
			t.Fatalf("setup: the cursor is on %q under %q, want login's second row", si.Session.Name, si.GroupKey)
		}
		p.owed = append(p.owed, p.fetchSessionsCmd())
		p.settle()
		if si, _ := p.selectedSessionItem(); si.Session.Name != "login" || si.GroupKey != "work" {
			t.Errorf("the cursor is on %q under %q, want it left on login's second row", si.Session.Name, si.GroupKey)
		}
	})
}

// Both a warm start grouping before the projects are in and a cold one listing
// before the restore show rows the user never saw settle.
func TestRelist_TheOpeningCursorIsTheFirstRow(t *testing.T) {
	t.Run("whatever the projects' arrival puts there", func(t *testing.T) {
		p := &runningPicker{}
		p.Model = Build(Deps{Lister: p, ProjectStore: p, InitialMode: prefs.ModeByProject, DirKey: func(dir string) string { return dir }})
		p.send(tea.WindowSizeMsg{Width: 60, Height: 30})
		p.send(SessionsMsg{Sessions: []Session{{Name: "alpha", Dir: "/code/web"}, {Name: "bravo", Dir: "/code/api"}}})
		p.send(ProjectsLoadedMsg{Projects: []project.Project{{Path: "/code/api", Name: "api"}, {Path: "/code/web", Name: "web"}}})
		if got := p.cursorOn(); got != "bravo" {
			t.Errorf("the cursor opens on %q, want bravo, first under the first project", got)
		}
	})

	t.Run("but a kill prompt opened on its session keeps the cursor there", func(t *testing.T) {
		p := &runningPicker{}
		p.Model = Build(Deps{Lister: p, AskedKiller: p, ProjectStore: p, KillAsk: "alpha", InitialMode: prefs.ModeByProject, DirKey: func(dir string) string { return dir }})
		p.send(SessionsMsg{Sessions: []Session{{Name: "alpha", Dir: "/code/web"}, {Name: "bravo", Dir: "/code/api"}}})
		p.send(ProjectsLoadedMsg{Projects: []project.Project{{Path: "/code/api", Name: "api"}, {Path: "/code/web", Name: "web"}}})
		if got := p.cursorOn(); p.modal != modalKillConfirm || got != "alpha" {
			t.Errorf("modal %v, the cursor on %q; want the prompt with the cursor on alpha", p.modal, got)
		}
	})

	t.Run("whatever the restore puts there", func(t *testing.T) {
		m, _ := transitionWithWarnings(coldTUIModel(t, nil), nil)
		p := &runningPicker{Model: m.(Model)}
		p.send(SessionsMsg{Sessions: []Session{{Name: "bravo"}}})
		p.send(SessionsMsg{Sessions: []Session{{Name: "alpha"}, {Name: "bravo"}}, afterRestore: true})
		if got := p.cursorOn(); got != "alpha" {
			t.Errorf("the cursor opens on %q, want alpha, the first row", got)
		}
	})
}

func TestNoMatches_TheKeysTypeWhereverItIsReached(t *testing.T) {
	sessions := []Session{{Name: "alpha"}, {Name: "bravo"}}
	open := func(deps Deps) func(t *testing.T) Model {
		return func(t *testing.T) Model {
			deps.Lister, deps.ProjectStore, deps.Creator = fakeLister{}, stubProjectStore{}, stubCreator{}
			return ingestLanding(t, Build(deps), sessions, nil)
		}
	}
	for name, reach := range map[string]func(t *testing.T) Model{
		"x /typo":   open(Deps{Search: &SearchForm{Term: "alphq"}}),
		"x -f typo": open(Deps{InitialFilter: "alphq"}),
	} {
		t.Run(name, func(t *testing.T) {
			m := reach(t)
			if !m.sessionListNoMatches() {
				t.Fatal("setup: something matches")
			}
			for _, r := range "nq" {
				var cmd tea.Cmd
				m, cmd = pressKeys(m, keyRune(r))
				if m.modal != modalNone || quits(cmd) || m.activePage != PageSessions {
					t.Fatalf("%q ran a command, want it typed", r)
				}
			}
			if got := m.sessionList.FilterValue(); got != "alphqnq" {
				t.Errorf("the filter reads %q, want the keys typed into it", got)
			}
			backspace := tea.KeyPressMsg{Code: tea.KeyBackspace}
			m, _ = pressKeys(m, backspace, backspace, backspace)
			if got := visibleSessionNames(m); !slices.Equal(got, []string{"alpha"}) {
				t.Errorf("rows after ⌫ %q, want the search widened to alpha", got)
			}
		})
	}

	t.Run("a search that matches still lands on its first match, its keys running", func(t *testing.T) {
		m := open(Deps{Search: &SearchForm{Term: "alph"}})(t)
		if got := m.sessionList.FilterState(); got != list.FilterApplied {
			t.Errorf("filter state = %v, want it applied", got)
		}
	})

	t.Run("a kill of the last match", func(t *testing.T) {
		running(t, prefs.ModeFlat, slices.Clone(sessions), nil, func(t *testing.T, p *runningPicker) {
			p.filter("alpha")
			p.press(killKeys...)
			p.settle()
			p.press(keyRune('x'))
			if view := ansi.Strip(p.View().Content); !strings.Contains(view, `No sessions match "alphax"`) {
				t.Errorf("want x typed into the filter:\n%s", view)
			}
		})
	})
}
