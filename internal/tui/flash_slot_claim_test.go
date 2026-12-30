package tui

import "testing"

func TestFlashSlotClaim_TheBandOpensWithIt(t *testing.T) {
	m := byGroupWithoutGroups(t)
	if role, _, _ := m.flashSlotClaim(); role == bandWarning && m.flashText != "" {
		t.Fatal("fixture: a flash is up already")
	}
	m.setFlash("__ORDINARY__")

	wantRole, wantMessage, wantOK := m.flashSlotClaim()
	if !wantOK {
		t.Fatal("the claim did not take the slot; the fixture is wrong")
	}

	role, message, ok := m.activeNoticeBand()
	if role != wantRole || message != wantMessage || ok != wantOK {
		t.Errorf("the band = (%v, %q, %v), want the claim's (%v, %q, %v)", role, message, ok, wantRole, wantMessage, wantOK)
	}
}
