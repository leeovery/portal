package tui

import (
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/prefs"
)

// failedCard is api's card, the save of a new name for it having failed, with the
// ticks that takes run as their time comes.
func failedCard(t *testing.T, change ...tea.KeyPressMsg) (*tickedPicker, string) {
	t.Helper()
	store := &memoryProjects{catalog: groupedCatalog(), err: errDisk}
	p := tickedCard(t, store)
	p.press(keyEnter, press('2'), keyEnter)
	p.press(change...)
	return p, "couldn't rename api: " + errDisk.Error()
}

// tickedPicker runs what a picker asks for as the program would, in a bubble.
type tickedPicker struct {
	t *testing.T
	Model
	msgs chan tea.Msg
}

func tickedCard(t *testing.T, store *memoryProjects) *tickedPicker {
	t.Helper()
	return ticked(t, cardOn(t, store, "api"))
}

func ticked(t *testing.T, m Model) *tickedPicker {
	t.Helper()
	// What still ticks ends before the bubble does.
	t.Cleanup(func() { time.Sleep(time.Minute) })
	return &tickedPicker{t: t, Model: m, msgs: make(chan tea.Msg, 100)}
}

func (p *tickedPicker) send(msg tea.Msg) {
	updated, cmd := p.Update(msg)
	p.Model = updated.(Model)
	p.run(cmd)
}

func (p *tickedPicker) run(cmd tea.Cmd) {
	if cmd == nil || quits(cmd) {
		return
	}
	go func() {
		msg := cmd()
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, cmd := range batch {
				p.run(cmd)
			}
			return
		}
		p.msgs <- msg
	}()
}

// after lets d go by, taking in what comes.
func (p *tickedPicker) after(d time.Duration) {
	until := time.After(d)
	for {
		synctest.Wait()
		select {
		case msg := <-p.msgs:
			p.send(msg)
			continue
		default:
		}
		select {
		case msg := <-p.msgs:
			p.send(msg)
		case <-until:
			return
		}
	}
}

func (p *tickedPicker) press(keys ...tea.KeyPressMsg) {
	for _, key := range keys {
		p.send(key)
		p.after(time.Millisecond)
	}
}

func (p *tickedPicker) says(text string) bool { return strings.Contains(drawn(p.Model), text) }

// owed is what the picker would leave still to be said.
func (p *tickedPicker) owed() int {
	failed, _ := p.SeeThrough(io.Discard)
	return len(failed)
}

func TestAFailedSaveIsToldOnlyOnceReadAndAnswered(t *testing.T) {
	for name, tt := range map[string]struct {
		do   func(p *tickedPicker, why string)
		says bool
		owed int
	}{
		"at once":                {do: func(*tickedPicker, string) {}, says: true, owed: 1},
		"a key before it's read": {do: func(p *tickedPicker, _ string) { p.press(keyTab); p.after(2 * time.Second) }, says: true, owed: 1},
		"that key, and 3s":       {do: func(p *tickedPicker, _ string) { p.press(keyTab); p.after(3 * time.Second) }},
		"left up a minute":       {do: func(p *tickedPicker, _ string) { p.after(time.Minute) }, says: true, owed: 1},
		"3s, then a key":         {do: func(p *tickedPicker, _ string) { p.after(3 * time.Second); p.press(keyTab) }},
		"the card closed on it, it is said over the list": {do: func(p *tickedPicker, _ string) { p.press(keyEsc) }, says: true, owed: 1},
		"a prompt over it, none of its time goes by": {do: func(p *tickedPicker, why string) {
			p.press(press('d'))
			if p.says(why) {
				p.t.Error("the prompt says it, and it has no place to")
			}
			p.after(time.Minute)
			p.press(keyEsc)
			p.after(2 * time.Second)
		}, says: true, owed: 1},
		"the help over the list that says it, nor then": {do: func(p *tickedPicker, _ string) {
			p.press(keyEsc, press('?'))
			p.after(time.Minute)
			p.press(keyEsc)
			p.after(2 * time.Second)
		}, says: true, owed: 1},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				p, why := failedCard(t)
				tt.do(p, why)
				if p.says(why) != tt.says || p.owed() != tt.owed {
					t.Errorf("on screen %v and %d owed, want %v and %d:\n%s", p.says(why), p.owed(), tt.says, tt.owed, drawn(p.Model))
				}
			})
		})
	}
}

func TestWhatIsTypedInAFieldAnswersNoFailure(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &memoryProjects{catalog: groupedCatalog(), err: errDisk, held: make(chan struct{})}
		p := tickedCard(t, store)
		p.press(keyEnter, press('2'), keyEnter, keyEnter)
		close(store.held)
		p.after(3 * time.Second)
		p.press(press('x'), press('y'), tea.KeyPressMsg{Code: tea.KeyBackspace}, keyLeft)
		if !p.says("couldn't rename api") || p.owed() != 1 {
			t.Errorf("typed on, %d are owed and it draws:\n%s", p.owed(), drawn(p.Model))
		}
		if p.press(keyEsc); p.says("couldn't rename api") || p.owed() != 0 {
			t.Errorf("esc pressed, %d are owed and it draws:\n%s", p.owed(), drawn(p.Model))
		}
	})
}

func TestFailuresAreSaidOneAfterTheOther(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, first := failedCard(t, keyTab, keyTab, keyRight, keyTab)
		second := "couldn't save api's group: " + errDisk.Error()
		p.after(3 * time.Second)
		p.press(keyTab)
		if p.says(first) || !p.says(second) || p.owed() != 1 {
			t.Errorf("with the first told, %d are owed and it draws:\n%s", p.owed(), drawn(p.Model))
		}
		p.after(time.Second)
		if p.press(keyTab); !p.says(second) {
			t.Error("the second went without its 3s")
		}
		if p.after(3 * time.Second); p.says(second) || p.owed() != 0 {
			t.Errorf("with both told, %d are owed and it draws:\n%s", p.owed(), drawn(p.Model))
		}
	})
}

