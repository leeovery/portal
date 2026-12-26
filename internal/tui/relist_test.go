package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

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

func (p *runningPicker) Load() (project.Catalog, error) {
	return project.Catalog{Projects: slices.Clone(p.projects)}, nil
}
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

// settle runs all that is owed, then lets the list stand a moment.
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
	time.Sleep(moveSettle)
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
	p.press(keyTab)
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
	for name, mode := range map[string]prefs.SessionListMode{"by state": prefs.ModeByState, "by group": prefs.ModeByGroup} {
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
	running(t, prefs.ModeByState, nil, projects, func(t *testing.T, p *runningPicker) {
		p.press(tea.KeyPressMsg{Code: tea.KeyDown}, keyRune('d'), keyRune('y'))
		p.settle()
		if pi := projectAt(p.projectList); pi.Project.Path != "/code/api" {
			t.Errorf("the cursor is on %q, want the project left", pi.Project.Path)
		}
	})
}

func TestRelist_UnderAFilterPastTheFirstPage(t *testing.T) {
	t.Run("a preview comes back to the session it showed", func(t *testing.T) {
		running(t, prefs.ModeByState, logins(40), nil, func(t *testing.T, p *runningPicker) {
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
		running(t, prefs.ModeByState, logins(40), nil, func(t *testing.T, p *runningPicker) {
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
			running(t, prefs.ModeByState, append(logins(12), Session{Name: "other"}), nil, func(t *testing.T, p *runningPicker) {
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
		running(t, prefs.ModeByState, logins(3), nil, func(t *testing.T, p *runningPicker) {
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
	running(t, prefs.ModeByState, []Session{{Name: "alpha"}, {Name: "bravo"}, {Name: "carol"}, {Name: "delta"}}, nil, func(t *testing.T, p *runningPicker) {
		p.moveTo(t, "bravo")
		was := p.sessionList.Index()
		p.press(keyRune('r'), tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}, keyRune('z'), keyEnter)
		p.settle()
		if got := p.cursorOn(); got != "bravo" || p.sessionList.Index() == was {
			t.Errorf("the cursor is on %q at row %d, want bravo where its new label puts it", got, p.sessionList.Index())
		}
	})
}

// A start grouping before the projects are in shows rows the user never saw
// settle.
func TestRelist_TheOpeningCursorIsTheFirstRow(t *testing.T) {
	t.Run("whatever the projects' arrival puts there", func(t *testing.T) {
		p := &runningPicker{}
		p.Model = Build(Deps{Lister: p, ProjectStore: p, InitialMode: prefs.ModeByGroup, DirKey: func(dir string) string { return dir }})
		p.send(tea.WindowSizeMsg{Width: 60, Height: 30})
		p.send(SessionsMsg{Sessions: []Session{{Name: "alpha", Dir: "/code/web"}, {Name: "bravo", Dir: "/code/api"}}})
		p.send(ProjectsLoadedMsg{Projects: []project.Project{{Path: "/code/api", Name: "api", Group: "api"}, {Path: "/code/web", Name: "web", Group: "web"}}})
		if got := p.cursorOn(); got != "bravo" {
			t.Errorf("the cursor opens on %q, want bravo, first under the first group", got)
		}
	})

	t.Run("but a kill prompt opened on its session keeps the cursor there", func(t *testing.T) {
		p := &runningPicker{}
		p.Model = Build(Deps{Lister: p, AskedKiller: p, ProjectStore: p, KillAsk: "alpha", InitialMode: prefs.ModeByGroup, DirKey: func(dir string) string { return dir }})
		p.send(SessionsMsg{Sessions: []Session{{Name: "alpha", Dir: "/code/web"}, {Name: "bravo", Dir: "/code/api"}}})
		p.send(ProjectsLoadedMsg{Projects: []project.Project{{Path: "/code/api", Name: "api", Group: "api"}, {Path: "/code/web", Name: "web", Group: "web"}}})
		if got := p.cursorOn(); p.modal != modalKillConfirm || got != "alpha" {
			t.Errorf("modal %v, the cursor on %q; want the prompt with the cursor on alpha", p.modal, got)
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
		running(t, prefs.ModeByState, slices.Clone(sessions), nil, func(t *testing.T, p *runningPicker) {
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

// groupedWorld is one session to a project, every project in one group.
func groupedWorld(names ...string) ([]Session, []project.Project) {
	var sessions []Session
	var projects []project.Project
	for _, name := range names {
		sessions = append(sessions, Session{Name: name, Dir: "/code/" + name})
		projects = append(projects, project.Project{Path: "/code/" + name, Name: name, Group: "api"})
	}
	return sessions, projects
}

var allModes = map[string]prefs.SessionListMode{"by state": prefs.ModeByState, "by group": prefs.ModeByGroup, "most recent": prefs.ModeMostRecent}

func (p *runningPicker) relisted(sessions []Session) {
	p.sessions = sessions
	p.owed = append(p.owed, p.fetchSessionsCmd())
	p.settle()
}

// A letter typed goes to the first match, whatever came before it, and a match
// that comes above it by itself moves the cursor off nothing.
func TestFilter_TypingPutsTheCursorOnTheFirstMatch(t *testing.T) {
	all, projects := groupedWorld("app", "beta", "login", "logout")
	later := all[1:]
	backspace := tea.KeyPressMsg{Code: tea.KeyBackspace}

	for mode, m := range allModes {
		for name, tt := range map[string]struct {
			listed []Session
			run    func(p *runningPicker)
			want   string
		}{
			"many matches": {all, func(p *runningPicker) {
				p.press(keyRune('/'), keyRune('l'), keyRune('o'))
			}, "login"},
			"one match": {all, func(p *runningPicker) {
				p.press(keyRune('/'), keyRune('b'), keyRune('e'))
			}, "beta"},
			"from a row further down": {all, func(p *runningPicker) {
				down := tea.KeyPressMsg{Code: tea.KeyDown}
				p.press(down, down, down, keyRune('/'), keyRune('l'))
			}, "login"},
			"a listing before the first letter": {later, func(p *runningPicker) {
				p.press(keyRune('/'))
				p.relisted(all)
				p.press(keyRune('a'), keyRune('p'))
			}, "app"},
			"a listing before the first letter, one match": {later, func(p *runningPicker) {
				p.press(keyRune('/'))
				p.relisted(all)
				p.press(keyRune('b'))
			}, "beta"},
			"a listing mid-word": {later[2:], func(p *runningPicker) {
				p.press(keyRune('/'), keyRune('l'))
				p.relisted(all)
			}, "logout"},
			"a listing mid-word, then more of it": {later[2:], func(p *runningPicker) {
				p.press(keyRune('/'), keyRune('l'))
				p.relisted(all)
				p.press(keyRune('o'))
			}, "login"},
			"a listing after ⌫ brings rows back": {all[3:], func(p *runningPicker) {
				p.press(keyRune('/'), keyRune('l'), keyRune('z'))
				p.press(backspace)
				p.relisted(all)
			}, "logout"},
		} {
			t.Run(mode+"/"+name, func(t *testing.T) {
				running(t, m, tt.listed, projects, func(t *testing.T, p *runningPicker) {
					tt.run(p)
					p.settle()
					if got := p.cursorOn(); got != tt.want {
						t.Errorf("the cursor is on %q of %q, want %q", got, visibleSessionNames(p.Model), tt.want)
					}
					p.press(keyEnter)
					if p.selected != tt.want {
						t.Errorf("⏎ opened %q, want %q, the match under the cursor", p.selected, tt.want)
					}
				})
			})
		}
	}
}

func TestFilter_ASearchLandsOnTheFirstMatchAndTypingKeepsToIt(t *testing.T) {
	all, projects := groupedWorld("app", "beta", "login", "logout")
	for mode, m := range allModes {
		for name, tt := range map[string]struct {
			term string
			keys []tea.KeyPressMsg
			want string
		}{
			"x /log":                               {"log", nil, "login"},
			"x /beta, one match":                   {"beta", nil, "beta"},
			"x /, then a letter":                   {"", []tea.KeyPressMsg{keyRune('l')}, "login"},
			"x /, then a letter with one match":    {"", []tea.KeyPressMsg{keyRune('b')}, "beta"},
			"x /logoz, widened by ⌫ to the others": {"logoz", []tea.KeyPressMsg{{Code: tea.KeyBackspace}, {Code: tea.KeyBackspace}}, "login"},
		} {
			t.Run(mode+"/"+name, func(t *testing.T) {
				picker := Build(Deps{Lister: fakeLister{}, ProjectStore: stubProjectStore{}, InitialMode: m, Search: &SearchForm{Term: tt.term}, DirKey: func(dir string) string { return dir }})
				picker = ingestLanding(t, resizedTo(t, picker, 60, 30), all, projects)
				picker.now = func() time.Time { return time.Now().Add(moveSettle) }
				picker, _ = pressKeys(picker, tt.keys...)
				if si, _ := picker.selectedSessionItem(); si.Session.Name != tt.want || picker.sessionList.Index() != 0 {
					t.Errorf("the cursor is on %q at row %d, want %q, the first match", si.Session.Name, picker.sessionList.Index(), tt.want)
				}
				if picker, _ = pressKeys(picker, keyEnter); picker.selected != tt.want {
					t.Errorf("⏎ opened %q, want %q", picker.selected, tt.want)
				}
			})
		}
	}
}

func TestFilter_TypingPutsTheProjectsCursorOnTheFirstMatch(t *testing.T) {
	_, all := groupedWorld("app", "beta", "login", "logout")
	running(t, prefs.ModeByState, nil, all[3:], func(t *testing.T, p *runningPicker) {
		p.press(keyRune('x'), keyRune('/'), keyRune('l'))
		p.projects = all
		p.owed = append(p.owed, p.loadProjects())
		p.settle()
		p.press(keyEnter)
		if pi := projectAt(p.projectList); pi.Project.Name != "login" {
			t.Errorf("the cursor is on %q, want login, the first match", pi.Project.Name)
		}
	})
}

func TestFilter_EscOnAnAppliedFilterKeepsTheCursorOnItsRow(t *testing.T) {
	names := []string{"api", "app", "beta", "login", "logout"}
	sessions, projects := groupedWorld(names...)
	for mode, m := range allModes {
		t.Run(mode, func(t *testing.T) {
			running(t, m, sessions, projects, func(t *testing.T, p *runningPicker) {
				p.filter("log")
				p.press(tea.KeyPressMsg{Code: tea.KeyDown})
				was, _ := p.selectedSessionItem()
				p.press(keyEsc)
				now, _ := p.selectedSessionItem()
				if p.sessionList.FilterState() == list.FilterApplied || now.Session.Name != was.Session.Name || now.Place != was.Place {
					t.Errorf("the cursor is on %q, want it kept on %q", now.Session.Name, was.Session.Name)
				}
			})
		})
	}

	t.Run("projects", func(t *testing.T) {
		running(t, prefs.ModeByState, nil, projects, func(t *testing.T, p *runningPicker) {
			p.press(keyRune('x'))
			p.filter("log")
			p.press(tea.KeyPressMsg{Code: tea.KeyDown}, keyEsc)
			if pi := projectAt(p.projectList); pi.Project.Name != "logout" {
				t.Errorf("the cursor is on %q, want it kept on logout", pi.Project.Name)
			}
		})
	})
}

func TestRelist_AKillByGroupTakesTheNextSession(t *testing.T) {
	names := []string{"alpha", "bravo", "carol", "delta"}
	sessions, projects := groupedWorld(names...)
	for killed, want := range map[string]string{"alpha": "bravo", "bravo": "carol", "delta": "carol"} {
		t.Run(killed, func(t *testing.T) {
			running(t, prefs.ModeByGroup, slices.Clone(sessions), projects, func(t *testing.T, p *runningPicker) {
				p.sessionList.moveTo(lineID{lineSession, killed})
				p.press(killKeys...)
				p.settle()
				if si, _ := p.selectedSessionItem(); si.Session.Name != want {
					t.Errorf("the cursor is on %q, want %q", si.Session.Name, want)
				}
			})
		})
	}
}

// The restore's listing puts alpha above bravo, which the user is previewing,
// or has just previewed.
func TestRelist_ASessionPreviewedBeforeTheRestoreListsKeepsTheCursor(t *testing.T) {
	opened := func(t *testing.T) *runningPicker {
		t.Helper()
		p := &runningPicker{sessions: []Session{{Name: "alpha"}, {Name: "bravo"}}}
		p.Model = New(p, WithBootstrapping(func() tea.Msg { return nil }), WithProjectStore(p), WithHistory(backendtest.New()))
		p.send(tea.WindowSizeMsg{Width: 80, Height: 24})
		p.send(SessionsMsg{Sessions: []Session{{Name: "bravo"}}})
		p.send(ProjectsLoadedMsg{})
		p.send(LoadingMinElapsedMsg{})
		p.send(BootstrapCompleteMsg{})
		p.owed = nil
		if p.press(spaceKey); !previewing(p.Model) {
			t.Fatal("setup: the preview didn't open")
		}
		p.owed = nil
		return p
	}
	restored := func(p *runningPicker) {
		p.send(SessionsMsg{Sessions: p.sessions, afterRestore: true})
		p.owed = nil
	}

	t.Run("listed while the preview is open, which stays so", func(t *testing.T) {
		p := opened(t)
		restored(p)
		if !previewing(p.Model) || p.preview.session != "bravo" {
			t.Errorf("previewing %q, want the preview of bravo still open", p.preview.session)
		}
		p.press(tea.KeyPressMsg{Code: tea.KeyEscape})
		p.settle()
		if got := p.cursorOn(); previewing(p.Model) || got != "bravo" {
			t.Errorf("the cursor is on %q, want it kept on bravo and the preview closed", got)
		}
	})

	t.Run("listed after the preview closed", func(t *testing.T) {
		p := opened(t)
		p.press(tea.KeyPressMsg{Code: tea.KeyEscape})
		p.owed = nil
		restored(p)
		if got := p.cursorOn(); got != "bravo" {
			t.Errorf("the cursor is on %q, want it kept on bravo", got)
		}
	})
}

// projectAt is the project under l's cursor, zero for none.
func projectAt(l list.Model) ProjectItem {
	pi, _ := l.SelectedItem().(ProjectItem)
	return pi
}
