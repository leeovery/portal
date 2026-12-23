package tui

import (
	"fmt"
	"slices"
	"sort"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/leeovery/portal/internal/project"
	"github.com/leeovery/portal/internal/resolver"
	"github.com/leeovery/portal/internal/theme"
)

const (
	editHeaderPrefix  = "Edit Project "
	editModeIndicator = "◉ EDIT MODE"

	editLabelName    = "NAME"
	editLabelAliases = "ALIASES"
	editLabelTags    = "TAGS"

	editAddSlot = "+ add"

	// Also anchors the panel's body width, so the panel size is stable
	// regardless of value length.
	editNameInnerWidth = 56

	editChipPadX = 1

	editFieldGap = ""
)

type inputBoxState int

const (
	inputBoxIdle inputBoxState = iota
	inputBoxFocused
	inputBoxEditing
)

type editField int

const (
	editFieldName editField = iota
	editFieldAliases
	editFieldTags
)

type editMode int

const (
	editModeNavigate editMode = iota
	editModeEdit
)

func inputBoxBorderToken(state inputBoxState, th theme.Theme) theme.Token {
	switch state {
	case inputBoxFocused:
		return th.AccentPrimary
	case inputBoxEditing:
		return th.AccentAttention
	default:
		return th.Border
	}
}

// No fill, by design: a border glyph owns a full cell with one background, so a
// fill either leaves a half-cell gap or bleeds past it — state rides the border.
func renderInputBox(content string, state inputBoxState, rounded bool, innerWidth int, th theme.Theme, colourless bool) []string {
	border := lipgloss.NormalBorder()
	if rounded {
		border = lipgloss.RoundedBorder()
	}
	style := lipgloss.NewStyle().
		Border(border).
		Padding(0, editChipPadX)
	if innerWidth > 0 {
		style = style.Width(innerWidth)
	}
	if !colourless {
		style = style.BorderForeground(inputBoxBorderToken(state, th).Color())
	}
	return strings.Split(style.Render(content), "\n")
}

func editChipContent(value string, editing bool, cursor int, th theme.Theme, colourless bool) string {
	if editing {
		return renderEditableValue(value, cursor, th, colourless)
	}
	return headerStyle(th.TextPrimary, th, colourless).Render(value)
}

// Rendered width is always len(value)+1 — a mid cursor overlays a rune and
// appends a trailing blank — so the box never resizes as the cursor moves. The
// reverse-video block survives NO_COLOR as the editing signal.
func renderEditableValue(value string, cursor int, th theme.Theme, colourless bool) string {
	runes := []rune(value)
	if cursor < 0 {
		cursor = 0
	}
	if cursor > len(runes) {
		cursor = len(runes)
	}
	before := string(runes[:cursor])
	cursorGlyph := " "
	after := ""
	trailing := ""
	if cursor < len(runes) {
		cursorGlyph = string(runes[cursor])
		after = string(runes[cursor+1:])
		trailing = " "
	}

	textStyle := headerStyle(th.TextPrimary, th, colourless)
	cursorStyle := lipgloss.NewStyle().Reverse(true)
	if !colourless {
		cursorStyle = cursorStyle.
			Foreground(th.AccentAttention.Color()).
			Background(th.Canvas.Color())
	}

	var b strings.Builder
	b.WriteString(textStyle.Render(before))
	b.WriteString(cursorStyle.Render(cursorGlyph))
	b.WriteString(textStyle.Render(after))
	if trailing != "" {
		b.WriteString(headerCanvasBg(th, colourless).Render(trailing))
	}
	return b.String()
}

func (m Model) renderEditProjectContent() string {
	th := m.themeState.active
	return renderJoinedPanel(m.editModalLayout().compartments, th.Border, th, m.colourless)
}

// editModalLayout is the modal's panel: its title, and why the last edit wasn't
// kept above its key hints, hold still, and its fields scroll.
func (m Model) editModalLayout() panelLayout {
	th, colourless := m.themeState.active, m.colourless

	header := []string{m.editModalHeaderRow(th, colourless)}
	body := m.editModalBodyRows(th, colourless)
	footer := append(m.editFaultRows(th, colourless), m.editModalFooterRow(th, colourless))

	return panelLayout{compartments: [][]string{header, body, footer}, head: 1, foot: 1}
}

