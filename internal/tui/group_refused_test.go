package tui

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
)

// heldStore is a real store whose changes to the groups wait for held to close, as
// they do while another program has the file's lock.
type heldStore struct {
	*project.Store
	held      chan struct{}
	deleteErr error
}

func (s *heldStore) AddGroup(name, via string) error {
	<-s.held
	return s.Store.AddGroup(name, via)
}

func (s *heldStore) RenameGroup(group, to, via string) (project.GroupChange, error) {
	<-s.held
	return s.Store.RenameGroup(group, to, via)
}

func (s *heldStore) DeleteGroup(group, via string) (project.GroupChange, error) {
	<-s.held
	if s.deleteErr != nil {
		return project.GroupChange{}, s.deleteErr
	}
	return s.Store.DeleteGroup(group, via)
}

func (s *heldStore) HideGroup(group string, hidden bool, via string) error {
	<-s.held
	return s.Store.HideGroup(group, hidden, via)
}

func (s *heldStore) MoveFolder(folder, from, to, via string) (bool, error) {
	<-s.held
	return s.Store.MoveFolder(folder, from, to, via)
}

func (s *heldStore) ReplaceFolder(was, folder, from, group, via string) (bool, error) {
	<-s.held
	return s.Store.ReplaceFolder(was, folder, from, group, via)
}

func (s *heldStore) SetExistingGroup(path, group, via string) (project.GroupChange, error) {
	<-s.held
	return s.Store.SetExistingGroup(path, group, via)
}

func (s *heldStore) SetNewGroup(path, group, via string) (project.GroupChange, error) {
	<-s.held
	return s.Store.SetNewGroup(path, group, via)
}

// contested is a picker on its groups card, in a synctest bubble, over a file with
// harbour in it, linked to ~/harbour, that another program changes too.
type contested struct {
	*testing.T
	Model
	store  *heldStore
	home   string
	at     time.Time
	parked []chan tea.Msg
}

func contest(t *testing.T) *contested {
	t.Helper()
	c := &contested{T: t, at: testNow}
	m, store, home := diskGroups(t, &c.at, nil)
	c.Model, c.home = m, home
	c.store = &heldStore{Store: store, held: make(chan struct{})}
	c.groupEditor, c.projectEditor, c.aliasEditor = c.store, c.store, &smAliasEditor{}
	c.elsewhere(func(s *project.Store) error { _, err := s.LinkFolder("harbour", home+"/harbour", "cli"); return err })
	c.reads()
	return c
}

// elsewhere is another program's change to the file.
func (c *contested) elsewhere(change func(*project.Store) error) {
	c.Helper()
	if err := change(c.store.Store); err != nil {
		c.Fatal(err)
	}
}

func (c *contested) reads() {
	c.Helper()
	updated, cmd := c.Update(c.readProjects())
	c.Model = updated.(Model)
	c.answer(cmd)
}

// press presses keys a second apart, all that can answer having answered between.
func (c *contested) press(keys ...tea.KeyPressMsg) {
	c.Helper()
	for _, key := range keys {
		c.at = c.at.Add(time.Second)
		updated, cmd := c.Update(key)
		c.Model = updated.(Model)
		c.answer(cmd)
	}
}

// answer delivers what cmds answer, parking those that wait for the file.
func (c *contested) answer(cmds ...tea.Cmd) {
	c.Helper()
	for _, cmd := range cmds {
		if cmd == nil || ticks(cmd) || quits(cmd) {
			continue
		}
		answer := make(chan tea.Msg, 1)
		go func() { answer <- cmd() }()
		select {
		case msg := <-answer:
			c.deliver(msg)
		case <-time.After(time.Minute):
			c.parked = append(c.parked, answer)
		}
	}
}

func (c *contested) deliver(msg tea.Msg) {
	c.Helper()
	if batch, ok := msg.(tea.BatchMsg); ok {
		c.answer(batch...)
		return
	}
	updated, cmd := c.Update(msg)
	c.Model = updated.(Model)
	c.answer(cmd)
}

// release has the file's lock let go, and everything that waited for it answer.
func (c *contested) release() {
	c.Helper()
	close(c.store.held)
	for len(c.parked) > 0 {
		answer := c.parked[0]
		c.parked = c.parked[1:]
		c.deliver(<-answer)
	}
}

func (c *contested) groups() map[string]project.Group {
	c.Helper()
	groups := map[string]project.Group{}
	for _, g := range groupsIn(c.T, c.store.Store) {
		for i, folder := range g.Folders {
			g.Folders[i] = strings.Replace(folder, c.home, "~", 1)
		}
		groups[g.Name] = g
	}
	return groups
}

