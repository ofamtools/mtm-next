package subsystems

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"ofam.dev/mtm-next/data"
	"ofam.dev/mtm-next/subsystems/records"
	"ofam.dev/mtm-next/subsystems/values"
)

type (
	uiAskChoice struct {
		ID          string `json:"id"`
		Label       string `json:"label,omitempty"`
		Description string `json:"description,omitempty"`
	}
	uiAskFormField struct {
		Name        string   `json:"name"`
		Type        string   `json:"type"`
		Required    bool     `json:"required,omitempty"`
		Default     any      `json:"default,omitempty"`
		Enum        []string `json:"enum,omitempty"`
		RefKinds    []string `json:"refKinds,omitempty"`
		SourceQuery string   `json:"sourceQuery,omitempty"`
		Description string   `json:"description,omitempty"`
	}
	uiAskForm struct {
		Fields      []uiAskFormField `json:"fields"`
		SubmitLabel string           `json:"submitLabel,omitempty"`
	}
	uiAskQuestion struct {
		ID      string            `json:"id,omitempty"`
		Title   string            `json:"title,omitempty"`
		Details string            `json:"details,omitempty"`
		Form    *uiAskForm        `json:"form,omitempty"`
		Choices []uiAskChoice     `json:"choices,omitempty"`
		Card    *records.PageNode `json:"card,omitempty"`
	}
)

func (p *Prototype) registerUIMCPPhase2Steps(steps map[string]func(values.RunState, values.Args) values.RunState) {
	steps["ui.create_page"] = p.stepUICreatePage
	steps["ui.update_page"] = p.stepUIUpdatePage
	steps["ui.ask"] = p.stepUIAsk
	steps["ui.list_pages"] = p.stepUIListPages
	steps["data.log_qa"] = p.stepDataLogQA
}

