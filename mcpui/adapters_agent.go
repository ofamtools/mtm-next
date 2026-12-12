package mcpui

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"ofam.dev/mtm-next/contextitems"
	"ofam.dev/mtm-next/data"
	agentcfg "ofam.dev/mtm-next/internal/config"
	"ofam.dev/mtm-next/panehost"
	"ofam.dev/ochazuke/core"
)

const (
	ToolAgentSend             = "agent.send"
	ToolAgentInbox            = "agent.inbox"
	ToolAgentAck              = "agent.ack"
	ToolAgentReply            = "agent.reply"
	ToolClipboardPut          = "clipboard.put"
	ToolClipboardList         = "clipboard.list"
	ToolClipboardGet          = "clipboard.get"
	ToolAgentProfiles         = "agent.profiles"
	ToolAgentSegments         = "agent.segments"
	ToolAgentCompose          = "agent.compose"
	ToolContextOfficial       = "context.official"
	ToolContextProject        = "context.project"
	ToolContextAddOfficial    = "context.add_official"
	ToolContextExtract        = "context.extract"
	ContextRulesFile          = contextitems.RulesFile
	ExtractFromClipboard      = contextitems.FromClipboard
	ExtractFromRecord         = contextitems.FromRecord
	ExtractFromFile           = contextitems.FromFile
	ExtractFromText           = contextitems.FromText
	defaultClipboardListLimit = 50
)

type (
	MailNotice           = panehost.MailNotice
	MailNotifyRuntime    = panehost.MailNotifyRuntime
	ContextExtractResult = contextitems.ExtractResult
)

func LoadContextRules(dir string, reg *data.Registry) (*contextitems.Ruleset, error) {
	return contextitems.LoadRules(dir, reg)
}

// --- mailbox ------------------------------------------------------------------

type MailTools struct {
	store  *data.Store
	Panes  *PaneTools
	Getenv func(string) string
	Clock  func() time.Time
}

func NewMailTools(store *data.Store) *MailTools { return &MailTools{store: store} }

type (
	agentSendArgs struct {
		data.MessageInput
		By string `json:"by,omitempty"`
	}
	agentReplyArgs struct {
		ID string `json:"id"`
		data.MessageInput
		By string `json:"by,omitempty"`
	}
	agentInboxArgs struct {
		Pane   string `json:"pane,omitempty"`
		All    bool   `json:"all,omitempty"`
		Thread string `json:"thread,omitempty"`
		Limit  int    `json:"limit,omitempty"`
		Ack    bool   `json:"ack,omitempty"`
		By     string `json:"by,omitempty"`
	}
	agentAckArgs struct {
		ID  string   `json:"id,omitempty"`
		IDs []string `json:"ids,omitempty"`
		By  string   `json:"by,omitempty"`
	}
	AgentSendResult struct {
		Message     data.Record `json:"message"`
		Notified    bool        `json:"notified"`
		NotifyError string      `json:"notifyError,omitempty"`
	}
	AgentInboxResult struct {
		Pane     string        `json:"pane"`
		Messages []data.Record `json:"messages"`
		Acked    int           `json:"acked,omitempty"`
	}
	AgentAckResult struct {
		Acked []data.Record `json:"acked"`
	}
)

func (m *MailTools) now() time.Time {
	if m.Clock != nil {
		return m.Clock()
	}
	return time.Now()
}

func (m *MailTools) sendOrReply(ctx context.Context, actor core.Actor, replyID string, in data.MessageInput, by string) (AgentSendResult, error) {
	if m == nil || m.store == nil {
		return AgentSendResult{}, errors.New("mailbox: no store")
	}
	in.From = firstTrim(in.From, resolveEnv(ctx, m.Getenv, EnvPaneID))
	var rec *data.Record
	var err error
	if replyID == "" {
		rec, err = m.store.SendMessage(in, agentActor(actor, by))
	} else {
		rec, err = m.store.ReplyMessage(replyID, in, agentActor(actor, by))
	}
	if err != nil {
		return AgentSendResult{}, err
	}
	res := AgentSendResult{Message: *rec}
	var rt PaneRuntime
	if m.Panes != nil {
		rt = m.Panes.Runtime
	}
	if n, ok := rt.(MailNotifyRuntime); !ok {
		res.NotifyError = "no live daemon runtime; message recorded only"
	} else if nerr := n.NotifyMail(ctx, panehost.NoticeFromMessage(*rec)); nerr != nil {
		res.NotifyError = nerr.Error()
	} else {
		res.Notified = true
	}
	return res, nil
}

