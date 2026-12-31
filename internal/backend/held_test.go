package backend_test

import (
	"context"
	"errors"
	"testing"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
	"github.com/leeovery/portal/internal/runnertoken"
)

const heldSession = "proj-a1b2"

// aLeader is the tracked environment a backend answers for a client leading a
// session: a variable it tracks that the client's environment lacks.
var aLeader = backend.ClientEnv{{Name: "SSH_CONNECTION", Unset: true}}

func TestHeld(t *testing.T) {
	errRefused := errors.New("connection refused")
	cases := []struct {
		name    string
		stage   func(f *backendtest.Fake)
		want    bool
		wantErr bool
	}{
		{"a client leading it holds it", func(f *backendtest.Fake) {
			f.SetLeaderEnv(heldSession, aLeader)
		}, true, false},
		{"a terminal attached to it holds it, with no leader answered", func(f *backendtest.Fake) {
			f.SetAttached(heldSession, 1)
		}, true, false},
		{"one nobody sees holds it too, its leader unread", func(f *backendtest.Fake) {
			f.SetLeaderEnv(heldSession, backend.ClientEnv{{Name: runnertoken.Var, Value: runnertoken.Unseen}})
			f.Fail(backendtest.OpLeaderEnv, errRefused)
		}, true, false},
		{"a terminal attached to another session holds nothing here", func(f *backendtest.Fake) {
			f.Add(backend.Session{Name: "other-c3d4"})
			f.SetAttached("other-c3d4", 1)
		}, false, false},
		{"a listener alone holds nothing", func(f *backendtest.Fake) {
			if _, err := f.Listen(context.Background(), heldSession); err != nil {
				panic(err)
			}
		}, false, false},
		{"no client at all holds nothing", func(*backendtest.Fake) {}, false, false},
		{"a leader is enough when the processes can't be read", func(f *backendtest.Fake) {
			f.SetLeaderEnv(heldSession, aLeader)
			f.Fail(backendtest.OpAttached, backend.ErrUnreadableClient)
		}, true, false},
		{"a terminal is enough when the leader can't be read", func(f *backendtest.Fake) {
			f.SetAttached(heldSession, 1)
			f.Fail(backendtest.OpLeaderEnv, errRefused)
		}, true, false},
		{"an unread leader and no terminal can't be told", func(f *backendtest.Fake) {
			f.Fail(backendtest.OpLeaderEnv, errRefused)
		}, false, true},
		{"no leader and unread processes can't be told", func(f *backendtest.Fake) {
			f.Fail(backendtest.OpAttached, backend.ErrUnreadableClient)
		}, false, true},
		{"a session that doesn't answer, with no terminal, can't be told", func(f *backendtest.Fake) {
			f.StopAnswering(heldSession)
		}, false, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fake := backendtest.New(backend.Session{Name: heldSession})
			tc.stage(fake)

			held, err := backend.Held(t.Context(), fake, heldSession)

			if held != tc.want || (err != nil) != tc.wantErr {
				t.Errorf("Held() = %v, %v; want %v with an error %v", held, err, tc.want, tc.wantErr)
			}
		})
	}
}
