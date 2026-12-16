package git

import (
	"context"
	"errors"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

func commitFixture(t *testing.T, dir, message string) {
	t.Helper()
	fixtureGit(t, dir, "add", "-A")
	fixtureGit(t, dir, "-c", "user.name=Test", "-c", "user.email=test@example.invalid", "commit", "--quiet", "-m", message)
}

func fixtureOut(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := run(dir, args...)
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(out)
}

// shortstat reads git's own totals for the same diff as the oracle.
func shortstat(t *testing.T, dir string, args ...string) (files, ins, del int) {
	t.Helper()
	out := fixtureOut(t, dir, append([]string{"diff", "--find-renames", "--shortstat"}, args...)...)
	number := func(pattern string) int {
		match := regexp.MustCompile(`(\d+) ` + pattern).FindStringSubmatch(out)
		if match == nil {
			return 0
		}
		n, _ := strconv.Atoi(match[1])
		return n
	}
	numstat := fixtureOut(t, dir, append([]string{"diff", "--find-renames", "--numstat"}, args...)...)
	if lines := len(strings.Split(numstat, "\n")); numstat != "" && lines != number("files? changed") {
		t.Fatalf("numstat has %d rows, shortstat says %q", lines, out)
	}
	return number("files? changed"), number(`insertions?\(\+\)`), number(`deletions?\(-\)`)
}

func TestSliceStatsMatchGitForEveryKind(t *testing.T) {
	ctx := context.Background()
	dir := gitFixture(t)
	fixtureGit(t, dir, "symbolic-ref", "HEAD", "refs/heads/main")
	writeFixture(t, filepath.Join(dir, "a.txt"), "one\ntwo\nthree\n")
	writeFixture(t, filepath.Join(dir, "old name.txt"), "alpha\nbeta\ngamma\ndelta\nepsilon\n")
	writeFixture(t, filepath.Join(dir, "image.bin"), "\x00\x01\x02")
	commitFixture(t, dir, "root")
	root := fixtureOut(t, dir, "rev-parse", "HEAD")

	fixtureGit(t, dir, "checkout", "--quiet", "-b", "feature")
	writeFixture(t, filepath.Join(dir, "a.txt"), "one\n2\nthree\nfour\n")
	fixtureGit(t, dir, "mv", "old name.txt", "new name.txt")
	writeFixture(t, filepath.Join(dir, "new name.txt"), "alpha\nbeta\ngamma\ndelta\nepsilon!\n")
	writeFixture(t, filepath.Join(dir, "image.bin"), "\x00\x03")
	commitFixture(t, dir, "feature one")
	writeFixture(t, filepath.Join(dir, "b.txt"), "b\n")
	commitFixture(t, dir, "feature two")

	fixtureGit(t, dir, "checkout", "--quiet", "main")
	writeFixture(t, filepath.Join(dir, "main.txt"), "main only\n")
	commitFixture(t, dir, "main moves on")

	// Detached HEAD at feature, with staged, unstaged and untracked changes.
	fixtureGit(t, dir, "checkout", "--quiet", "--detach", "feature")
	writeFixture(t, filepath.Join(dir, "b.txt"), "b\nmore\n")
	writeFixture(t, filepath.Join(dir, "staged.txt"), "staged\n")
	fixtureGit(t, dir, "add", "staged.txt")
	writeFixture(t, filepath.Join(dir, "untracked.txt"), "loose\n")
	mergeBase := fixtureOut(t, dir, "merge-base", "main", "HEAD")
	empty := fixtureOut(t, dir, "hash-object", "-t", "tree", "/dev/null")

	tests := []struct {
		name      string
		slice     Slice
		oracle    []string
		commits   int
		untracked int
	}{
		{"commit", Slice{Kind: SliceCommit, Head: "feature~1"}, []string{"feature~2", "feature~1"}, 1, 0},
		{"root commit", Slice{Kind: SliceCommit, Head: root}, []string{empty, root}, 1, 0},
		{"range merge base", Slice{Kind: SliceRange, Base: "main", Head: "feature"}, []string{"main...feature"}, 2, 0},
		{"range exact", Slice{Kind: SliceRange, Base: "main", Head: "feature", BaseMode: BaseExact}, []string{"main", "feature"}, 2, 0},
		{"here detached", Slice{Kind: SliceHere}, []string{"HEAD"}, 0, 1},
		{"range here", Slice{Kind: SliceRangeHere, Base: "main"}, []string{mergeBase}, 2, 1},
		{"range here paths", Slice{Kind: SliceRangeHere, Base: "main", Paths: []string{"a.txt"}}, []string{mergeBase, "--", "a.txt"}, 2, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.slice.Dir = dir
			got, err := SliceStats(ctx, tt.slice, 0)
			if err != nil {
				t.Fatal(err)
			}
			files, ins, del := shortstat(t, dir, tt.oracle...)
			if got.FilesTouched != files || got.Insertions != ins || got.Deletions != del {
				t.Errorf("stats = %d files +%d -%d, git says %d files +%d -%d", got.FilesTouched, got.Insertions, got.Deletions, files, ins, del)
			}
			if got.Commits != tt.commits || got.Untracked != tt.untracked {
				t.Errorf("commits, untracked = %d, %d, want %d, %d", got.Commits, got.Untracked, tt.commits, tt.untracked)
			}
			if len(got.Files) != files+tt.untracked {
				t.Errorf("files = %+v, want %d rows", got.Files, files+tt.untracked)
			}
			working := tt.slice.Kind == SliceHere || tt.slice.Kind == SliceRangeHere
			if working != (got.DirtyFingerprint != "") {
				t.Errorf("fingerprint = %q for kind %s", got.DirtyFingerprint, tt.slice.Kind)
			}
		})
	}

	t.Run("renames binaries and caps", func(t *testing.T) {
		got, err := SliceStats(ctx, Slice{Dir: dir, Kind: SliceCommit, Head: "feature~1"}, 2)
		if err != nil {
			t.Fatal(err)
		}
		if got.FilesTouched != 3 || len(got.Files) != 2 || !got.FilesTruncated {
			t.Fatalf("capped stats = %+v", got)
		}
		all, _ := SliceStats(ctx, Slice{Dir: dir, Kind: SliceCommit, Head: "feature~1"}, 0)
		byPath := map[string]SliceFile{}
		for _, file := range all.Files {
			byPath[file.Path] = file
		}
		if f := byPath["new name.txt"]; f.Status != "R" || f.OrigPath != "old name.txt" || f.Insertions != 1 || f.Deletions != 1 {
			t.Errorf("rename = %+v", f)
		}
		if f := byPath["image.bin"]; !f.Binary || f.Status != "M" {
			t.Errorf("binary = %+v", f)
		}
	})

	t.Run("here counts dirty rows", func(t *testing.T) {
		got, err := SliceStats(ctx, Slice{Dir: dir, Kind: SliceHere}, 0)
		if err != nil {
			t.Fatal(err)
		}
		if got.DirtyFiles != 3 || got.Files[len(got.Files)-1] != (SliceFile{Path: "untracked.txt", Status: "?"}) {
			t.Errorf("here = %+v", got)
		}
		writeFixture(t, filepath.Join(dir, "b.txt"), "b\nmore\nand more\n")
		again, _ := SliceStats(ctx, Slice{Dir: dir, Kind: SliceHere}, 0)
		if again.DirtyFingerprint == got.DirtyFingerprint {
			t.Error("fingerprint ignored an edit")
		}
	})

	t.Run("diff", func(t *testing.T) {
		patch, err := SliceDiff(ctx, Slice{Dir: dir, Kind: SliceRange, Base: "main", Head: "feature"}, "a.txt")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(patch, "--- a/a.txt") || !strings.Contains(patch, "+four") || strings.Contains(patch, "b.txt") {
			t.Errorf("patch:\n%s", patch)
		}
	})

	t.Run("missing base", func(t *testing.T) {
		_, err := SliceStats(ctx, Slice{Dir: dir, Kind: SliceRange, Base: "gone", Head: "feature"}, 0)
		if !errors.Is(err, ErrMissingRevision) {
			t.Errorf("err = %v, want ErrMissingRevision", err)
		}
	})
}

func TestSliceStatsInEmptyRepository(t *testing.T) {
	ctx := context.Background()
	dir := gitFixture(t)
	writeFixture(t, filepath.Join(dir, "first.txt"), "one\ntwo\n")
	fixtureGit(t, dir, "add", "first.txt")
	writeFixture(t, filepath.Join(dir, "loose.txt"), "loose\n")

	got, err := SliceStats(ctx, Slice{Dir: dir, Kind: SliceHere}, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got.FilesTouched != 1 || got.Insertions != 2 || got.Untracked != 1 || got.DirtyFiles != 2 || got.ResolvedHead != "" {
		t.Errorf("empty here = %+v", got)
	}
	if _, err := SliceStats(ctx, Slice{Dir: dir, Kind: SliceCommit}, 0); !errors.Is(err, ErrMissingRevision) {
		t.Errorf("commit err = %v, want ErrMissingRevision", err)
	}
}
