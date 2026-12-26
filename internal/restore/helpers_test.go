package restore_test

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/restore"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
)

// exe is the hydrate helper unit tests restore with. The Fake backend runs
// nothing, so it need not exist.
const exe = "/opt/portal/bin/portal"

var (
	// booted is the boot unit tests judge entries by.
	booted = time.Date(2026, 11, 4, 8, 0, 0, 0, time.UTC)
	// saved is the creation the entries a test saves record, before the boot.
	saved = time.Date(2000, 1, 1, 9, 0, 0, 0, time.UTC)
)

// bootID is the id of the boot unit tests run in, and bootBefore's of the one
// before it.
const bootID, bootBefore = "this boot", "the boot before"

// world is a restore over a Fake backend, watched by a flagWitness, and a
// state directory of the test's own, its log captured. Its restorer sleeps not
// at all, recording each wait, and reads a clock each wait moves on by its
// length and nothing else does.
type world struct {
	dir     string
	fake    *backendtest.Fake
	witness *flagWitness
	sink    *logtest.Sink
	r       looking
	slept   []time.Duration
	clock   time.Time
	// asleep, when set, runs in each wait.
	asleep func()
	// eager is the restorer's read of whose resume command is eager: every
	// session's unless a test says otherwise.
	eager func() (func(session string) bool, error)
}

func everyOne(string) bool { return true }

// looking is a Restorer whose every caller looks at the sessions' folders before
// it takes bootstrap.lock, as they all must. The look comes before a test's
// cancelled context counts, as it does before a cancelled bootstrap's.
type looking struct{ *restore.Restorer }

func (r looking) Restore(ctx context.Context) restore.Result {
	r.LookAhead(context.WithoutCancel(ctx))
	return r.Restorer.Restore(ctx)
}

func (r looking) BringBack(ctx context.Context, name string) (restore.Brought, error) {
	r.LookFor(context.WithoutCancel(ctx), name)
	return r.Restorer.BringBack(ctx, name)
}

// eagerAlone has the restorer read only names' resume commands as eager.
func (w *world) eagerAlone(names ...string) {
	w.eager = func() (func(string) bool, error) {
		return func(session string) bool { return slices.Contains(names, session) }, nil
	}
}

// newWorld is a world whose restorer judges each entry by booted.
func newWorld(t *testing.T, live ...backend.Session) *world {
	t.Helper()
	w := newWorldJudgingByState(t, live...)
	restore.JudgeByBoot(w.r.Restorer, booted)
	restore.InBoot(w.r.Restorer, bootID)
	return w
}

// newWorldJudgingByState is a world whose restorer judges each entry by the
// boot state's claim rule reads, as New's does.
func newWorldJudgingByState(t *testing.T, live ...backend.Session) *world {
	t.Helper()
	w := &world{dir: t.TempDir(), fake: backendtest.New(live...)}
	w.witness = &flagWitness{Backend: w.fake, dir: w.dir, raised: map[string]bool{}}
	w.eager = func() (func(string) bool, error) { return everyOne, nil }
	logger, sink := logtest.NewCaptureLogger(t)
	r, err := restore.New(restore.Config{
		Backend: w.witness, StateDir: w.dir, Exe: exe, Logger: logger,
		Eager: func() (func(string) bool, error) { return w.eager() },
	})
	if err != nil {
		t.Fatalf("restore.New: %v", err)
	}
	w.clock = booted.Add(time.Hour)
	restore.SleepWith(r, func(d time.Duration) {
		w.slept = append(w.slept, d)
		w.clock = w.clock.Add(d)
		if w.asleep != nil {
			w.asleep()
		}
	})
	restore.ClockWith(r, func() time.Time { return w.clock })
	w.sink, w.r = sink, looking{r}
	return w
}

// flagWitness records each name Create is asked to make, and whether the
// session's hydrating flag was raised as it was asked. It counts each listing
// in lists, running listing, when set, as it starts.
type flagWitness struct {
	backend.Backend
	dir     string
	asked   []string
	raised  map[string]bool
	lists   int
	listing func(n int)
}

func (f *flagWitness) List(ctx context.Context) ([]backend.Session, error) {
	f.lists++
	if f.listing != nil {
		f.listing(f.lists)
	}
	return f.Backend.List(ctx)
}

func (f *flagWitness) Create(ctx context.Context, name, dir string, command []string, env ...string) (backend.Session, error) {
	up, err := state.Hydrating.Exists(f.dir, name)
	f.asked = append(f.asked, name)
	f.raised[name] = up && err == nil
	return f.Backend.Create(ctx, name, dir, command, env...)
}

