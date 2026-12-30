package tui

import (
	"testing"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
)

type killerStub struct {
	killedName string
	err        error
}

func (k *killerStub) KillSession(s Session, _ bool) error {
	k.killedName = s.Name
	return k.err
}

func (k *killerStub) DeleteKilled(Session) error { return k.err }

func TestKillRefreshUnderFilterPreservesFilteredList(t *testing.T) {
	first := []Session{
		{Name: "alpha", Attached: false},
		{Name: "alphabet", Attached: false},
		{Name: "bravo", Attached: false},
	}
	postKill := []Session{
		{Name: "alpha", Attached: false},
		{Name: "bravo", Attached: false},
	}
	lister := &stepListerStub{steps: [][]Session{postKill}}
	killer := &killerStub{}

	m := modelWithSeamsAndLister(t, first, historyFor(t, "hi", first), lister)
	m.sessionKiller = killer

	m.sessionList.filterTo("alpha", list.FilterApplied)
	if m.sessionList.FilterState() != list.FilterApplied {
		t.Fatalf("test setup invariant: expected IsFiltered()=true before kill keystrokes")
	}
	m.sessionList.Select(1)
	si, ok := m.selectedSessionItem()
	if !ok || si.Session.Name != "alphabet" {
		t.Fatalf("test setup invariant: expected cursor on %q, got ok=%v name=%q", "alphabet", ok, si.Session.Name)
	}

	updated, _ := m.Update(tea.KeyPressMsg{Code: 'k', Text: "k"})
	afterK, ok := updated.(Model)
	if !ok {
		t.Fatalf("expected Model after 'k', got %T", updated)
	}
	if afterK.modal != modalKillConfirm {
		t.Fatalf("expected modalKillConfirm after 'k', got %v", afterK.modal)
	}
	if afterK.pendingKill.Name != "alphabet" {
		t.Fatalf("expected pendingKillName=%q after 'k', got %q", "alphabet", afterK.pendingKill.Name)
	}

	updated2, killCmd := afterK.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
	afterY, ok := updated2.(Model)
	if !ok {
		t.Fatalf("expected Model after 'y', got %T", updated2)
	}
	if killCmd == nil {
		t.Fatalf("expected non-nil cmd from kill confirmation, got nil")
	}

	msg := killCmd()
	if killer.killedName != "alphabet" {
		t.Errorf("expected KillSession(%q), got %q", "alphabet", killer.killedName)
	}
	acted, ok := msg.(sessionActedMsg)
	if !ok {
		t.Fatalf("expected sessionActedMsg from the kill's cmd, got %T", msg)
	}
	if acted.listing.Err != nil {
		t.Fatalf("unexpected listing error: %v", acted.listing.Err)
	}

	updated3, refilterCmd := afterY.Update(acted)
	afterRefresh, ok := updated3.(Model)
	if !ok {
		t.Fatalf("expected Model after SessionsMsg, got %T", updated3)
	}
	finalAny := drainCmdThroughUpdate(t, afterRefresh, refilterCmd)
	got, ok := finalAny.(Model)
	if !ok {
		t.Fatalf("expected Model after refilter drain, got %T", finalAny)
	}

	if got.sessionList.FilterState() != list.FilterApplied {
		t.Errorf("expected IsFiltered()=true after kill-refresh, got false")
	}
	if val := got.sessionList.FilterValue(); val != "alpha" {
		t.Errorf("expected FilterValue=%q after kill-refresh, got %q", "alpha", val)
	}
	if got.sessionList.FilterState() != list.FilterApplied {
		t.Errorf("expected FilterState=FilterApplied after kill-refresh, got %v", got.sessionList.FilterState())
	}

	wantNames := []string{"alpha"}
	gotNames := visibleSessionNames(got)
	if len(gotNames) != len(wantNames) {
		t.Fatalf("expected VisibleItems=%v after kill-refresh, got %v", wantNames, gotNames)
	}
	for i := range wantNames {
		if gotNames[i] != wantNames[i] {
			t.Errorf("expected VisibleItems=%v after kill-refresh, got %v (mismatch at idx %d)", wantNames, gotNames, i)
			break
		}
	}
}
