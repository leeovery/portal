package tui

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
)

// foldKeeper records what is folded each time it is kept.
type foldKeeper struct {
	was  prefs.Folds
	kept []prefs.Folds
	err  error
}

func (k *foldKeeper) ChangeFolds(change func(prefs.Folds) prefs.Folds) error {
	k.was = change(k.was)
	k.kept = append(k.kept, k.was)
	return k.err
}

var (
	keyH = tea.KeyPressMsg{Code: 'h', Text: "h"}
	keyG = tea.KeyPressMsg{Code: 'g', Text: "g"}
)

func byGroupModel(t *testing.T, hidden ...string) (Model, *foldKeeper, *groupHiderStub) {
	t.Helper()
	m := listModel(t, prefs.ModeByGroup, 100, 40, orderedSessions(), orderedCatalog(hidden...))
	keeper, hider := &foldKeeper{}, &groupHiderStub{}
	m.foldPersister, m.groupEditor, m.projectStore = keeper, hider, stubProjectStore{}
	return m, keeper, hider
}

func requireOn(t *testing.T, m Model, want lineID) {
	t.Helper()
	if got := idOf(m.sessionList.SelectedItem()); got != want {
		t.Errorf("the cursor is on %+v, want %+v", got, want)
	}
}

func TestTheFoldKey(t *testing.T) {
	for name, tt := range map[string]struct {
		from lineID
		want string
		on   lineID
		kept prefs.Folds
	}{
		"on a group's heading folds it": {
			lineID{lineGroup, "acme"}, "[acme] [Lumen] chart z1 [] draft scratch wedge", lineID{lineGroup, "acme"}, prefs.Folds{Folded: []string{"acme"}},
		},
		"on a session folds its group, the cursor on the heading": {
			lineID{lineSession, "schema"}, "[acme] [Lumen] chart z1 [] draft scratch wedge", lineID{lineGroup, "acme"}, prefs.Folds{Folded: []string{"acme"}},
		},
		"on the asleep line opens it": {
			lineID{lineAsleep, "acme"}, "[acme] banner schema ledger hero z1 dock [Lumen] chart z1 [] draft scratch wedge", lineID{lineAsleep, "acme"}, prefs.Folds{AsleepOpen: []string{"acme"}},
		},
		"folds those in no group too": {
			lineID{lineSession, "wedge"}, "[acme] banner schema ledger hero z1 [Lumen] chart z1 []", lineID{lineGroup, ""}, prefs.Folds{Folded: []string{""}},
		},
	} {
		t.Run(name, func(t *testing.T) {
			m, keeper, _ := byGroupModel(t)
			whole := itemsOf(m.sessionList.Items())
			m.sessionList.moveTo(tt.from)
			m, _ = pressKeys(m, keyRight)
			if got := itemsOf(m.sessionList.Items()); got != tt.want {
				t.Errorf("the list holds %q, want %q", got, tt.want)
			}
			requireOn(t, m, tt.on)
			if len(keeper.kept) != 1 || !slices.Equal(keeper.kept[0].Folded, tt.kept.Folded) || !slices.Equal(keeper.kept[0].AsleepOpen, tt.kept.AsleepOpen) {
				t.Errorf("kept %+v, want %+v once", keeper.kept, tt.kept)
			}
			keeper.err = errors.New("disk full")
			m, _ = pressKeys(m, keyRight)
			if got := itemsOf(m.sessionList.Items()); got != whole {
				t.Errorf("pressed again the list holds %q, want it as it was, %q", got, whole)
			}
			back := tt.on
			if tt.from.kind == lineSession {
				back = tt.from
			}
			requireOn(t, m, back)
		})
	}

	t.Run("on an open asleep session closes the line, the cursor on it", func(t *testing.T) {
		m, _, _ := byGroupModel(t)
		m.sessionList.moveTo(lineID{lineAsleep, "acme"})
		m, _ = pressKeys(m, keyRight, keyDown)
		requireOn(t, m, lineID{lineSession, "dock"})
		m, _ = pressKeys(m, keyRight)
		requireOn(t, m, lineID{lineAsleep, "acme"})
	})

	t.Run("does nothing in the other orders", func(t *testing.T) {
		for _, order := range []prefs.SessionListMode{prefs.ModeByState, prefs.ModeMostRecent} {
			m, keeper, hider := byGroupModel(t)
			m.sessionListMode = order
			m.rebuildSessionList()
			before := itemsOf(m.sessionList.Items())
			m, _ = pressKeys(m, keyRight, keyH)
			if got := itemsOf(m.sessionList.Items()); got != before || len(keeper.kept)+len(hider.asked) != 0 {
				t.Errorf("%s: the list holds %q, %d folds kept, %d groups hidden; want nothing done", order, got, len(keeper.kept), len(hider.asked))
			}
		}
	})
}

