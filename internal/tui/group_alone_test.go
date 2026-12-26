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
		{prefs.ModeByGroup, "[harbour] invoices queue sign-in z1"},
		{prefs.ModeMostRecent, "invoices queue sign-in sleeper"},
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
	wantShown(t, m, noGroupAlone, "")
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
	m.sessions[3].Slept = SleptAtStop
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
		wantShown(t, m, "[] shuttle mute", "")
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

func TestAGroupShownAloneThatGoes(t *testing.T) {
	remove := func(s cardStage) {
		s.store.catalog.Groups = slices.DeleteFunc(slices.Clone(s.store.catalog.Groups), func(g project.Group) bool { return g.Name == "harbour" })
	}
	const gone = "⚠ harbour has gone, so every group is shown"
	t.Run("elsewhere, every group is shown, and why is said", func(t *testing.T) {
		s := groupsStage()
		m := s.alone(t, "queue", "harbour")
		remove(s)
		m = s.read(t, m)
		wantShown(t, m, everySession, gone)
		if got := selectedSessionName(t, m); got != "queue" {
			t.Errorf("the cursor went to %q, want queue still", got)
		}
	})
	t.Run("elsewhere, behind a card, the card says so", func(t *testing.T) {
		s := groupsStage()
		m := does(t, s.alone(t, "queue", "harbour"), keyG)
		remove(s)
		if m = s.read(t, m); !strings.Contains(says(m), gone) {
			t.Errorf("the card is\n%s", drawn(m))
		}
	})
	t.Run("deleted here, every group is shown", func(t *testing.T) {
		m := does(t, groupsStage().alone(t, "queue", "harbour"), keyG, press('d'), press('y'), keyEsc)
		wantShown(t, m, everySession, "")
	})
	t.Run("the last of them, those in none are every session", func(t *testing.T) {
		s := groupsStage()
		m := s.alone(t, "shuttle", "no group")
		s.store.catalog.Groups = nil
		if m = s.read(t, m); m.alone.on || bandSays(m) != "" {
			t.Errorf("shown is %+v, under %q", m.alone, bandSays(m))
		}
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
	if view := drawn(help); !strings.Contains(view, "Show, hide and edit groups") {
		t.Errorf("help doesn't name g:\n%s", view)
	}
}
