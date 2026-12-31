package tui

import (
	"fmt"
	"io"
	"slices"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/project"
)

// underWay is something the user asked for that is seen through whatever the picker
// does next, quitting included: a change to the projects, a session to start, or
// what is done to one.
type underWay struct {
	act
	// show makes a save's change to what is shown before it is stored.
	show shownChange
	// taken is set by whichever comes first, it beginning or Portal giving up on it,
	// and the other then doesn't happen.
	taken atomic.Bool
	// turn, where there is one, is closed once it may begin.
	turn chan struct{}
	// ended closes once it is over, and err is why it failed.
	ended chan struct{}
	err   error
	// made is the session a start or an open made, once it has ended.
	made string
	// late is that it has taken long enough to say so.
	late bool
	// naming is the name a save gives a group, and refused that a key was for it
	// (group_naming.go).
	naming  naming
	refused bool
	// folds is what becomes of the folds as it is stored, nil for nothing.
	folds func(folds) folds
}

// shownChange makes a change to a catalog, telling folders apart by key.
type shownChange func(c project.Catalog, key func(string) string) project.Catalog

// act is how something under way is told of, as in "api's group", "saving" and
// "saved". of names what it is of for certain, where another may be called the same.
type act struct{ what, doing, done, of string }

func saving(what string) act { return act{what: what, doing: "saving", done: "saved"} }

// savingOf is saving for what is the project p's.
func savingOf(p project.Project, what string) act {
	return act{what: p.Name + "'s " + what, doing: "saving", done: "saved", of: p.Path}
}

// begin has do run at once, or once before has ended, where that isn't nil, and its turn
// has come, where it has one.
func (u *underWay) begin(before *underWay, do func() error) {
	u.ended = make(chan struct{})
	go func() {
		defer close(u.ended)
		if before != nil {
			<-before.ended
		}
		if u.turn != nil {
			<-u.turn
		}
		if u.taken.CompareAndSwap(false, true) {
			u.err = FailureOf(u.of, do())
		}
	}()
}

type (
	// projectSavedMsg is the end of save, with the projects as it left them.
	projectSavedMsg struct {
		save     *underWay
		projects ProjectsLoadedMsg
	}
	saveLateMsg struct{ save *underWay }
)

// lateNotice is how long something takes before anything says it is under way: a
// save lands in a few milliseconds, unless another Portal holds the projects' lock
// or a disk isn't answering, and a session starts in a fraction of a second.
const lateNotice = time.Second

// saveProjects makes change off the update loop, since it waits for the projects'
// lock and reads the disk. It begins at once, but waits for those before it, so the
// last made is the one kept. Until it lands everything shows the projects as show
// has them.
func (m *Model) saveProjects(a act, show shownChange, change func() error) tea.Cmd {
	return m.save(&underWay{act: a, show: show}, change)
}

func (m *Model) save(save *underWay, change func() error) tea.Cmd {
	var before *underWay
	if n := len(m.saves); n > 0 {
		before = m.saves[n-1]
	}
	folds := m.foldPersister
	save.begin(before, func() error {
		err := change()
		if err == nil && save.folds != nil {
			keepFolds(folds, save.folds)
		}
		return err
	})
	m.saves = append(slices.Clone(m.saves), save)
	m.showProjects()
	reader := *m
	return tea.Batch(
		func() tea.Msg {
			<-save.ended
			return projectSavedMsg{save, reader.readProjects()}
		},
		tea.Tick(lateNotice, func(time.Time) tea.Msg { return saveLateMsg{save} }),
	)
}

// landProjectSaved takes in the end of a save, and of any before it, whose own word
// may come later. One that was stored counts as stored from here, not only once the
// read of it is taken in, so nothing shown goes back on it between the two.
func (m Model) landProjectSaved(msg projectSavedMsg) (tea.Model, tea.Cmd) {
	over := slices.Index(m.saves, msg.save) + 1
	for _, save := range m.saves[:over] {
		if save.err != nil {
			m.landFailed(save)
			continue
		}
		if save.folds != nil {
			m.folds = save.folds(m.folds)
		}
		if save.naming != (naming{}) {
			m.follow(save.naming)
		}
		if msg.projects.read >= m.projectsRead {
			m.storedCatalog = save.show(m.storedCatalog, m.keyOf)
		}
	}
	m.saves = slices.Clone(m.saves[over:])
	m.showCatalog()
	m, cmd := m.applyProjectsLoaded(msg.projects)
	// The read brings its rows with it only where none newer has landed.
	m.showProjects()
	return m, cmd
}

