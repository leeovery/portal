package cmd

import (
	"slices"
	"testing"

	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/resolver"
	"github.com/leeovery/portal/internal/spawn"
	"github.com/leeovery/portal/internal/spawntest"
)

// The command line refuses a set as the picker does, in the same words.
func TestRunOpenBurst_PreflightsTheLiveSessions(t *testing.T) {
	api, web := &resolver.SessionResult{Name: "api"}, &resolver.SessionResult{Name: "web"}
	kept := &resolver.KeptResult{Name: "saved"}
	mint := &resolver.PathResult{Path: "/code/app"}

	for name, tt := range map[string]struct {
		results []resolver.QueryResult
		found   map[string]spawn.Presence
		want    string
	}{
		"one not answering":            {[]resolver.QueryResult{api, web, mint}, map[string]spawn.Presence{"web": spawn.NotAnswering}, "'web' is not answering — nothing opened"},
		"one gone since it was listed": {[]resolver.QueryResult{api, web}, map[string]spawn.Presence{"api": spawn.Gone}, "'api' is gone — nothing opened"},
		"every one there":              {[]resolver.QueryResult{api, kept, mint}, map[string]spawn.Presence{"saved": spawn.Gone, "/code/app": spawn.Gone}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			events := &openBurstEvents{}
			conn := &recordingConnector{events: events}
			ack := &spawntest.FakeAckChannel{}
			adapter := &spawntest.FakeAdapter{Ack: ack}
			deps := openBurstDepsForTest(ghosttyIdentity(), spawn.ResolutionNative, adapter, conn, (&recordingMint{events: events}).mint)
			withOpenBurster(deps, adapter, ack, &manualClock{})
			logger, sink := logtest.NewCaptureLogger(t)
			deps.Logger = logger
			deps.Presence = func(name string) spawn.Presence { return tt.found[name] }
			withOpenBurstDeps(t, *deps)

			var surfaces []spawn.Surface
			for _, r := range tt.results {
				surfaces = append(surfaces, surfaceOf(r))
			}
			err := runOpenBurst(contextCommand(), surfaces, tt.results, nil)

			if tt.want == "" {
				if err != nil || !slices.Equal(conn.calls, []string{"api"}) || len(adapter.Calls) != 2 {
					t.Errorf("err %v, connected %q, %d windows; want the whole set opened", err, conn.calls, len(adapter.Calls))
				}
				return
			}
			if err == nil || err.Error() != tt.want {
				t.Errorf("err = %v, want %q", err, tt.want)
			}
			if len(conn.calls) != 0 || len(adapter.Calls) != 0 {
				t.Errorf("connected %q, %d windows; want nothing opened", conn.calls, len(adapter.Calls))
			}
			sink.Records().WithMessage(tt.want).Only(t, "the refusal's log line")
		})
	}
}

func surfaceOf(r resolver.QueryResult) spawn.Surface {
	switch r := r.(type) {
	case *resolver.SessionResult:
		return spawn.Surface{Kind: spawn.SurfaceAttach, Value: r.Name}
	case *resolver.KeptResult:
		return spawn.Surface{Kind: spawn.SurfaceAttach, Value: r.Name}
	}
	return spawn.Surface{Kind: spawn.SurfaceMint, Value: r.(*resolver.PathResult).Path}
}