// A session whose state puts it away, asleep under a closed line or in a folded
// group, leaves the cursor on the line it went into.
func TestTheCursorOfASessionThatFoldsAway(t *testing.T) {
	sessions := orderedSessions()
	m, _, _ := byGroupModel(t)
	m.moveSessionCursor("ledger")
	for i := range sessions {
		if sessions[i].Name == "ledger" {
			sessions[i] = in(acmeAPI, asleepFor("ledger", 0))
		}
	}
	m = listed(t, m, sessions)
	requireOn(t, m, lineID{lineAsleep, "acme"})
}

// The cursor goes back to a session an order folded away once one has it in
// view, until the user moves off the line it went into.
func TestTheCursorGoesBackToASessionFoldedAway(t *testing.T) {
	keyS := press('s')
	dock, line := lineID{lineSession, "dock"}, lineID{lineAsleep, "acme"}

	m := listModel(t, prefs.ModeByState, 100, 40, orderedSessions(), orderedCatalog())
	m.moveSessionCursor("dock")
	m, _ = pressKeys(m, keyS)
	requireOn(t, m, line)
	for _, next := range []prefs.SessionListMode{prefs.ModeMostRecent, prefs.ModeByState} {
		m, _ = pressKeys(m, keyS)
		if m.sessionListMode != next {
			t.Fatalf("the order is %s, want %s", m.sessionListMode, next)
		}
		requireOn(t, m, dock)
	}

	t.Run("a listing meanwhile forgets nothing", func(t *testing.T) {
		m, _ := pressKeys(m, keyS)
		m = listed(t, m, orderedSessions())
		m, _ = pressKeys(m, keyS)
		requireOn(t, m, dock)
	})
	t.Run("nor does opening the line", func(t *testing.T) {
		m, _ := pressKeys(m, keyS, keyRight)
		requireOn(t, m, dock)
	})
	t.Run("once the user has moved, it stays where they went", func(t *testing.T) {
		m, _ := pressKeys(m, keyS, keyUp, keyDown)
		requireOn(t, m, line)
		m, _ = pressKeys(m, keyS)
		if got := selectedSessionName(t, m); got == "dock" {
			t.Error("the cursor went back to dock after the user had moved")
		}
	})
}

// With the cursor's session gone, the one after it is only where the cursor went:
// folded away as it went, it doesn't take the cursor with it when it is back.
func TestTheCursorIsNotANeighboursThatFoldedAway(t *testing.T) {
	m, _, _ := byGroupModel(t)
	m.moveSessionCursor("ledger")
	above := idOf(m.sessionList.VisibleItems()[m.sessionList.Index()-1])
	if above.kind != lineSession {
		t.Fatalf("setup: %v is above ledger, want a session", above)
	}
	m.moveSessionCursor(above.key)
	awake := without(orderedSessions(), above.key)
	asleep := slices.Clone(awake)
	i := slices.IndexFunc(asleep, func(s Session) bool { return s.Name == "ledger" })
	asleep[i] = in(acmeAPI, asleepFor("ledger", 0))
	m = listed(t, m, asleep)
	requireOn(t, m, lineID{lineAsleep, "acme"})
	m = listed(t, m, awake)
	requireOn(t, m, lineID{lineAsleep, "acme"})
}

