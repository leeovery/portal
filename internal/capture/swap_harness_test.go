package capture_test

import (
	"go/ast"
	"slices"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/capture"
	"github.com/leeovery/portal/internal/sourceguardtest"
	"github.com/leeovery/portal/internal/theme"
	"github.com/leeovery/portal/internal/themetest"
	"github.com/leeovery/portal/internal/tui"
)

const (
	harnessWidth  = 120
	harnessHeight = 40
)

func buildBackedFixtureNames() []string {
	return slices.DeleteFunc(capture.FixtureNames(), capture.IsStandalone)
}

type capturedStateWant struct {
	fixture string
	page    any
	present []string
	absent  []string
}

func capturedStates() []capturedStateWant {
	sessionRow := "orchard-pipeline-code-based"
	return []capturedStateWant{
		{fixture: "sessions-few", page: tui.PageSessions, present: []string{sessionRow}, absent: []string{"No sessions.", "current:"}},
		{fixture: "sessions-inside", page: tui.PageSessions, present: []string{sessionRow, "current: quill-Ue9fLr  11 running"}, absent: []string{"← quill-Ue9fLr", "$ quill-Ue9fLr"}},
		{fixture: "sessions-by-state", page: tui.PageSessions, present: []string{"ASKING  3", "WAITING  8", "WORKING  4", "more"}},
		{fixture: "sessions-all", page: tui.PageSessions, present: []string{"▌ ← booking calendar", "lumen/web", " more"}, absent: []string{"group/project", "ASKING", "ASLEEP"}},
		{fixture: "sessions-all-phone", page: tui.PageSessions, present: []string{"all  by state  by group  most recent", "3 hidden"}, absent: []string{"lumen/"}},
		{fixture: "sessions-by-state-folded", page: tui.PageSessions, present: []string{"▌ ▶ WAITING  8", "▶ ASLEEP  24", "▼ WORKING  4", "⏎ unfold · / filter"}, absent: []string{"cost alert"}},
		{fixture: "sessions-by-state-phone", page: tui.PageSessions, present: []string{"ASKING  3"}},
		{fixture: "sessions-by-state-wide", page: tui.PageSessions, present: []string{"ASKING  3", "ASLEEP"}},
		{fixture: "sessions-by-state-narrow", page: tui.PageSessions, present: []string{"ASKING  3"}},
		{fixture: "sessions-by-state-colourless", page: tui.PageSessions, present: []string{"[by state]", "ASKING  3"}},
		{fixture: "sessions-scrolled", page: tui.PageSessions, present: []string{"ASLEEP"}, absent: []string{"ASKING"}},
		{fixture: "sessions-most-recent", page: tui.PageSessions, present: []string{"working", "asleep"}, absent: []string{"ASKING"}},
		{fixture: "sessions-by-group", page: tui.PageSessions, present: []string{"▼ HARBOUR  14", "asleep", "3 hidden", "g groups"}, absent: []string{"ASKING"}},
		{fixture: "sessions-by-group-folded", page: tui.PageSessions, present: []string{"▶ HARBOUR  14   ? 1  ← 2", "▼ ORCHARD  7"}, absent: []string{"ASKING"}},
		{fixture: "sessions-by-group-hidden", page: tui.PageSessions, present: []string{"14 hidden", "▶ HARBOUR  14   hidden", "▶ PERSONAL  15   ? 1  ← 3", "⏎ unfold · h show · / filter"}, absent: []string{"duplicate invoices"}},
		{fixture: "sessions-by-group-hidden-open", page: tui.PageSessions, present: []string{"14 hidden", "▼ HARBOUR  14   hidden", "? duplicate invoices", "⏎ attach"}},
		{fixture: "sessions-on-a-heading", page: tui.PageSessions, present: []string{"▌ ▼ HARBOUR", "⏎ fold · / filter"}, absent: []string{"⏎ attach", "␣ preview", "edit project"}},
		{fixture: "sessions-on-the-asleep", page: tui.PageSessions, present: []string{"▌ ⏾ cost alert overnight", "⏎ attach · / filter · ␣ preview"}, absent: []string{"⏎ fold", "z snooze"}},
		{fixture: "sessions-restarted-by-group-phone", page: tui.PageSessions, present: []string{"This Mac restarted", "▼ HARBOUR  14", "▌ ⏾ duplicate invoices", "⏎ attach"}, absent: []string{"ASLEEP"}},
		{fixture: "sessions-one-group", page: tui.PageSessions, present: []string{"Showing harbour only.", "esc show all", "5 running · 9 asleep", "ASLEEP  9"}, absent: []string{"harbour/", "orchard", "hidden"}},
		{fixture: "sessions-one-group-empty", page: tui.PageSessions, present: []string{"Showing quarry only.", "No session is in quarry."}, absent: []string{"No sessions.", "hidden", "running"}},
		{fixture: "sessions-pick-not-shown", page: tui.PageSessions, present: []string{"2 selected, 1 not shown", "Showing harbour only."}, absent: []string{"esc show all", "new look for settings"}},
		{fixture: "sessions-snoozed", page: tui.PageSessions, present: []string{"▌ ⏾ pick the icons", "z wake"}, absent: []string{"⚠", "Snooze session?", "z snooze", "Snoozed"}},
		{fixture: "sessions-picked-asleep", page: tui.PageSessions, present: []string{"2 selected", "z wake 2", "k kill 2"}, absent: []string{"z snooze"}},
		{fixture: "sessions-finding", page: tui.PageSessions, present: []string{"/ harb█", "15 of 40", "cost alert overnight", "asleep", "type to filter · ↵ / ↓ browse results · esc clear"}, absent: []string{"pebble", "by state", "▌ ?", "? help"}},
		{fixture: "sessions-finding-phone", page: tui.PageSessions, present: []string{"/ harb█", "15 of 40", "cost alert overnight"}, absent: []string{"pebble"}},
		{fixture: "sessions-finding-nothing", page: tui.PageSessions, present: []string{"/ jupiter█", "0 of 40", "type to filter · esc clear"}, absent: []string{"harbour", "No sessions.", "browse"}},
		{fixture: "sessions-finding-scattered", page: tui.PageSessions, present: []string{"/ srt█", "cut the start-up time"}, absent: []string{"pebble"}},
		{fixture: "sessions-finding-folder", page: tui.PageSessions, present: []string{"/ sites█", "~/Sites/sundial"}, absent: []string{"pebble"}},
		{fixture: "sessions-found-colourless", page: tui.PageSessions, present: []string{"/ harb ", "15 of 40"}},
		{fixture: "sessions-found", page: tui.PageSessions, present: []string{"/ harb ", "15 of 40", "↵ attach · ↑↓ navigate · esc clear filter"}, absent: []string{"pebble", "type to filter"}},
		{fixture: "sessions-found-phone", page: tui.PageSessions, present: []string{"/ harb ", "15 of 40", "↵ attach · ↑↓ navigate · esc clear filter"}, absent: []string{"pebble", "type to filter"}},
		{fixture: "sessions-found-last-killed", page: tui.PageSessions, present: []string{"/ duplicate█", "0 of 39", "⌫ to widen the search · esc to clear", "type to filter · esc clear"}, absent: []string{"navigate", "invoices"}},
		{fixture: "sessions-restarted", page: tui.PageSessions, present: []string{"This Mac restarted at 08:12. Everything is asleep until you open it.", "ASLEEP  40"}, absent: []string{"running ·"}},
		{fixture: "sessions-running", page: tui.PageSessions, present: []string{"RUNNING  3", "› dev server", "npm", "vim", "SHELL  1", "$ tidy the shell setup"}},
		{fixture: "sessions-running-most-recent", page: tui.PageSessions, present: []string{"› dev server", "npm", "$ tidy the shell setup", "shell"}, absent: []string{"RUNNING"}},
		{fixture: "sessions-labelled", page: tui.PageSessions, present: []string{"api · user search", "release checklist", "notes on the outage"}, absent: []string{"orchard-pipeline-Hq7wNe"}},
		{fixture: "sessions-empty", page: tui.PageSessions, present: []string{"No sessions yet"}},
		{fixture: "sessions-inline-flash", page: tui.PageSessions, present: []string{"kiln-relayx-explore", "closed externally"}, absent: []string{"No sessions yet"}},
		{fixture: "sessions-rename-refused-label", page: tui.PageSessions, present: []string{sessionRow, "label refused: it holds a control or formatting character"}, absent: []string{"No sessions yet"}},
		{fixture: "sessions-help", page: tui.PageSessions, present: []string{"Keybindings", "Filter sessions"}},
		{fixture: "sessions-filtering", page: tui.PageSessions, present: []string{"/ relay", "relayx-3RJDWA"}, absent: []string{sessionRow}},
		{fixture: "sessions-no-matches", page: tui.PageSessions, present: []string{"/ something nobody", "No sessions match", "─ ◉ preview ─", "(no session here)"}, absent: []string{sessionRow}},
		{fixture: "sessions-kill-confirm", page: tui.PageSessions, present: []string{"? Kill session?", "api · user search", "Its agent is working. Killing stops it.", "y kill   esc cancel"}, absent: []string{"No sessions yet"}},
		{fixture: "sessions-kill-ask", page: tui.PageSessions, present: []string{"? Kill session?", "api · user search", "Its agent is working. Killing stops it.", "y kill   esc cancel"}, absent: []string{"detach", "No sessions yet"}},
		{fixture: "sessions-killed", page: tui.PageSessions, present: []string{"4 running · 2 asleep", "▶ KILLED  3", "ASLEEP  2"}, absent: []string{"reading list", "left"}},
		{fixture: "sessions-killed-open", page: tui.PageSessions, present: []string{"▼ KILLED  3", "✕ duplicate invoices", "29d left", "26d left", "3h left", "k delete"}, absent: []string{"m multi", "z snooze"}},
		{fixture: "sessions-killed-all", page: tui.PageSessions, present: []string{"1 hidden", "▼ KILLED  3", "✕ duplicate invoices"}, absent: []string{"ASLEEP", "lumen"}},
		{fixture: "sessions-killed-narrow", page: tui.PageSessions, present: []string{"✕ duplicate invoices", "29d left", "k delete"}, absent: []string{"m multi"}},
		{fixture: "sessions-killed-alone", page: tui.PageSessions, present: []string{"▶ KILLED  3"}, absent: []string{"No sessions yet", "running"}},
		{fixture: "sessions-killed-delete", page: tui.PageSessions, present: []string{"▲ Delete session?", "duplicate invoices", "Deletes the session. Can't be undone.", "y delete   esc cancel"}, absent: []string{"Kill"}},
		{fixture: "sessions-killed-just-now", page: tui.PageSessions, present: []string{"3 running · 2 asleep", "▶ KILLED  4"}, absent: []string{"y kill", "cut the start-up time"}},
		{fixture: "sessions-snooze-ask", page: tui.PageSessions, present: []string{"? Snooze session?", "api · user search", "Its agent is working. Snoozing stops it.", "y snooze", "esc cancel"}, absent: []string{"Kill session?", "No sessions yet"}},
		{fixture: "sessions-snooze-ask-untold", page: tui.PageSessions, present: []string{"? Snooze session?", "cut the start-up time", "can't tell whether", "y snooze", "esc cancel"}, absent: []string{"No sessions yet"}},
		{fixture: "sessions-snooze-ask-running", page: tui.PageSessions, present: []string{"? Snooze session?", "dev server", "npm is running. Snoozing ends it.", "y snooze", "esc cancel"}, absent: []string{"RUNNING"}},
		{fixture: "sessions-snooze-ask-suspended", page: tui.PageSessions, present: []string{"? Snooze session?", "tidy the shell setup", "vim is suspended. Snoozing ends it.", "y snooze", "esc cancel"}, absent: []string{"RUNNING"}},
		{fixture: "sessions-snooze-ask-unknown", page: tui.PageSessions, present: []string{"? Snooze session?", "tidy the shell setup", "Portal can't tell what's running. Snoozing ends it.", "y snooze", "esc cancel"}, absent: []string{"RUNNING"}},
		{fixture: "sessions-taken", page: tui.PageSessions, present: []string{"⇄ Open on another device", "api · user search", "Taken by SSH from 192.0.2.20.", "⏎ take it back", "space watch", "esc picker"}, absent: []string{"Kill session?", "No sessions yet"}},
		{fixture: "sessions-taken-ended", page: tui.PageSessions, present: []string{"✕ Session ended", "api · user search", "Ended after it was taken by SSH from 192.0.2.20.", "⏎ picker", "q quit"}, absent: []string{"Open on another device", "take it back", "space watch", "No sessions yet"}},
		{fixture: "sessions-snoozing", page: tui.PageSessions, present: []string{"⏾ Snoozing", "api · user search", "space preview", "esc picker"}, absent: []string{"⏎", "Snoozed", "No sessions yet"}},
		{fixture: "sessions-snoozing-failed", page: tui.PageSessions, present: []string{"▹ Running in the background", "⚠ Couldn't snooze api · user search", "It's still running.", "⏎ open", "esc picker"}, absent: []string{"Snoozing", "No sessions yet"}},
		{fixture: "sessions-snoozed-elsewhere", page: tui.PageSessions, present: []string{"⏾ Snoozed", "api · user search", "Snoozed 14 hours ago.", "⏎ open", "space preview", "esc picker"}, absent: []string{"Session ended", "take it back", "No sessions yet"}},
		{fixture: "sessions-snoozed-elsewhere-opening", page: tui.PageSessions, present: []string{"⏾ Snoozed", "Opening api · user search…", "esc picker"}, absent: []string{"No sessions yet"}},
		{fixture: "sessions-snoozed-elsewhere-still-asleep", page: tui.PageSessions, present: []string{"⏾ Snoozed", "⚠ Couldn't bring back api · user search", "It's still asleep.", "⏎ open"}, absent: []string{"No sessions yet"}},
		{fixture: "sessions-killed-elsewhere", page: tui.PageSessions, present: []string{"✕ Killed", "api · user search", "Killed 5 minutes ago.", "⏎ open", "space preview", "esc picker"}, absent: []string{"Session ended", "Snoozed", "take it back", "No sessions yet"}},
		{fixture: "sessions-in-background", page: tui.PageSessions, present: []string{"▹ Running in the background", "api · user search", "⏎ open", "space watch", "esc picker"}, absent: []string{"Taken by", "take it back", "No sessions yet"}},
		{fixture: "sessions-multi-select-active", page: tui.PageSessions, present: []string{sessionRow, "3 selected"}, absent: []string{"No sessions yet"}},
		{fixture: "sessions-unsupported-terminal", page: tui.PageSessions, present: []string{sessionRow, "unsupported terminal", "com.apple.Terminal"}, absent: []string{"No sessions yet"}},
		{fixture: "sessions-picking-remote", page: tui.PageSessions, present: []string{"2 selected", "esc cancel", "z snooze", "k kill"}, absent: []string{"⏎ open", "⚠"}},
		{fixture: "sessions-picking-remote-refused", page: tui.PageSessions, present: []string{"2 selected", "⚠ can't open new windows over a remote connection — nothing opened", "esc dismiss"}, absent: []string{"⏎ open"}},
		{fixture: "sessions-snooze-several", page: tui.PageSessions, present: []string{"? Snooze 6 sessions?", "its agent is working", "npm is running", "is suspended", "can't tell", "Snoozing ends what's running in them.", "y snooze", "esc cancel"}, absent: []string{"Kill", "scroll"}},
		{fixture: "sessions-kill-several", page: tui.PageSessions, present: []string{"? Kill 3 sessions?", "its agent is working", "cost alert overnight", "asleep", "Killing ends what's running in them.", "y kill", "esc cancel"}, absent: []string{"Snooze", "scroll"}},
		{fixture: "sessions-kill-several-long", page: tui.PageSessions, present: []string{"? Kill 40 sessions?", "Killing ends what's running in them.", "y kill", "↑↓ scroll", "more"}, absent: []string{"Snooze", "woken"}},
		{fixture: "sessions-unsupported-null", page: tui.PageSessions, present: []string{sessionRow}, absent: []string{"No sessions yet", "unsupported terminal"}},
		{fixture: "sessions-multi-select-preflight-abort", page: tui.PageSessions, present: []string{sessionRow, "is gone", "nothing opened"}, absent: []string{"No sessions yet"}},
		{fixture: "sessions-opening", page: tui.PageSessions, present: []string{"Opening cost alert overnight…", "esc cancel"}, absent: []string{"No sessions yet"}},
		{fixture: "sessions-burst-opening", page: tui.PageSessions, present: []string{sessionRow, "Opening 2/3"}, absent: []string{"No sessions yet"}},
		{fixture: "sessions-startup-warnings", page: tui.PageSessions, present: []string{sessionRow, "⚠ Portal couldn't replace its save daemon", "esc dismiss", "couldn't restore 2 saved sessions"}, absent: []string{"more"}},
		{fixture: "sessions-no-groups-signpost", page: tui.PageSessions, present: []string{"kiln-relayx-explore", "No groups yet"}, absent: []string{"No sessions yet"}},
		{fixture: "themes-pair", page: tui.PageSessions, present: []string{sessionRow, "Themes", "Dark", "Light", "● light", "● dark", "⏎ make fixed   ↑↓ move   esc done"}, absent: []string{"⚠", "● fixed", "Pick your theme"}},
		{fixture: "themes-pair-phone", page: tui.PageSessions, present: []string{"Themes", "● light", "● dark", "⏎ make fixed   ↑↓ move   esc done"}, absent: []string{"⚠"}},
		{fixture: "themes-pair-narrow", page: tui.PageSessions, present: []string{"Themes", "● light", "● dark", "⏎ make fixed   ↑↓ move   esc done"}, absent: []string{"⚠"}},
		{fixture: "themes-fixed", page: tui.PageSessions, present: []string{sessionRow, "Themes", "● fixed", "⏎ dark only"}, absent: []string{"⚠", "● light", "● dark"}},
		{fixture: "themes-fixed-phone", page: tui.PageSessions, present: []string{"Themes", "● fixed", "⏎ dark only"}, absent: []string{"⚠", "● light", "● dark"}},
		{fixture: "themes-fixed-narrow", page: tui.PageSessions, present: []string{"Themes", "● fixed", "⏎ dark only"}, absent: []string{"⚠", "● light", "● dark"}},
		{fixture: "themes-unusable", page: tui.PageSessions, present: []string{sessionRow, "Themes", "⚠ bad syntax", "⚠ bad name", "⚠ bad colour", "● light", "● dark"}, absent: []string{"dir unreadable"}},
		{fixture: "themes-unusable-phone", page: tui.PageSessions, present: []string{"Themes", "⚠ bad syntax", "⚠ bad name", "● light", "● dark"}, absent: []string{"dir unreadable"}},
		{fixture: "themes-unusable-narrow", page: tui.PageSessions, present: []string{"Themes", "⚠ bad syntax", "⚠ bad name", "● light", "● dark"}, absent: []string{"dir unreadable"}},
		{fixture: "themes-unreadable", page: tui.PageSessions, present: []string{sessionRow, "Themes", "⚠ dir unreadable", "● light", "● dark"}, absent: []string{"bad name"}},
		{fixture: "themes-long", page: tui.PageSessions, present: []string{"Themes", "harbour-30", "more"}, absent: []string{"⚠"}},
		{fixture: "themes-refused", page: tui.PageSessions, present: []string{sessionRow, "Themes", "⚠ couldn't save theme", "● light", "● dark"}, absent: []string{"● fixed"}},
		{fixture: "themes-first", page: tui.PageSessions, present: []string{sessionRow, "Pick your theme", "One for dark and one for light.", "⏎ use for dark"}, absent: []string{"●", "Themes"}},
		{fixture: "themes-first-phone", page: tui.PageSessions, present: []string{"Pick your theme", "One for dark and one for light.", "⏎ use for dark"}, absent: []string{"●", "Themes"}},
		{fixture: "themes-first-narrow", page: tui.PageSessions, present: []string{"Pick your theme", "One for dark and one for light.", "⏎ use for dark"}, absent: []string{"●", "Themes"}},
		{fixture: "themes-missing", page: tui.PageSessions, present: []string{sessionRow, "Themes", "Your terminal is dark now.", "● light", "⏎ use for dark"}, absent: []string{"● dark", "Pick your theme"}},
		{fixture: "themes-missing-phone", page: tui.PageSessions, present: []string{"Themes", "Your terminal is dark now.", "● light", "⏎ use for dark"}, absent: []string{"● dark"}},
		{fixture: "themes-missing-narrow", page: tui.PageSessions, present: []string{"Themes", "Your terminal is dark now.", "● light", "⏎ use for dark"}, absent: []string{"● dark"}},
		{fixture: "sessions-search-results", page: tui.PageSessions, present: []string{"portal-a1b2", "api-work", "~/code/portal ", "~/code/portal-gateway", "/opt/portal-tools", "…n-exports/frames/archive/2026-q3"}, absent: []string{"work/portal", "lumen-sync-engine", "No sessions yet"}},
		{fixture: "sessions-search-home", page: tui.PageSessions, present: []string{"portal-a1b2", "api-work", "lumen-sync-engine"}, absent: []string{"legacy-port-shim", "portal-notes", "No sessions yet"}},
		{fixture: "sessions-not-answering", page: tui.PageSessions, present: []string{"! kiln-relayx-explore", "! cut the start-up time", "NOT ANSWERING  2", "orchard-pipeline-codify"}, absent: []string{"No sessions yet"}},
		{fixture: "sessions-not-answering-by-group", page: tui.PageSessions, present: []string{"▼ HARBOUR", "! worker shutdown breaks jobs"}, absent: []string{"ASKING"}},
		{fixture: "new-session", page: tui.PageSessions, present: []string{"Start a new session", "you're here", "▼ 71 more"}, absent: []string{"P O R T A L"}},
		{fixture: "new-session-phone", page: tui.PageSessions, present: []string{"~/Code/harbour/workflows", "▼ 71 more"}},
		{fixture: "new-session-narrow", page: tui.PageSessions, present: []string{"Start a new session", "▼ 71 more"}},
		{fixture: "new-session-typing", page: tui.PageSessions, present: []string{"/ harb█", "docs"}, absent: []string{"tessera", " more"}},
		{fixture: "new-session-path", page: tui.PageSessions, present: []string{"/ ~/Code/harbour/█", "charts", "mobile", "not there"}, absent: []string{"tessera"}},
		{fixture: "new-session-no-match", page: tui.PageSessions, present: []string{"/ zebra█", "Nothing matches"}, absent: []string{"▌"}},
		{fixture: "new-session-no-projects", page: tui.PageSessions, present: []string{"tessera", "you're here"}, absent: []string{" more", "⚠"}},
		{fixture: "new-session-unreadable", page: tui.PageSessions, present: []string{"tessera", "⚠ Portal can't make sense of projects.json", "portal doctor"}},
		{fixture: "new-session-command", page: tui.PageSessions, present: []string{"Start a new session to run npm run dev", "▼ 71 more", "esc cancel"}},
		{fixture: "new-session-colourless", page: tui.PageSessions, present: []string{"/ harb█", "▌ api"}},
		{fixture: "new-session-agent", page: tui.PageSessions, present: []string{"⏎ start   ^⏎ start scribe   ↑↓ move   ⇥ edit project   esc back"}},
		{fixture: "new-session-agent-phone", page: tui.PageSessions, present: []string{"⏎ start   ^⏎ start scribe   ↑↓ move   ⇥ edit project   esc back"}},
		{fixture: "new-session-agent-colourless", page: tui.PageSessions, present: []string{"^⏎ start scribe", "▌ tessera"}},
		{fixture: "new-session-agents", page: tui.PageSessions, present: []string{"⏎ start   ^⏎ start an agent   ↑↓ move   ⇥ edit project   esc back"}},
		{fixture: "new-session-agents-phone", page: tui.PageSessions, present: []string{"^⏎ start an agent"}},
		{fixture: "agent-pick", page: tui.PageSessions, present: []string{"Start sundial with", "scribe, planning first", "mason", "⏎ start   ↑↓ move   esc back"}, absent: []string{"tessera", "--plan"}},
		{fixture: "agent-pick-phone", page: tui.PageSessions, present: []string{"Start sundial with", "mason"}},
		{fixture: "agent-pick-narrow", page: tui.PageSessions, present: []string{"Start sundial with", "⏎ start   ↑↓ move   esc back"}},
		{fixture: "project-card", page: tui.PageSessions, present: []string{"Edit project relay", "│ orchard │", "Its folder would make it personal."}, absent: []string{"EDIT MODE"}},
		{fixture: "project-card-name", page: tui.PageSessions, present: []string{"EDIT MODE", "relay two█", "⏎ save"}},
		{fixture: "project-card-refused", page: tui.PageSessions, present: []string{"Edit project relay", "⚠ alias hw already names ~/Code/harbour/web"}},
		{fixture: "project-card-colourless", page: tui.PageSessions, present: []string{"│▌orchard │", "│ harbour │"}},
		{fixture: "project-remove", page: tui.PageSessions, present: []string{"▲ Remove project?", "relay", "y remove"}},
		{fixture: "groups", page: tui.PageSessions, present: []string{"all groups", "▌ harbour", "~/Code/harbour", "6 projects", "hidden", "h hide"}, absent: []string{"P O R T A L", "asleep"}},
		{fixture: "groups-phone", page: tui.PageSessions, present: []string{"~/Code/harbour", "6 projects", "← 2"}},
		{fixture: "groups-narrow", page: tui.PageSessions, present: []string{"▌ harbour", "? 1", "hidden"}},
		{fixture: "groups-colourless", page: tui.PageSessions, present: []string{"▌ harbour", "hidden"}},
		{fixture: "groups-hidden", page: tui.PageSessions, present: []string{"▌ lumen", "h show"}, absent: []string{"h hide"}},
		{fixture: "groups-none", page: tui.PageSessions, present: []string{"No groups. n makes one.", "n new"}, absent: []string{"all groups", "e edit"}},
		{fixture: "groups-many", page: tui.PageSessions, present: []string{"client 07", "+1", "more"}},
		{fixture: "group-delete-long", page: tui.PageSessions, present: []string{"▲ Delete group?", "harbour and every yard", "old town side", "y delete"}},
		{fixture: "group-delete", page: tui.PageSessions, present: []string{"▲ Delete group?", "harbour", "your files", "y delete"}},
		{fixture: "group-card", page: tui.PageSessions, present: []string{"Edit group harbour", "│ ~/Code/harbour │", "+ add", "x unlink"}, absent: []string{"EDIT MODE"}},
		{fixture: "group-card-colourless", page: tui.PageSessions, present: []string{"│▌~/Code/harbour │"}},
		{fixture: "group-card-folders", page: tui.PageSessions, present: []string{"~/Sites/harbour/wharf-12", "│ + add │", "in these folders"}},
		{fixture: "group-new", page: tui.PageSessions, present: []string{"New group", "Orchard█", "⚠ there is a group called orchard already"}, absent: []string{"FOLDERS"}},
		{fixture: "group-naming", page: tui.PageSessions, present: []string{"Edit group harbour ", "│ harbour yard ", "Still saving harbour's new name…"}, absent: []string{"EDIT MODE", "⏎", "⚠"}},
		{fixture: "link-folder", page: tui.PageSessions, present: []string{"Link a folder to harbour", "/ ~/Code/█", "▌ ~/Code ", "linked to orchard", "▼ 4 more"}},
		{fixture: "link-folder-narrow", page: tui.PageSessions, present: []string{"▌ ~/Code ", "linked to orchard"}},
		{fixture: "link-folder-elsewhere", page: tui.PageSessions, present: []string{"⚠ ~/Code/orchard is linked to orchard. ⏎ again moves it to harbour."}},
		{fixture: "preview-screen", present: []string{"tessera-proxy-Vb3kQw", "kubectl rollout"}},
		// The preview opens at the bottom of the buffer, so the top of it is off the frame.
		{fixture: "preview-long-scrollback", present: []string{"tessera-proxy-Vb3kQw", "300  build step 300 complete"}, absent: []string{"  1  build step 1 complete"}},
		// zmx's rows end at its cursor's CUP, so nothing it writes after them,
		// the pending-wrap reprint or the cwd, is drawn.
		{fixture: "preview-zmx-history", present: []string{"tessera-proxy-Vb3kQw", "gap     after-tab", "wide 中文 end", "last row 000"}, absent: []string{"(history unavailable)", "example-host"}},
		// An asleep session has no History, so it previews what was saved for it.
		{fixture: "preview-asleep-transcript", present: []string{"tessera-proxy-Vb3kQw", "seeding 14 orchards", "ledger balanced at 48,310 entries"}, absent: []string{"kubectl rollout"}},
		{fixture: "preview-asleep-screen", present: []string{"tessera-proxy-Vb3kQw", "tidewatch", "Saltmarsh Queen"}, absent: []string{"kubectl rollout", "seeding 14 orchards"}},
		{fixture: "preview-asleep-nothing-saved", present: []string{"tessera-proxy-Vb3kQw", "(nothing saved to preview)"}, absent: []string{"kubectl rollout"}},
		{fixture: "preview-beside", present: []string{"▌ ? duplicate invoices", "◉ preview duplicate invoices ─", "? asking 4m", "● Read app/Billing/InvoiceWriter.php", "␣ close preview"}},
		// Beside the preview it has no room to say where a session lives.
		{fixture: "preview-beside-tablet", present: []string{"◉ preview duplicate invoices", "Which do you want?", "▼ 16 more"}, absent: []string{"harbour/api", "what changed in billing"}},
		{fixture: "preview-phone", present: []string{"◉ preview duplicate invoices", "Which do you want?"}, absent: []string{"All projects"}},
		{fixture: "preview-help-phone", present: []string{"◉ preview duplicate invoices", "? Keybindings", "Back to sessions", "↑↓ session  ⏎ attach  ␣ back  z snooze"}},
		{fixture: "preview-picking-phone", present: []string{"2 selected", "Which do you want?"}, absent: []string{"(session gone)"}},
		{fixture: "preview-narrow", present: []string{"◉ preview duplicate in…", "↑↓ session  ⏎ attach  ␣ back"}, absent: []string{"P O R T A L", "z snooze", "? help"}},
		{fixture: "preview-of-a-heading", present: []string{"▌ ▼ HARBOUR", "(no session here)"}, absent: []string{"Which do you want?"}},
		{fixture: "preview-colourless", present: []string{"[by state]", "? asking 4m", "Which do you want?"}},
		{fixture: "preview-not-answering", present: []string{"! not answering", "(session not answering)"}, absent: []string{"Which do you want?"}},
		{fixture: "preview-cut", present: []string{"│漢字漢字", "字│", "漢 │"}},
		{fixture: "loading-screen", page: tui.PageLoading, present: []string{"Restoring sessions  2 / 3"}},
		{fixture: "loading-error", page: tui.PageLoading, present: []string{"✗", "Portal failed to remove the bootstrapped latch"}},
	}
}