func (m *MailTools) Send(ctx context.Context, actor core.Actor, a agentSendArgs) (AgentSendResult, error) {
	return m.sendOrReply(ctx, actor, "", a.MessageInput, a.By)
}
func (m *MailTools) Reply(ctx context.Context, actor core.Actor, a agentReplyArgs) (AgentSendResult, error) {
	return m.sendOrReply(ctx, actor, a.ID, a.MessageInput, a.By)
}

func (m *MailTools) inboxCtx(ctx context.Context, actor core.Actor, args agentInboxArgs) (AgentInboxResult, error) {
	if m == nil || m.store == nil {
		return AgentInboxResult{}, errors.New("mailbox: no store")
	}
	pane := firstTrim(args.Pane, resolveEnv(ctx, m.Getenv, EnvPaneID))
	msgs, err := m.store.Inbox(data.InboxQuery{Pane: pane, IncludeAll: args.All, Thread: args.Thread, Limit: args.Limit})
	if err != nil {
		return AgentInboxResult{}, err
	}
	res := AgentInboxResult{Pane: pane, Messages: nonNil(msgs)}
	if !args.Ack {
		return res, nil
	}
	var ids []string
	for _, rec := range msgs {
		if rec.Text("readAt") == "" {
			ids = append(ids, rec.ID)
		}
	}
	acked, err := m.store.AckMessages(ids, m.now(), agentActor(actor, args.By))
	res.Acked = len(acked)
	return res, err
}

func (m *MailTools) Ack(actor core.Actor, args agentAckArgs) (AgentAckResult, error) {
	if m == nil || m.store == nil {
		return AgentAckResult{}, errors.New("mailbox: no store")
	}
	ids := args.IDs
	if id := strings.TrimSpace(args.ID); id != "" {
		ids = append([]string{id}, ids...)
	}
	if len(ids) == 0 {
		return AgentAckResult{}, errors.New("id or ids is required")
	}
	acked, err := m.store.AckMessages(ids, m.now(), agentActor(actor, args.By))
	return AgentAckResult{Acked: nonNil(acked)}, err
}

// --- clipboard ----------------------------------------------------------------

type ClipboardTools struct {
	store  *data.Store
	Getenv func(string) string
}

func NewClipboardTools(store *data.Store) *ClipboardTools { return &ClipboardTools{store: store} }

type (
	clipboardPutArgs struct {
		data.ClipInput
		By string `json:"by,omitempty"`
	}
	clipboardListArgs struct {
		Project    string `json:"project,omitempty"`
		AuthorKind string `json:"authorKind,omitempty"`
		ClipKind   string `json:"clipKind,omitempty"`
		Limit      int    `json:"limit,omitempty"`
	}
	clipboardGetArgs struct {
		ID string `json:"id"`
	}
	ClipboardClipResult struct {
		Clip data.Record `json:"clip"`
	}
	ClipboardListResult struct {
		Clips []data.Record `json:"clips"`
	}
)

func (c *ClipboardTools) putCtx(ctx context.Context, actor core.Actor, args clipboardPutArgs) (ClipboardClipResult, error) {
	if c == nil || c.store == nil {
		return ClipboardClipResult{}, errors.New("clipboard: no store")
	}
	in := args.ClipInput
	in.FromPane = firstTrim(in.FromPane, resolveEnv(ctx, c.Getenv, EnvPaneID))
	if strings.TrimSpace(in.Project) == "" {
		in.Project = firstTrim(resolveEnv(ctx, c.Getenv, EnvTaskID), contentPaneTask(lookupContentPane(c.store, in.FromPane), ""))
	}
	in.AuthorKind = cmp.Or(strings.TrimSpace(in.AuthorKind), data.ClipAuthorAgent)
	rec, err := c.store.PutClip(in, agentActor(actor, args.By))
	if err != nil {
		return ClipboardClipResult{}, err
	}
	return ClipboardClipResult{Clip: *rec}, nil
}

func (c *ClipboardTools) List(args clipboardListArgs) (ClipboardListResult, error) {
	if c == nil || c.store == nil {
		return ClipboardListResult{}, errors.New("clipboard: no store")
	}
	clips, err := c.store.ListClips(data.ClipFilter{Project: args.Project, AuthorKind: args.AuthorKind, ClipKind: args.ClipKind, Limit: cmp.Or(args.Limit, defaultClipboardListLimit)})
	return ClipboardListResult{Clips: clips}, err
}

func (c *ClipboardTools) Get(args clipboardGetArgs) (ClipboardClipResult, error) {
	if c == nil || c.store == nil {
		return ClipboardClipResult{}, errors.New("clipboard: no store")
	}
	rec, err := c.store.GetClip(args.ID)
	if err != nil {
		return ClipboardClipResult{}, err
	}
	return ClipboardClipResult{Clip: *rec}, nil
}

