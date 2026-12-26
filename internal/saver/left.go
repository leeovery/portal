package saver

import (
	"maps"
	"slices"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/hookowner"
	"github.com/leeovery/portal/internal/hooks"
	"github.com/leeovery/portal/internal/sessionindex"
)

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
	judge hookowner.Judge
	// entries is the index's entries by session, read as it is called.
	entries func() map[string]sessionindex.Entry
}

func newLeavers(store *hooks.Store, judge hookowner.Judge, entries func() map[string]sessionindex.Entry) *leavers {
	return &leavers{watch: newWatch[program](), store: store, judge: judge, entries: entries}
}

// programs is what one look finds of those the stored commands belong to.
type programs struct {
	// running is those still there, one that can't be read among them.
	running []program
	// gone is those whose session runs on without them, whose commands the look
	// may change.
	gone map[program]hooks.Registration
	// ended is those that went with their session, or whose session doesn't
	// answer: they count in a mass vanish, and their commands stand.
	ended []program
}

// look judges the programs of the commands held, reading when its reads of them
// ended from now. The store logs what it changes, and a failure to, which
// leaves the verdict for the next look.
func (v *leavers) look(l listing, held hooks.Snapshot, now func() time.Time) {
	v.forget(held)
	found := v.find(l, held)
	ended := now()
	v.leaveOutSnoozed(&found)
	for _, p := range found.running {
		v.shows(p, l.at)
	}
	var missing []absence[program]
	for _, p := range slices.AppendSeq(found.ended, maps.Keys(found.gone)) {
		v.lacks(p, ended)
		missing = append(missing, absence[program]{key: p, sighting: v.sightings[p]})
	}
	v.carryOut(v.watch.judge(missing, len(found.running)+len(missing), l.at), found.gone, ended)
}

// find asks after the program of each command held that has one, but a kept
// one. A session that isn't listed answering is judged only where a look has
// seen its program run: any other may have been asleep for weeks.
func (v *leavers) find(l listing, held hooks.Snapshot) programs {
	found := programs{gone: map[program]hooks.Registration{}}
	answered := make(map[string]backend.Session, len(l.answered))
	for _, s := range l.answered {
		answered[s.Name] = s
	}
	for name, events := range held {
		r := events[hooks.EventOnResume.String()]
		if r.Owner == nil || r.Owner.Kept {
			continue
		}
		p := programOf(name, r.Owner)
		s, answers := answered[name]
		if _, seen := v.sightings[p]; !answers && !seen {
			continue
		}
		gone, err := v.went(r.Owner, s, answers)
		if err != nil {
			logger.Debug("left-skipped", "op", "left-skipped", "session", name, "detail", "its program can't be read", "error", err, "via", via)
		}
		switch {
		case !gone:
			found.running = append(found.running, p)
		case answers:
			found.gone[p] = r
		default:
			found.ended = append(found.ended, p)
		}
	}
	return found
}

// leaveOutSnoozed takes from found the programs a snooze ended with their
// sessions, which went no more at once than the user had them go: counted, a
// few snoozed as one is left would look a crash. A snooze marks its entry
// before it ends anything, so the entries are read once the programs have been
// found gone. The sighting of each goes too: kept as its session slept, it would
// say of one opened again, the first time that didn't answer, that its program
// could have gone at any moment since.
func (v *leavers) leaveOutSnoozed(found *programs) {
	if len(found.gone)+len(found.ended) == 0 {
		return
	}
	entries := v.entries()
	snoozed := func(p program) bool {
		if !entries[p.session].Snoozed() {
			return false
		}
		delete(v.sightings, p)
		return true
	}
	maps.DeleteFunc(found.gone, func(p program, _ hooks.Registration) bool { return snoozed(p) })
	found.ended = slices.DeleteFunc(found.ended, snoozed)
}

// went reports whether owner's program has gone: from the life its session s is
// in, or, where s doesn't answer, at all.
func (v *leavers) went(owner *hooks.Owner, s backend.Session, answers bool) (bool, error) {
	if answers {
		return v.judge.Left(owner, s.Created)
	}
	return v.judge.Gone(owner)
}

// carryOut keeps the commands of verdict's mass vanish, and removes those of
// the programs it finds left, of the ones among gone alone. The verdict has
// landed once the first is written, so one gone later joins that vanish
// whatever comes of the second: a program left is found so again.
func (v *leavers) carryOut(verdict verdict[program], gone map[program]hooks.Registration, ended time.Time) {
	if _, err := v.store.Keep(hooks.EventOnResume, bySessionName(verdict.vanished, gone), hooks.ViaInternal); err != nil {
		return
	}
	v.landed(verdict, ended)
	_, _ = v.store.RemoveLeft(hooks.EventOnResume, bySessionName(verdict.due, gone), hooks.ViaInternal)
}

func bySessionName(of []program, among map[program]hooks.Registration) map[string]hooks.Registration {
	shown := make(map[string]hooks.Registration, len(of))
	for _, p := range of {
		if r, ok := among[p]; ok {
			shown[p.session] = r
		}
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
