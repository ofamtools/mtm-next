// Package mcpui implements the Matomeru MCP server and declarative tool adapters.
package mcpui

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/internal/config"
	"ofam.dev/mtm-next/internal/pageview"
	"ofam.dev/mtm-next/panehost"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

const (
	ToolCreatePage = "ui.create_page"
	ToolUpdatePage = "ui.update_page"
	ToolAsk        = "ui.ask"
	ToolListPages  = "ui.list_pages"
	ModeAppend     = pageview.ModeAppend
	ModeReplace    = pageview.ModeReplace
	QuestionsSlug  = pageview.QuestionsSlug
	ScopeQuestion  = pageview.ScopeQuestion
	AnswerCommand  = pageview.AnswerCommand
	badgeOpen      = pageview.BadgeOpen
	badgeAnswered  = pageview.BadgeAnswered
	propAnswer     = pageview.PropAnswer
	propAnsweredAt = pageview.PropAnsweredAt
	propAnsweredBy = pageview.PropAnsweredBy
)

var pageKinds = config.PageKinds()

type (
	Choice               = pageview.Choice
	AskForm              = pageview.AskForm
	AskQuestion          = pageview.AskQuestion
	QuestionState        = pageview.QuestionState
	CreatePageArgs       = config.PageDefinition
	ConfigAccessProvider = panehost.ConfigAccessProvider
	Router               struct{ store *data.Store }
	ToolSpec             struct {
		Name        string         `json:"name"`
		Description string         `json:"description"`
		InputSchema map[string]any `json:"inputSchema"`
	}
	UpdatePageArgs struct {
		Pane     string       `json:"pane,omitempty"`
		Page     string       `json:"page"`
		Mode     string       `json:"mode"`
		Node     *ui.ViewNode `json:"node,omitempty"`
		Card     *ui.ViewNode `json:"card,omitempty"`
		Root     *ui.ViewNode `json:"root,omitempty"`
		TargetID string       `json:"targetId,omitempty"`
		Title    string       `json:"title,omitempty"`
		BaseDir  *string      `json:"baseDir,omitempty"`
		Cwd      *string      `json:"cwd,omitempty"`
	}
	AskArgs struct {
		Pane      string        `json:"pane,omitempty"`
		Task      string        `json:"task,omitempty"`
		Page      string        `json:"page,omitempty"`
		ID        string        `json:"id,omitempty"`
		Title     string        `json:"title,omitempty"`
		Details   string        `json:"details,omitempty"`
		Form      *AskForm      `json:"form,omitempty"`
		Choices   []Choice      `json:"choices,omitempty"`
		Card      *ui.ViewNode  `json:"card,omitempty"`
		Questions []AskQuestion `json:"questions,omitempty"`
	}
	ListPagesArgs struct {
		Pane            string `json:"pane,omitempty"`
		IncludeArchived bool   `json:"includeArchived,omitempty"`
	}
	PageResult struct {
		ID        string    `json:"id"`
		Ref       core.Ref  `json:"ref"`
		Slug      string    `json:"slug"`
		UpdatedAt time.Time `json:"updatedAt"`
		CardID    string    `json:"cardId,omitempty"`
		CardIDs   []string  `json:"cardIds,omitempty"`
		BatchID   string    `json:"batchId,omitempty"`
		Warnings  []string  `json:"warnings,omitempty"`
	}
	PageSummary struct {
		ID        string          `json:"id"`
		Title     string          `json:"title"`
		Slug      string          `json:"slug"`
		PageKind  string          `json:"pageKind"`
		Pinned    bool            `json:"pinned"`
		Unread    bool            `json:"unread"`
		UpdatedAt time.Time       `json:"updatedAt"`
		ViewedAt  *time.Time      `json:"viewedAt"`
		PaneRef   *core.Ref       `json:"paneRef"`
		Questions []QuestionState `json:"questions,omitempty"`
	}
	ListPagesResult struct {
		Pages []PageSummary `json:"pages"`
	}
	configAccessArgs struct {
		Op   string `json:"op,omitempty"`
		Kind string `json:"kind,omitempty"`
	}
)

func New(store *data.Store) *Router                  { return &Router{store: store} }
func (r *Router) ToolSpecs() []ToolSpec              { return toolSpecsForGroup("ui", storeOf(r)) }
func PageRoot(page data.Record) (ui.ViewNode, error) { return pageview.Root(page) }
func paneRef(id string) core.Ref                     { return core.Ref{Kind: data.KindPane, ID: id} }
func pageRef(id string) core.Ref                     { return core.Ref{Kind: data.KindPage, ID: id} }
func taskRef(id string) core.Ref                     { return core.Ref{Kind: data.KindTask, ID: id} }
func result(page *data.Record) *PageResult {
	return &PageResult{ID: page.ID, Ref: page.Ref(), Slug: page.Text("slug"), UpdatedAt: page.UpdatedAt}
}

