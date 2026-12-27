package tui

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
)

// fakeFolders is a disk holding there, each folder and all over it, and what has
// been read of it. A read at or under stuck says so on held, and answers only once
// free is closed.
type fakeFolders struct {
	there      []string
	stuck      string
	held, free chan struct{}
	looked     chan string
}

func (f *fakeFolders) note(path string) {
	if f.looked != nil {
		f.looked <- path
	}
	if f.stuck != "" && (path == f.stuck || strings.HasPrefix(path, f.stuck+"/")) {
		f.held <- struct{}{}
		<-f.free
	}
}

func (f *fakeFolders) Look(path string) FolderLook {
	f.note(path)
	if slices.ContainsFunc(f.there, func(dir string) bool { return dir == path || strings.HasPrefix(dir, path+"/") }) || path == "/" {
		return FolderThere
	}
	return FolderGone
}

func (f *fakeFolders) Folders(dir string) []string {
	f.note(listing(dir))
	var folders []string
	for _, there := range f.there {
		rest, under := strings.CutPrefix(there, strings.TrimSuffix(dir, "/")+"/")
		if name, _, _ := strings.Cut(rest, "/"); under && !slices.Contains(folders, filepath.Join(dir, name)) {
			folders = append(folders, filepath.Join(dir, name))
		}
	}
	return folders
}

const cardHome = "/home/user"

func cardProjects() project.Catalog {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	return project.Catalog{
		Projects: []project.Project{
			{Path: "/home/user/code/harbour/api", Name: "api", LastUsed: now.Add(-3 * time.Minute)},
			{Path: "/home/user/code/harbour/web", Name: "web", LastUsed: now.Add(-time.Hour)},
			{Path: "/home/user/code/loom", Name: "loom", LastUsed: now.Add(-24 * time.Hour)},
			{Path: "/home/user/code/lumen", Name: "candle", Group: "lumen", LastUsed: now.Add(-48 * time.Hour)},
		},
		Groups: []project.Group{
			{Name: "harbour", Folders: []string{"/home/user/code/harbour"}},
			{Name: "lumen", Hidden: true},
		},
	}
}

type cardStage struct {
	store   *memoryProjects
	folders *fakeFolders
	aliases *smAliasEditor
	creator SessionCreator
	now     *time.Time
}

func newCardStage() cardStage {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	return cardStage{
		store: &memoryProjects{catalog: cardProjects()},
		folders: &fakeFolders{there: []string{
			"/home/user/code/harbour/api", "/home/user/code/harbour/web", "/home/user/code/loom",
			"/home/user/code/lumen", "/home/user/code/tessera", "/home/user/downloads", "/home/user/.config",
		}},
		aliases: &smAliasEditor{aliases: map[string]string{"dl": "/home/user/downloads", "weave": "/home/user/code/loom", "old": "/home/user/gone"}},
		creator: &recordingCreator{},
		now:     &now,
	}
}

func (s cardStage) deps() Deps {
	return Deps{
		Lister: fakeLister{}, Creator: s.creator, ProjectStore: s.store, ProjectEditor: s.store, GroupEditor: s.store, AliasEditor: s.aliases,
		InitialMode: prefs.ModeByState, Folders: s.folders, DirKey: func(dir string) string { return dir }, Home: cardHome, CWD: "/home/user/code/tessera",
	}
}

// model is the picker deps builds, sized, with a clock that stands still.
func (s cardStage) model(t *testing.T, deps Deps) Model {
	t.Helper()
	m := Build(deps)
	WithClock(func() time.Time { return *s.now })(&m)
	m.wheel.startLost()
	return resizedTo(t, m, 108, 44)
}

// open is the picker with its list read, the card opened by n, and all it asked
// of the disk answered.
func (s cardStage) open(t *testing.T) Model {
	t.Helper()
	m := s.model(t, s.deps())
	m = ingestLanding(t, m, nil, nil)
	updated, cmd := m.Update(m.readProjects())
	m = settledAll(t, updated.(Model), cmd)
	m, cmd = pressKeys(m, press('n'))
	if m.modal != modalNewSession {
		t.Fatalf("n opened modal %v, want the new-session card", m.modal)
	}
	return settledAll(t, m, cmd)
}

// later has the clock past any rest.
func (s cardStage) later() { *s.now = s.now.Add(time.Second) }

