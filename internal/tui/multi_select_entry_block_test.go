package tui

import (
	"cmp"
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/spawn"
)

func TestMultiSelectBlockedFlashText(t *testing.T) {
	tests := []struct {
		name string
		id   spawn.Identity
		want string
	}{
		{
			name: "NULL identity (remote/mosh)",
			id:   spawn.Identity{},
			want: "multi-select isn't available over a remote connection",
		},
		{
			name: "unsure NULL identity (detection couldn't tell)",
			id:   spawn.Identity{Unsure: true},
			want: "multi-select isn't available: can't tell which terminal Portal is running in",
		},
		{
			name: "named undriven identity",
			id:   appleTerminalIdentity(),
			want: "multi-select isn't available on this terminal",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := multiSelectBlockedFlashText(tc.id); got != tc.want {
				t.Errorf("multiSelectBlockedFlashText() = %q, want %q", got, tc.want)
			}
			if strings.Contains(multiSelectBlockedFlashText(tc.id), flashWarningGlyph) {
				t.Errorf("the block flash text must NOT embed the ⚠ glyph (the warning band prepends it): %q", multiSelectBlockedFlashText(tc.id))
			}
			if strings.Contains(multiSelectBlockedFlashText(tc.id), "nothing opened") {
				t.Errorf("a pre-emptive block attempts nothing → NO `— nothing opened` suffix: %q", multiSelectBlockedFlashText(tc.id))
			}
		})
	}
}

func TestMultiSelectEntryBlock_NamedUnsupported(t *testing.T) {
	m := unsupportedResolvedModel(t, appleTerminalIdentity())
	if !m.DetectUnsupported() {
		t.Fatal("precondition: com.apple.Terminal must resolve unsupported")
	}

	m = pressSession(t, m, pressM)

	if m.MultiSelectActive() {
		t.Error("m on a resolved-unsupported terminal must NOT enter multi-select")
	}
	if got := m.SelectedSessionCount(); got != 0 {
		t.Errorf("blocked m must mark nothing; SelectedSessionCount = %d, want 0", got)
	}
	const want = "multi-select isn't available on this terminal"
	if m.flashText != want {
		t.Errorf("flashText = %q, want %q (named block flash)", m.flashText, want)
	}
}

func TestMultiSelectEntryBlock_NullRemote(t *testing.T) {
	m := unsupportedResolvedModel(t, spawn.Identity{})
	if !m.DetectUnsupported() {
		t.Fatal("precondition: a NULL identity must resolve unsupported")
	}

	m = pressSession(t, m, pressM)

	if m.MultiSelectActive() {
		t.Error("m on a resolved NULL/remote terminal must NOT enter multi-select")
	}
	if got := m.SelectedSessionCount(); got != 0 {
		t.Errorf("blocked m must mark nothing; SelectedSessionCount = %d, want 0", got)
	}
	const want = "multi-select isn't available over a remote connection"
	if m.flashText != want {
		t.Errorf("flashText = %q, want %q (NULL/remote block flash)", m.flashText, want)
	}
}

func TestMultiSelectEntryBlock_FlashClearsOnNextActionableKey(t *testing.T) {
	m := unsupportedResolvedModel(t, appleTerminalIdentity())
	m = pressSession(t, m, pressM)
	if m.flashText == "" {
		t.Fatal("precondition: blocked m must set the flash before the clear")
	}

	m = pressSession(t, m, tea.KeyPressMsg{Code: tea.KeyDown})

	if m.flashText != "" {
		t.Errorf("the block flash must clear on the next actionable key; flashText = %q, want empty", m.flashText)
	}
}

// The flash doesn't name the terminal, so the band that does stands under it, as 1.1.5
// had them on two rows, each its own warning.
func TestMultiSelectEntryBlock_NamedTwoRowCoRender(t *testing.T) {
	m := resizedTo(t, unsupportedResolvedModel(t, appleTerminalIdentity()), 120, 40)
	standing := bandText(m)
	if !strings.Contains(standing, "unsupported terminal — Apple Terminal · com.apple.Terminal") || !strings.Contains(standing, "see docs") {
		t.Fatalf("the band reads %q, want the terminal named beside where to read of it", standing)
	}

	m = pressSession(t, m, pressM)
	rows := strings.Split(ansi.Strip(m.renderSessionBandSlot()), "\n")
	if len(rows) != 4 || !strings.Contains(rows[0], "⚠ multi-select isn't available on this terminal") || strings.Contains(rows[0], "Apple Terminal") ||
		strings.TrimSpace(rows[1]) != "" || flattenNoticeBand(rows[2]) != standing || strings.TrimSpace(rows[3]) != "" {
		t.Errorf("m has the bands\n%s\nwant the flash, then %q, a blank under each", strings.Join(rows, "\n"), standing)
	}

	m.clearFlash()
	if got := flattenNoticeBand(m.renderSessionBandSlot()); got != standing {
		t.Errorf("the bands read %q once the flash has gone, want %q alone", got, standing)
	}
}

