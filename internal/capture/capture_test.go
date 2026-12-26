package capture_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/capture"
	"github.com/leeovery/portal/internal/prefs"
	"github.com/leeovery/portal/internal/sessionindex"
	"github.com/leeovery/portal/internal/tui"
)

func TestFixtureByName(t *testing.T) {
	t.Run("unknown fixture is reported as an error", func(t *testing.T) {
		if _, err := capture.FixtureByName("does-not-exist"); err == nil {
			t.Fatal("FixtureByName(unknown) returned nil error, want error")
		}
	})

	t.Run("sessions-few carries the deterministic Paper-mock session set", func(t *testing.T) {
		fx, err := capture.FixtureByName("sessions-few")
		if err != nil {
			t.Fatalf("FixtureByName(sessions-few): %v", err)
		}

		sessions, err := fx.Lister.ListSessions()
		if err != nil {
			t.Fatalf("ListSessions: %v", err)
		}

		type want struct {
			name string
		}
		wants := []want{
			{"orchard-pipeline-code-based"},
			{"orchard-pipeline-codify"},
			{"kiln-relayx-explore"},
			{"lumen webhooks and watchers"},
			{"tessera-proxy-Vb3kQw"},
			{"atelier-web-m4TzpD"},
			{"lumen-sync-engine"},
			{"kiln-aws-migration"},
			{"relay-v1-api-Hq7wNe"},
			{"relayx-3RJDWA"},
			{"loom-p84cXa"},
			{"quill-Ue9fLr"},
		}

		if len(sessions) != len(wants) {
			t.Fatalf("ListSessions returned %d sessions, want %d", len(sessions), len(wants))
		}
		for i, w := range wants {
			got := sessions[i]
			if got.Name != w.name {
				t.Errorf("session[%d].Name = %q, want %q", i, got.Name, w.name)
			}
			if got.NotAnswering {
				t.Errorf("session[%d] does not answer (%s)", i, w.name)
			}
		}
	})

	t.Run("fixture deps build a real model via the shared tui.Build constructor", func(t *testing.T) {
		fx, err := capture.FixtureByName("sessions-few")
		if err != nil {
			t.Fatalf("FixtureByName(sessions-few): %v", err)
		}

		m := tui.Build(fx.Deps(darkBuiltinTheme(t)))
		if m.ActivePage() != tui.PageSessions {
			t.Errorf("ActivePage() = %d, want PageSessions", m.ActivePage())
		}
	})
}

func TestSessionsEmptyFixture(t *testing.T) {
	fx, err := capture.FixtureByName("sessions-empty")
	if err != nil {
		t.Fatalf("FixtureByName(sessions-empty): %v", err)
	}

	sessions, err := fx.Lister.ListSessions()
	if err != nil {
		t.Fatalf("ListSessions: %v", err)
	}
	if len(sessions) != 0 {
		t.Fatalf("sessions-empty must have ZERO sessions, got %d (the empty state would not render)", len(sessions))
	}

	m := tui.Build(fx.Deps(darkBuiltinTheme(t)))
	if m.ActivePage() != tui.PageSessions {
		t.Errorf("ActivePage() = %d, want PageSessions", m.ActivePage())
	}
	if got := fx.Deps(darkBuiltinTheme(t)).InitialMode; got != prefs.ModeByState {
		t.Errorf("the fixture opens %q, want %q", got, prefs.ModeByState)
	}
}

func TestFixtureNamesIncludesSessionsEmpty(t *testing.T) {
	found := false
	for _, n := range capture.FixtureNames() {
		if n == "sessions-empty" {
			found = true
		}
	}
	if !found {
		t.Errorf("FixtureNames() %v does not include sessions-empty", capture.FixtureNames())
	}
}

func TestLoadingScreenFixture(t *testing.T) {
	fx, err := capture.FixtureByName("loading-screen")
	if err != nil {
		t.Fatalf("FixtureByName(loading-screen): %v", err)
	}

	m := tui.Build(fx.Deps(darkBuiltinTheme(t)))
	if m.ActivePage() != tui.PageLoading {
		t.Errorf("ActivePage() = %d, want PageLoading (the loading-screen fixture must park on the loading page)", m.ActivePage())
	}

	if !m.Bootstrapping() {
		t.Error("loading-screen fixture must set Bootstrapping so the cold-boot loading page shows")
	}

	found := false
	for _, n := range capture.FixtureNames() {
		if n == "loading-screen" {
			found = true
		}
	}
	if !found {
		t.Errorf("FixtureNames() %v does not include loading-screen", capture.FixtureNames())
	}
}

