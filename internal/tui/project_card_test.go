package tui

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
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

// memoryProjects is projects.json in memory, its writes failing with err, and
// each waiting for held first, where there is one.
type memoryProjects struct {
	mu      sync.Mutex
	catalog project.Catalog
	err     error
	held    chan struct{}
	asked   []string
}

func (s *memoryProjects) Load() (project.Catalog, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.catalog
	c.Projects, c.Groups = slices.Clone(c.Projects), slices.Clone(c.Groups)
	return c, nil
}
func (s *memoryProjects) CleanStale() ([]project.Project, error) { return nil, nil }

// lock is a write's hold of the file, until what it returns is called.
func (s *memoryProjects) lock(asked string) func() {
	if s.held != nil {
		<-s.held
	}
	s.mu.Lock()
	s.asked = append(s.asked, asked)
	return s.mu.Unlock
}

// changes are the writes asked of it so far.
func (s *memoryProjects) changes() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.asked)
}

func (s *memoryProjects) at(path string) int {
	return slices.IndexFunc(s.catalog.Projects, func(p project.Project) bool { return p.Path == path })
}

func (s *memoryProjects) Remove(path, _ string) error {
	defer s.lock("remove " + path)()
	if s.err == nil {
		s.catalog = s.catalog.Removed(path)
	}
	return s.err
}

func (s *memoryProjects) Rename(path, name, _ string) error {
	defer s.lock("rename " + path + " " + name)()
	if s.at(path) < 0 {
		return project.ErrProjectNotFound
	}
	if s.err == nil {
		s.catalog.Projects = slices.Clone(s.catalog.Projects)
		s.catalog.Projects[s.at(path)].Name = name
	}
	return s.err
}

func (s *memoryProjects) SetExistingGroup(path, group, _ string) (project.GroupChange, error) {
	defer s.lock("set " + path + " " + group)()
	return s.setGroup(path, group)
}

func (s *memoryProjects) SetNewGroup(path, group, _ string) (project.GroupChange, error) {
	defer s.lock("set " + path + " new " + group)()
	if _, err := s.catalog.FreeGroupName(group, ""); err != nil {
		return project.GroupChange{}, err
	}
	return s.setGroup(path, group)
}

func (s *memoryProjects) setGroup(path, group string) (project.GroupChange, error) {
	if s.err != nil {
		return project.GroupChange{}, s.err
	}
	if s.at(path) < 0 {
		return project.GroupChange{}, project.ErrProjectNotFound
	}
	s.catalog.Projects = slices.Clone(s.catalog.Projects)
	s.catalog.Projects[s.at(path)].Group = group
	if !slices.ContainsFunc(s.catalog.Groups, func(g project.Group) bool { return g.Name == group }) {
		s.catalog.Groups = append(s.catalog.Groups, project.Group{Name: group})
	}
	return project.GroupChange{Changed: true}, nil
}

