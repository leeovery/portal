package tui

import (
	"errors"
	"maps"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/theme"
)

const (
	ownNight = "own-night"
	ownDay   = "own-day"
)

var ownThemes = map[string]string{ownNight: ownDark, ownDay: ownLight, "broken": "nonsense"}

// marksOf is what each theme is marked where config.json holds keys: that and no more.
func marksOf(keys theme.RawKeys) map[string]string {
	marks := map[string]string{}
	switch {
	case keys.Theme != "":
		return map[string]string{keys.Theme: "fixed"}
	case keys.Light != "" && keys.Light == keys.Dark:
		return map[string]string{keys.Light: "both"}
	}
	if keys.Light != "" {
		marks[keys.Light] = "light"
	}
	if keys.Dark != "" {
		marks[keys.Dark] = "dark"
	}
	return marks
}

func (p *themePicker) bottom() string { return p.rows()[len(p.rows())-2] }

// Every state of the file, with Return on a dark theme and a light one: what it is called,
// what the file then holds, and that the marks are that.
func TestReturnOnATheme(t *testing.T) {
	const (
		dark, light     = theme.StarterDarkSlug, theme.StarterLightSlug
		forDark, forLit = "use for dark", "use for light"
		fix             = "make fixed"
	)
	type result struct {
		called string
		file   theme.RawKeys
	}
	for name, tt := range map[string]struct {
		file    theme.RawKeys
		onDark  result // On ownNight.
		onLight result // On ownDay.
	}{
		"nothing": {
			onDark:  result{forDark, theme.RawKeys{Light: light, Dark: ownNight}},
			onLight: result{forLit, theme.RawKeys{Light: ownDay, Dark: dark}},
		},
		"a pair of others": {
			file:    theme.RawKeys{Light: light, Dark: "nord"},
			onDark:  result{forDark, theme.RawKeys{Light: light, Dark: ownNight}},
			onLight: result{forLit, theme.RawKeys{Light: ownDay, Dark: "nord"}},
		},
		"both of them": {
			file:    theme.RawKeys{Light: ownDay, Dark: ownNight},
			onDark:  result{fix, theme.RawKeys{Theme: ownNight, Light: ownDay, Dark: ownNight}},
			onLight: result{fix, theme.RawKeys{Theme: ownDay, Light: ownDay, Dark: ownNight}},
		},
		"the dark half alone": {
			file:    theme.RawKeys{Dark: ownNight},
			onDark:  result{fix, theme.RawKeys{Theme: ownNight, Dark: ownNight}},
			onLight: result{forLit, theme.RawKeys{Light: ownDay, Dark: ownNight}},
		},
		"the light half alone": {
			file:    theme.RawKeys{Light: ownDay},
			onDark:  result{forDark, theme.RawKeys{Light: ownDay, Dark: ownNight}},
			onLight: result{fix, theme.RawKeys{Theme: ownDay, Light: ownDay}},
		},
		// By hand, each the theme of the mode it doesn't suit.
		"the pair crossed": {
			file:    theme.RawKeys{Light: ownNight, Dark: ownDay},
			onDark:  result{forDark, theme.RawKeys{Light: ownNight, Dark: ownNight}},
			onLight: result{forLit, theme.RawKeys{Light: ownDay, Dark: ownDay}},
		},
		"the dark one for both": {
			file:    theme.RawKeys{Light: ownNight, Dark: ownNight},
			onDark:  result{fix, theme.RawKeys{Theme: ownNight, Light: ownNight, Dark: ownNight}},
			onLight: result{forLit, theme.RawKeys{Light: ownDay, Dark: ownNight}},
		},
		"another fixed": {
			file:    theme.RawKeys{Theme: "nord"},
			onDark:  result{fix, theme.RawKeys{Theme: ownNight}},
			onLight: result{fix, theme.RawKeys{Theme: ownDay}},
		},
		"another fixed over the two of them": {
			file:    theme.RawKeys{Theme: "nord", Light: ownDay, Dark: ownNight},
			onDark:  result{fix, theme.RawKeys{Theme: ownNight, Light: ownDay, Dark: ownNight}},
			onLight: result{fix, theme.RawKeys{Theme: ownDay, Light: ownDay, Dark: ownNight}},
		},
		"the dark one fixed": {
			file:    theme.RawKeys{Theme: ownNight},
			onDark:  result{"dark only", theme.RawKeys{Light: light, Dark: ownNight}},
			onLight: result{fix, theme.RawKeys{Theme: ownDay}},
		},
		"the dark one fixed over another pair": {
			file:    theme.RawKeys{Theme: ownNight, Light: ownDay, Dark: "nord"},
			onDark:  result{"dark only", theme.RawKeys{Light: ownDay, Dark: ownNight}},
			onLight: result{fix, theme.RawKeys{Theme: ownDay, Light: ownDay, Dark: "nord"}},
		},
		"the light one fixed over another pair": {
			file:    theme.RawKeys{Theme: ownDay, Light: light, Dark: "nord"},
			onDark:  result{fix, theme.RawKeys{Theme: ownNight, Light: light, Dark: "nord"}},
			onLight: result{"light only", theme.RawKeys{Light: ownDay, Dark: "nord"}},
		},
		"one that can't be used": {
			file:    theme.RawKeys{Light: light, Dark: "broken"},
			onDark:  result{forDark, theme.RawKeys{Light: light, Dark: ownNight}},
			onLight: result{forLit, theme.RawKeys{Light: ownDay, Dark: "broken"}},
		},
		"one that can't be used, fixed": {
			file:    theme.RawKeys{Theme: "broken"},
			onDark:  result{fix, theme.RawKeys{Theme: ownNight}},
			onLight: result{fix, theme.RawKeys{Theme: ownDay}},
		},
	} {
		for on, want := range map[string]result{ownNight: tt.onDark, ownDay: tt.onLight} {
			t.Run(name+", on "+on, func(t *testing.T) {
				p := themeStage{keys: tt.file, own: ownThemes}.open(t)
				if p.modal == modalNone {
					p.press(press('t'))
				}
				if got := p.marked(); !maps.Equal(got, marksOf(tt.file)) {
					t.Errorf("marked %v before, want %v", got, marksOf(tt.file))
				}
				p.to(t, on)
				if want := "⏎ " + want.called + " ↑↓ move esc done"; p.bottom() != want {
					t.Errorf("the bottom line is %q, want %q", p.bottom(), want)
				}
				active := p.themeState.active
				if cmd := p.press(keyEnter); cmd != nil || p.modal != modalThemes || p.on() != on || p.themeState.active != active {
					t.Errorf("%v is up on %q, want the card left on %s", p.modal, p.on(), on)
				}
				if got := p.file(t); got != want.file || p.persister.saves != 1 {
					t.Errorf("the file holds %+v after %d saves, want %+v after one", got, p.persister.saves, want.file)
				}
				if got := p.marked(); !maps.Equal(got, marksOf(want.file)) {
					t.Errorf("marked %v, want %v", got, marksOf(want.file))
				}
			})
		}
	}
}

