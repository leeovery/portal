package tui

import (
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
)

const leftName = "bravo-d4e5f6"

// leftPicker is the picker opened over rows by this terminal leaving leftName, just
// as its first list is drawn.
func leftPicker(t *testing.T, deps Deps, rows []Session, catalog project.Catalog) Model {
	t.Helper()
	deps.Left, deps.Lister, deps.ProjectStore = leftName, fakeLister{}, stubProjectStore{}
	m := Build(deps)
	m = listed(t, resizedTo(t, m, 120, 40), rows)
	return asModel(t, dropCmd(m.Update(ProjectsLoadedMsg{Projects: catalog.Projects, Groups: catalog.Groups})))
}

func TestThePickerOpensOnTheSessionLeft(t *testing.T) {
	t.Run("running, for Enter to go back in", func(t *testing.T) {
		m := stood(leftPicker(t, Deps{InitialMode: prefs.ModeByState}, snoozeRows, project.Catalog{}))
		if got := selectedSessionName(t, m); got != leftName {
			t.Fatalf("the highlight is on %q, want %q", got, leftName)
		}
		if opened, _ := pressKeys(m, keyEnter); opened.Selected() != leftName {
			t.Errorf("Enter opened %q, want %q", opened.Selected(), leftName)
		}
	})

	t.Run("gone, on the first row", func(t *testing.T) {
		m := leftPicker(t, Deps{InitialMode: prefs.ModeByState}, []Session{snoozeRows[0], snoozeRows[2]}, project.Catalog{})
		if got := selectedSessionName(t, m); got != snoozeRows[0].Name {
			t.Errorf("the highlight is on %q, want %q", got, snoozeRows[0].Name)
		}
	})

	t.Run("keys typed as it comes up act on no session", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			m := leftPicker(t, Deps{InitialMode: prefs.ModeByState}, snoozeRows, project.Catalog{})
			requireKeysRest(t, m)
			time.Sleep(moveSettle)
			if opened, _ := pressKeys(m, keyEnter); opened.Selected() != leftName {
				t.Errorf("a moment on Enter opened %q, want %q", opened.Selected(), leftName)
			}
		})
	})

	t.Run("an Enter typed before the rows are read opens nothing, and leaves the highlight to it", func(t *testing.T) {
		m := resizedTo(t, Build(Deps{Left: leftName, Lister: fakeLister{}, ProjectStore: stubProjectStore{}, InitialMode: prefs.ModeByState}), 120, 40)
		m, _ = pressKeys(m, keyEnter)
		m = asModel(t, dropCmd(listed(t, m, snoozeRows).Update(ProjectsLoadedMsg{})))
		if m.Selected() != "" || selectedSessionName(t, m) != leftName {
			t.Errorf("opened %q, the highlight on %q", m.Selected(), selectedSessionName(t, m))
		}
	})
}

func TestTheSessionLeftInAGroup(t *testing.T) {
	left := Session{Name: leftName, Project: lumenApp}
	rows := []Session{{Name: "alpha-a1b2c3", Project: acmeAPI}, left}
	grouped := Deps{InitialMode: prefs.ModeByGroup}

	t.Run("folded, on its group's line", func(t *testing.T) {
		folded := grouped
		folded.Folds = prefs.Folds{Folded: []string{foldKey("Lumen")}}
		m := leftPicker(t, folded, rows, orderedCatalog())
		if got := idOf(m.highlighted()); got != (lineID{lineGroup, foldKey("Lumen")}) {
			t.Errorf("the highlight is on %v, want the line of the folded group", got)
		}
	})

	t.Run("asleep, on the heading it is folded under", func(t *testing.T) {
		folded := Deps{InitialMode: prefs.ModeByState, Folds: prefs.Folds{States: []string{"asleep"}}}
		m := leftPicker(t, folded, []Session{rows[0], asleepFor(leftName, time.Hour)}, orderedCatalog())
		if got := idOf(m.highlighted()); got != stateAsleep.line() {
			t.Errorf("the highlight is on %v, want the heading over those asleep", got)
		}
	})

	t.Run("hidden, on its group's heading", func(t *testing.T) {
		m := leftPicker(t, grouped, rows, orderedCatalog("Lumen"))
		requireOn(t, m, groupLine("lumen"))
	})

	t.Run("hidden, on the first row in an order that leaves it out", func(t *testing.T) {
		m := leftPicker(t, Deps{InitialMode: prefs.ModeAll}, rows, orderedCatalog("Lumen"))
		if got := selectedSessionName(t, m); got != rows[0].Name {
			t.Errorf("the highlight is on %q, want %q", got, rows[0].Name)
		}
	})
}

