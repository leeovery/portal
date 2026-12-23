package tui

import (
	"slices"
	"testing"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
)

// opening is a picker on screen with the last thing it settles by still to
// come: shown is the session on its first row, which settling moves down one.
type opening struct {
	open   func(t *testing.T, deps Deps) *runningPicker
	settle func(p *runningPicker)
	shown  string
}

var (
	bothSessions = []Session{{Name: "alpha", Dir: "/code/web"}, {Name: "bravo", Dir: "/code/api"}}
	bothProjects = []project.Project{{Path: "/code/api", Name: "api"}, {Path: "/code/web", Name: "web"}}
)

func openedWith(deps Deps, cold bool) *runningPicker {
	p := &runningPicker{sessions: slices.Clone(bothSessions), projects: slices.Clone(bothProjects)}
	deps.Lister, deps.Killer, deps.Labeller, deps.ProjectStore = p, p, p, p
	deps.History, deps.DirKey = backendtest.New(), func(dir string) string { return dir }
	if cold {
		deps.ProgressReceiver = idleBootstrap
	}
	p.Model = Build(deps)
	p.send(tea.WindowSizeMsg{Width: 100, Height: 30})
	return p
}

func (p *runningPicker) dismissLoading() {
	p.send(LoadingMinElapsedMsg{})
	p.send(BootstrapCompleteMsg{})
	p.owed = nil
}

func notAnswering(sessions ...Session) []Session {
	stalled := slices.Clone(sessions)
	for i := range stalled {
		stalled[i].NotAnswering = true
	}
	return stalled
}

// openings are the starts whose rows show before the picker settles.
var openings = map[string]opening{
	"warm, the projects last": {
		open: func(t *testing.T, deps Deps) *runningPicker {
			deps.InitialMode = prefs.ModeByProject
			p := openedWith(deps, false)
			p.send(SessionsMsg{Sessions: notAnswering(bothSessions...)})
			return p
		},
		settle: func(p *runningPicker) { p.send(ProjectsLoadedMsg{Projects: bothProjects}) },
		shown:  "alpha",
	},
	"cold, the restore's listing last": {
		open: func(t *testing.T, deps Deps) *runningPicker {
			p := openedWith(deps, true)
			p.send(SessionsMsg{Sessions: notAnswering(bothSessions[1])})
			p.send(ProjectsLoadedMsg{Projects: bothProjects})
			p.dismissLoading()
			return p
		},
		settle: func(p *runningPicker) { p.send(SessionsMsg{Sessions: bothSessions, afterRestore: true}) },
		shown:  "bravo",
	},
}

// projectsUp are the starts whose projects are in before the listing.
var projectsUp = map[string]opening{
	"cold": openings["cold, the restore's listing last"],
	"warm": {
		open: func(t *testing.T, deps Deps) *runningPicker {
			p := openedWith(deps, false)
			p.send(ProjectsLoadedMsg{Projects: bothProjects})
			return p
		},
		settle: func(p *runningPicker) { p.send(SessionsMsg{Sessions: bothSessions}) },
	},
}

