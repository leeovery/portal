package portaltest

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// Renders the exact text-mode shape the log handler emits, so the parser is
// exercised against the real on-disk format.
func resolvedLine(resolved, source, raw string, pid int) string {
	return fmt.Sprintf(
		"2026-05-30T14:00:00Z INFO process: start cmd=portal args=\"state daemon\" resolved=%s source=%s raw=%q pid=%d version=0.5.0 process_role=daemon",
		resolved, source, raw, pid,
	)
}

func TestFindLogLevelResolved_SelectsByPIDAmongMultipleProcesses(t *testing.T) {
	content := resolvedLine("info", "default", "", 111) + "\n" +
		resolvedLine("debug", "env", "DEBUG", 222) + "\n"

	resolved, source, found := findLogLevelResolved(content, 222)
	if !found {
		t.Fatalf("expected to find the line for pid=222")
	}
	if resolved != "debug" {
		t.Errorf("resolved = %q, want %q", resolved, "debug")
	}
	if source != "env" {
		t.Errorf("source = %q, want %q", source, "env")
	}

	resolved, source, found = findLogLevelResolved(content, 111)
	if !found {
		t.Fatalf("expected to find the line for pid=111")
	}
	if resolved != "info" || source != "default" {
		t.Errorf("pid=111 line = (%q,%q), want (info,default)", resolved, source)
	}
}

func TestFindLogLevelResolved_NotFoundWhenNoLineForPID(t *testing.T) {
	content := resolvedLine("debug", "env", "DEBUG", 222) + "\n"

	resolved, source, found := findLogLevelResolved(content, 999)
	if found {
		t.Errorf("expected found=false for absent pid, got (%q,%q,true)", resolved, source)
	}
	if resolved != "" || source != "" {
		t.Errorf("expected empty (resolved,source) when not found, got (%q,%q)", resolved, source)
	}
}

func TestFindLogLevelResolved_ReadsOnlyTheStartLine(t *testing.T) {
	content := "2026-05-30T14:00:00Z WARN bootstrap: invalid PORTAL_LOG_LEVEL raw=trace resolved=info pid=222 version=0.5.0 process_role=daemon\n"

	if resolved, source, found := findLogLevelResolved(content, 222); found {
		t.Errorf("found (%q,%q) on a line that isn't process: start", resolved, source)
	}
}

func TestFindLogLevelResolved_ArgsNeverStandInForTheResolvedLevel(t *testing.T) {
	content := "2026-05-30T14:00:00Z INFO process: start cmd=portal args=\"open resolved=debug source=env \" resolved=info source=default raw= pid=222 version=0.5.0 process_role=tui\n"

	resolved, source, found := findLogLevelResolved(content, 222)
	if !found || resolved != "info" || source != "default" {
		t.Errorf("got (%q,%q,%v), want (info,default,true)", resolved, source, found)
	}
}

func TestFindLogLevelResolved_HappyPathReturnsResolvedAndSource(t *testing.T) {
	content := resolvedLine("warn", "env", "warn", 555) + "\n"

	resolved, source, found := findLogLevelResolved(content, 555)
	if !found {
		t.Fatalf("expected to find the line for pid=555")
	}
	if resolved != "warn" || source != "env" {
		t.Errorf("got (%q,%q), want (warn,env)", resolved, source)
	}
}

func TestFindLogLevelResolved_ToleratesBaselineAttrOrdering(t *testing.T) {
	line := "2026-05-30T14:00:00Z INFO process: start pid=777 version=0.5.0 source=env process_role=daemon resolved=debug raw=\"DEBUG\""
	content := line + "\n"

	resolved, source, found := findLogLevelResolved(content, 777)
	if !found {
		t.Fatalf("expected to find the line for pid=777 with reordered attrs")
	}
	if resolved != "debug" || source != "env" {
		t.Errorf("got (%q,%q), want (debug,env)", resolved, source)
	}
}

func TestFindLogLevelResolved_StripsQuotesFromQuotedValues(t *testing.T) {
	line := "2026-05-30T14:00:00Z INFO process: start cmd=portal resolved=\"debug\" source=\"env\" raw=\"DEBUG\" pid=888 version=0.5.0 process_role=daemon"
	content := line + "\n"

	resolved, source, found := findLogLevelResolved(content, 888)
	if !found {
		t.Fatalf("expected to find the quoted-value line for pid=888")
	}
	if resolved != "debug" || source != "env" {
		t.Errorf("got (%q,%q), want (debug,env) after quote-strip", resolved, source)
	}
}

func TestAssertLogLevelResolved_FollowsSymlinkToCurrentDayFile(t *testing.T) {
	dir := t.TempDir()
	dayFile := filepath.Join(dir, "portal-2026-05-30.bin")
	symlink := filepath.Join(dir, "portal.log")

	if err := os.WriteFile(dayFile, []byte(resolvedLine("debug", "env", "DEBUG", 1234)+"\n"), 0o644); err != nil {
		t.Fatalf("write day file: %v", err)
	}
	if err := os.Symlink(dayFile, symlink); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	AssertLogLevelResolved(t, symlink, 1234, "debug")
}