// The terminal's band stands under what passes only where it would stand itself, and
// where the two leave the list its room.
func TestTheTerminalsBandUnderWhatPasses(t *testing.T) {
	unsupported := func(m *Model) {
		m.detectIdentity, m.detectResolution, m.detectResolved = appleTerminalIdentity(), spawn.ResolutionUnsupported, true
	}
	flash := func(m *Model) { m.setFlash("a flash") }
	for name, tt := range map[string]struct {
		has    []func(*Model)
		height int
		both   bool
	}{
		"a flash":                        {has: []func(*Model){flash}, both: true},
		"a failure":                      {has: []func(*Model){func(m *Model) { m.failures.add(errors.New("a failure")) }}, both: true},
		"picking":                        {has: []func(*Model){flash, func(m *Model) { m.multiSelectMode = true }}},
		"start-up warnings":              {has: []func(*Model){flash, func(m *Model) { m.bufferedWarnings = []BootstrapWarning{{Lines: []string{"a warning"}}} }}},
		"one opening":                    {has: []func(*Model){flash, func(m *Model) { m.opening.name, m.opening.said = "portal-abc", true }}},
		"the least screen that has both": {has: []func(*Model){flash}, height: 17, both: true},
		"a screen too short for both":    {has: []func(*Model){flash}, height: 16},
	} {
		t.Run(name, func(t *testing.T) {
			m := resizedTo(t, byGroupWithoutGroups(t), 120, cmp.Or(tt.height, 40))
			unsupported(&m)
			for _, has := range tt.has {
				has(&m)
			}
			if got := strings.Contains(flattenNoticeBand(m.renderSessionBandSlot()), "Apple Terminal"); got != tt.both {
				t.Errorf("the terminal is named %v, want %v:\n%s", got, tt.both, ansi.Strip(m.renderSessionBandSlot()))
			}
			if shared, bands := m.sharedRows(), m.sessionBandHeight(); tt.both && shared-bands < listFloor {
				t.Errorf("%d rows of bands leave the list %d", bands, shared-bands)
			}
		})
	}
}

func TestMultiSelectEntryBlock_RepeatedMReBlocks(t *testing.T) {
	m := unsupportedResolvedModel(t, appleTerminalIdentity())
	m = pressSession(t, m, pressM)
	m = pressSession(t, m, pressM)

	if m.MultiSelectActive() {
		t.Error("a repeated m on an unsupported terminal must keep the mode closed")
	}
	const want = "multi-select isn't available on this terminal"
	if m.flashText != want {
		t.Errorf("flashText = %q, want %q (clear-then-reflash on the second press)", m.flashText, want)
	}
}

func TestMultiSelectEntryBlock_InFlightStillEnters(t *testing.T) {
	m, _ := dispatchWarmDetection(t, &fakeDetector{identity: appleTerminalIdentity()}, nativeResolve())
	if !m.DetectDispatched() {
		t.Fatal("precondition: detection must be dispatched (in flight)")
	}
	if m.DetectResolved() {
		t.Fatal("precondition: detection must still be in flight (not resolved)")
	}
	if m.DetectUnsupported() {
		t.Fatal("precondition: DetectUnsupported must be false while detection is in flight")
	}

	m = pressSession(t, m, pressM)

	if !m.MultiSelectActive() {
		t.Error("m during the async in-flight window must still enter multi-select (A1 backstop path)")
	}
}

func TestMultiSelectEntryBlock_WithInitialMultiSelectNotGated(t *testing.T) {
	id := appleTerminalIdentity()
	m := New(fakeLister{},
		WithProjectStore(stubProjectStore{}),
		WithInitialMultiSelect([]string{"alpha"}),
		WithInitialDetection(&id),
	)
	if !m.DetectUnsupported() {
		t.Fatal("precondition: the seeded Apple Terminal identity must resolve unsupported")
	}
	if !m.multiSelectMode {
		t.Error("WithInitialMultiSelect must open the mode regardless of detection state (construction seam not gated)")
	}
}

func TestMultiSelectEntryBlock_SupportedEntersNoFlash(t *testing.T) {
	m := unsupportedResolvedModel(t, ghosttyIdentity())
	if m.DetectUnsupported() {
		t.Fatal("precondition: ghostty must resolve native (supported)")
	}

	m = pressSession(t, m, pressM)

	if !m.MultiSelectActive() {
		t.Error("m on a supported terminal must enter multi-select")
	}
	if m.flashText != "" {
		t.Errorf("a supported entry must set NO flash; flashText = %q", m.flashText)
	}
}
