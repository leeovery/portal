package tui

import (
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
)

const (
	everySession   = "invoices queue sign-in shuttle sleeper mute"
	harbourAlone   = "invoices queue sign-in sleeper"
	lumenAlone     = "wick"
	noGroupAlone   = "shuttle mute"
	showingHarbour = "Showing harbour only."
)

// alone is the picker with the group row that begins with name shown alone, the
// cursor having been on the session at.
func (s cardStage) alone(t *testing.T, at, name string) Model {
	t.Helper()
	m := s.openGroups(t, at)
	for range 5 {
		if strings.HasPrefix(onRow(t, m), name) {
			return stood(does(t, m, keyEnter))
		}
		m = does(t, m, keyDown)
	}
	t.Fatalf("the card has no row for %s:\n%s", name, drawn(m))
	return m
}

func wantShown(t *testing.T, m Model, want, band string) {
	t.Helper()
	if got, over := itemsOf(m.sessionList.VisibleItems()), bandSays(m); got != want || over != band {
		t.Errorf("the list holds %q under %q, want %q under %q:\n%s", got, over, want, band, drawn(m))
	}
}

// bandSays is bandText, one space between its words.
func bandSays(m Model) string { return strings.Join(strings.Fields(bandText(m)), " ") }

func TestEnterOnTheGroupsCardShowsOneAlone(t *testing.T) {
	for name, tt := range map[string]struct {
		at, row     string
		shown, band string
		count, on   string
	}{
		"the group the cursor is in": {"queue", "harbour", harbourAlone, showingHarbour, "3 running · 1 asleep", "queue"},
		"another, on its first":      {"queue", "lumen", lumenAlone, "Showing lumen only.", "1 running · 0 asleep", "wick"},
		"those in none":              {"shuttle", "no group", noGroupAlone, "Showing what's in no group only.", "2 running · 0 asleep", "shuttle"},
	} {
		t.Run(name, func(t *testing.T) {
			s := groupsStage()
			m := s.alone(t, tt.at, tt.row)
			if m.modal != modalNone {
				t.Fatalf("Enter left modal %v open", m.modal)
			}
			band := tt.band + " esc show all"
			wantShown(t, m, tt.shown, band)
			if got := selectedSessionName(t, m); got != tt.on || !strings.HasSuffix(strings.TrimRight(headerText(m), " "), tt.count) {
				t.Errorf("on %q under %q, want %q counting %s", got, headerText(m), tt.on, tt.count)
			}
			if view := drawn(m); strings.Contains(view, "hidden") || strings.Contains(view, "harbour/") {
				t.Errorf("the list counts the hidden, or says its group on each row:\n%s", view)
			}

			m = does(t, m, keyEsc)
			on := tt.on
			if tt.row == "lumen" { // Hidden, it is left off again.
				on = "invoices"
			}
			wantShown(t, m, everySession, "")
			if got := selectedSessionName(t, m); got != on || len(s.store.changes()) > 0 {
				t.Errorf("esc left it on %q, having stored %q; want %q and nothing stored", got, s.store.changes(), on)
			}
			if _, cmd := pressKeys(m, keyEsc); !quits(cmd) {
				t.Error("esc once more doesn't quit")
			}
		})
	}
}

func TestAGroupIsAloneInEveryOrder(t *testing.T) {
	m := groupsStage().alone(t, "invoices", "harbour")
	for _, tt := range []struct {
		order prefs.SessionListMode
		shown string
	}{
		{prefs.ModeByGroup, "[harbour] invoices queue sign-in sleeper"},
		{prefs.ModeMostRecent, "invoices queue sign-in sleeper"},
		{prefs.ModeAll, "invoices queue sign-in sleeper"},
		{prefs.ModeByState, harbourAlone},
	} {
		m = does(t, m, press('s'))
		wantShown(t, m, tt.shown, showingHarbour+" esc show all")
		if m.sessionListMode != tt.order {
			t.Errorf("s went to %v, want %v", m.sessionListMode, tt.order)
		}
	}
}

