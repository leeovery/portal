package tui

import (
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/project"
)

// underWay is something the user asked for that is seen through whatever the picker
// does next, quitting included: a change to the projects, or a session to start.
type underWay struct {
	act
	// show makes the change to a catalog, telling folders apart by key, so that it
	// is shown before it is stored. A session has none.
	show func(c project.Catalog, key func(string) string) project.Catalog
	// taken is set by whichever comes first, it beginning or Portal giving up on it,
	// and the other then doesn't happen.
	taken atomic.Bool
	// ended closes once it is over, made being that it happened and err why it
	// failed.
	ended chan struct{}
	made  bool
	err   error
	// late is that it has taken long enough to say so.
	late bool
	// naming is the name a save gives a group, and rests are the saves that gave
	// their names to the groups it is of itself.
	naming naming
	rests  []*underWay
	// named is that what is shown has naming in it.
	named bool
}

// errFellWith ends a save one it rests on wasn't made before. By then the name it
// has for a group may be another's.
var errFellWith = errors.New("what it followed wasn't done")

// act is how something under way is told of, as in "api's group", "saving" and
// "saved".
type act struct{ what, doing, done string }

func saving(what string) act { return act{what, "saving", "saved"} }

// begin has do run at once, or once before has ended, where that isn't nil.
func (u *underWay) begin(before *underWay, do func() error) {
	u.ended = make(chan struct{})
	go func() {
		defer close(u.ended)
		if before != nil {
			<-before.ended
		}
		if u.taken.CompareAndSwap(false, true) {
			u.err = u.standing(do)
			u.made = u.err == nil
		}
	}()
}

// standing is do, unless a save u rests on wasn't made, all of them being over.
func (u *underWay) standing(do func() error) error {
	if slices.ContainsFunc(u.rests, func(on *underWay) bool { return !on.made }) {
		return errFellWith
	}
	return do()
}

// restsOn reports whether u can't be made unless on is.
func (u *underWay) restsOn(on *underWay) bool {
	return slices.ContainsFunc(u.rests, func(r *underWay) bool { return r == on || r.restsOn(on) })
}

// failure is why u failed, and with it what of saves fell too.
func (u *underWay) failure(saves []*underWay) error {
	var fell []string
	for _, save := range saves {
		if what := save.doing + " " + save.what; save.restsOn(u) && !slices.Contains(fell, what) {
			fell = append(fell, what)
		}
	}
	if u.err == nil || len(fell) == 0 {
		return u.err
	}
	return fmt.Errorf("%w, so this wasn't done either: %s", u.err, strings.Join(fell, ", "))
}

// toldWithAnother reports whether u fell with a save that failed, whose failure
// tells of it.
func (u *underWay) toldWithAnother() bool {
	return errors.Is(u.err, errFellWith) && slices.ContainsFunc(u.rests, func(on *underWay) bool {
		return on.toldWithAnother() || on.err != nil && !errors.Is(on.err, errFellWith)
	})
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
// has them. groups are those it is of, by the names they are shown by: where a save
// still to land gave one its name and fails, this isn't made.
func (m *Model) saveProjects(a act, show func(c project.Catalog, key func(string) string) project.Catalog, change func() error, groups ...string) tea.Cmd {
	save := &underWay{act: a, show: show, naming: namingBetween(m.catalog, show(m.catalog, m.keyOf)), rests: m.namedBy(groups)}
	var before *underWay
	if n := len(m.saves); n > 0 {
		before = m.saves[n-1]
	}
	save.begin(before, change)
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
// read of it is taken in, so nothing shown goes back on it between the two. One that
// failed is told of with those that rest on it, which end as it does.
func (m Model) landProjectSaved(msg projectSavedMsg) (tea.Model, tea.Cmd) {
	saves, over := m.saves, slices.Index(m.saves, msg.save)+1
	var renames renames
	for _, save := range saves[:over] {
		renames.turn(save, save.made)
		switch {
		case save.err != nil && !save.toldWithAnother():
			m.failures.add(save.failure(saves))
		case save.made && msg.projects.read >= m.projectsRead:
			m.storedCatalog = save.show(m.storedCatalog, m.keyOf)
		}
	}
	m.saves = slices.Clone(saves[over:])
	m.showNamed(renames)
	m, cmd := m.applyProjectsLoaded(msg.projects)
	// The read brings its rows with it only where none newer has landed.
	m.showProjects()
	return m, cmd
}

// stillSaving is what a card says of a save that is taking a while, empty for
// none.
func (m Model) stillSaving() string {
	for _, save := range m.saves {
		if save.late {
			return fmt.Sprintf("Still %s %s…", save.doing, save.what)
		}
	}
	return ""
}

// SeeThrough waits, the picker having closed, for what is still under way, and
// returns every failure the picker hasn't told of, and what it gave up on. Each has
// as long as a save may wait for the projects' lock, and a second over. One that
// takes a while is named on w, the terminal showing nothing meanwhile.
func (m Model) SeeThrough(w io.Writer) []error {
	late, over := make(chan struct{}), make(chan struct{})
	defer time.AfterFunc(lateNotice, func() { close(late) }).Stop()
	defer time.AfterFunc(project.LockWait+time.Second, func() { close(over) }).Stop()
	failed := slices.Clone(m.failures.untold)
	for _, u := range slices.Concat(m.saves, m.starts) {
		if err := u.seenThrough(w, m.saves, late, over); err != nil {
			failed = append(failed, err)
		}
	}
	return failed
}

// seenThrough waits for u, one of saves where it is a save, returning what is to be
// told of it.
func (u *underWay) seenThrough(w io.Writer, saves []*underWay, late, over <-chan struct{}) error {
	select {
	case <-u.ended:
	case <-late:
		if !closed(u.ended) && !closed(over) {
			_, _ = fmt.Fprintf(w, "Waiting for %s to be %s…\n", u.what, u.done)
		}
	}
	select {
	case <-u.ended:
	case <-over:
	}
	ended := closed(u.ended)
	switch {
	case ended && u.toldWithAnother():
		return nil
	case ended && !errors.Is(u.err, errFellWith):
		return u.failure(saves)
	case ended, u.taken.CompareAndSwap(false, true):
		return fmt.Errorf("Portal stopped waiting before it could begin on %s, so it won't be %s.", u.what, u.done) //nolint:staticcheck // user-facing message
	}
	return fmt.Errorf("Portal stopped waiting for %s to be %s, and doesn't know whether it was.", u.what, u.done) //nolint:staticcheck // user-facing message
}

func closed(c <-chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
}
