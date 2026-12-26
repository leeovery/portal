package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// The sizes the resize tests move between: from the least height to the
// greatest, the list goes from outgrowing its room to fitting in it.
const (
	resizeWidth     = 100
	resizeMinHeight = 13
	resizeMaxHeight = 40
)

func resizeTestSessions() []Session {
	sessions := make([]Session, 12)
	for i := range sessions {
		sessions[i] = Session{Name: fmt.Sprintf("session-%02d", i)}
	}
	return sessions
}

// loadedAt is the picker as a launch at w×h draws it: sized first, then handed
// its sessions.
func loadedAt(t *testing.T, w, h int) Model {
	t.Helper()
	m := resizedTo(t, New(fakeLister{}), w, h)
	m.applySessions(resizeTestSessions())
	updated, _ := m.Update(ProjectsLoadedMsg{})
	return updated.(Model)
}

func resizedTo(t *testing.T, m Model, w, h int) Model {
	t.Helper()
	updated, _ := m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return updated.(Model)
}

// overflows is whether the list has more than it has room for.
func overflows(m Model) bool { return len(m.sessionList.lines()) > m.sessionList.Height() }

// A resize lands the picker where a launch at the new size draws it, from a size
// its list outgrows or one it fits at, to every height between, its footer always on
// the last row.
func TestAResizeDrawsThePageAsALaunchAtThatSizeDoes(t *testing.T) {
	for _, from := range []int{resizeMinHeight, resizeMaxHeight} {
		t.Run(fmt.Sprintf("from %d rows", from), func(t *testing.T) {
			before := loadedAt(t, resizeWidth, from)
			if overflows(before) != (from == resizeMinHeight) {
				t.Fatalf("at %d rows the list outgrows its room: %t; the heights no longer span both", from, overflows(before))
			}
			for to := resizeMinHeight; to <= resizeMaxHeight; to++ {
				got := resizedTo(t, before, resizeWidth, to).View().Content
				if want := loadedAt(t, resizeWidth, to).View().Content; got != want {
					t.Errorf("resized to %d rows draws\n%s\nwant\n%s", to, ansi.Strip(got), ansi.Strip(want))
				}
				if footer := strings.Split(ansi.Strip(got), "\n")[to-1]; !strings.Contains(footer, "? help") {
					t.Errorf("resized to %d rows, the footer row reads %q", to, footer)
				}
			}
		})
	}
}