func TestSettling_LeavesAPickerTheUserHasBegunOnItsSession(t *testing.T) {
	down, up := tea.KeyPressMsg{Code: tea.KeyDown}, tea.KeyPressMsg{Code: tea.KeyUp}
	for start, o := range openings {
		t.Run(start+"/nothing done, the cursor is on the first row", func(t *testing.T) {
			p := o.open(t, Deps{})
			o.settle(p)
			if got := p.cursorOn(); got == o.shown || got == "" {
				t.Errorf("the cursor is on %q, want whatever now comes first", got)
			}
		})

		for act, do := range map[string]func(t *testing.T, p *runningPicker){
			"a tap refused, the session not answering": func(t *testing.T, p *runningPicker) {
				p.Model, _ = tapAt(t, p.Model, screenRowOf(t, p.Model, o.shown))
				if p.flashText == "" || p.Selected() != "" {
					t.Fatalf("setup: flash %q, selected %q; want the tap refused", p.flashText, p.Selected())
				}
			},
			"Enter refused":        func(t *testing.T, p *runningPicker) { p.press(keyEnter) },
			"help opened and shut": func(t *testing.T, p *runningPicker) { p.press(keyRune('?'), keyEsc) },
			"a mark":               func(t *testing.T, p *runningPicker) { p.press(keyRune('m')) },
			"to Projects and back": func(t *testing.T, p *runningPicker) { p.press(keyRune('x'), keyRune('x')) },
		} {
			t.Run(start+"/"+act, func(t *testing.T) {
				p := o.open(t, Deps{})
				do(t, p)
				o.settle(p)
				if got := p.cursorOn(); got != o.shown || p.activePage != PageSessions {
					t.Errorf("on page %v, the cursor on %q; want it kept on %q", p.activePage, got, o.shown)
				}
			})
		}
	}

	t.Run("an arrow away and back", func(t *testing.T) {
		o := openings["warm, the projects last"]
		p := o.open(t, Deps{})
		p.press(down, up)
		o.settle(p)
		if got := p.cursorOn(); got != o.shown {
			t.Errorf("the cursor is on %q, want it kept on %q", got, o.shown)
		}
	})
}

func TestSettling_LeavesAPickerTheUserHasTakenToProjectsThere(t *testing.T) {
	for start, o := range projectsUp {
		t.Run(start+"/a filter being typed goes on taking the keys", func(t *testing.T) {
			p := o.open(t, Deps{})
			p.press(keyRune('x'), keyRune('/'), keyRune('w'))
			o.settle(p)
			p.press(keyRune('k'), keyRune('y'))
			p.settle()
			if p.activePage != PageProjects || p.projectList.FilterValue() != "wky" || len(p.sessions) != 2 {
				t.Errorf("on page %v, the filter reads %q, %d sessions left; want wky typed on Projects and no session killed", p.activePage, p.projectList.FilterValue(), len(p.sessions))
			}
		})

		t.Run(start+"/the cursor stays on its project", func(t *testing.T) {
			p := o.open(t, Deps{})
			p.press(keyRune('x'), tea.KeyPressMsg{Code: tea.KeyDown})
			o.settle(p)
			if pi, _ := p.selectedProjectItem(); p.activePage != PageProjects || pi.Project.Name != "web" {
				t.Errorf("on page %v, the cursor on %q; want web on Projects", p.activePage, pi.Project.Name)
			}
		})

		t.Run(start+"/a delete prompt stays up on its page", func(t *testing.T) {
			p := o.open(t, Deps{})
			p.press(keyRune('x'), keyRune('d'))
			o.settle(p)
			if p.activePage != PageProjects || p.modal != modalDeleteProject {
				t.Errorf("on page %v with modal %v, want the prompt still up on Projects", p.activePage, p.modal)
			}
		})
	}
}

func TestSettling_AKeyThatDoesNothingIsNoBeginning(t *testing.T) {
	p := openedWith(Deps{}, true)
	p.send(ProjectsLoadedMsg{Projects: bothProjects})
	p.press(keyEnter)
	p.dismissLoading()
	p.press(keyRune('z'), keyRune('k'), keyEnter)
	p.send(SessionsMsg{afterRestore: true})
	if p.activePage != PageProjects {
		t.Errorf("on page %v, want Projects: nothing is running and nothing was done", p.activePage)
	}
}