// --- agent profiles & prompt segments -----------------------------------------

type (
	AgentProfileTools struct {
		ConfigDir string
		Getenv    func(string) string
	}
	AgentProfilesArgs struct {
		ID              string `json:"id,omitempty"`
		Role            string `json:"role,omitempty"`
		IncludeDisabled bool   `json:"includeDisabled,omitempty"`
	}
	AgentSegmentsArgs struct {
		ID   string `json:"id,omitempty"`
		Kind string `json:"kind,omitempty"`
	}
	AgentComposeArgs struct {
		Segment string   `json:"segment,omitempty"`
		Tags    []string `json:"tags,omitempty"`
		Prompt  string   `json:"prompt,omitempty"`
	}
	AgentProfilesResult struct {
		Default  string                  `json:"default,omitempty"`
		Roles    []string                `json:"roles"`
		Levels   []string                `json:"reasoningLevels"`
		Profiles []agentcfg.AgentProfile `json:"profiles"`
		Warning  string                  `json:"warning,omitempty"`
	}
	AgentSegmentsResult struct {
		Default  string                   `json:"default,omitempty"`
		Segments []agentcfg.PromptSegment `json:"segments"`
		Warning  string                   `json:"warning,omitempty"`
	}
)

func (t *AgentProfileTools) loadCatalogs(ctx context.Context) (agentcfg.AgentCatalogs, string) {
	cats, err := agentcfg.LoadAgentCatalogs(resolveConfigDir(ctx, t.ConfigDir, t.Getenv))
	if err != nil {
		return cats, err.Error()
	}
	return cats, ""
}

func (t *AgentProfileTools) profilesCtx(ctx context.Context, args AgentProfilesArgs) (AgentProfilesResult, error) {
	cats, warning := t.loadCatalogs(ctx)
	res := AgentProfilesResult{Default: cats.Profiles.Default, Roles: agentcfg.Roles, Levels: agentcfg.ReasoningLevels, Warning: warning}
	if args.ID != "" {
		p, ok := cats.Profiles.Get(args.ID)
		if !ok {
			return res, fmt.Errorf("unknown agent profile %q", args.ID)
		}
		res.Profiles = []agentcfg.AgentProfile{p}
		return res, nil
	}
	for _, p := range cats.Profiles.List(args.IncludeDisabled) {
		if args.Role == "" || p.Role == args.Role {
			res.Profiles = append(res.Profiles, p)
		}
	}
	return res, nil
}

func (t *AgentProfileTools) segmentsCtx(ctx context.Context, args AgentSegmentsArgs) (AgentSegmentsResult, error) {
	cats, warning := t.loadCatalogs(ctx)
	res := AgentSegmentsResult{Default: cats.Segments.Default, Warning: warning}
	if args.ID != "" {
		s, ok := cats.Segments.Get(args.ID)
		if !ok {
			return res, fmt.Errorf("unknown prompt segment %q", args.ID)
		}
		res.Segments = []agentcfg.PromptSegment{s}
		return res, nil
	}
	res.Segments = cats.Segments.List(args.Kind)
	return res, nil
}

func (t *AgentProfileTools) composeCtx(ctx context.Context, args AgentComposeArgs) (agentcfg.ComposedDispatch, error) {
	cats, warning := t.loadCatalogs(ctx)
	d, _ := cats.Compose(args.Segment, args.Tags, args.Prompt)
	if warning != "" {
		d.Warnings = append(d.Warnings, warning)
	}
	return d, nil
}

// --- curated project context & extraction -------------------------------------

type ContextTools struct {
	store        *data.Store
	Getenv       func(string) string
	ConfigDir    string
	Rules        *contextitems.Ruleset
	Clipboard    func() (string, error)
	CapturedText func(context.Context, core.Ref) (string, bool)
}

func NewContextTools(store *data.Store) *ContextTools { return &ContextTools{store: store} }
func (c *ContextTools) ToolSpecs() []ToolSpec         { return toolSpecsForGroup("context", storeOf(c)) }

