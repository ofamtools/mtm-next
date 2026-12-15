package filesystem

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// trialRepository is a committed repository with the command's folder.
func trialRepository(t *testing.T) (dir string, git func(args ...string)) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("Git is unavailable")
	}
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git = func(args ...string) {
		t.Helper()
		identity := []string{"-C", dir, "-c", "user.name=Test", "-c", "user.email=test@example.invalid"}
		if out, err := exec.Command("git", append(identity, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	git("init", "--quiet")
	writeTrialFile(t, filepath.Join(dir, "cmd/mtm-next/main.go"), "package main\n", 0o600)
	writeTrialFile(t, filepath.Join(dir, "other.go"), "package other\n", 0o600)
	git("add", ".")
	git("commit", "--quiet", "-m", "fixture")
	return dir, git
}

func writeTrialFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func onlyTrialWorktree(t *testing.T, dir string) TrialWorktree {
	t.Helper()
	rows, err := TrialWorktrees(context.Background(), dir)
	if err != nil || len(rows) != 1 {
		t.Fatalf("TrialWorktrees = %+v, %v, want one row", rows, err)
	}
	return rows[0]
}

func TestTrialSourceFollowsWorkingCopyContent(t *testing.T) {
	dir, git := trialRepository(t)
	main := filepath.Join(dir, "cmd/mtm-next/main.go")
	clean := onlyTrialWorktree(t, dir)
	if clean.Dirty || clean.Problem != "" || clean.Source == "" {
		t.Fatalf("clean worktree = %+v", clean)
	}

	seen := map[string]string{"clean": clean.Source}
	expectNew := func(name string) {
		t.Helper()
		row := onlyTrialWorktree(t, dir)
		if row.Problem != "" {
			t.Fatalf("%s: %s", name, row.Problem)
		}
		for earlier, source := range seen {
			if source == row.Source {
				t.Errorf("%s has the same source as %s", name, earlier)
			}
		}
		seen[name] = row.Source
	}
	writeTrialFile(t, main, "package main // one\n", 0o600)
	expectNew("first edit")
	writeTrialFile(t, main, "package main // two\n", 0o600)
	expectNew("second edit at the same HEAD")
	edited := seen["second edit at the same HEAD"]
	git("add", ".")
	if staged := onlyTrialWorktree(t, dir); staged.Source != edited || !staged.Dirty {
		t.Errorf("staging changed the source: %+v", staged)
	}
	writeTrialFile(t, filepath.Join(dir, "new.go"), "package other\n", 0o600)
	expectNew("untracked file")
	if err := os.Remove(filepath.Join(dir, "other.go")); err != nil {
		t.Fatal(err)
	}
	expectNew("deleted file")
	git("add", "-A")
	git("commit", "--quiet", "-m", "next")
	expectNew("commit")

	git("reset", "--quiet", "--hard", "HEAD~1")
	if back := onlyTrialWorktree(t, dir); back.Source != clean.Source {
		t.Error("returning to the first commit did not restore its source")
	}
}

func TestTrialWorktreeWithoutTheCommandIsListedWithAReason(t *testing.T) {
	dir, git := trialRepository(t)
	git("rm", "-r", "--quiet", "cmd")
	if row := onlyTrialWorktree(t, dir); !strings.Contains(row.Problem, "cmd/mtm-next") {
		t.Errorf("Problem = %q", row.Problem)
	}
}

// fakeGo puts a "go" first on PATH that checks its arguments and writes the
// -o file, so no test compiles the product.
func fakeGo(t *testing.T, body string) {
	t.Helper()
	bin := t.TempDir()
	writeTrialFile(t, filepath.Join(bin, "go"), "#!/bin/sh\n"+body, 0o700)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

const goodBuild = `[ "$GOWORK" = off ] && [ "$1 $2 $3" = "build -trimpath -o" ] && [ "$5" = ./cmd/mtm-next ] || exit 3
pwd > "$4"
`

func TestBuildTrialRecordsTheSourceOfThatExactFile(t *testing.T) {
	dir, _ := trialRepository(t)
	worktree := onlyTrialWorktree(t, dir)
	prefix := filepath.Join(t.TempDir(), "mtm-next-qa-")
	output := TrialPath(prefix, worktree.Path)
	fakeGo(t, goodBuild)
	if err := BuildTrial(context.Background(), worktree, output); err != nil {
		t.Fatal(err)
	}
	if content, err := os.ReadFile(output); err != nil || strings.TrimSpace(string(content)) != dir {
		t.Fatalf("built in %q, %v, want %q", content, err, dir)
	}
	only := func() TrialBinary {
		t.Helper()
		binaries, err := TrialBinaries(prefix)
		if err != nil || len(binaries) != 1 || binaries[0].Build.BinaryPath != output {
			t.Fatalf("TrialBinaries = %+v, %v, want only %s", binaries, err, output)
		}
		return binaries[0]
	}
	if binary := only(); binary.Source != worktree.Source || binary.Worktree != dir || binary.Problem != "" {
		t.Fatalf("recorded build = %+v", binary)
	}

	// A failed build leaves the earlier binary, its record and no scratch.
	fakeGo(t, "echo broken source >&2\nexit 1\n")
	if err := BuildTrial(context.Background(), worktree, output); err == nil || !strings.Contains(err.Error(), "broken source") {
		t.Errorf("failed build = %v, want the compiler's output", err)
	}
	if binary := only(); binary.Source != worktree.Source {
		t.Errorf("a failed build changed the record: %+v", binary)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := BuildTrial(cancelled, worktree, output); !errors.Is(err, context.Canceled) {
		t.Errorf("cancelled build = %v", err)
	}
	if entries, err := os.ReadDir(filepath.Dir(output)); err != nil || len(entries) != 2 {
		t.Errorf("trial folder = %v, %v, want the binary and its record", entries, err)
	}

	writeTrialFile(t, output, "another program at the same path", 0o700)
	if binary := only(); binary.Source != "" || binary.Worktree != "" {
		t.Errorf("a replaced binary kept its record: %+v", binary)
	}
}

func TestTrialBinariesListsExecutablesAndDistrustsSharedOnes(t *testing.T) {
	prefix := filepath.Join(t.TempDir(), "mtm-next-qa-")
	writeTrialFile(t, prefix+"b", "binary", 0o700)
	writeTrialFile(t, prefix+"a", "binary", 0o777)
	writeTrialFile(t, prefix+"notes", "text", 0o600)
	if err := os.Mkdir(prefix+"dir", 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(prefix+"b", prefix+"link"); err != nil {
		t.Fatal(err)
	}
	binaries, err := TrialBinaries(prefix)
	if err != nil || len(binaries) != 2 {
		t.Fatalf("TrialBinaries = %+v, %v, want a and b", binaries, err)
	}
	if binaries[0].Build.BinaryPath != prefix+"a" || binaries[0].Problem != "writable by other users" {
		t.Errorf("shared binary = %+v", binaries[0])
	}
	if binaries[1].Build.BinaryPath != prefix+"b" || binaries[1].Problem != "" {
		t.Errorf("private binary = %+v", binaries[1])
	}
}

func TestTrialPathSeparatesWorktreesWithOneName(t *testing.T) {
	a, b := TrialPath("/tmp/x-", "/one/my tree"), TrialPath("/tmp/x-", "/two/my tree")
	if a == b || !strings.HasPrefix(a, "/tmp/x-my-tree-") || a != TrialPath("/tmp/x-", "/one/my tree") {
		t.Errorf("TrialPath = %q and %q", a, b)
	}
}
