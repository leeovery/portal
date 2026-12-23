package tui

import (
	"go/ast"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/leeovery/portal/internal/sourceguardtest"
)

func keyRune(r rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: r, Text: string(r)}
}

func keySpaceRune() tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
}

func startFiltering(t *testing.T, m Model) Model {
	t.Helper()
	updatedList, _ := m.sessionList.Update(keyRune('/'))
	m.sessionList = updatedList
	if !m.sessionList.SettingFilter() {
		t.Fatalf("test setup invariant: expected SettingFilter()==true after pressing /")
	}
	return m
}

func typeFilter(t *testing.T, m Model, s string) Model {
	t.Helper()
	for _, r := range s {
		updated, _ := m.Update(keyRune(r))
		got, ok := updated.(Model)
		if !ok {
			t.Fatalf("expected Model, got %T", updated)
		}
		m = got
	}
	return m
}

func TestSpaceDuringSettingFilterInsertsLiteralSpaceIntoFilterValue(t *testing.T) {
	sessions := []Session{
		{Name: "parrot-fly", Attached: false},
		{Name: "alpha", Attached: false},
	}
	history := historyFor(t, "hi", sessions)
	m := modelWithSeams(t, sessions, history)

	m = startFiltering(t, m)
	m = typeFilter(t, m, "parrot")

	updated, _ := m.Update(keySpaceRune())
	got, ok := updated.(Model)
	if !ok {
		t.Fatalf("expected Model, got %T", updated)
	}

	if want, have := "parrot ", got.sessionList.FilterValue(); have != want {
		t.Errorf("FilterValue after Space: want %q, got %q", want, have)
	}
	if got.activePage == pagePreview {
		t.Errorf("activePage must NOT be pagePreview while SettingFilter, got pagePreview")
	}
	if len(historyCalls(history)) != 0 {
		t.Errorf("expected NewPreviewModel NOT called while SettingFilter, got History reads=%d", len(historyCalls(history)))
	}
}

func TestSpaceDuringSettingFilterDoesNotChangeActivePage(t *testing.T) {
	sessions := []Session{
		{Name: "parrot-fly", Attached: false},
	}
	m := modelWithSeams(t, sessions, historyFor(t, "hi", sessions))

	m = startFiltering(t, m)
	m = typeFilter(t, m, "parrot")

	updated, _ := m.Update(keySpaceRune())
	got, ok := updated.(Model)
	if !ok {
		t.Fatalf("expected Model, got %T", updated)
	}

	if got.activePage != PageSessions {
		t.Errorf("expected activePage=PageSessions while SettingFilter, got %v", got.activePage)
	}
}

func TestSpaceAtStartOfFilterInputPassesThroughAsLiteralSpace(t *testing.T) {
	sessions := []Session{
		{Name: "alpha", Attached: false},
	}
	history := historyFor(t, "hi", sessions)
	m := modelWithSeams(t, sessions, history)

	m = startFiltering(t, m)

	updated, _ := m.Update(keySpaceRune())
	got, ok := updated.(Model)
	if !ok {
		t.Fatalf("expected Model, got %T", updated)
	}

	if want, have := " ", got.sessionList.FilterValue(); have != want {
		t.Errorf("FilterValue after leading Space: want %q, got %q", want, have)
	}
	if got.activePage == pagePreview {
		t.Errorf("activePage must NOT be pagePreview, got pagePreview")
	}
	if len(historyCalls(history)) != 0 {
		t.Errorf("expected NewPreviewModel NOT called, got History reads=%d", len(historyCalls(history)))
	}
}

func TestSpaceAfterEnterCommitOpensPreviewOnHighlightedMatch(t *testing.T) {
	sessions := []Session{
		{Name: "parrot-fly", Attached: false},
		{Name: "alpha", Attached: false},
	}
	history := historyFor(t, "hi", sessions)
	m := modelWithSeams(t, sessions, history)

	m = startFiltering(t, m)
	m = typeFilter(t, m, "parrot")

	updated, _ := m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	got, ok := updated.(Model)
	if !ok {
		t.Fatalf("expected Model, got %T", updated)
	}
	if got.sessionList.SettingFilter() {
		t.Fatalf("test setup invariant: expected SettingFilter()==false after Enter, got true")
	}

	si, ok := got.selectedSessionItem()
	if !ok {
		t.Fatalf("expected a highlighted item after committed filter")
	}
	if si.Session.Name != "parrot-fly" {
		t.Fatalf("expected highlighted match to be %q, got %q", "parrot-fly", si.Session.Name)
	}

	updated, read := got.Update(keySpaceRune())
	got2 := landRead(t, asModel(t, updated), read)
	if got2.activePage != pagePreview {
		t.Errorf("expected activePage=pagePreview after Enter-commit + Space, got %v", got2.activePage)
	}
	if len(historyCalls(history)) != 1 {
		t.Errorf("expected one History read after Enter-commit + Space, got %d", len(historyCalls(history)))
	}
	if historyCalls(history)[0] != "parrot-fly" {
		t.Errorf("expected History read for highlighted match %q, got %q", "parrot-fly", historyCalls(history)[0])
	}
}

// Space is bound once on the Sessions page, so no second binding can shadow the
// preview's.
func TestExactlyOneSpaceBranchInUpdateSessionList(t *testing.T) {
	const handler = "updateSessionList"
	var found bool
	var spaces int
	for _, source := range sourceguardtest.ParsePackageSources(t, ".", false) {
		for _, decl := range source.File.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Name.Name != handler {
				continue
			}
			found = true
			ast.Inspect(fn, func(n ast.Node) bool {
				if sel, ok := n.(*ast.SelectorExpr); ok && isSelector(sel, "tea", "KeySpace") {
					spaces++
				}
				return true
			})
		}
	}
	if !found {
		t.Fatalf("no %s in the package; the scan read nothing", handler)
	}
	if spaces != 1 {
		t.Errorf("%s names tea.KeySpace %d times, want exactly one", handler, spaces)
	}
}
