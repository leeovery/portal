package snooze_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/commitlock"
	"github.com/leeovery/portal/internal/fileutil"
	"github.com/leeovery/portal/internal/hooks"
	"github.com/leeovery/portal/internal/runnerreg"
	"github.com/leeovery/portal/internal/saver"
	"github.com/leeovery/portal/internal/saverhost"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/snooze"
	"github.com/leeovery/portal/internal/state"
)

func TestSnooze_EndsTheSessionAndLeavesItAsleep(t *testing.T) {
	for _, by := range leftBy {
		t.Run("by a "+string(by), func(t *testing.T) {
			w := newWorld(t)
			w.cfg.By = by
			marked := w.clock
			w.at(asCapturing, func() {
				if e, _ := w.entry(); !w.flagged() || e.LeftAsleep() {
					t.Errorf("captured with its flag up = %v, marked = %v; want the flag first and the mark after", w.flagged(), e.LeftAsleep())
				}
			})
			w.at(asKilling, func() {
				if e, _ := w.entry(); !w.flagged() || !e.Owed || !w.asleep(e) || w.transcript() != last {
					t.Errorf("ended with its flag up = %v, entry = %+v; want it flagged, marked and saved first", w.flagged(), e)
				}
				w.clock = w.clock.Add(time.Second)
			})

			w.mustSnooze()

			w.assertAsleep(last)
			if e, _ := w.entry(); !e.Asleep.At.Equal(marked) {
				t.Errorf("asleep since %s, want since %s", e.Asleep.At, marked)
			}
			if up, err := state.Snoozing.Clear(w.dir, work); up || err != nil {
				t.Errorf("its flag was left behind = %v, %v; want it lowered", up, err)
			}

			w.pollFor(10 * time.Minute)
			w.restartSaver()
			w.pollFor(10 * time.Minute)
			w.assertAsleep(last)
		})
	}
}

// A slow capture can use up most of the flag's life, or all of it.
func TestSnooze_ItsFlagsLifeBeginsAfreshWithTheMark(t *testing.T) {
	w := newWorld(t)
	w.at(asFindingWorkDir, w.lapse)
	w.at(asKilling, func() {
		if !w.flagged() {
			t.Error("its flag has lapsed as it is ended, want all of its life for the kill to land in")
		}
	})
	w.mustSnooze()
	w.assertAsleep(last)
}

// The session is live until the kill lands, and a poll that claimed it then
// would repay its mark, for the drop to take its end for the user's close.
func TestSnooze_APollAtAnyStepLeavesItAsleep(t *testing.T) {
	for _, by := range leftBy {
		for _, s := range steps {
			for listing, over := range map[string]func(w *world) backend.Backend{
				"listing it as it is":                    func(w *world) backend.Backend { return w.fake },
				"listing it as it was before the snooze": func(w *world) backend.Backend { return w.staleListing() },
			} {
				t.Run(fmt.Sprintf("a %s, and a poll %s, %s", by, s, listing), func(t *testing.T) {
					w := newWorld(t)
					w.cfg.By = by
					polling := w.saverOver(over(w))
					w.at(s, func() { w.pollBy(polling) })

					w.mustSnooze()
					w.pollBy(polling)

					w.pollFor(10 * time.Minute)
					w.assertAsleep(last)
					w.assertComesBackIn(workDir)
				})
			}
		}
	}
}

// A rename or a hook set read the session before its end, and claims it since.
func TestSnooze_AClaimOfTheSessionItEndedLeavesItAsleep(t *testing.T) {
	for _, by := range leftBy {
		t.Run(string(by), func(t *testing.T) {
			w := newWorld(t)
			w.cfg.By = by
			w.mustSnooze()

			w.update(func(idx *sessionindex.Index) {
				if _, err := idx.Claim(work, "", w.live.Created, w.live.PID, state.ClaimRule(w.dir, w.fake.ValidateName)); err != nil {
					t.Fatal(err)
				}
			})

			w.pollFor(10 * time.Minute)
			w.assertAsleep(last)
		})
	}
}

// slowHistory answers History with what the session showed as it was asked,
// after running meanwhile.
type slowHistory struct {
	staleListing
	meanwhile func()
}

func (s slowHistory) History(ctx context.Context, name string, rows int) ([]byte, error) {
	vt, err := s.Fake.History(ctx, name, rows)
	if name == work {
		s.meanwhile()
	}
	return vt, err
}

