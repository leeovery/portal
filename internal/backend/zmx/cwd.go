package zmx

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"iter"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/foreground"
	"github.com/leeovery/portal/internal/printable"
	"github.com/leeovery/portal/internal/proctable"
)

// errNoProgram is a session whose Info names no process it runs.
var errNoProgram = errors.New("the session names no process it runs")

// comparisonsAtOnce is how many comparisons of a recorded directory with the
// one found may read the disk at once. One on a hung mount never ends and holds
// a thread, and the saver, which runs for days, asks every few seconds.
const comparisonsAtOnce = 4

// startingFor is how long a session's login shell is taken to be starting,
// counted from its creation, which zmx records to the whole second.
const startingFor = 5 * time.Second

// JustMade reports whether s was made less than startingFor before now, so
// its work is where it was started: the directory it records. Its processes
// aren't to be asked: macOS's path_helper, which a login shell runs as it
// starts, works in /etc/paths.d.
//
// A session whose creation comes after now, as once the clock is set back, is
// not taken for one. As that clock passes its creation again, it is, for up to
// startingFor, however old it is, and is given the directory it records.
//
// Someone who makes a session, moves and leaves within startingFor is given
// where it started, unless their shell reports its directory: accepted, since
// nothing tells that move from a shell starting.
func JustMade(s backend.Session, now time.Time) bool {
	age := now.Sub(s.Created)
	return age >= 0 && age < startingFor
}

// WorkDir reads the session as Session does, and gives the directory one just
// made records (JustMade). One that records none is looked up all the same: a
// path too long for zmx's record is never in it, while a shell still starting
// is found in the wrong place only now and then, and an attach has nothing
// else to tell its session. For it, and any other, it reads the directory of
// the process its work runs in, as workDir finds it: Claude under Portal's sh -c
// wrappers, which draw no prompt and report no directory, a shell at its
// prompt, or the program a shell runs in the foreground. When that is the
// directory the session records, under another spelling, as a symlinked path
// a shell reported is, the recorded spelling stands (PreferRecorded). Where
// no directory can be read (no process named, the process table unreadable,
// every process on the way gone, or off darwin), it is the directory the
// session records. The session's answer and the comparison are bounded by
// the probe ceiling; the process table's listing and the directory reads are
// the kernel's, which take no context.
func (b *Backend) WorkDir(ctx context.Context, name string) (string, error) {
	ctx, cancel := b.bound(ctx, b.limits.probe, "")
	defer cancel()
	i, err := b.askWithin(ctx, name)
	if err != nil {
		return "", fmt.Errorf("read the work directory of session %q: %w", name, err)
	}
	hostname, _ := b.hostname()
	s := sessionOf(name, i, hostname)
	if s.Dir != "" && JustMade(s, b.now()) {
		return s.Dir, nil
	}
	found, err := b.processes.workDir(s.PID)
	if err != nil || found == "" {
		return s.Dir, nil
	}
	return b.preferRecorded(ctx, s.Dir, found), nil
}

// FindWork reads the process table once for all of works, and finds each
// session's directory in it as WorkDir does, but for one whose Program is
// known, and what has its terminal. The spellings it compares and the arguments
// it reads are bounded together by the probe ceiling.
func (b *Backend) FindWork(ctx context.Context, works []backend.Work) (backend.Found, error) {
	ctx, cancel := b.bound(ctx, b.limits.probe, "")
	defer cancel()
	now := b.now()
	jobs, err := b.processes.jobs()
	if err != nil {
		return backend.Found{}, fmt.Errorf("read what the sessions run: %w", err)
	}
	found := backend.Found{Dirs: map[string]string{}, Foregrounds: map[string]foreground.State{}, OwnPrompts: map[string]bool{}, Programs: map[string][]backend.Process{}}
	for _, w := range works {
		if dir := b.dirOf(ctx, jobs, w, now); dir != "" {
			found.Dirs[w.Session.Name] = dir
		}
		if JustMade(w.Session, now) {
			continue
		}
		if has, ok := jobs.hasTerminal(ctx, w.Session.PID); ok {
			found.Foregrounds[w.Session.Name] = has
			if has.Prompt && jobs.alone(w.Session.PID) {
				found.OwnPrompts[w.Session.Name] = true
			}
		}
		if programs := jobs.foreground(w.Session.PID); len(programs) > 0 {
			found.Programs[w.Session.Name] = programs
		}
	}
	return found, nil
}

