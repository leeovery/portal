package tui

import (
	"cmp"
	"path"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/project"
)

// groupsChange is a group come or gone elsewhere: any, or the one a prompt is of, and as
// often as not the one shown alone. Now and then every project there can be is put in one,
// or in none.
func (w *walk) groupsChange() {
	c := &w.stored.catalog
	if w.asked == "" && w.IntN(3) == 0 {
		name := []string{"acme", "Lumen", ""}[w.IntN(3)]
		w.say("every project is in %q now", name)
		for _, dir := range []string{acmeAPI, acmeSite, lumenApp, notes} {
			if w.stored.at(dir) < 0 {
				c.Projects = append(c.Projects, project.Project{Path: dir, Name: path.Base(dir), LastUsed: w.hand.now})
			}
			*c = c.Grouped(dir, name, project.SpelledDirKey)
		}
		return
	}
	name := cmp.Or(w.asked, []string{"acme", "Lumen", "spare"}[w.IntN(3)])
	if w.asked == "" && w.only != nil && w.IntN(2) == 0 {
		name = cmp.Or(*w.only, name)
	}
	if _, there := groupIn(*c, name); there {
		w.say("there is no %s now", name)
		*c = c.GroupDeleted(name)
		return
	}
	w.say("there is a group %s now", name)
	*c = c.GroupAdded(name)
	if n := len(c.Projects); n > 0 && name != "spare" {
		*c = c.Grouped(c.Projects[w.IntN(n)].Path, name, project.SpelledDirKey)
	}
}

// followGroups notes which groups have gone by none of the user's doing.
func (w *walk) followGroups() {
	there := func(name string) bool { _, there := groupIn(w.catalog, name); return there }
	if w.only != nil && !there(*w.only) && (*w.only != "" || len(w.catalog.Groups) == 0) {
		if !slices.Contains(w.failures.untold, error(aloneGone{*w.only})) {
			w.failf("%q has gone from the list alone, and nothing is to be told of it", *w.only)
		}
		w.only = nil
		w.tally["alone, gone elsewhere"]++
	}
	w.gone = w.gone || w.asked != "" && !there(w.asked)
}

// followHidden notes the groups come to be hidden since hidden were, or gone, by none of the
// user's doing: each that is has folded. high is what was highlighted.
func (w *walk) followHidden(hidden []string, high lineID) {
	for _, g := range w.catalog.Groups {
		switch heading, was := groupLine(g.Name), slices.Contains(hidden, g.Name); {
		case g.Hidden && !was:
			delete(w.lookedIn, heading)
			w.tally["groups hidden elsewhere"]++
			if high.kind == lineSession && w.frame().high == heading && w.headingOf(high) == heading {
				w.tally["groups hidden elsewhere, highlighted"]++
			}
		case !g.Hidden && was:
			w.tally["groups shown elsewhere"]++
		}
	}
	for heading := range w.lookedIn {
		if !slices.ContainsFunc(w.catalog.Groups, func(g project.Group) bool { return groupLine(g.Name) == heading }) {
			delete(w.lookedIn, heading)
		}
	}
}

func (w *walk) isHidden(heading lineID) bool {
	return slices.ContainsFunc(w.catalog.Groups, func(g project.Group) bool { return g.Hidden && groupLine(g.Name) == heading })
}

// isFolded is whether the group heading is of is folded away.
func (w *walk) isFolded(heading lineID) bool {
	return !w.lookedIn[heading] && (w.isHidden(heading) || w.folds[heading])
}

// stand is how heading does.
func (w *walk) stand(heading lineID) stands {
	if heading == killedLine {
		return stands{folded: !w.killedOpen}
	}
	return stands{w.isHidden(heading), w.isFolded(heading)}
}

// probeHide presses h on a copy, and holds it to having hidden the group highlighted if the
// user saw it shown, or shown it if they saw it hidden, and nothing where that is so by now.
func (w *walk) probeHide(is frame) {
	group := groupOf(w.highlighted())
	if is.typing || is.form == previewWhole || w.resting() || group == "" || !w.sessionList.byGroup() || w.beingNamed() != nil {
		return
	}
	hider, copied := &groupHiderStub{}, w.Model
	copied.groupEditor = hider
	m, _ := pressKeys(copied, keyH)
	for _, save := range m.saves {
		<-save.ended
	}
	hides, changes := w.hidesFrom(group)
	heading := groupLine(group)
	if got := slices.ContainsFunc(m.hiddenGroups(), func(g string) bool { return groupLine(g) == heading }); got != hides || len(hider.asked) > 0 != changes || idOf(m.highlighted()) != heading {
		w.failf("h left %q hidden %v, asking for %q, the highlight on %v; want it hidden %v", group, got, hider.asked, idOf(m.highlighted()), hides)
	}
	if !changes {
		w.tally["h on a group changed elsewhere"]++
	}
}

