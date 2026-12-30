package snooze_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/commitlock"
	"github.com/leeovery/portal/internal/fileutil"
	"github.com/leeovery/portal/internal/saver"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/snooze"
	"github.com/leeovery/portal/internal/state"
)

func TestKill_EndsTheSessionAndKeepsItWithTheKilled(t *testing.T) {
	w := newWorld(t)
	w.at(asCapturing, func() {
		if e, _ := w.entry(); !w.flagged() || e.LeftAsleep() {
			t.Errorf("captured with its flag up = %v, marked = %v; want the flag first and the mark after", w.flagged(), e.LeftAsleep())
		}
	})
	w.at(asKilling, func() {
		if e, _ := w.entry(); !w.flagged() || !e.Snoozed() || w.transcript() != last {
			t.Errorf("ended with its flag up = %v, entry = %+v; want it flagged, marked and saved first", w.flagged(), e)
		}
	})
	w.at(onceKilled, func() {
		if _, killed := w.killed(); killed {
			t.Error("it is under Killed before it is known to have ended")
		}
		w.clock = w.clock.Add(time.Second)
	})

	w.mustKill()

	w.assertKilled(last)
	k, _ := w.killed()
	if !k.At.Equal(w.clock) || k.Entry.Cwd != workDir {
		t.Errorf("killed at %s, to come back in %s; want %s and %s", k.At, k.Entry.Cwd, w.clock, workDir)
	}

	w.pollFor(10 * time.Minute)
	w.restartSaver()
	w.pollFor(10 * time.Minute)
	w.assertKilled(last)
}

// A listing taken before the kill still names the session, and a claim on its word
// would make it an entry again.
func TestKill_APollAtAnyStepNeverBringsItBack(t *testing.T) {
	for _, s := range steps {
		for listing, over := range map[string]func(w *world) backend.Backend{
			"listing it as it is":                  func(w *world) backend.Backend { return w.fake },
			"listing it as it was before the kill": func(w *world) backend.Backend { return w.staleListing() },
		} {
			t.Run(fmt.Sprintf("a poll %s, %s", s, listing), func(t *testing.T) {
				w := newWorld(t)
				polling := w.saverOver(over(w))
				w.at(s, func() { w.pollBy(polling) })

				w.mustKill()
				w.pollBy(polling)

				w.pollFor(10 * time.Minute)
				w.assertKilled(last)
			})
		}
	}
}

// The poll asks each session it claims whether it still answers as listed. One
// that heard it answer before the kill claims it after.
func TestKill_AClaimOfTheSessionItEndedIsRefused(t *testing.T) {
	w := newWorld(t)
	w.mustKill()

	w.update(func(idx *sessionindex.Index) {
		if _, err := idx.Claim(work, "", w.live.Created, w.live.PID, state.ClaimRule(w.dir, w.fake.ValidateName)); !errors.Is(err, sessionindex.ErrKilled) {
			t.Errorf("Claim = %v, want ErrKilled", err)
		}
	})

	w.pollFor(10 * time.Minute)
	w.assertKilled(last)
}

func TestKill_WhileAPollCapturesTheSessionKeepsItsOwnCapture(t *testing.T) {
	w := newWorld(t)
	w.fake.SetHistory(work, []byte("$ make bu"))
	polling := w.saverOver(slowHistory{staleListing: w.staleListing(), meanwhile: func() {
		w.fake.SetHistory(work, []byte(last))
		w.mustKill()
	}})

	w.pollBy(polling)

	w.pollFor(10 * time.Minute)
	w.assertKilled(last)
}

func TestKill_WhileAPollWritesAnOlderCaptureKeepsItsOwn(t *testing.T) {
	w := newWorld(t)
	w.fake.SetHistory(work, []byte("$ make bu"))
	overtaken := false
	fileutil.AsTempSyncsForTest(t, func(temp string) {
		if overtaken || filepath.Dir(temp) != state.ScrollbackDir(w.dir) {
			return
		}
		overtaken = true
		w.fake.SetHistory(work, []byte(last))
		w.mustKill()
	})

	w.pollFor(time.Minute)

	if !overtaken {
		t.Fatal("no poll wrote a capture")
	}
	w.pollFor(10 * time.Minute)
	w.assertKilled(last)
}