func TestAllGroupsShowsThemAllButThoseHidden(t *testing.T) {
	s := groupsStage()
	m := does(t, s.alone(t, "queue", "harbour"), keyG)
	if got := onRow(t, m); !strings.HasPrefix(got, "harbour ") {
		t.Fatalf("the card opens on %q, want the group shown alone", got)
	}
	m = does(t, m, keyUp, keyEnter)
	wantShown(t, m, everySession, "")
	if len(s.store.changes()) > 0 || !slices.Equal(m.hiddenGroups(), []string{"lumen"}) {
		t.Errorf("stored %q with %q hidden, want lumen hidden still", s.store.changes(), m.hiddenGroups())
	}
}

// Finding looks in every group, and the group shown alone is what it goes back to.
func TestFindingLooksPastTheGroupShownAlone(t *testing.T) {
	m := does(t, groupsStage().alone(t, "queue", "harbour"), keySlash)
	wantShown(t, m, harbourAlone, showingHarbour)
	m = does(t, m, press('l'), press('o'), press('o'))
	wantShown(t, m, "mute shuttle", "")
	if !strings.Contains(headerText(m), "2 of 7") {
		t.Errorf("it finds:\n%s", drawn(m))
	}
	left := does(t, m, keyDown, keyEsc)
	wantShown(t, left, harbourAlone, showingHarbour+" esc show all")
	if got := selectedSessionName(t, left); got != "queue" {
		t.Errorf("esc from a match that isn't shown left it on %q, want where it began", got)
	}
	if found := does(t, left, before(letters("queue"), keySlash)...); !strings.Contains(drawn(found), "harbour/web") {
		t.Errorf("found, it doesn't say which group it is in:\n%s", drawn(found))
	}
}

// The line finding began on gone, the keys rest as the box closes, though the one group
// shown has no other to be on.
func TestTheKeysRestAsFindingEndsOnAGroupLeftEmpty(t *testing.T) {
	m := groupsStage().alone(t, "shuttle", "no group")
	now := testNow
	m.now = func() time.Time { return now }
	m, _ = pressKeys(m, keySlash, press('i'))
	updated, _ := m.Update(SessionsMsg{Sessions: sessionsInGroups()[:5]})
	now = now.Add(time.Second)
	m, _ = pressKeys(updated.(Model), keyEsc, keyEsc)
	if entered, _ := pressKeys(m, keyEnter); entered.Selected() != "" {
		t.Errorf("Enter opened %q before anyone could have seen it highlighted", entered.Selected())
	}
	now = now.Add(moveSettle)
	if entered, _ := pressKeys(m, keyEnter); entered.Selected() != "invoices" {
		t.Errorf("a moment later Enter opened %q, want invoices", entered.Selected())
	}
}

// Each esc is of what stands uppermost, and nothing under it.
func TestEscDoesOneThingAtATime(t *testing.T) {
	m := groupsStage().alone(t, "queue", "harbour")
	m.bufferedWarnings = []BootstrapWarning{{Lines: []string{"the restore is unfinished"}}}
	m.stop = restartedAt(testNow)
	m.rebuildSessionList()
	m.setFlash("nothing to kill")
	for _, want := range []string{
		"⚠ nothing to kill", showingHarbour + " esc show all", "⚠ the restore is unfinished esc dismiss",
	} {
		if got := bandSays(m); got != want {
			t.Fatalf("the band says %q, want %q", got, want)
		}
		m, _ = pressKeys(m, keyEsc)
	}
	if !m.tellsOfStop() || !strings.HasPrefix(bandSays(m), "This Mac restarted") {
		t.Fatalf("the band says %q, want the restart", bandSays(m))
	}
	m, _ = pressKeys(m, keyEsc)
	if _, cmd := pressKeys(m, keyEsc); m.stop.Untold || !quits(cmd) {
		t.Error("the last esc doesn't leave the page")
	}
}

