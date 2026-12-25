package saver

import (
	"fmt"
	"time"

	"github.com/leeovery/portal/internal/state"
)

const (
	// vanishWithin is how close together things must go to count as going at
	// once. It is far shorter than dropAfter, which a shutdown's stalls set: a
	// crash ends every session together, while a user may well close several
	// within two minutes, and none of those must come back.
	vanishWithin = 10 * time.Second
	// vanishFloor is the fewest things going at once that can be a mass vanish.
	vanishFloor = 3
)

// vanishedDetail says, in a log line, why a mass vanish's are kept.
var vanishedDetail = fmt.Sprintf("they went missing within %s of each other, or of one kept so before", vanishWithin)

// watch judges when a thing the saver keeps something for, a session or the
// program in one, has gone for good: once it has stayed missing for after, and
// not in a mass vanish, which is a crash or a shutdown rather than the user.
type watch[K comparable] struct {
	// after is dropAfter but in a test.
	after time.Duration
	// sightings is what the looks last said of each.
	sightings map[K]sighting
	// lastJudged is when the last look judged ended, zero for none yet. One
	// whose verdict couldn't be written is judged again.
	lastJudged time.Time
}

func newWatch[K comparable]() watch[K] {
	return watch[K]{after: state.SandboxDuration(DropAfterEnv, dropAfter), sightings: map[K]sighting{}}
}

// sighting is what the looks last said of a thing: shown is when the last to
// show it began, and gone when the first since then not to had ended, zero
// while the last does. It went at some moment between the two, which can lie
// far apart: a poll waits out a slow history or a held lock, and none looks
// while a restore runs.
type sighting struct {
	shown, gone time.Time
	// vanished is that it went in a mass vanish, and is kept for it: one found
	// gone later may have gone with it.
	vanished bool
}

// together reports whether s and o could have gone within vanishWithin of each
// other: nearer than the later was last shown after the earlier was found
// gone, they can't have.
func (s sighting) together(o sighting) bool {
	return s.shown.Sub(o.gone) <= vanishWithin && o.shown.Sub(s.gone) <= vanishWithin
}

// absence is a thing that is missing, and the sighting it went in.
type absence[K comparable] struct {
	key K
	sighting
}

// verdict names what one look finds gone for good, and what went in a mass
// vanish, which is kept.
type verdict[K comparable] struct {
	due, vanished []K
}

// shows records that a look begun at at shows k, which is not missing.
func (w *watch[K]) shows(k K, at time.Time) { w.sightings[k] = sighting{shown: at} }

// lacks records that a look ended at ended doesn't show k, when it is the
// first not to: k went between it and the look before.
func (w *watch[K]) lacks(k K, ended time.Time) {
	if s := w.sightings[k]; s.gone.IsZero() {
		s.gone = ended
		w.sightings[k] = s
	}
}

// judge gives the verdict of a look begun at at that finds missing gone, among
// there things that could be.
func (w *watch[K]) judge(missing []absence[K], there int, at time.Time) verdict[K] {
	vanished := w.vanished(missing, there)
	var v verdict[K]
	for _, a := range missing {
		switch {
		case vanished[a.key]:
			v.vanished = append(v.vanished, a.key)
		case at.Sub(a.gone) >= w.after:
			v.due = append(v.due, a.key)
		}
	}
	return v
}

// landed records that v, the verdict of a look that ended at ended, was
// carried out, at least for what it keeps.
func (w *watch[K]) landed(v verdict[K], ended time.Time) {
	w.lastJudged = ended
	for _, k := range v.vanished {
		s := w.sightings[k]
		s.vanished = true
		w.sightings[k] = s
	}
}

// vanished names each of missing, the absences among there things, that
// belongs to a mass vanish: one of missing's own, or one already kept for it.
// One that went together with one that belongs does too, since a crash's can be
// found gone over several polls.
func (w *watch[K]) vanished(missing []absence[K], there int) map[K]bool {
	belong := w.masses(missing, there)
	for _, s := range w.sightings {
		if s.vanished {
			belong = append(belong, s)
		}
	}
	in := map[K]bool{}
	for len(belong) > 0 {
		one := belong[0]
		belong = belong[1:]
		for _, a := range missing {
			if !in[a.key] && a.together(one) {
				in[a.key] = true
				belong = append(belong, a.sighting)
			}
		}
	}
	return in
}

// masses returns the sighting of each member of each mass vanish in missing:
// vanishFloor of them or more, that could all have gone within vanishWithin,
// and at least half of the things there until then, one gone earlier counting
// in neither. A vanish is judged once, on the poll that finds the last of it
// gone: judged again, ones that went too few would become half of those left
// as others ended.
func (w *watch[K]) masses(missing []absence[K], there int) []sighting {
	var all []sighting
	for _, first := range missing {
		var gone []sighting
		still, news := there, false
		for _, a := range missing {
			switch {
			case a.gone.Before(first.gone):
				still--
			case a.shown.Sub(first.gone) <= vanishWithin:
				gone = append(gone, a.sighting)
				news = news || a.gone.After(w.lastJudged)
			}
		}
		if news && len(gone) >= vanishFloor && 2*len(gone) >= still {
			all = append(all, gone...)
		}
	}
	return all
}