func TestKill_CutShortAtAnyStepLosesNothing(t *testing.T) {
	for _, s := range steps {
		t.Run(fmt.Sprintf("its process dying %s", s), func(t *testing.T) {
			w := newWorld(t)

			w.dieIn(w.kill, s)
			w.cfg.Backend = w.points

			w.pollFor(time.Minute)
			if w.flagged() {
				w.lapse()
			}
			w.pollFor(10 * time.Minute)
			if s == onceKilled {
				w.assertAsleep(last)
				w.must(snooze.New(w.cfg).KillAsleep(t.Context(), work))
				w.assertKilled(last)
				return
			}
			w.assertAwake()
			w.mustKill()
			w.assertKilled(last)
		})
	}

	t.Run("one that can't be moved once it has ended is asleep, and says so", func(t *testing.T) {
		w := newWorld(t)
		w.at(onceKilled, func() {
			commitlock.SetTimeoutForTest(t, 20*time.Millisecond)
			commitlock.HoldForTest(t, w.dir)
		})
		if err := w.kill(); !errors.Is(err, snooze.ErrUnkept) || !errors.Is(err, commitlock.ErrHeld) {
			t.Errorf("Kill = %v, want ErrUnkept, carrying why", err)
		}
		w.assertAsleep(last)
	})
}

func TestKill_NeverSentTakesTheMarkBackAtOnce(t *testing.T) {
	w := newWorld(t)
	w.points.kill = func(context.Context, string) error { return backend.ErrKillUnsent }

	if err := w.kill(); !errors.Is(err, backend.ErrKillUnsent) || errors.Is(err, snooze.ErrUnconfirmed) {
		t.Errorf("Kill = %v, want the kill's failure, nothing sent and the session there", err)
	}
	w.assertAwake()
	w.pollFor(time.Minute)
	w.assertClosed()
}

func TestKill_NeverConfirmedKeepsNothingUnderKilled(t *testing.T) {
	unconfirmed := func(t *testing.T) *world {
		w := newWorld(t)
		w.points.kill = func(context.Context, string) error { return errUnanswered }
		if err := w.kill(); !errors.Is(err, snooze.ErrUnconfirmed) || !errors.Is(err, backend.ErrTimeout) {
			t.Errorf("Kill = %v, want ErrUnconfirmed, carrying why", err)
		}
		if _, killed := w.killed(); killed {
			t.Error("it is under Killed, with nothing saying it has ended")
		}
		return w
	}

	t.Run("landing late, it leaves the session asleep", func(t *testing.T) {
		w := unconfirmed(t)
		w.fake.Remove(work)
		w.pollFor(10 * time.Minute)
		w.assertAsleep(last)
	})

	t.Run("never landing, the session is any other's equal once its flag lapses", func(t *testing.T) {
		w := unconfirmed(t)
		w.lapse()
		w.poll()
		w.assertAwake()
		w.assertClosed()
	})
}

func TestKill_ThatFailedOnASessionEndedAllTheSameKeepsIt(t *testing.T) {
	for name, failed := range map[string]error{"unconfirmed": errUnanswered, "never sent": backend.ErrKillUnsent, "finding it gone": backend.ErrNoSuchSession} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.points.kill = func(context.Context, string) error {
				w.fake.Remove(work)
				return failed
			}
			w.mustKill()
			w.assertKilled(last)
		})
	}
}

func TestKill_HeldUpPastItsFlagKeepsItAllTheSame(t *testing.T) {
	w := newWorld(t)
	w.at(asKilling, func() {
		w.lapse()
		w.poll()
		if e, _ := w.entry(); e.Snoozed() {
			t.Fatalf("entry = %+v, want the poll to have taken the mark back", e)
		}
	})
	w.mustKill()
	w.pollFor(10 * time.Minute)
	w.assertKilled(last)
}