// typeInCard types text into the card, all it asks of the disk answered after each
// letter.
func typeInCard(t *testing.T, m Model, text string) Model {
	t.Helper()
	for _, r := range text {
		var cmd tea.Cmd
		m, cmd = pressKeys(m, press(r))
		m = settledAll(t, m, cmd)
	}
	return m
}

func startNames(m Model) []string {
	var names []string
	for _, f := range m.workOutOffered().folders {
		names = append(names, m.told(f).name)
	}
	return names
}

func startDirs(m Model) []string {
	var dirs []string
	for _, f := range m.workOutOffered().folders {
		dirs = append(dirs, strings.TrimPrefix(f.dir, cardHome+"/"))
	}
	return dirs
}

func TestTheNewSessionCardListsTheFolderPortalIsRunFromThenTheProjectsByLastUse(t *testing.T) {
	s := newCardStage()
	m := s.open(t)
	if got, want := startNames(m), []string{"tessera", "api", "web", "loom"}; !slices.Equal(got, want) {
		t.Errorf("the card lists %q, want %q, the hidden group's left out", got, want)
	}
	for _, row := range []string{"tessera ~/code/tessera you're here", "api harbour ~/code/harbour/api 3m", "loom ~/code/loom 1d"} {
		if !strings.Contains(strings.Join(strings.Fields(drawn(m)), " "), row) {
			t.Errorf("the card lacks the row %q:\n%s", row, drawn(m))
		}
	}
}

// The folder Portal is run from is one row, whether or not it is a project.
func TestAProjectPortalIsRunFromIsListedOnce(t *testing.T) {
	s := newCardStage()
	deps := s.deps()
	deps.CWD = "/home/user/code/loom"
	m := settledAll(t, ingestLanding(t, s.model(t, deps), nil, nil))
	updated, _ := m.Update(m.readProjects())
	m, _ = pressKeys(updated.(Model), press('n'))
	if got, want := startNames(m), []string{"loom", "api", "web"}; !slices.Equal(got, want) {
		t.Errorf("the card lists %q, want %q", got, want)
	}
}

func TestTypingInTheNewSessionCardMatches(t *testing.T) {
	for name, tt := range map[string]struct {
		text string
		want []string
	}{
		"a project's name":              {"LOO", []string{"code/loom"}},
		"an alias":                      {"weav", []string{"code/loom"}},
		"a group":                       {"harbo", []string{"code/harbour/api", "code/harbour/web"}},
		"a folder":                      {"code/l", []string{"code/loom", "code/lumen"}},
		"a hidden group's, typed for":   {"candle", []string{"code/lumen"}},
		"an alias of no project":        {"dl", []string{"downloads", "code/lumen"}},
		"not an alias of a folder gone": {"olda", nil},
		"a name whole before a part":    {"web", []string{"code/harbour/web"}},
		"nothing":                       {"zzz", nil},
		"letters with others between":   {"tsra", []string{"code/tessera"}},
		"a path that is a folder":       {"~/code/tessera", []string{"code/tessera"}},
		"what a path may go on to":      {"~/code/t", []string{"code/tessera"}},
		"the folders in one":            {"~/code/harbour/", []string{"code/harbour", "code/harbour/api", "code/harbour/web"}},
		"a path from where it was run":  {"../harbour", []string{"code/harbour"}},
		"a hidden folder, once dotted":  {"~/.c", []string{".config"}},
		"no path that isn't there":      {"~/nowhere", nil},
	} {
		t.Run(name, func(t *testing.T) {
			m := typeInCard(t, newCardStage().open(t), tt.text)
			if got := startDirs(m); !slices.Equal(got, tt.want) {
				t.Errorf("%q offers %q, want %q", tt.text, got, tt.want)
			}
		})
	}
}

func TestAWholeNameComesBeforeAPartOfOne(t *testing.T) {
	s := newCardStage()
	s.store.catalog.Projects = append(s.store.catalog.Projects, project.Project{Path: "/home/user/code/ap", Name: "ap"})
	if got := startNames(typeInCard(t, s.open(t), "ap")); got[0] != "ap" {
		t.Errorf("ap offers %q, want ap itself first", got)
	}
}

func TestEveryKeyTypedInTheNewSessionCardGoesToItsBox(t *testing.T) {
	s := newCardStage()
	m := typeInCard(t, s.open(t), "zkqnxesmht/?g")
	updated, _ := m.Update(tea.PasteMsg{Content: "pasted"})
	m = updated.(Model)
	if got := m.newSession.input.Value(); got != "zkqnxesmht/?gpasted" || m.modal != modalNewSession || m.sessionList.SettingFilter() {
		t.Errorf("the box holds %q under modal %v, want every key and the paste in it", got, m.modal)
	}
}

