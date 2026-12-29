package main

import (
	"errors"
	"fmt"
	"log/slog"
	"testing"

	"github.com/leeovery/portal/cmd"
	"github.com/leeovery/portal/cmd/bootstrap"
	"github.com/leeovery/portal/internal/logtest"
)

func TestRun_WritesOneTerminalMarker(t *testing.T) {
	tests := []struct {
		name      string
		execute   func() error
		marker    string
		level     slog.Level
		code      int
		attr      string
		wantValue string
	}{
		{name: "a clean run", execute: func() error { return nil },
			marker: "exit", level: slog.LevelInfo, code: 0, attr: "error"},
		{name: "a failed command", execute: func() error { return errors.New("no session found: api") },
			marker: "exit", level: slog.LevelInfo, code: 1, attr: "error", wantValue: "no session found: api"},
		{name: "a refused command", execute: func() error { return cmd.NewUsageError("bad usage") },
			marker: "exit", level: slog.LevelInfo, code: 2, attr: "error", wantValue: "bad usage"},
		{name: "an error with a word of a resume command in it, less the word",
			execute: func() error { return fmt.Errorf("start: %w", cmd.WordError{Err: errors.New("no session has 3f9c-11")}) },
			marker:  "exit", level: slog.LevelInfo, code: 1, attr: "error", wantValue: "nothing found for a word given to --resuming"},
		{name: "a fatal whose message leaves out its cause",
			execute: func() error {
				return bootstrap.NewFatal("Portal can't use this zmx.", errors.New("session api-x1 speaks protocol 2, and is left running"))
			},
			marker: "exit", level: slog.LevelInfo, code: 1, attr: "error",
			wantValue: "Portal can't use this zmx. (session api-x1 speaks protocol 2, and is left running)"},
		{name: "a fatal whose message holds its cause",
			execute: func() error {
				return bootstrap.NewFatal("Portal failed to take bootstrap.lock: disk full", errors.New("disk full"))
			},
			marker: "exit", level: slog.LevelInfo, code: 1, attr: "error",
			wantValue: "Portal failed to take bootstrap.lock: disk full"},
		{name: "an exit code that answers alone", execute: func() error { return fmt.Errorf("open: %w", &cmd.ExitCodeError{Code: 130}) },
			marker: "exit", level: slog.LevelInfo, code: 130, attr: "error"},
		{name: "a panic", execute: func() error { panic("kaboom") },
			marker: "panic", level: slog.LevelError, code: 2, attr: "reason", wantValue: "kaboom"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			withSeams(t, tt.execute)
			sink := logtest.Install(t)

			if code := run(); code != tt.code {
				t.Errorf("code = %d, want %d", code, tt.code)
			}

			r := sink.Records().Only(t, "terminal marker")
			if !r.Matches("process", tt.marker) || r.Level != tt.level {
				t.Fatalf("terminal marker = %v %+v, want %v process: %s", r.Level, r, tt.level, tt.marker)
			}
			if tt.marker == "exit" {
				if got := r.IntAttr(t, "code"); got != int64(tt.code) {
					t.Errorf("exit code = %d, want %d", got, tt.code)
				}
			}
			if got := r.AttrOrEmpty(tt.attr); got != tt.wantValue {
				t.Errorf("%s = %q, want %q", tt.attr, got, tt.wantValue)
			}
		})
	}
}
