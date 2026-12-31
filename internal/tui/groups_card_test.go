package tui

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/agents"
	"github.com/leeovery/portal/internal/project"
)

// groupsStage is a picker over three groups: harbour, linked to a folder of two
// projects, lumen, hidden, with candle set in it, and orchard, with neither. loom is
// in none.
func groupsStage() cardStage {
	s := newCardStage()
	s.store.catalog.Groups = append(s.store.catalog.Groups, project.Group{Name: "orchard"})
	return s
}

func sessionsInGroups() []Session {
	in := func(name, dir string, mark agents.Mark) Session {
		return Session{Name: name, Project: cardHome + "/code/" + dir, Doing: agents.Doing{Mark: mark}}
	}
	asleep := in("sleeper", "harbour/api", agents.Shell)
	asleep.Asleep = true
	mute := in("mute", "loom", agents.Shell)
	mute.NotAnswering = true
	return []Session{
		in("invoices", "harbour/api", agents.Asking), in("sign-in", "harbour/web", agents.Working), in("queue", "harbour/web", agents.Working),
		asleep, in("wick", "lumen", agents.Asking), in("shuttle", "loom", agents.Shell), mute,
	}
}

// openGroups is the picker with its sessions and projects read, the cursor on the
// session at, and the groups card opened by g.
func (s cardStage) openGroups(t *testing.T, at string) Model {
	t.Helper()
	m := ingestLanding(t, s.model(t, s.deps()), sessionsInGroups(), nil)
	updated, cmd := m.Update(m.readProjects())
	m = settledAll(t, updated.(Model), cmd)
	m.sessionList.moveTo(lineID{lineSession, at})
	m, _ = pressKeys(m, keyG)
	if m.modal != modalGroups {
		t.Fatalf("g opened modal %v, want the groups card", m.modal)
	}
	return m
}

// read has the picker read the projects as the store has them now, as it does once
// another program has changed them.
func (s cardStage) read(t *testing.T, m Model) Model {
	t.Helper()
	updated, _ := m.Update(m.readProjects())
	return updated.(Model)
}

// cardRows are the rows of the card open, one space between their words.
func cardRows(m Model) []string {
	var rows []string
	for line := range strings.SplitSeq(drawn(m), "\n") {
		if row := strings.Join(strings.Fields(strings.Trim(strings.TrimSpace(line), "│")), " "); row != "" {
			rows = append(rows, row)
		}
	}
	return rows
}

// onRow is the row of a card's list highlighted.
func onRow(t *testing.T, m Model) string {
	t.Helper()
	for _, row := range cardRows(m) {
		if on, ok := strings.CutPrefix(row, selectorBar+" "); ok {
			return on
		}
	}
	t.Fatalf("no row is highlighted:\n%s", drawn(m))
	return ""
}

func TestTheGroupsCardListsEachGroupWithItsFoldersProjectsAndSessions(t *testing.T) {
	m := groupsStage().openGroups(t, "invoices")
	want := []string{
		"all groups 4 projects",
		"▌ harbour ~/code/harbour 2 projects ? 1 ⠋ 2",
		"lumen 1 project hidden",
		"orchard 0 projects",
		"no group 1 project $ 1 ! 1",
	}
	if rows := cardRows(m); !slices.Equal(rows[3:len(rows)-3], want) {
		t.Errorf("the rows are\n%q, want\n%q", rows[3:len(rows)-3], want)
	}
}

// A read of a mount that has gone can take for good, and the update loop would wait
// for it.
func TestTheGroupsCardAsksTheDiskNothingItself(t *testing.T) {
	s := groupsStage()
	m := s.openGroups(t, "invoices")
	m.dirKey = func(dir string) string { t.Errorf("read the key of %s", dir); return dir }
	m, _ = pressKeys(m, down(), keyH, keyUp, press('e'), keyEsc)
	m = s.read(t, m)
	_ = drawn(m)
}

