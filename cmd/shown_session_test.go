package cmd

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/tui"
)

// fakePickerLister serves the picker these sessions through the lister
// production wires, over a Fake.
func fakePickerLister(sessions ...backend.Session) tui.SessionLister {
	return pickerLister{ctx: context.Background(), b: backendtest.New(sessions...)}
}

// labelSession labels s in the index as Portal does, for s's own creation.
func labelSession(t *testing.T, stateDir string, s backend.Session, label string) {
	t.Helper()
	if _, err := sessionindex.Update(stateDir, "cli", func(idx *sessionindex.Index) error {
		if _, err := idx.Claim(s.Name, "", s.Created, s.PID, claimRule(stateDir, acceptName)); err != nil {
			return err
		}
		return idx.SetLabel(s.Name, label)
	}); err != nil {
		t.Fatalf("label %s as %q: %v", s.Name, label, err)
	}
}

// storedLabel writes a label onto an entry recording no creation, for tests
// of what the index stores rather than what a session shows: such an entry is
// any live creation's to take over, so every surface shows it.
func storedLabel(t *testing.T, stateDir, name, label string) {
	t.Helper()
	if _, err := sessionindex.Update(stateDir, "cli", func(idx *sessionindex.Index) error {
		return idx.SetLabel(name, label)
	}); err != nil {
		t.Fatalf("label %s as %q: %v", name, label, err)
	}
}

// seedIndex stages a sessions.json holding entries verbatim, unprintable
// labels included, in a state directory of the test's own.
func seedIndex(t *testing.T, entries ...sessionindex.Entry) string {
	t.Helper()
	return seedSessionsJSON(t, string(indexJSON(t, entries)))
}

// entryIndexOf is the index a sessions.json holding entries reads as.
func entryIndexOf(t *testing.T, entries ...sessionindex.Entry) sessionindex.Index {
	t.Helper()
	idx, err := sessionindex.Decode(indexJSON(t, entries))
	if err != nil {
		t.Fatalf("decode sessions.json: %v", err)
	}
	return idx
}

func indexJSON(t *testing.T, entries []sessionindex.Entry) []byte {
	t.Helper()
	body, err := json.Marshal(map[string]any{"version": sessionindex.SchemaVersion, "sessions": append([]sessionindex.Entry{}, entries...)})
	if err != nil {
		t.Fatalf("encode sessions.json: %v", err)
	}
	return body
}

var joinCreated = time.Date(2026, 10, 30, 9, 15, 0, 0, time.UTC)

var errListBoom = errors.New("read zmx dir: permission denied")

// The join's world: one session the index labels for its own creation, one
// recreated under a name an earlier session labelled, one with no entry, one
// whose entry holds a label only a hand edit could write, and one that does
// not answer.
var (
	joinOwn         = backend.Session{Name: "api-x7Kd9a", Dir: "/work/api/internal", PID: 4242, Created: joinCreated}
	joinRecreated   = backend.Session{Name: "web-Qm3pLz", Dir: "/work/web", Created: joinCreated.Add(time.Hour)}
	joinUnindexed   = backend.Session{Name: "docs-Lp2Hx9", Dir: "/work/docs", Created: joinCreated}
	joinUnprintable = backend.Session{Name: "lab-Zz9q1w", Dir: "/work/lab", Created: joinCreated}
	joinSilent      = backend.Session{Name: "quiet-Rt5mKe", Dir: "/work/quiet", Created: joinCreated}
)

func joinEntries() []sessionindex.Entry {
	return []sessionindex.Entry{
		{Name: joinOwn.Name, Label: "api work", Dir: "/work/api", CreatedAt: joinCreated},
		{Name: joinRecreated.Name, Label: "old web", Dir: "/work/old-web", CreatedAt: joinCreated},
		{Name: joinUnprintable.Name, Label: "lab\nwork", Dir: "/work/lab", CreatedAt: joinCreated},
		{Name: joinSilent.Name, Label: "quiet", Dir: "/work/quiet", Project: "/work", Cwd: "/work/quiet/src", CreatedAt: joinCreated},
	}
}

