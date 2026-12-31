package runner_test

import (
	"context"
	"errors"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/runner"
)

// unseenWithin is longer than any test waits for an unseen attach that has a
// reason to leave.
const unseenWithin = time.Minute

// attachUnseen attaches unseen to a child, and returns whether it was asked and
// how long it stayed, failing on an error.
func attachUnseen(t *testing.T, command backend.Command, within time.Duration) (asked bool, stayed time.Duration) {
	t.Helper()
	sink := logtest.Install(t)
	began, start := 0, time.Now()
	asked, err := runner.AttachUnseen(t.Context(), runner.Unseen{Session: "fake", Command: command, Within: within, Began: func() { began++ }})
	stayed = time.Since(start)
	if err != nil {
		t.Fatalf("AttachUnseen: %v", err)
	}
	if began != 1 {
		t.Errorf("Began was called %d times, want once", began)
	}
	if stayed > settle {
		t.Errorf("it stayed %s, want it gone at once", stayed)
	}
	if n := len(sink.Records().Matching("attach", "child did not exit")); n != 0 {
		t.Errorf("the child was signalled %d times, want it detached as a user's is", n)
	}
	return asked, stayed
}

func assertRead(t *testing.T, file, want string) {
	t.Helper()
	read, err := os.ReadFile(file)
	if err != nil || string(read) != "120x24\n"+want {
		t.Errorf("the session was sent %q, %v; want its size, then %q alone", read, err, want)
	}
}

func TestAttachUnseen(t *testing.T) {
	const da2, whichOne = "\x1b[>0c", "\x1b[>1;10;0c"

	t.Run("a program that asks as it starts is told its reports are read, then what zmx tells it with nobody there", func(t *testing.T) {
		command, reads := printingCommand(t, modeStarting, 0, "starting"+question+askWho+da2+"started")

		if asked, _ := attachUnseen(t, command, unseenWithin); !asked {
			t.Error("asked = false, want true")
		}
		assertRead(t, reads, yes+who+whichOne)
	})

	t.Run("however long it takes to ask, and however it is split", func(t *testing.T) {
		command, reads := printingCommand(t, modeStarting, 20*time.Millisecond, "starting", question[:5], question[5:]+"\x1b", "[", "c")

		if asked, _ := attachUnseen(t, command, unseenWithin); !asked {
			t.Error("asked = false, want true")
		}
		assertRead(t, reads, yes+who)
	})

	t.Run("one that never asks is left alone once the wait is over", func(t *testing.T) {
		const within = 300 * time.Millisecond
		command, reads := printingCommand(t, modeStarting, 0, "building…")

		asked, stayed := attachUnseen(t, command, within)

		if asked || stayed < within {
			t.Errorf("asked = %v after %s, want false once %s had passed", asked, stayed, within)
		}
		assertRead(t, reads, "")
	})

	t.Run("a program asking what the terminal is without end never holds it up", func(t *testing.T) {
		command, reads := printingCommand(t, modeStarting, 0, strings.Repeat(askWho, 20000))

		attachUnseen(t, command, 500*time.Millisecond)

		read, err := os.ReadFile(reads)
		if answers := strings.Count(string(read), who); err != nil || answers == 0 || answers > 32 {
			t.Errorf("it was answered %d times, %v; want some, and no more than fit unread", answers, err)
		}
	})

	t.Run("it ends as the session does, or as another terminal takes it", func(t *testing.T) {
		if asked, _ := attachUnseen(t, fakeChildCommand(t, modeExit), unseenWithin); asked {
			t.Error("asked = true, want false")
		}
	})

	t.Run("moved to another session, it leaves that one", func(t *testing.T) {
		attachUnseen(t, fakeChildCommand(t, modeSwitched), unseenWithin)
	})

	t.Run("it leaves as its caller gives up, saying why", func(t *testing.T) {
		gaveUp := errors.New("the caller gave up")
		ctx, giveUp := context.WithCancelCause(t.Context())
		command := fakeChildCommand(t, modeZmx)

		_, err := runner.AttachUnseen(ctx, runner.Unseen{Session: "fake", Command: command, Within: unseenWithin, Began: func() { giveUp(gaveUp) }})

		if !errors.Is(err, gaveUp) {
			t.Errorf("AttachUnseen = %v, want %v", err, gaveUp)
		}
	})

	t.Run("the window its caller is in closing ends nothing of it", func(t *testing.T) {
		heard := make(chan os.Signal, 1)
		signal.Notify(heard, syscall.SIGHUP)
		t.Cleanup(func() { signal.Stop(heard) })
		command, reads := printingCommand(t, modeStarting, 300*time.Millisecond, "starting", question+askWho)
		began := func() {
			if err := syscall.Kill(os.Getpid(), syscall.SIGHUP); err != nil {
				t.Error(err)
			}
			<-heard
		}

		asked, err := runner.AttachUnseen(t.Context(), runner.Unseen{Session: "fake", Command: command, Within: unseenWithin, Began: began})

		if err != nil || !asked {
			t.Errorf("AttachUnseen = %v, %v; want the program told all the same", asked, err)
		}
		assertRead(t, reads, yes+who)
	})

	t.Run("a command that would switch the caller's session is refused", func(t *testing.T) {
		command := fakeChildCommand(t, modeZmx)
		command.Switches = true

		if _, err := runner.AttachUnseen(t.Context(), runner.Unseen{Session: "fake", Command: command, Within: unseenWithin}); err == nil {
			t.Error("AttachUnseen = nil, want it refused")
		}
	})
}