func TestEnterStartsASessionInTheFolderHighlighted(t *testing.T) {
	for name, tt := range map[string]struct {
		text string
		keys []tea.KeyPressMsg
		want string
	}{
		"the one Portal is run from": {want: "/home/user/code/tessera"},
		"one moved to":               {keys: []tea.KeyPressMsg{down(), down()}, want: "/home/user/code/harbour/web"},
		"past the top, the last":     {keys: []tea.KeyPressMsg{up()}, want: "/home/user/code/loom"},
		"the first match":            {text: "harb", want: "/home/user/code/harbour/api"},
		"the path typed":             {text: "~/code/tessera", want: "/home/user/code/tessera"},
	} {
		t.Run(name, func(t *testing.T) {
			s := newCardStage()
			m := typeInCard(t, s.open(t), tt.text)
			m, _ = pressKeys(m, tt.keys...)
			m, cmd := pressKeys(m, keyEnter)
			m, cmd = land(t, m, cmd)
			if got := s.creator.(*recordingCreator).dir; got != tt.want {
				t.Errorf("started in %q, want %q", got, tt.want)
			}
			if !quits(cmd) || m.Selected() == "" {
				t.Errorf("selected %q, quit %v; want the session attached", m.Selected(), quits(cmd))
			}
		})
	}
}

// Enter starts a session in the folder the user saw highlighted, never in one a
// late answer put there.
func TestEnterWaitsWhereALateAnswerMovedTheHighlight(t *testing.T) {
	s := newCardStage()
	deps := s.deps()
	deps.Command, deps.InitialFilter = []string{"make"}, "harb"
	m := s.model(t, deps)
	if _, cmd := pressKeys(m, keyEnter); cmd != nil {
		t.Fatal("Enter with nothing found started something")
	}
	updated, _ := m.Update(m.readProjects())
	m = updated.(Model)
	if _, cmd := pressKeys(m, keyEnter); cmd != nil {
		t.Error("Enter as the projects landed started a session in the first of them")
	}
	s.later()
	if _, cmd := pressKeys(m, keyEnter); cmd == nil {
		t.Error("Enter a moment later started nothing")
	}
}

func TestTheHighlightStaysOnItsFolderAsOthersCome(t *testing.T) {
	s := newCardStage()
	m := s.open(t)
	m, _ = pressKeys(m, down(), down())
	s.store.catalog.Projects = slices.Insert(s.store.catalog.Projects, 0, project.Project{Path: "/home/user/code/new", Name: "new"})
	updated, _ := m.Update(m.readProjects())
	if got := updated.(Model).newSession.list.at; got != "/home/user/code/harbour/web" {
		t.Errorf("the highlight went to %q, want it kept on web", got)
	}
}

func TestAProjectGoneFromUnderTheHighlightRestsEnter(t *testing.T) {
	s := newCardStage()
	m := s.open(t)
	m, _ = pressKeys(m, down())
	s.store.catalog.Projects = s.store.catalog.Projects[1:]
	updated, _ := m.Update(m.readProjects())
	m = updated.(Model)
	if _, cmd := pressKeys(m, keyEnter); cmd != nil {
		t.Error("Enter started a session in the folder that took the gone one's place")
	}
	s.later()
	if _, cmd := pressKeys(m, keyEnter); cmd == nil {
		t.Error("Enter a moment later started nothing")
	}
}

// What a project's card hides of the folders is no more the user's doing than it was
// before: the keys that close it may be followed at once by those meant for the folders
// they last saw.
func TestTheFoldersChangedBehindAProjectsCard(t *testing.T) {
	s := newCardStage()
	m, _ := pressKeys(s.open(t), down(), keyTab)
	s.store.catalog.Projects = slices.Insert(s.store.catalog.Projects, 0, project.Project{Path: "/home/user/code/new", Name: "new"})
	updated, _ := m.Update(m.readProjects())
	m, _ = pressKeys(updated.(Model), keyEsc, down())
	if _, start := pressKeys(m, keyEnter); start != nil {
		t.Error("↓ on its way as the card closed, then Enter, started a session")
	}
	s.later()
	if _, start := pressKeys(m, keyEnter); start == nil {
		t.Error("Enter a moment after started nothing")
	}
}

