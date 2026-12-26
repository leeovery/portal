package tui

import (
	"context"
	"log/slog"
	"slices"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/spawn"
)

// 64 comfortably exceeds any realistic marked-set, so the terminal event's
// naked send always finds buffer space or a waiting receiver.
const burstProgressBufferSize = 64

// Exactly one terminal event (Done=true) is sent, last, before the channel
// closes, carrying either Refused (pre-flight abort — nothing spawned) or the outcome.
type burstProgress struct {
	DoneCount int
	Total     int

	Done       bool
	Batch      string
	Results    []spawn.WindowResult
	Identity   spawn.Identity
	Resolution spawn.Resolution
	Refused    spawn.PreflightResult
	Err        error
}

type spawnProgressMsg struct {
	Done  int
	Total int
}

type spawnCompleteMsg struct {
	Batch      string
	Results    []spawn.WindowResult
	Identity   spawn.Identity
	Resolution spawn.Resolution
	Err        error
}

type spawnAbortMsg struct {
	Refused spawn.PreflightResult
}

// spawnUnsupportedMsg is a burst whose sessions all answer, on a terminal Portal
// can't open windows in.
type spawnUnsupportedMsg struct{}

type burstChannelClosedMsg struct{}

type burstProgressPipe struct {
	ch chan burstProgress
}

func newBurstProgressPipe() *burstProgressPipe {
	return &burstProgressPipe{ch: make(chan burstProgress, burstProgressBufferSize)}
}

func (p *burstProgressPipe) start(ctx context.Context, run func(ctx context.Context, emit func(burstProgress))) {
	go func() {
		defer close(p.ch)
		run(ctx, func(ev burstProgress) { p.send(ctx, ev) })
	}()
}

// The terminal event must be a naked send: guarding it with ctx races ctx.Done
// on cancel and leaves the picker permanently input-locked. It cannot block —
// last send before the deferred close, with a receiver consuming.
func (p *burstProgressPipe) send(ctx context.Context, ev burstProgress) {
	if ev.Done {
		p.ch <- ev
		return
	}
	select {
	case p.ch <- ev:
	case <-ctx.Done():
	}
}

func (p *burstProgressPipe) receiver() tea.Cmd {
	return func() tea.Msg {
		ev, ok := <-p.ch
		if !ok {
			return burstChannelClosedMsg{}
		}
		if ev.Done {
			if ev.Refused.Refused() {
				return spawnAbortMsg{Refused: ev.Refused}
			}
			return spawnCompleteMsg{
				Batch:      ev.Batch,
				Results:    ev.Results,
				Identity:   ev.Identity,
				Resolution: ev.Resolution,
				Err:        ev.Err,
			}
		}
		return spawnProgressMsg{Done: ev.DoneCount, Total: ev.Total}
	}
}

type burstRunner struct {
	burster    *spawn.Burster
	ackChannel spawn.AckChannelFull
	presence   func(string) spawn.Presence
	external   []string
	trigger    string
	identity   spawn.Identity
	resolution spawn.Resolution
	logger     *slog.Logger
}

func (r burstRunner) run(ctx context.Context, emit func(burstProgress)) {
	all := append(slices.Clone(r.external), r.trigger)
	if refused := spawn.Preflight(all, r.presence); refused.Refused() {
		emit(burstProgress{Done: true, Refused: refused})
		return
	}
	batch, results, err := r.burster.Run(ctx, spawn.AttachSurfaces(r.external), nil, func(done, total int) {
		emit(burstProgress{DoneCount: done, Total: total})
	})
	if err := r.ackChannel.Clean(batch); err != nil {
		spawn.LogAckCleanFailed(r.logger, batch, err)
	}
	emit(burstProgress{
		Done:       true,
		Batch:      batch,
		Results:    results,
		Identity:   r.identity,
		Resolution: r.resolution,
		Err:        err,
	})
}

// WithPresence asks a marked session, as a burst's pre-flight does, whether it
// is there to open.
func WithPresence(fn func(string) spawn.Presence) Option {
	return func(m *Model) { m.presence = fn }
}

func WithAckChannel(ack spawn.AckChannelFull) Option {
	return func(m *Model) { m.ackChannel = ack }
}

func WithSpawnExe(exe spawn.ExecutableResolver) Option {
	return func(m *Model) { m.spawnExe = exe }
}

func WithSpawnEnv(env spawn.WindowEnv) Option {
	return func(m *Model) { m.spawnEnv = env }
}

func (m Model) burstAllConfirmed(msg spawnCompleteMsg) bool {
	_, failed := spawn.PartitionResults(msg.Results)
	return msg.Err == nil && len(msg.Results) == len(m.burstExternal) && len(failed) == 0
}

// openBurstTrigger attaches the burst's trigger here, every other window
// confirmed open. An asleep trigger is brought back first, the others unmarked:
// should it fail, the picker stays, and Enter tries it alone.
func (m Model) openBurstTrigger() (tea.Model, tea.Cmd) {
	trigger, external := m.burstTrigger, m.burstExternal
	(&m).resetBurstState()
	if row := m.rowOf(trigger); m.asleep(row) {
		(&m).applyBurstSelectionMutation(external)
		return m.bringBack(row)
	}
	m.selected = trigger
	return m.quit()
}

