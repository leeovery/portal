package tui

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/theme"
)

func removeModalContains(content, s string) bool {
	return strings.Contains(ansi.Strip(content), s)
}

func TestRemoveProjectPrompt_Header(t *testing.T) {
	for _, th := range []theme.Theme{testDarkTheme(t), testLightTheme(t)} {
		content := renderRemoveModalContent("fern-v1-api", "/Users/lucygray/Code/fennel", th, false)
		if !removeModalContains(content, "▲ Remove project?") {
			t.Errorf("[%v] header must read '▲ Remove project?'; got:\n%s", themeLabel(th), content)
		}
		if seq := tokenFgSeq(t, th.StateDestructive); !strings.Contains(content, seq) {
			t.Errorf("[%v] header ▲ + title must render in state.destructive SGR core %q; missing in:\n%s", themeLabel(th), seq, content)
		}
	}
}

func TestRemoveProjectPrompt_BodyNameAndPath(t *testing.T) {
	const name = "fern-v1-api"
	const path = "/Users/lucygray/Code/fennel/fernv1/fern-v1-api"
	content := renderRemoveModalContent(name, path, testDarkTheme(t), false)

	if !removeModalContains(content, name) {
		t.Errorf("body must contain the project name %q; got:\n%s", name, content)
	}
	if !removeModalContains(content, path) {
		t.Errorf("body must contain the project path %q; got:\n%s", path, content)
	}
	nameLine, pathLine := -1, -1
	for i, raw := range strings.Split(content, "\n") {
		line := ansi.Strip(raw)
		if nameLine < 0 && strings.Contains(line, name) && !strings.Contains(line, path) {
			nameLine = i
		}
		if pathLine < 0 && strings.Contains(line, path) {
			pathLine = i
		}
	}
	if nameLine < 0 || pathLine < 0 {
		t.Fatalf("could not locate name (%d) / path (%d) rows; content:\n%s", nameLine, pathLine, content)
	}
	if pathLine <= nameLine {
		t.Errorf("path line (%d) must sit below the name line (%d)", pathLine, nameLine)
	}
}

func TestRemoveProjectPrompt_BodyColourRoles(t *testing.T) {
	for _, th := range []theme.Theme{testDarkTheme(t), testLightTheme(t)} {
		content := renderRemoveModalContent("fern-v1-api", "/Users/lucygray/Code/fennel", th, false)
		if seq := tokenFgSeq(t, th.StateDestructive); !strings.Contains(content, seq) {
			t.Errorf("[%v] project name must render in state.destructive SGR core %q; missing in:\n%s", themeLabel(th), seq, content)
		}
		if seq := tokenFgSeq(t, th.TextMuted); !strings.Contains(content, seq) {
			t.Errorf("[%v] path + consequence must render in text.muted SGR core %q; missing in:\n%s", themeLabel(th), seq, content)
		}
	}
}

func TestRemoveProjectPrompt_ConsequenceLine(t *testing.T) {
	content := renderRemoveModalContent("fern-v1-api", "/Users/lucygray/Code/fennel", testDarkTheme(t), false)

	if removeModalContains(content, killConsequence) {
		t.Errorf("delete consequence must NOT read as kill's, ending the session (record-only); got:\n%s", content)
	}
	for _, fragment := range []string{"Removes its name and group from Portal.", "Its aliases,", "your sessions and your files stay."} {
		if !removeModalContains(content, fragment) {
			t.Errorf("consequence must say what goes and what stays, %q; got:\n%s", fragment, content)
		}
	}
}

func TestRemoveProjectPrompt_Footer(t *testing.T) {
	for _, th := range []theme.Theme{testDarkTheme(t), testLightTheme(t)} {
		content := renderRemoveModalContent("fern-v1-api", "/Users/lucygray/Code/fennel", th, false)
		for _, frag := range []string{"y remove", "esc cancel"} {
			if !removeModalContains(content, frag) {
				t.Errorf("[%v] footer must contain %q; got:\n%s", themeLabel(th), frag, content)
			}
		}
		if seq := tokenFgSeq(t, th.AccentKey); !strings.Contains(content, seq) {
			t.Errorf("[%v] footer key glyphs must render in accent.key SGR core %q; missing in:\n%s", themeLabel(th), seq, content)
		}
	}
}

func TestRemoveProjectPrompt_SingleToneJoinedPanel(t *testing.T) {
	content := renderRemoveModalContent("fern-v1-api", "/Users/lucygray/Code/fennel", testDarkTheme(t), false)

	dividerCount := 0
	for raw := range strings.SplitSeq(content, "\n") {
		line := strings.TrimSpace(ansi.Strip(raw))
		if strings.HasPrefix(line, panelFrameTeeLeft) && strings.HasSuffix(line, panelFrameTeeRight) {
			dividerCount++
			interior := strings.TrimSuffix(strings.TrimPrefix(line, panelFrameTeeLeft), panelFrameTeeRight)
			if interior == "" || strings.Trim(interior, panelRuleGlyph) != "" {
				t.Errorf("divider interior must be all rule glyphs; got %q", interior)
			}
		}
	}
	if dividerCount != 2 {
		t.Errorf("delete modal must carry exactly 2 joined dividers (3 compartments); got %d", dividerCount)
	}
	if seq := tokenFgSeq(t, testDarkTheme(t).Border); !strings.Contains(content, seq) {
		t.Errorf("delete modal frame must be drawn in the border SGR core %q; missing", seq)
	}
}

