package tui

import (
	"reflect"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/theme"
	"github.com/leeovery/portal/internal/themetest"
)

func themeCursorModel(t *testing.T, dir string, keys theme.RawKeys, mode theme.Member) Model {
	t.Helper()
	m, _ := newDirBackedPanelModel(t, dir, keys, mode)
	return m
}

func themePanelCursorRow(t *testing.T, m Model) theme.Row {
	t.Helper()

	item := m.themePanel.list.SelectedItem()
	if item == nil {
		t.Fatalf("the panel cursor (index %d) is on no row at all; rows: %v", m.themePanel.list.Index(), themePanelRowLabels(m))
	}
	row, ok := item.(themeRowItem)
	if !ok {
		t.Fatalf("panel item %#v is not a themeRowItem", item)
	}
	return row.Row
}

func requireCursorOn(t *testing.T, m Model, label string) {
	t.Helper()

	if got := themePanelCursorRow(t, m).Label(); got != label {
		t.Errorf("the cursor landed on %q, want %q — the cursor's row is always what is painted behind the panel; rows: %v", got, label, themePanelRowLabels(m))
	}
}

func requireBadge(t *testing.T, m Model, label string, want theme.Badge) {
	t.Helper()

	if got := themePanelRowFor(t, m, label).Badge; got != want {
		t.Errorf("the %q row's badge = %v, want %v — the `●` marks what is SET", label, got, want)
	}
}

func TestPanelOpenCursor_Constant(t *testing.T) {
	m := themeCursorModel(t, t.TempDir(), theme.RawKeys{Theme: "nord"}, theme.MemberDark)

	m = pressThemeKey(t, m)

	requireCursorOn(t, m, "nord")
	requireBadge(t, m, "nord", theme.BadgeConstant)
}

func TestPanelOpenCursor_InForceSlot(t *testing.T) {
	keys := theme.RawKeys{Light: theme.DefaultLightSlug, Dark: "nord"}

	for _, tc := range []struct {
		name       string
		mode       theme.Member
		wantCursor string
		wantOther  string
		otherBadge theme.Badge
	}{
		{
			name:       "a light terminal previews the light slot",
			mode:       theme.MemberLight,
			wantCursor: theme.DefaultLightSlug,
			wantOther:  "nord",
			otherBadge: theme.BadgeDark,
		},
		{
			name:       "a dark terminal previews the dark slot",
			mode:       theme.MemberDark,
			wantCursor: "nord",
			wantOther:  theme.DefaultLightSlug,
			otherBadge: theme.BadgeLight,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := themeCursorModel(t, t.TempDir(), keys, tc.mode)

			m = pressThemeKey(t, m)

			requireCursorOn(t, m, tc.wantCursor)
			requireBadge(t, m, tc.wantOther, tc.otherBadge)
		})
	}
}

func TestPanelOpenCursor_BothSlotsSameSlug(t *testing.T) {
	keys := theme.RawKeys{Light: "nord", Dark: "nord"}

	for _, mode := range []theme.Member{theme.MemberLight, theme.MemberDark} {
		m := themeCursorModel(t, t.TempDir(), keys, mode)

		m = pressThemeKey(t, m)

		requireCursorOn(t, m, "nord")
		requireBadge(t, m, "nord", theme.BadgeBoth)
		if got := themePanelRowLabels(m); countLabel(got, "nord") != 1 {
			t.Errorf("the union lists %q %d times, want exactly 1 — one slug is one row; rows: %v", "nord", countLabel(got, "nord"), got)
		}
	}
}

func countLabel(labels []string, want string) int {
	n := 0
	for _, label := range labels {
		if label == want {
			n++
		}
	}
	return n
}

func TestPanelOpenCursor_FallbackRow(t *testing.T) {
	dir := t.TempDir()
	themetest.Write(t, dir, "sunset.theme", themetest.MonochromeLines("not-a-colour"))
	m := themeCursorModel(t, dir, theme.RawKeys{Theme: "sunset"}, theme.MemberDark)

	m = pressThemeKey(t, m)

	requireCursorOn(t, m, theme.DefaultDarkSlug)
	broken := themePanelRowFor(t, m, "sunset")
	if broken.Row.Selectable() {
		t.Errorf("the persisted row is selectable; want it present and unselectable with its reason")
	}
	if broken.Row.Rejection == nil || broken.Row.Rejection.Reason != theme.ReasonBadColour {
		t.Errorf("the persisted row's rejection = %v, want %q", broken.Row.Rejection, theme.ReasonBadColour)
	}
	requireBadge(t, m, "sunset", theme.BadgeConstant)
	requireBadge(t, m, theme.DefaultDarkSlug, theme.BadgeNone)
}

