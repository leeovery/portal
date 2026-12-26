package snooze_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/bootid"
	"github.com/leeovery/portal/internal/hooks"
	"github.com/leeovery/portal/internal/hookstest"
	"github.com/leeovery/portal/internal/restore"
	"github.com/leeovery/portal/internal/saver"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/snooze"
	"github.com/leeovery/portal/internal/state"
)

const (
	work      = "api-x7Kd9a"
	recorded  = "/srv/api"
	workDir   = "/srv/api/worktree"
	shellDir  = "/srv/notes"
	resume    = "claude --resume 41"
	earlier   = "$ make build\r\n"
	last      = "$ make build\r\ndone\r\n"
	dropAfter = 2 * time.Minute
)

// step is a point a snooze reaches, in the order it reaches them. Those from
// asKilling on come after the entry is marked, and those from onceKilled on
// after the session has ended.
type step int

const (
	onceRead step = iota
	asCapturing
	onceCaptured
	asJudgingLeft
	asFindingWorkDir
	asKilling
	onceKilled
	onceReadAgain
)

// steps are those a snooze whose kill lands reaches.
var steps = []step{onceRead, asCapturing, onceCaptured, asJudgingLeft, asFindingWorkDir, asKilling, onceKilled}

func (s step) String() string {
	return [...]string{
		"once it has read the session", "as it captures", "once it has the capture",
		"as it judges the resume command", "as it finds where its work runs", "as it kills", "once the kill has landed", "once it has read the session again",
	}[s]
}

func (s step) marked() bool { return s >= asKilling }

// leftBy is what a snooze can record as having left its session asleep.
var leftBy = []sessionindex.AsleepBy{sessionindex.AsleepBySnooze, sessionindex.AsleepByStop}

// world is a live session of this boot, saved once with a label, a resume
// command and a transcript, beside another, and what snoozes it.
type world struct {
	t     *testing.T
	dir   string
	fake  *backendtest.Fake
	hooks *hooks.Store
	saver *saver.Saver
	// clock is the saver's and the snooze's. The flag's life runs by its file's
	// time, which lapse moves.
	clock  time.Time
	live   backend.Session
	points *points
	cfg    snooze.Config
}

func newWorld(t *testing.T) *world {
	t.Helper()
	boot, err := bootid.BootTime()
	if err != nil {
		t.Fatalf("read this machine's boot time: %v", err)
	}
	created := boot.Truncate(time.Second).Add(time.Hour)
	w := &world{
		t: t, dir: t.TempDir(), clock: created.Add(6 * time.Hour),
		live: backend.Session{Name: work, Answered: true, Dir: recorded, PID: 4242, Created: created},
	}
	other := backend.Session{Name: "web-Qm3pLz", Answered: true, Dir: "/srv/web", PID: 5151, Created: created}
	w.fake = backendtest.New(w.live, other)
	w.fake.Now = func() time.Time { return w.clock }
	w.fake.SetHistory(work, []byte(earlier))
	w.hooks, _ = hookstest.StageStore(t, hookstest.Staging{Entries: map[string]string{work: resume, other.Name: "vim"}})
	w.points = &points{Fake: w.fake, on: map[step]func(){}}
	w.restartSaver()
	w.poll()
	w.update(func(idx *sessionindex.Index) {
		if err := idx.SetLabel(work, "api work"); err != nil {
			t.Fatal(err)
		}
	})
	if got := w.transcript(); got != earlier {
		t.Fatalf("saved transcript = %q, want %q before the snooze", got, earlier)
	}
	w.fake.SetHistory(work, []byte(last))
	w.fake.SetWorkDir(work, shellDir)
	w.cfg = snooze.Config{
		Backend: w.points, StateDir: w.dir, Index: sessionindex.In(w.dir), Hooks: w.hooks, By: sessionindex.AsleepBySnooze, Via: "tui",
		Save: func(ctx context.Context, live backend.Session) snooze.Capture {
			return saver.CaptureLast(ctx, w.points, w.dir, live)
		},
		Left: func(context.Context, string) (bool, error) {
			w.points.reach(asJudgingLeft)
			return false, nil
		},
		WorkDir: func(context.Context, string) (string, error) {
			w.points.reach(asFindingWorkDir)
			return workDir, nil
		},
		Lock: func(context.Context, string) (func(), error) { return func() {}, nil },
		Now:  func() time.Time { return w.clock },
	}
	return w
}

// points is the Fake, running what a test stages at each step a snooze
// reaches.
type points struct {
	*backendtest.Fake
	on    map[step]func()
	reads int
	// kill replaces Kill, when set.
	kill func(ctx context.Context, name string) error
}

func (p *points) reach(s step) {
	if run := p.on[s]; run != nil {
		run()
	}
}

func (p *points) Session(ctx context.Context, name string) (backend.Session, error) {
	s, err := p.Fake.Session(ctx, name)
	p.reads++
	if p.reads == 1 {
		p.reach(onceRead)
	} else {
		p.reach(onceReadAgain)
	}
	return s, err
}