// editModalOffset is how far the fields scroll for room rows of them to show
// the focused field whole, or its top where it's taller than the room: as
// little as that takes, from the top.
func (m Model) editModalOffset(room int) int {
	fields := m.editModalFields(m.themeState.active, m.colourless)
	start := 0
	for _, f := range fields[:m.editFocus] {
		start += len(f) + 1
	}
	end := start + len(fields[m.editFocus])
	return min(start, max(end-room, 0))
}

// Computed from state-independent constants so toggling navigate↔edit never
// resizes the panel.
func (m Model) editPanelContentWidth() int {
	w := editNameInnerWidth + 2
	if hw := editHeaderNaturalWidth(m.editProject.Name); hw > w {
		w = hw
	}
	if fw := editFooterWidestWidth(); fw > w {
		w = fw
	}
	return w
}

func editHeaderNaturalWidth(name string) int {
	return lipgloss.Width(editHeaderPrefix) + lipgloss.Width(name) +
		editHeaderBadgeGap + lipgloss.Width(editModeIndicator)
}

func editFooterWidestWidth() int {
	return lipgloss.Width(strings.Join([]string{
		"⏎ save", "esc discard", "←→ cursor", "empty on save = delete",
	}, footerEntrySeparator))
}

const editHeaderBadgeGap = 3

func (m Model) editModalHeaderRow(th theme.Theme, colourless bool) string {
	prefix := headerStyle(th.TextPrimary, th, colourless).Bold(true).Render(editHeaderPrefix)
	name := headerStyle(th.TextMuted, th, colourless).Render(m.editProject.Name)
	left := lipgloss.JoinHorizontal(lipgloss.Top, prefix, name)
	return renderHeaderWithBadge(left, m.editPanelContentWidth(), m.editMode == editModeEdit, editModeIndicator, th, colourless)
}

// A hidden badge renders as a same-width blank so toggling never resizes the panel.
func renderHeaderWithBadge(left string, contentWidth int, showBadge bool, badgeText string, th theme.Theme, colourless bool) string {
	leftWidth := lipgloss.Width(left)
	badgeWidth := lipgloss.Width(badgeText)
	spacerWidth := max(contentWidth-leftWidth-badgeWidth, 0)
	spacer := headerCanvasBg(th, colourless).Render(strings.Repeat(" ", spacerWidth))

	var badge string
	if showBadge {
		badge = headerStyle(th.AccentAttention, th, colourless).Bold(true).Render(badgeText)
	} else {
		badge = headerCanvasBg(th, colourless).Render(strings.Repeat(" ", badgeWidth))
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, left, spacer, badge)
}

// Every appended element must be a single line — a multi-line row would defeat
// panelInsetRow's per-line padding and overrun the panel frame.
func (m Model) editModalBodyRows(th theme.Theme, colourless bool) []string {
	fields := m.editModalFields(th, colourless)
	rows := fields[0]
	for _, f := range fields[1:] {
		rows = append(rows, editFieldGap)
		rows = append(rows, f...)
	}
	return rows
}

// editModalFields are each field's rows, its label's and its box's, indexed
// by editField.
func (m Model) editModalFields(th theme.Theme, colourless bool) [][]string {
	return [][]string{
		editFieldName: append([]string{m.editFieldLabelRow(editLabelName, editFieldName, th, colourless)},
			m.editNameInputRows(th, colourless)...),
		editFieldAliases: append([]string{m.editFieldLabelRow(editLabelAliases, editFieldAliases, th, colourless)},
			m.editChipFieldRows(editFieldAliases, m.editAliases, m.editAliasCursor, th, colourless)...),
		editFieldTags: append([]string{m.editFieldLabelRow(editLabelTags, editFieldTags, th, colourless)},
			m.editChipFieldRows(editFieldTags, m.editTags, m.editTagCursor, th, colourless)...),
	}
}

