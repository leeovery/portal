package tui

import (
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/project"
)

// listWithCards is a list of six sessions, the first three of acme's projects, whose
// cards can be opened. Lumen is hidden.
func listWithCards(t *testing.T) *watchedPicker {
	t.Helper()
	sessions := workingSessions(6)
	for i, dir := range []string{acmeAPI, acmeAPI, acmeSite, notes, notes, notes} {
		sessions[i] = in(dir, sessions[i])
	}
	p := watchedList(t, sessions...)
	store := &memoryProjects{catalog: orderedCatalog("Lumen")}
	p.projectEditor, p.aliasEditor, p.sessionCreator = store, &smAliasEditor{}, &recordingCreator{}
	p.folders = &fakeFolders{}
	p.projects.catalog = store.catalog
	p.Model = stood(asModel(t, dropCmd(p.Update(p.readProjects()))))
	return p
}

func (p *watchedPicker) keys(keys ...tea.KeyPressMsg) { p.Model, _ = pressKeys(p.Model, keys...) }

// chooseLumen puts the project whose card is open in Lumen, whose sessions the list
// leaves off, and closes the card.
func (p *watchedPicker) chooseLumen() { p.keys(keyTab, keyTab, keyRight, keyEsc) }

func TestWhatACardDoesToTheListIsTheUsersOwn(t *testing.T) {
	p := listWithCards(t)
	row := p.firstListRow() + screenRow(t, p.Model, "s02")
	p.keys(press('e'))
	p.chooseLumen()
	if got := itemsOf(p.sessionList.Items()); got != "s02 s03 s04 s05" || p.modal != modalNone {
		t.Fatalf("the list holds %q under modal %v, want api's sessions gone from it", got, p.modal)
	}
	if m, _ := pressKeys(p.Model, keyEnter); m.Selected() != "s02" {
		t.Errorf("Enter opened %q, want s02, where the user's own choice left the highlight", m.Selected())
	}
	if m, _ := tapAt(t, p.Model, row); m.Selected() != "s04" {
		t.Errorf("a tap opened %q, want s04, which is there now", m.Selected())
	}
}

func TestAListChangedBehindItsCards(t *testing.T) {
	overEachOther := func(p *watchedPicker, change func()) {
		p.keys(press('n'))
		for p.edit.project.Name != "api" {
			p.keys(keyTab)
			if p.modal == modalEditProject && p.edit.project.Name != "api" {
				p.keys(keyEsc)
			}
			if p.modal == modalNewSession {
				p.keys(keyDown)
			}
		}
		change()
		p.keys(keyEsc)
		if p.modal != modalNewSession || p.lastDrawn == nil {
			t.Fatalf("with one card closed modal %v is up, and the list as it was drawn kept: %v", p.modal, p.lastDrawn != nil)
		}
		p.keys(keyEsc)
	}
	for name, tt := range map[string]struct {
		under func(p *watchedPicker, change func())
		// tapped is what a tap where s02 was opens, and kept whether Enter acts.
		tapped string
	}{
		"behind one card": {func(p *watchedPicker, change func()) {
			p.keys(press('e'))
			change()
			p.keys(keyEsc)
		}, "s02"},
		"behind a card over a card": {overEachOther, "s02"},
		"behind one that then moved the highlight on": {func(p *watchedPicker, change func()) {
			p.keys(press('e'))
			change()
			p.chooseLumen()
		}, "s04"},
	} {
		t.Run(name, func(t *testing.T) {
			p := listWithCards(t)
			row := p.firstListRow() + screenRow(t, p.Model, "s02")
			tt.under(p, func() { p.Model = listed(t, p.Model, without(p.sessions, "s00")) })
			if m, _ := pressKeys(p.Model, keyEnter); m.Selected() != "" {
				t.Errorf("Enter opened %q, want nothing: s00 was highlighted when the list was last seen", m.Selected())
			}
			if m, _ := tapAt(t, p.Model, row); m.Selected() != tt.tapped {
				t.Errorf("a tap where s02 was opened %q, want %q", m.Selected(), tt.tapped)
			}
		})
	}
}

// The preview gives way to a card as to any prompt, reading nothing behind it.
func TestThePreviewGivesWayToACard(t *testing.T) {
	p := listWithCards(t)
	p.history = newPreviewHistory(keymapParityHistory{})
	p.keys(keySpace)
	if !previewing(p.Model) || p.preview.stop == nil {
		t.Fatal("␣ opened no preview")
	}
	p.keys(press('n'))
	if p.preview.stop != nil || strings.Contains(drawn(p.Model), "preview") {
		t.Errorf("the card is over a preview still read, %v, or drawn:\n%s", p.preview.stop != nil, drawn(p.Model))
	}
	p.keys(keyEsc)
	if !previewing(p.Model) || p.preview.stop == nil {
		t.Error("the preview didn't come back as the card closed")
	}
}