func TestLoadingErrorFixture(t *testing.T) {
	fx, err := capture.FixtureByName("loading-error")
	if err != nil {
		t.Fatalf("FixtureByName(loading-error): %v", err)
	}

	m := tui.Build(fx.Deps(darkBuiltinTheme(t)))
	if m.ActivePage() != tui.PageLoading {
		t.Errorf("ActivePage() = %d, want PageLoading (the loading-error fixture must park on the loading page)", m.ActivePage())
	}

	var model tea.Model = m
	model, _ = model.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	model, _ = model.Update(tui.BootstrapProgressMsg{Index: 1})
	model, _ = model.Update(tui.BootstrapFatalMsg{
		FailedStep: 2,
		Message:    "Portal failed to remove the bootstrapped latch: permission denied",
		Err:        errors.New("permission denied"),
	})

	got := model.(tui.Model)
	if got.ActivePage() != tui.PageLoading {
		t.Errorf("ActivePage() = %d, want PageLoading (fatal must never transition to the picker)", got.ActivePage())
	}
	if got.FatalError() == nil {
		t.Error("FatalError() is nil after the seeded fatal; the error state was not entered")
	}

	visible := ansi.Strip(got.View().Content)
	if !strings.Contains(visible, "✗") {
		t.Errorf("loading-error frame missing the ✗ failure glyph:\n%s", visible)
	}
	if !strings.Contains(visible, "Portal failed to remove the bootstrapped latch") {
		t.Errorf("loading-error frame missing the one-line fatal message:\n%s", visible)
	}
	if !strings.Contains(visible, "quit") {
		t.Errorf("loading-error frame missing the quit hint:\n%s", visible)
	}

	found := false
	for _, n := range capture.FixtureNames() {
		if n == "loading-error" {
			found = true
		}
	}
	if !found {
		t.Errorf("FixtureNames() %v does not include loading-error", capture.FixtureNames())
	}
}

func TestSessionsInlineFlashFixture(t *testing.T) {
	fx, err := capture.FixtureByName("sessions-inline-flash")
	if err != nil {
		t.Fatalf("FixtureByName(sessions-inline-flash): %v", err)
	}

	sessions, err := fx.Lister.ListSessions()
	if err != nil {
		t.Fatalf("ListSessions: %v", err)
	}
	wantNames := []string{
		"kiln-relayx-explore",
		"orchard-pipeline-codify",
		"relayx-3RJDWA",
		"tessera-proxy-Vb3kQw",
	}
	if len(sessions) != len(wantNames) {
		t.Fatalf("sessions-inline-flash has %d sessions, want %d (reference set)", len(sessions), len(wantNames))
	}
	for i, want := range wantNames {
		if sessions[i].Name != want {
			t.Errorf("session[%d] = %q, want %q (reference order)", i, sessions[i].Name, want)
		}
	}

	const msg = "quill-Ue9fLr closed externally — list updated"
	if got := fx.Deps(darkBuiltinTheme(t)).Capture.Flash; got != msg {
		t.Errorf("Deps().Capture.Flash = %q, want %q (seeded warning flash)", got, msg)
	}

	m := tui.Build(fx.Deps(darkBuiltinTheme(t)))
	if m.ActivePage() != tui.PageSessions {
		t.Errorf("ActivePage() = %d, want PageSessions", m.ActivePage())
	}
	if got := fx.Deps(darkBuiltinTheme(t)).InitialMode; got != prefs.ModeByState {
		t.Errorf("the fixture opens %q, want %q", got, prefs.ModeByState)
	}
}

func TestFixtureNamesIncludesInlineFlash(t *testing.T) {
	found := false
	for _, n := range capture.FixtureNames() {
		if n == "sessions-inline-flash" {
			found = true
		}
	}
	if !found {
		t.Errorf("FixtureNames() %v does not include sessions-inline-flash", capture.FixtureNames())
	}
}