func TestKill_RacingAnOpenLeavesTheSessionItMadeAlone(t *testing.T) {
	w := newWorld(t)
	remade := w.live
	remade.PID, remade.Created = 6161, w.live.Created.Add(time.Hour)
	w.at(onceKilled, func() {
		e, _ := w.entry()
		w.fake.Add(remade)
		w.update(func(idx *sessionindex.Index) {
			idx.Restored(e, remade.Created, remade.PID)
			idx.Hydrated(work, remade.Created, remade.PID)
		})
	})

	if err := w.kill(); !errors.Is(err, snooze.ErrReopened) {
		t.Errorf("Kill = %v, want ErrReopened", err)
	}

	w.assertAwake()
	if _, killed := w.killed(); killed {
		t.Error("it is under Killed, and runs")
	}
}

// A snooze never makes an entry. A kill makes what it needs, there being nothing
// to open again without.
func TestKill_OfASessionTheSaverHasNotComeTo(t *testing.T) {
	t.Run("is kept with what it showed and where it worked", func(t *testing.T) {
		w := newWorld(t)
		w.update(func(idx *sessionindex.Index) { idx.Remove(work) })
		w.cfg.WorkDir = func(context.Context, string) (string, error) { return "", nil }

		w.mustKill()

		k, killed := w.killed()
		if !killed || !k.Entry.SameCreation(w.live.Created, w.live.PID) || k.Entry.Cwd != recorded || w.transcriptOf(k.Entry) != last {
			t.Errorf("killed = %+v (%v), transcript %q; want the session's own, in %s", k, killed, w.transcriptOf(k.Entry), recorded)
		}
		if _, held := w.entry(); held || w.running() {
			t.Error("the session has an entry, or runs, still")
		}
	})

	t.Run("the entry an earlier session of its name left goes, with all it owned", func(t *testing.T) {
		w := newWorld(t)
		earlierFiles := w.scrollbackFiles()
		w.live.PID, w.live.Created = 7171, w.live.Created.Add(time.Hour)
		w.fake.Add(w.live)
		w.fake.SetHistory(work, []byte(last))
		w.at(asKilling, func() {
			if !w.flagged() {
				t.Error("its flag went with the earlier session's, want it up until the kill settles")
			}
		})

		w.mustKill()

		k, _ := w.killed()
		if !k.Entry.SameCreation(w.live.Created, w.live.PID) || k.Entry.Label != "" || w.transcriptOf(k.Entry) != last {
			t.Errorf("killed = %+v, want the later session, with nothing of the earlier", k)
		}
		if left := w.scrollbackFiles(); len(left) != 1 || slices.Equal(left, earlierFiles) || w.resumeCommand() != "" {
			t.Errorf("files %v and resume command %q are left, want the later's scrollback alone", left, w.resumeCommand())
		}
	})

	t.Run("one killed before under its name goes for good", func(t *testing.T) {
		w := newWorld(t)
		w.mustKill()
		w.live.PID, w.live.Created = 7171, w.live.Created.Add(time.Hour)
		w.fake.Add(w.live)
		w.fake.SetHistory(work, []byte("later\r\n"))
		w.points.reads = 0

		w.mustKill()

		k, _ := w.killed()
		if !k.Entry.SameCreation(w.live.Created, w.live.PID) || k.Entry.Label != "" || w.transcriptOf(k.Entry) != "later\r\n" {
			t.Errorf("killed = %+v, transcript %q; want the later session alone", k, w.transcriptOf(k.Entry))
		}
		if left := w.scrollbackFiles(); len(left) != 1 || w.resumeCommand() != "" {
			t.Errorf("files %v and resume command %q are left, want the later's scrollback alone", left, w.resumeCommand())
		}
	})
}

// unwaited runs a test of a session that doesn't answer on a clock of its own, so
// what is waited out for an answer takes no time.
func unwaited(t *testing.T, name string, run func(t *testing.T)) {
	t.Helper()
	t.Run(name, func(t *testing.T) { synctest.Test(t, run) })
}

