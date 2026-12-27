package saver_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/foreground"
	"github.com/leeovery/portal/internal/sessionindex"
)

func (w *world) assertForeground(name string, want foreground.State) {
	w.t.Helper()
	if e, _ := w.entry(name); e.Foreground != want {
		w.t.Errorf("%s's foreground = %+v, want %+v", name, e.Foreground, want)
	}
}

func TestPoll_RecordsWhatHasASessionsTerminal(t *testing.T) {
	agent, npm := foreground.State{Program: "agent"}, foreground.State{Program: "npm"}

	t.Run("a program, then the shell it leaves, then what nothing can name", func(t *testing.T) {
		w := newWorld(t)
		w.live("web", 1)
		w.poll()
		w.assertForeground("web", foreground.State{})
		for _, has := range []foreground.State{npm, foreground.AtPrompt(), {}} {
			w.fake.SetHasTerminal("web", has)
			w.after(5 * time.Second)
			w.assertForeground("web", has)
		}
	})

	t.Run("an entry an older version saved, once it is looked at", func(t *testing.T) {
		w := newWorld(t)
		w.seed(entryOf(w.live("web", 1)))
		w.fake.SetHasTerminal("web", npm)
		w.poll()
		w.assertForeground("web", npm)
	})

	t.Run("one that can't be read leaves the one recorded", func(t *testing.T) {
		w := newWorld(t)
		w.live("web", 1)
		w.fake.SetHasTerminal("web", npm)
		w.poll()
		w.fake.SetHasTerminal("web", foreground.AtPrompt())
		w.fake.Fail(backendtest.OpFindWork, errors.New("sysctl refused"))
		w.after(5 * time.Second)
		w.assertForeground("web", npm)
	})

	// The flush follows, then the session's own end, and a saver that finds it asleep.
	t.Run("a shutdown, which ends the program first, leaves the program", func(t *testing.T) {
		p := newPrograms(t, "api")
		p.fake.SetHasTerminal("api", agent)
		p.after(5 * time.Second)

		p.end("api")
		p.fake.SetHasTerminal("api", foreground.AtPrompt())
		p.after(5 * time.Second)
		p.flush(t.Context())
		p.assertForeground("api", agent)

		p.fake.Remove("api")
		p.update(func(idx *sessionindex.Index) { idx.Owe("api", p.clock.now()) })
		p.restart()
		p.after(5 * time.Second)
		p.assertForeground("api", agent)
	})

	t.Run("a poll cut short by the shutdown leaves it too", func(t *testing.T) {
		w := newWorld(t)
		w.live("web", 1)
		w.fake.SetHasTerminal("web", npm)
		w.fake.SetHistory("web", []byte("before"))
		w.poll()
		w.fake.SetHistory("web", []byte("after"))
		w.clock.at = w.clock.at.Add(time.Hour)
		ctx, cancel := context.WithCancel(t.Context())
		w.race.afterHistory = func(string) { cancel() }
		w.fake.SetHasTerminal("web", foreground.AtPrompt())
		if _, err := w.saver.Poll(ctx); !errors.Is(err, context.Canceled) {
			t.Fatalf("Poll = %v, want it cut short", err)
		}
		w.assertForeground("web", npm)
	})

	t.Run("a program left is its session's no more once its command has gone", func(t *testing.T) {
		p := newPrograms(t, "api")
		p.fake.SetHasTerminal("api", agent)
		p.after(5 * time.Second)
		p.end("api")
		p.fake.SetHasTerminal("api", foreground.AtPrompt())
		p.pollFor(dropWait)
		p.after(5 * time.Second)
		p.after(5 * time.Second)
		p.assertForeground("api", foreground.AtPrompt())
	})

	// Nothing run there since would ever be named, were what is there not recorded.
	t.Run("nor those that went at once, whose commands stand for good", func(t *testing.T) {
		p := newPrograms(t, "api", "blog", "web")
		p.fake.SetHasTerminal("api", agent)
		p.after(5 * time.Second)
		p.end("api", "blog", "web")
		p.fake.SetHasTerminal("api", foreground.AtPrompt())
		p.pollFor(2 * dropWait)
		p.assertCommands("api", "blog", "web")
		p.assertForeground("api", foreground.AtPrompt())
		p.fake.SetHasTerminal("api", npm)
		p.after(5 * time.Second)
		p.assertForeground("api", npm)
	})
}