// A folder is found by its path as it is shown, so the letters of the home folder are none
// of it.
func TestNoFolderIsFoundByTheHomeFoldersName(t *testing.T) {
	m := typeKeys(t, newCardStage().open(t), "user")
	if got := m.offers().dirs; len(got) != 0 {
		t.Errorf("user offers %q, want none", got)
	}
}

// Letters may be scattered in a project's name or an alias alone, and what has them
// together comes first: Enter starts a session in the first.
func TestTheNewSessionCardPutsWhatIsTypedWholeFirst(t *testing.T) {
	s := newCardStage()
	s.store.catalog = project.Catalog{
		Projects: []project.Project{
			{Path: "/home/user/code/orchard/cms", Name: "cms"},
			{Path: "/home/user/code/dark-ocean-css", Name: "dark-ocean-css"},
			{Path: "/home/user/code/deploy-docs", Name: "deploy-docs"},
			{Path: "/home/user/docs/site", Name: "site"},
		},
		Groups: []project.Group{{Name: "dover-coast-shop", Folders: []string{"/home/user/code/orchard"}}},
	}
	m := typeKeys(t, s.open(t), "docs")
	var got []string
	for _, f := range m.offers().folders {
		got = append(got, f.name)
	}
	if want := []string{"site", "deploy-docs", "dark-ocean-css"}; !slices.Equal(got, want) {
		t.Errorf("docs offers %q, want %q", got, want)
	}
}

func TestASpaceTypedInTheNewSessionCardChoosesNoFolder(t *testing.T) {
	m, _ := pressKeys(newCardStage().open(t), down(), down(), press(' '))
	if got := m.newSession.list.at; got != "/home/user/code/harbour/web" {
		t.Errorf("the highlight went to %q, want it left on web", got)
	}
}

// A path typed is offered only once the disk says it is a folder. Until then
// nothing is highlighted, so Enter starts nothing in its place.
func TestAPathTypedIsHighlightedOnlyOnceItIsKnownToBeAFolder(t *testing.T) {
	s := newCardStage()
	m := typeInCard(t, s.open(t), "~/code/harbou")
	m, cmd := pressKeys(m, press('r'))
	if m.newSession.list.at != "" {
		t.Errorf("%q is highlighted before the disk answers, want nothing", m.newSession.list.at)
	}
	if _, start := pressKeys(m, keyEnter); start != nil {
		t.Error("Enter before the disk answers started a session")
	}
	m = settledAll(t, m, cmd)
	if m.newSession.list.at != "/home/user/code/harbour" {
		t.Errorf("%q is highlighted once it answers, want the path typed", m.newSession.list.at)
	}
	m, cmd = pressKeys(m, keyEnter)
	_, _ = land(t, m, cmd)
	if got := s.creator.(*recordingCreator).dir; got != "/home/user/code/harbour" {
		t.Errorf("Enter as it answers started in %q, want the path typed", got)
	}
}

// A mount that has gone holds each read of it for good, so nothing at or under
// one that has yet to answer is read again, and no key waits for it.
func TestAFolderThatNeverAnswersHoldsNoKeyAndIsAskedOnce(t *testing.T) {
	s := newCardStage()
	s.folders.stuck, s.folders.held, s.folders.free = "/home/user/dead", make(chan struct{}), make(chan struct{})
	defer close(s.folders.free)
	m := s.open(t)
	s.folders.looked = make(chan string, 1000)

	began := time.Now()
	var asked []tea.Cmd
	for _, r := range "~/dead/drive/deep/down" {
		var cmd tea.Cmd
		m, cmd = pressKeys(m, press(r))
		asked = append(asked, cmd)
	}
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("typing took %v, held by the disk", took)
	}
	m = settledBut(t, m, s.folders.held, asked...)
	for _, r := range "er/still" {
		var cmd tea.Cmd
		m, cmd = pressKeys(m, press(r))
		m = settledBut(t, m, s.folders.held, cmd)
	}

	close(s.folders.looked)
	var stuck []string
	for path := range s.folders.looked {
		if strings.HasPrefix(path, s.folders.stuck) {
			stuck = append(stuck, path)
		}
	}
	if len(stuck) > 2 {
		t.Errorf("the dead mount was read %d times, want its look and its listing at most: %q", len(stuck), stuck)
	}
	if !strings.Contains(drawn(m), "Looking for that folder") {
		t.Errorf("the card doesn't say it is waiting:\n%s", drawn(m))
	}
}

