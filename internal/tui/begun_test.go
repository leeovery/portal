package tui

import (
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/agents"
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
	bothProjects = []project.Project{{Path: "/code/api", Name: "api", Group: "api"}, {Path: "/code/web", Name: "web", Group: "web"}}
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

// openings are the starts whose rows show before the picker settles: a warm one
// draws none until it has.
var openings = map[string]opening{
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

func pressing(keys ...tea.KeyPressMsg) func(*testing.T, *runningPicker) {
	return func(_ *testing.T, p *runningPicker) { p.press(keys...) }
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

		for act, tt := range map[string]struct {
			deps Deps
			do   func(t *testing.T, p *runningPicker)
		}{
			"a tap refused, the session not answering": {do: func(t *testing.T, p *runningPicker) {
				p.Model, _ = tapAt(t, p.Model, screenRowOf(t, p.Model, o.shown))
				if p.flashText == "" || p.Selected() != "" {
					t.Fatalf("setup: flash %q, selected %q; want the tap refused", p.flashText, p.Selected())
				}
			}},
			"Enter refused":        {do: pressing(keyEnter)},
			"help opened and shut": {do: pressing(keyRune('?'), keyEsc)},
			"a mark":               {do: pressing(keyRune('m'))},
			"to Projects and back": {do: pressing(keyRune('x'), keyRune('x'))},
			// From by group, with no groups to head its list.
			"another view": {deps: Deps{InitialMode: prefs.ModeByGroup}, do: pressing(keyRune('s'))},
			"the theme panel opened": {deps: Deps{ThemeSource: newOpenThemeSource(themeOpenTestUnion())}, do: func(t *testing.T, p *runningPicker) {
				if p.press(keyRune('t')); !p.themePanel.open {
					t.Fatal("setup: the theme panel didn't open")
				}
			}},
			"Esc on the start-up warnings": {do: func(t *testing.T, p *runningPicker) {
				p.bufferedWarnings = twoLongWarnings()
				if p.press(keyEsc); len(p.bufferedWarnings) != 0 {
					t.Fatal("setup: the warnings are still up")
				}
			}},
			"a key that only takes a flash down": {
				deps: Deps{Capture: CaptureSeeds{Flash: "that session has ended"}},
				do: func(t *testing.T, p *runningPicker) {
					if p.press(keyRune('z')); p.flashText != "" {
						t.Fatal("setup: the flash is still up")
					}
				},
			},
		} {
			t.Run(start+"/"+act, func(t *testing.T) {
				p := o.open(t, tt.deps)
				tt.do(t, p)
				o.settle(p)
				if got := p.cursorOn(); got != o.shown || p.activePage != PageSessions {
					t.Errorf("on page %v, the cursor on %q; want it kept on %q", p.activePage, got, o.shown)
				}
			})
		}
	}

	t.Run("an arrow away and back", func(t *testing.T) {
		p := openedWith(Deps{}, true)
		p.send(SessionsMsg{Sessions: bothSessions})
		p.send(ProjectsLoadedMsg{Projects: bothProjects})
		p.dismissLoading()
		p.press(down, up)
		p.send(SessionsMsg{Sessions: append([]Session{doing("asks", agents.Asking, 0)}, bothSessions...), afterRestore: true})
		if got := p.cursorOn(); got != "alpha" {
			t.Errorf("the cursor is on %q, want it kept on alpha", got)
		}
	})
}

// Nothing the user could aim at moves as the projects land behind the sessions,
// or the sessions behind them.
func TestAnOpeningListIsBlankUntilBothAreRead(t *testing.T) {
	sessions, projects := SessionsMsg{Sessions: bothSessions}, ProjectsLoadedMsg{Projects: bothProjects}
	for name, tt := range map[string]struct{ first, last tea.Msg }{
		"the projects last":           {sessions, projects},
		"the sessions last":           {projects, sessions},
		"the projects last, and lost": {sessions, ProjectsLoadedMsg{Err: errDisk}},
	} {
		t.Run(name, func(t *testing.T) {
			p := openedWith(Deps{InitialMode: prefs.ModeByGroup}, false)
			p.send(tt.first)
			if got := listText(p.Model); got != "" || strings.Contains(p.View().Content, emptySessionsMessage) {
				t.Errorf("with one read it lists\n%s\nwant nothing yet", got)
			}
			p.send(tt.last)
			if len(visibleSessionNames(p.Model)) != 2 {
				t.Errorf("with both read it lists %q, want both sessions", visibleSessionNames(p.Model))
			}
		})
	}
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
			if pi := projectAt(p.projectList); p.activePage != PageProjects || pi.Project.Name != "web" {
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

// listingFromInit runs the picker's opening commands and returns the listing
// among what they answer. Its timers run on the bubble's clock.
func listingFromInit(t *testing.T, p *runningPicker) SessionsMsg {
	t.Helper()
	var listings []SessionsMsg
	synctest.Test(t, func(t *testing.T) {
		for _, cmd := range p.Init()().(tea.BatchMsg) {
			if cmd == nil {
				continue
			}
			if msg, ok := cmd().(SessionsMsg); ok {
				listings = append(listings, msg)
			}
		}
	})
	if len(listings) != 1 {
		t.Fatalf("the picker opens with %d listings, want one", len(listings))
	}
	return listings[0]
}

func TestSettling_WaitsForTheListingTakenAfterTheRestore(t *testing.T) {
	for name, early := range map[string][]Session{"some running": {{Name: "bravo"}}, "none running": nil} {
		for order, late := range map[string]bool{"before the restore's": false, "after it": true} {
			t.Run(name+", the first listing landing "+order, func(t *testing.T) {
				p := openedWith(Deps{}, true)
				p.sessions = early
				first := listingFromInit(t, p)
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
				if got := p.cursorOn(); got != o.shown || p.sessionList.FilterState() == list.FilterApplied {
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

// A launch filter leaving out the first row still lands where the user acted
// before that row, or its page, had shown.
func TestSettling_ALaunchFilterLandsOverRowsNoOneSaw(t *testing.T) {
	acts := map[string][]tea.KeyPressMsg{"help opened and shut": {keyRune('?'), keyEsc}, "to Projects": {keyRune('x')}}
	for start, cold := range map[string]bool{"warm": false, "cold": true} {
		open := func(deps Deps) *runningPicker {
			p := openedWith(deps, cold)
			if cold {
				p.dismissLoading()
			}
			return p
		}
		list := func(p *runningPicker, sessions []Session) {
			p.send(SessionsMsg{Sessions: sessions, afterRestore: cold})
		}
		for act, keys := range acts {
			for form, deps := range map[string]Deps{"-f": {InitialFilter: "bravo"}, "x /term": {Search: &SearchForm{Term: "bravo"}}} {
				t.Run(start+"/"+act+"/"+form+" on the sessions", func(t *testing.T) {
					p := open(deps)
					p.send(ProjectsLoadedMsg{Projects: bothProjects})
					p.press(keys...)
					list(p, bothSessions)
					if got := visibleSessionNames(p.Model); !p.begun || !slices.Equal(got, []string{"bravo"}) || p.cursorOn() != "bravo" {
						t.Errorf("begun %v, rows %q; want bravo alone", p.begun, got)
					}
				})
			}

			for order, projectsFirst := range map[string]bool{"the projects landing last": false, "the listing last": true} {
				if projectsFirst && act == "to Projects" {
					continue // The projects' rows were on screen.
				}
				t.Run(start+"/"+act+"/-f on the projects, "+order, func(t *testing.T) {
					p := open(Deps{InitialFilter: "web"})
					p.press(keys...)
					if projectsFirst {
						p.send(ProjectsLoadedMsg{Projects: bothProjects})
						list(p, nil)
					} else {
						list(p, nil)
						p.send(ProjectsLoadedMsg{Projects: bothProjects})
					}
					if pi := projectAt(p.projectList); len(p.projectList.VisibleItems()) != 1 || pi.Project.Name != "web" {
						t.Errorf("%d rows, the cursor on %q; want web alone", len(p.projectList.VisibleItems()), pi.Project.Name)
					}
				})
			}
		}
	}

	t.Run("but not over a row shown since, before the picker settled", func(t *testing.T) {
		p := openedWith(Deps{InitialFilter: "bravo"}, true)
		p.send(ProjectsLoadedMsg{Projects: bothProjects})
		p.dismissLoading()
		p.press(keyRune('?'), keyEsc)
		p.send(SessionsMsg{Sessions: bothSessions})
		p.send(SessionsMsg{Sessions: bothSessions, afterRestore: true})
		if got := p.cursorOn(); got != "alpha" || p.sessionList.FilterState() == list.FilterApplied {
			t.Errorf("the cursor on %q, filter %v; want alpha kept, unfiltered", got, p.sessionList.FilterState())
		}
	})
}