func (s *memoryProjects) ClearGroup(path, _ string) (project.GroupChange, error) {
	defer s.lock("clear " + path)()
	if s.at(path) < 0 {
		return project.GroupChange{}, project.ErrProjectNotFound
	}
	if s.catalog.Projects[s.at(path)].Group == "" {
		return project.GroupChange{}, project.ErrNoOwnGroup
	}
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
	model, _ = model.Update(m.readProjects())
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

// ticks reports whether cmd is a tick, as a flash's clear is, or the turn of a mark
// that spins.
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

// Its colour alone says how a box stands, as 1.1.5's did: grey at rest, the primary
// accent for the one the keys are for, the attention one while it is typed in. The group
// chosen is told from the others while the keys are elsewhere.
func TestTheProjectCardMarksWhatTheKeysAreForByItsOutlineNeverAFill(t *testing.T) {
	type boxes map[string]func(theme.Theme) theme.Token
	for name, tt := range map[string]struct {
		keys []tea.KeyPressMsg
		// told are the boxes not at rest, by what is in them.
		told  boxes
		label string
	}{
		"the name":             {told: boxes{"relay": accentPrimary, "orchard": textMuted}, label: editLabelName},
		"an alias":             {keys: []tea.KeyPressMsg{keyTab, keyLeft}, told: boxes{"rl": accentPrimary, "orchard": textMuted}, label: editLabelAliases},
		"the slot for another": {keys: []tea.KeyPressMsg{keyTab}, told: boxes{editAddSlot: accentPrimary, "orchard": textMuted}, label: editLabelAliases},
		"the group":            {keys: []tea.KeyPressMsg{keyTab, keyTab}, told: boxes{"orchard": accentPrimary}, label: editLabelGroup},
		"a name typed":         {keys: []tea.KeyPressMsg{keyEnter}, told: boxes{"relay" + cursorBlock: accentAttention, "orchard": textMuted}, label: editLabelName},
	} {
		t.Run(name, func(t *testing.T) {
			aliases := &smAliasEditor{aliases: map[string]string{"rl": "/code/harbour/relay"}}
			m := cardOn(t, &memoryProjects{catalog: groupedCatalog()}, "relay", WithAliasEditor(aliases))
			m, _ = pressKeys(m, tt.keys...)
			view, th := m.viewProjectCard(), m.themeState.active

			drawn := boxesIn(t, view)
			if len(drawn) < len(tt.told)+1 {
				t.Fatalf("found %d boxes in:\n%s", len(drawn), ansi.Strip(view))
			}
			told := map[string]bool{}
			for _, box := range drawn {
				want := tt.told[box.text]
				told[box.text] = want != nil
				if want == nil {
					want = borderInk
				}
				if !strings.Contains(box.edge, tokenFgSeq(t, want(th))) {
					t.Errorf("the outline of %q isn't in %s:\n%q", box.text, want(th).Value, box.edge)
				}
			}
			for text := range tt.told {
				if !told[text] {
					t.Errorf("no box holds %q:\n%s", text, ansi.Strip(view))
				}
			}
			if strings.ContainsAny(ansi.Strip(view), "┏┃") {
				t.Errorf("a box is drawn heavy:\n%s", ansi.Strip(view))
			}
			for _, fill := range []theme.Token{th.BgSelection, th.BgSubtle, th.BgAttention} {
				if strings.Contains(view, tokenBgSeq(t, fill)) {
					t.Error("the card is filled, want outlines alone")
				}
			}
			for _, label := range []string{editLabelName, editLabelAliases, editLabelGroup} {
				accented := strings.Contains(labelSegment(t, view, label), tokenFgSeq(t, th.AccentPrimary))
				if want := label == tt.label; accented != want {
					t.Errorf("%s accented: %v, want %v", label, accented, want)
				}
			}
		})
	}
}

// Without colour a mark in the box says what its outline does with it, and the cursor
// marks one typed in, no box coming to a different size.
func TestABoxIsToldFromOneAtRestWithoutColour(t *testing.T) {
	for name, tt := range map[string]struct {
		keys []tea.KeyPressMsg
		says []string
	}{
		"the name":             {says: []string{"│▌relay ", "│ rl │", "│●orchard │", "│ harbour │"}},
		"an alias":             {keys: []tea.KeyPressMsg{keyTab, keyLeft}, says: []string{"│ relay ", "│▌rl │", "│●orchard │"}},
		"the slot for another": {keys: []tea.KeyPressMsg{keyTab}, says: []string{"│ rl │ │▌+ add │", "│●orchard │"}},
		"the group":            {keys: []tea.KeyPressMsg{keyTab, keyTab}, says: []string{"│ relay ", "│▌orchard │", "│ harbour │"}},
		"a name typed":         {keys: []tea.KeyPressMsg{keyEnter}, says: []string{"│ relay█ ", "│●orchard │"}},
	} {
		t.Run(name, func(t *testing.T) {
			aliases := &smAliasEditor{aliases: map[string]string{"rl": "/code/harbour/relay"}}
			m := cardOn(t, &memoryProjects{catalog: groupedCatalog()}, "relay", WithAliasEditor(aliases))
			m, _ = pressKeys(m, tt.keys...)
			coloured := ansi.Strip(m.viewProjectCard())
			m.colourless = true
			view := ansi.Strip(m.viewProjectCard())
			for _, want := range tt.says {
				if !strings.Contains(view, want) {
					t.Errorf("without colour the card doesn't show %q:\n%s", want, view)
				}
			}
			if unmarked := strings.NewReplacer("│▌", "│ ", "│●", "│ ").Replace(view); unmarked != coloured {
				t.Errorf("without colour the card is:\n%s\nwant but for its marks:\n%s", view, coloured)
			}
		})
	}
}

// 1.1.5's tokens: what is in a box is plain text.primary however it stands, and a title
// is text.primary in bold, what it is of in text.muted.
func TestTheProjectCardsTextIsInTheTokensItHad(t *testing.T) {
	aliases := &smAliasEditor{aliases: map[string]string{"rl": "/code/harbour/relay"}}
	m := cardOn(t, &memoryProjects{catalog: groupedCatalog()}, "relay", WithAliasEditor(aliases))
	th, view := m.themeState.active, m.viewProjectCard()
	for _, want := range []string{
		headerStyle(th.TextPrimary, th, false).Render("relay"),
		headerStyle(th.TextPrimary, th, false).Render("rl"),
		headerStyle(th.TextPrimary, th, false).Render("harbour"),
		headerStyle(th.TextPrimary, th, false).Render("orchard"),
		headerStyle(th.TextPrimary, th, false).Bold(true).Render(projectCardTitle) + headerStyle(th.TextMuted, th, false).Render("relay"),
	} {
		if !strings.Contains(view, want) {
			t.Errorf("the card doesn't hold %q:\n%s", want, ansi.Strip(view))
		}
	}
	if m, _ = pressKeys(m, keyEnter); !strings.Contains(m.viewProjectCard(), headerStyle(th.TextPrimary, th, false).Render("relay")+headerStyle(th.AccentAttention, th, false).Bold(true).Render(cursorBlock)) {
		t.Errorf("its name typed is not plain text.primary:\n%q", m.viewProjectCard())
	}
}

// drawnBox is a box in a card: what it holds, and the escape its left edge is drawn under.
type drawnBox struct{ text, edge string }

// boxesIn are the boxes in view, a card, whose own edges aren't among them.
func boxesIn(t *testing.T, view string) []drawnBox {
	t.Helper()
	var found []drawnBox
	for line := range strings.SplitSeq(view, "\n") {
		parts := strings.Split(line, "│")
		for i := 1; i+2 < len(parts)-1; i += 2 {
			at := strings.LastIndex(parts[i], "\x1b[")
			found = append(found, drawnBox{text: strings.TrimSpace(ansi.Strip(parts[i+1])), edge: parts[i][at:]})
		}
	}
	return found
}

// toldBoxes is the text in each box of m's card that isn't at rest, in order.
func toldBoxes(m Model) []string {
	m.colourless = true
	var told []string
	for line := range strings.SplitSeq(drawn(m), "\n") {
		for part := range strings.SplitSeq(line, "│") {
			text, marked := strings.CutPrefix(part, boxFocusedMark)
			if chosen, is := strings.CutPrefix(text, boxChosenMark); is {
				text, marked = chosen, true
			}
			if marked || strings.Contains(part, cursorBlock) {
				told = append(told, strings.TrimSpace(text))
			}
		}
	}
	return told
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
		"a new one, named":                       {project: "relay", keys: then(keyRight, keyRight, keyEnter, press('f'), press('x'), keyEnter), asked: []string{"set " + relay + " new fx"}, hint: "Its folder would make it harbour."},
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
	store := &memoryProjects{catalog: groupedCatalog(), held: make(chan struct{})}
	m := cardOn(t, store, "relay")
	m, first := pressKeys(m, keyTab, keyTab, keyLeft, keyEnter)
	m, second := pressKeys(m, keyRight, keyRight, keyEnter)
	if got := m.editedGroup(); got != (groupChoice{name: "personal", own: true}) {
		t.Errorf("the card has %+v while they are stored, want personal", got)
	}
	close(store.held)
	m = settledAll(t, m, second, first)
	if want := []string{"set /code/harbour/relay harbour", "set /code/harbour/relay personal"}; !slices.Equal(store.asked, want) {
		t.Errorf("stored %q, want %q", store.asked, want)
	}
	if got := m.editedGroup(); got != (groupChoice{name: "personal", own: true}) || len(m.saves) != 0 {
		t.Errorf("the card has %+v with %d saves to come, want personal and none", got, len(m.saves))
	}
}

func TestAGroupThatCouldntBeStoredSaysWhyAndGoesBack(t *testing.T) {
	store := &memoryProjects{catalog: groupedCatalog(), err: errDisk}
	m := cardOn(t, store, "relay")

	m, cmd := pressKeys(m, keyTab, keyTab, keyLeft, keyEnter)
	m = settledAll(t, m, cmd)
	if !strings.Contains(drawn(m), errDisk.Error()) || m.editedGroup().name != "orchard" {
		t.Errorf("the card has group %q, want orchard kept, and why:\n%s", m.editedGroup().name, drawn(m))
	}

	m, cmd = pressKeys(m, keyLeft, keyEsc)
	m = settledAll(t, m, cmd)
	if m.modal != modalNone || !strings.HasSuffix(bandText(m), errDisk.Error()) {
		t.Errorf("with the card closed the list says %q, want why", bandText(m))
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
		if want := "couldn't remove project relay: disk full"; bandText(m) != "⚠ "+want || len(m.catalog.Projects) != 3 {
			t.Errorf("the band says %q over %d projects, want %q over all 3", bandText(m), len(m.catalog.Projects), want)
		}
	})
}

