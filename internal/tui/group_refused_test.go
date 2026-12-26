package tui

import (
	"errors"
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

func (s *heldStore) SetGroup(path, group, via string) (project.GroupChange, error) {
	<-s.held
	return s.Store.SetGroup(path, group, via)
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
	c.press(keyG, keyDown, press('e'))
	c.press(renamingTo("quay")...)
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
	"one that couldn't be deleted here": func(c *contested) {
		c.elsewhere(addQuay(c.home))
		c.reads()
		c.store.deleteErr = errDisk
		c.press(keyG, keyDown, keyDown, press('d'), press('y'), keyUp, press('e'))
		c.press(renamingTo("quay")...)
	},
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
				if c.store.deleteErr != nil {
					c.failures.untold = slices.DeleteFunc(c.failures.untold, func(err error) bool { return errors.Is(err, errDisk) })
					c.store.deleteErr = nil
				}
				c.at = c.at.Add(time.Second)
				test(c)
			})
		})
	}
}

const refusedQuay = "couldn't rename harbour: there is a group called quay already"

func TestARefusedRenameLeavesItsCardOnTheGroupItWasOf(t *testing.T) {
	eachRefusal(t, nil, func(c *contested) {
		c.says("Edit group harbour ")
		c.says("~/harbour")
		c.says(refusedQuay)
		c.want(harbourGroup, theirQuay)
	})
}

func TestWhatFollowsARefusedRenameIsOfTheGroupItWasOf(t *testing.T) {
	t.Run("its row", func(t *testing.T) {
		eachRefusal(t, []tea.KeyPressMsg{keyEsc}, func(c *contested) {
			if got := onRow(c.T, c.Model); !strings.HasPrefix(got, "harbour ") {
				c.Errorf("the highlight is on %q, want harbour", got)
			}
			c.press(keyH)
			c.want(project.Group{Name: "harbour", Folders: harbourGroup.Folders, Hidden: true}, theirQuay)
		})
	})
	t.Run("its deletion", func(t *testing.T) {
		eachRefusal(t, nil, func(c *contested) {
			c.press(keyEsc, press('d'), press('y'))
			c.want(theirQuay)
		})
	})
	t.Run("the prompt open meanwhile", func(t *testing.T) {
		eachRefusal(t, []tea.KeyPressMsg{keyEsc, press('d')}, func(c *contested) {
			if c.modal != modalRemove || !strings.Contains(drawn(c.Model), " harbour ") || strings.Contains(drawn(c.Model), "quay") {
				c.Errorf("the prompt is:\n%s", drawn(c.Model))
			}
			c.press(press('y'))
			c.want(theirQuay)
		})
	})
	t.Run("a second rename", func(t *testing.T) {
		eachRefusal(t, nil, func(c *contested) {
			c.press(renamingTo("jetty")...)
			c.want(project.Group{Name: "jetty", Folders: harbourGroup.Folders}, theirQuay)
		})
	})
	t.Run("the card that links a folder, open meanwhile", func(t *testing.T) {
		eachRefusal(t, append([]tea.KeyPressMsg{keyTab, keyEnter}, letters("~/quay")...), func(c *contested) {
			c.says("Link a folder to harbour")
			c.press(keyEnter)
			c.want(project.Group{Name: "harbour", Folders: []string{"~/harbour", "~/quay"}}, theirQuay)
		})
	})
}

// What was asked of quay before harbour was refused the name was asked of harbour.
func TestWhatWasQueuedBehindARefusedRenameIsNotMade(t *testing.T) {
	for name, tt := range map[string]struct {
		keys []tea.KeyPressMsg
		what string
	}{
		"a deletion":      {[]tea.KeyPressMsg{keyEsc, press('d'), press('y')}, "removing quay"},
		"a second rename": {renamingTo("jetty"), "saving quay's new name"},
		"a hide":          {[]tea.KeyPressMsg{keyEsc, keyH}, "hiding quay"},
		"an unlinking":    {[]tea.KeyPressMsg{keyTab, keyLeft, press('x')}, "saving quay's folders"},
		"a link":          {before(entering("~/quay"), keyTab, keyEnter), "saving quay's folders"},
		"several, one behind another": {
			slices.Concat(renamingTo("jetty"), []tea.KeyPressMsg{keyEsc, keyH}),
			"saving quay's new name, hiding jetty",
		},
	} {
		t.Run(name, func(t *testing.T) {
			eachRefusal(t, tt.keys, func(c *contested) {
				c.want(harbourGroup, theirQuay)
				c.says(refusedQuay + ", so this wasn't done either: " + tt.what)
				if len(c.failures.untold) != 1 || len(c.saves) != 0 {
					c.Errorf("%d saves wait, and it has to say %q; want the refusal alone", len(c.saves), c.failures.untold)
				}
				if c.modal == modalEditGroup {
					c.press(keyEsc)
				}
				// From a group deleted it went to its neighbour, and stays.
				if got := onRow(c.T, c.Model); !strings.HasPrefix(got, "harbour ") && name != "a deletion" || strings.HasPrefix(got, "quay ") {
					c.Errorf("the highlight is on %q, want harbour", got)
				}
			})
		})
	}
}

