package records

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/values"
	"ofam.dev/ochazuke/core"
)

// Shared ui.page and question-card constants matching v1 semantics.
const (
	PageScopeQuestion = "question"
	PageAnswerCommand = "ui.answer"
	PageBadgeOpen     = "open"
	PageBadgeAnswered = "answered"
)

var (
	pageIDSeq           atomic.Uint64
	validPageNodeKinds  = []string{"vstack", "hstack", "split", "grid", "tabs", "panel", "scroll", "overlay", "card", "text", "markdown", "table", "tree", "input", "form", "picker", "terminal", "raw", "record.card", "ref.card", "view", "template"}
	fallbackPageKinds   = []string{"screen", "questions", "decisions", "plan", "response", "custom", "outline", "signals", "app", "pane", "template"}
	validSelectionViews = []string{"summary", "show", "route"}
)

// Page view-tree types, operation specs, and results for ui.page and Q&A operations.
type (
	PageBadge struct {
		Text string `json:"text"`
		Tone string `json:"tone,omitempty"`
	}
	PageNode struct {
		ID        string         `json:"id,omitempty"`
		Kind      string         `json:"kind"`
		Scope     string         `json:"scope,omitempty"`
		Traits    []string       `json:"traits,omitempty"`
		Filter    any            `json:"filter,omitempty"`
		Ref       *core.Ref      `json:"ref,omitempty"`
		Facts     map[string]any `json:"facts,omitempty"`
		Focusable bool           `json:"focusable,omitempty"`
		Title     string         `json:"title,omitempty"`
		Tone      string         `json:"tone,omitempty"`
		Unread    bool           `json:"unread,omitempty"`
		Badges    []PageBadge    `json:"badges,omitempty"`
		Border    bool           `json:"border,omitempty"`
		Padding   []int          `json:"padding,omitempty"`
		CacheKey  uint64         `json:"cacheKey,omitempty"`
		Ratio     float64        `json:"ratio,omitempty"`
		Cols      int            `json:"cols,omitempty"`
		MinColW   int            `json:"minColW,omitempty"`
		Gap       int            `json:"gap,omitempty"`
		Box       any            `json:"box,omitempty"`
		Props     map[string]any `json:"props,omitempty"`
		Actions   []any          `json:"actions,omitempty"`
		Children  []PageNode     `json:"children,omitempty"`
	}
	QuestionState struct {
		CardID     string         `json:"cardId"`
		Title      string         `json:"title"`
		Answered   bool           `json:"answered"`
		Answer     map[string]any `json:"answer,omitempty"`
		AnsweredAt string         `json:"answeredAt,omitempty"`
	}
	AskCard struct {
		Card            PageNode
		Prompt, Details string
		Choices         any
	}
	CreatePageSpec struct {
		Pane, Task, Lane, Turn, ID, Title, Slug, PageKind, BaseDir, Cwd, TabSetting, Markdown, ActorID string
		Pinned                                                                                         bool
		Routes                                                                                         any
		Root                                                                                           *PageNode
		Cards                                                                                          []PageNode
	}
	UpdatePageSpec struct {
		Pane, Page, Mode, Markdown, TargetID, Title, ActorID string
		Node, Card, Root                                     *PageNode
		Cards                                                []PageNode
		BaseDir, Cwd                                         *string
	}
	AskSpec struct {
		Pane, Task, Lane, Turn, Page, BatchID, ActorID string
		Items                                          []AskCard
	}
	ListPagesSpec struct {
		Pane, Task, PageKind        string
		UnreadOnly, IncludeArchived bool
	}
	LogQASpec struct {
		ID, Prompt, Answer, Details, Page, Pane, Task, Lane, Turn, ActorID string
	}
	PageResult struct {
		ID        string     `json:"id"`
		Ref       values.Ref `json:"ref"`
		Slug      string     `json:"slug"`
		UpdatedAt time.Time  `json:"updatedAt"`
		CardID    string     `json:"cardId,omitempty"`
		CardIDs   []string   `json:"cardIds,omitempty"`
		BatchID   string     `json:"batchId,omitempty"`
		Root      PageNode   `json:"-"`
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
		PaneRef   *values.Ref     `json:"paneRef"`
		Questions []QuestionState `json:"questions,omitempty"`
	}
	LogQAResult struct {
		Question values.Record
		Page     *values.Record
		CardID   string
	}
)

