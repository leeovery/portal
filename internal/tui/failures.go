package tui

import (
	"errors"
	"slices"
	"time"

	tea "charm.land/bubbletea/v2"
)

// failures are why what the user asked for, and went on from, didn't happen, the
// first of them being said. It counts as told, and goes, only once it has been on
// screen a while and the user has answered it: until then it is still to be said,
// by the next picker or as Portal exits.
type failures struct {
	untold []error
	// shown is that the first is on screen, and gen tells this showing of it from
	// any before.
	shown bool
	gen   uint64
	// lasted is that it has been on screen long enough to read, and answered that
	// the user has done something since it was.
	lasted, answered bool
	// escaped is that an Esc has been spent on answering it, so the next is for
	// whatever else Esc is.
	escaped bool
}

// failureLastedMsg is that the failure shown as gen has been on screen long enough
// to read.
type failureLastedMsg struct{ gen uint64 }

// failureOf is an error about of alone, whatever else is called the same.
type failureOf struct {
	of string
	error
}

func (e failureOf) Unwrap() error { return e.error }

// FailureOf is err as a failure of what of names for certain: a session by its name, a
// project by its folder. It is nil where err is.
func FailureOf(of string, err error) error {
	if err == nil {
		return nil
	}
	return failureOf{of, err}
}

// notOpened is why a session wasn't opened, which holds for as long as it is where it
// was.
type notOpened struct{ error }

func (e notOpened) Unwrap() error { return e.error }

// notSnoozed is why a session couldn't be snoozed, which holds for as long as it runs.
type notSnoozed struct{ error }

func (e notSnoozed) Unwrap() error { return e.error }

// failedToOpen has err told, why the session name was not opened.
func (m *Model) failedToOpen(name string, err error) {
	m.failures.add(FailureOf(name, notOpened{err}))
}

// sameFailure reports whether a and b are the one thing failing alike.
func sameFailure(a, b error) bool {
	aOf, _ := errors.AsType[failureOf](a)
	bOf, _ := errors.AsType[failureOf](b)
	return aOf.of == bOf.of && a.Error() == b.Error()
}

// AddFailures is failed with each of more to tell too. One takes the place of the same
// failure before it, so what fails, is asked for again and fails again is told once,
// afresh.
func AddFailures(failed []error, more ...error) []error {
	failed = slices.Clone(failed)
	for _, err := range more {
		failed = append(slices.DeleteFunc(failed, func(was error) bool { return sameFailure(was, err) }), err)
	}
	return failed
}

func (f *failures) add(err error) {
	if i := slices.IndexFunc(f.untold, func(was error) bool { return sameFailure(was, err) }); i >= 0 {
		f.drop(f.untold[i])
	}
	f.untold = AddFailures(f.untold, err)
}

// drop lets go of err, where it is still to be told.
func (f *failures) drop(err error) {
	i := slices.Index(f.untold, err)
	if i < 0 {
		return
	}
	if i == 0 {
		f.shown, f.lasted, f.answered, f.escaped = false, false, false, false
	}
	f.untold = slices.Delete(slices.Clone(f.untold), i, i+1)
}

// dropNotOpened lets go of why the session name was not opened, reporting whether
// there was anything to.
func (f *failures) dropNotOpened(name string) bool { return dropOf[notOpened](f, name) }

// dropNotSnoozed is dropNotOpened for why it couldn't be snoozed.
func (f *failures) dropNotSnoozed(name string) bool { return dropOf[notSnoozed](f, name) }

// dropOf lets go of the failure of the session name that is a K, reporting whether there
// was one.
func dropOf[K error](f *failures, name string) bool {
	i := slices.IndexFunc(f.untold, func(err error) bool {
		of, _ := errors.AsType[failureOf](err)
		_, is := errors.AsType[K](err)
		return is && of.of == name
	})
	if i < 0 {
		return false
	}
	f.drop(f.untold[i])
	return true
}

// said is the one to say, empty for none.
func (f failures) said() string {
	if len(f.untold) == 0 {
		return ""
	}
	return f.untold[0].Error()
}

// settle lets go of the one said once it counts as told, reporting whether it did.
func (f *failures) settle() bool {
	told := f.lasted && f.answered && len(f.untold) > 0
	if told {
		f.drop(f.untold[0])
	}
	return told
}

// escFirst reports whether an Esc would be the first on the failure to be said.
func (f failures) escFirst() bool { return len(f.untold) > 0 && !f.escaped }

// failureOnScreen reports whether a failure is where the user can read it: in the
// card open, on a signpost, or in the band over the list or the whole-screen preview.
func (m Model) failureOnScreen() bool {
	said := m.failures.said()
	if said == "" {
		return false
	}
	if kind, ok := cardOf(m.modal); ok {
		return kind.note != nil && m.cardSays(*kind.note(&m)).text == said
	}
	if m.modal == modalSignpost {
		return m.signpostNote().text == said
	}
	if m.modal != modalNone || m.activePage != PageSessions {
		return false
	}
	claim := m.activeNoticeBand
	if m.previewCovers() {
		claim = m.wholeClaim
	}
	_, band, _ := claim()
	return band.text == said
}

// answersFailure reports whether msg is the user's answer to a failure on screen:
// a tap, or a key, but not one typed into a field, which may be typed on unread.
func (m Model) answersFailure(msg tea.Msg) bool {
	switch msg := keyAsPressed(msg).(type) {
	case tea.MouseClickMsg:
		return m.failureOnScreen()
	case tea.KeyPressMsg:
		typed := m.takesText() && typedInto(msg) && !m.actsWithAgent(msg)
		return m.failureOnScreen() && !typed && !m.pressAtRest(msg)
	}
	return false
}

// takesText reports whether a key goes into a field.
func (m Model) takesText() bool {
	if kind, ok := cardOf(m.modal); ok {
		return kind.typing != nil && kind.typing(m)
	}
	return m.filterFocused()
}

// typedInto reports whether pressed, with a field to go into, changes or moves in
// it.
func typedInto(pressed tea.KeyPressMsg) bool {
	if _, moves := moveOf(pressed); moves || keyIsCtrlC(pressed) {
		return false
	}
	switch pressed.Code {
	case tea.KeyEscape, tea.KeyEnter, tea.KeyTab, tea.KeyUp, tea.KeyDown:
		return false
	}
	return true
}

// followFailure is for after every message, answered being that it answered the
// failure that was on screen. One newly on screen has a while to be read.
func (m *Model) followFailure(answered bool) tea.Cmd {
	f := &m.failures
	f.answered = f.answered || answered
	told, was := f.settle(), f.shown
	f.shown = m.failureOnScreen()
	if f.shown == was && !told {
		return nil
	}
	f.gen++
	m.resyncLayout()
	if !f.shown || f.lasted {
		return nil
	}
	gen := f.gen
	return tea.Tick(flashAutoClearDuration, func(time.Time) tea.Msg { return failureLastedMsg{gen} })
}

func (m *Model) noteFailureLasted(msg failureLastedMsg) {
	if f := &m.failures; f.shown && msg.gen == f.gen {
		f.lasted = true
	}
}
