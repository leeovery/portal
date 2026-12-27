package tui

import (
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/resolver"
	"github.com/leeovery/portal/internal/theme"
)

// WithInitialFilter opens the list, once it has loaded, finding filter.
func (m Model) WithInitialFilter(filter string) Model {
	m.initialFilter = filter
	return m
}

// WithCommand opens the picker on the new-session card, text typed in it. Every
// session the picker makes runs command, and none it opens does.
func (m Model) WithCommand(command []string, text string) Model {
	m.command = command
	m.openNewSession(text)
	unseen := m.look()
	m.cover(unseen, unseen, false)
	return m
}

// WithCurrentSession names the session the picker runs inside, which the list
// leaves out; empty, outside a session, leaves none out.
func (m Model) WithCurrentSession(currentSession string) Model {
	m.currentSession = currentSession
	(&m).rebuildSessionList()
	return m
}

type Option func(*Model)

// WithClock replaces the wall clock the model reads.
func WithClock(now func() time.Time) Option {
	return func(m *Model) {
		m.now, m.wheel.now = now, now
	}
}

// WithAgesAsOf tells the time the rows' ages are given as of by asOf, in place
// of the picker's clock.
func WithAgesAsOf(asOf func() time.Time) Option {
	return func(m *Model) { m.agesAsOf = asOf }
}

func WithKiller(k SessionKiller) Option {
	return func(m *Model) {
		m.sessionKiller = k
	}
}

// WithAskedKiller kills the session the kill key asked about, on y at its
// prompt.
func WithAskedKiller(k SessionKiller) Option {
	return func(m *Model) {
		m.askedKiller = k
	}
}

func WithLabeller(l SessionLabeller) Option {
	return func(m *Model) {
		m.sessionLabeller = l
	}
}

// WithSearchForm declares that a session search opened the picker with term,
// which the list lands finding by, the keys the list's — or, for an empty term, the
// box open and empty.
func WithSearchForm(term string) Option {
	return func(m *Model) {
		m.searchForm = true
		m.searchTerm = term
	}
}

// WithInitialMode opens the list in the order mode.
func WithInitialMode(mode prefs.SessionListMode) Option {
	return func(m *Model) {
		m.sessionListMode = mode
	}
}

func WithModePersister(p ModePersister) Option {
	return func(m *Model) {
		m.modePersister = p
	}
}

func WithThemePersister(p ThemePersister) Option {
	return func(m *Model) {
		m.themeState.persister = p
	}
}

// The zero value is meaningful (no keys is the shipped adaptive pair), so the
// option is always applied.
func WithThemeKeys(keys theme.RawKeys) Option {
	return func(m *Model) {
		m.themeState.keys = keys
	}
}

func WithThemeSource(e ThemeSource) Option {
	return func(m *Model) {
		m.themeState.source = e
	}
}

// Omitting the option leaves the zero nomination — the model keeps New's dark
// built-in seed and paints immediately.
func WithThemeNomination(n theme.Nomination) Option {
	return func(m *Model) {
		m.themeState.nomination = n
	}
}

// Pins the gate's answer, not the palette: paired with a constant nomination it
// changes nothing, since a constant ignores the answer by design.
func WithCanvasMode(appearance theme.Member) Option {
	return func(m *Model) {
		// pinned=true so New's gate-init guard preserves this override
		// instead of rebuilding an auto gate over it.
		m.themeState.gate = appearanceGate{appearance: appearance, pinned: true}
		m.themeState.adoptGateAnswer()
	}
}

func WithColourless(colourless bool) Option {
	return func(m *Model) {
		m.colourless = colourless
	}
}

func WithProjectStore(s ProjectStore) Option {
	return func(m *Model) {
		m.projectStore = s
	}
}

func WithSessionCreator(c SessionCreator) Option {
	return func(m *Model) {
		m.sessionCreator = c
	}
}

// WithCreateFatal maps a mint's failure to the fatal it is, nil for one that
// is none; nil maps none, so every failure flashes.
func WithCreateFatal(fatal func(error) error) Option {
	return func(m *Model) {
		m.createFatal = fatal
	}
}

func WithCWD(path string) Option {
	return func(m *Model) {
		m.cwd = path
	}
}

