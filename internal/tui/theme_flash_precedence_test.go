package tui

import (
	"go/ast"
	"go/token"
	"path/filepath"
	"strings"
	"testing"

	"charm.land/bubbles/v2/list"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/leeovery/portal/internal/sourceguardtest"
)

func TestThemeFlash_OriginDiscriminator(t *testing.T) {
	t.Run("a fresh model carries the default origin", func(t *testing.T) {
		m := noticeBandModel("alpha-row")

		if m.flashOrigin != flashOriginDefault {
			t.Errorf("a fresh model's flash origin = %v, want the default origin", m.flashOrigin)
		}
	})

	t.Run("setThemeFlash stamps the theme origin", func(t *testing.T) {
		m := noticeBandModel("alpha-row")
		gen := m.flashGen

		(&m).setThemeFlash(themePanelNoColorFlash)

		if got := m.flashText; got != themePanelNoColorFlash {
			t.Errorf("flashText = %q, want the raised copy %q", got, themePanelNoColorFlash)
		}
		if m.flashOrigin != flashOriginTheme {
			t.Errorf("flash origin = %v, want the theme origin", m.flashOrigin)
		}
		if got, want := m.flashGen, gen+1; got != want {
			t.Errorf("flashGen = %d, want %d — a theme flash bumps the shared generation counter", got, want)
		}
	})

	t.Run("setThemeFlash re-syncs the layout exactly as setFlash does", func(t *testing.T) {
		m := noticeBandModel("alpha-row")
		_, base := m.SessionListSize()

		(&m).setThemeFlash(themePanelNoColorFlash)

		slot := m.sessionBandHeight()
		if slot == 0 {
			t.Fatal("a theme flash reserved no band rows; the slot must be measured like every other flash's")
		}
		if _, got := m.SessionListSize(); got != base-slot {
			t.Errorf("session list height with a theme flash = %d, want %d (base %d − slot %d)", got, base-slot, base, slot)
		}
	})

	t.Run("setFlash resets the origin to default", func(t *testing.T) {
		m := noticeBandModel("alpha-row")
		(&m).setThemeFlash(themePanelNoColorFlash)

		m.setFlash("__ORDINARY__")

		if m.flashOrigin != flashOriginDefault {
			t.Errorf("flash origin after setFlash = %v, want the default — an ordinary flash never inherits the theme tier", m.flashOrigin)
		}
	})

	t.Run("the theme tier claims only a theme-origin flash", func(t *testing.T) {
		m := noticeBandModel("alpha-row")

		if _, _, ok := m.themeFlashClaim(); ok {
			t.Error("the theme tier claimed the slot with no flash live")
		}

		m.setFlash("__ORDINARY__")

		if _, _, ok := m.themeFlashClaim(); ok {
			t.Error("the theme tier claimed an ordinary flash; the tier is scoped to the theme signals")
		}

		(&m).setThemeFlash(themePanelNoColorFlash)

		role, message, ok := m.themeFlashClaim()
		if !ok || role != bandWarning || message.text != themePanelNoColorFlash {
			t.Errorf("the theme tier = (role %v, message %q, ok %v), want (bandWarning, %q, true)", role, message, ok, themePanelNoColorFlash)
		}
	})
}

