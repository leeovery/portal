package saver_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/fileutil"
	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/saver"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
)

// stageCaptured holds api answering with screen as its history, and polls
// once, so its scrollback is written and named.
func stageCaptured(w *world, screen string) backend.Session {
	w.t.Helper()
	api := w.live("api", 1)
	w.fake.SetHistory("api", []byte(screen))
	w.poll()
	return api
}

func TestPoll_CapturesScrollback(t *testing.T) {
	t.Run("a session's history is written to its creation's file, which its entry then names", func(t *testing.T) {
		w := newWorld(t)
		api := stageCaptured(w, "the screen")

		file := scrollbackFile(t, api)
		if got, ok := w.read(file); !ok || got != "the screen" {
			t.Errorf("scrollback = %q, %v; want the history", got, ok)
		}
		if got, _ := w.entry("api"); got.ScrollbackFile != file {
			t.Errorf("ScrollbackFile = %q, want %q", got.ScrollbackFile, file)
		}
		info, err := os.Stat(state.ScrollbackDir(w.dir))
		if err != nil || info.Mode().Perm() != 0o700 {
			t.Errorf("scrollback dir = %v, %v; want it made 0700", info, err)
		}
		if calls := w.fake.CallsTo(backendtest.OpHistory); len(calls) != 1 || calls[0].Rows != 0 {
			t.Errorf("History asked %+v, want it asked once for all the scrollback", calls)
		}
	})

	t.Run("a directory sync failing once the file landed is a warning, the file named all the same", func(t *testing.T) {
		w := newWorld(t)
		fileutil.FailDirSyncForTest(t, syscall.EIO)
		sink := logtest.Install(t)

		api := stageCaptured(w, "the screen")

		rec := sink.Records().Matching("capture", "unsynced").AtExactLevel(slog.LevelWarn).Only(t, "the scrollback's unsynced write")
		logtest.AssertWriteFailure(t, rec, "write-failed-fsync", fileutil.ErrWriteFsync)
		if got, _ := w.entry("api"); got.ScrollbackFile != scrollbackFile(t, api) {
			t.Errorf("ScrollbackFile = %q, want the file that landed named", got.ScrollbackFile)
		}
	})

	t.Run("a creation's history is asked for at most once a minute", func(t *testing.T) {
		w := newWorld(t)
		api := stageCaptured(w, "first")
		w.fake.SetHistory("api", []byte("second"))

		mark := w.mark()
		w.after(59 * time.Second)
		if calls := w.calls(backendtest.OpHistory, mark); len(calls) != 0 {
			t.Errorf("History asked %+v within a minute, want nothing", calls)
		}

		w.after(time.Second)
		if got, _ := w.read(scrollbackFile(t, api)); got != "second" {
			t.Errorf("scrollback a minute on = %q, want the second history", got)
		}
	})

	t.Run("a history unchanged since the index named it is not written again", func(t *testing.T) {
		w := newWorld(t)
		api := stageCaptured(w, "same")
		file := scrollbackFile(t, api)
		w.write(file, "marker")

		mark := w.mark()
		w.after(time.Minute)

		if calls := w.calls(backendtest.OpHistory, mark); len(calls) != 1 {
			t.Errorf("History asked %d times, want once", len(calls))
		}
		if got, _ := w.read(file); got != "marker" {
			t.Errorf("scrollback = %q, want it not rewritten", got)
		}
	})

	t.Run("a fresh saver writes each session's history once", func(t *testing.T) {
		w := newWorld(t)
		api := stageCaptured(w, "same")
		file := scrollbackFile(t, api)
		w.write(file, "marker")

		w.restart()
		w.after(time.Second)

		if got, _ := w.read(file); got != "same" {
			t.Errorf("scrollback = %q, want the history written again", got)
		}
	})

	t.Run("a new creation of the name is asked for at once", func(t *testing.T) {
		w := newWorld(t)
		stageCaptured(w, "first creation")
		later := w.live("api", 2)
		w.fake.SetHistory("api", []byte("later creation"))

		w.after(5 * time.Second)

		if got, _ := w.read(scrollbackFile(t, later)); got != "later creation" {
			t.Errorf("the later creation's scrollback = %q, want its history", got)
		}
	})

	for _, flag := range []state.SessionFlag{state.Hydrating, state.ResumePending} {
		t.Run("a session flagged "+string(flag)+" is not captured until the poll after the one that finds the flag gone", func(t *testing.T) {
			w := newWorld(t)
			api := w.live("api", 1)
			w.fake.SetHistory("api", []byte(panel))
			w.raise(flag, "api")

			w.poll()
			if calls := w.fake.CallsTo(backendtest.OpHistory); len(calls) != 0 {
				t.Errorf("History asked %+v of a flagged session, want nothing", calls)
			}
			if got, _ := w.entry("api"); got.ScrollbackFile != "" {
				t.Errorf("ScrollbackFile = %q, want none", got.ScrollbackFile)
			}

			// The flag goes with the panel still on the screen.
			w.lower(flag, "api")
			mark := w.mark()
			w.after(5 * time.Second)
			if calls := w.calls(backendtest.OpHistory, mark); len(calls) != 0 {
				t.Errorf("History asked %+v by the first poll to find the flag gone, want nothing", calls)
			}
			assertSaved(w, api, "", "")
			if _, ok := w.read(screenFile(t, api)); ok {
				t.Error("the panel was written, want nothing")
			}

			w.fake.SetHistory("api", []byte("the session's own"))
			w.after(5 * time.Second)
			assertSaved(w, api, "the session's own", "")
		})
	}

	for _, tc := range []struct {
		name  string
		fail  func(w *world)
		level slog.Level
		msg   string
	}{
		{"a session with no screen to give", func(*world) {}, slog.LevelDebug, "capture skipped"},
		{"a session not answering in time", failHistory(fmt.Errorf("history: %w", backend.ErrTimeout)), slog.LevelDebug, "capture skipped"},
		{"a session gone since the listing", failHistory(fmt.Errorf("history: %w", backend.ErrNoSuchSession)), slog.LevelDebug, "capture skipped"},
		{"any other failure", failHistory(errors.New("socket closed")), slog.LevelWarn, "capture failed"},
	} {
		t.Run(tc.name+" is skipped this round, its entry naming nothing", func(t *testing.T) {
			w := newWorld(t)
			w.live("api", 1)
			tc.fail(w)
			sink := logtest.Install(t)

			w.poll()

			if got, ok := w.entry("api"); !ok || got.ScrollbackFile != "" {
				t.Errorf("api = %+v, %v; want it claimed, naming no scrollback", got, ok)
			}
			rec := sink.Records().Matching("capture", tc.msg).Only(t, "the skip")
			if rec.Level != tc.level || rec.AttrString(t, "session") != "api" {
				t.Errorf("record = %+v, want %v naming api", rec, tc.level)
			}
		})
	}

	t.Run("a history too large to read is warned of once for each session in the saver's run, the saved transcript kept", func(t *testing.T) {
		w := newWorld(t)
		api := stageCaptured(w, "the screen")
		w.live("web", 2)
		tooLarge := fmt.Errorf("a 70000000-byte history: %w", backend.ErrHistoryTooLarge)
		w.fake.Fail(backendtest.OpHistory, tooLarge)
		sink := logtest.Install(t)

		w.after(time.Minute)
		warned := sink.Records().Matching("capture", "capture too large").AtExactLevel(slog.LevelWarn)
		var sessions []string
		for _, rec := range warned {
			sessions = append(sessions, rec.AttrString(t, "session"))
			if got := rec.ErrorAttr(t, "error"); !errors.Is(got, backend.ErrHistoryTooLarge) || !strings.Contains(got.Error(), "70000000") {
				t.Errorf("capture too large error = %v, want the history's size", got)
			}
		}
		slices.Sort(sessions)
		if !slices.Equal(sessions, []string{"api", "web"}) {
			t.Errorf("warned of %v, want api and web once each", sessions)
		}
		if got, ok := w.read(scrollbackFile(t, api)); !ok || got != "the screen" {
			t.Errorf("scrollback = %q, %v; want the saved transcript kept", got, ok)
		}
		if got, _ := w.entry("api"); got.ScrollbackFile != scrollbackFile(t, api) {
			t.Errorf("ScrollbackFile = %q, want the saved transcript still named", got.ScrollbackFile)
		}

		mark := len(sink.Records())
		w.after(time.Minute)
		later := sink.Records()[mark:]
		if again := later.Matching("capture", "capture too large"); len(again) != 0 {
			t.Errorf("warned again within the run: %+v", again)
		}
		if skips := later.Matching("capture", "capture skipped").AtExactLevel(slog.LevelDebug); len(skips) != 2 {
			t.Errorf("skips logged %+v, want one at DEBUG for each session", skips)
		}

		w.restart()
		mark = len(sink.Records())
		w.after(time.Minute)
		if anew := sink.Records()[mark:].Matching("capture", "capture too large").AtExactLevel(slog.LevelWarn); len(anew) != 2 {
			t.Errorf("a new run warned %d times, want once for each session again", len(anew))
		}
	})

	t.Run("a history the session didn't give is asked for again a minute on, not at the next poll", func(t *testing.T) {
		w := newWorld(t)
		api := w.live("api", 1)
		w.poll()
		w.fake.SetHistory("api", []byte("the screen"))

		w.after(59 * time.Second)
		if _, ok := w.read(scrollbackFile(t, api)); ok {
			t.Fatal("the history was asked for again within a minute")
		}

		w.after(time.Second)
		if got, _ := w.read(scrollbackFile(t, api)); got != "the screen" {
			t.Errorf("scrollback a minute on = %q, want the history", got)
		}
	})

	t.Run("a file that can't be written is never named; the index names only a file that has landed", func(t *testing.T) {
		w := newWorld(t)
		api := w.live("api", 1)
		w.fake.SetHistory("api", []byte("the screen"))
		w.write("scrollback", "a file where the directory goes")
		sink := logtest.Install(t)

		w.poll()

		if got, _ := w.entry("api"); got.ScrollbackFile != "" {
			t.Errorf("ScrollbackFile = %q, want none named for a file that never landed", got.ScrollbackFile)
		}
		rec := sink.Records().Matching("capture", "write failed").AtExactLevel(slog.LevelWarn).Only(t, "the write's failure")
		logtest.AssertWriteFailure(t, rec, "write-failed-temp-create", fileutil.ErrWriteTempCreate)

		if err := os.Remove(filepath.Join(w.dir, "scrollback")); err != nil {
			t.Fatal(err)
		}
		w.after(time.Minute)
		if got, _ := w.read(scrollbackFile(t, api)); got != "the screen" {
			t.Errorf("scrollback once it can be written = %q, want the history", got)
		}
	})
}