func TestTheCardsOverWhatIsFound(t *testing.T) {
	p := listWithCards(t)
	p.keys(keySlash, press('s'), press('0'), press('2'), keyTab)
	for _, card := range []struct {
		key  tea.KeyPressMsg
		open modalState
	}{{press('e'), modalEditProject}, {press('n'), modalNewSession}} {
		if p.keys(card.key); p.modal != card.open {
			t.Fatalf("%s opened modal %v, want %v", card.key, p.modal, card.open)
		}
		if card.open == modalEditProject && p.edit.project.Path != acmeSite {
			t.Errorf("e opened the card of %s, want that of the session found", p.edit.project.Path)
		}
		p.keys(keyEsc)
		if got := itemsOf(p.sessionList.VisibleItems()); got != "s02" || p.sessionList.query() != "s02" {
			t.Errorf("the card closed, %q finds %q, want s02 found still", p.sessionList.query(), got)
		}
	}
}

// Why something the user asked for failed is said before what the sessions last
// stopped by, which waits.
func TestAFailureIsSaidOverTheStopsBand(t *testing.T) {
	p := watchedList(t, workingSessions(3)...)
	asleep := asleepFor("dormant", time.Hour)
	asleep.Slept = SleptAtStop
	p.Model = asModel(t, dropCmd(p.Update(SessionsMsg{Sessions: append(workingSessions(3), asleep), Stop: restartedAt(testNow.Add(-time.Hour))})))
	stop := bandText(p.Model)
	if !strings.Contains(stop, "This Mac restarted") {
		t.Fatalf("the band says %q, want the restart", stop)
	}
	p.failures.add(errDisk)
	p.keys(keyDown)
	if got := bandText(p.Model); !strings.Contains(got, errDisk.Error()) {
		t.Errorf("the band says %q, want the failure", got)
	}
	p.keys(keyDown)
	p.Model = asModel(t, dropCmd(p.Update(failureLastedMsg{p.failures.gen})))
	if got := bandText(p.Model); got != stop {
		t.Errorf("the failure told, the band says %q, want %q", got, stop)
	}
}

// A card left open costs what the list under it does: a look each second, and
// neither the disk nor the projects read again as the sessions change.
func TestACardLeftOpenCostsWhatTheListDoes(t *testing.T) {
	p := listWithCards(t)
	looked := make(chan string, 1000)
	p.folders = &fakeFolders{looked: looked}
	var cmd tea.Cmd
	p.Model, cmd = pressKeys(p.Model, press('n'))
	p.Model = settledAll(t, p.Model, cmd)
	asked := len(looked)
	if asked == 0 {
		t.Fatal("the card asked the disk nothing as it opened")
	}
	p.watcher.looks, p.lister.asked, p.projects.loads = 0, 0, 0
	for i := range 10 {
		w := p.watch()
		for range 50 {
			if found, changed := w.look(); changed {
				t.Fatalf("a look found %T with nothing changed", found)
			}
		}
		watch := p.watchGen
		p.watcher.doing = map[string]agents.Doing{"s02": {Mark: agents.Asking, Since: testNow.Add(-time.Duration(i) * time.Hour)}}
		found, changed := w.look()
		if !changed {
			t.Fatal("an agent's change wasn't seen")
		}
		cmd := p.takeIn(t, found)
		if p.watchGen == watch {
			t.Error("the list under the card is watched no more")
		}
		p.StopWatching()
		p.Model = settledAll(t, p.Model, cmd)
	}
	if p.lister.asked+p.projects.loads != 0 || len(looked) != asked {
		t.Errorf("ten changes under the card listed the sessions %d times, loaded the projects %d and asked the disk of %d folders; want none",
			p.lister.asked, p.projects.loads, len(looked)-asked)
	}
}

func TestAnArrowInACardsRestEndsNone(t *testing.T) {
	rows := []string{"one", "two", "three"}
	at := func(ms int) time.Time { return testNow.Add(time.Duration(ms) * time.Millisecond) }
	rested := func(steps ...int) cardList {
		l := cardList{at: "gone"}
		l.hold(rows, true, at(0))
		for _, ms := range steps {
			l.step(rows, lineDown, at(ms))
		}
		return l
	}
	for name, tt := range map[string]struct {
		steps []int
		until int
	}{
		"none pressed":           {nil, 300},
		"one, from itself":       {[]int{200}, 500},
		"held down, 600 at most": {[]int{200, 400, 550}, 600},
	} {
		t.Run(name, func(t *testing.T) {
			if l := rested(tt.steps...); !l.rests(at(tt.until-1)) || l.rests(at(tt.until)) {
				t.Errorf("Enter waits at %d ms %v, and at %d %v; want it to act from the second", tt.until-1, l.rests(at(tt.until-1)), tt.until, l.rests(at(tt.until)))
			}
		})
	}
	typed := rested(200)
	typed.ask()
	if typed.hold(rows, true, at(210)); typed.rests(at(210)) {
		t.Error("Enter waits after typing that found the row highlighted")
	}
}