func TestPanelOpenCursor_BadgeStaysOnPersisted(t *testing.T) {
	keys := theme.RawKeys{Light: "gone-light", Dark: "nord"}
	m := themeCursorModel(t, t.TempDir(), keys, theme.MemberLight)

	m = pressThemeKey(t, m)

	requireCursorOn(t, m, theme.DefaultLightSlug)
	requireBadge(t, m, "gone-light", theme.BadgeLight)
	requireBadge(t, m, "nord", theme.BadgeDark)
	requireBadge(t, m, theme.DefaultLightSlug, theme.BadgeNone)
}

func TestPanelOpen_DoesNotChangeTheRenderedTheme(t *testing.T) {
	dir := t.TempDir()
	themetest.Write(t, dir, "sunset.theme", themetest.MonochromeLines("#101010"))
	m := themeCursorModel(t, dir, theme.RawKeys{Theme: "sunset"}, theme.MemberDark)
	before := m.themeState.active

	m = pressThemeKey(t, m)

	if m.themeState.active != before {
		t.Errorf("opening re-painted the screen: activeTheme canvas = %s, want the unchanged %s", m.themeState.active.Canvas.Value, before.Canvas.Value)
	}
	if got := m.themeRowDelegate().Theme; got != before {
		t.Errorf("the panel's rows are drawn at canvas %s, want the rendered %s", got.Canvas.Value, before.Canvas.Value)
	}
}

func TestPanelOpen_AppliesMidSessionEdit(t *testing.T) {
	dir := t.TempDir()
	themetest.Write(t, dir, "sunset.theme", themetest.MonochromeLines("#101010"))
	m := themeCursorModel(t, dir, theme.RawKeys{Theme: "sunset"}, theme.MemberDark)
	if got := m.themeState.active.Canvas.Value; got != "#101010" {
		t.Fatalf("precondition: the launch rendered canvas %s, want the drop-in's #101010", got)
	}

	themetest.Write(t, dir, "sunset.theme", themetest.MonochromeLines("#202020"))
	m = pressThemeKey(t, m)

	if got := m.themeState.active.Canvas.Value; got != "#202020" {
		t.Errorf("after the edit the screen renders canvas %s, want the edited #202020 — with no arrowing required", got)
	}
	requireCursorOn(t, m, "sunset")
}

func TestPanelOpen_InvalidatedActiveThemeFlipsOnOpen(t *testing.T) {
	dir := t.TempDir()
	themetest.Write(t, dir, "sunset.theme", themetest.MonochromeLines("#101010"))
	m := themeCursorModel(t, dir, theme.RawKeys{Theme: "sunset"}, theme.MemberDark)
	if got := m.themeState.active.Canvas.Value; got != "#101010" {
		t.Fatalf("precondition: the launch rendered canvas %s, want the drop-in's #101010", got)
	}

	themetest.Write(t, dir, "sunset.theme", themetest.MonochromeLines("not-a-colour"))
	m = pressThemeKey(t, m)

	if want := testDarkTheme(t); m.themeState.active != want {
		t.Errorf("the screen renders canvas %s, want the fallback's %s — the flip happens on open", m.themeState.active.Canvas.Value, want.Canvas.Value)
	}
	requireCursorOn(t, m, theme.DefaultDarkSlug)
	broken := themePanelRowFor(t, m, "sunset")
	if broken.Row.Selectable() {
		t.Errorf("the persisted row is selectable; want it unselectable and reasoned")
	}
	requireBadge(t, m, "sunset", theme.BadgeConstant)
}

func TestPanelOpen_RepairedThemeAppliesOnOpen(t *testing.T) {
	dir := t.TempDir()
	themetest.Write(t, dir, "sunset.theme", themetest.MonochromeLines("not-a-colour"))
	m := themeCursorModel(t, dir, theme.RawKeys{Theme: "sunset"}, theme.MemberDark)
	if want := testDarkTheme(t); m.themeState.active != want {
		t.Fatalf("precondition: the launch rendered canvas %s, want the fallback's %s", m.themeState.active.Canvas.Value, want.Canvas.Value)
	}

	themetest.Write(t, dir, "sunset.theme", themetest.MonochromeLines("#303030"))
	m = pressThemeKey(t, m)

	if got := m.themeState.active.Canvas.Value; got != "#303030" {
		t.Errorf("the screen renders canvas %s, want the repaired drop-in's #303030 — fixing the file takes effect on the next open, with no relaunch", got)
	}
	requireCursorOn(t, m, "sunset")
	if repaired := themePanelRowFor(t, m, "sunset"); !repaired.Row.Selectable() {
		t.Errorf("the repaired row is still rejected (%v); the cursor may only sit on a selectable row", repaired.Row.Rejection)
	}
	requireBadge(t, m, "sunset", theme.BadgeConstant)
	requireBadge(t, m, theme.DefaultDarkSlug, theme.BadgeNone)
}

