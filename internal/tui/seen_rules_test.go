package tui

import (
	"maps"
	"slices"
	"time"
)

// What a key or a tap means on a list that moves under the user. The hand below
// is written from these rules, not from the code, and the walk holds the picker to
// it.
//
//  1. A change that is none of the user's doing leaves a picture of the list it
//     replaced: what each line stood for, which were on screen, which sessions were asleep,
//     and which headings were folded or a hidden group's. It is forgotten 300 ms after it
//     was replaced, always, and the oldest one left is the one read. Nothing acts through
//     it but by what a line stood for, and only on what is a line of the list now. A mark
//     that spins turning is no change, nor is the terminal turning between light and dark:
//     neither leaves a picture, nor begins or ends anything.
//  2. What covers the list, a prompt, help or a card, hides changes,
//     not what was last seen. As it closes, the list as it was last drawn is the
//     picture replaced at that moment, if it differs from the list now. That is
//     judged before the closing key does anything more. What the picker opens on
//     covers a list nobody has seen, so it leaves no picture, only the line that was
//     highlighted as it opened.
//  3. A key of the user's that gives them another list, a filter, an order (by s, or Tab
//     on the list, or back by Shift+Tab), a fold, a group hidden, shown or shown alone,
//     or a rename, forgets every picture there is. So does taking a filter away, and Esc
//     taking down the band that tells of a stop. The first Esc over the list on a failure
//     still being told does none of what it is for otherwise, and any after it does. Over
//     the whole-screen preview Esc is only ever the way back, as the list goes on telling
//     of it. With the preview beside the list Esc, but for that first one and in the find
//     box, only ever closes the preview, whatever else it is for: that, and opening it,
//     gives them another list.
//  4. The keys that act on the highlight act on its line. They rest for 300 ms once
//     anything but the user has moved it: a change, or one behind a cover, from when that
//     closes. Enter in a pick opens those marked, whatever is highlighted, and rested or
//     not, and z and k on the list act on those too, but for any the key is no use on.
//     Of one marked they ask, or don't, as of one highlighted outside a pick. Of more z
//     snoozes those that run, which it always asks first, or where every one is asleep
//     wakes them all, asking nothing, and k asks where any of them is at work, or may be.
//     Esc there goes back to the pick as it was, and y ends it. Those acted on unasked end
//     it too, and the keys rest from then: another z or k was for them, not for what is
//     highlighted.
//     Space is one that rests, to close the preview beside the list too. They rest too as
//     the first list is drawn of a picker that opens on the session just left, whose
//     highlight the picker put there, unless it opens on a prompt that names it.
//  5. A rest ends when its time is up, or when the user's own key or tap itself puts the
//     highlight on a line: a tap, or a key that hands the keys to what a filter found. A
//     key that leaves the highlight where a change put it, the band's Esc among them,
//     ends nothing. Nor does an arrow on the list: pressed in a rest, it rests the keys
//     for 300 ms from itself, but never past 600 ms after that rest began.
//  6. While a filter's box is open no line is highlighted, and no key is of one: each that
//     types goes in it. Enter, Tab and the arrows hand the keys to what it found, the
//     highlight on the first of those on the list as the user saw it, in the picture. Where
//     that is on no line now it is the first there is, and the keys rest. With nothing
//     typed, or nothing found, they do nothing. A tap on a line hands them over too. Once
//     the last thing found goes the box is open again, by itself. Taking a filter away
//     chooses no line, and ends no rest. The highlight goes back to the match the user left
//     it on: the one it was on last as the keys were the list's. Where that isn't on the
//     list, being in a hidden group in an order that leaves those out (27) or gone, or there
//     was none, it goes to the line the filter began on. Either may be folded away under its
//     heading, which is then where it goes. The keys rest from then where the highlight
//     isn't on the match the user left it on or, with none, where the line the filter began
//     on has gone, so the list picks.
//  7. An arrow steps to the neighbour of the highlighted line in the picture, if
//     that is a line now. Otherwise, and for a page, it goes by the list as it is,
//     and unless the picture means the same, which may be nowhere, a rest begins, if
//     there is none. A kill steps so too, down to the next session (24), past any being
//     killed already, whatever asked for that, and never round, but only from the session
//     it is of: with the highlight moved off it already, it stays. Where several are killed
//     at once, with none left below, it goes up to the last that isn't, or nowhere. It then
//     goes with that session, and once that is folded away, with the line it folded into. A
//     snooze or a wake moves it nowhere, whatever asked for either, since the session is on
//     the list still: it goes with that one, as 22 has it.
//  8. A tap means the line drawn on its row in the picture. After the screen has
//     changed size it acts only where every picture and the list agree, and once
//     the user's own key or wheel has moved what is in view, no picture there was
//     says anything of a row.
//  9. The preview over the whole screen covers nothing. It is a list of one line, the
//     session it shows, and that is what is highlighted. Opening it or closing it
//     gives the user another list. Its arrows step by rule 7, round, over every line
//     that is no session's, and stay where there is no other.
//  10. A tap on that preview means the key its footer drew there, on the session that
//     showed: with another showing as the finger lifts, however long that takes, it does
//     nothing. The way back is of no session, and always works. In a pick Enter
//     there, and a tap on it, is for those marked, as it is on the list, and neither for
//     the session that shows nor rested with it. A tap on open otherwise, or on snooze or
//     wake, which are one key (26), puts the highlight on the session, as one on its row
//     does; one on the arrows is an arrow.
//  11. The watch a signpost opens is of its session, and shows that, whether or not the
//     list has its line, until an arrow goes to another, and again once one comes back.
//     Where it has no line, an arrow goes from the list's own cursor, as 7 has it: from
//     where the picture had that, in the picture. Of one being snoozed it is as that was
//     asked, whatever is listed, until that is over. The signpost names the session, so
//     opening the watch from it moves nothing. One a watch closes to covers a list seen
//     too long ago to be a picture: what was highlighted is the line the session is on,
//     or has folded into. Where it has none, that is where the list's cursor was: as the
//     user left it, or before the change that closed the watch. Both stay with a session
//     that is killed, and are then of its line among those, under their heading. The
//     list's own cursor stays off that by 24, so as Esc closes the signpost of one killed
//     still it is on another line, and the keys rest. Of any other but one that has ended,
//     one brought back since it was killed too, Esc closes the signpost, and a watch to it,
//     with the cursor on the session's line, or the one it has folded into, where there is
//     one.
//  12. A screen that comes up by itself, a signpost or the list as the preview over the
//     whole of it goes, takes no key for 300 ms, whatever the key does, but ctrl+c. Nor
//     does a signpost, or the watch in its place, as something else becomes of its
//     session, nor the prompt of a snooze or a kill, of one session or of several, which
//     not every one of them asks. The prompt that deletes a killed session does, since
//     every such k asks. Nor do the themes, come up as the picker opens with none saved for
//     the mode the terminal is in. Only time ends that. It is no rest: it neither begins
//     nor ends one, and a tap is no key. A signpost the user's own key put up, by snoozing
//     the session from inside, hears Esc at once all the same, whatever it turns to, since
//     they aren't typing into what it covered, and once that has closed it every key is
//     heard. It says the session is being snoozed until that is over, whatever is listed
//     meanwhile, and Enter there, or in its watch, only says so. The end of that is what
//     they wait for, so turning to it rests no key.
//  13. A card is such a cover, and so is one over another: only the last to close
//     uncovers the list. What the user's own key does there to the list, as a group
//     chosen or a project removed does, gives them another (3), so it leaves no
//     picture as the card closes. One it only moved on the screen, a band over it come
//     or gone, leaves a picture that says nothing of a row, as in 8. The highlight it
//     moved is where they left it, but for one that anything else had moved behind the
//     card before. The card a command opens covers nothing, being all there is of its
//     picker: Esc there ends that.
//  14. The new-session card has a list of its own, and what a key or a tap means there
//     goes by that alone. The folder highlighted stays so for as long as it is offered.
//     Where it is no more, or none was, the first is, and Enter and Tab, which act on
//     it, rest for 300 ms from then. Typing asks for other folders: the first of them
//     is the one meant, what was there before is forgotten, and a rest ends. A space
//     before or after the text is none of it.
//  15. An arrow there goes by the folders as they are, round, and ends no rest. In one
//     it rests the keys as in 5. Within 300 ms of a change to those on screen, by none
//     of the user's doing, it begins one, as it may have been meant for the ones before.
//     A tap means the folder drawn there, and nothing where the screen had anything else
//     there in the last 300 ms, unless the user's own key has scrolled them since.
//  16. A card over that one hides what changes, as in 2: as it closes, the folders as
//     they were last drawn are replaced at that moment, whatever changed them.
//     Control + Return acts on the folder highlighted, and rests, as Enter does. With no
//     agent it does nothing, and with one it starts that. With several it opens a card
//     over this one that asks which. That card is for the folder highlighted as it
//     opened, whatever is offered since, and Enter or a tap on an agent starts that one
//     there. Its rows never change, so Enter rests there only as in 15, the screen
//     having changed size.
//  17. The groups card has such a list too. It opens on the group shown alone, or else
//     on the one the highlighted line is of. Where the one highlighted has gone, the one
//     now in its place is, or the last. Enter, h and d are the keys that act on it. A tap
//     only puts the highlight on the one drawn there, which ends a rest.
//  18. Enter there shows one group alone, hidden or not, or every one, those hidden as 27
//     has it. So does Esc on the list, with nothing said over the band that tells of it and
//     no preview beside it. Each gives the user another list: the highlight stays on its
//     line where that is shown, and is on the first session where it isn't. Every line is
//     then of that group, which Enter opens if it was folded, one hidden as 27 has it.
//     Finding is among every group's still, and 6 goes back to a list of the one, which has
//     no line for a match of another.
//  19. A group shown alone is so no more once it is hidden or deleted, the user's own doing
//     as in 13 or by h on the list, or once it goes elsewhere, which is none of it, and
//     which is then told as a failure is. The prompt that asks before one is deleted is of
//     that very group: one that has come since by its name is another.
//  20. A tap on an order the header names, on the cells of its chip and no others, puts
//     the list in it. By 3 that gives the user another list, whose highlight is where s,
//     pressed until that order came round, would have it, and like s it ends no rest. It
//     means what the picture had there, as in 8, but what the header names is the user's
//     own making: once a key of theirs has changed that, in a pick begun or over, every
//     picture has it as it then is. It does nothing on the order in use, nor where the
//     header doesn't name the order as the finger lifts. Tab steps to the next order as s
//     does, and Shift+Tab to the one before, as a tap on it would. With a filter applied
//     none of the three does anything.
//  21. A heading, of a group, of a state or of those killed, is a line as any other
//     is: the highlight goes to it, stays with it and is judged by it. Enter on it, but
//     in a pick, Space or a tap folds away the sessions under it, or opens it, and leaves
//     the highlight on it. That gives the user another list, by 3. Nothing else folds one
//     or opens one, but for 18 and 27.
//  22. A session can come to be under a folded heading by none of the user's doing, its state
//     or its group having changed, or its group having been hidden elsewhere. The highlight
//     on it goes to that heading, since there is no line of its own to keep it on, and the
//     keys rest by 4. It goes back, and they rest again, once a change has the session on a
//     line of its own, unless the user has moved the highlight or folded anything from there
//     meanwhile. A highlighted session that goes for good leaves it on the next session
//     below that is there still, or where there is none on the next line, or the last.
//  23. The themes, over the list as it is, cover it as any card does (13), whichever way
//     they came up. Their list goes by 15 and their arrows, and a tap, show the theme
//     they go to. No key there does anything to the list under it, though that shows, nor
//     does a tap on what shows beside the card. They come up by themselves only before
//     the user has done anything, so over a list nobody has seen.
//  24. A killed session is no session but under the heading of those, the last there is in
//     every order, which every picker opens on shut. A session killed has gone for good by
//     22, whoever killed it: what the user meant for it does nothing to what is kept of
//     it, on a line of its own, and one brought back has gone from that. The highlight goes
//     to no line of theirs from any other but by the user's own arrow or tap, or once there
//     is no other. On one of them it steps, and stays, among them alone, as 7 and 22 have
//     it, and as Enter opens it and k asks to delete it. No other key for a session does
//     anything there, nor is it marked by a tap, which only puts the highlight on it. What
//     is found, and a group alone, have none of them. Only Enter there, or a tap, brings
//     one back, and Enter on a signpost of it or in its watch (11), which are of no other:
//     anything else the user asks to open by its name is of the session it was.
//  25. A k that kills unasked, or a z that snoozes or wakes so, one session or several, may
//     be held down or pressed twice. The session highlighted by the next k was never chosen,
//     and the next z would undo what the last did. So that key does nothing, whatever it is
//     on, until none of it has come for 600 ms, a tap on it over the whole-screen preview
//     being one, counted from when each is taken up: Work can keep those pressed as it looks
//     waiting. The user's own arrow, wheel or tap ends that once it moves the highlight. No
//     other key is any different for it, z for k's and k for z's among them.
//  26. A kill is of the session as the user saw it: one asleep in the picture is told to
//     the killer as asleep, though it runs by now, so nothing is looked at or asked of it,
//     and the killer leaves it. So is z: on a session seen running it is to snooze it, and
//     on one seen asleep to wake it, in the picture, or for a tap as it was when the finger
//     came down. Where it is so by now z does nothing, and in a pick nothing to that one.
//     One that is on no line of the picture is as it is now.
//  27. In the order by group a hidden group's heading is a line, where its name puts it, and
//     says that it is hidden. It is folded in every picker until the user opens it there, by
//     18 or 21, for that picker alone: its own fold, which 21 changes of one that isn't
//     hidden, stays as it was. No other order has a line of it or its sessions, so as the
//     user puts the list in one the highlight goes to the first session. That is the first
//     by most recent, the next order s has, wherever the order asked for then has it: by 20
//     each order between is stepped through, for Shift+Tab as for a tap. h on a group's
//     heading, or a session of one, hides it, or shows it if it is hidden, and has
//     the highlight on the heading: on any other line it does nothing. One hidden folds,
//     however it was, whoever hid it. One shown that was open stays so, and any other is as
//     its own fold has it. One shown alone and hidden is alone still once h shows it.
//  28. A key or a tap that hides or folds is for the heading as the user saw it: in the
//     picture, or for a tap as it was when the finger came down. h on a group seen shown, on
//     its heading or a session of it, is to hide it, and on one seen hidden to show it.
//     Enter, Space or a tap on a heading seen open is to fold it, and on one seen folded to
//     open it. Where that is so by now it only puts the highlight on the heading. Either way
//     the user has the list they asked for, so by 3 it forgets every picture, though no line
//     changes: h pressed twice hides the group and shows it. h on the groups card is for the
//     row as it is.
//  29. An open of a sleeping session that its user leaves goes on as a wake. So z and k are
//     of no use on that session until it is back, and Enter there takes the open up again.
//     The walk has no open under way: the cases written by hand hold it to this.