func TestSessionsNoGroupsSignpostFixture(t *testing.T) {
	fx, err := capture.FixtureByName("sessions-no-groups-signpost")
	if err != nil {
		t.Fatalf("FixtureByName(sessions-no-groups-signpost): %v", err)
	}

	m := tui.Build(fx.Deps(darkBuiltinTheme(t)))
	if m.ActivePage() != tui.PageSessions {
		t.Errorf("ActivePage() = %d, want PageSessions", m.ActivePage())
	}
	if got := fx.Deps(darkBuiltinTheme(t)).InitialMode; got != prefs.ModeByGroup {
		t.Errorf("the fixture opens %q, want %q", got, prefs.ModeByGroup)
	}

	catalog, err := fx.Deps(darkBuiltinTheme(t)).ProjectStore.Load()
	if err != nil {
		t.Fatalf("ProjectStore.Load: %v", err)
	}
	if len(catalog.Projects) == 0 {
		t.Fatal("sessions-no-groups-signpost fixture has no projects; the signpost gate needs a session→dir→project mapping to be meaningful")
	}
	for _, p := range catalog.Projects {
		if p.Group != "" {
			t.Errorf("project %q is in %q; the signpost shows only with no group anywhere", p.Name, p.Group)
		}
	}
	if len(catalog.Groups) > 0 {
		t.Errorf("the fixture has groups %v; the signpost shows only with none", catalog.Groups)
	}

	sessions, err := fx.Lister.ListSessions()
	if err != nil {
		t.Fatalf("ListSessions: %v", err)
	}
	type want struct {
		name string
	}
	wants := []want{
		{"kiln-relayx-explore"},
		{"orchard-pipeline-codify"},
		{"relayx-3RJDWA"},
		{"tessera-proxy-Vb3kQw"},
	}
	if len(sessions) != len(wants) {
		t.Fatalf("sessions-no-groups-signpost has %d sessions, want %d (reference set)", len(sessions), len(wants))
	}
	for i, w := range wants {
		got := sessions[i]
		if got.Name != w.name {
			t.Errorf("session[%d].Name = %q, want %q", i, got.Name, w.name)
		}
		if got.NotAnswering {
			t.Errorf("session[%d] does not answer (%s)", i, w.name)
		}
	}
}

func TestFixtureNamesIncludesNoGroupsSignpost(t *testing.T) {
	found := false
	for _, n := range capture.FixtureNames() {
		if n == "sessions-no-groups-signpost" {
			found = true
		}
	}
	if !found {
		t.Errorf("FixtureNames() %v does not include sessions-no-groups-signpost", capture.FixtureNames())
	}
}

func TestProjectsFixture(t *testing.T) {
	fx, err := capture.FixtureByName("projects")
	if err != nil {
		t.Fatalf("FixtureByName(projects): %v", err)
	}

	m := tui.Build(fx.Deps(darkBuiltinTheme(t)))
	if m.ActivePage() != tui.PageSessions {
		t.Errorf("ActivePage() = %d, want PageSessions (the tape types x to reach Projects)", m.ActivePage())
	}

	catalog, err := fx.Deps(darkBuiltinTheme(t)).ProjectStore.Load()
	if err != nil {
		t.Fatalf("ProjectStore.Load: %v", err)
	}
	const wantCount = 14
	if len(catalog.Projects) != wantCount {
		t.Fatalf("projects fixture has %d projects, want %d (matches the reference count)", len(catalog.Projects), wantCount)
	}
	seen := map[string]bool{}
	for i, p := range catalog.Projects {
		if p.Name == "" {
			t.Errorf("project[%d] has an empty name", i)
		}
		if !strings.HasPrefix(p.Path, "/") {
			t.Errorf("project[%d] %q path %q is not an absolute real-looking path", i, p.Name, p.Path)
		}
		if seen[p.Name] {
			t.Errorf("project[%d] name %q is a duplicate (must be deterministic & unique)", i, p.Name)
		}
		seen[p.Name] = true
	}
	if catalog.Projects[0].Name != "relay-v1-api" {
		t.Errorf("projects fixture first project = %q, want %q (the reference cursor row)", catalog.Projects[0].Name, "relay-v1-api")
	}
}

func TestFixtureNamesIncludesProjects(t *testing.T) {
	found := false
	for _, n := range capture.FixtureNames() {
		if n == "projects" {
			found = true
		}
	}
	if !found {
		t.Errorf("FixtureNames() %v does not include projects", capture.FixtureNames())
	}
}