func TestSnooze_WhileAPollCapturesTheSessionKeepsItsOwnCapture(t *testing.T) {
	w := newWorld(t)
	w.fake.SetHistory(work, []byte("$ make bu"))
	polling := w.saverOver(slowHistory{staleListing: w.staleListing(), meanwhile: func() {
		w.fake.SetHistory(work, []byte(last))
		w.mustSnooze()
	}})

	w.pollBy(polling)

	w.pollFor(10 * time.Minute)
	w.assertAsleep(last)
}

// A write of a long scrollback on a busy machine takes long enough for a whole
// snooze.
func TestSnooze_WhileAPollWritesAnOlderCaptureKeepsItsOwn(t *testing.T) {
	w := newWorld(t)
	w.fake.SetHistory(work, []byte("$ make bu"))
	overtaken := false
	fileutil.AsTempSyncsForTest(t, func(temp string) {
		if overtaken || filepath.Dir(temp) != state.ScrollbackDir(w.dir) {
			return
		}
		overtaken = true
		w.fake.SetHistory(work, []byte(last))
		w.mustSnooze()
	})

	w.pollFor(time.Minute)

	if !overtaken {
		t.Fatal("no poll wrote a capture")
	}
	w.pollFor(10 * time.Minute)
	w.assertAsleep(last)
}

func TestSnooze_CutShortAtAnyStepLosesNothing(t *testing.T) {
	for _, by := range leftBy {
		for _, s := range steps {
			t.Run(fmt.Sprintf("a %s, its process dying %s", by, s), func(t *testing.T) {
				w := newWorld(t)
				w.cfg.By = by

				w.dieAt(s)

				w.pollFor(time.Minute)
				if s == onceKilled {
					w.lapse()
					w.pollFor(10 * time.Minute)
					w.assertAsleep(last)
					return
				}
				if e, held := w.entry(); !w.running() || !held || w.asleep(e) != s.marked() {
					t.Fatalf("running = %v, entry = %+v (%v); want it running, marked = %v while its flag is up", w.running(), e, held, s.marked())
				}

				if w.flagged() {
					w.lapse()
				}
				w.pollFor(2 * time.Minute)
				w.assertAwake()
				if got := w.transcript(); got != last {
					t.Errorf("transcript = %q, want %q saved again", got, last)
				}
				w.assertClosed()
			})
		}
	}

	t.Run("one cut short is snoozed by the next", func(t *testing.T) {
		w := newWorld(t)
		w.dieAt(asKilling)
		w.cfg.Backend = w.points

		w.mustSnooze()

		w.pollFor(10 * time.Minute)
		w.assertAsleep(last)
	})
}

var errUnanswered = fmt.Errorf("no answer in 5s: %w", backend.ErrTimeout)

func TestSnooze_KillNeverSentTakesTheMarkBackAtOnce(t *testing.T) {
	w := newWorld(t)
	w.points.kill = func(context.Context, string) error {
		return fmt.Errorf("%w: %w", backend.ErrKillUnsent, backend.ErrTimeout)
	}

	err := w.snooze()

	if !errors.Is(err, backend.ErrKillUnsent) || errors.Is(err, snooze.ErrUnconfirmed) || errors.Is(err, snooze.ErrUntold) {
		t.Errorf("Snooze = %v, want the kill's failure, nothing sent and the session there", err)
	}
	w.assertAwake()
	w.pollFor(time.Minute)
	w.assertClosed()
}

func TestSnooze_KillNeverSentToASessionThatStopsAnsweringLeavesTheMarkToTheSaver(t *testing.T) {
	w := newWorld(t)
	w.at(asKilling, func() { w.fake.TurnAway(work) })

	if err := w.snooze(); !errors.Is(err, backend.ErrKillUnsent) || !errors.Is(err, snooze.ErrUntold) {
		t.Errorf("Snooze = %v, want the kill's failure, and that nothing says whether it runs on", err)
	} else if strings.Contains(err.Error(), snooze.ErrUntold.Error()) {
		t.Errorf("Snooze reads %q, want why alone", err)
	}

	w.pollFor(time.Minute)
	if e, _ := w.entry(); !e.Snoozed() || w.flagged() {
		t.Fatalf("entry = %+v, flagged = %v; want it marked, since it may have ended, and no kill to wait for", e, w.flagged())
	}
	w.fake.Add(w.live)
	w.poll()
	w.assertAwake()
	w.assertClosed()
}

