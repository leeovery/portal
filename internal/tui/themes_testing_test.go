package tui

import (
	"cmp"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/theme"
	"github.com/leeovery/portal/internal/themetest"
)

const (
	// ownDark and ownLight are the canvases of themes of the user's own, no built-in's.
	ownDark  = "#101010"
	ownLight = "#fdf6e3"
)

// countingThemeSource is a real themes directory that counts the times it is read, and
// can have a built-in be broken.
type countingThemeSource struct {
	theme.DirThemeSource
	opens  int
	broken error
}

func (s *countingThemeSource) Open(keys theme.RawKeys) (theme.Enumeration, theme.Union) {
	s.opens++
	return s.DirThemeSource.Open(keys)
}

func (s *countingThemeSource) Resolve(e theme.Enumeration, keys theme.RawKeys) (theme.Resolution, error) {
	if s.broken != nil {
		return theme.Resolution{}, s.broken
	}
	return s.DirThemeSource.Resolve(e, keys)
}

func themesIn(t *testing.T, dir string) *countingThemeSource {
	t.Helper()
	return &countingThemeSource{DirThemeSource: theme.DirThemeSource{Loader: theme.NewSilentLoader(), Dir: dir}}
}

// themeStage is a picker of three sessions, own being the canvas of each theme the user
// has, or what is no colour for one that can't be used.
type themeStage struct {
	keys theme.RawKeys
	own  map[string]string
	// reply is the terminal's of its background, none for one that says nothing.
	reply *tea.BackgroundColorMsg
	deps  func(*Deps)
	w, h  int
}

type themePicker struct {
	Model
	source    *countingThemeSource
	persister *storedThemes
}

func (s themeStage) build(t *testing.T) *themePicker {
	t.Helper()
	dir := t.TempDir()
	for slug, canvas := range s.own {
		themetest.WriteWithCanvas(t, dir, slug+theme.FileExtension, canvas)
	}
	p := &themePicker{source: themesIn(t, dir), persister: &storedThemes{path: filepath.Join(t.TempDir(), "config.json")}}
	if s.keys != (theme.RawKeys{}) {
		p.writes(t, s.keys)
	}
	setting, _ := theme.ResolveSetting(s.keys)
	resolved, err := theme.NewSilentLoader().ResolveNomination(setting, dir)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	deps := Deps{
		Lister: fakeLister{}, Theme: resolved.Nomination,
		ThemeSource: p.source, ThemeKeys: s.keys, ThemePersister: p.persister,
	}
	if s.deps != nil {
		s.deps(&deps)
	}
	p.Model = resizedTo(t, Build(deps), cmp.Or(s.w, 120), cmp.Or(s.h, 40))
	return p
}

// settle has the picker read what it opens with, and the terminal reply or run out of
// time to.
func (p *themePicker) settle(t *testing.T, reply *tea.BackgroundColorMsg) {
	t.Helper()
	p.Model = deliver(t, p.Model, SessionsMsg{Sessions: stepSessions("alpha", "bravo", "charlie")})
	p.Model = deliver(t, p.Model, ProjectsLoadedMsg{})
	if reply != nil {
		p.Model = deliver(t, p.Model, *reply)
	} else {
		p.Model = deliver(t, p.Model, appearanceTimeoutMsg{})
	}
	p.Model = stood(p.Model)
}

// open is the picker settled, on its list or on the themes it opened by itself.
func (s themeStage) open(t *testing.T) *themePicker {
	t.Helper()
	p := s.build(t)
	p.settle(t, s.reply)
	return p
}

// card is the picker with its themes open.
func (s themeStage) card(t *testing.T) *themePicker {
	t.Helper()
	p := s.open(t)
	if p.modal != modalNone {
		t.Fatalf("setup: %v is open already", p.modal)
	}
	if p.press(press('t')); p.modal != modalThemes {
		t.Fatalf("setup: t opened %v", p.modal)
	}
	return p
}

// writes has config.json hold keys alone, as another Portal or an editor leaves it.
func (p *themePicker) writes(t *testing.T, keys theme.RawKeys) {
	t.Helper()
	members := map[string]string{"theme": keys.Theme, "theme_dark": keys.Dark, "theme_light": keys.Light}
	maps.DeleteFunc(members, func(_, slug string) bool { return slug == "" })
	content, err := json.MarshalIndent(members, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p.persister.path, content, 0o600); err != nil {
		t.Fatal(err)
	}
}

// file is what config.json holds of the themes, a member with nothing in it being a
// fault, since the file is the user's to read.
func (p *themePicker) file(t *testing.T) theme.RawKeys {
	t.Helper()
	content, err := os.ReadFile(p.persister.path)
	if os.IsNotExist(err) {
		return theme.RawKeys{}
	}
	members := map[string]string{}
	if err != nil || json.Unmarshal(content, &members) != nil || slices.Contains(slices.Collect(maps.Values(members)), "") {
		t.Fatalf("config.json, read with %v, is\n%s", err, content)
	}
	return theme.RawKeys{Theme: members["theme"], Light: members["theme_light"], Dark: members["theme_dark"]}
}

func (p *themePicker) press(keys ...tea.KeyPressMsg) tea.Cmd {
	var cmd tea.Cmd
	p.Model, cmd = pressKeys(p.Model, keys...)
	return cmd
}

// to steps the highlight to the theme called slug.
func (p *themePicker) to(t *testing.T, slug string) {
	t.Helper()
	for range len(p.themes.lines()) {
		if p.on() == slug {
			return
		}
		p.press(down())
	}
	t.Fatalf("setup: no theme %q to step to:\n%s", slug, drawn(p.Model))
}

// on is the theme highlighted, empty for none.
func (p *themePicker) on() string {
	row, _ := p.themes.highlighted()
	return row.Slug
}

// rows is the card as drawn, each line of its list without its frame or its room.
func (p *themePicker) rows() []string {
	var rows []string
	for _, row := range p.themesView().rows {
		if said := strings.TrimSpace(strings.Trim(ansi.Strip(row), "│")); said != "" {
			rows = append(rows, strings.Join(strings.Fields(said), " "))
		}
	}
	return rows
}

// marked is what each marked theme is marked, by its name.
func (p *themePicker) marked() map[string]string {
	marks := map[string]string{}
	for _, row := range p.rows() {
		if name, mark, ok := strings.Cut(row, " "+pickedMark); ok {
			marks[strings.Fields(name)[0]] = strings.TrimSpace(mark)
		}
	}
	return marks
}

func (p *themePicker) says(text string) bool {
	return slices.ContainsFunc(p.rows(), func(row string) bool { return strings.Contains(row, text) })
}

func (p *themePicker) wears(t *testing.T, slug string) bool {
	t.Helper()
	return p.themeState.active == themetest.Builtin(t, slug)
}

// onCanvas is whether the screen is in the one theme of a canvas.
func (p *themePicker) onCanvas(canvas string) bool {
	return strings.EqualFold(p.themeState.active.Canvas.Value, canvas)
}

var (
	pagesUp   = tea.KeyPressMsg{Code: tea.KeyUp, Mod: tea.ModCtrl}
	pagesDown = tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModCtrl}
)