// The press answers it, and it goes from over the rows before the finger lifts.
func TestATapThatAnswersAFailureOnACardIsOnTheRowItWasPressedOn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := ticked(t, listModel(t, prefs.ModeByGroup, 108, 45, stepSessions("alpha"), groupedCatalog()))
		p.projectStore, p.groupEditor = &memoryProjects{catalog: groupedCatalog()}, &groupHiderStub{}
		p.press(press('g'))
		p.failures.add(errDisk)
		p.send(ProjectsLoadedMsg{Projects: groupedCatalog().Projects, Groups: groupedCatalog().Groups})
		p.after(4 * time.Second) // It has been read.
		if !p.says(errDisk.Error()) {
			t.Fatalf("the card doesn't say it:\n%s", drawn(p.Model))
		}
		rows := p.groupRows()
		group := rows[slices.IndexFunc(rows, groupRow.aGroup)]
		was := slices.IndexFunc(screen(p.Model), func(row string) bool { return strings.Contains(row, group.name) })
		p.Model, _ = tapAt(t, p.Model, was)
		if is := slices.IndexFunc(screen(p.Model), func(row string) bool { return strings.Contains(row, group.name) }); is == was || p.says(errDisk.Error()) {
			t.Fatalf("the row is drawn on %d as on %d, the failure gone as it was pressed:\n%s", is, was, drawn(p.Model))
		}
		if want := groupKey(group.name); p.groups.list.at != want {
			t.Errorf("the tap on %s has %q highlighted", want, p.groups.list.at)
		}
	})
}

// Esc over the whole screen is the way back to the list, which goes on saying it until
// it has been read.
func TestAFailureSaidOverAPreviewIsSaidOnTheListItGoesBackTo(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		store := &memoryProjects{catalog: groupedCatalog(), err: errDisk, held: make(chan struct{})}
		p := tickedCard(t, store)
		p.history = newPreviewHistory(keymapParityHistory{})
		p.Model = resizedTo(t, p.Model, 73, 44)
		p.press(keyEnter, press('2'), keyEnter, keyEsc, tea.KeyPressMsg{Code: tea.KeySpace, Text: " "})
		if !p.previewCovers() {
			t.Fatalf("the preview doesn't have the screen:\n%s", drawn(p.Model))
		}
		close(store.held)
		p.after(2 * time.Second)
		if !p.previewCovers() || !p.says("couldn't rename api") {
			t.Errorf("over the preview it draws:\n%s", drawn(p.Model))
		}
		p.press(keyEsc)
		if p.previewCovers() || !p.says("couldn't rename api") || p.owed() != 1 {
			t.Errorf("back on the list %d are owed, and it draws:\n%s", p.owed(), drawn(p.Model))
		}
		if p.after(time.Second); p.says("couldn't rename api") || p.owed() != 0 {
			t.Errorf("read for 3 s and answered, %d are owed, and it draws:\n%s", p.owed(), drawn(p.Model))
		}
	})
}

// The band over the list goes by itself, and a tap may be on its way.
func TestATapAsAToldFailureGoesOpensWhatTheUserSaw(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		m, store := hidingList(t)
		store.err = errDisk
		close(store.held)
		p := ticked(t, m)
		p.press(keyH)
		if !p.says(errDisk.Error()) {
			t.Fatalf("the list doesn't say why Lumen is still there:\n%s", drawn(p.Model))
		}
		row := func() int { return p.firstListRow() + screenRow(t, p.Model, "schema") }
		was := row()
		p.press(down())
		p.after(3 * time.Second)
		if p.says(errDisk.Error()) || row() == was {
			t.Fatalf("the band is up still, or gone with the list where it was:\n%s", drawn(p.Model))
		}
		if m, _ := tapAt(t, p.Model, was); m.Selected() != "schema" {
			t.Errorf("the tap opened %q, want schema, which was there", m.Selected())
		}
		p.after(moveSettle)
		if m, _ := tapAt(t, p.Model, was); m.Selected() == "schema" {
			t.Error("a tap once the list had stood a moment opened schema, which has moved")
		}
	})
}

// What a picker before this one left untold is told as this one's own is: over the
// list once whatever it opens on is answered, each until it has been read.
func TestAPickerTellsWhatTheOneBeforeItLeftUntold(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := ticked(t, Build(Deps{
			Lister: fakeLister{}, AskedKiller: &killerStub{}, SessionAsk: SessionAsk{Session: "alpha", Kill: true},
			Failures: []error{errors.New("One."), errors.New("Two.")},
		}))
		p.send(tea.WindowSizeMsg{Width: 108, Height: 44})
		p.send(SessionsMsg{Sessions: []Session{{Name: "alpha"}, {Name: "bravo"}}})
		p.after(2 * flashAutoClearDuration)
		if p.modal != modalKillConfirm || p.owed() != 2 {
			t.Fatalf("under modal %v, %d are left to tell, want both under the kill prompt", p.modal, p.owed())
		}
		p.press(keyY)
		p.after(2 * flashAutoClearDuration)
		for _, want := range []string{"One.", "Two."} {
			if got := bandText(p.Model); !strings.Contains(got, want) {
				t.Errorf("the band says %q, want %q", got, want)
			}
			p.after(2 * flashAutoClearDuration)
			p.press(keyDown)
		}
		if p.owed() != 0 || p.flashText != "" || bandText(p.Model) != "" {
			t.Errorf("each read, %d are left to tell and the band says %q", p.owed(), bandText(p.Model))
		}
	})
}