// hidesFrom is whether h is to hide group, as the user saw that, and whether it changes
// anything.
func (w *walk) hidesFrom(group string) (hides, changes bool) {
	now := w.stand(groupLine(group))
	hides = !w.pictured(w.frame()).seen(groupLine(group), now).hidden
	return hides, hides != now.hidden
}

// requireHeadings holds each group's heading on m's list to saying whether that is hidden,
// and to being folded or open as it is to be, folded or opened since if it is turned.
func (w *walk) requireHeadings(m Model, turned lineID) {
	w.Helper()
	for _, item := range m.sessionList.items {
		h, ok := item.(HeadingItem)
		if !ok || h.id.kind != lineGroup {
			continue
		}
		if want := w.isFolded(h.id) != (h.id == turned); h.folded != want || h.hidden != w.isHidden(h.id) {
			w.failf("%q is folded %v and hidden %v, want %v and %v", h.Group, h.folded, h.hidden, want, w.isHidden(h.id))
		}
	}
}

// goesToHidden puts the list by group and goes to a hidden group's heading there, one hidden
// elsewhere if none is, reporting whether it got to one.
func (w *walk) goesToHidden() bool {
	if w.filtered() || w.typing() || w.multiSelectMode || w.beingNamed() != nil {
		return false
	}
	for tries := 40; tries > 0 && w.heard() && !w.covered() && !w.whole(); tries-- {
		switch high := w.frame().high; {
		case w.sessionListMode != prefs.ModeByGroup:
			w.steps()
		case w.isHidden(high) && !w.resting():
			return true
		case w.groupHere() != "" && !w.hiddenShown():
			if len(w.saves) > 0 {
				return false // It might be shown whatever is stored.
			}
			w.turnsElsewhere(w.groupHere())
		default:
			w.arrowBy(lineDown)
		}
		w.waits(100 * time.Millisecond)
	}
	return false
}

// hiddenShown is whether the list, by group, has a hidden group's heading.
func (w *walk) hiddenShown() bool { return slices.ContainsFunc(w.frame().lines, w.isHidden) }

// onHidden is one of what the rules have of the hidden group highlighted.
func (w *walk) onHidden() {
	group := groupOf(w.highlighted())
	switch w.IntN(7) {
	case 0: // Changed elsewhere with a key on its way.
		if w.IntN(2) == 0 {
			w.pressFold(keyEnter)
		}
		if w.turnsElsewhere(group); w.groupHere() != group {
			return
		}
		if w.IntN(2) == 0 && w.frame().high == groupLine(group) {
			w.pressFold(keyEnter)
			return
		}
		w.hidesHere(group)
	case 1: // Alone, shown again and maybe hidden.
		if w.goesAlone(); w.isAlone(group) && w.groupHere() == group {
			w.hidesTwice(group)
		}
	case 2: // Folded again.
		w.pressFold(keyEnter)
		w.pressFold(keyEnter)
	case 3: // Shown, looked in or not, and maybe hidden again.
		if w.IntN(3) > 0 {
			w.looksInto(group)
		}
		if w.groupHere() == group {
			w.hidesTwice(group)
		}
	case 4: // Shown looked in, and then hidden elsewhere from under the highlight.
		w.looksInto(group)
		if w.groupHere() == group {
			w.hidesHere(group)
			w.arrowBy(lineDown)
			w.turnsElsewhere(group)
		}
	default: // Left from a session of it for another order.
		w.looksInto(group)
		w.steps()
	}
}

// looksInto opens the hidden group highlighted, if it is folded, and goes to the first of its
// sessions.
func (w *walk) looksInto(group string) {
	if w.isFolded(groupLine(group)) {
		w.pressFold(keyEnter)
	}
	w.arrowBy(lineDown)
}