func (m Model) editFieldLabelRow(label string, field editField, th theme.Theme, colourless bool) string {
	token := th.TextMuted
	if m.editFocus == field {
		token = th.AccentPrimary
	}
	return headerStyle(token, th, colourless).Render(label)
}

func (m Model) editNameInputRows(th theme.Theme, colourless bool) []string {
	focused := m.editFocus == editFieldName
	editing := focused && m.editMode == editModeEdit

	var content string
	switch {
	case editing:
		content = renderEditableValue(m.editBuffer, m.editCursor, th, colourless)
	default:
		content = headerStyle(th.TextPrimary, th, colourless).Render(m.editName)
	}
	return renderInputBox(content, boxStateFor(focused, editing), true, editNameInnerWidth, th, colourless)
}

func boxStateFor(focused, editing bool) inputBoxState {
	switch {
	case editing:
		return inputBoxEditing
	case focused:
		return inputBoxFocused
	default:
		return inputBoxIdle
	}
}

func (m Model) editChipFieldRows(field editField, chips []string, cursor int, th theme.Theme, colourless bool) []string {
	focused := m.editFocus == field
	editing := focused && m.editMode == editModeEdit

	// Each segment is a 3-row slice (top/middle/bottom of one box); the
	// segments are transposed and joined column-wise into 3 bands.
	segments := make([][]string, 0, len(chips)+2)
	for i, chip := range chips {
		chipFocused := focused && cursor == i && m.editMode == editModeNavigate
		chipEditing := editing && cursor == i && !m.editIsNewChip
		value := chip
		if chipEditing {
			value = m.editBuffer
		}
		segments = append(segments, m.chipBoxRows(value, chipFocused, chipEditing, th, colourless))
	}

	if editing && m.editIsNewChip && cursor == len(chips) {
		segments = append(segments, m.chipBoxRows(m.editBuffer, false, true, th, colourless))
	}

	addFocused := focused && cursor == len(chips) && m.editMode == editModeNavigate
	segments = append(segments, m.addSlotRows(addFocused, th, colourless))
	return joinChipRowBands(segments, th, colourless)
}

func (m Model) chipBoxRows(value string, focused, editing bool, th theme.Theme, colourless bool) []string {
	content := editChipContent(value, editing, m.editCursor, th, colourless)
	return renderInputBox(content, boxStateFor(focused, editing), false, -1, th, colourless)
}

func (m Model) addSlotRows(focused bool, th theme.Theme, colourless bool) []string {
	token := th.TextFaint
	if focused {
		token = th.AccentPrimary
	}
	slot := headerStyle(token, th, colourless).Render(editAddSlot)
	width := lipgloss.Width(slot)
	blank := headerCanvasBg(th, colourless).Render(strings.Repeat(" ", width))
	return []string{blank, slot, blank}
}

func joinChipRowBands(segments [][]string, th theme.Theme, colourless bool) []string {
	if len(segments) == 0 {
		return nil
	}
	gap := headerCanvasBg(th, colourless).Render(" ")
	bands := make([]string, 3)
	for band := range 3 {
		parts := make([]string, 0, len(segments)*2-1)
		for i, seg := range segments {
			if i > 0 {
				parts = append(parts, gap)
			}
			parts = append(parts, seg[band])
		}
		bands[band] = lipgloss.JoinHorizontal(lipgloss.Top, parts...)
	}
	return bands
}

// The most rows a fault takes, so the fields under it keep room on a short
// terminal. A longer one is cut, and the log has the whole of a store's.
const editFaultMaxRows = 4

// editFaultRows is why the last edit wasn't kept, wrapped to the panel's own
// width so it never resizes it; none when it was.
func (m Model) editFaultRows(th theme.Theme, colourless bool) []string {
	if m.editFault == "" {
		return nil
	}
	lead := flashWarningGlyph + " "
	indent := lipgloss.Width(lead)
	style := headerStyle(th.AccentAttention, th, colourless)
	rows := wrapCappedAtSpaces(m.editFault, m.editPanelContentWidth()-indent, editFaultMaxRows, footerEllipsis)
	for i, row := range rows {
		rows[i] = style.Render(lead + row)
		lead = strings.Repeat(" ", indent)
	}
	return rows
}