// inVim is a history as zmx gives it for a session in vim: led by the modes
// vim set, the alternate screen among them, then that screen alone.
const inVim = "\x1b[?1h\x1b[?66h\x1b[?1049halt line\r\n\x1b[0m\x1b[38;5;12m~\x1b[0m\x1b[2;1H\x1b[0m"

// panel is a history as zmx gives it for a session on its resume panel.
const panel = "\x1b[?1049h\x1b[?25lresume panel\x1b[1;1H\x1b[0m"

// undrawn is a history as zmx gives it for a session whose program has yet to
// draw anything.
const undrawn = "\x1b[1;1H\x1b[0m\x1b]7;file://example-host/srv/api\x1b\\"

// stageInVim is stageCaptured's api on its main screen, then in vim a minute
// later, so its entry names a transcript and a screen.
func stageInVim(w *world) backend.Session {
	w.t.Helper()
	api := stageCaptured(w, "the main screen")
	w.fake.SetHistory("api", []byte(inVim))
	w.after(time.Minute)
	assertSaved(w, api, "the main screen", inVim)
	return api
}

// assertSaved fails unless s's entry names its creation's transcript, holding
// transcript, and its screen, holding screen: none of either when it is empty.
func assertSaved(w *world, s backend.Session, transcript, screen string) {
	w.t.Helper()
	e, _ := w.entry(s.Name)
	for _, saved := range []struct{ what, named, file, want string }{
		{"scrollback", e.ScrollbackFile, scrollbackFile(w.t, s), transcript},
		{"screen", e.ScreenFile, screenFile(w.t, s), screen},
	} {
		if saved.want == "" {
			if saved.named != "" {
				w.t.Errorf("%s names the %s %q, want none", s.Name, saved.what, saved.named)
			}
			continue
		}
		if saved.named != saved.file {
			w.t.Errorf("%s names the %s %q, want %q", s.Name, saved.what, saved.named, saved.file)
		}
		if got, _ := w.read(saved.file); got != saved.want {
			w.t.Errorf("%s's %s = %q, want %q", s.Name, saved.what, got, saved.want)
		}
	}
}