func TestRemoveProjectPrompt_Colourless(t *testing.T) {
	content := renderRemoveModalContent("fern-v1-api", "/Users/lucygray/Code/fennel", testDarkTheme(t), true)
	if !removeModalContains(content, "▲ Remove project?") {
		t.Errorf("colourless delete modal must keep the ▲ destructive glyph + title; got:\n%s", content)
	}
	if seq := tokenFgSeq(t, testDarkTheme(t).StateDestructive); strings.Contains(content, seq) {
		t.Errorf("colourless delete modal must NOT paint the state.destructive hue %q (state via glyph+bold, not colour)", seq)
	}
	if !strings.Contains(content, "\x1b[1m") {
		t.Errorf("colourless delete modal must carry bold (SGR 1) for destructive emphasis; got:\n%s", content)
	}
	if !strings.ContainsAny(content, "╭╮╰╯├┤") {
		t.Errorf("colourless delete modal must keep the frame glyphs; got:\n%s", content)
	}
}

func TestRemoveProjectPrompt_LongPathTruncates(t *testing.T) {
	longPath := "/Users/lucygray/" + strings.Repeat("really-long-directory-segment/", 8) + "end"
	content := renderRemoveModalContent("fern-v1-api", longPath, testDarkTheme(t), false)
	lines := strings.Split(content, "\n")

	var pathLine string
	var frameWidth int
	for _, raw := range lines {
		line := ansi.Strip(raw)
		if frameWidth == 0 && strings.HasPrefix(strings.TrimSpace(line), panelFrameTopLeft) {
			frameWidth = len([]rune(strings.TrimSpace(line)))
		}
		if strings.Contains(line, "…") && strings.Contains(line, "segment/end ") {
			pathLine = line
		}
	}
	if pathLine == "" {
		t.Fatalf("could not locate a truncated path line; content:\n%s", content)
	}
	if removeModalContains(content, longPath) {
		t.Errorf("the full over-long path must not render verbatim (it must truncate); got:\n%s", content)
	}
	for _, raw := range lines {
		w := len([]rune(ansi.Strip(raw)))
		if frameWidth > 0 && w > frameWidth {
			t.Errorf("no row may exceed the frame width %d; got width %d for %q", frameWidth, w, ansi.Strip(raw))
		}
	}
}

// d is the Name field's, so an alias or a group begun without opening its box first
// removes nothing.
func TestProjectCard_OnlyItsNameFieldRemovesTheProject(t *testing.T) {
	for name, tt := range map[string]struct {
		to   []tea.KeyPressMsg
		want modalState
	}{
		"on the name":              {nil, modalRemove},
		"on the aliases' + slot":   {[]tea.KeyPressMsg{keyTab}, modalEditProject},
		"on an alias":              {[]tea.KeyPressMsg{keyTab, keyLeft}, modalEditProject},
		"on the group":             {[]tea.KeyPressMsg{keyTab, keyTab}, modalEditProject},
		"on the group's + slot":    {[]tea.KeyPressMsg{keyTab, keyTab, keyRight, keyRight, keyRight, keyRight}, modalEditProject},
		"back on the name by a ⇧⇥": {[]tea.KeyPressMsg{keyTab, keyShiftTab}, modalRemove},
	} {
		t.Run(name, func(t *testing.T) {
			store := &memoryProjects{catalog: groupedCatalog()}
			m := cardOn(t, store, "api", WithAliasEditor(&smAliasEditor{aliases: map[string]string{"a": "/code/harbour/api"}}))
			m, _ = pressKeys(m, tt.to...)
			if m, _ = pressKeys(m, press('d')); m.modal != tt.want {
				t.Errorf("d opened modal %v, want %v", m.modal, tt.want)
			}
			if tt.want != modalEditProject {
				return
			}
			m, cmd := pressKeys(m, press('y'))
			if m = settledAll(t, m, cmd); len(store.changes()) != 0 || len(m.catalog.Projects) != 3 {
				t.Errorf("dy asked for %q, leaving %d projects; want nothing done", store.changes(), len(m.catalog.Projects))
			}
		})
	}
}

// The log says a change made in the picker was made there.
func TestProjectCard_ItsChangesAreLoggedAsThePickers(t *testing.T) {
	folder := t.TempDir()
	store := project.NewStore(filepath.Join(t.TempDir(), "projects.json"))
	if _, err := store.Upsert(folder, "loom", "cli"); err != nil {
		t.Fatal(err)
	}
	aliases := &smAliasEditor{}
	m := New(fakeLister{}, WithProjectStore(store), WithProjectEditor(store), WithAliasEditor(aliases), WithDirKey(func(dir string) string { return dir }))
	m = resizedTo(t, m, 108, 44)
	m = asModel(t, dropCmd(m.Update(SessionsMsg{Sessions: []Session{{Name: "s1", Dir: folder}}})))
	m = asModel(t, dropCmd(m.Update(m.readProjects())))
	sink := logtest.Install(t)
	does := func(keys ...tea.KeyPressMsg) {
		t.Helper()
		for _, key := range keys {
			var cmd tea.Cmd
			m, cmd = pressKeys(m, key)
			m = settledAll(t, m, cmd)
		}
	}

	does(press('e'), keyEnter, press('2'), keyEnter)
	does(keyTab, keyEnter, press('l'), keyEnter, keyLeft, press('x'))
	does(keyShiftTab, press('d'), press('y'))

	for _, op := range []string{"modify", "rm"} {
		if got := sink.Records().Matching("projects", op).Only(t, op).AttrString(t, "via"); got != "tui" {
			t.Errorf("%s was logged as via=%s, want tui", op, got)
		}
	}
	if want := []smAliasSet{{"l", folder, "tui"}}; !slices.Equal(aliases.setCalls, want) || !slices.Equal(aliases.deletedVia, []string{"tui"}) {
		t.Errorf("aliases set %v and deleted via %q, want %v and via tui", aliases.setCalls, aliases.deletedVia, want)
	}
}