// What passes is all an esc on it answers.
func TestEscOnWhatIsOverTheGroupAloneLeavesIt(t *testing.T) {
	for name, over := range map[string]func(m *Model){
		"a flash":   func(m *Model) { m.setFlash("nothing to kill") },
		"a failure": func(m *Model) { m.failures.add(errDisk) },
	} {
		m := groupsStage().alone(t, "queue", "harbour")
		over(&m)
		m, cmd := pressKeys(m, keyEsc)
		if !m.alone.is("harbour") || quits(cmd) {
			t.Errorf("esc on %s showed every group, or quit", name)
		}
	}
	t.Run("a name being saved", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			c := contest(t)
			c.byGroup("harbour", "harbour/api")
			c.press(keyG, keyEnter)
			c.renameToQuay()
			c.press(keyEsc, keyEsc, keyH)
			if want := "Still saving harbour's new name…"; bandSays(c.Model) != want {
				c.Fatalf("the band says %q, want %q", bandSays(c.Model), want)
			}
			c.press(keyEsc)
			wantShown(t, c.Model, "[harbour] harbour/api", showingHarbour+" esc show all")
			c.press(keyEsc)
			wantShown(t, c.Model, "[harbour] harbour/api", "")
			c.release()
		})
	})
}

func TestAPickKeepsTheGroupAlone(t *testing.T) {
	m := does(t, groupsStage().alone(t, "queue", "harbour"), press('m'))
	wantShown(t, m, harbourAlone, showingHarbour)
	m = does(t, m, keyEsc)
	wantShown(t, m, harbourAlone, showingHarbour+" esc show all")
}

// To hide what is shown alone is to have it off the list.
func TestHidingTheGroupShownAloneTakesItOffTheList(t *testing.T) {
	const others = "shuttle mute"
	t.Run("from the list", func(t *testing.T) {
		s := groupsStage()
		m := does(t, s.alone(t, "queue", "harbour"), press('s'), keyH)
		wantShown(t, m, "[harbour 4 hidden] [lumen 1 hidden] [] mute shuttle", "")
		requireOn(t, m, groupLine("harbour"))
		if want := []string{"hide harbour"}; !slices.Equal(s.store.changes(), want) {
			t.Errorf("stored %q, want %q", s.store.changes(), want)
		}
	})
	t.Run("from its card", func(t *testing.T) {
		m := does(t, groupsStage().alone(t, "queue", "harbour"), keyG, keyH, keyEsc)
		wantShown(t, m, others, "")
	})
	t.Run("while a name is being saved, nothing", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			c := contest(t)
			c.byGroup("harbour", "harbour/api")
			c.renameToQuay()
			c.press(keyEsc, keyEnter, keyH)
			if !c.alone.is("harbour") || !strings.HasPrefix(bandSays(c.Model), "Still saving") {
				c.Errorf("alone is %+v under %q", c.alone, bandSays(c.Model))
			}
			c.release()
			if want := "Showing quay only. esc show all"; bandSays(c.Model) != want || itemsOf(c.sessionList.Items()) != "[quay] harbour/api" {
				c.Errorf("renamed, the list holds %q under %q, want %q", itemsOf(c.sessionList.Items()), bandSays(c.Model), want)
			}
		})
	})
}

// Shown once hidden, it goes on being alone.
func TestShowingTheHiddenGroupShownAloneChangesNothingShown(t *testing.T) {
	s := groupsStage()
	m := does(t, s.alone(t, "queue", "lumen"), keyG, keyH, keyEsc)
	wantShown(t, m, lumenAlone, "Showing lumen only. esc show all")
	if want := []string{"show lumen"}; !slices.Equal(s.store.changes(), want) {
		t.Errorf("stored %q, want %q", s.store.changes(), want)
	}
}

// By group its heading says that it is hidden, until h shows it, alone still.
func TestTheHiddenGroupShownAloneByGroup(t *testing.T) {
	const band = "Showing lumen only. esc show all"
	s := groupsStage()
	m := s.alone(t, "queue", "lumen")
	keeper := &foldKeeper{}
	m.foldPersister = keeper
	m = does(t, m, press('s'))
	wantShown(t, m, "[lumen hidden] wick", band)
	if len(keeper.kept) != 0 {
		t.Errorf("shown alone, its own fold was kept as %+v, want it left", keeper.kept)
	}
	m = does(t, m, keyH)
	wantShown(t, m, "[lumen] wick", band)
	requireOn(t, m, groupLine("lumen"))
	if want := []string{"show lumen"}; !slices.Equal(s.store.changes(), want) {
		t.Errorf("stored %q, want %q", s.store.changes(), want)
	}
}