func TestPoll_SavesTheAlternateScreenApart(t *testing.T) {
	t.Run("it goes to the creation's screen file, 0600, the transcript untouched", func(t *testing.T) {
		w := newWorld(t)
		api := stageCaptured(w, "the main screen")
		w.fake.SetHistory("api", []byte(inVim))

		got := w.after(time.Minute)

		assertSaved(w, api, "the main screen", inVim)
		if got.Captured != 1 {
			t.Errorf("Captured = %d, want the screen", got.Captured)
		}
		if info, err := os.Stat(w.path(screenFile(t, api))); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("screen file = %v, %v; want it 0600", info, err)
		}
	})

	t.Run("a session never seen on its main screen names a screen and no scrollback", func(t *testing.T) {
		w := newWorld(t)

		api := stageCaptured(w, inVim)

		assertSaved(w, api, "", inVim)
	})

	t.Run("it is asked for once a minute, by the one History, and written only when changed", func(t *testing.T) {
		w := newWorld(t)
		api := stageInVim(w)
		w.write(screenFile(t, api), "marker")

		mark := w.mark()
		w.after(59 * time.Second)
		if calls := w.calls(backendtest.OpHistory, mark); len(calls) != 0 {
			t.Errorf("History asked %+v within a minute, want nothing", calls)
		}
		if got := w.after(time.Second); got.Captured != 0 {
			t.Errorf("Captured = %d, want none for a screen unchanged", got.Captured)
		}
		if calls := w.calls(backendtest.OpHistory, mark); len(calls) != 1 {
			t.Errorf("History asked %d times a minute on, want once", len(calls))
		}
		assertSaved(w, api, "the main screen", "marker")

		w.fake.SetHistory("api", []byte(inVim+"later"))
		w.after(time.Minute)
		assertSaved(w, api, "the main screen", inVim+"later")
	})

	t.Run("a flag raised since the capture leaves it unnamed, and removed", func(t *testing.T) {
		w := newWorld(t)
		api := w.live("api", 1)
		w.fake.SetHistory("api", []byte(inVim))
		w.race.afterHistory = func(string) { w.raise(state.ResumePending, "api") }

		w.poll()

		assertSaved(w, api, "", "")
		if _, ok := w.read(screenFile(t, api)); ok {
			t.Error("the screen no entry names is kept, want it removed")
		}
	})

	t.Run("a creation changed since the capture leaves it unnamed", func(t *testing.T) {
		w := newWorld(t)
		stageCaptured(w, "first")
		w.fake.SetHistory("api", []byte(inVim))
		var minted backend.Session
		w.race.afterHistory = func(string) {
			w.fake.Remove("api")
			minted = w.mint("api")
		}

		w.after(time.Minute)

		assertSaved(w, minted, "", "")
	})
}

// A write the index didn't name leaves the file holding what the index never
// named, so what it held before is written again, not taken as saved.
func TestPoll_WritesAgainWhatAnUnnamedWriteReplaced(t *testing.T) {
	for name, screens := range map[string][2]string{
		"a transcript": {"the main screen", "a later main screen"},
		"a screen":     {inVim, inVim + "later"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			api := stageCaptured(w, screens[0])
			index, err := os.ReadFile(sessionindex.Path(w.dir))
			if err != nil {
				t.Fatal(err)
			}
			w.fake.SetHistory("api", []byte(screens[1]))
			w.write("sessions.json", "not an index")
			w.clock.at = w.clock.at.Add(time.Minute)
			if _, err := w.saver.Poll(t.Context()); err == nil {
				t.Fatal("Poll succeeded, want the unreadable index's failure")
			}
			w.write("sessions.json", string(index))
			w.fake.SetHistory("api", []byte(screens[0]))

			w.after(time.Minute)

			if screens[0] == inVim {
				assertSaved(w, api, "", screens[0])
			} else {
				assertSaved(w, api, screens[0], "")
			}
		})
	}
}