// frame is the list as it stands: what each of its lines is, those from
// from up to to being on screen, the first on the row top of a screen height rows
// high, up to the column edge of its width. high is what is highlighted, and cursor
// the list's own.
type frame struct {
	lines        []lineID
	from, to     int
	top, height  int
	edge, width  int
	screenful    int
	high, cursor lineID
	filter       string
	typing       bool
	form         previewForm
	// asleep are the sessions among its lines that are, and headings how those among them
	// stand.
	asleep   []string
	headings map[lineID]stands
	// foot is the keys the last row of a preview over the whole screen draws.
	foot []footKey
	// orders are those the header draws on the row head.
	orders []footKey
	head   int
}

// stands is how a heading does.
type stands struct{ hidden, folded bool }

// seen is how the user saw heading, which stands as now has it, now where f has none.
func (f frame) seen(heading lineID, now stands) stands {
	if s, there := f.headings[heading]; there {
		return s
	}
	return now
}

// sameLines is whether each has the same lines, their headings standing alike.
func (f frame) sameLines(o frame) bool {
	return slices.Equal(f.lines, o.lines) && maps.Equal(f.headings, o.headings)
}

// footKey is a key, or an order, drawn from the column from up to to.
type footKey struct {
	name     string
	from, to int
}

// spot is what a place on the screen is of: a line, an order, or a key beside the
// session that shows.
type spot struct {
	id    lineID
	key   string
	order string
}

