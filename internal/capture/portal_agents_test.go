package capture

import (
	"regexp"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/charmbracelet/x/ansi"
)

// The clip's first frame, which stands for it wherever it isn't played, has a session
// in every state, all of them on the screen, and nothing cut.
func TestTheAgentsScenarioOpensOnEveryStateWithNothingCut(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := playScenario(t, scenarioNamed(t, "portal-agents"), harnessSize)
		screen := p.screen()
		for _, heading := range []string{"ASKING  1", "WAITING  3", "WORKING  4", "IDLE  1", "RUNNING  1", "SHELL  1", "ASLEEP  7"} {
			if !strings.Contains(screen, "▼ "+heading) {
				t.Errorf("the first frame has no heading %q:\n%s", heading, screen)
			}
		}
		for _, s := range agentsSessions() {
			if rowNaming(screen, s.DisplayName()+" ") == "" {
				t.Errorf("the first frame has no row of %s:\n%s", s.DisplayName(), screen)
			}
			if s.Label != "" && strings.Contains(screen, s.Name) {
				t.Errorf("the first frame has %s's name beside its label", s.Name)
			}
		}
		if strings.Contains(screen, "more") || strings.Contains(screen, "…") {
			t.Errorf("the first frame has something cut:\n%s", screen)
		}
		if row := rowNaming(p.highlighted(), asker); !strings.Contains(row, "▌ "+firstSpun) {
			t.Errorf("its row reads %q, want the highlight on %s, at work", row, asker)
		}
	})
}

// Portal names a session after its project, and six characters.
func TestTheAgentsSessionsAreNamedAsPortalNamesThem(t *testing.T) {
	named := regexp.MustCompile(`^[a-z]+-[A-Za-z0-9]{6}$`)
	var names, labels []string
	sessions := tourWorld().Lister.sessions
	for _, s := range sessions {
		if !named.MatchString(s.Name) || !strings.HasSuffix(s.Project, "/"+strings.Split(s.Name, "-")[0]) {
			t.Errorf("a session in %s is named %q, want its project's name and six characters", s.Project, s.Name)
		}
		names = append(names, s.Name)
		if s.Label != "" {
			labels = append(labels, s.Label)
		}
	}
	slices.Sort(names)
	if len(slices.Compact(names)) != len(sessions) {
		t.Errorf("two sessions share a name: %q", names)
	}
	if want := []string{"refund emails", "billing page", "import clean-up", "harbour photos"}; !slices.Equal(labels, want) {
		t.Errorf("those labelled are %q, want %q alone", labels, want)
	}
}

// The restart leaves the same sessions, every one asleep, on no terminal.
func TestTheAgentsRestartLeavesTheSameSessionsAsleep(t *testing.T) {
	before, after := agentsWorld().Lister.sessions, agentsRestartedWorld().Lister.sessions
	if len(before) != len(after) {
		t.Fatalf("%d sessions before the restart, %d after", len(before), len(after))
	}
	for i, s := range after {
		if s.Name != before[i].Name || s.Label != before[i].Label || !s.Asleep || s.Attached {
			t.Errorf("after the restart there is %+v, want %s asleep, on no terminal", s, before[i].Name)
		}
	}
	if fx := agentsRestartedWorld(); !fx.stop.At.Before(fx.asOf) {
		t.Errorf("the list is as of %s, before the restart it tells of, at %s", fx.asOf, fx.stop.At)
	}
}

// What a brought-back session shows is what Portal and its agent print: Portal says
// nothing of the command it runs.
func TestAConversationBroughtBackIsTheOneSaved(t *testing.T) {
	back := cameBack(0, "")
	if back != agentsHistories[asker]+blockCursor {
		t.Errorf("brought back, it shows\n%s\nwant what was saved, and nothing of Portal's own", back)
	}
	if done := isDone(0, ""); Plain(done) != Plain(fixed+inputLine(" ")) {
		t.Errorf("resumed, it shows\n%s\nwant the conversation as it was left, its input waiting", done)
	}
}

// Every screen the scenarios' agents draw fits the preview at 120 cells, with nothing cut
// but the input line's rules.
func TestTheAgentsScreensFitThePreview(t *testing.T) {
	const previewCells = 69 // The room in the preview's box, beside the list.
	for _, s := range everyScenario(t) {
		for _, screen := range s.screens() {
			for row := range strings.Lines(Plain(screen)) {
				row = strings.TrimSuffix(row, "\n")
				if cells := ansi.StringWidth(row); cells > previewCells && strings.Trim(row, "─") != "" {
					t.Errorf("the row %q is %d cells, want the preview's %d at most", row, cells, previewCells)
				}
			}
		}
	}
}

// A key that lands late costs the clip nothing: what the agent does with its answer is
// counted from the answer, so it is still seen to edit, test and finish.
func TestTheAgentsAnswerMayLandLate(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := playScenario(t, scenarioNamed(t, "portal-agents"), harnessSize)
		const late = 9 * time.Second
		p.press(offset(6), keyEnter())
		p.press(late, keyRune('1'), keyEnter())
		for _, step := range []struct {
			after time.Duration
			says  string
		}{
			{after: 400 * time.Millisecond, says: "Working…"},
			{after: 1300 * time.Millisecond, says: "+ inv.Key"},
			{after: 3 * time.Second, says: "Running the tests… 1s"},
			{after: 5200 * time.Millisecond, says: "The tests pass."},
		} {
			p.until(late + step.after)
			if screen := p.screen(); !strings.Contains(screen, step.says) {
				t.Errorf("%s after a late answer, the screen is\n%s\nwant %q", step.after, screen, step.says)
			}
		}
	})
}