func (p *points) History(ctx context.Context, name string, rows int) ([]byte, error) {
	p.reach(asCapturing)
	vt, err := p.Fake.History(ctx, name, rows)
	p.reach(onceCaptured)
	return vt, err
}

func (p *points) WorkDir(ctx context.Context, name string) (string, error) {
	p.reach(asFindingWorkDir)
	return p.Fake.WorkDir(ctx, name)
}

func (p *points) Kill(ctx context.Context, name string) error {
	p.reach(asKilling)
	kill := p.Fake.Kill
	if p.kill != nil {
		kill = p.kill
	}
	err := kill(ctx, name)
	p.reach(onceKilled)
	return err
}

// at has run run once, as the snooze reaches s.
func (w *world) at(s step, run func()) {
	w.points.on[s] = func() {
		delete(w.points.on, s)
		run()
	}
}

func (w *world) snooze() error { return snooze.New(w.cfg).Snooze(w.t.Context(), work) }

func (w *world) mustSnooze() {
	w.t.Helper()
	if err := w.snooze(); err != nil {
		w.t.Fatalf("Snooze: %v", err)
	}
}

// dieAt runs a snooze whose process dies as it reaches s: nothing after that
// runs, nor anything it had deferred.
func (w *world) dieAt(s step) {
	w.t.Helper()
	died, over := make(chan struct{}), make(chan struct{})
	w.at(s, func() {
		close(died)
		<-over
		runtime.Goexit()
	})
	var process sync.WaitGroup
	process.Go(func() { _ = w.snooze() })
	w.t.Cleanup(func() {
		close(over)
		process.Wait()
	})
	<-died
	w.points = &points{Fake: w.fake, on: map[step]func(){}}
}

// restartSaver replaces the saver with one that remembers nothing.
func (w *world) restartSaver() { w.saver = w.saverOver(w.fake) }

func (w *world) saverOver(b backend.Backend) *saver.Saver {
	return saver.New(saver.Config{Backend: b, StateDir: w.dir, Hooks: w.hooks, Now: func() time.Time { return w.clock }})
}

func (w *world) poll() { w.pollBy(w.saver) }

func (w *world) pollBy(s *saver.Saver) {
	w.t.Helper()
	if _, err := s.Poll(w.t.Context()); err != nil {
		w.t.Errorf("Poll: %v", err)
	}
}

// pollFor polls as the daemon does, every 5 s, until d has passed.
func (w *world) pollFor(d time.Duration) {
	w.t.Helper()
	for range d / (5 * time.Second) {
		w.clock = w.clock.Add(5 * time.Second)
		w.poll()
	}
}

// staleListing lists the sessions as they were when it was made, whatever has
// ended since, and answers everything else as the Fake does now.
type staleListing struct {
	*backendtest.Fake
	listed []backend.Session
}

func (s staleListing) List(context.Context) ([]backend.Session, error) {
	return slices.Clone(s.listed), nil
}

func (w *world) staleListing() staleListing {
	w.t.Helper()
	listed, err := w.fake.List(w.t.Context())
	if err != nil {
		w.t.Fatal(err)
	}
	return staleListing{Fake: w.fake, listed: listed}
}

// olderSaver is a saver from before sessions slept, 1.1.5's, still polling on
// across an upgrade. Its commit repays the entry of a session its listing showed,
// unless the session's hydrating flag is up as it commits, whatever the entry
// says of sleep, which it keeps and can't read, and it drops an entry owed
// nothing that has been missing for 2 minutes.
type olderSaver struct {
	w       *world
	missing time.Time
}

// commit is the poll's, on a listing that showed the session or didn't.
func (o *olderSaver) commit(listed bool) {
	w := o.w
	w.t.Helper()
	var doc map[string]any
	data, err := os.ReadFile(sessionindex.Path(w.dir))
	if err == nil {
		err = json.Unmarshal(data, &doc)
	}
	if err != nil {
		w.t.Fatal(err)
	}
	doc["sessions"] = slices.DeleteFunc(doc["sessions"].([]any), func(e any) bool {
		saved := e.(map[string]any)
		switch {
		case saved["name"] != work:
			return false
		case listed:
			o.missing = time.Time{}
			if !w.hydrating() {
				delete(saved, "owed")
			}
			return false
		case o.missing.IsZero():
			o.missing = w.clock
		}
		return saved["owed"] != true && w.clock.Sub(o.missing) >= dropAfter
	})
	if data, err = json.Marshal(doc); err == nil {
		err = os.WriteFile(sessionindex.Path(w.dir), data, 0o600)
	}
	if err != nil {
		w.t.Fatal(err)
	}
}

// pollFor polls until d has passed, each listing as the sessions are then.
func (o *olderSaver) pollFor(d time.Duration) {
	o.w.t.Helper()
	for range d / (5 * time.Second) {
		o.w.clock = o.w.clock.Add(5 * time.Second)
		o.commit(o.w.running())
	}
}

// underOlderSaver has the snooze find an older saver in charge.
func (w *world) underOlderSaver() *olderSaver {
	w.cfg.OtherSaver = func() bool { return true }
	return &olderSaver{w: w}
}