// api is saved before this boot in a full-screen program, then restored: its
// entry keeps the earlier creation's screen until the live one gives its own.
func TestPoll_KeepsTheSavedScreenAcrossARestore(t *testing.T) {
	restored := func(t *testing.T) (w *world, saved sessionindex.Entry, api backend.Session) {
		w = newWorld(t)
		saved = labelled(w.beforeBoot(), 1717)
		w.seed(saved)
		w.write(saved.ScrollbackFile, "the main screen")
		w.write(saved.ScreenFile, inVim)
		api = w.live("api", 1)
		w.fake.SetHistory("api", []byte(panel))
		w.raise(state.ResumePending, "api")

		w.poll()
		w.after(time.Minute)

		got, _ := w.entry("api")
		if !got.CreatedAt.Equal(api.Created) || got.ScreenFile != saved.ScreenFile || got.ScrollbackFile != saved.ScrollbackFile {
			t.Fatalf("api = %+v, want the live creation adopted, naming what was saved", got)
		}
		if screen, _ := w.read(saved.ScreenFile); screen != inVim {
			t.Fatalf("the saved screen = %q while the session waits, want it kept", screen)
		}
		w.lower(state.ResumePending, "api")
		w.after(5 * time.Second)
		return w, saved, api
	}
	assertGone := func(t *testing.T, w *world, file string) {
		t.Helper()
		w.after(time.Minute)
		if _, ok := w.read(file); ok {
			t.Error("the earlier creation's screen, which no entry names, is kept, want it removed")
		}
	}

	t.Run("the live creation's first screen takes its place", func(t *testing.T) {
		w, saved, api := restored(t)
		w.fake.SetHistory("api", []byte(inVim+"since"))

		w.after(5 * time.Second)

		if got, _ := w.entry("api"); got.ScreenFile != screenFile(t, api) || got.ScrollbackFile != saved.ScrollbackFile {
			t.Errorf("api = %+v, want its own screen named beside the saved transcript", got)
		}
		if screen, _ := w.read(screenFile(t, api)); screen != inVim+"since" {
			t.Errorf("screen = %q, want the live creation's", screen)
		}
		assertGone(t, w, saved.ScreenFile)
	})

	t.Run("its main screen clears it", func(t *testing.T) {
		w, saved, api := restored(t)
		w.fake.SetHistory("api", []byte("a shell"))

		w.after(5 * time.Second)

		assertSaved(w, api, "a shell", "")
		assertGone(t, w, saved.ScreenFile)
	})
}

func TestPoll_ClearsTheScreenOfASessionBackOnItsMainScreen(t *testing.T) {
	for name, main := range map[string]string{
		"its history unchanged since it was saved, and so not written again": "the main screen",
		"its history changed": "back on the main screen",
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			api := stageInVim(w)
			w.fake.SetHistory("api", []byte(main))

			w.after(time.Minute)

			assertSaved(w, api, main, "")
			if _, ok := w.read(screenFile(t, api)); ok {
				t.Error("the screen no entry names is kept, want it removed")
			}
		})
	}

	t.Run("a transcript already saved is not written again", func(t *testing.T) {
		w := newWorld(t)
		api := stageInVim(w)
		w.write(scrollbackFile(t, api), "marker")
		w.fake.SetHistory("api", []byte("the main screen"))

		if got := w.after(time.Minute); got.Captured != 0 {
			t.Errorf("Captured = %d, want none", got.Captured)
		}

		assertSaved(w, api, "marker", "")
	})

	t.Run("the same screen is saved again once the program is back", func(t *testing.T) {
		w := newWorld(t)
		api := stageInVim(w)
		w.fake.SetHistory("api", []byte("the main screen"))
		w.after(time.Minute)
		w.fake.SetHistory("api", []byte(inVim))

		w.after(time.Minute)

		assertSaved(w, api, "the main screen", inVim)
	})

	t.Run("a session flagged since the capture keeps its screen", func(t *testing.T) {
		w := newWorld(t)
		api := stageInVim(w)
		w.fake.SetHistory("api", []byte("the main screen"))
		w.race.afterHistory = func(string) { w.raise(state.ResumePending, "api") }

		w.after(time.Minute)

		assertSaved(w, api, "the main screen", inVim)
	})

	t.Run("a capture that fails changes neither", func(t *testing.T) {
		w := newWorld(t)
		api := stageInVim(w)
		w.fake.Fail(backendtest.OpHistory, errors.New("socket closed"))

		w.after(time.Minute)

		assertSaved(w, api, "the main screen", inVim)
	})
}

func TestPoll_SavesNoBlankCapture(t *testing.T) {
	for name, blank := range map[string]string{
		"a blank main screen":      undrawn,
		"a blank alternate screen": "\x1b[?1049h" + undrawn,
	} {
		t.Run(name+" is skipped at DEBUG, saving nothing", func(t *testing.T) {
			w := newWorld(t)
			sink := logtest.Install(t)

			api := stageCaptured(w, blank)

			assertSaved(w, api, "", "")
			rec := sink.Records().Matching("capture", "capture skipped").AtExactLevel(slog.LevelDebug).Only(t, "the blank screen's skip")
			if err := rec.AttrString(t, "error"); !strings.Contains(err, "blank") {
				t.Errorf("capture skipped error = %q, want it saying the screen is blank", err)
			}
		})

		t.Run(name+" replaces neither the transcript nor the screen saved, nor clears the screen", func(t *testing.T) {
			w := newWorld(t)
			api := stageInVim(w)
			w.fake.SetHistory("api", []byte(blank))

			w.after(time.Minute)

			assertSaved(w, api, "the main screen", inVim)
		})
	}
}