func darkBuiltinTheme(t *testing.T) theme.Theme {
	t.Helper()
	return themetest.StarterDark(t)
}

func TestModelAt_ReachesCapturedState(t *testing.T) {
	pinned := darkBuiltinTheme(t)

	t.Run("the table covers every build-backed fixture", func(t *testing.T) {
		listed := buildBackedFixtureNames()
		covered := make([]string, 0, len(capturedStates()))
		for _, want := range capturedStates() {
			covered = append(covered, want.fixture)
		}
		slices.Sort(covered)
		if !slices.Equal(listed, covered) {
			t.Errorf("captured-state table covers %v, want every build-backed fixture %v", covered, listed)
		}
	})

	for _, want := range capturedStates() {
		t.Run(want.fixture, func(t *testing.T) {
			fx, err := capture.FixtureByName(want.fixture)
			if err != nil {
				t.Fatalf("FixtureByName(%s): %v", want.fixture, err)
			}

			m := fx.ModelAt(pinned, harnessWidth, harnessHeight)
			if want.page != nil && any(m.ActivePage()) != want.page {
				t.Errorf("ActivePage() = %d, want %d — the driver did not reach the captured screen", m.ActivePage(), want.page)
			}

			frame := themetest.HighlightText(m.View().Content, pinned)
			for _, s := range want.present {
				if !strings.Contains(frame, s) {
					t.Errorf("captured frame is missing %q:\n%s", s, frame)
				}
			}
			for _, s := range want.absent {
				if strings.Contains(frame, s) {
					t.Errorf("captured frame carries %q, which the captured state must not show:\n%s", s, frame)
				}
			}
		})
	}
}