// The two fixtures resolve the identical setting and differ only in a row above
// the target, so an index-anchored cursor cannot land on the target in both.
func TestPanelOpenCursor_AnchoredByIdentity(t *testing.T) {
	target := theme.Row{Slug: "nord", Source: theme.SourceBuiltin, Theme: themetest.Builtin(t, "nord")}
	above := theme.Row{Slug: "aurora", Source: theme.SourceFile, Filename: "aurora.theme", Theme: testDarkTheme(t)}
	resolution := constantResolution("nord", target.Theme)

	for _, tc := range []struct {
		name      string
		rows      []theme.Row
		wantIndex int
	}{
		{name: "the target leads the list", rows: []theme.Row{target}, wantIndex: 0},
		{name: "a row is inserted above the target", rows: []theme.Row{above, target}, wantIndex: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			enumerator := &fakeThemeSource{
				union:      themeRowsUnion(tc.rows),
				resolution: resolution,
			}
			m := New(fakeLister{}, WithThemeSource(enumerator), WithThemeKeys(theme.RawKeys{Theme: "nord"}))

			m = pressThemeKey(t, m)

			if got := m.themePanel.list.Index(); got != tc.wantIndex {
				t.Errorf("the cursor landed at index %d, want %d", got, tc.wantIndex)
			}
			requireCursorOn(t, m, "nord")
		})
	}
}

// A structural guard, not a live path: built-ins are always valid, so only the
// stub can produce a union with no row for the resolved slug.
func TestPanelOpenCursor_DegradesOnMissingIdentity(t *testing.T) {
	ghost := constantResolution("ghost", testDarkTheme(t))

	t.Run("it clamps to the first selectable row", func(t *testing.T) {
		rows := []theme.Row{
			{Slug: "broken", Filename: "broken.theme", Source: theme.SourceFile, Rejection: &theme.Rejection{Reason: theme.ReasonBadColour}},
			{Slug: "nord", Source: theme.SourceBuiltin, Theme: themetest.Builtin(t, "nord")},
		}
		enumerator := &fakeThemeSource{union: themeRowsUnion(rows), resolution: ghost}
		m := New(fakeLister{}, WithThemeSource(enumerator), WithThemeKeys(theme.RawKeys{Theme: "ghost"}))

		m = pressThemeKey(t, m)

		if got := m.themePanel.list.Index(); got != 1 {
			t.Errorf("the cursor landed at index %d, want 1 — the first SELECTABLE row", got)
		}
		if row := themePanelCursorRow(t, m); !row.Selectable() {
			t.Errorf("the cursor landed on the unselectable %q; arrows cannot return to it", row.Label())
		}
	})

	t.Run("an empty union leaves the cursor at index 0", func(t *testing.T) {
		enumerator := &fakeThemeSource{union: theme.Union{}, resolution: ghost}
		m := New(fakeLister{}, WithThemeSource(enumerator), WithThemeKeys(theme.RawKeys{Theme: "ghost"}))

		m = pressThemeKey(t, m)

		if got := m.themePanel.list.Index(); got != 0 {
			t.Errorf("the cursor landed at index %d over an empty union, want 0", got)
		}
	})
}

// The fake returns a fully populated resolution alongside the error, so an open
// that ignored the error would badge, repaint and move the cursor.
func TestPanelOpen_ResolveErrorDegrades(t *testing.T) {
	nord := themetest.Builtin(t, "nord")
	rows := []theme.Row{{Slug: "nord", Source: theme.SourceBuiltin, Theme: nord}}
	enumerator := &fakeThemeSource{
		union:      themeRowsUnion(rows),
		resolution: constantResolution("nord", nord),
		err:        theme.BrokenBuiltinError(theme.DefaultDarkSlug),
	}
	m := New(fakeLister{}, WithThemeSource(enumerator), WithThemeKeys(theme.RawKeys{Theme: "nord"}))
	before := m.themeState.active

	updated, cmd := m.Update(tea.KeyPressMsg{Code: 't', Text: "t"})
	m = updated.(Model)

	if isQuitCmd(cmd) {
		t.Error("a failed resolution quit Portal; the panel degrades rather than escalating")
	}
	if !m.themePanel.open {
		t.Fatal("a failed resolution left the panel closed; it opens on the union already in hand")
	}
	if got := len(m.themePanel.list.Items()); got != len(rows) {
		t.Errorf("the panel lists %d rows, want the enumeration's %d", got, len(rows))
	}
	if len(m.themePanel.badges) != 0 {
		t.Errorf("badges = %v, want none — a failed resolution leaves them exactly as they were", m.themePanel.badges)
	}
	if m.themeState.active != before {
		t.Errorf("the active theme moved to canvas %s, want the unchanged %s", m.themeState.active.Canvas.Value, before.Canvas.Value)
	}
	if got := m.themePanel.list.Index(); got != 0 {
		t.Errorf("the cursor moved to index %d, want it left where it was (0)", got)
	}
}

