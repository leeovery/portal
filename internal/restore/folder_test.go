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
	restore.ReadFoldersWith(w.r.Restorer, restore.LookWait, func(dir string) error {
		if slices.ContainsFunc(dead, func(on string) bool { return strings.HasPrefix(dir, on) }) {
			<-never
		}
		return nil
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
		restore.ReadFoldersWith(w.r.Restorer, restore.LookWait, func(string) error { looks++; return nil })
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
		if _, err := w.r.Restorer.BringBack(t.Context(), "agent"); !errors.Is(err, restore.ErrUnlooked) {
			t.Errorf("BringBack = %v, want ErrUnlooked", err)
		}
		w.assertLeftAsleep(t, moved)
	})
}

// A look can fail where the restore then doesn't, as with sessions.json or
// hooks.json caught mid-write: nothing says where the sessions it is to make
// start, so the bootstrap isn't done with them.
func TestARestoreWhoseSessionsWereNeverLookedForIsUnfinished(t *testing.T) {
	unreadable := errors.New("hooks.json: permission denied")
	look := func(t *testing.T, w *world) { w.r.LookAhead(t.Context()) }
	for name, tc := range map[string]struct {
		look func(t *testing.T, w *world)
		why  string
	}{
		"the look couldn't read sessions.json": {func(t *testing.T, w *world) {
			kept := w.indexFile(t)
			w.writeIndex(t, "{")
			look(t, w)
			w.writeIndex(t, kept)
		}, "sessions.json"},
		"the look couldn't read the resume commands": {func(t *testing.T, w *world) {
			w.eager = func() (func(string) bool, error) { return nil, unreadable }
			look(t, w)
			w.eager = func() (func(string) bool, error) { return everyOne, nil }
		}, unreadable.Error()},
		"its entry names another folder since": {func(t *testing.T, w *world) {
			look(t, w)
			w.save(t, in(entry(t, "agent"), t.TempDir()))
		}, "it has just changed"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.save(t, entry(t, "agent"))
			tc.look(t, w)

			res := w.r.Restorer.Restore(t.Context())

			if !errors.Is(res.Unlooked, restore.ErrUnlooked) || !strings.Contains(res.Unlooked.Error(), tc.why) {
				t.Errorf("Unlooked = %v, want it to say %q", res.Unlooked, tc.why)
			}
			if res.Failed != 0 || res.Restored != 0 {
				t.Errorf("Restore = %+v, want none made, and none failed", res)
			}
			w.assertLeftAsleep(t, w.entryNamed(t, "agent"))
			w.sink.Records().WithMessage("session left asleep").AtExactLevel(slog.LevelWarn).Only(t, "why it is asleep")

			if res := w.r.Restore(t.Context()); res != (restore.Result{Restored: 1}) {
				t.Errorf("the next Restore = %+v, want it made", res)
			}
		})
	}

	t.Run("with none it would make, it is finished all the same", func(t *testing.T) {
		w := newWorld(t)
		w.save(t, entry(t, "agent"))
		w.eager = func() (func(string) bool, error) { return nil, unreadable }
		w.r.LookAhead(t.Context())
		w.eagerAlone("other")

		if res := w.r.Restorer.Restore(t.Context()); res != (restore.Result{}) {
			t.Errorf("Restore = %+v, want nothing left to do", res)
		}
	})
}

// followed has the restorer follow moved folders by saving after in place of what was
// saved, and returns how often it has.
func (w *world) followed(t *testing.T, after ...sessionindex.Entry) *int {
	t.Helper()
	times := new(int)
	restore.FollowWith(w.r.Restorer, func(context.Context) func(string) error {
		*times++
		w.save(t, after...)
		return func(string) error { return nil }
	})
	return times
}

