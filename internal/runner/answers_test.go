package runner_test

import (
	"bytes"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/harnesstest"
)

const (
	question = "\x1b]7501;?\x1b\\"
	// yes is the answer to question.
	yes = "\x1b]7501;?:states=idle,working,done,blocked,error:kinds=permission,question,auth\x1b\\"
	// askWho is the question every terminal answers, and who this one's answer.
	askWho = "\x1b[c"
	who    = "\x1b[?62;22c"
)

// printing is an attach on a child that prints pieces, gap apart, once start
// has been called.
type printing struct {
	*harness
	reads string
}

func attachPrinting(t *testing.T, tm *terminal, gap time.Duration, pieces ...string) *printing {
	t.Helper()
	command, reads := printingCommand(t, modePrinting, gap, pieces...)
	return &printing{harness: attachOn(t, t.Context(), tm, command), reads: reads}
}

// printingCommand is a child of mode that prints pieces, gap apart, and the file
// it keeps what it reads in.
func printingCommand(t *testing.T, mode string, gap time.Duration, pieces ...string) (command backend.Command, reads string) {
	t.Helper()
	reads = filepath.Join(t.TempDir(), "reads")
	encoded := make([]string, len(pieces))
	for i, piece := range pieces {
		encoded[i] = hex.EncodeToString([]byte(piece))
	}
	command = fakeChildCommand(t, mode)
	command.Env = append(command.Env, printsEnv+"="+strings.Join(encoded, ","), printsGapEnv+"="+gap.String(), readsEnv+"="+reads)
	return command, reads
}

func (p *printing) start(t *testing.T) {
	t.Helper()
	p.term.typeIn(t, "go")
}

// awaitRead waits for the child to have read want, the whole of its input since
// it began to print.
func (p *printing) awaitRead(t *testing.T, want string) {
	t.Helper()
	var read []byte
	if !harnesstest.PollUntil(t, settle, 5*time.Millisecond, func() bool {
		read, _ = os.ReadFile(p.reads)
		return len(read) >= len(want)
	}) || string(read) != want {
		t.Fatalf("the child read %q, want %q", read, want)
	}
}

func TestRun_AnswersAProgramAskingWhetherItsReportsAreRead(t *testing.T) {
	t.Run("before the terminal answers anything asked after it, and out of the terminal's sight", func(t *testing.T) {
		p := attachPrinting(t, newTerminal(t), 0, "before"+question+askWho+"after")
		p.ready(t)
		p.start(t)

		p.term.await(t, askWho)
		p.term.typeIn(t, who)
		p.awaitRead(t, yes+who)
		p.term.await(t, "before"+askWho+"after")
		p.detach(t)
	})

	t.Run("however it is split between two reads", func(t *testing.T) {
		for cut := 1; cut < len(question); cut++ {
			p := attachPrinting(t, newTerminal(t), 5*time.Millisecond, "before"+question[:cut], question[cut:]+"after")
			p.ready(t)
			p.start(t)

			p.awaitRead(t, yes)
			p.term.await(t, "beforeafter")
			p.detach(t)
		}
	})

	// The answer is owed before what follows the question is passed on, so it is
	// first however long that takes.
	t.Run("while the terminal takes none of the output", func(t *testing.T) {
		tm := openTerminal(t)
		p := attachPrinting(t, tm, 0, question+askWho)
		p.readyUnrecorded(t)
		tm.fill(t)
		p.start(t)

		p.awaitRead(t, yes)
		tm.record()
		tm.await(t, askWho)
		p.detach(t)
	})
}

func TestRun_HoldsBackWhatMayBeAQuestionForAMoment(t *testing.T) {
	t.Run("what never becomes one is passed on, with nothing more printed", func(t *testing.T) {
		p := attachPrinting(t, newTerminal(t), 0, "before"+question[:6])
		p.ready(t)
		p.start(t)

		p.term.await(t, "before"+question[:6])
		p.detach(t)
	})

	t.Run("one whose rest comes long after reaches the terminal whole, which alone answers it", func(t *testing.T) {
		p := attachPrinting(t, newTerminal(t), 500*time.Millisecond, question[:6], question[6:]+"after")
		p.ready(t)
		p.start(t)

		p.term.await(t, question+"after")
		p.term.typeIn(t, "the terminal's own")
		p.awaitRead(t, "the terminal's own")
		p.detach(t)
	})

	t.Run("the last the child printed is passed on as it exits", func(t *testing.T) {
		p := attachPrinting(t, newTerminal(t), 0, "last\x1b")
		p.ready(t)
		p.start(t)
		p.awaitPrinted(t)
		p.detach(t)

		if out := p.term.output(); !bytes.HasSuffix(bytes.TrimRight(out, "\x00"), []byte("last\x1b")) {
			t.Errorf("the terminal shows %q, want it ending in the child's last output, whole", out)
		}
	})
}

// awaitPrinted waits for the child to have printed all it has to.
func (p *printing) awaitPrinted(t *testing.T) {
	t.Helper()
	if !harnesstest.PollUntil(t, settle, time.Millisecond, func() bool {
		_, err := os.Stat(p.reads)
		return err == nil
	}) {
		t.Fatal("the child never printed all it had to")
	}
}

func TestRun_PassesReportsOnToTheTerminal(t *testing.T) {
	const reports = "\x1b]7501;state=working:msg=UmVhZGluZw==\x1b\\\x1b]7501;state=done\a\x1b]7501;??\x1b\\\x1b]7501;?:x\a"
	p := attachPrinting(t, newTerminal(t), 0, reports)
	p.ready(t)
	p.start(t)

	p.term.await(t, reports)
	p.term.typeIn(t, "typed")
	p.awaitRead(t, "typed")
	p.detach(t)
}