// landFailed has why save failed told.
func (m *Model) landFailed(save *underWay) {
	if save.naming != (naming{}) {
		m.nameRefused(save.err)
		return
	}
	m.failures.add(save.err)
}

// goesOn is what is said of u while it takes a while.
func (u *underWay) goesOn() string { return fmt.Sprintf("Still %s %s…", u.doing, u.what) }

// stillSaving is what a card says of a save that is taking a while, empty for
// none.
func (m Model) stillSaving() string {
	for _, save := range m.saves {
		if save.late {
			return save.goesOn()
		}
	}
	return ""
}

// SeeThroughWait is how long a picker that has closed is waited for, in all: as long
// as a save may wait for the projects' lock, and a second over.
const SeeThroughWait = project.LockWait + time.Second

// SeeThrough waits, the picker having closed, for what is still under way, and
// returns every failure the picker hasn't told of, and what it gave up on. One that
// takes a while is named on w, the terminal showing nothing meanwhile. Portal lives on
// beside the attach of a session picked, and so does what is being done to others:
// that isn't waited for, and is rest. So is what an open was bringing back, where that
// isn't the session picked: the user left it as the picker closed, whatever closed it.
func (m Model) SeeThrough(w io.Writer) (failed []error, rest Unfinished) {
	if back := m.opening.back; back != nil && back.session.Name != m.selected {
		m.leave()
	}
	m.failures.dropAloneGone()
	begun, from := slices.Concat(m.saves, m.starts), time.Now()
	if m.selected != "" {
		rest.acts = m.acts
	} else {
		begun = append(begun, underWayOf(m.acts)...)
	}
	failed = AddFailures(m.failures.untold, seeThrough(w, SeeThroughWait, begun)...)
	if m.selected == "" {
		m.tellStarted(w)
	}
	rest.left = SeeThroughWait - time.Since(from)
	return failed, rest
}

// Unpicked is m with any session it picked not to be opened after all.
func (m Model) Unpicked() Model {
	m.selected = ""
	return m
}

// tellStarted names on w each session the picker started and left before it could be
// opened or listed, since nothing else will.
func (m Model) tellStarted(w io.Writer) {
	for _, u := range m.starts {
		if closed(u.ended) && u.made != "" {
			_, _ = fmt.Fprintf(w, "Portal started %s in %s, without opening it.\n", u.made, oneLine(m.shortDir(u.of)))
		}
	}
}

// seeThrough waits for each of begun, for wait in all, and returns why each that
// failed did, and which it gave up on.
func seeThrough(w io.Writer, wait time.Duration, begun []*underWay) []error {
	late, over := make(chan struct{}), make(chan struct{})
	defer time.AfterFunc(lateNotice, func() { close(late) }).Stop()
	defer time.AfterFunc(wait, func() { close(over) }).Stop()
	var failed []error
	for _, u := range begun {
		if err := u.seenThrough(w, late, over); err != nil {
			failed = append(failed, err)
		}
	}
	return failed
}

func (u *underWay) seenThrough(w io.Writer, late, over <-chan struct{}) error {
	select {
	case <-u.ended:
	case <-over:
	case <-late:
		if !closed(u.ended) && !closed(over) {
			_, _ = fmt.Fprintf(w, "Waiting for %s to be %s…\n", u.what, u.done)
		}
	}
	select {
	case <-u.ended:
	case <-over:
	}
	if closed(u.ended) {
		return u.err
	}
	if u.taken.CompareAndSwap(false, true) {
		return FailureOf(u.of, fmt.Errorf("Portal stopped waiting before it could begin on %s, so it won't be %s.", u.what, u.done)) //nolint:staticcheck // user-facing message
	}
	return FailureOf(u.of, fmt.Errorf("Portal stopped waiting for %s to be %s, and doesn't know whether it was.", u.what, u.done)) //nolint:staticcheck // user-facing message
}

func closed(c <-chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
}
