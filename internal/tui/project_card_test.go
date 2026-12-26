package tui

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/theme"
)

// groupedCatalog has harbour linked to /code/harbour, orchard to /code/orchard,
// and personal, hidden, to nothing. relay is set in orchard from harbour's folder.
func groupedCatalog() project.Catalog {
	return project.Catalog{
		Projects: []project.Project{
			{Path: "/code/harbour/relay", Name: "relay", Group: "orchard"},
			{Path: "/code/harbour/api", Name: "api"},
			{Path: "/code/loom", Name: "loom"},
		},
		Groups: []project.Group{
			{Name: "harbour", Folders: []string{"/code/harbour"}},
			{Name: "orchard", Folders: []string{"/code/orchard"}},
			{Name: "personal", Hidden: true},
		},
	}
}

// memoryProjects is projects.json in memory, its writes failing with err.
type memoryProjects struct {
	catalog project.Catalog
	err     error
	asked   []string
}

func (s *memoryProjects) Load() (project.Catalog, error) {
	c := s.catalog
	c.Projects, c.Groups = slices.Clone(c.Projects), slices.Clone(c.Groups)
	return c, nil
}
func (s *memoryProjects) CleanStale() ([]project.Project, error) { return nil, nil }

func (s *memoryProjects) at(path string) int {
	return slices.IndexFunc(s.catalog.Projects, func(p project.Project) bool { return p.Path == path })
}

func (s *memoryProjects) Remove(path, _ string) error {
	s.asked = append(s.asked, "remove "+path)
	if s.err == nil {
		s.catalog.Projects = slices.Delete(slices.Clone(s.catalog.Projects), s.at(path), s.at(path)+1)
	}
	return s.err
}

func (s *memoryProjects) Rename(path, name, _ string) error {
	s.asked = append(s.asked, "rename "+path+" "+name)
	if s.err == nil {
		s.catalog.Projects[s.at(path)].Name = name
	}
	return s.err
}

func (s *memoryProjects) SetGroup(path, group, _ string) (project.GroupChange, error) {
	s.asked = append(s.asked, "set "+path+" "+group)
	if s.err != nil {
		return project.GroupChange{}, s.err
	}
	s.catalog.Projects = slices.Clone(s.catalog.Projects)
	s.catalog.Projects[s.at(path)].Group = group
	if !slices.ContainsFunc(s.catalog.Groups, func(g project.Group) bool { return g.Name == group }) {
		s.catalog.Groups = append(s.catalog.Groups, project.Group{Name: group})
	}
	return project.GroupChange{Changed: true}, nil
}

func (s *memoryProjects) ClearGroup(path, _ string) (project.GroupChange, error) {
	s.asked = append(s.asked, "clear "+path)
	if s.err == nil {
		s.catalog.Projects = slices.Clone(s.catalog.Projects)
		s.catalog.Projects[s.at(path)].Group = ""
	}
	return project.GroupChange{}, s.err
}

// cardOn is the list with the card of the project called name open over it.
func cardOn(t *testing.T, store *memoryProjects, name string, opts ...Option) Model {
	t.Helper()
	opts = append([]Option{
		WithProjectStore(store), WithProjectEditor(store), WithAliasEditor(&smAliasEditor{}),
		WithDirKey(func(dir string) string { return dir }), WithFolderReader(&fakeFolders{}),
	}, opts...)
	m := resizedTo(t, New(fakeLister{}, opts...), 108, 44)
	at := slices.IndexFunc(store.catalog.Projects, func(p project.Project) bool { return p.Name == name })
	var model tea.Model = m
	model, _ = model.Update(SessionsMsg{Sessions: []Session{{Name: "s1", Dir: store.catalog.Projects[at].Path}}})
	model, _ = model.Update(m.readProjects(nil))
	m, _ = pressKeys(model.(Model), press('e'))
	if m.modal != modalEditProject || m.edit.project.Name != name {
		t.Fatalf("e opened modal %v on %q, want %s's card", m.modal, m.edit.project.Name, name)
	}
	return m
}

// settledAll runs cmds and all they lead to, but for a flash's clear.
func settledAll(t *testing.T, m Model, cmds ...tea.Cmd) Model {
	t.Helper()
	return settledBut(t, m, nil, cmds...)
}

