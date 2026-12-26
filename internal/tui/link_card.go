package tui

import (
	"fmt"
	"time"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/project"
)

// folderLink is the card that links a folder to the group whose card is under it:
// the path typed, and the folders it may be.
type folderLink struct {
	input textinput.Model
	// of is the folder linked now that this one is to stand in for, empty for none,
	// opened what the box had in it as the card opened, and moved that the user has
	// chosen a row since anything was typed.
	of, opened string
	moved      bool

	offered offeredFolders
	list    cardList
	told    toldElsewhere
	note    cardNote
}

// toldElsewhere is that the card has said, at at, that dir is linked to another
// group, from.
type toldElsewhere struct {
	dir, from string
	at        time.Time
}

const (
	linkTitle       = "Link a folder to "
	linkInPlaceOf   = " in place of "
	linkPlaceholder = "type a folder's path"
	linkCardWidth   = 80
	// mostLinks is how many folders the card shows at once.
	mostLinks = 8

	noPathTyped     = "Type a path, such as ~/Code"
	linkedAlready   = "%s is linked to %s already."
	linkedElsewhere = "%s is linked to %s. ⏎ again moves it to %s."
)

var linkKeys = []keymapEntry{{Key: "⏎", Action: "link"}, {Key: "↑↓", Action: "move"}, {Key: "esc", Action: "back"}}

// openLinkCard opens the card to link a folder in place of of, whose path is typed
// in it already, or beside those there are with none.
func (m Model) openLinkCard(of string) (tea.Model, tea.Cmd) {
	input := stillInput()
	input.Focus()
	input.SetValue(m.shortDir(of))
	m.link, m.reads = folderLink{input: input, of: of, opened: input.Value()}, m.reads.cleared()
	m.link.list.ask()
	m.openCard(modalLinkFolder)
	return m, nil
}

func (m Model) updateLinkCard(msg tea.Msg) (tea.Model, tea.Cmd) {
	if pressed, isKey := msg.(tea.KeyPressMsg); isKey {
		if keyIsCode(pressed, tea.KeyEscape) {
			cmd := m.closeCard()
			return m, cmd
		}
		m.link.note = cardNote{}
		if keyIsCode(pressed, tea.KeyEnter) {
			return m.linkChosen()
		}
		m.link.told = toldElsewhere{}
		if by, ok := moveOf(pressed); ok {
			m.link.moved = true
			m.link.list.step(m.link.offered.dirs, by, m.clock())
			return m, nil
		}
	}
	was := m.link.input.Value()
	var cmd tea.Cmd
	m.link.input, cmd = m.link.input.Update(msg)
	if m.link.input.Value() != was {
		m.link.moved = false
		m.link.list.ask()
	}
	return m, cmd
}

// linkTapped links the folder tapped.
func (m Model) linkTapped() (tea.Model, tea.Cmd) {
	m.link.moved = true
	return m.linkChosen()
}

// asOpened reports whether the card is for a folder linked now and the user has
// chosen no other: it is that one that is meant, whatever its path would come to
// typed.
func (l folderLink) asOpened() bool { return l.of != "" && !l.moved && l.input.Value() == l.opened }

// linkChosen links the folder highlighted. One linked to another group moves only
// once the card has said so, for long enough that a second press answers it. A
// group that has gone meanwhile is its own card's to say.
func (m Model) linkChosen() (tea.Model, tea.Cmd) {
	f, ok := m.chosenLink()
	if m.group.gone != "" || m.link.asOpened() || ok && m.link.of != "" && m.keyOf(f.dir) == m.keyOf(m.link.of) {
		cmd := m.closeCard()
		return m, cmd
	}
	if !ok {
		return m, nil
	}
	group, linked, now := m.group.name, m.projectIndex.LinkedGroup(f.dir), m.clock()
	switch {
	case linked == group:
		m.link.note = cardNote{text: fmt.Sprintf(linkedAlready, oneLine(m.shortDir(f.dir)), group), amiss: true}
		return m, nil
	case linked != "" && !m.link.told.lately(f.dir, linked, now):
		if told := m.link.told; told.dir != f.dir || told.from != linked {
			m.link.told = toldElsewhere{f.dir, linked, now}
		}
		m.link.note = cardNote{text: fmt.Sprintf(linkedElsewhere, oneLine(m.shortDir(f.dir)), linked, group), amiss: true}
		return m, nil
	}
	save := m.linkFolder(f.dir, linked)
	closed := m.closeCard()
	return m, tea.Batch(save, closed)
}

