package cmd

import (
	"os"
	"testing"
	"testing/synctest"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/attachkeys"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/commitlock"
	"github.com/leeovery/portal/internal/harnesstest"
	"github.com/leeovery/portal/internal/runner"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/tui"
)

// restarted is a restart of the machine at testBoot, whose bootstrap marked
// what it stopped a minute on.
var restarted = sessionindex.Stop{At: testBoot, Restarted: true, To: testBoot.Add(time.Minute + time.Millisecond)}

func recordStop(t *testing.T, dir string, stop sessionindex.Stop) {
	t.Helper()
	if _, err := sessionindex.Update(dir, "internal", func(idx *sessionindex.Index) error { idx.RecordStop(stop); return nil }); err != nil {
		t.Fatalf("record the stop: %v", err)
	}
}

func lastStop(t *testing.T, dir string) sessionindex.Stop {
	t.Helper()
	idx, err := sessionindex.Read(dir)
	if err != nil {
		t.Fatalf("read the index: %v", err)
	}
	return idx.Stop()
}

func TestPickerRowsSayWhenTheirSessionsWentToSleep(t *testing.T) {
	asleep := func(name string, by sessionindex.AsleepBy, at time.Time) sessionindex.Entry {
		made := testBoot.Add(-time.Hour)
		return sessionindex.Entry{Name: name, CreatedAt: made, PID: 7, Owed: true, Asleep: sessionindex.Asleep{At: at, By: by, CreatedAt: made, PID: 7}}
	}
	entries := []sessionindex.Entry{
		asleep("ran", sessionindex.AsleepByStop, restarted.To),
		asleep("snoozed-before", sessionindex.AsleepBySnooze, testBoot.Add(-time.Minute)),
		asleep("snoozed-since", sessionindex.AsleepBySnooze, restarted.To.Add(time.Hour)),
		asleep("crashed-since", sessionindex.AsleepByStop, restarted.To.Add(time.Hour)),
		{Name: "older-build", CreatedAt: testBoot.Add(-time.Hour), PID: 7, Owed: true},
		{Name: "opened-since", CreatedAt: restarted.To.Truncate(time.Second), PID: 9, Owed: true},
	}
	slept := func(t *testing.T) map[string]tui.Slept {
		t.Helper()
		rows, err := pickerLister{ctx: t.Context(), b: backendtest.New()}.ListSessions()
		if err != nil || len(rows) != len(entries) {
			t.Fatalf("ListSessions = %+v, %v; want %d rows", rows, err, len(entries))
		}
		at := map[string]tui.Slept{}
		for _, row := range rows {
			at[row.Name] = row.Slept
		}
		return at
	}
	dir := seedIndex(t, entries...)

	for name, got := range slept(t) {
		if got != tui.SleptSince {
			t.Errorf("with no stop recorded, %s slept %v, want no more than asleep", name, got)
		}
	}

	recordStop(t, dir, restarted)
	got := slept(t)
	for name, want := range map[string]tui.Slept{
		"ran": tui.SleptAtStop, "snoozed-before": tui.SleptBefore, "older-build": tui.SleptBefore,
		"snoozed-since": tui.SleptSince, "crashed-since": tui.SleptSince, "opened-since": tui.SleptSince,
	} {
		if got[name] != want {
			t.Errorf("%s slept %v, want %v", name, got[name], want)
		}
	}
}

func TestPickerStops(t *testing.T) {
	dir := seedIndex(t, sessionindex.Entry{Name: "dock", CreatedAt: testBoot, PID: 7})
	if got := (&pickerStops{}).LastStop(); got != (tui.Stop{}) {
		t.Errorf("with none recorded, LastStop = %+v, want none", got)
	}
	recordStop(t, dir, restarted)

	for _, untold := range []bool{true, false} {
		stops := &pickerStops{}
		got := stops.LastStop()
		if !got.At.Equal(testBoot) || !got.Restarted || got.Untold != untold {
			t.Errorf("LastStop = %+v, want a restart at %v, untold %v", got, testBoot, untold)
		}
		stops.TellStop()
		stops.finish(time.Now())
	}
}

// The wait is from when the picker closed, so what is waited for first takes no longer
// for one that is never kept.
func TestPickerStops_AreWaitedForASecondFromWhenThePickerClosed(t *testing.T) {
	for since, want := range map[time.Duration]time.Duration{0: time.Second, 400 * time.Millisecond: 600 * time.Millisecond, 6 * time.Second: 0} {
		synctest.Test(t, func(t *testing.T) {
			stops, began := &pickerStops{telling: []chan struct{}{make(chan struct{})}}, time.Now()
			stops.finish(began.Add(-since))
			if waited := time.Since(began); waited != want {
				t.Errorf("%v after it closed, waited %v more, want %v", since, waited, want)
			}
		})
	}
}