// hidesTwice is h on a line of group, and as often as not again.
func (w *walk) hidesTwice(group string) {
	w.hidesHere(group)
	if w.IntN(2) == 0 {
		w.hidesHere(group)
	}
}

// goesAlone has the group highlighted shown alone, on the groups card.
func (w *walk) goesAlone() {
	if w.opensGroups(); w.modal == modalGroups && !w.showsAlone() {
		w.keyed(keyEsc, 1)
	}
}

// groupHere is the group h is for on the line highlighted, none in a rest.
func (w *walk) groupHere() string {
	if w.resting() || !w.sessionList.byGroup() {
		return ""
	}
	return groupOf(w.highlighted())
}

// hidesElsewhere has another picker hide or show a group, as often as not that of the line
// highlighted, whatever is up but the prompt over one.
func (w *walk) hidesElsewhere() {
	group := []string{"acme", "Lumen"}[w.IntN(2)]
	if on := groupOf(w.highlighted()); w.IntN(2) == 0 {
		group = cmp.Or(on, group)
	}
	if w.asked == "" {
		w.turnsElsewhere(group)
	}
}

// turnsElsewhere has another picker hide group, or show it.
func (w *walk) turnsElsewhere(group string) {
	c := &w.stored.catalog
	g, there := groupIn(*c, group)
	if !there {
		return
	}
	w.say("%s is hidden elsewhere, %v", g.Name, !g.Hidden)
	*c = c.GroupHidden(g.Name, !g.Hidden)
	w.lands(w.readProjects())
}

// looksIn notes heading, folded or opened by the user, where it is a hidden group's.
func (w *walk) looksIn(heading lineID) {
	switch open := w.lookedIn[heading]; {
	case !w.isHidden(heading):
		delete(w.lookedIn, heading)
	case open:
		delete(w.lookedIn, heading)
		w.tally["hidden groups folded"]++
	default:
		w.lookedIn[heading] = true
		w.tally["hidden groups looked in"]++
	}
}

// hidesHere is h on a line of group, which is refused while one is being named.
func (w *walk) hidesHere(group string) {
	heading, want, was := groupLine(group), "hide "+group, w.frame().high
	refused := w.beingNamed() != nil
	hides, changes := w.hidesFrom(group)
	switch {
	case refused:
		heading = was
	case !changes:
		want = ""
		w.tally["h on a group changed elsewhere"]++
	case hides:
		w.hidesOne(group)
		w.tally["groups hidden by h"]++
	default:
		want = "show " + group
		w.tally["hidden groups shown by h"]++
		if w.lookedIn[heading] {
			w.tally["groups looked in shown by h"]++
		}
		if w.isAlone(group) {
			w.tally["hidden groups shown by h, alone"]++
		}
	}
	w.asks(want, func() { w.chooses("h on "+group+", to "+want, keyH) })
	if !refused {
		w.forget()
	}
	if got := w.frame().high; got != heading {
		w.failf("h on %v left the highlight on %v, want %v", was, got, heading)
	}
	if heading == groupLine(group) {
		w.foldedIn = lineID{}
	}
}

// leavesHidden holds the highlight, which was on the line on by group in before, to the first
// session by most recent, now that the list is in another order and that has no line of on:
// each order between was stepped through, that the first.
func (w *walk) leavesHidden(on lineID, before Model) {
	w.Helper()
	is := w.frame()
	if before.sessionListMode != prefs.ModeByGroup || w.sessionListMode == prefs.ModeByGroup || on == (lineID{}) || is.typing {
		return
	}
	now := w.Model
	w.Model, _ = pressKeys(before, keyS)
	next := w.frame()
	gone := w.lineOf(next, on) == (lineID{})
	w.Model = now
	first := slices.IndexFunc(next.lines, func(id lineID) bool { return id.kind == lineSession })
	if !gone || first < 0 {
		return
	}
	if want := w.lineOf(is, next.lines[first]); is.high != want {
		w.failf("from %v, in no line of the orders since, the highlight went to %v, want %v", on, is.high, want)
	}
	if on.kind == lineSession {
		w.tally["orders left from a hidden group"]++
	}
	if w.sessionListMode != prefs.ModeMostRecent {
		w.tally["orders left from a hidden group by tap or shift+tab"]++
	}
}

