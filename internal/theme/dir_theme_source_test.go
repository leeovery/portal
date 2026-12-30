package theme_test

import (
	"path/filepath"
	"testing"

	"github.com/leeovery/portal/internal/logtest"
	"github.com/leeovery/portal/internal/theme"
)

func TestDirThemeSource_ResolveRecordsNoLoad(t *testing.T) {
	logger, sink := logtest.NewCaptureLogger(t)
	source := theme.DirThemeSource{
		Loader: theme.NewLoader(theme.NewEventLogger(logger)),
		Dir:    filepath.Join(t.TempDir(), "themes"),
	}
	keys := theme.RawKeys{Light: "nord"}
	enumeration, _ := source.Open(keys)

	if _, err := source.Resolve(enumeration, keys); err != nil {
		t.Fatalf("Resolve: %v", err)
	}

	if n := len(sink.Records().WithMessage("loaded")); n != 0 {
		t.Errorf("Resolve emitted %d `theme: loaded` record(s), want none:\n%s", n, sink.Body())
	}
}