func TestSnooze_KillNeverConfirmedMayStillLand(t *testing.T) {
	unconfirmed := func(t *testing.T) *world {
		w := newWorld(t)
		w.points.kill = func(context.Context, string) error { return errUnanswered }
		if err := w.snooze(); !errors.Is(err, snooze.ErrUnconfirmed) || !errors.Is(err, backend.ErrTimeout) {
			t.Errorf("Snooze = %v, want ErrUnconfirmed, carrying why", err)
		}
		w.pollFor(time.Minute)
		if e, _ := w.entry(); !e.Owed || !e.Snoozed() || !w.flagged() {
			t.Fatalf("entry = %+v, flagged = %v; want both left up: the kill may land yet", e, w.flagged())
		}
		return w
	}

	t.Run("landing late, it leaves the session asleep", func(t *testing.T) {
		w := unconfirmed(t)
		w.fake.Remove(work)
		w.pollFor(10 * time.Minute)
		w.assertAsleep(last)
	})

	t.Run("landing after its flag lapses, on a session that hasn't answered since, it leaves it asleep", func(t *testing.T) {
		w := unconfirmed(t)
		w.fake.StopAnswering(work)
		w.lapse()
		w.pollFor(10 * time.Minute)
		w.fake.Remove(work)
		w.pollFor(10 * time.Minute)
		w.assertAsleep(last)
	})

	t.Run("never landing, it is taken back once its flag lapses, and the user's close is one", func(t *testing.T) {
		w := unconfirmed(t)
		w.lapse()
		w.poll()
		w.assertAwake()
		w.assertClosed()
	})

	// The first kill may land yet, whatever becomes of the second.
	t.Run("a second snooze that sends nothing takes nothing back", func(t *testing.T) {
		w := unconfirmed(t)
		w.points.kill = func(context.Context, string) error { return backend.ErrKillUnsent }

		if err := w.snooze(); !errors.Is(err, snooze.ErrUnconfirmed) {
			t.Errorf("Snooze = %v, want ErrUnconfirmed", err)
		}
		if e, _ := w.entry(); !e.Snoozed() || !w.flagged() {
			t.Errorf("entry = %+v, flagged = %v; want both left up", e, w.flagged())
		}
	})

	t.Run("a second snooze that can't mark it leaves the first's flag up", func(t *testing.T) {
		w := unconfirmed(t)
		commitlock.SetTimeoutForTest(t, 20*time.Millisecond)
		commitlock.HoldForTest(t, w.dir)

		if err := w.snooze(); !errors.Is(err, commitlock.ErrHeld) {
			t.Errorf("Snooze = %v, want ErrHeld", err)
		}
		if !w.flagged() {
			t.Error("its flag is down, want it up: a poll would take back the first's mark")
		}
	})
}

func TestSnooze_KillThatFailedOnASessionEndedAllTheSameIsASnooze(t *testing.T) {
	for name, failed := range map[string]error{"unconfirmed": errUnanswered, "never sent": backend.ErrKillUnsent, "finding it gone": backend.ErrNoSuchSession} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.points.kill = func(context.Context, string) error {
				w.fake.Remove(work)
				return failed
			}

			w.mustSnooze()

			w.pollFor(10 * time.Minute)
			w.assertAsleep(last)
		})
	}
}

// Asleep for longer than its flag lasts, as with the machine's lid shut, a
// snooze can find its mark taken back by a poll that saw the session live.
func TestSnooze_HeldUpPastItsFlagIsMarkedAgain(t *testing.T) {
	w := newWorld(t)
	w.at(asKilling, func() {
		w.lapse()
		w.poll()
		if e, _ := w.entry(); e.Snoozed() {
			t.Fatalf("entry = %+v, want the poll to have taken the mark back", e)
		}
	})

	w.mustSnooze()

	w.pollFor(10 * time.Minute)
	w.assertAsleep(last)
}

func TestSnooze_EndedButNotMarkedAgainSaysSo(t *testing.T) {
	w := newWorld(t)
	w.at(asKilling, func() {
		w.lapse()
		w.poll()
	})
	w.at(onceKilled, func() {
		commitlock.SetTimeoutForTest(t, 20*time.Millisecond)
		commitlock.HoldForTest(t, w.dir)
	})

	if err := w.snooze(); !errors.Is(err, snooze.ErrUnmarked) || !errors.Is(err, commitlock.ErrHeld) {
		t.Errorf("Snooze = %v, want ErrUnmarked, carrying why: the session has ended", err)
	}
}