// settledBut is settledAll, leaving those that say on held that they never answer.
func settledBut(t *testing.T, m Model, held <-chan struct{}, cmds ...tea.Cmd) Model {
	t.Helper()
	for len(cmds) > 0 {
		cmd := cmds[0]
		cmds = cmds[1:]
		if cmd == nil || quits(cmd) || ticks(cmd) {
			continue
		}
		answer := make(chan tea.Msg, 1)
		go func() { answer <- cmd() }()
		var msg tea.Msg
		select {
		case msg = <-answer:
		case <-held:
			continue
		case <-time.After(30 * time.Second):
			t.Fatal("a command never answered")
		}
		if batch, ok := msg.(tea.BatchMsg); ok {
			cmds = append(cmds, batch...)
			continue
		}
		updated, next := m.Update(msg)
		m = updated.(Model)
		cmds = append(cmds, next)
	}
	return m
}

// ticks reports whether cmd is a tick, as a flash's clear is.
func ticks(cmd tea.Cmd) bool {
	return reflect.ValueOf(cmd).Pointer() == reflect.ValueOf(tea.Tick(0, nil)).Pointer()
}

// labelSegment is content's first line that says label.
func labelSegment(t *testing.T, content, label string) string {
	t.Helper()
	for line := range strings.SplitSeq(content, "\n") {
		if strings.Contains(ansi.Strip(line), label) {
			return line
		}
	}
	t.Fatalf("label %q not found in content:\n%s", label, content)
	return ""
}

func TestTheProjectCardMarksWhatTheKeysAreForByItsOutlineNeverAFill(t *testing.T) {
	heavy := string(lipgloss.ThickBorder().TopLeft[0:]) // ┏
	for name, tt := range map[string]struct {
		keys []tea.KeyPressMsg
		// boxes are what stands in a heavy box, in order.
		boxes []string
		label string
	}{
		"the name":             {boxes: []string{"relay", "orchard"}, label: editLabelName},
		"an alias":             {keys: []tea.KeyPressMsg{keyTab, keyLeft}, boxes: []string{"rl", "orchard"}, label: editLabelAliases},
		"the slot for another": {keys: []tea.KeyPressMsg{keyTab}, boxes: []string{editAddSlot, "orchard"}, label: editLabelAliases},
		"the group":            {keys: []tea.KeyPressMsg{keyTab, keyTab}, boxes: []string{"orchard"}, label: editLabelGroup},
		"a name typed":         {keys: []tea.KeyPressMsg{keyEnter}, boxes: []string{"relay" + cursorBlock, "orchard"}, label: editLabelName},
	} {
		t.Run(name, func(t *testing.T) {
			for _, colourless := range []bool{false, true} {
				aliases := &smAliasEditor{aliases: map[string]string{"rl": "/code/harbour/relay"}}
				m := cardOn(t, &memoryProjects{catalog: groupedCatalog()}, "relay", WithAliasEditor(aliases), WithColourless(colourless))
				m, _ = pressKeys(m, tt.keys...)
				view := m.viewProjectCard()

				if got := heavyBoxes(ansi.Strip(view)); !slices.Equal(got, tt.boxes) {
					t.Errorf("colourless %v: heavy boxes round %q, want %q:\n%s", colourless, got, tt.boxes, ansi.Strip(view))
				}
				if colourless {
					continue
				}
				th := m.themeState.active
				for _, fill := range []theme.Token{th.BgSelection, th.BgSubtle, th.BgAttention} {
					if strings.Contains(view, tokenBgSeq(t, fill)) {
						t.Errorf("the card is filled, want outlines alone (%s)", heavy)
					}
				}
				for _, label := range []string{editLabelName, editLabelAliases, editLabelGroup} {
					accented := strings.Contains(labelSegment(t, view, label), tokenFgSeq(t, th.AccentPrimary))
					if want := label == tt.label; accented != want {
						t.Errorf("%s accented: %v, want %v", label, accented, want)
					}
				}
			}
		})
	}
}

// heavyBoxes is the text in each box drawn heavy.
func heavyBoxes(view string) []string {
	var found []string
	for line := range strings.SplitSeq(view, "\n") {
		parts := strings.Split(line, "┃")
		for i := 1; i < len(parts); i += 2 {
			found = append(found, strings.TrimSpace(parts[i]))
		}
	}
	return found
}

func TestTheProjectCardSaysItIsBeingTypedInOnlyWhileItIs(t *testing.T) {
	m := cardOn(t, &memoryProjects{catalog: groupedCatalog()}, "relay")
	for _, step := range []struct {
		key  tea.KeyPressMsg
		want bool
	}{{keyTab, false}, {keyEnter, true}, {press('q'), true}, {keyEsc, false}} {
		m, _ = pressKeys(m, step.key)
		if got := strings.Contains(drawn(m), editModeIndicator); got != step.want {
			t.Errorf("after %s the badge shows: %v, want %v", step.key, got, step.want)
		}
	}
}