func (r *Router) Call(ctx context.Context, actor core.Actor, toolName string, rawArgs json.RawMessage) (any, error) {
	return (&Toolbox{Router: r, Getenv: func(string) string { return "" }}).Call(ctx, actor, toolName, rawArgs)
}

func decodeArgs(raw json.RawMessage, into any) error {
	dec := json.NewDecoder(bytes.NewReader(normalizeRawArgs(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		return fmt.Errorf("invalid arguments: %w", err)
	}
	return nil
}

func (r *Router) panePages(pane string, includeArchived bool) ([]data.Record, error) {
	q := data.Query{Kind: data.KindPage, IncludeArchived: includeArchived}
	if pane != "" {
		ref := paneRef(pane)
		q.Parent, q.ParentField = &ref, "pane"
	}
	res, err := r.store.Query(q)
	return res.Items, err
}

func (r *Router) findPage(pane, page string) (*data.Record, error) {
	if page == "" {
		return nil, errors.New("page is required: a page id, or a slug with pane")
	}
	if rec, err := r.store.Get(pageRef(page)); err == nil || !errors.Is(err, data.ErrNotFound) {
		return rec, err
	}
	pages, err := r.panePages(pane, true)
	if err != nil {
		return nil, err
	}
	for _, p := range pages {
		if p.Text("slug") == page && (pane != "" || !p.IsArchived()) {
			return &p, nil
		}
	}
	return nil, fmt.Errorf("%w: no page with id or slug %q", data.ErrNotFound, page)
}

func (r *Router) ensurePage(actor core.Actor, pane, task, slug, fallbackTitle string, pinned bool) (*data.Record, error) {
	page, err := r.findPage(pane, slug)
	switch {
	case errors.Is(err, data.ErrNotFound):
		kind, title := "custom", cmp.Or(fallbackTitle, slug)
		if slices.Contains(pageKinds, slug) {
			kind, title = slug, strings.ToUpper(slug[:1])+slug[1:]
		}
		created, cerr := r.CreatePage(actor, CreatePageArgs{
			Pane: pane, Task: task, Title: title, Slug: slug, PageKind: kind,
			Pinned: pinned, Root: ui.ViewNode{Kind: ui.KindVStack, Gap: 1},
		})
		if cerr != nil {
			return nil, cerr
		}
		return r.store.Get(created.Ref)
	case err != nil:
		return nil, err
	case page.IsArchived():
		restored, _, rerr := r.store.Restore(page.Ref(), actor)
		return restored, rerr
	default:
		return page, nil
	}
}

func (r *Router) CreatePage(actor core.Actor, args CreatePageArgs) (*PageResult, error) {
	if err := args.Validate(); err != nil {
		return nil, err
	}
	pane := lookupContentPane(r.store, args.Pane)
	args.PageKind, args.Task = cmp.Or(args.PageKind, "custom"), contentPaneTask(pane, args.Task)
	siblings, err := r.panePages(args.Pane, true)
	if err != nil {
		return nil, err
	}
	root, err := pageview.Encode(args.Root)
	if err != nil {
		return nil, err
	}
	fields := map[string]any{"title": args.Title, "slug": pageview.UniqueSlug(args.Route(), siblings), "pageKind": args.PageKind, "pinned": args.Pinned, "root": root}
	setContentBaseDir(fields, args.BaseDir, args.Cwd, "", pane)
	setIfNonEmpty(fields, "tabSetting", args.TabSetting)
	if len(args.Routes) > 0 {
		if fields["routes"], err = pageview.JSONValue(args.Routes); err != nil {
			return nil, err
		}
	}
	setRefFields(fields, args.Pane, args.Task)
	page, _, err := r.store.Create(data.CreateInput{Kind: data.KindPage, ID: args.ID, Fields: fields}, actor)
	if err != nil {
		return nil, err
	}
	if _, err := relateFromScope(r.store, args.Pane, args.Task, data.RelPage, page.Ref(), actor); err != nil {
		return nil, err
	}
	out := result(page)
	out.Warnings = args.PropWarnings()
	return out, nil
}

func (r *Router) savePage(page *data.Record, root ui.ViewNode, extra map[string]any, actor core.Actor) (*data.Record, error) {
	if err := pageview.Validate(root); err != nil {
		return nil, err
	}
	value, err := pageview.Encode(root)
	if err != nil {
		return nil, err
	}
	fields := map[string]any{"root": value}
	maps.Copy(fields, extra)
	rec, _, err := r.store.Patch(data.PatchInput{Ref: page.Ref(), Fields: fields}, actor)
	return rec, err
}

func (r *Router) UpdatePage(actor core.Actor, args UpdatePageArgs) (*PageResult, error) {
	page, err := r.findPage(args.Pane, args.Page)
	if err != nil {
		return nil, err
	}
	node := cmp.Or(args.Node, args.Card, args.Root)
	if node == nil || node.Kind == "" {
		return nil, errors.New("node is required: a ViewNode given as node, card or root")
	}
	root, err := PageRoot(*page)
	if err != nil {
		return nil, err
	}
	if err := pageview.ApplyUpdate(&root, *node, args.Mode, args.TargetID); err != nil {
		return nil, err
	}
	extra := map[string]any{}
	if dir := cmp.Or(args.BaseDir, args.Cwd); dir != nil {
		extra["baseDir"] = strings.TrimSpace(*dir)
	}
	setIfNonEmpty(extra, "title", args.Title)
	saved, err := r.savePage(page, root, extra, actor)
	if err != nil {
		return nil, err
	}
	out := result(saved)
	out.Warnings = (CreatePageArgs{Root: root}).PropWarnings()
	return out, nil
}

func (r *Router) Ask(actor core.Actor, args AskArgs) (*PageResult, error) {
	items, batchID, err := pageview.BuildQuestionBatch(AskQuestion{
		ID: args.ID, Title: args.Title, Details: args.Details, Form: args.Form, Choices: args.Choices, Card: args.Card,
	}, args.Questions)
	if err != nil {
		return nil, err
	}
	page, err := r.ensurePage(actor, args.Pane, args.Task, cmp.Or(args.Page, QuestionsSlug), "", true)
	if err != nil {
		return nil, err
	}
	root, err := PageRoot(*page)
	if err != nil {
		return nil, err
	}
	cards := make([]ui.ViewNode, len(items))
	for i, it := range items {
		cards[i] = it.Card
	}
	if err := pageview.PrependCards(&root, cards); err != nil {
		return nil, err
	}
	saved, err := r.savePage(page, root, nil, actor)
	if err != nil {
		return nil, err
	}
	paneID := cmp.Or(args.Pane, refFieldID(saved, "pane"))
	taskID := contentPaneTask(lookupContentPane(r.store, paneID), cmp.Or(args.Task, refFieldID(saved, "task")))
	for _, it := range items {
		qf := map[string]any{"prompt": it.Prompt, "questionKind": "decision", "status": badgeOpen, "cardId": it.Card.ID, "page": saved.Ref()}
		setIfNonEmpty(qf, "details", it.Details)
		if len(it.Choices) > 0 {
			qf["choices"] = it.Choices
		}
		setRefFields(qf, paneID, taskID)
		if _, _, err := r.store.Create(data.CreateInput{Kind: data.KindQuestion, Fields: qf}, actor); err != nil {
			return nil, err
		}
	}
	res := result(saved)
	res.CardID = items[0].Card.ID
	if batchID != "" {
		res.BatchID, res.CardIDs = batchID, make([]string, len(items))
		for i, it := range items {
			res.CardIDs[i] = it.Card.ID
		}
	}
	return res, nil
}

func Summarize(page data.Record) PageSummary {
	sum := PageSummary{
		ID: page.ID, Title: page.Text("title"), Slug: page.Text("slug"), PageKind: page.Text("pageKind"),
		Pinned: page.Bool("pinned"), Unread: page.IsUnread(), UpdatedAt: page.UpdatedAt, Questions: pageview.ExtractQuestions(page),
	}
	if viewed := page.Time("viewedAt"); !viewed.IsZero() {
		sum.ViewedAt = &viewed
	}
	if pane, ok := page.RefField("pane"); ok {
		sum.PaneRef = &pane
	}
	return sum
}

func (r *Router) ListPages(args ListPagesArgs) (*ListPagesResult, error) {
	pages, err := r.panePages(args.Pane, args.IncludeArchived)
	if err != nil {
		return nil, err
	}
	out := &ListPagesResult{Pages: make([]PageSummary, len(pages))}
	for i, p := range pages {
		out.Pages[i] = Summarize(p)
	}
	if args.Pane == "" {
		slices.SortStableFunc(out.Pages, func(a, b PageSummary) int {
			if a.Unread != b.Unread {
				if a.Unread {
					return -1
				}
				return 1
			}
			return b.UpdatedAt.Compare(a.UpdatedAt)
		})
	}
	return out, nil
}

func (b *Toolbox) callConfigAccess(ctx context.Context, args configAccessArgs) (any, error) {
	if b.ConfigAccess == nil {
		return nil, errors.New("config defaults provider is not configured")
	}
	access, err := b.ConfigAccess()
	if err != nil {
		return nil, err
	}
	switch args.Op {
	case "defaults":
		return access.Defaults(args.Kind)
	case "sources":
		return access.Sources(resolveConfigDir(ctx, "", nil)), nil
	default:
		return nil, fmt.Errorf("unknown config op %q", args.Op)
	}
}
