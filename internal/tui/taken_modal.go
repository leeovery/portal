package tui

import (
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/leeovery/portal/internal/theme"
)

// Taken is a session another terminal took from this one, which the picker
// opens on: its name, and where it went, empty when that isn't known.
type Taken struct {
	Session string
	By      string
}

const (
	takenTitleGlyph = "⇄"
	takenTitle      = "Open on another device"
	takenByLead     = "Taken by "
	takenByEnd      = "."

	takenKeyBack     = "⏎"
	takenLabelBack   = "take it back"
	takenKeyWatch    = "space"
	takenLabelWatch  = "watch"
	takenLabelPicker = "picker"

	takenOverSSH   = "SSH from "
	takenOnThisMac = " on this Mac"
	takenUnknown   = "another terminal on this Mac"

	takenEndedGlyph   = "✕"
	takenEndedTitle   = "Session ended"
	takenEndedByLead  = "Ended after it was taken by "
	takenEndedUnknown = "It has ended."
	takenKeyQuit      = "q"
	takenLabelQuit    = "quit"
)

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
			return takenOverSSH + fields[0]
		}
	}
	if app, ok := lookup("TERM_PROGRAM"); ok {
		if app = strings.TrimSpace(printableOf(app)); app != "" {
			if name, known := appNames[app]; known {
				app = name
			}
			return app + takenOnThisMac
		}
	}
	return takenUnknown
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

// takenModalSpec is the kill prompt's confirmation, titled as the help modal
// is and in no destructive colour, since nothing is lost, for the session
// another terminal took, shown as name in the accent: then where it went,
// by, when that is known. Enter takes it back, Space watches it, and Esc
// goes to the picker. Once the session has ended, it says so instead.
func takenModalSpec(name, by string, ended bool, th theme.Theme, colourless bool) destructiveConfirmSpec {
	rows := accentNameRows(name, th, colourless)
	if ended {
		return takenEndedSpec(rows, by, th, colourless)
	}
	spec := destructiveConfirmSpec{
		header:       modalTitle(takenTitleGlyph, takenTitle, th, colourless),
		targetRows:   rows,
		confirmKey:   takenKeyBack,
		confirmLabel: takenLabelBack,
		keep:         footerHintGroup{key: takenKeyWatch, label: takenLabelWatch},
		cancelLabel:  takenLabelPicker,
	}
	if by != "" {
		spec.consequence = takenByLead + by + takenByEnd
	}
	return spec
}

// accentNameRows is the session's name in a modal that destroys nothing: in the
// accent, wrapped to the modal's width.
func accentNameRows(name string, th theme.Theme, colourless bool) []string {
	lines := wrappedLines(name, destructiveBodyWidth)
	rows := make([]string, 0, len(lines))
	for _, line := range lines {
		rows = append(rows, headerStyle(th.AccentPrimary, th, colourless).Bold(true).Render(line))
	}
	return rows
}

// takenEndedSpec is the taken modal once its session has ended, the session
// shown as rows: titled so, then that it ended after it was taken by where it
// went, which is all Portal can tell of how it ended. Enter or Esc goes to the
// picker, the hint naming Enter alone, and q quits.
func takenEndedSpec(rows []string, by string, th theme.Theme, colourless bool) destructiveConfirmSpec {
	spec := destructiveConfirmSpec{
		header:      modalTitle(takenEndedGlyph, takenEndedTitle, th, colourless),
		targetRows:  rows,
		consequence: takenEndedUnknown,
		hints:       []footerHintGroup{{takenKeyBack, takenLabelPicker}, {takenKeyQuit, takenLabelQuit}},
	}
	if by != "" {
		spec.consequence = takenEndedByLead + by + takenByEnd
	}
	return spec
}

func renderTakenModalOnClearedCanvas(name, by string, ended bool, width, height int, th theme.Theme, colourless bool) string {
	return placeModal(destructiveConfirmLayout(takenModalSpec(name, by, ended, th, colourless), th, colourless), 0, width, height, th, colourless)
}

// Enter takes the session back, attaching it here; Space watches it in the
// preview, attaching nothing; Esc leaves it where it went, going to the
// picker, re-read, the cursor still on its row. Every other key is ignored.
func (m Model) updateTakenModal(msg tea.Msg) (tea.Model, tea.Cmd) {
	keyMsg, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	if m.takenEnded {
		return m.updateTakenEnded(keyMsg)
	}
	switch {
	case keyIsCode(keyMsg, tea.KeyEnter):
		name := m.takenSession.Name
		return m.closeTaken().openSession(name)
	case keyIsCode(keyMsg, tea.KeySpace):
		return m.watchTaken()
	case keyIsCode(keyMsg, tea.KeyEscape):
		m = m.closeTaken()
		return m, m.fetchSessionsCmd()
	}
	return m, nil
}

// Once the taken session has ended, Enter and Esc go to the picker, re-read
// so the session's row is gone, Esc as it does before; q quits, to the shell.
// Every other key is ignored, so one pressed as the modal turns does nothing
// it didn't mean.
func (m Model) updateTakenEnded(keyMsg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch {
	case keyIsCode(keyMsg, tea.KeyEnter), keyIsCode(keyMsg, tea.KeyEscape):
		m = m.closeTaken()
		return m, m.fetchSessionsCmd()
	case isRuneKey(keyMsg, takenKeyQuit):
		return m, tea.Quit
	}
	return m, nil
}

// watchTaken opens the preview on the taken session, which closes back to
// the modal. With no preview to open, the modal stays.
func (m Model) watchTaken() (tea.Model, tea.Cmd) {
	if m.history.reader == nil {
		return m, nil
	}
	m.modal, m.watchingTaken = modalNone, true
	m.watchedOff = false
	m.preview.open(false)
	m.sawHighlighted(idOf(m.highlighted())) // The prompt names it.
	m.uncover()
	return m, nil
}

// closeTaken closes the taken modal, and the watch of it with the modal.
func (m Model) closeTaken() Model {
	m.modal, m.watchingTaken, m.takenEnded = modalNone, false, false
	m.takenSession, m.takenBy = Session{}, ""
	return m
}
