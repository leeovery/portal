package tui

import (
	"cmp"
	"strings"

	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/theme"
)

const (
	themesTitle = "Themes"
	// themesLeast is the card's width where nothing in it takes more, so that as much of
	// the page shows as can.
	themesLeast = 46

	themesDirUnread = "dir unreadable"

	themeNameColumn = 2
	// leastThemeName is what a name keeps beside why its file can't be used.
	leastThemeName = 11
	// themeMarkCells is the room of the widest mark, kept clear beside every name.
	themeMarkCells = len(" light") + 1
)

// says is the card's note, or with nothing to say of a key, that the themes directory
// can't be read, since the user's own themes are then missing.
func (c themesCard) says() cardNote {
	if c.note.text == "" && c.union.DirUnusable {
		return cardNote{text: themesDirUnread, amiss: true}
	}
	return c.note
}

// nameOf is t's name fit to be drawn: a file's may hold anything.
func nameOf(t theme.Row) string { return theme.StripControl(t.Label()) }

// width is no more than the names that can be picked take. A file that can't be used has
// its name cut instead.
func (c themesCard) width() int {
	const beside = 2 + 2*cardListInset + themeNameColumn + cellGap + themeMarkCells + cardListEdge
	wide := themesLeast
	for _, line := range c.lines() {
		if line.theme != nil && line.theme.Selectable() {
			wide = max(wide, ansi.StringWidth(nameOf(*line.theme))+beside)
		}
	}
	return wide
}

func (m Model) viewThemes() string {
	return over(m.viewSessionList(), m.placedThemes())
}

// placedThemes is the card where it stands over the page.
func (m Model) placedThemes() placedPanel { return m.placedCard(m.themesView()) }

// themesView is the card as the screen has room for it.
func (m Model) themesView() cardView {
	pen := m.cardPen(m.themes.width())
	return pen.view(m.themesCard(pen), modalRoom(m.contentHeight()))
}

func (m Model) themesCard(pen cardPen) card {
	shown, lines := m.themes, m.themes.lines()
	marks := theme.Badges(m.themeState.keys)
	c := card{
		title: []inkedText{{bold(textPrimary), cmp.Or(shown.title, themesTitle)}}, why: shown.why,
		note: shown.says(), keys: m.themesKeys(), airy: true, led: true,
	}
	c.lists(shown.list, themeKeys(lines), func(i int) string {
		line := lines[i]
		return pen.listed(line.key() != "" && line.key() == shown.list.at, func(row *rowCells) {
			row.to(themeNameColumn)
			switch {
			case line.theme != nil:
				drawTheme(row, *line.theme, marks[line.theme.BadgeKey()])
			case line.heading != "":
				row.put(bold(accentPrimary), line.heading)
			}
		})
	})
	return c
}

// drawTheme draws t's name, why it can't be used, which goes first where there is no room
// for it, and its mark.
func drawTheme(row *rowCells, t theme.Row, mark theme.Badge) {
	ink, name := plain(textTertiary), nameOf(t)
	switch {
	case row.chosen:
		ink = highlightedName()
	case !t.Selectable():
		ink = plain(textSubtle)
	}
	var end []inkedText
	if says := markOf(mark); says != "" {
		end = []inkedText{{plain(accentPrimary), says}}
	}
	last := row.width - cardListEdge
	if t.Rejection != nil {
		why := " " + string(t.Rejection.Reason)
		if len(end) > 0 {
			end[0].text = spaces(cellGap) + end[0].text
		}
		keeps := row.at + min(ansi.StringWidth(name), leastThemeName) + cellGap
		if keeps+ansi.StringWidth(flashWarningGlyph+why)+cellsOf(end) > last {
			why = ""
		}
		end = append([]inkedText{{plain(accentAttention), flashWarningGlyph + why}}, end...)
	}
	room := last
	if len(end) > 0 {
		room -= cellsOf(end) + cellGap
	}
	row.putWithin(room, ink, name)
	row.endBy(last, end...)
}

// placedCard is v over the middle of the page's content.
func (m Model) placedCard(v cardView) placedPanel {
	return centredOn(m.contentWidth(), m.contentHeight(), strings.Join(v.rows, "\n"))
}