func TestReadsOfWhatIsTypedAreFewAtOnce(t *testing.T) {
	m := typeInCard(t, newCardStage().open(t), "/")
	for _, r := range "abcdefghijklmnopqrstuvwxyz" {
		m, _ = pressKeys(m, press(r), tea.KeyPressMsg{Code: tea.KeyBackspace})
	}
	if got := len(m.reads.askingTyped); got < 2 || got > mostAsked+1 {
		t.Errorf("%d reads are under way at once, want some, and no more than %d", got, mostAsked+1)
	}
}

func TestAProjectWhoseFolderHasGoneSaysSo(t *testing.T) {
	s := newCardStage()
	s.folders.there = slices.DeleteFunc(s.folders.there, func(dir string) bool { return strings.HasSuffix(dir, "loom") })
	s.store.catalog.Groups = append(s.store.catalog.Groups, project.Group{Name: "personal", Folders: []string{"/home/user/code/tessera"}})
	m := s.open(t)
	if row := labelSegment(t, drawn(m), "loom"); !strings.Contains(row, goneLabel) {
		t.Errorf("loom's row is %q, want it to say its folder isn't there", row)
	}
	if strings.Count(drawn(m), goneLabel) != 1 {
		t.Errorf("more than the one gone says so:\n%s", drawn(m))
	}

	narrow := drawn(resizedTo(t, m, 50, 44))
	if row := labelSegment(t, narrow, "loom"); !strings.Contains(row, goneShort) {
		t.Errorf("with no room for the folders loom's row is %q, want it to say it's gone", row)
	}
	if row := labelSegment(t, narrow, "tessera"); strings.Contains(row, hereLabel) || !strings.Contains(row, hereShort) || !strings.Contains(row, "personal") {
		t.Errorf("with no room for the folders tessera's row is %q, want its group whole and that it's here", row)
	}
}

func TestASessionThatCouldntStartSaysWhyInTheCard(t *testing.T) {
	s := newCardStage()
	s.creator = failingCreator{errors.New("boom")}
	m := s.open(t)
	m, cmd := pressKeys(m, keyEnter)
	if m2, second := pressKeys(m, keyEnter, press('z'), down()); second != nil || m2.newSession.input.Value() != "" {
		t.Error("a key acted while the session was being started")
	}
	m, _ = land(t, m, cmd)
	if want := fmt.Sprintf(MintFailedFlash, "boom"); m.modal != modalNewSession || !strings.Contains(drawn(m), want) {
		t.Errorf("the card doesn't say %q:\n%s", want, drawn(m))
	}
	if _, cmd := pressKeys(m, keyEnter); cmd == nil {
		t.Error("the card's keys aren't taken again")
	}
}

type failingCreator struct{ err error }

func (c failingCreator) CreateFromDir(string, []string) (string, error) { return "", c.err }

// A session asked for before the card was closed runs, but isn't what the user is
// waiting for any more.
func TestASessionTheUserTurnedTheirBackOnIsntAttached(t *testing.T) {
	s := newCardStage()
	m := s.open(t)
	m, cmd := pressKeys(m, keyEnter)
	m, _ = pressKeys(m, keyEsc)
	if m.modal != modalNone {
		t.Fatalf("esc left modal %v, want the list", m.modal)
	}
	m, next := land(t, m, cmd)
	if m.Selected() != "" || quits(next) || next == nil {
		t.Errorf("selected %q, quit %v; want the list read again and no more", m.Selected(), quits(next))
	}
	m, _ = pressKeys(m, press('n'), keyEnter)
	if updated, _ := m.Update(cmd()); updated.(Model).Selected() != "" {
		t.Error("the one before was attached in place of the one now asked for")
	}
}

func TestTabInTheNewSessionCardOpensTheProjectsCardAndEscComesBack(t *testing.T) {
	s := newCardStage()
	m := typeInCard(t, s.open(t), "loo")
	m, _ = pressKeys(m, keyTab)
	if m.modal != modalEditProject || m.edit.project.Name != "loom" {
		t.Fatalf("⇥ opened modal %v on %q, want loom's card", m.modal, m.edit.project.Name)
	}
	m, saved := pressKeys(m, keyEnter, press('y'), keyEnter)
	m, cmd := pressKeys(m, keyEsc)
	m = settledAll(t, m, saved, cmd)
	if m.modal != modalNewSession || m.newSession.input.Value() != "loo" || !slices.Equal(startNames(m), []string{"loomy"}) {
		t.Errorf("esc went to modal %v with %q typed, offering %q; want what was there, renamed", m.modal, m.newSession.input.Value(), startNames(m))
	}
}

