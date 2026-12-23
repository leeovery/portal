package saver

import (
	"maps"
	"slices"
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
}

// absence is an entry whose session is missing, and the sighting it went in.
type absence struct {
	entry sessionindex.Entry
	sighting
}

// together reports whether the sessions of a and b could have gone within
// vanishWithin of each other: nearer than the later was last shown after the
// earlier was found gone, they can't have.
func (a absence) together(b absence) bool {
	return a.shown.Sub(b.gone) <= vanishWithin && b.shown.Sub(a.gone) <= vanishWithin
}

// vanished returns each of missing, the absences among sessions entries a drop
// may remove, that belongs to a mass vanish: one of missing's own, or the one
// held. A session that went together with one that belongs does too, since a
// crash's sessions can be found gone over several polls. A zmx upgrade or a
// crash ends every session at once, and the next bootstrap restores them.
func (d *drops) vanished(missing []absence, sessions int) []absence {
	belong := slices.Concat(slices.Collect(maps.Values(d.held)), d.masses(missing, sessions))
	in := map[string]bool{}
	var gone []absence
	for len(belong) > 0 {
		one := belong[0]
		belong = belong[1:]
		for _, a := range missing {
			if !in[a.entry.Name] && a.together(one) {
				in[a.entry.Name] = true
				gone, belong = append(gone, a), append(belong, a)
			}
		}
	}
	return gone
}

// masses returns the sessions of each mass vanish in missing: vanishFloor of
// them or more, that could all have gone within vanishWithin, and at least half
// of the sessions there until then, one gone earlier counting in neither. A
// vanish is judged once, on the poll that finds the last of it gone: judged
// again, sessions that went too few would become half of those left as others
// ended.
func (d *drops) masses(missing []absence, sessions int) []absence {
	var all []absence
	for _, first := range missing {
		var gone []absence
		there, news := sessions, false
		for _, a := range missing {
			switch {
			case a.gone.Before(first.gone):
				there--
			case a.shown.Sub(first.gone) <= vanishWithin:
				gone = append(gone, a)
				news = news || a.gone.After(d.lastJudged)
			}
		}
		if news && len(gone) >= vanishFloor && 2*len(gone) >= there {
			all = append(all, gone...)
		}
	}
	return all
}
