package saver

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/fileutil"
	"github.com/leeovery/portal/internal/log"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
	"github.com/leeovery/portal/internal/vtcapture"
)

const (
	// captureEvery is the least time between two asks for one creation's
	// history.
	captureEvery = time.Minute
	// cleanEvery is the least time between two removals of the scrollback
	// files no entry names.
	cleanEvery = time.Minute
	// abandonedAfter is how old a write's temp file in the scrollback
	// directory must be to be one a crash left, not one a write has under
	// way.
	abandonedAfter = time.Hour
	// captureBudget is how long into a poll's captures it may start another
	// History. One under way is never cut short, keeping the backend's own
	// ceiling, so a session whose history takes longer than the budget is
	// still saved, and a poll's captures take at most the budget and one
	// call.
	captureBudget = 3 * time.Second
)

var captureLogger = log.For("capture")

// scrollback saves what the sessions show, each creation's scrollback and its
// full-screen program's last screen to files of its own in the state directory
// dir.
type scrollback struct {
	backend backend.Backend
	dir     string
	now     func() time.Time
	// creations is what the saver last did with each creation's history, by
	// the creation's scrollback file.
	creations map[string]creation
	// cleaned is when the files no entry names were last removed.
	cleaned time.Time
	// tooLarge holds each session whose history was too large to read, once
	// the saver has warned of it.
	tooLarge map[string]bool
}

type creation struct {
	asked time.Time
	// flagged is that the last listing to show it answering found it flagged.
	flagged bool
	// transcript and screen are what the index last named each of its files
	// with, none once the file is written again until the index names it: a
	// write the index didn't name is made again.
	transcript, screen content
}

// of is what the index last named the creation's file for a capture of screen,
// or of its transcript, with.
func (c *creation) of(screen bool) *content {
	if screen {
		return &c.screen
	}
	return &c.transcript
}

// content is what a file holds, by its hash; the zero content is none.
type content struct {
	named bool
	sum   [sha256.Size]byte
}

// files are a creation's own, relative to the state directory. Its transcript's
// is the key the saver remembers the creation by.
type files struct {
	transcript, screen string
}

func filesOf(s backend.Session) (files, error) {
	transcript, err := state.SessionScrollbackFile(s.Name, s.Created, s.PID)
	if err != nil {
		return files{}, err
	}
	screen, err := state.SessionScreenFile(s.Name, s.Created, s.PID)
	return files{transcript: transcript, screen: screen}, err
}

// of is the file a capture of screen, or of the transcript, is written to.
func (f files) of(screen bool) string {
	if screen {
		return f.screen
	}
	return f.transcript
}

func (c creation) due(at time.Time) bool {
	return c.asked.IsZero() || at.Sub(c.asked) >= captureEvery
}

// capture is what one History of a session gave: its transcript or, with the
// session on the alternate screen, the one screen of its full-screen program.
type capture struct {
	session backend.Session
	// creation is the key of the creation captured.
	creation string
	screen   bool
	// file is the file it was written to, waiting for the index to name it:
	// empty when it is what the index last named the creation's with.
	file    string
	content content
}

// capture saves, for a poll, the history of each session the listing shows
// answering that is due a capture: at most once every captureEvery per
// creation. A session the poll's captureBudget runs out before is not asked,
// so stays due. It returns every capture that landed, one unchanged among them,
// as each says which screen its session is on.
func (sb *scrollback) capture(ctx context.Context, l listing) []capture {
	until := sb.now().Add(captureBudget)
	return sb.each(ctx, l, func(memo creation) bool {
		return sb.now().Before(until) && memo.due(l.at)
	})
}

// flush saves, for a flush, the history of every session the listing shows
// answering, however recently it was asked, and returns what it wrote.
func (sb *scrollback) flush(ctx context.Context, l listing) []capture {
	captures := sb.each(ctx, l, func(creation) bool { return true })
	return slices.DeleteFunc(captures, func(c capture) bool { return c.file == "" })
}