func TestAGroupShownAloneThatGoes(t *testing.T) {
	const gone = "⚠ " + harbourGone
	t.Run("elsewhere, every group is shown, and why is said", func(t *testing.T) {
		s := groupsStage()
		m := s.alone(t, "queue", "harbour")
		s.removes("harbour")
		m = s.read(t, m)
		wantShown(t, m, everySession, gone)
		if got := selectedSessionName(t, m); got != "queue" {
			t.Errorf("the cursor went to %q, want queue still", got)
		}
	})
	t.Run("elsewhere, behind a card, the card says so", func(t *testing.T) {
		s := groupsStage()
		m := does(t, s.alone(t, "queue", "harbour"), keyG)
		s.removes("harbour")
		if m = s.read(t, m); !strings.Contains(says(m), gone) {
			t.Errorf("the card is\n%s", drawn(m))
		}
	})
	t.Run("deleted here, every group is shown", func(t *testing.T) {
		m := does(t, groupsStage().alone(t, "queue", "harbour"), keyG, press('d'), press('y'), keyEsc)
		wantShown(t, m, everySession, "")
	})
	t.Run("spelled anew elsewhere, it is by that", func(t *testing.T) {
		s := groupsStage()
		m := s.alone(t, "queue", "harbour")
		s.store.catalog.Groups = slices.Clone(s.store.catalog.Groups)
		s.store.catalog.Groups[0].Name = "Harbour"
		wantShown(t, s.read(t, m), harbourAlone, "Showing Harbour only. esc show all")
	})
}

func TestAGroupShownAloneWithNoSessionSaysSo(t *testing.T) {
	s := groupsStage()
	m := s.alone(t, "queue", "orchard")
	if view := drawn(m); !strings.Contains(view, "Showing orchard only.") || !strings.Contains(view, "No session is in orchard.") || strings.Contains(view, "No sessions") {
		t.Errorf("the list says:\n%s", view)
	}
	m = does(t, m, keyG)
	if got := onRow(t, m); !strings.HasPrefix(got, "orchard ") {
		t.Errorf("the card opens on %q, want orchard", got)
	}

	t.Run("its last session gone", func(t *testing.T) {
		m := s.alone(t, "queue", "no group")
		updated, _ := m.Update(SessionsMsg{Sessions: sessionsInGroups()[:5]})
		if view := drawn(updated.(Model)); !strings.Contains(view, "Every session is in a group.") || strings.Contains(view, "No sessions") {
			t.Errorf("the list says:\n%s", view)
		}
	})
}

// The band is there to be read on any screen, its name cut where it must be.
func TestTheBandOfAGroupShownAloneFits(t *testing.T) {
	for name, tt := range map[string]struct {
		w, h int
		hint bool
	}{
		"narrow": {40, 30, true}, "too narrow for its hint": {30, 30, false}, "short": {108, 10, true},
	} {
		t.Run(name, func(t *testing.T) {
			m := resizedTo(t, groupsStage().alone(t, "queue", "harbour"), tt.w, tt.h)
			if got := bandSays(m); !strings.Contains(got, "Showing harbour") || strings.Contains(got, "esc show all") != tt.hint {
				t.Errorf("the band says %q, want its hint %v", got, tt.hint)
			}
			if rows := strings.Split(m.View().Content, "\n"); len(rows) != tt.h {
				t.Errorf("the screen is %d rows, want %d", len(rows), tt.h)
			}
		})
	}
	if m := resizedTo(t, groupsStage().alone(t, "queue", "harbour"), 108, 9); bandText(m) != "" || !strings.Contains(drawn(m), "queue") {
		t.Errorf("with one row or two for the list and the band, they are\n%s", drawn(m))
	}
	long := groupsStage().alone(t, "queue", "harbour")
	long.catalog.Groups[0].Name = strings.Repeat("harbour and yards ", 20)
	long.alone.name = long.catalog.Groups[0].Name
	if rows := strings.Count(resizedTo(t, long, 73, 20).renderActiveNoticeBand(), "\n") + 1; rows != 5 {
		t.Errorf("a name of %d letters takes %d rows, want 5", len(long.alone.name), rows)
	}
}