func TestSnooze_TwoAtOnceLeaveItAsleep(t *testing.T) {
	for _, by := range leftBy {
		t.Run("by a "+string(by), func(t *testing.T) {
			w := newWorld(t)
			w.cfg.By = by
			w.cfg.Lock = func(ctx context.Context, session string) (func(), error) {
				return runnerreg.New(w.dir).LockTake(ctx, session, 5*time.Second)
			}
			var both sync.WaitGroup
			errs := make([]error, 2)
			var second sync.Once
			w.points.on[asKilling] = func() {
				second.Do(func() { both.Go(func() { errs[1] = w.snooze() }) })
			}
			both.Go(func() { errs[0] = w.snooze() })
			both.Wait()

			if err := errors.Join(errs...); err != nil {
				t.Errorf("Snooze = %v, want both to find it asleep", err)
			}
			if got := len(w.fake.CallsTo(backendtest.OpKill)); got != 1 {
				t.Errorf("killed %d times, want once: the second waits for the first", got)
			}
			w.pollFor(10 * time.Minute)
			w.assertAsleep(last)
		})
	}
}

// A kill ends the session, then removes its entry: either may fall anywhere in
// a snooze.
func TestSnooze_RacingAKillNeverBringsTheSessionBack(t *testing.T) {
	forget := func(w *world) {
		if _, err := sessionindex.UpdateThen(w.dir, "cli", func(idx *sessionindex.Index) error {
			idx.Remove(work)
			return nil
		}, func(o sessionindex.Outcome) error {
			state.Forget(w.dir, w.hooks, "cli", o.Removed...)
			return nil
		}); err != nil {
			w.t.Fatal(err)
		}
	}
	for i, ends := range steps {
		for _, forgets := range slices.Concat(steps[i:], []step{onceReadAgain}) {
			t.Run(fmt.Sprintf("ended %s, forgotten %s", ends, forgets), func(t *testing.T) {
				w := newWorld(t)
				forgotten := false
				w.at(ends, func() {
					w.fake.Remove(work)
					if forgets == ends {
						forgotten = true
						forget(w)
					}
				})
				if forgets != ends {
					w.at(forgets, func() { forgotten = true; forget(w) })
				}

				err := w.snooze()
				if forgotten && forgets < onceKilled && !errors.Is(err, snooze.ErrKilled) {
					t.Errorf("Snooze = %v, want it to say the session was killed", err)
				}
				if !forgotten {
					forget(w)
				}
				if left := w.scrollbackFiles(); len(left) != 0 {
					t.Errorf("a killed session left %v, want its scrollback gone with it", left)
				}

				w.pollFor(10 * time.Minute)
				if e, held := w.entry(); held || w.running() || w.resumeCommand() != "" {
					t.Errorf("entry = %+v (%v), running = %v, resume command = %q; want nothing left of a killed session", e, held, w.running(), w.resumeCommand())
				}
			})
		}
	}
}

// An open of the session, asleep the moment its kill lands, makes it again.
func TestSnooze_RacingAnOpenLeavesTheSessionItMadeAlone(t *testing.T) {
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

	w.mustSnooze()

	w.assertAwake()
	if e, _ := w.entry(); !e.SameCreation(remade.Created, remade.PID) {
		t.Errorf("entry = %+v, want the session made again's", e)
	}
	w.assertClosed()
}