func (c *contested) want(groups ...project.Group) {
	c.Helper()
	want := map[string]project.Group{}
	for _, g := range groups {
		want[g.Name] = g
	}
	if got := c.groups(); !reflect.DeepEqual(got, want) {
		c.Errorf("the groups are\n%+v, want\n%+v", got, want)
	}
}

func (c *contested) says(want string) {
	c.Helper()
	if !strings.Contains(says(c.Model), want) {
		c.Errorf("it doesn't say %q:\n%s", want, drawn(c.Model))
	}
}

var (
	harbourGroup = project.Group{Name: "harbour", Folders: []string{"~/harbour"}}
	theirQuay    = project.Group{Name: "quay", Folders: []string{"~/pier"}}
	clearBox     = slices.Repeat([]tea.KeyPressMsg{{Code: tea.KeyBackspace}}, 20)
)

func addQuay(home string) func(*project.Store) error {
	return func(s *project.Store) error { _, err := s.LinkFolder("quay", home+"/pier", "cli"); return err }
}

func renamingTo(name string) []tea.KeyPressMsg {
	return slices.Concat([]tea.KeyPressMsg{keyEnter}, clearBox, entering(name))
}

// renameToQuay asks for harbour to be called quay, on its card.
func (c *contested) renameToQuay() {
	c.Helper()
	c.press(keyG)
	c.Model.groups.list.at = groupKey("harbour")
	c.press(press('e'))
	c.press(renamingTo("quay")...)
}

// loomHere has a project in no group, ~/quay's, called loom.
func (c *contested) loomHere() {
	c.Helper()
	c.elsewhere(func(s *project.Store) error { _, err := s.Upsert(c.home+"/quay", "loom", "cli"); return err })
	c.reads()
}

// openLoom opens loom's card, the keys for its group.
func (c *contested) openLoom() {
	c.Helper()
	loom, there := c.projectAt(c.home + "/quay")
	if !there {
		c.Fatal("there is no loom")
	}
	opened, _ := c.editProjectOf(loom)
	c.Model = opened.(Model)
	c.press(keyTab, keyTab)
}

// putLoomInNew puts loom in a group made with name, on its card.
func (c *contested) putLoomInNew(name string) {
	c.Helper()
	c.openLoom()
	for range len(c.catalog.Groups) + 1 {
		c.press(keyRight)
	}
	c.press(before(entering(name), keyEnter)...)
}

func (c *contested) wantLoomIn(group string) {
	c.Helper()
	for _, p := range catalogOf(c).Projects {
		if p.Name == "loom" && p.Group != group {
			c.Errorf("loom was put in %q, want %q", p.Group, group)
		}
	}
}

// rowOn highlights the row of group on the groups card, reporting whether it has
// one.
func (c *contested) rowOn(group string) bool {
	c.Helper()
	for range c.groupRows() {
		if strings.HasPrefix(onRow(c.T, c.Model), group+" ") {
			return true
		}
		c.press(keyDown)
	}
	return false
}

// lands has the first of what is parked end, the rest going on waiting.
func (c *contested) lands() {
	c.Helper()
	c.store.held <- struct{}{}
	c.deliver(<-c.parked[0])
	c.parked = c.parked[1:]
}

func (c *contested) deletesQuayElsewhere() {
	c.Helper()
	c.elsewhere(func(s *project.Store) error { _, err := s.DeleteGroup("quay", "cli"); return err })
}

// Each way harbour is refused the name quay, that being another group's.
var refusals = map[string]func(*contested){
	"another program's, read before the refusal": func(c *contested) {
		c.renameToQuay()
		c.elsewhere(addQuay(c.home))
		c.reads()
	},
	"another program's, not read": func(c *contested) {
		c.renameToQuay()
		c.elsewhere(addQuay(c.home))
	},
	"one that couldn't be deleted here": deleteThenRenameToQuay,
}

// deleteThenRenameToQuay has another's quay deleted here, which will fail, and
// harbour called that behind it.
func deleteThenRenameToQuay(c *contested) {
	c.elsewhere(addQuay(c.home))
	c.reads()
	c.store.deleteErr = errDisk
	c.press(keyG, keyDown, keyDown, press('d'), press('y'), keyUp, press('e'))
	c.press(renamingTo("quay")...)
}

// eachRefusal runs test over a picker whose rename of harbour to quay waits, before
// pressed meanwhile, that is then refused.
func eachRefusal(t *testing.T, before []tea.KeyPressMsg, test func(*contested)) {
	t.Helper()
	for name, refuse := range refusals {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := contest(t)
				refuse(c)
				c.press(before...)
				c.release()
				c.store.deleteErr = nil
				c.at = c.at.Add(time.Second)
				test(c)
			})
		})
	}
}