// requireOnly holds the list to the group shown alone: nothing but its sessions, and
// each of those on a line or folded into one.
func (w *walk) requireOnly() {
	w.Helper()
	if w.alone.on != (w.only != nil) || w.only != nil && !w.alone.is(*w.only) {
		w.failf("alone is %+v, want one %v", w.alone, w.only != nil)
	}
	if w.only == nil || w.sessionList.searching() {
		return
	}
	f := w.frame()
	for _, row := range w.sessionList.all {
		in := project.SameGroup(row.Place.Group, *w.only)
		if shown := f.has(row.lineID()); shown && !in || in && w.lineOf(f, row.lineID()) == (lineID{}) {
			w.failf("%s, of %q, is on the list %v, with %q alone", row.Session.Name, row.Place.Group, shown, *w.only)
		}
	}
	if !w.covered() && f.form != previewWhole && !w.saidOver() && !strings.Contains(bandText(w.Model), "Showing ") {
		w.failf("nothing says that only %q is shown: the band is %q", *w.only, bandText(w.Model))
	}
}

func (w *walk) isAlone(group string) bool { return w.only != nil && project.SameGroup(*w.only, group) }

// hidesOne notes the user's hiding of group, which is refused while one is being named.
func (w *walk) hidesOne(group string) {
	if w.beingNamed() == nil {
		delete(w.lookedIn, groupLine(group))
	}
	if w.isAlone(group) && w.beingNamed() == nil {
		w.only = nil
		w.tally["alone, hidden"]++
	}
}

// goesOver holds the highlight, the user having had other groups shown, to its line held
// where that is on the list is, else to the heading on it had folded into, and to the
// first session where neither is there.
func (w *walk) goesOver(held, on lineID, is frame) {
	w.Helper()
	want, stops := cmp.Or(w.lineOf(is, held), w.lineOf(is, on)), is.stops()
	if want == (lineID{}) && len(stops) > 0 {
		want = stops[max(slices.IndexFunc(stops, func(id lineID) bool { return id.kind == lineSession }), 0)]
	}
	if is.cursor != want {
		w.failf("from %v, with other groups shown, the highlight went to %v, want %v", held, is.cursor, want)
	}
}

// showsEvery is Esc with one group alone, or on what is said over its band, which it
// takes down alone.
func (w *walk) showsEvery() {
	if w.closesBeside() {
		return
	}
	is := w.frame()
	held, over := cmp.Or(w.foldedIn, is.cursor), w.flashed() || w.failing() && w.escaped == ""
	w.say("esc, with %q alone, something said over it %v", *w.only, over)
	w.escs()
	now := w.frame()
	if !over {
		w.only = nil
		w.goesOver(held, is.cursor, now)
		w.tally["every group shown"]++
	}
	w.chose(is, now, lineID{})
	w.noteFold(is, now)
}

// opensGroups opens the groups card, for which finding leaves no key.
func (w *walk) opensGroups() {
	is, on := w.frame(), ""
	switch {
	case w.only != nil:
		on = groupKey(*w.only)
	case slices.Contains([]lineKind{lineSession, lineGroup}, idOf(w.highlighted()).kind): // None of a state, nor of what is killed.
		on = groupKey(groupOf(w.highlighted()))
	}
	w.say("g")
	w.send(keyG)
	if w.sessionList.searching() {
		w.requireStack()
		w.viewed(is, w.frame())
		return
	}
	w.goesUnder(is)
	w.opensCard(modalGroups)
	rows := w.foldersShown()
	w.cards.asked(rows)
	if w.cards.near = true; slices.Contains(rows.dirs, on) {
		w.cards.at = on
	}
	w.requireFolder()
}

// showsHidden has every hidden group shown again, on the card.
func (w *walk) showsHidden() {
	if w.opensGroups(); w.modal != modalGroups {
		return
	}
	w.groups.list.at, w.cards.at = everyGroupKey, everyGroupKey
	w.keyed(keyH, 0)
	w.keyed(keyEsc, 1)
}

func (w *walk) inGroups() {
	was := w.foldersShown()
	switch n := w.IntN(20); {
	case n < 2:
		w.keyed(keyEsc, 1)
		return
	case n < 8:
		by := []move{lineUp, lineDown, lineDown, pageUp, pageDown}[w.IntN(5)]
		w.cards.step(was, by, w.hand.now)
		w.keyed(walkKeys[by], 0)
	case n < 11:
		w.tapsGroup(was)
	case n < 14:
		w.hidesOnCard()
	case n < 16:
		if w.asksToDelete(was) {
			return
		}
	default:
		if w.showsAlone() {
			return
		}
	}
	w.requireStack()
	w.cards.own(was, w.foldersShown())
	w.requireFolder()
}

