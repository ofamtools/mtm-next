package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"ofam.dev/mtm-next/contextitems"
	"ofam.dev/mtm-next/data"
	agentcfg "ofam.dev/mtm-next/internal/config"
	"ofam.dev/mtm-next/panehost"
	"ofam.dev/mtm-next/panesearch"
	"ofam.dev/mtm-next/subsystems"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/core"
)

// hostPaneOpsBridge implements subsystems.PaneOpsBridge using panesearch and
// panehost.HandoffRefresher.
type hostPaneOpsBridge struct {
	store    *data.Store
	liveData func() panehost.PaneSearchLiveSnapshot
	handoffs panehost.HandoffRefresher
	cache    *panesearch.Cache
}

func newHostPaneOpsBridge(store *data.Store, liveData func() panehost.PaneSearchLiveSnapshot, handoffs panehost.HandoffRefresher) *hostPaneOpsBridge {
	return &hostPaneOpsBridge{
		store:    store,
		liveData: liveData,
		handoffs: handoffs,
		cache:    panesearch.NewCache(),
	}
}

func (b *hostPaneOpsBridge) SearchPanes(_ context.Context, req subsystems.PaneSearchRequest) (subsystems.PaneSearchResult, error) {
	if b == nil || b.store == nil {
		return subsystems.PaneSearchResult{}, errors.New("pane.search: store is nil")
	}
	src, ok := panesearch.NormalizeSource(req.Source)
	if !ok {
		return subsystems.PaneSearchResult{}, fmt.Errorf("invalid source %q (want all, scrollback, chat, or records)", req.Source)
	}
	mode, ok := panesearch.NormalizeMode(req.Mode)
	if !ok {
		return subsystems.PaneSearchResult{}, fmt.Errorf("invalid mode %q (want substring, fuzzy, or regex)", req.Mode)
	}
	opts := panesearch.BuildOptions{
		IncludeArchived:    req.IncludeArchived,
		IncludeTranscripts: req.IncludeTranscripts,
		MaxLogBytes:        panesearch.DefaultMaxLogBytes,
		Cache:              b.cache,
	}
	if b.liveData != nil {
		live := b.liveData()
		opts.Frames = live.Frames
		opts.Turns = live.Turns
		opts.TranscriptPaths = live.TranscriptPaths
		opts.SessionIDs = live.SessionIDs
	}
	docs, err := panesearch.BuildDocuments(b.store, opts)
	if err != nil {
		return subsystems.PaneSearchResult{}, err
	}
	res := panesearch.Search(docs, req.Query, panesearch.SearchOptions{
		Source:      src,
		Mode:        mode,
		Limit:       max(0, req.Limit),
		MaxSnippets: 6,
	})
	matches := make([]subsystems.PaneSearchMatch, 0, len(res.Results))
	for _, r := range res.Results {
		snips := make([]subsystems.PaneSearchSnippet, 0, len(r.Snippets))
		for _, s := range r.Snippets {
			snips = append(snips, subsystems.PaneSearchSnippet{
				Badge:  s.Badge,
				Label:  s.Label,
				Line:   s.Line,
				Before: slices.Clone(s.Before),
				After:  slices.Clone(s.After),
				Score:  s.Score,
			})
		}
		matches = append(matches, subsystems.PaneSearchMatch{
			PaneID:         r.PaneID,
			Title:          r.Title,
			Project:        r.Project,
			TaskTitle:      r.TaskTitle,
			Harness:        r.Harness,
			Cwd:            r.Cwd,
			RunStatus:      r.RunStatus,
			Archived:       r.Archived,
			TranscriptPath: r.TranscriptPath,
			Score:          r.Score,
			MatchCount:     r.MatchCount,
			Badges:         slices.Clone(r.Badges),
			Snippets:       snips,
		})
	}
	return subsystems.PaneSearchResult{
		Query:     res.Query,
		Source:    string(res.Source),
		MatchMode: string(res.MatchMode),
		FilterErr: res.FilterErr,
		Total:     res.Total,
		Results:   matches,
	}, nil
}

func (b *hostPaneOpsBridge) RefreshHandoff(ctx context.Context, req subsystems.PaneHandoffRequest) (subsystems.PaneHandoffResult, error) {
	if b == nil || b.handoffs == nil {
		return subsystems.PaneHandoffResult{}, errors.New("pane.handoff.refresh: no handoff refresher configured")
	}
	actor := core.Actor{Kind: "agent", ID: cmp.Or(strings.TrimSpace(req.ActorID), "mcp")}
	mode := panehost.HandoffRefreshMode(cmp.Or(string(req.Mode), string(panehost.HandoffIfStale)))
	res, err := b.handoffs.Refresh(ctx, actor, req.PaneID, mode)
	if err != nil {
		return subsystems.PaneHandoffResult{}, err
	}
	out := subsystems.PaneHandoffResult{
		PaneID:     res.PaneID,
		Path:       res.Path,
		Refreshed:  res.Refreshed,
		Summarized: res.Summarized,
		Notice:     res.Notice,
	}
	if res.Document != nil {
		out.DocumentID = res.Document.ID
		out.Document = dataRecordMap(res.Document)
	}
	return out, nil
}

