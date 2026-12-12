// Package mcpui is the MCP Open UI server logic: four tools that let an agent
// build an interactive site of ViewNode pages per pane, stored as ui.page
// records in a data.Store.
//
// mcpui imports only the standard library, ofam.dev/mtm-next/data and
// ofam.dev/ochazuke/{core,ui}. It never imports Bubble Tea.
package mcpui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/internal/config"
	"ofam.dev/mtm-next/internal/pageview"
	"ofam.dev/ochazuke/core"
	"ofam.dev/ochazuke/ui"
)

// Tool names.
const (
	ToolCreatePage = "ui.create_page"
	ToolUpdatePage = "ui.update_page"
	ToolAsk        = "ui.ask"
	ToolListPages  = "ui.list_pages"
)

// Update modes of ui.update_page.
const (
	ModePrepend = pageview.ModePrepend
	ModeAppend  = pageview.ModeAppend
	ModeReplace = pageview.ModeReplace
	ModePatch   = pageview.ModePatch
)

// Names the question cards use.
const (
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
var nodeKinds = config.PageNodeKinds()

// ToolSpec describes one tool for an MCP tools/list reply.
type ToolSpec struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

// Router serves the four Open UI tools over a store.
type Router struct {
	store *data.Store
}

// New returns a Router over store.
func New(store *data.Store) *Router { return &Router{store: store} }

// --- arguments and results ----------------------------------------------------

// Choice is one option of a pick-one question.
type Choice = pageview.Choice

// AskForm is the form of a question.
type AskForm = pageview.AskForm

// AskQuestion is one question in a batched ui.ask call.
type AskQuestion = pageview.AskQuestion

// QuestionState is the state of one question card on a page.
type QuestionState = pageview.QuestionState

// AskArgs are the arguments of ui.ask. Give a single question (form, choices,
// or card) OR a batch of questions in Questions.
type AskArgs struct {
	Pane      string        `json:"pane,omitempty"`
	Task      string        `json:"task,omitempty"`
	Page      string        `json:"page,omitempty"` // page ID or slug; default "questions"
	ID        string        `json:"id,omitempty"`   // card ID (or batch ID when questions is set); generated when empty
	Title     string        `json:"title,omitempty"`
	Details   string        `json:"details,omitempty"`
	Form      *AskForm      `json:"form,omitempty"`
	Choices   []Choice      `json:"choices,omitempty"`
	Card      *ui.ViewNode  `json:"card,omitempty"`
	Questions []AskQuestion `json:"questions,omitempty"`
}

// ListPagesArgs are the arguments of ui.list_pages.
type ListPagesArgs struct {
	Pane            string `json:"pane,omitempty"`
	IncludeArchived bool   `json:"includeArchived,omitempty"`
}

// PageResult is what the writing tools return.
type PageResult struct {
	ID        string    `json:"id"`
	Ref       core.Ref  `json:"ref"`
	Slug      string    `json:"slug"`
	UpdatedAt time.Time `json:"updatedAt"`
	CardID    string    `json:"cardId,omitempty"`
	CardIDs   []string  `json:"cardIds,omitempty"`
	BatchID   string    `json:"batchId,omitempty"`
	Warnings  []string  `json:"warnings,omitempty"`
}

// PageSummary is one row of ui.list_pages.
type PageSummary struct {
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

// ListPagesResult is what ui.list_pages returns.
type ListPagesResult struct {
	Pages []PageSummary `json:"pages"`
}

// --- dispatch -------------------------------------------------------------------

// decodeArgs reads tool arguments strictly: an unknown key is an error, not
// silently dropped. Empty or JSON null arguments decode as an empty object.
func decodeArgs(raw json.RawMessage, into any) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		raw = json.RawMessage("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		return fmt.Errorf("invalid arguments: %w", err)
	}
	return nil
}

// Call runs one tool with JSON arguments.
func (r *Router) Call(ctx context.Context, actor core.Actor, toolName string, rawArgs json.RawMessage) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	var (
		out any
		err error
	)
	switch toolName {
	case ToolCreatePage:
		var args CreatePageArgs
		if err = decodeArgs(rawArgs, &args); err == nil {
			out, err = r.CreatePage(actor, args)
		}
	case ToolUpdatePage:
		var args UpdatePageArgs
		if err = decodeArgs(rawArgs, &args); err == nil {
			out, err = r.UpdatePage(actor, args)
		}
	case ToolAsk:
		var args AskArgs
		if err = decodeArgs(rawArgs, &args); err == nil {
			out, err = r.Ask(actor, args)
		}
	case ToolListPages:
		var args ListPagesArgs
		if err = decodeArgs(rawArgs, &args); err == nil {
			out, err = r.ListPages(args)
		}
	default:
		return nil, fmt.Errorf("mcpui: unknown tool %q", toolName)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", toolName, err)
	}
	return out, nil
}