const refusedQuay = "couldn't rename harbour: there is a group called quay already"

func TestARefusedNameIsSaidWhereItWasTypedToBePutRight(t *testing.T) {
	t.Run("a group's", func(t *testing.T) {
		eachRefusal(t, nil, func(c *contested) {
			c.says("Edit group harbour ")
			c.says("~/harbour")
			c.says("⚠ " + refusedQuay)
			if got := heavyBoxes(drawn(c.Model)); !slices.Equal(got, []string{"quay" + cursorBlock}) {
				c.Errorf("the keys are for %q, want quay to be put right", got)
			}
			c.want(harbourGroup, theirQuay)
			c.press(entering("side")...)
			c.says("Edit group quayside ")
			c.want(project.Group{Name: "quayside", Folders: harbourGroup.Folders}, theirQuay)
		})
	})
	t.Run("a new group's", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			c := contest(t)
			c.press(before(entering("quay"), keyG, press('n'))...)
			c.elsewhere(addQuay(c.home))
			c.release()
			c.says(newGroupTitle)
			c.says("⚠ couldn't make quay: there is a group called quay already")
			c.press(entering("side")...)
			c.says("Edit group quayside ")
			c.press(keyEsc)
			if got := onRow(c.T, c.Model); !strings.HasPrefix(got, "quayside ") {
				c.Errorf("the highlight is on %q, want the group made", got)
			}
			c.want(harbourGroup, theirQuay, project.Group{Name: "quayside"})
		})
	})
	t.Run("one for a project", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			c := contest(t)
			c.loomHere()
			c.putLoomInNew("quay")
			c.elsewhere(addQuay(c.home))
			c.release()
			c.says("⚠ couldn't save loom's group: there is a group called quay already")
			c.wantLoomIn("")
			c.press(entering("side")...)
			c.wantLoomIn("quayside")
			if got := heavyBoxes(drawn(c.Model)); !slices.Equal(got, []string{"quayside"}) {
				c.Errorf("the keys are for %q, want the group it is in now", got)
			}
			c.want(harbourGroup, theirQuay, project.Group{Name: "quayside"})
		})
	})
}

// The refusal lands as a key pressed by habit is on its way, which clears what the
// card says of the last one.
func TestARefusalIsToldWhateverKeyClearsIt(t *testing.T) {
	names := map[string]func(*contested){
		"a rename":        func(c *contested) { c.renameToQuay() },
		"a new group":     func(c *contested) { c.press(before(entering("quay"), keyG, press('n'))...) },
		"one for project": func(c *contested) { c.putLoomInNew("quay") },
	}
	for name, asks := range names {
		for key, pressed := range map[string]tea.KeyPressMsg{"esc": keyEsc, "ctrl+c": {Code: 'c', Mod: tea.ModCtrl}, "a letter": press('x')} {
			t.Run(name+", "+key, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					c := contest(t)
					c.loomHere()
					asks(c)
					c.elsewhere(addQuay(c.home))
					c.release()
					c.press(pressed)
					const why = "there is a group called quay already"
					if key != "ctrl+c" {
						c.says(why)
					}
					if told, _ := c.SeeThrough(&strings.Builder{}); len(told) != 1 || !strings.Contains(told[0].Error(), why) {
						c.Errorf("as the picker closes it says %q, want why quay was refused", told)
					}
				})
			})
		}
	}

	t.Run("under a prompt", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			c := contest(t)
			c.loomHere()
			c.putLoomInNew("quay")
			c.press(press('d'))
			c.elsewhere(addQuay(c.home))
			c.release()
			c.press(press('y'))
			c.says("couldn't save loom's group: there is a group called quay already")
		})
	})

	t.Run("until it has been read and answered", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			c := contest(t)
			c.renameToQuay()
			c.elsewhere(addQuay(c.home))
			c.release()
			updated, _ := c.Update(failureLastedMsg{c.failures.gen})
			c.Model = updated.(Model)
			c.press(keyEsc)
			if len(c.failures.untold) != 0 {
				c.Errorf("answered after three seconds, it still has to say %q", c.failures.untold)
			}
		})
	})

	t.Run("until the name is stored", func(t *testing.T) {
		for name, asks := range names {
			synctest.Test(t, func(t *testing.T) {
				c := contest(t)
				c.loomHere()
				asks(c)
				c.elsewhere(addQuay(c.home))
				c.release()
				c.press(keyEnter)
				if len(c.failures.untold) != 1 {
					c.Errorf("%s refused twice has to say %q, want the one", name, c.failures.untold)
				}
				c.press(entering("side")...)
				if len(c.failures.untold) != 0 {
					c.Errorf("%s stored after all still has to say %q", name, c.failures.untold)
				}
			})
		}
	})
}

