package subsystems

import (
	"context"

	"ofam.dev/mtm-next/subsystems/values"
)

// PaneHandoffMode controls when RefreshHandoff invokes a summarizer.
type PaneHandoffMode string

const (
	PaneHandoffIfStale PaneHandoffMode = "if-stale"
	PaneHandoffEnsure  PaneHandoffMode = "ensure"
	PaneHandoffAuto    PaneHandoffMode = "auto"
)

// Pure domain wire types shared between subsystems and daemon/config host bridges.
type (
	PaneSearchRequest struct {
		Query              string `json:"query"`
		Source             string `json:"source,omitempty"`
		Mode               string `json:"mode,omitempty"`
		IncludeArchived    bool   `json:"includeArchived,omitempty"`
		IncludeTranscripts bool   `json:"includeTranscripts"`
		Limit              int    `json:"limit,omitempty"`
	}
	PaneSearchSnippet struct {
		Badge  string   `json:"badge"`
		Label  string   `json:"label,omitempty"`
		Line   string   `json:"line"`
		Before []string `json:"before,omitempty"`
		After  []string `json:"after,omitempty"`
		Score  int      `json:"score"`
	}
	PaneSearchMatch struct {
		PaneID         string              `json:"paneId"`
		Title          string              `json:"title"`
		Project        string              `json:"project,omitempty"`
		TaskTitle      string              `json:"taskTitle,omitempty"`
		Harness        string              `json:"harness,omitempty"`
		Cwd            string              `json:"cwd,omitempty"`
		RunStatus      string              `json:"runStatus,omitempty"`
		Archived       bool                `json:"archived,omitempty"`
		TranscriptPath string              `json:"transcriptPath,omitempty"`
		Score          int                 `json:"score"`
		MatchCount     int                 `json:"matchCount"`
		Badges         []string            `json:"badges,omitempty"`
		Snippets       []PaneSearchSnippet `json:"snippets,omitempty"`
	}
	PaneSearchResult struct {
		Query     string            `json:"query"`
		Source    string            `json:"source"`
		MatchMode string            `json:"matchMode"`
		FilterErr string            `json:"filterErr,omitempty"`
		Total     int               `json:"total"`
		Results   []PaneSearchMatch `json:"results"`
	}
	PaneHandoffRequest struct {
		PaneID  string          `json:"pane"`
		ActorID string          `json:"by,omitempty"`
		Mode    PaneHandoffMode `json:"mode,omitempty"`
	}
	PaneHandoffResult struct {
		PaneID     string     `json:"paneId"`
		Document   values.Map `json:"document,omitempty"`
		DocumentID string     `json:"-"`
		Path       string     `json:"path,omitempty"`
		Refreshed  bool       `json:"refreshed"`
		Summarized bool       `json:"summarized"`
		Notice     string     `json:"notice,omitempty"`
	}
	AgentProfileItem struct {
		ID             string   `json:"id"`
		Name           string   `json:"name,omitempty"`
		Role           string   `json:"role,omitempty"`
		Harness        string   `json:"harness,omitempty"`
		Provider       string   `json:"provider,omitempty"`
		Model          string   `json:"model,omitempty"`
		ReasoningLevel string   `json:"reasoningLevel,omitempty"`
		SystemPrompt   string   `json:"systemPrompt,omitempty"`
		PromptPrefix   string   `json:"promptPrefix,omitempty"`
		PromptSuffix   string   `json:"promptSuffix,omitempty"`
		Tags           []string `json:"tags,omitempty"`
		DefaultCwd     string   `json:"defaultCwd,omitempty"`
		Notes          string   `json:"notes,omitempty"`
		Disabled       bool     `json:"disabled,omitempty"`
		BuiltIn        bool     `json:"builtIn,omitempty"`
	}
	PromptSegmentItem struct {
		ID             string   `json:"id"`
		Name           string   `json:"name,omitempty"`
		Kind           string   `json:"kind,omitempty"`
		Goal           string   `json:"goal,omitempty"`
		ProfileID      string   `json:"profileId,omitempty"`
		Harness        string   `json:"harness,omitempty"`
		Model          string   `json:"model,omitempty"`
		ReasoningLevel string   `json:"reasoningLevel,omitempty"`
		Instructions   string   `json:"instructions,omitempty"`
		PromptTemplate string   `json:"promptTemplate,omitempty"`
		BudgetHint     string   `json:"budgetHint,omitempty"`
		Tags           []string `json:"tags,omitempty"`
		Disabled       bool     `json:"disabled,omitempty"`
		BuiltIn        bool     `json:"builtIn,omitempty"`
	}
	AgentProfilesQuery struct {
		ID              string `json:"id,omitempty"`
		Role            string `json:"role,omitempty"`
		IncludeDisabled bool   `json:"includeDisabled,omitempty"`
	}
	AgentProfilesResult struct {
		Default  string             `json:"default,omitempty"`
		Roles    []string           `json:"roles"`
		Levels   []string           `json:"reasoningLevels"`
		Profiles []AgentProfileItem `json:"profiles"`
		Warning  string             `json:"warning,omitempty"`
	}
	AgentSegmentsQuery struct {
		ID   string `json:"id,omitempty"`
		Kind string `json:"kind,omitempty"`
	}
	AgentSegmentsResult struct {
		Default  string              `json:"default,omitempty"`
		Segments []PromptSegmentItem `json:"segments"`
		Warning  string              `json:"warning,omitempty"`
	}
	AgentComposeRequest struct {
		Segment string   `json:"segment,omitempty"`
		Tags    []string `json:"tags,omitempty"`
		Prompt  string   `json:"prompt,omitempty"`
	}
	AgentComposedDispatch struct {
		SegmentID     string           `json:"segmentId"`
		Tags          []string         `json:"tags,omitempty"`
		Profile       AgentProfileItem `json:"profile"`
		ProfileSource string           `json:"profileSource,omitempty"`
		SystemPrompt  string           `json:"systemPrompt,omitempty"`
		Instructions  string           `json:"instructions,omitempty"`
		Prompt        string           `json:"prompt"`
		BudgetHint    string           `json:"budgetHint,omitempty"`
		Warnings      []string         `json:"warnings,omitempty"`
	}
	ContextExtractRequest struct {
		ContentAdapter bool       `json:"contentAdapter,omitempty"`
		Project        string     `json:"project,omitempty"`
		Depth          int        `json:"depth,omitempty"`
		ForceHydrate   bool       `json:"forceHydrate,omitempty"`
		TagContext     bool       `json:"tagContext,omitempty"`
		SelectedKeys   []string   `json:"selectedKeys"`
		Preview        values.Map `json:"preview,omitempty"`
		Target         string     `json:"target"`
		Pane           string     `json:"pane,omitempty"`
		Task           string     `json:"task,omitempty"`
		DryRun         bool       `json:"dryRun,omitempty"`
		ActorID        string     `json:"by,omitempty"`
	}
	ContextExtractedItem struct {
		Kind    string     `json:"kind"`
		Value   string     `json:"value"`
		Rule    string     `json:"rule,omitempty"`
		Line    int        `json:"line,omitempty"`
		Col     int        `json:"col,omitempty"`
		Context values.Map `json:"context,omitempty"`
		Created bool       `json:"created,omitempty"`
	}
	ContextExtractResult struct {
		Adapter    values.Map             `json:"adapter,omitempty"`
		Target     string                 `json:"target"`
		TargetKind string                 `json:"targetKind"`
		Source     *values.Ref            `json:"source,omitempty"`
		Task       string                 `json:"task,omitempty"`
		Pane       string                 `json:"pane,omitempty"`
		DryRun     bool                   `json:"dryRun,omitempty"`
		Items      []ContextExtractedItem `json:"items"`
		Found      int                    `json:"found"`
		Created    int                    `json:"created"`
		Related    int                    `json:"related"`
		Notes      []string               `json:"notes,omitempty"`
	}
)

