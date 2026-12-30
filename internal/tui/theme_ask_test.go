package tui

import (
	"errors"
	"maps"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/theme"
)

func (p *themePicker) asked() bool { return p.modal == modalThemes }

// The card that comes up by itself is the one t opens, but for a line that says why.
func TestTheThemesComeUpInAModeWithNoneSaved(t *testing.T) {
	const first = "One for dark and one for light."
	for name, tt := range map[string]struct {
		keys       theme.RawKeys
		reply      *tea.BackgroundColorMsg
		title, why string
		on         string
	}{
		"the first time of all, in the dark":       {reply: &darkBg, title: "Pick your theme", why: first, on: theme.StarterDarkSlug},
		"the first time of all, a silent terminal": {title: "Pick your theme", why: first, on: theme.StarterDarkSlug},
		"the first time of all, in the light":      {reply: &lightBg, title: "Pick your theme", why: first, on: theme.StarterLightSlug},
		"light, with one for dark": {
			keys: theme.RawKeys{Dark: "nord"}, reply: &lightBg, on: theme.StarterLightSlug,
			title: "Themes", why: "Your terminal is light now. Pick a theme for it.",
		},
		"dark, with one for light": {
			keys: theme.RawKeys{Light: "own"}, reply: &darkBg, on: theme.StarterDarkSlug,
			title: "Themes", why: "Your terminal is dark now. Pick a theme for it.",
		},
	} {
		t.Run(name, func(t *testing.T) {
			stage := themeStage{keys: tt.keys, reply: tt.reply, own: map[string]string{"own": ownLight, "broken": "nonsense"}}
			p := stage.open(t)
			if !p.asked() || p.on() != tt.on || !p.wears(t, tt.on) {
				t.Fatalf("%v is open on %q, want the themes on %s:\n%s", p.modal, p.on(), tt.on, drawn(p.Model))
			}
			said, marks := strings.Join(p.rows(), " "), p.marked()
			if !strings.Contains(said, tt.title+" "+tt.why) {
				t.Errorf("the card says\n%s\nwant %q over %q", said, tt.title, tt.why)
			}

			stage.deps = func(d *Deps) { d.ThemePersister = nil }
			opened := stage.card(t)
			want := strings.Replace(strings.Join(opened.rows(), " "), "Themes", tt.title+" "+tt.why, 1)
			if said != want || !maps.Equal(marks, opened.marked()) {
				t.Errorf("the card says\n%s\nwant, as t opens it but for why,\n%s", said, want)
			}
		})
	}
}

func TestTheThemesAreAskedOfOnce(t *testing.T) {
	p := themeStage{keys: theme.RawKeys{Dark: "nord"}, reply: &lightBg}.open(t)
	p.press(keyEsc)
	p.askForTheme()
	if p.asked() {
		t.Error("they come up again for a mode that now has one")
	}
}

