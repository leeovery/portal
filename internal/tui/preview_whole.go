package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// The preview over the whole screen, where there is no room for it beside the
// list, and the few keys that act on it. The rest act on a list no one can see,
// so they do nothing.

// previewKey is a key of the whole-screen preview's, which its footer names. A
// tap on it there does what press does.
type previewKey struct {
	keymapEntry
	press tea.KeyPressMsg
}

var (
	openPreviewed = previewKey{
		keymapEntry{Key: "⏎", Action: "open", HelpAction: "Open the session"},
		tea.KeyPressMsg{Code: tea.KeyEnter},
	}
	stepPreviewed = previewKey{
		keymapEntry{Key: "↑↓", HelpKey: "↑/↓", Action: "next session", HelpAction: "The session above or below"},
		tea.KeyPressMsg{Code: tea.KeyDown},
	}
	snoozePreviewed = previewKey{
		keymapEntry{Key: "z", Action: "snooze", HelpAction: "Snooze the session"},
		tea.KeyPressMsg{Code: 'z', Text: "z"},
	}
	leavePreview = previewKey{
		keymapEntry{Key: "␣", Action: "back to the list", HelpAction: "Back to the list"},
		tea.KeyPressMsg{Code: tea.KeySpace, Text: " "},
	}
	leaveWatch = previewKey{
		keymapEntry{Key: "␣", Action: "back", HelpAction: "Back"},
		leavePreview.press,
	}
)

// wholePreviewKeys are the keys the footer names, most wanted first, but for the
// last, the way back.
func (m Model) wholePreviewKeys() []previewKey {
	switch {
	case m.watchingTaken:
		return []previewKey{openPreviewed, stepPreviewed, leaveWatch}
	case m.multiSelectMode:
		return []previewKey{openPreviewed, stepPreviewed, leavePreview}
	}
	return []previewKey{openPreviewed, stepPreviewed, snoozePreviewed, leavePreview}
}

// placedKey is one of the footer's keys where it is drawn, from from up to to.
type placedKey struct {
	previewKey
	from, to int
}

// placedPreviewKeys are the footer's keys that fit the screen. The way back is
// always one, since someone who only taps has no other.
func (m Model) placedPreviewKeys() []placedKey {
	w, _ := m.termDims()
	keys := m.wholePreviewKeys()
	back := keys[len(keys)-1]
	at, edge := Hinset, w-Hinset-back.cells()
	var placed []placedKey
	for _, k := range keys[:len(keys)-1] {
		if at+k.cells()+footerKeyGap > edge {
			break
		}
		placed = append(placed, placedKey{k, at, at + k.cells()})
		at += k.cells() + footerKeyGap
	}
	return append(placed, placedKey{back, at, at + back.cells()})
}

func (k previewKey) cells() int { return ansi.StringWidth(k.Key + " " + k.Action) }

// wholeBand is the notice over the whole-screen preview: what a key pressed there
// led to, and nothing that only stands over the list.
func (m Model) wholeBand() []string {
	role, said, ok := m.flashClaim()
	if opening, live := m.openingClaim(); live {
		role, said, ok = bandInfo, opening, true
	}
	if !ok {
		return nil
	}
	rows := strings.Split(m.renderBand(role, said), "\n")
	for i, row := range rows {
		rows[i] = spaces(Hinset) + row
	}
	return rows
}

// wholeBoxRows is how tall the whole-screen preview's box is: all but the notice
// over it and the footer.
func (m Model) wholeBoxRows() int {
	_, h := m.termDims()
	return max(h-1-len(m.wholeBand()), 0)
}

func (m Model) viewWholePreview() string {
	w, _ := m.termDims()
	rows := append(m.wholeBand(), m.previewBox(w, m.wholeBoxRows())...)
	var footer strings.Builder
	for _, k := range m.placedPreviewKeys() {
		footer.WriteString(spaces(k.from - lipgloss.Width(footer.String())))
		footer.WriteString(boldKeyHint(k.keymapEntry, m.themeState.active, m.colourless))
	}
	return strings.Join(append(rows, cutCells(footer.String(), w, "")), "\n")
}

// previewKeyAt is the footer's key at x, y, on it, beside it or on the border
// over it, a finger being no finer than that.
func (m Model) previewKeyAt(x, y int) (previewKey, bool) {
	if _, h := m.termDims(); y < h-2 {
		return previewKey{}, false
	}
	for _, k := range m.placedPreviewKeys() {
		if x >= k.from-1 && x <= k.to {
			return k.previewKey, true
		}
	}
	return previewKey{}, false
}

func (m Model) updateWholePreview(key tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.flashText != "" && isActionableKey(key) {
		m.clearFlash()
	}
	switch {
	case keyIsCtrlC(key):
		return m, tea.Quit
	case m.scrollPreview(key):
		return m, nil
	case isRuneKey(key, "?"):
		m.modal, m.helpScroll = modalHelp, 0
		return m, nil
	case keyIsCode(key, tea.KeySpace), keyIsCode(key, tea.KeyEscape):
		if m.watchingTaken {
			m.closeWatch()
			return m, nil
		}
		return m.togglePreview()
	case keyIsCode(key, tea.KeyUp):
		return m, m.act(func(d *drawnList) tea.Cmd { d.sessions.stepSession(-1); return nil })
	case keyIsCode(key, tea.KeyDown):
		return m, m.act(func(d *drawnList) tea.Cmd { d.sessions.stepSession(+1); return nil })
	case keyIsCode(key, tea.KeyEnter):
		return m.openPreviewed()
	case isRuneKey(key, "z") && !m.watchingTaken && !m.multiSelectMode:
		return m.handleSnoozeKey()
	}
	return m, nil
}

// openPreviewed opens the session previewed. One watched from the taken modal is
// taken back, so the modal is done with.
func (m Model) openPreviewed() (tea.Model, tea.Cmd) {
	if !m.watchingTaken {
		return m.handleSessionListEnter()
	}
	watched, ok := m.previewed()
	if !ok {
		return m, nil
	}
	return m.closeTaken().openSession(watched.Name)
}

// closeWatch goes back from the watch of a taken session to its modal, the
// cursor on that session's row. Once it has ended, its row is on its way out, so
// the cursor stays where the watch left it.
func (m *Model) closeWatch() {
	m.watchingTaken = false
	m.modal = modalTaken
	m.preview.open(false)
	if !m.takenEnded {
		m.moveSessionCursor(m.takenSession.Name)
	}
}