// PaneOpsBridge supplies daemon-backed pane search and rolling handoff refresh.
type PaneOpsBridge interface {
	SearchPanes(ctx context.Context, req PaneSearchRequest) (PaneSearchResult, error)
	RefreshHandoff(ctx context.Context, req PaneHandoffRequest) (PaneHandoffResult, error)
}

// AgentCatalogBridge supplies merged agent profiles, prompt segments, and composition.
type AgentCatalogBridge interface {
	ListProfiles(ctx context.Context, query AgentProfilesQuery) (AgentProfilesResult, error)
	ListSegments(ctx context.Context, query AgentSegmentsQuery) (AgentSegmentsResult, error)
	ComposeDispatch(ctx context.Context, req AgentComposeRequest) (AgentComposedDispatch, error)
}

// ContextBridge supplies rule-based context extraction (contextitems).
type ContextBridge interface {
	ExtractContext(ctx context.Context, req ContextExtractRequest) (ContextExtractResult, error)
}

// WithPaneOpsBridge attaches daemon-backed pane search and handoff refresh.
// When WithPaneHost is also supplied, pass WithPaneHost first.
func WithPaneOpsBridge(bridge PaneOpsBridge) PrototypeOption {
	return func(opts *prototypeOptions) { ensureHostBridges(opts).paneOps = bridge }
}