// stageJoin stages the join's world as the backend, with its index and no
// bootstrap owed, and returns the Fake.
func stageJoin(t *testing.T) *backendtest.Fake {
	t.Helper()
	fake := backendtest.New(joinOwn, joinRecreated, joinUnindexed, joinUnprintable, joinSilent)
	fake.SetAttached(joinOwn.Name, 1)
	fake.SetAttached(joinSilent.Name, 1)
	fake.StopAnswering(joinSilent.Name)
	withBootstrapDeps(t, BootstrapDeps{})
	withBackendDeps(t, BackendDeps{Backend: fake})
	seedIndex(t, joinEntries()...)
	return fake
}

// wantJoined is the join's world as every surface shows it, in name order.
var wantJoined = []tui.Session{
	{Name: joinOwn.Name, Label: "api work", Dir: "/work/api", Cwd: "/work/api/internal", Created: joinCreated, PID: 4242, Attached: true},
	{Name: joinUnindexed.Name, Cwd: "/work/docs", Created: joinCreated},
	{Name: joinUnprintable.Name, Dir: "/work/lab", Cwd: "/work/lab", Created: joinCreated},
	{Name: joinSilent.Name, Label: "quiet", Dir: "/work/quiet", Project: "/work", Cwd: "/work/quiet/src", NotAnswering: true},
	{Name: joinRecreated.Name, Cwd: "/work/web", Created: joinCreated.Add(time.Hour)},
}

// wantRows is the join's world as the picker's rows have it: a session with no
// agent, a shell since it was made, and nothing said of its terminals.
func wantRows() []tui.Session {
	rows := slices.Clone(wantJoined)
	for i := range rows {
		rows[i] = rowOf(rows[i])
	}
	return rows
}

func rowOf(s tui.Session) tui.Session {
	s.Attached, s.Doing.Since, s.Doing.Untold = false, s.Created, true
	return s
}

// detached is s with no terminal attached to it.
func detached(s tui.Session) tui.Session {
	s.Attached = false
	return s
}

func TestShownSession(t *testing.T) {
	shown := shownIndex{idx: entryIndexOf(t, joinEntries()...), rule: claimRule("", nil)}
	silent := backend.Session{Name: joinSilent.Name}
	for _, tc := range []struct {
		name string
		live backend.Session
		want tui.Session
	}{
		{"its own creation's entry gives its label and dir, beside its cwd", withAnswered(joinOwn), detached(wantJoined[0])},
		{"an earlier creation's entry of this boot gives nothing", withAnswered(joinRecreated), wantJoined[4]},
		{"no entry gives nothing", withAnswered(joinUnindexed), wantJoined[1]},
		{"an unprintable label shows the name", withAnswered(joinUnprintable), wantJoined[2]},
		{"a session that did not answer keeps what its name's entry records", silent, wantJoined[3]},
		{"one that did not answer, with no entry, shows its name", backend.Session{Name: "mute-Bn4kLs"}, tui.Session{Name: "mute-Bn4kLs", NotAnswering: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := shown.show(tc.live); got != tc.want {
				t.Errorf("show = %+v, want %+v", got, tc.want)
			}
		})
	}

	t.Run("an entry from the same second with another pid is an earlier creation, and gives nothing", func(t *testing.T) {
		live := withAnswered(joinOwn)
		live.PID = 4243
		recorded := shownIndex{
			idx:  entryIndexOf(t, sessionindex.Entry{Name: joinOwn.Name, Label: "api work", Dir: "/work/api", CreatedAt: joinCreated, PID: 4242}),
			rule: claimRule("", nil),
		}

		if got := recorded.show(live); got.Label != "" || got.Dir != "" {
			t.Errorf("show = %+v, want no label or dir", got)
		}
		live.PID = 4242
		if got := recorded.show(live); got.Label != "api work" {
			t.Errorf("show of the recorded pid = %+v, want its label", got)
		}
	})

	for name, created := range map[string]time.Time{
		"saved before this boot":            testBoot.Add(-time.Hour),
		"whose creation was never recorded": {},
	} {
		t.Run("an entry "+name+" gives its label and dir, as a claim would take it over", func(t *testing.T) {
			recorded := shownIndex{
				idx:  entryIndexOf(t, sessionindex.Entry{Name: joinOwn.Name, Label: "api work", Dir: "/work/api", CreatedAt: created, PID: 1717}),
				rule: claimRule("", nil),
			}

			if got, want := recorded.show(withAnswered(joinOwn)), detached(wantJoined[0]); got != want {
				t.Errorf("show = %+v, want %+v", got, want)
			}
		})
	}
}