func TestSnooze_Refusals(t *testing.T) {
	lockHeld := errors.New("another holds it")
	for name, tc := range map[string]struct {
		stage func(w *world)
		want  error
	}{
		"a session that doesn't answer": {
			stage: func(w *world) { w.fake.StopAnswering(work) }, want: backend.ErrTimeout,
		},
		"a session whose take lock can't be had": {
			stage: func(w *world) {
				w.cfg.Lock = func(context.Context, string) (func(), error) { return nil, lockHeld }
			},
			want: lockHeld,
		},
		"a session with no entry": {
			stage: func(w *world) { w.update(func(idx *sessionindex.Index) { idx.Remove(work) }) }, want: snooze.ErrUnsaved,
		},
		"a session whose entry is another creation's": {
			stage: func(w *world) {
				w.live.PID = 7171
				w.fake.Add(w.live)
			},
			want: snooze.ErrUnsaved,
		},
		"a session with no entry that then doesn't answer": {
			stage: func(w *world) {
				w.update(func(idx *sessionindex.Index) { idx.Remove(work) })
				w.at(asFindingWorkDir, func() { w.fake.StopAnswering(work) })
			},
			want: snooze.ErrUntold,
		},
		"a session whose flag can't be raised": {
			stage: func(w *world) {
				if err := os.WriteFile(filepath.Join(w.dir, state.Snoozing.String()), nil, 0o600); err != nil {
					w.t.Fatal(err)
				}
			},
		},
		"a session whose mark can't be written": {
			stage: func(w *world) {
				commitlock.SetTimeoutForTest(w.t, 20*time.Millisecond)
				commitlock.HoldForTest(w.t, w.dir)
			},
			want: commitlock.ErrHeld,
		},
	} {
		t.Run(name+" is left running", func(t *testing.T) {
			w := newWorld(t)
			tc.stage(w)
			before, _ := w.entry()

			err := w.snooze()

			if err == nil || tc.want != nil && !errors.Is(err, tc.want) {
				t.Errorf("Snooze = %v, want %v", err, tc.want)
			}
			if tc.want != snooze.ErrUntold && errors.Is(err, snooze.ErrUntold) {
				t.Errorf("Snooze = %v, which says nothing tells whether it runs on; want it known to", err)
			}
			if len(w.fake.CallsTo(backendtest.OpKill)) != 0 || !w.running() {
				t.Error("it was ended, want it left running")
			}
			if after, _ := w.entry(); after.Owed || after.Asleep != before.Asleep {
				t.Errorf("entry = %+v, want it unmarked", after)
			}
			if up, _ := state.Snoozing.Clear(w.dir, work); up {
				t.Error("its flag was left up, want it lowered")
			}
		})
	}

	t.Run("Portal's own sessions are no session found", func(t *testing.T) {
		w := newWorld(t)
		w.fake.Add(backend.Session{Name: saver.SessionName, PID: 9191, Created: w.live.Created})

		if err := snooze.New(w.cfg).Snooze(t.Context(), saver.SessionName); !errors.Is(err, backend.ErrNoSuchSession) {
			t.Errorf("Snooze = %v, want ErrNoSuchSession", err)
		}
		if _, held := w.fake.Held(saver.SessionName); !held {
			t.Error("the saver was ended")
		}
	})

	t.Run("a session gone, that no snooze ended, is no session found", func(t *testing.T) {
		w := newWorld(t)
		w.fake.Remove(work)
		if err := w.snooze(); !errors.Is(err, backend.ErrNoSuchSession) {
			t.Errorf("Snooze = %v, want ErrNoSuchSession", err)
		}
	})
}

func TestSnooze_AfterItsCallerGivesUp(t *testing.T) {
	t.Run("before the mark, it marks nothing", func(t *testing.T) {
		w := newWorld(t)
		ctx, cancel := context.WithCancel(t.Context())
		w.at(asFindingWorkDir, cancel)

		if err := snooze.New(w.cfg).Snooze(ctx, work); !errors.Is(err, context.Canceled) {
			t.Errorf("Snooze = %v, want Canceled", err)
		}
		w.assertAwake()
		if got := w.fake.CallsTo(backendtest.OpKill); len(got) != 0 {
			t.Errorf("asked for %v, want no kill", got)
		}
	})

	t.Run("after it, the mark is taken back off a session never told to end", func(t *testing.T) {
		w := newWorld(t)
		ctx, cancel := context.WithCancel(t.Context())
		w.at(asKilling, cancel)

		if err := snooze.New(w.cfg).Snooze(ctx, work); !errors.Is(err, context.Canceled) {
			t.Errorf("Snooze = %v, want Canceled", err)
		}
		w.assertAwake()
		w.assertClosed()
	})
}

func TestSnooze_WhatItCannotReadStandsAsItWas(t *testing.T) {
	failing := errors.New("it can't be read")

	t.Run("a capture that fails leaves the last one saved", func(t *testing.T) {
		w := newWorld(t)
		w.fake.Fail(backendtest.OpHistory, failing)
		w.mustSnooze()
		w.assertAsleep(earlier)
	})

	t.Run("a full-screen program's screen leaves the transcript beneath it", func(t *testing.T) {
		w := newWorld(t)
		w.fake.SetHistory(work, []byte("\x1b[?1049halt line\r\n"))
		w.mustSnooze()
		w.assertAsleep(earlier)
		if e, _ := w.entry(); e.ScreenFile == "" {
			t.Error("no screen saved, want the program's for the preview")
		}
	})

	t.Run("a capture saved by nothing leaves the last one saved", func(t *testing.T) {
		w := newWorld(t)
		w.cfg.Save = nil
		w.mustSnooze()
		w.assertAsleep(earlier)
	})

	t.Run("a session restore is replaying isn't captured, and is asleep", func(t *testing.T) {
		w := newWorld(t)
		if err := state.Hydrating.Set(w.dir, work); err != nil {
			t.Fatal(err)
		}
		w.mustSnooze()
		w.assertAsleep(earlier)
	})
}

// leftBehind answers Left of the snoozed session alone.
func leftBehind(gone bool, err error) func(context.Context, string) (bool, error) {
	return func(_ context.Context, session string) (bool, error) {
		if session != work {
			return false, fmt.Errorf("asked of %s, want %s", session, work)
		}
		return gone, err
	}
}