func NextPageNodeID(prefix string) string {
	return fmt.Sprintf("%s-%x-%x", prefix, time.Now().UnixNano(), pageIDSeq.Add(1))
}

func (n *PageNode) Find(id string) *PageNode {
	var found *PageNode
	if n != nil && id != "" {
		walkPage(n, func(cur *PageNode) {
			if found == nil && cur.ID == id {
				found = cur
			}
		})
	}
	return found
}

// Thin Records entry-point delegations for ui.page and Q&A operations.
func (r *Records) CreatePage(spec CreatePageSpec) (PageResult, error) {
	return r.engine.CreatePage(spec)
}
func (r *Records) UpdatePage(spec UpdatePageSpec) (PageResult, error) {
	return r.engine.UpdatePage(spec)
}
func (r *Records) Ask(spec AskSpec) (PageResult, error) { return r.engine.Ask(spec) }
func (r *Records) ListPages(spec ListPagesSpec) ([]PageSummary, error) {
	return r.engine.ListPages(spec)
}
func (r *Records) LogQA(spec LogQASpec) (LogQAResult, error) { return r.engine.LogQA(spec) }

func (e *engine) CreatePage(spec CreatePageSpec) (PageResult, error) {
	root, err := resolvePageNode(spec.Root, spec.Markdown, spec.Cards)
	if err != nil {
		return PageResult{}, err
	}
	if strings.TrimSpace(spec.Title) == "" {
		return PageResult{}, errors.New("title is required")
	}
	if err := validatePageTree(root); err != nil {
		return PageResult{}, err
	}
	if kinds := e.pageKinds(); spec.PageKind != "" && !slices.Contains(kinds, spec.PageKind) {
		return PageResult{}, fmt.Errorf("pageKind %q is not one of %s", spec.PageKind, strings.Join(kinds, ", "))
	}
	routesVal, err := jsonPlainValue(spec.Routes)
	if err != nil {
		return PageResult{}, err
	}
	if list, _ := routesVal.([]any); spec.PageKind == "template" && len(list) == 0 {
		return PageResult{}, errors.New(`a template page needs routes (patterns such as "index:{kind}")`)
	}
	paneID, taskID, laneID, paneDir := e.resolvePageScope(spec.Pane, spec.Task, spec.Lane)
	siblings, err := e.panePages(paneID, true)
	if err != nil {
		return PageResult{}, err
	}
	encodedRoot, err := jsonPlainValue(root)
	if err != nil {
		return PageResult{}, err
	}
	fields := map[string]any{"title": spec.Title, "slug": uniquePageSlug(spec.Slug, spec.Title, siblings), "pageKind": cmp.Or(spec.PageKind, "custom"), "pinned": spec.Pinned, "root": encodedRoot}
	applyPageFields(fields, paneID, taskID, "baseDir", cmp.Or(strings.TrimSpace(spec.BaseDir), strings.TrimSpace(spec.Cwd), paneDir), "tabSetting", spec.TabSetting)
	if routesVal != nil {
		fields["routes"] = routesVal
	}
	actor := actorOf(spec.ActorID, e.actor)
	page, _, err := e.createAndCache(data.KindPage, spec.ID, fields, actor)
	if err != nil {
		return PageResult{}, err
	}
	if err := e.relatePageEdges(page.Ref(), spec.ActorID, paneID, taskID, laneID); err != nil {
		return PageResult{}, err
	}
	if err := e.linkToTurn(page.Ref(), spec.Turn, actor); err != nil {
		return PageResult{}, err
	}
	return pageResultOf(page, root), nil
}

func (e *engine) UpdatePage(spec UpdatePageSpec) (PageResult, error) {
	page, err := e.findPage(trimKind(spec.Pane, data.KindPane), spec.Page)
	if err != nil {
		return PageResult{}, err
	}
	node, err := resolvePageNode(cmp.Or(spec.Node, spec.Card, spec.Root), spec.Markdown, spec.Cards)
	if err != nil {
		return PageResult{}, errors.New("node is required: a ViewNode given as node, card or root")
	}
	root, err := decodePageRoot(*page)
	if err != nil {
		return PageResult{}, err
	}
	if err := applyPageUpdate(&root, node, spec.Mode, spec.TargetID); err != nil {
		return PageResult{}, err
	}
	extra := map[string]any{}
	if dir := cmp.Or(spec.BaseDir, spec.Cwd); dir != nil {
		extra["baseDir"] = strings.TrimSpace(*dir)
	}
	applyPageFields(extra, "", "", "title", spec.Title)
	saved, err := e.savePage(page, root, extra, actorOf(spec.ActorID, e.actor))
	if err != nil {
		return PageResult{}, err
	}
	return pageResultOf(saved, root), nil
}