// Foreground reads the process table once for all of sessions.
func (b *Backend) Foreground(sessions []backend.Session) (map[string][]backend.Process, error) {
	jobs, err := b.processes.jobs()
	if err != nil {
		return nil, fmt.Errorf("find the programs the sessions run: %w", err)
	}
	programs := map[string][]backend.Process{}
	for _, s := range sessions {
		if p := jobs.foreground(s.PID); len(p) > 0 {
			programs[s.Name] = p
		}
	}
	return programs, nil
}

// dirOf is w's directory, "" for none: the one its session records when that
// was just made, its Program known or not, or else the one jobs finds. One
// just made that records none has none here, though WorkDir looks it up: the
// saver keeps the directory it has saved for a session left out, which is
// better than one that may be wrong.
func (b *Backend) dirOf(ctx context.Context, jobs jobs, w backend.Work, now time.Time) string {
	if JustMade(w.Session, now) {
		return w.Session.Dir
	}
	found, err := jobs.dirOf(w)
	if err != nil || found == "" {
		return ""
	}
	return b.preferRecorded(ctx, w.Session.Dir, found)
}

// PreferRecorded is found, the directory a session's work was found in, as
// recorded spells it when recorded, the directory the session records, is
// the same directory on disk, however each spells it: through links, or in
// another case on a filesystem that folds it. Equal spellings are taken as
// they are; any other comparison reads both from disk, and one that hasn't
// answered when ctx ends, as on a hung network mount, or that ctx has
// already ended, gives found.
func PreferRecorded(ctx context.Context, recorded, found string) string {
	return preferRecorded(ctx, os.Stat, make(chan struct{}, 1), recorded, found)
}

func (b *Backend) preferRecorded(ctx context.Context, recorded, found string) string {
	return preferRecorded(ctx, b.stat, b.comparisons, recorded, found)
}

// preferRecorded is PreferRecorded reading through stat, and gives found with
// nothing read while running, which bounds the comparisons under way, is full.
func preferRecorded(ctx context.Context, stat func(string) (fs.FileInfo, error), running chan struct{}, recorded, found string) string {
	if recorded == "" || recorded == found || ctx.Err() != nil {
		return found
	}
	select {
	case running <- struct{}{}:
	default:
		return found
	}
	// Buffered, so a stat that answers after ctx has ended leaves nothing
	// waiting on it.
	same := make(chan bool, 1)
	go func() {
		defer func() { <-running }()
		recordedInfo, err := stat(recorded)
		if err != nil {
			same <- false
			return
		}
		foundInfo, err := stat(found)
		same <- err == nil && os.SameFile(recordedInfo, foundInfo)
	}()
	select {
	case ok := <-same:
		if ok {
			return recorded
		}
	case <-ctx.Done():
	}
	return found
}

// workDir reads the table, and finds pid's directory in it as jobs does.
func (t processTable) workDir(pid int) (string, error) {
	if pid <= 0 {
		return "", errNoProgram
	}
	j, err := t.jobs()
	if err != nil {
		return "", err
	}
	return j.workDir(pid)
}

// jobs is one listing of the process table, by pid and by parent.
type jobs struct {
	procs    []proctable.Process
	byPID    proctable.Table
	children map[int][]proctable.Process
	table    processTable
}

