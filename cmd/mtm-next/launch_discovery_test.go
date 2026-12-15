package main

import (
	"encoding/json"
	"strings"
	"testing"

	"ofam.dev/mtm-next/subsystems/filesystem"
	"ofam.dev/mtm-next/subsystems/values"
)

const launchTestPrefix = "/tmp/mtm-next-qa-"

func trialWorktree(path, branch string) filesystem.TrialWorktree {
	return filesystem.TrialWorktree{Path: path, Branch: branch, Head: "1111111111", Source: "now"}
}

func trialBinary(path, worktree, source string) filesystem.TrialBinary {
	return filesystem.TrialBinary{
		Build: values.AboutBinaryInfo{BinaryPath: path, Commit: "1111111111"}, Worktree: worktree, Source: source,
	}
}

func TestJudgeFreshness(t *testing.T) {
	worktree := trialWorktree("/w/a", "a")
	dirty := worktree
	dirty.Dirty = true
	gone := worktree
	gone.Problem = "folder is missing"
	built := trialBinary("b", "/w/a", "now")
	edited := trialBinary("b", "/w/a", "before")
	otherCommit := edited
	otherCommit.Build.Commit = "2222222222"
	foreign := built
	foreign.Problem = "owned by another user"
	unrecorded, misplaced := trialBinary("b", "", ""), trialBinary("b", "/w/other", "now")
	for _, tc := range []struct {
		name          string
		worktree      filesystem.TrialWorktree
		binary        *filesystem.TrialBinary
		state, reason string
	}{
		{"no binary", worktree, nil, "missing", "not built"},
		{"same source", worktree, &built, "fresh", "matches HEAD"},
		{"same source with edits", dirty, &built, "fresh", "includes local changes"},
		{"edited at the same commit", worktree, &edited, "stale", "files changed since build"},
		{"another commit", worktree, &otherCommit, "stale", "built from another commit"},
		{"same commit without a record", worktree, &unrecorded, "stale", "no build record"},
		{"record of another worktree", worktree, &misplaced, "stale", "no build record"},
		{"untrusted binary", worktree, &foreign, "stale", "owned by another user"},
		{"worktree gone", gone, &built, "unknown", "folder is missing"},
	} {
		if state, reason := judgeFreshness(tc.worktree, tc.binary); state != tc.state || reason != tc.reason {
			t.Errorf("%s = %s, %q, want %s, %q", tc.name, state, reason, tc.state, tc.reason)
		}
	}
}

func TestDiscoverTargetsPairsByRecordOnly(t *testing.T) {
	a, b := trialWorktree("/w/a", "feat/a"), trialWorktree("/w/b", "feat/b")
	own := trialBinary(filesystem.TrialPath(launchTestPrefix, "/w/a"), "/w/a", "now")
	sameCommit := trialBinary(launchTestPrefix+"b", "", "")
	targets := discoverTargets(launchTestPrefix, []filesystem.TrialWorktree{a, b}, []filesystem.TrialBinary{own, sameCommit})
	if len(targets) != 3 {
		t.Fatalf("targets = %+v, want both worktrees and the loose binary", targets)
	}
	if got := targets[0]; got.slug != "a" || got.state != stateFresh || got.NeedsBuild() || !got.Runnable() {
		t.Errorf("built worktree = %+v", got)
	}
	if got := targets[1]; got.slug != "b" || got.state != stateMissing || !got.NeedsBuild() || got.Runnable() {
		t.Errorf("unbuilt worktree = %+v", got)
	}
	if got := targets[2]; got.slug != "mtm-next-qa-b" || got.state != stateUnknown || got.reason != "no build record" || got.Buildable() || !got.Runnable() {
		t.Errorf("loose binary = %+v", got)
	}

	raw, err := json.Marshal(targets[0])
	if err != nil {
		t.Fatal(err)
	}
	var row map[string]any
	if err := json.Unmarshal(raw, &row); err != nil {
		t.Fatal(err)
	}
	for key, want := range map[string]any{
		"target": "a", "branch": "feat/a", "worktree": "/w/a", "head": "1111111111", "dirty": false,
		"binary": own.Build.BinaryPath, "binaryCommit": "1111111111", "state": "fresh", "reason": "matches HEAD",
		"buildable": true, "runnable": true,
	} {
		if row[key] != want {
			t.Errorf("JSON %s = %v, want %v", key, row[key], want)
		}
	}
}

func TestMatchTarget(t *testing.T) {
	targets := discoverTargets(launchTestPrefix, []filesystem.TrialWorktree{
		trialWorktree("/one/same", "feat/x"), trialWorktree("/two/same", "feat/xy"), trialWorktree("/w/launcher", "work/launch"),
	}, nil)
	if targets[0].slug == targets[1].slug {
		t.Fatalf("two targets share the name %q", targets[0].slug)
	}
	for want, path := range map[string]string{
		"feat/x": "/one/same", targets[1].slug: "/two/same", "/two/same": "/two/same",
		"launch": "/w/launcher", "work/": "/w/launcher", targets[0].binaryPath: "/one/same",
	} {
		got, err := matchTarget(targets, want, "/unrelated")
		if err != nil || got.worktree.Path != path {
			t.Errorf("matchTarget(%q) = %+v, %v, want %s", want, got, err, path)
		}
	}
	if got, err := matchTarget(targets, ".", "/w/launcher"); err != nil || got.slug != "launcher" {
		t.Errorf("a relative path = %+v, %v", got, err)
	}
	if _, err := matchTarget(targets, "same", ""); err == nil || !strings.Contains(err.Error(), targets[0].slug) || !strings.Contains(err.Error(), targets[1].slug) {
		t.Errorf("ambiguous prefix = %v, want both names", err)
	}
	if _, err := matchTarget(targets, "absent", ""); err == nil {
		t.Error("an unknown target matched")
	}
}
