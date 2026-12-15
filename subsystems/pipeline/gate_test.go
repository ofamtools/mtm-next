package pipeline

import (
	"slices"
	"strings"
	"testing"
)

func TestVerifyContractLock(t *testing.T) {
	lock := ContractLock{
		ContractSHA: "abc1234",
		LockedFiles: []string{
			"subsystems/pipeline/gate_test.go",
			"subsystems/pipeline/conflicts_test.go",
		},
	}

	clean := VerifyContractLock(lock, []string{"subsystems/pipeline/gate.go", "subsystems/pipeline/conflicts.go"})
	if clean.HasViolations() {
		t.Fatalf("expected no lock violation, got %+v", clean)
	}

	violation := VerifyContractLock(lock, []string{"./subsystems/pipeline/gate_test.go", "subsystems/pipeline/gate.go"})
	if !violation.HasViolations() {
		t.Fatal("expected lock violation when locked RED test file is modified")
	}
	if !slices.Equal(violation.ModifiedFiles, []string{"subsystems/pipeline/gate_test.go"}) {
		t.Fatalf("unexpected modified files: %v", violation.ModifiedFiles)
	}
	if violation.ContractSHA != "abc1234" || !strings.Contains(violation.Error(), "gate_test.go") {
		t.Fatalf("unexpected violation metadata: %+v", violation)
	}
}

func TestSelectAffectedPackagesAndTargetedSubsystemsRun(t *testing.T) {
	const mod = "ofam.dev/mtm-next"
	pkgs := []PackageInfo{
		{
			ImportPath: mod,
			Dir:        ".",
			ModulePath: mod,
		},
		{
			ImportPath: mod + "/subsystems/values",
			Dir:        "subsystems/values",
			ModulePath: mod,
		},
		{
			ImportPath: mod + "/subsystems/pipeline",
			Dir:        "subsystems/pipeline",
			ModulePath: mod,
			Imports:    []string{mod + "/subsystems/values"},
		},
		{
			ImportPath: mod + "/subsystems/config",
			Dir:        "subsystems/config",
			ModulePath: mod,
			EmbedFiles: []string{"defaults/nouns/pipeline_run.json"},
		},
		{
			ImportPath:    mod + "/subsystems",
			Dir:           "subsystems",
			ModulePath:    mod,
			Imports:       []string{mod + "/subsystems/pipeline", mod + "/subsystems/config"},
			TestFunctions: []string{"TestPipelineStartStep", "TestPipelineAdvanceStep"},
		},
		{
			ImportPath: mod + "/subsystems/queue",
			Dir:        "subsystems/queue",
			ModulePath: mod,
			Imports:    []string{mod + "/subsystems/values"},
		},
	}

	// 1. Go edit in subsystems/pipeline -> selects pipeline + direct importer subsystems + root hygiene ".".
	plan := SelectAffected(
		pkgs,
		[]string{"subsystems/pipeline/engine.go"},
		ContractLock{TestPatterns: []string{"TestPipelineContractRed"}},
	)
	if !plan.IncludeRootHygiene {
		t.Fatal("expected IncludeRootHygiene=true for .go change")
	}
	wantSelected := []string{".", mod + "/subsystems", mod + "/subsystems/pipeline"}
	if !slices.Equal(plan.SelectedPackages, wantSelected) {
		t.Fatalf("unexpected selected packages:\ngot:  %v\nwant: %v", plan.SelectedPackages, wantSelected)
	}
	// Large package subsystems gets a targeted -run regex combining lock patterns + package test funcs.
	wantExpr := "^(TestPipelineAdvanceStep|TestPipelineContractRed|TestPipelineStartStep)$"
	if got := plan.TargetedRun[mod+"/subsystems"]; got != wantExpr {
		t.Fatalf("unexpected TargetedRun for subsystems:\ngot:  %q\nwant: %q", got, wantExpr)
	}
	if _, hasSmall := plan.TargetedRun[mod+"/subsystems/pipeline"]; hasSmall {
		t.Fatal("small package subsystems/pipeline should run full test suite without -run filter")
	}

	// 2. Embedded JSON change in subsystems/config -> selects config + importer subsystems + root ".".
	jsonPlan := SelectAffected(pkgs, []string{"subsystems/config/defaults/nouns/pipeline_run.json"}, ContractLock{})
	wantJSONSelected := []string{".", mod + "/subsystems", mod + "/subsystems/config"}
	if !slices.Equal(jsonPlan.SelectedPackages, wantJSONSelected) {
		t.Fatalf("unexpected embedded JSON selection:\ngot:  %v\nwant: %v", jsonPlan.SelectedPackages, wantJSONSelected)
	}

	// 3. Deleted Go package still selects its current direct importer.
	deletedPkgPlan := SelectAffected(
		append(pkgs, PackageInfo{
			ImportPath: mod + "/cmd/tool",
			Dir:        "cmd/tool",
			ModulePath: mod,
			Imports:    []string{mod + "/subsystems/deleted"},
		}),
		[]string{"subsystems/deleted/old.go"},
		ContractLock{},
	)
	if !slices.Contains(deletedPkgPlan.SelectedPackages, mod+"/cmd/tool") {
		t.Fatalf("expected importer of deleted package to be selected, got %v", deletedPkgPlan.SelectedPackages)
	}
}