// What the picker opens folded is what was kept, by the groups' names, whatever
// else has changed of the groups since.
func TestFoldsAreRememberedByGroup(t *testing.T) {
	open := func(folds prefs.Folds, c project.Catalog) (Model, *foldKeeper) {
		keeper := &foldKeeper{was: folds}
		m := Build(Deps{Lister: fakeLister{}, InitialMode: prefs.ModeByGroup, Folds: folds, FoldPersister: keeper})
		m = resizedTo(t, m, 100, 40)
		m = listed(t, m, orderedSessions())
		return asModel(t, dropCmd(m.Update(ProjectsLoadedMsg{Projects: c.Projects, Groups: c.Groups}))), keeper
	}
	saved := prefs.Folds{Folded: []string{"lumen"}, AsleepOpen: []string{"acme"}}

	m, keeper := open(saved, orderedCatalog())
	if got, want := itemsOf(m.sessionList.Items()), "[acme] banner schema ledger hero z1 dock [Lumen] [] draft scratch wedge"; got != want {
		t.Errorf("opened, the list holds %q, want it folded as kept, %q", got, want)
	}
	if len(keeper.kept) != 0 {
		t.Errorf("opening kept %+v, want nothing written", keeper.kept)
	}

	t.Run("one before Lumen changes nothing", func(t *testing.T) {
		c := orderedCatalog()
		c.Projects[3].Group = "early"
		c.Groups = append(c.Groups, project.Group{Name: "early"})
		m, _ := open(saved, c)
		if got, want := itemsOf(m.sessionList.Items()), "[acme] banner schema ledger hero z1 dock [early] draft scratch [Lumen] [] wedge"; got != want {
			t.Errorf("the list holds %q, want Lumen folded still, %q", got, want)
		}
	})
	t.Run("one renamed opens, and its old name is forgotten", func(t *testing.T) {
		c := orderedCatalog()
		c.Projects[2].Group, c.Groups[1].Name = "Candle", "Candle"
		m, keeper := open(saved, c)
		if got, want := itemsOf(m.sessionList.Items()), "[acme] banner schema ledger hero z1 dock [Candle] chart z1 [] draft scratch wedge"; got != want {
			t.Errorf("the list holds %q, want %q", got, want)
		}
		if len(keeper.kept) != 1 || len(keeper.kept[0].Folded) != 0 || !slices.Equal(keeper.kept[0].AsleepOpen, saved.AsleepOpen) {
			t.Errorf("kept %+v, want Lumen forgotten and acme's line left open", keeper.kept)
		}
	})
	t.Run("projects that can't be read forget nothing", func(t *testing.T) {
		keeper := &foldKeeper{}
		m := Build(Deps{Lister: fakeLister{}, InitialMode: prefs.ModeByGroup, Folds: saved, FoldPersister: keeper})
		m = asModel(t, dropCmd(m.Update(ProjectsLoadedMsg{Err: errors.New("projects.json: malformed")})))
		if len(keeper.kept) != 0 || !m.folds.folded["lumen"] {
			t.Errorf("kept %+v, folded %v; want the folds as they were", keeper.kept, m.folds.folded)
		}
	})
}

