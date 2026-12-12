package mcpui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"ofam.dev/mtm-next/contextitems"
	"ofam.dev/mtm-next/data"
	"ofam.dev/ochazuke/core"
)

// Curated project context MCP tool names.
const (
	ToolContextOfficial    = "context.official"
	ToolContextProject     = "context.project"
	ToolContextAddOfficial = "context.add_official"
)

// ContextTools serves the context.* MCP tools over a store. Getenv reads the
// environment (nil falls back to os.Getenv). context.extract reads the
// rules of ConfigDir (or Rules when set), the clipboard through Clipboard
// (nil: SystemClipboardText) and a record's captured text (a pane's screen)
// through CapturedText (nil: none).
type ContextTools struct {
	store        *data.Store
	Getenv       func(string) string
	ConfigDir    string
	Rules        *contextitems.Ruleset
	Clipboard    func() (string, error)
	CapturedText func(context.Context, core.Ref) (string, bool)
}

// NewContextTools returns the project context tools over store.
func NewContextTools(store *data.Store) *ContextTools { return &ContextTools{store: store} }

func (c *ContextTools) env(name string) string {
	if c != nil && c.Getenv != nil {
		return c.Getenv(name)
	}
	return os.Getenv(name)
}

// --- arguments and results ----------------------------------------------------

// ContextOfficialArgs are the arguments of context.official.
type ContextOfficialArgs struct {
	ID       string  `json:"id"`
	Official *bool   `json:"official,omitempty"`
	Pinned   *bool   `json:"pinned,omitempty"`
	Notes    *string `json:"notes,omitempty"`
	By       string  `json:"by,omitempty"`
}

// ContextOfficialResult is what context.official returns.
type ContextOfficialResult struct {
	Context *data.Record `json:"context"`
}

// ContextProjectArgs are the arguments of context.project.
type ContextProjectArgs struct {
	Project         string `json:"project,omitempty"`
	Pane            string `json:"pane,omitempty"`
	IncludeAll      bool   `json:"includeAll,omitempty"`
	IncludeMarkdown *bool  `json:"includeMarkdown,omitempty"`
}

// ContextProjectResult is what context.project returns.
type ContextProjectResult struct {
	ProjectID string                 `json:"projectId"`
	Official  []data.Record          `json:"official"`
	All       []data.Record          `json:"all,omitempty"`
	Worktrees []data.ProjectWorktree `json:"worktrees"`
	Markdown  string                 `json:"markdown,omitempty"`
}

// ContextAddOfficialArgs are the arguments of context.add_official.
type ContextAddOfficialArgs struct {
	Project     string `json:"project,omitempty"`
	Pane        string `json:"pane,omitempty"`
	Value       string `json:"value"`
	Title       string `json:"title,omitempty"`
	ContextKind string `json:"contextKind,omitempty"`
	Language    string `json:"language,omitempty"`
	Notes       string `json:"notes,omitempty"`
	Pinned      *bool  `json:"pinned,omitempty"`
	By          string `json:"by,omitempty"`
}

// ContextAddOfficialResult is what context.add_official returns.
type ContextAddOfficialResult struct {
	ProjectID    string       `json:"projectId"`
	Context      *data.Record `json:"context"`
	Deduplicated bool         `json:"deduplicated,omitempty"`
}

// ToolSpecs returns the context.* tool schemas from tools.json.
func (c *ContextTools) ToolSpecs() []ToolSpec {
	var st *data.Store
	if c != nil {
		st = c.store
	}
	return toolSpecsForGroup("context", st)
}

func (c *ContextTools) resolveProjectID(explicitProject, explicitPane string) (string, error) {
	if p := strings.TrimSpace(explicitProject); p != "" {
		return c.store.RootProjectID(p), nil
	}
	if envTask := strings.TrimSpace(c.env(EnvTaskID)); envTask != "" {
		return c.store.RootProjectID(envTask), nil
	}
	paneID := strings.TrimSpace(explicitPane)
	if paneID == "" {
		paneID = strings.TrimSpace(c.env(EnvPaneID))
	}
	if paneID != "" {
		if pane, err := c.store.Get(paneRef(paneID)); err == nil && pane != nil {
			if tRef, ok := pane.RefField("task"); ok && tRef.Kind == data.KindTask && strings.TrimSpace(tRef.ID) != "" {
				return c.store.RootProjectID(tRef.ID), nil
			}
		}
	}
	return "", fmt.Errorf("project is required (or set %s / %s)", EnvTaskID, EnvPaneID)
}

// Official implements context.official.
func (c *ContextTools) Official(actor core.Actor, args ContextOfficialArgs) (*ContextOfficialResult, error) {
	if c == nil || c.store == nil {
		return nil, errors.New("store is nil")
	}
	id := strings.TrimSpace(args.ID)
	if id == "" {
		return nil, errors.New("id is required")
	}
	official := true
	if args.Official != nil {
		official = *args.Official
	}
	rec, err := c.store.SetContextOfficial(core.Ref{Kind: data.KindContext, ID: id}, official, args.Pinned, args.Notes, actor)
	if err != nil {
		return nil, err
	}
	return &ContextOfficialResult{Context: &rec}, nil
}

// Project implements context.project.
func (c *ContextTools) Project(args ContextProjectArgs) (*ContextProjectResult, error) {
	if c == nil || c.store == nil {
		return nil, errors.New("store is nil")
	}
	projectID, err := c.resolveProjectID(args.Project, args.Pane)
	if err != nil {
		return nil, err
	}
	official, err := c.store.OfficialProjectContext(projectID)
	if err != nil {
		return nil, err
	}
	if official == nil {
		official = []data.Record{}
	}
	worktrees, err := c.store.ProjectWorktrees(projectID)
	if err != nil {
		return nil, err
	}
	if worktrees == nil {
		worktrees = []data.ProjectWorktree{}
	}
	res := &ContextProjectResult{
		ProjectID: projectID,
		Official:  official,
		Worktrees: worktrees,
	}
	if args.IncludeAll {
		all, err := c.store.ProjectContextAll(projectID)
		if err != nil {
			return nil, err
		}
		if all == nil {
			all = []data.Record{}
		}
		res.All = all
	}
	includeMD := true
	if args.IncludeMarkdown != nil {
		includeMD = *args.IncludeMarkdown
	}
	if includeMD {
		res.Markdown = data.FormatProjectContextMarkdown(official)
	}
	return res, nil
}

// AddOfficial implements context.add_official.
func (c *ContextTools) AddOfficial(actor core.Actor, args ContextAddOfficialArgs) (*ContextAddOfficialResult, error) {
	if c == nil || c.store == nil {
		return nil, errors.New("store is nil")
	}
	projectID, err := c.resolveProjectID(args.Project, args.Pane)
	if err != nil {
		return nil, err
	}
	pinned := true
	if args.Pinned != nil {
		pinned = *args.Pinned
	}
	rec, deduped, err := c.store.AddOfficialProjectContext(data.OfficialContextInput{
		ProjectID:   projectID,
		Title:       args.Title,
		Value:       args.Value,
		ContextKind: args.ContextKind,
		Language:    args.Language,
		Notes:       args.Notes,
		Pinned:      pinned,
	}, actor)
	if err != nil {
		return nil, err
	}
	return &ContextAddOfficialResult{
		ProjectID:    projectID,
		Context:      &rec,
		Deduplicated: deduped,
	}, nil
}