// Asleep it is a row among the others in every order, for Enter to bring back.
func TestTheSessionLeftAsleepIsOnItsOwnRow(t *testing.T) {
	rows := []Session{in(acmeAPI, doing("alpha", agents.Working, 0)), in(lumenApp, asleepFor(leftName, time.Hour)), in(lumenApp, doing("chart", agents.Shell, 0))}
	for _, order := range []prefs.SessionListMode{prefs.ModeAll, prefs.ModeByState, prefs.ModeByGroup, prefs.ModeMostRecent} {
		t.Run(order.String(), func(t *testing.T) {
			m := stood(leftPicker(t, Deps{InitialMode: order, Restorer: &restorerStub{}}, rows, orderedCatalog()))
			if got := selectedSessionName(t, m); got != leftName {
				t.Fatalf("the highlight is on %q, want %q", got, leftName)
			}
			if m, _ = pressKeys(m, keyEnter); m.opening.name != leftName {
				t.Errorf("Enter began opening %q, want %q brought back", m.opening.name, leftName)
			}
		})
	}
}

// Its screen closes to the list on the session it was of.
func TestTheHighlightGoesWithASessionSnoozedFromInside(t *testing.T) {
	for name, ask := range map[string]bool{"unasked": false, "once y says so": true} {
		snooze := func(t *testing.T) (Model, tea.Cmd) {
			t.Helper()
			asleep := slices.Clone(snoozeRows)
			asleep[1].Asleep, asleep[1].Snoozed = true, true
			snoozer := &snoozerStub{}
			if ask {
				snoozer.working = []string{leftName}
			}
			m := Build(Deps{
				Left: leftName, SessionAsk: SessionAsk{Session: leftName}, Snoozer: snoozer, Restorer: &restorerStub{},
				Lister: &rowActionLister{sessions: asleep}, ProjectStore: stubProjectStore{}, InitialMode: prefs.ModeByState,
			})
			next, cmd := listed(t, resizedTo(t, m, 120, 40), snoozeRows).Update(ProjectsLoadedMsg{})
			m = asModel(t, next)
			if ask {
				m, cmd = pressKeys(stood(m), press('y'))
			}
			if got := selectedSessionName(t, m); got != leftName {
				t.Fatalf("as it is snoozed the highlight is on %q, want %q", got, leftName)
			}
			return m, cmd
		}

		t.Run(name+", for Enter to bring it back", func(t *testing.T) {
			m, cmd := snooze(t)
			m, _ = land(t, m, cmd)
			m, _ = pressKeys(m, keyEsc)
			s, ok := m.selectedSessionItem()
			if !ok || s.Session.Name != leftName || !s.Session.Asleep {
				t.Fatalf("the highlight is on %+v, want %q asleep", s.Session, leftName)
			}
			if opening, _ := pressKeys(stood(m), keyEnter); opening.opening.name != leftName {
				t.Errorf("Enter began opening %q, want %q brought back", opening.opening.name, leftName)
			}
		})

		t.Run(name+", unless the user has moved it", func(t *testing.T) {
			m, cmd := snooze(t)
			m, _ = pressKeys(m, keyEsc, keyDown)
			moved := selectedSessionName(t, m)
			m, _ = land(t, m, cmd)
			if got := selectedSessionName(t, m); got != moved || moved == leftName {
				t.Errorf("the highlight is on %q, want %q, where the user put it", got, moved)
			}
		})
	}
}

func TestTheHighlightStaysOnASessionWhoseAttachFailed(t *testing.T) {
	m := leftPicker(t, Deps{InitialMode: prefs.ModeByState, Failures: []error{errors.New("Couldn't attach.")}}, snoozeRows, project.Catalog{})
	if got := selectedSessionName(t, m); got != leftName {
		t.Errorf("the highlight is on %q, want %q", got, leftName)
	}
}
