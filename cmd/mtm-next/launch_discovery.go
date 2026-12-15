package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"ofam.dev/mtm-next/subsystems/filesystem"
)

// The state of a target's binary against its source.
const (
	stateFresh   = "fresh"
	stateStale   = "stale"
	stateMissing = "missing"
	stateUnknown = "unknown"
)

// launchTarget is one selectable row: a worktree with the binary it builds,
// or a binary whose worktree is not known.
type launchTarget struct {
	slug       string
	binaryPath string
	worktree   *filesystem.TrialWorktree
	binary     *filesystem.TrialBinary
	state      string
	reason     string
}

// Title is the branch, else the target's own name.
func (t launchTarget) Title() string {
	if t.worktree != nil && t.worktree.Branch != "" {
		return t.worktree.Branch
	}
	return t.slug
}

// Commit is the short source commit, marked * when it has local changes.
func (t launchTarget) Commit() string {
	commit, dirty := "", false
	switch {
	case t.worktree != nil:
		commit, dirty = t.worktree.Head, t.worktree.Dirty
	case t.binary != nil:
		commit, dirty = t.binary.Build.Commit, t.binary.Build.Dirty
	}
	if commit == "" {
		return "-"
	}
	commit = commit[:min(len(commit), 7)]
	if dirty {
		commit += "*"
	}
	return commit
}

// Buildable reports whether the target has source to build.
func (t launchTarget) Buildable() bool { return t.worktree != nil && t.worktree.Problem == "" }

// Runnable reports whether the existing binary is safe to run.
func (t launchTarget) Runnable() bool { return t.binary != nil && t.binary.Problem == "" }

// NeedsBuild reports whether launching the target must build it first.
func (t launchTarget) NeedsBuild() bool {
	return t.Buildable() && (t.state != stateFresh || !t.Runnable())
}

// MarshalJSON writes the row "launch --json" prints.
func (t launchTarget) MarshalJSON() ([]byte, error) {
	row := struct {
		Target       string `json:"target"`
		Branch       string `json:"branch"`
		Worktree     string `json:"worktree"`
		Head         string `json:"head"`
		Dirty        bool   `json:"dirty"`
		Binary       string `json:"binary"`
		BinaryCommit string `json:"binaryCommit"`
		State        string `json:"state"`
		Reason       string `json:"reason"`
		Buildable    bool   `json:"buildable"`
		Runnable     bool   `json:"runnable"`
	}{
		Target: t.slug, Binary: t.binaryPath, State: t.state, Reason: t.reason,
		Buildable: t.Buildable(), Runnable: t.Runnable(),
	}
	if t.worktree != nil {
		row.Branch, row.Worktree, row.Head, row.Dirty = t.worktree.Branch, t.worktree.Path, t.worktree.Head, t.worktree.Dirty
	}
	if t.binary != nil {
		row.BinaryCommit = t.binary.Build.Commit
	}
	return json.Marshal(row)
}

// discoverTargets pairs worktrees with their binaries and judges each pair.
// Worktrees come first, then the binaries no listed worktree built; each
// group keeps its given order. A binary belongs to a worktree only by its
// build record: a shared commit or a similar name proves nothing.
func discoverTargets(prefix string, worktrees []filesystem.TrialWorktree, binaries []filesystem.TrialBinary) []launchTarget {
	targets := make([]launchTarget, 0, len(worktrees)+len(binaries))
	paired := map[string]bool{}
	for i := range worktrees {
		worktree := &worktrees[i]
		target := launchTarget{
			slug: filepath.Base(worktree.Path), worktree: worktree,
			binaryPath: filesystem.TrialPath(prefix, worktree.Path),
		}
		for j := range binaries {
			if binaries[j].Build.BinaryPath == target.binaryPath {
				target.binary = &binaries[j]
				paired[target.binaryPath] = true
			}
		}
		target.state, target.reason = judgeFreshness(*worktree, target.binary)
		targets = append(targets, target)
	}
	for i := range binaries {
		binary := &binaries[i]
		path := binary.Build.BinaryPath
		if paired[path] {
			continue
		}
		target := launchTarget{slug: filepath.Base(path), binaryPath: path, binary: binary, state: stateUnknown}
		switch {
		case binary.Problem != "":
			target.reason = binary.Problem
		case binary.Worktree != "":
			target.reason = "built from " + binary.Worktree + ", not in this repository"
		default:
			target.reason = "no build record"
		}
		targets = append(targets, target)
	}
	return uniqueSlugs(targets)
}

// uniqueSlugs adds a short path hash to every name that appears twice.
func uniqueSlugs(targets []launchTarget) []launchTarget {
	count := map[string]int{}
	for _, target := range targets {
		count[target.slug]++
	}
	for i, target := range targets {
		if count[target.slug] > 1 {
			sum := sha256.Sum256([]byte(target.binaryPath))
			targets[i].slug += "-" + hex.EncodeToString(sum[:3])
		}
	}
	return targets
}

// judgeFreshness compares the recorded source of binary with the worktree's
// source now. Equal commits are not enough: either side may have edits.
func judgeFreshness(worktree filesystem.TrialWorktree, binary *filesystem.TrialBinary) (state, reason string) {
	switch {
	case worktree.Problem != "":
		return stateUnknown, worktree.Problem
	case binary == nil:
		return stateMissing, "not built"
	case binary.Problem != "":
		return stateStale, binary.Problem
	case binary.Source == "" || binary.Worktree != worktree.Path:
		return stateStale, "no build record"
	case binary.Source == worktree.Source && worktree.Dirty:
		return stateFresh, "includes local changes"
	case binary.Source == worktree.Source:
		return stateFresh, "matches HEAD"
	case binary.Build.Commit != "" && binary.Build.Commit != worktree.Head:
		return stateStale, "built from another commit"
	}
	return stateStale, "files changed since build"
}

// matchTarget finds the target want names: its name, branch or path, else a
// unique prefix of its name or branch. resolved is want as an absolute path.
func matchTarget(targets []launchTarget, want, resolved string) (launchTarget, error) {
	exact := func(t launchTarget) bool {
		if t.worktree != nil && (want == t.worktree.Branch || want == t.worktree.Path || resolved == t.worktree.Path) {
			return true
		}
		return want == t.slug || want == t.binaryPath || resolved == t.binaryPath
	}
	prefix := func(t launchTarget) bool {
		return strings.HasPrefix(t.slug, want) || (t.worktree != nil && strings.HasPrefix(t.worktree.Branch, want))
	}
	for _, matches := range []func(launchTarget) bool{exact, prefix} {
		var found []launchTarget
		for _, target := range targets {
			if matches(target) {
				found = append(found, target)
			}
		}
		if len(found) == 1 {
			return found[0], nil
		}
		if len(found) > 1 {
			names := make([]string, len(found))
			for i, target := range found {
				names[i] = target.slug
			}
			return launchTarget{}, fmt.Errorf("--target %q matches %d targets: %s", want, len(found), strings.Join(names, ", "))
		}
	}
	return launchTarget{}, fmt.Errorf("--target %q matches nothing; see mtm-next launch --list", want)
}
