package harness_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"ofam.dev/mtm-next/harness"
)

func writeFiles(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, text := range files {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestScanRepoContext(t *testing.T) {
	home := t.TempDir()
	repo := filepath.Join(home, "proj", "My Repo")
	writeFiles(t, repo, map[string]string{
		".git/HEAD": "", "AGENTS.md": "", "README.md": "", "docs/UX-RULES.md": "", "go.mod": "", "package.json": "",
		".claude/skills/a/SKILL.md": "", "sub/x.go": "",
	})
	tree := filepath.Join(repo, ".worktrees", "lane")
	writeFiles(t, tree, map[string]string{".git": "gitdir: " + repo + "/.git/worktrees/lane\n"})

	for _, dir := range []string{repo, filepath.Join(repo, "sub"), tree} {
		scan := harness.ScanRepoContext(dir, home)
		if scan.Root != repo || scan.Name != "My Repo" || scan.Slug != "repo-my-repo" || scan.Empty() {
			t.Fatalf("scan of %s: %+v", dir, scan)
		}
		for name, pair := range map[string][2][]string{
			"files":       {scan.Files, {"~/proj/My Repo/AGENTS.md", "~/proj/My Repo/README.md", "~/proj/My Repo/docs/UX-RULES.md"}},
			"directories": {scan.Directories, {"~/proj/My Repo", "~/proj/My Repo/docs"}},
			"skills":      {scan.SkillDirs, {"~/proj/My Repo/.claude/skills"}},
			"tags":        {scan.Tags, {"my-repo", "go", "ts"}},
		} {
			if !slices.Equal(pair[0], pair[1]) {
				t.Errorf("%s of %s = %q, want %q", name, dir, pair[0], pair[1])
			}
		}
	}
}

func TestScanRepoContextWithoutRepository(t *testing.T) {
	home := t.TempDir()
	writeFiles(t, home, map[string]string{".git/HEAD": "", "AGENTS.md": "", "plain/notes.txt": ""})
	plain := filepath.Join(home, "plain")
	if scan := harness.ScanRepoContext(plain, home); scan.Root != plain || !scan.Empty() {
		t.Errorf("a folder under a versioned home scanned as %+v", scan)
	}
	if scan := harness.ScanRepoContext(filepath.Join(home, "missing"), home); !scan.Empty() || scan.Root != "" {
		t.Errorf("missing folder scanned as %+v", scan)
	}
}
