package git

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestWorktreesReadsBranchDetachedAndMissingRows(t *testing.T) {
	dir := gitFixture(t)
	writeFixture(t, filepath.Join(dir, "file.txt"), "content\n")
	fixtureGit(t, dir, "add", ".")
	fixtureGit(t, dir, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "--quiet", "-m", "fixture")
	trees, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	spaced, detached, gone := filepath.Join(trees, "with space"), filepath.Join(trees, "detached"), filepath.Join(trees, "gone")
	fixtureGit(t, dir, "worktree", "add", "--quiet", "-b", "feat/spaced", spaced)
	fixtureGit(t, dir, "worktree", "add", "--quiet", "--detach", detached)
	fixtureGit(t, dir, "worktree", "add", "--quiet", "-b", "gone", gone)
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}

	rows, err := Worktrees(context.Background(), spaced)
	if err != nil || len(rows) != 4 {
		t.Fatalf("Worktrees = %+v, %v, want 4 rows", rows, err)
	}
	find := func(path string) Worktree {
		i := slices.IndexFunc(rows, func(row Worktree) bool { return row.Path == path })
		if i < 0 {
			t.Fatalf("no row for %q in %+v", path, rows)
		}
		return rows[i]
	}
	if row := find(spaced); row.Branch != "feat/spaced" || len(row.Head) < 40 || row.Missing != "" {
		t.Errorf("branch row = %+v", row)
	}
	if row := find(detached); row.Branch != "" || row.Head != find(spaced).Head || row.Missing != "" {
		t.Errorf("detached row = %+v", row)
	}
	if row := find(gone); row.Missing == "" {
		t.Errorf("row of a deleted folder = %+v, want a reason", row)
	}
	if _, err := Worktrees(context.Background(), t.TempDir()); err == nil {
		t.Error("Worktrees accepted a folder outside a repository")
	}
}