func (e *engine) Ask(spec AskSpec) (PageResult, error) {
	if len(spec.Items) == 0 {
		return PageResult{}, errors.New("at least one decision is required")
	}
	actor := actorOf(spec.ActorID, e.actor)
	paneID, taskID, laneID, _ := e.resolvePageScope(spec.Pane, spec.Task, spec.Lane)
	cards, cardIDs := make([]PageNode, len(spec.Items)), make([]string, len(spec.Items))
	for i, it := range spec.Items {
		cards[i], cardIDs[i] = it.Card, it.Card.ID
	}
	saved, err := e.mutatePageCards(actor, paneID, taskID, laneID, cmp.Or(spec.Page, "decisions"), "", true, "prepend", cards, nil)
	if err != nil {
		return PageResult{}, err
	}
	rPane, rTask, _, _ := e.resolvePageScope(cmp.Or(paneID, recordRefID(saved, "pane")), cmp.Or(taskID, recordRefID(saved, "task")), "")
	for _, it := range spec.Items {
		df := map[string]any{"prompt": it.Prompt, "status": PageBadgeOpen, "cardId": it.Card.ID, "page": saved.Ref()}
		if it.Choices != nil {
			df["choices"] = it.Choices
		}
		decRec, err := e.createScopedRecord(data.KindDecision, "", df, it.Details, rPane, rTask, laneID, spec.ActorID, actor)
		if err != nil {
			return PageResult{}, err
		}
		if err := e.linkToTurn(coreRef(decRec.Ref()), spec.Turn, actor); err != nil {
			return PageResult{}, err
		}
	}
	res := pageResultOf(saved, PageNode{})
	res.CardID = cardIDs[0]
	if spec.BatchID != "" {
		res.BatchID, res.CardIDs = spec.BatchID, cardIDs
	}
	return res, nil
}

func (e *engine) ListPages(spec ListPagesSpec) ([]PageSummary, error) {
	paneID, taskF, kindF := trimKind(spec.Pane, data.KindPane), trimKind(spec.Task, data.KindTask), strings.TrimSpace(spec.PageKind)
	pages, err := e.panePages(paneID, spec.IncludeArchived)
	if err != nil {
		return nil, err
	}
	out := make([]PageSummary, 0, len(pages))
	for _, p := range pages {
		if (taskF != "" && recordRefID(&p, "task") != taskF) || (kindF != "" && p.Text("pageKind") != kindF) || (spec.UnreadOnly && !p.IsUnread()) {
			continue
		}
		out = append(out, summarizePage(p))
	}
	if paneID == "" {
		slices.SortStableFunc(out, func(a, b PageSummary) int {
			if a.Unread != b.Unread {
				return map[bool]int{true: -1, false: 1}[a.Unread]
			}
			return b.UpdatedAt.Compare(a.UpdatedAt)
		})
	}
	return out, nil
}

