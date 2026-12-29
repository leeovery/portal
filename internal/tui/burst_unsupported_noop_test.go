package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/spawn"
	"github.com/leeovery/portal/internal/spawntest"
)

func wireUnsupportedBurstSeams(m *Model, adapter spawn.Adapter, ack spawn.AckChannelFull) {
	m.detector = &fakeDetector{identity: appleTerminalIdentity()}
	m.resolve = func(spawn.Identity) (spawn.Adapter, spawn.Resolution) {
		return adapter, spawn.ResolutionUnsupported
	}
	m.presence = allPresent
	m.ackChannel = ack
	m.spawnExe = func() (string, error) { return "/abs/portal", nil }
	m.spawnEnv = func() (spawn.WindowEnvironment, error) {
		return spawn.WindowEnvironment{Set: []string{"PATH=/usr/bin"}}, nil
	}
}

func markTwo(t *testing.T, m Model) Model {
	t.Helper()
	m = enterMultiSelectEmpty(t, m)
	m = markRow(t, m, 0)
	m = markRow(t, m, 1)
	if m.SelectedSessionCount() != 2 {
		t.Fatalf("precondition: 2 marked, got %d", m.SelectedSessionCount())
	}
	return m
}

// refusedEnter presses Enter on a burst no window can open for, and lands what
// its pre-flight found.
func refusedEnter(t *testing.T, m Model) Model {
	t.Helper()
	m, cmd := pressEnter(t, m)
	return landPreflight(t, m, cmd)
}

// landPreflight runs cmd, the pre-flight of a burst no window can open for: the
// picker is held for it, with no count of windows on show.
func landPreflight(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	if !m.BurstPending() || cmd == nil {
		t.Fatalf("burst pending %v, pre-flight started %v; want the picker held for it", m.BurstPending(), cmd != nil)
	}
	if view := ansi.Strip(m.viewSessionList()); strings.Contains(view, "Opening") {
		t.Errorf("the picker says it is opening windows it can't:\n%s", view)
	}
	return deliver(t, m, cmd())
}

func assertAtomicNoOp(t *testing.T, m Model, adapter *spawntest.FakeAdapter) {
	t.Helper()
	if m.BurstPending() {
		t.Error("unsupported N≥2 Enter must NOT enter burst-pending (atomic no-op)")
	}
	if m.burstPipe != nil {
		t.Error("unsupported N≥2 Enter must construct NO burst pipe")
	}
	if len(adapter.Calls) != 0 {
		t.Errorf("unsupported N≥2 Enter must call NO adapter method; OpenWindow calls = %d", len(adapter.Calls))
	}
	if m.Selected() != "" {
		t.Errorf("unsupported N≥2 Enter must NOT self-attach; Selected() = %q, want empty", m.Selected())
	}
	if !m.MultiSelectActive() {
		t.Error("unsupported N≥2 Enter must stay in multi-select mode")
	}
	if m.SelectedSessionCount() != 2 {
		t.Errorf("the selection must be INTACT after the no-op (no prune); count = %d, want 2", m.SelectedSessionCount())
	}
	for _, name := range []string{"alpha", "bravo"} {
		if !m.IsSessionSelected(name) {
			t.Errorf("marked session %q must remain marked after the no-op (nothing was gone, only unsupported)", name)
		}
	}
}