func withAnswered(s backend.Session) backend.Session {
	s.Answered = true
	return s
}

func TestPickerLister(t *testing.T) {
	t.Run("it lists the user's sessions joined with the index", func(t *testing.T) {
		fake := stageJoin(t)
		fake.Add(backend.Session{Name: "_portal-saver"})

		got, err := pickerLister{ctx: context.Background(), b: fake}.ListSessions()

		if err != nil {
			t.Fatalf("ListSessions: %v", err)
		}
		if want := wantRows(); !slices.Equal(got, want) {
			t.Errorf("ListSessions =\n%+v\nwant\n%+v", got, want)
		}
		if asked := fake.CallsTo(backendtest.OpAttached); len(asked) != 0 {
			t.Errorf("it asked who is attached %d times, which no row shows", len(asked))
		}
	})

	t.Run("it lists every session by its name when the index cannot be read", func(t *testing.T) {
		fake := backendtest.New(joinOwn)
		blockStateDir(t)

		got, err := pickerLister{ctx: context.Background(), b: fake}.ListSessions()

		want := []tui.Session{rowOf(tui.Session{Name: joinOwn.Name, Cwd: joinOwn.Dir, Created: joinCreated, PID: 4242})}
		if err != nil || !slices.Equal(got, want) {
			t.Errorf("ListSessions = %+v, %v; want %+v", got, err, want)
		}
	})

	t.Run("it passes a failed listing through", func(t *testing.T) {
		fake := backendtest.New(joinOwn)
		fake.Fail(backendtest.OpList, errListBoom)
		isolateStateDir(t)

		if _, err := (pickerLister{ctx: context.Background(), b: fake}).ListSessions(); !errors.Is(err, errListBoom) {
			t.Errorf("ListSessions error = %v, want %v", err, errListBoom)
		}
	})
}

func TestPickerLister_ReadSession(t *testing.T) {
	read := func(fake *backendtest.Fake, name string) (tui.Session, bool, error) {
		return pickerLister{ctx: context.Background(), b: fake}.ReadSession(name)
	}

	t.Run("a live session reads as its row shows it, the index's label included", func(t *testing.T) {
		fake := stageJoin(t)

		got, found, err := read(fake, joinOwn.Name)

		if want := rowOf(wantJoined[0]); err != nil || !found || got != want {
			t.Errorf("ReadSession = %+v, %v, %v; want %+v found", got, found, err, want)
		}
		if lists := fake.CallsTo(backendtest.OpList); len(lists) > 0 {
			t.Errorf("the read listed every session: %+v", lists)
		}
	})

	for name, asked := range map[string]string{
		"a session gone": "gone-Ab12Cd",
		"a session held only under another spelling": "API-X7KD9A",
	} {
		t.Run(name+" is not found, as an attach of it would find", func(t *testing.T) {
			fake := stageJoin(t)

			got, found, err := read(fake, asked)

			if err != nil || found || got != (tui.Session{}) {
				t.Errorf("ReadSession = %+v, %v, %v; want not found", got, found, err)
			}
		})
	}

	t.Run("a session not answering tells neither", func(t *testing.T) {
		fake := stageJoin(t)

		if _, found, err := read(fake, joinSilent.Name); err == nil || found {
			t.Errorf("ReadSession found %v, error %v; want an error", found, err)
		}
	})

	t.Run("a session read when the index cannot be read shows by its name", func(t *testing.T) {
		fake := backendtest.New(joinOwn)
		blockStateDir(t)

		got, found, err := read(fake, joinOwn.Name)

		want := rowOf(tui.Session{Name: joinOwn.Name, Cwd: joinOwn.Dir, Created: joinCreated, PID: 4242})
		if err != nil || !found || got != want {
			t.Errorf("ReadSession = %+v, %v, %v; want %+v found", got, found, err, want)
		}
	})
}

