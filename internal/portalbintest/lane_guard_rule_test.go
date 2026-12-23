package portalbintest_test

import (
	"slices"
	"strings"
	"testing"
)

// The rule reads source, so each case below is a whole miniature test file.
const (
	fixtureUntaggedBuilder = `package cmd

import (
	"testing"

	"github.com/leeovery/portal/internal/portalbintest"
)

func TestX(t *testing.T) {
	_ = portalbintest.Build(t)
}
`

	fixtureIntegrationTaggedBuilder = `//go:build integration

package cmd

import (
	"testing"

	"github.com/leeovery/portal/internal/portalbintest"
)

func TestX(t *testing.T) {
	_ = portalbintest.Build(t)
}
`

	fixtureUntaggedNoBuilder = `package cmd

import (
	"testing"

	"github.com/leeovery/portal/internal/portalbintest"
	"github.com/leeovery/portal/internal/tui"
)

func TestX(t *testing.T) {
	_, _ = portalbintest.ProjectRoot()
	_ = tui.Build(tui.Deps{})
}
`

	fixtureRenamedBuilder = `package cmd

import bin "github.com/leeovery/portal/internal/portalbintest"

var build = bin.Build
`

	fixtureDotImportedBuilder = `package cmd

import . "github.com/leeovery/portal/internal/portalbintest"

func TestX(t *testing.T) {
	_ = Build(t)
}
`

	fixtureInPackageBuilder = `package portalbintest

import "github.com/leeovery/portal/internal/tui"

func TestX(t *testing.T) {
	_ = tui.Build(tui.Deps{})
	_ = Build(t)
}
`
)

func TestLaneRuleFlagsABuildHelperReferencedFromAnUntaggedTest(t *testing.T) {
	files := []scannedTestFile{
		stageTestFile(t, "cmd/rogue_test.go", fixtureUntaggedBuilder),
		stageTestFile(t, "cmd/renamed_test.go", fixtureRenamedBuilder),
		stageTestFile(t, "cmd/dotted_test.go", fixtureDotImportedBuilder),
		stageTestFile(t, "internal/portalbintest/own_test.go", fixtureInPackageBuilder),
		stageTestFile(t, "cmd/tagged_test.go", fixtureIntegrationTaggedBuilder),
	}

	scanned, referenced, defects := auditBuildHelperLane(files)

	if scanned != 4 {
		t.Fatalf("scanned = %d, want 4 — the tagged fixture is out of the unit lane", scanned)
	}
	if referenced != 5 {
		t.Fatalf("referenced = %d, want 5", referenced)
	}
	if want := []string{"cmd/dotted_test.go:6", "cmd/renamed_test.go:5", "cmd/rogue_test.go:10", "internal/portalbintest/own_test.go:7"}; !slices.Equal(defects, want) {
		t.Fatalf("defects = %v, want %v", defects, want)
	}
}

func TestLaneRuleAllowsABuildHelperReferencedFromAnIntegrationTaggedTest(t *testing.T) {
	files := []scannedTestFile{
		stageTestFile(t, "cmd/tagged_test.go", fixtureIntegrationTaggedBuilder),
		stageTestFile(t, "cmd/plain_test.go", fixtureUntaggedNoBuilder),
	}

	scanned, referenced, defects := auditBuildHelperLane(files)

	if scanned != 1 {
		t.Fatalf("scanned = %d, want 1", scanned)
	}
	if referenced != 1 {
		t.Fatalf("referenced = %d, want 1", referenced)
	}
	if len(defects) != 0 {
		t.Fatalf("defects = %v, want none — the integration tag is what the rule asks for", defects)
	}
	if msg := laneGuardFailure(scanned, referenced, defects); msg != "" {
		t.Fatalf("laneGuardFailure = %q, want empty", msg)
	}
}

func TestLaneRuleFailsWhenItScansNothing(t *testing.T) {
	msg := laneGuardFailure(0, 3, nil)

	if msg == "" {
		t.Fatal("laneGuardFailure = empty over zero unit-lane test files; the guard must fail rather than pass having found nothing")
	}
	if !strings.Contains(msg, "stopped looking") {
		t.Errorf("laneGuardFailure = %q; want it to say the guard has stopped looking", msg)
	}
}

func TestLaneRuleFailsWhenNoTestReferencesABuildHelperAtAll(t *testing.T) {
	scanned, referenced, defects := auditBuildHelperLane([]scannedTestFile{
		stageTestFile(t, "cmd/plain_test.go", fixtureUntaggedNoBuilder),
	})

	if referenced != 0 {
		t.Fatalf("referenced = %d, want 0", referenced)
	}
	msg := laneGuardFailure(scanned, referenced, defects)
	if msg == "" {
		t.Fatal("laneGuardFailure = empty when nothing references a build helper; the name has drifted off the tree")
	}
	if !strings.Contains(msg, "drifted") {
		t.Errorf("laneGuardFailure = %q; want it to say the helper's name has drifted", msg)
	}
}
