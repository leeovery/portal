package saver

import (
	"fmt"
	"maps"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/sessionindex"
)

// dropAfter is how far apart two listings missing an entry's name must be,
// with none showing it between them, before the entry is dropped. It is long
// because a shutdown ends sessions one by one and can stall part way, by 8 s in
// one measured, with the saver still running: a drop in that time deletes a
// session the reboot should bring back.
const dropAfter = 2 * time.Minute

// DropAfterEnv names the wait, as time.ParseDuration reads it, that an
// integration build's saver drops an entry after in place of dropAfter, so a
// test of a drop by a real saver need not wait it out. Nothing in a production
// build reads it.
const DropAfterEnv = "PORTAL_TEST_DROP_AFTER"

// drops judges when the entry of a session missing from the listings is
// dropped.
type drops struct {
	// after is dropAfter but in a test.
	after time.Duration
	// sightings is what the listings last said of each name.
	sightings map[string]sighting
	// lastJudged is when the last listing judged ended, zero for none yet.
	lastJudged time.Time
	// held is each entry a mass vanish keeps until it is listed again, by
	// name, as the index recorded it when held.
	held map[string]absence
}

func newDrops() *drops {
	return &drops{after: sandboxDropAfter(dropAfter), sightings: map[string]sighting{}, held: map[string]absence{}}
}

// seen records what the listing says of each name, even when the poll goes no
// further: a name listed is not missing, an entry held that is listed again is
// judged as any other, and a name no longer listed went between the two
// listings, whenever its entry is judged.
func (d *drops) seen(l listing) {
	for name, s := range d.sightings {
		if !l.names[name] && s.gone.IsZero() {
			s.gone = l.ended
			d.sightings[name] = s
		}
	}
	for name := range l.names {
		d.sightings[name] = sighting{shown: l.at}
		delete(d.held, name)
	}
}

// judge returns the names of the entries of idx, the index as read under the
// commit lock, due to be dropped: those whose names have stayed missing since
// a listing at least d.after before this one. It judges only the entries a
// drop may remove, and not those held, and holds a mass vanish's instead.
func (d *drops) judge(idx *sessionindex.Index, l listing, rule sessionindex.Rule) []string {
	judged := d.judged(idx, l, rule)
	missing := d.absences(judged, l)
	d.hold(d.vanished(missing, len(judged)))
	d.lastJudged = l.ended
	d.forget(idx)
	var due []string
	for _, a := range missing {
		if _, held := d.held[a.entry.Name]; !held && l.at.Sub(a.gone) >= d.after {
			due = append(due, a.entry.Name)
		}
	}
	return due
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

// forget drops the sighting of each missing name idx holds no entry for. It
// decides nothing, and only keeps sightings from growing for as long as the
// saver runs.
func (d *drops) forget(idx *sessionindex.Index) {
	maps.DeleteFunc(d.sightings, func(name string, s sighting) bool {
		_, recorded := idx.Lookup(name)
		return !recorded && !s.gone.IsZero()
	})
}

// judged is every entry of idx a drop may remove that is not held: one
// recording a creation of this boot, older than the listing, of a session not
// Portal's own, and owed no restore. One that may predate the boot, or is
// owed a restore, is kept for the next bootstrap to restore, and one created
// since the listing was taken is newer than it. The hydrating flag plays no
// part: the owed mark and the boot already keep every unfinished restore, and
// a flag stuck up must not bring back a session the user closed. A held entry
// the index no longer records with the creation it was held at is let go.
func (d *drops) judged(idx *sessionindex.Index, l listing, rule sessionindex.Rule) []sessionindex.Entry {
	held := map[string]absence{}
	var judged []sessionindex.Entry
	for _, e := range idx.Entries() {
		h, ok := d.held[e.Name]
		if ok && e.SameCreation(h.entry.CreatedAt, h.entry.PID) {
			held[e.Name] = h
			continue
		}
		if ok {
			// What the listings said was of the creation held.
			delete(d.sightings, e.Name)
		}
		if !backend.IsPortalOwned(e.Name) && !e.Owed && !rule.MayPredateBoot(e) && e.CreatedAt.Before(l.at.Truncate(time.Second)) {
			judged = append(judged, e)
		}
	}
	d.held = held
	return judged
}

// hold keeps each of gone, a mass vanish's, until it is listed again.
func (d *drops) hold(gone []absence) {
	if len(gone) == 0 {
		return
	}
	for _, a := range gone {
		d.held[a.entry.Name] = a
	}
	logger.Warn("drops-held", "op", "drops-held", "sessions", len(gone),
		"detail", fmt.Sprintf("they went missing within %s of each other, or of one already held, so this saver drops none of them until each is listed again", vanishWithin),
		"via", via)
}

// dropped logs each entry a landed write dropped, as of the listing at at,
// and ends its wait.
func (d *drops) dropped(removed []sessionindex.Entry, at time.Time) {
	for _, e := range removed {
		logger.Info("session dropped", "session", e.Name, "detail", fmt.Sprintf("missing from every listing for %s", at.Sub(d.sightings[e.Name].gone)), "via", via)
		delete(d.sightings, e.Name)
	}
}

func drop(idx *sessionindex.Index, names []string) {
	for _, name := range names {
		idx.Remove(name)
	}
}