func TestPoll_StartsNoCaptureOnceItsBudgetIsSpent(t *testing.T) {
	t.Run("it starts no History 3 s into a poll's captures, so a session it doesn't reach is saved at a later poll", func(t *testing.T) {
		w := newWorld(t)
		var sessions []backend.Session
		for i := range 5 {
			name := fmt.Sprintf("s%d", i)
			sessions = append(sessions, w.live(name, i))
			w.fake.SetHistory(name, []byte(name+"'s screen"))
		}
		w.race.onHistory = func(context.Context, string) { w.clock.at = w.clock.at.Add(1200 * time.Millisecond) }

		mark := w.mark()
		w.poll()
		if got := historyAsked(w, mark); !slices.Equal(got, []string{"s0", "s1", "s2"}) {
			t.Errorf("History asked %v, want those started 0, 1.2 and 2.4 s in, and none 3.6 s in", got)
		}

		mark = w.mark()
		w.after(5 * time.Second)
		if got := historyAsked(w, mark); !slices.Equal(got, []string{"s3", "s4"}) {
			t.Errorf("History asked %v at the next poll, want those the budget didn't reach", got)
		}
		for _, s := range sessions {
			if got, _ := w.entry(s.Name); got.ScrollbackFile != scrollbackFile(t, s) {
				t.Errorf("%s's ScrollbackFile = %q, want every session's capture named", s.Name, got.ScrollbackFile)
			}
		}
	})

	t.Run("a slow listing takes nothing from the captures' budget", func(t *testing.T) {
		w := newWorld(t)
		api := w.live("api", 1)
		w.fake.SetHistory("api", []byte("api's screen"))
		w.race.afterList = func() { w.clock.at = w.clock.at.Add(5 * time.Second) }

		w.poll()

		if got, _ := w.entry("api"); got.ScrollbackFile != scrollbackFile(t, api) {
			t.Errorf("api's ScrollbackFile = %q, want it captured after a 5 s listing", got.ScrollbackFile)
		}
	})

	t.Run("a History running past the budget is never cut short: its capture is named, and the sessions after it are asked at the next poll", func(t *testing.T) {
		w := newWorld(t)
		slow, next := w.live("api", 1), w.live("web", 2)
		w.fake.SetHistory("api", []byte("api's screen"))
		w.fake.SetHistory("web", []byte("web's screen"))
		w.race.onHistory = func(ctx context.Context, name string) {
			if _, ok := ctx.Deadline(); ok {
				t.Errorf("%s's History ran to a deadline, want only the backend's own ceiling", name)
			}
			if name == "api" {
				w.clock.at = w.clock.at.Add(5 * time.Second)
			}
		}

		mark := w.mark()
		w.poll()
		if got := historyAsked(w, mark); !slices.Equal(got, []string{"api"}) {
			t.Errorf("History asked %v, want api alone, 5 s of the 3 s budget", got)
		}
		if got, _ := w.read(scrollbackFile(t, slow)); got != "api's screen" {
			t.Errorf("api's scrollback = %q, want its history", got)
		}
		if got, _ := w.entry("api"); got.ScrollbackFile != scrollbackFile(t, slow) {
			t.Errorf("api's ScrollbackFile = %q, want its capture named", got.ScrollbackFile)
		}

		mark = w.mark()
		w.after(time.Second)
		if got := historyAsked(w, mark); !slices.Equal(got, []string{"web"}) {
			t.Errorf("History asked %v at the next poll, want web alone", got)
		}
		if got, _ := w.entry("web"); got.ScrollbackFile != scrollbackFile(t, next) {
			t.Errorf("web's ScrollbackFile = %q, want its capture named", got.ScrollbackFile)
		}
	})

	t.Run("a History timing out on its own ceiling ends the poll's captures, the sessions after it asked at the next poll", func(t *testing.T) {
		w := newWorld(t)
		w.live("api", 1)
		w.live("web", 2)
		w.fake.SetHistory("api", []byte("api's screen"))
		w.fake.SetHistory("web", []byte("web's screen"))
		w.race.onHistory = func(_ context.Context, name string) {
			if name == "api" {
				w.clock.at = w.clock.at.Add(10 * time.Second)
				w.fake.Fail(backendtest.OpHistory, fmt.Errorf("history %q: no answer in 10s: %w", name, backend.ErrTimeout))
			}
		}

		mark := w.mark()
		w.poll()
		if got := historyAsked(w, mark); !slices.Equal(got, []string{"api"}) {
			t.Errorf("History asked %v, want api alone", got)
		}

		w.fake.Fail(backendtest.OpHistory, nil)
		mark = w.mark()
		w.after(time.Second)
		if got := historyAsked(w, mark); !slices.Equal(got, []string{"web"}) {
			t.Errorf("History asked %v at the next poll, want web alone, api waiting a minute", got)
		}
	})
}

// historyAsked is the name each History call the Fake has taken since mark
// asked, in order.
func historyAsked(w *world, mark int) []string {
	var names []string
	for _, c := range w.calls(backendtest.OpHistory, mark) {
		names = append(names, c.Name)
	}
	return names
}

func failHistory(err error) func(w *world) {
	return func(w *world) {
		w.fake.SetHistory("api", []byte("the screen"))
		w.fake.Fail(backendtest.OpHistory, err)
	}
}