// each saves the history of each session the listing shows answering whose
// creation ask takes, by what the saver last did with it, outside the commit
// lock, as History can take seconds: never once ctx ends, never while Portal
// is restoring the session, and writing only a history that differs from the
// one the index last named. It returns the captures that didn't fail.
//
// A session whose flag has come down since the last listing waits for the next:
// answering the resume panel lowers it straight after writing the sequence that
// leaves the panel's screen, so a history asked for now could still be the
// panel.
func (sb *scrollback) each(ctx context.Context, l listing, ask func(creation) bool) []capture {
	listed := map[string]creation{}
	var captures []capture
	for _, live := range l.answered {
		own, err := filesOf(live)
		if err != nil {
			continue
		}
		memo := sb.creations[own.transcript]
		wasFlagged := memo.flagged
		memo.flagged = state.Flagged(sb.dir, live.Name)
		if ctx.Err() == nil && !wasFlagged && !memo.flagged && ask(memo) {
			memo.asked = l.at
			if c, ok := sb.save(ctx, live, own, memo); ok {
				captures = append(captures, c)
				if c.file != "" {
					*memo.of(c.screen) = content{}
				}
			}
		}
		listed[own.transcript] = memo
	}
	sb.creations = listed
	return captures
}

// save asks for the session's history and writes it to own, its creation's
// files, unless it is what the index last named that file with, reporting the
// capture, and false when there is none. A history of the alternate screen
// holds none of the main screen and its scrollback, so it goes to the
// creation's screen file, never over a saved transcript. A blank one, as a
// program that has yet to draw gives, is no capture at all: it would replace
// what was saved with nothing, and says nothing of which screen the session is
// on.
func (sb *scrollback) save(ctx context.Context, live backend.Session, own files, memo creation) (capture, bool) {
	vt, err := sb.backend.History(ctx, live.Name, 0)
	if err == nil && vtcapture.Blank(vt) {
		err = errBlank
	}
	if err != nil {
		sb.skipped(live.Name, err)
		return capture{}, false
	}
	c := capture{
		session: live, creation: own.transcript, screen: vtcapture.AlternateScreen(vt),
		content: content{named: true, sum: sha256.Sum256(vt)},
	}
	if *memo.of(c.screen) == c.content {
		return c, true
	}
	c.file = own.of(c.screen)
	target := filepath.Join(sb.dir, filepath.FromSlash(c.file))
	if err := sb.write(target, vt, live.Name); err != nil {
		captureLogger.Warn("write failed", "session", live.Name, "path", target, "error", err, "error_class", fileutil.ClassifyWriteError(err))
		return capture{}, false
	}
	return c, true
}

var errBlank = errors.New("its screen is blank")

// skipped logs a history the saver didn't save: at DEBUG when the session had
// no screen to give or a blank one, didn't answer in time or has ended, as the
// next poll it is due asks again, and at WARN for any other failure. A history
// too large to read is asked for again too, but will likely stay too large, its
// saved transcript growing stale: the saver warns of it once for each session
// in its run, and logs it at DEBUG after.
func (sb *scrollback) skipped(session string, err error) {
	if errors.Is(err, backend.ErrHistoryTooLarge) && !sb.tooLarge[session] {
		sb.tooLarge[session] = true
		captureLogger.Warn("capture too large", "session", session, "error", err)
		return
	}
	for _, skip := range []error{backend.ErrHistoryUnavailable, backend.ErrHistoryTooLarge, backend.ErrTimeout, backend.ErrNoSuchSession, errBlank} {
		if errors.Is(err, skip) {
			captureLogger.Debug("capture skipped", "session", session, "error", err)
			return
		}
	}
	captureLogger.Warn("capture failed", "session", session, "error", err)
}

// write replaces the file target with vt, making the scrollback directory
// 0700 first. A directory sync that fails once the file has landed is a
// warning, the file written all the same.
func (sb *scrollback) write(target string, vt []byte, session string) error {
	if err := os.MkdirAll(state.ScrollbackDir(sb.dir), 0o700); err != nil {
		return fmt.Errorf("%w: make the scrollback directory: %w", fileutil.ErrWriteTempCreate, err)
	}
	return fileutil.AtomicWrite0600(target, vt, fileutil.ReportUnsynced(func(err error) {
		captureLogger.Warn("unsynced", "session", session, "path", target, "error", err, "error_class", fileutil.ClassifyWriteError(err))
	}))
}