func TestSnooze_ResumeCommand(t *testing.T) {
	for name, tc := range map[string]struct {
		left func(context.Context, string) (bool, error)
		want string
	}{
		"stays while its program runs":             {left: leftBehind(false, nil), want: resume},
		"stays when nothing can tell":              {left: leftBehind(true, errors.New("the process table is unreadable")), want: resume},
		"stays with nothing to ask":                {left: nil, want: resume},
		"goes with a program that had gone before": {left: leftBehind(true, nil), want: ""},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.cfg.Left = tc.left
			w.at(asKilling, func() {
				if got := w.resumeCommand(); got != tc.want {
					t.Errorf("resume command = %q as it ends, want %q", got, tc.want)
				}
			})

			w.mustSnooze()

			if got := w.resumeCommand(); got != tc.want {
				t.Errorf("resume command = %q, want %q", got, tc.want)
			}
			if e, _ := w.entry(); !e.Snoozed() {
				t.Errorf("entry = %+v, want it asleep", e)
			}
		})
	}

	// The conversation left can be gone on with, so the command is the same and
	// its program alone tells the two apart.
	t.Run("stays where another program has registered it since its own was judged, to run where that works", func(t *testing.T) {
		w := newWorld(t)
		next := hooks.Process{PID: 8181, Started: w.clock}
		w.cfg.Left = func(context.Context, string) (bool, error) {
			return true, w.hooks.Set(work, hooks.EventOnResume, hooks.Registration{Command: resume, Owner: &hooks.Owner{Nearest: next, Outermost: next}}, hooks.ViaCLI)
		}
		w.mustSnooze()
		if got := w.resumeCommand(); got != resume {
			t.Errorf("resume command = %q, want %q", got, resume)
		}
		w.assertComesBackIn(workDir)
	})
}

// unremovable is the store, which can't remove a command.
type unremovable struct{ *hooks.Store }

func (unremovable) RemoveLeft(hooks.Event, map[string]hooks.Registration, hooks.Via) ([]string, error) {
	return nil, errors.New("disk full")
}

// Beside the directory of the shell it was left in, a command that stays would
// run its program there.
func TestSnooze_ACommandLeftThatCannotBeRemovedRunsWhereItsProgramWorked(t *testing.T) {
	w := newWorld(t)
	w.cfg.Hooks = unremovable{w.hooks}
	w.cfg.Left = leftBehind(true, nil)
	w.cfg.WorkDir = func(context.Context, string) (string, error) { return "", nil }

	w.mustSnooze()

	w.assertAsleep(last)
	w.assertComesBackIn(recorded)
}

// The command goes ahead of the mark, so between the two the session runs on as
// any does whose program was left.
func TestSnooze_CutShortOnceTheCommandLeftHasGone(t *testing.T) {
	w := newWorld(t)
	w.cfg.Left = leftBehind(true, nil)

	w.dieAt(asFindingWorkDir)

	if e, held := w.entry(); !w.running() || !held || e.LeftAsleep() || w.resumeCommand() != "" {
		t.Fatalf("running = %v, entry = %+v (%v), resume command = %q; want it running, unmarked, its command gone", w.running(), e, held, w.resumeCommand())
	}
	w.lapse()
	w.pollFor(time.Minute)
	w.assertComesBackIn(shellDir)
	w.assertClosed()
}

func TestSnooze_WhereItComesBack(t *testing.T) {
	failing := errors.New("it can't be read")
	workingIn := func(dir string, err error) func(context.Context, string) (string, error) {
		return func(_ context.Context, session string) (string, error) {
			if session != work {
				return "", fmt.Errorf("asked of %s, want %s", session, work)
			}
			return dir, err
		}
	}
	for name, tc := range map[string]struct {
		stage func(w *world)
		want  string
	}{
		"while its resume command stays, where that says it works": {
			stage: func(w *world) { w.cfg.WorkDir = workingIn(workDir, nil) }, want: workDir,
		},
		"where nothing says, in the directory recorded": {
			stage: func(w *world) { w.cfg.WorkDir = workingIn("", nil) }, want: recorded,
		},
		"where it can't be read, in the directory recorded": {
			stage: func(w *world) { w.cfg.WorkDir = workingIn(workDir, failing) }, want: recorded,
		},
		"its resume command left, where its shell is now": {
			stage: func(w *world) { w.cfg.Left = leftBehind(true, nil) }, want: shellDir,
		},
		"its resume command left and its shell's directory unread, in the one recorded": {
			stage: func(w *world) {
				w.cfg.Left = leftBehind(true, nil)
				w.fake.Fail(backendtest.OpWorkDir, failing)
			},
			want: recorded,
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			tc.stage(w)
			w.mustSnooze()
			w.assertComesBackIn(tc.want)
		})
	}
}