func (m *Model) resetBurstState() {
	m.burstPending = false
	m.burstPipe = nil
	m.burstCancel = nil
	m.burstTotal = 0
	m.burstDone = 0
	m.burstCancelled = false
}

// Seeds the Opening band without wiring a goroutine, pipe, or cancel.
func WithInitialBurstOpening(done, total int) Option {
	return func(m *Model) {
		if done == 0 && total == 0 {
			return
		}
		m.burstPending = true
		m.burstDone = done
		m.burstTotal = total
	}
}

func (m Model) BurstPending() bool { return m.burstPending }

func (m Model) BurstExternal() []string { return m.burstExternal }

func (m Model) BurstTrigger() string { return m.burstTrigger }

func (m Model) BurstTotal() int { return m.burstTotal }

// BurstDone advances 0…N-1, never reaching N: the trigger self-attaches silently.
func (m Model) BurstDone() int { return m.burstDone }

// StopBurst has a burst under way open no more windows. The picker's caller calls it once
// the picker has ended, which a hang-up does in the middle of one.
func (m Model) StopBurst() {
	if m.burstCancel != nil {
		m.burstCancel()
	}
}

// Deliberately keeps burstPending true: the goroutine still sends its terminal
// event, so the picker stays input-locked until that lands and never wedges.
func (m Model) cancelBurst() (tea.Model, tea.Cmd) {
	m.StopBurst()
	m.burstCancelled = true
	// A burst nothing can open for, and a seeded capture frame, are pending
	// without a pipe.
	if m.burstPipe == nil {
		return m, nil
	}
	return m, m.burstPipe.receiver()
}

// orderedMarkedSessions is the marked sessions in the order the list has them,
// whatever a filter shows, then those folded away or in a hidden group.
func (m Model) orderedMarkedSessions() []string {
	var ordered []string
	for _, item := range slices.Concat(m.sessionList.Items(), sessionItems(m.sessionList.all)) {
		si, ok := item.(SessionItem)
		if !ok {
			continue
		}
		name := si.Session.Name
		if isSelected(m.selectedSessions, name) && !slices.Contains(ordered, name) {
			ordered = append(ordered, name)
		}
	}
	return ordered
}

// No snapshot is stashed — the marked set is re-derived at resolution, so
// toggles during the detection window are honoured.
func (m Model) beginBurst(ordered []string) (Model, tea.Cmd) {
	if !m.detectResolved {
		m.pendingBurstEnter = true
		var cmd tea.Cmd
		if !m.detectDispatched {
			cmd = (&m).maybeDispatchDetectionCmd()
		}
		return m, cmd
	}
	return m.decideBurst(ordered)
}

// Branches on the cached resolution, not IsNull(): a recognised-but-undriven
// terminal is non-NULL yet unsupported.
func (m Model) decideBurst(ordered []string) (Model, tea.Cmd) {
	m.pendingBurstEnter = false
	// Empty set: no-op — dispatchBurst would panic indexing the trigger.
	if len(ordered) == 0 {
		return m, nil
	}
	if m.DetectUnsupported() || m.detectAdapter == nil {
		return m.preflightUnsupported(ordered)
	}
	return m.dispatchBurst(ordered)
}

// preflightUnsupported pre-flights a burst that can open nothing, so a session
// gone or not answering is said, and one gone unmarked, rather than hidden by
// the terminal's refusal. It runs off the update loop, which a session slow to
// answer would hold, the picker input-locked as it is for any burst.
func (m Model) preflightUnsupported(ordered []string) (Model, tea.Cmd) {
	m.burstPending = true
	presence := m.presence
	return m, func() tea.Msg {
		if refused := spawn.Preflight(ordered, presence); refused.Refused() {
			return spawnAbortMsg{Refused: refused}
		}
		return spawnUnsupportedMsg{}
	}
}

func (m Model) handleUnsupportedBurst() (Model, tea.Cmd) {
	m.emitUnsupportedNoop(m.detectIdentity)
	var cmd tea.Cmd
	if !m.burstCancelled {
		cmd = m.setFlash(unsupportedFlashText(m.detectIdentity))
	}
	(&m).resetBurstState()
	return m, cmd
}

func unsupportedFlashText(id spawn.Identity) string {
	return spawn.UnsupportedNoopMessage(id)
}

// Reads adapter/resolution from the detection-time cache, never a fresh
// re-resolve: a config-script recipe re-stats its script on every resolve, so a
// script deleted after detection would slip the gate and nil-panic the burst.
func (m Model) dispatchBurst(ordered []string) (Model, tea.Cmd) {
	external, trigger := spawn.SplitNetN(ordered)

	burster := spawn.NewBurster(m.detectAdapter, m.ackChannel, m.spawnExe, m.spawnEnv)

	ctx, cancel := context.WithCancel(context.Background())
	pipe := newBurstProgressPipe()

	m.burstPipe = pipe
	m.burstCancel = cancel
	m.burstPending = true
	m.burstTrigger = trigger
	m.burstExternal = external
	m.burstTotal = len(ordered)
	m.burstDone = 0

	runner := burstRunner{
		burster:    burster,
		ackChannel: m.ackChannel,
		presence:   m.presence,
		external:   external,
		trigger:    trigger,
		identity:   m.detectIdentity,
		resolution: m.detectResolution,
		logger:     m.spawnLogger,
	}
	pipe.start(ctx, runner.run)
	return m, pipe.receiver()
}