func TestTheGroupsCardOpensOnTheGroupTheCursorIsIn(t *testing.T) {
	for at, want := range map[string]string{"sign-in": "harbour", "shuttle": "no group"} {
		if got := onRow(t, groupsStage().openGroups(t, at)); !strings.HasPrefix(got, want) {
			t.Errorf("from %s it opens on %q, want %s", at, got, want)
		}
	}

	s := groupsStage()
	m := s.model(t, s.deps())
	updated, _ := ingestLanding(t, m, nil, nil).Update(m.readProjects())
	m, _ = pressKeys(updated.(Model), keyG)
	if got := onRow(t, m); !strings.HasPrefix(got, everyGroup) {
		t.Errorf("with no session it opens on %q, want all groups", got)
	}
}

func TestHidingAGroupOnTheCard(t *testing.T) {
	const hiddenRow = "harbour ~/code/harbour 2 projects hidden"
	s := groupsStage()
	m := s.openGroups(t, "invoices")

	m, hide := pressKeys(m, keyH)
	if got := onRow(t, m); got != hiddenRow {
		t.Errorf("hidden, its row is %q, want %q, though one of its sessions is asking", got, hiddenRow)
	}
	if got := itemsOf(m.sessionList.Items()); strings.Contains(got, "invoices") {
		t.Errorf("the list holds %q before the hide is stored, want harbour's sessions gone", got)
	}
	m = settledAll(t, m, hide)

	m, show := pressKeys(m, keyH)
	m = settledAll(t, m, show)
	if got := onRow(t, m); !strings.HasSuffix(got, "? 1 ⠋ 2") || !strings.Contains(itemsOf(m.sessionList.Items()), "invoices") {
		t.Errorf("shown again its row is %q and the list holds %q", got, itemsOf(m.sessionList.Items()))
	}

	m, every := pressKeys(m, keyUp, keyH)
	settledAll(t, m, every)
	if want := []string{"hide harbour", "show harbour", "show every group"}; !slices.Equal(s.store.changes(), want) {
		t.Errorf("stored %q, want %q", s.store.changes(), want)
	}
}

// Nothing can be done to the rows that stand for no one group but show them.
func TestOnlyAGroupIsHiddenEditedOrDeleted(t *testing.T) {
	s := groupsStage()
	s.store.catalog.Groups[1].Hidden = false
	for _, up := range []int{0, 4} {
		m := s.openGroups(t, "shuttle")
		for range up {
			m, _ = pressKeys(m, keyUp)
		}
		on := onRow(t, m)
		for _, key := range []tea.KeyPressMsg{keyH, press('e'), press('d')} {
			after, cmd := pressKeys(m, key)
			if after.modal != modalGroups || cmd != nil {
				t.Errorf("%s on %q opened modal %v, command %v; want nothing", key, on, after.modal, cmd != nil)
			}
		}
		for _, says := range []string{"h hide", "e edit", "d delete"} {
			if strings.Contains(drawn(m), says) {
				t.Errorf("on %q the footer names %q", on, says)
			}
		}
	}
}

func TestAGroupIsDeletedOnlyFromItsPrompt(t *testing.T) {
	s := groupsStage()
	m := s.openGroups(t, "invoices")
	m, _ = pressKeys(m, press('d'))
	if m.modal != modalRemove || !strings.Contains(drawn(m), deleteGroupTitle) || !strings.Contains(drawn(m), "harbour") {
		t.Fatalf("d opened modal %v:\n%s", m.modal, drawn(m))
	}
	if m, _ = pressKeys(m, keyEnter, keyEsc); m.modal != modalGroups || len(s.store.changes()) != 0 {
		t.Fatalf("esc went to modal %v, having stored %q", m.modal, s.store.changes())
	}

	m, cmd := pressKeys(m, press('d'), press('y'))
	if got := onRow(t, m); !strings.HasPrefix(got, "lumen") {
		t.Errorf("the highlight went to %q, want the group after it", got)
	}
	m = settledAll(t, m, cmd)
	if want := []string{"delete harbour"}; !slices.Equal(s.store.changes(), want) {
		t.Errorf("stored %q, want %q", s.store.changes(), want)
	}
	if rows := cardRows(m); !slices.Contains(rows, "no group 3 projects ? 1 ⠋ 2 $ 1 ! 1") {
		t.Errorf("its projects and sessions aren't in no group:\n%s", drawn(m))
	}
	if len(m.sessions) != len(sessionsInGroups()) || len(m.catalog.Projects) != 4 {
		t.Errorf("%d sessions and %d projects are left, want every one", len(m.sessions), len(m.catalog.Projects))
	}
}

