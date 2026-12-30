package capture_test

import (
	"testing"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/leeovery/portal/internal/capture"
	"github.com/leeovery/portal/internal/theme"
	"github.com/leeovery/portal/internal/themetest"
)

// The fixtures whose frame IS a geometry, each with the fixture it is derived
// from: identical data, so only the declared render size can tell them apart.
var geometryFixtureBases = map[string]string{
	"preview-narrow":     "preview-beside",
	"preview-help-phone": "preview-phone",
}

func frameAt(t *testing.T, fixture string, palette theme.Theme, w, h int) string {
	t.Helper()

	fx, err := capture.FixtureByName(fixture)
	if err != nil {
		t.Fatalf("FixtureByName(%s): %v", fixture, err)
	}
	return fx.ModelAt(palette, w, h).View().Content
}

func frameDims(t *testing.T, fixture string, palette theme.Theme, w, h int) (int, int) {
	t.Helper()

	visible := ansi.Strip(frameAt(t, fixture, palette, w, h))
	return lipgloss.Width(visible), lipgloss.Height(visible)
}

func TestFixtureRenderSize_GeometryFixturesDifferFromTheirBases(t *testing.T) {
	palette := themetest.Builtin(t, "nord")

	for name, base := range geometryFixtureBases {
		t.Run(name, func(t *testing.T) {
			if frameAt(t, name, palette, harnessWidth, harnessHeight) == frameAt(t, base, palette, harnessWidth, harnessHeight) {
				t.Errorf("%s renders identically to %s at the harness size; its frame is a geometry, so it must declare the size that produces it rather than depending on the caller to pass one", name, base)
			}
		})
	}
}

func TestFixtureRenderSize_DeclaredSizeSubstitutesForTheCallers(t *testing.T) {
	palette := themetest.Builtin(t, "nord")

	t.Run("a geometry fixture renders at its own", func(t *testing.T) {
		if w, h := frameDims(t, "preview-narrow", palette, harnessWidth, harnessHeight); w != 40 || h != 30 {
			t.Errorf("the frame renders %d×%d, want the 40×30 declared", w, h)
		}
	})

	t.Run("a fixture that declares no size renders at the caller's", func(t *testing.T) {
		const callerW, callerH = 100, 30
		w, h := frameDims(t, "sessions-few", palette, callerW, callerH)
		if w != callerW || h != callerH {
			t.Errorf("the frame renders %d×%d, want the caller's %d×%d", w, h, callerW, callerH)
		}
	})
}

func TestFixtureRenderSize_DeclaredOnlyByTheGeometryFixtures(t *testing.T) {
	palette := themetest.Builtin(t, "nord")
	const callerW, callerH = 100, 30

	for _, name := range capture.FixtureNames() {
		if _, geometry := geometryFixtureBases[name]; geometry || capture.IsStandalone(name) {
			continue
		}
		t.Run(name, func(t *testing.T) {
			if w, h := frameDims(t, name, palette, callerW, callerH); w != callerW || h != callerH {
				t.Errorf("%s renders %d×%d at a caller size of %d×%d; only a fixture whose frame is a geometry declares its own", name, w, h, callerW, callerH)
			}
		})
	}
}
