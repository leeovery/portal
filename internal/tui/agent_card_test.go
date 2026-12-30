package tui

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/config"
	"github.com/leeovery/portal/internal/project"
)

var (
	scribe = config.Agent{Name: "scribe", Run: `scribe --name "$(portal current)"`}
	mason  = config.Agent{Name: "mason", Run: "mason"}
	porter = config.Agent{Name: "porter", Run: "porter --quiet"}

	tellsItsKeys = tea.KeyboardEnhancementsMsg{Flags: 1}
)

const webFolder = "/home/user/code/harbour/web"

// openWith is the new-session card open, on web, with agents to start.
func (s cardStage) openWith(t *testing.T, agents ...config.Agent) Model {
	t.Helper()
	m := s.open(t)
	WithAgents(agents)(&m)
	m = deliver(t, m, tellsItsKeys)
	m, _ = pressKeys(m, down(), down())
	return m
}

func (s cardStage) made() *recordingCreator { return s.creator.(*recordingCreator) }

func bottomLine(t *testing.T, m Model) string {
	t.Helper()
	return strings.Join(strings.Fields(strings.Trim(labelSegment(t, drawn(m), "esc "), "│ ")), " ")
}

// tapOn is a tap on the first row that has text.
func tapOn(m Model, text string) (Model, tea.Cmd) {
	y := slices.IndexFunc(strings.Split(drawn(m), "\n"), func(row string) bool { return strings.Contains(row, text) })
	updated, _ := m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: 40, Y: y})
	updated, cmd := updated.(Model).Update(tea.MouseReleaseMsg{Button: tea.MouseLeft, X: 40, Y: y})
	return updated.(Model), cmd
}

var agentKeys = map[string]tea.KeyPressMsg{
	"control and return":             keyCtrlEnter,
	"control and the keypad's enter": {Code: tea.KeyKpEnter, Mod: tea.ModCtrl | tea.ModNumLock},
	"control and o":                  keyCtrlO,
}

func TestTheOneAgentStartsInTheFolderHighlighted(t *testing.T) {
	for name, key := range agentKeys {
		for _, tells := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, the terminal telling its keys %v", name, tells), func(t *testing.T) {
				s := newCardStage()
				m := s.openWith(t, scribe)
				m.tellsKeys = tells
				m, cmd := pressKeys(m, key)
				if !strings.Contains(drawn(m), "Starting scribe in ~/code/harbour/web") {
					t.Errorf("the card doesn't say what it starts:\n%s", drawn(m))
				}
				if again, second := pressKeys(m, key, key); second != nil || again.modal != modalNewSession {
					t.Error("the key held down did something again")
				}
				m, cmd = land(t, m, cmd)
				if got := s.made(); got.dir != webFolder || !slices.Equal(got.command, []string{scribe.Run}) {
					t.Errorf("it made a session in %q running %q, want one in %q running %q as one argument", got.dir, got.command, webFolder, scribe.Run)
				}
				if !quits(cmd) || m.Selected() == "" {
					t.Errorf("selected %q, quit %v; want the session attached", m.Selected(), quits(cmd))
				}
			})
		}
	}
}

func TestReturnStartsAShellWhateverAgentsThereAre(t *testing.T) {
	for _, agents := range [][]config.Agent{nil, {scribe}, {scribe, mason}} {
		s := newCardStage()
		m, cmd := pressKeys(s.openWith(t, agents...), keyEnter)
		if !strings.Contains(drawn(m), "Starting a session in ~/code/harbour/web") {
			t.Errorf("with %d agents the card doesn't say it starts a session:\n%s", len(agents), drawn(m))
		}
		_, _ = land(t, m, cmd)
		if got := s.made(); got.dir != webFolder || got.command != nil {
			t.Errorf("with %d agents Return made a session in %q running %q, want a shell in %q", len(agents), got.dir, got.command, webFolder)
		}
	}
}

