package tui

import (
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/config"
	"github.com/leeovery/portal/internal/printable"
)

// agentPick is the card over the new-session one that asks which agent to start, in the
// folder dir, whose name is folder: the one highlighted as it opened, whatever the card
// beneath offers since.
type agentPick struct {
	dir, folder string
	list        cardList
	note        cardNote
}

const (
	agentPickTitle = "Start "
	agentPickWith  = " with"
	agentPickWidth = 50

	// agentKey starts an agent, and plainAgentKey does too, for a terminal that sends
	// the first as Return.
	agentKey      = "^⏎"
	plainAgentKey = "^o"
)

var agentPickKeys = []keymapEntry{{Key: "⏎", Action: "start"}, {Key: "↑↓", Action: "move"}, {Key: "esc", Action: "back"}}

// WithAgents has the new-session card start agents, each named there on one line.
func WithAgents(agents []config.Agent) Option {
	return func(m *Model) {
		m.agents = make([]config.Agent, len(agents))
		for i, a := range agents {
			m.agents[i] = config.Agent{Name: strings.Join(strings.Fields(printable.Blanked(a.Name)), " "), Run: a.Run}
		}
	}
}

// offeredAgents are the agents the new-session card starts, none where every session it
// makes runs the command given to the picker.
func (m Model) offeredAgents() []config.Agent {
	if len(m.command) > 0 {
		return nil
	}
	return m.agents
}

func startsAgent(pressed tea.KeyPressMsg) bool {
	return pressed.Mod == tea.ModCtrl && (pressed.Code == tea.KeyEnter || pressed.Code == 'o')
}

// actsWithAgent is whether pressed starts an agent now, or asks which.
func (m Model) actsWithAgent(pressed tea.KeyPressMsg) bool {
	if m.modal != modalNewSession || !startsAgent(pressed) || len(m.offeredAgents()) == 0 {
		return false
	}
	_, ok := m.chosenStart()
	return ok
}

// startWithAgent starts the agent in the folder highlighted, or with several asks which.
func (m Model) startWithAgent() (tea.Model, tea.Cmd) {
	agents := m.offeredAgents()
	f, ok := m.chosenStart()
	if !ok || len(agents) == 0 {
		return m, nil
	}
	if len(agents) == 1 {
		return m.startIn(f.dir, agents[0])
	}
	m.agentPick = agentPick{dir: f.dir, folder: oneLine(f.name)}
	m.agentPick.list.ask()
	m.openCard(modalAgents)
	return m, nil
}

func (m Model) updateAgentPick(msg tea.Msg) (tea.Model, tea.Cmd) {
	pressed, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	m.agentPick.note = cardNote{}
	switch {
	case keyIsCode(pressed, tea.KeyEscape):
		cmd := m.closeCard()
		return m, cmd
	case keyIsCode(pressed, tea.KeyEnter):
		return m.startPicked()
	}
	if by, ok := moveOf(pressed); ok {
		m.agentPick.list.step(m.agentRows(), by, m.clock())
	}
	return m, nil
}

// startPicked starts the agent highlighted, from the card beneath, which says so.
func (m Model) startPicked() (tea.Model, tea.Cmd) {
	pick := m.agentPick
	i := pick.list.row(m.agentRows())
	if i < 0 || pick.list.rests(m.clock()) {
		return m, nil
	}
	closed := m.closeCard()
	started, start := m.startIn(pick.dir, m.agents[i])
	return started, tea.Batch(closed, start)
}

// agentRows are the keys of the card's rows: each agent's place, since two may have one
// name.
func (m Model) agentRows() []string {
	rows := make([]string, len(m.agents))
	for i := range rows {
		rows[i] = strconv.Itoa(i)
	}
	return rows
}

func (m *Model) settleAgentPick(msg tea.Msg) tea.Cmd {
	m.settleList(&m.agentPick.list, m.agentRows(), true, m.agentPickView, msg)
	return nil
}

func (m Model) viewAgentPick() string { return m.viewCard(m.agentPickView()) }

// agentPickView is the card as the screen has room for it.
func (m Model) agentPickView() cardView {
	pen := m.cardPen(agentPickWidth)
	return pen.view(m.agentPickCard(pen), modalRoom(m.contentHeight()))
}

func (m Model) agentPickCard(pen cardPen) card {
	pick, rows := m.agentPick, m.agentRows()
	folder := cutCells(pick.folder, pen.room()-ansi.StringWidth(agentPickTitle+agentPickWith), "…")
	c := card{
		title: []inkedText{{bold(textPrimary), agentPickTitle}, {plain(textMuted), folder}, {bold(textPrimary), agentPickWith}},
		airy:  true, led: true, note: m.cardSays(pick.note), keys: agentPickKeys,
	}
	c.lists(pick.list, rows, func(i int) string {
		return pen.listed(rows[i] == pick.list.at, func(row *rowCells) {
			name := plain(textTertiary)
			if row.chosen {
				name = highlightedName()
			}
			row.to(startNameColumn)
			row.putWithin(row.width-cardListEdge, name, m.agents[i].Name)
		})
	})
	return c
}

// agentHint is the new-session card's key that starts an agent, false with none to start.
// A lone agent's name is cut to what the keys that always stay leave it.
func (m Model) agentHint(pen cardPen, stay ...keymapEntry) (hint keymapEntry, ok bool) {
	agents := m.offeredAgents()
	if len(agents) == 0 {
		return keymapEntry{}, false
	}
	hint = keymapEntry{Key: plainAgentKey, Action: "start "}
	if m.tellsKeys {
		hint.Key = agentKey
	}
	if len(agents) > 1 {
		hint.Action += "an agent"
		return hint, true
	}
	room := pen.room() - keysWidth(append(stay, hint))
	hint.Action += cutCells(agents[0].Name, max(room, 1), "…")
	return hint, true
}