func TestThemeFlash_AllSixUseSetThemeFlash(t *testing.T) {
	t.Run("every reachable theme copy carries the theme origin", func(t *testing.T) {
		floorH := themePanelMinHeight(false)

		for _, tc := range []struct {
			name  string
			raise func(t *testing.T) Model
			want  string
		}{
			{
				name: "the NO_COLOR block",
				raise: func(t *testing.T) Model {
					t.Helper()
					m, _ := newEntryModel(t, newEntryThemeSource(t, false), entryModelOpts{
						colourless: true,
						contentW:   entryContentW,
						contentH:   entryContentH,
					})
					m, _ = pressThemeKeyCmd(t, m)
					return m
				},
				want: wantNoColorEntryFlash,
			},
			{
				name: "the width-floor block",
				raise: func(t *testing.T) Model {
					t.Helper()
					m, _ := pressThemeKeyCmd(t, mustEntryModel(t, themePanelMinWidth-1, entryContentH))
					return m
				},
				want: wantNarrowEntryFlash,
			},
			{
				name: "the height-floor block",
				raise: func(t *testing.T) Model {
					t.Helper()
					m, _ := pressThemeKeyCmd(t, mustEntryModel(t, entryContentW, floorH-1))
					return m
				},
				want: wantShortEntryFlash,
			},
			{
				name: "the forced close below the width floor",
				raise: func(t *testing.T) Model {
					t.Helper()
					contentW, contentH := geometryBelowWidthFloor()
					return resizeForTest(t, newGeometryPanelModel(t, geometryWideW, geometryContentH), contentW, contentH)
				},
				want: wantNarrowClosedFlash,
			},
			{
				name: "the forced close below the height floor",
				raise: func(t *testing.T) Model {
					t.Helper()
					contentW, contentH := geometryBelowHeightFloor()
					return resizeForTest(t, newGeometryPanelModel(t, geometryWideW, geometryContentH), contentW, contentH)
				},
				want: wantShortClosedFlash,
			},
			{
				name: "the close report",
				raise: func(t *testing.T) Model {
					t.Helper()
					m, _ := newCloseReportModel(t)
					m, _ = closePanelForTest(t, m)
					return m
				},
				want: wantThemeNotSavedFlash,
			},
		} {
			t.Run(tc.name, func(t *testing.T) {
				m := tc.raise(t)

				if got := m.flashText; got != tc.want {
					t.Fatalf("the raised copy is %q, want %q", got, tc.want)
				}
				if m.flashOrigin != flashOriginTheme {
					t.Errorf("%q carries origin %v, want the theme origin — it must be raised through setThemeFlash", tc.want, m.flashOrigin)
				}
			})
		}
	})

	t.Run("no theme copy reaches setFlash directly", func(t *testing.T) {
		parsed := sourceguardtest.ParsePackageSources(t, ".", false)
		vocabulary := themeCopyVocabulary(filesByName(parsed))
		if len(vocabulary) == 0 {
			t.Fatal("the theme-copy vocabulary is empty, so this guard forbids nothing")
		}

		for _, source := range parsed {
			name := filepath.Base(source.Path)
			ast.Inspect(source.File, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				sel, ok := call.Fun.(*ast.SelectorExpr)
				if !ok || sel.Sel.Name != "setFlash" {
					return true
				}
				for _, arg := range call.Args {
					if offender := themeCopyReference(arg, vocabulary); offender != "" {
						t.Errorf("%s:%d passes the theme copy %s to %s; every theme signal is raised through setThemeFlash, which is what stamps the theme precedence tier (see flashSlotClaim)",
							name, source.Position(call.Pos()).Line, offender, sel.Sel.Name)
					}
				}
				return true
			})
		}
	})
}

func themeCopyVocabulary(files map[string]*ast.File) map[string]bool {
	vocabulary := map[string]bool{}
	for name, file := range files {
		for _, decl := range file.Decls {
			switch d := decl.(type) {
			case *ast.GenDecl:
				if d.Tok != token.CONST && d.Tok != token.VAR {
					continue
				}
				for _, spec := range d.Specs {
					value, ok := spec.(*ast.ValueSpec)
					if !ok {
						continue
					}
					for i, ident := range value.Names {
						if i < len(value.Values) && mentionsTheme(value.Values[i]) {
							vocabulary[ident.Name] = true
						}
					}
				}
			case *ast.FuncDecl:
				if strings.HasPrefix(name, "theme") && returnsString(d) {
					vocabulary[d.Name.Name] = true
				}
			}
		}
	}
	return vocabulary
}

func mentionsTheme(expr ast.Expr) bool {
	found := false
	ast.Inspect(expr, func(n ast.Node) bool {
		lit, ok := n.(*ast.BasicLit)
		if !ok || lit.Kind != token.STRING {
			return true
		}
		if strings.Contains(strings.ToLower(lit.Value), "theme") {
			found = true
			return false
		}
		return true
	})
	return found
}

func returnsString(fn *ast.FuncDecl) bool {
	if fn.Type.Results == nil {
		return false
	}
	for _, result := range fn.Type.Results.List {
		if ident, ok := result.Type.(*ast.Ident); ok && ident.Name == "string" {
			return true
		}
	}
	return false
}

func themeCopyReference(expr ast.Expr, vocabulary map[string]bool) string {
	offender := ""
	ast.Inspect(expr, func(n ast.Node) bool {
		switch node := n.(type) {
		case *ast.Ident:
			if vocabulary[node.Name] {
				offender = node.Name
				return false
			}
		case *ast.BasicLit:
			if node.Kind == token.STRING && strings.Contains(strings.ToLower(node.Value), "theme") {
				offender = node.Value
				return false
			}
		}
		return true
	})
	return offender
}