func TestTabOnAFolderThatIsNoProjectSaysSo(t *testing.T) {
	m, _ := pressKeys(newCardStage().open(t), keyTab)
	if m.modal != modalNewSession || !strings.Contains(drawn(m), "tessera isn't a saved project") {
		t.Errorf("modal %v:\n%s", m.modal, drawn(m))
	}
}

func TestATapInTheNewSessionCardStartsASessionThere(t *testing.T) {
	s := newCardStage()
	m := s.open(t)
	y := slices.IndexFunc(strings.Split(drawn(m), "\n"), func(row string) bool { return strings.Contains(row, "harbour/web") })
	tap := func(m Model, press, release int) (Model, tea.Cmd) {
		updated, _ := m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: 40, Y: press})
		updated, cmd := updated.(Model).Update(tea.MouseReleaseMsg{Button: tea.MouseLeft, X: 40, Y: release})
		return updated.(Model), cmd
	}
	if _, cmd := tap(m, y, y+1); cmd != nil {
		t.Error("a drag to another row started a session")
	}
	m, cmd := tap(m, y, y)
	_, _ = land(t, m, cmd)
	if got := s.creator.(*recordingCreator).dir; got != "/home/user/code/harbour/web" {
		t.Errorf("the tap started in %q, want the row tapped", got)
	}
}

func TestATapOnAFolderGoneAsTheFingerLiftsDoesNothing(t *testing.T) {
	s := newCardStage()
	m := s.open(t)
	was := m.newSession.list.at
	y := slices.IndexFunc(strings.Split(drawn(m), "\n"), func(row string) bool { return strings.Contains(row, "harbour/web") })
	pressed, _ := m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: 40, Y: y})
	loaded := pressed.(Model).readProjects()
	loaded.Projects = slices.DeleteFunc(loaded.Projects, func(p project.Project) bool { return strings.HasSuffix(p.Path, "/web") })
	m = deliver(t, pressed.(Model), loaded)
	if slices.Contains(m.newSession.list.drawn.lines, lineID{key: "/home/user/code/harbour/web"}) {
		t.Fatal("web is offered still")
	}
	if m = deliver(t, m, tea.MouseReleaseMsg{Button: tea.MouseLeft, X: 40, Y: y}); m.newSession.list.at != was || m.newSession.start.dir != "" {
		t.Errorf("the tap highlighted %q and started in %q, want %q left as it was", m.newSession.list.at, m.newSession.start.dir, was)
	}
}

func TestTheWheelMovesTheNewSessionCardsHighlight(t *testing.T) {
	s := newCardStage()
	m := s.open(t)
	s.later()
	updated, _ := m.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	if got := updated.(Model).newSession.list.at; got != "/home/user/code/harbour/api" {
		t.Errorf("the finger drawn up highlights %q, want the row below", got)
	}
}

// Two of one name are told apart by their folder, and where the card has no room
// for one, by the folder over it.
func TestTwoProjectsOfOneNameAreToldApart(t *testing.T) {
	s := newCardStage()
	s.store.catalog.Projects = []project.Project{{Path: "/home/user/code/harbour/api", Name: "api"}, {Path: "/home/user/code/quill/api", Name: "api"}}
	m := s.open(t)
	for width, want := range map[int][]string{108: {"~/code/harbour/api", "~/code/quill/api"}, 50: {"harbour/api", "quill/api"}} {
		view := drawn(resizedTo(t, m, width, 44))
		for _, folder := range want {
			if !strings.Contains(view, folder) {
				t.Errorf("at %d cells no row says %q:\n%s", width, folder, view)
			}
		}
	}
}

func TestTheNewSessionCardCutsFoldersFirst(t *testing.T) {
	s := newCardStage()
	deep := "/home/user/code/harbour/" + strings.Repeat("deep/", 12) + "sluice"
	s.store.catalog.Projects = append(s.store.catalog.Projects, project.Project{Path: deep, Name: "sluice"})
	s.folders.there = append(s.folders.there, deep)
	m := s.open(t)
	for _, tt := range []struct {
		width         int
		folder, group bool
	}{{108, true, true}, {73, true, true}, {50, false, true}, {34, false, false}} {
		view := drawn(resizedTo(t, m, tt.width, 44))
		row := labelSegment(t, view, "sluice")
		if got := strings.Contains(row, "…"); got != tt.folder || strings.Contains(row, "harbour") != tt.group && tt.width != 108 {
			t.Errorf("at %d cells the row is %q, want its folder cut: %v, its group: %v", tt.width, row, tt.folder, tt.group)
		}
		for line := range strings.SplitSeq(view, "\n") {
			if ansi.StringWidth(line) > tt.width {
				t.Errorf("at %d cells a line runs over: %q", tt.width, line)
			}
		}
	}
}

