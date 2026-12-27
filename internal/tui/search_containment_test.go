package tui_test

import (
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/tui"
)

func containmentVisibleNames(m tui.Model) []string {
	names := make([]string, 0, len(m.SessionListVisibleItems()))
	for _, it := range m.SessionListVisibleItems() {
		if si, ok := it.(tui.SessionItem); ok {
			names = append(names, si.Session.Name)
		}
	}
	return names
}

func containmentDrain(t *testing.T, m tea.Model, cmd tea.Cmd) tea.Model {
	t.Helper()
	if cmd == nil {
		return m
	}
	msg := cmd()
	if msg == nil {
		return m
	}
	updated, next := m.Update(msg)
	return containmentDrain(t, updated, next)
}

func containmentIngest(t *testing.T, m tui.Model, sessions []tui.Session, projects []project.Project) tui.Model {
	t.Helper()
	var model tea.Model = m
	model, cmd := model.Update(tui.SessionsMsg{Sessions: sessions})
	model = containmentDrain(t, model, cmd)
	model, cmd = model.Update(tui.ProjectsLoadedMsg{Projects: projects})
	model = containmentDrain(t, model, cmd)
	return model.(tui.Model)
}

func containmentPicker(t *testing.T, deps tui.Deps, sessions []tui.Session, projects []project.Project) tui.Model {
	t.Helper()
	if deps.Lister == nil {
		deps.Lister = &mockSessionLister{sessions: sessions}
	}
	if deps.ProjectStore == nil {
		deps.ProjectStore = &mockProjectStore{projects: projects}
	}
	return containmentIngest(t, tui.Build(deps), sessions, projects)
}

func assertVisible(t *testing.T, m tui.Model, want []string, context string) {
	t.Helper()
	got := containmentVisibleNames(m)
	if len(got) != len(want) {
		t.Fatalf("%s: visible sessions = %v, want %v", context, got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("%s: visible sessions = %v, want %v", context, got, want)
		}
	}
}

// scatteredSessions holds a session with the letters of "port" in order, across
// "Projects/rust-tools", but never the term whole.
func scatteredSessions(t *testing.T) []tui.Session {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	return []tui.Session{
		{Name: "portal-a1b2"},
		{Name: "rust-tools", Dir: filepath.Join(home, "Projects", "rust-tools")},
		{Name: "other"},
	}
}

func TestSearchContainmentNarrowsTheList(t *testing.T) {
	t.Run("it narrows a search-opened list to the containment set", func(t *testing.T) {
		sessions := scatteredSessions(t)

		m := containmentPicker(t, tui.Deps{
			InitialMode: prefs.ModeByState,
			Search:      &tui.SearchForm{Term: "port"},
		}, sessions, nil)

		assertVisible(t, m, []string{"portal-a1b2"}, "search-opened picker")
	})

	t.Run("it finds scattered letters under -f", func(t *testing.T) {
		sessions := scatteredSessions(t)

		m := containmentPicker(t, tui.Deps{
			InitialMode:   prefs.ModeByState,
			InitialFilter: "port",
		}, sessions, nil)

		assertVisible(t, m, []string{"portal-a1b2", "rust-tools"}, "-f picker")
	})
}

// The search form keeps the list's own order, and needs its term whole. -f and what is
// typed take scattered letters, the best match first.
func TestSearchContainmentPreservesListOrder(t *testing.T) {
	sessions := []tui.Session{{Name: "app-port"}, {Name: "portal-a1b2"}, {Name: "pro-tools"}}

	t.Run("the search form's", func(t *testing.T) {
		m := containmentPicker(t, tui.Deps{Search: &tui.SearchForm{Term: "prt"}}, sessions, nil)
		assertVisible(t, m, nil, "search-opened picker")
		m = containmentPicker(t, tui.Deps{Search: &tui.SearchForm{Term: "port"}}, sessions, nil)
		assertVisible(t, m, []string{"app-port", "portal-a1b2"}, "search-opened picker")
	})

	t.Run("-f's", func(t *testing.T) {
		m := containmentPicker(t, tui.Deps{InitialFilter: "port"}, sessions, nil)
		assertVisible(t, m, []string{"portal-a1b2", "app-port"}, "-f picker")
	})

	t.Run("one typed in the picker", func(t *testing.T) {
		m := containmentPicker(t, tui.Deps{}, sessions, nil)
		m.SetSessionListFilter("port")
		assertVisible(t, m, []string{"portal-a1b2", "app-port"}, "unfiltered picker")
		m.SetSessionListFilter("prt")
		if got := containmentVisibleNames(m); len(got) != 3 {
			t.Errorf("scattered letters find %q, want all three", got)
		}
	})
}

