package saver

import (
	"time"

	"github.com/leeovery/portal/internal/sessionindex"
)

const (
	// vanishWithin is how close together sessions must go to count as going at
	// once. It is far shorter than dropAfter, which a shutdown's stalls set: a
	// crash ends every session together, while a user may well close several
	// within two minutes, and none of those must come back.
	vanishWithin = 10 * time.Second
	// vanishFloor is the fewest sessions going at once that can be a mass
	// vanish.
	vanishFloor = 3
)

// sighting is what the listings last said of a name: shown is when the last to
// show it began, and gone when the first since then not to had ended, zero
// while the last does. The session went at some moment between the two, which
// can lie far apart: a poll waits out a slow history or a held lock, and none
// lists while a restore runs.
type sighting struct {
	shown, gone time.Time
	// vanished is that it went in a mass vanish, its entry marked owed: a
	// session found gone later may have gone with it.
	vanished bool
}

// together reports whether the sessions of s and o could have gone within
// vanishWithin of each other: nearer than the later was last shown after the
// earlier was found gone, they can't have.
func (s sighting) together(o sighting) bool {
	return s.shown.Sub(o.gone) <= vanishWithin && o.shown.Sub(s.gone) <= vanishWithin
}

// absence is an entry whose session is missing, and the sighting it went in.
type absence struct {
	entry sessionindex.Entry
	sighting
}

// vanished names each of missing, the absences among sessions entries a drop
// may remove, that belongs to a mass vanish: one of missing's own, or one
// already marked owed. A session that went together with one that belongs does
// too, since a crash's sessions can be found gone over several polls.
func (d *drops) vanished(missing []absence, sessions int) map[string]bool {
	belong := d.masses(missing, sessions)
	for _, s := range d.sightings {
		if s.vanished {
			belong = append(belong, s)
		}
	}
	in := map[string]bool{}
	for len(belong) > 0 {
		one := belong[0]
		belong = belong[1:]
		for _, a := range missing {
			if !in[a.entry.Name] && a.together(one) {
				in[a.entry.Name] = true
				belong = append(belong, a.sighting)
			}
		}
	}
	return in
}

// masses returns the sighting of each session of each mass vanish in missing:
// vanishFloor of them or more, that could all have gone within vanishWithin,
// and at least half of the sessions there until then, one gone earlier
// counting in neither. A vanish is judged once, on the poll that finds the last
// of it gone: judged again, sessions that went too few would become half of
// those left as others ended.
func (d *drops) masses(missing []absence, sessions int) []sighting {
	var all []sighting
	for _, first := range missing {
		var gone []sighting
		there, news := sessions, false
		for _, a := range missing {
			switch {
			case a.gone.Before(first.gone):
				there--
			case a.shown.Sub(first.gone) <= vanishWithin:
				gone = append(gone, a.sighting)
				news = news || a.gone.After(d.lastJudged)
			}
		}
		if news && len(gone) >= vanishFloor && 2*len(gone) >= there {
			all = append(all, gone...)
		}
	}
	return all
}