func (e *engine) LogQA(spec LogQASpec) (LogQAResult, error) {
	prompt, answer := strings.TrimSpace(spec.Prompt), strings.TrimSpace(spec.Answer)
	if prompt == "" || answer == "" {
		return LogQAResult{}, errors.New("prompt and answer are required")
	}
	actor := actorOf(spec.ActorID, e.actor)
	paneID, taskID, laneID, _ := e.resolvePageScope(spec.Pane, spec.Task, spec.Lane)
	now := time.Now().UTC().Format(data.TimeFormat)
	qf := map[string]any{"prompt": prompt, "answer": answer, "status": PageBadgeAnswered, "answeredAt": now}
	if turnID := trimKind(spec.Turn, data.KindTurn); turnID != "" {
		qf["turn"] = core.Ref{Kind: data.KindTurn, ID: turnID}
	}
	var out LogQAResult
	if slug := strings.TrimSpace(spec.Page); slug != "" {
		fallback, cardID, body := slug, NextPageNodeID("qa"), answer
		if strings.EqualFold(slug, "qa") {
			fallback = "Q&A"
		}
		if spec.Details != "" {
			body = spec.Details + "\n\n" + answer
		}
		card := PageNode{
			ID: cardID, Kind: "card", Title: prompt, Scope: PageScopeQuestion, Focusable: true, Border: true, Tone: "success",
			Badges:   []PageBadge{{Text: "qa", Tone: "muted"}},
			Facts:    map[string]any{"answered": true, "qa": true},
			Props:    map[string]any{"answer": map[string]any{"answer": answer}, "answeredAt": now, "answeredBy": actor},
			Children: []PageNode{{ID: cardID + ".body", Kind: "markdown", Props: map[string]any{"markdown": body}}},
		}
		savedPage, err := e.mutatePageCards(actor, paneID, taskID, laneID, slug, fallback, false, "append", []PageNode{card}, map[string]any{"viewedAt": data.WriteTime{}})
		if err != nil {
			return LogQAResult{}, err
		}
		projectedPage := e.projector().record(*savedPage)
		out.Page, out.CardID, qf["page"], qf["cardId"] = &projectedPage, cardID, savedPage.Ref(), cardID
	}
	qRec, err := e.createScopedRecord(data.KindQuestion, spec.ID, qf, spec.Details, paneID, taskID, laneID, spec.ActorID, actor)
	if err != nil {
		return out, err
	}
	if err := e.linkToTurn(coreRef(qRec.Ref()), spec.Turn, actor); err != nil {
		return out, err
	}
	out.Question = qRec
	return out, nil
}

// createScopedRecord creates a decision or question linked to its pane, task
// and lane the way every page-asked record is.
func (e *engine) createScopedRecord(kind, id string, fields map[string]any, details, paneID, taskID, laneID, actorID string, actor core.Actor) (values.Record, error) {
	applyPageFields(fields, paneID, taskID, "details", details)
	qRec, projected, err := e.createAndCache(kind, id, fields, actor)
	if err != nil {
		return values.Record{}, err
	}
	return projected, e.relatePageEdges(qRec.Ref(), actorID, "", "", laneID)
}

func (e *engine) mutatePageCards(actor core.Actor, paneID, taskID, laneID, slug, fallback string, pinned bool, mode string, cards []PageNode, extra map[string]any) (*data.Record, error) {
	page, err := e.ensurePage(actor, paneID, taskID, laneID, slug, fallback, pinned)
	if err != nil {
		return nil, err
	}
	root, err := decodePageRoot(*page)
	if err != nil {
		return nil, err
	}
	for _, c := range cards {
		if root.Find(c.ID) != nil {
			return nil, fmt.Errorf("the page already has a card with id %q", c.ID)
		}
	}
	ordered := slices.Clone(cards)
	if mode == "prepend" {
		slices.Reverse(ordered)
	}
	for _, c := range ordered {
		if err := insertPageNode(&root, c, mode, ""); err != nil {
			return nil, err
		}
	}
	return e.savePage(page, root, extra, actor)
}

func (e *engine) resolvePageScope(pane, task, lane string) (string, string, string, string) {
	paneID, laneID := trimKind(pane, data.KindPane), trimKind(lane, data.KindLane)
	var paneRec *data.Record
	var paneDir string
	if paneID != "" {
		if paneRec, _ = e.store.Get(core.Ref{Kind: data.KindPane, ID: paneID}); paneRec != nil {
			paneDir = strings.TrimSpace(paneRec.Text("cwd"))
		}
	}
	return paneID, cmp.Or(trimKind(task, data.KindTask), recordRefID(paneRec, "task")), laneID, paneDir
}

func (e *engine) relatePageEdges(to core.Ref, actorID, paneID, taskID, laneID string) error {
	for _, edge := range [3]struct{ kind, id, rel string }{{data.KindPane, paneID, data.RelPage}, {data.KindTask, taskID, data.RelPage}, {data.KindLane, laneID, data.RelCreated}} {
		if edge.id != "" {
			if _, err := e.RelateEdge(values.Ref{Kind: edge.kind, ID: edge.id}, edge.rel, valueRef(to), actorID); err != nil {
				return err
			}
		}
	}
	return nil
}

func (e *engine) pageKinds() []string {
	if s, ok := e.store.Registry().Get(data.KindPage); ok {
		if f, ok := s.Field("pageKind"); ok && len(f.Enum) > 0 {
			return f.Enum
		}
	}
	return fallbackPageKinds
}

