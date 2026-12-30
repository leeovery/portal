package tui

import (
	"context"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// previewPane is the list's one preview: the screen of the session
// under the cursor, in a box beside the list where there is room for both, and
// over the whole screen where there isn't (preview_layout.go).
type previewPane struct {
	// kept is that it stays open beside the list, wherever there's room for it
	// there. shown is that it's open now: one kept waits, unshown, on a screen
	// where it would hide the list.
	kept, shown bool
	// session is the one it shows, by name, empty with none under the cursor.
	session string
	// fresh is set until it has shown a session since it opened. turns counts
	// what it has shown, telling one from the next.
	fresh bool
	turns uint64

	body  previewedBody
	lines []string
	// top is the first line in view, unless it follows the foot, where the
	// session's cursor is. toTop is set while the start of the history, which
	// the user jumped to, is still to be read.
	top      int
	scrolled bool
	toTop    bool

	// The watch reading the session, which stop ends, nil with none: how much
	// history it reads, whether it was begun on one asleep or killed, and its
	// number among them all. It reads every so often, or once with every zero.
	// settle is previewSettle, but in a test.
	stop          context.CancelFunc
	watched       int
	asleep        bool
	gen           uint64
	every, settle time.Duration
}

const (
	// previewTail is how much history is read above a session's screen while the
	// foot is what's in view: enough to begin scrolling by. All 10,000 lines
	// would cost a fifth of a second's work for every second that a busy session
	// is left in view.
	previewTail = 500
	// previewSettle is how long the cursor rests on a session before that is
	// read: longer than a held arrow takes to step on.
	previewSettle = 150 * time.Millisecond
)

// PreviewRefreshEvery is how long an open preview waits between its reads of its
// session, so it shows the session live.
const PreviewRefreshEvery = time.Second

// PreviewPersister keeps whether the preview was left open beside the list.
type PreviewPersister interface {
	SavePreviewOpen(open bool) error
}

// WithPreviewOpen opens the picker with the preview beside the list, as it was
// left, once there is room for it there.
func WithPreviewOpen(open bool) Option {
	return func(m *Model) {
		m.preview.kept = open
	}
}

// WithPreviewPersister keeps whether the preview is open through p. Without it,
// that lasts as long as the picker.
func WithPreviewPersister(p PreviewPersister) Option {
	return func(m *Model) { m.previewPersister = p }
}

// open shows the pane, or leaves it, to begin afresh with the session it next
// turns to.
func (p *previewPane) open(shown bool) {
	p.show(Session{})
	p.shown, p.fresh = shown, true
}

// rest ends the reads, leaving what is shown as it is.
func (p *previewPane) rest() {
	if p.stop != nil {
		p.stop()
		p.stop = nil
	}
}

// show turns the pane to s, or to no session where s is the zero one, at its
// foot, with what it holds still to be read.
func (p *previewPane) show(s Session) {
	p.rest()
	p.session = s.Name
	p.turns++
	p.top, p.scrolled, p.toTop = 0, false, false
	line := previewedBody{text: previewLoading, kind: bodyPassing}
	switch {
	case s.Name == "":
		line = previewedBody{text: previewNoSession, kind: bodyGone}
	case s.NotAnswering:
		line = previewedBody{text: previewNotAnswering, kind: bodyPassing}
	}
	p.put(line)
}

func (p *previewPane) put(body previewedBody) {
	p.body, p.lines = body, strings.Split(body.text, "\n")
}

// land shows what a read found where the user left the last: at the foot while
// that is what it follows, and otherwise at the lines they scrolled to, found
// again by what they hold.
func (p *previewPane) land(body previewedBody) {
	was, rows := p.lines, p.body.rows
	p.put(body)
	switch {
	case !p.scrolled:
	case body.kind != bodyRead:
		p.top, p.scrolled = 0, false
	case p.toTop:
		p.top, p.toTop = 0, body.rows != 0
	default:
		near := p.top
		if body.rows != rows {
			near += len(p.lines) - len(was)
		}
		p.top = anchoredLine(was, p.lines, p.top, near)
	}
}

// view is the lines in view in room rows, from from up to to.
func (p previewPane) view(room int) (from, to int) {
	foot := max(len(p.lines)-room, 0)
	from = foot
	if p.scrolled {
		from = min(p.top, foot)
	}
	return from, min(from+room, len(p.lines))
}

// scrollBy moves the view by lines, in room rows. At the foot it follows the
// session again.
func (p *previewPane) scrollBy(lines, room int) {
	from, _ := p.view(room)
	foot := max(len(p.lines)-room, 0)
	p.top = max(min(from+lines, foot), 0)
	p.scrolled, p.toTop = p.top < foot, false
}

// followFoot has the view follow the session again once its foot is in view, however
// that came to be.
func (p *previewPane) followFoot(room int) {
	if p.top >= max(len(p.lines)-room, 0) {
		p.scrolled, p.toTop = false, false
	}
}

// scrollToTop shows the start of the history, once that has been read.
func (p *previewPane) scrollToTop(room int) {
	p.scrollBy(-len(p.lines), room)
	p.toTop = p.scrolled && p.body.rows != 0
}

// anchorRows is how many rows from the top of the view say where the user
// is, and anchorReach how far a new body is searched for them.
const (
	anchorRows  = 3
	anchorReach = 1000
)

// anchoredLine is the line of next holding what prev held from line top: the
// nearest to near within anchorReach, above first, since a history at zmx's cap
// loses lines from its top as it grows. Lines holding nothing to see anchor
// nothing, and with no match it is near.
func anchoredLine(prev, next []string, top, near int) int {
	want := prev[min(top, len(prev)):min(top+anchorRows, len(prev))]
	if !slices.ContainsFunc(want, showsAnything) {
		return max(near, 0)
	}
	for d := range anchorReach + 1 {
		for _, i := range []int{near - d, near + d} {
			if i >= 0 && i+len(want) <= len(next) && slices.Equal(next[i:i+len(want)], want) {
				return i
			}
		}
	}
	return max(near, 0)
}

// showsAnything reports whether a row of the body shows anything.
func showsAnything(row string) bool {
	return strings.TrimSpace(ansi.Strip(row)) != ""
}

// previewWatch reads one session, off the update loop, for as long as the
// preview shows it.
type previewWatch struct {
	source  previewSource
	session string
	rows    int
	gen     uint64
	every   time.Duration
	shown   previewedBody
}

// previewBodyMsg is what a watch found to show. gen is the watch it is of, so
// one that lands after the preview has turned to another session is dropped.
type previewBodyMsg struct {
	gen  uint64
	body previewedBody
}

// next waits out after, reads the session, and goes on reading it every so often
// until there is something else to show. It says nothing before then: a message
// redraws the screen, and a preview left open on a session nothing happens in
// must cost next to nothing.
func (w previewWatch) next(open context.Context, after time.Duration) tea.Msg {
	for waitedOut(open, after) {
		body := w.source.body(open, w.session, w.rows, w.shown)
		switch {
		case open.Err() != nil:
			return nil
		case body.news(w.shown):
			return previewBodyMsg{gen: w.gen, body: body}
		case w.every <= 0:
			return nil
		}
		if body.kind == w.shown.kind {
			// It looks the same, and was read from something newer.
			w.shown = body
		}
		after = w.every
	}
	return nil
}

// waitedOut waits for d, reporting false where ctx ended first.
func waitedOut(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// watchPreview begins a watch of the session shown, its first read after a
// while. It takes the place of any before it.
func (m *Model) watchPreview(after time.Duration) tea.Cmd {
	p := &m.preview
	p.rest()
	p.gen++
	p.watched = p.wantedRows()
	ctx, stop := context.WithCancel(context.Background())
	p.stop = stop
	watch := previewWatch{
		source: previewSource{history: m.history}, session: p.session, rows: p.watched,
		gen: p.gen, every: p.every, shown: p.body,
	}
	if p.asleep {
		watch.source.saved = m.transcripts
	}
	return func() tea.Msg { return watch.next(ctx, after) }
}

// wantedRows is how much history the view needs read above the screen: all of
// it, once it is off the foot.
func (p previewPane) wantedRows() int {
	if p.scrolled {
		return 0
	}
	return previewTail
}

// followPreview has the preview show what is under the cursor now, and reads it for
// as long as it is on screen. An arrow held down reads no session it only passes.
// What a session saved is shown no more once it is listed running.
func (m *Model) followPreview() tea.Cmd {
	p := &m.preview
	if m.previewForm() == previewNowhere || m.activePage != PageSessions || m.modal != modalNone && !m.fillsScreen() {
		p.rest()
		return nil
	}
	s, _ := m.previewed()
	var after time.Duration
	if turned := s.Name != p.session; turned || p.body.saved && !s.notRunning() {
		if turned && !p.fresh {
			after = p.settle
		}
		p.show(s)
		p.fresh = p.fresh && s.Name == ""
		if s.NotAnswering {
			after = max(p.every, p.settle)
		}
	}
	p.followFoot(m.previewRoom())
	switch {
	case s.Name == "", p.stop != nil && p.asleep == s.notRunning() && p.watched == p.wantedRows():
		return nil
	case p.stop != nil && p.asleep == s.notRunning() && !p.scrolled:
		// Back at the foot, whose lines it has.
		after = p.every
	}
	p.asleep = s.notRunning()
	return m.watchPreview(after)
}

// landPreview shows what the watch of the session shown found, and has it go on.
func (m *Model) landPreview(msg previewBodyMsg) tea.Cmd {
	p := &m.preview
	if msg.gen != p.gen || p.stop == nil {
		return nil
	}
	p.land(msg.body)
	if p.every <= 0 {
		return nil
	}
	return m.watchPreview(p.every)
}