// acme is made here as another program makes its own.
func TestAGroupRefusedAsItIsMadeIsNotTheOneOfItsName(t *testing.T) {
	theirs := project.Group{Name: "acme", Folders: []string{"~/pier"}}
	for name, tt := range map[string]struct {
		keys []tea.KeyPressMsg
		what string
	}{
		"nothing more": {},
		"a link":       {before(entering("~/quay"), keyEnter), "saving acme's folders"},
		"a rename":     {before(renamingTo("jetty"), keyTab), "saving acme's new name"},
		"a hide":       {[]tea.KeyPressMsg{keyEsc, keyH}, "hiding acme"},
		"a deletion":   {[]tea.KeyPressMsg{keyEsc, press('d'), press('y')}, "removing acme"},
		"its prompt":   {[]tea.KeyPressMsg{keyEsc, press('d')}, ""},
		"its own card": {[]tea.KeyPressMsg{keyEsc, press('e')}, ""},
	} {
		for _, read := range []bool{false, true} {
			t.Run(name+map[bool]string{true: ", theirs read before"}[read], func(t *testing.T) {
				synctest.Test(t, func(t *testing.T) {
					c := contest(t)
					c.press(keyG, keyDown)
					c.press(before(entering("acme"), press('n'))...)
					c.press(tt.keys...)
					c.elsewhere(func(s *project.Store) error { _, err := s.LinkFolder("acme", c.home+"/pier", "cli"); return err })
					if read {
						c.reads()
					}
					c.release()
					c.want(harbourGroup, theirs)
					want := "couldn't make acme: there is a group called acme already"
					if tt.what != "" {
						want += ", so this wasn't done either: " + tt.what
					}
					c.says(want)
					if c.modal == modalRemove {
						c.Error("its prompt is still open")
					}
					if c.modal == modalGroups {
						if m, _ := pressKeys(c.Model, keyH); len(m.saves) != 0 {
							c.Error("h acted at once on the row the highlight went to")
						}
					}
					if c.modal == modalEditGroup {
						c.press(keyEnter, press('x'), keyTab, keyEnter, press('x'), keyEsc)
					}
					if got := onRow(c.T, c.Model); strings.HasPrefix(got, "acme") {
						c.Errorf("the highlight is on %q", got)
					}
					c.want(harbourGroup, theirs)
				})
			})
		}
	}
}

// quay couldn't be deleted here, so harbour isn't called that, until another program
// deletes it after all as harbour's rename is made.
func TestARenameStoredThoughItLookedRefusedIsFollowed(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := contest(t)
		refusals["one that couldn't be deleted here"](c)
		c.store.held <- struct{}{}
		c.deliver(<-c.parked[0])
		c.parked = c.parked[1:]
		c.says("Edit group harbour ")
		c.store.deleteErr = nil
		c.elsewhere(func(s *project.Store) error { _, err := s.DeleteGroup("quay", "cli"); return err })
		c.release()
		c.says("Edit group quay ")
		c.press(keyEsc, press('d'), press('y'))
		c.want()
	})
}

// The group chosen on a project's card, saved only as that closes.
func TestAGroupChosenIsTheOneItWasWhateverItIsThenCalled(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := contest(t)
		c.elsewhere(func(s *project.Store) error { _, err := s.Upsert(c.home+"/quay", "loom", "cli"); return err })
		c.reads()
		c.renameToQuay()
		c.press(keyEsc, keyEsc)
		loom, _ := c.projectAt(c.home + "/quay")
		opened, _ := c.editProjectOf(loom)
		c.Model = opened.(Model)
		c.press(keyTab, keyTab, keyRight)
		if got := c.editedGroup().name; got != "quay" {
			c.Fatalf("chose %q, want quay, as harbour is called", got)
		}
		c.elsewhere(addQuay(c.home))
		c.release()
		c.press(keyEnter)
		c.want(harbourGroup, theirQuay)
		for _, p := range catalogOf(c).Projects {
			if p.Name == "loom" && p.Group != "harbour" {
				c.Errorf("loom was put in %q, want harbour", p.Group)
			}
		}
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

// A project put here in quay, as harbour is called until it is refused.
func TestAProjectIsPutInNoGroupItsOwnWasRefusedTheNameOf(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := contest(t)
		c.elsewhere(func(s *project.Store) error { _, err := s.Upsert(c.home+"/quay", "loom", "cli"); return err })
		c.reads()
		c.renameToQuay()
		c.press(keyEsc, keyEsc)
		loom, _ := c.projectAt(c.home + "/quay")
		opened, _ := c.editProjectOf(loom)
		c.Model = opened.(Model)
		c.press(keyTab, keyTab, keyRight)
		c.elsewhere(addQuay(c.home))
		c.press(keyEnter)
		c.release()
		c.want(harbourGroup, theirQuay)
		for _, p := range catalogOf(c).Projects {
			if p.Group != "" {
				c.Errorf("%s was put in %s", p.Name, p.Group)
			}
		}
	})
}

