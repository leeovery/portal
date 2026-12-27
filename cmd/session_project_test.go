package cmd

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/harnesstest"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/tui"
)

// repoWithWorktree is a git repository, api, and a worktree of it, api-fix,
// beside it.
func repoWithWorktree(t *testing.T) (repo, worktree string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	for key, value := range map[string]string{
		"GIT_CONFIG_GLOBAL": "/dev/null", "GIT_CONFIG_SYSTEM": "/dev/null",
		"GIT_AUTHOR_NAME": "Sarah Collins", "GIT_AUTHOR_EMAIL": "sarah@example.com",
		"GIT_COMMITTER_NAME": "Sarah Collins", "GIT_COMMITTER_EMAIL": "sarah@example.com",
	} {
		t.Setenv(key, value)
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"init", "-q", "api"},
		{"-C", "api", "commit", "-q", "--allow-empty", "-m", "start"},
		{"-C", "api", "worktree", "add", "-q", "../api-fix"},
	} {
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	return filepath.Join(dir, "api"), filepath.Join(dir, "api-fix")
}

func savedEntry(t *testing.T, dir, name string) sessionindex.Entry {
	t.Helper()
	idx, err := sessionindex.Read(dir)
	if err != nil {
		t.Fatal(err)
	}
	e, _ := idx.Lookup(name)
	return e
}

func awaitProject(t *testing.T, dir, name, want string) {
	t.Helper()
	if !harnesstest.PollUntil(t, 10*time.Second, 5*time.Millisecond, func() bool { return savedEntry(t, dir, name).Project == want }) {
		t.Errorf("%s's project = %q, want %q", name, savedEntry(t, dir, name).Project, want)
	}
}

func TestOpenPath_RecordsTheRepositoryAWorktreesSessionIsOf(t *testing.T) {
	repo, worktree := repoWithWorktree(t)
	fake, rec := stageAttach(t)
	stateDir := stageMint(t, fake, time.Date(2026, 11, 3, 9, 30, 0, 0, time.UTC))

	if err := openPath(contextCommand(), worktree, nil); err != nil {
		t.Fatalf("openPath: %v", err)
	}

	name := rec.onlyRun(t).Session
	if !strings.HasPrefix(name, "api-fix-") {
		t.Errorf("session = %q, want it named after its worktree", name)
	}
	if e := savedEntry(t, stateDir, name); e.Dir != worktree || e.Project != repo {
		t.Errorf("entry = dir %q, project %q; want %q of %q", e.Dir, e.Project, worktree, repo)
	}
	saved, err := project.NewStore(os.Getenv("PORTAL_PROJECTS_FILE")).Load()
	if err != nil || len(saved.Projects) != 1 || saved.Projects[0].Path != repo || saved.Projects[0].Name != "api" {
		t.Errorf("projects = %+v, %v; want the repository alone, as api", saved, err)
	}
}

func TestAttach_RecordsTheProjectOfASessionSavedWithout(t *testing.T) {
	repo, worktree := repoWithWorktree(t)
	_, rec := stageAttach(t, "old")
	stateDir := seedIndex(t, sessionindex.Entry{Name: "old", Dir: worktree}, sessionindex.Entry{Name: "other", Dir: worktree})
	rec.results = []runResult{{ended: func() { awaitProject(t, stateDir, "old", repo) }}}

	if err := openSession(contextCommand(), "old"); err != nil {
		t.Fatalf("openSession: %v", err)
	}
	if e := savedEntry(t, stateDir, "other"); e.Project != "" {
		t.Errorf("other's project = %q, want only the session opened asked about", e.Project)
	}
}

// The daemon asks beside its loop, so git holds up no tick.
func TestDaemonRecordsTheProjectsOfSessionsSavedWithout(t *testing.T) {
	repo, worktree := repoWithWorktree(t)
	gone := filepath.Join(t.TempDir(), "gone")
	dir := seedIndex(t, sessionindex.Entry{Name: "old", Dir: worktree}, sessionindex.Entry{Name: "gone", Dir: gone})
	deps, _ := newTestDaemon(t, &fakeSaver{})
	deps.RecordProjects = newDaemonDeps(dir, backendtest.New(), nil, nil).RecordProjects
	stop := make(chan os.Signal, 1)
	deps.Signals = stop
	loop := startLoop(t, deps)

	awaitProject(t, dir, "old", repo)
	awaitProject(t, dir, "gone", gone)

	stop <- os.Interrupt
	if err := loop.awaitReturn(t, 10*time.Second); err != nil {
		t.Errorf("runLoop = %v", err)
	}
}

// Git on a dead mount answers nothing, and the daemon saves and ends as it does
// with nothing to record.
func TestDaemonPollsAndEndsWhileAProjectIsLookedFor(t *testing.T) {
	s := &fakeSaver{}
	deps, _ := newTestDaemon(t, s)
	looking, held := make(chan struct{}), make(chan struct{})
	t.Cleanup(func() { close(held) })
	deps.RecordProjects = func(context.Context) { close(looking); <-held }
	ticks, signals := make(chan time.Time), make(chan os.Signal, 1)
	deps.Ticks, deps.Signals = ticks, signals
	loop := startLoop(t, deps)
	<-looking

	for n := range 6 {
		ticks <- second(n)
	}
	signals <- os.Interrupt

	if err := loop.awaitReturn(t, 10*time.Second); err != nil {
		t.Errorf("runLoop = %v", err)
	}
	if polls, flushes := s.counts(); polls != 2 || flushes != 1 {
		t.Errorf("polls %d, flushes %d; want polls at 0 s and 5 s, then the final flush", polls, flushes)
	}
}

// Asleep, a session is listed under the project it was made in, and so in the
// project's group.
func TestSnoozedSessionIsListedWithItsProject(t *testing.T) {
	fake, dir, _ := stageSnoozable(t)
	saveIndex(t, dir, sessionindex.Entry{Name: "api-x7Kd9a", Dir: "/trees/api-fix", Project: "/code/harbour/api", CreatedAt: joinCreated, PID: 4242})
	z, s := snoozable(fake)
	if err := z.Snooze(s, false); err != nil {
		t.Fatalf("Snooze: %v", err)
	}

	listed, err := pickerLister{ctx: t.Context(), b: fake}.ListSessions()

	i := slices.IndexFunc(listed, func(s tui.Session) bool { return s.Name == "api-x7Kd9a" })
	if err != nil || i < 0 || !listed[i].Asleep || listed[i].Project != "/code/harbour/api" {
		t.Fatalf("listed %+v, %v; want api asleep, of /code/harbour/api", listed, err)
	}
	idx := project.NewIndex(project.Catalog{Groups: []project.Group{{Name: "harbour", Folders: []string{"/code/harbour"}}}})
	if group := idx.Group(listed[i].Project); group != "harbour" {
		t.Errorf("its group = %q, want harbour", group)
	}
}