func TestKill_OfASessionThatDoesNotAnswer(t *testing.T) {
	silent := func(t *testing.T) *world {
		w := newWorld(t)
		w.fake.StopAnswering(work)
		return w
	}
	ended := func(w *world) func(context.Context, string) error {
		return func(context.Context, string) error { w.fake.Remove(work); return nil }
	}

	unwaited(t, "known to have ended, it is kept as it was last saved", func(t *testing.T) {
		w := silent(t)
		w.points.kill = ended(w)
		w.mustKill()
		w.assertKilled(earlier)
		if k, _ := w.killed(); k.Entry.Cwd != recorded {
			t.Errorf("it comes back in %s, want %s: nothing could be asked of it", k.Entry.Cwd, recorded)
		}
	})

	unwaited(t, "not known to, it isn't", func(t *testing.T) {
		w := silent(t)
		if err := w.kill(); !errors.Is(err, snooze.ErrUnconfirmed) || !errors.Is(err, backend.ErrTimeout) {
			t.Errorf("Kill = %v, want ErrUnconfirmed, carrying why", err)
		}
		if _, killed := w.killed(); killed {
			t.Error("it is under Killed, with nothing saying it has ended")
		}
		if got := len(w.fake.CallsTo(backendtest.OpKill)); got != 1 {
			t.Errorf("told to end %d times, want once", got)
		}
		w.fake.Remove(work)
		w.pollFor(10 * time.Minute)
		w.assertAsleep(earlier)
	})

	unwaited(t, "answering again, it is any other's equal once the flag lapses", func(t *testing.T) {
		w := silent(t)
		if err := w.kill(); err == nil {
			t.Fatal("Kill = nil")
		}
		w.fake.Add(w.live)
		w.lapse()
		w.poll()
		w.assertAwake()
	})

	unwaited(t, "answering when asked again, it is killed as any other", func(t *testing.T) {
		w := silent(t)
		w.at(onceRead, func() { w.fake.Add(w.live) })
		w.mustKill()
		w.assertKilled(last)
		if k, _ := w.killed(); k.Entry.Cwd != workDir {
			t.Errorf("it comes back in %s, want %s, where its work is", k.Entry.Cwd, workDir)
		}
	})

	unwaited(t, "not known to have ended, with nothing saved of it, both are said", func(t *testing.T) {
		w := silent(t)
		w.update(func(idx *sessionindex.Index) { idx.Remove(work) })
		if err := w.kill(); !errors.Is(err, snooze.ErrUnconfirmed) || !errors.Is(err, snooze.ErrNothingSaved) {
			t.Errorf("Kill = %v, want ErrUnconfirmed and ErrNothingSaved", err)
		}
	})

	unwaited(t, "with nothing saved of it, it is ended, and said to be gone", func(t *testing.T) {
		w := silent(t)
		w.update(func(idx *sessionindex.Index) { idx.Remove(work) })
		w.points.kill = ended(w)
		if err := w.kill(); !errors.Is(err, snooze.ErrNothingSaved) {
			t.Errorf("Kill = %v, want ErrNothingSaved", err)
		}
		if _, killed := w.killed(); killed || w.running() || w.flagged() {
			t.Error("it is kept, runs or is flagged still")
		}
	})

	unwaited(t, "it is refused by its name alone", func(t *testing.T) {
		w := silent(t)
		var asked []backend.Session
		refused := errors.New("nothing says")
		w.cfg.Refuse = func(live backend.Session) error {
			asked = append(asked, live)
			return refused
		}
		if err := w.kill(); !errors.Is(err, refused) || !slices.Equal(asked, []backend.Session{{Name: work}}) {
			t.Errorf("Kill = %v, asked of %+v; want it left running", err, asked)
		}
		if got := w.fake.CallsTo(backendtest.OpKill); len(got) != 0 {
			t.Errorf("asked for %v, want no kill", got)
		}
	})
}

// broughtBack is a world whose session has just been made again under load: it
// doesn't answer, and restore couldn't read its creation, so its entry is owed and
// records the earlier one still. It returns the session.
func broughtBack(t *testing.T) (*world, backend.Session) {
	t.Helper()
	w := newWorld(t)
	remade := w.live
	remade.PID, remade.Created = 6161, w.live.Created.Add(time.Hour)
	w.fake.Add(remade)
	w.fake.StopAnswering(work)
	w.update(func(idx *sessionindex.Index) { idx.Owe(work, w.clock) })
	w.must(state.Hydrating.Set(w.dir, work))
	return w, remade
}

