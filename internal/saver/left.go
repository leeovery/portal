package saver

import (
	"time"

	"github.com/leeovery/portal/internal/hooks"
)

// Left reports whether the program owner names, whose resume command a session
// created at created holds, has gone from it, as hookowner.Judge.Left does.
type Left func(owner *hooks.Owner, created time.Time) (bool, error)

// program is one a session's resume command belongs to, by the process whose
// going says it was left. Another registering in its session is another
// program, missing from no look yet.
type program struct {
	session string
	pid     int
	started int64
}

func programOf(session string, owner *hooks.Owner) program {
	return program{session: session, pid: owner.Outermost.PID, started: owner.Outermost.Started.UnixMicro()}
}

// leavers removes the resume command of a program that was left, by the rule
// drops judges a session by: gone for as long, while its session runs on, since
// a shutdown can end a program well before its session. Programs that went at
// once keep theirs, each marked so in hooks.json, so no later look, nor another
// saver's, takes one for left.
type leavers struct {
	watch[program]
	store *hooks.Store
	left  Left
}

func newLeavers(store *hooks.Store, left Left) *leavers {
	return &leavers{watch: newWatch[program](), store: store, left: left}
}

// look judges the programs of l's sessions once, reading when its reads of
// them ended from now, and returns the sessions whose program has gone, left or
// not, while they hold its command. The store logs what it changes, and a
// failure to, which leaves the verdict for the next look.
func (v *leavers) look(l listing, now func() time.Time) map[string]bool {
	if v.store == nil || v.left == nil {
		return nil
	}
	held, err := v.store.Load(hooks.ViaInternal)
	if err != nil {
		logger.Debug("left-skipped", "op", "left-skipped", "detail", "the resume commands can't be read", "error", err, "via", via)
		return nil
	}
	v.forget(held)
	running, gone, away := v.read(l, held)
	ended := now()
	for p := range running {
		v.shows(p, l.at)
	}
	missing := make([]absence[program], 0, len(gone))
	for p := range gone {
		v.lacks(p, ended)
		missing = append(missing, absence[program]{key: p, sighting: v.sightings[p]})
	}
	verdict := v.judge(missing, len(running)+len(gone), l.at)
	if v.carryOut(verdict, gone) == nil {
		v.landed(verdict, ended)
	}
	return away
}

// read asks after the program of each session of l that answers and whose command
// has one, and returns those still running, one that can't be read among them,
// and those gone, a kept one in neither. away is each session whose program has
// gone, kept or not.
func (v *leavers) read(l listing, held hooks.Snapshot) (running, gone map[program]hooks.Registration, away map[string]bool) {
	running, gone, away = map[program]hooks.Registration{}, map[program]hooks.Registration{}, map[string]bool{}
	for _, s := range l.answered {
		r := held[s.Name][hooks.EventOnResume.String()]
		if r.Owner == nil {
			continue
		}
		left, err := v.left(r.Owner, s.Created)
		if err != nil {
			logger.Debug("left-skipped", "op", "left-skipped", "session", s.Name, "detail", "its program can't be read", "error", err, "via", via)
		}
		away[s.Name] = left
		switch {
		case !left:
			running[programOf(s.Name, r.Owner)] = r
		case !r.Owner.Kept:
			gone[programOf(s.Name, r.Owner)] = r
		}
	}
	return running, gone, away
}

// carryOut keeps the commands of verdict's mass vanish, and removes those of
// the programs it finds left, all among gone.
func (v *leavers) carryOut(verdict verdict[program], gone map[program]hooks.Registration) error {
	if _, err := v.store.Keep(hooks.EventOnResume, bySessionName(verdict.vanished, gone), hooks.ViaInternal); err != nil {
		return err
	}
	_, err := v.store.RemoveLeft(hooks.EventOnResume, bySessionName(verdict.due, gone), hooks.ViaInternal)
	return err
}

func bySessionName(programs []program, of map[program]hooks.Registration) map[string]hooks.Registration {
	shown := make(map[string]hooks.Registration, len(programs))
	for _, p := range programs {
		shown[p.session] = of[p]
	}
	return shown
}

// forget drops the sighting of each program that held no longer names.
func (v *leavers) forget(held hooks.Snapshot) {
	for p := range v.sightings {
		if r := held[p.session][hooks.EventOnResume.String()]; r.Owner == nil || programOf(p.session, r.Owner) != p {
			delete(v.sightings, p)
		}
	}
}