func TestHold_CoversEverythingASnoozeDoesUnderTheTakeLock(t *testing.T) {
	judgedLeft := hooks.LockBound() + hooks.LockBound() + saverhost.ReadCeiling + hooks.LockBound()
	workDirFound := hooks.LockBound() + saverhost.ReadCeiling + saverhost.ReadCeiling
	unsaved := saverhost.ReadCeiling + snooze.RefuseWait + judgedLeft + workDirFound + commitlock.Bound() +
		saverhost.KillCeiling + snooze.AnswerWait + saverhost.ReadCeiling + commitlock.Bound()
	if got := snooze.HoldUnsaved(); got < unsaved {
		t.Errorf("HoldUnsaved() = %s, want at least the %s a snooze that saves nothing takes with every call at its ceiling and every lock at its bound", got, unsaved)
	}
	if got, longest := snooze.Hold(), unsaved+saverhost.HistoryCeiling; got < longest {
		t.Errorf("Hold() = %s, want at least %s, its capture's ceiling besides", got, longest)
	}
}

// An upgrade leaves the older saver polling until the first command that needs
// the sessions replaces it, which can be hours, and one it can't replace longer.
func TestSnooze_UnderAnOlderSaverStaysAsleep(t *testing.T) {
	for _, by := range leftBy {
		for _, s := range []step{asKilling, onceKilled} {
			t.Run(fmt.Sprintf("a %s, and a poll under way that commits %s", by, s), func(t *testing.T) {
				w := newWorld(t)
				w.cfg.By = by
				older := w.underOlderSaver()
				w.at(s, func() { older.commit(true) })

				w.mustSnooze()
				older.commit(true)
				older.pollFor(10 * time.Minute)

				w.assertAsleep(last)
				w.pollFor(10 * time.Minute)
				w.assertAsleep(last)
			})
		}
	}

	t.Run("one that didn't end, snoozed again, is saved as it is then", func(t *testing.T) {
		w := newWorld(t)
		w.underOlderSaver()
		w.points.kill = func(context.Context, string) error { return errUnanswered }
		if err := w.snooze(); !errors.Is(err, snooze.ErrUnconfirmed) {
			t.Fatalf("Snooze = %v, want ErrUnconfirmed", err)
		}
		w.points.kill = nil
		w.fake.SetHistory(work, []byte("later"))

		w.mustSnooze()

		w.assertAsleep("later")
	})

	t.Run("a saver of this build is told by the entry, so no flag is raised", func(t *testing.T) {
		w := newWorld(t)
		w.cfg.OtherSaver = func() bool { return false }
		w.mustSnooze()
		if w.hydrating() {
			t.Error("its hydrating flag is up, want it down: a session made of its name outside Portal would go unsaved")
		}
	})
}

