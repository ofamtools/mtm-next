package git

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// SliceKind names which changes a Slice measures.
type SliceKind string

const (
	// SliceCommit is one commit: Head's first parent (or the empty tree for
	// a root commit) to Head.
	SliceCommit SliceKind = "commit"
	// SliceRange is Base to Head, both commits.
	SliceRange SliceKind = "range"
	// SliceHere is the working tree against HEAD, staged and unstaged,
	// plus the count of untracked files.
	SliceHere SliceKind = "here"
	// SliceRangeHere is Base to the working tree: a branch's commits and
	// its uncommitted changes together.
	SliceRangeHere SliceKind = "rangeHere"
)

// BaseMode chooses where a range starts.
type BaseMode string

const (
	// BaseMergeBase starts at the merge base of Base and the head, like
	// "git diff base...head". It is the default.
	BaseMergeBase BaseMode = "mergeBase"
	// BaseExact starts at Base itself, like "git diff base head".
	BaseExact BaseMode = "exact"
)

// ErrMissingRevision reports a revision that does not name a commit, such as
// a deleted base branch or HEAD in a repository without commits.
var ErrMissingRevision = errors.New("git: revision not found")

// Slice names a set of changes in one repository or worktree. Dir is any
// directory inside it. Head defaults to HEAD; Base is required by range and
// rangeHere. Paths, when set, restrict every measure to those literal paths.
type Slice struct {
	Dir        string
	Kind       SliceKind
	Base, Head string
	BaseMode   BaseMode
	Paths      []string
}

// SliceFile is one changed path. OrigPath is set for renames. Status is the
// diff status letter (A, M, D, R, T, ...) or "?" for an untracked file.
// Binary files have no line counts.
type SliceFile struct {
	Path, OrigPath string
	Status         string
	Insertions     int
	Deletions      int
	Binary         bool
}

// SliceMetrics measures a Slice. FilesTouched, Insertions and Deletions are
// git's numstat totals over every tracked change; untracked files are counted
// in Untracked and DirtyFiles and listed in Files after the tracked ones.
// Files holds at most the maxFiles rows SliceStats was given, and
// FilesTruncated says whether rows were left out. DirtyFiles counts porcelain
// status rows and is zero for kinds that do not read the working tree.
// DirtyFingerprint changes whenever the working-tree changes do.
type SliceMetrics struct {
	Root                       string
	ResolvedBase, ResolvedHead string
	DiffFrom                   string
	FilesTouched               int
	Insertions, Deletions      int
	DirtyFiles, Untracked      int
	Commits                    int
	DirtyFingerprint           string
	Files                      []SliceFile
	FilesTruncated             bool
}

// sliceEnds is a Slice resolved to commits. An empty to means the working
// tree.
type sliceEnds struct {
	root, from, to string
	base, head     string
	commits        int
}

// SliceStats measures s. maxFiles caps the Files list; zero or less keeps
// every row. Totals always cover every file.
func SliceStats(ctx context.Context, s Slice, maxFiles int) (SliceMetrics, error) {
	ends, err := resolveSlice(ctx, s)
	if err != nil {
		return SliceMetrics{}, err
	}
	m := SliceMetrics{Root: ends.root, ResolvedBase: ends.base, ResolvedHead: ends.head, DiffFrom: ends.from, Commits: ends.commits}

	out, err := revisionCommand(ctx, ends.root, sliceDiffArgs(ends, s.Paths, "--raw", "--numstat", "-z")...)
	if err != nil {
		return m, err
	}
	files := parseRawNumstat(out)
	m.FilesTouched = len(files)
	for _, file := range files {
		m.Insertions += file.Insertions
		m.Deletions += file.Deletions
	}

	if ends.to == "" {
		porcelain, err := revisionCommand(ctx, ends.root, appendPaths([]string{"--literal-pathspecs", "--no-optional-locks",
			"status", "--porcelain=v1", "-z", "--untracked-files=all"}, s.Paths)...)
		if err != nil {
			return m, err
		}
		dirty, untracked := parsePorcelain(porcelain)
		m.DirtyFiles, m.Untracked = dirty, len(untracked)
		for _, path := range untracked {
			files = append(files, SliceFile{Path: path, Status: "?"})
		}
		sum := sha256.Sum256([]byte(porcelain + "\x00" + out))
		m.DirtyFingerprint = hex.EncodeToString(sum[:])
	}

	if maxFiles > 0 && len(files) > maxFiles {
		files, m.FilesTruncated = files[:maxFiles], true
	}
	m.Files = files
	return m, nil
}

// SliceDiff returns s as a unified patch. A nonempty path narrows it to that
// literal path; otherwise s.Paths applies.
func SliceDiff(ctx context.Context, s Slice, path string) (string, error) {
	ends, err := resolveSlice(ctx, s)
	if err != nil {
		return "", err
	}
	paths := s.Paths
	if path != "" {
		paths = []string{path}
	}
	args := append([]string{"-c", "diff.mnemonicPrefix=false", "-c", "diff.noprefix=false"}, sliceDiffArgs(ends, paths, "--patch")...)
	return revisionCommand(ctx, ends.root, args...)
}