// An enter pressed before the refusal could be read answers it with nothing: quay is
// another's group.
func TestARefusedNameIsPickedOnlyOnceTheCardHasSaidWhoseItIs(t *testing.T) {
	const asked = "There is a group called quay already. ⏎ again puts loom in it."
	refused := func(t *testing.T) *contested {
		c := contest(t)
		c.loomHere()
		c.putLoomInNew("quay")
		c.elsewhere(addQuay(c.home))
		c.release()
		return c
	}
	enter := func(c *contested, after time.Duration) {
		c.Helper()
		c.at = c.at.Add(after - time.Second)
		c.press(keyEnter)
	}
	synctest.Test(t, func(t *testing.T) {
		c := refused(t)
		enter(c, time.Millisecond)
		c.says("⚠ " + asked)
		enter(c, moveSettle-time.Millisecond)
		c.says(asked)
		c.wantLoomIn("")
		if got := heavyBoxes(drawn(c.Model)); !slices.Equal(got, []string{"quay" + cursorBlock}) {
			c.Errorf("the keys are for %q, want the name still", got)
		}
		enter(c, time.Millisecond)
		c.wantLoomIn("quay")
		if len(c.failures.untold) != 0 {
			c.Errorf("put in quay after all, it still has to say %q", c.failures.untold)
		}
	})
	t.Run("typed again, it is picked as any is", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			c := refused(t)
			c.press(tea.KeyPressMsg{Code: tea.KeyBackspace}, press('y'), keyEnter)
			c.wantLoomIn("quay")
		})
	})
}

// Its box left, the refusal is a failure as any is, and the keys stay where they
// are.
func TestARefusedNameWhoseBoxIsLeftIsAFailure(t *testing.T) {
	for name, left := range map[string][]tea.KeyPressMsg{
		"for the next field": {keyTab}, "for the groups card": {keyEsc}, "and its card opened again": {keyEsc, press('e')},
	} {
		t.Run(name, func(t *testing.T) {
			eachRefusal(t, left, func(c *contested) {
				if c.group.typing.on || len(c.failures.untold) == 0 || c.failures.untold[len(c.failures.untold)-1].Error() != refusedQuay {
					c.Errorf("typing: %v, still to be told %q; want %q told", c.group.typing.on, c.failures.untold, refusedQuay)
				}
				c.want(harbourGroup, theirQuay)
			})
		})
	}
	t.Run("a project's", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			c := contest(t)
			c.loomHere()
			c.putLoomInNew("quay")
			c.press(keyTab)
			c.elsewhere(addQuay(c.home))
			c.release()
			if got := heavyBoxes(drawn(c.Model)); !slices.Equal(got, []string{"loom"}) || len(c.failures.untold) != 1 {
				c.Errorf("the keys are for %q, still to be told %q; want loom's name, and why", got, c.failures.untold)
			}
		})
	})
}

// What the picker goes on to is of harbour, as it was before quay was typed.
func TestWhatFollowsARefusedRenameIsOfTheGroupItWasOf(t *testing.T) {
	leave := []tea.KeyPressMsg{keyEsc, keyEsc}
	for name, tt := range map[string]struct {
		keys []tea.KeyPressMsg
		want []project.Group
	}{
		"its row":      {append(leave, keyH), []project.Group{{Name: "harbour", Folders: harbourGroup.Folders, Hidden: true}, theirQuay}},
		"its deletion": {append(leave, press('d'), press('y')), []project.Group{theirQuay}},
		"its folders":  {slices.Concat([]tea.KeyPressMsg{keyEsc, keyTab, keyEnter}, entering("~/quay")), []project.Group{{Name: "harbour", Folders: []string{"~/harbour", "~/quay"}}, theirQuay}},
	} {
		t.Run(name, func(t *testing.T) {
			eachRefusal(t, nil, func(c *contested) {
				c.press(tt.keys...)
				c.want(tt.want...)
			})
		})
	}
}