// A folder that has gone may only have been moved, and its session is to start where
// it is now.
func TestASessionWhoseFolderHasMovedStartsWhereItIsNow(t *testing.T) {
	for name, was := range map[string]func(t *testing.T) sessionindex.Entry{
		"it was made there and worked there": func(t *testing.T) sessionindex.Entry {
			gone := goneFolder(t)
			return sessionindex.Entry{Dir: gone, Cwd: gone}
		},
		"it last worked there, and was made elsewhere": func(t *testing.T) sessionindex.Entry {
			return sessionindex.Entry{Dir: t.TempDir(), Cwd: goneFolder(t)}
		},
		"it was made there, and nothing says where it worked": func(t *testing.T) sessionindex.Entry {
			return sessionindex.Entry{Dir: goneFolder(t)}
		},
	} {
		t.Run(name, func(t *testing.T) {
			for how, make := range map[string]func(t *testing.T, w *world){
				"opened": func(t *testing.T, w *world) {
					if _, err := w.r.BringBack(t.Context(), "agent"); err != nil {
						t.Fatalf("BringBack: %v", err)
					}
				},
				"by a bootstrap": func(t *testing.T, w *world) {
					if res := w.r.Restore(t.Context()); res != (restore.Result{Restored: 1}) {
						t.Fatalf("Restore = %+v, want it made", res)
					}
				},
			} {
				t.Run(how, func(t *testing.T) {
					w := newWorld(t)
					saved, now := entry(t, "agent"), t.TempDir()
					folders := was(t)
					saved.Dir, saved.Cwd = folders.Dir, folders.Cwd
					w.save(t, saved)
					times := w.followed(t, in(saved, now))

					make(t, w)

					if got := w.onlyCreate(t); got.Dir != now || *times != 1 {
						t.Errorf("started in %q, having followed %d times; want %q, and once", got.Dir, *times, now)
					}
				})
			}
		})
	}
}

// Another folder may have taken the place of its own, and the daemon a bootstrap starts
// follows them too: an entry it changed between the look and the restore would be left
// asleep, the restore unfinished.
func TestWhatIsSavedFollowsBeforeAnyLook(t *testing.T) {
	for name, was := range map[string]func(t *testing.T) string{
		"its folder there still": func(t *testing.T) string { return t.TempDir() },
		"its folder gone":        goneFolder,
		"its disk away":          func(*testing.T) string { return onAwayDisk },
	} {
		for how, look := range map[string]func(w *world){
			"opened":         func(w *world) { w.r.LookFor(t.Context(), "agent") },
			"by a bootstrap": func(w *world) { w.r.LookAhead(t.Context()) },
		} {
			t.Run(how+", "+name, func(t *testing.T) {
				w := newWorld(t)
				saved, now := in(entry(t, "agent"), was(t)), t.TempDir()
				w.save(t, saved)
				times := w.followed(t, in(saved, now))

				look(w)

				if *times != 1 {
					t.Errorf("followed %d times, want once", *times)
				}
				if _, err := w.r.Restorer.BringBack(t.Context(), "agent"); err != nil {
					t.Fatalf("BringBack: %v", err)
				}
				if got := w.onlyCreate(t); got.Dir != now {
					t.Errorf("started in %q, want %q", got.Dir, now)
				}
			})
		}
	}

	t.Run("but not with nothing to restore", func(t *testing.T) {
		w := newWorld(t)
		w.eager = func() (func(string) bool, error) { return func(string) bool { return false }, nil }
		w.save(t, entry(t, "agent"))
		times := w.followed(t, entry(t, "agent"))
		w.r.LookAhead(t.Context())
		w.r.LookFor(t.Context(), "other")
		if *times != 0 {
			t.Errorf("followed %d times, want never", *times)
		}
	})
}