func TestTheProjectCardFitsWhateverItHolds(t *testing.T) {
	long := strings.Repeat("observatory-", 9)
	catalog := groupedCatalog()
	catalog.Projects[0].Name = long
	for range 12 {
		catalog.Groups = append(catalog.Groups, project.Group{Name: strings.Repeat("g", len(catalog.Groups)+4)})
	}
	aliases := map[string]string{long: "/code/harbour/relay"}
	for _, name := range []string{"one", "two", "three", "four", "five", "six", "seven", "eight", "nine"} {
		aliases[name] = "/code/harbour/relay"
	}
	for _, width := range []int{40, 50, 73, 108} {
		m := cardOn(t, &memoryProjects{catalog: catalog}, long, WithAliasEditor(&smAliasEditor{aliases: aliases}))
		m = resizedTo(t, m, width, 44)
		for range 3 {
			for i, line := range strings.Split(drawn(m), "\n") {
				if w := ansi.StringWidth(line); w > width {
					t.Fatalf("at %d cells row %d is %d wide:\n%s", width, i, w, drawn(m))
				}
			}
			if problem := borderProblem(drawn(m), 44); problem != "" {
				t.Errorf("at %d cells %s:\n%s", width, problem, drawn(m))
			}
			m, _ = pressKeys(m, keyTab)
		}
	}
}

func TestAKeyTypedInTheProjectCardGoesToItsField(t *testing.T) {
	m := cardOn(t, &memoryProjects{catalog: groupedCatalog()}, "relay")
	m, _ = pressKeys(m, keyTab, keyEnter)
	for _, r := range "zkqnx/?defg" {
		m, _ = pressKeys(m, press(r))
	}
	updated, _ := m.Update(tea.PasteMsg{Content: "sm"})
	m = updated.(Model)
	if got := m.edit.typing.input.Value(); got != "zkqnx/?defgsm" || m.modal != modalEditProject {
		t.Errorf("the field holds %q under modal %v, want every key and the paste in it", got, m.modal)
	}
}

func TestTheGroupFieldStoresWhatIsChosen(t *testing.T) {
	const relay, api, loom = "/code/harbour/relay", "/code/harbour/api", "/code/loom"
	group := []tea.KeyPressMsg{keyTab, keyTab}
	then := func(keys ...tea.KeyPressMsg) []tea.KeyPressMsg { return slices.Concat(group, keys) }
	for name, tt := range map[string]struct {
		project string
		keys    []tea.KeyPressMsg
		asked   []string
		hint    string
	}{
		"left as it was, nothing":                {project: "relay", keys: then(keyTab), hint: "Its folder would make it harbour."},
		"passed over, once the field is left":    {project: "relay", keys: then(keyRight, keyTab), asked: []string{"set " + relay + " personal"}, hint: "Its folder would make it harbour."},
		"as the card closes":                     {project: "relay", keys: then(keyLeft, keyEsc), asked: []string{"set " + relay + " harbour"}},
		"on enter, the field kept":               {project: "loom", keys: then(keyRight, keyEnter), asked: []string{"set " + loom + " harbour"}, hint: "Its folder is in no group."},
		"its folder's, by f":                     {project: "relay", keys: then(press('f')), asked: []string{"clear " + relay}, hint: "From its folder."},
		"its folder's, by f, which it is in":     {project: "api", keys: then(press('f')), hint: "From its folder."},
		"no more than one is stored for a walk":  {project: "api", keys: then(keyRight, keyRight, keyLeft, keyEnter), asked: []string{"set " + api + " orchard"}, hint: "Its folder would make it harbour."},
		"nothing by reaching the slot for a new": {project: "relay", keys: then(keyRight, keyRight, keyTab), hint: "Its folder would make it harbour."},
		"a new one, named":                       {project: "relay", keys: then(keyRight, keyRight, keyEnter, press('f'), press('x'), keyEnter), asked: []string{"set " + relay + " fx"}, hint: "Its folder would make it harbour."},
		"a new one, given up":                    {project: "relay", keys: then(keyRight, keyRight, keyEnter, press('f'), keyEsc, keyEsc)},
	} {
		t.Run(name, func(t *testing.T) {
			store := &memoryProjects{catalog: groupedCatalog()}
			m := cardOn(t, store, tt.project)
			for _, key := range tt.keys {
				var cmd tea.Cmd
				m, cmd = pressKeys(m, key)
				m = settledAll(t, m, cmd)
			}
			if !slices.Equal(store.asked, tt.asked) {
				t.Errorf("the store was asked %q, want %q", store.asked, tt.asked)
			}
			if m.modal == modalEditProject && !strings.Contains(drawn(m), tt.hint) {
				t.Errorf("the card doesn't say %q:\n%s", tt.hint, drawn(m))
			}
		})
	}
}

