package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/backend"
	"github.com/leeovery/portal/internal/backendtest"
)

func asModel(t *testing.T, tm tea.Model) Model {
	t.Helper()
	m, ok := tm.(Model)
	if !ok {
		t.Fatalf("expected Model, got %T", tm)
	}
	return m
}

func dropCmd(tm tea.Model, _ tea.Cmd) tea.Model { return tm }

func stripANSI(s string) string {
	return ansi.Strip(s)
}

func keySpaceMsg() tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
}

func keyRune(r rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: r, Text: string(r)}
}

// deliver hands m the message a read already returned, as the runtime does
// with one that finished before the user moved on.
func deliver(t *testing.T, m Model, msg tea.Msg) Model {
	t.Helper()
	if msg == nil {
		t.Fatalf("setup: the read returned no message to deliver")
	}
	return asModel(t, dropCmd(m.Update(msg)))
}

func visibleSessionNames(m Model) []string {
	items := m.sessionList.VisibleItems()
	names := make([]string, 0, len(items))
	for _, it := range items {
		si, ok := it.(SessionItem)
		if !ok {
			continue
		}
		names = append(names, si.Session.Name)
	}
	return names
}

func stepSessions(names ...string) []Session {
	sessions := make([]Session, 0, len(names))
	for _, n := range names {
		sessions = append(sessions, Session{Name: n})
	}
	return sessions
}

func modelWithSeams(t *testing.T, sessions []Session, history HistoryReader) Model {
	t.Helper()
	rows := make([]SessionItem, len(sessions))
	for i, s := range sessions {
		rows[i] = SessionItem{Session: s}
	}
	l := newSessionList(sessionItems(rows))
	l.setSize(80, 24)
	return Model{
		themeState:  themeState{active: testDarkTheme(t)},
		sessions:    sessions,
		sessionList: l,
		activePage:  PageSessions,
		termWidth:   80,
		termHeight:  24,
		history:     newPreviewHistory(history),
	}
}

// historyFor holds every one of sessions, each with vt as its history.
func historyFor(t *testing.T, vt string, sessions []Session) *backendtest.Fake {
	t.Helper()
	names := make([]string, 0, len(sessions))
	for _, s := range sessions {
		names = append(names, s.Name)
	}
	return historyFake(t, vt, names...)
}

// historyFake holds each named session with vt as its history.
func historyFake(t *testing.T, vt string, names ...string) *backendtest.Fake {
	t.Helper()
	f := backendtest.New()
	for _, name := range names {
		f.Add(backend.Session{Name: name})
		f.SetHistory(name, []byte(vt))
	}
	return f
}

// landRead delivers what cmd returns, as the runtime does once a preview's
// read comes back.
func landRead(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	if cmd == nil {
		t.Fatalf("expected the preview's read, got no cmd")
	}
	return asModel(t, dropCmd(m.Update(cmd())))
}

// openPreviewOn presses Space on the highlighted session and lands its read.
func openPreviewOn(t *testing.T, m Model) Model {
	t.Helper()
	updated, cmd := m.Update(keySpaceMsg())
	return landRead(t, asModel(t, updated), cmd)
}

func historyCalls(f *backendtest.Fake) []string {
	var names []string
	for _, c := range f.CallsTo(backendtest.OpHistory) {
		names = append(names, c.Name)
	}
	return names
}

type stepListerStub struct {
	steps [][]Session
	err   error
	calls int
}

func (s *stepListerStub) ListSessions() ([]Session, error) {
	idx := s.calls
	s.calls++
	if s.err != nil {
		return nil, s.err
	}
	if idx >= len(s.steps) {
		return s.steps[len(s.steps)-1], nil
	}
	return s.steps[idx], nil
}

func modelWithSeamsAndLister(t *testing.T, sessions []Session, history HistoryReader, lister SessionLister) Model {
	t.Helper()
	m := modelWithSeams(t, sessions, history)
	m.sessionLister = lister
	return m
}

func drainCmdThroughUpdate(t *testing.T, m tea.Model, cmd tea.Cmd) tea.Model {
	t.Helper()
	if cmd == nil {
		return m
	}
	msg := cmd()
	if msg == nil {
		return m
	}
	updated, _ := m.Update(msg)
	return updated
}

// numbered is a history of the numbered lines from first to last.
func numbered(first, last int) string {
	rows := make([]string, 0, last-first+1)
	for i := first; i <= last; i++ {
		rows = append(rows, fmt.Sprintf("line %d", i))
	}
	return strings.Join(rows, "\r\n")
}

func repoRelative(parts ...string) string {
	return filepath.Join(append([]string{"..", ".."}, parts...)...)
}

func readAllTUIProductionFiles(t *testing.T) map[string]string {
	t.Helper()
	matches, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatalf("glob *.go: %v", err)
	}
	out := make(map[string]string, len(matches))
	for _, path := range matches {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", path, err)
		}
		out[path] = string(data)
	}
	if len(out) == 0 {
		t.Fatalf("expected at least one .go production file in working dir; got 0")
	}
	return out
}

// previewing reports whether the preview is on screen, in either form.
func previewing(m Model) bool {
	return m.activePage == PageSessions && m.modal == modalNone && m.previewForm() != previewNowhere
}

// previewTop is the first line of the session's the preview has in view.
func previewTop(m Model) int {
	from, _ := m.preview.view(m.previewRoom())
	return from
}

// previewBody is the lines the preview has in view, as text, right-trimmed.
func previewBody(m Model) []string {
	from, to := m.preview.view(m.previewRoom())
	var rows []string
	for _, line := range m.preview.lines[from:to] {
		rows = append(rows, strings.TrimRight(stripANSI(line), " "))
	}
	return rows
}

func lastBodyRow(m Model) string {
	body := previewBody(m)
	return body[len(body)-1]
}

// stepPreview presses key on the preview and lands the read it leads to.
func stepPreview(t *testing.T, m Model, key tea.KeyPressMsg) Model {
	t.Helper()
	updated, cmd := m.Update(key)
	return landRead(t, asModel(t, updated), cmd)
}

var (
	shiftUp   = tea.KeyPressMsg{Code: tea.KeyUp, Mod: tea.ModShift}
	shiftDown = tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModShift}
	ctrlUp    = tea.KeyPressMsg{Code: tea.KeyUp, Mod: tea.ModCtrl}
	ctrlDown  = tea.KeyPressMsg{Code: tea.KeyDown, Mod: tea.ModCtrl}
	pgUp      = tea.KeyPressMsg{Code: tea.KeyPgUp}
	pgDown    = tea.KeyPressMsg{Code: tea.KeyPgDown}
	ctrlU     = tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl}
	ctrlD     = tea.KeyPressMsg{Code: 'd', Mod: tea.ModCtrl}
	keyHome   = tea.KeyPressMsg{Code: tea.KeyHome}
	keyEnd    = tea.KeyPressMsg{Code: tea.KeyEnd}
)