// Each of two open pickers keeps its own change alone, and one that opens after
// the other's forgets nothing of it, a group both know of still there.
func TestTwoPickersKeepEachOthersFolds(t *testing.T) {
	store := prefs.NewStore(filepath.Join(t.TempDir(), "prefs.json"))
	open := func(c project.Catalog) Model {
		folds, _ := store.LoadFolds()
		m := Build(Deps{Lister: fakeLister{}, InitialMode: prefs.ModeByGroup, Folds: folds, FoldPersister: store})
		m = listed(t, resizedTo(t, m, 100, 40), orderedSessions())
		return stood(asModel(t, dropCmd(m.Update(ProjectsLoadedMsg{Projects: c.Projects, Groups: c.Groups}))))
	}
	press := func(m Model, on lineID) Model {
		m.sessionList.moveTo(on)
		m, _ = pressKeys(m, keyRight)
		return m
	}
	requireKept := func(want prefs.Folds) {
		t.Helper()
		if got, err := store.LoadFolds(); err != nil || !slices.Equal(got.Folded, want.Folded) || !slices.Equal(got.AsleepOpen, want.AsleepOpen) {
			t.Errorf("kept %+v, %v; want %+v", got, err, want)
		}
	}

	one, two := open(orderedCatalog()), open(orderedCatalog())
	one = press(one, lineID{lineGroup, "acme"})
	two = press(two, lineID{lineGroup, "lumen"})
	two = press(two, lineID{lineAsleep, "acme"})
	requireKept(prefs.Folds{Folded: []string{"acme", "lumen"}, AsleepOpen: []string{"acme"}})
	one = press(one, lineID{lineGroup, "acme"})
	requireKept(prefs.Folds{Folded: []string{"lumen"}, AsleepOpen: []string{"acme"}})

	// Read again with acme deleted, the first picker has nothing of it to forget
	// but what the second kept, which it knows nothing of.
	c := orderedCatalog()
	c.Groups = c.Groups[1:]
	c.Projects[0].Group, c.Projects[1].Group = "", ""
	one = stood(asModel(t, dropCmd(one.Update(ProjectsLoadedMsg{Projects: c.Projects, Groups: c.Groups}))))
	requireKept(prefs.Folds{Folded: []string{"lumen"}, AsleepOpen: []string{"acme"}})
	// The second, which folded it, forgets it, and that alone.
	one = press(one, lineID{lineAsleep, "lumen"})
	press(one, lineID{lineGroup, ""})
	_ = asModel(t, dropCmd(two.Update(ProjectsLoadedMsg{Projects: c.Projects, Groups: c.Groups})))
	requireKept(prefs.Folds{Folded: []string{"", "lumen"}, AsleepOpen: []string{"lumen"}})
}

func TestHidingAGroup(t *testing.T) {
	for name, from := range map[string]lineID{
		"on its heading": {lineGroup, "lumen"}, "on a session of it": {lineSession, "chart"}, "on its asleep line": {lineAsleep, "lumen"},
	} {
		m, _, hider := byGroupModel(t)
		m.sessionList.moveTo(from)
		m, _ = pressKeys(m, keyH)
		if got := itemsOf(m.sessionList.Items()); strings.Contains(got, "Lumen") {
			t.Errorf("%s: the list holds %q, want Lumen gone", name, got)
		}
		if m.SeeThrough(io.Discard); !slices.Equal(hider.asked, []string{"Lumen"}) {
			t.Errorf("%s: h hid %q, want Lumen", name, hider.asked)
		}
	}

	t.Run("those in no group are none to hide", func(t *testing.T) {
		m, _, hider := byGroupModel(t)
		m.moveSessionCursor("wedge")
		if _, cmd := pressKeys(m, keyH); cmd != nil {
			t.Errorf("h ran a command, hiding %q", hider.asked)
		}
	})

	t.Run("the list says which are, and the key that shows them", func(t *testing.T) {
		m, _, _ := byGroupModel(t, "Lumen")
		if got := rowWith(t, m, "hidden"); got != "  1 group hidden: Lumen   g groups" {
			t.Errorf("the line reads %q", got)
		}
		m, _, _ = byGroupModel(t, "Lumen", "acme")
		if got := rowWith(t, m, "hidden"); got != "  2 groups hidden: acme, Lumen   g groups" {
			t.Errorf("the line reads %q", got)
		}
		if !strings.Contains(headerText(m), "8 running · 2 asleep") {
			t.Errorf("the header is %q, want it to count those hidden", headerText(m))
		}
		if m, _, _ = byGroupModel(t); strings.Contains(listText(m), "hidden") {
			t.Error("with none hidden the list speaks of some")
		}
	})
}