func TestPreviewScreenFixture(t *testing.T) {
	fx, err := capture.FixtureByName("preview-screen")
	if err != nil {
		t.Fatalf("FixtureByName(preview-screen): %v", err)
	}

	m := tui.Build(fx.Deps(darkBuiltinTheme(t)))
	if m.ActivePage() != tui.PageSessions {
		t.Errorf("ActivePage() = %d, want PageSessions (the tape presses Space to reach the preview)", m.ActivePage())
	}
	if got := fx.Deps(darkBuiltinTheme(t)).InitialMode; got != prefs.ModeByState {
		t.Errorf("the fixture opens %q, want %q", got, prefs.ModeByState)
	}

	sessions, err := fx.Lister.ListSessions()
	if err != nil {
		t.Fatalf("ListSessions: %v", err)
	}
	if len(sessions) == 0 || sessions[0].Name != "tessera-proxy-Vb3kQw" {
		t.Fatalf("first session = %+v, want first to be tessera-proxy-Vb3kQw", sessions)
	}

	body, err := fx.Deps(darkBuiltinTheme(t)).History.History(context.Background(), "tessera-proxy-Vb3kQw", 0)
	if err != nil {
		t.Fatalf("History: %v", err)
	}
	if len(body) == 0 {
		t.Error("preview-screen history is empty; the backend never answers with an empty history")
	}
	for _, banned := range []string{"Claude", "Fable", "Brewed"} {
		if strings.Contains(string(body), banned) {
			t.Errorf("preview-screen history references %q; the captured content must be generic, tool-agnostic example output", banned)
		}
	}
}

func TestFixtureNamesIncludesPreviewScreen(t *testing.T) {
	found := false
	for _, n := range capture.FixtureNames() {
		if n == "preview-screen" {
			found = true
		}
	}
	if !found {
		t.Errorf("FixtureNames() %v does not include preview-screen", capture.FixtureNames())
	}
}

func TestSessionsMultiSelectActiveFixture(t *testing.T) {
	fx, err := capture.FixtureByName("sessions-multi-select-active")
	if err != nil {
		t.Fatalf("FixtureByName(sessions-multi-select-active): %v", err)
	}

	sessions, err := fx.Lister.ListSessions()
	if err != nil {
		t.Fatalf("ListSessions: %v", err)
	}
	type want struct {
		name string
	}
	wants := []want{
		{"orchard-pipeline-code-based"},
		{"orchard-pipeline-codify"},
		{"kiln-relayx-explore"},
		{"lumen webhooks and watchers"},
		{"tessera-proxy-Vb3kQw"},
		{"atelier-web-m4TzpD"},
		{"lumen-sync-engine"},
		{"kiln-aws-migration"},
		{"relay-v1-api-Hq7wNe"},
		{"relayx-3RJDWA"},
		{"loom-p84cXa"},
		{"quill-Ue9fLr"},
	}
	if len(sessions) != len(wants) {
		t.Fatalf("sessions-multi-select-active has %d sessions, want %d (the sessions-few set)", len(sessions), len(wants))
	}
	for i, w := range wants {
		got := sessions[i]
		if got.Name != w.name || got.NotAnswering {
			t.Errorf("session[%d] = %q, not answering %t; want %q answering", i, got.Name, got.NotAnswering, w.name)
		}
	}

	deps := fx.Deps(darkBuiltinTheme(t))
	wantMarked := []string{"orchard-pipeline-codify", "kiln-relayx-explore", "atelier-web-m4TzpD"}
	if len(deps.Capture.MultiSelect) != len(wantMarked) {
		t.Fatalf("Deps().Capture.MultiSelect = %v, want %v", deps.Capture.MultiSelect, wantMarked)
	}
	for i, w := range wantMarked {
		if deps.Capture.MultiSelect[i] != w {
			t.Errorf("Deps().Capture.MultiSelect[%d] = %q, want %q", i, deps.Capture.MultiSelect[i], w)
		}
	}
	if got, want := deps.Capture.Cursor, "kiln-relayx-explore"; got != want {
		t.Errorf("Deps().Capture.Cursor = %q, want %q (cursor on a marked, banded row)", got, want)
	}

	m := tui.Build(deps)
	if m.ActivePage() != tui.PageSessions {
		t.Errorf("ActivePage() = %d, want PageSessions", m.ActivePage())
	}
	if got := fx.Deps(darkBuiltinTheme(t)).InitialMode; got != prefs.ModeByState {
		t.Errorf("the fixture opens %q, want %q", got, prefs.ModeByState)
	}
	if !m.MultiSelectActive() {
		t.Error("MultiSelectActive() = false, want true (the fixture must open in multi-select mode)")
	}
	if got := m.SelectedSessionCount(); got != len(wantMarked) {
		t.Errorf("SelectedSessionCount() = %d, want %d", got, len(wantMarked))
	}
	for _, n := range wantMarked {
		if !m.IsSessionSelected(n) {
			t.Errorf("IsSessionSelected(%q) = false, want true", n)
		}
	}
}