func (f frame) on(x, y int) spot {
	if f.form != previewWhole {
		for _, o := range f.orders {
			if y == f.head && o.from <= x && x < o.to {
				return spot{order: o.name}
			}
		}
		if x >= f.edge {
			return spot{}
		}
		return spot{id: f.row(y)}
	}
	for _, k := range f.foot { // A finger is no finer than a cell each way.
		if x >= k.from-1 && x <= k.to && (y == f.height-1 || y == f.height-2) {
			return spot{id: f.high, key: k.name}
		}
	}
	return spot{}
}

func (f frame) row(y int) lineID {
	if i := y - f.top + f.from; f.from <= i && i < f.to {
		return f.lines[i]
	}
	return lineID{}
}

func (f frame) has(id lineID) bool { return id != lineID{} && slices.Contains(f.lines, id) }

func (f frame) samePlaces(o frame) bool {
	if f.form == previewWhole && (f.high != o.high || f.height != o.height) {
		return false
	}
	return f.from == o.from && f.to == o.to && f.top == o.top && f.edge == o.edge && f.sameLines(o) && slices.Equal(f.asleep, o.asleep) &&
		f.form == o.form && slices.Equal(f.foot, o.foot)
}

// stops is each line the highlight can be on, in order.
func (f frame) stops() []lineID {
	var stops []lineID
	for _, id := range f.lines {
		if id != (lineID{}) {
			stops = append(stops, id)
		}
	}
	return stops
}