func TestAGroupChangeThatFailsSaysWhyAndGoesBack(t *testing.T) {
	for name, tt := range map[string]struct {
		keys []tea.KeyPressMsg
		says string
	}{
		"hidden":  {[]tea.KeyPressMsg{keyH}, "couldn't hide harbour: "},
		"deleted": {[]tea.KeyPressMsg{press('d'), press('y')}, "couldn't delete harbour: "},
		"shown":   {[]tea.KeyPressMsg{keyUp, keyH}, "couldn't show every group: "},
	} {
		t.Run(name, func(t *testing.T) {
			s := groupsStage()
			s.store.err = errors.New("disk full")
			m := s.openGroups(t, "invoices")
			was := cardRows(m)[4:8]
			m, cmd := pressKeys(m, tt.keys...)
			m = settledAll(t, m, cmd)
			if !strings.Contains(strings.Join(cardRows(m), " "), "⚠ "+tt.says+"disk full") {
				t.Errorf("the card doesn't say %q:\n%s", tt.says, drawn(m))
			}
			trimmed := func(rows []string) string { return strings.ReplaceAll(strings.Join(rows, "\n"), selectorBar+" ", "") }
			if got := trimmed(cardRows(m)[4:8]); got != trimmed(was) {
				t.Errorf("the rows are\n%s\nwant them as they were,\n%s", got, trimmed(was))
			}
		})
	}
}

// A key on its way to a group that goes as it is pressed does nothing to the one
// that takes its place.
func TestAGroupGoneElsewhereRestsTheKeysOnTheOneInItsPlace(t *testing.T) {
	s := groupsStage()
	m := s.openGroups(t, "invoices")
	s.store.catalog = s.store.catalog.GroupDeleted("harbour")
	m = s.read(t, m)
	if got := onRow(t, m); !strings.HasPrefix(got, "lumen") {
		t.Fatalf("the highlight went to %q, want the group in its place", got)
	}
	for _, key := range []tea.KeyPressMsg{keyH, press('e'), press('d')} {
		if after, cmd := pressKeys(m, key); after.modal != modalGroups || cmd != nil {
			t.Errorf("%s acted on lumen, opening modal %v", key, after.modal)
		}
	}
	s.later()
	if after, _ := pressKeys(m, press('d')); after.modal != modalRemove {
		t.Error("d a moment later did nothing")
	}
}

func TestTheHighlightStaysOnItsGroupAsOthersCome(t *testing.T) {
	s := groupsStage()
	m := s.openGroups(t, "invoices")
	s.store.catalog = s.store.catalog.GroupAdded("acme").GroupHidden("harbour", true)
	m = s.read(t, m)
	if got := onRow(t, m); !strings.HasPrefix(got, "harbour") || !strings.HasSuffix(got, hiddenLabel) {
		t.Errorf("the highlight is on %q, want harbour, hidden", got)
	}
}