func TestFixtureNamesIncludesMultiSelectActive(t *testing.T) {
	found := false
	for _, n := range capture.FixtureNames() {
		if n == "sessions-multi-select-active" {
			found = true
		}
	}
	if !found {
		t.Errorf("FixtureNames() %v does not include sessions-multi-select-active", capture.FixtureNames())
	}
}

type flatFixtureWant struct {
	name string
}

func flatFixtureWants() []flatFixtureWant {
	return []flatFixtureWant{
		{"orchard-pipeline-code-based"},
		{"orchard-pipeline-codify"},
		{"kiln-relayx-explore"},
		{"lumen webhooks and watchers"},
		{"tessera-proxy-Vb3kQw"},
		{"atelier-web-m4TzpD"},
		{"lumen-sync-engine"},
		{"kiln-aws-migration"},
		{"relay-v1-api-Hq7wNe"},
		{"relayx-3RJDWA"},
		{"loom-p84cXa"},
		{"quill-Ue9fLr"},
	}
}

func assertFlatFixtureSet(t *testing.T, fx *capture.Fixture) {
	t.Helper()
	sessions, err := fx.Lister.ListSessions()
	if err != nil {
		t.Fatalf("ListSessions: %v", err)
	}
	wants := flatFixtureWants()
	if len(sessions) != len(wants) {
		t.Fatalf("fixture has %d sessions, want %d (the sessions-few set)", len(sessions), len(wants))
	}
	for i, w := range wants {
		got := sessions[i]
		if got.Name != w.name || got.NotAnswering {
			t.Errorf("session[%d] = %q, not answering %t; want %q answering", i, got.Name, got.NotAnswering, w.name)
		}
	}
}

func assertFixtureNameListed(t *testing.T, name string) {
	t.Helper()
	if !slices.Contains(capture.FixtureNames(), name) {
		t.Errorf("FixtureNames() %v does not include %s", capture.FixtureNames(), name)
	}
}

func TestSessionsUnsupportedTerminalFixture(t *testing.T) {
	fx, err := capture.FixtureByName("sessions-unsupported-terminal")
	if err != nil {
		t.Fatalf("FixtureByName(sessions-unsupported-terminal): %v", err)
	}

	assertFlatFixtureSet(t, fx)

	deps := fx.Deps(darkBuiltinTheme(t))
	if deps.Capture.Detection == nil {
		t.Fatal("Deps().Capture.Detection = nil, want a seeded Apple Terminal identity")
	}
	if got, want := deps.Capture.Detection.Name, "Apple Terminal"; got != want {
		t.Errorf("Deps().Capture.Detection.Name = %q, want %q", got, want)
	}
	if got, want := deps.Capture.Detection.BundleID, "com.apple.Terminal"; got != want {
		t.Errorf("Deps().Capture.Detection.BundleID = %q, want %q", got, want)
	}
	if len(deps.Capture.MultiSelect) != 0 {
		t.Errorf("Deps().Capture.MultiSelect = %v, want empty (NORMAL mode)", deps.Capture.MultiSelect)
	}

	m := tui.Build(deps)
	if m.ActivePage() != tui.PageSessions {
		t.Errorf("ActivePage() = %d, want PageSessions", m.ActivePage())
	}
	if !m.DetectUnsupported() {
		t.Error("DetectUnsupported() = false, want true (Apple Terminal resolves unsupported → the banner renders)")
	}
	if m.MultiSelectActive() {
		t.Error("MultiSelectActive() = true, want false (the unsupported banner is proactive over the normal list)")
	}
}

