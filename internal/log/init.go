package log

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/leeovery/portal/internal/shellquote"
)

// Duplicated rather than taken from internal/state: internal/log must not
// import internal/state.
const portalLogName = "portal.log"

const logFileMode = 0o600

var startTime time.Time

// Init installs the configured handler, so every For-created logger — including
// those cached at package init — routes through it. It is idempotent, and leaves
// the previous writer to the OS rather than closing a file a concurrent Handle
// may still be using. The returned error is advisory: on a writer-open failure
// Init installs a stderr fallback handler and reports it.
func Init(stateDir, version, processRole string) error {
	level, source, raw := resolveLevel(os.Getenv(levelVar))

	pid := os.Getpid()
	startTime = time.Now()

	writer, openErr := openLogWriter(stateDir)
	setHandler(newTextHandler(writer, level, pid, version, processRole))

	emitStart(level, source, raw)

	return openErr
}

// heldStart is the start marker of a command whose markers are held, until its
// failure or its panic writes it.
var heldStart *slog.Record

// Must run after the handler is swapped in, and a "start" that isn't held must
// be the first record: its post-write day-roll drains the first-of-day sweeps
// the probe queued, so those breadcrumbs land in portal.log rather than on
// stderr. A held one leaves them to the next process to write.
func emitStart(level slog.Level, source, raw string) {
	start := slog.NewRecord(startTime, slog.LevelInfo, "start", 0)
	start.Add(
		"cmd", filepath.Base(os.Args[0]),
		"args", Args(os.Args[1:]),
		"resolved", levelString(level),
		"source", source,
		"raw", raw,
	)

	heldStart = &start
	if !holdsMarkers(os.Args[1:]) {
		releaseStart()
	}

	if source == sourceFallback {
		For(bootstrapComponent).Warn("invalid PORTAL_LOG_LEVEL",
			"raw", raw,
			"resolved", "info",
		)
	}
}

func openLogWriter(stateDir string) (io.Writer, error) {
	rotateSize, _ := resolveRotateSize(os.Getenv(rotateSizeVar))
	sink := newRotatingSink(stateDir, rotateSize)
	if err := sink.probe(); err != nil {
		return os.Stderr, err
	}
	return sink, nil
}

// releaseStart writes the start marker if it is still unwritten. The record
// keeps the time the process started.
func releaseStart() {
	if heldStart == nil {
		return
	}
	start := *heldStart
	heldStart = nil
	_ = For(processComponent).Handler().Handle(context.Background(), start)
}

// Close writes the exit marker, with failure as its error when the command
// failed; a nil failure is a command whose exit code says it all. It does not
// call os.Exit and owns no control flow, so it can run on an error-return path a
// deferred call would miss. Safe to call before Init, and must be skipped on the
// panic path, whose marker is Panicked, so exit and panic never both fire.
func Close(exitCode int, failure error) {
	if heldStart != nil && failure == nil {
		return
	}
	releaseStart()

	attrs := []any{"code", exitCode}
	if failure != nil {
		attrs = append(attrs, "error", oneLine(failure))
	}
	For(processComponent).Info("exit", append(attrs, "took", computeTook())...)
}

// Panicked writes the panic marker, the terminal one of a process that panicked.
func Panicked(reason any) {
	releaseStart()
	For(processComponent).Error("panic", "reason", reason)
}

// Cobra's errors and the bootstrap's fatals can run to several lines, where a
// log record is one.
func oneLine(err error) string {
	return strings.Join(strings.Fields(err.Error()), " ")
}

func computeTook() time.Duration {
	return time.Since(startTime)
}

// Args renders a command's arguments for a process line. What follows a -- is a
// command of the user's own, which may hold anything, so it is only counted.
func Args(args []string) string {
	dash := slices.Index(args, "--")
	if dash < 0 {
		return shellquote.Readable(args)
	}
	counted := fmt.Sprintf("%d arguments", len(args)-dash-1)
	if len(args)-dash == 2 {
		counted = "1 argument"
	}
	return shellquote.Readable(args[:dash+1]) + " (" + counted + ")"
}