func TestOneWhoseFolderHasGoneForGoodStartsAtHomeAsEver(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	w := newWorld(t)
	gone := entry(t, "agent")
	gone.Dir, gone.Cwd = goneFolder(t), goneFolder(t)
	w.save(t, gone)
	w.followed(t, gone)

	if _, err := w.r.BringBack(t.Context(), "agent"); err != nil {
		t.Fatalf("BringBack: %v", err)
	}

	if got := w.onlyCreate(t); got.Dir != home {
		t.Errorf("started in %q, want %q", got.Dir, home)
	}
}

// Sent home while nothing could say where its folder went, a session would be recorded
// as working there, for good.
func TestASessionWhoseFolderMayHaveMovedUnseenStaysAsleep(t *testing.T) {
	unsure := errors.New("a disk hasn't said")
	staged := func(t *testing.T, e sessionindex.Entry, of ...string) *world {
		w := newWorld(t)
		w.save(t, e)
		restore.FollowWith(w.r.Restorer, func(context.Context) func(string) error {
			return func(dir string) error {
				if slices.Contains(of, dir) {
					return unsure
				}
				return nil
			}
		})
		return w
	}
	for name, missing := range map[string]func(t *testing.T, e *sessionindex.Entry) (gone string){
		"where it last worked": func(t *testing.T, e *sessionindex.Entry) string { e.Cwd = goneFolder(t); return e.Cwd },
		"where it was made, nothing saying where it worked": func(t *testing.T, e *sessionindex.Entry) string {
			e.Dir, e.Cwd = goneFolder(t), ""
			return e.Dir
		},
	} {
		t.Run(name, func(t *testing.T) {
			away := entry(t, "agent")
			gone := missing(t, &away)

			t.Run("opened, it says why", func(t *testing.T) {
				w := staged(t, away, gone)
				_, err := w.r.BringBack(t.Context(), "agent")
				if want := "its folder, " + gone + ", isn't there, and Portal can't tell whether it has moved: a disk hasn't said"; err == nil || err.Error() != want {
					t.Errorf("BringBack = %v, want %q", err, want)
				}
				w.assertLeftAsleep(t, away)
			})

			t.Run("a bootstrap leaves it, and fails nothing", func(t *testing.T) {
				w := staged(t, away, gone)
				if res := w.r.Restore(t.Context()); res != (restore.Result{}) {
					t.Errorf("Restore = %+v, want nothing made and nothing to finish", res)
				}
				w.assertLeftAsleep(t, away)
				rec := w.sink.Records().WithMessage("session left asleep").AtExactLevel(slog.LevelWarn).Only(t, "why it is asleep")
				if err := rec.ErrorAttr(t, "error"); !errors.Is(err, unsure) {
					t.Errorf("logged %v, want why its folder couldn't be looked for", err)
				}
			})
		})
	}

	t.Run("one whose folder is there, or the one it was made in once another has gone, starts in it", func(t *testing.T) {
		for _, cwd := range []string{"", goneFolder(t)} {
			there := in(entry(t, "agent"), cwd)
			w := staged(t, there, there.Dir, "")
			if _, err := w.r.BringBack(t.Context(), "agent"); err != nil {
				t.Fatalf("BringBack: %v", err)
			}
			if got := w.onlyCreate(t); got.Dir != there.Dir {
				t.Errorf("started in %q, want %q", got.Dir, there.Dir)
			}
		}
	})
}

// A disk's folder in /Volumes can outlast it, an ordinary one on the Mac's own
// disk, and be a folder any session could start in.
func TestAFolderLeftWhereADiskWasMountedIsNoneOfItsSessions(t *testing.T) {
	left := t.TempDir()
	mountPoint := func(dir string) string {
		if dir == left {
			return "Backup"
		}
		return ""
	}

	if err := restore.ReadFolder(left, mountPoint); err == nil || err.Error() != "its disk, Backup, isn't connected" {
		t.Errorf("read = %v, want its disk said to be away", err)
	}
	if err := restore.ReadFolder(t.TempDir(), mountPoint); err != nil {
		t.Errorf("read of a folder on a disk that is there = %v, want it found", err)
	}
}