func lightBuiltinTheme(t *testing.T) theme.Theme {
	t.Helper()
	return themetest.StarterLight(t)
}

func bgSeq(t *testing.T, tok theme.Token) string {
	t.Helper()
	return sgrParameterRun(t, lipgloss.NewStyle().Background(tok.Color()))
}

func swapPalettes(t *testing.T) (a, b theme.Theme) {
	t.Helper()
	a, b = darkBuiltinTheme(t), lightBuiltinTheme(t)
	if a.Canvas.Value == b.Canvas.Value {
		t.Fatalf("the two palettes share a canvas (%s); a swap between them would be unobservable", a.Canvas.Value)
	}
	return a, b
}

func TestRenderSwapRender_ARenderPopulatesCachesBeforeSwap(t *testing.T) {
	a, b := swapPalettes(t)
	fx, err := capture.FixtureByName("sessions-few")
	if err != nil {
		t.Fatalf("FixtureByName(sessions-few): %v", err)
	}

	before, after := fx.RenderSwapRender(a, b, harnessWidth, harnessHeight)

	if before == "" {
		t.Fatal("the before-frame is empty; the A-render never happened, so nothing populated the caches")
	}
	visible := strings.TrimSpace(ansi.Strip(before))
	if visible == "" {
		t.Fatalf("the before-frame is the pre-resolution blank frame (all spaces, no content); the constant nomination must paint from frame one:\n%q", before)
	}
	if !strings.Contains(ansi.Strip(before), "orchard-pipeline-code-based") {
		t.Errorf("the before-frame does not render the fixture's session rows, so it is not the fixture's captured state:\n%s", ansi.Strip(before))
	}

	aCanvas, bCanvas := bgSeq(t, a.Canvas), bgSeq(t, b.Canvas)
	if !strings.Contains(before, aCanvas) {
		t.Errorf("the before-frame does not carry theme A's canvas %q — it was not painted under A", aCanvas)
	}
	if strings.Contains(before, bCanvas) {
		t.Errorf("the before-frame already carries theme B's canvas %q — the A-render was not under A", bCanvas)
	}
	if !strings.Contains(after, bCanvas) {
		t.Errorf("the after-frame does not carry theme B's canvas %q — the swap did not take", bCanvas)
	}
}