func TestWithNoProjectsTheCardOffersTheFolderPortalIsRunFrom(t *testing.T) {
	s := newCardStage()
	s.store.catalog = project.Catalog{}
	m := s.open(t)
	if got := startNames(m); !slices.Equal(got, []string{"tessera"}) {
		t.Errorf("the card lists %q, want the folder Portal is run from", got)
	}
	m = typeInCard(t, m, "zz")
	if !strings.Contains(drawn(m), "Nothing matches") {
		t.Errorf("the card doesn't say nothing matches:\n%s", drawn(m))
	}
}

func TestTheNewSessionCardSaysWhyItHasNoProjects(t *testing.T) {
	s := newCardStage()
	m := s.open(t)
	updated, _ := m.Update(ProjectsLoadedMsg{Err: project.ErrMalformed, Projects: nil})
	if m = updated.(Model); !strings.Contains(strings.Join(strings.Fields(drawn(m)), " "), projectsMalformedMessage) {
		t.Errorf("the card doesn't say the projects can't be read:\n%s", drawn(m))
	}
}

func TestAfterAResizeATapCountsOnlyOnARowStillWhereItWas(t *testing.T) {
	const web = "/home/user/code/harbour/web"
	rowOf := func(m Model) int {
		return slices.IndexFunc(strings.Split(drawn(m), "\n"), func(row string) bool { return strings.Contains(row, "harbour/web") })
	}
	tap := func(m Model, y int) string {
		updated, _ := m.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: 40, Y: y})
		updated, _ = updated.(Model).Update(tea.MouseReleaseMsg{Button: tea.MouseLeft, X: 40, Y: y})
		return updated.(Model).newSession.start.dir
	}
	s := newCardStage()
	m := s.open(t)
	s.later()
	moved := 0
	for h := 43; h >= 30; h-- {
		small, y, want := resizedTo(t, m, 108, h), rowOf(m), web
		if rowOf(small) != y {
			want = ""
			moved++
		}
		if got := tap(small, y); got != want {
			t.Errorf("%d rows tall, a tap where web was started a session in %q, want %q", h, got, want)
		}
		s.later()
		if got := tap(small, rowOf(small)); got != web {
			t.Errorf("%d rows tall a while, a tap on web started a session in %q", h, got)
		}
	}
	if moved == 0 {
		t.Error("no size moved the row")
	}
}

func TestACardOpenedWithSomethingTypedHighlightsNothingBeforeTheProjectsAreRead(t *testing.T) {
	s := newCardStage()
	deps := s.deps()
	deps.CWD, deps.Command, deps.InitialFilter = "/home/user/code/api-docs", []string{"make"}, "api"
	m := s.model(t, deps)
	if _, start := pressKeys(m, keyEnter); start != nil || m.newSession.list.at != "" {
		t.Errorf("%q is highlighted before the projects are read, want nothing", m.newSession.list.at)
	}
	updated, _ := m.Update(m.readProjects())
	m = updated.(Model)
	if m.newSession.list.at != "/home/user/code/harbour/api" {
		t.Errorf("%q is highlighted once they are, want the project called what's typed", m.newSession.list.at)
	}
	if _, start := pressKeys(m, keyEnter); start != nil {
		t.Error("Enter as they came started a session")
	}
	s.later()
	if _, start := pressKeys(m, keyEnter); start == nil {
		t.Error("Enter a moment after started nothing")
	}
}

func TestAnArrowSoonAfterTheHighlightIsMovedForTheUserLeavesEnterResting(t *testing.T) {
	s := newCardStage()
	m := typeInCard(t, s.open(t), "~/code/")
	m, asked := pressKeys(m, press('l'))
	s.later()
	if m = settledAll(t, m, asked); m.newSession.list.at == "" {
		t.Fatal("nothing is highlighted once the path typed isn't there")
	}
	if _, start := pressKeys(m, down(), keyEnter); start != nil {
		t.Error("↓ on its way as a row was highlighted, then Enter, started a session")
	}
	m, _ = pressKeys(m, down())
	s.later()
	if _, start := pressKeys(m, keyEnter); start == nil {
		t.Error("Enter a moment after started nothing")
	}
}