// Enter on several where Portal can't open windows opens nothing and keeps every mark. It
// says why on a line of a phone's, in amber, until it has been read: the first Esc is for
// that alone, and the next leaves the pick.
func TestEnterOnSeveralWhereNoWindowOpens(t *testing.T) {
	for name, tt := range map[string]struct {
		id   spawn.Identity
		want string
	}{
		"a named terminal":         {appleTerminalIdentity(), "can't open new windows in Apple Terminal — nothing opened"},
		"a remote connection":      {spawn.Identity{}, "can't open new windows over a remote connection — nothing opened"},
		"a terminal it can't tell": {spawn.Identity{Unsure: true}, "can't tell which terminal Portal is running in — nothing opened"},
	} {
		t.Run(name, func(t *testing.T) {
			ack := &spawntest.FakeAckChannel{}
			adapter := &spawntest.FakeAdapter{Ack: ack}
			m := resizedTo(t, NewModelWithSessions([]Session{{Name: "alpha"}, {Name: "bravo"}}), 73, 36)
			wireUnsupportedBurstSeams(&m, adapter, ack)
			m = resolveDetection(t, markTwo(t, m), tt.id)
			if !m.DetectUnsupported() {
				t.Fatal("precondition: the terminal must resolve unsupported")
			}

			m = refusedEnter(t, m)

			assertAtomicNoOp(t, m, adapter)
			assertRefusedToOpen(t, m, tt.want)
			role, _, _ := m.passingClaim()
			if rows := bandLines(t, tt.want, m.contentWidth()); role != bandWarning || len(rows) != 1 {
				t.Errorf("it is said as %v on %d rows, want a warning on one", role, len(rows))
			}
			if m, _ = pressKeys(m, keyEsc); !m.MultiSelectActive() || m.SelectedSessionCount() != 2 {
				t.Error("the Esc that answers it left the pick too")
			}
			if m, _ = pressKeys(m, keyEsc); m.MultiSelectActive() {
				t.Error("the next Esc left the pick up")
			}
		})
	}
}

// assertRefusedToOpen holds m to say why it opened nothing, and only in what lasts until
// it is read.
func assertRefusedToOpen(t *testing.T, m Model, want string) {
	t.Helper()
	if len(m.failures.untold) != 1 || m.failures.untold[0].Error() != want || m.flashText != "" {
		t.Errorf("it says %q, and %q in passing; want %q alone, until it is read", m.failures.untold, m.flashText, want)
	}
}

func TestBurstUnsupported_DeferredThenUnsupported(t *testing.T) {
	sessions := []Session{
		{Name: "alpha"},
		{Name: "bravo"},
	}
	ack := &spawntest.FakeAckChannel{}
	adapter := &spawntest.FakeAdapter{Ack: ack}
	m := NewModelWithSessions(sessions)
	wireUnsupportedBurstSeams(&m, adapter, ack)
	m.detectDispatched = true

	m = markTwo(t, m)
	m, cmd := pressEnter(t, m)

	if m.BurstPending() {
		t.Fatal("N≥2 Enter while detection is in flight must DEFER, not act")
	}
	if len(m.failures.untold) != 0 {
		t.Errorf("it says %q while the Enter waits for detection, want nothing", m.failures.untold)
	}
	if len(adapter.Calls) != 0 {
		t.Fatalf("no adapter call while detection is in flight, got %d", len(adapter.Calls))
	}
	if cmd != nil {
		t.Error("detection already in flight → no new detection cmd (nil)")
	}

	updated, cmd2 := m.Update(terminalDetectedMsg{identity: appleTerminalIdentity()})
	m = landPreflight(t, updated.(Model), cmd2)

	assertAtomicNoOp(t, m, adapter)
	assertRefusedToOpen(t, m, "can't open new windows in Apple Terminal — nothing opened")
}

func TestBurstUnsupported_SupportedStillDispatches(t *testing.T) {
	sessions := []Session{
		{Name: "alpha"},
		{Name: "bravo"},
	}
	ack := &spawntest.FakeAckChannel{}
	adapter := &spawntest.FakeAdapter{Ack: ack}
	m := NewModelWithSessions(sessions)
	wireBurstSeams(&m, adapter, spawn.ResolutionNative, allPresent, ack)
	m = resolveDetection(t, m, ghosttyIdentity())
	if m.DetectUnsupported() {
		t.Fatal("precondition: ghostty must resolve native (supported)")
	}

	m = markTwo(t, m)
	m, cmd := pressEnter(t, m)

	if !m.BurstPending() {
		t.Error("a supported N≥2 Enter must still dispatch the burst (unchanged)")
	}
	if m.flashText != "" {
		t.Errorf("a supported dispatch must set NO flash; flashText = %q", m.flashText)
	}

	m = drainBatchToModel(t, m, cmd)
	if len(adapter.Calls) != 1 {
		t.Errorf("the supported burst must open the one external window; OpenWindow calls = %d, want 1", len(adapter.Calls))
	}
}