func TestReturnGoesRoundFromPickedToFixedAndBack(t *testing.T) {
	p := themeStage{keys: theme.RawKeys{Light: ownDay, Dark: "nord"}, own: ownThemes}.card(t)
	p.to(t, ownNight)
	picked := theme.RawKeys{Light: ownDay, Dark: ownNight}
	// Two at once, as a terminal may hand them over.
	if p.press(keyEnter, keyEnter); p.file(t) != picked.Fixed(ownNight) {
		t.Errorf("twice pressed, the file holds %+v, want %+v", p.file(t), picked.Fixed(ownNight))
	}
	if p.press(keyEnter); p.file(t) != picked {
		t.Errorf("pressed again, the file holds %+v, want %+v", p.file(t), picked)
	}
	if p.press(keyEsc); p.persister.saves != 3 || p.themeState.active.Canvas.Value != ownDark {
		t.Errorf("closed, %d saves, in %s; want three, in the one picked", p.persister.saves, themeLabel(p.themeState.active))
	}
}

// Each Return writes what it is of alone, over the file as another Portal has left it
// since this one read it, and the marks are then the file's.
func TestReturnLeavesWhatAnotherPortalSaved(t *testing.T) {
	pair := theme.RawKeys{Light: theme.StarterLightSlug, Dark: "nord"}
	for name, tt := range map[string]struct {
		read, since theme.RawKeys
		on          string
		want        theme.RawKeys
	}{
		"a pick, the other half changed":    {pair, pair.With(theme.MemberLight, ownDay), ownNight, theme.RawKeys{Light: ownDay, Dark: ownNight}},
		"a pick, the other half now picked": {theme.RawKeys{Dark: "nord"}, pair.With(theme.MemberLight, ownDay), ownNight, theme.RawKeys{Light: ownDay, Dark: ownNight}},
		"a pick, one fixed":                 {pair, pair.Fixed("horizon"), ownNight, theme.RawKeys{Theme: "horizon", Light: theme.StarterLightSlug, Dark: ownNight}},
		"a fix, the pair changed":           {pair, theme.RawKeys{Light: ownDay, Dark: ownNight}, "nord", theme.RawKeys{Theme: "nord", Light: ownDay, Dark: ownNight}},
		"a pair again, another fixed":       {pair.Fixed(ownNight), pair.Fixed("horizon"), ownNight, theme.RawKeys{Theme: "horizon", Light: theme.StarterLightSlug, Dark: ownNight}},
		"a pair again, a half changed":      {pair.Fixed(ownNight), pair.Fixed(ownNight).With(theme.MemberLight, ownDay), ownNight, theme.RawKeys{Light: ownDay, Dark: ownNight}},
	} {
		t.Run(name, func(t *testing.T) {
			p := themeStage{keys: tt.read, own: ownThemes}.open(t)
			if p.modal == modalNone {
				p.press(press('t'))
			}
			p.writes(t, tt.since)
			p.to(t, tt.on)
			p.press(keyEnter)
			if got := p.file(t); got != tt.want {
				t.Errorf("the file holds %+v, want %+v", got, tt.want)
			}
			if got := p.marked(); !maps.Equal(got, marksOf(tt.want)) {
				t.Errorf("marked %v, want %v", got, marksOf(tt.want))
			}
		})
	}
}

