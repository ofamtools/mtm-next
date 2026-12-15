package git

import (
	"context"
	"fmt"
	"strings"
)

// Worktree is one row of "git worktree list". Branch is empty when HEAD is
// detached. Missing is git's reason when the worktree's folder is gone.
type Worktree struct {
	Path, Head, Branch, Missing string
}

// Worktrees lists every worktree of dir's repository, in git's order.
func Worktrees(ctx context.Context, dir string) ([]Worktree, error) {
	out, err := revisionCommand(ctx, dir, "worktree", "list", "--porcelain", "-z")
	if err != nil {
		return nil, fmt.Errorf("git worktree list: %w", err)
	}
	return parseWorktrees(out), nil
}

// parseWorktrees reads NUL-terminated attributes. An empty attribute ends a
// row, and attributes this package does not use are ignored.
func parseWorktrees(out string) []Worktree {
	var rows []Worktree
	for _, attribute := range strings.Split(out, "\x00") {
		key, value, _ := strings.Cut(attribute, " ")
		if key == "worktree" {
			rows = append(rows, Worktree{Path: value})
			continue
		}
		if len(rows) == 0 {
			continue
		}
		row := &rows[len(rows)-1]
		switch key {
		case "HEAD":
			row.Head = value
		case "branch":
			row.Branch = strings.TrimPrefix(value, "refs/heads/")
		case "prunable":
			row.Missing = value
			if value == "" {
				row.Missing = "folder is missing"
			}
		}
	}
	return rows
}