func uiMCPPhase2VerbSpecs() []values.VerbSpec {
	pageKinds := []string{
		"screen", "questions", "decisions", "plan", "response",
		"custom", "outline", "signals", "app", "pane", "template",
	}
	return []values.VerbSpec{
		{
			ID:          "ui.create_page",
			NounKind:    "ui",
			Method:      "create_page",
			Description: "Create a ui.page (ViewNode tree, Markdown, or cards) in a pane's interactive site and link scope relations",
			Params: []values.ParamSpec{
				{Name: "title", Type: "string", Required: true, Description: "page title"},
				{Name: "root", Type: "object", LiteralContent: true, Description: "the page's ViewNode tree"},
				{Name: "markdown", Type: "string", Description: "Markdown body shorthand when root is omitted"},
				{Name: "cards", Type: "list", LiteralContent: true, Description: "card ViewNodes shorthand when root is omitted"},
				{Name: "pane", Type: "string", Description: "pane ID whose site holds the page; defaults to CallContext"},
				{Name: "task", Type: "string", Description: "task ID the page belongs to; defaults to CallContext or the pane's task"},
				{Name: "lane", Type: "string", Description: "optional lane ID linked via created relation"},
				{Name: "turn", Type: "string", Description: "optional turn ID linked via spawnedBy; defaults to the pane's active turn"},
				{Name: "id", Type: "string", Description: "page ID; generated when omitted"},
				{Name: "slug", Type: "string", Description: "stable name within the pane; derived from title when omitted"},
				{Name: "pageKind", Type: "string", Enum: pageKinds, Description: "what the page is for; default custom"},
				{Name: "pinned", Type: "bool", Description: "keep at the top of the table of contents"},
				{Name: "baseDir", Type: "string", Description: "base directory for relative Markdown links"},
				{Name: "cwd", Type: "string", Description: "alias for baseDir"},
				{Name: "tabSetting", Type: "string", Description: "app page boolean setting controlling top tab visibility"},
				{Name: "routes", Type: "list", Description: "template page route patterns"},
				{Name: "by", Type: "string", Description: "actor ID recorded on the change set"},
			},
		},
		{
			ID:          "ui.update_page",
			NounKind:    "ui",
			Method:      "update_page",
			Description: "Update a ui.page: prepend or append a node, replace the whole tree, or patch one node by ID",
			Params: []values.ParamSpec{
				{Name: "page", Type: "string", Required: true, Description: "page ID, or a slug within pane"},
				{Name: "mode", Type: "string", Required: true, Enum: []string{"prepend", "append", "replace", "patch"}, Description: "how to apply the node"},
				{Name: "pane", Type: "string", Description: "pane ID; used when page is a slug, defaults to CallContext"},
				{Name: "node", Type: "object", LiteralContent: true, Description: "the ViewNode to insert, replace with, or patch in"},
				{Name: "card", Type: "object", LiteralContent: true, Description: "alias for node"},
				{Name: "root", Type: "object", LiteralContent: true, Description: "alias for node (reads best with replace)"},
				{Name: "markdown", Type: "string", Description: "Markdown shorthand when node/card/root is omitted"},
				{Name: "cards", Type: "list", LiteralContent: true, Description: "card list shorthand when node/card/root is omitted"},
				{Name: "targetId", Type: "string", Description: "container ID for prepend/append, or node ID to replace for patch"},
				{Name: "title", Type: "string", Description: "new page title"},
				{Name: "baseDir", Type: "string", Description: "new base directory for relative Markdown links"},
				{Name: "cwd", Type: "string", Description: "alias for baseDir"},
				{Name: "by", Type: "string", Description: "actor ID recorded on the change set"},
			},
		},
		{
			ID:          "ui.ask",
			NounKind:    "ui",
			Method:      "ask",
			Description: "Ask the owner for one decision or a batch of decisions on the pinned Decisions page and create decision records (needs me)",
			Params: []values.ParamSpec{
				{Name: "pane", Type: "string", Description: "pane ID whose site holds the page; defaults to CallContext"},
				{Name: "task", Type: "string", Description: "task ID; defaults to CallContext or the pane's task"},
				{Name: "lane", Type: "string", Description: "optional lane ID linked via created relation"},
				{Name: "turn", Type: "string", Description: "optional turn ID linked via spawnedBy; defaults to the pane's active turn"},
				{Name: "page", Type: "string", Description: "page ID or slug to ask on; default decisions"},
				{Name: "id", Type: "string", Description: "card ID (or batch ID when questions is set)"},
				{Name: "title", Type: "string", Description: "the question (or batch title when questions is set)"},
				{Name: "details", Type: "string", Description: "concise context shown under the question"},
				{Name: "form", Type: "object", Description: "structured form fields and submitLabel"},
				{Name: "choices", Type: "list", Description: "pick-one options"},
				{Name: "card", Type: "object", Description: "custom question card ViewNode"},
				{Name: "questions", Type: "list", Description: "batch of questions to ask together"},
				{Name: "by", Type: "string", Description: "actor ID recorded on the change set"},
			},
		},
		{
			ID:          "ui.list_pages",
			NounKind:    "ui",
			Method:      "list_pages",
			Description: "List pages of a pane (or every pane when pane is omitted) with unread state and each question's answer",
			Params: []values.ParamSpec{
				{Name: "pane", Type: "string", Description: "pane ID; omit to list every pane's pages, unread first"},
				{Name: "task", Type: "string", Description: "optional task ID filter"},
				{Name: "pageKind", Type: "string", Enum: pageKinds, Description: "optional pageKind filter"},
				{Name: "unreadOnly", Type: "bool", Description: "only return unread pages"},
				{Name: "includeArchived", Type: "bool", Description: "also list archived pages"},
			},
		},
		{
			ID:          "data.log_qa",
			NounKind:    "data",
			Method:      "log_qa",
			Description: "Log an answered owner question (status answered) when the owner explicitly asks for it, optionally linked to the turn that answered it, and optionally append a read Q&A card without unread nagging",
			Params: []values.ParamSpec{
				{Name: "prompt", Type: "string", Required: true, Description: "the question the owner asked"},
				{Name: "answer", Type: "string", Required: true, Description: "the agent's structured Markdown answer"},
				{Name: "details", Type: "string", Description: "optional extra context or references"},
				{Name: "page", Type: "string", Description: "optional page ID or slug (e.g. qa) to append a non-unread Q&A card"},
				{Name: "pane", Type: "string", Description: "pane ID; defaults to CallContext"},
				{Name: "task", Type: "string", Description: "task ID; defaults to CallContext or the pane's task"},
				{Name: "lane", Type: "string", Description: "optional lane ID linked via created relation"},
				{Name: "turn", Type: "string", Description: "optional turn ID that asked and answered the question; defaults to the pane's active turn"},
				{Name: "id", Type: "string", Description: "question ID; generated when omitted"},
				{Name: "by", Type: "string", Description: "actor ID recorded on the change set"},
			},
		},
	}
}

