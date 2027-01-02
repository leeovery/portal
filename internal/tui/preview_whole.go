package tui

import (
	"fmt"
	"slices"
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
		keymapEntry{Key: openKeyGlyph, Action: "attach", HelpAction: "Attach this session", OfSession: true},
		tea.KeyPressMsg{Code: tea.KeyEnter},
	}
	stepPreviewed = previewKey{
		keymapEntry{Key: "↑↓", HelpKey: "↑/↓", Action: "session", HelpAction: "Prev / next session"},
		tea.KeyPressMsg{Code: tea.KeyDown},
	}
	snoozePreviewed = previewKey{
		keymapEntry{Key: snoozeKey, Action: "snooze", HelpAction: "Snooze or wake this session", OfSession: true},
		tea.KeyPressMsg{Code: 'z', Text: "z"},
	}
	leavePreview = previewKey{
		keymapEntry{Key: "␣", Action: "back", HelpAction: "Back to sessions"},
		tea.KeyPressMsg{Code: tea.KeySpace, Text: " "},
	}
	leaveWatch = previewKey{
		keymapEntry{Key: "␣", Action: "back", HelpAction: "Back"},
		leavePreview.press,
	}
)

// openMarked is Enter's key in a pick, where it is for those marked, as it is beside
// the list, and not for the session previewed. It says how many it opens.
func (m Model) openMarked() previewKey {
	key := openPreviewed
	key.Action, key.HelpAction, key.OfSession = "stop picking", "Stop picking", false
	if n := len(m.selectedSessions); n > 0 {
		key.Action, key.HelpAction = fmt.Sprintf("open %d selected", n), "Open those selected"
	}
	return key
}

// wholePreviewKeys are the keys the footer names, from its left.
func (m Model) wholePreviewKeys() []previewKey {
	switch {
	case m.signpost.watching:
		return []previewKey{stepPreviewed, openPreviewed, leaveWatch}
	case m.multiSelectMode:
		return []previewKey{stepPreviewed, m.openMarked(), leavePreview}
	}
	return []previewKey{stepPreviewed, openPreviewed, leavePreview, m.snoozeShown()}
}

// snoozeShown is the snooze's key, called what it does to the session previewed.
func (m Model) snoozeShown() previewKey {
	key := snoozePreviewed
	if m.wakesHere() {
		key.Action = wakeWord
	}
	return key
}

// placedKey is one of the footer's keys where it is drawn, from from up to to.
type placedKey struct {
	previewKey
	from, to int
}

// previewKeyGap parts the footer's keys.
const previewKeyGap = 2

// placedPreviewKeys are the footer's keys that work and fit the screen.
func (m Model) placedPreviewKeys() []placedKey {
	w, _ := m.termDims()
	working := slices.DeleteFunc(m.wholePreviewKeys(), func(k previewKey) bool { return !m.worksHere(k.keymapEntry) })
	at := Hinset
	var placed []placedKey
	for _, k := range fittedPreviewKeys(working, w-2*Hinset) {
		placed = append(placed, placedKey{k, at, at + k.cells()})
		at += k.cells() + previewKeyGap
	}
	return placed
}

// fittedPreviewKeys are keys as room has the cells for them: the snooze goes first,
// then what each does, then the rest from the right, but never the way back, since
// someone who only taps has no other.
func fittedPreviewKeys(keys []previewKey, room int) []previewKey {
	for cellsOfKeys(keys) > room {
		snooze := slices.IndexFunc(keys, func(k previewKey) bool { return k.Key == snoozeKey })
		switch {
		case snooze >= 0:
			keys = slices.Delete(keys, snooze, snooze+1)
		case keys[0].Action != "":
			for i := range keys {
				keys[i].Action = ""
			}
		case len(keys) > 1:
			keys = slices.Delete(keys, len(keys)-2, len(keys)-1)
		default:
			return keys
		}
	}
	return keys
}

func cellsOfKeys(keys []previewKey) int {
	cells := previewKeyGap * (len(keys) - 1)
	for _, k := range keys {
		cells += k.cells()
	}
	return cells
}

func (k previewKey) cells() int { return ansi.StringWidth(strings.TrimSpace(k.Key + " " + k.Action)) }

// wholeClaim is what is said over the whole-screen preview: what the user's keys
// led to, or didn't, and nothing that only stands over the list.
func (m Model) wholeClaim() (role noticeBandRole, said notice, ok bool) {
	if opening, live := m.openingClaim(); live {
		return bandInfo, opening, true
	}
	if role, said, live := m.flashClaim(); live {
		return role, said, true
	}
	return m.failureClaim()
}

// wholeBand is the notice over the whole-screen preview.
func (m Model) wholeBand() []string {
	role, said, ok := m.wholeClaim()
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
		footer.WriteString(renderKeyHint(k.Key, k.Action, m.themeState.active.AccentKey, m.themeState.active, m.colourless))
	}
	return strings.Join(append(rows, cutCells(footer.String(), w, "")), "\n")
}

func (m Model) updateWholePreview(key tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.flashText != "" && isActionableKey(key) {
		m.clearFlash()
	}
	switch {
	case keyIsCtrlC(key):
		return m.quit()
	case m.scrollPreview(key):
		return m, nil
	case isRuneKey(key, "?"):
		m.modal, m.helpScroll = modalHelp, 0
		return m, nil
	case keyIsCode(key, tea.KeySpace), keyIsCode(key, tea.KeyEscape):
		if m.signpost.watching {
			m.closeWatch()
			return m, nil
		}
		return m.togglePreview()
	case keyIsCode(key, tea.KeyUp):
		m.step(sessionAbove)
		return m, nil
	case keyIsCode(key, tea.KeyDown):
		m.step(sessionBelow)
		return m, nil
	case keyIsCode(key, tea.KeyEnter) && m.multiSelectMode:
		return m.handleMultiSelectEnter()
	case keyIsCode(key, tea.KeyEnter):
		return m.openPreviewed()
	case isRuneKey(key, snoozeKey):
		return m.snoozeFromPreview(m.seen())
	}
	return m, nil
}

// snoozeFromPreview is the snooze's key over the whole screen, whose footer names it
// neither in a pick nor on the watch of a signpost's session.
func (m Model) snoozeFromPreview(seen picture) (tea.Model, tea.Cmd) {
	if m.signpost.watching || m.multiSelectMode {
		return m, nil
	}
	return m.handleSnoozeKey(seen)
}

// openPreviewed opens the session previewed. A signpost's own is opened from the
// screen, which stays up until it has; opening any other is done with that. One on its
// way out isn't opened, which is said over the preview.
func (m Model) openPreviewed() (tea.Model, tea.Cmd) {
	shown, ok := m.chosenSession()
	if !ok {
		return m, nil
	}
	if going := m.ending(shown.Session.Name, openKeyGlyph); going != nil {
		return m.sayEnding(going)
	}
	switch {
	case !m.signpost.watching:
	case shown.Session.Name == m.signpost.session.Name:
		m.closeWatch()
		return m.openSignposted()
	default:
		m = m.closeSignpost()
	}
	return m.openRow(shown.Session)
}

// closeWatch goes back from the watch of a signpost's session to the screen, the
// cursor on that session's row. Once it has ended, its row is on its way out, and one
// killed has none a cursor follows it to, so the cursor stays where the watch left it.
func (m *Model) closeWatch() {
	m.signpost.watching = false
	m.modal = modalSignpost
	m.preview.open(false)
	if m.signpost.follows() {
		m.moveSessionCursor(m.signpost.session.Name)
	}
}