// first is the first line the highlight can be on.
func (f frame) first() lineID {
	stops := f.stops()
	if len(stops) == 0 {
		return lineID{}
	}
	return stops[0]
}

// after is where by goes from the line from: false where the frame has no such
// line.
func (f frame) after(from lineID, by move, off leaving) (lineID, bool) {
	stops := f.stops()
	at := slices.Index(stops, from)
	if at < 0 {
		return lineID{}, false
	}
	n := len(stops)
	switch by {
	case lineUp:
		return stops[(at+n-1)%n], true
	case lineDown:
		return stops[(at+1)%n], true
	case onward:
		for _, id := range stops[at+1:] {
			if id.kind == from.kind && !slices.Contains(off.going, id.key) {
				return id, true
			}
		}
		for i := at - 1; i >= 0 && off.back; i-- {
			if id := stops[i]; id.kind == from.kind && !slices.Contains(off.going, id.key) {
				return id, true
			}
		}
		return from, true
	case sessionAbove, sessionBelow:
		way := map[move]int{sessionAbove: n - 1, sessionBelow: 1}[by]
		for i := 1; i <= n; i++ {
			if id := stops[(at+way*i)%n]; id.kind.session() {
				return id, true
			}
		}
		return from, true
	case pageUp:
		return f.pageFrom(stops, at, -1), true
	}
	return f.pageFrom(stops, at, 1), true
}

