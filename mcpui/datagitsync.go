package mcpui

import (
	"context"

	"ofam.dev/mtm-next/data"
	"ofam.dev/ochazuke/core"
)

// The git sync tools read repos' branches and pull requests into records.
const (
	ToolBranchSync   = "branch.sync"
	ToolPRSync       = "pr.sync"
	ToolBranchDedupe = "branch.dedupe"
)

// GitSyncArgs are the arguments of branch.sync and pr.sync.
type GitSyncArgs struct {
	Repos  []string `json:"repos,omitempty"`
	DryRun bool     `json:"dryRun,omitempty"`
	Limit  int      `json:"limit,omitempty"`
	By     string   `json:"by,omitempty"`
}

type gitSyncOpArgs struct {
	GitSyncArgs
	Mode string `json:"mode,omitempty"`
}

// GitSync runs branch.sync, pr.sync, or branch.dedupe (data.Store.SyncBranches, SyncPRs, DedupeBranches).
func (d *DataTools) GitSync(ctx context.Context, actor core.Actor, tool string, args GitSyncArgs) (map[string]any, error) {
	opts := data.GitSyncOptions{Repos: args.Repos, DryRun: args.DryRun, Limit: args.Limit, Run: d.Run}
	if tool == ToolBranchDedupe {
		res, err := d.store.DedupeBranches(ctx, opts, actor)
		if err != nil {
			return nil, err
		}
		return map[string]any{"result": res}, nil
	}
	sync := d.store.SyncBranches
	if tool == ToolPRSync {
		sync = d.store.SyncPRs
	}
	res, err := sync(ctx, opts, actor)
	if err != nil {
		return nil, err
	}
	return map[string]any{"result": res}, nil
}
