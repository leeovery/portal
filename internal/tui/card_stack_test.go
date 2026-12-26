package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/leeovery/portal/internal/project"
)

func TestAFailedFirstListLeavesEveryCardUpAndEndsThePickerWithTheLast(t *testing.T) {
	s := newCardStage()
	deps := s.deps()
	deps.Command = []string{"make"}
	m := s.model(t, deps)
	updated, _ := m.Update(m.readProjects(nil))
	s.later()
	m, _ = pressKeys(updated.(Model), down(), keyTab, press('d'))
	open := []modalState{modalRemove, modalEditProject, modalNewSession}
	if got := m.opened(); !slices.Equal(got, open) {
		t.Fatalf("open are %v, want the prompt over the project's card over the new-session card", got)
	}

	updated, cmd := m.Update(SessionsMsg{Err: errors.New("no zmx")})
	if m = updated.(Model); m.modal != modalRemove || quits(cmd) {
		t.Fatalf("a failed list left modal %v, quitting %v; want the prompt still up", m.modal, quits(cmd))
	}
	for _, under := range open[1:] {
		if m, cmd = pressKeys(m, keyEsc); m.modal != under || quits(cmd) {
			t.Fatalf("esc went to modal %v, quitting %v; want %v", m.modal, quits(cmd), under)
		}
	}
	if _, cmd = pressKeys(m, keyEsc); !quits(cmd) {
		t.Error("closing the last card left the picker with no list")
	}
}

func TestAFailureUnderAPromptIsSaidOnTheCardItReturnsTo(t *testing.T) {
	store := &memoryProjects{catalog: groupedCatalog(), err: errors.New("disk full")}
	m := cardOn(t, store, "api")
	m, _ = pressKeys(m, keyTab, keyTab, keyRight)
	m, save := pressKeys(m, keyTab)
	m, _ = pressKeys(m, press('d'))
	m = settledAll(t, m, save)
	m, _ = pressKeys(m, keyEsc)
	if m.modal != modalEditProject || !strings.Contains(drawn(m), "disk full") {
		t.Errorf("modal %v, want the card saying the group wasn't kept:\n%s", m.modal, drawn(m))
	}
}

func TestRemovingAProjectFromItsCardClosesBoth(t *testing.T) {
	store := &memoryProjects{catalog: groupedCatalog()}
	m := cardOn(t, store, "api")
	m, cmd := pressKeys(m, press('d'), press('y'))
	m = settledAll(t, m, cmd)
	if len(m.under) != 0 || m.modal != modalNone || slices.ContainsFunc(m.catalog.Projects, func(p project.Project) bool { return p.Name == "api" }) {
		t.Errorf("modal %v over %v with projects %v; want the list, api gone", m.modal, m.under, m.catalog.Projects)
	}
}