// changing is each way to ask for a change to a group: open goes to where it is
// asked, from the groups card with the highlight on harbour, and asks are the keys
// that ask.
var changing = map[string]struct {
	open func(*contested)
	asks [][]tea.KeyPressMsg
}{
	"the groups card": {
		func(*contested) {},
		[][]tea.KeyPressMsg{{keyH}, {press('d')}, {press('d'), press('y')}, before(entering("acme"), press('n'))},
	},
	"its row for all groups": {
		func(c *contested) { c.press(keyUp) },
		[][]tea.KeyPressMsg{{keyH}, before(entering("acme"), press('n'))},
	},
	"a group's card": {
		func(c *contested) { c.press(press('e')) },
		[][]tea.KeyPressMsg{{keyEnter}, renamingTo("jetty"), before(renamingTo("jetty"), press('e'))},
	},
	"its folders": {
		func(c *contested) { c.press(press('e'), keyTab, keyLeft) },
		[][]tea.KeyPressMsg{{press('x')}, before(entering("~/pier"), keyEnter), before(entering("~/pier"), keyRight, keyEnter), before(entering("~/pier"), keyRight, press('+'))},
	},
	"a project's card": {
		func(c *contested) { c.press(keyEsc); c.openLoom() },
		[][]tea.KeyPressMsg{{keyLeft}, {keyRight}, {keyRight, keyEnter}, {keyRight, keyTab}, {keyRight, keyEsc}, {press('f')}},
	},
	"the list": {
		func(c *contested) { c.press(keyEsc); c.byGroup("harbour", "harbour/api") },
		[][]tea.KeyPressMsg{{keyH}},
	},
}

// Until quay is stored as harbour's name, or refused, no group is changed.
func TestNoGroupIsChangedWhileOneIsBeingNamed(t *testing.T) {
	const saving = "Still saving harbour's new name…"
	quay := project.Group{Name: "quay", Folders: harbourGroup.Folders}
	lumen := project.Group{Name: "lumen", Hidden: true}
	for where, tt := range changing {
		for i, keys := range tt.asks {
			for _, refused := range []bool{false, true} {
				t.Run(fmt.Sprint(where, i, ", refused ", refused), func(t *testing.T) {
					synctest.Test(t, func(t *testing.T) {
						c := contest(t)
						c.loomHere()
						c.elsewhere(func(s *project.Store) error {
							return errors.Join(s.AddGroup("lumen", "cli"), s.HideGroup("lumen", true, "cli"))
						})
						c.elsewhere(func(s *project.Store) error { _, err := s.SetGroup(c.home+"/quay", "lumen", "cli"); return err })
						c.reads()
						c.renameToQuay()
						c.press(keyEsc)
						tt.open(c)
						if strings.Contains(drawn(c.Model), saving) {
							c.Error("it says so before a key is refused")
						}
						c.press(keys...)
						if !strings.Contains(drawn(c.Model), saving) {
							c.Errorf("the keys refused, it doesn't say %q:\n%s", saving, drawn(c.Model))
						}
						if again := resizedTo(c.T, c.Model, 108, 44); drawn(again) != drawn(c.Model) {
							c.Errorf("the page is laid out as\n%s\nwant\n%s", drawn(c.Model), drawn(again))
						}
						if len(c.saves) != 1 {
							c.Errorf("%d saves are under way, want the name's alone", len(c.saves))
						}
						want := []project.Group{quay, lumen}
						if refused {
							c.elsewhere(addQuay(c.home))
							want = []project.Group{harbourGroup, lumen, theirQuay}
						}
						c.release()
						if strings.Contains(drawn(c.Model), saving) {
							c.Errorf("it is over, and still said:\n%s", drawn(c.Model))
						}
						if again := resizedTo(c.T, c.Model, 108, 44); drawn(again) != drawn(c.Model) {
							c.Errorf("the page is laid out as\n%s\nwant\n%s", drawn(c.Model), drawn(again))
						}
						c.press(keyEsc, keyEsc, keyEsc)
						c.want(want...)
						c.wantLoomIn("lumen")
					})
				})
			}
		}
	}
}

// The box a name was typed in keeps it until it is stored, whatever is pressed.
func TestANameBeingSavedStaysInItsBox(t *testing.T) {
	for name, tt := range map[string]struct {
		name func(*contested)
		keys []tea.KeyPressMsg
	}{
		"a new group's": {func(c *contested) { c.press(before(entering("quay"), keyG, press('n'))...) }, []tea.KeyPressMsg{keyTab, keyEnter, press('x')}},
		"a group's":     {func(c *contested) { c.renameToQuay() }, []tea.KeyPressMsg{keyEnter, press('e'), press('x')}},
		"a project's":   {func(c *contested) { c.putLoomInNew("quay") }, []tea.KeyPressMsg{keyEnter, press('f'), keyLeft, press('+'), press('x')}},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := contest(t)
				c.loomHere()
				tt.name(c)
				c.press(tt.keys...)
				if got := heavyBoxes(drawn(c.Model)); !slices.Equal(got, []string{"quay"}) {
					c.Errorf("the keys are for %q, want quay being saved", got)
				}
				c.elsewhere(addQuay(c.home))
				c.release()
				if got := heavyBoxes(drawn(c.Model)); !slices.Equal(got, []string{"quay" + cursorBlock}) {
					c.Errorf("refused, the keys are for %q, want quay to be put right", got)
				}
			})
		})
	}
}