func TestGIsNamedWhateverIsHidden(t *testing.T) {
	m := groupsStage().alone(t, "queue", "harbour")
	if row := footerRowVisible(t, sessionsFooterOf(m)); !strings.Contains(row, "g groups") {
		t.Errorf("the footer is %q, want g named", row)
	}
	help, _ := pressKeys(m, tea.KeyPressMsg{Code: '?', Text: "?"})
	if view := drawn(help); !strings.Contains(view, "Show one group, hide or edit them") {
		t.Errorf("help doesn't name g:\n%s", view)
	}
}

// Esc answers only what is on the screen: with one group's band there, the warnings
// under it are neither dismissed nor in the way of what else Esc is for.
func TestEscLeavesTheWarningsUnderTheGroupAlone(t *testing.T) {
	for name, tt := range map[string]struct {
		in   tea.KeyPressMsg
		left func(m Model) bool
	}{
		"a pick":           {press('m'), func(m Model) bool { return !m.multiSelectMode }},
		"an empty box":     {keySlash, func(m Model) bool { return !m.finding() }},
		"the list, at all": {keyDown, func(m Model) bool { return !m.alone.on }},
	} {
		t.Run(name, func(t *testing.T) {
			m := groupsStage().alone(t, "queue", "harbour")
			m.bufferedWarnings = []BootstrapWarning{{Lines: []string{"the restore is unfinished"}}}
			m, cmd := pressKeys(m, tt.in, keyEsc)
			if len(m.bufferedWarnings) != 1 || !tt.left(m) || quits(cmd) {
				t.Errorf("esc left %d warnings, having done its work %v:\n%s", len(m.bufferedWarnings), tt.left(m), drawn(m))
			}
		})
	}
}

func TestEscOnAFailureLeavesTheWarningsUnderIt(t *testing.T) {
	m, _ := pressKeys(groupsStage().openGroups(t, "queue"), keyEsc)
	m.bufferedWarnings = []BootstrapWarning{{Lines: []string{"the restore is unfinished"}}}
	m.failures.add(errDisk)
	if m, _ = pressKeys(m, keyEsc); len(m.bufferedWarnings) != 1 {
		t.Error("esc on the failure dismissed the warnings unseen")
	}
}

// An Esc is spent on a failure once. The next does its own job, though the failure is up
// still, and what that hides goes unanswered.
func TestASecondEscOnAFailureDoesItsOwnJob(t *testing.T) {
	failing := func(m Model) Model {
		m.failures.add(errDisk)
		m, _ = pressKeys(m, press('i')) // A key that answers it is no Esc.
		return m
	}
	esc := func(t *testing.T, m Model) (Model, bool) {
		t.Helper()
		first, cmd := pressKeys(m, keyEsc)
		if quits(cmd) || first.alone.on != m.alone.on || first.finding() != m.finding() || first.multiSelectMode != m.multiSelectMode {
			t.Fatalf("the first esc did more than answer:\n%s", drawn(first))
		}
		second, cmd := pressKeys(first, keyEsc)
		if second.failures.said() != errDisk.Error() {
			t.Errorf("unread, %q is all there is to tell", second.failures.said())
		}
		return second, quits(cmd)
	}
	list := func(t *testing.T) Model {
		m, _ := pressKeys(groupsStage().openGroups(t, "queue"), keyEsc)
		return m
	}
	t.Run("one group alone", func(t *testing.T) {
		if m, quit := esc(t, failing(groupsStage().alone(t, "queue", "harbour"))); m.alone.on || quit {
			t.Errorf("harbour is alone still %v, or it quit %v", m.alone.on, quit)
		}
	})
	t.Run("the find box", func(t *testing.T) {
		m, _ := pressKeys(list(t), keySlash)
		if m, quit := esc(t, failing(m)); m.finding() || quit {
			t.Errorf("it is finding still %v, or it quit %v", m.finding(), quit)
		}
	})
	t.Run("a pick", func(t *testing.T) {
		m, _ := pressKeys(list(t), press('m'))
		if m, quit := esc(t, failing(m)); m.multiSelectMode || quit {
			t.Errorf("it is picking still %v, or it quit %v", m.multiSelectMode, quit)
		}
	})
	t.Run("the list, over what is untold", func(t *testing.T) {
		m := list(t)
		m.bufferedWarnings = []BootstrapWarning{{Lines: []string{"the restore is unfinished"}}}
		m.stop = restartedAt(testNow)
		m.rebuildSessionList()
		m, quit := esc(t, failing(m))
		if !quit || len(m.bufferedWarnings) != 1 || !m.stop.Untold {
			t.Errorf("it quit %v, with %d warnings and the stop untold %v", quit, len(m.bufferedWarnings), m.stop.Untold)
		}
	})
	t.Run("a flash come over it", func(t *testing.T) {
		m := failing(list(t))
		m.setFlash("nothing to kill")
		m, cmd := pressKeys(m, keyEsc)
		if quits(cmd) || bandSays(m) != "⚠ "+errDisk.Error() {
			t.Fatalf("esc on the flash quit %v, the band saying %q", quits(cmd), bandSays(m))
		}
		if _, quit := esc(t, m); !quit {
			t.Error("two more don't quit")
		}
	})
}