type (
	ContextOfficialArgs struct {
		ID       string  `json:"id"`
		Official *bool   `json:"official,omitempty"`
		Pinned   *bool   `json:"pinned,omitempty"`
		Notes    *string `json:"notes,omitempty"`
		By       string  `json:"by,omitempty"`
	}
	ContextProjectArgs struct {
		Project         string `json:"project,omitempty"`
		Pane            string `json:"pane,omitempty"`
		IncludeAll      bool   `json:"includeAll,omitempty"`
		IncludeMarkdown *bool  `json:"includeMarkdown,omitempty"`
	}
	ContextProjectResult struct {
		ProjectID string                 `json:"projectId"`
		Official  []data.Record          `json:"official"`
		All       []data.Record          `json:"all,omitempty"`
		Worktrees []data.ProjectWorktree `json:"worktrees"`
		Markdown  string                 `json:"markdown,omitempty"`
	}
	ContextAddOfficialArgs struct {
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
	ContextExtractArgs struct {
		Target string `json:"target"`
		Pane   string `json:"pane,omitempty"`
		Task   string `json:"task,omitempty"`
		DryRun bool   `json:"dryRun,omitempty"`
		By     string `json:"by,omitempty"`
	}
)

func (c *ContextTools) resolveProjectID(ctx context.Context, explicitProject, explicitPane string) (string, error) {
	if id := firstTrim(explicitProject, resolveEnv(ctx, c.Getenv, EnvTaskID)); id != "" {
		return c.store.RootProjectID(id), nil
	}
	if taskID := contentPaneTask(lookupContentPane(c.store, firstTrim(explicitPane, resolveEnv(ctx, c.Getenv, EnvPaneID))), ""); taskID != "" {
		return c.store.RootProjectID(taskID), nil
	}
	return "", fmt.Errorf("project is required (or set %s / %s)", EnvTaskID, EnvPaneID)
}

func (c *ContextTools) Official(actor core.Actor, args ContextOfficialArgs) (map[string]any, error) {
	if err := needStore(storeOf(c)); err != nil {
		return nil, err
	}
	id := strings.TrimSpace(args.ID)
	if id == "" {
		return nil, errors.New("id is required")
	}
	rec, err := c.store.SetContextOfficial(core.Ref{Kind: data.KindContext, ID: id}, boolOr(args.Official, true), args.Pinned, args.Notes, actor)
	if err != nil {
		return nil, err
	}
	return map[string]any{"context": &rec}, nil
}

func (c *ContextTools) projectCtx(ctx context.Context, args ContextProjectArgs) (*ContextProjectResult, error) {
	if err := needStore(storeOf(c)); err != nil {
		return nil, err
	}
	projectID, err := c.resolveProjectID(ctx, args.Project, args.Pane)
	if err != nil {
		return nil, err
	}
	official, err := c.store.OfficialProjectContext(projectID)
	if err != nil {
		return nil, err
	}
	worktrees, err := c.store.ProjectWorktrees(projectID)
	if err != nil {
		return nil, err
	}
	res := &ContextProjectResult{ProjectID: projectID, Official: nonNil(official), Worktrees: nonNil(worktrees)}
	if args.IncludeAll {
		all, err := c.store.ProjectContextAll(projectID)
		if err != nil {
			return nil, err
		}
		res.All = nonNil(all)
	}
	if boolOr(args.IncludeMarkdown, true) {
		res.Markdown = data.FormatProjectContextMarkdown(res.Official)
	}
	return res, nil
}

func (c *ContextTools) addOfficialCtx(ctx context.Context, actor core.Actor, args ContextAddOfficialArgs) (map[string]any, error) {
	if err := needStore(storeOf(c)); err != nil {
		return nil, err
	}
	projectID, err := c.resolveProjectID(ctx, args.Project, args.Pane)
	if err != nil {
		return nil, err
	}
	rec, deduped, err := c.store.AddOfficialProjectContext(data.OfficialContextInput{
		ProjectID: projectID, Title: args.Title, Value: args.Value,
		ContextKind: args.ContextKind, Language: args.Language, Notes: args.Notes, Pinned: boolOr(args.Pinned, true),
	}, actor)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"projectId": projectID, "context": &rec}
	if deduped {
		out["deduplicated"] = true
	}
	return out, nil
}

func (c *ContextTools) Extract(ctx context.Context, actor core.Actor, args ContextExtractArgs) (*ContextExtractResult, error) {
	if err := needStore(storeOf(c)); err != nil {
		return nil, err
	}
	captured := c.CapturedText
	if captured == nil {
		captured = getCallState(ctx).capturedText
	}
	return contextitems.NewExtractService(c.store, contextitems.ExtractServiceOptions{
		ConfigDir: resolveConfigDir(ctx, c.ConfigDir, c.Getenv), Rules: c.Rules, Clipboard: c.Clipboard, CapturedText: captured,
	}).Extract(ctx, actor, contextitems.ExtractRequest{Target: args.Target, Pane: args.Pane, Task: args.Task, DryRun: args.DryRun})
}

func runtimeCapturedText(rt PaneRuntime) func(context.Context, core.Ref) (string, bool) {
	return func(ctx context.Context, ref core.Ref) (string, bool) {
		snap, found, err := rt.Snapshot(ctx, ref.ID)
		if err != nil || !found {
			return "", false
		}
		return strings.Join(snap.Plain, "\n"), true
	}
}
