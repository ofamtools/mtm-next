package mcpui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"

	"ofam.dev/mtm-next/data"
	agentcfg "ofam.dev/mtm-next/internal/config"
	"ofam.dev/ochazuke/core"
)

const (
	ToolRefinerRun          = "refiner.run"
	ToolRefinerPropose      = "refiner.propose"
	ToolRefinerApprove      = "refiner.approve"
	ToolRefinerApproveQueue = "refiner.approve_queue"
	ToolRefinerLeaveRaw     = "refiner.leave_raw"
	ToolRefinerDeny         = "refiner.deny"
)

type refinerTaskArgs struct {
	Sources []string `json:"sources"`
	Items   []string `json:"items"`
	Project string   `json:"project"`
	Queue   string   `json:"queue"`
}

type refinerActionArgs struct {
	refinerTaskArgs
	Op string `json:"op,omitempty"`
}

type RefinerRunResult struct {
	Pane     PaneSpawnResult `json:"pane"`
	Count    int             `json:"count"`
	Warnings []string        `json:"warnings,omitempty"`
}

func (b *Toolbox) refinerConfig(getenv func(string) string) (string, agentcfg.RefinerSettings, error) {
	dir := b.configDir(getenv)
	settings, err := agentcfg.LoadRefinerSettings(dir)
	if err != nil {
		return "", settings, fmt.Errorf("refiner settings: %w", err)
	}
	return dir, settings, nil
}

func (b *Toolbox) callRefinerPropose(actor core.Actor, req data.RefineProposalRequest, getenv func(string) string) (any, error) {
	dir, settings, err := b.refinerConfig(getenv)
	if err != nil {
		return nil, err
	}
	lineage, err := agentcfg.LoadLineageSettings(dir)
	if err != nil {
		return nil, fmt.Errorf("lineage settings: %w", err)
	}
	pane := cmp.Or(strings.TrimSpace(req.Pane), getenv(EnvPaneID))
	return data.ProposeRefinementWith(b.Data.store, req.Input(), settings.AutoAccept, actor, lineage.Options(settings.FoldOriginals, pane))
}

func (b *Toolbox) callRefinerRun(ctx context.Context, actor core.Actor, args refinerTaskArgs, getenv func(string) string) (RefinerRunResult, error) {
	dir, settings, err := b.refinerConfig(getenv)
	if err != nil {
		return RefinerRunResult{}, err
	}
	store := b.Data.store
	project := strings.TrimSpace(args.Project)
	if project == "" {
		for _, id := range append(args.Sources, getenv(EnvTaskID)) {
			if id = strings.TrimSpace(id); id != "" {
				project = store.RootTaskID(id)
				break
			}
		}
	}
	return b.runRefiner(ctx, actor, dir, project, refinerTaskRefs(args.Sources), settings)
}

func (b *Toolbox) callRefinerAction(actor core.Actor, args refinerActionArgs, getenv func(string) string) (any, error) {
	_, settings, err := b.refinerConfig(getenv)
	if err != nil {
		return nil, err
	}
	store := b.Data.store
	switch args.Op {
	case "approve":
		return store.RefinerApprove(refinerTaskRefs(args.Items), settings.FoldOriginals, actor)
	case "approve_queue":
		return store.RefinerApproveQueue(refinerTaskRefs(args.Items), args.Queue, settings.FoldOriginals, actor)
	case "leave_raw":
		return store.RefinerLeaveRawItems(refinerTaskRefs(args.Sources), actor)
	case "deny":
		return store.RefinerDeny(refinerTaskRefs(args.Items), actor)
	default:
		return nil, fmt.Errorf("unknown refiner op %q", args.Op)
	}
}

func refinerTaskRefs(ids []string) []core.Ref {
	refs := make([]core.Ref, 0, len(ids))
	for _, id := range ids {
		refs = append(refs, core.Ref{Kind: data.KindTask, ID: strings.TrimSpace(id)})
	}
	return refs
}

func (b *Toolbox) runRefiner(ctx context.Context, actor core.Actor, dir, project string, refs []core.Ref, settings agentcfg.RefinerSettings) (RefinerRunResult, error) {
	if b.Panes == nil || b.Panes.Runtime == nil {
		return RefinerRunResult{}, errors.New("refiner: live daemon runtime not available")
	}
	body, count, err := b.Data.store.RefinerHandoff(project, refs)
	if err != nil {
		return RefinerRunResult{}, err
	}
	catalog, err := agentcfg.LoadAgentCatalogs(dir)
	if err != nil {
		return RefinerRunResult{}, err
	}
	dispatch, err := catalog.ComposeSelected(settings.PromptSegment, nil, body, agentcfg.PromptSelection{ProfileID: settings.AgentProfile})
	if err != nil {
		return RefinerRunResult{}, err
	}
	dispatch, err = agentcfg.CompleteRefinerDispatch(dispatch, settings.AgentProfile)
	if err != nil {
		return RefinerRunResult{}, err
	}
	warnings := dispatch.Warnings
	if model := strings.TrimSpace(dispatch.Profile.Model); model != "" {
		warnings = append(warnings, fmt.Sprintf("launching without model %s: pane.spawn does not select a model", model))
	}
	panes := *b.Panes
	panes.ConfigDir = cmp.Or(panes.ConfigDir, dir)
	pane, err := panes.Spawn(ctx, actor, PaneSpawnArgs{
		Title: "Refiner", Project: project, Harness: dispatch.Profile.Harness, Prompt: dispatch.Prompt,
	})
	return RefinerRunResult{Pane: pane, Count: count, Warnings: warnings}, err
}