// tapsOn is what a tap on the row that names session opens, as the screen has it now.
func tapsOn(t *testing.T, m Model, session string) string {
	t.Helper()
	y := slices.IndexFunc(strings.Split(drawn(m), "\n"), func(row string) bool { return strings.Contains(row, session) })
	if y < 0 {
		t.Fatalf("no row names %s:\n%s", session, drawn(m))
	}
	tapped, _ := tapAt(t, m, y)
	return tapped.Selected()
}

// The group shown alone having held the whole list, its band alone moves the rows, by
// the user's own key.
func TestATapGoesByTheRowsTheGroupsCardLeft(t *testing.T) {
	s := groupsStage()
	s.store.catalog = s.store.catalog.EveryGroupShown()
	m, _ := pressKeys(s.openGroups(t, "queue"), keyEsc)
	updated, _ := m.Update(SessionsMsg{Sessions: sessionsInGroups()[:4]})
	m, _ = pressKeys(stood(updated.(Model)), keyG, keyEnter)
	wantShown(t, m, harbourAlone, showingHarbour+" esc show all")
	if got := tapsOn(t, m, "queue"); got != "queue" {
		t.Errorf("as harbour is shown alone, a tap on queue opened %q", got)
	}
	m, _ = pressKeys(stood(m), keyG, keyUp, keyEnter)
	wantShown(t, m, harbourAlone, "")
	if got := tapsOn(t, m, "queue"); got != "queue" {
		t.Errorf("as every group is shown, a tap on queue opened %q", got)
	}
}

// removes takes the group called name from the store, or every one for "".
func (s cardStage) removes(name string) {
	s.store.catalog.Groups = slices.DeleteFunc(slices.Clone(s.store.catalog.Groups), func(g project.Group) bool {
		return name == "" || g.Name == name
	})
}

const (
	harbourGone = "harbour has gone, so every group is shown"
	noneLeft    = "No group is left, so every session is shown"
)

