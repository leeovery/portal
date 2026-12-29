package tui

import (
	"cmp"
	"errors"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/spawn"
)

// m picks on every terminal, whether or not Portal can open windows there, and both the
// help and the footer say so.
func TestPickingWorksOnEveryTerminal(t *testing.T) {
	inFlight := NewModelWithSessions(twoFlatSessions())
	inFlight.detectDispatched = true
	for name, m := range map[string]Model{
		"one that opens windows":        unsupportedResolvedModel(t, ghosttyIdentity()),
		"a named one that doesn't":      unsupportedResolvedModel(t, appleTerminalIdentity()),
		"a remote connection":           unsupportedResolvedModel(t, spawn.Identity{}),
		"one Portal can't tell":         unsupportedResolvedModel(t, spawn.Identity{Unsure: true}),
		"one it is still to hear about": inFlight,
	} {
		t.Run(name, func(t *testing.T) {
			if footer := footerVisible(sessionsFooterOf(widened(m))); !strings.Contains(footer, "m multi") {
				t.Errorf("the footer reads %q, want m in it", footer)
			}
			if help := footerVisible(helpModalBody(m.sessionsHelpKeymap(), testDarkTheme(t), false)); !strings.Contains(help, "Multi-select mode") {
				t.Errorf("the help reads\n%s\nwant m in it", help)
			}
			m = pressSession(t, m, pressM)
			if !m.MultiSelectActive() || m.SelectedSessionCount() != 1 || m.flashText != "" || len(m.failures.untold) != 0 {
				t.Errorf("m: picking %v with %d, saying %q and %v; want one picked and nothing said", m.MultiSelectActive(), m.SelectedSessionCount(), m.flashText, m.failures.untold)
			}
		})
	}
}

// The band that names the terminal stands under what passes, on two rows, each its own
// warning.
func TestTheTerminalsBandKeepsItsWordsUnderAFlash(t *testing.T) {
	m := resizedTo(t, unsupportedResolvedModel(t, appleTerminalIdentity()), 120, 40)
	standing := bandText(m)
	if !strings.Contains(standing, "unsupported terminal — Apple Terminal · com.apple.Terminal") || !strings.Contains(standing, "see docs") {
		t.Fatalf("the band reads %q, want the terminal named beside where to read of it", standing)
	}

	m.setFlash("a flash")
	rows := strings.Split(ansi.Strip(m.renderSessionBandSlot()), "\n")
	if len(rows) != 4 || !strings.Contains(rows[0], "⚠ a flash") ||
		strings.TrimSpace(rows[1]) != "" || flattenNoticeBand(rows[2]) != standing || strings.TrimSpace(rows[3]) != "" {
		t.Errorf("the bands read\n%s\nwant the flash, then %q, a blank under each", strings.Join(rows, "\n"), standing)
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