func TestAGroupIsStoredOnlyWhereOneWasChosenInTheCard(t *testing.T) {
	const api = "/code/harbour/api"
	linked := func(c *project.Catalog) { c.Groups[2].Folders, c.Groups[0].Folders = c.Groups[0].Folders, nil }
	set := func(group string) func(*project.Catalog) {
		return func(c *project.Catalog) { c.Projects[1].Group = group }
	}
	for name, tt := range map[string]struct {
		before, meanwhile func(*project.Catalog)
		keys              []tea.KeyPressMsg
		asked             []string
	}{
		"its folder put elsewhere meanwhile":          {meanwhile: linked, keys: []tea.KeyPressMsg{keyEsc}},
		"set elsewhere meanwhile":                     {meanwhile: set("orchard"), keys: []tea.KeyPressMsg{keyEsc}},
		"cleared elsewhere meanwhile":                 {before: set("orchard"), meanwhile: set(""), keys: []tea.KeyPressMsg{keyTab, keyTab, keyEsc}},
		"back to its folder's":                        {keys: []tea.KeyPressMsg{keyTab, keyTab, keyRight, keyLeft, keyEsc}},
		"back to its own":                             {before: set("harbour"), keys: []tea.KeyPressMsg{keyTab, keyTab, keyRight, keyLeft, keyEsc}},
		"back to none":                                {before: func(c *project.Catalog) { c.Groups[0].Folders = nil }, keys: []tea.KeyPressMsg{keyTab, keyTab, keyRight, keyRight, keyLeft, keyLeft, keyEsc}},
		"chosen here, though set elsewhere meanwhile": {meanwhile: set("orchard"), keys: []tea.KeyPressMsg{keyTab, keyTab, keyRight, keyEsc}, asked: []string{"set " + api + " personal"}},
	} {
		t.Run(name, func(t *testing.T) {
			store := &memoryProjects{catalog: groupedCatalog()}
			if tt.before != nil {
				tt.before(&store.catalog)
			}
			m := cardOn(t, store, "api")
			if tt.meanwhile != nil {
				tt.meanwhile(&store.catalog)
				updated, _ := m.Update(m.readProjects())
				m = updated.(Model)
			}
			var saves []tea.Cmd
			for _, key := range tt.keys {
				var cmd tea.Cmd
				m, cmd = pressKeys(m, key)
				saves = append(saves, cmd)
			}
			m = settledAll(t, m, saves...)
			if !slices.Equal(store.asked, tt.asked) || m.flashText != "" {
				t.Errorf("the store was asked %q, flashing %q; want %q and nothing", store.asked, m.flashText, tt.asked)
			}
		})
	}
}