func (t processTable) jobs() (jobs, error) {
	procs, err := t.list()
	if err != nil {
		return jobs{}, err
	}
	j := jobs{
		procs:    procs,
		byPID:    proctable.TableOf(procs),
		children: make(map[int][]proctable.Process, len(procs)),
		table:    t,
	}
	for _, p := range procs {
		j.children[p.PPID] = append(j.children[p.PPID], p)
	}
	return j, nil
}

// dirOf is the directory of w's Program, or, none known, of its session's work.
func (j jobs) dirOf(w backend.Work) (string, error) {
	if w.Program > 0 {
		return j.table.cwd(w.Program)
	}
	return j.workDir(w.Session.PID)
}

// workDir is the directory of the process walk stops at from pid, the session's
// program. When that can't be read, it is the deepest one on the way that can.
func (j jobs) workDir(pid int) (string, error) {
	if pid <= 0 {
		return "", errNoProgram
	}
	var dir string
	var err error
	for _, pid := range slices.Backward(j.walk(pid)) {
		if dir, err = j.table.cwd(pid); err == nil && dir != "" {
			return dir, nil
		}
	}
	return "", err
}

// hasTerminal is what has the terminal of pid, the session's own, false while
// that is ending or can't be read: the outermost program there, a script's by
// its file, or else a shell. A shell given a command counts for what runs under
// it, and with nothing there is a program itself. Any other is at its prompt,
// but only where the table shows it has the terminal: another user's program,
// as one under sudo is, isn't listed.
func (j jobs) hasTerminal(ctx context.Context, pid int) (foreground.State, bool) {
	program, listed := j.byPID[pid]
	if !listed || program.Gone {
		return foreground.State{}, false
	}
	having := j.byPID.HavingTerminal(program)
	var wrapper foreground.State
	atPrompt := false
	for p, under := range j.outermostFirst(program, having) {
		args, err := j.table.args(ctx, p.PID)
		if err != nil {
			return foreground.State{}, false
		}
		named := foreground.Running(foreground.Program(args.Path, args.Argv), p.PID, p.Started)
		if !p.Shell() {
			return named, true
		}
		role, script := foreground.Shell(p.Command, args.Argv)
		switch {
		case role == foreground.Script:
			return foreground.Running(script, p.PID, p.Started), true
		case under > 0 || !having[p.PID]:
		case role == foreground.Prompt:
			atPrompt = true
		default:
			wrapper = cmp.Or(wrapper, named)
		}
	}
	if atPrompt && wrapper == (foreground.State{}) {
		return foreground.AtPrompt(), true
	}
	ending := slices.ContainsFunc(j.procs, func(p proctable.Process) bool {
		return p.Gone && p.Group == program.ForegroundGroup
	})
	return wrapper, !ending
}

// alone reports whether pid, a session's own shell, runs nothing in the
// foreground of its terminal, so that a prompt there is its own.
func (j jobs) alone(pid int) bool {
	return len(childrenOnTheWay(j.children[pid], j.byPID.HavingTerminal(j.byPID[pid]))) == 0
}

// foreground is programs, by pid.
func (j jobs) foreground(pid int) []backend.Process {
	var programs []backend.Process
	for _, p := range j.programs(pid) {
		programs = append(programs, backend.Process{PID: p.PID, Started: p.Started})
	}
	slices.SortFunc(programs, func(p, q backend.Process) int { return p.PID - q.PID })
	return programs
}

// programs is each program in the foreground of the terminal of pid, the
// session's own, the outermost first, a script being what it runs.
func (j jobs) programs(pid int) []proctable.Process {
	program, listed := j.byPID[pid]
	if !listed {
		return nil
	}
	var programs []proctable.Process
	for p := range j.outermostFirst(program, j.byPID.HavingTerminal(program)) {
		if !p.Shell() {
			programs = append(programs, p)
		}
	}
	return programs
}