func (e *engine) panePages(paneID string, includeArchived bool) ([]data.Record, error) {
	q := data.Query{Kind: data.KindPage, IncludeArchived: includeArchived}
	if paneID != "" {
		ref := core.Ref{Kind: data.KindPane, ID: paneID}
		q.Parent, q.ParentField = &ref, "pane"
	}
	res, err := e.store.Query(q)
	return res.Items, err
}

func (e *engine) findPage(paneID, page string) (*data.Record, error) {
	if page = strings.TrimSpace(page); page == "" {
		return nil, errors.New("page is required: a page id, or a slug with pane")
	}
	if rec, err := e.store.Get(core.Ref{Kind: data.KindPage, ID: trimKind(page, data.KindPage)}); err == nil || !errors.Is(err, data.ErrNotFound) {
		return rec, err
	}
	pages, err := e.panePages(paneID, true)
	if err != nil {
		return nil, err
	}
	for i := range pages {
		if pages[i].Text("slug") == page && (paneID != "" || !pages[i].IsArchived()) {
			return &pages[i], nil
		}
	}
	return nil, fmt.Errorf("%w: no page with id or slug %q", data.ErrNotFound, page)
}

func (e *engine) ensurePage(actor core.Actor, paneID, taskID, laneID, slug, fallbackTitle string, pinned bool) (*data.Record, error) {
	page, err := e.findPage(paneID, slug)
	if errors.Is(err, data.ErrNotFound) {
		kind, title := "custom", cmp.Or(fallbackTitle, slug)
		if slices.Contains(e.pageKinds(), slug) && slug != "" {
			kind, title = slug, strings.ToUpper(slug[:1])+slug[1:]
		}
		created, cerr := e.CreatePage(CreatePageSpec{Pane: paneID, Task: taskID, Lane: laneID, Title: title, Slug: slug, PageKind: kind, Pinned: pinned, Root: &PageNode{Kind: "vstack", Gap: 1}, ActorID: actor.ID})
		if cerr != nil {
			return nil, cerr
		}
		return e.store.Get(coreRef(created.Ref))
	}
	if err != nil || !page.IsArchived() {
		return page, err
	}
	restored, cs, rerr := e.store.Restore(page.Ref(), actor)
	if rerr == nil {
		e.cacheRecordWrite(restored, cs)
	}
	return restored, rerr
}

func (e *engine) savePage(page *data.Record, root PageNode, extra map[string]any, actor core.Actor) (*data.Record, error) {
	if err := validatePageTree(root); err != nil {
		return nil, err
	}
	encoded, err := jsonPlainValue(root)
	if err != nil {
		return nil, err
	}
	fields := map[string]any{"root": encoded}
	maps.Copy(fields, extra)
	rec, cs, err := e.store.Patch(data.PatchInput{Ref: page.Ref(), Fields: fields}, actor)
	if err == nil {
		e.cacheRecordWrite(rec, cs)
	}
	return rec, err
}

func (e *engine) createAndCache(kind, id string, fields map[string]any, actor core.Actor) (*data.Record, values.Record, error) {
	rec, cs, err := e.store.Create(data.CreateInput{Kind: kind, ID: strings.TrimSpace(id), Fields: fields}, actor)
	if err != nil {
		return nil, values.Record{}, err
	}
	return rec, e.cacheRecordWrite(rec, cs), nil
}

func (e *engine) cacheRecordWrite(rec *data.Record, cs *data.ChangeSet) values.Record {
	e.recordOwnWrite(cs)
	projected := e.projector().record(*rec)
	if e.canUseEntityCache(projected.Kind()) {
		e.entities.Put(projected)
	}
	e.invalidateWithDerived([]values.Ref{projected.Ref()}, []string{projected.Kind()}, nil)
	return projected
}

