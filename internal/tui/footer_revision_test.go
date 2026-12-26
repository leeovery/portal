package tui

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
)

const (
	wantSessionsFooterCluster = "⏎ open   ␣ preview   s order   g groups   n new   / find   m pick several   z snooze"
	wantFooterHelpAnchor      = "? help"
)

func footerRowVisible(t *testing.T, footer string) string {
	t.Helper()
	lines := strings.Split(footer, "\n")
	if len(lines) != 2 {
		t.Fatalf("a condensed footer must be 2 rows (rule + key row), got %d:\n%s", len(lines), footer)
	}
	return footerVisible(lines[1])
}

func splitFooterRow(row string) (cluster, anchor string) {
	if trimmed := strings.TrimRight(row, " "); strings.HasSuffix(trimmed, wantFooterHelpAnchor) {
		return strings.TrimRight(strings.TrimSuffix(trimmed, wantFooterHelpAnchor), " "), wantFooterHelpAnchor
	}
	return strings.TrimRight(row, " "), ""
}

// sessionsFooterAt is the list's footer w cells wide, over every key
// its list names.
func sessionsFooterAt(t *testing.T, w int) string {
	t.Helper()
	return renderSessionsFooter(sessionsFooterKeys(), w, testDarkTheme(t), false)
}

func TestFooterRevision_SessionsPinnedCopy(t *testing.T) {
	cluster, anchor := splitFooterRow(footerRowVisible(t, sessionsFooterAt(t, referenceFooterWidth)))
	if cluster != wantSessionsFooterCluster || anchor != wantFooterHelpAnchor {
		t.Errorf("the footer reads %q and %q, want %q and %q", cluster, anchor, wantSessionsFooterCluster, wantFooterHelpAnchor)
	}
}

// A narrower footer loses its keys one at a time, whole, the least wanted first, and
// its help key last of all.
func TestFooterRevision_SessionsKeysGoLeastWantedFirst(t *testing.T) {
	previous := wantSessionsFooterCluster
	wanted := []string{"⏎ open", "␣ preview", "s order", "g groups", "n new", "z snooze", "/ find", "m pick several"}
	for w := referenceFooterWidth; w >= 0; w-- {
		footer := sessionsFooterAt(t, max(w, 1))
		for i, line := range strings.Split(footer, "\n") {
			if got := lipgloss.Width(line); got != max(w, 1) {
				t.Fatalf("line %d of the footer for %d cells is %d wide", i, w, got)
			}
		}
		cluster, anchor := splitFooterRow(footerRowVisible(t, footer))
		if cluster != previous {
			goes := wanted[len(wanted)-1]
			wanted = wanted[:len(wanted)-1]
			if want := strings.Join(slices.DeleteFunc(strings.Split(previous, "   "), func(key string) bool { return key == goes }), "   "); cluster != want {
				t.Fatalf("at %d cells the footer reads %q after %q, want %q alone gone", w, cluster, previous, goes)
			}
			previous = cluster
		}
		if fits := w >= len(wantFooterHelpAnchor); (anchor != "") != fits {
			t.Fatalf("at %d cells the footer's help reads %q", w, anchor)
		}
	}
	if previous != "" {
		t.Errorf("the narrowest footer still names %q", previous)
	}
}

func footerRevisionSessionsModel(t *testing.T, colourless bool) Model {
	t.Helper()
	m := NewModelWithSessions([]Session{
		{Name: "alpha"},
		{Name: "bravo"},
	})
	m.termWidth = referenceFooterWidth + 2*Hinset
	m.termHeight = 30 + 2*Vinset
	m.colourless = colourless
	m.applySessionListSize()
	if got := m.contentWidth(); got != referenceFooterWidth {
		t.Fatalf("fixture: content width is %d, want the reference %d", got, referenceFooterWidth)
	}
	return m
}

// sessionsFooterOf is the footer m's list draws.
func sessionsFooterOf(m Model) string {
	return renderSessionsFooter(m.footerEntries(), m.contentWidth(), m.themeState.active, m.colourless)
}