func TestWhyEveryGroupIsBackIsToldLikeAFailure(t *testing.T) {
	timedOut := func(m Model) Model {
		updated, _ := m.Update(flashTickMsg{Gen: m.flashGen})
		return updated.(Model)
	}
	t.Run("an esc meant to show every group answers it alone", func(t *testing.T) {
		s := groupsStage()
		m := s.alone(t, "queue", "harbour")
		s.removes("harbour")
		m, cmd := pressKeys(s.read(t, m), keyEsc)
		if quits(cmd) || bandSays(m) != "⚠ "+harbourGone {
			t.Errorf("esc quit %v, the band saying %q", quits(cmd), bandSays(m))
		}
		updated, _ := m.Update(failureLastedMsg{m.failures.gen})
		if m = updated.(Model); bandSays(m) != "" {
			t.Errorf("answered, and up for as long as it takes to read, it says %q still", bandSays(m))
		}
		if _, cmd := pressKeys(m, keyEsc); !quits(cmd) {
			t.Error("with nothing left to answer, esc doesn't quit")
		}
	})
	for name, tt := range map[string]struct{ open, leave tea.KeyPressMsg }{
		"help":   {tea.KeyPressMsg{Code: '?', Text: "?"}, keyEsc},
		"prompt": {press('k'), keyEsc},
	} {
		t.Run("behind a "+name+", once that closes", func(t *testing.T) {
			s := groupsStage()
			m, _ := pressKeys(s.alone(t, "queue", "harbour"), tt.open)
			s.removes("harbour")
			m, _ = pressKeys(timedOut(s.read(t, m)), tt.leave)
			if got := bandSays(m); got != "⚠ "+harbourGone {
				t.Errorf("the band says %q", got)
			}
		})
	}
	t.Run("in a card typed in", func(t *testing.T) {
		s := groupsStage()
		m, _ := pressKeys(s.alone(t, "queue", "harbour"), press('n'))
		s.removes("harbour")
		m, _ = pressKeys(s.read(t, m), press('a'))
		if !strings.Contains(says(m), harbourGone) {
			t.Errorf("a letter took it down:\n%s", drawn(m))
		}
	})
	t.Run("of those in no group, once there is none", func(t *testing.T) {
		s := groupsStage()
		m := s.alone(t, "shuttle", "no group")
		s.removes("")
		if m = s.read(t, m); m.alone.on || bandSays(m) != "⚠ "+noneLeft {
			t.Errorf("shown is %+v, under %q", m.alone, bandSays(m))
		}
	})
}

func TestThePickSaysHowManyMarkedAreNotShown(t *testing.T) {
	marks := func(t *testing.T, on string) Model {
		m, _ := pressKeys(groupsStage().openGroups(t, on), keyEsc)
		m, _ = pressKeys(stood(m), press('m'), keyDown, keyDown, press('m'))
		return m
	}
	fold := func(_ *testing.T, m Model) Model {
		m.setFolded(groupLine("harbour"), !m.folds[groupLine("harbour")])
		return m
	}
	for name, tt := range map[string]struct {
		keys []tea.KeyPressMsg
		then func(*testing.T, Model) Model
		want string
	}{
		"every one shown":         {want: "2 selected"},
		"another group alone":     {keys: []tea.KeyPressMsg{keyG, keyDown, keyDown, keyEnter}, want: "2 selected, 2 not shown"},
		"found one of them":       {keys: append(before(letters("queue"), keySlash), keyEnter), want: "2 selected, 1 not shown"},
		"their group folded away": {keys: []tea.KeyPressMsg{press('s')}, then: fold, want: "2 selected, 2 not shown"},
		"their group hidden":      {keys: []tea.KeyPressMsg{press('s'), keyH}, want: "2 selected, 2 not shown"},
		"folded, and open again": {keys: []tea.KeyPressMsg{press('s')}, then: func(t *testing.T, m Model) Model {
			return fold(t, fold(t, m))
		}, want: "2 selected"},
	} {
		t.Run(name, func(t *testing.T) {
			m := does(t, marks(t, "invoices"), tt.keys...)
			if tt.then != nil {
				m = tt.then(t, m)
			}
			if got := headerText(m); !strings.Contains(got+" ", " "+tt.want+" ") {
				t.Errorf("the header is %q, want %q", got, tt.want)
			}
		})
	}
}

// Enter on a group's card row asks to see it.
func TestAGroupFoldedIsOpenedAsItIsShownAlone(t *testing.T) {
	s := groupsStage()
	m := does(t, s.openGroups(t, "queue"), keyEsc, press('s'))
	m = does(t, folding(t, m, groupLine("harbour")), keyG, keyEnter)
	wantShown(t, m, "[harbour] invoices queue sign-in sleeper", showingHarbour+" esc show all")
	m = does(t, m, keyEsc)
	if got := itemsOf(m.sessionList.VisibleItems()); !strings.HasPrefix(got, "[harbour] invoices") {
		t.Errorf("every group shown again, it folded: %q", got)
	}
	m = does(t, folding(t, m, groupLine("")), keyG, keyDown, keyEnter)
	if got := itemsOf(m.sessionList.VisibleItems()); !strings.HasSuffix(got, " [ 2]") {
		t.Errorf("all groups opened one that was folded: %q", got)
	}
}