func sliceDiffArgs(ends sliceEnds, paths []string, format ...string) []string {
	args := []string{"--literal-pathspecs", "--no-optional-locks", "diff", "--no-color", "--no-ext-diff", "--no-textconv", "--find-renames"}
	args = append(args, format...)
	args = append(args, ends.from)
	if ends.to != "" {
		args = append(args, ends.to)
	}
	return appendPaths(args, paths)
}

func appendPaths(args, paths []string) []string {
	args = append(args, "--")
	return append(args, paths...)
}

func resolveSlice(ctx context.Context, s Slice) (sliceEnds, error) {
	var ends sliceEnds
	root, err := revisionCommand(ctx, s.Dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return ends, fmt.Errorf("git: %q is not in a repository: %w", s.Dir, err)
	}
	ends.root = strings.TrimSuffix(root, "\n")
	head := s.Head
	if head == "" {
		head = "HEAD"
	}

	switch s.Kind {
	case SliceCommit:
		if ends.head, err = resolveCommit(ctx, ends.root, head); err != nil {
			return ends, err
		}
		ends.to, ends.commits = ends.head, 1
		if ends.from, err = resolveCommit(ctx, ends.root, ends.head+"^"); errors.Is(err, ErrMissingRevision) {
			ends.from, err = emptyTree(ctx, ends.root)
		}
		return ends, err
	case SliceHere:
		ends.head, err = resolveCommit(ctx, ends.root, "HEAD")
		if errors.Is(err, ErrMissingRevision) {
			// A repository without commits measures everything staged.
			ends.from, err = emptyTree(ctx, ends.root)
			return ends, err
		}
		ends.from = ends.head
		return ends, err
	case SliceRange, SliceRangeHere:
		if s.Base == "" {
			return ends, fmt.Errorf("%w: %s slice has no base", ErrMissingRevision, s.Kind)
		}
		if s.Kind == SliceRangeHere {
			head = "HEAD"
		}
		if ends.base, err = resolveCommit(ctx, ends.root, s.Base); err != nil {
			return ends, err
		}
		if ends.head, err = resolveCommit(ctx, ends.root, head); err != nil {
			return ends, err
		}
		if s.Kind == SliceRange {
			ends.to = ends.head
		}
		ends.from = ends.base
		switch s.BaseMode {
		case "", BaseMergeBase:
			out, err := revisionCommand(ctx, ends.root, "merge-base", ends.base, ends.head)
			if err != nil {
				return ends, fmt.Errorf("git: %s and %s share no history: %w", s.Base, head, err)
			}
			ends.from = strings.TrimSpace(out)
		case BaseExact:
		default:
			return ends, fmt.Errorf("git: unknown base mode %q", s.BaseMode)
		}
		count, err := revisionCommand(ctx, ends.root, "rev-list", "--count", ends.base+".."+ends.head)
		if err != nil {
			return ends, err
		}
		ends.commits, err = strconv.Atoi(strings.TrimSpace(count))
		return ends, err
	default:
		return ends, fmt.Errorf("git: unknown slice kind %q", s.Kind)
	}
}

func resolveCommit(ctx context.Context, root, rev string) (string, error) {
	out, err := revisionCommand(ctx, root, "rev-parse", "--verify", "--quiet", "--end-of-options", rev+"^{commit}")
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("%w: %q", ErrMissingRevision, rev)
	}
	return strings.TrimSpace(out), nil
}

// emptyTree names the empty tree in the repository's hash format.
func emptyTree(ctx context.Context, root string) (string, error) {
	out, err := revisionCommand(ctx, root, "hash-object", "-t", "tree", "--stdin")
	return strings.TrimSpace(out), err
}

// parseRawNumstat reads "diff --raw --numstat -z": every raw record, then a
// numstat record per file in the same order.
func parseRawNumstat(out string) []SliceFile {
	tokens := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	var files []SliceFile
	i := 0
	for ; i < len(tokens) && strings.HasPrefix(tokens[i], ":"); i++ {
		fields := strings.Fields(tokens[i])
		if len(fields) < 5 || i+1 >= len(tokens) {
			break
		}
		file := SliceFile{Status: fields[4][:1]}
		i++
		file.Path = tokens[i]
		if (file.Status == "R" || file.Status == "C") && i+1 < len(tokens) {
			i++
			file.OrigPath, file.Path = file.Path, tokens[i]
		}
		files = append(files, file)
	}
	for n := 0; i < len(tokens) && n < len(files); n++ {
		ins, del, path := numstatFields(tokens[i])
		i++
		if path == "" {
			i += 2 // a rename's old and new paths follow
		}
		file := &files[n]
		file.Binary = ins == "-"
		file.Insertions, _ = strconv.Atoi(ins)
		file.Deletions, _ = strconv.Atoi(del)
	}
	return files
}

func numstatFields(token string) (ins, del, path string) {
	ins, rest, _ := strings.Cut(token, "\t")
	del, path, _ = strings.Cut(rest, "\t")
	return ins, del, path
}

// parsePorcelain counts "status --porcelain=v1 -z" rows and returns the
// untracked paths.
func parsePorcelain(out string) (rows int, untracked []string) {
	parts := strings.Split(out, "\x00")
	for i := 0; i < len(parts); i++ {
		part := parts[i]
		if len(part) < 4 {
			continue
		}
		rows++
		if part[:2] == "??" {
			untracked = append(untracked, part[3:])
		}
		if strings.ContainsAny(part[:1], "RC") {
			i++ // the original path
		}
	}
	return rows, untracked
}
