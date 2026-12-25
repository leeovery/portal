package saver

import (
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/state"
)

// dropAfter is how far apart two listings missing an entry's name must be,
// with none showing it between them, before the entry is dropped. It is long
// because a shutdown ends sessions one by one and can stall part way, by 8 s in
// one measured, with the saver still running: a drop in that time deletes a
// session the reboot should bring back.
const dropAfter = 2 * time.Minute

// DropAfterEnv names the wait, as state.SandboxDuration reads it, that an
// integration build's saver drops an entry after in place of dropAfter, so a
// test of a drop by a real saver need not wait it out. Nothing in a production
// build reads it.
const DropAfterEnv = "PORTAL_TEST_DROP_AFTER"

// drops judges when the entry of a session missing from the listings is
// dropped, and when it is owed a restore instead.
type drops struct {
	// after is dropAfter but in a test.
	after time.Duration
	// sightings is what the listings last said of each name.
	sightings map[string]sighting
	// lastJudged is when the last listing judged ended, zero for none yet. One
	// whose verdict couldn't be written is judged again.
	lastJudged time.Time
}

// verdict names the entries one poll drops, and those of a mass vanish, which
// it marks owed a restore.
type verdict struct {
	due, vanished []string
}

func newDrops() *drops {
	return &drops{after: state.SandboxDuration(DropAfterEnv, dropAfter), sightings: map[string]sighting{}}
}

// seen records what the listing says of each name, even when the poll goes no
// further: a name listed is not missing, and one no longer listed went between
// the two listings, whenever its entry is judged.
func (d *drops) seen(l listing) {
	for name, s := range d.sightings {
		if !l.names[name] && s.gone.IsZero() {
			s.gone = l.ended
			d.sightings[name] = s
		}
	}
	for name := range l.names {
		d.sightings[name] = sighting{shown: l.at}
	}
}

// judge gives the verdict on idx, the index as read under the commit lock: due
// are the entries whose names have stayed missing since a listing at least
// d.after before this one, but for a mass vanish's. It judges only the entries
// a drop may remove.
func (d *drops) judge(idx *sessionindex.Index, l listing, rule sessionindex.Rule) verdict {
	d.forget(idx)
	judged := droppable(idx, l, rule)
	missing := d.absences(judged, l)
	vanished := d.vanished(missing, len(judged))
	var v verdict
	for _, a := range missing {
		switch {
		case vanished[a.entry.Name]:
			v.vanished = append(v.vanished, a.entry.Name)
		case l.at.Sub(a.gone) >= d.after:
			v.due = append(v.due, a.entry.Name)
		}
	}
	return v
}

// absences is each of judged that l doesn't show. One whose creation no
// listing has shown went since the last listing judged, when the index held no
// entry for it.
func (d *drops) absences(judged []sessionindex.Entry, l listing) []absence {
	var missing []absence
	for _, e := range judged {
		if l.names[e.Name] {
			continue
		}
		s, sighted := d.sightings[e.Name]
		if !sighted || !s.gone.After(e.CreatedAt) {
			s = sighting{shown: d.lastJudged, gone: l.ended}
			d.sightings[e.Name] = s
		}
		missing = append(missing, absence{entry: e, sighting: s})
	}
	return missing
}

// forget drops the sighting of each missing name that says nothing of its
// entry in idx: there is none, or it was marked owed and is no more, so its
// session has been live since.
func (d *drops) forget(idx *sessionindex.Index) {
	maps.DeleteFunc(d.sightings, func(name string, s sighting) bool {
		e, recorded := idx.Lookup(name)
		return !recorded && !s.gone.IsZero() || s.vanished && !e.Owed
	})
}

// droppable is every entry of idx a drop may remove: one recording a creation
// of this boot, older than the listing, of a session not Portal's own, and
// owed no restore. One that may predate the boot, or is owed a restore, is
// kept for a restore to bring back, and one created since the listing was
// taken is newer than it. The hydrating flag plays no part: the owed mark and
// the boot already keep every unfinished restore, and a flag stuck up must not
// bring back a session the user closed.
func droppable(idx *sessionindex.Index, l listing, rule sessionindex.Rule) []sessionindex.Entry {
	return slices.DeleteFunc(idx.Entries(), func(e sessionindex.Entry) bool {
		return backend.IsPortalOwned(e.Name) || e.Owed || rule.MayPredateBoot(e) || !e.CreatedAt.Before(l.at.Truncate(time.Second))
	})
}

// landed records that v, the verdict on l, was written, having removed
// removed, and logs what it did.
func (d *drops) landed(v verdict, removed []sessionindex.Entry, l listing) {
	d.lastJudged = l.ended
	for _, name := range v.vanished {
		s := d.sightings[name]
		s.vanished = true
		d.sightings[name] = s
	}
	if len(v.vanished) > 0 {
		logger.Warn("drops-held", "op", "drops-held", "sessions", len(v.vanished),
			"detail", fmt.Sprintf("they went missing within %s of each other, or of one kept so before, so each is owed a restore rather than dropped", vanishWithin),
			"via", via)
	}
	for _, e := range removed {
		logger.Info("session dropped", "session", e.Name, "detail", fmt.Sprintf("missing from every listing for %s", l.at.Sub(d.sightings[e.Name].gone)), "via", via)
		delete(d.sightings, e.Name)
	}
}

func drop(idx *sessionindex.Index, names []string) {
	for _, name := range names {
		idx.Remove(name)
	}
}

// owe marks each of names, a mass vanish's, owed a restore and stopped at at,
// as a bootstrap marks the sessions that ended with their saver: Portal lists
// it as kept, any restore brings it back, and no saver drops it, this one or a
// later.
func owe(idx *sessionindex.Index, names []string, at time.Time) {
	for _, name := range names {
		idx.Owe(name, at)
	}
}