func TestSearchContainmentMatchesTheRecordedDirectory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	sessions := []tui.Session{
		{Name: "api-work", Dir: filepath.Join(home, "Code", "portal")},
		// A subsequence match for "portal" and nothing a run of it appears in.
		{Name: "p-o-r-t-a-l"},
		{Name: "other"},
	}

	m := containmentPicker(t, tui.Deps{
		InitialMode: prefs.ModeByState,
		Search:      &tui.SearchForm{Term: "portal"},
	}, sessions, nil)

	assertVisible(t, m, []string{"api-work"}, "directory-only match")
}

func TestSearchContainmentMatchesASpacedNameOnItsOwnFields(t *testing.T) {
	sessions := []tui.Session{
		{Name: "my session", Dir: "/opt/api"},
	}

	m := containmentPicker(t, tui.Deps{
		InitialMode: prefs.ModeByState,
		Search:      &tui.SearchForm{Term: "session /opt"},
	}, sessions, nil)

	assertVisible(t, m, nil, "term spanning the joined filter value")
}

// containmentHistory holds every one of sessions, each with a one-line history.
func containmentHistory(sessions []tui.Session) *backendtest.Fake {
	f := backendtest.New()
	for _, s := range sessions {
		f.Add(backend.Session{Name: s.Name})
		f.SetHistory(s.Name, []byte("hi"))
	}
	return f
}

func containmentVisibleHeadings(m tui.Model) []string {
	var headings []string
	for _, it := range m.SessionListVisibleItems() {
		if h, ok := it.(tui.HeadingItem); ok {
			headings = append(headings, h.Group)
		}
	}
	return headings
}

func assertNoHeadings(t *testing.T, m tui.Model, context string) {
	t.Helper()
	if got := containmentVisibleHeadings(m); len(got) != 0 {
		t.Errorf("%s: visible group headings = %v, want none", context, got)
	}
}

// groupedFixture is three sessions across two tagged projects, of which the
// term "port" contains-matches the first two.
func groupedFixture(t *testing.T) ([]tui.Session, []project.Project) {
	t.Helper()
	dirA, dirB := t.TempDir(), t.TempDir()
	projects := []project.Project{
		{Path: dirA, Name: "Alpha", Group: "work"},
		{Path: dirB, Name: "Bravo", Group: "play"},
	}
	sessions := []tui.Session{
		{Name: "app-port", Dir: dirA},
		{Name: "portal-a1b2", Dir: dirB},
		{Name: "other", Dir: dirA},
	}
	return sessions, projects
}

func TestSearchContainmentAcrossGroupingModes(t *testing.T) {
	modes := []struct {
		label string
		mode  prefs.SessionListMode
		want  []string
	}{
		{"all", prefs.ModeAll, []string{"app-port", "portal-a1b2"}},
		{"by state", prefs.ModeByState, []string{"app-port", "portal-a1b2"}},
		{"by group", prefs.ModeByGroup, []string{"portal-a1b2", "app-port"}}, // play, then work
		{"most recent", prefs.ModeMostRecent, []string{"app-port", "portal-a1b2"}},
	}

	for _, mode := range modes {
		t.Run("it drops group headers under a non-empty term in "+mode.label, func(t *testing.T) {
			sessions, projects := groupedFixture(t)

			m := containmentPicker(t, tui.Deps{
				InitialMode: mode.mode,
				Search:      &tui.SearchForm{Term: "port"},
			}, sessions, projects)

			assertVisible(t, m, mode.want, mode.label)
			assertNoHeadings(t, m, mode.label)
		})
	}
}

