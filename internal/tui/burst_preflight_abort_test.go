package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/spawn"
	"github.com/leeovery/portal/internal/spawntest"
)

func TestBurstPreflightAbort_AbortsAtomicallyNoAdapterNoSelfAttach(t *testing.T) {
	sessions := []Session{
		{Name: "fen-flint-explore"},
		{Name: "account-workflows-codify"},
		{Name: "driftwood-web-r8suyU"},
	}
	ack := &spawntest.FakeAckChannel{}
	adapter := &spawntest.FakeAdapter{Ack: ack}
	m := NewModelWithSessions(sessions)
	exists := allBut("fen-flint-explore")
	wireBurstSeams(&m, adapter, spawn.ResolutionNative, exists, ack)
	m = resolveDetection(t, m, ghosttyIdentity())

	m = enterMultiSelectEmpty(t, m)
	m = markRow(t, m, 0)
	m = markRow(t, m, 1)
	m = markRow(t, m, 2)

	m, cmd := pressEnter(t, m)
	if !m.BurstPending() {
		t.Fatal("precondition: burst must be pending after dispatch")
	}

	mBefore, term := driveBurstToTerminal(t, m, cmd)
	abort, ok := term.(spawnAbortMsg)
	if !ok {
		t.Fatalf("terminal burst message = %T, want spawnAbortMsg", term)
	}
	if !slices.Equal(abort.Refused.Gone, []string{"fen-flint-explore"}) {
		t.Fatalf("abort.Refused.Gone = %v, want [fen-flint-explore]", abort.Refused.Gone)
	}
	if len(adapter.Calls) != 0 {
		t.Errorf("pre-flight abort must open NOTHING; adapter OpenWindow calls = %d, want 0", len(adapter.Calls))
	}

	updated, follow := mBefore.Update(abort)
	rm := updated.(Model)

	if rm.Selected() != "" {
		t.Errorf("pre-flight abort must not self-attach; Selected() = %q, want empty", rm.Selected())
	}
	if follow != nil {
		t.Error("pre-flight abort must not return a cmd (no tea.Quit — the picker stays open)")
	}
	if rm.BurstPending() {
		t.Error("pre-flight abort must clear burst-pending")
	}
	if !rm.MultiSelectActive() {
		t.Error("pre-flight abort must stay in multi-select mode")
	}
	if rm.flashText != "" {
		t.Errorf("zero windows opened → no leave-what-opened flash; flashText = %q, want empty", rm.flashText)
	}
	if rm.abortBannerText == "" {
		t.Error("pre-flight abort must set the abort banner text")
	}
	if _, ok := rm.goneFlagged["fen-flint-explore"]; !ok {
		t.Errorf("pre-flight abort must flag the gone session; goneFlagged = %v", rm.goneFlagged)
	}
}

func TestBurstPreflightAbort_BannerNamesGoneSessionWithEscDismiss(t *testing.T) {
	m := newPendingBurstModel(t, []string{"fen-flint-explore", "account-workflows-codify"})
	updated, _ := m.Update(spawnAbortMsg{Refused: spawn.PreflightResult{Gone: []string{"fen-flint-explore"}}})
	rm := updated.(Model)

	if want := "'fen-flint-explore' is gone — nothing opened"; rm.abortBannerText != want {
		t.Errorf("abortBannerText = %q, want %q (byte-match the design copy)", rm.abortBannerText, want)
	}

	first := ansi.Strip(rm.renderActiveNoticeBand())
	wantLeft := flashWarningGlyph + " 'fen-flint-explore' is gone — nothing opened"
	if !strings.Contains(first, wantLeft) {
		t.Errorf("band must read %q:\n%s", wantLeft, first)
	}
	if !strings.Contains(first, "esc dismiss") {
		t.Errorf("band must show the right-aligned %q hint:\n%s", "esc dismiss", first)
	}
	if strings.Contains(first, "selected") {
		t.Errorf("abort banner must own the row over the multi-select banner:\n%s", first)
	}
}