// --- ViewNode tree adapters -----------------------------------------------------

// ValidateNode checks a ViewNode tree: every kind is a supported kind and no
// ID is used twice.
func ValidateNode(root ui.ViewNode) error { return pageview.Validate(root) }

// PageRoot decodes the canvas of a ui.page record.
func PageRoot(page data.Record) (ui.ViewNode, error) { return pageview.Root(page) }

func insert(root *ui.ViewNode, node ui.ViewNode, mode, targetID string) error {
	return pageview.Insert(root, node, mode, targetID)
}

// --- pages ----------------------------------------------------------------------

func paneRef(id string) core.Ref { return core.Ref{Kind: data.KindPane, ID: id} }
func pageRef(id string) core.Ref { return core.Ref{Kind: data.KindPage, ID: id} }
func taskRef(id string) core.Ref { return core.Ref{Kind: data.KindTask, ID: id} }

func result(page *data.Record) *PageResult {
	return &PageResult{ID: page.ID, Ref: page.Ref(), Slug: page.Text("slug"), UpdatedAt: page.UpdatedAt}
}

// panePages returns a pane's pages in creation order (every page when pane is "").
func (r *Router) panePages(pane string, includeArchived bool) ([]data.Record, error) {
	q := data.Query{Kind: data.KindPage, IncludeArchived: includeArchived}
	if pane != "" {
		ref := paneRef(pane)
		q.Parent, q.ParentField = &ref, "pane"
	}
	res, err := r.store.Query(q)
	return res.Items, err
}