// Nor while one is being made, which nothing shows until it is.
func TestAGroupBeingMadeIsNoneYet(t *testing.T) {
	const saving = "Still saving loom's group…"
	synctest.Test(t, func(t *testing.T) {
		c := contest(t)
		c.loomHere()
		c.putLoomInNew("acme")
		if got := heavyBoxes(drawn(c.Model)); !slices.Equal(got, []string{"acme"}) || c.editedGroup().name != "" {
			c.Errorf("the keys are for %q, loom shown in %q; want acme waiting in its box", got, c.editedGroup().name)
		}
		c.press(keyEnter)
		c.says(saving)
		c.press(keyEsc, keyG)
		if c.rowOn("acme") {
			c.Errorf("the groups card has acme:\n%s", drawn(c.Model))
		}
		c.release()
		if !c.rowOn("acme") {
			c.Errorf("stored, the groups card hasn't acme:\n%s", drawn(c.Model))
		}
		c.wantLoomIn("acme")
	})
}

func TestARefusedKeyIsSaidWithinTheList(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := contest(t)
		c.renameToQuay()
		c.press(keyEsc, keyEsc)
		c.byGroup("harbour", strings.Fields(strings.Repeat("harbour/api ", 60))...)
		c.press(press('h'))
		if again := resizedTo(c.T, c.Model, 108, 44); !strings.Contains(drawn(c.Model), "Still saving harbour's new name…") || drawn(again) != drawn(c.Model) {
			c.Errorf("the page is\n%s\nwant\n%s", drawn(c.Model), drawn(again))
		}
		c.release()
	})
}

// A name another group has isn't this one's to join, unless the card shows it.
func TestAGroupTypedThatTheCardShowsIsPicked(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := contest(t)
		c.loomHere()
		close(c.store.held)
		c.putLoomInNew("HARBOUR")
		c.wantLoomIn("harbour")
		c.want(harbourGroup)
	})
}

// Moving, esc and quitting wait for no name.
func TestThePickerGoesOnWhileAGroupIsBeingNamed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := contest(t)
		c.renameToQuay()
		c.press(keyTab)
		if got := heavyBoxes(drawn(c.Model)); !slices.Equal(got, []string{editAddSlot}) {
			c.Errorf("⇥ went to %q, want the folders", got)
		}
		c.press(keyEsc, keyDown)
		if got := onRow(c.T, c.Model); !strings.HasPrefix(got, noGroup) {
			c.Errorf("↓ went to %q, want what is in no group", got)
		}
		c.press(keyEsc)
		if _, quit := pressKeys(c.Model, press('q')); !quits(quit) || c.modal != modalNone {
			c.Errorf("q didn't quit, modal %v open", c.modal)
		}
		c.release()
	})
}

// A group made from a project's card, as another program makes one of the name.
func TestAGroupOfAnothersIsNotTheOneMadeForAProject(t *testing.T) {
	for name, keys := range map[string][]tea.KeyPressMsg{"deleted": {press('d'), press('y')}, "hidden": {keyH}} {
		for when, first := range map[string]int{"before the refusal": len(keys), "after its first key": 1, "after it": 0} {
			t.Run(name+" "+when, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					c := contest(t)
					c.loomHere()
					c.putLoomInNew("quay")
					c.press(keyEsc, keyG)
					var left []tea.KeyPressMsg
					if c.rowOn("quay") {
						c.press(keys[:first]...)
						left = keys[first:]
					}
					c.elsewhere(addQuay(c.home))
					c.release()
					c.press(left...)
					c.want(harbourGroup, theirQuay)
					c.wantLoomIn("")
				})
			})
		}
	}
}

// harbour, being renamed quay, frees no name until it is.
func TestAGroupStillToBeRenamedKeepsItsName(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := contest(t)
		c.loomHere()
		c.renameToQuay()
		c.press(keyEsc, keyEsc)
		c.putLoomInNew("harbour")
		c.press(keyEsc, keyEsc, keyG)
		if c.rowOn("harbour") {
			c.press(press('d'), press('y'))
		}
		c.elsewhere(addQuay(c.home))
		c.release()
		c.want(harbourGroup, theirQuay)
	})
}

// quay couldn't be deleted here, so it is there again while harbour waits for its
// name, and another program then deletes it.
func TestADeletionTriedAgainIsNotOfTheGroupThatTookTheName(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := contest(t)
		deleteThenRenameToQuay(c)
		c.lands()
		c.store.deleteErr = nil
		c.press(keyEsc)
		if !c.rowOn("quay") {
			c.Fatalf("quay isn't there again:\n%s", drawn(c.Model))
		}
		c.press(press('d'), press('y'))
		c.deletesQuayElsewhere()
		c.release()
		c.want(project.Group{Name: "quay", Folders: harbourGroup.Folders})
	})
}