func (m Model) editModalFooterRow(th theme.Theme, colourless bool) string {
	groups := m.editFooterGroups()
	if m.editMode == editModeEdit {
		return m.editModalEditingFooterRow(groups, th, colourless)
	}
	return joinFooterGroups(groups, th, colourless)
}

func (m Model) editModalEditingFooterRow(groups []footerHintGroup, th theme.Theme, colourless bool) string {
	left, right := splitConsequenceGroup(groups)

	leftSeg := joinFooterGroups(left, th, colourless)
	rightSeg := joinFooterGroups(right, th, colourless)

	width := m.editPanelContentWidth()
	spacerWidth := max(width-lipgloss.Width(leftSeg)-lipgloss.Width(rightSeg), 0)
	spacer := headerCanvasBg(th, colourless).Render(strings.Repeat(" ", spacerWidth))
	return lipgloss.JoinHorizontal(lipgloss.Top, leftSeg, spacer, rightSeg)
}

func splitConsequenceGroup(groups []footerHintGroup) (left, right []footerHintGroup) {
	if n := len(groups); n > 0 && groups[n-1].key == "" {
		return groups[:n-1], groups[n-1:]
	}
	return groups, nil
}

func joinFooterGroups(groups []footerHintGroup, th theme.Theme, colourless bool) string {
	if len(groups) == 0 {
		return ""
	}
	rendered := make([]string, 0, len(groups))
	for _, g := range groups {
		rendered = append(rendered, renderBlueKeyHint(g.key, g.label, th, colourless))
	}
	sep := headerStyle(th.TextMuted, th, colourless).Render(footerEntrySeparator)
	parts := make([]string, 0, len(rendered)*2-1)
	for i, r := range rendered {
		if i > 0 {
			parts = append(parts, sep)
		}
		parts = append(parts, r)
	}
	return lipgloss.JoinHorizontal(lipgloss.Top, parts...)
}

// The + add slot (a chip field but not a removable chip) uses the name-focused
// variant — there is nothing to remove or move.
func (m Model) editFooterGroups() []footerHintGroup {
	if m.editMode == editModeEdit {
		return []footerHintGroup{
			{"⏎", "save"},
			{"esc", "discard"},
			{"←→", "cursor"},
			{"", "empty on save = delete"},
		}
	}
	if m.focusedOnChip() {
		return []footerHintGroup{
			{"⏎/e", "edit"},
			{"x", "remove"},
			{"←→", "move"},
			{"⇥", "next field"},
			{"esc", "close"},
		}
	}
	return []footerHintGroup{
		{"⏎/e", "edit"},
		{"⇥", "next field"},
		{"esc", "close"},
	}
}

func (m Model) handleEditProjectKey() (tea.Model, tea.Cmd) {
	pi, ok := m.selectedProjectItem()
	if !ok {
		return m, nil
	}
	if m.projectEditor == nil || m.aliasEditor == nil {
		return m, nil
	}

	m.modal = modalEditProject
	m.editProject = pi.Project
	m.editName = pi.Project.Name
	m.editMode = editModeNavigate
	m.editFocus = editFieldName
	m.editChanged = false
	m.editFault = ""
	m.editAliasCursor = 0
	m.editTagCursor = 0
	m.resetEditBuffer()

	// Clone so mutating the buffer never aliases the stored project slice.
	m.editTags = slices.Clone(pi.Project.Tags)

	// Load() returns a map, so sort the matches for a stable chip order.
	allAliases, err := m.aliasEditor.Load()
	if err != nil {
		m.editAliases = nil
		m.faultEdit("couldn't read the aliases", err)
	} else {
		var matching []string
		for name, path := range allAliases {
			if path == pi.Project.Path {
				matching = append(matching, name)
			}
		}
		sort.Strings(matching)
		m.editAliases = matching
	}

	return m, nil
}

func (m *Model) resetEditBuffer() {
	m.editBuffer = ""
	m.editCursor = 0
	m.editIsNewChip = false
}

