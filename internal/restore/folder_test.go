package restore_test

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/restore"
	"github.com/leeovery/portal/internal/sessionindex"
)

// awayDisk is a disk no Mac has connected, and onAwayDisk a folder on it.
const (
	awayDisk   = "Portal Test Disk"
	onAwayDisk = "/Volumes/" + awayDisk + "/code/api"
)

// goneFolder is a folder that has gone, from a disk that is there.
func goneFolder(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), "gone")
}

func TestASessionWhoseDiskIsAwayStaysAsleep(t *testing.T) {
	link := filepath.Join(t.TempDir(), "code")
	if err := os.Symlink(filepath.Dir(onAwayDisk), link); err != nil {
		t.Fatal(err)
	}
	for name, in := range map[string]sessionindex.Entry{
		"it last worked there":                                         {Cwd: onAwayDisk, Dir: t.TempDir()},
		"it last worked there, reached by a link":                      {Cwd: filepath.Join(link, "api"), Dir: t.TempDir()},
		"it was made there, and last worked in no folder known":        {Dir: onAwayDisk},
		"it was made there, and the folder it last worked in has gone": {Cwd: goneFolder(t), Dir: onAwayDisk},
	} {
		t.Run(name, func(t *testing.T) {
			away := entry(t, "agent")
			away.Cwd, away.Dir = in.Cwd, in.Dir

			t.Run("opened, it says so, naming the disk", func(t *testing.T) {
				w := newWorld(t)
				w.save(t, away)

				_, err := w.r.BringBack(t.Context(), "agent")

				if want := "its disk, " + awayDisk + ", isn't connected"; err == nil || err.Error() != want {
					t.Errorf("BringBack = %v, want %q", err, want)
				}
				w.assertLeftAsleep(t, away)
			})

			t.Run("a bootstrap leaves it, its command eager, and fails nothing", func(t *testing.T) {
				w := newWorld(t)
				w.save(t, away, entry(t, "watch"))
				var seen [][2]int
				w.r.SetProgress(func(n, m int) { seen = append(seen, [2]int{n, m}) })

				if res, want := w.r.Restore(t.Context()), (restore.Result{Restored: 1}); res != want {
					t.Errorf("Restore = %+v, want %+v", res, want)
				}
				if got := w.created(); !slices.Equal(got, []string{"watch"}) {
					t.Errorf("created %q, want watch alone", got)
				}
				if want := [][2]int{{1, 1}}; !slices.Equal(seen, want) {
					t.Errorf("progress = %v, want %v: it is none it makes", seen, want)
				}
				w.assertLeftAsleep(t, away)
				rec := w.sink.Records().WithMessage("session left asleep").AtExactLevel(slog.LevelWarn).Only(t, "why it is asleep")
				if err := rec.ErrorAttr(t, "error"); rec.AttrString(t, "session") != "agent" || !strings.Contains(err.Error(), awayDisk) {
					t.Errorf("logged %v, want agent and its disk", rec.Attrs)
				}
			})
		})
	}
}

// assertLeftAsleep holds e's session unmade, its entry as it was saved, and
// asleep still.
func (w *world) assertLeftAsleep(t *testing.T, e sessionindex.Entry) {
	t.Helper()
	if slices.Contains(w.witness.asked, e.Name) {
		t.Errorf("%s was made", e.Name)
	}
	if got := w.entryNamed(t, e.Name); got != e {
		t.Errorf("entry = %+v, want it as saved, %+v", got, e)
	}
	if w.hydrating(t, e.Name) {
		t.Error("its hydrating flag is up, want none raised")
	}
	if got := w.keptNames(t); !slices.Contains(got, e.Name) {
		t.Errorf("kept = %q, want %s among them", got, e.Name)
	}
}