func TestBurstPreflightAbort_PrunesGoneKeepsSurvivorsMarked(t *testing.T) {
	m := newPendingBurstModel(t, []string{"fen-flint-explore", "account-workflows-codify", "driftwood-web-r8suyU"})
	updated, _ := m.Update(spawnAbortMsg{Refused: spawn.PreflightResult{Gone: []string{"fen-flint-explore"}}})
	rm := updated.(Model)

	if rm.IsSessionSelected("fen-flint-explore") {
		t.Error("the gone session must be pruned from the selection")
	}
	for _, s := range []string{"account-workflows-codify", "driftwood-web-r8suyU"} {
		if !rm.IsSessionSelected(s) {
			t.Errorf("the survivor %q must stay marked (a second Enter proceeds with survivors)", s)
		}
	}
	if rm.SelectedSessionCount() != 2 {
		t.Errorf("selection count = %d, want 2 (gone pruned, survivors kept)", rm.SelectedSessionCount())
	}
	if !rm.MultiSelectActive() {
		t.Error("prune must stay in multi-select mode")
	}
	view := ansi.Strip(listView(rm))
	if !strings.Contains(view, goneBadge) {
		t.Errorf("the rendered list must show the %q badge on the gone row:\n%s", goneBadge, view)
	}
}

func TestBurstPreflightAbort_MultipleGoneAllNamed(t *testing.T) {
	m := newPendingBurstModel(t, []string{"s1", "s2", "s3", "s4"})
	updated, _ := m.Update(spawnAbortMsg{Refused: spawn.PreflightResult{Gone: []string{"s2", "s4"}}})
	rm := updated.(Model)

	if want := "'s2', 's4' are gone — nothing opened"; rm.abortBannerText != want {
		t.Errorf("abortBannerText = %q, want %q (both named, plural verb)", rm.abortBannerText, want)
	}
	for _, s := range []string{"s2", "s4"} {
		if _, ok := rm.goneFlagged[s]; !ok {
			t.Errorf("both gone sessions must be flagged; %q missing from %v", s, rm.goneFlagged)
		}
		if rm.IsSessionSelected(s) {
			t.Errorf("both gone sessions must be pruned; %q still marked", s)
		}
	}
	for _, s := range []string{"s1", "s3"} {
		if !rm.IsSessionSelected(s) {
			t.Errorf("the survivor %q must stay marked", s)
		}
	}
}

func TestBurstPreflightAbort_EscDismissesWithoutExitingMode(t *testing.T) {
	m := newPendingBurstModel(t, []string{"fen-flint-explore", "account-workflows-codify"})
	updated, _ := m.Update(spawnAbortMsg{Refused: spawn.PreflightResult{Gone: []string{"fen-flint-explore"}}})
	rm := updated.(Model)
	if rm.abortBannerText == "" || len(rm.goneFlagged) == 0 {
		t.Fatal("precondition: the abort banner + gone flags must be set")
	}

	after, _ := rm.updateSessionList(tea.KeyPressMsg{Code: tea.KeyEscape})
	am := after.(Model)

	if am.abortBannerText != "" {
		t.Errorf("Esc must clear the abort banner text; got %q", am.abortBannerText)
	}
	if len(am.goneFlagged) != 0 {
		t.Errorf("Esc must clear the gone flags; got %v", am.goneFlagged)
	}
	if !am.MultiSelectActive() {
		t.Error("Esc dismissing the abort banner must STAY in multi-select mode")
	}
	if !am.IsSessionSelected("account-workflows-codify") {
		t.Error("the survivor must stay marked after dismissal")
	}
	am.termWidth = 120
	if footer := footerVisible(renderSessionsFooter(hintsOf(am.footerEntries()), am.themeState.active.Border, am.contentWidth(), am.themeState.active, am.colourless)); !strings.Contains(footer, "m toggle") {
		t.Errorf("after dismissal the multi-select footer must render (missing 'm toggle'):\n%s", footer)
	}

	after2, _ := am.updateSessionList(tea.KeyPressMsg{Code: tea.KeyEscape})
	am2 := after2.(Model)
	if am2.MultiSelectActive() {
		t.Error("a second Esc (no abort banner) must exit multi-select mode")
	}
}