func (p *Prototype) stepUICreatePage(rs values.RunState, args values.Args) values.RunState {
	root, err := decodePageNodeArg(args["root"])
	if err != nil {
		return rs.Fail(err)
	}
	cards, err := decodePageNodesArg(args["cards"])
	if err != nil {
		return rs.Fail(err)
	}
	pane := callPaneID(rs, args, "pane")
	res, err := p.records.CreatePage(records.CreatePageSpec{
		Pane: pane, Task: callTaskID(rs, args, "task"),
		Lane: trimArgKind(args.String("lane", ""), data.KindLane), Turn: p.resolveTurnArg(args, pane),
		ID:    args.String("id", ""),
		Title: args.String("title", ""), Slug: args.String("slug", ""), PageKind: args.String("pageKind", ""),
		Pinned: args.Bool("pinned", false), BaseDir: args.String("baseDir", ""), Cwd: args.String("cwd", ""),
		TabSetting: args.String("tabSetting", ""), Routes: args["routes"], Root: root,
		Markdown: args.String("markdown", ""), Cards: cards, ActorID: callActorID(rs, args),
	})
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", pageResultMap(res))
}

func (p *Prototype) stepUIUpdatePage(rs values.RunState, args values.Args) values.RunState {
	node, err := decodePageNodeArg(args["node"])
	if err != nil {
		return rs.Fail(err)
	}
	card, err := decodePageNodeArg(args["card"])
	if err != nil {
		return rs.Fail(err)
	}
	root, err := decodePageNodeArg(args["root"])
	if err != nil {
		return rs.Fail(err)
	}
	cards, err := decodePageNodesArg(args["cards"])
	if err != nil {
		return rs.Fail(err)
	}
	spec := records.UpdatePageSpec{
		Pane: callPaneID(rs, args, "pane"), Page: args.String("page", ""), Mode: args.String("mode", ""),
		Node: node, Card: card, Root: root, Markdown: args.String("markdown", ""), Cards: cards,
		TargetID: args.String("targetId", ""), Title: args.String("title", ""), ActorID: callActorID(rs, args),
	}
	if _, has := args["baseDir"]; has {
		s := args.String("baseDir", "")
		spec.BaseDir = &s
	}
	if _, has := args["cwd"]; has {
		s := args.String("cwd", "")
		spec.Cwd = &s
	}
	res, err := p.records.UpdatePage(spec)
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", pageResultMap(res))
}

func (p *Prototype) stepUIAsk(rs values.RunState, args values.Args) values.RunState {
	var form *uiAskForm
	if args["form"] != nil {
		var f uiAskForm
		if err := decodeJSONValue(args["form"], &f); err != nil {
			return rs.Fail(err)
		}
		form = &f
	}
	var choices []uiAskChoice
	if args["choices"] != nil {
		if err := decodeJSONValue(args["choices"], &choices); err != nil {
			return rs.Fail(err)
		}
	}
	card, err := decodePageNodeArg(args["card"])
	if err != nil {
		return rs.Fail(err)
	}
	var questions []uiAskQuestion
	if args["questions"] != nil {
		if err := decodeJSONValue(args["questions"], &questions); err != nil {
			return rs.Fail(err)
		}
	}
	items, batchID, err := buildUIAskBatch(uiAskQuestion{
		ID: args.String("id", ""), Title: args.String("title", ""), Details: args.String("details", ""),
		Form: form, Choices: choices, Card: card,
	}, questions)
	if err != nil {
		return rs.Fail(err)
	}
	pane := callPaneID(rs, args, "pane")
	res, err := p.records.Ask(records.AskSpec{
		Pane: pane, Task: callTaskID(rs, args, "task"),
		Lane: trimArgKind(args.String("lane", ""), data.KindLane), Turn: p.resolveTurnArg(args, pane),
		Page:    args.String("page", ""),
		BatchID: batchID, Items: items, ActorID: callActorID(rs, args),
	})
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", pageResultMap(res))
}

func (p *Prototype) stepUIListPages(rs values.RunState, args values.Args) values.RunState {
	pages, err := p.records.ListPages(records.ListPagesSpec{
		Pane:            trimArgKind(args.String("pane", ""), data.KindPane),
		Task:            trimArgKind(args.String("task", ""), data.KindTask),
		PageKind:        args.String("pageKind", ""),
		UnreadOnly:      args.Bool("unreadOnly", false),
		IncludeArchived: args.Bool("includeArchived", false),
	})
	if err != nil {
		return rs.Fail(err)
	}
	return rs.WithValue("", values.Map{"pages": pages})
}