func TestARenameStoredIsFollowedByAllThatWentByTheOldName(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := contest(t)
		// Stored, harbour comes after it.
		c.elsewhere(func(s *project.Store) error { return s.AddGroup("lumen", "cli") })
		c.reads()
		c.byGroup("harbour", "harbour/api", "pier/web")
		c.press(keyG, press('e'))
		c.press(renamingTo("quay")...)
		c.says("Edit group harbour ")
		c.says("quay")
		c.press(keyEsc)
		if got := onRow(c.T, c.Model); !strings.HasPrefix(got, "harbour ") {
			c.Errorf("the highlight is on %q before it is stored", got)
		}
		c.wantHeading("harbour")
		c.press(press('e'))
		c.release()
		c.says("Edit group quay ")
		c.says("~/harbour")
		c.press(keyEsc)
		if got := onRow(c.T, c.Model); !strings.HasPrefix(got, "quay ~/harbour") {
			c.Errorf("the highlight is on %q, want quay", got)
		}
		c.press(keyEsc)
		c.wantHeading("quay")
		c.press(keyH)
		c.want(project.Group{Name: "lumen"}, project.Group{Name: "quay", Folders: harbourGroup.Folders, Hidden: true})
	})
}

// quay couldn't be deleted here, but another program deletes it after all as
// harbour's rename is made.
func TestARenameThatLookedToBeRefusedIsStored(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := contest(t)
		deleteThenRenameToQuay(c)
		c.lands()
		c.says("Edit group harbour ")
		c.store.deleteErr = nil
		c.deletesQuayElsewhere()
		c.release()
		c.says("Edit group quay ")
		c.press(keyEsc, press('d'), press('y'))
		c.want()
	})
}

// The heading the cursor is on is the same line under its group's new name, so h as
// soon as the cards close acts on it.
func TestARenameLeavesTheKeysForItsHeading(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := contest(t)
		c.byGroup("harbour", "harbour/api")
		c.press(keyG, press('e'))
		c.press(renamingTo("quay")...)
		c.release()
		c.press(keyEsc)
		m, _ := pressKeys(c.Model, keyEsc, keyH)
		if len(m.saves) != 1 {
			c.Errorf("h did nothing on %+v", m.sessionList.SelectedItem())
		}
		m.SeeThrough(&strings.Builder{})
	})
}

func TestARefusedRenameLeavesTheListAsItWas(t *testing.T) {
	for name, meanwhile := range map[string][]tea.KeyPressMsg{"at rest": nil, "its filter opened": {keySlash}} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := contest(t)
				c.byGroup("harbour", "harbour/api", "pier/web")
				c.renameToQuay()
				c.press(keyEsc, keyEsc)
				c.press(meanwhile...)
				c.elsewhere(addQuay(c.home))
				c.release()
				if meanwhile != nil { // One esc for why, and one for the box.
					c.press(keyEsc, keyEsc)
				}
				c.wantHeading("harbour")
				c.press(keyH)
				c.want(project.Group{Name: "harbour", Folders: harbourGroup.Folders, Hidden: true}, theirQuay)
			})
		})
	}
}

// Quit before the refusal is heard of, the shell is told of it.
func TestARefusedRenameIsToldAsThePickerCloses(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := contest(t)
		c.renameToQuay()
		c.elsewhere(addQuay(c.home))
		close(c.store.held)
		var failed []string
		told, _ := c.SeeThrough(&strings.Builder{})
		for _, err := range told {
			failed = append(failed, err.Error())
		}
		if want := []string{refusedQuay}; !slices.Equal(failed, want) {
			c.Errorf("said %q, want %q", failed, want)
		}
		c.want(harbourGroup, theirQuay)
		for _, answer := range c.parked {
			<-answer
		}
	})
}

// Read as it is stored, before that is heard of here, quay is no group gone and
// another made.
func TestARenameStoredIsFollowedWhateverIsReadMeanwhile(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := contest(t)
		c.renameToQuay()
		close(c.store.held)
		time.Sleep(time.Second)
		c.reads()
		c.says("Edit group harbour ")
		c.says("~/harbour")
		for _, answer := range c.parked {
			c.deliver(<-answer)
		}
		c.says("Edit group quay ")
		c.press(keyEsc, keyH)
		c.want(project.Group{Name: "quay", Folders: harbourGroup.Folders, Hidden: true})
	})
}