func TestPoll_RemovesScrollbackNoEntryNames(t *testing.T) {
	t.Run("of the files no entry names, it removes at once only those of Portal's for a session the index holds", func(t *testing.T) {
		w := newWorld(t)
		api := w.live("api", 1)
		named := scrollbackFile(t, api)
		w.seed(sessionindex.Entry{Name: "api", CreatedAt: api.Created, PID: api.PID, ScrollbackFile: named, ScreenFile: screenFile(t, api)})
		w.write(named, "api's")
		w.write(screenFile(t, api), "api's")
		earlier := backend.Session{Name: "api", Created: w.beforeBoot(), PID: 4005}
		strays := []string{scrollbackFile(t, earlier), screenFile(t, earlier)}
		for _, stray := range strays {
			w.write(stray, "nobody's")
		}
		left := []string{
			"scrollback/api.bin",
			"scrollback/notes.txt",
			scrollbackFile(t, backend.Session{Name: "api", Created: w.beforeBoot(), PID: 4006}),
		}
		for _, rel := range left[:2] {
			w.write(rel, "not the saver's")
		}
		if err := os.Symlink(filepath.Join(w.dir, named), filepath.Join(w.dir, filepath.FromSlash(left[2]))); err != nil {
			t.Fatal(err)
		}
		folder := scrollbackFile(t, backend.Session{Name: "api", Created: w.beforeBoot(), PID: 4007})
		if err := os.Mkdir(filepath.Join(w.dir, filepath.FromSlash(folder)), 0o700); err != nil {
			t.Fatal(err)
		}

		w.poll()

		for _, stray := range strays {
			if _, ok := w.read(stray); ok {
				t.Errorf("%s, which no entry names, is kept, want it removed", stray)
			}
		}
		for _, rel := range append([]string{named, screenFile(t, api)}, left...) {
			if _, err := os.Lstat(filepath.Join(w.dir, filepath.FromSlash(rel))); err != nil {
				t.Errorf("%s: %v, want it left", rel, err)
			}
		}
		if _, err := os.Stat(filepath.Join(w.dir, filepath.FromSlash(folder))); err != nil {
			t.Errorf("the directory named as a creation's file: %v, want it left", err)
		}
	})

	t.Run("it removes the temp files a write left there an hour ago or more, and no other", func(t *testing.T) {
		w := newWorld(t)
		w.live("api", 1)
		var abandoned, kept []string
		for rel, age := range map[string]time.Duration{"scrollback/.atomic-123.tmp": time.Hour, "scrollback/.atomic-9.tmp": 25 * time.Hour} {
			w.write(rel, "half a transcript")
			abandoned = append(abandoned, w.age(rel, age))
		}
		for rel, age := range map[string]time.Duration{"scrollback/.atomic-456.tmp": 59 * time.Minute, "scrollback/.atomic-x.tmp": 2 * time.Hour, ".atomic-789.tmp": 2 * time.Hour} {
			w.write(rel, "not the saver's")
			kept = append(kept, w.age(rel, age))
		}
		folder := "scrollback/.atomic-5.tmp"
		if err := os.Mkdir(filepath.Join(w.dir, filepath.FromSlash(folder)), 0o700); err != nil {
			t.Fatal(err)
		}
		kept = append(kept, w.age(folder, 2*time.Hour))
		sink := logtest.Install(t)

		w.poll()

		for _, target := range abandoned {
			if _, err := os.Lstat(target); !os.IsNotExist(err) {
				t.Errorf("%s: %v, want it removed", target, err)
			}
		}
		for _, target := range kept {
			if _, err := os.Lstat(target); err != nil {
				t.Errorf("%s: %v, want it left", target, err)
			}
		}
		rec := sink.Records().Matching("capture", "cleaned").AtExactLevel(slog.LevelDebug).Only(t, "the clean, at DEBUG: the poll's summary carries the count")
		if got := rec.IntAttr(t, "reaped"); got != 2 {
			t.Errorf("the clean reaped %d, want the two abandoned temp files", got)
		}
	})

	t.Run("it removes at most once a minute", func(t *testing.T) {
		w := newWorld(t)
		stageCaptured(w, "the screen")
		stray := scrollbackFile(t, backend.Session{Name: "api", Created: w.beforeBoot(), PID: 4005})
		w.write(stray, "nobody's")

		w.after(59 * time.Second)
		if _, ok := w.read(stray); !ok {
			t.Fatal("the file no entry names was removed within a minute of the last removal")
		}

		w.after(time.Second)
		if _, ok := w.read(stray); ok {
			t.Error("the file no entry names is kept a minute on, want it removed")
		}
	})

	t.Run("an adopted entry's earlier file goes as the entry names the later creation's", func(t *testing.T) {
		w := newWorld(t)
		saved := labelled(w.beforeBoot(), 1717)
		w.seed(saved)
		w.write(saved.ScrollbackFile, "the transcript restore replays")
		api := w.live("api", 1)
		w.fake.SetHistory("api", []byte("the replayed screen"))
		w.raise(state.Hydrating, "api")

		w.poll()
		if got, _ := w.entry("api"); !got.CreatedAt.Equal(api.Created) || got.ScrollbackFile != saved.ScrollbackFile {
			t.Fatalf("api = %+v, want the live creation adopted, naming the saved transcript", got)
		}

		w.lower(state.Hydrating, "api")
		w.after(5 * time.Second)
		if _, ok := w.read(saved.ScrollbackFile); !ok {
			t.Fatal("the saved transcript went with the entry naming it still")
		}
		w.after(5 * time.Second)
		if got, _ := w.entry("api"); got.ScrollbackFile != scrollbackFile(t, api) {
			t.Errorf("ScrollbackFile = %q, want the live creation's own", got.ScrollbackFile)
		}
		if _, ok := w.read(saved.ScrollbackFile); ok {
			t.Error("the saved transcript no entry names is kept, want it removed")
		}
		if got := w.names(); !slices.Equal(got, []string{"api"}) {
			t.Errorf("entries = %v, want api alone", got)
		}
	})
}