// WithAgentCatalogBridge attaches config-backed agent profile and prompt segment catalogs.
// When WithPaneHost is also supplied, pass WithPaneHost first.
func WithAgentCatalogBridge(bridge AgentCatalogBridge) PrototypeOption {
	return func(opts *prototypeOptions) { ensureHostBridges(opts).agentCatalog = bridge }
}

// WithContextBridge attaches rule-based context extraction.
// When WithPaneHost is also supplied, pass WithPaneHost first.
func WithContextBridge(bridge ContextBridge) PrototypeOption {
	return func(opts *prototypeOptions) { ensureHostBridges(opts).contextBridge = bridge }
}

type mcpHostBridges struct {
	paneOps       PaneOpsBridge
	agentCatalog  AgentCatalogBridge
	contextBridge ContextBridge
}

type hostBridgeHolder interface{ mcpBridges() *mcpHostBridges }

type hostBridgeCarrier struct {
	inner   values.PaneLiveness
	bridges *mcpHostBridges
}

func (c *hostBridgeCarrier) mcpBridges() *mcpHostBridges { return c.bridges }
func (c *hostBridgeCarrier) PaneHostState(paneID string) values.PaneHostState {
	return values.PaneHostStateOf(c.inner, paneID)
}
func (c *hostBridgeCarrier) PaneLive(paneID string) (bool, bool) {
	return c.PaneHostState(paneID).Liveness()
}
func (c *hostBridgeCarrier) PaneProcessLive(pid int, command, harness string) bool {
	probe, ok := c.inner.(values.PaneProcessLiveness)
	return ok && probe.PaneProcessLive(pid, command, harness)
}

type closableHostBridgeCarrier struct {
	*hostBridgeCarrier
	closer interface{ Close(string) error }
}

func (c *closableHostBridgeCarrier) Close(paneID string) error { return c.closer.Close(paneID) }

func ensureHostBridges(opts *prototypeOptions) *mcpHostBridges {
	if holder, ok := opts.panes.(hostBridgeHolder); ok {
		return holder.mcpBridges()
	}
	bridges := &mcpHostBridges{}
	base := &hostBridgeCarrier{inner: opts.panes, bridges: bridges}
	if closer, ok := opts.panes.(interface{ Close(string) error }); ok {
		opts.panes = &closableHostBridgeCarrier{hostBridgeCarrier: base, closer: closer}
	} else {
		opts.panes = base
	}
	return bridges
}

func (p *Prototype) hostBridges() *mcpHostBridges {
	if lr, ok := p.reader.(paneLifecycleReader); ok && lr.peerReader != nil {
		if holder, ok := lr.peerReader.panes.(hostBridgeHolder); ok {
			return holder.mcpBridges()
		}
	}
	return nil
}

func (p *Prototype) paneOpsBridge() PaneOpsBridge {
	if b := p.hostBridges(); b != nil && b.paneOps != nil {
		return b.paneOps
	}
	b, _ := p.paneCtrl.(PaneOpsBridge)
	return b
}

func (p *Prototype) agentCatalogBridge() AgentCatalogBridge {
	if b := p.hostBridges(); b != nil && b.agentCatalog != nil {
		return b.agentCatalog
	}
	b, _ := p.paneCtrl.(AgentCatalogBridge)
	return b
}

func (p *Prototype) contextBridge() ContextBridge {
	if b := p.hostBridges(); b != nil && b.contextBridge != nil {
		return b.contextBridge
	}
	b, _ := p.paneCtrl.(ContextBridge)
	return b
}

func nonNilSlice[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