func (f frame) pageFrom(stops []lineID, at, way int) lineID {
	line := slices.Index(f.lines, stops[at])
	for reach := f.screenful; reach > 0; reach-- {
		if to := line + way*reach; to >= 0 && to < len(f.lines) && f.lines[to] != (lineID{}) {
			return f.lines[to]
		}
	}
	return stops[at]
}

// replacedFrame is a frame the user may still be aiming at. aim is what would be
// highlighted had it stayed, by the user's keys since.
type replacedFrame struct {
	frame
	at  time.Time
	aim lineID
	// aimedAt is when a key was last pressed that may have been meant for it: what
	// follows at once was on its way with that key.
	aimedAt time.Time
	// scrolled is whether the user has moved what is in view since.
	scrolled bool
}

// aimAfter is what would be highlighted there once by is made too. From a session watched
// that has no line there, that is by the list's own cursor, and it stays with no other to go
// to, as on the list as it is.
func (f replacedFrame) aimAfter(by move, off leaving) lineID {
	to, ok := f.after(f.aim, by, off)
	if ok || by != sessionAbove && by != sessionBelow {
		return to
	}
	if to, _ = f.after(f.cursor, by, off); !to.kind.session() {
		return f.aim
	}
	return to
}

func (f replacedFrame) meant(now time.Time) bool {
	return now.Sub(f.at) < moveSettle || now.Sub(f.aimedAt) < moveSettle
}

// hand is what the user may be aiming at, and until when the keys that act on the
// highlight rest.
type hand struct {
	now    time.Time
	frames []replacedFrame
	// older are forgotten, but what was highlighted in them is still what the user
	// may take to be.
	older []replacedFrame
	// began is when the rest that lasts until rested did.
	began, rested time.Time
	// kept is whether the rest is one an arrow began, or one a key of the user's that
	// moved the highlight left standing.
	kept bool
	// read is the picture the last arrow was read from, and mixed whether the one
	// before it, in the same moment, was read from another.
	read, arrowed time.Time
	mixed         bool
	// last is the list as it was last drawn, under what covers it, nil for nothing,
	// and unseen whether only its highlight says anything: what covers it did before
	// anyone saw it, or the user has made another of it since.
	last   *frame
	unseen bool
	// moved is whether a key of the user's has moved its rows since, and no more.
	moved bool
	// deaf is until when a screen that came up by itself takes no key, and quiet until when
	// k and z each do nothing.
	deaf  time.Time
	quiet map[string]time.Time
}

func (h *hand) pass(d time.Duration) {
	h.now = h.now.Add(d)
	for len(h.frames) > 0 && h.now.Sub(h.frames[0].at) >= moveSettle {
		h.older, h.frames = append(h.older, h.frames[0]), h.frames[1:]
	}
	h.older = slices.DeleteFunc(h.older, func(f replacedFrame) bool { return !f.meant(h.now) })
}

func (h *hand) rest() { h.began, h.rested, h.kept = h.now, h.now.Add(moveSettle), false }

// pickOver is the one picked having gone unasked: the next key may be for that still,
// whatever is highlighted, if anything.
func (h *hand) pickOver() {
	h.older = append(h.older, replacedFrame{at: h.now, aim: lineID{key: "the one picked"}})
	h.rest()
}

func (h *hand) resting() bool { return h.now.Before(h.rested) }