// outermostFirst is each process from program, the session's own, down every way
// that walk could take, which where a shell has several on the way is every one,
// as far as the first on it that is no shell. With each is how many it is
// followed to. A listing holds no cycle, but each is looked at once at most all
// the same.
func (j jobs) outermostFirst(program proctable.Process, onTheWay map[int]bool) iter.Seq2[proctable.Process, int] {
	return func(yield func(proctable.Process, int) bool) {
		for left, looks := []proctable.Process{program}, len(j.procs); len(left) > 0 && looks > 0; looks-- {
			p := left[0]
			left = left[1:]
			if p.Gone {
				continue
			}
			var under []proctable.Process
			if p.Shell() {
				under = childrenOnTheWay(j.children[p.PID], onTheWay)
			}
			if !yield(p, len(under)) {
				return
			}
			left = append(left, under...)
		}
	}
}

// walk goes from pid, the session's program, down each shell's foreground job,
// and is each process on the way. It stops at a shell with no child on the way
// to the foreground group of the program's terminal, or several, as a pipeline
// has, or at any process that is not a shell. A child on the way is one in that
// group, or the ancestor of one, as a shell nested in another's job is; so a job
// in a group of its own, stopped or in the background, a zombie or a process
// exiting is not followed. A listing holds no cycle, but the walk takes at most
// a step per process all the same.
func (j jobs) walk(pid int) []int {
	onTheWay := j.byPID.HavingTerminal(j.byPID[pid])
	walked := []int{pid}
	for range len(j.procs) {
		next, ok := foregroundChild(j.byPID[pid], j.children[pid], onTheWay)
		if !ok {
			break
		}
		pid = next.PID
		walked = append(walked, pid)
	}
	return walked
}

// foregroundChild is the child of p the walk moves to: when p is a shell, its
// one child on the way to the foreground that is neither a zombie nor
// exiting.
func foregroundChild(p proctable.Process, children []proctable.Process, onTheWay map[int]bool) (proctable.Process, bool) {
	found := childrenOnTheWay(children, onTheWay)
	if !p.Shell() || len(found) != 1 {
		return proctable.Process{}, false
	}
	return found[0], true
}

// childrenOnTheWay is those of children that are, the first started first.
func childrenOnTheWay(children []proctable.Process, onTheWay map[int]bool) []proctable.Process {
	var found []proctable.Process
	for _, c := range children {
		if onTheWay[c.PID] && !c.Gone {
			found = append(found, c)
		}
	}
	slices.SortFunc(found, firstStarted)
	return found
}

func firstStarted(p, q proctable.Process) int {
	return cmp.Or(p.Started.Compare(q.Started), cmp.Compare(p.PID, q.PID))
}

// ReportDir sends the session, within the probe ceiling, one Output frame
// carrying the OSC 7 a shell sends for dir on this machine, as zmx print
// would, on a connection of its own, and waits for the daemon to broadcast it
// back: by then the daemon's terminal has taken it, so it is in the state
// every client attaching later is sent, zmx records it as the session's cwd,
// and every client attached has been sent it. It always sends: zmx's cwd
// record, which Info reports, is set from the directory a session was made
// in as well as from OSC 7, while what an attach is sent comes from its
// terminal alone, which only OSC 7 sets, so a recorded cwd that already reads
// as dir says nothing of what is replayed. An Info read comes first all the
// same: it refuses a daemon of another protocol before the frame goes out,
// so no daemon of another framing can read the frame as input to the
// session.
//
// zmx sends a SIGWINCH to the session's program, that process alone and not
// its group, as it takes the frame, as for any output while a client is
// connected, this one counting: an sh wrapper ignores it, and an interactive
// shell redraws its prompt. The frame also marks the session as having
// output, so one that has printed nothing yet is sent a snapshot at the next
// attach, and its foreground group a SIGWINCH, which is harmless.
func (b *Backend) ReportDir(ctx context.Context, name, dir string) error {
	if !filepath.IsAbs(dir) {
		return fmt.Errorf("report the directory of session %q: %q is not absolute", name, dir)
	}
	ctx, cancel := b.bound(ctx, b.limits.probe, "; the report may still land")
	defer cancel()
	if _, err := b.askWithin(ctx, name); err != nil {
		return fmt.Errorf("report the directory of session %q: %w", name, err)
	}
	c, s, err := b.open(ctx, name)
	if err != nil {
		return fmt.Errorf("report the directory of session %q: %w", name, err)
	}
	defer func() { _ = c.Close() }()
	hostname, _ := b.hostname()
	report := osc7(hostname, dir)
	if err := c.send(tagOutput, report); err != nil {
		return fmt.Errorf("report the directory of session %q: %w", name, b.noAnswer(ctx, s, err))
	}
	if err := c.awaitEcho(report); err != nil {
		return fmt.Errorf("report the directory of session %q: %w", name, b.noAnswer(ctx, s, err))
	}
	return nil
}

