package cmd

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/tui"
)

// themesAskedOf is whether each of three pickers of one run, over config.json as setup
// leaves it, comes up asking for a theme, each being left by Esc.
func themesAskedOf(t *testing.T, setup func(t *testing.T)) []bool {
	t.Helper()
	t.Setenv("PORTAL_PROJECTS_FILE", t.TempDir()+"/projects.json")
	t.Setenv("PORTAL_ALIASES_FILE", t.TempDir()+"/aliases")
	useThemesDir(t)
	setup(t)

	var asked []bool
	withFuncSeam(t, &runProgramFunc, func(m tui.Model, _ <-chan struct{}) (tea.Model, error) {
		for _, msg := range []tea.Msg{
			tea.WindowSizeMsg{Width: 120, Height: 40}, tui.SessionsMsg{Sessions: []tui.Session{{Name: "api-x7Kd9a"}}},
			tui.ProjectsLoadedMsg{}, darkBackgroundReply,
		} {
			m = update(t, m, msg)
		}
		asked = append(asked, strings.Contains(frameOf(m), "Pick your theme"))
		time.Sleep(pickerRest) // A key on its way answers nothing.
		return update(t, m, tea.KeyPressMsg{Code: tea.KeyEscape}), nil
	})
	cmd := contextCommand()
	withUntoldFailures(cmd)
	for range 3 {
		if _, err := reopenPicker(cmd, backendtest.New(), pickerLanding{}); err != nil {
			t.Fatalf("reopenPicker: %v", err)
		}
	}
	return asked
}

func TestARunAsksForAThemeOnce(t *testing.T) {
	for name, tt := range map[string]struct {
		setup func(t *testing.T)
		want  []bool
	}{
		"and has it": {func(t *testing.T) { setConfigFile(t, `{}`) }, []bool{true, false, false}},
		"though it can't save it": {
			func(t *testing.T) { makeConfigDirUnwritable(t, setConfigFile(t, `{}`)) }, []bool{true, false, false},
		},
		"nor at all over one fixed beside what is no theme": {
			func(t *testing.T) { setConfigFile(t, `{"theme":"nord","theme_light":["x"]}`) }, []bool{false, false, false},
		},
		"nor over a file it can't read": {func(t *testing.T) { setConfigFile(t, `{"theme":`) }, []bool{false, false, false}},
	} {
		t.Run(name, func(t *testing.T) {
			if got := themesAskedOf(t, tt.setup); !slices.Equal(got, tt.want) {
				t.Errorf("the run's pickers asked %v, want %v", got, tt.want)
			}
		})
	}
}
