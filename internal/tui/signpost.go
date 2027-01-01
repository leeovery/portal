package tui

import (
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/theme"
)

// Whereabouts is what has become of a session this terminal was showing.
type Whereabouts int

const (
	// Elsewhere is running, in another terminal.
	Elsewhere Whereabouts = iota
	// InBackground is running, in no terminal.
	InBackground
	// Snoozed is put to sleep, by a snooze.
	Snoozed
	// Killed is ended by a kill, and kept for its user to open again.
	Killed
	// Ended is gone, however else it went.
	Ended
)

// Signpost is a session that left this terminal with nobody here asking it to: another
// terminal took it, or it was snoozed or killed from somewhere else. The picker opens on a
// screen that says where it is, and follows it.
type Signpost struct {
	Session string
	Where   Whereabouts
	// By is where another terminal took it, empty when that isn't known.
	By string
	// Since is when this terminal began showing it: whatever took it did so after.
	Since time.Time
}

// signpost is the screen a Signpost opens, up while it names a session.
type signpost struct {
	Signpost
	session Session
	// watching is set while its preview is up in its place, closing back to it, and
	// steppedOff once the user has stepped from there to another session.
	watching, steppedOff bool
}

func (s signpost) up() bool { return s.session.Name != "" }

// follows is whether there is anything still to follow: a session that has ended
// doesn't come back, as one killed may.
func (s signpost) follows() bool { return s.up() && s.Where != Ended }

// signpostLook is how the screen is drawn over one of the whereabouts, and what
// its keys are called there.
type signpostLook struct {
	glyph, title string
	hints        []footerHintGroup
}

const (
	signpostKeyOpen     = "⏎"
	signpostKeyPreview  = "space"
	signpostKeyPicker   = "esc"
	signpostKeyQuit     = "q"
	signpostLabelPicker = "picker"

	overSSH         = "SSH from "
	onThisMac       = " on this Mac"
	anotherTerminal = "another terminal on this Mac"
)

func (w Whereabouts) look() signpostLook {
	live := func(open, preview string) []footerHintGroup {
		return []footerHintGroup{{signpostKeyOpen, open}, {signpostKeyPreview, preview}, {signpostKeyPicker, signpostLabelPicker}}
	}
	switch w {
	case InBackground:
		return signpostLook{"▹", "Running in the background", live("open", "watch")}
	case Snoozed:
		return signpostLook{stateAsleep.look().glyph, "Snoozed", live("open", "preview")}
	case Killed:
		return signpostLook{stateKilled.look().glyph, "Killed", live("open", "preview")}
	case Ended:
		return signpostLook{"✕", "Session ended", []footerHintGroup{{signpostKeyOpen, signpostLabelPicker}, {signpostKeyQuit, "quit"}}}
	}
	return signpostLook{"⇄", "Open on another device", live("take it back", "watch")}
}

// says is the line under the session's name, as of now, empty for none.
func (s signpost) says(now time.Time) string {
	switch s.Where {
	case InBackground:
		return ""
	case Snoozed:
		if !s.session.Asleep {
			return "" // Listed running since: what its row says began isn't its sleep.
		}
		if ago := agoWords(s.session.since(), now); ago != "" {
			return "Snoozed " + ago + "."
		}
		return ""
	case Killed:
		if !s.session.killed() {
			return "" // Listed running since, so it has no such time.
		}
		return "Killed " + agoWords(s.session.Killed, now) + "."
	case Ended:
		// Portal can't tell where a session was ended, only where it had gone.
		if s.By != "" {
			return "Ended after it was taken by " + s.By + "."
		}
		return "It has ended."
	}
	if s.By == "" {
		return ""
	}
	return "Taken by " + s.By + "."
}

// appNames are the names TERM_PROGRAM gives terminal apps that differ from
// the apps' own.
var appNames = map[string]string{"ghostty": "Ghostty"}