// Two groups whose names differ in a space alone are two, each drawn as it is
// called.
func TestGroupsAreToldApartByTheirWholeName(t *testing.T) {
	s := groupsStage()
	s.store.catalog.Groups = []project.Group{{Name: "har  bour"}, {Name: "har bour"}}
	m := s.openGroups(t, "invoices")
	m, _ = pressKeys(m, keyUp, keyUp)
	if row := labelSegment(t, drawn(m), selectorBar); !strings.Contains(row, " har  bour ") {
		t.Fatalf("the first's row is %q, want both its spaces", row)
	}
	m, _ = pressKeys(m, press('d'))
	if !strings.Contains(drawn(m), " har  bour ") {
		t.Errorf("the prompt doesn't say which:\n%s", drawn(m))
	}
	m, cmd := pressKeys(m, press('y'))
	settledAll(t, m, cmd)
	if left := s.store.catalog.Groups; len(left) != 1 || left[0].Name != "har bour" {
		t.Errorf("left are %+v, want har bour", left)
	}
}

func TestTheGroupsCardWithNothingToList(t *testing.T) {
	t.Run("no groups says how to make one", func(t *testing.T) {
		s := groupsStage()
		s.store.catalog.Groups, s.store.catalog.Projects[3].Group = nil, ""
		m := s.openGroups(t, "invoices")
		if !strings.Contains(drawn(m), noGroupsMessage) || strings.Contains(drawn(m), noGroup) {
			t.Errorf("the card is:\n%s", drawn(m))
		}
		if after, cmd := pressKeys(m, keyDown, keyH, press('e'), press('d')); after.modal != modalGroups || cmd != nil {
			t.Errorf("a key acted on no group, opening modal %v", after.modal)
		}
	})
	t.Run("projects that can't be read say why", func(t *testing.T) {
		s := groupsStage()
		m := ingestLanding(t, s.model(t, s.deps()), sessionsInGroups(), nil)
		updated, _ := m.Update(ProjectsLoadedMsg{Err: project.ErrMalformed})
		m, _ = pressKeys(updated.(Model), keyG)
		if view := drawn(m); !strings.Contains(view, projectsMalformedMessage) || strings.Contains(view, noGroupsMessage) {
			t.Errorf("the card is:\n%s", view)
		}
	})
}

func TestATapOnAGroupHighlightsIt(t *testing.T) {
	m := groupsStage().openGroups(t, "invoices")
	m, cmd := tapAt(t, m, screenRowOf(t, m, "orchard"))
	if got := onRow(t, m); !strings.HasPrefix(got, "orchard") || cmd != nil {
		t.Errorf("the highlight is on %q, want orchard", got)
	}
}

func TestTheGroupsCardFitsWhateverItHolds(t *testing.T) {
	s := groupsStage()
	long := strings.Repeat("observatory ", 9) + "end"
	s.store.catalog.Groups = append(s.store.catalog.Groups, project.Group{Name: long, Folders: []string{"/srv/" + long, "/srv/two"}})
	for n := range 30 {
		s.store.catalog.Groups = append(s.store.catalog.Groups, project.Group{Name: fmt.Sprintf("client %02d", n)})
	}
	for _, width := range []int{30, 40, 50, 73, 108} {
		m := resizedTo(t, s.openGroups(t, "invoices"), width, 30)
		for range len(s.store.catalog.Groups) + 2 {
			for i, line := range strings.Split(drawn(m), "\n") {
				if w := ansi.StringWidth(line); w > width {
					t.Fatalf("at %d cells row %d is %d wide:\n%s", width, i, w, drawn(m))
				}
			}
			if problem := borderProblem(drawn(m), 30); problem != "" {
				t.Fatalf("at %d cells %s:\n%s", width, problem, drawn(m))
			}
			_ = onRow(t, m)
			m, _ = pressKeys(m, keyDown)
		}
	}
}