// deadMounts has the restorer's look at any folder dead starts with never
// answer, as one on a mount that has died doesn't, and at any other find it.
func (w *world) deadMounts(t *testing.T, dead ...string) {
	t.Helper()
	never := make(chan struct{})
	t.Cleanup(func() { close(never) })
	restore.ReadFoldersWith(w.r.Restorer, restore.LookWait, func(dir string) (string, error) {
		if slices.ContainsFunc(dead, func(on string) bool { return strings.HasPrefix(dir, on) }) {
			<-never
		}
		return dir, nil
	})
}

func in(e sessionindex.Entry, cwd string) sessionindex.Entry {
	e.Cwd = cwd
	return e
}

// A dead mount can hold a call to it without limit.
func TestADiskThatDoesNotAnswerHoldsUpItsOwnSessionsAlone(t *testing.T) {
	t.Run("opened, one says so within the limit, and stays asleep", func(t *testing.T) {
		for dir, want := range map[string]string{
			"/Volumes/Backup/code": "its disk, Backup, isn't answering",
			"/mnt/nas/code":        "its folder, /mnt/nas/code, isn't answering",
		} {
			synctest.Test(t, func(t *testing.T) {
				w := newWorld(t)
				w.deadMounts(t, dir)
				stuck := in(entry(t, "agent"), dir)
				w.save(t, stuck)
				start := time.Now()

				_, err := w.r.BringBack(t.Context(), "agent")

				if err == nil || err.Error() != want {
					t.Errorf("BringBack = %v, want %q", err, want)
				}
				if took := time.Since(start); took != restore.LookWait {
					t.Errorf("took %s, want the one limit, %s", took, restore.LookWait)
				}
				w.assertLeftAsleep(t, stuck)
			})
		}
	})

	t.Run("a bootstrap waits the one limit for them all, and makes the rest", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			w := newWorld(t)
			w.deadMounts(t, "/Volumes/Backup", "/mnt/nas")
			first, second, third := in(entry(t, "first"), "/Volumes/Backup/a"), in(entry(t, "second"), "/Volumes/Backup/b"), in(entry(t, "third"), "/mnt/nas/c")
			w.save(t, first, in(entry(t, "watch"), "/srv/watch"), second, third)
			start := time.Now()

			w.r.LookAhead(t.Context())
			if took := time.Since(start); took != restore.LookWait {
				t.Errorf("the look took %s, want the one limit, %s", took, restore.LookWait)
			}
			start = time.Now()
			res := w.r.Restorer.Restore(t.Context())

			if want := (restore.Result{Restored: 1}); res != want || !slices.Equal(w.created(), []string{"watch"}) {
				t.Errorf("Restore = %+v, made %q; want watch alone, and none failed", res, w.created())
			}
			if took := time.Since(start); took != 0 {
				t.Errorf("the restore, under bootstrap.lock, took %s, want no wait on a disk", took)
			}
			for _, e := range []sessionindex.Entry{first, second, third} {
				w.assertLeftAsleep(t, e)
			}
		})
	})
}

// The lock a restore runs under is every Portal's.
func TestNoFolderIsLookedAtUnderTheLock(t *testing.T) {
	looks := 0
	looking := func(t *testing.T) *world {
		w := newWorld(t)
		restore.ReadFoldersWith(w.r.Restorer, restore.LookWait, func(dir string) (string, error) { looks++; return dir, nil })
		w.save(t, in(entry(t, "agent"), "/srv/agent"))
		return w
	}

	t.Run("by a bootstrap, its retries and its listings after them included", func(t *testing.T) {
		w := looking(t)
		tries := 0
		w.createWith(func(ctx context.Context, name, dir string, command []string) (backend.Session, error) {
			if tries++; tries < 3 {
				return backend.Session{}, errors.New("refused")
			}
			return w.fake.Create(ctx, name, dir, command)
		})
		w.r.LookAhead(t.Context())
		looks = 0
		if res := w.r.Restorer.Restore(t.Context()); res.Restored != 1 || looks != 0 {
			t.Errorf("Restore = %+v, looking at %d folders; want agent made, and none looked at", res, looks)
		}
	})

	t.Run("by an open", func(t *testing.T) {
		w := looking(t)
		w.r.LookFor(t.Context(), "agent")
		looks = 0
		if _, err := w.r.Restorer.BringBack(t.Context(), "agent"); err != nil || looks != 0 {
			t.Errorf("BringBack = %v, looking at %d folders; want it brought back, and none looked at", err, looks)
		}
	})

	t.Run("nor made in one never looked at, its entry having changed since", func(t *testing.T) {
		w := looking(t)
		w.r.LookFor(t.Context(), "agent")
		moved := in(entry(t, "agent"), "/srv/elsewhere")
		w.save(t, moved)
		if _, err := w.r.Restorer.BringBack(t.Context(), "agent"); !errors.Is(err, restore.ErrFolderMoved) {
			t.Errorf("BringBack = %v, want ErrFolderMoved", err)
		}
		w.assertLeftAsleep(t, moved)
	})
}

