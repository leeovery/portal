package capture

import (
	"cmp"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/sourceguardtest"
	"github.com/leeovery/portal/internal/theme"
	"github.com/leeovery/portal/internal/tui"
	"github.com/leeovery/portal/internal/xdg"
)

var (
	keyUp    = tea.KeyPressMsg{Code: tea.KeyUp}
	keyDown  = tea.KeyPressMsg{Code: tea.KeyDown}
	keySpace = tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	keyEsc   = tea.KeyPressMsg{Code: tea.KeyEscape}
)

// walked plays the scenario as its tape, demo/<name>.tape, plays it, pressing
// the tape's keys at their moments till its last Show ends, so every screen a
// recording shows is played here. It calls checkpoint every step from the
// start, with the play as it stands then, before any key pressed at that
// moment, and returns the play as the tape's last Show ends.
func walked(t *testing.T, s Scenario, step time.Duration, checkpoint func(at time.Duration, p *player)) *player {
	t.Helper()
	tp := readTape(t, s.Name)
	ends := tp.lastShownEnd(t)
	keys := tp.recorded()
	p := playScenario(t, s, s.Size)
	for at := time.Duration(0); at <= ends; at += step {
		for len(keys) > 0 && keys[0].at < at {
			p.press(keys[0].at, keys[0].key)
			keys = keys[1:]
		}
		p.until(at)
		checkpoint(at, p)
	}
	for _, k := range keys {
		p.press(k.at, k.key)
	}
	p.until(ends)
	return p
}

// scenarioNamed is the named scenario, failing the test where there is none.
func scenarioNamed(t *testing.T, name string) Scenario {
	t.Helper()
	s, err := ScenarioNamed(name)
	if err != nil {
		t.Fatalf("ScenarioNamed(%s): %v", name, err)
	}
	return s
}

// everyScenario is every scenario, each as ScenarioNamed gives it.
func everyScenario(t *testing.T) []Scenario {
	t.Helper()
	var all []Scenario
	for _, name := range ScenarioNames() {
		all = append(all, scenarioNamed(t, name))
	}
	if len(all) == 0 {
		t.Fatal("there are no scenarios")
	}
	return all
}

func TestScenarioNamesNameEveryScenarioOnceSorted(t *testing.T) {
	names := ScenarioNames()
	if want := []string{"loading", "portal-agents", "portal-tour", "themes"}; !slices.Equal(names, want) {
		t.Errorf("ScenarioNames() = %q, want %q", names, want)
	}
	if !slices.IsSorted(names) || len(slices.Compact(slices.Clone(names))) != len(names) {
		t.Errorf("ScenarioNames() = %q, want each once, sorted", names)
	}
	for _, name := range names {
		if s := scenarioNamed(t, name); s.Name != name {
			t.Errorf("ScenarioNamed(%s) is %s", name, s.Name)
		}
	}
}

func TestAnEmptyOrUnknownScenarioNameListsTheScenarios(t *testing.T) {
	tests := map[string]string{
		"":             "name a scenario (available: loading, portal-agents, portal-tour, themes)",
		"tour":         `unknown scenario "tour" (available: loading, portal-agents, portal-tour, themes)`,
		"sessions-few": `unknown scenario "sessions-few" (available: loading, portal-agents, portal-tour, themes)`,
	}
	for name, want := range tests {
		if _, err := ScenarioNamed(name); err == nil || err.Error() != want {
			t.Errorf("ScenarioNamed(%q) error = %v, want %s", name, err, want)
		}
	}
}

func TestNoScenarioSharesAFixturesName(t *testing.T) {
	for _, name := range ScenarioNames() {
		if slices.Contains(FixtureNames(), name) {
			t.Errorf("the scenario %s shares a fixture's name, so capturetool's names would be ambiguous", name)
		}
	}
}

// Each scenario is made for the frames' terminal, so a checkpoint of one can be
// held to a golden frame, and is drawn in the frames' theme unless told
// otherwise.
func TestEachScenarioIsMadeForTheFramesSize(t *testing.T) {
	framesTheme := framesTheme(t)
	for _, s := range everyScenario(t) {
		if s.Size != harnessSize {
			t.Errorf("%s is made for %s, want the frames' %s", s.Name, s.Size, harnessSize)
		}
		if s.theme != framesTheme {
			t.Errorf("%s is drawn in another theme than the frames' %s", s.Name, FramesThemeSlug)
		}
	}
}