func (p *Prototype) stepDataLogQA(rs values.RunState, args values.Args) values.RunState {
	pane := callPaneID(rs, args, "pane")
	res, err := p.records.LogQA(records.LogQASpec{
		ID: args.String("id", ""), Prompt: args.String("prompt", ""), Answer: args.String("answer", ""),
		Details: args.String("details", ""), Page: args.String("page", ""),
		Pane: pane, Task: callTaskID(rs, args, "task"),
		Lane: trimArgKind(args.String("lane", ""), data.KindLane), Turn: p.resolveTurnArg(args, pane),
		ActorID: callActorID(rs, args),
	})
	if err != nil {
		return rs.Fail(err)
	}
	out := values.Map{"question": mcpRecord(res.Question)}
	if res.Page != nil {
		out["page"] = mcpRecord(*res.Page)
	}
	if res.CardID != "" {
		out["cardId"] = res.CardID
	}
	return rs.WithValue("", out)
}

func buildUIAskCard(q uiAskQuestion) (records.PageNode, error) {
	var card records.PageNode
	if q.Card != nil {
		if card = *q.Card; card.Kind != "card" {
			return card, fmt.Errorf(`card must have kind "card", not %q`, card.Kind)
		}
	} else {
		if strings.TrimSpace(q.Title) == "" {
			return card, errors.New("title is required: the question")
		}
		var form uiAskForm
		switch {
		case q.Form != nil && len(q.Form.Fields) > 0:
			form = *q.Form
		case len(q.Choices) > 0:
			field := uiAskFormField{Name: "choice", Type: "string", Required: true}
			var help []string
			for _, c := range q.Choices {
				if c.ID == "" {
					return card, errors.New("every choice needs an id")
				}
				field.Enum = append(field.Enum, c.ID)
				if text := strings.TrimSpace(c.Label + " " + c.Description); text != "" {
					help = append(help, c.ID+": "+text)
				}
			}
			field.Description = strings.Join(help, "; ")
			form.Fields = []uiAskFormField{field, {Name: "notes", Type: "string", Description: "anything to add"}}
		default:
			return card, errors.New("a question needs a form with fields, choices, or a card")
		}
		card = records.PageNode{Kind: "card", Title: q.Title, Children: []records.PageNode{{
			Kind: "form", Scope: "form", Focusable: true,
			Props: map[string]any{
				"fields": form.Fields, "values": map[string]any{},
				"submitLabel": cmp.Or(form.SubmitLabel, "Answer"), "onSubmit": records.PageAnswerCommand,
			},
		}}}
		if q.Details != "" {
			card.Props = map[string]any{"summary": q.Details}
		}
	}
	card.ID = cmp.Or(q.ID, card.ID, records.NextPageNodeID("q"))
	card.Scope, card.Focusable, card.Unread, card.Border = records.PageScopeQuestion, true, true, true
	if card.Facts == nil {
		card.Facts = map[string]any{}
	}
	card.Facts["answered"] = false
	if !slices.ContainsFunc(card.Badges, func(b records.PageBadge) bool { return b.Text == records.PageBadgeOpen }) {
		card.Badges = append(card.Badges, records.PageBadge{Text: records.PageBadgeOpen, Tone: "warning"})
	}
	for i := range card.Children {
		if card.Children[i].Kind == "form" && card.Children[i].ID == "" {
			card.Children[i].ID = card.ID + ".form"
			break
		}
	}
	return card, nil
}

func buildUIAskBatch(single uiAskQuestion, batch []uiAskQuestion) ([]records.AskCard, string, error) {
	itemOf := func(card records.PageNode, q uiAskQuestion) records.AskCard {
		var choices any
		if len(q.Choices) > 0 {
			choices = q.Choices
		}
		return records.AskCard{
			Card:    card,
			Prompt:  cmp.Or(strings.TrimSpace(card.Title), strings.TrimSpace(q.Title), card.ID),
			Details: cmp.Or(strings.TrimSpace(q.Details), strings.TrimSpace(data.Text(card.Props["summary"]))),
			Choices: choices,
		}
	}
	if len(batch) == 0 {
		card, err := buildUIAskCard(single)
		if err != nil {
			return nil, "", err
		}
		return []records.AskCard{itemOf(card, single)}, "", nil
	}
	if single.Form != nil || len(single.Choices) > 0 || single.Card != nil {
		return nil, "", errors.New("cannot specify both questions and form, choices, or card")
	}
	batchID, seen := cmp.Or(single.ID, records.NextPageNodeID("batch")), map[string]bool{}
	items := make([]records.AskCard, 0, len(batch))
	for i, q := range batch {
		if q.ID == "" && (q.Card == nil || q.Card.ID == "") {
			q.ID = fmt.Sprintf("%s-q%d", batchID, i+1)
		}
		card, err := buildUIAskCard(q)
		if err != nil {
			return nil, "", fmt.Errorf("questions[%d]: %w", i, err)
		}
		if seen[card.ID] {
			return nil, "", fmt.Errorf("questions[%d]: duplicate card id %q", i, card.ID)
		}
		seen[card.ID] = true
		if card.Props == nil {
			card.Props = map[string]any{}
		}
		card.Props["batchId"], card.Props["batchIndex"], card.Props["batchTotal"] = batchID, i, len(batch)
		card.Facts["batchId"], card.Facts["batchIndex"], card.Facts["batchTotal"] = batchID, i, len(batch)
		if single.Title != "" {
			card.Props["batchTitle"] = single.Title
		}
		if single.Details != "" && card.Props["batchDetails"] == nil {
			card.Props["batchDetails"] = single.Details
		}
		items = append(items, itemOf(card, q))
	}
	return items, batchID, nil
}