// spent is whether an arrow just pressed rests the keys no more, the rest it came in
// having lasted all it may. One that finds the list changed again begins no other (rules
// 5 and 7), so the keys may then act on a line of no picture's.
func (h *hand) spent() bool {
	return h.rested.Equal(h.began.Add(2*moveSettle)) && h.now.Sub(h.arrowed) < moveSettle
}

// quiets is k or z having done something unasked, or come too soon after one that did.
func (h *hand) quiets(key string) {
	if h.quiet == nil {
		h.quiet = map[string]time.Time{}
	}
	h.quiet[key] = h.now.Add(pressSettle)
}
func (h *hand) quieted(key string) bool { return h.now.Before(h.quiet[key]) }
func (h *hand) chosenAnother()          { h.quiet = nil }

// pictured is the list as the user saw it as they reached for a key, and underFinger as
// they reached for a line of it: one whose rows they have moved since says nothing there.
func (h *hand) pictured(is frame) frame {
	if len(h.frames) > 0 {
		return h.frames[0].frame
	}
	return is
}

func (h *hand) underFinger(is frame) frame {
	if i := slices.IndexFunc(h.frames, func(f replacedFrame) bool { return !f.scrolled }); i >= 0 {
		return h.frames[i].frame
	}
	return is
}

// sawAsleep is whether the user saw s, as it is listed now, asleep as they reached for a
// key.
func (h *hand) sawAsleep(s Session) bool {
	return s.Asleep || len(h.frames) > 0 && slices.Contains(h.frames[0].asleep, s.Name)
}

// asleepIn is whether the user saw s asleep in f, as it is now where that has no line of
// it.
func (f frame) asleepIn(s Session) bool {
	return slices.Contains(f.asleep, s.Name) || s.Asleep && !f.has(lineID{lineSession, s.Name})
}

func (h *hand) cameUp()     { h.deaf = h.now.Add(moveSettle) }
func (h *hand) heard() bool { return !h.now.Before(h.deaf) }

// changed is a change of none of the user's doing.
func (h *hand) changed(was, is frame) {
	if h.last != nil {
		return
	}
	h.replace(was, is)
	if was.form == previewWhole && is.form != previewWhole {
		h.cameUp()
	}
}

// choseBehind is a key of the user's, in what covers the list, that changed it from
// was to is.
func (h *hand) choseBehind(was, is frame) {
	if was.sameLines(is) {
		h.viewed(was, is)
		h.moved = h.moved || !was.samePlaces(is)
		return
	}
	h.chose(was, is, is.high)
	h.unseen = true
	if h.last.high == was.high {
		h.last.high = is.high
	}
}

func (h *hand) covers(was frame) { h.last, h.unseen, h.moved = &was, false, false }

// opensOn is a prompt the picker opens on, the highlight on the line it asks of.
func (h *hand) opensOn(id lineID) { h.last, h.unseen = &frame{high: id}, true }

// uncovers is the list drawn again, as is before the closing key does any more.
func (h *hand) uncovers(is frame) {
	last := *h.last
	h.last = nil
	switch {
	case !h.unseen:
		if h.replace(last, is); h.moved && !last.samePlaces(is) {
			h.frames[len(h.frames)-1].scrolled = true
		}
	case last.high != is.high:
		h.older = append(h.older, replacedFrame{at: h.now, aim: last.high})
		h.rest()
	}
}

func (h *hand) replace(was, is frame) {
	replaced := replacedFrame{frame: was, at: h.now, aim: was.high}
	switch {
	case !was.samePlaces(is):
		h.frames = append(h.frames, replaced)
	case was.high != is.high:
		h.older = append(h.older, replaced)
	}
	if was.high != is.high {
		h.rest()
	}
}

// chose is a key of the user's, no arrow, that left the list as it is now.
// back is the line that taking a filter away leaves the keys awake on.
func (h *hand) chose(was, is frame, back lineID) {
	another := was.filter != is.filter || was.form != is.form || !was.sameLines(is)
	if another {
		h.forget()
	} else {
		h.viewed(was, is)
	}
	moved := was.high != is.high
	switch emptied := takenAway(was, is); {
	case emptied && is.high != back:
		h.older = append(h.older, replacedFrame{at: h.now, aim: back})
		h.rest()
	case !h.resting() && (another || moved):
		h.put(is.high)
	case moved:
		h.goesTo(is.high)
	}
}

// takenAway is whether a key of the user's took the filter was had, or its box,
// away.
func takenAway(was, is frame) bool {
	typed := was.filter != is.filter
	return is.filter == "" && !is.typing && (typed || was.typing)
}