// themeFlashQuery is what these filter for, and themeFlashFilter what the header
// then reads.
const (
	themeFlashQuery  = "alpha"
	themeFlashFilter = "/ " + themeFlashQuery
)

var themeFlashFilterStates = []struct {
	name string
	lock bool
	want list.FilterState
}{
	{name: "the filter input focused", lock: false, want: list.Filtering},
	{name: "a filter applied", lock: true, want: list.FilterApplied},
}

// Colourless so the production `t` raises the NO_COLOR block — a theme signal
// reachable by keypress while a filter is applied.
func themeFlashModel(t *testing.T) Model {
	t.Helper()
	m, _ := newEntryModel(t, newEntryThemeSource(t, false), entryModelOpts{
		colourless: true,
		contentW:   entryContentW,
		contentH:   entryContentH,
	})
	return m
}

func applyThemeFlashFilter(t *testing.T, m Model, query string, locked bool) Model {
	t.Helper()
	m = pressPanelKey(t, m, tea.KeyPressMsg{Code: '/', Text: "/"})
	for _, r := range query {
		m = pressPanelKey(t, m, tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	if locked {
		m = pressPanelKey(t, m, tea.KeyPressMsg{Code: tea.KeyTab})
	}
	return m
}

// The scan stops at the row under the slot: a selected list row draws its cursor
// with the same glyph in the same column further down the page.
func noticeSlotBandRows(m Model) int {
	lines := strings.Split(ansi.Strip(m.viewSessionList()), "\n")
	stop := len(lines)
	if below := strings.TrimRight(ansi.Strip(m.sessionListBody()[0]), " "); below != "" {
		if idx := lineIndexContaining(lines, below); idx >= 0 {
			stop = idx
		}
	}
	rows := 0
	for _, line := range lines[:stop] {
		if strings.HasPrefix(line, noticeBarGlyph) {
			rows++
		}
	}
	return rows
}

func requireBandOwnsTheSlot(t *testing.T, m Model, want string) {
	t.Helper()
	role, message, ok := m.activeNoticeBand()
	if !ok {
		t.Fatalf("no band was arbitrated while %q was live", want)
	}
	if role != bandWarning || message.text != want {
		t.Errorf("the arbitrated band is (role %v, message %q), want (bandWarning, %q)", role, message, want)
	}
	view := m.viewSessionList()
	if !strings.Contains(ansi.Strip(view), want) {
		t.Errorf("the composed frame carries no %q band:\n%s", want, ansi.Strip(view))
	}
	band := m.renderActiveNoticeBand()
	if gotRows, wantRows := noticeSlotBandRows(m), lipgloss.Height(band); gotRows != wantRows {
		t.Errorf("the notice slot carries %d `%s` band rows, want %d (exactly one arbitrated band)", gotRows, noticeBarGlyph, wantRows)
	}
	if gotRows, wantRows := lipgloss.Height(m.renderSessionBandSlot()), lipgloss.Height(band)+1; gotRows != wantRows {
		t.Errorf("the band slot is %d rows, want %d (one band + its blank breathing row)", gotRows, wantRows)
	}
}

func requireFilterRowUnaffected(t *testing.T, m Model, baseline string) {
	t.Helper()
	got := m.sessionsHeader()
	if got != baseline {
		t.Errorf("the filter row changed while a flash held the band slot:\n got %q\nwant %q", got, baseline)
	}
	if !strings.Contains(ansi.Strip(got), themeFlashFilter) {
		t.Errorf("the filter row no longer carries %q: %q", themeFlashFilter, ansi.Strip(got))
	}
}

func requireBandAboveThePage(t *testing.T, m Model, flash string) {
	t.Helper()
	lines := strings.Split(ansi.Strip(m.viewSessionList()), "\n")
	bandIdx := lineIndexContaining(lines, flash)
	belowIdx := lineIndexContaining(lines, strings.TrimRight(ansi.Strip(m.sessionListBody()[0]), " "))
	if bandIdx < 0 || belowIdx < 0 {
		t.Fatalf("missing a landmark (band=%d below=%d):\n%s", bandIdx, belowIdx, strings.Join(lines, "\n"))
	}
	if belowIdx-bandIdx != 2 {
		t.Errorf("the page goes on %d rows below the band, want 2, one of them blank", belowIdx-bandIdx)
	}
	if blank := lines[bandIdx+1]; strings.TrimSpace(blank) != "" {
		t.Errorf("the row under the band must be blank, got %q", blank)
	}
}

func raiseBlockedThemeFlash(t *testing.T, m Model) Model {
	t.Helper()
	m, cmd := pressThemeKeyCmd(t, m)
	requireBlocked(t, m, cmd, wantNoColorEntryFlash)
	if m.flashOrigin != flashOriginTheme {
		t.Fatalf("the blocked `t` raised a flash with origin %v, want the theme origin", m.flashOrigin)
	}
	return m
}

func filteredThemeFlashModel(t *testing.T, locked bool, want list.FilterState) (Model, string) {
	t.Helper()
	m := applyThemeFlashFilter(t, themeFlashModel(t), themeFlashQuery, locked)
	if got := m.sessionList.FilterState(); got != want {
		t.Fatalf("the filter state is %v, want %v", got, want)
	}
	baseline := m.sessionsHeader()
	if !strings.Contains(ansi.Strip(baseline), themeFlashFilter) {
		t.Fatalf("the filter row does not carry %q, so a comparison against it says nothing: %q", themeFlashFilter, ansi.Strip(baseline))
	}
	if _, _, ok := m.activeNoticeBand(); ok {
		t.Fatal("a band already owns the slot before the flash is raised")
	}
	return m, baseline
}

func TestThemeFlash_ReachesBandUnderAppliedFilterOnSessions(t *testing.T) {
	m, baseline := filteredThemeFlashModel(t, true, list.FilterApplied)

	m = raiseBlockedThemeFlash(t, m)

	requireBandOwnsTheSlot(t, m, wantNoColorEntryFlash)
	requireFilterRowUnaffected(t, m, baseline)
	requireBandAboveThePage(t, m, wantNoColorEntryFlash)
	if got := m.sessionList.FilterState(); got != list.FilterApplied {
		t.Errorf("the flash moved the filter state to %v, want it left applied", got)
	}
}

// Raised directly, not by keypress: `t` is a literal filter character while the
// input is focused.
func TestThemeFlash_ReachesBandUnderLiveFilterOnSessions(t *testing.T) {
	m, baseline := filteredThemeFlashModel(t, false, list.Filtering)

	(&m).setThemeFlash(wantNoColorEntryFlash)

	requireBandOwnsTheSlot(t, m, wantNoColorEntryFlash)
	requireFilterRowUnaffected(t, m, baseline)
	requireBandAboveThePage(t, m, wantNoColorEntryFlash)
	if got := m.sessionList.FilterState(); got != list.Filtering {
		t.Errorf("the flash moved the filter state to %v, want the input left focused", got)
	}
}

// The filter line never contends for the band slot, so a theme flash reaches the
// band whatever the filter is doing — the reason the required behaviour holds.
func TestThemeFlash_FilterLineIsNotABandContender(t *testing.T) {
	t.Run("an applied filter claims no band slot", func(t *testing.T) {
		m, baseline := filteredThemeFlashModel(t, true, list.FilterApplied)

		if role, message, ok := m.activeNoticeBand(); ok {
			t.Errorf("an applied filter arbitrated a band (role %v, message %q); the filter line is not a band contender", role, message)
		}
		if got := m.renderSessionBandSlot(); got != "" {
			t.Errorf("the band slot renders %q under an applied filter, want nothing", got)
		}
		if !strings.Contains(ansi.Strip(baseline), themeFlashFilter) {
			t.Errorf("the filter line is not on the header row: %q", ansi.Strip(baseline))
		}
	})

	t.Run("a theme flash and an applied filter occupy separate rows", func(t *testing.T) {
		m, baseline := filteredThemeFlashModel(t, true, list.FilterApplied)

		m = raiseBlockedThemeFlash(t, m)

		slot := ansi.Strip(m.renderSessionBandSlot())
		if !strings.Contains(slot, wantNoColorEntryFlash) {
			t.Errorf("the band slot carries no theme flash: %q", slot)
		}
		if strings.Contains(slot, themeFlashFilter) {
			t.Errorf("the band slot carries the filter line %q, want it on the header row alone: %q", themeFlashFilter, slot)
		}
		if got := m.sessionsHeader(); got != baseline {
			t.Errorf("the header row changed when the theme flash took the band slot:\n got %q\nwant %q", got, baseline)
		}
	})

	// The tier is a forward guard, not the mechanism: with one flashText its two
	// arms return the same claim, so it changes no rendered outcome today.
	t.Run("the theme tier changes no outcome under a filter", func(t *testing.T) {
		const message = "__SAME_UNDER_FILTER__"

		themed, _ := filteredThemeFlashModel(t, true, list.FilterApplied)
		(&themed).setThemeFlash(message)

		ordinary, _ := filteredThemeFlashModel(t, true, list.FilterApplied)
		ordinary.setFlash(message)

		if got, want := themed.renderSessionBandSlot(), ordinary.renderSessionBandSlot(); got != want {
			t.Errorf("the theme tier changed the band slot under a filter:\n got %q\nwant %q", got, want)
		}
		if got, want := themed.sessionsHeader(), ordinary.sessionsHeader(); got != want {
			t.Errorf("the theme tier changed the header row under a filter:\n got %q\nwant %q", got, want)
		}
	})
}

func TestThemeFlash_NonThemeFlashUnchanged(t *testing.T) {
	const ordinary = "__ORDINARY_FLASH__"

	for _, tc := range themeFlashFilterStates {
		t.Run(tc.name, func(t *testing.T) {
			m, baseline := filteredThemeFlashModel(t, tc.lock, tc.want)

			m.setFlash(ordinary)

			if m.flashOrigin != flashOriginDefault {
				t.Errorf("an ordinary flash carries origin %v, want the default", m.flashOrigin)
			}
			requireBandOwnsTheSlot(t, m, ordinary)
			requireFilterRowUnaffected(t, m, baseline)
			want := renderNoticeBand(bandWarning, notice{text: ordinary}, m.contentWidth(), m.themeState.active, m.colourless)
			if got := m.renderActiveNoticeBand(); got != want {
				t.Errorf("an ordinary flash's band differs from the shared primitive's render:\n got %q\nwant %q", got, want)
			}
		})
	}

	t.Run("it still outranks the persistent bands beneath it", func(t *testing.T) {
		sessions := byGroupWithoutGroups(t)
		sessions.setFlash(ordinary)
		if role, message, ok := sessions.activeNoticeBand(); !ok || role != bandWarning || message.text != ordinary {
			t.Errorf("Sessions arbiter = (role %v, message %q, ok %v), want the ordinary flash over the signpost", role, message, ok)
		}
	})

	t.Run("its lifecycle is the shared one", func(t *testing.T) {
		m := noticeBandModel("alpha-row")
		m.setFlash(ordinary)

		superseded, _ := m.Update(flashTickMsg{Gen: m.flashGen - 1})
		if got := superseded.(Model).flashText; got != ordinary {
			t.Errorf("a superseded tick left the ordinary flash %q, want it standing", got)
		}
		cleared, _ := m.Update(flashTickMsg{Gen: m.flashGen})
		if got := cleared.(Model).flashText; got != "" {
			t.Errorf("the matching tick left the ordinary flash %q, want it cleared", got)
		}
	})
}

func TestThemeFlash_SingleSlotHolds(t *testing.T) {
	for _, tc := range themeFlashFilterStates {
		t.Run(tc.name, func(t *testing.T) {
			m, _ := filteredThemeFlashModel(t, tc.lock, tc.want)

			(&m).setThemeFlash(wantNoColorEntryFlash)

			if got := lipgloss.Height(m.renderActiveNoticeBand()); got != 1 {
				t.Errorf("the arbitrated band is %d rows, want 1 at this width", got)
			}
			requireBandOwnsTheSlot(t, m, wantNoColorEntryFlash)

			(&m).clearFlash()
			if got := noticeSlotBandRows(m); got != 0 {
				t.Errorf("the notice slot still carries %d band rows after the clear, want 0", got)
			}
		})
	}

	t.Run("a pending burst swallows t, so the Opening band is never due with one", func(t *testing.T) {
		m := themeFlashModel(t)
		m.burstPending = true
		m.burstDone, m.burstTotal = 1, 3

		m, cmd := pressThemeKeyCmd(t, m)

		if cmd != nil {
			t.Error("`t` returned a command while the burst input-lock was engaged")
		}
		if got := m.flashText; got != "" {
			t.Errorf("`t` raised %q during a pending burst, want it swallowed", got)
		}
		if got := noticeSlotBandRows(m); got != 0 {
			t.Errorf("the notice slot carries %d band rows during a pending burst, want 0", got)
		}
		if header := ansi.Strip(m.sessionsHeader()); !strings.Contains(header, "Opening") {
			t.Errorf("the header row is %q, want the Opening band to own it", header)
		}
	})
}

func TestThemeFlash_ComposesWithMultiSelect(t *testing.T) {
	m := themeFlashModel(t)
	m = pressPanelKey(t, m, tea.KeyPressMsg{Code: 'm', Text: "m"})
	if !m.MultiSelectActive() {
		t.Fatal("precondition: `m` did not enter multi-select")
	}
	marked := m.SelectedSessionCount()
	if marked == 0 {
		t.Fatal("precondition: entering multi-select marked nothing, so an intact set proves nothing")
	}

	m = raiseBlockedThemeFlash(t, m)

	role, message, ok := m.activeNoticeBand()
	if !ok || role != bandWarning || message.text != wantNoColorEntryFlash {
		t.Errorf("the arbitrated band is (role %v, message %q, ok %v), want the theme flash over the multi-select banner", role, message, ok)
	}
	if !m.MultiSelectActive() || m.SelectedSessionCount() != marked {
		t.Errorf("the flash disturbed the mode: active=%v marked=%d, want active with %d marked", m.MultiSelectActive(), m.SelectedSessionCount(), marked)
	}
	lines := strings.Split(ansi.Strip(m.viewSessionList()), "\n")
	bandIdx := lineIndexContaining(lines, wantNoColorEntryFlash)
	countIdx := lineIndexContaining(lines, "1 selected")
	if bandIdx < 0 || countIdx < 0 {
		t.Fatalf("missing a landmark (band=%d count=%d):\n%s", bandIdx, countIdx, strings.Join(lines, "\n"))
	}
	if countIdx >= bandIdx {
		t.Errorf("the header's count is at row %d and the band at row %d; the band renders below it", countIdx, bandIdx)
	}
	if got := noticeSlotBandRows(m); got != 1 {
		t.Errorf("the notice slot carries %d band rows alongside the banner, want exactly 1", got)
	}
}

func TestThemeFlash_LifecycleUntouched(t *testing.T) {
	raise := func(t *testing.T) Model {
		t.Helper()
		return raiseBlockedThemeFlash(t, themeFlashModel(t))
	}

	t.Run("the matching tick clears it", func(t *testing.T) {
		m := raise(t)

		updated, _ := m.Update(flashTickMsg{Gen: m.flashGen})

		if got := updated.(Model).flashText; got != "" {
			t.Errorf("the matching tick left the theme flash %q, want it cleared", got)
		}
	})

	t.Run("a superseded tick is dropped", func(t *testing.T) {
		m := raise(t)

		updated, _ := m.Update(flashTickMsg{Gen: m.flashGen - 1})

		if got := updated.(Model).flashText; got != wantNoColorEntryFlash {
			t.Errorf("a superseded tick left the theme flash %q, want it standing", got)
		}
	})

	t.Run("the next actionable key clears it", func(t *testing.T) {
		m := raise(t)

		m = pressPanelKey(t, m, tea.KeyPressMsg{Code: tea.KeyDown})

		if got := m.flashText; got != "" {
			t.Errorf("the next actionable key left the theme flash %q, want it cleared", got)
		}
	})
}

func TestThemeFlash_NoNewBandRole(t *testing.T) {
	const message = "__SAME_BAND__"

	ordinary := themeFlashModel(t)
	ordinary.setFlash(message)

	themed := themeFlashModel(t)
	(&themed).setThemeFlash(message)

	if got, want := themed.renderActiveNoticeBand(), ordinary.renderActiveNoticeBand(); got != want {
		t.Errorf("a theme flash's band differs from an ordinary flash's for the same message:\n got %q\nwant %q", got, want)
	}
	if got, want := themed.renderSessionBandSlot(), ordinary.renderSessionBandSlot(); got != want {
		t.Errorf("a theme flash's slot differs from an ordinary flash's:\n got %q\nwant %q", got, want)
	}
	role, _, ok := themed.activeNoticeBand()
	if !ok || role != bandWarning {
		t.Errorf("a theme flash arbitrates to (role %v, ok %v), want the existing bandWarning role", role, ok)
	}

	(&themed).clearFlash()
	if _, _, ok := themed.activeNoticeBand(); ok {
		t.Error("a contender still owns the slot after the theme flash cleared")
	}
	if got := themed.renderSessionBandSlot(); got != "" {
		t.Errorf("the band slot renders %q after the theme flash cleared, want nothing — no permanent entry is added", got)
	}
}