// acted is the row the card's keys act on, false for none.
func (w *walk) acted() (groupRow, bool) {
	rows := w.groupRows()
	i := slices.Index(groupRowKeys(rows), w.cards.acts(w.hand.now))
	if i < 0 {
		return groupRow{}, false
	}
	return rows[i], true
}

// showsAlone is Enter on the card, reporting whether that closed it.
func (w *walk) showsAlone() bool {
	row, ok := w.acted()
	if !ok {
		w.keyed(keyEnter, 0)
		return false
	}
	on := w.frame().cursor
	held := cmp.Or(w.foldedIn, on)
	if w.only = &row.name; row.every {
		w.only = nil
	}
	was := w.frame()
	w.keyed(keyEnter, 1)
	is := w.frame()
	w.goesOver(held, on, is)
	if heading := groupLine(row.name); !row.every {
		if w.isHidden(heading) {
			w.lookedIn[heading] = true
		}
		if w.foldsShown()[heading] || w.isFolded(heading) {
			w.failf("%q is folded, though asked for", row.name)
		}
	}
	if slices.Equal(was.lines, is.lines) && !was.samePlaces(is) {
		w.tally["alone, every line the same"]++
	}
	w.tally["groups shown alone"]++
	return true
}

func (w *walk) tapsGroup(is folders) {
	was, x, y := w.frame(), w.IntN(w.termWidth), w.IntN(w.termHeight)
	want := w.cards.tapped(is, x, y, w.hand.now)
	w.say("a tap at %d, %d on the groups, for %q", x, y, want)
	w.send(tea.MouseClickMsg{X: x, Y: y, Button: tea.MouseLeft})
	w.send(tea.MouseReleaseMsg{X: x, Y: y, Button: tea.MouseLeft})
	w.choseBehind(was, w.frame()) // It may have answered a failure, which goes from over the list.
	if want != "" {
		w.cards.at, w.cards.rested = want, time.Time{}
		w.tally["groups tapped"]++
	}
}

// asks holds what press does to having asked the store for want, or for nothing while a
// group is being named.
func (w *walk) asks(want string, press func()) {
	w.Helper()
	if w.beingNamed() != nil {
		want = ""
	}
	before := len(w.stored.changes())
	press()
	if got := strings.Join(w.stored.changes()[before:], ", "); got != want {
		w.failf("the store was asked %q, want %q", got, want)
	}
}

func (w *walk) hidesOnCard() {
	want := ""
	switch row, ok := w.acted(); {
	case !ok:
	case row.every && len(w.hiddenGroups()) > 0:
		want = "show every group"
	case row.aGroup() && row.hidden:
		want = "show " + row.name
	case row.aGroup():
		want = "hide " + row.name
		w.hidesOne(row.name)
	}
	w.asks(want, func() { w.keyed(keyH, 0) })
}

// asksToDelete is d on the card, reporting whether it asks first.
func (w *walk) asksToDelete(was folders) bool {
	row, ok := w.acted()
	if !ok || !row.aGroup() || w.beingNamed() != nil {
		w.keyed(press('d'), 0)
		return false
	}
	w.cards.under = &was
	w.keyed(press('d'), 0)
	w.opensCard(modalRemove)
	w.asked, w.gone = row.name, false
	return true
}

func (w *walk) inGroupRemoval() {
	asked := w.asked
	switch w.IntN(5) {
	case 0:
		w.keyed([]tea.KeyPressMsg{press('k'), press('d'), keyEnter, keyTab}[w.IntN(4)], 0)
	case 1:
		w.asked = ""
		w.keyed(keyEsc, 1)
	default:
		w.asked = ""
		want := "delete " + asked
		switch {
		case w.gone:
			want = ""
			w.tally["prompts of a group gone"]++
		case w.isAlone(asked) && w.beingNamed() == nil:
			w.only = nil
		}
		w.asks(want, func() { w.keyed(press('y'), 1) })
		if len(w.catalog.Groups) == 0 {
			w.only = nil // With no group at all, those in none are every session.
		}
		w.tally["groups deleted"]++
	}
	w.requireStack()
}