func TestFixtureNamesIncludesUnsupportedTerminal(t *testing.T) {
	assertFixtureNameListed(t, "sessions-unsupported-terminal")
}

func TestSessionsUnsupportedNullFixture(t *testing.T) {
	fx, err := capture.FixtureByName("sessions-unsupported-null")
	if err != nil {
		t.Fatalf("FixtureByName(sessions-unsupported-null): %v", err)
	}

	assertFlatFixtureSet(t, fx)

	deps := fx.Deps(darkBuiltinTheme(t))
	if deps.Capture.Detection == nil {
		t.Fatal("Deps().Capture.Detection = nil, want a seeded empty (NULL) identity")
	}
	if got := deps.Capture.Detection.BundleID; got != "" {
		t.Errorf("Deps().Capture.Detection.BundleID = %q, want \"\" (NULL identity)", got)
	}
	if len(deps.Capture.MultiSelect) != 0 {
		t.Errorf("Deps().Capture.MultiSelect = %v, want empty (NORMAL mode)", deps.Capture.MultiSelect)
	}

	m := tui.Build(deps)
	if m.ActivePage() != tui.PageSessions {
		t.Errorf("ActivePage() = %d, want PageSessions", m.ActivePage())
	}
	if !m.DetectResolved() {
		t.Error("DetectResolved() = false, want true (the NULL identity is seeded resolved)")
	}
	if !m.DetectUnsupported() {
		t.Error("DetectUnsupported() = false, want true (a NULL identity resolves unsupported)")
	}
	if !m.DetectedIdentity().IsNull() {
		t.Error("DetectedIdentity().IsNull() = false, want true (empty BundleID → NULL)")
	}
	if got := fx.Deps(darkBuiltinTheme(t)).InitialMode; got != prefs.ModeByState {
		t.Errorf("the fixture opens %q, want %q", got, prefs.ModeByState)
	}
	if m.MultiSelectActive() {
		t.Error("MultiSelectActive() = true, want false (the NULL case is the normal list)")
	}
}

func TestFixtureNamesIncludesUnsupportedNull(t *testing.T) {
	assertFixtureNameListed(t, "sessions-unsupported-null")
}

func TestSessionsMultiSelectPreflightAbortFixture(t *testing.T) {
	fx, err := capture.FixtureByName("sessions-multi-select-preflight-abort")
	if err != nil {
		t.Fatalf("FixtureByName(sessions-multi-select-preflight-abort): %v", err)
	}

	assertFlatFixtureSet(t, fx)

	deps := fx.Deps(darkBuiltinTheme(t))
	wantMarked := []string{"orchard-pipeline-codify", "kiln-relayx-explore", "atelier-web-m4TzpD"}
	if len(deps.Capture.MultiSelect) != len(wantMarked) {
		t.Fatalf("Deps().Capture.MultiSelect = %v, want %v", deps.Capture.MultiSelect, wantMarked)
	}
	for i, w := range wantMarked {
		if deps.Capture.MultiSelect[i] != w {
			t.Errorf("Deps().Capture.MultiSelect[%d] = %q, want %q", i, deps.Capture.MultiSelect[i], w)
		}
	}
	if got, want := deps.Capture.Cursor, "kiln-relayx-explore"; got != want {
		t.Errorf("Deps().Capture.Cursor = %q, want %q (cursor on the gone row)", got, want)
	}
	wantGone := []string{"kiln-relayx-explore"}
	if len(deps.Capture.GoneFlagged) != len(wantGone) || deps.Capture.GoneFlagged[0] != wantGone[0] {
		t.Errorf("Deps().Capture.GoneFlagged = %v, want %v", deps.Capture.GoneFlagged, wantGone)
	}

	m := tui.Build(deps)
	if m.ActivePage() != tui.PageSessions {
		t.Errorf("ActivePage() = %d, want PageSessions", m.ActivePage())
	}
	if !m.MultiSelectActive() {
		t.Error("MultiSelectActive() = false, want true (survivors stay marked)")
	}
}

func TestFixtureNamesIncludesMultiSelectPreflightAbort(t *testing.T) {
	assertFixtureNameListed(t, "sessions-multi-select-preflight-abort")
}