// hostAgentCatalogBridge implements subsystems.AgentCatalogBridge using
// internal/config agent profile and prompt segment catalogs.
type hostAgentCatalogBridge struct {
	configDir string
}

func newHostAgentCatalogBridge(configDir string) *hostAgentCatalogBridge {
	return &hostAgentCatalogBridge{configDir: configDir}
}

func (b *hostAgentCatalogBridge) loadCatalogs() (agentcfg.AgentCatalogs, string) {
	dir := strings.TrimSpace(b.configDir)
	if dir == "" {
		dir = strings.TrimSpace(os.Getenv("MTM_CONFIG_DIR"))
	}
	cats, err := agentcfg.LoadAgentCatalogs(dir)
	if err != nil {
		return cats, err.Error()
	}
	return cats, ""
}

func (b *hostAgentCatalogBridge) ListProfiles(_ context.Context, q subsystems.AgentProfilesQuery) (subsystems.AgentProfilesResult, error) {
	cats, warning := b.loadCatalogs()
	res := subsystems.AgentProfilesResult{
		Default:  cats.Profiles.Default,
		Roles:    slices.Clone(agentcfg.Roles),
		Levels:   slices.Clone(agentcfg.ReasoningLevels),
		Profiles: []subsystems.AgentProfileItem{},
		Warning:  warning,
	}
	if q.ID != "" {
		p, ok := cats.Profiles.Get(q.ID)
		if !ok {
			return res, fmt.Errorf("unknown agent profile %q", q.ID)
		}
		res.Profiles = []subsystems.AgentProfileItem{convertAgentProfile(p)}
		return res, nil
	}
	for _, p := range cats.Profiles.List(q.IncludeDisabled) {
		if q.Role == "" || p.Role == q.Role {
			res.Profiles = append(res.Profiles, convertAgentProfile(p))
		}
	}
	return res, nil
}

func (b *hostAgentCatalogBridge) ListSegments(_ context.Context, q subsystems.AgentSegmentsQuery) (subsystems.AgentSegmentsResult, error) {
	cats, warning := b.loadCatalogs()
	res := subsystems.AgentSegmentsResult{
		Default:  cats.Segments.Default,
		Segments: []subsystems.PromptSegmentItem{},
		Warning:  warning,
	}
	if q.ID != "" {
		s, ok := cats.Segments.Get(q.ID)
		if !ok {
			return res, fmt.Errorf("unknown prompt segment %q", q.ID)
		}
		res.Segments = []subsystems.PromptSegmentItem{convertPromptSegment(s)}
		return res, nil
	}
	for _, s := range cats.Segments.List(q.Kind) {
		res.Segments = append(res.Segments, convertPromptSegment(s))
	}
	return res, nil
}

func (b *hostAgentCatalogBridge) ComposeDispatch(_ context.Context, req subsystems.AgentComposeRequest) (subsystems.AgentComposedDispatch, error) {
	cats, warning := b.loadCatalogs()
	d, _ := cats.Compose(req.Segment, req.Tags, req.Prompt)
	warnings := slices.Clone(d.Warnings)
	if warning != "" {
		warnings = append(warnings, warning)
	}
	return subsystems.AgentComposedDispatch{
		SegmentID:     d.SegmentID,
		Tags:          slices.Clone(d.Tags),
		Profile:       convertAgentProfile(d.Profile),
		ProfileSource: d.ProfileSource,
		SystemPrompt:  d.SystemPrompt,
		Instructions:  d.Instructions,
		Prompt:        d.Prompt,
		BudgetHint:    d.BudgetHint,
		Warnings:      warnings,
	}, nil
}

func convertAgentProfile(p agentcfg.AgentProfile) subsystems.AgentProfileItem {
	return subsystems.AgentProfileItem{
		ID:             p.ID,
		Name:           p.Name,
		Role:           p.Role,
		Harness:        p.Harness,
		Provider:       p.Provider,
		Model:          p.Model,
		ReasoningLevel: p.ReasoningLevel,
		SystemPrompt:   p.SystemPrompt,
		PromptPrefix:   p.PromptPrefix,
		PromptSuffix:   p.PromptSuffix,
		Tags:           slices.Clone(p.Tags),
		DefaultCwd:     p.DefaultCwd,
		Notes:          p.Notes,
		Disabled:       p.Disabled,
		BuiltIn:        p.BuiltIn,
	}
}

