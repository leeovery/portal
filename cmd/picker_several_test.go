package cmd

import (
	"fmt"
	"io"
	"slices"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/tui"
)

// Every session of a big pick is snoozed or killed through the locks they really share,
// and the picker sees them all through as it closes. That only a few are under way at a
// time is held to in internal/tui, where a lock can be held for long enough to tell.
func TestManySessionsActedOnFromAPick(t *testing.T) {
	const many = 40
	for name, tt := range map[string]struct {
		key  rune
		left func(idx sessionindex.Index, session string) bool
	}{
		"snoozed": {'z', func(idx sessionindex.Index, session string) bool {
			e, saved := idx.Lookup(session)
			return saved && e.Owed && e.Snoozed()
		}},
		"killed": {'k', func(idx sessionindex.Index, session string) bool {
			_, saved := idx.Lookup(session)
			return !saved
		}},
	} {
		t.Run(name, func(t *testing.T) {
			fake, _ := stageAttach(t)
			dir := isolateStateDir(t)
			seedHooksFile(t, `{}`)
			var sessions []tui.Session
			var entries []sessionindex.Entry
			for i := range many {
				live := backend.Session{Name: fmt.Sprintf("s%02d", i), Dir: "/work/api", Created: joinCreated, PID: 4242 + i}
				fake.Add(live)
				fake.SetHistory(live.Name, []byte(snoozedScreen))
				sessions = append(sessions, tui.Session{Name: live.Name, Created: live.Created, PID: live.PID})
				entries = append(entries, sessionindex.Entry{Name: live.Name, CreatedAt: live.Created, PID: live.PID})
			}
			saveIndex(t, dir, entries...)
			picker := pickAll(t, fake, sessions)

			picker = pressed(picker, press(tt.key))
			time.Sleep(350 * time.Millisecond) // The snooze prompt takes no key at first.
			picker = pressed(picker, press('y'), press('q'))
			if failed, _ := picker.SeeThrough(io.Discard); len(failed) != 0 {
				t.Errorf("it tells of %q, want none to have failed", failed)
			}

			idx, err := sessionindex.Read(dir)
			if err != nil {
				t.Fatal(err)
			}
			for _, s := range sessions {
				if _, running := fake.Held(s.Name); running || !tt.left(idx, s.Name) {
					t.Errorf("%s runs still %v, its entry left as it should be %v", s.Name, running, tt.left(idx, s.Name))
				}
			}
		})
	}
}

// pickAll is a picker over sessions, b's, with every one picked.
func pickAll(t *testing.T, b *backendtest.Fake, sessions []tui.Session) tui.Model {
	t.Helper()
	m := tui.Build(tui.Deps{Lister: fakePickerLister(), Killer: pickerKiller{ctx: t.Context(), b: b}, Snoozer: pickerSnoozer{ctx: t.Context(), b: b}})
	m = pressed(m, tea.WindowSizeMsg{Width: 120, Height: 60}, tui.SessionsMsg{Sessions: slices.Clone(sessions)})
	for range sessions {
		m = pressed(m, press('m'), tea.KeyPressMsg{Code: tea.KeyDown})
	}
	if got := m.SelectedSessionCount(); got != len(sessions) {
		t.Fatalf("%d are picked, want all %d", got, len(sessions))
	}
	return m
}

func press(key rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: key, Text: string(key)} }

func pressed(m tui.Model, msgs ...tea.Msg) tui.Model {
	for _, msg := range msgs {
		next, _ := m.Update(msg)
		m = next.(tui.Model)
	}
	return m
}