// Raised on a live session, a hydrating flag keeps the saver off it for good.
func TestSnooze_ThatEndsNothingLeavesNoHydratingFlagUp(t *testing.T) {
	t.Run("its kill never sent", func(t *testing.T) {
		w := newWorld(t)
		w.underOlderSaver()
		w.points.kill = func(context.Context, string) error { return backend.ErrKillUnsent }

		if err := w.snooze(); !errors.Is(err, backend.ErrKillUnsent) {
			t.Errorf("Snooze = %v, want the kill's failure", err)
		}

		if w.hydrating() {
			t.Error("its hydrating flag is up, want it lowered with the mark")
		}
		w.assertAwake()
		w.pollFor(time.Minute)
		w.assertClosed()
	})

	t.Run("its mark never written", func(t *testing.T) {
		w := newWorld(t)
		w.underOlderSaver()
		if err := os.Chmod(w.dir, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(w.dir, 0o700) })
		for _, flags := range []string{state.Snoozing.String(), state.Hydrating.String()} {
			if err := os.Mkdir(filepath.Join(w.dir, flags), 0o700); !errors.Is(err, os.ErrPermission) {
				t.Fatalf("setup: the state directory can be written: %v", err)
			}
		}

		if err := w.snooze(); err == nil {
			t.Error("Snooze = nil, want the write's failure")
		}

		if err := os.Chmod(w.dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if w.hydrating() {
			t.Error("its hydrating flag is up, want it lowered: the session runs on")
		}
		w.assertAwake()
	})

	t.Run("the flag itself never raised, its mark comes off", func(t *testing.T) {
		w := newWorld(t)
		w.underOlderSaver()
		flags := filepath.Join(w.dir, state.Hydrating.String())
		if err := os.Mkdir(flags, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(flags, 0o700) })

		if err := w.snooze(); !errors.Is(err, os.ErrPermission) {
			t.Errorf("Snooze = %v, want the flag's failure", err)
		}

		w.assertAwake()
	})

	t.Run("its kill never landing, it comes down with the mark, and the session is saved again", func(t *testing.T) {
		w := newWorld(t)
		older := w.underOlderSaver()
		w.points.kill = func(context.Context, string) error { return errUnanswered }
		for range 2 { // the second finds the first's flag up, and leaves it known for a snooze's
			if err := w.snooze(); !errors.Is(err, snooze.ErrUnconfirmed) {
				t.Errorf("Snooze = %v, want ErrUnconfirmed", err)
			}
		}
		older.pollFor(time.Minute)
		if e, _ := w.entry(); !w.hydrating() || !e.LeftAsleep() {
			t.Fatalf("flagged = %v, entry = %+v; want both while the kill may land under the older saver", w.hydrating(), e)
		}

		w.lapse()
		w.fake.SetHistory(work, []byte("later"))
		w.pollFor(2 * time.Minute)

		if w.hydrating() {
			t.Error("its hydrating flag is up, want it lowered")
		}
		w.assertAwake()
		if got := w.transcript(); got != "later" {
			t.Errorf("transcript = %q, want it saved again", got)
		}
		w.assertClosed()
	})

	t.Run("one a restore raised is never lowered", func(t *testing.T) {
		w := newWorld(t)
		w.underOlderSaver()
		if err := state.Hydrating.Set(w.dir, work); err != nil {
			t.Fatal(err)
		}
		w.points.kill = func(context.Context, string) error { return errUnanswered }
		if err := w.snooze(); !errors.Is(err, snooze.ErrUnconfirmed) {
			t.Errorf("Snooze = %v, want ErrUnconfirmed", err)
		}

		w.lapse()
		w.pollFor(2 * time.Minute)

		if e, _ := w.entry(); !w.hydrating() || !e.Owed || e.LeftAsleep() {
			t.Errorf("flagged = %v, entry = %+v; want its restore unfinished as it was, its saved transcript kept", w.hydrating(), e)
		}
	})
}

// zmx closes a session's socket a moment before the session goes, and turns
// away or cuts off whoever asks between the two.
func TestSnooze_AsksASessionThatIsGoingAgain(t *testing.T) {
	// going has the session answer nothing from the step it is ended at, and go
	// once it has been asked again reads times.
	going := func(w *world, from step, silence func(name string), reads int) {
		w.at(from, func() {
			silence(work)
			w.points.on[onceReadAgain] = func() {
				if reads--; reads == 0 {
					w.fake.Remove(work)
				}
			}
		})
	}
	for how, silence := range map[string]func(w *world) func(string){
		"turning its kill away":  func(w *world) func(string) { return w.fake.TurnAway },
		"cutting its kill short": func(w *world) func(string) { return w.fake.StopAnswering },
	} {
		t.Run(how+", one gone by then is asleep, no failure", func(t *testing.T) {
			w := newWorld(t)
			going(w, asKilling, silence(w), 3)

			w.mustSnooze()

			w.assertAsleep(last)
			if w.flagged() {
				t.Error("its snoozing flag is up, want it lowered")
			}
		})
	}

	t.Run("one that never answers is asked for no longer than the wait", func(t *testing.T) {
		w := newWorld(t)
		going(w, asKilling, w.fake.TurnAway, -1)
		start := time.Now()

		if err := w.snooze(); !errors.Is(err, snooze.ErrUntold) {
			t.Errorf("Snooze = %v, want ErrUntold", err)
		}
		if took := time.Since(start); took < snooze.AnswerWait || took > 2*snooze.AnswerWait {
			t.Errorf("took %s, want about %s", took, snooze.AnswerWait)
		}
	})

	t.Run("one a kill took, its entry with it, is told as killed", func(t *testing.T) {
		w := newWorld(t)
		going(w, asFindingWorkDir, func(name string) {
			w.fake.TurnAway(name)
			w.update(func(idx *sessionindex.Index) { idx.Remove(name) })
		}, 3)

		if err := w.snooze(); !errors.Is(err, snooze.ErrKilled) {
			t.Errorf("Snooze = %v, want ErrKilled", err)
		}
	})
}