func convertPromptSegment(s agentcfg.PromptSegment) subsystems.PromptSegmentItem {
	return subsystems.PromptSegmentItem{
		ID:             s.ID,
		Name:           s.Name,
		Kind:           s.Kind,
		Goal:           s.Goal,
		ProfileID:      s.ProfileID,
		Harness:        s.Harness,
		Model:          s.Model,
		ReasoningLevel: s.ReasoningLevel,
		Instructions:   s.Instructions,
		PromptTemplate: s.PromptTemplate,
		BudgetHint:     s.BudgetHint,
		Tags:           slices.Clone(s.Tags),
		Disabled:       s.Disabled,
		BuiltIn:        s.BuiltIn,
	}
}

// hostContextBridge implements subsystems.ContextBridge using contextitems.
type hostContextBridge struct {
	store        *data.Store
	configDir    string
	capturedText func(context.Context, core.Ref) (string, bool)
}

func newHostContextBridge(store *data.Store, configDir string, ctrl subsystems.PaneControl) *hostContextBridge {
	var captured func(context.Context, core.Ref) (string, bool)
	if ctrl != nil {
		captured = func(ctx context.Context, ref core.Ref) (string, bool) {
			if ref.Kind != data.KindPane {
				return "", false
			}
			snap, err := ctrl.SnapshotPane(ctx, ref.ID, 0)
			if err != nil || !snap.Found {
				return "", false
			}
			return strings.Join(snap.Lines, "\n"), true
		}
	}
	return &hostContextBridge{store: store, configDir: configDir, capturedText: captured}
}

func (b *hostContextBridge) ExtractContext(ctx context.Context, req subsystems.ContextExtractRequest) (subsystems.ContextExtractResult, error) {
	if b == nil || b.store == nil {
		return subsystems.ContextExtractResult{}, errors.New("context.extract: store is nil")
	}
	dir := strings.TrimSpace(b.configDir)
	if dir == "" {
		dir = strings.TrimSpace(os.Getenv("MTM_CONFIG_DIR"))
	}
	actor := core.Actor{Kind: "agent", ID: cmp.Or(strings.TrimSpace(req.ActorID), "mcp")}
	svc := contextitems.NewExtractService(b.store, contextitems.ExtractServiceOptions{
		ConfigDir:    dir,
		CapturedText: b.capturedText,
	})
	if req.ContentAdapter {
		request := contextitems.AdapterRequest{Target: req.Target, Pane: req.Pane, Task: req.Task, Project: req.Project, Depth: req.Depth, DryRun: req.DryRun, ForceHydrate: req.ForceHydrate, SelectedKeys: req.SelectedKeys, TagContext: req.TagContext}
		if req.Preview != nil {
			raw, err := json.Marshal(req.Preview)
			if err != nil {
				return subsystems.ContextExtractResult{}, err
			}
			if err = json.Unmarshal(raw, &request.Preview); err != nil {
				return subsystems.ContextExtractResult{}, err
			}
		}
		preview, err := svc.ExtractRecord(ctx, actor, request)
		if err != nil {
			return subsystems.ContextExtractResult{}, err
		}
		raw, err := json.Marshal(preview)
		if err != nil {
			return subsystems.ContextExtractResult{}, err
		}
		var output values.Map
		if err = json.Unmarshal(raw, &output); err != nil {
			return subsystems.ContextExtractResult{}, err
		}
		return subsystems.ContextExtractResult{Target: req.Target, TargetKind: "record", DryRun: req.DryRun, Adapter: output, Task: req.Task, Pane: req.Pane}, nil
	}
	res, err := svc.Extract(ctx, actor, contextitems.ExtractRequest{
		Target: req.Target,
		Pane:   req.Pane,
		Task:   req.Task,
		DryRun: req.DryRun,
	})
	if err != nil {
		return subsystems.ContextExtractResult{}, err
	}
	items := make([]subsystems.ContextExtractedItem, 0, len(res.Items))
	for _, it := range res.Items {
		item := subsystems.ContextExtractedItem{
			Kind:    it.Kind,
			Value:   it.Value,
			Rule:    it.Rule,
			Line:    it.Line,
			Col:     it.Col,
			Created: it.Created,
		}
		if it.Context != nil {
			item.Context = dataRecordMap(it.Context)
		}
		items = append(items, item)
	}
	out := subsystems.ContextExtractResult{
		Target:     res.Target,
		TargetKind: res.TargetKind,
		Task:       res.Task,
		Pane:       res.Pane,
		DryRun:     res.DryRun,
		Items:      items,
		Found:      res.Found,
		Created:    res.Created,
		Related:    res.Related,
		Notes:      slices.Clone(res.Notes),
	}
	if res.Source != nil {
		ref := values.Ref{Kind: res.Source.Kind, ID: res.Source.ID}
		out.Source = &ref
	}
	return out, nil
}

func dataRecordMap(rec *data.Record) values.Map {
	if rec == nil {
		return nil
	}
	raw, err := json.Marshal(rec)
	if err != nil {
		return values.Map{"id": rec.ID, "kind": rec.Kind}
	}
	var out values.Map
	if err := json.Unmarshal(raw, &out); err != nil {
		return values.Map{"id": rec.ID, "kind": rec.Kind}
	}
	return out
}