func keymapHasKey(entries []keymapEntry, key string) bool {
	for _, e := range entries {
		if e.Key == key {
			return true
		}
	}
	return false
}

// Without colour neither the footer nor help names the theme picker, which needs
// it.
func TestFooterRevision_BlockedThemeKeyFilteredInLockstep(t *testing.T) {
	for name, colourless := range map[string]bool{"coloured": false, "colourless": true} {
		t.Run(name, func(t *testing.T) {
			m := footerRevisionSessionsModel(t, colourless)
			if got := keymapHasKey(m.sessionsHelpKeymap(), "t"); got == colourless {
				t.Errorf("the keymap lists t: %t", got)
			}
			if row := footerRowVisible(t, renderSessionsFooter(keysNamed(m.sessionsHelpKeymap(), emptyListKeys), m.contentWidth(), m.themeState.active, colourless)); strings.Contains(row, "t theme") == colourless {
				t.Errorf("the footer of an empty list reads %q", row)
			}
			m.modal = modalHelp
			if help := footerVisible(m.viewSessionList()); strings.Contains(help, "Theme picker") == colourless {
				t.Errorf("help reads:\n%s", help)
			}
		})
	}
}

// widened is m with room for every key its footer names.
func widened(m Model) Model {
	m.termWidth = referenceFooterWidth + 2*Hinset
	return m
}

func TestFooterRevision_BlockedMultiKeyFilteredInLockstep(t *testing.T) {
	th := testDarkTheme(t)

	supported := unsupportedResolvedModel(t, ghosttyIdentity())
	if !keymapHasKey(supported.sessionsHelpKeymap(), "m") {
		t.Fatal("precondition: a supported terminal must keep the m entry")
	}
	supportedRow := footerRowVisible(t, sessionsFooterOf(widened(supported)))
	if !strings.Contains(supportedRow, "m pick several") {
		t.Errorf("a supported terminal's footer must carry `m pick several`:\n%s", supportedRow)
	}

	blocked := unsupportedResolvedModel(t, appleTerminalIdentity())
	if !blocked.DetectUnsupported() || blocked.multiSelectMode {
		t.Fatal("precondition: the fixture must resolve unsupported and not be in multi-select")
	}
	if keymapHasKey(blocked.sessionsHelpKeymap(), "m") {
		t.Error("the call-site keymap must DROP m on a resolved-unsupported terminal")
	}
	blockedRow := footerRowVisible(t, sessionsFooterOf(widened(blocked)))
	if strings.Contains(blockedRow, "m pick several") {
		t.Errorf("the blocked footer still advertises `m pick several` (footer and help filter in lockstep):\n%s", blockedRow)
	}
	if body := footerVisible(helpModalBody(blocked.sessionsHelpKeymap(), th, false)); strings.Contains(body, "Pick several to open") {
		t.Errorf("the blocked help body still lists the multi-select row:\n%s", body)
	}
}

func TestFooterRevision_StaticDescriptorUnfiltered(t *testing.T) {
	want := sessionsKeymap()

	assertStatic := func(t *testing.T, state string) {
		t.Helper()
		if got := sessionsKeymap(); !reflect.DeepEqual(got, want) {
			t.Errorf("[%s] the static descriptor changed:\ngot  %+v\nwant %+v", state, got, want)
		}
		for _, key := range []string{"t", "m"} {
			if !keymapHasKey(sessionsKeymap(), key) {
				t.Errorf("[%s] the static descriptor must always carry %q", state, key)
			}
		}
	}

	if blocked := footerRevisionSessionsModel(t, true); keymapHasKey(blocked.sessionsHelpKeymap(), "t") {
		t.Fatal("precondition: NO_COLOR must strip t from the call-site keymap")
	}
	assertStatic(t, "theme blocked")

	if blocked := unsupportedResolvedModel(t, appleTerminalIdentity()); keymapHasKey(blocked.sessionsHelpKeymap(), "m") {
		t.Fatal("precondition: an unsupported terminal must strip m from the call-site keymap")
	}
	assertStatic(t, "multi blocked")
}