// awaitEcho reads the session's output until the Output sent comes back:
// the daemon broadcasts it, to its sender too, once it has fed it to the
// session's terminal.
func (c *conn) awaitEcho(sent []byte) error {
	for {
		p, err := c.await(tagOutput)
		if err != nil || bytes.Equal(p, sent) {
			return err
		}
	}
}

// osc7 is the OSC 7 a shell on the machine hostname sends to say it works in
// dir: file://<hostname><dir>, dir percent-encoded but for the bytes zmx's
// toOsc7Cwd leaves as they are, so zmx's parseOsc7Cwd, and reportedDir, read
// dir back exactly. Every control byte is encoded, so none ends the sequence
// early.
func osc7(hostname, dir string) []byte {
	var b strings.Builder
	b.WriteString("\x1b]7;file://")
	b.WriteString(hostname)
	for i := range len(dir) {
		if c := dir[i]; pathByte(c) {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	b.WriteString("\x1b\\")
	return []byte(b.String())
}

// pathByte reports whether zmx's toOsc7Cwd leaves c unencoded in a path, as
// its isPathChar does: RFC 3986's unreserved characters, /, : and @.
func pathByte(c byte) bool {
	switch {
	case 'A' <= c && c <= 'Z', 'a' <= c && c <= 'z', '0' <= c && c <= '9':
		return true
	}
	return strings.IndexByte("-._~/:@", c) >= 0
}

// localDir reads a session's cwd as zmx reports it, as a directory on this
// machine, or "" when it names none here, or one holding what would act on a
// terminal shown it or disguise it (printable): any program in a session can
// print an OSC 7, and Portal shows and prints the directory. zmx keeps the cwd as
// file://<host><percent-encoded path>, as a raw OSC 7 the shell sent (which
// may be kitty-shell-cwd://), or as a plain path. OSC 7 crosses SSH, so a
// cwd on another host names no directory here.
func localDir(cwd, hostname string) string {
	if dir := reportedDir(cwd, hostname); printable.Text(dir) {
		return dir
	}
	return ""
}

func reportedDir(cwd, hostname string) string {
	if strings.HasPrefix(cwd, "/") {
		return cwd
	}
	u, err := url.Parse(cwd)
	if err != nil || (u.Scheme != "file" && u.Scheme != "kitty-shell-cwd") || !strings.HasPrefix(u.Path, "/") {
		return ""
	}
	if !isLocalHost(u.Hostname(), hostname) {
		return ""
	}
	return u.Path
}

// isLocalHost is zmx's rule: no host, localhost, this machine's name, or the
// same first DNS label, since gethostname may give the short name where OSC 7
// carries the full one, or the reverse.
func isLocalHost(host, hostname string) bool {
	if host == "" || strings.EqualFold(host, "localhost") || strings.EqualFold(host, hostname) {
		return true
	}
	label, _, _ := strings.Cut(hostname, ".")
	hostLabel, _, _ := strings.Cut(host, ".")
	return label != "" && strings.EqualFold(hostLabel, label)
}