// A folder can go for a while, as one on a disk mounted outside /Volumes does,
// so what a restore sent its session to instead never takes its place.
func TestAFolderASessionIsOnlySentToIsNotRecorded(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	own := filepath.Join(t.TempDir(), "worktree")
	made := t.TempDir()
	// The saver reads where a session works from the kernel, which follows links.
	polled := func(w *world, dir string) {
		t.Helper()
		if _, err := sessionindex.Update(w.dir, "internal", func(idx *sessionindex.Index) error {
			idx.RecordCwd("work", project.CanonicalDirKey(dir))
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	for name, tc := range map[string]struct {
		dir, sent string
	}{
		"to the one it was made in": {made, made},
		"home":                      {"", home},
	} {
		t.Run("sent "+name, func(t *testing.T) {
			w := newWorld(t)
			e := in(entry(t, "work"), own)
			e.Dir = tc.dir
			w.save(t, e)
			var before string
			w.createWith(func(ctx context.Context, session, dir string, command []string) (backend.Session, error) {
				before = w.entryNamed(t, "work").StandIn
				return w.fake.Create(ctx, session, dir, command)
			})
			if _, err := w.r.BringBack(t.Context(), "work"); err != nil {
				t.Fatal(err)
			}
			if got := w.onlyCreate(t).Dir; got != tc.sent {
				t.Fatalf("started in %q, want %q", got, tc.sent)
			}
			if before != project.CanonicalDirKey(tc.sent) {
				t.Errorf("the entry said %q as the session was made, want where it is sent: a poll may come at once", before)
			}

			polled(w, tc.sent)
			if got := w.entryNamed(t, "work").Cwd; got != own {
				t.Errorf("records %q, want %q still", got, own)
			}

			elsewhere := t.TempDir()
			polled(w, elsewhere)
			polled(w, tc.sent)
			if got, want := w.entryNamed(t, "work").Cwd, project.CanonicalDirKey(tc.sent); got != want {
				t.Errorf("records %q, want %q: its work moved on, then went there of its own accord", got, want)
			}
		})
	}

	t.Run("back in its own folder, it records wherever it goes", func(t *testing.T) {
		w := newWorld(t)
		e := in(entry(t, "work"), made)
		e.StandIn = project.CanonicalDirKey(home)
		w.save(t, e)
		if _, err := w.r.BringBack(t.Context(), "work"); err != nil {
			t.Fatal(err)
		}

		polled(w, home)

		if got, want := w.entryNamed(t, "work").Cwd, project.CanonicalDirKey(home); got != want {
			t.Errorf("records %q, want %q", got, want)
		}
	})

	t.Run("one with no folder of its own known records where it starts", func(t *testing.T) {
		w := newWorld(t)
		w.save(t, in(entry(t, "work"), ""))
		if _, err := w.r.BringBack(t.Context(), "work"); err != nil {
			t.Fatal(err)
		}

		polled(w, home)

		if got, want := w.entryNamed(t, "work").Cwd, project.CanonicalDirKey(home); got != want {
			t.Errorf("records %q, want %q", got, want)
		}
	})
}