// lately reports whether the card has said that dir is linked to from, and long
// enough ago that a press now answers it.
func (t toldElsewhere) lately(dir, from string, now time.Time) bool {
	return t.dir == dir && t.from == from && !now.Before(t.at.Add(moveSettle))
}

// linkFolder links dir, linked to from, to the card's group, in place of the folder
// it stands in for where there is one.
func (m *Model) linkFolder(dir, from string) tea.Cmd {
	group, of, editor := m.group.name, m.link.of, m.groupEditor
	show := func(c project.Catalog, key func(string) string) project.Catalog {
		return c.FolderMoved(dir, from, group, key)
	}
	store, failed := func() (bool, error) { return editor.MoveFolder(dir, from, group, "tui") }, fmt.Sprintf("couldn't link %s to %s", m.shortDir(dir), group)
	if of != "" {
		show = func(c project.Catalog, key func(string) string) project.Catalog {
			return c.FolderReplaced(of, dir, from, group, key)
		}
		store = func() (bool, error) { return editor.ReplaceFolder(of, dir, from, group, "tui") }
		failed = fmt.Sprintf("couldn't put %s in place of %s", m.shortDir(dir), m.shortDir(of))
	}
	return m.saveProjects(saving(group+"'s folders"), show, func() error {
		if _, err := store(); err != nil {
			return fmt.Errorf("%s: %w", failed, err)
		}
		return nil
	}, group, from)
}

// chosenLink is the folder a key acts on, as chosenStart is the new-session card's.
func (m Model) chosenLink() (startFolder, bool) {
	i := m.link.list.row(m.link.offered.dirs)
	if i < 0 {
		return startFolder{}, false
	}
	f := m.link.offered.folders[i]
	return f, f.typed || !m.link.list.rests(m.clock())
}

// settleLinkCard settles the card under what msg brought, returning what it has to
// ask of the disk: what is typed, and the key of the folder highlighted, which may
// be linked by another spelling.
func (m *Model) settleLinkCard(msg tea.Msg) tea.Cmd {
	text := m.link.input.Value()
	m.link.offered = offeredOf(m.withBesideTyped(text, m.typedFolder(text)))
	m.settleList(&m.link.list, m.link.offered.dirs, !m.typedPathUntold(text), m.linkView, msg)
	keys := m.askKeys([]string{m.link.list.at})
	if m.folders == nil {
		return keys
	}
	return tea.Batch(keys, m.askTyped(text))
}

func (m Model) viewLinkCard() string { return m.viewCard(m.linkView()) }

// linkView is the card as the screen has room for it.
func (m Model) linkView() cardView {
	pen := m.cardPen(linkCardWidth)
	return pen.view(m.linkCard(pen), modalRoom(m.contentHeight()))
}

func (m Model) linkCard(pen cardPen) card {
	l := m.link
	c := card{
		title: []inkedText{{bold(textPrimary), linkTitle}, {bold(accentPrimary), m.group.name}},
		head:  []string{pen.promptBox(l.input, linkPlaceholder)},
		most:  mostLinks, note: m.cardSays(l.note), keys: linkKeys,
	}
	if l.of != "" {
		c.title = append(c.title, inkedText{plain(textMuted), linkInPlaceOf + oneLine(m.shortDir(l.of))})
	}
	if len(l.offered.folders) == 0 {
		why, isPath := m.nothingAtPath(l.input.Value())
		if !isPath {
			why = noPathTyped
		}
		c.rows, c.row = 1, func(int) string { return pen.says(inkedText{plain(textMuted), " " + why}) }
		return c
	}
	c.lists(l.list, l.offered.dirs, func(i int) string {
		dir := l.offered.dirs[i]
		return pen.listed(dir == l.list.at, func(row *rowCells) { m.drawLink(row, dir) })
	})
	return c
}

// drawLink is the row of the folder dir, and the group it is linked to.
func (m Model) drawLink(row *rowCells, dir string) {
	folder, linked := plain(textTertiary), plain(textMuted)
	if row.chosen {
		folder, linked = bold(textPrimary), plain(textTertiary)
	}
	last, end := row.width-cardListEdge, ""
	if group := m.projectIndex.LinkedGroup(dir); group != "" {
		end = ansi.Truncate("linked to "+group, row.width/2, "…")
	}
	row.to(groupNameColumn)
	edge := last
	if end != "" {
		edge -= ansi.StringWidth(end) + cellGap
	}
	row.put(folder, cutAtStart(oneLine(m.shortDir(dir)), edge-row.at))
	row.endBy(last, inkedText{linked, end})
}
