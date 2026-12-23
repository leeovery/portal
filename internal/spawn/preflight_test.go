package spawn

import (
	"reflect"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

func presenceOf(found map[string]Presence) func(string) Presence {
	return func(name string) Presence { return found[name] }
}

func TestPreflight(t *testing.T) {
	t.Run("it refuses nothing when every session answers", func(t *testing.T) {
		got := Preflight([]string{"s1", "s2"}, presenceOf(nil))
		if got.Refused() || !reflect.DeepEqual(got, PreflightResult{}) {
			t.Errorf("Preflight = %+v, want nothing refused", got)
		}
	})

	t.Run("it tells a session gone from one not answering, each in the order asked", func(t *testing.T) {
		got := Preflight([]string{"s4", "s3", "s2", "s1", "s0"}, presenceOf(map[string]Presence{
			"s4": NotAnswering, "s3": Gone, "s1": Gone, "s0": NotAnswering,
		}))
		want := PreflightResult{Gone: []string{"s3", "s1"}, NotAnswering: []string{"s4", "s0"}}
		if !got.Refused() || !reflect.DeepEqual(got, want) {
			t.Errorf("Preflight = %+v, want %+v", got, want)
		}
	})

	t.Run("it asks a session named twice once", func(t *testing.T) {
		var mu sync.Mutex
		var asked []string
		got := Preflight([]string{"a", "b", "a"}, func(name string) Presence {
			mu.Lock()
			defer mu.Unlock()
			asked = append(asked, name)
			return Gone
		})
		slices.Sort(asked)
		if !slices.Equal(asked, []string{"a", "b"}) || !slices.Equal(got.Gone, []string{"a", "b"}) {
			t.Errorf("asked %q, gone %q; want each once", asked, got.Gone)
		}
	})

	t.Run("several sessions not answering cost one wait between them", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			start := time.Now()
			Preflight([]string{"a", "b", "c"}, func(string) Presence {
				time.Sleep(time.Second)
				return NotAnswering
			})
			if took := time.Since(start); took != time.Second {
				t.Errorf("took %v, want one session's wait", took)
			}
		})
	})
}

func TestPreflightResult_Message(t *testing.T) {
	for want, r := range map[string]PreflightResult{
		"'s2' is gone — nothing opened":                               {Gone: []string{"s2"}},
		"'s2', 's4' are gone — nothing opened":                        {Gone: []string{"s2", "s4"}},
		"'s3' is not answering — nothing opened":                      {NotAnswering: []string{"s3"}},
		"'s3', 's5' are not answering — nothing opened":               {NotAnswering: []string{"s3", "s5"}},
		"'s2' is gone, 's3', 's5' are not answering — nothing opened": {Gone: []string{"s2"}, NotAnswering: []string{"s3", "s5"}},
	} {
		if got := r.Message(); got != want {
			t.Errorf("Message of %+v = %q, want %q", r, got, want)
		}
	}
}
