package project

import (
	"slices"
	"sync"
	"time"
)

// diskWait is how long the disk has to answer for some folders. A disk that answers
// does so in a few milliseconds.
const diskWait = time.Second

// askEach is what ask says of each of paths, all asked at once and for diskWait at
// most, since a dead mount never answers. One that hasn't answered by then is left
// out.
func askEach[T any](paths []string, ask func(path string) T) map[string]T {
	type answer struct {
		path string
		said T
	}
	asked := slices.DeleteFunc(slices.Compact(slices.Sorted(slices.Values(paths))), func(path string) bool { return !asking.begin(path) })
	answers := make(chan answer, len(asked))
	for _, path := range asked {
		go func() {
			defer asking.end(path)
			answers <- answer{path, ask(path)}
		}()
	}
	wait := time.NewTimer(diskWait)
	defer wait.Stop()
	said := make(map[string]T, len(asked))
	for range asked {
		select {
		case a := <-answers:
			said[a.path] = a.said
		case <-wait.C:
			return said
		}
	}
	return said
}

// asks are the paths the disk is being asked about, each since when.
type asks struct {
	mu    sync.Mutex
	since map[string]time.Time
}

// asking is this process's. The daemon looks each minute for as long as it runs, and
// an ask a dead mount holds takes a thread with it, so one more a look would come to
// more than a process may have.
var asking = asks{since: map[string]time.Time{}}

// begin reports whether path may be asked about: not while an earlier ask, given up
// on, is still out.
func (a *asks) begin(path string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	since, out := a.since[path]
	if !out {
		a.since[path] = time.Now()
	}
	return !out || time.Since(since) < diskWait
}

func (a *asks) end(path string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	delete(a.since, path)
}