func TestBurstPreflight_ASessionNotAnsweringIsNeverCalledGone(t *testing.T) {
	presence := func(found map[string]spawn.Presence) func(string) spawn.Presence {
		return func(name string) spawn.Presence { return found[name] }
	}
	marked := func(t *testing.T, resolution spawn.Resolution, found map[string]spawn.Presence) (Model, *spawntest.FakeAdapter) {
		t.Helper()
		ack := &spawntest.FakeAckChannel{}
		adapter := &spawntest.FakeAdapter{Ack: ack}
		m := NewModelWithSessions(sessionsFromNames([]string{"alpha", "bravo", "charlie"}))
		wireBurstSeams(&m, adapter, resolution, presence(found), ack)
		m = enterMultiSelectEmpty(t, m)
		for i := range 3 {
			m = markRow(t, m, i)
		}
		return resolveDetection(t, m, ghosttyIdentity()), adapter
	}

	for name, resolution := range map[string]spawn.Resolution{
		"where windows open":  spawn.ResolutionNative,
		"where none can open": spawn.ResolutionUnsupported,
	} {
		t.Run(name, func(t *testing.T) {
			m, adapter := marked(t, resolution, map[string]spawn.Presence{"alpha": spawn.Gone, "bravo": spawn.NotAnswering})
			m, cmd := pressEnter(t, m)
			m = deliver(t, m, cmd())

			if want := "'alpha' is gone, 'bravo' is not answering — nothing opened"; m.abortBannerText != want {
				t.Errorf("the banner says %q, want %q", m.abortBannerText, want)
			}
			if m.IsSessionSelected("alpha") || !m.IsSessionSelected("bravo") || !m.IsSessionSelected("charlie") {
				t.Errorf("marked %v, want bravo and charlie: a second Enter asks bravo again", m.selectedSessions)
			}
			if _, badged := m.goneFlagged["bravo"]; badged || len(m.goneFlagged) != 1 {
				t.Errorf("badged gone %v, want alpha alone", m.goneFlagged)
			}
			if len(adapter.Calls) != 0 || m.BurstPending() || m.Selected() != "" {
				t.Errorf("%d windows opened, pending %v, selected %q; want nothing opened", len(adapter.Calls), m.BurstPending(), m.Selected())
			}
		})
	}

	t.Run("Esc while the pre-flight waits on one says nothing of the terminal", func(t *testing.T) {
		m, _ := marked(t, spawn.ResolutionUnsupported, nil)
		m, cmd := pressEnter(t, m)
		m, _ = pressKeys(m, keyEsc)
		if m = deliver(t, m, cmd()); m.flashText != "" || m.BurstPending() || !m.MultiSelectActive() {
			t.Errorf("flash %q, pending %v, multi-select %v; want the marks back, nothing said", m.flashText, m.BurstPending(), m.MultiSelectActive())
		}
	})
}

// Each message names a session as its row does.
func TestBurstMessages_NameASessionByItsLabel(t *testing.T) {
	sessions := []Session{{Name: "alpha", Label: "api work"}, {Name: "bravo", Label: "docs site"}, {Name: "charlie"}}
	picking := func(t *testing.T) Model {
		t.Helper()
		m := enterMultiSelectEmpty(t, NewModelWithSessions(sessions))
		for i := range sessions {
			m = markRow(t, m, i)
		}
		m.burstPending = true
		return m
	}

	t.Run("one gone and one not answering", func(t *testing.T) {
		m := deliver(t, picking(t), spawnAbortMsg{Refused: spawn.PreflightResult{Gone: []string{"alpha", "charlie"}, NotAnswering: []string{"bravo"}}})
		if want := "'api work', 'charlie' are gone, 'docs site' is not answering — nothing opened"; m.abortBannerText != want {
			t.Errorf("the banner says %q, want %q", m.abortBannerText, want)
		}
		if _, badged := m.goneFlagged["alpha"]; !badged || m.IsSessionSelected("alpha") || !m.IsSessionSelected("bravo") {
			t.Errorf("badged %v, marked %v; want alpha gone and unmarked by its name", m.goneFlagged, m.selectedSessions)
		}
	})

	t.Run("a window that failed", func(t *testing.T) {
		m, _ := injectComplete(t, picking(t), spawnCompleteMsg{Results: []spawn.WindowResult{
			{Session: "alpha", Ack: spawn.AckTimeout, Result: spawn.Success("")},
			{Session: "bravo", Ack: spawn.AckConfirmed, Result: spawn.Success("")},
		}})
		if want := "'api work' failed to open — others left open"; m.flashText != want {
			t.Errorf("it says %q, want %q", m.flashText, want)
		}
	})
}
