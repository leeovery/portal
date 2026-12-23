package saver

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"sync"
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
	// lostAfter is how old a file must be to be removed once the index has lost
	// what named it: a sessions.json moved aside and put back in that time finds
	// every file it names.
	lostAfter = 30 * 24 * time.Hour
	// renewEvery is how old a file an entry names may grow before its time is
	// set again, so lostAfter counts from when it was last named, to a day, and
	// not from when a session long idle last changed.
	renewEvery = 24 * time.Hour
	// captureBudget is how long into a poll's captures it may start another
	// History. One under way is never cut short, keeping the backend's own
	// ceiling, so a session whose history takes longer than the budget is
	// still saved, and a poll's captures take at most the budget and one
	// call.
	captureBudget = 3 * time.Second
	// flushAsks is how many sessions a flush asks at once: enough that a few
	// that don't answer hold up none of the rest, and few enough to bound the
	// histories, of up to 64 MB each, held at once.
	flushAsks = 8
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
	// tooLarge holds the name of each session whose history was too large to
	// read, once the saver has warned of it. A flush's asks share it.
	tooLarge sync.Map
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
	due := func(memo creation) bool { return sb.now().Before(until) && memo.due(l.at) }
	remembered := map[string]creation{}
	var captures []capture
	for _, live := range l.answered {
		t, ok := sb.take(ctx, live, l.at, due)
		if !ok {
			continue
		}
		remembered[t.creation] = t.memo
		if t.landed {
			captures = append(captures, t.capture)
		}
	}
	sb.creations = remembered
	return captures
}

// flush saves, for a flush, the history of the session of each of entries that
// still answers as the creation its entry records, however recently it was
// asked. It asks flushAsks of them at a time, each on its own rather than
// through one listing of them all, which waits for a session that doesn't
// answer. It hands wrote each capture it wrote, one at a time, as it lands.
func (sb *scrollback) flush(ctx context.Context, entries []sessionindex.Entry, wrote func(capture)) {
	at := sb.now()
	takes := make(chan taken, len(entries))
	go func() {
		defer close(takes)
		slots := make(chan struct{}, flushAsks)
		var asks sync.WaitGroup
		defer asks.Wait()
		for _, e := range entries {
			slots <- struct{}{}
			asks.Go(func() {
				defer func() { <-slots }()
				if t, ok := sb.ask(ctx, e, at); ok {
					takes <- t
				}
			})
		}
	}()
	remembered := map[string]creation{}
	for t := range takes {
		remembered[t.creation] = t.memo
		if t.landed && t.capture.file != "" {
			wrote(t.capture)
		}
	}
	sb.creations = remembered
}

// errOtherCreation is a session made again since its entry was recorded, whose
// history belongs in no file the entry names.
var errOtherCreation = errors.New("it answers as another creation than its entry records")

// ask takes e's session for a flush at at, and reports false when it doesn't
// answer as the creation e records.
func (sb *scrollback) ask(ctx context.Context, e sessionindex.Entry, at time.Time) (taken, bool) {
	live, err := sb.backend.Session(ctx, e.Name)
	if err == nil && !e.SameCreation(live.Created, live.PID) {
		err = errOtherCreation
	}
	if err != nil {
		captureLogger.Debug("capture skipped", "session", e.Name, "error", err)
		return taken{}, false
	}
	return sb.take(ctx, live, at, func(creation) bool { return true })
}

// taken is one look at a session: what the saver is to remember of its
// creation, and its capture, if one landed.
type taken struct {
	// creation is the key of the creation looked at.
	creation string
	memo     creation
	capture  capture
	landed   bool
}

