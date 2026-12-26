package tui

import (
	"fmt"
	"io"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/project"
)

// projectSave is a change of the user's to the projects. what names it, as in
// "api's group".
type projectSave struct {
	what string
	// ended closes once it is over, and err is why it failed.
	ended chan struct{}
	err   error
	// late is that it has taken long enough to say so.
	late bool
}

type (
	// projectSavedMsg is the end of save, with the projects as it left them.
	projectSavedMsg struct {
		save     *projectSave
		projects ProjectsLoadedMsg
	}
	saveLateMsg struct{ save *projectSave }
)

// saveNotice is how long a save takes before anything says it is under way: one
// lands in a few milliseconds, unless another Portal holds the projects' lock or
// a disk isn't answering.
const saveNotice = time.Second

// saveProjects makes change off the update loop, since it waits for the projects'
// lock and reads the disk. It begins at once, whatever the picker does next, but
// waits for those before it, so the last made is the one kept.
func (m *Model) saveProjects(what string, change func() error) tea.Cmd {
	save := &projectSave{what: what, ended: make(chan struct{})}
	before := m.saves
	m.saves = append(slices.Clone(before), save)
	go func() {
		defer close(save.ended)
		if len(before) > 0 {
			<-before[len(before)-1].ended
		}
		save.err = change()
	}()
	reader := *m
	return tea.Batch(
		func() tea.Msg {
			<-save.ended
			return projectSavedMsg{save, reader.readProjects(save.err)}
		},
		tea.Tick(saveNotice, func(time.Time) tea.Msg { return saveLateMsg{save} }),
	)
}

func (m Model) landProjectSaved(msg projectSavedMsg) (tea.Model, tea.Cmd) {
	m.saves = slices.DeleteFunc(slices.Clone(m.saves), func(s *projectSave) bool { return s == msg.save })
	return m.applyProjectsLoaded(msg.projects)
}

// stillSaving is what a card says of a save that is taking a while, empty for
// none.
func (m Model) stillSaving() string {
	for _, save := range m.saves {
		if save.late {
			return fmt.Sprintf("Still saving %s…", save.what)
		}
	}
	return ""
}

// FinishSaves waits, the picker having closed, for the saves it hasn't said the
// end of, and returns why each failed or wasn't waited for any longer: they have
// as long as one may wait for the projects' lock, and a second over. One that
// takes a while is named on w, the terminal showing nothing meanwhile.
func (m Model) FinishSaves(w io.Writer) []error {
	late, over := time.NewTimer(saveNotice), time.NewTimer(project.LockWait+time.Second)
	defer late.Stop()
	defer over.Stop()
	var failed []error
	for i, save := range m.saves {
		select {
		case <-save.ended:
		case <-late.C:
			_, _ = fmt.Fprintf(w, "Waiting for %s to be saved…\n", save.what)
			select {
			case <-save.ended:
			case <-over.C:
				return append(failed, unsaved(m.saves[i:])...)
			}
		case <-over.C:
			return append(failed, unsaved(m.saves[i:])...)
		}
		if save.err != nil {
			failed = append(failed, save.err)
		}
	}
	return failed
}

// unsaved says of each of saves that it was waited for no longer.
func unsaved(saves []*projectSave) []error {
	said := make([]error, len(saves))
	for i, save := range saves {
		said[i] = fmt.Errorf("Portal stopped waiting for %s to be saved, so it may not be.", save.what) //nolint:staticcheck // user-facing message
	}
	return said
}
