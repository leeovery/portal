package tui

import (
	"slices"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/theme"
)

// themesCard is the card of the themes, over the page as it is: the highlight previews
// each on the whole screen. Every way out of it goes back to what is set.
type themesCard struct {
	list cardList
	note cardNote
	// title is empty for the card's own, and why what it says of its coming up by
	// itself, empty where t opened it.
	title, why string
	// pressed is that Return has been, on a theme.
	pressed bool
	// enumeration is the themes directory as it was read when the card opened, so a
	// preview reads nothing, and union every theme there is by that.
	enumeration theme.Enumeration
	union       theme.Union
}

// themeLine is a line of the card: a heading, a theme, or neither, a blank.
type themeLine struct {
	heading string
	theme   *theme.Row
}

// key is empty for what the highlight can't rest on. A theme's is its slug, which one
// Portal can't use may share, so that is told by its file's name, or by what config.json
// has for it: neither a slug nor a file's name has a / in it.
func (l themeLine) key() string {
	switch {
	case l.theme == nil:
		return ""
	case l.theme.Selectable():
		return l.theme.Slug
	case l.theme.Filename != "":
		return "/" + l.theme.Filename
	}
	return "//" + l.theme.Identity()
}

const (
	darkHeading  = "Dark"
	lightHeading = "Light"
)

// lines are the themes under the mode each suits, each by name, and last those Portal
// can't use.
func (c themesCard) lines() []themeLine {
	var dark, light, unusable []themeLine
	for i := range c.union.Rows {
		row := &c.union.Rows[i]
		switch line := (themeLine{theme: row}); {
		case !row.Selectable():
			unusable = append(unusable, line)
		case row.Theme.Mode() == theme.MemberLight:
			light = append(light, line)
		default:
			dark = append(dark, line)
		}
	}
	return parted(under(darkHeading, dark), under(lightHeading, light), unusable)
}

// under is lines with heading over them, nothing where there are none.
func under(heading string, lines []themeLine) []themeLine {
	if len(lines) == 0 {
		return nil
	}
	return append([]themeLine{{heading: heading}}, lines...)
}

// parted is parts one after another, a blank between each two that hold any.
func parted(parts ...[]themeLine) []themeLine {
	var lines []themeLine
	for _, part := range parts {
		if len(lines) > 0 && len(part) > 0 {
			lines = append(lines, themeLine{})
		}
		lines = append(lines, part...)
	}
	return lines
}

func themeKeys(lines []themeLine) []string {
	keys := make([]string, len(lines))
	for i, l := range lines {
		keys[i] = l.key()
	}
	return keys
}

// highlighted is the theme the highlight is on, one Portal can't use among them, false for
// none.
func (c themesCard) highlighted() (theme.Row, bool) {
	lines := c.lines()
	i := c.list.row(themeKeys(lines))
	if i < 0 {
		return theme.Row{}, false
	}
	return *lines[i].theme, true
}

// handleThemesKey opens the card. Under NO_COLOR there is nothing for it to preview, and
// a theme set would show nowhere.
func (m Model) handleThemesKey() (tea.Model, tea.Cmd) {
	switch {
	case m.colourless:
		cmd := m.setFlash(themesNoColourFlash)
		return m, cmd
	case m.themeState.source != nil:
		m.openThemes(m.readThemes())
	}
	return m, nil
}

// readThemes is the card on the theme in force, which the screen is then drawn in, by
// config.json and the themes directory as they are now: another Portal, or an editor, may
// have changed either. Where config.json can't be read what was set stands.
func (m *Model) readThemes() themesCard {
	s := &m.themeState
	if s.persister != nil {
		keys, err := s.persister.Themes()
		if s.unread = err != nil; !s.unread {
			m.takeThemeKeys(keys)
		}
	}
	var c themesCard
	c.enumeration, c.union = s.source.Open(s.keys)
	c.list.ask()
	c.list.at = m.applyInForceTheme(c.enumeration)
	return c
}

func (m *Model) openThemes(c themesCard) {
	m.themes = c
	m.openCard(modalThemes)
}

func (m *Model) settleThemes(msg tea.Msg) tea.Cmd {
	m.settleList(&m.themes.list, themeKeys(m.themes.lines()), true, m.themesView, msg)
	return nil
}

func (m Model) updateThemes(msg tea.Msg) (tea.Model, tea.Cmd) {
	pressed, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	m.themes.note = cardNote{}
	if by, moves := moveOf(pressed); moves {
		m.themes.list.step(themeKeys(m.themes.lines()), by, m.clock())
		m.previewTheme()
		return m, nil
	}
	if keyIsCode(pressed, tea.KeyEscape) {
		return m.leaveThemes()
	}
	row, ok := m.themes.highlighted()
	if !ok || !row.Selectable() || m.themes.list.rests(m.clock()) {
		return m, nil
	}
	if keyIsCode(pressed, tea.KeyEnter) {
		m.setTheme(row)
	}
	return m, nil
}

func (m Model) leaveThemes() (tea.Model, tea.Cmd) {
	m.keepStarters()
	closed := m.closeCard()
	return m, tea.Batch(closed, m.reportUnsaved())
}

// clearThemes goes back to what is set, worked out afresh rather than kept from when the
// card opened: a theme may have been set since, or its file broken.
func (m *Model) clearThemes() {
	m.applyInForceTheme(m.themes.enumeration)
	m.themes = themesCard{}
}

// tapTheme is a tap on a theme, which highlights it: a tap on a row sets none.
func (m Model) tapTheme() (tea.Model, tea.Cmd) {
	m.themes.note = cardNote{}
	m.previewTheme()
	return m, nil
}

// previewTheme draws the screen in the theme highlighted, or in the one in force where
// Portal can't use that. The terminal's own background follows by itself: View names it,
// and Bubble Tea sends what changes.
func (m *Model) previewTheme() {
	row, ok := m.themes.highlighted()
	switch {
	case !ok || !row.Selectable():
		m.applyInForceTheme(m.themes.enumeration)
	case row.Theme != m.themeState.active:
		m.ApplyTheme(row.Theme)
	}
}

// applyInForceTheme applies the theme set for the mode in, returning its slug. It reads
// e, never the disk, which may say other than the rows on screen.
func (m *Model) applyInForceTheme(e theme.Enumeration) string {
	inForce, ok := inForceSlot(m.resolveThemes(e), m.themeState.inForceMode())
	if !ok {
		return ""
	}
	if inForce.Theme != m.themeState.active {
		m.ApplyTheme(inForce.Theme)
	}
	return inForce.Resolved
}

// resolveThemes is what is set, loaded from e. It is the nomination from then on, since a
// later turn of the terminal paints that one's half, whether or not this card is ever
// opened again. A broken built-in changes nothing rather than end Portal.
func (m *Model) resolveThemes(e theme.Enumeration) theme.Resolution {
	resolution, err := m.themeState.source.Resolve(e, m.themeState.keys)
	if err != nil {
		return theme.Resolution{}
	}
	m.themeState.nomination = resolution.Nomination
	return resolution
}

// inForceSlot is r's slot for mode, false where it has none.
func inForceSlot(r theme.Resolution, mode theme.Member) (theme.SlotResolution, bool) {
	i := slices.IndexFunc(r.Slots, func(s theme.SlotResolution) bool {
		return s.Slot == theme.SlotConstant || s.Slot == mode.Slot()
	})
	if i < 0 {
		return theme.SlotResolution{}, false
	}
	return r.Slots[i], true
}