// A sessions.json moved aside loses every entry, and an older copy put back what
// each has named since: neither takes what was saved.
func TestPoll_KeepsWhatItSavedOnceTheIndexNoLongerNamesIt(t *testing.T) {
	aside := func(w *world) {
		w.t.Helper()
		if err := os.Remove(sessionindex.Path(w.dir)); err != nil {
			w.t.Fatal(err)
		}
	}
	for _, index := range []struct {
		name  string
		older func(w *world, api backend.Session)
	}{
		{"moved aside", func(w *world, _ backend.Session) { aside(w) }},
		{"an older copy put back, from before anything was saved", func(w *world, api backend.Session) { w.seed(entryOf(api)) }},
		{"an older copy put back, from before the restore that made the session", func(w *world, _ backend.Session) {
			w.seed(labelled(w.beforeBoot(), 1717))
		}},
	} {
		for _, running := range []struct {
			name  string
			saver func(w *world, lose func())
		}{
			{"the saver that saved them", func(_ *world, lose func()) { lose() }},
			{"a saver started since", func(w *world, lose func()) { lose(); w.restart() }},
			{"a saver that has only ever seen the session full-screen", func(w *world, lose func()) {
				w.restart()
				w.pollFor(2 * time.Minute)
				lose()
			}},
			{"a saver started since that can read no history", func(w *world, lose func()) {
				lose()
				w.restart()
				w.fake.Fail(backendtest.OpHistory, fmt.Errorf("history: %w", backend.ErrHistoryTooLarge))
			}},
		} {
			t.Run("sessions.json "+index.name+", under "+running.name+": a running session's transcript and screen are named by the next poll", func(t *testing.T) {
				w := newWorld(t)
				api := stageInVim(w)

				running.saver(w, func() { index.older(w, api) })
				w.after(5 * time.Second)

				assertSaved(w, api, "the main screen", inVim)
				w.pollFor(2 * time.Minute)
				assertSaved(w, api, "the main screen", inVim)
			})
		}
	}

	t.Run("sessions.json moved aside: a screen the session has left since goes with the poll that finds it back", func(t *testing.T) {
		w := newWorld(t)
		api := stageInVim(w)
		w.fake.SetHistory("api", []byte("the main screen"))
		aside(w)

		w.after(time.Minute)

		assertSaved(w, api, "the main screen", "")
		if _, ok := w.read(screenFile(t, api)); ok {
			t.Error("the screen left is still there, want it removed as it is cleared")
		}
	})

	// Nothing has replaced the one transcript of a session full-screen since it
	// was restored: the earlier creation's.
	t.Run("sessions.json moved aside: the transcript a session was restored with is kept until it has one of its own", func(t *testing.T) {
		w := newWorld(t)
		saved := labelled(w.beforeBoot(), 1717)
		w.seed(saved)
		w.write(saved.ScrollbackFile, "the transcript restore replayed")
		api := w.live("api", 1)
		w.fake.SetHistory("api", []byte(inVim))
		w.poll()

		aside(w)
		w.pollFor(5 * time.Minute)
		assertSaved(w, api, "", inVim)
		if _, ok := w.read(saved.ScrollbackFile); !ok {
			t.Fatal("the saved transcript is gone, want it there for the index to be put back")
		}

		w.fake.SetHistory("api", []byte("back on the main screen"))
		w.pollFor(2 * time.Minute)
		if _, ok := w.read(saved.ScrollbackFile); ok {
			t.Error("the saved transcript is kept once the session's own is saved, want it removed")
		}
	})

	t.Run("sessions.json moved aside: a capture whose session can't be confirmed in time is kept, and named once it is", func(t *testing.T) {
		w := newWorld(t)
		api := stageCaptured(w, "the screen")
		w.fake.SetHistory("api", []byte("the screen since"))
		aside(w)
		saver.SetConfirmBudget(t, 20*time.Millisecond)
		w.race.onSession = func(ctx context.Context, _ string) { <-ctx.Done() }

		w.after(time.Minute)
		if got := w.names(); len(got) != 0 {
			t.Fatalf("entries = %v, want none claimed unconfirmed", got)
		}
		w.race.onSession = nil
		w.after(5 * time.Second)

		assertSaved(w, api, "the screen since", "")
	})

	t.Run("a file gone from the disk too is written again, not named", func(t *testing.T) {
		w := newWorld(t)
		api := stageCaptured(w, "the screen")
		for _, file := range []string{sessionindex.Path(w.dir), w.path(scrollbackFile(t, api))} {
			if err := os.Remove(file); err != nil {
				t.Fatal(err)
			}
		}

		w.after(5 * time.Second)
		if got, _ := w.entry("api"); got.ScrollbackFile != "" {
			t.Errorf("ScrollbackFile = %q, want no name for a file that isn't there", got.ScrollbackFile)
		}

		w.after(time.Minute)
		assertSaved(w, api, "the screen", "")
	})

	t.Run("sessions.json moved aside: the transcript a session was restored with is kept while the session waits", func(t *testing.T) {
		w := newWorld(t)
		saved := labelled(w.beforeBoot(), 1717)
		w.seed(saved)
		w.write(saved.ScrollbackFile, "the transcript restore replayed")
		w.live("api", 1)
		w.raise(state.ResumePending, "api")
		w.poll()
		aside(w)

		w.pollFor(5 * time.Minute)
		if _, ok := w.read(saved.ScrollbackFile); !ok {
			t.Fatal("the saved transcript is gone, want it there for the index to be put back")
		}

		w.lower(state.ResumePending, "api")
		w.fake.SetHistory("api", []byte("the screen since"))
		w.pollFor(2 * time.Minute)
		if _, ok := w.read(saved.ScrollbackFile); ok {
			t.Error("the saved transcript is kept once the session's own is saved, want it removed")
		}
	})

	t.Run("a session flagged by then is named nothing", func(t *testing.T) {
		w := newWorld(t)
		api := stageCaptured(w, "the screen")
		w.seed(entryOf(api))
		w.raise(state.ResumePending, "api")

		w.after(5 * time.Second)

		if got, _ := w.entry("api"); got.ScrollbackFile != "" {
			t.Errorf("ScrollbackFile = %q, want nothing named for a flagged session", got.ScrollbackFile)
		}
	})
}