func TestTheAgentKeysDoNothingWithNoneToStart(t *testing.T) {
	for name, m := range map[string]Model{
		"none listed": newCardStage().openWith(t),
		"a command given to the picker": func() Model {
			m := newCardStage().openWith(t, scribe, mason)
			m.command = []string{"make"}
			return m
		}(),
	} {
		m = typeInCard(t, m, "harb")
		before := drawn(m)
		if strings.Contains(before, "^") {
			t.Errorf("%s: the card names a key that starts an agent:\n%s", name, before)
		}
		for _, key := range agentKeys {
			if after, cmd := pressKeys(m, key); cmd != nil || drawn(after) != before {
				t.Errorf("%s: %s did something:\n%s", name, key, drawn(after))
			}
		}
	}
}

func TestTheBottomLineNamesTheKeyThatStartsAnAgent(t *testing.T) {
	one, several := []config.Agent{scribe}, []config.Agent{scribe, mason}
	for _, tt := range []struct {
		agents []config.Agent
		told   tea.KeyboardEnhancementsMsg
		width  int
		typed  string
		want   string
	}{
		{agents: nil, told: tellsItsKeys, width: 108, want: "⏎ start ↑↓ move ⇥ edit project esc back"},
		{agents: one, told: tellsItsKeys, width: 108, want: "⏎ start ^⏎ start scribe ↑↓ move ⇥ edit project esc back"},
		{agents: one, told: tellsItsKeys, width: 73, want: "⏎ start ^⏎ start scribe ↑↓ move ⇥ edit project esc back"},
		{agents: one, told: tellsItsKeys, width: 50, want: "⏎ start ^⏎ start scribe esc back"},
		{agents: one, told: tellsItsKeys, width: 43, want: "⏎ start ^⏎ start sc… esc back"},
		{agents: one, told: tellsItsKeys, width: 30, want: "⏎ start esc back"},
		{agents: one, width: 73, want: "⏎ start ^o start scribe ↑↓ move ⇥ edit project esc back"},
		{agents: one, told: tellsItsKeys, width: 108, typed: "harb", want: "⏎ start ^⏎ start scribe ↑↓ move ⇥ edit project esc clear"},
		{agents: several, told: tellsItsKeys, width: 108, want: "⏎ start ^⏎ start an agent ↑↓ move ⇥ edit project esc back"},
		{agents: several, told: tellsItsKeys, width: 73, want: "⏎ start ^⏎ start an agent ↑↓ move esc back"},
		{agents: several, width: 73, want: "⏎ start ^o start an agent ↑↓ move esc back"},
	} {
		m := typeInCard(t, newCardStage().openWith(t, tt.agents...), tt.typed)
		m = resizedTo(t, deliver(t, m, tt.told), tt.width, 44)
		if got := bottomLine(t, m); got != tt.want {
			t.Errorf("%d agents at %d cells, told %+v: the bottom line is %q, want %q", len(tt.agents), tt.width, tt.told, got, tt.want)
		}
	}
}

// Until the terminal has said so, the key named is one that works on any.
func TestAWordFromTheTerminalOfItsKeysIsNoneOfTheUsersDoing(t *testing.T) {
	s := newCardStage()
	m := s.open(t)
	WithAgents([]config.Agent{scribe})(&m)
	m = typeInCard(t, m, "harb")
	m, _ = pressKeys(m, down())
	if got := bottomLine(t, m); !strings.Contains(got, "^o start scribe") {
		t.Errorf("before the terminal says, the bottom line is %q", got)
	}
	told := deliver(t, m, tellsItsKeys)
	if got, want := drawn(told), strings.Replace(drawn(m), plainAgentKey, agentKey, 1); got != want {
		t.Errorf("being told changed more than the key named:\n%s\nwant\n%s", got, want)
	}
	if _, cmd := pressKeys(told, keyEnter); cmd == nil {
		t.Error("Return right after it started nothing")
	}

	m, _ = pressKeys(m, keyCtrlO)
	if note := drawn(deliver(t, m, tellsItsKeys)); !strings.Contains(note, "Starting scribe") {
		t.Errorf("being told took down what the card says:\n%s", note)
	}
}