func (m Model) updateEditProjectModal(msg tea.Msg) (tea.Model, tea.Cmd) {
	keyMsg, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	m.editFault = ""
	if m.editMode == editModeEdit {
		return m.updateEditModeKey(keyMsg)
	}
	return m.updateNavigateModeKey(keyMsg)
}

func (m Model) updateNavigateModeKey(keyMsg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch keyMsg.Code {
	case tea.KeyEscape:
		return m.closeEditModal()

	case tea.KeyTab:
		if keyMsg.Mod&tea.ModShift != 0 {
			m.focusField(m.prevField())
		} else {
			m.focusField(m.nextField())
		}
		return m, nil

	case tea.KeyDown:
		m.focusField(m.nextField())
		return m, nil

	case tea.KeyUp:
		m.focusField(m.prevField())
		return m, nil

	case tea.KeyLeft:
		m.moveElement(-1)
		return m, nil

	case tea.KeyRight:
		m.moveElement(+1)
		return m, nil

	case tea.KeyEnter:
		return m.enterEditFromNavigate()

	default:
		if keyMsg.Mod != 0 || keyMsg.Text == "" {
			return m, nil
		}
		switch keyMsg.Text {
		case "x":
			return m.deleteFocusedChip()
		case "e":
			// The + add slot uses `+`/Enter, not `e`.
			if m.editFocus == editFieldName || m.focusedOnChip() {
				return m.enterEditFromNavigate()
			}
			return m, nil
		case "+":
			if m.focusedOnAddSlot() {
				return m.enterEditFromNavigate()
			}
			return m, nil
		}
		return m, nil
	}
}

func (m Model) updateEditModeKey(keyMsg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch keyMsg.Code {
	case tea.KeyEscape:
		return m.discardEdit()

	case tea.KeyEnter:
		return m.commitEdit()

	case tea.KeyLeft:
		if m.editCursor > 0 {
			m.editCursor--
		}
		return m, nil

	case tea.KeyRight:
		if m.editCursor < len([]rune(m.editBuffer)) {
			m.editCursor++
		}
		return m, nil

	case tea.KeyBackspace:
		m.backspaceEditBuffer()
		return m, nil

	default:
		// In edit mode x is a literal character, not a delete.
		if keyMsg.Mod != 0 || keyMsg.Text == "" {
			return m, nil
		}
		m.insertEditRunes(keyMsg.Text)
		return m, nil
	}
}

func (m Model) nextField() editField {
	switch m.editFocus {
	case editFieldName:
		return editFieldAliases
	case editFieldAliases:
		return editFieldTags
	default:
		return editFieldName
	}
}

func (m Model) prevField() editField {
	switch m.editFocus {
	case editFieldName:
		return editFieldTags
	case editFieldTags:
		return editFieldAliases
	default:
		return editFieldName
	}
}

// focusField lands a chip field on its trailing + add slot — the common
// action; ← then reaches the existing chips.
func (m *Model) focusField(field editField) {
	m.editFocus = field
	switch field {
	case editFieldAliases:
		m.editAliasCursor = len(m.editAliases)
	case editFieldTags:
		m.editTagCursor = len(m.editTags)
	}
}

// Bounded to [0, len] — index len is the + add slot. A no-op on Name.
func (m *Model) moveElement(delta int) {
	switch m.editFocus {
	case editFieldAliases:
		m.editAliasCursor = clampInt(m.editAliasCursor+delta, 0, len(m.editAliases))
	case editFieldTags:
		m.editTagCursor = clampInt(m.editTagCursor+delta, 0, len(m.editTags))
	}
}

func (m Model) focusedChips() (chips []string, idx int, ok bool) {
	switch m.editFocus {
	case editFieldAliases:
		return m.editAliases, m.editAliasCursor, true
	case editFieldTags:
		return m.editTags, m.editTagCursor, true
	default:
		return nil, 0, false
	}
}

func (m Model) focusedOnChip() bool {
	chips, idx, ok := m.focusedChips()
	return ok && idx < len(chips)
}

func (m Model) focusedOnAddSlot() bool {
	chips, idx, ok := m.focusedChips()
	return ok && idx == len(chips)
}