// Said once every group is back, it is so no more with another shown alone, nor past
// the picker.
func TestWhyEveryGroupIsBackIsToldOnlyWhileItIsSo(t *testing.T) {
	s := groupsStage()
	m := s.alone(t, "queue", "harbour")
	s.removes("harbour")
	m = s.read(t, m)
	if failed, _ := m.SeeThrough(&strings.Builder{}); len(failed) != 0 {
		t.Errorf("closing, the picker leaves %q to tell", failed)
	}
	m.failures.add(errDisk)
	m, _ = pressKeys(m, keyG, keyUp, keyUp, keyEnter)
	if !m.alone.is("lumen") || len(m.failures.untold) != 1 || m.failures.said() != errDisk.Error() {
		t.Errorf("with %+v alone, it has %q to tell", m.alone, m.failures.untold)
	}
}

// A group with no session leaves no row for a key to act on.
func TestTheFooterOfAnEmptyGroupNamesWhatWorks(t *testing.T) {
	m := groupsStage().alone(t, "queue", "orchard")
	for name, tt := range map[string]struct {
		keys []tea.KeyPressMsg
		want string
	}{
		"the list":     {nil, "/ filter · s switch view · n new · t theme · g groups · q quit"},
		"by group":     {[]tea.KeyPressMsg{press('s')}, "/ filter · s switch view · n new · t theme · g groups · q quit"},
		"an empty box": {[]tea.KeyPressMsg{keySlash}, "type to filter · esc clear"},
		"a pick":       {[]tea.KeyPressMsg{press('m')}, "⏎ open · esc cancel"},
	} {
		t.Run(name, func(t *testing.T) {
			m, _ := pressKeys(m, tt.keys...)
			if got, _ := splitFooterRow(footerRowVisible(t, sessionsFooterOf(m))); strings.TrimSpace(got) != tt.want {
				t.Errorf("the footer names %q, want %q", got, tt.want)
			}
		})
	}
}

// The label is lit where the band says it, not where its letters first come.
func TestABandLightsItsLabelAlone(t *testing.T) {
	for _, tt := range []struct {
		said  notice
		width int
		want  string
	}{
		{noticeOf("Showing ", "in", " only."), 60, "in only."},
		{noticeOf("Showing ", "in", " only."), 11, "in"},
		{noticeOf("Showing ", "in", " only."), 9, "in only."},
		{noticeOf("Snoozed ", "zed", ". Open it to bring it back."), 60, "zed. Open it to bring it back."},
		{noticeOf("Opening ", "a very long one", "…"), 18, ""},
	} {
		b := bandRows{rows: wrappedLines(tt.said.text, tt.width), before: tt.said.before, label: tt.said.label}
		var lit []string
		for row := range b.rows {
			if _, after, ok := b.labelled(row); ok {
				lit = append(lit, b.label+after)
			}
		}
		if got := strings.Join(lit, "|"); got != tt.want {
			t.Errorf("of %q it lights %q, want %q", b.rows, got, tt.want)
		}
	}
	var m Model
	said := noticeOf("Snoozed ", "zed", ".")
	m.setDoneFlash(said)
	if _, flashed, _ := m.flashClaim(); flashed != said {
		t.Errorf("flashed, %+v is %+v", said, flashed)
	}
}

// Folded away with its session under a heading, the highlight stays on that where the
// group shown has one, though the session isn't in it.
func TestAGroupShownAloneKeepsTheHeadingHighlighted(t *testing.T) {
	m := listModel(t, prefs.ModeByState, 100, 40, orderedSessions(), orderedCatalog())
	m.moveSessionCursor("chart")
	heading := stateWorking.line()
	m.setFolded(heading, true)
	if idOf(m.highlighted()) != heading {
		t.Fatalf("fixture: %v is highlighted", idOf(m.highlighted()))
	}
	m.showAlone(groupAlone{on: true, name: "acme"})
	if got := idOf(m.highlighted()); got != heading {
		t.Errorf("with the heading still there the highlight went to %v", got)
	}
	m.showAlone(groupAlone{on: true})
	if got := idOf(m.highlighted()); got != (lineID{lineSession, "draft"}) {
		t.Errorf("with neither there the highlight went to %v, want the first session", got)
	}
}