func TestAFoldersKeyFoundWithTheCardOpenStoresNothing(t *testing.T) {
	store := &memoryProjects{catalog: groupedCatalog()}
	m := cardOn(t, store, "api")
	updated, _ := m.Update(dirKeysMsg{answers{said: map[string]string{"/code/harbour/api": "/disk/api"}}})
	m, cmd := pressKeys(updated.(Model), keyEsc)
	m = settledAll(t, m, cmd)
	if len(store.asked) != 0 || m.flashText != "" {
		t.Errorf("the store was asked %q, flashing %q; want nothing", store.asked, m.flashText)
	}
}

func TestARenamedProjectGoesByItsNewNameAtOnce(t *testing.T) {
	store := &memoryProjects{catalog: groupedCatalog()}
	m := cardOn(t, store, "api", WithHome("/code"))
	m, save := pressKeys(m, keyEnter, press('2'), keyEnter)
	if !strings.Contains(drawn(m), "Edit project api2") {
		t.Errorf("the title isn't api2:\n%s", drawn(m))
	}
	m, _ = pressKeys(m, press('d'))
	if view := drawn(m); !strings.Contains(view, " api2 ") || !strings.Contains(view, " ~/harbour/api ") {
		t.Errorf("the prompt doesn't name api2 at ~/harbour/api:\n%s", view)
	}
	m = settledAll(t, m, save)
	store.err = errDisk
	m, cmd := pressKeys(m, press('y'))
	if m = settledAll(t, m, cmd); !strings.Contains(bandText(m), "api2") {
		t.Errorf("the band says %q, want api2 named", bandText(m))
	}
}