// Persists the delete immediately; a no-op on the + add slot or Name.
func (m Model) deleteFocusedChip() (tea.Model, tea.Cmd) {
	if !m.focusedOnChip() {
		return m, nil
	}
	switch m.editFocus {
	case editFieldAliases:
		m.removeAlias(m.editAliasCursor)
	case editFieldTags:
		m.removeTag(m.editTagCursor)
	}
	return m, nil
}

// faultEdit says in the modal why an edit wasn't kept.
func (m *Model) faultEdit(what string, err error) {
	m.editFault = fmt.Sprintf("%s: %v", what, err)
}

func (m Model) enterEditFromNavigate() (tea.Model, tea.Cmd) {
	m.editMode = editModeEdit
	switch m.editFocus {
	case editFieldName:
		m.editBuffer = m.editName
		m.editIsNewChip = false
	default:
		chips, idx, _ := m.focusedChips()
		if idx < len(chips) {
			m.editBuffer = chips[idx]
			m.editIsNewChip = false
		} else {
			m.editBuffer = ""
			m.editIsNewChip = true
		}
	}
	m.editCursor = len([]rune(m.editBuffer))
	return m, nil
}

// Never discards — all work is already persisted; it only refreshes the cached
// records when something changed this session.
func (m Model) closeEditModal() (tea.Model, tea.Cmd) {
	m.modal = modalNone
	if m.editChanged {
		m.editChanged = false
		return m, m.loadProjects()
	}
	return m, nil
}

func (m *Model) insertEditRunes(text string) {
	runes := []rune(m.editBuffer)
	pos := clampInt(m.editCursor, 0, len(runes))
	inserted := []rune(text)
	out := make([]rune, 0, len(runes)+len(inserted))
	out = append(out, runes[:pos]...)
	out = append(out, inserted...)
	out = append(out, runes[pos:]...)
	m.editBuffer = string(out)
	m.editCursor = pos + len(inserted)
}

func (m *Model) backspaceEditBuffer() {
	if m.editCursor == 0 {
		return
	}
	runes := []rune(m.editBuffer)
	pos := clampInt(m.editCursor, 0, len(runes))
	m.editBuffer = string(runes[:pos-1]) + string(runes[pos:])
	m.editCursor = pos - 1
}

// A brand-new chip vanishes, an existing chip or Name keeps its prior value.
// Nothing persists.
func (m Model) discardEdit() (tea.Model, tea.Cmd) {
	m.editMode = editModeNavigate
	m.resetEditBuffer()
	// No slice mutation is needed either way — the buffer was never written
	// through — but the index must be re-clamped back into bounds.
	switch m.editFocus {
	case editFieldAliases:
		m.editAliasCursor = clampInt(m.editAliasCursor, 0, len(m.editAliases))
	case editFieldTags:
		m.editTagCursor = clampInt(m.editTagCursor, 0, len(m.editTags))
	}
	return m, nil
}

// Always exits edit mode. A value that can't be kept leaves the field as it was,
// the modal saying why.
func (m Model) commitEdit() (tea.Model, tea.Cmd) {
	value := strings.TrimSpace(m.editBuffer)
	field := m.editFocus
	m.editMode = editModeNavigate

	switch field {
	case editFieldName:
		m.commitName(value)
	case editFieldAliases:
		m.commitAlias(value)
	case editFieldTags:
		m.commitTag(value)
	}

	m.resetEditBuffer()
	return m, nil
}

// An empty Name reverts to the prior value — no Rename call, no error.
func (m *Model) commitName(value string) {
	if value == "" {
		return
	}
	if value == m.editName {
		return
	}
	if m.projectEditor != nil {
		if err := m.projectEditor.Rename(m.editProject.Path, value, "cli"); err != nil {
			m.faultEdit("couldn't rename the project", err)
			return
		}
	}
	m.editName = value
	m.editChanged = true
}

// Empty deletes the chip, and a duplicate dedupes silently: an edited chip goes,
// the one it repeats staying.
func (m *Model) commitAlias(value string) {
	idx := m.editAliasCursor
	switch at := slices.Index(m.editAliases, value); {
	case value == "" || at >= 0 && at != idx:
		m.dropAlias(idx)
	case at < 0:
		m.saveAlias(idx, value)
	}
}