func TestAThemeThatCantBeSaved(t *testing.T) {
	errDisk := errors.New("read-only file system")
	for name, tt := range map[string]struct {
		keys    theme.RawKeys
		on      string
		inForce string
	}{
		"picked":  {theme.RawKeys{Light: ownDay, Dark: "nord"}, "horizon", "nord"},
		"fixed":   {theme.RawKeys{Light: ownDay, Dark: "nord"}, "nord", "nord"},
		"moved":   {theme.RawKeys{Theme: "nord"}, "horizon", "nord"},
		"unfixed": {theme.RawKeys{Theme: "nord", Light: ownDay, Dark: "horizon"}, "nord", "nord"},
	} {
		t.Run(name, func(t *testing.T) {
			p := themeStage{keys: tt.keys, own: ownThemes}.card(t)
			p.to(t, tt.on)
			called := p.bottom()
			p.persister.err = errDisk
			if p.press(keyEnter); !p.says("⚠ "+themeNotSaved) || p.bottom() != called || p.on() != tt.on {
				t.Errorf("want it said, and the card as it was:\n%s", drawn(p.Model))
			}
			if got := p.marked(); !maps.Equal(got, marksOf(tt.keys)) || p.file(t) != tt.keys {
				t.Errorf("marked %v, the file holding %+v, want both as they were", got, p.file(t))
			}
			p.Model = resizedTo(t, p.Model, 100, 30)
			if !p.says(themeNotSaved) {
				t.Error("a new size took it down")
			}
			if p.press(up()); p.says(themeNotSaved) || p.on() == tt.on {
				t.Errorf("after ↑ it is said still, or the highlight is still on %q", p.on())
			}
			if cmd := p.press(keyEsc); cmd == nil || p.flashText != themeNotSavedFlash || !p.wears(t, tt.inForce) {
				t.Errorf("closed, the page says %q in %s", p.flashText, themeLabel(p.themeState.active))
			}
			if p.press(press('t'), keyEsc); p.flashText != "" {
				t.Errorf("closed again, the page says %q", p.flashText)
			}
		})
	}

	t.Run("is over once one is saved", func(t *testing.T) {
		p := themeStage{keys: theme.RawKeys{Theme: "nord"}}.card(t)
		p.to(t, "horizon")
		p.persister.err = errDisk
		p.press(keyEnter)
		p.persister.err = nil
		if p.press(keyEnter, keyEsc); p.flashText != "" || !p.wears(t, "horizon") {
			t.Errorf("the page says %q in %s, want horizon and nothing said", p.flashText, themeLabel(p.themeState.active))
		}
	})
	t.Run("is said over a filter, which stands", func(t *testing.T) {
		p := themeStage{keys: starters}.open(t)
		p.press(keySlash, press('b'), press('r'), keyEnter, press('t'))
		p.persister.err = errDisk
		if p.press(keyEnter, keyEsc); !strings.Contains(bandText(p.Model), themeNotSavedFlash) || p.sessionList.FilterValue() != "br" {
			t.Errorf("the band says %q, with %q found", bandText(p.Model), p.sessionList.FilterValue())
		}
	})
	t.Run("with nowhere to save one there is nothing to say", func(t *testing.T) {
		p := themeStage{keys: starters, deps: func(d *Deps) { d.ThemePersister = nil }}.card(t)
		p.to(t, "nord")
		if p.press(keyEnter); p.says(themeNotSaved) || p.themeState.keys != starters {
			t.Errorf("what is set is %+v:\n%s", p.themeState.keys, drawn(p.Model))
		}
		if p.press(keyEsc); p.flashText != "" {
			t.Errorf("the page says %q", p.flashText)
		}
	})
}