func TestPanelOpen_CursorInvariant(t *testing.T) {
	for _, tc := range []struct {
		name  string
		write func(*testing.T, string)
		keys  theme.RawKeys
		mode  theme.Member
	}{
		{
			name: "a constant",
			keys: theme.RawKeys{Theme: "nord"},
			mode: theme.MemberDark,
		},
		{
			name: "the in-force slot of a pair",
			keys: theme.RawKeys{Light: theme.DefaultLightSlug, Dark: "nord"},
			mode: theme.MemberLight,
		},
		{
			name: "both slots on one slug",
			keys: theme.RawKeys{Light: "nord", Dark: "nord"},
			mode: theme.MemberDark,
		},
		{
			name: "a fallback",
			write: func(t *testing.T, dir string) {
				themetest.Write(t, dir, "sunset.theme", themetest.MonochromeLines("not-a-colour"))
			},
			keys: theme.RawKeys{Theme: "sunset"},
			mode: theme.MemberDark,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if tc.write != nil {
				tc.write(t, dir)
			}
			m := themeCursorModel(t, dir, tc.keys, tc.mode)

			m = pressThemeKey(t, m)

			row := themePanelCursorRow(t, m)
			if !row.Selectable() {
				t.Errorf("the cursor is on the unselectable %q (%v)", row.Label(), row.Rejection)
			}
			if row.Theme != m.themeState.active {
				t.Errorf("the cursor's row %q carries canvas %s while the screen renders %s — the cursor's row IS what is painted behind the panel", row.Label(), row.Theme.Canvas.Value, m.themeState.active.Canvas.Value)
			}
		})
	}
}

func TestPanelOpen_NoNewOSC11Query(t *testing.T) {
	m := themeCursorModel(t, t.TempDir(), theme.RawKeys{Light: theme.DefaultLightSlug, Dark: "nord"}, theme.MemberLight)

	updated, cmd := m.Update(tea.KeyPressMsg{Code: 't', Text: "t"})
	m = updated.(Model)

	queryType := reflect.TypeOf(tea.Cmd(tea.RequestBackgroundColor)())
	assertBackgroundQueryIssued(t, m)
	for _, msg := range initCmds(t, cmd) {
		if reflect.TypeOf(msg) == queryType {
			t.Errorf("opening the panel issued a %v; the gate resolves exactly once", queryType)
		}
		if _, ok := msg.(appearanceTimeoutMsg); ok {
			t.Error("opening the panel armed a detection timeout; there is no question left to ask")
		}
	}
	if !m.modeResolved() {
		t.Error("opening the panel reopened the first-paint gate")
	}
	if m.themeState.inForceMode() != theme.MemberLight {
		t.Errorf("inForceMode() = %v after opening, want the gate's own answer %v", m.themeState.inForceMode(), theme.MemberLight)
	}
}

func TestPanelOpen_WritesNothing(t *testing.T) {
	requireNoConfigOrThemesWrite(t, panelReadOnlyPath{
		verb:          "opening",
		absentSubtest: "an absent config.json stays absent and the directory is untouched",
	}, func(t *testing.T, dir string, keys theme.RawKeys) {
		pressThemeKey(t, themeCursorModel(t, dir, keys, theme.MemberDark))
	})
}

// Asserted here rather than in the capture harness: a still with a mis-seeded
// cursor looks correct.
func TestPanelOpenCursor_CaptureSeedSkipsAnUnselectableRow(t *testing.T) {
	valid := arrowValidRow(t, "aurora", 0)
	broken := arrowInvalidRow("half-written")
	rows := []theme.Row{valid, broken}

	deps := newArrowPanelDeps(t, rows, valid.Slug)
	deps.Capture.ThemeCursor = broken.Identity()
	m := Build(deps)
	m.termWidth, m.termHeight = geometryTerm(geometryWideW, geometryContentH)

	if broken.Selectable() {
		t.Fatal("fixture: the seeded row is selectable, so the skip is not exercised")
	}
	if themePanelRowIndex(rows, broken.Identity()) == 1 {
		t.Fatalf("fixture: the seeded identity resolves to index 1, the rejected row itself")
	}

	m = pressThemeKey(t, m)

	row := themePanelCursorRow(t, m)
	if !row.Selectable() {
		t.Errorf("the capture seed parked the cursor on the unselectable %q; the arrows skip it, so there is no way back to it", row.Label())
	}
	requireCursorOn(t, m, valid.Label())
}