// Each scenario is played by a tape of its name, so walked, and the tests that
// walk every scenario, play what its recording shows.
func TestEveryScenarioIsPlayedByATapeOfItsName(t *testing.T) {
	for _, name := range ScenarioNames() {
		if l := readTape(t, name).launched(t); l != scenarioIn(name) {
			t.Errorf("demo/%s.tape plays %s, want the %s scenario", name, l, name)
		}
	}
}

// A scenario's marks turn as the picker's do, in real time.
func TestAScenariosMarksSpinAsItPlays(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := playScenario(t, scenarioNamed(t, "portal-tour"), harnessSize)
		p.until(time.Second)
		was := p.screen()
		p.until(time.Second + 80*time.Millisecond)
		if is := p.screen(); is == was || stilled(is) != stilled(was) {
			t.Errorf("80 ms on, the screen went from\n%s\nto\n%s\nwant its marks that spin turned, and nothing else", was, is)
		}
	})
}

func TestEveryScenarioPlaysTheSameWayTwice(t *testing.T) {
	const step = 250 * time.Millisecond
	for _, s := range everyScenario(t) {
		t.Run(s.Name, func(t *testing.T) {
			var plays [2][]string
			for i := range plays {
				synctest.Test(t, func(t *testing.T) {
					walked(t, s, step, func(_ time.Duration, p *player) {
						plays[i] = append(plays[i], p.screen())
					})
				})
			}
			if len(plays[0]) == 0 || len(plays[0]) != len(plays[1]) {
				t.Fatalf("played %d screens, then %d, want the same, more than none", len(plays[0]), len(plays[1]))
			}
			for i := range plays[0] {
				if plays[0][i] != plays[1][i] {
					t.Fatalf("%s into it, the screen played\n%s\nthen\n%s\nwant the same each time", time.Duration(i)*step, plays[0][i], plays[1][i])
				}
			}
			if slices.Equal(slices.Compact(slices.Clone(plays[0])), plays[0][:1]) {
				t.Error("every screen it played is the same, want the walk to move it")
			}
		})
	}
}

// An act's bootstrap reaches the loading page in the order it happens,
// ending in the complete, which the receiver needs to end, at the moment the
// restore lands.
func TestEveryActsBootEndsInItsCompleteAsItsRestoreLands(t *testing.T) {
	for _, s := range everyScenario(t) {
		for i, a := range s.acts() {
			if len(a.boot) == 0 {
				if a.restoredAt != 0 {
					t.Errorf("%s's act %d restores at %s with no bootstrap, want its sessions listed from the start", s.Name, i+1, a.restoredAt)
				}
				continue
			}
			if !slices.IsSortedFunc(a.boot, func(a, b bootCue) int { return int(a.at - b.at) }) {
				t.Errorf("%s's act %d has its bootstrap out of order", s.Name, i+1)
			}
			last := a.boot[len(a.boot)-1]
			if _, ok := last.msg.(tui.BootstrapCompleteMsg); !ok || last.at != a.restoredAt {
				t.Errorf("%s's act %d has its bootstrap end %T at %s, want its complete as its restore lands, at %s", s.Name, i+1, last.msg, last.at, a.restoredAt)
			}
		}
	}
}

// acts are the scenario's acts, in turn.
func (s Scenario) acts() []act {
	if s.restart == nil {
		return []act{s.act}
	}
	return []act{s.act, s.restart.then}
}

func TestTheLoadingScenarioMatchesTheLoadingFrame(t *testing.T) {
	want, err := os.ReadFile(filepath.Join(framesDir, "loading-screen-120x40.txt"))
	if err != nil {
		t.Fatalf("read the loading frame: %v", err)
	}
	synctest.Test(t, func(t *testing.T) {
		p := playScenario(t, scenarioNamed(t, "loading"), harnessSize)
		p.until(offset(1.35))
		if got := p.screen(); got != string(want) {
			t.Errorf("at 2 of 3, the screen is\n%s\nwant the loading frame\n%s", got, want)
		}
	})
}