// A picker can close the moment its band is dismissed, none of what its update
// asked for begun.
func TestPicker_KeepsWhatWasDismissedAsItCloses(t *testing.T) {
	stage := func(t *testing.T) (dir string, dismiss func() error) {
		t.Helper()
		fake := backendtest.New()
		withBackendDeps(t, BackendDeps{Backend: fake})
		withBootstrapDeps(t, BootstrapDeps{})
		stageRealPickers(t, fake)
		dir = seedIndex(t, sessionindex.Entry{
			Name: "dock", CreatedAt: testBoot.Add(-time.Hour), PID: 7, Owed: true,
			Asleep: sessionindex.Asleep{At: restarted.To, By: sessionindex.AsleepByStop, CreatedAt: testBoot.Add(-time.Hour), PID: 7},
		})
		recordStop(t, dir, restarted)
		picker := &playedPicker{said: make(chan tea.Msg, 64)}
		withFuncSeam(t, &runProgramFunc, func(m tui.Model, _ <-chan struct{}) (tea.Model, error) {
			picker.model, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
			picker.run(m.Init())
			picker.awaitFrame(t, "This Mac restarted")
			closed, _ := picker.model.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
			return closed, nil
		})
		return dir, func() error { _, _, err := runRootCmd(t, "open"); return err }
	}

	t.Run("written by the time it has", func(t *testing.T) {
		dir, dismiss := stage(t)
		if err := dismiss(); err != nil {
			t.Fatalf("open: %v", err)
		}
		if !lastStop(t, dir).Told {
			t.Error("the stop is untold, want the dismissal kept")
		}
	})

	t.Run("but not waited for without end", func(t *testing.T) {
		dir, dismiss := stage(t)
		lock := commitlock.HoldForTest(t, dir)
		began := time.Now()
		if err := dismiss(); err != nil {
			t.Fatalf("open: %v", err)
		}
		if took := time.Since(began); took > 4*time.Second {
			t.Errorf("the picker took %v to close with the index's lock held, want it to give up sooner", took)
		}
		// The write outlives the picker here, as it wouldn't its process.
		_ = lock.Close()
		if !harnesstest.PollUntil(t, 5*time.Second, 10*time.Millisecond, func() bool { return lastStop(t, dir).Told }) {
			t.Error("the stop is untold with the lock free again")
		}
	})
}

// One told of costs an open no write and no wait on the index's lock.
func TestTellStop_WritesOnce(t *testing.T) {
	dir := seedIndex(t, sessionindex.Entry{Name: "dock", CreatedAt: testBoot, PID: 7})
	recordStop(t, dir, restarted)
	written := func() time.Time {
		t.Helper()
		info, err := os.Stat(sessionindex.Path(dir))
		if err != nil {
			t.Fatal(err)
		}
		return info.ModTime()
	}
	if err := tellStop(dir, "tui"); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(sessionindex.Path(dir), before, before); err != nil {
		t.Fatal(err)
	}
	if err := tellStop(dir, "tui"); err != nil {
		t.Fatal(err)
	}
	if got := written(); !got.Equal(before) {
		t.Errorf("the index was written at %v, want it left as it was", got)
	}
}

// The first session opened after the sessions stopped is all the telling
// anybody needs, however it was opened.
func TestOpeningASessionTellsOfTheStop(t *testing.T) {
	const name = "api-x7Kd9a"
	stage := func(t *testing.T, sessions ...string) (*backendtest.Fake, *attachRecorder, string) {
		fake, rec := stageAttach(t, sessions...)
		dir := seedIndex(t, sessionindex.Entry{Name: name, CreatedAt: joinCreated, PID: 7})
		recordStop(t, dir, restarted)
		return fake, rec, dir
	}

	t.Run("by the runner", func(t *testing.T) {
		_, rec, dir := stage(t, name)
		rec.answer(runResult{out: runner.Outcome{Action: attachkeys.DetachToShell}})
		if err := openSession(contextCommand(), name); err != nil {
			t.Fatal(err)
		}
		if !lastStop(t, dir).Told {
			t.Error("the stop is untold, want it told of by the open")
		}
	})

	t.Run("by an exec", func(t *testing.T) {
		_, rec, dir := stage(t, name)
		rec.answer(runResult{err: runner.ErrNoTerminal})
		if err := openSession(contextCommand(), name); err != nil {
			t.Fatal(err)
		}
		if !lastStop(t, dir).Told {
			t.Error("the stop is untold, want it told of by the open")
		}
	})

	t.Run("not by one that never began", func(t *testing.T) {
		_, rec, dir := stage(t, name)
		rec.answer(runResult{err: os.ErrPermission})
		if err := openSession(contextCommand(), name); err == nil {
			t.Fatal("openSession = nil, want the attach's failure")
		}
		if lastStop(t, dir).Told {
			t.Error("the stop is told of, though nothing was opened")
		}
	})

	t.Run("nor by one of Portal's own", func(t *testing.T) {
		_, _, dir := stage(t)
		openedSince("_portal-saver")
		if lastStop(t, dir).Told {
			t.Error("the stop is told of, though nothing was opened")
		}
	})
}