func (w *world) hydrating() bool { return state.Hydrating.Raised(w.dir, work) }

func (w *world) update(fn func(*sessionindex.Index)) {
	w.t.Helper()
	if _, err := sessionindex.Update(w.dir, "cli", func(idx *sessionindex.Index) error {
		fn(idx)
		return nil
	}); err != nil {
		w.t.Fatalf("Update: %v", err)
	}
}

func (w *world) entry() (sessionindex.Entry, bool) {
	w.t.Helper()
	idx, err := sessionindex.Read(w.dir)
	if err != nil {
		w.t.Fatalf("read sessions.json: %v", err)
	}
	return idx.Lookup(work)
}

func (w *world) transcript() string {
	w.t.Helper()
	e, held := w.entry()
	if !held || e.ScrollbackFile == "" {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(w.dir, filepath.FromSlash(e.ScrollbackFile)))
	if err != nil {
		w.t.Fatalf("the entry names %s, which can't be read: %v", e.ScrollbackFile, err)
	}
	return string(data)
}

// scrollbackFiles is the files saved of the session, whichever entry names them.
func (w *world) scrollbackFiles() []string {
	w.t.Helper()
	files, err := filepath.Glob(filepath.Join(state.ScrollbackDir(w.dir), work+"-*"))
	if err != nil {
		w.t.Fatal(err)
	}
	return files
}

func (w *world) resumeCommand() string {
	w.t.Helper()
	held, err := w.hooks.Load(hooks.ViaInternal)
	if err != nil {
		w.t.Fatal(err)
	}
	return held[work][hooks.EventOnResume.String()].Command
}

// asleep reports whether e records its session as left asleep by what the
// snooze says.
func (w *world) asleep(e sessionindex.Entry) bool { return e.LeftAsleep() && e.Asleep.By == w.cfg.By }

func (w *world) running() bool { _, held := w.fake.Held(work); return held }

func (w *world) flagged() bool { return state.Snoozing.Raised(w.dir, work) }

// lapse has the snoozing flag's life run out.
func (w *world) lapse() {
	w.t.Helper()
	path, err := state.Snoozing.Path(w.dir, work)
	if err != nil {
		w.t.Fatal(err)
	}
	at := time.Now().Add(-time.Minute)
	if err := os.Chtimes(path, at, at); err != nil {
		w.t.Fatal(err)
	}
	if w.flagged() {
		w.t.Fatal("a flag a minute old counts as raised, want it lapsed")
	}
}

// close ends the session as the user does, and polls until any drop is due.
func (w *world) close() {
	w.t.Helper()
	w.fake.Remove(work)
	w.pollFor(2 * dropAfter)
}

// assertAsleep holds the session asleep by restore's own rule, with everything
// it goes back to, its transcript wantTranscript.
func (w *world) assertAsleep(wantTranscript string) {
	w.t.Helper()
	if w.running() {
		w.t.Error("the session runs still, want it ended")
	}
	e, held := w.entry()
	if !held {
		w.t.Fatal("sessions.json holds no entry of the session, want it asleep")
	}
	if !e.Owed || !w.asleep(e) || e.Label != "api work" {
		w.t.Errorf("entry = %+v, want it owed a restore, left asleep by a %s, and labelled as it was", e, w.cfg.By)
	}
	keeping := restore.Keeping{Rule: state.ClaimRule(w.dir, w.fake.ValidateName), Names: w.fake}
	if kept := restore.Kept(w.t.Context(), []sessionindex.Entry{e}, nil, keeping); len(kept) != 1 {
		w.t.Error("restore would not bring the session back")
	}
	if got := w.transcript(); got != wantTranscript {
		w.t.Errorf("transcript = %q, want %q", got, wantTranscript)
	}
	if got := w.resumeCommand(); got != resume {
		w.t.Errorf("resume command = %q, want %q", got, resume)
	}
}

// assertComesBackIn holds dir as the directory the session is reopened in.
func (w *world) assertComesBackIn(dir string) {
	w.t.Helper()
	if e, _ := w.entry(); e.Cwd != dir {
		w.t.Errorf("it comes back in %s, want %s", e.Cwd, dir)
	}
}

// assertAwake holds the session running and any other's equal: saved, with
// nothing marking it asleep, so the user's close of it is one.
func (w *world) assertAwake() {
	w.t.Helper()
	e, held := w.entry()
	if !w.running() || !held || e.Owed || e.LeftAsleep() || w.flagged() {
		w.t.Errorf("running = %v, entry = %+v (%v), flagged = %v; want it running, unmarked and saved", w.running(), e, held, w.flagged())
	}
	if got := w.resumeCommand(); got != resume {
		w.t.Errorf("resume command = %q, want %q", got, resume)
	}
}

// assertClosed closes the session, and holds it gone for good.
func (w *world) assertClosed() {
	w.t.Helper()
	w.close()
	if e, held := w.entry(); held {
		w.t.Errorf("entry = %+v, want none: the user closed the session", e)
	}
	if got := w.resumeCommand(); got != "" {
		w.t.Errorf("resume command = %q, want it gone with its session", got)
	}
}