func TestRenamingAProjectNoLongerStoredSaysSoAndKeepsItsName(t *testing.T) {
	store := &memoryProjects{catalog: groupedCatalog()}
	m := cardOn(t, store, "api")
	store.catalog.Projects = store.catalog.Projects[:1]
	m, save := pressKeys(m, keyEnter, press('2'), keyEnter)
	m = settledAll(t, m, save)
	if view := drawn(m); !strings.Contains(view, "couldn't rename api: project not found") || !strings.Contains(view, "Edit project api ") {
		t.Errorf("the card doesn't say api is gone, under its own name:\n%s", view)
	}
}

func TestAnAliasThatNamesAnotherFolderNowIsKept(t *testing.T) {
	aliases := &smAliasEditor{aliases: map[string]string{"a": "/code/harbour/api", "b": "~/harbour/api", "c": "/code/loom"}}
	m := cardOn(t, &memoryProjects{catalog: groupedCatalog()}, "api", WithAliasEditor(aliases), WithHome("/code"))
	if !slices.Equal(m.edit.aliases.values, []string{"a", "b"}) {
		t.Fatalf("the aliases are %q, want a, and b, written by hand from home", m.edit.aliases.values)
	}
	aliases.aliases["a"] = "/code/loom"
	m, _ = pressKeys(m, keyTab, keyLeft, keyLeft, press('x'))
	if view := drawn(m); aliases.aliases["a"] != "/code/loom" || !strings.Contains(view, "alias a names ~/loom now, so it was kept") {
		t.Errorf("a names %q:\n%s", aliases.aliases["a"], view)
	}
	m, _ = pressKeys(m, press('x'))
	if _, there := aliases.aliases["b"]; there || len(m.edit.aliases.values) != 0 {
		t.Errorf("the aliases are %v and the card has %q, want b gone", aliases.aliases, m.edit.aliases.values)
	}
}

// change makes a change to the groups, as the catalog has it.
func (s *memoryProjects) change(asked string, made func(project.Catalog) project.Catalog) error {
	defer s.lock(asked)()
	if s.err == nil {
		s.catalog = made(s.catalog)
	}
	return s.err
}

func (s *memoryProjects) HideGroup(group string, hidden bool, _ string) error {
	asked := "show "
	if hidden {
		asked = "hide "
	}
	return s.change(asked+group, func(c project.Catalog) project.Catalog { return c.GroupHidden(group, hidden) })
}

func (s *memoryProjects) ShowEveryGroup(string) error {
	return s.change("show every group", project.Catalog.EveryGroupShown)
}

func (s *memoryProjects) AddGroup(name, _ string) error {
	return s.change("add "+name, func(c project.Catalog) project.Catalog { return c.GroupAdded(name) })
}

func (s *memoryProjects) RenameGroup(group, to, _ string) (project.GroupChange, error) {
	return project.GroupChange{}, s.change("call "+group+" "+to, func(c project.Catalog) project.Catalog { return c.GroupRenamed(group, to) })
}

func (s *memoryProjects) DeleteGroup(group, _ string) (project.GroupChange, error) {
	return project.GroupChange{}, s.change("delete "+group, func(c project.Catalog) project.Catalog { return c.GroupDeleted(group) })
}

func (s *memoryProjects) ReplaceFolder(was, folder, from, group, _ string) (bool, error) {
	return true, s.change("put "+folder+" from ["+from+"] in place of "+was+" in "+group, func(c project.Catalog) project.Catalog {
		return c.FolderReplaced(was, folder, from, group, project.SpelledDirKey)
	})
}

func (s *memoryProjects) MoveFolder(folder, from, to, _ string) (bool, error) {
	moved := false
	err := s.change("move "+folder+" from ["+from+"] to ["+to+"]", func(c project.Catalog) project.Catalog {
		after := c.FolderMoved(folder, from, to, project.SpelledDirKey)
		moved = !reflect.DeepEqual(after, c)
		return after
	})
	return moved, err
}