// After a restart only the sessions whose resume commands are eager run: the
// loading page counts them alone, and the list has every other asleep.
func TestTheLoadingScenarioBringsBackOnlyTheEagerSessions(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := playScenario(t, scenarioNamed(t, "loading"), harnessSize)
		p.until(offset(loadingCompletes) - time.Millisecond)
		if screen := p.screen(); !strings.Contains(screen, tui.LabelRestoringSessions) || strings.Contains(screen, "asleep") {
			t.Errorf("as the restore lands, the screen is\n%s\nwant the loading page still", screen)
		}
		p.until(offset(loadingCompletes))
		if screen := p.screen(); !strings.Contains(screen, "3 running · 40 asleep") {
			t.Fatalf("restored, the screen is\n%s\nwant the list, all but three asleep", screen)
		}
	})
	eager := map[string]bool{}
	for _, s := range eagerSessions() {
		eager[s.Name] = true
	}
	for _, s := range loadingWorld().Lister.sessions {
		if s.Asleep == eager[s.Name] {
			t.Errorf("%s is asleep %t, and eager %t", s.Name, s.Asleep, eager[s.Name])
		}
	}
}

// A session a scenario opens is on the screen until Alt+D goes back to the picker,
// on that session, which the opening woke, as a snooze puts it to sleep.
func TestAScenariosSessionsStayAsItLeavesThem(t *testing.T) {
	altD := tea.KeyPressMsg{Code: 'd', Mod: tea.ModAlt}
	found := append(finding("docs"), keyEnter())
	synctest.Test(t, func(t *testing.T) {
		p := playScenario(t, scenarioNamed(t, "portal-tour"), harnessSize)
		p.press(offset(1), append(slices.Clone(found), keyRune('z'))...)
		p.press(offset(2), append([]tea.KeyPressMsg{keyEsc}, found...)...)
		if row := rowNaming(p.highlighted(), snoozed+" "); !strings.Contains(row, "▌ ⏾ ") {
			t.Fatalf("snoozed and found, its row reads %q, want it asleep", row)
		}
		p.press(offset(6), keyEnter())
		if screen := p.screen(); !strings.HasPrefix(screen, " ❯ Write up how we take a payment") {
			t.Fatalf("opened, the screen is\n%s\nwant what was saved of it", screen)
		}
		p.press(offset(8), keyRune('q'), altD)
		if row := rowNaming(p.highlighted(), snoozed); !strings.Contains(row, "▌ ← ") {
			t.Errorf("back in the picker, its row reads %q, want the cursor on it, awake", row)
		}
		if p.quit {
			t.Error("a key typed in the session quit the play")
		}
		p.press(offset(9), keyRune('q'))
		if !p.quit {
			t.Error("q in the picker it went back to doesn't quit")
		}
	})
	synctest.Test(t, func(t *testing.T) {
		p := playScenario(t, scenarioNamed(t, "portal-tour"), harnessSize)
		p.press(offset(1), found...)
		before := rowNaming(p.highlighted(), snoozed)
		if !strings.Contains(before, "▌ ← ") {
			t.Fatalf("found, its row reads %q, want it waiting", before)
		}
		p.press(offset(2), keyEnter())
		p.press(offset(2.1), altD, keyEsc)
		if row := rowNaming(p.highlighted(), snoozed); !strings.Contains(row, "▌ ← ") {
			t.Errorf("opened and left, its row reads %q, want it waiting still", row)
		}
	})
	synctest.Test(t, func(t *testing.T) {
		p := playScenario(t, scenarioNamed(t, "portal-tour"), harnessSize)
		p.press(offset(1), keyEnter())
		if screen := p.screen(); !strings.Contains(screen, "Shall I fix the basket too?") {
			t.Errorf("one running opened, the screen is\n%s\nwant it as it is", screen)
		}
		p.press(offset(2), tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl})
		if !p.quit {
			t.Error("Ctrl+C in a session doesn't end the play")
		}
	})
}

// rowNaming is the screen's row naming the session, or empty where none does.
func rowNaming(screen, name string) string {
	for row := range strings.Lines(screen) {
		if strings.Contains(row, " "+name) {
			return strings.TrimSuffix(row, "\n")
		}
	}
	return ""
}