// Whoever claims a session that didn't answer the kill, before the kill lands, gives
// its entry another creation than the kill marked it by.
func TestKill_OfASilentSessionClaimedMeanwhileKeepsIt(t *testing.T) {
	claim := func(w *world, of backend.Session, then func(*sessionindex.Index)) {
		w.update(func(idx *sessionindex.Index) {
			_, err := idx.Claim(work, "", of.Created, of.PID, state.ClaimRule(w.dir, w.fake.ValidateName))
			w.must(err)
			then(idx)
		})
	}
	claims := map[string]func(w *world, of backend.Session){
		"by its helper, its replay done": func(w *world, of backend.Session) {
			claim(w, of, func(idx *sessionindex.Index) { idx.Hydrated(work, of.Created, of.PID) })
			_, err := state.Hydrating.Clear(w.dir, work)
			w.must(err)
		},
		"by its helper, its replay failed": func(w *world, of backend.Session) { claim(w, of, func(*sessionindex.Index) {}) },
		"by a rename once its helper has gone": func(w *world, of backend.Session) {
			_, err := state.Hydrating.Clear(w.dir, work)
			w.must(err)
			claim(w, of, func(idx *sessionindex.Index) { w.must(idx.SetLabel(work, "api work")) })
		},
	}
	for by, claimed := range claims {
		for _, when := range []string{"before it is marked", "as it is killed"} {
			stage := func(t *testing.T, kill func(w *world) error) *world {
				w, live := broughtBack(t)
				w.points.kill = func(context.Context, string) error {
					if when == "as it is killed" {
						claimed(w, live)
					}
					return kill(w)
				}
				if when == "before it is marked" {
					w.cfg.Refuse = func(backend.Session) error { claimed(w, live); return nil }
				}
				return w
			}

			unwaited(t, by+", "+when, func(t *testing.T) {
				w := stage(t, func(w *world) error { w.fake.Remove(work); return nil })
				w.mustKill()
				w.assertKilled(earlier)
				w.pollFor(10 * time.Minute)
				w.assertKilled(earlier)
			})

			unwaited(t, by+", "+when+", its end unconfirmed and yet to come", func(t *testing.T) {
				w := stage(t, func(*world) error { return errUnanswered })
				if err := w.kill(); !errors.Is(err, snooze.ErrUnconfirmed) || errors.Is(err, snooze.ErrNothingSaved) {
					t.Errorf("Kill = %v, want ErrUnconfirmed alone", err)
				}
				w.fake.Remove(work)
				w.pollFor(10 * time.Minute)
				w.assertAsleep(earlier)
			})
		}
	}

	unwaited(t, "and never where a session opened since has its name", func(t *testing.T) {
		w, live := broughtBack(t)
		later := live
		later.PID, later.Created = 7171, live.Created.Add(time.Hour)
		w.points.kill = func(context.Context, string) error {
			w.fake.Remove(work)
			w.fake.Add(later)
			claims["by its helper, its replay done"](w, later)
			return nil
		}
		if err := w.kill(); !errors.Is(err, snooze.ErrReopened) {
			t.Errorf("Kill = %v, want ErrReopened", err)
		}
		if _, killed := w.killed(); killed {
			t.Error("it is under Killed, and runs")
		}
		w.poll()
		w.assertAwake()
	})

	unwaited(t, "nor where nothing tells whether one has", func(t *testing.T) {
		w, live := broughtBack(t)
		w.points.kill = func(context.Context, string) error {
			claims["by its helper, its replay done"](w, live)
			return nil
		}
		if err := w.kill(); !errors.Is(err, snooze.ErrUntold) || !errors.Is(err, backend.ErrTimeout) {
			t.Errorf("Kill = %v, want ErrUntold, carrying why", err)
		}
		w.fake.Remove(work)
		w.pollFor(10 * time.Minute)
		w.assertAsleep(earlier)
	})
}

