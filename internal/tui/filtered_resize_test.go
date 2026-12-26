package tui

import (
	"fmt"
	"testing"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
)

// filterTerm matches four of filterTestSessions: few enough to fit a page the
// whole list outgrows.
const filterTerm = "relay"

func filterTestSessions() []Session {
	var sessions []Session
	for i := range 12 {
		name := fmt.Sprintf("other-%02d", i)
		if i < 4 {
			name = fmt.Sprintf("%s-%d", filterTerm, i)
		}
		sessions = append(sessions, Session{Name: name})
	}
	return sessions
}

// launchedWith is m as a launch at w×h draws it: sized, then handed its
// sessions.
func launchedWith(t *testing.T, m Model, w, h int) Model {
	t.Helper()
	m = resizedTo(t, m, w, h)
	var model tea.Model = m
	model, _ = model.Update(SessionsMsg{Sessions: filterTestSessions()})
	model, _ = model.Update(ProjectsLoadedMsg{})
	return model.(Model)
}

// typed is m with the keys of s pressed in turn, each one's filter matches
// fed back as the program feeds them.
func typed(t *testing.T, m Model, s string) Model {
	t.Helper()
	var model tea.Model = m
	for _, r := range s {
		var cmd tea.Cmd
		model, cmd = model.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		model = fedFilterMatches(model, cmd)
	}
	return model.(Model)
}

// fedFilterMatches is model with the filter matches cmd computes fed back,
// from within any batch.
func fedFilterMatches(model tea.Model, cmd tea.Cmd) tea.Model {
	if cmd == nil {
		return model
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			model = fedFilterMatches(model, c)
		}
	case list.FilterMatchesMsg:
		model, _ = model.Update(msg)
	}
	return model
}

// filteredLaunches are the ways a picker comes to show a filtered list, each
// launched at w×h.
func filteredLaunches(t *testing.T) map[string]func(w, h int) Model {
	return map[string]func(w, h int) Model{
		"an initial filter": func(w, h int) Model {
			return launchedWith(t, New(fakeLister{}).WithInitialFilter(filterTerm), w, h)
		},
		"a search": func(w, h int) Model {
			m := Build(Deps{Lister: fakeLister{}, ProjectStore: stubProjectStore{}, Search: &SearchForm{Term: filterTerm}})
			return launchedWith(t, m, w, h)
		},
		"a filter typed": func(w, h int) Model {
			return typed(t, launchedWith(t, New(fakeLister{}), w, h), "/"+filterTerm)
		},
	}
}

// A filtered list launched at a size draws as one resized to it does, from a size
// it outgrows or one it fits.
func TestAFilteredPageDrawsAsItsResizeDoes(t *testing.T) {
	for name, launch := range filteredLaunches(t) {
		t.Run(name, func(t *testing.T) {
			if got := len(launch(resizeWidth, resizeMaxHeight).sessionList.VisibleItems()); got == 0 || got == 12 {
				t.Fatalf("the launch shows %d items: it isn't filtered", got)
			}
			for _, from := range []int{resizeMinHeight, resizeMaxHeight} {
				before := launch(resizeWidth, from)
				for to := resizeMinHeight; to <= resizeMaxHeight; to++ {
					if got, want := drawn(resizedTo(t, before, resizeWidth, to)), drawn(launch(resizeWidth, to)); got != want {
						t.Errorf("resized from %d to %d rows draws\n%s\nwant\n%s", from, to, got, want)
					}
				}
			}
		})
	}
}