// name names the file of each capture written in its session's entry of idx,
// the index as read under the commit lock, and returns those it named. One of
// an entry that is no longer the capture's is left unnamed, for clean to
// remove.
func (sb *scrollback) name(idx *sessionindex.Index, captures []capture) []capture {
	var named []capture
	for _, c := range captures {
		if c.file == "" || !sb.current(idx, c) {
			continue
		}
		if c.screen {
			idx.SetScreen(c.session.Name, c.file)
		} else {
			idx.SetScrollback(c.session.Name, c.file)
		}
		named = append(named, c)
	}
	return named
}

// clearScreens names no screen in idx for each session a poll's captures found
// back on its main screen, changed since it was last saved or not, and returns
// those captures. A flush never clears one: at a shutdown a program gets a
// SIGTERM of its own, and may leave the alternate screen before the flush
// looks, when its last screen is the one to keep.
func (sb *scrollback) clearScreens(idx *sessionindex.Index, captures []capture) []capture {
	var back []capture
	for _, c := range captures {
		if !c.screen && sb.current(idx, c) {
			idx.ClearScreen(c.session.Name)
			back = append(back, c)
		}
	}
	return back
}

// current reports whether the capture's session's entry of idx still records
// the creation captured, with Portal still not restoring the session.
func (sb *scrollback) current(idx *sessionindex.Index, c capture) bool {
	e, ok := idx.Lookup(c.session.Name)
	return ok && e.SameCreation(c.session.Created, c.session.PID) && !state.Flagged(sb.dir, c.session.Name)
}

// saved remembers what the index now names each named capture's file with, so
// the same is not written again.
func (sb *scrollback) saved(named []capture) {
	for _, c := range named {
		memo := sb.creations[c.creation]
		*memo.of(c.screen) = c.content
		sb.creations[c.creation] = memo
	}
}

// screensCleared forgets the screen of each session the index names none for
// any more, so the same screen is written again should its program return.
func (sb *scrollback) screensCleared(back []capture) {
	for _, c := range back {
		memo := sb.creations[c.creation]
		memo.screen = content{}
		sb.creations[c.creation] = memo
	}
}

// clean removes, at most once every cleanEvery, each file in the scrollback
// directory that Portal names for a creation of a session and no entry of idx,
// the index as written, names: a capture the index didn't name, or a file an
// entry left for a later creation's. It removes too each temp file a write
// left there abandonedAfter ago or more. Anything else there, a legacy
// <name>.bin among it, is not the saver's to remove. It returns how many
// files it removed.
func (sb *scrollback) clean(idx *sessionindex.Index, at time.Time) int {
	if !sb.cleaned.IsZero() && at.Sub(sb.cleaned) < cleanEvery {
		return 0
	}
	sb.cleaned = at
	dir := state.ScrollbackDir(sb.dir)
	files, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return 0
	}
	if err != nil {
		captureLogger.Warn("clean failed", "path", dir, "error", err)
		return 0
	}
	named := namedFiles(idx)
	reaped := 0
	for _, f := range files {
		if reapable(f, named, at) && removed(filepath.Join(dir, f.Name())) {
			reaped++
		}
	}
	if reaped > 0 {
		captureLogger.Debug("cleaned", "reaped", reaped)
	}
	return reaped
}

func reapable(f fs.DirEntry, named map[string]bool, at time.Time) bool {
	switch {
	case !f.Type().IsRegular():
		return false
	case fileutil.IsAtomicTemp(f.Name()):
		info, err := f.Info()
		return err == nil && at.Sub(info.ModTime()) >= abandonedAfter
	}
	return !named[f.Name()] && state.IsSessionCaptureFile(f.Name())
}

func removed(target string) bool {
	err := os.Remove(target)
	switch {
	case err == nil:
		captureLogger.Debug("removed", "path", target)
		return true
	case !errors.Is(err, fs.ErrNotExist):
		captureLogger.Warn("remove failed", "path", target, "error", err)
	}
	return false
}

func namedFiles(idx *sessionindex.Index) map[string]bool {
	named := map[string]bool{}
	for _, e := range idx.Entries() {
		for _, file := range []string{e.ScrollbackFile, e.ScreenFile} {
			if file != "" {
				named[path.Base(file)] = true
			}
		}
	}
	return named
}