// A group that can't be changed says why, and the list stays.
func TestAGroupThatCantBeHiddenSaysWhy(t *testing.T) {
	m, _, hider := byGroupModel(t)
	hider.err = errors.New("projects.json is held by another program")
	m, cmd := pressKeys(m, keyH)
	m = settledAll(t, m, cmd)
	if !strings.Contains(bandText(m), hider.err.Error()) {
		t.Errorf("the band reads %q, want why", bandText(m))
	}
}

// Nothing a session can have done to it can be done to a line that stands for
// some.
func TestALineThatFoldsIsNoSession(t *testing.T) {
	for _, on := range []lineID{{lineGroup, "acme"}, {lineAsleep, "acme"}} {
		for _, press := range []tea.KeyPressMsg{keyEnter, keySpace, press('z'), press('k'), press('r'), press('e'), press('m')} {
			m, _, _ := byGroupModel(t)
			snoozer := &snoozerStub{}
			m.sessionSnoozer, m.sessionKiller, m.sessionLabeller = snoozer, &killerStub{}, &recordingLabeller{}
			m.history, m.projectEditor, m.aliasEditor = newPreviewHistory(keymapParityHistory{}), stubProjectEditor{}, stubAliasEditor{}
			m.sessionList.moveTo(on)
			m, cmd := pressKeys(m, press)
			if cmd != nil || m.Selected() != "" || m.modal != modalNone || m.activePage != PageSessions || len(snoozer.snoozed(m))+len(m.selectedSessions) != 0 {
				t.Errorf("%s on %+v did something: command %v, selected %q, modal %v, page %v, %d snoozed, %d picked",
					press, on, cmd != nil, m.Selected(), m.modal, m.activePage, len(snoozer.snoozed(m)), len(m.selectedSessions))
			}
			requireOn(t, m, on)
		}

		m, _, _ := byGroupModel(t)
		text := map[lineKind]string{lineGroup: "▾ acme", lineAsleep: "z 1 asleep"}[on.kind]
		if m, cmd := tapAt(t, m, m.firstListRow()+screenRow(t, m, text)); cmd != nil || m.Selected() != "" {
			t.Errorf("a tap on %+v opened %q", on, m.Selected())
		}
	}
}

// foldSet's groups are told apart as the groups themselves are, by no case.
func TestFoldsAsSaved(t *testing.T) {
	f := foldsFrom(prefs.Folds{Folded: []string{"Lumen", "acme"}, AsleepOpen: []string{""}})
	if want := (prefs.Folds{Folded: []string{"acme", "lumen"}, AsleepOpen: []string{""}}); !reflect.DeepEqual(f.saved(), want) {
		t.Errorf("saved as %+v, want %+v", f.saved(), want)
	}
	if opened := f.withFolded("ACME", false); opened.folded["acme"] || !f.folded["acme"] {
		t.Error("opening a group must open it in the folds given back, and leave the ones there were")
	}
}

// Behind a filter no order or group shows, and the footer doesn't name g.
func TestTheGroupsCardOpensOnlyOverTheWholeList(t *testing.T) {
	m, _, _ := byGroupModel(t, "Lumen")
	if over, _ := pressKeys(m, keyG); over.modal != modalGroups {
		t.Fatalf("g opened modal %v, want the groups card", over.modal)
	}
	m, _ = pressKeys(m, keySlash, press('d'), keyEnter)
	if over, _ := pressKeys(m, keyG); over.modal != modalNone {
		t.Errorf("behind a filter g opened modal %v", over.modal)
	}
}

