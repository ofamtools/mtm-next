package git

import (
	"context"
	"fmt"
	"os/exec"
	"path"
	"strconv"
	"strings"
)

type RevisionFiles struct {
	Before, After map[string][]byte
}

type RevisionLog struct {
	PreviousTag string
	Count       int
	Files       RevisionFiles
	Commits     []LogEntry
	Fixes       []LogEntry
}

type LogEntry struct {
	ShortSHA, SHA, Date, Author, Subject string
}

// CompareRevisions reads a commit range without consulting the working tree.
// An empty from revision requests the previous release tag.
func CompareRevisions(ctx context.Context, dir, from, to string, paths []string) (RevisionLog, error) {
	var result RevisionLog
	root, err := revisionCommand(ctx, dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return result, err
	}
	root = strings.TrimSuffix(root, "\n")
	resolve := func(rev string) (string, error) {
		out, err := revisionCommand(ctx, root, "rev-parse", "--verify", "--end-of-options", rev+"^{commit}")
		return strings.TrimSpace(out), err
	}
	to, err = resolve(to)
	if err != nil {
		return result, err
	}
	if from == "" {
		tag, err := revisionCommand(ctx, root, "describe", "--tags", "--abbrev=0", "--match", "v[0-9]*", to+"^")
		if err != nil {
			return result, err
		}
		result.PreviousTag = strings.TrimSpace(tag)
		from = result.PreviousTag
	}
	from, err = resolve(from)
	if err != nil {
		return result, err
	}
	revs := from + ".." + to
	count, err := revisionCommand(ctx, root, "rev-list", "--count", revs)
	if err != nil {
		return result, err
	}
	result.Count, err = strconv.Atoi(strings.TrimSpace(count))
	if err != nil {
		return result, err
	}

	const format = "--format=%h%x09%H%x09%cs%x09%an%x09%s"
	result.Commits, err = revisionLog(ctx, root, format, "--max-count=100", revs)
	if err != nil {
		return result, err
	}
	if result.Count <= len(result.Commits) {
		for _, commit := range result.Commits {
			if strings.HasPrefix(commit.Subject, "fix:") {
				result.Fixes = append(result.Fixes, commit)
			}
		}
	} else {
		result.Fixes, err = revisionLog(ctx, root, format, "--grep=^fix:", revs)
		if err != nil {
			return result, err
		}
		// Git's grep can also match a body line.
		fixes := result.Fixes[:0]
		for _, commit := range result.Fixes {
			if strings.HasPrefix(commit.Subject, "fix:") {
				fixes = append(fixes, commit)
			}
		}
		result.Fixes = fixes
	}

	args := []string{"--literal-pathspecs", "diff", "--no-ext-diff", "--no-renames", "--name-status", "-z", from, to, "--"}
	out, err := revisionCommand(ctx, root, append(args, paths...)...)
	if err != nil {
		return result, err
	}
	result.Files = RevisionFiles{Before: map[string][]byte{}, After: map[string][]byte{}}
	pairs := strings.Split(strings.TrimSuffix(out, "\x00"), "\x00")
	for i := 0; i+1 < len(pairs); i += 2 {
		status, name := pairs[i], pairs[i+1]
		if path.Ext(name) != ".json" && name != "go.mod" {
			continue
		}
		if status != "A" {
			data, err := revisionCommand(ctx, root, "show", from+":"+name)
			if err != nil {
				return result, err
			}
			result.Files.Before[name] = []byte(data)
		}
		if status != "D" {
			data, err := revisionCommand(ctx, root, "show", to+":"+name)
			if err != nil {
				return result, err
			}
			result.Files.After[name] = []byte(data)
		}
	}
	return result, nil
}

func revisionLog(ctx context.Context, dir string, args ...string) ([]LogEntry, error) {
	out, err := revisionCommand(ctx, dir, append([]string{"log", "--no-notes", "--no-show-signature", "-z"}, args...)...)
	if err != nil {
		return nil, err
	}
	var rows []LogEntry
	for _, line := range strings.Split(out, "\x00") {
		if fields := strings.SplitN(line, "\t", 5); len(fields) == 5 {
			rows = append(rows, LogEntry{fields[0], fields[1], fields[2], fields[3], fields[4]})
		}
	}
	return rows, nil
}

func revisionCommand(ctx context.Context, dir string, args ...string) (string, error) {
	if dir == "" {
		return "", fmt.Errorf("git: missing repository directory")
	}
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.Output()
	return string(out), err
}