func TestSessionsBurstOpeningFixture(t *testing.T) {
	fx, err := capture.FixtureByName("sessions-burst-opening")
	if err != nil {
		t.Fatalf("FixtureByName(sessions-burst-opening): %v", err)
	}

	assertFlatFixtureSet(t, fx)

	deps := fx.Deps(darkBuiltinTheme(t))
	wantMarked := []string{"orchard-pipeline-codify", "kiln-relayx-explore", "atelier-web-m4TzpD"}
	if len(deps.Capture.MultiSelect) != len(wantMarked) {
		t.Fatalf("Deps().Capture.MultiSelect = %v, want %v", deps.Capture.MultiSelect, wantMarked)
	}
	if got, want := deps.Capture.BurstOpening, [2]int{2, 3}; got != want {
		t.Errorf("Deps().Capture.BurstOpening = %v, want %v (Opening 2/3…)", got, want)
	}

	m := tui.Build(deps)
	if m.ActivePage() != tui.PageSessions {
		t.Errorf("ActivePage() = %d, want PageSessions", m.ActivePage())
	}
	if !m.BurstPending() {
		t.Error("BurstPending() = false, want true (the Opening band must render)")
	}
	if got, want := m.BurstDone(), 2; got != want {
		t.Errorf("BurstDone() = %d, want %d", got, want)
	}
	if got, want := m.BurstTotal(), 3; got != want {
		t.Errorf("BurstTotal() = %d, want %d", got, want)
	}
}

func TestFixtureNamesIncludesBurstOpening(t *testing.T) {
	assertFixtureNameListed(t, "sessions-burst-opening")
}

func TestFakeSeamsAreInert(t *testing.T) {
	fx, err := capture.FixtureByName("sessions-few")
	if err != nil {
		t.Fatalf("FixtureByName(sessions-few): %v", err)
	}
	d := fx.Deps(darkBuiltinTheme(t))

	if err := d.Killer.KillSession("anything"); err != nil {
		t.Errorf("Killer.KillSession returned %v, want nil (no-op)", err)
	}
	if err := d.AskedKiller.KillSession("anything"); err != nil {
		t.Errorf("AskedKiller.KillSession returned %v, want nil (no-op)", err)
	}
	if err := d.Labeller.SetLabel("a", "b"); err != nil {
		t.Errorf("Labeller.SetLabel returned %v, want nil (no-op)", err)
	}
	if _, err := d.Creator.CreateFromDir("/x", nil); err != nil {
		t.Errorf("Creator.CreateFromDir returned %v, want nil (no-op)", err)
	}

	if body, err := d.History.History(context.Background(), "orchard-pipeline-code-based", 0); err != nil || len(body) == 0 {
		t.Errorf("History returned (%q, %v), want canned data", body, err)
	}
}

// The refusal wording is never seeded: the fixture types into the real rename
// modal, so the frame carries whatever the production band composes.
func TestSessionsRenameRefusedLabelFixture(t *testing.T) {
	fx, err := capture.FixtureByName("sessions-rename-refused-label")
	if err != nil {
		t.Fatalf("FixtureByName: %v", err)
	}
	if got := fx.Deps(darkBuiltinTheme(t)).Capture.Flash; got != "" {
		t.Errorf("Deps().Capture.Flash = %q, want empty — the refusal must be typed, not seeded", got)
	}

	m := fx.ModelAt(darkBuiltinTheme(t), harnessWidth, harnessHeight)
	frame := ansi.Strip(m.View().Content)
	if want := sessionindex.ErrLabelUnprintable.Error(); !strings.Contains(frame, want) {
		t.Errorf("captured frame is missing the refusal %q:\n%s", want, frame)
	}
	if !strings.Contains(frame, "orchard-pipeline-code-based") || strings.Contains(frame, "Rename session") {
		t.Errorf("want the rows back under the band with the modal closed:\n%s", frame)
	}
}

func searchResultsFrame(t *testing.T, keys ...tea.KeyPressMsg) string {
	t.Helper()
	frame, _ := searchResultsFrameModel(t, keys...)
	return frame
}

