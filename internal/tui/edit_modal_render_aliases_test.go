package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/project"
)

func renderAliasesModel(t *testing.T, focus editField, aliases []string, cursor int) Model {
	t.Helper()
	return Model{
		themeState:      themeState{active: testDarkTheme(t)},
		modal:           modalEditProject,
		editMode:        editModeNavigate,
		editProject:     project.Project{Name: "Portal"},
		editFocus:       focus,
		editName:        "Portal",
		editAliases:     aliases,
		editAliasCursor: cursor,
	}
}

func TestRenderEditProjectContent_EachAliasRendersAsChip(t *testing.T) {
	m := renderAliasesModel(t, editFieldAliases, []string{"work", "personal"}, 0)
	out := ansi.Strip(m.renderEditProjectContent())

	if !strings.Contains(out, "work") {
		t.Errorf("output missing alias 'work'\n%s", out)
	}
	if !strings.Contains(out, "personal") {
		t.Errorf("output missing alias 'personal'\n%s", out)
	}
	if strings.Contains(out, "[x]") {
		t.Errorf("chips must not carry the legacy [x] marker\n%s", out)
	}
}

func TestRenderEditProjectContent_FocusedAliasBorderViolet(t *testing.T) {
	m := renderAliasesModel(t, editFieldAliases, []string{"work", "personal"}, 1)
	content := m.renderEditProjectContent()
	violet := tokenFgSeq(t, m.themeState.active.AccentPrimary)
	if !strings.Contains(content, violet) {
		t.Errorf("focused alias chip should carry the accent.primary border\n%s", ansi.Strip(content))
	}
}

func TestRenderEditProjectContent_NoAliasesShowsOnlyAddSlot(t *testing.T) {
	m := renderAliasesModel(t, editFieldAliases, nil, 0)
	out := ansi.Strip(m.renderEditProjectContent())

	aliasesIdx := strings.Index(out, "ALIASES")
	if aliasesIdx == -1 {
		t.Fatalf("output missing ALIASES heading\n%s", out)
	}
	tail := out[aliasesIdx:]
	if !strings.Contains(tail, "+ add") {
		t.Errorf("a project with no aliases should still render the `+ add` slot\n%s", tail)
	}
	if strings.Contains(out, "(none)") {
		t.Errorf("MV grammar must not render the legacy `(none)` line\n%s", out)
	}
}

func TestRenderEditProjectContent_AddSlotAlwaysRendered(t *testing.T) {
	emptyOut := ansi.Strip(renderAliasesModel(t, editFieldAliases, nil, 0).renderEditProjectContent())
	if !strings.Contains(emptyOut, "+ add") {
		t.Errorf("`+ add` slot should render with no aliases\n%s", emptyOut)
	}

	fullOut := ansi.Strip(renderAliasesModel(t, editFieldAliases, []string{"work"}, 0).renderEditProjectContent())
	aliasesIdx := strings.Index(fullOut, "ALIASES")
	if !strings.Contains(fullOut[aliasesIdx:], "+ add") {
		t.Errorf("`+ add` slot should render after ALIASES with existing aliases\n%s", fullOut)
	}
}

func TestRenderEditProjectContent_NewChipShowsLiveBuffer(t *testing.T) {
	m := renderAliasesModel(t, editFieldAliases, []string{"work"}, 1)
	m.editMode = editModeEdit
	m.editIsNewChip = true
	m.editBuffer = "draft"
	m.editCursor = len([]rune("draft"))

	out := ansi.Strip(m.renderEditProjectContent())
	if !strings.Contains(out, "draft") {
		t.Errorf("new chip should show its live buffer value\n%s", out)
	}
}

func TestRenderEditProjectContent_AliasesHeadingFocusScoped(t *testing.T) {
	m := renderAliasesModel(t, editFieldName, []string{"work"}, 0)
	content := m.renderEditProjectContent()
	violet := tokenFgSeq(t, m.themeState.active.AccentPrimary)

	nameSeg := labelSegment(t, content, "NAME")
	if !strings.Contains(nameSeg, violet) {
		t.Errorf("NAME label should be accent.primary when Name focused; seg=%q", nameSeg)
	}
	aliasesSeg := labelSegment(t, content, "ALIASES")
	if strings.Contains(aliasesSeg, violet) {
		t.Errorf("ALIASES label should NOT be accent.primary when Name focused; seg=%q", aliasesSeg)
	}

	aliasesFocused := renderAliasesModel(t, editFieldAliases, []string{"work"}, 0).renderEditProjectContent()
	if seg := labelSegment(t, aliasesFocused, "ALIASES"); !strings.Contains(seg, violet) {
		t.Errorf("ALIASES label should be accent.primary when Aliases focused; seg=%q", seg)
	}
}