func decodePageRoot(page data.Record) (PageNode, error) {
	var root PageNode
	if value, _ := page.Value("root"); value != nil {
		raw, err := json.Marshal(value)
		if s, ok := value.(string); ok {
			raw, err = []byte(strings.TrimSpace(s)), nil
		}
		if err == nil && len(raw) > 0 {
			err = json.Unmarshal(raw, &root)
		}
		if err != nil {
			return PageNode{}, fmt.Errorf("root of %s: %w", data.RefText(page.Ref()), err)
		}
	}
	walkPage(&root, func(n *PageNode) {
		if n.Kind == "markdown" && strings.TrimSpace(data.Text(n.Props["markdown"])) == "" && strings.TrimSpace(data.Text(n.Props["text"])) != "" {
			n.Props["markdown"] = strings.TrimSpace(data.Text(n.Props["text"]))
		}
	})
	if root.Kind != "" && (root.Kind != "markdown" || strings.TrimSpace(data.Text(root.Props["markdown"])) != "") {
		return root, nil
	}
	if md := cmp.Or(strings.TrimSpace(page.Text("markdown")), strings.TrimSpace(page.Text("body")), strings.TrimSpace(page.Text("summary"))); md != "" {
		return PageNode{Kind: "markdown", Props: map[string]any{"markdown": md}}, nil
	}
	root.Kind = cmp.Or(root.Kind, "vstack")
	return root, nil
}

func insertPageNode(root *PageNode, node PageNode, mode, targetID string) error {
	parent := root
	if targetID != "" {
		if parent = root.Find(targetID); parent == nil {
			return fmt.Errorf("%w: no node with id %q on the page", data.ErrNotFound, targetID)
		}
	} else if !slices.Contains([]string{"vstack", "hstack", "grid", "scroll"}, root.Kind) {
		*root = PageNode{Kind: "vstack", Gap: 1, Children: []PageNode{*root}}
		parent = root
	}
	if mode == "prepend" {
		parent.Children = append([]PageNode{node}, parent.Children...)
	} else {
		parent.Children = append(parent.Children, node)
	}
	return nil
}

func applyPageUpdate(root *PageNode, node PageNode, mode, targetID string) error {
	switch mode {
	case "prepend", "append":
		node.Unread = node.Unread || node.Kind == "card"
		return insertPageNode(root, node, mode, targetID)
	case "replace":
		*root = node
		return nil
	case "patch":
		id := cmp.Or(targetID, node.ID)
		if id == "" {
			return errors.New("patch needs targetId, or a node with an id")
		}
		target := root.Find(id)
		if target == nil {
			return fmt.Errorf("%w: no node with id %q on the page", data.ErrNotFound, id)
		}
		node.ID = cmp.Or(node.ID, id)
		*target = node
		return nil
	default:
		return fmt.Errorf("mode %q is not one of prepend, append, replace, patch", mode)
	}
}