func TestAnAgentsNameIsShownOnOneLineCutToItsRoom(t *testing.T) {
	unruly := config.Agent{Name: " quiet\n\x1b[31m\u202escribe\twith " + strings.Repeat("every plan ", 12), Run: "scribe"}
	for _, width := range []int{108, 73, 50} {
		one := resizedTo(t, newCardStage().openWith(t, unruly), width, 44)
		several, _ := pressKeys(resizedTo(t, newCardStage().openWith(t, unruly, mason), width, 44), keyCtrlEnter)
		starting, _ := pressKeys(one, keyCtrlEnter)
		for name, m := range map[string]Model{"the card": one, "the list": several, "starting it": starting} {
			view := drawn(m)
			if problem := borderProblem(view, 44); problem != "" || strings.ContainsAny(m.agents[0].Name, "\x1b\u202e\n\t") {
				t.Errorf("%s at %d cells, %s:\n%s", name, width, problem, view)
			}
			if !strings.Contains(view, "quiet [31") || !strings.Contains(view, "…") {
				t.Errorf("%s at %d cells doesn't cut the name:\n%s", name, width, view)
			}
			if name == "starting it" && !strings.Contains(view, "in ~/code/harbour/web") && !strings.Contains(view, "~/code/harbour/web ") {
				t.Errorf("starting it at %d cells doesn't say where:\n%s", width, view)
			}
		}
		if got := bottomLine(t, one); !strings.HasSuffix(got, "esc back") {
			t.Errorf("at %d cells the bottom line is %q, want the way out kept", width, got)
		}
	}
}

func TestSeveralAgentsAreAskedOf(t *testing.T) {
	for name, tt := range map[string]struct {
		pick func(Model) (Model, tea.Cmd)
		want config.Agent
	}{
		"the first":         {func(m Model) (Model, tea.Cmd) { return pressKeys(m, keyEnter) }, scribe},
		"one moved to":      {func(m Model) (Model, tea.Cmd) { return pressKeys(m, down(), keyEnter) }, mason},
		"past the top":      {func(m Model) (Model, tea.Cmd) { return pressKeys(m, up(), keyEnter) }, porter},
		"one tapped":        {func(m Model) (Model, tea.Cmd) { return tapOn(m, "porter") }, porter},
		"the key held down": {func(m Model) (Model, tea.Cmd) { return pressKeys(m, keyCtrlEnter, keyCtrlO, keyEnter) }, scribe},
		"one the wheel is on": {func(m Model) (Model, tea.Cmd) {
			return pressKeys(asModel(t, dropCmd(m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp}))), keyEnter)
		}, mason},
	} {
		t.Run(name, func(t *testing.T) {
			s := newCardStage()
			m, asked := pressKeys(s.openWith(t, scribe, mason, porter), keyCtrlEnter)
			if asked != nil || m.modal != modalAgents || !strings.Contains(drawn(m), "Start web with") || bottomLine(t, m) != "⏎ start ↑↓ move esc back" {
				t.Fatalf("control and return opened modal %v:\n%s", m.modal, drawn(m))
			}
			m.wheel.last = s.now.Add(-wheelSettle)
			m, cmd := tt.pick(m)
			if m.modal != modalNewSession || !strings.Contains(drawn(m), "Starting "+tt.want.Name+" in ~/code/harbour/web") {
				t.Errorf("under modal %v the card doesn't say it starts %s:\n%s", m.modal, tt.want.Name, drawn(m))
			}
			_, cmd = land(t, m, cmd)
			if got := s.made(); got.dir != webFolder || !slices.Equal(got.command, []string{tt.want.Run}) || !quits(cmd) {
				t.Errorf("it made a session in %q running %q, want %q in %q", got.dir, got.command, tt.want.Run, webFolder)
			}
		})
	}
}

func TestEscFromTheAgentsLeavesTheCardAsItWas(t *testing.T) {
	m := typeInCard(t, newCardStage().openWith(t, scribe, mason), "harb")
	m, _ = pressKeys(m, down())
	before := drawn(m)
	m, _ = pressKeys(m, keyCtrlEnter, down(), keyEsc)
	if m.modal != modalNewSession || drawn(m) != before {
		t.Errorf("esc went to modal %v:\n%s\nwant\n%s", m.modal, drawn(m), before)
	}
	if m, _ = pressKeys(m, keyCtrlEnter); m.agentPick.list.at != "0" {
		t.Errorf("opened again it has row %q highlighted, want the first", m.agentPick.list.at)
	}
}

