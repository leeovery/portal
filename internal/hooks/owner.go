package hooks

import (
	"encoding/json"
	"time"
)

// Process names one process: its pid, and when it started, which tells it from
// a later one given the same pid.
type Process struct {
	PID     int       `json:"pid"`
	Started time.Time `json:"started"`
}

// Same reports whether p and q name one process.
func (p Process) Same(q Process) bool { return p.PID == q.PID && p.Started.Equal(q.Started) }

func (p Process) named() bool { return p.PID > 0 && !p.Started.IsZero() }

// Owner is the program a resume command belongs to, by the processes that stood
// between the hook that handed it over and its session's own shell, shells left
// out. Which of them is the program itself isn't told, since a wrapper can
// start it and it can start whatever ran the hook.
type Owner struct {
	// Nearest is the one just above the hook, Outermost the one furthest from
	// it: the same process where there is only one.
	Nearest   Process `json:"nearest"`
	Outermost Process `json:"outermost"`
	// Depth is how many there were, both of these among them.
	Depth int `json:"depth"`
	// Kept is that the program went at once with others, so was not left: its
	// command stays, though nothing of it runs.
	Kept bool `json:"kept,omitempty"`
}

func (o *Owner) same(p *Owner) bool {
	if o == nil || p == nil {
		return o == p
	}
	return o.Nearest.Same(p.Nearest) && o.Outermost.Same(p.Outermost) && o.Depth == p.Depth && o.Kept == p.Kept
}

// ownerAttribute reads an owner that names both its processes, answering nil
// for any other: nothing is removed on the word of an owner read in part.
func ownerAttribute(value json.RawMessage) *Owner {
	var o Owner
	if err := json.Unmarshal(value, &o); err != nil || !o.Nearest.named() || !o.Outermost.named() {
		return nil
	}
	return &o
}