// The esc that closes what is over a card chose no row of it.
func TestAHighlightMovedBehindWhatWasOverItRestsAsThatCloses(t *testing.T) {
	for name, over := range map[string]tea.KeyPressMsg{"its prompt": press('d'), "its card": press('e')} {
		t.Run(name, func(t *testing.T) {
			s := groupsStage()
			m := s.openGroups(t, "invoices")
			stood := screenRowOf(t, m, "harbour")
			m = does(t, m, over)
			s.store.catalog = s.store.catalog.GroupDeleted("harbour")
			m = does(t, s.read(t, m), keyEsc)
			if got := onRow(t, m); m.modal != modalGroups || !strings.HasPrefix(got, "lumen") {
				t.Fatalf("esc went to modal %v, on %q; want the group in harbour's place", m.modal, got)
			}
			if after := does(t, m, keyH, press('d'), press('e')); after.modal != modalGroups || len(s.store.changes()) != 0 {
				t.Errorf("keys on their way to harbour opened modal %v, storing %q", after.modal, s.store.changes())
			}
			if after, _ := tapAt(t, m, stood); !strings.HasPrefix(onRow(t, after), "lumen") || screenRowOf(t, m, "lumen") == stood {
				t.Errorf("a tap where harbour was took the highlight to %q", onRow(t, after))
			}
			s.later()
			if m = does(t, m, press('d')); m.modal != modalRemove {
				t.Error("d a moment later did nothing")
			}
		})
	}
}

// İ is no i in another case, to the store.
func TestTwoGroupsTheStoreTellsApartAreTwoRows(t *testing.T) {
	for i, name := range []string{"izmir", "İzmir"} {
		t.Run(name, func(t *testing.T) {
			s := groupsStage()
			both := []project.Group{{Name: "izmir", Folders: []string{cardHome + "/code/harbour"}}, {Name: "İzmir", Folders: []string{cardHome + "/code/loom"}}}
			s.store.catalog.Groups, s.store.catalog.Projects[3].Group = both, ""
			m := s.openGroups(t, []string{"invoices", "shuttle"}[i])
			if got := onRow(t, m); !strings.HasPrefix(got, name+" ") {
				t.Fatalf("opened on %q, want %s", got, name)
			}
			if rows := says(m); !strings.Contains(rows, "izmir ~/code/harbour 2 projects ? 1 ⠋ 2") || !strings.Contains(rows, "İzmir ~/code/loom 1 project $ 1 ! 1") {
				t.Errorf("the rows are:\n%s", drawn(m))
			}
			does(t, m, press('d'), press('y'))
			if want := []string{"delete " + name}; !slices.Equal(s.store.changes(), want) {
				t.Errorf("stored %q, want %q", s.store.changes(), want)
			}
		})
	}
}

func TestEveryGroupHidden(t *testing.T) {
	s := groupsStage()
	m := does(t, s.openGroups(t, "invoices"), keyH, keyDown, keyDown, keyH)
	want := []string{
		"all groups 4 projects",
		"harbour ~/code/harbour 2 projects hidden",
		"lumen 1 project hidden",
		"▌ orchard 0 projects hidden",
		"no group 1 project $ 1 ! 1",
	}
	if rows := cardRows(m); !slices.Equal(rows[3:len(rows)-3], want) {
		t.Errorf("the rows are\n%q, want\n%q", rows[3:len(rows)-3], want)
	}
	behind := does(t, m, keyEsc)
	if got := itemsOf(behind.sessionList.Items()); strings.Contains(got, "invoices") || strings.Contains(got, "wick") || !strings.Contains(got, "shuttle") {
		t.Errorf("the list holds %q, want those in no group alone", got)
	}

	// From the list with every session hidden, g is still the way back.
	s.store.catalog.Projects = s.store.catalog.Projects[:3]
	none := does(t, s.read(t, behind), keyG, keyUp, keyUp, keyUp, keyUp, keyUp)
	for !strings.HasPrefix(onRow(t, none), everyGroup) {
		none = does(t, none, keyUp)
	}
	none = does(t, none, keyH, keyEsc)
	if got := itemsOf(none.sessionList.Items()); !strings.Contains(got, "invoices") || len(none.hiddenGroups()) != 0 {
		t.Errorf("shown again the list holds %q, %q still hidden", got, none.hiddenGroups())
	}
}