func pageResultMap(res records.PageResult) values.Map {
	out := values.Map{"id": res.ID, "ref": res.Ref, "slug": res.Slug, "updatedAt": res.UpdatedAt}
	if res.CardID != "" {
		out["cardId"] = res.CardID
	}
	if len(res.CardIDs) > 0 {
		out["cardIds"] = res.CardIDs
	}
	if res.BatchID != "" {
		out["batchId"] = res.BatchID
	}
	if warnings := pagePropWarnings(res.Root); len(warnings) > 0 {
		out["warnings"] = warnings
	}
	return out
}

var uiBoundPropKeys = map[string][]string{
	"table": {"noun", "columns", "query", "layout", "rows", "selected", "offset", "selectedCol", "visualFrom", "visualTo", "activeLink", "fill", "headless", "wrap", "rowGap", "lineGap", "header", "columnGap"},
	"tree":  {"noun", "query", "title", "details", "defaultFolded", "group", "sort", "sortDesc", "groupPlacement", "guideStyle", "branchTones", "branchGlyphs", "gapBranches", "emptyGroups", "surface", "saveQuery", "exportBranches"},
	"panel": {"summaryOf", "selectionOf", "selectionView", "selectionRoute", "showLayout", "showLayoutSetting"},
}

func pagePropWarnings(root records.PageNode) []string {
	if root.Kind == "" {
		return nil
	}
	var warnings []string
	var walk func(records.PageNode, string)
	walk = func(n records.PageNode, path string) {
		var kind string
		switch {
		case n.Kind == "table" && n.Props["noun"] != nil:
			kind = "table"
		case n.Kind == "tree" && (n.Props["noun"] != nil || n.Props["query"] != nil):
			kind = "tree"
		case (n.Kind == "panel" || n.Kind == "vstack") && (n.Props["summaryOf"] != nil || n.Props["selectionOf"] != nil):
			kind = "panel"
		}
		if allowed := uiBoundPropKeys[kind]; len(allowed) > 0 {
			keys := append(slices.Clone(allowed), "borderToken", "rowToken", "semanticTokens", "trail")
			for _, key := range slices.Sorted(maps.Keys(n.Props)) {
				if !slices.Contains(keys, key) && !slices.Contains(keys, strings.TrimSuffix(key, "Setting")) {
					warnings = append(warnings, fmt.Sprintf("%s.props: unknown prop %q", path, key))
				}
			}
		}
		for i, child := range n.Children {
			walk(child, fmt.Sprintf("%s.children[%d]", path, i))
		}
	}
	walk(root, "root")
	return warnings
}

func decodePageNodeArg(raw any) (*records.PageNode, error) {
	if raw == nil {
		return nil, nil
	}
	var node records.PageNode
	if s, ok := raw.(string); ok {
		if strings.TrimSpace(s) == "" {
			return nil, nil
		}
		if err := json.Unmarshal([]byte(s), &node); err != nil {
			return nil, err
		}
		return &node, nil
	}
	if err := decodeJSONValue(raw, &node); err != nil {
		return nil, err
	}
	return &node, nil
}

func decodePageNodesArg(raw any) ([]records.PageNode, error) {
	if raw == nil {
		return nil, nil
	}
	var nodes []records.PageNode
	if err := decodeJSONValue(raw, &nodes); err != nil {
		return nil, err
	}
	return nodes, nil
}

func trimArgKind(raw, kind string) string {
	return strings.TrimPrefix(strings.TrimSpace(raw), kind+":")
}