func TestSearchContainmentSurvivesReRenders(t *testing.T) {
	t.Run("it reproduces the containment set after an s regroup", func(t *testing.T) {
		sessions, projects := groupedFixture(t)

		m := containmentPicker(t, tui.Deps{
			InitialMode: prefs.ModeByState,
			Search:      &tui.SearchForm{Term: "port"},
		}, sessions, projects)

		for _, order := range []string{"after one s", "after two"} {
			updated, cmd := m.Update(tea.KeyPressMsg{Code: 's', Text: "s"})
			m = containmentDrain(t, updated, cmd).(tui.Model)
			assertVisible(t, m, []string{"app-port", "portal-a1b2"}, order)
			assertNoHeadings(t, m, order)
		}
	})

	t.Run("it reproduces the containment set after a preview and back", func(t *testing.T) {
		sessions, projects := groupedFixture(t)

		m := containmentPicker(t, tui.Deps{
			InitialMode: prefs.ModeByState,
			Search:      &tui.SearchForm{Term: "port"},
			History:     containmentHistory(sessions),
		}, sessions, projects)

		updated, cmd := m.Update(tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
		previewed := containmentDrain(t, updated, cmd).(tui.Model)
		if !strings.Contains(ansi.Strip(previewed.View().Content), "─ ◉ preview ") {
			t.Fatalf("test setup invariant: Space did not open the preview")
		}

		updated2, cmd2 := previewed.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		back := containmentDrain(t, updated2, cmd2).(tui.Model)

		assertVisible(t, back, []string{"app-port", "portal-a1b2"}, "after preview and back")
	})

	t.Run("it reproduces the containment set after a refresh that drops a killed session", func(t *testing.T) {
		sessions, projects := groupedFixture(t)
		// Survives the refresh as a subsequence match for "port" (p·o·r·t
		// scattered across the path) that no run of "port" appears in.
		sessions = append(sessions, tui.Session{Name: "rust-tools", Dir: "/opt/projects/rust-tools"})

		m := containmentPicker(t, tui.Deps{
			InitialMode: prefs.ModeByState,
			Search:      &tui.SearchForm{Term: "port"},
		}, sessions, projects)
		assertVisible(t, m, []string{"app-port", "portal-a1b2"}, "before the external kill")

		updated, cmd := m.Update(tui.SessionsMsg{Sessions: sessions[1:]})
		refreshed := containmentDrain(t, updated, cmd).(tui.Model)

		assertVisible(t, refreshed, []string{"portal-a1b2"}, "after an external kill")
	})
}

func TestSearchContainmentHoldsOnTheFilterText(t *testing.T) {
	sessions := []tui.Session{
		{Name: "app-port"},
		{Name: "portal-a1b2"},
		{Name: "pro-tools"},
	}
	searched := func(t *testing.T) tui.Model {
		t.Helper()
		return containmentPicker(t, tui.Deps{
			InitialMode: prefs.ModeByState,
			Search:      &tui.SearchForm{Term: "port"},
		}, sessions, nil)
	}

	t.Run("the text edited is what it finds by", func(t *testing.T) {
		m := searched(t)

		m.SetSessionListFilter("PRO")

		assertVisible(t, m, []string{"pro-tools"}, "edited filter text")
	})

	t.Run("it restores containment when the text is edited back to the supplied term", func(t *testing.T) {
		m := searched(t)

		m.SetSessionListFilter("prt")
		m.SetSessionListFilter("port")

		assertVisible(t, m, []string{"app-port", "portal-a1b2"}, "term restored")
	})

	t.Run("it shows every session when the filter is cleared", func(t *testing.T) {
		m := searched(t)

		m.SetSessionListFilter("")

		assertVisible(t, m, []string{"app-port", "portal-a1b2", "pro-tools"}, "cleared filter")
	})
}

func TestATermLessFormFindsWhatIsTyped(t *testing.T) {
	sessions := []tui.Session{
		{Name: "app-port"},
		{Name: "pro-tools"},
	}

	m := containmentPicker(t, tui.Deps{
		InitialMode: prefs.ModeByState,
		Search:      &tui.SearchForm{Term: ""},
	}, sessions, nil)

	var model tea.Model = m
	for _, r := range "port" {
		updated, cmd := model.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
		model = containmentDrain(t, updated, cmd)
	}

	assertVisible(t, model.(tui.Model), []string{"app-port"}, "term-less form")
}

// The term matches only through the abbreviation against Deps.Home, never the
// process's home, so the rebuild must stamp that home on the rows the filter
// reads, and the filter must match against it.
func TestSearchNarrowsAgainstTheHomeTheModelWasGiven(t *testing.T) {
	t.Setenv("HOME", "/elsewhere")
	sessions := []tui.Session{
		{Name: "alpha", Dir: "/home/user/code/alpha"},
		{Name: "beta", Dir: "/opt/code/beta"},
		{Name: "gamma", Dir: "/elsewhere/code/gamma"},
	}

	m := containmentPicker(t, tui.Deps{Home: "/home/user", Search: &tui.SearchForm{Term: "~/code"}}, sessions, nil)

	assertVisible(t, m, []string{"alpha"}, "a term only the given home's abbreviation contains")
}