func TestClosingTheThemes(t *testing.T) {
	unasked := func(d *Deps) { d.Capture.MultiSelect = []string{"alpha"} }
	t.Run("opened by t it saves nothing, whatever isn't saved", func(t *testing.T) {
		p := themeStage{deps: unasked}.card(t)
		if p.press(down(), keyEsc); p.persister.saves > 0 || p.modal != modalNone || !p.wears(t, theme.StarterDarkSlug) {
			t.Errorf("%d saves, in %s", p.persister.saves, themeLabel(p.themeState.active))
		}
	})
	for name, tt := range map[string]struct {
		keys  theme.RawKeys
		reply *tea.BackgroundColorMsg
		press []tea.KeyPressMsg
		since theme.RawKeys
		want  theme.RawKeys
		saves int
	}{
		"opened by itself, the starters":                 {want: starters, saves: 1},
		"opened by itself, the starters whatever's seen": {press: []tea.KeyPressMsg{down(), down()}, want: starters, saves: 1},
		"opened by itself, the starter of the one missing": {
			keys: theme.RawKeys{Dark: "nord"}, reply: &lightBg, want: theme.RawKeys{Light: theme.StarterLightSlug, Dark: "nord"}, saves: 1,
		},
		"opened by itself, nothing more once one's picked": {press: []tea.KeyPressMsg{keyEnter}, want: starters, saves: 1},
		"opened by itself, another having picked since": {
			since: theme.RawKeys{Dark: "nord"}, want: theme.RawKeys{Light: theme.StarterLightSlug, Dark: "nord"}, saves: 1,
		},
		"opened by itself, another having fixed one since": {since: theme.RawKeys{Theme: "nord"}, want: theme.RawKeys{Theme: "nord"}, saves: 1},
	} {
		t.Run(name, func(t *testing.T) {
			p := themeStage{keys: tt.keys, reply: tt.reply}.open(t)
			if p.modal != modalThemes {
				t.Fatal("setup: the themes didn't come up")
			}
			if tt.since != (theme.RawKeys{}) {
				p.writes(t, tt.since)
			}
			p.press(tt.press...)
			if p.press(keyEsc); p.file(t) != tt.want || p.persister.saves != tt.saves || p.modal != modalNone || p.flashText != "" {
				t.Errorf("the file holds %+v after %d saves, want %+v after %d; %v is up, saying %q",
					p.file(t), p.persister.saves, tt.want, tt.saves, p.modal, p.flashText)
			}
			if p.askForTheme(); p.modal != modalNone {
				t.Error("they come up again")
			}
		})
	}

	t.Run("starters that can't be saved are said not to be", func(t *testing.T) {
		p := themeStage{}.open(t)
		p.persister.err = errors.New("read-only file system")
		if cmd := p.press(down(), keyEsc); cmd == nil || p.modal != modalNone || p.flashText != themeNotSavedFlash || !p.wears(t, theme.StarterDarkSlug) {
			t.Errorf("%v is up in %s, saying %q", p.modal, themeLabel(p.themeState.active), p.flashText)
		}
		if p.themeState.keys != (theme.RawKeys{}) {
			t.Errorf("%+v is set, though none is saved", p.themeState.keys)
		}
	})
	t.Run("quitting saves nothing", func(t *testing.T) {
		p := themeStage{}.open(t)
		if cmd := p.press(keyCtrlC); !isQuitCmd(cmd) || p.persister.saves > 0 {
			t.Errorf("control and c quits %v, %d saves", isQuitCmd(cmd), p.persister.saves)
		}
	})
}