func TestSettling_WaitsForTheListingTakenAfterTheRestore(t *testing.T) {
	for name, early := range map[string][]Session{"some running": {{Name: "bravo"}}, "none running": nil} {
		for order, late := range map[string]bool{"before the restore's": false, "after it": true} {
			t.Run(name+", the first listing landing "+order, func(t *testing.T) {
				p := openedWith(Deps{}, true)
				p.sessions = early
				first := p.listBeforeRestore()()
				p.send(ProjectsLoadedMsg{Projects: bothProjects})
				p.dismissLoading()

				restored := SessionsMsg{Sessions: bothSessions, afterRestore: true}
				if late {
					p.send(restored)
					p.send(first)
				} else {
					p.send(first)
					if p.defaultPageEvaluated {
						t.Error("settled on the listing from before the restore")
					}
					p.send(restored)
				}

				if got := p.cursorOn(); p.activePage != PageSessions || got != "alpha" || len(p.sessionList.Items()) != 2 {
					t.Errorf("on page %v, the cursor on %q of %q; want alpha, first of both", p.activePage, got, visibleSessionNames(p.Model))
				}
			})
		}
	}

	t.Run("a first listing that fails late doesn't end the picker", func(t *testing.T) {
		p := openedWith(Deps{}, true)
		p.dismissLoading()
		p.send(SessionsMsg{Err: errDisk, beforeRestore: true})
		if p.ListError() != nil {
			t.Errorf("ended by %v, with the restore's listing on its way", p.ListError())
		}
	})
}

func TestSettling_ALaunchFilterGivesWayToTheUser(t *testing.T) {
	filters := map[string]func(term string) Deps{
		"-f":      func(term string) Deps { return Deps{InitialFilter: term} },
		"x /term": func(term string) Deps { return Deps{Search: &SearchForm{Term: term}} },
	}
	for start, o := range openings {
		for form, deps := range filters {
			t.Run(start+"/"+form+" narrows around the cursor's session", func(t *testing.T) {
				p := o.open(t, deps("a"))
				p.press(keyRune('?'), keyEsc)
				o.settle(p)
				if got := p.cursorOn(); got != o.shown || p.sessionList.FilterState() != list.FilterApplied {
					t.Errorf("the cursor on %q, filter %v; want %q kept under the filter", got, p.sessionList.FilterState(), o.shown)
				}
			})

			t.Run(start+"/"+form+" never hides the cursor's session", func(t *testing.T) {
				other := map[string]string{"alpha": "bravo", "bravo": "alpha"}[o.shown]
				p := o.open(t, deps(other))
				p.press(keyRune('?'), keyEsc)
				o.settle(p)
				if got := p.cursorOn(); got != o.shown || p.sessionList.IsFiltered() {
					t.Errorf("the cursor on %q, filter %v; want %q kept, unfiltered", got, p.sessionList.FilterState(), o.shown)
				}
			})

			t.Run(start+"/"+form+" leaves a filter being typed", func(t *testing.T) {
				p := o.open(t, deps("alpha"))
				p.press(keyRune('/'), keyRune('v'))
				o.settle(p)
				if got := p.sessionList.FilterValue(); got != "v" || !p.sessionList.SettingFilter() {
					t.Errorf("the filter reads %q, want v, still being typed", got)
				}
			})
		}
	}

	for start, o := range projectsUp {
		t.Run(start+"/-f lands on the sessions, not the Projects the user went to", func(t *testing.T) {
			p := o.open(t, Deps{InitialFilter: "a"})
			p.press(keyRune('x'))
			o.settle(p)
			if p.projectList.FilterState() != list.Unfiltered || p.sessionList.FilterValue() != "a" {
				t.Errorf("projects filtered by %q, sessions by %q; want the sessions' alone", p.projectList.FilterValue(), p.sessionList.FilterValue())
			}
		})
	}
}

func TestSettling_ATermlessSearchTypesFromTheStart(t *testing.T) {
	for start, o := range openings {
		t.Run(start, func(t *testing.T) {
			p := o.open(t, Deps{Search: &SearchForm{}})
			p.press(keyRune('k'))
			o.settle(p)
			p.press(keyRune('y'))
			if got := p.sessionList.FilterValue(); got != "ky" || p.modal != modalNone {
				t.Errorf("the filter reads %q with modal %v, want ky typed", got, p.modal)
			}
		})
	}
}