// saveAlias stores value for the chip at idx, or for a new one past the last.
// The old alias goes only once the new one is stored, so a failure between the
// two leaves both, as the modal then shows.
func (m *Model) saveAlias(idx int, value string) {
	if err := m.storeAlias(value); err != nil {
		m.editFault = err.Error()
		return
	}
	m.editChanged = true
	m.editAliases = slices.Insert(m.editAliases, idx, value)
	if idx+1 < len(m.editAliases) {
		m.removeAlias(idx + 1)
		return
	}
	m.editAliasCursor = len(m.editAliases)
}

// storeAlias points the alias name at the project, unless it already names
// another directory. Its error is the user's to read.
func (m *Model) storeAlias(name string) error {
	if m.aliasEditor == nil {
		return nil
	}
	all, err := m.aliasEditor.Load()
	if err != nil {
		return fmt.Errorf("couldn't save alias %s: %w", name, err)
	}
	if path, held := all[name]; held && path != m.editProject.Path {
		return fmt.Errorf("alias %s already names %s", name, resolver.AbbreviateHome(m.home, path))
	}
	if err := m.aliasEditor.SetAndSave(name, m.editProject.Path, "cli"); err != nil {
		return fmt.Errorf("couldn't save alias %s: %w", name, err)
	}
	return nil
}

// Empty deletes; a duplicate dedupes silently (tags are case-sensitive).
func (m *Model) commitTag(value string) {
	idx := m.editTagCursor
	tag, ok := project.NormaliseTag(value)
	switch at := slices.Index(m.editTags, tag); {
	case !ok || at >= 0 && at != idx:
		m.dropTag(idx)
	case at < 0:
		m.saveTag(idx, tag)
	}
}

// saveTag stores tag in place of the chip at idx, or as a new one past the last.
func (m *Model) saveTag(idx int, tag string) {
	added := idx == len(m.editTags)
	if err := m.storeTag(idx, tag); err != nil {
		m.faultEdit("couldn't save tag "+tag, err)
		return
	}
	m.editChanged = true
	if added {
		m.editTags = append(m.editTags, tag)
		m.editTagCursor = len(m.editTags)
		return
	}
	m.editTags[idx] = tag
}

func (m *Model) storeTag(idx int, tag string) error {
	switch {
	case m.projectEditor == nil:
		return nil
	case idx < len(m.editTags):
		return m.projectEditor.ReplaceTag(m.editProject.Path, m.editTags[idx], tag)
	}
	return m.projectEditor.AddTag(m.editProject.Path, tag)
}

// dropAlias takes the chip at idx away, a new one past the last having nothing
// to take, and moves on to the + add slot.
func (m *Model) dropAlias(idx int) {
	if idx == len(m.editAliases) || m.removeAlias(idx) {
		m.editAliasCursor = len(m.editAliases)
	}
}

func (m *Model) dropTag(idx int) {
	if idx == len(m.editTags) || m.removeTag(idx) {
		m.editTagCursor = len(m.editTags)
	}
}

// removeAlias deletes the alias at idx from the store and the modal. One the
// store keeps keeps its chip.
func (m *Model) removeAlias(idx int) bool {
	name := m.editAliases[idx]
	if m.aliasEditor != nil {
		if _, err := m.aliasEditor.DeleteAndSave(name, "cli"); err != nil {
			m.faultEdit("couldn't remove alias "+name, err)
			return false
		}
	}
	m.editAliases = slices.Delete(m.editAliases, idx, idx+1)
	m.editChanged = true
	return true
}

func (m *Model) removeTag(idx int) bool {
	tag := m.editTags[idx]
	if m.projectEditor != nil {
		if err := m.projectEditor.RemoveTag(m.editProject.Path, tag); err != nil {
			m.faultEdit("couldn't remove tag "+tag, err)
			return false
		}
	}
	m.editTags = slices.Delete(m.editTags, idx, idx+1)
	m.editChanged = true
	return true
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