// The picker's part in it is over as it closes, so what stores the change moves the
// fold.
func TestAFoldGoesWithItsGroup(t *testing.T) {
	fold := prefs.Folds{Folded: []string{"harbour"}, AsleepOpen: []string{"harbour"}}
	const folded = `{"folds":{"folded":["harbour"],"asleep_open":["harbour"]}}`
	for name, tt := range map[string]struct {
		keys []tea.KeyPressMsg
		want prefs.Folds
	}{
		"renamed":                {slices.Concat([]tea.KeyPressMsg{keyG, keyDown, press('e')}, renamingTo("quay")), prefs.Folds{Folded: []string{"quay"}, AsleepOpen: []string{"quay"}}},
		"deleted":                {[]tea.KeyPressMsg{keyG, keyDown, press('d'), press('y')}, prefs.Folds{}},
		"deleted and made again": {slices.Concat([]tea.KeyPressMsg{keyG, keyDown, press('d'), press('y'), press('n')}, entering("harbour")), prefs.Folds{}},
	} {
		for _, closed := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s, closed first %v", name, closed), func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					c := contest(t)
					store := prefs.NewStore(writtenPrefsFile(t, folded))
					c.foldPersister, c.folds = store, foldsFrom(fold)
					c.press(tt.keys...)
					if closed {
						close(c.store.held)
						c.SeeThrough(io.Discard)
						for _, answer := range c.parked {
							<-answer
						}
					} else {
						c.release()
						if got := c.folds.saved(); fmt.Sprint(got) != fmt.Sprint(tt.want) {
							c.Errorf("here %+v is folded, want %+v", got, tt.want)
						}
					}
					if got, err := store.LoadFolds(); err != nil || fmt.Sprint(got) != fmt.Sprint(tt.want) {
						c.Errorf("kept %+v, %v; want %+v", got, err, tt.want)
					}
				})
			})
		}
	}

	t.Run("one that couldn't be deleted keeps it", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			c := contest(t)
			keeper := &foldKeeper{was: fold}
			c.foldPersister, c.folds, c.store.deleteErr = keeper, foldsFrom(fold), errDisk
			c.press(keyG, keyDown, press('d'), press('y'))
			c.reads()
			c.release()
			if len(keeper.kept) != 0 || !c.folds.folded["harbour"] {
				c.Errorf("kept %+v, and here %+v is folded; want harbour folded still", keeper.kept, c.folds.saved())
			}
		})
	})

	t.Run("one made has none of an old one's", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			c := contest(t)
			keeper := &foldKeeper{was: prefs.Folds{Folded: []string{"", "acme"}}}
			c.foldPersister = keeper
			c.press(before(entering("acme"), keyG, press('n'))...)
			c.release()
			if want := (prefs.Folds{Folded: []string{""}}); fmt.Sprint(keeper.was) != fmt.Sprint(want) {
				c.Errorf("kept %+v, want %+v", keeper.was, want)
			}
		})
	})
}

func writtenPrefsFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "prefs.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAGroupRenamedKeepsItsFold(t *testing.T) {
	for name, tt := range map[string]struct {
		refused bool
		want    prefs.Folds
	}{
		"stored":  {false, prefs.Folds{Folded: []string{"quay"}, AsleepOpen: []string{"quay"}}},
		"refused": {true, prefs.Folds{Folded: []string{"harbour"}, AsleepOpen: []string{"harbour"}}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := contest(t)
				kept := prefs.Folds{Folded: []string{"harbour"}, AsleepOpen: []string{"harbour"}}
				keeper := &foldKeeper{was: kept}
				c.foldPersister, c.folds = keeper, foldsFrom(kept)
				c.renameToQuay()
				if len(keeper.kept) != 0 || !c.folds.folded["harbour"] {
					c.Errorf("kept %+v before it is stored, and folded are %+v", keeper.kept, c.folds.folded)
				}
				if tt.refused {
					c.elsewhere(addQuay(c.home))
				}
				c.release()
				if fmt.Sprint(keeper.was) != fmt.Sprint(tt.want) || fmt.Sprint(c.folds.saved()) != fmt.Sprint(tt.want) {
					c.Errorf("kept are %+v, and here %+v; want %+v", keeper.was, c.folds.saved(), tt.want)
				}
			})
		})
	}
}