// The themes scenario previews each built-in as the card's highlight reaches it,
// in its own palette, and Esc goes back to the theme it's drawn in.
func TestTheThemesScenarioPreviewsEachBuiltIn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		s := scenarioNamed(t, "themes")
		var shown []string
		walked(t, s, 250*time.Millisecond, func(_ time.Duration, p *player) {
			slug := canvasSlug(t, p.drawn)
			if len(shown) == 0 || shown[len(shown)-1] != slug {
				shown = append(shown, slug)
			}
		})
		// Up to the first of the dark ones, down to the last of the light, and back.
		var want []string
		for rows := 0; rows > -8; rows-- {
			want = append(want, builtinFrom(FramesThemeSlug, rows))
		}
		for rows := -8; rows <= 7; rows++ {
			want = append(want, builtinFrom(FramesThemeSlug, rows))
		}
		want = append(want, FramesThemeSlug)
		if !slices.Equal(shown, want) {
			t.Errorf("the screen is drawn in %q in turn, want %q", shown, want)
		}
	})
}

// canvasSlug is the built-in whose canvas the view paints.
func canvasSlug(t *testing.T, v tea.View) string {
	t.Helper()
	for slug, th := range builtins() {
		if v.BackgroundColor != nil && sameColour(th.Canvas.Color(), v.BackgroundColor) {
			return slug
		}
	}
	t.Fatalf("the view paints %v, no built-in's canvas", v.BackgroundColor)
	return ""
}

// builtinFrom is the built-in so many rows below the one named on the themes card, or
// above it, going round.
func builtinFrom(slug string, rows int) string {
	palettes := maps.Collect(builtins())
	listed := slices.SortedFunc(maps.Keys(palettes), func(a, b string) int {
		return cmp.Or(cmp.Compare(palettes[b].Mode(), palettes[a].Mode()), strings.Compare(a, b))
	})
	at := slices.Index(listed, slug) + rows + len(listed)
	return listed[at%len(listed)]
}

// unplayed is the act on a stage whose clock stands still, no session on it.
func unplayed(a act) *stage { return a.stagedOn(nil, func() time.Duration { return 0 }) }

// A scenario's own theme source is the picker's, opened on the keys it gives, for
// the palette the scenario is drawn in.
func TestAScenariosOwnThemeSourceIsThePickers(t *testing.T) {
	nord := themeNamed(t, "nord")
	var asked theme.Theme
	source := fakeThemeSource{palette: nord}
	s := Scenario{Name: "own", Size: harnessSize, act: act{world: tourWorld}, theme: nord, themes: func(palette theme.Theme) (tui.ThemeSource, theme.RawKeys) {
		asked = palette
		return source, theme.RawKeys{Theme: "nord"}
	}}
	deps := s.deps(s.world(), unplayed(s.act))
	if !reflect.DeepEqual(deps.ThemeSource, source) || deps.ThemeKeys != (theme.RawKeys{Theme: "nord"}) || asked != nord {
		t.Errorf("the picker's source is %#v on %+v, asked for %v, want the scenario's own on its keys, for its palette", deps.ThemeSource, deps.ThemeKeys, asked)
	}
	if deps := scenarioNamed(t, "portal-tour").deps(tourWorld(), unplayed(act{})); deps.ThemeSource != nil {
		t.Errorf("a scenario with no theme source of its own opens the world's, none, not %#v", deps.ThemeSource)
	}
}

// The previewing source keeps every built-in's own palette on its row, and
// resolves to the palette the scenario is drawn in, which it marks.
func TestThePreviewingSourceKeepsEachBuiltInsOwnPalette(t *testing.T) {
	tokyo := themeNamed(t, FramesThemeSlug)
	source, keys := previewingThemes(tokyo)
	_, union := source.Open(keys)
	palettes := maps.Collect(builtins())
	if len(union.Rows) != len(palettes) {
		t.Fatalf("the card lists %d rows, want the %d built-ins", len(union.Rows), len(palettes))
	}
	for _, row := range union.Rows {
		if row.Theme != palettes[row.Slug] {
			t.Errorf("the row of %s carries another palette than its own", row.Slug)
		}
	}
	resolution, err := source.Resolve(theme.Enumeration{}, keys)
	if err != nil || keys.Theme != FramesThemeSlug || len(resolution.Slots) != 1 || resolution.Slots[0].Theme != tokyo || resolution.Slots[0].Resolved != FramesThemeSlug {
		t.Errorf("it resolves to %+v (%v) on %+v, want %s, fixed", resolution.Slots, err, keys, FramesThemeSlug)
	}
	if _, keys := previewingThemes(themeWithCanvas(tokyo, "#102030")); keys.Theme != "" {
		t.Errorf("a palette that is no built-in marks %q, want none", keys.Theme)
	}
}