func TestRenderSwapRender_MutatesASingleModel(t *testing.T) {
	a, b := swapPalettes(t)

	t.Run("state established before the swap survives it", func(t *testing.T) {
		fx, err := capture.FixtureByName("new-session-typing")
		if err != nil {
			t.Fatalf("FixtureByName(new-session-typing): %v", err)
		}

		before, after := fx.RenderSwapRender(a, b, harnessWidth, harnessHeight)
		for _, tc := range []struct {
			name  string
			frame string
		}{{"before", before}, {"after", after}} {
			visible := ansi.Strip(tc.frame)
			if !strings.Contains(visible, "/ harb█") {
				t.Errorf("the %s-frame lacks what was typed in the card; the captured state did not survive:\n%s", tc.name, visible)
			}
		}
	})

	t.Run("exactly one model is constructed", func(t *testing.T) {
		body := harnessFuncBody(t, "RenderSwapRender")
		if got := countCalls(body, "ModelAt"); got != 1 {
			t.Errorf("RenderSwapRender makes %d ModelAt call(s), want exactly 1 — building one model per theme is the vacuous-pass shape", got)
		}
		if got := countCalls(body, "Build"); got != 0 {
			t.Errorf("RenderSwapRender makes %d tui.Build call(s), want 0 — the second frame comes from swapping the first model, never from a second one", got)
		}
		if got := countCalls(body, "ApplyTheme"); got != 1 {
			t.Errorf("RenderSwapRender makes %d ApplyTheme call(s), want exactly 1 — the swap goes through the production entry point", got)
		}
	})
}

func harnessFuncBody(t *testing.T, name string) *ast.BlockStmt {
	t.Helper()
	const harnessFile = "harness.go"
	source := sourceguardtest.PackageSource(t, ".", harnessFile)
	for _, decl := range source.File.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if ok && fn.Name.Name == name && fn.Body != nil {
			return fn.Body
		}
	}
	t.Fatalf("%s declares no method named %s", harnessFile, name)
	return nil
}

func countCalls(block *ast.BlockStmt, name string) int {
	count := 0
	ast.Inspect(block, func(n ast.Node) bool {
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if sourceguardtest.CalleeName(call) == name {
			count++
		}
		return true
	})
	return count
}
