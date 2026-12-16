package harness

import (
	"cmp"
	"os"
	"path/filepath"
	"strings"
)

// RepoContextScan is the agent-facing context one repository holds. Files,
// Directories and SkillDirs are written from ~ when they sit under home.
type RepoContextScan struct {
	Root, Name, Slug string
	Files            []string // guides and conventions
	Directories      []string // the root and its docs folder
	SkillDirs        []string
	Tags             []string // the repository and its languages
}

// Empty reports a directory with no guide, docs or skills to share.
func (s RepoContextScan) Empty() bool {
	return len(s.Files) == 0 && len(s.SkillDirs) == 0 && len(s.Directories) < 2
}

// AllDirectories lists every directory worth sharing, skill folders last.
func (s RepoContextScan) AllDirectories() []string { return mergeNames(s.Directories, s.SkillDirs) }

var (
	repoGuideFiles = []string{
		"AGENTS.md", "CLAUDE.md", "README.md", "CONTRIBUTING.md", "docs/common-mistakes.md", "docs/UX-RULES.md",
	}
	repoDocDirs   = []string{"docs"}
	repoSkillDirs = []string{".agents/skills", ".claude/skills", ".codex/skills", "setup/assets/skills"}
	repoManifests = []struct{ file, tag string }{
		{"go.mod", "go"}, {"package.json", "ts"}, {"pyproject.toml", "python"}, {"Cargo.toml", "rust"},
	}
)

// ScanRepoContext finds what dir's repository offers an agent. It only reads
// the filesystem. The repository is the nearest folder at or above dir that
// has .git, short of home; a linked worktree answers for its main checkout, so
// the result outlives the worktree. Without a repository, dir itself is scanned.
func ScanRepoContext(dir, home string) RepoContextScan {
	abs, err := filepath.Abs(cmp.Or(dir, "."))
	if err != nil || !isDir(abs) {
		return RepoContextScan{}
	}
	root := repoRoot(abs, home)
	name := filepath.Base(root)
	scan := RepoContextScan{Root: root, Name: name, Slug: "repo-" + slug(name)}
	short := func(rel string) string { return homeRelative(filepath.Join(root, rel), home) }
	for _, rel := range repoGuideFiles {
		if isFile(filepath.Join(root, rel)) {
			scan.Files = append(scan.Files, short(rel))
		}
	}
	scan.Directories = append(scan.Directories, short(""))
	for _, rel := range repoDocDirs {
		if isDir(filepath.Join(root, rel)) {
			scan.Directories = append(scan.Directories, short(rel))
		}
	}
	for _, rel := range repoSkillDirs {
		if isDir(filepath.Join(root, rel)) {
			scan.SkillDirs = append(scan.SkillDirs, short(rel))
		}
	}
	scan.Tags = append(scan.Tags, slug(name))
	for _, manifest := range repoManifests {
		if isFile(filepath.Join(root, manifest.file)) {
			scan.Tags = append(scan.Tags, manifest.tag)
		}
	}
	scan.Tags = mergeNames(scan.Tags)
	return scan
}

func repoRoot(dir, home string) string {
	for at := dir; at == dir || at != home; at = filepath.Dir(at) {
		git := filepath.Join(at, ".git")
		if isDir(git) {
			return at
		}
		if pointer, err := os.ReadFile(git); err == nil {
			return cmp.Or(mainCheckout(string(pointer)), at)
		}
		if at == home || at == filepath.Dir(at) {
			break
		}
	}
	return dir
}

// mainCheckout reads a worktree's .git file ("gitdir: MAIN/.git/worktrees/X")
// and answers MAIN, or "" when it names something else.
func mainCheckout(pointer string) string {
	target := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(pointer), "gitdir:"))
	root, _, ok := strings.Cut(filepath.ToSlash(target), "/.git/worktrees/")
	if !ok || !isDir(root) {
		return ""
	}
	return filepath.FromSlash(root)
}

func homeRelative(path, home string) string {
	if home == "" {
		return path
	}
	rel, err := filepath.Rel(home, path)
	switch {
	case err != nil || !filepath.IsLocal(rel):
		return path
	case rel == ".":
		return "~"
	}
	return "~/" + filepath.ToSlash(rel)
}

// slug lowercases name and joins its letters and digits with single dashes.
func slug(name string) string {
	words := strings.FieldsFunc(strings.ToLower(name), func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9')
	})
	return strings.Join(words, "-")
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}