// One theme fixed asks nothing of the terminal's mode, so the pair coming back goes by the
// answer that has been in hand all along, whenever it came.
func TestThePairComesBackByTheTerminalsAnswer(t *testing.T) {
	for name, tt := range map[string]struct {
		reply, late *tea.BackgroundColorMsg
		inForce     string
	}{
		"light":                   {reply: &lightBg, inForce: theme.StarterLightSlug},
		"dark":                    {reply: &darkBg, inForce: "nord"},
		"none":                    {inForce: "nord"},
		"light, with the card up": {late: &lightBg, inForce: theme.StarterLightSlug},
	} {
		t.Run(name, func(t *testing.T) {
			p := themeStage{keys: theme.RawKeys{Theme: "nord"}, reply: tt.reply}.card(t)
			startup := p.themeState.startupCanvasHex
			if tt.late != nil {
				p.Model = deliver(t, p.Model, *tt.late)
			}
			if p.themeState.inForceMode() != theme.MemberDark || !p.wears(t, "nord") {
				t.Fatal("setup: the answer has changed something already")
			}
			p.press(keyEnter)
			if p.themeState.startupCanvasHex != startup {
				t.Error("it moved the canvas the exit's guard goes by")
			}
			if p.press(keyEsc); !p.wears(t, tt.inForce) {
				t.Errorf("the list is in %s, want %s", themeLabel(p.themeState.active), tt.inForce)
			}
		})
	}
}

// The arrows go first as the card narrows, and Esc never.
func TestTheThemesNameTheirKeysAsFarAsThereIsRoom(t *testing.T) {
	for w, want := range map[int]string{
		120: "⏎ use for light ↑↓ move esc done",
		46:  "⏎ use for light ↑↓ move esc done",
		45:  "⏎ use for light esc done",
		36:  "⏎ use for light esc done",
		35:  "esc done",
	} {
		p := themeStage{keys: theme.RawKeys{Light: "gone", Dark: "nord"}, w: w}.card(t)
		if p.to(t, theme.StarterLightSlug); p.bottom() != want {
			t.Errorf("%d wide, its keys are %q, want %q", w, p.bottom(), want)
		}
	}
}

func TestThemesDescriptorDispatchParity(t *testing.T) {
	stage := themeStage{keys: starters}
	assertDescriptorDispatchParity(t, "themes", stage.card(t).themesKeys(), map[string]dispatchProbe{
		"⏎": {press: keyEnter, honour: func(t *testing.T) bool {
			p := stage.card(t)
			p.press(keyEnter)
			return p.persister.saves == 1
		}},
		"↑↓": {press: down(), honour: func(t *testing.T) bool {
			p := stage.card(t)
			was := p.on()
			p.press(down())
			return p.on() != was
		}},
		"esc": {press: keyEsc, honour: func(t *testing.T) bool {
			p := stage.card(t)
			p.press(keyEsc)
			return p.modal == modalNone
		}},
	})
}

// The card is of the setting as it is, not as the picker read it, so Return does what the
// bottom line says of the marks there are.
func TestTheThemesOpenOnTheSettingAsItIsNow(t *testing.T) {
	read := theme.RawKeys{Light: ownDay, Dark: "nord"}
	for name, tt := range map[string]struct {
		read, since theme.RawKeys
		on          string
	}{
		"another picked":          {read, theme.RawKeys{Light: ownDay, Dark: ownNight}, ownNight},
		"one fixed":               {read, read.Fixed("horizon"), "horizon"},
		"the pair again":          {read.Fixed("horizon"), read, ownDay},
		"nothing set, by an edit": {read, theme.RawKeys{}, theme.StarterDarkSlug},
	} {
		t.Run(name, func(t *testing.T) {
			// The pair coming back goes by the terminal's answer, which is light there.
			stage := themeStage{keys: tt.read, own: ownThemes}
			if tt.on == ownDay {
				stage.reply = &lightBg
			}
			p := stage.open(t)
			p.writes(t, tt.since)
			p.press(press('t'))
			if p.on() != tt.on || !maps.Equal(p.marked(), marksOf(tt.since)) {
				t.Errorf("it opens on %q, marked %v, want %s, marked %v", p.on(), p.marked(), tt.on, marksOf(tt.since))
			}
			active := p.themeState.active
			if p.press(keyEsc); p.themeState.active != active {
				t.Errorf("closed, the list is in %s", themeLabel(p.themeState.active))
			}
		})
	}
	t.Run("as it was where the file can't be read", func(t *testing.T) {
		p := themeStage{keys: read, own: ownThemes}.open(t)
		p.garble(t)
		if p.press(press('t')); p.on() != "nord" || !maps.Equal(p.marked(), marksOf(read)) {
			t.Errorf("it opens on %q, marked %v", p.on(), p.marked())
		}
	})
}