// Portal asks over its plain list as it opens, or not at all.
func TestWhenTheThemesDontComeUp(t *testing.T) {
	seeded := func(seed CaptureSeeds) func(*Deps) { return func(d *Deps) { d.Capture = seed } }
	for name, stage := range map[string]themeStage{
		"one for the mode":               {keys: theme.RawKeys{Dark: "nord"}},
		"one for the mode that has gone": {keys: theme.RawKeys{Dark: "gone"}},
		"one fixed":                      {keys: theme.RawKeys{Theme: "nord"}},
		"no colour":                      {deps: func(d *Deps) { d.NoColor = true }},
		"nowhere to save one":            {deps: func(d *Deps) { d.ThemePersister = nil }},
		"settings that can't be read":    {deps: func(d *Deps) { d.ThemesUnread = true }},
		"no themes to offer":             {deps: func(d *Deps) { d.ThemeSource = nil }},
		"a filter it opened with":        {deps: func(d *Deps) { d.InitialFilter = "br" }},
		"a search it opened with":        {deps: func(d *Deps) { d.Search = &SearchForm{Term: "br"} }},
		"a command to start":             {deps: func(d *Deps) { d.Command = []string{"make"} }},
		"a pick under way":               {deps: seeded(CaptureSeeds{MultiSelect: []string{"alpha"}})},
		"an open under way":              {deps: seeded(CaptureSeeds{Opening: "alpha"})},
	} {
		t.Run(name, func(t *testing.T) {
			if p := stage.open(t); p.asked() {
				t.Errorf("the themes are up:\n%s", drawn(p.Model))
			}
		})
	}

	for name, over := range map[string]func(*Model){
		"a failure to be told of": func(m *Model) { m.failures.add(errors.New("alpha has ended")) },
		"a kill prompt":           func(m *Model) { *m, _ = pressKeys(*m, press('k')) },
		"a card":                  func(m *Model) { *m, _ = pressKeys(*m, press('?')) },
		"one group alone":         func(m *Model) { m.alone.on = true },
		"the way out":             func(m *Model) { m.leaving = true },
	} {
		t.Run(name, func(t *testing.T) {
			p := themeStage{keys: starters, deps: func(d *Deps) { d.Killer = &killerStub{} }}.open(t)
			p.moveSessionCursor("alpha")
			p.themeState.keys = theme.RawKeys{}
			over(&p.Model)
			was := p.modal
			if p.askForTheme(); p.modal != was {
				t.Errorf("the themes are up over it:\n%s", drawn(p.Model))
			}
		})
	}

	t.Run("the user has begun on something", func(t *testing.T) {
		p := themeStage{}.build(t)
		p.Model = deliver(t, p.Model, darkBg)
		p.Model = deliver(t, p.Model, SessionsMsg{Sessions: stepSessions("alpha", "bravo")})
		p.press(press('?'), keyEsc)
		if !p.begun {
			t.Fatal("setup: nothing begun")
		}
		if p.settle(t, &darkBg); p.asked() {
			t.Error("the themes are up over what they began")
		}
	})
	t.Run("once the list has been up", func(t *testing.T) {
		p := themeStage{keys: theme.RawKeys{Dark: "nord"}}.open(t)
		p.themeState.keys = theme.RawKeys{}
		if p.Model = deliver(t, p.Model, SessionsMsg{Sessions: stepSessions("alpha")}); p.asked() {
			t.Error("the themes are up over a list that was up already")
		}
	})
}

// The first list is drawn, or the terminal says which mode it is in, whichever is last.
func TestTheThemesComeUpOnceTheListIsUpAndTheModeKnown(t *testing.T) {
	sessions, projects := SessionsMsg{Sessions: stepSessions("alpha")}, ProjectsLoadedMsg{}
	for name, msgs := range map[string][]tea.Msg{
		"the mode last": {sessions, projects, lightBg},
		"the list last": {lightBg, sessions, projects},
	} {
		t.Run(name, func(t *testing.T) {
			p := themeStage{}.build(t)
			for i, msg := range msgs {
				if p.asked() {
					t.Fatalf("up with %d still to come", len(msgs)-i)
				}
				p.Model = deliver(t, p.Model, msg)
			}
			if !p.asked() || p.on() != theme.StarterLightSlug {
				t.Errorf("up %v on %q, want it for light", p.asked(), p.on())
			}
		})
	}
	t.Run("behind a loading page, only once that has gone", func(t *testing.T) {
		p := themeStage{deps: func(d *Deps) { d.ProgressReceiver = idleBootstrap }}.build(t)
		if p.settle(t, &darkBg); p.asked() {
			t.Fatal("up behind the loading page")
		}
		p.Model = deliver(t, p.Model, LoadingMinElapsedMsg{})
		p.Model = deliver(t, p.Model, BootstrapCompleteMsg{})
		p.Model = deliver(t, p.Model, SessionsMsg{Sessions: stepSessions("alpha"), afterRestore: true})
		if !p.asked() {
			t.Errorf("not up once it had:\n%s", drawn(p.Model))
		}
	})
}

// It comes up by itself, so a key on its way to the list picks no theme.
func TestAKeyOnItsWayPicksNoTheme(t *testing.T) {
	now := testNow
	p := themeStage{}.build(t)
	p.now = func() time.Time { return now }
	p.Model = deliver(t, p.Model, SessionsMsg{Sessions: stepSessions("alpha", "bravo")})
	p.Model = deliver(t, p.Model, ProjectsLoadedMsg{})
	p.Model = deliver(t, p.Model, darkBg)
	on := p.on()
	if p.press(down(), keyEnter, keyEsc); !p.asked() || p.on() != on || p.persister.saves > 0 || p.Selected() != "" {
		t.Fatalf("up %v, on %q, %v saved, %q opened", p.asked(), p.on(), p.file(t), p.Selected())
	}
	now = now.Add(moveSettle)
	if p.press(keyEnter); !p.asked() || p.persister.saves != 1 {
		t.Errorf("a moment on, Enter saved %v", p.file(t))
	}
}