// WhereFrom is where a session goes as this process takes it, in the words
// the screen of the terminal it was taken from shows, read from this
// process's environment through lookup: over SSH, the client's address; else
// the terminal app TERM_PROGRAM names, on this Mac; else another terminal on
// this Mac.
func WhereFrom(lookup func(string) (string, bool)) string {
	if conn, ok := lookup("SSH_CONNECTION"); ok {
		if fields := strings.Fields(printableOf(conn)); len(fields) > 0 {
			return overSSH + fields[0]
		}
	}
	if app, ok := lookup("TERM_PROGRAM"); ok {
		if app = strings.TrimSpace(printableOf(app)); app != "" {
			if name, known := appNames[app]; known {
				app = name
			}
			return app + onThisMac
		}
	}
	return anotherTerminal
}

// printableOf is s without the characters a terminal would act on rather
// than show.
func printableOf(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return -1
	}, s)
}

// signpostSpec is the screen as the kill prompt's box, titled as the help modal is
// and in no destructive colour, since nothing is lost: the session's name in the
// accent, what is known of where it is as of now, then note.
func signpostSpec(s signpost, now time.Time, note cardNote, th theme.Theme, colourless bool) destructiveConfirmSpec {
	look := s.Where.look()
	return destructiveConfirmSpec{
		header:      modalTitle(look.glyph, look.title, th, colourless),
		targetName:  s.session.DisplayName(),
		harmless:    true,
		consequence: s.says(now),
		note:        note,
		hints:       look.hints,
	}
}

func renderSignpostOnClearedCanvas(s signpost, now time.Time, note cardNote, width, height int, th theme.Theme, colourless bool) string {
	return placeConfirmation(signpostSpec(s, now, note, th, colourless), width, height, th, colourless)
}

// signpostNote is what the screen says of an open asked for there: that it is taking
// a while, or why one came to nothing.
func (m Model) signpostNote() cardNote {
	if said, live := m.openingClaim(); live {
		return cardNote{text: said.text}
	}
	return cardNote{text: m.failures.said(), amiss: true}
}

// Enter opens the session here, the screen staying up until it does. Space shows it in
// the preview, attaching nothing. Esc goes to the picker, re-read, the cursor on its row:
// put back there, where it was killed meanwhile, but not for one killed still, whose row
// no cursor goes to. Every other key is ignored.
func (m Model) updateSignpost(msg tea.Msg) (tea.Model, tea.Cmd) {
	keyMsg, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	if !m.signpost.follows() {
		return m.updateSignpostEnded(keyMsg)
	}
	switch {
	case keyIsCode(keyMsg, tea.KeyEnter):
		return m.openSignposted()
	case keyIsCode(keyMsg, tea.KeySpace):
		return m.watchSignposted()
	case keyIsCode(keyMsg, tea.KeyEscape):
		m.moveSessionCursor(m.signpost.session.Name)
		m = m.closeSignpost()
		return m, m.fetchSessionsCmd()
	}
	return m, nil
}

// Once the session has ended, Enter and Esc go to the picker, re-read so the
// session's row is gone, Esc as it does before; q quits, to the shell. Every other
// key is ignored, so one pressed as the screen turns does nothing it didn't mean.
func (m Model) updateSignpostEnded(keyMsg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case keyIsCode(keyMsg, tea.KeyEnter), keyIsCode(keyMsg, tea.KeyEscape):
		m = m.closeSignpost()
		return m, m.fetchSessionsCmd()
	case isRuneKey(keyMsg, signpostKeyQuit):
		return m.quit()
	}
	return m, nil
}

// openSignposted opens the screen's session by its row, which is one killed's only way
// back.
func (m Model) openSignposted() (tea.Model, tea.Cmd) {
	return m.openRow(m.rowOf(m.signpost.session.Name))
}

// watchSignposted opens the preview on the screen's session, which closes back to
// it. With no preview to open, the screen stays.
func (m Model) watchSignposted() (tea.Model, tea.Cmd) {
	if m.history.reader == nil {
		return m, nil
	}
	m.modal, m.signpost.watching, m.signpost.steppedOff = modalNone, true, false
	m.preview.open(false)
	m.sawHighlighted(idOf(m.highlighted())) // The screen names it.
	m.uncover()
	return m, nil
}

// closeSignpost closes the screen, and the preview in its place with it.
func (m Model) closeSignpost() Model {
	m.modal, m.signpost = modalNone, signpost{}
	return m
}