// createFunc is the Fake with Create replaced by create.
type createFunc struct {
	*backendtest.Fake
	create func(ctx context.Context, name, dir string, command []string) (backend.Session, error)
}

func (c createFunc) Create(ctx context.Context, name, dir string, command []string, env ...string) (backend.Session, error) {
	return c.create(ctx, name, dir, command)
}

// createWith replaces the world's Create with create, the flag witness still
// watching each call.
func (w *world) createWith(create func(ctx context.Context, name, dir string, command []string) (backend.Session, error)) {
	w.witness.Backend = createFunc{Fake: w.fake, create: create}
}

// entry is a saved session's entry that starts in a directory of the test's
// own.
func entry(t *testing.T, name string) sessionindex.Entry {
	t.Helper()
	return sessionindex.Entry{Name: name, Label: name + " label", Dir: t.TempDir(), CreatedAt: saved, PID: 42}
}

// save writes sessions.json holding entries, as a save before the reboot left
// it.
func (w *world) save(t *testing.T, entries ...sessionindex.Entry) {
	t.Helper()
	doc := struct {
		Version  int                  `json:"version"`
		Sessions []sessionindex.Entry `json:"sessions"`
	}{sessionindex.SchemaVersion, entries}
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	w.writeIndex(t, string(data))
}

func (w *world) writeIndex(t *testing.T, body string) {
	t.Helper()
	if err := os.WriteFile(sessionindex.Path(w.dir), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// saveTranscript gives e a saved transcript, written where its entry names it.
func (w *world) saveTranscript(t *testing.T, e sessionindex.Entry) (sessionindex.Entry, string) {
	t.Helper()
	file, err := state.SessionScrollbackFile(e.Name, e.CreatedAt, e.PID)
	if err != nil {
		t.Fatal(err)
	}
	e.ScrollbackFile = file
	return e, w.writeSaved(t, file, "$ make\r\nok\r\n")
}

// saveScreen gives e the saved last screen of a full-screen program, written
// where its entry names it.
func (w *world) saveScreen(t *testing.T, e sessionindex.Entry) sessionindex.Entry {
	t.Helper()
	file, err := state.SessionScreenFile(e.Name, e.CreatedAt, e.PID)
	if err != nil {
		t.Fatal(err)
	}
	e.ScreenFile = file
	w.writeSaved(t, file, "\x1b[?1049han editor")
	return e
}

// writeSaved writes content to file, relative to the state directory, and
// returns its path.
func (w *world) writeSaved(t *testing.T, file, content string) string {
	t.Helper()
	path := filepath.Join(w.dir, filepath.FromSlash(file))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func (w *world) lookup(t *testing.T, name string) (sessionindex.Entry, bool) {
	t.Helper()
	idx, err := sessionindex.Read(w.dir)
	if err != nil {
		t.Fatalf("read the index: %v", err)
	}
	return idx.Lookup(name)
}

// indexFile is sessions.json as it reads now.
func (w *world) indexFile(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(sessionindex.Path(w.dir))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func (w *world) hydrating(t *testing.T, name string) bool {
	t.Helper()
	up, err := state.Hydrating.Exists(w.dir, name)
	if err != nil {
		t.Fatalf("look for %s's hydrating flag: %v", name, err)
	}
	return up
}

// sameEntry compares entries field by field, creation times as instants.
func sameEntry(a, b sessionindex.Entry) bool {
	same := a.CreatedAt.Equal(b.CreatedAt)
	a.CreatedAt, b.CreatedAt = time.Time{}, time.Time{}
	return same && a == b
}

// anomalous is what the run's summary counts as anomalous.
func (w *world) anomalous(t *testing.T) int64 {
	t.Helper()
	return w.sink.Records().WithMessage("restore complete").AtExactLevel(slog.LevelInfo).Only(t, "restore summary").IntAttr(t, "anomalous")
}

// warnings is every record the run logged at WARN or above.
func (w *world) warnings() logtest.Records { return w.sink.Records().AtOrAboveLevel(slog.LevelWarn) }

// created is the names Create was asked to make, in order.
func (w *world) created() []string { return w.witness.asked }

// onlyCreate is the one Create call restore made.
func (w *world) onlyCreate(t *testing.T) backendtest.Call {
	t.Helper()
	calls := w.fake.CallsTo(backendtest.OpCreate)
	if len(calls) != 1 {
		t.Fatalf("Create calls = %+v, want one", calls)
	}
	return calls[0]
}