// take saves the history of a session that answers when ask takes its
// creation, by what the saver last did with it, outside the commit lock, as
// History can take seconds: never once ctx ends, never while Portal is
// restoring the session, and writing only a history that differs from the one
// the index last named. It reports false for a session whose creation names no
// file. It only reads what the saver remembers, so a flush's asks run at once.
//
// A session whose flag has come down since the last listing waits for the next:
// answering the resume panel lowers it straight after writing the sequence that
// leaves the panel's screen, so a history asked for now could still be the
// panel.
func (sb *scrollback) take(ctx context.Context, live backend.Session, at time.Time, ask func(creation) bool) (taken, bool) {
	own, err := filesOf(live)
	if err != nil {
		return taken{}, false
	}
	t := taken{creation: own.transcript, memo: sb.creations[own.transcript]}
	wasFlagged := t.memo.flagged
	t.memo.flagged = state.Flagged(sb.dir, live.Name)
	if ctx.Err() != nil || wasFlagged || t.memo.flagged || !ask(t.memo) {
		return t, true
	}
	t.memo.asked = at
	t.capture, t.landed = sb.save(ctx, live, own, t.memo)
	if t.landed && t.capture.file != "" {
		*t.memo.of(t.capture.screen) = content{}
	}
	return t, true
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
	target := sb.path(c.file)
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
	if errors.Is(err, backend.ErrHistoryTooLarge) {
		if _, warned := sb.tooLarge.LoadOrStore(session, true); !warned {
			captureLogger.Warn("capture too large", "session", session, "error", err)
			return
		}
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
// an entry that is no longer the capture's is left unnamed, for discard to
// remove.
func (sb *scrollback) name(idx *sessionindex.Index, captures []capture) []capture {
	var named []capture
	for _, c := range captures {
		if c.file == "" || !sb.current(idx, c.session) {
			continue
		}
		setFile(idx, c.session.Name, c.screen, c.file)
		named = append(named, c)
	}
	return named
}

func setFile(idx *sessionindex.Index, session string, screen bool, file string) {
	if screen {
		idx.SetScreen(session, file)
	} else {
		idx.SetScrollback(session, file)
	}
}

// nameAgain names in idx, the index as read under the commit lock, each file the
// index last named for the creation of one of live that the session's entry
// names no more, as once sessions.json is moved aside or an older copy of it
// put back: a capture that finds the session unchanged writes nothing for name
// to name. A file gone as well is forgotten instead, so the next capture writes
// it again.
func (sb *scrollback) nameAgain(idx *sessionindex.Index, live []backend.Session) {
	for _, s := range live {
		own, err := filesOf(s)
		if err != nil {
			continue
		}
		for _, screen := range []bool{false, true} {
			memo, file := sb.creations[own.transcript], own.of(screen)
			if !memo.of(screen).named || namesFile(idx, s.Name, file) || !sb.current(idx, s) {
				continue
			}
			if _, err := os.Stat(sb.path(file)); err != nil {
				*memo.of(screen) = content{}
				sb.creations[own.transcript] = memo
				continue
			}
			setFile(idx, s.Name, screen, file)
		}
	}
}

func namesFile(idx *sessionindex.Index, session, file string) bool {
	e, _ := idx.Lookup(session)
	return e.ScrollbackFile == file || e.ScreenFile == file
}

// path is where file, as an entry names it, is.
func (sb *scrollback) path(file string) string {
	return filepath.Join(sb.dir, filepath.FromSlash(file))
}

// clearScreens names no screen in idx for each session a poll's captures found
// back on its main screen, changed since it was last saved or not, and returns
// those captures. A flush never clears one: at a shutdown a program gets a
// SIGTERM of its own, and may leave the alternate screen before the flush
// looks, when its last screen is the one to keep.
func (sb *scrollback) clearScreens(idx *sessionindex.Index, captures []capture) []capture {
	var back []capture
	for _, c := range captures {
		if !c.screen && sb.current(idx, c.session) {
			idx.ClearScreen(c.session.Name)
			back = append(back, c)
		}
	}
	return back
}

// current reports whether the entry of idx for live, a session as the saver last
// saw it, still records its creation, with Portal still not restoring it.
func (sb *scrollback) current(idx *sessionindex.Index, live backend.Session) bool {
	e, ok := idx.Lookup(live.Name)
	return ok && e.SameCreation(live.Created, live.PID) && !state.Flagged(sb.dir, live.Name)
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

// naming is an index under one write of it, and the files its entries named
// before that write, each by its name in the scrollback directory.
type naming struct {
	idx    *sessionindex.Index
	before map[string]bool
}

func namingIn(idx *sessionindex.Index) naming { return naming{idx: idx, before: namedFiles(idx)} }

// discard removes, once n's write has landed, each file it left no entry
// naming: one an entry named until then, and one of captures no entry took. It
// waits for no clean, since a kill removes only what the entry names, and by
// then clean would keep the file as one the index has lost. It returns how many
// it removed.
func (sb *scrollback) discard(n naming, captures []capture) int {
	named, unnamed := namedFiles(n.idx), maps.Clone(n.before)
	for _, c := range captures {
		if c.file != "" {
			unnamed[path.Base(c.file)] = true
		}
	}
	discarded := 0
	for name := range unnamed {
		if _, ours := state.CaptureFileSession(name); ours && !named[name] && removed(filepath.Join(state.ScrollbackDir(sb.dir), name)) {
			discarded++
		}
	}
	return discarded
}

// clean looks through the scrollback directory, at most once every cleanEvery,
// for what discard never met, as a poll that failed leaves. It removes each
// file there that no entry of idx, the index as written, names and that is
// reapable, returning how many, and renews each one named.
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
		info, err := f.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		target, age := filepath.Join(dir, f.Name()), at.Sub(info.ModTime())
		switch {
		case named[f.Name()]:
			renew(target, age, at)
		case sb.reapable(f.Name(), age, idx) && removed(target):
			reaped++
		}
	}
	if reaped > 0 {
		captureLogger.Debug("cleaned", "reaped", reaped)
	}
	return reaped
}

// renew sets the time of target, a file an entry names, to at, once it is
// renewEvery old.
func renew(target string, age time.Duration, at time.Time) {
	if age < renewEvery {
		return
	}
	if err := os.Chtimes(target, at, at); err != nil {
		captureLogger.Debug("renew failed", "path", target, "error", err)
	}
}

// reapable reports whether the file name in the scrollback directory, age old
// and named by no entry of idx, is the saver's to remove: one Portal names for
// a creation of a session, or a temp file a write left there, once abandoned.
// Anything else there, a legacy <name>.bin among it, is not.
//
// A session's file goes at once while idx holds an entry for it, which names a
// later creation's or none, and lostAfter on when idx holds none. One of a
// session Portal is restoring waits as long: nothing is captured of it, so its
// one transcript is the earlier creation's, which only the lost entry named.
func (sb *scrollback) reapable(name string, age time.Duration, idx *sessionindex.Index) bool {
	if fileutil.IsAtomicTemp(name) {
		return age >= abandonedAfter
	}
	session, ours := state.CaptureFileSession(name)
	if !ours {
		return false
	}
	_, held := idx.Lookup(session)
	return age >= lostAfter || held && !state.Flagged(sb.dir, session)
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