// WithHome sets the home directory session directories are abbreviated against
// in place of the process's; empty abbreviates nothing.
func WithHome(home string) Option {
	return func(m *Model) {
		m.home = home
	}
}

func WithProjectEditor(e ProjectEditor) Option {
	return func(m *Model) {
		m.projectEditor = e
	}
}

func WithAliasEditor(a AliasEditor) Option {
	return func(m *Model) {
		m.aliasEditor = a
	}
}

// WithBootstrapping opens the picker on its loading page while the bootstrap
// whose events receiver delivers runs behind it. A nil receiver is no
// bootstrap, so the loading page never runs without one to dismiss it.
func WithBootstrapping(receiver tea.Cmd) Option {
	return func(m *Model) {
		if receiver == nil {
			return
		}
		m.progressReceiver = receiver
		m.activePage = PageLoading
	}
}

// WithHistory is where the preview reads a session's screen and scrollback.
// Without it, Space opens no preview.
func WithHistory(r HistoryReader) Option {
	return func(m *Model) {
		m.history = newPreviewHistory(r)
	}
}

// WithPreviewRefresh has an open preview read its session again every on,
// so it shows the session live. Zero reads it once.
func WithPreviewRefresh(every time.Duration) Option {
	return func(m *Model) {
		m.preview.every = every
	}
}

// WithDirRunner finds the project of a session's cwd, for a session with no
// recorded directory.
func WithDirRunner(runner resolver.CommandRunner) Option {
	return func(m *Model) {
		m.dirRunner = runner
	}
}

// WithDirKey reduces directories to the key sessions are matched to projects by,
// in place of project.CanonicalDirKey.
func WithDirKey(key func(string) string) Option {
	return func(m *Model) {
		m.dirKey = key
	}
}

// Sets the state fields directly — no flashGen bump, no layout resync, since
// dimensions are still zero at construction.
func WithInitialFlash(text string) Option {
	return func(m *Model) {
		if text == "" {
			return
		}
		m.flashText = text
	}
}

// WithKillAsk opens the picker on the kill prompt for the session the kill
// key asked to kill from inside it, once its row is listed.
func WithKillAsk(name string) Option {
	return func(m *Model) {
		m.killAsk = name
	}
}

// WithSignpost opens the picker on the signpost of the session at names, once its row
// is listed.
func WithSignpost(at Signpost) Option {
	return func(m *Model) {
		m.signpostAsk = at
	}
}

// WithFailures opens the picker with failed to tell, as those of its own are told.
func WithFailures(failed []error) Option {
	return func(m *Model) {
		for _, err := range failed {
			m.failures.add(err)
		}
	}
}

// WithUnfinished opens the picker on what the one before it was still doing to
// sessions, as its own from here on: what a session on its way out can't have done to it
// is refused, more asked of one waits its turn, and its end is told. One that is over is
// only told of, where it failed.
func WithUnfinished(u Unfinished) Option {
	return func(m *Model) {
		for _, a := range u.acts {
			switch {
			case !closed(a.ended):
				m.acts = append(m.acts, a)
			case a.err != nil:
				m.failures.add(a.err)
			}
		}
	}
}

// The names need not resolve to a loaded session yet: a row is marked by its
// name.
func WithInitialMultiSelect(names []string) Option {
	return func(m *Model) {
		if len(names) == 0 {
			return
		}
		m.multiSelectMode = true
		m.selectedSessions = make(map[string]struct{}, len(names))
		for _, n := range names {
			m.selectedSessions[n] = struct{}{}
		}
	}
}

// WithLeft has the picker open with the highlight on the session called name, which
// this terminal has just left. Empty is a no-op.
func WithLeft(name string) Option { return func(m *Model) { m.left = name } }

// Only stores the name — positioning happens after items ingest, so it survives
// the SetItems that would otherwise reset the cursor to index 0.
func WithInitialCursor(name string) Option {
	return func(m *Model) {
		m.initialCursor = name
	}
}

func WithInitialThemeCursor(slug string) Option {
	return func(m *Model) {
		m.themeState.initialCursor = slug
	}
}

func WithInitialThemeCommitFailed(on bool) Option {
	return func(m *Model) {
		m.themeState.initialCommitFailed = on
	}
}