// The group is stored off the update loop, one save at a time, so the last chosen
// is the one kept however slow the disk.
func TestAGroupChosenWhileOneIsBeingStoredIsStoredAfterIt(t *testing.T) {
	store := &memoryProjects{catalog: groupedCatalog()}
	m := cardOn(t, store, "relay")
	m, first := pressKeys(m, keyTab, keyTab, keyLeft, keyEnter)
	m, second := pressKeys(m, keyRight, keyRight, keyEnter)
	if first == nil || second != nil {
		t.Fatalf("first save asked for: %v, second meanwhile: %v; want the second to wait", first != nil, second != nil)
	}
	m = settledAll(t, m, first)
	if want := []string{"set /code/harbour/relay harbour", "set /code/harbour/relay personal"}; !slices.Equal(store.asked, want) {
		t.Errorf("stored %q, want %q", store.asked, want)
	}
	if m.edit.group != (groupChoice{name: "personal", own: true}) || len(m.groupSaves) != 0 {
		t.Errorf("the card has %+v with %d saves to come, want personal and none", m.edit.group, len(m.groupSaves))
	}
}

func TestAGroupThatCouldntBeStoredSaysWhyAndGoesBack(t *testing.T) {
	store := &memoryProjects{catalog: groupedCatalog(), err: errDisk}
	m := cardOn(t, store, "relay")

	m, cmd := pressKeys(m, keyTab, keyTab, keyLeft, keyEnter)
	m = settledAll(t, m, cmd)
	if !strings.Contains(drawn(m), errDisk.Error()) || m.edit.group.name != "orchard" {
		t.Errorf("the card has group %q, want orchard kept, and why:\n%s", m.edit.group.name, drawn(m))
	}

	m, cmd = pressKeys(m, keyLeft, keyEsc)
	m = settledAll(t, m, cmd)
	if m.modal != modalNone || m.flashText != errDisk.Error() {
		t.Errorf("with the card closed the list flashes %q, want why", m.flashText)
	}
}

func TestAProjectIsRemovedOnlyFromItsPrompt(t *testing.T) {
	open := func(t *testing.T, err error) (*memoryProjects, Model) {
		store := &memoryProjects{catalog: groupedCatalog(), err: err}
		m := cardOn(t, store, "relay")
		m, cmd := pressKeys(m, press('d'))
		if cmd != nil || m.modal != modalRemove || !strings.Contains(drawn(m), "Remove project?") {
			t.Fatalf("d opened modal %v, want the prompt:\n%s", m.modal, drawn(m))
		}
		return store, m
	}

	t.Run("esc goes back to the card", func(t *testing.T) {
		store, m := open(t, nil)
		m, _ = pressKeys(m, press('n'), keyEnter, keyEsc)
		if m.modal != modalEditProject || m.edit.project.Name != "relay" || len(store.asked) != 0 {
			t.Errorf("modal %v on %q, store asked %q; want relay's card and nothing asked", m.modal, m.edit.project.Name, store.asked)
		}
	})

	t.Run("y removes it, its sessions and its group's folders left", func(t *testing.T) {
		store, m := open(t, nil)
		m, cmd := pressKeys(m, press('y'))
		m = settledAll(t, m, cmd)
		if m.modal != modalNone || !slices.Equal(store.asked, []string{"remove /code/harbour/relay"}) {
			t.Errorf("modal %v, store asked %q; want the list, and the project alone removed", m.modal, store.asked)
		}
		rows := sessionsAmong(m.sessionList.VisibleItems())
		if len(rows) != 1 || rows[0].Place != (Place{Group: "harbour", Project: "relay"}) {
			t.Errorf("the list has %+v, want the session still, by its folder", rows)
		}
		if got := store.catalog.Groups[0].Folders; !slices.Equal(got, []string{"/code/harbour"}) {
			t.Errorf("harbour is linked to %q, want its folder still", got)
		}
	})

	t.Run("one that couldn't be is said, and kept", func(t *testing.T) {
		_, m := open(t, errors.New("disk full"))
		m, cmd := pressKeys(m, press('y'))
		m = settledAll(t, m, cmd)
		if want := "couldn't remove project relay: disk full"; m.flashText != want || len(m.catalog.Projects) != 3 {
			t.Errorf("flash %q over %d projects, want %q over all 3", m.flashText, len(m.catalog.Projects), want)
		}
	})
}