// quay is renamed here to free the name for harbour, and is refused the new one: each
// goes back to its own, though harbour's rename has still to be heard of.
func TestANameFreedByARefusedRenameIsNotTheOneThatTookIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := contest(t)
		c.elsewhere(addQuay(c.home))
		c.reads()
		c.press(keyG, keyDown, keyDown, press('e'))
		c.press(renamingTo("jetty")...)
		c.press(keyEsc, keyUp, press('e'))
		c.press(renamingTo("quay")...)
		c.press(keyEsc, press('d'))
		c.elsewhere(func(s *project.Store) error { return s.AddGroup("jetty", "cli") })
		close(c.store.held)
		time.Sleep(time.Second)
		c.deliver(<-c.parked[0])
		if !strings.Contains(drawn(c.Model), " harbour ") || strings.Contains(drawn(c.Model), "quay") {
			c.Errorf("with one refusal heard of, the prompt is:\n%s", drawn(c.Model))
		}
		for _, answer := range c.parked[1:] {
			c.deliver(<-answer)
		}
		c.press(press('y'))
		c.want(theirQuay, project.Group{Name: "jetty"})
	})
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
	if got, heading := c.sessionList.SelectedItem().(GroupItem); !heading || got.Group != group {
		c.Errorf("the cursor is on %+v, want the heading of %s", c.sessionList.SelectedItem(), group)
	}
}

// The list's heading of harbour, called quay until that is refused.
func TestARefusedRenameLeavesTheListOnTheGroupItWasOf(t *testing.T) {
	for name, meanwhile := range map[string][]tea.KeyPressMsg{"at rest": nil, "its filter opened": {keySlash}} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := contest(t)
				c.byGroup("harbour", "harbour/api", "pier/web")
				c.press(keyG, press('e'))
				c.press(renamingTo("quay")...)
				c.press(keyEsc, keyEsc)
				c.wantHeading("quay")
				c.press(meanwhile...)
				c.elsewhere(addQuay(c.home))
				c.release()
				if meanwhile != nil {
					c.press(keyEsc)
				}
				c.wantHeading("harbour")
				c.press(keyH)
				c.want(project.Group{Name: "harbour", Folders: harbourGroup.Folders, Hidden: true}, theirQuay)
			})
		})
	}
}

// The heading of acme, made here and then refused as another program has made its
// own.
func TestARefusedMakeLeavesTheListOnNoGroupOfItsName(t *testing.T) {
	for name, meanwhile := range map[string][]tea.KeyPressMsg{"at rest": nil, "its filter opened": {keySlash}} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				c := contest(t)
				c.press(before(entering("acme"), keyG, press('n'))...)
				c.press(before(entering("~/quay"), keyEnter)...)
				c.press(keyEsc, keyEsc)
				c.byGroup("acme", "quay/app", "pier/web", "harbour/api")
				c.press(meanwhile...)
				c.elsewhere(func(s *project.Store) error { _, err := s.LinkFolder("acme", c.home+"/pier", "cli"); return err })
				c.release()
				if meanwhile != nil {
					c.press(keyEsc)
				}
				if got := c.sessionList.SelectedItem(); strings.EqualFold(groupOf(got), "acme") && !isSessionItem(got) {
					c.Errorf("the cursor is on %+v", got)
				}
			})
		})
	}
}

// Quit before the refusal is heard of, the shell is told of all of it at once.
func TestARefusedRenameIsToldAsThePickerCloses(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := contest(t)
		c.renameToQuay()
		c.press(keyEsc, keyH, press('d'), press('y'))
		c.elsewhere(addQuay(c.home))
		close(c.store.held)
		var failed []string
		for _, err := range c.SeeThrough(&strings.Builder{}) {
			failed = append(failed, err.Error())
		}
		if want := []string{refusedQuay + ", so this wasn't done either: hiding quay, removing quay"}; !slices.Equal(failed, want) {
			c.Errorf("said %q, want %q", failed, want)
		}
		c.want(harbourGroup, theirQuay)
		for _, answer := range c.parked {
			<-answer
		}
	})
}

// A rename that is stored, the read after it still to come, is its group's still.
func TestARenameStoredIsFollowedWhateverIsReadMeanwhile(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		c := contest(t)
		c.renameToQuay()
		close(c.store.held)
		time.Sleep(time.Second)
		c.reads()
		c.says("Edit group quay ")
		c.says("~/harbour")
		for _, answer := range c.parked {
			c.deliver(<-answer)
		}
		c.press(keyEsc, keyH)
		c.want(project.Group{Name: "quay", Folders: harbourGroup.Folders, Hidden: true})
	})
}