func validatePageTree(root PageNode) error {
	seen, tables := map[string]bool{}, map[string]bool{}
	var panelRefs []string
	var walk func(PageNode, string) error
	walk = func(n PageNode, path string) error {
		if !slices.Contains(validPageNodeKinds, n.Kind) {
			return fmt.Errorf("%s: unknown kind %q (one of %s)", path, n.Kind, strings.Join(validPageNodeKinds, ", "))
		}
		if n.ID != "" && seen[n.ID] {
			return fmt.Errorf("%s: id %q is used twice", path, n.ID)
		}
		seen[n.ID] = n.ID != ""
		switch {
		case n.Kind == "view" && strings.TrimSpace(data.Text(n.Props["viewKey"])) == "":
			return fmt.Errorf("%s.props: an authored view requires viewKey", path)
		case n.Kind == "template" && strings.TrimSpace(data.Text(n.Props["templateRef"])) == "":
			return fmt.Errorf("%s.props: an authored template requires templateRef", path)
		case n.Kind == "table" && n.Props["noun"] != nil:
			if strings.TrimSpace(data.Text(n.Props["noun"])) == "" || n.ID == "" {
				return fmt.Errorf("%s.props: a bound table requires a noun and a node ID", path)
			}
			tables[n.ID] = true
		case n.Kind == "tree" && (n.Props["noun"] != nil || n.Props["query"] != nil) && n.ID == "":
			return fmt.Errorf("%s.props: a bound tree requires a node ID", path)
		case (n.Kind == "panel" || n.Kind == "vstack") && (n.Props["summaryOf"] != nil || n.Props["selectionOf"] != nil):
			if sv := data.Text(n.Props["selectionView"]); sv != "" && !slices.Contains(validSelectionViews, sv) {
				return fmt.Errorf("%s.props.selectionView: %q is not one of %s", path, sv, strings.Join(validSelectionViews, ", "))
			} else if sv == "route" && data.Text(n.Props["selectionRoute"]) == "" && n.Props["selectionRouteSetting"] == nil {
				return fmt.Errorf("%s.props: selectionView route needs selectionRoute (or selectionRouteSetting)", path)
			}
			for _, k := range []string{"summaryOf", "selectionOf"} {
				if refID := data.Text(n.Props[k]); refID != "" {
					panelRefs = append(panelRefs, refID)
				}
			}
		}
		for i, child := range n.Children {
			if err := walk(child, fmt.Sprintf("%s.children[%d]", path, i)); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walk(root, "root"); err != nil {
		return err
	}
	for _, refID := range panelRefs {
		if !tables[refID] {
			return fmt.Errorf("panel references %q, which is not a bound table", refID)
		}
	}
	return nil
}

func summarizePage(page data.Record) PageSummary {
	sum := PageSummary{ID: page.ID, Title: page.Text("title"), Slug: page.Text("slug"), PageKind: page.Text("pageKind"), Pinned: page.Bool("pinned"), Unread: page.IsUnread(), UpdatedAt: page.UpdatedAt}
	if viewed := page.Time("viewedAt"); !viewed.IsZero() {
		sum.ViewedAt = &viewed
	}
	if pane, ok := page.RefField("pane"); ok {
		ref := valueRef(pane)
		sum.PaneRef = &ref
	}
	if root, err := decodePageRoot(page); err == nil {
		walkPage(&root, func(n *PageNode) {
			if n.Kind == "card" && n.Scope == PageScopeQuestion {
				q := QuestionState{CardID: n.ID, Title: n.Title}
				q.Answered, _ = n.Facts["answered"].(bool)
				q.Answer, _ = n.Props["answer"].(map[string]any)
				q.AnsweredAt, _ = n.Props["answeredAt"].(string)
				sum.Questions = append(sum.Questions, q)
			}
		})
	}
	return sum
}

func walkPage(n *PageNode, visit func(*PageNode)) {
	visit(n)
	for i := range n.Children {
		walkPage(&n.Children[i], visit)
	}
}

func resolvePageNode(node *PageNode, markdown string, cards []PageNode) (PageNode, error) {
	if node != nil && node.Kind != "" {
		return *node, nil
	}
	if strings.TrimSpace(markdown) != "" {
		return PageNode{Kind: "markdown", Props: map[string]any{"markdown": markdown}}, nil
	}
	if len(cards) > 0 {
		return PageNode{Kind: "vstack", Gap: 1, Children: cards}, nil
	}
	return PageNode{}, errors.New("root is required: a ViewNode with a kind")
}

func uniquePageSlug(slug, title string, siblings []data.Record) string {
	base := slug
	if base == "" {
		var b strings.Builder
		for _, r := range strings.ToLower(title) {
			if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
				b.WriteRune(r)
			} else if b.Len() > 0 && b.String()[b.Len()-1] != '-' {
				b.WriteByte('-')
			}
		}
		base = cmp.Or(strings.TrimSuffix(b.String(), "-"), "page")
	}
	out := base
	for n := 2; slices.ContainsFunc(siblings, func(p data.Record) bool { return p.Text("slug") == out }); n++ {
		out = fmt.Sprintf("%s-%d", base, n)
	}
	return out
}

func pageResultOf(page *data.Record, root PageNode) PageResult {
	return PageResult{ID: page.ID, Ref: valueRef(page.Ref()), Slug: page.Text("slug"), UpdatedAt: page.UpdatedAt, Root: root}
}

func trimKind(raw, kind string) string { return strings.TrimPrefix(strings.TrimSpace(raw), kind+":") }

func applyPageFields(fields map[string]any, paneID, taskID string, pairs ...string) {
	if paneID != "" {
		fields["pane"] = core.Ref{Kind: data.KindPane, ID: paneID}
	}
	if taskID != "" {
		fields["task"] = core.Ref{Kind: data.KindTask, ID: taskID}
	}
	for i := 0; i+1 < len(pairs); i += 2 {
		if pairs[i+1] != "" {
			fields[pairs[i]] = pairs[i+1]
		}
	}
}

func recordRefID(rec *data.Record, field string) string {
	if rec == nil {
		return ""
	}
	ref, _ := rec.RefField(field)
	return ref.ID
}

func jsonPlainValue(v any) (any, error) {
	if v == nil {
		return nil, nil
	}
	var out any
	b, err := json.Marshal(v)
	if err == nil {
		err = json.Unmarshal(b, &out)
	}
	return out, err
}