// Its entry unmarked by the earlier creation it records would be an ended session's,
// for the next claim to replace with all it owned.
func TestKill_NeverSentToASilentSessionLosesNothingOfIt(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w, live := broughtBack(t)
		_, err := state.Hydrating.Clear(w.dir, work)
		w.must(err)
		w.points.kill = func(context.Context, string) error {
			w.fake.Add(live)
			w.fake.SetHistory(work, []byte(last))
			return fmt.Errorf("%w: %w", backend.ErrKillUnsent, backend.ErrTimeout)
		}

		if err := w.kill(); !errors.Is(err, backend.ErrKillUnsent) || errors.Is(err, snooze.ErrUnconfirmed) {
			t.Errorf("Kill = %v, want the kill's failure, nothing sent and the session there", err)
		}
		w.pollFor(time.Minute)

		w.assertAwake()
		if e, _ := w.entry(); e.Label != "api work" || w.transcript() != last {
			t.Errorf("entry = %+v, transcript %q; want its label, and its scrollback saved", e, w.transcript())
		}
	})
}

// A kill promises a way back, so with nothing to come back from none is sent.
func TestKill_LeavesRunningWhatItCannotKeep(t *testing.T) {
	refused := errors.New("refused")
	for name, tc := range map[string]struct {
		stage func(w *world)
		want  error
	}{
		"with the index unwritable": {
			stage: func(w *world) {
				commitlock.SetTimeoutForTest(w.t, 20*time.Millisecond)
				commitlock.HoldForTest(w.t, w.dir)
			},
			want: commitlock.ErrHeld,
		},
		"with a name no restore could make": {
			stage: func(w *world) { w.fake.Validate = func(string) error { return refused } }, want: sessionindex.ErrNameRefused,
		},
		"with no creation to tell it by": {
			stage: func(w *world) {
				w.live.Created = time.Time{}
				w.fake.Add(w.live)
			},
			want: sessionindex.ErrNoCreation,
		},
		"with its flag unraised": {
			stage: func(w *world) {
				if err := os.WriteFile(filepath.Join(w.dir, state.Snoozing.String()), nil, 0o600); err != nil {
					w.t.Fatal(err)
				}
			},
		},
		"with its take lock held": {
			stage: func(w *world) {
				w.cfg.Lock = func(context.Context, string) (func(), error) { return nil, refused }
			},
			want: refused,
		},
		"where the user is to be asked first": {
			stage: func(w *world) { w.cfg.Refuse = func(backend.Session) error { return refused } }, want: refused,
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			tc.stage(w)

			err := w.kill()

			if err == nil || tc.want != nil && !errors.Is(err, tc.want) {
				t.Errorf("Kill = %v, want %v", err, tc.want)
			}
			if len(w.fake.CallsTo(backendtest.OpKill)) != 0 || !w.running() {
				t.Error("it was ended, want it left running")
			}
			if e, _ := w.entry(); e.Owed || e.LeftAsleep() {
				t.Errorf("entry = %+v, want it unmarked", e)
			}
			if up, _ := state.Snoozing.Clear(w.dir, work); up {
				t.Error("its flag was left up, want it lowered")
			}
		})
	}
}

func TestKill_RefusedForWhatItIsHasTakenNothing(t *testing.T) {
	for name, stage := range map[string]func(w *world){
		"its name": func(w *world) { w.fake.Validate = func(string) error { return errors.New("refused") } },
		"no creation of its own": func(w *world) {
			w.live.Created = time.Time{}
			w.fake.Add(w.live)
		},
		"an index that can't be read": func(w *world) {
			w.must(os.WriteFile(filepath.Join(w.dir, "sessions.json"), []byte("{"), 0o600))
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.cfg.Left = leftBehind(true, nil)
			w.cfg.Refuse = func(backend.Session) error { t.Error("its user would be asked first"); return nil }
			files := w.scrollbackFiles()
			captures := len(w.fake.CallsTo(backendtest.OpHistory))
			stage(w)

			if err := w.kill(); err == nil {
				t.Fatal("Kill = nil, want it refused")
			}

			if got := w.resumeCommand(); got != resume {
				t.Errorf("resume command = %q, want %q", got, resume)
			}
			if got := len(w.fake.CallsTo(backendtest.OpHistory)); got != captures || !slices.Equal(w.scrollbackFiles(), files) {
				t.Errorf("captured %d times, files %v; want no capture, and %v", got-captures, w.scrollbackFiles(), files)
			}
			if w.flagged() {
				t.Error("its flag is up")
			}
		})
	}
}

