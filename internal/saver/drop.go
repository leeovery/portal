package saver

import (
	"fmt"
	"time"

	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/sessionindex"
)

const (
	// dropAfter is how far apart two listings missing an entry's name must
	// be, with none showing it between them, before the entry is dropped. It
	// is long because a shutdown ends sessions one by one and can stall part
	// way, by 8 s in one measured, with the saver still running: a drop in
	// that time deletes a session the reboot should bring back.
	dropAfter = 2 * time.Minute
	// vanishWithin is how close together sessions must go missing to count as
	// going at once. It is far shorter than dropAfter, which a shutdown's
	// stalls set: a crash ends every session together, while a user may well
	// close several within two minutes, and none of those must come back.
	vanishWithin = 10 * time.Second
	// vanishFloor is the fewest sessions going at once that can be a mass
	// vanish.
	vanishFloor = 3
)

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
	// missing is when a listing first showed each judged entry's name
	// missing.
	missing map[string]time.Time
	// held is each entry a mass vanish keeps until it is listed again, by
	// name, as the index recorded it when held.
	held map[string]sessionindex.Entry
}

func newDrops() *drops {
	return &drops{after: sandboxDropAfter(dropAfter), missing: map[string]time.Time{}, held: map[string]sessionindex.Entry{}}
}

// seen takes each name the listing shows out of missing and held, even when
// the poll goes no further: a name listed is not missing, and an entry held
// that is listed again is judged as any other.
func (d *drops) seen(l listing) {
	for name := range l.names {
		delete(d.missing, name)
		delete(d.held, name)
	}
}

// judge returns the names of the entries of idx, the index as read under the
// commit lock, due to be dropped: those whose names have stayed missing since
// a listing at least d.after before this one. It judges only the entries a
// drop may remove, and not those held, and holds a mass vanish's instead.
func (d *drops) judge(idx *sessionindex.Index, l listing, rule sessionindex.Rule) []string {
	judged := d.judged(idx, l, rule)
	d.wait(judged, l)
	if gone, of := d.vanished(judged, l.at); len(gone) > 0 {
		d.hold(gone, of)
	}
	var due []string
	for _, e := range judged {
		if since, waiting := d.missing[e.Name]; waiting && l.at.Sub(since) >= d.after {
			due = append(due, e.Name)
		}
	}
	return due
}

// wait records when each of judged that l doesn't show first went missing,
// and forgets every other name.
func (d *drops) wait(judged []sessionindex.Entry, l listing) {
	missing := map[string]time.Time{}
	for _, e := range judged {
		if l.names[e.Name] {
			continue
		}
		missing[e.Name] = l.at
		if since, waiting := d.missing[e.Name]; waiting {
			missing[e.Name] = since
		}
	}
	d.missing = missing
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
	held := map[string]sessionindex.Entry{}
	var judged []sessionindex.Entry
	for _, e := range idx.Entries() {
		switch h, ok := d.held[e.Name]; {
		case ok && e.SameCreation(h.CreatedAt, h.PID):
			held[e.Name] = h
		case !backend.IsPortalOwned(e.Name) && !e.Owed && !rule.MayPredateBoot(e) && e.CreatedAt.Before(l.at.Truncate(time.Second)):
			judged = append(judged, e)
		}
	}
	d.held = held
	return judged
}

// vanished returns the entries of judged whose sessions went in a mass vanish,
// as of the listing at at, and none when there was none: at least vanishFloor,
// gone missing within vanishWithin of each other, and at least half of the of
// sessions there until then. One gone earlier, still waiting to be dropped,
// counts in neither. A zmx upgrade or a crash ends every session at once, and
// the next bootstrap restores them. Every poll asks, so looking back
// vanishWithin from at misses none.
func (d *drops) vanished(judged []sessionindex.Entry, at time.Time) (gone []sessionindex.Entry, of int) {
	of = len(judged)
	for _, e := range judged {
		switch since, missing := d.missing[e.Name]; {
		case missing && at.Sub(since) > vanishWithin:
			of--
		case missing:
			gone = append(gone, e)
		}
	}
	if len(gone) < vanishFloor || 2*len(gone) < of {
		return nil, of
	}
	return gone, of
}

// hold keeps each of gone, a mass vanish judged among of entries, until it is
// listed again.
func (d *drops) hold(gone []sessionindex.Entry, of int) {
	for _, e := range gone {
		d.held[e.Name] = e
		delete(d.missing, e.Name)
	}
	logger.Warn("drops-held", "op", "drops-held", "sessions", len(gone),
		"detail", fmt.Sprintf("%d of %d sessions went missing within %s of each other, so this saver drops none of them until each is listed again", len(gone), of, vanishWithin),
		"via", via)
}

// dropped logs each entry a landed write dropped, as of the listing at at,
// and ends its wait.
func (d *drops) dropped(removed []sessionindex.Entry, at time.Time) {
	for _, e := range removed {
		logger.Info("session dropped", "session", e.Name, "detail", fmt.Sprintf("missing from every listing for %s", at.Sub(d.missing[e.Name])), "via", via)
		delete(d.missing, e.Name)
	}
}

func drop(idx *sessionindex.Index, names []string) {
	for _, name := range names {
		idx.Remove(name)
	}
}