// What was asked of a session and didn't happen is said wherever the user is as it
// fails, and is still to be told until they have had time to read it.
func TestASessionsActionThatFailsUnderACardIsSaidThere(t *testing.T) {
	refused := errors.New("s01 isn't answering")
	for name, asked := range map[string][]tea.KeyPressMsg{
		"a kill":   {press('k'), press('y')},
		"a snooze": {press('z')},
		"a rename": {press('r'), press('2'), keyEnter},
	} {
		t.Run(name, func(t *testing.T) {
			p := listWithCards(t)
			p.sessionKiller, p.sessionSnoozer, p.sessionLabeller = &killerStub{err: refused}, &snoozerStub{err: refused}, &recordingLabeller{err: refused}
			m, ask := pressKeys(p.Model, asked...)
			p.Model, _ = pressKeys(m, press('n'))
			p.Model = asModel(t, dropCmd(p.Update(ask())))
			if view := drawn(p.Model); p.modal != modalNewSession || !strings.Contains(view, refused.Error()) {
				t.Errorf("the card open, the screen is:\n%s\nwant it saying %q", view, refused)
			}
			p.keys(keyEsc)
			if got := bandText(p.Model); !strings.Contains(got, refused.Error()) {
				t.Errorf("back on the list, the band says %q, want %q", got, refused)
			}
			if owed, _ := p.SeeThrough(io.Discard); len(owed) != 1 || !errors.Is(owed[0], refused) {
				t.Errorf("closed at once, the picker leaves %v to be told, want %v", owed, refused)
			}
		})
	}
}

// Nobody has seen the list under the card a command opens, so nothing pressed as the
// card closes can be meant for the row it shows first.
func TestTheKeysRestAsTheCardThePickerOpenedOnCloses(t *testing.T) {
	now := testNow
	m := Build(Deps{Lister: fakeLister{}, Creator: &recordingCreator{}, Command: []string{"make"}})
	m.now = func() time.Time { return now }
	m = resizedTo(t, m, 120, 40)
	m = asModel(t, dropCmd(m.Update(SessionsMsg{Sessions: workingSessions(3)})))
	now = now.Add(time.Second)
	m, _ = pressKeys(m, keyEsc)
	if early, _ := pressKeys(m, keyEnter); early.Selected() != "" {
		t.Errorf("Enter as the card closed opened %q", early.Selected())
	}
	now = now.Add(moveSettle)
	if later, _ := pressKeys(m, keyEnter); later.Selected() != "s00" {
		t.Errorf("Enter a moment after opened %q, want s00", later.Selected())
	}
}

// With the projects unread, nothing tells a folder is no project's.
func TestEditingAProjectThatCouldntBeReadSaysWhy(t *testing.T) {
	const why = "Portal can't make sense of projects.json: Run portal doctor to see why"
	unread := ProjectsLoadedMsg{Err: project.ErrMalformed}
	t.Run("on the list", func(t *testing.T) {
		m := resizedTo(t, New(fakeLister{}, WithProjectStore(noProjects{}), WithProjectEditor(stubProjectEditor{}), WithAliasEditor(stubAliasEditor{})), 120, 40)
		m = asModel(t, dropCmd(m.Update(SessionsMsg{Sessions: workingSessions(1)})))
		m = asModel(t, dropCmd(m.Update(unread)))
		if m, _ = pressKeys(m, press('e')); !strings.Contains(bandText(m), why) {
			t.Errorf("e says %q, want %q", bandText(m), why)
		}
	})
	t.Run("in the new-session card", func(t *testing.T) {
		s := newCardStage()
		m := resizedTo(t, s.model(t, s.deps()), 200, 44)
		m = asModel(t, dropCmd(m.Update(SessionsMsg{})))
		m = asModel(t, dropCmd(m.Update(unread)))
		m, _ = pressKeys(m, press('n'), keyTab)
		if m.newSession.note.text == "" || !strings.HasPrefix(m.newSession.note.text, why) {
			t.Errorf("⇥ says %q, want %q", m.newSession.note.text, why)
		}
	})
}