func TestKill_OfASessionRestoreIsReplayingKeepsWhatWasSavedOfIt(t *testing.T) {
	w := newWorld(t)
	w.must(state.Hydrating.Set(w.dir, work))
	w.mustKill()
	w.assertKilled(earlier)
}

func TestKillAsleep(t *testing.T) {
	t.Run("an asleep session is kept with the killed", func(t *testing.T) {
		w := newWorld(t)
		w.mustSnooze()
		w.must(state.Hydrating.Set(w.dir, work))
		w.clock = w.clock.Add(time.Hour)

		w.must(snooze.New(w.cfg).KillAsleep(t.Context(), work))

		w.assertKilled(last)
		if k, _ := w.killed(); !k.At.Equal(w.clock) {
			t.Errorf("killed at %s, want %s", k.At, w.clock)
		}
		w.pollFor(10 * time.Minute)
		w.assertKilled(last)
	})

	// Held up since its session ended, it holds the take lock still.
	t.Run("the flag of another kill of it stays up", func(t *testing.T) {
		w := newWorld(t)
		w.at(onceKilled, func() {
			w.must(snooze.New(w.cfg).KillAsleep(t.Context(), work))
			if !w.flagged() {
				t.Error("the flag is down, with the kill that raised it under way")
			}
		})
		w.mustKill()
		w.assertKilled(last)
	})

	t.Run("one killed already is said to be", func(t *testing.T) {
		w := newWorld(t)
		w.mustKill()
		if err := snooze.New(w.cfg).KillAsleep(t.Context(), work); !errors.Is(err, snooze.ErrKilled) {
			t.Errorf("KillAsleep = %v, want ErrKilled", err)
		}
		w.assertKilled(last)
	})

	for name, of := range map[string]string{"one nothing is saved of": "absent-Kd9aLp", "Portal's own": saver.SessionName} {
		t.Run(name+" is no session found", func(t *testing.T) {
			w := newWorld(t)
			w.update(func(idx *sessionindex.Index) {
				w.must(idx.SetLabel(saver.SessionName, "saver"))
			})
			if err := snooze.New(w.cfg).KillAsleep(t.Context(), of); !errors.Is(err, backend.ErrNoSuchSession) {
				t.Errorf("KillAsleep = %v, want ErrNoSuchSession", err)
			}
		})
	}

	t.Run("one that can't be moved is asleep still", func(t *testing.T) {
		w := newWorld(t)
		w.mustSnooze()
		commitlock.SetTimeoutForTest(t, 20*time.Millisecond)
		commitlock.HoldForTest(t, w.dir)
		if err := snooze.New(w.cfg).KillAsleep(t.Context(), work); !errors.Is(err, commitlock.ErrHeld) {
			t.Errorf("KillAsleep = %v, want ErrHeld", err)
		}
		w.assertAsleep(last)
	})
}

func TestKill_OfNoRunningSession(t *testing.T) {
	t.Run("one asleep is no session running, and stays asleep", func(t *testing.T) {
		w := newWorld(t)
		w.mustSnooze()
		if err := w.kill(); !errors.Is(err, backend.ErrNoSuchSession) {
			t.Errorf("Kill = %v, want ErrNoSuchSession", err)
		}
		w.assertAsleep(last)
	})

	t.Run("Portal's own are no session found", func(t *testing.T) {
		w := newWorld(t)
		w.fake.Add(backend.Session{Name: saver.SessionName, PID: 9191, Created: w.live.Created})
		if err := snooze.New(w.cfg).Kill(t.Context(), saver.SessionName); !errors.Is(err, backend.ErrNoSuchSession) {
			t.Errorf("Kill = %v, want ErrNoSuchSession", err)
		}
		if _, held := w.fake.Held(saver.SessionName); !held {
			t.Error("the saver was ended")
		}
	})
}