// The folder is the one the user was looking at, though its project has gone since.
func TestTheAgentsAreForTheFolderHighlightedAsTheyWereAskedOf(t *testing.T) {
	s := newCardStage()
	m, _ := pressKeys(s.openWith(t, scribe, mason), keyCtrlEnter)
	s.store.catalog.Projects = slices.DeleteFunc(s.store.catalog.Projects, func(p project.Project) bool { return p.Path == webFolder })
	m = deliver(t, m, m.readProjects())
	if m.modal != modalAgents || !strings.Contains(drawn(m), "Start web with") {
		t.Fatalf("modal %v is up:\n%s", m.modal, drawn(m))
	}
	m, cmd := pressKeys(m, keyEnter)
	_, _ = land(t, m, cmd)
	if got := s.made().dir; got != webFolder {
		t.Errorf("the agent started in %q, want %q", got, webFolder)
	}
}

func TestTheAgentKeysRestAsReturnDoes(t *testing.T) {
	for _, agents := range [][]config.Agent{{scribe}, {scribe, mason}} {
		s := newCardStage()
		m := s.openWith(t, agents...)
		s.store.catalog.Projects = slices.DeleteFunc(s.store.catalog.Projects, func(p project.Project) bool { return p.Path == webFolder })
		m = deliver(t, m, m.readProjects())
		if after, cmd := pressKeys(m, keyCtrlEnter); cmd != nil || after.modal != modalNewSession {
			t.Errorf("with %d agents the key acted on the folder that took the gone one's place", len(agents))
		}
		s.later()
		if after, cmd := pressKeys(m, keyCtrlEnter); cmd == nil && after.modal != modalAgents {
			t.Errorf("with %d agents the key a moment later did nothing", len(agents))
		}
	}
}

func TestAnAgentStartsInAPathTypedOnceItIsKnownToBeAFolder(t *testing.T) {
	s := newCardStage()
	m := typeInCard(t, s.openWith(t, scribe), "~/code/harbou")
	m, asked := pressKeys(m, press('r'))
	if _, cmd := pressKeys(m, keyCtrlEnter); cmd != nil {
		t.Error("it started one before the disk answered")
	}
	m, cmd := pressKeys(settledAll(t, m, asked), keyCtrlEnter)
	_, _ = land(t, m, cmd)
	if got := s.made(); got.dir != "/home/user/code/harbour" || !slices.Equal(got.command, []string{scribe.Run}) {
		t.Errorf("it started %q in %q, want the agent in the path typed", got.command, got.dir)
	}
}

func TestAnAgentAskedForAsTheBootstrapRunsStartsOnceItHas(t *testing.T) {
	for name, keys := range map[string][]tea.KeyPressMsg{"alone": {keyCtrlEnter}, "picked": {keyCtrlEnter, down(), keyEnter}} {
		t.Run(name, func(t *testing.T) {
			agents := []config.Agent{mason}
			if name == "picked" {
				agents = []config.Agent{scribe, mason}
			}
			s := newCardStage()
			m := s.openWith(t, agents...)
			m.progressReceiver = func() tea.Msg { return nil }
			m, _ = pressKeys(m, keys...)
			if len(m.starts) != 0 || !strings.Contains(drawn(m), startStagedNote) {
				t.Fatalf("%d sessions are being started before the bootstrap ends:\n%s", len(m.starts), drawn(m))
			}
			updated, cmd := m.Update(BootstrapCompleteMsg{})
			m = updated.(Model)
			if !strings.Contains(drawn(m), "Starting mason in ~/code/harbour/web") {
				t.Errorf("the card doesn't say what it starts:\n%s", drawn(m))
			}
			_, _ = land(t, m, cmd)
			if got := s.made(); got.dir != webFolder || !slices.Equal(got.command, []string{mason.Run}) {
				t.Errorf("it made a session in %q running %q, want mason in %q", got.dir, got.command, webFolder)
			}
		})
	}
}