// themeNamed is the built-in with the given slug.
func themeNamed(t *testing.T, slug string) theme.Theme {
	t.Helper()
	result, rejection, found := theme.NewSilentLoader().LoadBuiltin(slug)
	if !found || rejection != nil {
		t.Fatalf("the built-in %s doesn't load: %v", slug, rejection)
	}
	return result.Theme
}

// themeWithCanvas is th painted on another canvas.
func themeWithCanvas(th theme.Theme, canvas string) theme.Theme {
	th.Canvas.Value = canvas
	return th
}

// redirected are the environment's paths a write could reach: home and every
// path Portal's config and state resolve from.
func redirected() []string {
	return append([]string{"HOME", "XDG_STATE_HOME", "XDG_DATA_HOME", "XDG_CACHE_HOME"}, xdg.Variables()...)
}

// No scenario reaches a terminal, a session, a spawn or a file, in any of its acts: each
// seam that would is left as a fixture leaves it, nil, and a scenario walked through, and
// every key that writes elsewhere pressed on each act's list, writes nothing where home
// and the config resolve.
func TestNoScenarioWritesOrReachesTheSystem(t *testing.T) {
	for _, s := range everyScenario(t) {
		t.Run(s.Name, func(t *testing.T) {
			root := t.TempDir()
			for _, name := range redirected() {
				t.Setenv(name, filepath.Join(root, name))
			}
			synctest.Test(t, func(t *testing.T) { walked(t, s, time.Second, func(time.Duration, *player) {}) })
			for i, a := range s.acts() {
				t.Run(fmt.Sprintf("act %d", i+1), func(t *testing.T) {
					checkNoSeamReachesTheSystem(t, s.deps(a.world(), unplayed(a)))
					alone := s
					alone.act, alone.restart = a, nil
					synctest.Test(t, func(t *testing.T) { pressEveryWritingKey(t, alone) })
				})
			}
			if entries, err := os.ReadDir(root); err != nil || len(entries) > 0 {
				t.Errorf("played, %s wrote %v (%v) where home and the config resolve, want nothing", s.Name, entries, err)
			}
		})
	}
}

// checkNoSeamReachesTheSystem fails the test where a seam that would reach a terminal, a
// session, a spawn or a file is wired.
func checkNoSeamReachesTheSystem(t *testing.T, deps tui.Deps) {
	t.Helper()
	seams := map[string]any{
		"Detector": deps.Detector, "Resolve": deps.Resolve, "SpawnExe": deps.SpawnExe, "AckChannel": deps.AckChannel,
		"SpawnEnv": deps.SpawnEnv, "Presence": deps.Presence, "DirRunner": deps.DirRunner,
		"ModePersister": deps.ModePersister, "ThemePersister": deps.ThemePersister,
		"CreateFatal": deps.CreateFatal,
	}
	for name, seam := range seams {
		if v := reflect.ValueOf(seam); v.IsValid() && !v.IsZero() {
			t.Errorf("%s is wired, want it nil", name)
		}
	}
}