// searchResultsFrameModel returns the settled model beside its frame, so an
// assertion about the state a keystroke reached is not left to the frame text,
// which under a committed filter carries no mode indicator.
func searchResultsFrameModel(t *testing.T, keys ...tea.KeyPressMsg) (string, tui.Model) {
	t.Helper()

	fx, err := capture.FixtureByName("sessions-search-results")
	if err != nil {
		t.Fatalf("FixtureByName(sessions-search-results): %v", err)
	}

	var model tea.Model = fx.ModelAt(darkBuiltinTheme(t), harnessWidth, harnessHeight)
	for _, key := range keys {
		var cmd tea.Cmd
		model, cmd = model.Update(key)
		model = settleCommands(model, cmd, 0)
	}
	settled := model.(tui.Model)
	return ansi.Strip(settled.View().Content), settled
}

// settleCommands drives a command and whatever it returns back through Update,
// so a regroup whose filter pass is an async command is settled before the rows
// are read — as the running tea program settles it for the live capture.
func settleCommands(model tea.Model, cmd tea.Cmd, depth int) tea.Model {
	if cmd == nil || depth >= 8 {
		return model
	}
	msg := cmd()
	if msg == nil {
		return model
	}
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, c := range batch {
			model = settleCommands(model, c, depth+1)
		}
		return model
	}
	model, next := model.Update(msg)
	return settleCommands(model, next, depth+1)
}

func TestFixtureNamesIncludesSessionsSearchResults(t *testing.T) {
	if !slices.Contains(capture.FixtureNames(), "sessions-search-results") {
		t.Errorf("FixtureNames() %v does not include sessions-search-results", capture.FixtureNames())
	}
	fx, err := capture.FixtureByName("sessions-search-results")
	if err != nil {
		t.Fatalf("FixtureByName(sessions-search-results): %v", err)
	}
	if got := fx.Name(); got != "sessions-search-results" {
		t.Errorf("FixtureByName(sessions-search-results) returned the fixture named %s", got)
	}
}

func TestSessionsSearchResultsFixture(t *testing.T) {
	t.Run("it builds a search-opened model landing on the Sessions page with the term committed", func(t *testing.T) {
		fx, err := capture.FixtureByName("sessions-search-results")
		if err != nil {
			t.Fatalf("FixtureByName(sessions-search-results): %v", err)
		}

		deps := fx.Deps(darkBuiltinTheme(t))
		if deps.Search == nil {
			t.Fatal("Deps().Search is nil; the fixture does not open the picker through a search form")
		}
		if got, want := deps.Search.Term, "port"; got != want {
			t.Errorf("Deps().Search.Term = %q, want %q", got, want)
		}

		m := fx.ModelAt(darkBuiltinTheme(t), harnessWidth, harnessHeight)
		if m.ActivePage() != tui.PageSessions {
			t.Errorf("ActivePage() = %d, want PageSessions", m.ActivePage())
		}
		if deps.InitialMode != prefs.ModeByState {
			t.Errorf("the fixture opens %q, want %q", deps.InitialMode, prefs.ModeByState)
		}
	})

	t.Run("it narrows the list to the containment set", func(t *testing.T) {
		frame := searchResultsFrame(t)
		for _, name := range []string{"portal-a1b2", "api-work", "legacy-port-shim", "portal-notes"} {
			if !strings.Contains(frame, name) {
				t.Errorf("the frame is missing the matching session %q:\n%s", name, frame)
			}
		}
		if strings.Contains(frame, "lumen-sync-engine") {
			t.Errorf("the frame carries lumen-sync-engine, which matches neither field — the list is not narrowed:\n%s", frame)
		}
	})

	t.Run("it draws the same frame whatever the process's home directory", func(t *testing.T) {
		want := searchResultsFrame(t)
		for _, home := range []string{t.TempDir(), "", "/", "/home/user/", "/home/user"} {
			t.Setenv("HOME", home)
			if got := searchResultsFrame(t); got != want {
				t.Errorf("under HOME=%q the frame differs — the fixture's home must come through Deps, never the environment:\n%s", home, got)
			}
		}
	})

	t.Run("it keeps one list in every order", func(t *testing.T) {
		want := searchResultsFrame(t)
		for range 2 {
			if got := searchResultsFrame(t, tea.KeyPressMsg{Code: 's', Text: "s"}); got != want {
				t.Errorf("another order drew the results\n%s\nwant them as they were\n%s", got, want)
			}
		}
	})
}