// browses is a key that hands the keys from a filter's box to the first of what it found,
// and where it takes the highlight.
func (h *hand) browses(is frame) lineID {
	h.follow()
	to, seen := is.first(), is
	if len(h.frames) > 0 {
		seen = h.frames[0].frame
	}
	meant := seen.first()
	if is.has(meant) {
		to = meant
	}
	h.put(to)
	if meant != to {
		h.rest()
	}
	for i, f := range h.frames {
		h.frames[i].aim, h.frames[i].aimedAt = f.first(), h.now
	}
	return to
}

// viewed notes whether a key or a tap of the user's moved what is in view, or changed
// what the header names.
func (h *hand) viewed(was, is frame) {
	if !slices.Equal(was.orders, is.orders) {
		for i := range h.frames {
			h.frames[i].orders = is.orders
		}
	}
	if was.samePlaces(is) {
		return
	}
	for i := range h.frames {
		h.frames[i].scrolled = true
	}
}

// forget has nothing more read from the frames.
func (h *hand) forget() { h.older, h.frames = append(h.older, h.frames...), nil }

// put is the user's own key or tap putting the highlight on the line id.
func (h *hand) put(id lineID) {
	h.rested, h.older, h.mixed = time.Time{}, nil, false
	h.aimAt(id)
}

// goesTo is a key of the user's taking the highlight to the line id, which leaves a
// rest standing.
func (h *hand) goesTo(id lineID) {
	h.kept = h.resting()
	h.aimAt(id)
}

// aimAt is a key of the user's that takes the highlight to the line id in any list.
func (h *hand) aimAt(id lineID) {
	for _, frames := range [][]replacedFrame{h.older, h.frames} {
		for i := range frames {
			frames[i].aim = id
		}
	}
}

// leaving is what a move onward is off: the sessions being killed, and whether it may go
// back with none left below.
type leaving struct {
	going []string
	back  bool
}

// step is where by takes the highlight from the line from.
func (h *hand) step(is frame, from lineID, by move) lineID { return h.stepOff(is, from, by, leaving{}) }

func (h *hand) stepOff(is frame, from lineID, by move, off leaving) lineID {
	if h.resting() {
		h.rested = h.now.Add(min(moveSettle, 2*moveSettle-h.now.Sub(h.began)))
	}
	h.follow()
	if !is.has(from) {
		from = is.cursor
	}
	to := h.stepTo(is, from, by, off)
	if (by == sessionAbove || by == sessionBelow) && !to.kind.session() {
		to = is.high
	}
	h.kept = h.resting()
	return to
}

// follow notes which picture an arrow, or a key that hands the keys to what was found, is
// read from: the oldest may lapse between one and the next arrow.
func (h *hand) follow() {
	var read time.Time
	if len(h.frames) > 0 {
		read = h.frames[0].at
	}
	quick := h.now.Sub(h.arrowed) < moveSettle
	h.mixed = quick && (h.mixed || !read.Equal(h.read))
	h.read, h.arrowed = read, h.now
}

func (h *hand) stepTo(is frame, from lineID, by move, off leaving) lineID {
	saw := from
	if len(h.frames) > 0 && !is.has(is.high) {
		if saw = is.high; !h.frames[0].has(saw) {
			saw = h.frames[0].cursor
		}
	}
	to, ok := is.after(from, by, off)
	if !ok {
		to = is.high
	}
	if len(h.frames) == 0 && !h.resting() {
		h.older = nil
		return to
	}
	for _, frames := range [][]replacedFrame{h.older, h.frames} {
		for i, f := range frames {
			frames[i].aim = f.aimAfter(by, off)
			frames[i].aimedAt = h.now
		}
	}
	if len(h.frames) == 0 {
		return to
	}
	meant, told := h.frames[0].after(saw, by, off)
	switch paged, moves := by == pageUp || by == pageDown, meant != saw || by == onward; {
	case told == ok && (!ok || meant == to):
	case told && !paged && moves && is.has(meant):
		return meant
	case !h.resting():
		h.rest()
	}
	return to
}

// tapped is what a tap at x, y is meant for, there now or not, and whether every
// screen it may have been aimed at has the same there.
func (h *hand) tapped(is frame, x, y int) (at spot, agreed bool) {
	at, agreed = is.on(x, y), true
	resized, first := false, true
	for _, f := range h.frames {
		if f.scrolled {
			continue
		}
		if first {
			at, first = f.on(x, y), false
		}
		agreed = agreed && f.on(x, y) == is.on(x, y)
		resized = resized || f.height != is.height || f.width != is.width
	}
	if resized && !agreed || at.id == (lineID{}) && at.order == "" {
		return spot{}, agreed
	}
	return at, agreed
}