func TestAFoldersNameTakesOneLineWhateverItHolds(t *testing.T) {
	s := newCardStage()
	s.folders.there = append(s.folders.there, "/home/user/code/bad\nname", "/home/user/code/bad\x1b[31mred", "/home/user/code/bad\tidea")
	m := typeInCard(t, s.open(t), "~/code/bad")
	view := drawn(m)
	if problem := borderProblem(view, 44); problem != "" || !strings.Contains(view, "bad name") || !strings.Contains(view, "~/code/badred") {
		t.Errorf("%s:\n%s", problem, view)
	}
	m, _ = pressKeys(m, down(), keyEnter)
	if problem := borderProblem(drawn(m), 44); problem != "" {
		t.Errorf("starting one, %s:\n%s", problem, drawn(m))
	}
}

func TestAStartThatFailsAfterEscIsSaidOnTheCardOpen(t *testing.T) {
	s := newCardStage()
	s.creator = failingCreator{errors.New("boom")}
	m, start := pressKeys(s.open(t), keyEnter)
	m, _ = pressKeys(m, keyEsc, press('n'))
	m, _ = land(t, m, start)
	if want := fmt.Sprintf(MintFailedFlash, "boom"); m.modal != modalNewSession || !strings.Contains(drawn(m), want) {
		t.Errorf("the card doesn't say %q:\n%s", want, drawn(m))
	}
}

func TestAnAliasWrittenFromHomeIsOffered(t *testing.T) {
	s := newCardStage()
	s.aliases.aliases = map[string]string{"inbox": "~/downloads"}
	m := typeInCard(t, s.open(t), "inbox")
	if got := startDirs(m); !slices.Equal(got, []string{"downloads"}) {
		t.Errorf("inbox offers %q, want downloads", got)
	}
}

// The folders are worked out once a message however many use them, and one beside
// a path typed takes no more than its place in the list until it is drawn.
func TestAFolderOfThousandsHoldsNoKey(t *testing.T) {
	s := newCardStage()
	m := typeInCard(t, s.open(t), "~/big/")
	folders := make([]string, 10_000)
	for i := range folders {
		folders[i] = fmt.Sprintf("/home/user/big/folder-%05d", i)
	}
	updated, _ := m.Update(insideMsg{"/home/user/big", folders})
	m = updated.(Model)
	const keys = 5
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	for range keys {
		m, _ = pressKeys(m, down())
		_ = m.View()
	}
	runtime.ReadMemStats(&after)
	// Working them out again for each use, or naming each, takes several times as
	// much.
	if each := (after.TotalAlloc - before.TotalAlloc) / keys / uint64(len(folders)); each > 500 {
		t.Errorf("a key and its frame took %d bytes for each of %d folders, want 500 at most", each, len(folders))
	}
	if rows := strings.Count(drawn(m), "~/big/folder-"); rows != mostStarts {
		t.Errorf("%d of them are drawn, want %d", rows, mostStarts)
	}
}

// Esc clears what is typed before it closes the card, and while a session is starting is
// that session's, whatever is typed.
func TestEscInTheNewSessionCardClearsWhatIsTypedFirst(t *testing.T) {
	for _, text := range []string{"loo", " "} {
		m := typeInCard(t, newCardStage().open(t), text)
		if !strings.Contains(drawn(m), "esc clear") {
			t.Errorf("with %q typed the card doesn't say what esc does:\n%s", text, drawn(m))
		}
		m, _ = pressKeys(m, keyEsc)
		if m.modal != modalNewSession || m.newSession.input.Value() != "" || !slices.Contains(startNames(m), "api") || !strings.Contains(drawn(m), "esc back") {
			t.Fatalf("esc went to modal %v with %q typed:\n%s", m.modal, m.newSession.input.Value(), drawn(m))
		}
		if m, _ = pressKeys(m, keyEsc); m.modal != modalNone {
			t.Errorf("the next esc left modal %v, want the list", m.modal)
		}
	}

	s := newCardStage()
	m := typeInCard(t, s.open(t), "loo")
	s.later()
	m, _ = pressKeys(m, keyEnter)
	if m.newSession.start.dir == "" || !strings.Contains(drawn(m), "esc back") {
		t.Fatalf("fixture: starting in %q:\n%s", m.newSession.start.dir, drawn(m))
	}
	if m, _ = pressKeys(m, keyEsc); m.modal != modalNone {
		t.Errorf("esc with a session starting left modal %v, want the list", m.modal)
	}
}