// Where the terminals can't be told no session has one attached, the daemon's
// own listener least of all.
func TestShownSessions_TerminalsThatCantBeTold(t *testing.T) {
	fake := stageJoin(t)
	if _, err := fake.Listen(t.Context(), joinUnindexed.Name); err != nil {
		t.Fatalf("Listen = %v", err)
	}
	fake.Fail(backendtest.OpAttached, backend.ErrUnreadableClient)

	live, err := userSessions(t.Context(), fake)
	if err != nil {
		t.Fatalf("userSessions: %v", err)
	}
	shown, err := readShownIndex()
	got := shown.all(t.Context(), fake, live)

	want := slices.Clone(wantJoined)
	want[0] = detached(want[0])
	if err != nil || !slices.Equal(got, want) {
		t.Errorf("all =\n%+v, %v\nwant\n%+v", got, err, want)
	}
}

func TestSearchCandidates_JoinsTheIndex(t *testing.T) {
	t.Run("it counts the shown sessions, less the current one", func(t *testing.T) {
		fake := stageJoin(t)
		fake.SetCurrent(joinUnindexed.Name)

		got, unread, err := searchCandidates(context.Background(), fake)

		want := slices.DeleteFunc(slices.Clone(wantJoined), func(s tui.Session) bool { return s.Name == joinUnindexed.Name })
		want[0] = detached(want[0])
		if err != nil || unread || !slices.Equal(got, want) {
			t.Errorf("searchCandidates = %+v, %v; want %+v", got, err, want)
		}
	})

	for term, want := range map[string]string{
		"api work":  joinOwn.Name,
		"x7kd":      joinOwn.Name,
		"old web":   "",
		"old-web":   "",
		"lab\nwork": "",
	} {
		t.Run("the search form's "+term+" lands on "+want, func(t *testing.T) {
			fake := stageJoin(t)

			got, err := searchDecision(context.Background(), fake, term)()

			if err != nil || got.Name != want {
				t.Errorf("searchDecision(%q) = %q, %v; want %q", term, got.Name, err, want)
			}
		})
	}
}

func TestJoin_ListLong(t *testing.T) {
	stageJoin(t)
	withListDeps(t, ListDeps{IsTTY: func() bool { return false }})
	withFuncSeam(t, &listNow, func() time.Time { return listedAt })

	want := "api-x7Kd9a    api work    attached    /work/api" + openNow +
		"docs-Lp2Hx9    docs-Lp2Hx9    detached    /work/docs" + neverOpened +
		"lab-Zz9q1w    lab-Zz9q1w    detached    /work/lab" + neverOpened +
		"quiet-Rt5mKe    quiet    -    /work/quiet    not answering    -    -    -\n" +
		"web-Qm3pLz    web-Qm3pLz    detached    /work/web" + strings.Replace(neverOpened, "T09:", "T10:", 1)
	if got := runList(t, "--long"); got != want {
		t.Errorf("list --long =\n%s\nwant\n%s", got, want)
	}
}

func TestJoin_HookListLocation(t *testing.T) {
	body := map[string]map[string]string{}
	for _, s := range wantJoined {
		body[s.Name] = map[string]string{"on-resume": "true"}
	}
	hooksFileInTempDir(t, body)
	stageJoin(t)

	want := "api-x7Kd9a\ton-resume\ttrue\tapi work\t\n" +
		"docs-Lp2Hx9\ton-resume\ttrue\tdocs-Lp2Hx9\t\n" +
		"lab-Zz9q1w\ton-resume\ttrue\tlab-Zz9q1w\t\n" +
		"quiet-Rt5mKe\ton-resume\ttrue\tquiet\t\n" +
		"web-Qm3pLz\ton-resume\ttrue\tweb-Qm3pLz\t\n"
	if got := runHookList(t); got != want {
		t.Errorf("hook list =\n%s\nwant\n%s", got, want)
	}
}

func TestJoin_Current(t *testing.T) {
	for _, s := range wantJoined {
		t.Run(s.Name+" prints "+s.DisplayName(), func(t *testing.T) {
			fake := stageJoin(t)
			fake.SetCurrent(s.Name)

			stdout, _, err := runRootCmd(t, "current")

			if err != nil || stdout.String() != s.DisplayName()+"\n" {
				t.Errorf("current = %q, %v; want %q", stdout, err, s.DisplayName())
			}
		})
	}
}