// agreed is whether every list the user may have been looking at has the same line
// highlighted, after their keys since, as the list as it is; and aimedAt whether
// any has, true where they can have seen no other list.
func (h *hand) agreed(is frame) bool {
	return !slices.ContainsFunc(slices.Concat(h.older, h.frames), func(f replacedFrame) bool { return f.aim != is.high })
}

func (h *hand) aimedAt(is frame) bool {
	seen := slices.Concat(h.older, h.frames)
	lately := func(f replacedFrame) bool { return h.now.Sub(f.at) < moveSettle }
	return !slices.ContainsFunc(seen, lately) || slices.ContainsFunc(seen, func(f replacedFrame) bool { return f.aim == is.high })
}

// folders are those the new-session card offers, each by its path, from from up to to
// being on screen, the first on the row top of a screen width cells wide.
type folders struct {
	dirs                 []string
	from, to, top, width int
}

func (f folders) shown() []string { return f.dirs[f.from:f.to] }

func (f folders) on(x, y int) string {
	if i := y - f.top + f.from; x < f.width && f.from <= i && i < f.to {
		return f.dirs[i]
	}
	return ""
}

func (f folders) first() string {
	if len(f.dirs) == 0 {
		return ""
	}
	return f.dirs[0]
}

type replacedFolders struct {
	folders
	at time.Time
}

// cardHand is what the user may be aiming at in a card's list, the new-session card's
// folders or the groups: the one at highlighted, what was on screen before, and until
// when the keys that act on it rest.
type cardHand struct {
	at string
	// near is that the one in its place is highlighted once that has gone, not the first.
	near                   bool
	before                 []replacedFolders
	changed, began, rested time.Time
	// under is the folders as they were last drawn, under another card, nil for none.
	under *folders
}

func (c *cardHand) resting(now time.Time) bool { return now.Before(c.rested) }

// acts is the folder Enter and Tab act on, none in a rest.
func (c *cardHand) acts(now time.Time) string {
	if c.resting(now) {
		return ""
	}
	return c.at
}

// asked is the user asking for the folders is, by opening the card or typing in it.
func (c *cardHand) asked(is folders) { *c = cardHand{at: is.first()} }

// other is a change of none of the user's doing.
func (c *cardHand) other(was, is folders, now time.Time) {
	if !slices.Contains(is.dirs, c.at) {
		if c.at = c.inPlace(was, is); c.at != "" {
			c.changed, c.began, c.rested = now, now, now.Add(moveSettle)
		}
	}
	if !slices.Equal(was.shown(), is.shown()) {
		c.changed = now
	}
	if len(was.shown()) > 0 && (was.top != is.top || was.width != is.width || !slices.Equal(was.shown(), is.shown())) {
		c.before = append(c.before, replacedFolders{was, now})
	}
}

// inPlace is what is highlighted once what was in was has gone from is.
func (c *cardHand) inPlace(was, is folders) string {
	stood := slices.Index(was.shown(), c.at)
	if !c.near || stood < 0 || len(is.dirs) == 0 {
		return is.first()
	}
	return is.dirs[min(was.from+stood, len(is.dirs)-1)]
}

// own is a key of the user's that asks for nothing else.
func (c *cardHand) own(was, is folders) {
	if !slices.Equal(was.shown(), is.shown()) {
		c.before = nil
	}
}

// uncovers is the folders drawn again, as is, once nothing covers them.
func (c *cardHand) uncovers(is folders, now time.Time) {
	was := *c.under
	c.under = nil
	c.other(was, is, now)
}

// step is an arrow on the folders is.
func (c *cardHand) step(is folders, by move, now time.Time) {
	n := len(is.dirs)
	if n == 0 {
		return
	}
	at, screenful := slices.Index(is.dirs, c.at), max(is.to-is.from, 1)
	to := map[move]int{lineUp: (at + n - 1) % n, lineDown: (at + 1) % n, pageUp: max(at-screenful, 0), pageDown: min(at+screenful, n-1)}
	c.at = is.dirs[to[by]]
	switch {
	case c.resting(now):
		c.rested = now.Add(min(moveSettle, 2*moveSettle-now.Sub(c.began)))
	case now.Sub(c.changed) < moveSettle:
		c.began, c.rested = now, now.Add(moveSettle)
	}
}

// tapped is the folder a tap at x, y starts in, none for none.
func (c *cardHand) tapped(is folders, x, y int, now time.Time) string {
	for _, was := range c.before {
		if now.Sub(was.at) < moveSettle && was.on(x, y) != is.on(x, y) {
			return ""
		}
	}
	return is.on(x, y)
}