// The first read, held back, leaves the projects still to be read, not read as none.
func TestAGroupNamedBeforeTheProjectsAreReadLeavesThemToBe(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := contest(t)
		first := New(fakeLister{}, WithProjectStore(c.store), WithGroupEditor(c.store))
		updated, _ := resizedTo(t, first, 108, 44).Update(SessionsMsg{Sessions: []Session{{Name: "api"}}})
		c.Model = updated.(Model)
		c.press(before(entering("quay"), keyG, press('n'))...)
		c.press(keyEsc)
		c.reads()
		if strings.Contains(drawn(c.Model), noGroupsMessage) || !c.projectsPending() {
			c.Errorf("with the projects still to be read it says:\n%s", drawn(c.Model))
		}
		c.release()
		if !c.rowOn("harbour") || !c.rowOn("quay") {
			c.Errorf("the groups card is:\n%s", drawn(c.Model))
		}
	})
}

// A prompt asks of the group it named, and of no other that comes to be called so.
func TestAPromptIsOfNoOtherGroupThanItsOwn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := contest(t)
		c.elsewhere(addQuay(c.home))
		c.reads()
		c.press(keyG, keyDown, keyDown, press('d'))
		c.deletesQuayElsewhere()
		c.reads()
		c.elsewhere(addQuay(c.home))
		c.reads()
		close(c.store.held)
		c.press(press('y'))
		c.says("⚠ quay has gone already")
		c.want(harbourGroup, theirQuay)
	})
}

// A group chosen on a project's card, saved only as that closes, and gone by then.
func TestAGroupChosenThatGoesIsNotMadeAgain(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := contest(t)
		c.loomHere()
		close(c.store.held)
		c.openLoom()
		c.press(keyRight)
		if got := c.editedGroup().name; got != "harbour" {
			c.Fatalf("chose %q, want harbour", got)
		}
		c.elsewhere(func(s *project.Store) error { _, err := s.DeleteGroup("harbour", "cli"); return err })
		c.reads()
		c.says("⚠ couldn't save loom's group: harbour has gone already")
		c.press(keyEsc)
		if told, _ := c.SeeThrough(&strings.Builder{}); len(told) != 1 {
			c.Errorf("the card closed on it, it says %q, want why", told)
		}
		c.want()
		c.wantLoomIn("")
	})
}

// The same, gone as the choice is saved, before anything here has read that it has.
func TestAGroupChosenThatHasGoneUnreadIsNotMadeAgain(t *testing.T) {
	for name, tt := range map[string]struct {
		elsewhere func(*project.Store) error
		left      []project.Group
	}{
		"deleted": {func(s *project.Store) error { _, err := s.DeleteGroup("harbour", "cli"); return err }, nil},
		"renamed": {func(s *project.Store) error { _, err := s.RenameGroup("harbour", "quay", "cli"); return err }, []project.Group{{Name: "quay", Folders: harbourGroup.Folders}}},
	} {
		for how, save := range map[string][]tea.KeyPressMsg{
			"chosen with the arrows": {keyRight, keyEnter},
			"typed":                  before(entering("harbour"), keyRight, keyRight, keyEnter),
		} {
			t.Run(name+", "+how, func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					c := contest(t)
					c.loomHere()
					c.openLoom()
					c.elsewhere(tt.elsewhere)
					c.press(save...)
					c.reads()
					if _, there := groupIn(c.catalog, "harbour"); there {
						c.Error("harbour, read to have gone, is shown again while the save waits")
					}
					c.release()
					c.says("⚠ couldn't save loom's group: harbour has gone already")
					c.want(tt.left...)
					c.wantLoomIn("")
				})
			})
		}
	}
}

func catalogOf(c *contested) project.Catalog {
	c.Helper()
	catalog, err := c.store.Load()
	if err != nil {
		c.Fatal(err)
	}
	return catalog
}

// byGroup has the list go by group, with a session in each of folders, the cursor on
// the heading of group.
func (c *contested) byGroup(group string, folders ...string) {
	c.Helper()
	var sessions []Session
	for _, folder := range folders {
		sessions = append(sessions, Session{Name: folder, Project: c.home + "/" + folder})
	}
	c.sessionListMode = prefs.ModeByGroup
	updated, cmd := c.Update(SessionsMsg{Sessions: sessions})
	c.Model = updated.(Model)
	c.answer(cmd)
	if !c.sessionList.moveTo(lineID{lineGroup, foldKey(group)}) {
		c.Fatalf("%s has no heading in %q", group, itemsOf(c.sessionList.Items()))
	}
}

func (c *contested) wantHeading(group string) {
	c.Helper()
	if got, heading := c.sessionList.SelectedItem().(HeadingItem); !heading || got.Group != group {
		c.Errorf("the cursor is on %+v, want the heading of %s", c.sessionList.SelectedItem(), group)
	}
}
