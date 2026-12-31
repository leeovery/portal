package cmd

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"sync"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/hooks"
	"github.com/leeovery/portal/internal/runner"
)

var attachUnseenFunc = runner.AttachUnseen

// unseenTerminals stand in for a user's terminal, one in each session made with
// nobody there and a command to run, so its program is told as it starts that
// its reports are read. Each leaves by itself, and Portal, which holds them,
// waits for them as it goes.
type unseenTerminals struct {
	attacher attachConnector
	mu       sync.Mutex
	all      []*unseenTerminal
}

// unseenTerminal is one of them: the session it is for, and as that is shown.
type unseenTerminal struct {
	session, shown string
	leave          context.CancelFunc
	left           chan struct{}
}

func newUnseenTerminals(b backend.Backend) *unseenTerminals {
	return &unseenTerminals{attacher: attachConnector{backend: b, runners: openRunners(), takeWait: takeWait}}
}

// attach begins to attach an unseen terminal to the session name, shown as shown,
// just made and waiting for one before it starts its command.
func (u *unseenTerminals) attach(ctx context.Context, name, shown string) {
	ctx, leave := context.WithCancel(ctx)
	t := &unseenTerminal{session: name, shown: shown, leave: leave, left: make(chan struct{})}
	u.mu.Lock()
	u.all = append(u.all, t)
	u.mu.Unlock()
	go func() {
		defer close(t.left)
		defer leave()
		u.standIn(ctx, name)
	}()
}

// attachResuming is attach for a session just brought back, where it has a resume
// command to start.
func (u *unseenTerminals) attachResuming(ctx context.Context, name, shown string) {
	if hasResumeCommand(name) {
		u.attach(ctx, name, shown)
	}
}

func (u *unseenTerminals) attached() []*unseenTerminal {
	u.mu.Lock()
	defer u.mu.Unlock()
	return slices.Clone(u.all)
}

func (u *unseenTerminals) wait() {
	for _, t := range u.attached() {
		<-t.left
	}
}

// unseenNotice is how long the unseen terminals are waited for before anything is
// said of one: longer than an agent takes to start.
const unseenNotice = time.Second

// seeThrough is wait for within in all, naming on w each session that takes a
// while. One whose program asks nothing keeps its terminal until terminalWait, and
// loses only that by Portal going first.
func (u *unseenTerminals) seeThrough(w io.Writer, within time.Duration) {
	over, stop := context.WithTimeout(context.Background(), within)
	defer stop()
	late, stop := context.WithTimeout(over, unseenNotice)
	defer stop()
	for _, t := range u.attached() {
		if t.goneBy(late) {
			continue
		}
		if over.Err() == nil {
			_, _ = fmt.Fprintf(w, "Waiting for %s to start up…\n", t.shown)
		}
		if !t.goneBy(over) {
			return
		}
	}
}

// goneBy waits for t to leave until ctx is over, and reports whether it has.
func (t *unseenTerminal) goneBy(ctx context.Context) bool {
	select {
	case <-t.left:
		return true
	case <-ctx.Done():
	}
	select {
	case <-t.left:
		return true
	default:
		return false
	}
}

// leave has any unseen terminal of the session name go, as a user's is about to
// have it.
func (u *unseenTerminals) leave(name string) {
	for _, t := range u.attached() {
		if t.session == name {
			t.leave()
		}
	}
}

// hasResumeCommand reports whether the session name has a command to start as it
// is brought back. A store that can't be read may hold one.
func hasResumeCommand(name string) bool {
	store, err := loadHookStore()
	if err != nil {
		return true
	}
	onResume, err := store.LookupOnResume(name, hooks.ViaCLI)
	return err != nil || onResume.Found
}

// standIn attaches the unseen terminal, unless a user's has the session by now,
// whose own answers serve. It holds the session's take lock only until it is
// attached, as an open does until it leads: an open meanwhile takes the session
// from it at once, and nothing else makes one of its name. A session it can't
// lock is being opened or snoozed, so it is left alone. Whatever fails is
// logged: the session runs all the same, its program unheard.
func (u *unseenTerminals) standIn(ctx context.Context, name string) {
	b := u.attacher.backend
	release, err := u.attacher.runners.LockTake(ctx, name, takeLockWait())
	if err != nil {
		attachLogger.Warn("unseen attach skipped", "session", name, "detail", "lock", "error", err)
		return
	}
	release = sync.OnceFunc(release)
	defer release()
	if held, _ := backend.Held(ctx, b, name); held {
		attachLogger.Info("unseen attach skipped", "session", name, "detail", "a terminal has it already")
		return
	}
	command, err := b.UnseenAttach(ctx, name)
	if err != nil {
		attachLogger.Warn("unseen attach skipped", "session", name, "error", err)
		return
	}
	attached, ended := context.WithCancel(ctx)
	defer ended()
	holds := func(ctx context.Context) error {
		if held, err := backend.Held(ctx, b, name); !held {
			return errors.Join(errNotLeading, err)
		}
		return nil
	}
	asked, err := attachUnseenFunc(ctx, runner.Unseen{
		Session: name, Command: command, Within: terminalWait,
		Began: func() { go u.attacher.awaitLead(attached, name, holds, release) },
	})
	if err != nil {
		attachLogger.Warn("unseen attach failed", "session", name, "error", err)
		return
	}
	result := "asked"
	if !asked {
		result = "not asked"
	}
	attachLogger.Info("unseen attach ended", "session", name, "result", result)
}