func TestPoll_RemovesASessionsUnnamedFileOnceAnotherOfItsKindHasReplacedIt(t *testing.T) {
	for name, tc := range map[string]struct {
		unnamed, named         func(*testing.T, backend.Session) string
		missing, waiting, kept bool
	}{
		"a transcript, the entry naming another":                                  {unnamed: scrollbackFile, named: scrollbackFile},
		"a screen, the entry naming another":                                      {unnamed: screenFile, named: screenFile},
		"a transcript, the entry naming a screen alone":                           {unnamed: scrollbackFile, named: screenFile, kept: true},
		"a screen, the entry naming a transcript alone":                           {unnamed: screenFile, named: scrollbackFile, kept: true},
		"a transcript, the entry naming one that isn't there":                     {unnamed: scrollbackFile, named: scrollbackFile, missing: true, kept: true},
		"a transcript, the entry naming another, the session on its resume panel": {unnamed: scrollbackFile, named: scrollbackFile, waiting: true, kept: true},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.live("web", 2)
			saved := backend.Session{Name: "api", Created: w.beforeBoot(), PID: 1717}
			later := backend.Session{Name: "api", Created: w.beforeBoot().Add(time.Hour), PID: 1818}
			w.seed(entryOf(saved))
			w.update(func(idx *sessionindex.Index) {
				if file := tc.named(t, saved); file == screenFile(t, saved) {
					idx.SetScreen("api", file)
				} else {
					idx.SetScrollback("api", file)
				}
			})
			if !tc.missing {
				w.write(tc.named(t, saved), "what the entry names")
			}
			w.write(tc.unnamed(t, later), "a later creation's")
			if tc.waiting {
				w.raise(state.ResumePending, "api")
			}

			w.pollFor(5 * time.Minute)

			if _, ok := w.read(tc.unnamed(t, later)); ok != tc.kept {
				t.Errorf("the file no entry names is kept: %v, want %v", ok, tc.kept)
			}
		})
	}
}

func TestPoll_KeepsTheFilesOfASessionTheIndexLostFor30Days(t *testing.T) {
	const day = 24 * time.Hour
	// lost is a transcript of a session no entry is left for, written age ago.
	lost := func(w *world, age time.Duration) string {
		file := scrollbackFile(w.t, backend.Session{Name: "lost", Created: w.beforeBoot(), PID: 4005})
		w.write(file, "lost's transcript")
		w.age(file, age)
		return file
	}

	t.Run("one written a minute short of 30 days ago is kept, and goes at 30", func(t *testing.T) {
		w := newWorld(t)
		file := lost(w, 30*day-time.Minute)

		w.poll()
		if _, ok := w.read(file); !ok {
			t.Fatal("the transcript went a minute short of 30 days")
		}

		w.after(time.Minute)
		if _, ok := w.read(file); ok {
			t.Error("the transcript is kept at 30 days, want it removed")
		}
	})

	// Only a running saver keeps a named file's time to within a day.
	t.Run("one a new saver finds past its 30 days already is kept 30 more, from then", func(t *testing.T) {
		w := newWorld(t)
		file := lost(w, 90*day)

		w.poll()
		w.after(30*day - time.Minute)
		if _, ok := w.read(file); !ok {
			t.Fatal("the transcript went within 30 days of a saver first finding it")
		}

		w.after(time.Minute)
		if _, ok := w.read(file); ok {
			t.Error("the transcript is kept 30 days after a saver first found it, want it removed")
		}
	})

	t.Run("one is kept as well when the new saver's first look failed", func(t *testing.T) {
		w := newWorld(t)
		file := lost(w, 90*day)
		unreadable := state.ScrollbackDir(w.dir)
		if err := os.Chmod(unreadable, 0o300); err != nil {
			t.Fatal(err)
		}
		w.poll()
		if err := os.Chmod(unreadable, 0o700); err != nil {
			t.Fatal(err)
		}

		w.after(time.Minute)

		if _, ok := w.read(file); !ok {
			t.Error("the transcript went the first time a saver found it")
		}
	})

	t.Run("one written longer ago, but named within the last day, is kept 29 more", func(t *testing.T) {
		w := newWorld(t)
		file := lost(w, 90*day)
		w.seed(sessionindex.Entry{Name: "lost", CreatedAt: w.beforeBoot(), PID: 4005, ScrollbackFile: file})
		w.poll()

		w.after(day - time.Minute)
		if err := os.Remove(sessionindex.Path(w.dir)); err != nil {
			t.Fatal(err)
		}
		w.after(29 * day)
		if _, ok := w.read(file); !ok {
			t.Fatal("the transcript went within 30 days of an entry naming it")
		}

		w.after(day)
		if _, ok := w.read(file); ok {
			t.Error("the transcript is kept 30 days after an entry last named it, want it removed")
		}
	})
}