// pressEveryWritingKey presses, on the scenario's list, each key that in Portal writes
// something, or starts it.
func pressEveryWritingKey(t *testing.T, s Scenario) {
	t.Helper()
	p := playScenario(t, s, harnessSize)
	p.until(s.restoredAt + 2*time.Second)
	pressOnTheList := func(keys ...tea.KeyPressMsg) {
		t.Helper()
		if screen := p.screen(); !strings.Contains(screen, "P O R T A L") || !strings.Contains(screen, "n new") {
			t.Fatalf("the screen is\n%s\nwant the list, to press the keys on", screen)
		}
		p.press(time.Since(p.start)+time.Second, keys...)
	}
	pressOnTheList(keySpace, keySpace, keyRune('k'), keyRune('y'), keyRune('r'), keyRune('z'), keyEnter(), keyRune('z'), keyRune('s'))
	if s.themes != nil {
		pressOnTheList(keyRune('t'), keyEnter(), keyEsc)
	}
	pressOnTheList(keyRune('m'), keyEsc)
	pressOnTheList(keyRune('n'), keyEnter())
	if opened := p.scenarioModel().opened; opened == nil || !strings.HasSuffix(opened.name, madeID) {
		t.Errorf("the card started no session: the screen is\n%s", p.screen())
	}
}

// toolNames are the tools no demo may name: Portal's resume is generic.
var toolNames = []string{"claude", "fable", "brewed", "codex", "cursor", "aider"}

// screens are every screen the scenario has its sessions show, in each of its acts.
func (s Scenario) screens() []string {
	var screens []string
	for _, a := range s.acts() {
		screens = slices.AppendSeq(screens, maps.Values(a.histories))
		for _, beats := range a.beats {
			for _, b := range beats {
				screens = append(screens, b.screen(10*time.Second, ""))
			}
		}
	}
	return screens
}

func TestNoScenarioNamesAToolOrAnythingPersonal(t *testing.T) {
	for _, s := range everyScenario(t) {
		fx := s.world()
		said := append(s.screens(), s.Name)
		for _, session := range fx.Lister.sessions {
			said = append(said, session.Name, session.Label)
			if !strings.HasPrefix(session.Dir, fixtureHome+"/") {
				t.Errorf("%s's session %s is in %s, want it under the fixtures' home, %s", s.Name, session.Name, session.Dir, fixtureHome)
			}
		}
		for _, p := range fx.projectStore.projects {
			said = append(said, p.Name, p.Path)
		}
		for _, g := range fx.projectStore.groups {
			said = append(said, g.Name)
		}
		for _, text := range said {
			lower := strings.ToLower(text)
			for _, name := range append([]string{"/users/"}, toolNames...) {
				if strings.Contains(lower, name) {
					t.Errorf("%s says %q, which names %s", s.Name, text, name)
				}
			}
			for _, at := range sourceguardtest.FindPersonalNames(text) {
				t.Errorf("%s shows a name of the developer's own straight after %q", s.Name, text[:at])
			}
		}
	}
}

// Before its restore lands, a scenario lists nothing; from then on, the
// world's sessions.
func TestTheTimedListerListsTheRestoredSessionsFromTheRestore(t *testing.T) {
	var now time.Duration
	elapsed := func() time.Duration { return now }
	sessions := []tui.Session{{Name: "kiln-aws-migration"}, {Name: "loom-p84cXa"}}
	lister := timedLister{elapsed: elapsed, restoredAt: time.Second, from: &fakeLister{sessions: sessions}}

	now = time.Second - time.Nanosecond
	if listed, _ := lister.ListSessions(); len(listed) > 0 {
		t.Errorf("before the restore, it lists %v, want none", listed)
	}
	now = time.Second
	if listed, _ := lister.ListSessions(); !slices.Equal(listed, sessions) {
		t.Errorf("restored, it lists %v, want %v", listed, sessions)
	}
}

// The receiver hands each event over at its moment, and once past the
// complete, answers nil at once rather than blocking, as the fixtures' does.
func TestTheBootReceiverEndsAtItsComplete(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		start := time.Now()
		r := &bootReceiver{elapsed: func() time.Duration { return time.Since(start) }, cues: []bootCue{checks(0.25), completes(1)}}
		for _, want := range []struct {
			msg tea.Msg
			at  time.Duration
		}{
			{msg: tui.BootstrapProgressMsg{Index: checkZmxStep}, at: offset(0.25)},
			{msg: tui.BootstrapCompleteMsg{}, at: time.Second},
			{msg: nil, at: time.Second},
		} {
			if msg := r.receive(); !reflect.DeepEqual(msg, want.msg) || time.Since(start) != want.at {
				t.Errorf("received %#v at %s, want %#v at %s", msg, time.Since(start), want.msg, want.at)
			}
		}
	})
}