// findPage resolves a page by ID, or by slug within a pane.
func (r *Router) findPage(pane, page string) (*data.Record, error) {
	if page == "" {
		return nil, errors.New("page is required: a page id, or a slug with pane")
	}
	rec, err := r.store.Get(pageRef(page))
	if err == nil {
		return rec, nil
	}
	if !errors.Is(err, data.ErrNotFound) {
		return nil, err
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

// CreatePage is ui.create_page: it validates the tree, stores a ui.page
// record and relates it to its pane and task. A pane that is not a stored
// record is still accepted: the page keeps the reference.
func (r *Router) CreatePage(actor core.Actor, args CreatePageArgs) (*PageResult, error) {
	if err := args.Validate(); err != nil {
		return nil, err
	}
	if args.PageKind == "" {
		args.PageKind = "custom"
	}

	pane := lookupContentPane(r.store, args.Pane)
	args.Task = contentPaneTask(pane, args.Task)
	siblings, err := r.panePages(args.Pane, true)
	if err != nil {
		return nil, err
	}
	slug := pageview.UniqueSlug(args.Route(), siblings)

	root, err := pageview.Encode(args.Root)
	if err != nil {
		return nil, err
	}
	fields := map[string]any{"title": args.Title, "slug": slug, "pageKind": args.PageKind, "pinned": args.Pinned, "root": root}
	setContentBaseDir(fields, args.BaseDir, args.Cwd, "", pane)
	if args.TabSetting != "" {
		fields["tabSetting"] = args.TabSetting
	}
	if len(args.Routes) > 0 {
		routes, err := pageview.JSONValue(args.Routes)
		if err != nil {
			return nil, err
		}
		fields["routes"] = routes
	}
	if args.Pane != "" {
		fields["pane"] = paneRef(args.Pane)
	}
	if args.Task != "" {
		fields["task"] = taskRef(args.Task)
	}
	page, _, err := r.store.Create(data.CreateInput{Kind: data.KindPage, ID: args.ID, Fields: fields}, actor)
	if err != nil {
		return nil, err
	}
	for _, from := range []struct {
		id  string
		ref core.Ref
	}{{args.Pane, paneRef(args.Pane)}, {args.Task, taskRef(args.Task)}} {
		if from.id == "" {
			continue
		}
		if _, _, err := r.store.Relate(data.RelateInput{From: from.ref, Kind: data.RelPage, To: page.Ref()}, actor); err != nil {
			return nil, err
		}
	}
	out := result(page)
	out.Warnings = args.PropWarnings()
	return out, nil
}

// savePage writes a page's tree (and other fields). The write moves
// UpdatedAt past viewedAt, so the page reads as unread with no extra step.
func (r *Router) savePage(page *data.Record, root ui.ViewNode, extra map[string]any, actor core.Actor) (*data.Record, error) {
	if err := pageview.Validate(root); err != nil {
		return nil, err
	}
	value, err := pageview.Encode(root)
	if err != nil {
		return nil, err
	}
	fields := map[string]any{"root": value}
	for k, v := range extra {
		fields[k] = v
	}
	rec, _, err := r.store.Patch(data.PatchInput{Ref: page.Ref(), Fields: fields}, actor)
	return rec, err
}

// UpdatePage is ui.update_page. prepend and append insert a node into the
// root's children (or into the node named by targetId) and mark a card
// unread; replace swaps the whole root; patch replaces the node whose ID is
// targetId (or the given node's own ID) in place.
func (r *Router) UpdatePage(actor core.Actor, args UpdatePageArgs) (*PageResult, error) {
	page, err := r.findPage(args.Pane, args.Page)
	if err != nil {
		return nil, err
	}
	node := args.Node
	for _, alt := range []*ui.ViewNode{args.Card, args.Root} {
		if node == nil {
			node = alt
		}
	}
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
	if dir := args.BaseDir; dir != nil {
		extra["baseDir"] = strings.TrimSpace(*dir)
	} else if args.Cwd != nil {
		extra["baseDir"] = strings.TrimSpace(*args.Cwd)
	}
	if args.Title != "" {
		extra["title"] = args.Title
	}
	saved, err := r.savePage(page, root, extra, actor)
	if err != nil {
		return nil, err
	}
	out := result(saved)
	out.Warnings = (CreatePageArgs{Root: root}).PropWarnings()
	return out, nil
}

// Ask is ui.ask: it finds or creates the pane's persistent questions page
// (slug "questions", pinned) and prepends either one unread question card or a
// batch of unread question cards (when Questions is non-empty) to it. It also
// creates a synchronized KindQuestion record for each card.
// Answers are read back with ui.list_pages or by querying KindQuestion.
func (r *Router) Ask(actor core.Actor, args AskArgs) (*PageResult, error) {
	items, batchID, err := pageview.BuildQuestionBatch(AskQuestion{
		ID:      args.ID,
		Title:   args.Title,
		Details: args.Details,
		Form:    args.Form,
		Choices: args.Choices,
		Card:    args.Card,
	}, args.Questions)
	if err != nil {
		return nil, err
	}

	slug := args.Page
	if slug == "" {
		slug = QuestionsSlug
	}
	page, err := r.findPage(args.Pane, slug)
	switch {
	case errors.Is(err, data.ErrNotFound):
		kind, title := "custom", slug
		if slices.Contains(pageKinds, slug) {
			kind, title = slug, strings.ToUpper(slug[:1])+slug[1:]
		}
		created, err := r.CreatePage(actor, CreatePageArgs{Pane: args.Pane, Task: args.Task, Title: title, Slug: slug, PageKind: kind,
			Pinned: true, Root: ui.ViewNode{Kind: ui.KindVStack, Gap: 1}})
		if err != nil {
			return nil, err
		}
		if page, err = r.store.Get(created.Ref); err != nil {
			return nil, err
		}
	case err != nil:
		return nil, err
	case page.IsArchived():
		// A new question must be seen: bring its page back.
		if page, _, err = r.store.Restore(page.Ref(), actor); err != nil {
			return nil, err
		}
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

	// Inherit pane & task for synchronized KindQuestion records.
	paneID := args.Pane
	if paneID == "" {
		if p, ok := saved.RefField("pane"); ok {
			paneID = p.ID
		}
	}
	taskID := args.Task
	if taskID == "" {
		if t, ok := saved.RefField("task"); ok {
			taskID = t.ID
		}
	}
	if taskID == "" && paneID != "" {
		if pane, err := r.store.Get(paneRef(paneID)); err == nil {
			if t, ok := pane.RefField("task"); ok {
				taskID = t.ID
			}
		}
	}
	for _, it := range items {
		qFields := map[string]any{
			"prompt":       it.Prompt,
			"questionKind": "decision",
			"status":       badgeOpen,
			"cardId":       it.Card.ID,
			"page":         saved.Ref(),
		}
		if it.Details != "" {
			qFields["details"] = it.Details
		}
		if len(it.Choices) > 0 {
			qFields["choices"] = it.Choices
		}
		if paneID != "" {
			qFields["pane"] = paneRef(paneID)
		}
		if taskID != "" {
			qFields["task"] = taskRef(taskID)
		}
		if _, _, err := r.store.Create(data.CreateInput{Kind: data.KindQuestion, Fields: qFields}, actor); err != nil {
			return nil, err
		}
	}

	res := result(saved)
	res.CardID = items[0].Card.ID
	if batchID != "" {
		res.BatchID = batchID
		res.CardIDs = make([]string, len(items))
		for i, it := range items {
			res.CardIDs[i] = it.Card.ID
		}
	}
	return res, nil
}

// Summarize builds the list row of a page.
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

// ListPages is ui.list_pages: the pages of one pane in the order they were
// made, or with no pane every page, unread first and then newest first.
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