func TestAnAgentThatCouldntStartSaysWhyInTheCard(t *testing.T) {
	s := newCardStage()
	s.creator = failingCreator{errors.New("boom")}
	m := typeInCard(t, s.openWith(t, scribe, mason), "harb")
	m, cmd := pressKeys(m, keyCtrlEnter, keyEnter)
	m, _ = land(t, m, cmd)
	view := drawn(m)
	if want := fmt.Sprintf(MintFailedFlash, "boom"); m.modal != modalNewSession || !strings.Contains(view, want) || m.newSession.input.Value() != "harb" {
		t.Errorf("under modal %v the card doesn't say %q, what was typed kept:\n%s", m.modal, want, view)
	}
	s.creator = &recordingCreator{}
	m.sessionCreator = s.creator
	m, cmd = pressKeys(m, keyEnter)
	_, _ = land(t, m, cmd)
	if got := s.made().command; got != nil {
		t.Errorf("Return after it failed runs %q, want a shell", got)
	}
}

func TestAnAgentTheUserTurnedTheirBackOnIsntAttached(t *testing.T) {
	s := newCardStage()
	m, start := pressKeys(s.openWith(t, scribe), keyCtrlEnter)
	m, _ = pressKeys(m, keyEsc)
	if m.modal != modalNone {
		t.Fatalf("esc left modal %v, want the list", m.modal)
	}
	m, next := land(t, m, start)
	if m.Selected() != "" || quits(next) || next == nil || s.made().dir != webFolder {
		t.Errorf("selected %q, quit %v, made in %q; want it made, the list read again and no more", m.Selected(), quits(next), s.made().dir)
	}
}

func TestWhatFailedMeanwhileIsSaidOnTheAgentsCard(t *testing.T) {
	m, _ := pressKeys(newCardStage().openWith(t, scribe, mason), keyCtrlEnter)
	m.failures.add(errors.New("couldn't kill the session"))
	if m = resizedTo(t, m, 108, 43); !strings.Contains(drawn(m), "couldn't kill the session") || !m.failures.shown {
		t.Errorf("the card doesn't say it:\n%s", drawn(m))
	}
}

// A key that starts an agent answers what failed, as Return does, whatever locks are on.
// Where it starts none it is only typed, and answers nothing.
func TestAnAgentKeyAnswersAFailureOnlyWhereItActs(t *testing.T) {
	locked := keyCtrlO
	locked.Mod |= tea.ModCapsLock | tea.ModNumLock
	failing := func(m Model) Model {
		m.failures.add(errDisk)
		return resizedTo(t, m, 108, 43)
	}
	linking := newCardStage().openWith(t, scribe)
	linking.group.name = "harbour"
	linking = asModel(t, dropCmd(linking.openLinkCard("")))
	commanded := newCardStage().openWith(t, scribe)
	commanded.command = []string{"make"}
	for name, tt := range map[string]struct {
		m    Model
		want bool
	}{
		"one to start":                {newCardStage().openWith(t, scribe), true},
		"several":                     {newCardStage().openWith(t, scribe, mason), true},
		"none listed":                 {newCardStage().openWith(t), false},
		"a command given":             {commanded, false},
		"no folder to start it in":    {typeInCard(t, newCardStage().openWith(t, scribe), "zzz"), false},
		"another card's box, over it": {linking, false},
	} {
		m := failing(tt.m)
		if !m.failureOnScreen() {
			t.Fatalf("%s: precondition: the failure must be on screen:\n%s", name, drawn(m))
		}
		for _, key := range []tea.KeyPressMsg{keyCtrlO, locked} {
			if got := m.answersFailure(key); got != tt.want {
				t.Errorf("%s: %s answers it %v, want %v", name, key, got, tt.want)
			}
		}
	}
}

func TestMoreAgentsThanTheScreenHasRoomForAreScrolledTo(t *testing.T) {
	var agents []config.Agent
	for i := range 40 {
		agents = append(agents, config.Agent{Name: fmt.Sprintf("agent %02d", i), Run: "run"})
	}
	m, _ := pressKeys(resizedTo(t, newCardStage().openWith(t, agents...), 73, 20), keyCtrlEnter)
	if !strings.Contains(drawn(m), "↓ more") {
		t.Errorf("the card doesn't say there are more:\n%s", drawn(m))
	}
	if m, _ = pressKeys(m, up()); !strings.Contains(drawn(m), "agent 39") || bottomLine(t, m) != "⏎ start ↑↓ move esc back" {
		t.Errorf("the last is out of view:\n%s", drawn(m))
	}
}
